package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/AnixOps/anix-control/v5/internal/backup"
	"github.com/AnixOps/anix-control/v5/internal/config"
	"github.com/AnixOps/anix-control/v5/internal/database"
	"github.com/AnixOps/anix-control/v5/internal/meshsecret"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/AnixOps/anix-control/v5/internal/rootkey"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// `mesh reseal-secrets` seals the keys of the regions and the legacy
// networks again under the current root key, and prints counts only.
func TestMeshResealSecretsCommand(t *testing.T) {
	f := newBackupFixture(t, migrated)
	oldKey, err := rootkey.Generate()
	require.NoError(t, err)
	oldFile := filepath.Join(f.root, "old-root.key")
	require.NoError(t, os.WriteFile(oldFile, rootkey.File{Key: oldKey}.Marshal(), 0o600))

	const regionKey, legacyKey = "region-network-key-aaaa", "legacy-network-key-bbbb"
	regionSealed, err := meshsecret.SealWith(oldKey.Base64(), rootkey.LabelMeshRegionSecret, "region:1", regionKey)
	require.NoError(t, err)
	legacySealed, err := meshsecret.SealWith(oldKey.Base64(), rootkey.LabelMeshLegacySecret, "legacy:old", legacyKey)
	require.NoError(t, err)
	db, err := database.Open(&config.DatabaseConfig{Driver: "sqlite", Database: f.dbPath, LogLevel: "silent"})
	require.NoError(t, err)
	t.Cleanup(func() { _ = database.CloseHandle(db) })
	require.NoError(t, db.Model(&model.MeshRegion{}).Where("code = ?", "cn").Update("secret_sealed", regionSealed).Error)
	require.NoError(t, db.Create(&model.MeshLegacyNetwork{Code: "old", Name: "Old", SecretSealed: legacySealed, Cipher: "aes-gcm", CIDR: "10.126.0.0/16", ListenPort: 11011}).Error)

	run := func(arguments ...string) (int, string, string) {
		var stdout, stderr bytes.Buffer
		code := resealMeshSecrets(append(arguments, "-config", f.configPath), os.Environ(), &stdout, &stderr)
		return code, stdout.String(), stderr.String()
	}

	// Usage and configuration errors.
	code, _, stderr := run()
	assert.Equal(t, meshExitUsage, code)
	assert.Contains(t, stderr, "usage:")
	code, _, stderr = run("--old-root-key", filepath.Join(f.root, "missing.key"))
	assert.Equal(t, meshExitUsage, code, stderr)
	same := filepath.Join(f.root, "same.key")
	require.NoError(t, os.WriteFile(same, rootkey.File{Key: f.key}.Marshal(), 0o600))
	code, _, stderr = run("--old-root-key", same)
	assert.Equal(t, meshExitUsage, code)
	assert.Contains(t, stderr, "nothing to seal again")

	// The old root key must be the one the keys are sealed under: the run
	// changes nothing.
	wrong, err := rootkey.Generate()
	require.NoError(t, err)
	wrongFile := filepath.Join(f.root, "wrong.key")
	require.NoError(t, os.WriteFile(wrongFile, rootkey.File{Key: wrong}.Marshal(), 0o600))
	code, stdout, stderr := run("--old-root-key", wrongFile)
	assert.Equal(t, meshExitFailed, code)
	for _, output := range []string{stdout, stderr} {
		assert.NotContains(t, output, regionKey)
		assert.NotContains(t, output, legacyKey)
		assert.NotContains(t, output, regionSealed)
	}
	var unchanged model.MeshRegion
	require.NoError(t, db.Where("code = ?", "cn").First(&unchanged).Error)
	assert.Equal(t, regionSealed, unchanged.SecretSealed)

	// A running Control holds the service lock: refused.
	lock, err := backup.LockService(f.dataDir)
	require.NoError(t, err)
	code, _, stderr = run("--old-root-key", oldFile)
	lock.Release()
	assert.Equal(t, meshExitRefused, code, stderr)
	require.NoError(t, db.Where("code = ?", "cn").First(&unchanged).Error)
	assert.Equal(t, regionSealed, unchanged.SecretSealed)

	code, stdout, stderr = run("--old-root-key", oldFile)
	require.Equal(t, meshExitOK, code, stderr)
	assert.Contains(t, stdout, "1 region key(s), 1 legacy network key(s), 0 native CA key(s)")
	for _, output := range []string{stdout, stderr} {
		assert.NotContains(t, output, regionKey)
		assert.NotContains(t, output, legacyKey)
	}
	var region model.MeshRegion
	require.NoError(t, db.Where("code = ?", "cn").First(&region).Error)
	opened, err := meshsecret.OpenWith(f.key.Base64(), rootkey.LabelMeshRegionSecret, "region:1", region.SecretSealed)
	require.NoError(t, err)
	assert.Equal(t, regionKey, opened)
	var legacy model.MeshLegacyNetwork
	require.NoError(t, db.Where("code = ?", "old").First(&legacy).Error)
	opened, err = meshsecret.OpenWith(f.key.Base64(), rootkey.LabelMeshLegacySecret, "legacy:old", legacy.SecretSealed)
	require.NoError(t, err)
	assert.Equal(t, legacyKey, opened)

	// One operation log entry: the counts and the two key ids, no key.
	var entries []model.OperationLog
	require.NoError(t, db.Where("action = ?", "mesh_secret_reseal").Find(&entries).Error)
	require.Len(t, entries, 1)
	assert.Equal(t, "mesh", entries[0].Module)
	assert.Equal(t, "regions=1 legacy=1 desired=0 native_ca=0 old_kek_id="+oldKey.KEKID()+" new_kek_id="+f.key.KEKID(), entries[0].Content)
	for _, secret := range []string{regionKey, legacyKey, oldKey.Base64(), f.key.Base64()} {
		assert.NotContains(t, entries[0].Content, secret)
	}

	// Other `mesh` words are not served.
	var out, errOut bytes.Buffer
	handled := false
	code, handled = runMeshCommand([]string{"mesh", "other"}, &out, &errOut)
	assert.True(t, handled)
	assert.Equal(t, meshExitUsage, code)
	_, handled = runMeshCommand([]string{"backup"}, &out, &errOut)
	assert.False(t, handled)
}
