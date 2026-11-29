package migrations_test

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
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
	cnKey     = "region-plain-key-cn-0001"
	euKey     = "region-plain-key-eu-0003"
	legacyKey = "legacy-plain-key-old-0002"
	goneKey   = "gone-plain-key-0004"
	// protocolSecret is a protocol's "secret", which is not a mesh key. It
	// must not contain any key above, or the no-plaintext check below would
	// flag the untouched document.
	protocolSecret = "protocol-credential-0005"
)

// oldLegacyForm is a legacy network key as 0059 stored it: AES-256-GCM,
// no prefix.
func oldLegacyForm(t *testing.T, kek, code, secret string) string {
	t.Helper()
	key, err := rootkey.ParseKEK(kek)
	require.NoError(t, err)
	block, err := aes.NewCipher(key.Derive(rootkey.LabelMeshLegacySecret))
	require.NoError(t, err)
	aead, err := cipher.NewGCM(block)
	require.NoError(t, err)
	nonce := make([]byte, aead.NonceSize())
	_, err = rand.Read(nonce)
	require.NoError(t, err)
	return base64.StdEncoding.EncodeToString(aead.Seal(nonce, nonce, []byte(secret), []byte("legacy:"+code)))
}

// meshSecretsBefore migrates db to 0060 and gives it what a database of the
// previous release held: the seeded regions with the keys of cn (1) and eu
// (3) in plaintext, a legacy network with an old form key, and the desired
// configurations of two nodes, the first holding the keys in plaintext.
func meshSecretsBefore(t *testing.T, db *gorm.DB, legacySealed string) (history []migrations.Step, at int) {
	t.Helper()
	ctx := context.Background()
	history = steps(t)
	at = stepIndex(t, history, "0061_mesh_secret_sealing")
	_, err := migrations.RunSteps(ctx, db, history[:at], migrateOptions())
	require.NoError(t, err)
	exec(t, db,
		`UPDATE v5_mesh_region SET secret = '`+cnKey+`' WHERE code = 'cn'`,
		`UPDATE v5_mesh_region SET secret = '`+euKey+`' WHERE code = 'eu'`)
	now := time.Date(2026, 11, 29, 8, 0, 0, 0, time.UTC)
	require.NoError(t, db.Exec(`INSERT INTO v5_mesh_legacy_network (code, name, secret_sealed, secure_mode, cipher, cidr, subnets, peers, listen_port, created_at, updated_at)
		VALUES ('old', 'Old', ?, false, 'aes-gcm', '10.126.0.0/16', '', '', 11011, ?, ?)`, legacySealed, now, now).Error)
	networks := []map[string]any{
		{"id": "cn", "kind": "managed", "secret": cnKey, "address": "10.150.0.1/16"},
		{"id": "old", "kind": "legacy", "secret": legacyKey, "address": "10.126.0.5/16"},
	}
	withKeys, err := json.Marshal(map[string]any{"kind": "proxy", "mesh": map[string]any{"networks": networks, "region": map[string]any{"current": "cn"}}})
	require.NoError(t, err)
	without := meshSecretsDocumentWithoutKeys(protocolSecret)
	for id, document := range map[int]string{1: string(withKeys), 2: without} {
		sum := sha256.Sum256([]byte(document))
		require.NoError(t, db.Exec(`INSERT INTO v4_kernel_node_desired_config (node_kind, node_id, revision, config_hash, format, config_json, excluded_protocols, built_at, created_at, updated_at)
			VALUES ('proxy', ?, 7, ?, 'anixops.nodeconfig/v1', ?, 0, ?, ?, ?)`, id, hex.EncodeToString(sum[:]), document, now, now, now).Error)
	}
	return history, at
}

type meshRows struct {
	Regions []struct {
		ID           uint64
		Code         string
		Secret       string
		SecretSealed string
	}
	Legacy       string
	Desired      map[int]desiredRow
	DesiredTable string
}

type desiredRow struct {
	Revision   uint64
	ConfigHash string
	ConfigJSON string
}

func readMesh(t *testing.T, db *gorm.DB, withSealed bool) meshRows {
	t.Helper()
	var rows meshRows
	query := `SELECT id, code, secret, '' AS secret_sealed FROM v5_mesh_region ORDER BY id`
	if withSealed {
		query = `SELECT id, code, secret, secret_sealed FROM v5_mesh_region ORDER BY id`
	}
	require.NoError(t, db.Raw(query).Scan(&rows.Regions).Error)
	require.NoError(t, db.Raw(`SELECT secret_sealed FROM v5_mesh_legacy_network WHERE code = 'old'`).Scan(&rows.Legacy).Error)
	var desired []struct {
		NodeID     int
		Revision   uint64
		ConfigHash string
		ConfigJSON string
	}
	require.NoError(t, db.Raw(`SELECT node_id, revision, config_hash, config_json FROM v4_kernel_node_desired_config ORDER BY node_id`).Scan(&desired).Error)
	rows.Desired = map[int]desiredRow{}
	for _, row := range desired {
		rows.Desired[row.NodeID] = desiredRow{Revision: row.Revision, ConfigHash: row.ConfigHash, ConfigJSON: row.ConfigJSON}
		rows.DesiredTable += row.ConfigJSON + "\n"
	}
	return rows
}

func regionByCode(rows meshRows, code string) (id uint64, secret, sealed string) {
	for _, row := range rows.Regions {
		if row.Code == code {
			return row.ID, row.Secret, row.SecretSealed
		}
	}
	return 0, "", ""
}

// 0061_mesh_secret_sealing seals the plaintext region keys, writes the
// legacy keys in the v1 form, replaces the keys in the stored desired
// configurations with references, and a second run changes nothing.
func TestMeshSecretSealingStepSealsEverything(t *testing.T) {
	forEachDialect(t, func(t *testing.T, open opener) {
		meshsecrettest.Use(t)
		ctx := context.Background()
		db := open(t)
		history, at := meshSecretsBefore(t, db, oldLegacyForm(t, meshsecrettest.KEK, "old", legacyKey))
		_, err := migrations.RunSteps(ctx, db, history[:at+1], migrateOptions())
		require.NoError(t, err)
		after := readMesh(t, db, true)

		// The regions: sealed with the row id, the old column emptied; a
		// region without a key stays without one.
		for code, want := range map[string]string{"cn": cnKey, "eu": euKey, "apac": "", "na": ""} {
			id, secret, sealed := regionByCode(after, code)
			assert.Empty(t, secret, code)
			if want == "" {
				assert.Empty(t, sealed, code)
				continue
			}
			assert.True(t, strings.HasPrefix(sealed, "v1:"+keyID(t)+":"), code)
			opened, err := meshsecret.Open(rootkey.LabelMeshRegionSecret, "region:"+itoa(id), sealed)
			require.NoError(t, err, code)
			assert.Equal(t, want, opened, code)
			// The additional data binds the value to its row.
			_, err = meshsecret.Open(rootkey.LabelMeshRegionSecret, "region:"+itoa(id+10), sealed)
			require.Error(t, err, code)
		}

		// The legacy key: the v1 form, the same additional data, the same key.
		assert.True(t, meshsecret.IsSealed(after.Legacy))
		opened, err := meshsecret.Open(rootkey.LabelMeshLegacySecret, "legacy:old", after.Legacy)
		require.NoError(t, err)
		assert.Equal(t, legacyKey, opened)

		// The desired configurations hold references, never a key.
		for _, plain := range []string{cnKey, legacyKey, goneKey, euKey} {
			assert.NotContains(t, after.DesiredTable, plain)
		}
		cnID, _, cnSealed := regionByCode(after, "cn")
		first := after.Desired[1]
		assert.Contains(t, first.ConfigJSON, meshsecret.Reference(meshsecret.KindRegion, itoa(cnID), cnSealed))
		assert.Contains(t, first.ConfigJSON, meshsecret.Reference(meshsecret.KindLegacy, "old", after.Legacy))
		assert.Contains(t, first.ConfigJSON, `"region":{"current":"cn"}`, "the rest of the document is as it was")
		sum := sha256.Sum256([]byte(first.ConfigJSON))
		assert.Equal(t, hex.EncodeToString(sum[:]), first.ConfigHash, "the hash covers the references")
		assert.Equal(t, uint64(8), first.Revision, "the hash changed: the revision grew")
		// A configuration without network keys is not touched ("secret" of
		// a protocol is not a mesh key).
		before := meshSecretsDocumentWithoutKeys(protocolSecret)
		assert.Equal(t, before, after.Desired[2].ConfigJSON)
		assert.Equal(t, uint64(7), after.Desired[2].Revision)

		// A second run finds nothing to do.
		require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
			return migrations.SealMeshSecrets(ctx, tx, dialectName(db))
		}))
		assert.Equal(t, after, readMesh(t, db, true), "idempotent")
		// Nor does it need a root key then.
		meshsecrettest.Use(t, "")
		require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
			return migrations.SealMeshSecrets(ctx, tx, dialectName(db))
		}))
		assert.Equal(t, after, readMesh(t, db, true))
	})
}

// A plaintext network key that matches no region or legacy network does not
// fail the step (a failing migration would keep the panel from starting): it
// is sealed as an orphan reference, no plaintext stays, the item is not
// dropped (the Agent would retire the network for good), and delivery never
// opens it, so the node is held until its row is rebuilt.
func TestMeshSecretSealingStepSealsAnUnmatchedNetworkAsAnOrphan(t *testing.T) {
	forEachDialect(t, func(t *testing.T, open opener) {
		meshsecrettest.Use(t)
		db := open(t)
		history, at := meshSecretsBefore(t, db, oldLegacyForm(t, meshsecrettest.KEK, "old", legacyKey))
		stale, err := json.Marshal(map[string]any{"kind": "proxy", "mesh": map[string]any{"networks": []map[string]any{
			{"id": "cn", "kind": "managed", "secret": cnKey},
			{"id": "zz", "kind": "legacy", "secret": goneKey},
		}}})
		require.NoError(t, err)
		require.NoError(t, db.Exec(`UPDATE v4_kernel_node_desired_config SET config_json = ? WHERE node_id = 1`, string(stale)).Error)
		_, err = migrations.RunSteps(context.Background(), db, history[:at+1], migrateOptions())
		require.NoError(t, err)
		after := readMesh(t, db, true)
		for _, plain := range []string{cnKey, euKey, legacyKey, goneKey} {
			assert.NotContains(t, after.DesiredTable, plain)
		}
		var networks []struct{ ID, Secret string }
		var document struct {
			Mesh struct {
				Networks []struct{ ID, Secret string } `json:"networks"`
			} `json:"mesh"`
		}
		require.NoError(t, json.Unmarshal([]byte(after.Desired[1].ConfigJSON), &document))
		networks = document.Mesh.Networks
		require.Len(t, networks, 2, "the item is not dropped")
		cnID, _, cnSealed := regionByCode(after, "cn")
		assert.Equal(t, meshsecret.Reference(meshsecret.KindRegion, itoa(cnID), cnSealed), networks[0].Secret)

		orphan := networks[1].Secret
		kind, ref, blob, err := meshsecret.ParseReference(orphan)
		require.NoError(t, err)
		assert.Equal(t, meshsecret.KindOrphan, kind)
		assert.Equal(t, meshsecret.OrphanRef("proxy-1", "zz"), ref)
		label, aad, err := meshsecret.LabelAndAAD(kind, ref)
		require.NoError(t, err)
		assert.Equal(t, "orphan:proxy-1:zz", aad)
		opened, err := meshsecret.Open(label, aad, blob)
		require.NoError(t, err)
		assert.Equal(t, goneKey, opened, "sealed, not lost")
		// Delivery never opens it.
		_, err = meshsecret.OpenReference(orphan)
		require.ErrorIs(t, err, meshsecret.ErrOrphan)
		assert.Equal(t, uint64(8), after.Desired[1].Revision)
		sum := sha256.Sum256([]byte(after.Desired[1].ConfigJSON))
		assert.Equal(t, hex.EncodeToString(sum[:]), after.Desired[1].ConfigHash)
	})
}

func meshSecretsDocumentWithoutKeys(protocolSecret string) string {
	return `{"kind":"proxy","protocols":[{"secret":"` + protocolSecret + `"}]}`
}

func keyID(t *testing.T) string {
	t.Helper()
	key, err := rootkey.ParseKEK(meshsecrettest.KEK)
	require.NoError(t, err)
	return key.KEKID()
}

func itoa(value uint64) string {
	encoded, _ := json.Marshal(value)
	return string(encoded)
}

// With keys to seal, a missing or invalid root key fails the step with a
// message that holds no key, and everything stays as it was; a wrong root
// key for a legacy key does the same.
func TestMeshSecretSealingStepNeedsTheRootKeyOnlyToSeal(t *testing.T) {
	for name, kek := range map[string]string{"no key": "", "invalid key": "not a key"} {
		t.Run(name, func(t *testing.T) {
			forEachDialect(t, func(t *testing.T, open opener) {
				meshsecrettest.Use(t, kek)
				db := open(t)
				history, at := meshSecretsBefore(t, db, oldLegacyForm(t, meshsecrettest.KEK, "old", legacyKey))
				before := readMesh(t, db, false)
				_, err := migrations.RunSteps(context.Background(), db, history[:at+1], migrateOptions())
				require.Error(t, err)
				assert.Contains(t, err.Error(), "root key")
				for _, plain := range []string{cnKey, euKey, legacyKey, goneKey} {
					assert.NotContains(t, err.Error(), plain)
				}
				assert.False(t, db.Migrator().HasColumn("v5_mesh_region", "secret_sealed"), "the step rolled back")
				assert.Equal(t, before, readMesh(t, db, false))
			})
		})
	}

	t.Run("nothing to seal", func(t *testing.T) {
		forEachDialect(t, func(t *testing.T, open opener) {
			meshsecrettest.Use(t, "")
			db := open(t)
			history := steps(t)
			at := stepIndex(t, history, "0061_mesh_secret_sealing")
			_, err := migrations.RunSteps(context.Background(), db, history[:at+1], migrateOptions())
			require.NoError(t, err, "empty keys and no legacy network need no root key")
			assert.True(t, db.Migrator().HasColumn("v5_mesh_region", "secret_sealed"))
		})
	})

	t.Run("a legacy key of another root key", func(t *testing.T) {
		forEachDialect(t, func(t *testing.T, open opener) {
			meshsecrettest.Use(t)
			db := open(t)
			history, at := meshSecretsBefore(t, db, oldLegacyForm(t, meshsecrettest.Other, "old", legacyKey))
			before := readMesh(t, db, false)
			_, err := migrations.RunSteps(context.Background(), db, history[:at+1], migrateOptions())
			require.Error(t, err)
			assert.Contains(t, err.Error(), "legacy network old")
			for _, plain := range []string{cnKey, euKey, legacyKey} {
				assert.NotContains(t, err.Error(), plain)
			}
			assert.Equal(t, before, readMesh(t, db, false), "nothing was sealed")
		})
	})

	t.Run("a legacy key already in the v1 form is kept", func(t *testing.T) {
		forEachDialect(t, func(t *testing.T, open opener) {
			meshsecrettest.Use(t)
			sealed, err := meshsecret.Seal(rootkey.LabelMeshLegacySecret, "legacy:old", legacyKey)
			require.NoError(t, err)
			db := open(t)
			history, at := meshSecretsBefore(t, db, sealed)
			_, err = migrations.RunSteps(context.Background(), db, history[:at+1], migrateOptions())
			require.NoError(t, err)
			assert.Equal(t, sealed, readMesh(t, db, true).Legacy)
		})
	})
}
