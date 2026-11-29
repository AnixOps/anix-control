package migrations_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/AnixOps/anix-control/v5/internal/database/migrations"
	"github.com/AnixOps/anix-control/v5/internal/meshsecret"
	"github.com/AnixOps/anix-control/v5/internal/meshsecret/meshsecrettest"
	"github.com/AnixOps/anix-control/v5/internal/rootkey"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

const (
	aadCNKey     = "aad-region-key-cn-0001"
	aadEUKey     = "aad-region-key-eu-0002"
	aadLegacyKey = "aad-legacy-key-old-0003"
	aadOrphanKey = "aad-orphan-key-zz-0004"
)

// aadBefore migrates db through 0061 and gives it what a database of the
// release before 0062 held: region keys, a legacy key and an orphan key
// sealed with the additional data of that release (the eu key already in the
// new form), the desired configurations that refer to them, and the hashes
// two Agents reported as they came.
func aadBefore(t *testing.T, db *gorm.DB) (history []migrations.Step, at int) {
	t.Helper()
	ctx := context.Background()
	history = steps(t)
	at = stepIndex(t, history, "0062_mesh_secret_aad")
	_, err := migrations.RunSteps(ctx, db, history[:at], migrateOptions())
	require.NoError(t, err)
	kek := meshsecrettest.KEK
	var ids []struct {
		ID   uint64
		Code string
	}
	require.NoError(t, db.Raw(`SELECT id, code FROM v5_mesh_region ORDER BY id`).Scan(&ids).Error)
	regionID := map[string]string{}
	for _, row := range ids {
		regionID[row.Code] = itoa(row.ID)
	}
	cnOld := meshsecrettest.SealOldAAD(t, kek, rootkey.LabelMeshRegionSecret, "region:"+regionID["cn"], aadCNKey)
	euNew, err := meshsecret.Seal(rootkey.LabelMeshRegionSecret, "region:"+regionID["eu"], aadEUKey)
	require.NoError(t, err)
	legacyOld := meshsecrettest.SealOldAAD(t, kek, rootkey.LabelMeshLegacySecret, "legacy:old", aadLegacyKey)
	exec(t, db,
		`UPDATE v5_mesh_region SET secret_sealed = '`+cnOld+`' WHERE code = 'cn'`,
		`UPDATE v5_mesh_region SET secret_sealed = '`+euNew+`' WHERE code = 'eu'`)
	now := time.Date(2026, 11, 29, 8, 0, 0, 0, time.UTC)
	require.NoError(t, db.Exec(`INSERT INTO v5_mesh_legacy_network (code, name, secret_sealed, secure_mode, cipher, cidr, subnets, peers, listen_port, created_at, updated_at)
		VALUES ('old', 'Old', ?, false, 'aes-gcm', '10.126.0.0/16', '', '', 11011, ?, ?)`, legacyOld, now, now).Error)

	orphanRef := meshsecret.OrphanRef("proxy-1", "zz")
	orphanLabel, orphanAAD, err := meshsecret.LabelAndAAD(meshsecret.KindOrphan, orphanRef)
	require.NoError(t, err)
	orphanOld := meshsecrettest.SealOldAAD(t, kek, orphanLabel, orphanAAD, aadOrphanKey)
	document, err := json.Marshal(map[string]any{"kind": "proxy", "mesh": map[string]any{"networks": []map[string]any{
		{"id": "cn", "kind": "managed", "secret": meshsecret.Reference(meshsecret.KindRegion, regionID["cn"], cnOld)},
		{"id": "old", "kind": "legacy", "secret": meshsecret.Reference(meshsecret.KindLegacy, "old", legacyOld)},
		{"id": "zz", "kind": "legacy", "secret": meshsecret.Reference(meshsecret.KindOrphan, orphanRef, orphanOld)},
	}}})
	require.NoError(t, err)
	for id, text := range map[int]string{1: string(document), 2: meshSecretsDocumentWithoutKeys(protocolSecret)} {
		sum := sha256.Sum256([]byte(text))
		require.NoError(t, db.Exec(`INSERT INTO v4_kernel_node_desired_config (node_kind, node_id, revision, config_hash, format, config_json, excluded_protocols, built_at, created_at, updated_at)
			VALUES ('proxy', ?, 7, ?, 'anixops.nodeconfig/v1', ?, 0, ?, ?, ?)`, id, hex.EncodeToString(sum[:]), text, now, now, now).Error)
	}
	for id, hashes := range map[int][2]string{1: {strings.Repeat("a", 64), strings.Repeat("b", 64)}, 2: {strings.Repeat("c", 64), ""}} {
		require.NoError(t, db.Exec(`INSERT INTO v4_kernel_node_config_status (node_kind, node_id, session_id, reported_revision, reported_hash, reported_applied, reported_error, verdict, reported_at, applied_revision, applied_hash, created_at, updated_at)
			VALUES ('proxy', ?, 's', 7, ?, false, '', 'mismatch', ?, 0, ?, ?, ?)`, id, hashes[0], now, hashes[1], now, now).Error)
	}
	return history, at
}

type aadState struct {
	Regions []struct {
		ID           uint64
		Code         string
		SecretSealed string
	}
	Legacy   string
	Desired  map[int]desiredRow
	Statuses map[int][2]string
}

func readAAD(t *testing.T, db *gorm.DB) aadState {
	t.Helper()
	var state aadState
	require.NoError(t, db.Raw(`SELECT id, code, secret_sealed FROM v5_mesh_region ORDER BY id`).Scan(&state.Regions).Error)
	require.NoError(t, db.Raw(`SELECT secret_sealed FROM v5_mesh_legacy_network WHERE code = 'old'`).Scan(&state.Legacy).Error)
	state.Desired = readMesh(t, db, false).Desired
	var statuses []struct {
		NodeID       int
		ReportedHash string
		AppliedHash  string
	}
	// The casts keep the result type the same before and after 0062 widens
	// the columns: PostgreSQL refuses a cached plan whose result type
	// changed.
	require.NoError(t, db.Raw(`SELECT node_id, CAST(reported_hash AS TEXT) AS reported_hash, CAST(applied_hash AS TEXT) AS applied_hash
		FROM v4_kernel_node_config_status ORDER BY node_id`).Scan(&statuses).Error)
	state.Statuses = map[int][2]string{}
	for _, row := range statuses {
		state.Statuses[row.NodeID] = [2]string{row.ReportedHash, row.AppliedHash}
	}
	return state
}

// 0062_mesh_secret_aad seals every key again with the additional data of the
// new form (version and kek_id), gives the stored desired configurations the
// new sealed values (hash and revision follow), checks each new value by
// opening it, and stores the reported hashes as their MAC. A second run
// changes nothing.
func TestMeshSecretAADStepResealsAndConvertsHashes(t *testing.T) {
	forEachDialect(t, func(t *testing.T, open opener) {
		meshsecrettest.Use(t)
		ctx := context.Background()
		db := open(t)
		history, at := aadBefore(t, db)
		before := readAAD(t, db)
		_, err := migrations.RunSteps(ctx, db, history[:at+1], migrateOptions())
		require.NoError(t, err)
		after := readAAD(t, db)

		secrets := map[string]string{"cn": aadCNKey, "eu": aadEUKey}
		blobs := map[string]string{}
		for _, row := range after.Regions {
			want, ok := secrets[row.Code]
			if !ok {
				assert.Empty(t, row.SecretSealed, row.Code)
				continue
			}
			aad := "region:" + itoa(row.ID)
			opened, err := meshsecret.Open(rootkey.LabelMeshRegionSecret, aad, row.SecretSealed)
			require.NoError(t, err, row.Code)
			assert.Equal(t, want, opened, row.Code)
			_, err = meshsecret.OpenOldAAD(meshsecrettest.KEK, rootkey.LabelMeshRegionSecret, aad, row.SecretSealed)
			require.Error(t, err, "%s: the old form no longer opens", row.Code)
			blobs[row.Code] = row.SecretSealed
		}
		for _, row := range before.Regions {
			if row.Code == "eu" {
				for _, now := range after.Regions {
					if now.Code == "eu" {
						assert.Equal(t, row.SecretSealed, now.SecretSealed, "a value already in the new form is kept")
					}
				}
			}
		}
		opened, err := meshsecret.Open(rootkey.LabelMeshLegacySecret, "legacy:old", after.Legacy)
		require.NoError(t, err)
		assert.Equal(t, aadLegacyKey, opened)

		// The desired configuration refers to the new values; hash and
		// revision follow; a configuration without keys is untouched.
		first := after.Desired[1]
		var cnID uint64
		for _, row := range after.Regions {
			if row.Code == "cn" {
				cnID = row.ID
			}
		}
		assert.Contains(t, first.ConfigJSON, meshsecret.Reference(meshsecret.KindRegion, itoa(cnID), blobs["cn"]))
		assert.Contains(t, first.ConfigJSON, meshsecret.Reference(meshsecret.KindLegacy, "old", after.Legacy))
		assert.Equal(t, uint64(8), first.Revision)
		sum := sha256.Sum256([]byte(first.ConfigJSON))
		assert.Equal(t, hex.EncodeToString(sum[:]), first.ConfigHash)
		assert.Equal(t, before.Desired[2], after.Desired[2])
		var document struct {
			Mesh struct {
				Networks []struct{ ID, Secret string } `json:"networks"`
			} `json:"mesh"`
		}
		require.NoError(t, json.Unmarshal([]byte(first.ConfigJSON), &document))
		require.Len(t, document.Mesh.Networks, 3)
		_, ref, blob, err := meshsecret.ParseReference(document.Mesh.Networks[2].Secret)
		require.NoError(t, err)
		label, aad, err := meshsecret.LabelAndAAD(meshsecret.KindOrphan, ref)
		require.NoError(t, err)
		opened, err = meshsecret.Open(label, aad, blob)
		require.NoError(t, err, "the orphan key is sealed again too")
		assert.Equal(t, aadOrphanKey, opened)
		for _, plain := range []string{aadCNKey, aadEUKey, aadLegacyKey, aadOrphanKey} {
			assert.NotContains(t, first.ConfigJSON, plain)
		}

		// The hashes are stored as their MAC; an empty one stays empty.
		key, err := rootkey.ParseKEK(meshsecrettest.KEK)
		require.NoError(t, err)
		assert.Equal(t, [2]string{key.ConfigHashMAC(strings.Repeat("a", 64)), key.ConfigHashMAC(strings.Repeat("b", 64))}, after.Statuses[1])
		assert.Equal(t, [2]string{key.ConfigHashMAC(strings.Repeat("c", 64)), ""}, after.Statuses[2])
		assert.True(t, strings.HasPrefix(after.Statuses[1][0], "h1:"))

		// A second run finds nothing to do.
		require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
			return migrations.RewriteMeshSecretsAAD(ctx, tx, dialectName(db))
		}))
		assert.Equal(t, after, readAAD(t, db), "idempotent")
		// Without the root key it cannot tell a value already in the new
		// form from one to convert (only opening it tells), so it refuses
		// and changes nothing.
		meshsecrettest.Use(t, "")
		err = db.Transaction(func(tx *gorm.DB) error {
			return migrations.RewriteMeshSecretsAAD(ctx, tx, dialectName(db))
		})
		require.Error(t, err)
		for _, plain := range []string{aadCNKey, aadEUKey, aadLegacyKey, aadOrphanKey} {
			assert.NotContains(t, err.Error(), plain)
		}
		assert.Equal(t, after, readAAD(t, db), "unchanged")
	})
}

// With a value to convert, a missing root key fails the step with a message
// that holds no key, and everything stays as it was; with nothing to
// convert it needs none; a sealed value of another root key is left as it is.
func TestMeshSecretAADStepNeedsTheRootKeyOnlyToConvert(t *testing.T) {
	for name, kek := range map[string]string{"no key": "", "invalid key": "not a key"} {
		t.Run(name, func(t *testing.T) {
			forEachDialect(t, func(t *testing.T, open opener) {
				meshsecrettest.Use(t)
				db := open(t)
				history, at := aadBefore(t, db)
				before := readAAD(t, db)
				meshsecrettest.Use(t, kek)
				_, err := migrations.RunSteps(context.Background(), db, history[:at+1], migrateOptions())
				require.Error(t, err)
				assert.Contains(t, err.Error(), "root key")
				for _, plain := range []string{aadCNKey, aadEUKey, aadLegacyKey, aadOrphanKey} {
					assert.NotContains(t, err.Error(), plain)
				}
				assert.Equal(t, before, readAAD(t, db), "the step rolled back")
			})
		})
	}

	t.Run("nothing to convert", func(t *testing.T) {
		forEachDialect(t, func(t *testing.T, open opener) {
			meshsecrettest.Use(t, "")
			db := open(t)
			_, err := migrations.RunSteps(context.Background(), db, steps(t), migrateOptions())
			require.NoError(t, err)
		})
	})

	t.Run("a value of another root key", func(t *testing.T) {
		forEachDialect(t, func(t *testing.T, open opener) {
			meshsecrettest.Use(t)
			db := open(t)
			history, at := aadBefore(t, db)
			stranger := meshsecrettest.SealOldAAD(t, meshsecrettest.Other, rootkey.LabelMeshLegacySecret, "legacy:old", aadLegacyKey)
			exec(t, db, `UPDATE v5_mesh_legacy_network SET secret_sealed = '`+stranger+`' WHERE code = 'old'`)
			_, err := migrations.RunSteps(context.Background(), db, history[:at+1], migrateOptions())
			require.NoError(t, err, "the panel still starts: the network stays held")
			assert.Equal(t, stranger, readAAD(t, db).Legacy)
		})
	})
}
