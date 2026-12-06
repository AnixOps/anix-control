package main

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/AnixOps/anix-control/v5/internal/config"
	"github.com/AnixOps/anix-control/v5/internal/database"
	"github.com/AnixOps/anix-control/v5/internal/database/migrations"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/AnixOps/anix-control/v5/internal/nodesecrets"
	"github.com/AnixOps/anix-control/v5/internal/service"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func openSQLite(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "schema.db")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	return db
}

// Every start prepares the schema with the ordered migrations, in every
// environment: an empty database gets the schema and the migration
// records, the next start changes nothing, and a database an earlier
// Control prepared (without the migration tables) is adopted.
func TestBootstrapDatabaseMigratesTheSchema(t *testing.T) {
	bootstrapDatabases(t, func(t *testing.T, cfg *config.Config) {
		ctx := context.Background()
		for _, env := range []string{"production", "development"} {
			cfg.Env = env
			require.NoError(t, bootstrapDatabase(ctx, cfg), env)
		}
		db := database.Get()
		meta, err := migrations.Meta(ctx, db)
		require.NoError(t, err)
		assert.Equal(t, version, meta[migrations.MetaProgramVersion])
		assert.Equal(t, "fresh", meta[migrations.MetaOrigin])
		known, err := migrations.Steps()
		require.NoError(t, err)
		assert.Equal(t, strconv.Itoa(len(known)), meta[migrations.MetaSchemaVersion], "every migration is applied")
		for _, value := range []any{&model.User{}, &model.Plan{}, &model.Ticket{}, &model.NodeGroup{}, &model.AgentDiagnosticTask{}} {
			assert.True(t, db.Migrator().HasTable(value), "%T", value)
		}
		var scopes, splitRows int64
		require.NoError(t, db.Model(&model.ServiceScope{}).Count(&scopes).Error)
		require.NoError(t, db.Model(&model.NodeSecretSplit{}).Count(&splitRows).Error)
		assert.EqualValues(t, 4, scopes, "the kernel defaults are seeded")
		assert.EqualValues(t, len(nodesecrets.Tables()), splitRows)
		var unfinalized int64
		require.NoError(t, db.Model(&model.NodeSecretSplit{}).Where("phase <> ? OR finalized_at IS NULL", nodesecrets.PhaseFinalized).Count(&unfinalized).Error)
		assert.Zero(t, unfinalized, "a fresh database is finalized")
		var views int64
		if db.Name() == "postgres" {
			require.NoError(t, db.Raw("SELECT count(*) FROM pg_views WHERE schemaname = current_schema() AND viewname = 'kapi_user_directory_v1'").Scan(&views).Error)
		} else {
			require.NoError(t, db.Raw("SELECT count(*) FROM sqlite_master WHERE type = 'view' AND name = 'kapi_user_directory_v1'").Scan(&views).Error)
		}
		assert.EqualValues(t, 1, views, "the kernel API views are created after the migrations")

		// A database from before the migrations: the same tables, no
		// migration records, and not the tables later migrations add
		// (0003_acme_cache, 0005_backups, 0006_destination_stats,
		// 0007_egress_routes, 0008_reality_target_probes, 0009_reality_target_auto,
		// 0010_node_entries, 0011_subscription_group_protocols,
		// 0012_forward_route_subscriptions).
		laterTables := []any{
			migrations.MigrationTable, migrations.MetaTable, &model.ACMECacheEntry{}, &model.Backup{},
			&model.DestinationStat{}, &model.EgressRoute{}, &model.RealityTargetProbe{}, &model.RealityTargetAuto{},
			&model.NodeEntry{}, &model.SubscriptionGroupProtocol{}, &model.ForwardRouteSubscription{}, &model.IWANLine{},
			&model.KernelForwardLatency{}, &model.KernelForwardDNSVantage{}, &model.NetworkModel{}, &model.NetworkTransportKey{},
			&model.NetworkDevice{}, &model.NodeNetwork{}, &model.ReverseProxy{}, &model.ReverseProxyACMEAccount{},
			&model.NodeUplinks{}, &model.TrafficCategoryRule{}, &model.TrafficCategorySource{}, &model.NodeExitPolicy{},
			&model.UserSS2022Key{}, &model.L2Standby{}, &model.EntryPoolPolicy{}, &model.UserEntryPool{},
			&model.ClientFailureReport{}, &model.Line{}, &model.Transport{}, &model.EntitlementDevice{},
			&model.ReachVantage{}, &model.ReachProbe{}, &model.NodeTemporaryProxy{},
		}
		// Undo 0069 before dropping its target tables. The node table survives
		// adoption, so its triggers would otherwise refer to a missing source.
		if db.Name() == "postgres" {
			require.NoError(t, db.Exec("DROP FUNCTION v5_mesh_forwarding_source_changed() CASCADE").Error)
		} else {
			for _, event := range []string{"insert", "delete", "update"} {
				require.NoError(t, db.Exec("DROP TRIGGER v5_mesh_forwarding_node_"+event).Error)
			}
		}
		laterTables = append(laterTables, &model.MeshForwardingSourceGeneration{})
		// The entire mesh schema was introduced after the baseline.
		require.NoError(t, db.Migrator().DropTable(append(laterTables, model.MeshModels()...)...))
		// 0070 added both fields to the existing desired-config table.
		require.NoError(t, db.Exec("ALTER TABLE v4_kernel_node_desired_config DROP COLUMN mesh_forwarding_session").Error)
		require.NoError(t, db.Exec("ALTER TABLE v4_kernel_node_desired_config DROP COLUMN mesh_forwarding_generation").Error)
		require.NoError(t, db.Exec("ALTER TABLE v4_kernel_agent_transport DROP COLUMN protocol_revision").Error)
		require.NoError(t, db.Exec("ALTER TABLE v4_kernel_lease DROP COLUMN generation").Error)
		// 0049_node_group_relays added v5_node_group.relays and release_caches.
		require.NoError(t, db.Exec("ALTER TABLE v5_node_group DROP COLUMN relays").Error)
		require.NoError(t, db.Exec("ALTER TABLE v5_node_group DROP COLUMN release_caches").Error)
		// 0067_agent_cert_lifetime added the node certificate lifetime columns.
		require.NoError(t, db.Exec("ALTER TABLE v5_node DROP COLUMN agent_cert_lifetime_days").Error)
		require.NoError(t, db.Exec("ALTER TABLE v5_forward_node DROP COLUMN agent_cert_lifetime_days").Error)
		// 0071_node_hosting_type added v5_node.hosting_type.
		require.NoError(t, db.Exec("ALTER TABLE v5_node DROP COLUMN hosting_type").Error)
		formerTableNames(t, db)
		droppedTables(t, db)
		require.NoError(t, bootstrapDatabase(ctx, cfg))
		meta, err = migrations.Meta(ctx, db)
		require.NoError(t, err)
		assert.Equal(t, "adopted", meta[migrations.MetaOrigin])
		assert.True(t, db.Migrator().HasTable(&model.MeshDeviceConflictHold{}), "adoption creates the conflict hold table")
		var generation model.MeshForwardingSourceGeneration
		require.NoError(t, db.First(&generation, 1).Error)
		assert.NotZero(t, generation.Generation, "adoption installs the forwarding source generation")
		assert.True(t, db.Migrator().HasColumn(&model.KernelNodeDesiredConfig{}, "MeshForwardingGeneration"))
	})
}

// droppedTables creates, as the baseline did, the tables
// 0042_drop_topology_and_plugin_leftovers dropped with their models: a
// database from before the runner has them (several are tables every
// Control 4.x start created, which adoption requires).
func droppedTables(t *testing.T, db *gorm.DB) {
	t.Helper()
	known, err := migrations.Steps()
	require.NoError(t, err)
	dialect := migrations.DialectSQLite
	if db.Name() == "postgres" {
		dialect = migrations.DialectPostgres
	}
	var baseline, dropped string
	for _, step := range known {
		switch step.Name {
		case "baseline":
			baseline = step.SQL[dialect]
		case "drop_topology_and_plugin_leftovers":
			dropped = step.SQL[dialect]
		}
	}
	tables := regexp.MustCompile("DROP TABLE IF EXISTS [`\"]([a-z0-9_]+)[`\"]").FindAllStringSubmatch(dropped, -1)
	require.Len(t, tables, 13)
	for _, table := range tables {
		create := regexp.MustCompile("(?m)^CREATE TABLE [`\"]" + table[1] + "[`\"] .*;$").FindString(baseline)
		require.NotEmpty(t, create, table[1])
		require.NoError(t, db.Exec(create).Error)
	}
}

// formerTableNames gives the tables 0040_table_prefix renamed, and their
// idx_ indexes, the v2_ names a database from before the runner has.
func formerTableNames(t *testing.T, db *gorm.DB) {
	t.Helper()
	known, err := migrations.Steps()
	require.NoError(t, err)
	var tables []string
	for _, step := range known {
		if step.Name != "table_prefix" {
			continue
		}
		for _, match := range regexp.MustCompile(`ALTER TABLE "(v2_[a-z0-9_]+)" RENAME TO "(v5_[a-z0-9_]+)"`).FindAllStringSubmatch(step.SQL[migrations.DialectSQLite], -1) {
			require.NoError(t, db.Exec(`ALTER TABLE "`+match[2]+`" RENAME TO "`+match[1]+`"`).Error)
			tables = append(tables, match[1])
		}
	}
	require.NotEmpty(t, tables)
	var indexes []struct{ Name, SQL string }
	if db.Name() == "postgres" {
		require.NoError(t, db.Raw(`SELECT indexname AS name FROM pg_indexes WHERE schemaname = current_schema() AND tablename IN ? AND indexname LIKE 'idx\_v5\_%'`, tables).Scan(&indexes).Error)
	} else {
		require.NoError(t, db.Raw(`SELECT name, sql FROM sqlite_master WHERE type = 'index' AND tbl_name IN ? AND name LIKE 'idx\_v5\_%' ESCAPE '\'`, tables).Scan(&indexes).Error)
	}
	require.NotEmpty(t, indexes)
	for _, index := range indexes {
		former := strings.Replace(index.Name, "idx_v5_", "idx_v2_", 1)
		if db.Name() == "postgres" {
			require.NoError(t, db.Exec(`ALTER INDEX "`+index.Name+`" RENAME TO "`+former+`"`).Error)
			continue
		}
		require.NoError(t, db.Exec(`DROP INDEX "`+index.Name+`"`).Error)
		require.NoError(t, db.Exec(strings.Replace(index.SQL, index.Name, former, 1)).Error)
	}
}

// An older Control refuses to start on a database a newer one migrated,
// and says what to do.
func TestBootstrapDatabaseRefusesADatabaseANewerControlMigrated(t *testing.T) {
	bootstrapDatabases(t, func(t *testing.T, cfg *config.Config) {
		ctx := context.Background()
		require.NoError(t, bootstrapDatabase(ctx, cfg))
		require.NoError(t, database.Get().Create(&migrations.MigrationRecord{
			Version: 900, Name: "future", Checksum: "sha256:00", AppliedAt: time.Now(), ProgramVersion: "9.0.0",
		}).Error)

		err := bootstrapDatabase(ctx, cfg)
		var refused *migrations.RefusedError
		require.ErrorAs(t, err, &refused)
		assert.Contains(t, err.Error(), "migrated by a newer AnixOps Control")
		assert.Contains(t, err.Error(), "Control 9.0.0")
		assert.Contains(t, err.Error(), "restore the backup")
	})
}

// A database with users whose identity is not finalized is refused before
// any migration runs; one without users is recorded as finalized at start.
func TestBootstrapDatabaseRequiresAFinalizedIdentity(t *testing.T) {
	bootstrapDatabases(t, func(t *testing.T, cfg *config.Config) {
		ctx := context.Background()
		require.NoError(t, bootstrapDatabase(ctx, cfg))
		db := database.Get()
		state, err := service.IdentityAuthorityState(db)
		require.NoError(t, err)
		assert.Equal(t, model.IdentityAuthorityFinalized, state, "a database without users")

		require.NoError(t, db.Create(&model.User{Email: "u@example.test", Password: "x", UUID: "u", Token: "t"}).Error)
		require.NoError(t, db.Model(&model.IdentityAuthority{}).Where("id = ?", 1).Update("state", model.IdentityAuthorityIdentity).Error)
		require.ErrorContains(t, bootstrapDatabase(ctx, cfg), "identity: the accounts are in state identity")
		require.NoError(t, db.Where("1 = 1").Delete(&model.IdentityAuthority{}).Error)
		require.ErrorContains(t, bootstrapDatabase(ctx, cfg), "state kernel", "no row is the kernel")
		state, err = service.IdentityAuthorityState(db)
		require.NoError(t, err)
		assert.Equal(t, model.IdentityAuthorityKernel, state, "a refused start changes nothing")

		// Before 0040_table_prefix the users are still in v2_user.
		require.NoError(t, db.Exec("ALTER TABLE v5_user RENAME TO v2_user").Error)
		require.ErrorContains(t, bootstrapDatabase(ctx, cfg), "state kernel")
	})
}

// A database whose node secret split is not finalized is refused before
// any migration runs, and an empty split table is finalized at start.
func TestBootstrapDatabaseRequiresAFinalizedSplit(t *testing.T) {
	bootstrapDatabases(t, func(t *testing.T, cfg *config.Config) {
		ctx := context.Background()
		require.NoError(t, bootstrapDatabase(ctx, cfg))
		db := database.Get()
		var applied int64
		require.NoError(t, db.Model(&migrations.MigrationRecord{}).Count(&applied).Error)
		require.NoError(t, db.Model(&model.NodeSecretSplit{}).Where("table_name = ?", nodesecrets.TableNodeProtocol).
			Updates(map[string]any{"phase": "dual_read", "finalized_at": nil}).Error)
		require.NoError(t, bootstrapDatabase(ctx, cfg), "an empty table passes")
		var split model.NodeSecretSplit
		require.NoError(t, db.First(&split, "table_name = ?", nodesecrets.TableNodeProtocol).Error)
		assert.Equal(t, nodesecrets.PhaseFinalized, split.Phase)
		assert.NotNil(t, split.FinalizedAt)

		require.NoError(t, db.Create(&model.NodeProtocol{NodeID: 1, Name: "p", Type: model.ProtocolVLESS, Port: 443}).Error)
		// The latest migration is pending again: a refused start must not run it.
		require.NoError(t, db.Where("version = (SELECT MAX(version) FROM "+migrations.MigrationTable+")").Delete(&migrations.MigrationRecord{}).Error)
		for _, updates := range []map[string]any{
			{"phase": "dual_read", "finalized_at": nil},
			{"phase": nodesecrets.PhaseFinalized, "finalized_at": nil}, // an interrupted finalize
		} {
			require.NoError(t, db.Model(&model.NodeSecretSplit{}).Where("table_name = ?", nodesecrets.TableNodeProtocol).Updates(updates).Error)
			err := bootstrapDatabase(ctx, cfg)
			require.ErrorContains(t, err, "table v5_node_protocol is in phase "+updates["phase"].(string))
			var after int64
			require.NoError(t, db.Model(&migrations.MigrationRecord{}).Count(&after).Error)
			assert.Equal(t, applied-1, after, "no migration ran")
			var refused model.NodeSecretSplit
			require.NoError(t, db.First(&refused, "table_name = ?", nodesecrets.TableNodeProtocol).Error)
			assert.Nil(t, refused.FinalizedAt, "the state is left as it was")
		}
	})
}

func TestTakeMigrateCommandStripsOnlyALeadingMigrate(t *testing.T) {
	saved := os.Args
	t.Cleanup(func() { os.Args = saved })

	os.Args = []string{"anix-control", "migrate", "-config", "/app/config.yaml"}
	if !takeMigrateCommand() {
		t.Fatal("leading migrate must be recognized")
	}
	if strings.Join(os.Args, " ") != "anix-control -config /app/config.yaml" {
		t.Fatalf("args after strip = %q", os.Args)
	}

	os.Args = []string{"anix-control", "-config", "migrate"}
	if takeMigrateCommand() {
		t.Fatal("migrate is only a command in the first position")
	}
}

func TestRemoveStaleArtifactCopiesKeepsOtherEntries(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{".anix-package-123", ".anix-package-abc", "keep-dir"} {
		if err := os.Mkdir(filepath.Join(root, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, ".anix-package-file"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	removeStaleArtifactCopies(root)
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if strings.Join(names, ",") != ".anix-package-file,keep-dir" {
		t.Fatalf("remaining entries = %v", names)
	}
}

// The bootstrap lock serializes Control processes on PostgreSQL. Run with
// POSTGRES_TEST_DSN (a database whose name contains "test").
func TestPostgresBootstrapLockIsExclusiveAcrossSessions(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("POSTGRES_TEST_DSN"))
	if dsn == "" {
		t.Skip("POSTGRES_TEST_DSN is not set")
	}
	open := func() *gorm.DB {
		db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
		if err != nil {
			t.Fatal(err)
		}
		return db
	}
	first, second := open(), open()

	release, err := acquireBootstrapLock(context.Background(), first, "postgres")
	if err != nil {
		t.Fatal(err)
	}
	acquired := make(chan func(), 1)
	go func() {
		releaseSecond, err := acquireBootstrapLock(context.Background(), second, "postgresql")
		if err != nil {
			t.Error(err)
			close(acquired)
			return
		}
		acquired <- releaseSecond
	}()
	select {
	case <-acquired:
		t.Fatal("a second process acquired the bootstrap lock while it was held")
	case <-time.After(300 * time.Millisecond):
	}
	release()
	select {
	case releaseSecond := <-acquired:
		if releaseSecond != nil {
			releaseSecond()
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the bootstrap lock was not handed over after release")
	}
}

func TestBootstrapLockIsANoOpOnSQLite(t *testing.T) {
	release, err := acquireBootstrapLock(context.Background(), openSQLite(t), "sqlite")
	if err != nil {
		t.Fatal(err)
	}
	release()
}
