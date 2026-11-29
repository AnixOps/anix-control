package kernelnodeops

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/AnixOps/anix-control/sdk/agentcontrol"
	agentv1pb "github.com/AnixOps/anix-control/sdk/api/agent/v1"
	"github.com/AnixOps/anix-control/v5/internal/features"
	"github.com/AnixOps/anix-control/v5/internal/meshregion"
	"github.com/AnixOps/anix-control/v5/internal/meshsecret"
	"github.com/AnixOps/anix-control/v5/internal/meshsecret/meshsecrettest"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/AnixOps/anix-control/v5/internal/rootkey"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

const meshLegacyKey = "legacy-network-key-0123456789"

type meshKeysEnv struct {
	db     *gorm.DB
	node   agentcontrol.AgentNode
	region model.MeshRegion
	legacy model.MeshLegacyNetwork
	now    time.Time
}

// meshKeys is a database with a region, a legacy network, and the proxy
// node 1 in the region, bridging the legacy network.
func meshKeys(t *testing.T, db *gorm.DB) meshKeysEnv {
	t.Helper()
	meshsecrettest.Use(t)
	features.SetVersion("5.0.13.dev.1")
	t.Cleanup(func() { features.SetVersion("") })
	require.NoError(t, db.AutoMigrate(model.MeshModels()...))
	ctx := context.Background()
	now := time.Date(2026, 11, 29, 8, 0, 0, 0, time.UTC)
	node := agentcontrol.AgentNode{Kind: agentcontrol.NodeKindProxy, ID: 1}
	region, err := meshregion.CreateRegion(ctx, db, meshregion.RegionInput{Code: "cn", Name: "cn", CIDR: "10.150.0.0/16", Enabled: true}, now)
	require.NoError(t, err)
	_, err = meshregion.AddNode(ctx, db, region.ID, node, false, now)
	require.NoError(t, err)
	legacy, err := meshregion.CreateLegacyNetwork(ctx, db, meshregion.LegacyInput{
		Code: "old", Name: "Old", Secret: meshLegacyKey, Cipher: "aes-gcm", CIDR: "10.126.0.0/16", ListenPort: 11011,
	}, now)
	require.NoError(t, err)
	// The node recorded a Linux system when it joined: a bridge needs a known
	// platform.
	require.NoError(t, db.Model(&model.Node{}).Where("id = ?", 1).Update("server_os", "linux/amd64").Error)
	_, err = meshregion.AddLegacyBridge(ctx, db, legacy.ID, meshregion.LegacyBridgeInput{Node: node.String(), Address: "10.126.0.5"}, now)
	require.NoError(t, err)
	return meshKeysEnv{db: db, node: node, region: region, legacy: legacy, now: now}
}

func (e meshKeysEnv) regionKey(t *testing.T) string {
	t.Helper()
	var row model.MeshRegion
	require.NoError(t, e.db.First(&row, e.region.ID).Error)
	key, err := meshsecret.Open(rootkey.LabelMeshRegionSecret, fmt.Sprintf("region:%d", row.ID), row.SecretSealed)
	require.NoError(t, err)
	require.NotEmpty(t, key)
	return key
}

// build builds and stores the node's desired configuration.
func (e meshKeysEnv) build(t *testing.T) (*DesiredConfig, model.KernelNodeDesiredConfig) {
	t.Helper()
	cfg, err := BuildDesiredConfig(e.db, e.node)
	require.NoError(t, err)
	row, _, err := StoreDesiredConfig(context.Background(), e.db, cfg, e.now)
	require.NoError(t, err)
	return cfg, row
}

func meshSecrets(t *testing.T, document []byte) map[string]string {
	t.Helper()
	var parsed struct {
		Mesh struct {
			Networks []struct {
				ID     string `json:"id"`
				Secret string `json:"secret"`
			} `json:"networks"`
		} `json:"mesh"`
	}
	require.NoError(t, json.Unmarshal(document, &parsed))
	secrets := map[string]string{}
	for _, network := range parsed.Mesh.Networks {
		secrets[network.ID] = network.Secret
	}
	return secrets
}

// The stored desired configuration holds references to the sealed keys, of
// a region and of a legacy bridge, and never the keys; the document sent to
// the node has the keys; the hash is the stored one, over the references.
func TestDesiredConfigNeverStoresMeshKeys(t *testing.T) {
	forEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		env := meshKeys(t, db)
		regionKey := env.regionKey(t)
		cfg, row := env.build(t)

		var table string
		require.NoError(t, db.Raw("SELECT config_json FROM v4_kernel_node_desired_config").Scan(&table).Error)
		for name, text := range map[string]string{
			"the table": table, "the stored row": row.ConfigJSON, "the built JSON": string(cfg.JSON), "the built document": fmt.Sprintf("%v", cfg.Document),
		} {
			assert.NotContains(t, text, regionKey, name)
			assert.NotContains(t, text, meshLegacyKey, name)
		}
		stored := meshSecrets(t, []byte(table))
		require.Len(t, stored, 2)
		assert.True(t, meshsecret.IsReference(stored["cn"]), stored["cn"])
		assert.True(t, meshsecret.IsReference(stored["old"]), stored["old"])
		kind, ref, blob, err := meshsecret.ParseReference(stored["old"])
		require.NoError(t, err)
		assert.Equal(t, meshsecret.KindLegacy, kind)
		assert.Equal(t, "old", ref)
		assert.Equal(t, env.legacy.SecretSealed, blob)
		sum := sha256.Sum256([]byte(table))
		assert.Equal(t, hex.EncodeToString(sum[:]), row.ConfigHash, "the hash covers the references")

		// The document sent to the node has the keys, in memory only.
		snapshot, err := ConfigSnapshotOf(row)
		require.NoError(t, err)
		sent := meshSecrets(t, snapshot.GetConfigJson())
		assert.Equal(t, regionKey, sent["cn"])
		assert.Equal(t, meshLegacyKey, sent["old"])
		assert.NotContains(t, string(snapshot.GetConfigJson()), meshsecret.ReferencePrefix)
		sentSum := sha256.Sum256(snapshot.GetConfigJson())
		assert.Equal(t, hex.EncodeToString(sentSum[:]), snapshot.GetConfigHash(), "the Agent is told the hash of the bytes it gets")
		assert.NotEqual(t, row.ConfigHash, snapshot.GetConfigHash(), "the stored hash covers the references")
		wire, err := WireHash(row)
		require.NoError(t, err)
		assert.Equal(t, snapshot.GetConfigHash(), wire)

		// The verdict takes the wire hash and refuses the stored one.
		report := func(hash string) *agentv1pb.ConfigStatus {
			return &agentv1pb.ConfigStatus{ConfigRevision: row.Revision, ConfigHash: hash, Applied: true}
		}
		assert.Equal(t, model.ConfigVerdictApplied, ConfigVerdict(row, true, report(wire)))
		assert.Equal(t, model.ConfigVerdictMismatch, ConfigVerdict(row, true, report(row.ConfigHash)))
		_, err = RecordConfigStatus(context.Background(), db, env.node, "s1", report(wire), env.now)
		require.NoError(t, err)
		applied, err := appliedDesired(context.Background(), db, env.node, row)
		require.NoError(t, err)
		assert.True(t, applied)
		var columns []string
		require.NoError(t, db.Raw("SELECT reported_hash || applied_hash FROM v4_kernel_node_config_status").Scan(&columns).Error)
		for _, key := range []string{regionKey, meshLegacyKey} {
			assert.NotContains(t, fmt.Sprint(columns), key)
		}
		// The columns hold the MAC of the wire hash, never the hash an Agent
		// reported: a hash of a document with the keys cannot be guessed
		// offline from them.
		status, found, err := LoadConfigStatus(context.Background(), db, env.node)
		require.NoError(t, err)
		require.True(t, found)
		assert.NotContains(t, fmt.Sprint(columns), wire)
		assert.True(t, strings.HasPrefix(status.ReportedHash, "h1:"), status.ReportedHash)
		assert.True(t, strings.HasPrefix(status.AppliedHash, "h1:"), status.AppliedHash)
		assert.True(t, StoredHashMatches(row, status.AppliedHash))
		assert.False(t, StoredHashMatches(row, wire), "the raw wire hash is not a stored hash")
		assert.False(t, StoredHashMatches(row, row.ConfigHash))
		// The wire hash is kept in memory per row; the answer is the same,
		// and a row whose key no longer opens is not answered from it.
		again, err := WireHash(row)
		require.NoError(t, err)
		assert.Equal(t, wire, again)
		meshsecrettest.Use(t, meshsecrettest.Other)
		_, err = WireHash(row)
		require.ErrorIs(t, err, ErrKeyUnavailable, "another root key: not the cached hash")
		assert.False(t, StoredHashMatches(row, status.AppliedHash))
		meshsecrettest.Use(t)
		var rowsText string
		require.NoError(t, db.Raw("SELECT config_json FROM v4_kernel_node_desired_config").Scan(&rowsText).Error)
		assert.NotContains(t, rowsText, regionKey)
		assert.NotContains(t, rowsText, meshLegacyKey)
		assert.Equal(t, row.Revision, snapshot.GetConfigRevision())
		assert.Equal(t, row.ConfigJSON, table, "sending changed no row")

		// Keys the node does not bridge or belong to are not in its document,
		// and nothing else of the document changed.
		withReferences := meshSecrets(t, []byte(row.ConfigJSON))
		assert.Len(t, withReferences, len(sent))
	})
}

// A new legacy network key, a rotated region key and a root key that seals
// again change the hash; nothing else does.
func TestDesiredConfigHashFollowsTheKeys(t *testing.T) {
	forEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		env := meshKeys(t, db)
		ctx := context.Background()
		_, first := env.build(t)
		_, same := env.build(t)
		assert.Equal(t, first.ConfigHash, same.ConfigHash, "the same keys, the same hash")
		assert.Equal(t, first.Revision, same.Revision)

		input := meshregion.LegacyInput{Code: "old", Name: "Old", Secret: "another-legacy-key", Cipher: "aes-gcm", CIDR: "10.126.0.0/16", ListenPort: 11011}
		_, err := meshregion.UpdateLegacyNetwork(ctx, db, env.legacy.ID, input, env.now)
		require.NoError(t, err)
		_, updated := env.build(t)
		assert.NotEqual(t, first.ConfigHash, updated.ConfigHash, "a new legacy key changes the hash")
		assert.Greater(t, updated.Revision, first.Revision)
		snapshot, err := ConfigSnapshotOf(updated)
		require.NoError(t, err)
		assert.Equal(t, "another-legacy-key", meshSecrets(t, snapshot.GetConfigJson())["old"])

		require.NoError(t, meshregion.RotateRegionSecret(ctx, db, env.region.ID, env.now))
		_, rotated := env.build(t)
		assert.NotEqual(t, updated.ConfigHash, rotated.ConfigHash, "a rotated region key changes the hash")
		snapshot, err = ConfigSnapshotOf(rotated)
		require.NoError(t, err)
		assert.Equal(t, env.regionKey(t), meshSecrets(t, snapshot.GetConfigJson())["cn"])

		// Sealing again under another root key changes the sealed values
		// and so the hash, and the keys sent stay the same.
		before := meshSecrets(t, snapshot.GetConfigJson())
		_, err = meshsecret.Reseal(ctx, db, meshsecrettest.KEK, meshsecrettest.Other)
		require.NoError(t, err)
		meshsecrettest.Use(t, meshsecrettest.Other)
		_, resealed := env.build(t)
		assert.NotEqual(t, rotated.ConfigHash, resealed.ConfigHash)
		snapshot, err = ConfigSnapshotOf(resealed)
		require.NoError(t, err)
		assert.Equal(t, before, meshSecrets(t, snapshot.GetConfigJson()))
	})
}

// A network whose key does not open (another root key, none, a corrupted
// reference) means no snapshot at all: not one without that network, which
// the Agent would retire for good. The error and the log hold no key. (This
// replaces the test that expected the network to be left out.)
func TestConfigSnapshotIsNotSentWhenAKeyDoesNotOpen(t *testing.T) {
	forEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		env := meshKeys(t, db)
		regionKey := env.regionKey(t)
		_, row := env.build(t)
		for _, kek := range []string{meshsecrettest.Other, ""} {
			meshsecrettest.Use(t, kek)
			snapshot, err := ConfigSnapshotOf(row)
			require.ErrorIs(t, err, ErrKeyUnavailable, kek)
			assert.Nil(t, snapshot)
			assert.NotContains(t, err.Error(), regionKey)
			assert.NotContains(t, err.Error(), meshLegacyKey)
			assert.NotContains(t, err.Error(), env.legacy.SecretSealed)
			_, err = WireHash(row)
			require.ErrorIs(t, err, ErrKeyUnavailable, "a document that cannot be prepared has no wire hash")
		}

		// One corrupted reference among openable ones is enough.
		meshsecrettest.Use(t)
		corrupted := row
		corrupted.ConfigJSON = strings.Replace(row.ConfigJSON, env.legacy.SecretSealed, "damaged", 1)
		require.NotEqual(t, row.ConfigJSON, corrupted.ConfigJSON)
		snapshot, err := ConfigSnapshotOf(corrupted)
		require.ErrorIs(t, err, ErrKeyUnavailable)
		assert.Nil(t, snapshot)
		assert.NotContains(t, err.Error(), "damaged")
		status := &agentv1pb.ConfigStatus{ConfigRevision: corrupted.Revision, ConfigHash: row.ConfigHash, Applied: true}
		assert.Equal(t, model.ConfigVerdictMismatch, ConfigVerdict(corrupted, true, status), "not applied")

		// A document that is not JSON is not sent, and the error says so
		// without quoting it.
		row.ConfigJSON = `{"secret": not json`
		_, err = ConfigSnapshotOf(row)
		require.Error(t, err)
		assert.NotContains(t, err.Error(), "not json")
	})
}

// A network key that cannot be unsealed holds the node's mesh configuration:
// no new desired row is stored and the old row stays as it was (revision,
// hash, document), whether the key is a legacy network's or a region's, for
// the refresh the stream uses and for node.sync.
func TestHeldMeshConfigurationKeepsTheStoredRow(t *testing.T) {
	forEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		env := meshKeys(t, db)
		ctx := context.Background()
		env.build(t)
		before, found, err := LoadDesiredConfig(ctx, db, env.node)
		require.NoError(t, err)
		require.True(t, found)

		for name, damage := range map[string]func(){
			"legacy": func() {
				require.NoError(t, db.Model(&model.MeshLegacyNetwork{}).Where("id = ?", env.legacy.ID).Update("secret_sealed", "damaged").Error)
			},
			"region": func() {
				require.NoError(t, db.Model(&model.MeshRegion{}).Where("id = ?", env.region.ID).Update("secret_sealed", "damaged").Error)
			},
		} {
			t.Run(name, func(t *testing.T) {
				var legacySealed, regionSealed string
				require.NoError(t, db.Raw("SELECT secret_sealed FROM v5_mesh_legacy_network WHERE id = ?", env.legacy.ID).Scan(&legacySealed).Error)
				require.NoError(t, db.Raw("SELECT secret_sealed FROM v5_mesh_region WHERE id = ?", env.region.ID).Scan(&regionSealed).Error)
				t.Cleanup(func() {
					require.NoError(t, db.Model(&model.MeshLegacyNetwork{}).Where("id = ?", env.legacy.ID).Update("secret_sealed", legacySealed).Error)
					require.NoError(t, db.Model(&model.MeshRegion{}).Where("id = ?", env.region.ID).Update("secret_sealed", regionSealed).Error)
				})
				damage()

				_, err := BuildDesiredConfig(db, env.node)
				require.ErrorIs(t, err, meshregion.ErrConfigHeld)
				assert.NotContains(t, err.Error(), "damaged")
				assert.NotContains(t, err.Error(), meshLegacyKey)

				_, changed, err := RefreshDesiredConfig(ctx, db, env.node, env.now.Add(time.Hour))
				require.ErrorIs(t, err, meshregion.ErrConfigHeld)
				assert.False(t, changed)
				_, err = SyncNode(ctx, db, nil, env.node, SyncNodeOptions{Force: true, Now: func() time.Time { return env.now.Add(time.Hour) }})
				require.ErrorIs(t, err, meshregion.ErrConfigHeld, "node.sync pushes nothing either")

				after, found, err := LoadDesiredConfig(ctx, db, env.node)
				require.NoError(t, err)
				require.True(t, found)
				assert.Equal(t, before, after, "the stored row, mesh section included, is untouched")
				assert.Equal(t, before.ConfigJSON, after.ConfigJSON, "byte for byte")
				assert.Equal(t, before.Revision, after.Revision)
				// A hold is never an empty list or a missing member: the
				// Agent would retire every legacy name, or stop all networks.
				assert.Len(t, meshSecrets(t, []byte(after.ConfigJSON)), 2)
				assert.NotContains(t, after.ConfigJSON, `"networks":[]`)
				assert.Contains(t, after.ConfigJSON, `"mesh":`)
				assert.Contains(t, after.ConfigJSON, `"id":"cn"`)
				assert.Contains(t, after.ConfigJSON, `"id":"old"`)
			})
		}
	})
}

// A node that would carry more than 256 route prefixes in a network holds its
// mesh configuration like a key that cannot be unsealed: no new desired row
// is stored and the old row stays as it was, byte for byte.
func TestRoutePrefixLimitKeepsTheStoredRow(t *testing.T) {
	forEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		env := meshKeys(t, db)
		ctx := context.Background()
		env.build(t)
		before, found, err := LoadDesiredConfig(ctx, db, env.node)
		require.NoError(t, err)
		require.True(t, found)

		payload := `{"networks":[],"instance_id":"2f6d7c1e-0b8a-4c55-9e0e-6a1f3b9d2c10"}`
		require.NoError(t, meshregion.RecordStatus(ctx, db, env.node, []byte(payload), env.now, env.now))
		// The legacy range is one prefix; 256 groups make 257.
		for i := range 256 {
			require.NoError(t, db.Create(&model.MeshHostGroup{
				Name: fmt.Sprintf("g%d", i), Segment: fmt.Sprintf("10.200.%d.0/24", i),
				GatewayRef: env.node.String(), CreatedAt: env.now, UpdatedAt: env.now,
			}).Error)
		}

		_, err = BuildDesiredConfig(db, env.node)
		require.ErrorIs(t, err, meshregion.ErrConfigHeld)
		_, changed, err := RefreshDesiredConfig(ctx, db, env.node, env.now.Add(time.Hour))
		require.ErrorIs(t, err, meshregion.ErrConfigHeld)
		assert.False(t, changed)
		_, err = SyncNode(ctx, db, nil, env.node, SyncNodeOptions{Force: true, Now: func() time.Time { return env.now.Add(time.Hour) }})
		require.ErrorIs(t, err, meshregion.ErrConfigHeld, "node.sync pushes nothing either")

		after, found, err := LoadDesiredConfig(ctx, db, env.node)
		require.NoError(t, err)
		require.True(t, found)
		assert.Equal(t, before, after, "the stored row is untouched")
		assert.Equal(t, before.ConfigJSON, after.ConfigJSON, "byte for byte")
		assert.Contains(t, after.ConfigJSON, `"id":"cn"`)

		// One group fewer is 256 prefixes: the configuration is built again.
		require.NoError(t, db.Delete(&model.MeshHostGroup{}, "name = ?", "g0").Error)
		_, err = BuildDesiredConfig(db, env.node)
		require.NoError(t, err)
	})
}

// A stored row that migration 0061 left with an orphan reference (a network
// that no longer exists) is held: it is never delivered, whatever the root
// key. The next rebuild replaces it from the database and ends the hold.
func TestOrphanReferenceHoldsTheRowUntilARebuild(t *testing.T) {
	forEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		env := meshKeys(t, db)
		ctx := context.Background()
		_, built := env.build(t)

		orphanRef := meshsecret.OrphanRef(env.node.String(), "zz")
		label, aad, err := meshsecret.LabelAndAAD(meshsecret.KindOrphan, orphanRef)
		require.NoError(t, err)
		sealed, err := meshsecret.Seal(label, aad, "gone-network-key-0004")
		require.NoError(t, err)
		held := `{"kind":"proxy","mesh":{"networks":[{"id":"zz","kind":"legacy","secret":"` + meshsecret.Reference(meshsecret.KindOrphan, orphanRef, sealed) + `"}]}}`
		sum := sha256.Sum256([]byte(held))
		require.NoError(t, db.Model(&model.KernelNodeDesiredConfig{}).Where("id = ?", built.ID).
			Updates(map[string]any{"config_json": held, "config_hash": hex.EncodeToString(sum[:])}).Error)

		var row model.KernelNodeDesiredConfig
		require.NoError(t, db.First(&row, built.ID).Error)
		assert.NotContains(t, row.ConfigJSON, "gone-network-key-0004")
		_, err = ConfigSnapshotOf(row)
		require.ErrorIs(t, err, ErrKeyUnavailable, "the node is held, no snapshot")
		_, err = WireHash(row)
		require.ErrorIs(t, err, ErrKeyUnavailable)

		// The next rebuild replaces the row from the database.
		after, changed, err := RefreshDesiredConfig(ctx, db, env.node, env.now)
		require.NoError(t, err)
		assert.True(t, changed)
		assert.Equal(t, row.Revision+1, after.Revision)
		assert.NotContains(t, after.ConfigJSON, meshsecret.KindOrphan+":")
		snapshot, err := ConfigSnapshotOf(after)
		require.NoError(t, err)
		assert.Equal(t, env.regionKey(t), meshSecrets(t, snapshot.GetConfigJson())["cn"])
	})
}

// With the Agent feature mesh_hold in the node's report, a network key that
// cannot be unsealed holds only the mesh member ({"hold": true}, no
// "networks"): the other sections are built and stored as usual, and the
// hash is that of the bytes delivered. Without it the whole configuration is
// held (no new row, no push). When the key opens again the mesh member is
// whole again.
func TestMeshHoldHoldsOnlyTheMeshMember(t *testing.T) {
	forEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		env := meshKeys(t, db)
		ctx := context.Background()
		env.build(t)
		// The row as the database answers it (a driver may give its times
		// another location), to compare with the row read again below.
		first, found, err := LoadDesiredConfig(ctx, db, env.node)
		require.NoError(t, err)
		require.True(t, found)
		regionKey := env.regionKey(t)
		var regionSealed string
		require.NoError(t, db.Raw("SELECT secret_sealed FROM v5_mesh_region WHERE id = ?", env.region.ID).Scan(&regionSealed).Error)
		require.NoError(t, db.Model(&model.MeshRegion{}).Where("id = ?", env.region.ID).Update("secret_sealed", "damaged").Error)
		require.NoError(t, db.Model(&model.NodeProtocol{}).Where("id = ?", 5).Update("port", 8443).Error)

		// No mesh_hold: the whole node is held, and the stored row is
		// byte-identical, the port change included.
		report := func(features string) {
			payload := `{"features":` + features + `,"platform":"linux","networks":[{"id":"cn","running":true}]}`
			require.NoError(t, meshregion.RecordStatus(ctx, db, env.node, []byte(payload), env.now, env.now))
		}
		report(`["mesh","mesh_native_keys"]`)
		_, _, err = RefreshDesiredConfig(ctx, db, env.node, env.now)
		require.ErrorIs(t, err, meshregion.ErrConfigHeld)
		unchanged, found, err := LoadDesiredConfig(ctx, db, env.node)
		require.NoError(t, err)
		require.True(t, found)
		assert.Equal(t, first, unchanged)
		assert.NotContains(t, unchanged.ConfigJSON, "8443")

		// With mesh_hold: the other sections follow, the mesh member is the
		// hold form, and it never has "networks" (not even an empty list).
		report(`["mesh","mesh_native_keys","mesh_hold"]`)
		held, changed, err := RefreshDesiredConfig(ctx, db, env.node, env.now)
		require.NoError(t, err)
		assert.True(t, changed)
		assert.Equal(t, first.Revision+1, held.Revision)
		assert.Contains(t, held.ConfigJSON, "8443", "the other sections are built and stored")
		var document struct {
			Mesh map[string]json.RawMessage `json:"mesh"`
		}
		require.NoError(t, json.Unmarshal([]byte(held.ConfigJSON), &document))
		assert.JSONEq(t, "true", string(document.Mesh["hold"]))
		assert.Contains(t, document.Mesh, "region")
		assert.NotContains(t, document.Mesh, "networks")
		assert.NotContains(t, held.ConfigJSON, `"networks":[]`)
		for _, secret := range []string{regionKey, meshLegacyKey, regionSealed} {
			assert.NotContains(t, held.ConfigJSON, secret)
		}
		// The hash is that of the bytes delivered.
		snapshot, err := ConfigSnapshotOf(held)
		require.NoError(t, err)
		assert.Equal(t, held.ConfigJSON, string(snapshot.GetConfigJson()))
		assert.Equal(t, documentHash(held.ConfigJSON), snapshot.GetConfigHash())
		assert.Equal(t, held.ConfigHash, snapshot.GetConfigHash())
		// An unchanged hold is not written again.
		again, changed, err := RefreshDesiredConfig(ctx, db, env.node, env.now)
		require.NoError(t, err)
		assert.False(t, changed)
		assert.Equal(t, held.Revision, again.Revision)

		// The hold ends when the key opens: the mesh member is whole again.
		require.NoError(t, db.Model(&model.MeshRegion{}).Where("id = ?", env.region.ID).Update("secret_sealed", regionSealed).Error)
		recovered, changed, err := RefreshDesiredConfig(ctx, db, env.node, env.now)
		require.NoError(t, err)
		assert.True(t, changed)
		assert.Equal(t, held.Revision+1, recovered.Revision)
		assert.NotContains(t, recovered.ConfigJSON, `"hold"`)
		assert.Len(t, meshSecrets(t, []byte(recovered.ConfigJSON)), 2)
		snapshot, err = ConfigSnapshotOf(recovered)
		require.NoError(t, err)
		assert.Equal(t, regionKey, meshSecrets(t, snapshot.GetConfigJson())["cn"])
	})
}

// A bridge node that turns out not to run Linux keeps the legacy item it was
// given: the item in the rebuilt document is the stored one, byte for byte,
// and the item is never replaced by an empty or partial network list (the
// Agent would retire it). The node no longer forwards, so its region network
// stops advertising the legacy range. A node that never had the item does
// not get it.
func TestDesiredConfigKeepsADeliveredLegacyItemOnANonLinuxNode(t *testing.T) {
	forEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		env := meshKeys(t, db)
		cfg, stored := env.build(t)
		assert.Contains(t, string(cfg.JSON), `"kind":"legacy"`)
		assert.Contains(t, string(meshNetworkItems(t, cfg.JSON)["cn"]), `"10.126.0.0/16"`)

		// The record and the report now say Windows.
		require.NoError(t, db.Model(&model.Node{}).Where("id = ?", 1).Update("server_os", "windows/amd64").Error)
		again, err := BuildDesiredConfig(db, env.node)
		require.NoError(t, err)
		assert.Equal(t, withoutAdvertise(t, string(meshNetworkItems(t, cfg.JSON)["old"])), withoutAdvertise(t, string(meshNetworkItems(t, again.JSON)["old"])))
		assert.Contains(t, string(meshNetworkItems(t, again.JSON)["old"]), `"advertise":[]`, "it forwards nothing, so it advertises nothing")
		assert.NotContains(t, string(meshNetworkItems(t, again.JSON)["cn"]), `"10.126.0.0/16"`)
		next, changed, err := StoreDesiredConfig(context.Background(), db, again, env.now)
		require.NoError(t, err)
		assert.True(t, changed)
		assert.Equal(t, stored.Revision+1, next.Revision)
		assert.Equal(t, []string{"cn", "old"}, meshNetworkIDs(t, []byte(next.ConfigJSON)))

		// The same node, with no stored item, is not given it.
		require.NoError(t, db.Where("node_id = ?", 1).Delete(&model.KernelNodeDesiredConfig{}).Error)
		fresh, err := BuildDesiredConfig(db, env.node)
		require.NoError(t, err)
		assert.Equal(t, []string{"cn"}, meshNetworkIDs(t, fresh.JSON))
		assert.NotContains(t, string(fresh.JSON), meshLegacyKey)
	})
}

// meshNetworkItems answers the networks of the member mesh of document, by id,
// each as it is written in it.
func meshNetworkItems(t *testing.T, document []byte) map[string]json.RawMessage {
	t.Helper()
	var parsed struct {
		Mesh struct {
			Networks []json.RawMessage `json:"networks"`
		} `json:"mesh"`
	}
	require.NoError(t, json.Unmarshal(document, &parsed))
	items := map[string]json.RawMessage{}
	for _, raw := range parsed.Mesh.Networks {
		var head struct {
			ID string `json:"id"`
		}
		require.NoError(t, json.Unmarshal(raw, &head))
		items[head.ID] = raw
	}
	return items
}

func meshNetworkIDs(t *testing.T, document []byte) []string {
	t.Helper()
	ids := []string{}
	for id := range meshSecrets(t, document) {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// meshOf answers the member "mesh" of a desired configuration document as it
// is written, false when there is none.
func meshOf(t *testing.T, document []byte) (json.RawMessage, bool) {
	t.Helper()
	var parts map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(document, &parts))
	mesh, ok := parts[meshregion.Member]
	return mesh, ok
}

// A node held for a registered local legacy network is not given a new mesh
// member: whatever changes in the region settings, the rebuilt document has
// the mesh section of the stored one byte for byte (so nothing of the mesh is
// pushed), and the other members still follow their rows. It is never given
// an empty "networks" list or a document without the member it had. The hold
// ends when its Agent reports mesh_legacy_keep.
func TestDesiredConfigOfANodeHeldForALocalLegacyNetwork(t *testing.T) {
	forEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		env := meshKeys(t, db)
		ctx := context.Background()
		cfg, stored := env.build(t)
		storedMesh, ok := meshOf(t, cfg.JSON)
		require.True(t, ok)

		_, err := meshregion.AddLocalLegacy(ctx, db, env.node.String(), "Other", env.now)
		require.NoError(t, err)
		_, err = meshregion.SaveSettings(ctx, db, meshregion.SettingsInput{NameSuffix: "changed.internal", HostGroupSupernet: "10.127.0.0/16", HostGroupPrefix: 24, ReservedRanges: []string{}}, env.now)
		require.NoError(t, err)

		// Held: the document is the stored one, and storing it again changes
		// nothing, so there is no snapshot to push.
		again, err := BuildDesiredConfig(db, env.node)
		require.NoError(t, err)
		assert.Equal(t, string(cfg.JSON), string(again.JSON))
		assert.Equal(t, cfg.Hash, again.Hash)
		next, changed, err := StoreDesiredConfig(ctx, db, again, env.now)
		require.NoError(t, err)
		assert.False(t, changed)
		assert.Equal(t, stored.Revision, next.Revision)
		assert.NotContains(t, string(again.JSON), `"networks":[]`)

		// Another member changes: the document follows, the mesh section does
		// not.
		require.NoError(t, db.Model(&model.Node{}).Where("id = ?", 1).Update("name", "renamed").Error)
		renamed, err := BuildDesiredConfig(db, env.node)
		require.NoError(t, err)
		assert.NotEqual(t, cfg.Hash, renamed.Hash)
		renamedMesh, ok := meshOf(t, renamed.JSON)
		require.True(t, ok)
		assert.Equal(t, string(storedMesh), string(renamedMesh))
		next, changed, err = StoreDesiredConfig(ctx, db, renamed, env.now)
		require.NoError(t, err)
		assert.True(t, changed)
		delivered, err := DeliveredDocument(next.ConfigJSON)
		require.NoError(t, err)
		deliveredBefore, err := DeliveredDocument(stored.ConfigJSON)
		require.NoError(t, err)
		sentMesh, _ := meshOf(t, []byte(delivered))
		sentBefore, _ := meshOf(t, []byte(deliveredBefore))
		assert.Equal(t, string(sentBefore), string(sentMesh), "what the Agent is sent of the mesh does not change")

		// Not held, the same rows make another member.
		require.NoError(t, db.Where("1 = 1").Delete(&model.MeshNodeLocalLegacy{}).Error)
		free, err := BuildDesiredConfig(db, env.node)
		require.NoError(t, err)
		freeMesh, _ := meshOf(t, free.JSON)
		assert.NotEqual(t, string(storedMesh), string(freeMesh))

		// Held again; the capability ends the hold.
		_, err = meshregion.AddLocalLegacy(ctx, db, env.node.String(), "Other", env.now)
		require.NoError(t, err)
		again, err = BuildDesiredConfig(db, env.node)
		require.NoError(t, err)
		heldMesh, _ := meshOf(t, again.JSON)
		assert.Equal(t, string(storedMesh), string(heldMesh))
		require.NoError(t, db.Save(&model.MeshStatus{NodeRef: env.node.String(), Payload: `{"platform":"linux","features":["mesh_legacy_keep"],"networks":[]}`, ObservedAt: env.now, ReceivedAt: env.now}).Error)
		built, err := BuildDesiredConfig(db, env.node)
		require.NoError(t, err)
		builtMesh, _ := meshOf(t, built.JSON)
		assert.NotEqual(t, string(storedMesh), string(builtMesh))
		assert.Equal(t, []string{"cn", "old"}, meshNetworkIDs(t, built.JSON))
	})
}

// A registered node that never had a mesh section and never reported
// features gets only the waiting member, to learn its features; after a
// report without mesh_legacy_keep it gets no mesh member at all; after one
// with it, the normal member.
func TestDesiredConfigOfAHeldNodeThatNeverHadMesh(t *testing.T) {
	forEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		env := meshKeys(t, db)
		ctx := context.Background()
		_, err := meshregion.AddLocalLegacy(ctx, db, env.node.String(), "Other", env.now)
		require.NoError(t, err)

		first, err := BuildDesiredConfig(db, env.node)
		require.NoError(t, err)
		member, ok := meshOf(t, first.JSON)
		require.True(t, ok)
		var parsed struct {
			Networks []json.RawMessage `json:"networks"`
			Region   map[string]any    `json:"region"`
			Hold     bool              `json:"hold"`
		}
		require.NoError(t, json.Unmarshal(member, &parsed))
		assert.NotNil(t, parsed.Networks)
		assert.Empty(t, parsed.Networks)
		assert.NotNil(t, parsed.Region)
		assert.False(t, parsed.Hold)
		assert.NotContains(t, string(first.JSON), meshLegacyKey)
		_, _, err = StoreDesiredConfig(ctx, db, first, env.now)
		require.NoError(t, err)

		// Features, no capability: the member stays as it was stored.
		require.NoError(t, db.Save(&model.MeshStatus{NodeRef: env.node.String(), Payload: `{"platform":"linux","features":["mesh_region_probe"],"networks":[]}`, ObservedAt: env.now, ReceivedAt: env.now}).Error)
		held, err := BuildDesiredConfig(db, env.node)
		require.NoError(t, err)
		heldMesh, ok := meshOf(t, held.JSON)
		require.True(t, ok)
		assert.Equal(t, string(member), string(heldMesh))

		// No stored configuration at all and features without the capability:
		// no mesh member is made.
		require.NoError(t, db.Where("node_id = ?", 1).Delete(&model.KernelNodeDesiredConfig{}).Error)
		none, err := BuildDesiredConfig(db, env.node)
		require.NoError(t, err)
		_, ok = meshOf(t, none.JSON)
		assert.False(t, ok)

		require.NoError(t, db.Save(&model.MeshStatus{NodeRef: env.node.String(), Payload: `{"platform":"linux","features":["mesh_region_probe","mesh_legacy_keep"],"networks":[]}`, ObservedAt: env.now, ReceivedAt: env.now}).Error)
		built, err := BuildDesiredConfig(db, env.node)
		require.NoError(t, err)
		assert.Equal(t, []string{"cn", "old"}, meshNetworkIDs(t, built.JSON))
	})
}

// withoutAdvertise answers a network item with its subnets.advertise empty,
// re-encoded: a bridge node that does not forward keeps its legacy item
// with nothing else changed but no range advertised.
func withoutAdvertise(t *testing.T, item string) string {
	t.Helper()
	var parsed map[string]any
	require.NoError(t, json.Unmarshal([]byte(item), &parsed))
	if subnets, ok := parsed["subnets"].(map[string]any); ok {
		subnets["advertise"] = []any{}
	}
	encoded, err := json.Marshal(parsed)
	require.NoError(t, err)
	return string(encoded)
}
