package rootkeycheck_test

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"path/filepath"
	"testing"

	"github.com/AnixOps/anix-control/v5/internal/meshsecret"
	"github.com/AnixOps/anix-control/v5/internal/meshsecret/meshsecrettest"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/AnixOps/anix-control/v5/internal/modulepki"
	"github.com/AnixOps/anix-control/v5/internal/panelcert"
	"github.com/AnixOps/anix-control/v5/internal/rootkey"
	"github.com/AnixOps/anix-control/v5/internal/rootkeycheck"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func openDB(t *testing.T, tables ...any) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "control.db")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(tables...))
	return db
}

func TestCheckRefusesAKeyThatDoesNotOpenTheCA(t *testing.T) {
	ctx := context.Background()
	right, wrong := bytes.Repeat([]byte{2}, 32), bytes.Repeat([]byte{3}, 32)
	db := openDB(t, &model.ServiceCA{}, &model.ForwardLinkCA{}, &model.ACMECacheEntry{}, &model.NodeGroup{})
	require.NoError(t, rootkeycheck.Check(ctx, db, wrong, nil), "nothing sealed yet")

	authority, err := modulepki.New(modulepki.Options{DB: db, Cluster: "default", KEK: right})
	require.NoError(t, err)
	require.NoError(t, authority.Ensure(ctx))
	require.NoError(t, rootkeycheck.Check(ctx, db, right, nil))

	err = rootkeycheck.Check(ctx, db, wrong, nil)
	var mismatch *rootkeycheck.Mismatch
	require.True(t, errors.As(err, &mismatch), "%v", err)
	assert.Equal(t, "module CA key", mismatch.What)
	assert.NotContains(t, err.Error(), string(wrong))
}

// A snapshot taken before a migration may lack later tables: their checks
// are skipped, the others still run.
func TestCheckSkipsTheTablesADatabaseDoesNotHave(t *testing.T) {
	ctx := context.Background()
	right, wrong := bytes.Repeat([]byte{4}, 32), bytes.Repeat([]byte{5}, 32)
	db := openDB(t, &model.ACMECacheEntry{})
	store, err := panelcert.NewStore(db, right, nil)
	require.NoError(t, err)
	require.NoError(t, store.Put(ctx, "acme-000000000000/panel.example.com", []byte("a certificate and its key")))

	require.NoError(t, rootkeycheck.Check(ctx, db, right, nil))
	err = rootkeycheck.Check(ctx, db, wrong, nil)
	var mismatch *rootkeycheck.Mismatch
	require.True(t, errors.As(err, &mismatch), "%v", err)
	assert.Equal(t, "ACME account or certificate key", mismatch.What)
}

// The sealed mesh network keys, of the regions and of the legacy networks,
// are checked like the other sealed keys: a root key that does not open one
// is refused in a database without a CA, and only warned about in one whose
// CA it opens (rotating the key or entering it again heals it).
func TestCheckVerifiesTheMeshNetworkKeys(t *testing.T) {
	ctx := context.Background()
	rightKey, wrongKey := bytes.Repeat([]byte{6}, 32), bytes.Repeat([]byte{7}, 32)
	right, err := rootkey.FromBytes(rightKey)
	require.NoError(t, err)
	db := openDB(t, &model.ServiceCA{}, &model.ForwardLinkCA{}, &model.ACMECacheEntry{}, &model.NodeGroup{}, &model.MeshRegion{}, &model.MeshLegacyNetwork{})
	require.NoError(t, rootkeycheck.Check(ctx, db, wrongKey, nil), "nothing sealed yet")

	regionSealed, err := meshsecret.SealWith(right.Base64(), rootkey.LabelMeshRegionSecret, "region:1", "region-network-key")
	require.NoError(t, err)
	require.NoError(t, db.Create(&model.MeshRegion{Code: "cn", Name: "cn", CIDR: "10.150.0.0/16", SecretSealed: regionSealed}).Error)
	// A region that was never enabled has no key.
	require.NoError(t, db.Create(&model.MeshRegion{Code: "eu", Name: "eu", CIDR: "10.152.0.0/16"}).Error)
	require.NoError(t, rootkeycheck.Check(ctx, db, rightKey, nil))
	err = rootkeycheck.Check(ctx, db, wrongKey, nil)
	var mismatch *rootkeycheck.Mismatch
	require.True(t, errors.As(err, &mismatch), "%v", err)
	assert.Equal(t, "mesh region network key", mismatch.What)
	assert.NotContains(t, err.Error(), "region-network-key")
	assert.NotContains(t, err.Error(), regionSealed)

	// A key sealed for another row does not open for its own: the additional
	// data is checked too.
	require.NoError(t, db.Model(&model.MeshRegion{}).Where("code = ?", "eu").Update("secret_sealed", regionSealed).Error)
	err = rootkeycheck.Check(ctx, db, rightKey, nil)
	require.True(t, errors.As(err, &mismatch), "%v", err)
	assert.Equal(t, "mesh region network key", mismatch.What)
	require.NoError(t, db.Model(&model.MeshRegion{}).Where("code = ?", "eu").Update("secret_sealed", "").Error)

	// The legacy networks, in the form of 0059 as well as the v1 form.
	legacySealed, err := meshsecret.SealWith(right.Base64(), rootkey.LabelMeshLegacySecret, "legacy:old", "legacy-network-key")
	require.NoError(t, err)
	require.NoError(t, db.Create(&model.MeshLegacyNetwork{Code: "old", Name: "Old", SecretSealed: legacySealed, Cipher: "aes-gcm", CIDR: "10.126.0.0/16", ListenPort: 11011}).Error)
	require.NoError(t, rootkeycheck.Check(ctx, db, rightKey, nil))
	require.NoError(t, db.Model(&model.MeshRegion{}).Where("code = ?", "cn").Update("secret_sealed", "").Error)
	err = rootkeycheck.Check(ctx, db, wrongKey, nil)
	require.True(t, errors.As(err, &mismatch), "%v", err)
	assert.Equal(t, "mesh legacy network key", mismatch.What)
	assert.NotContains(t, err.Error(), "legacy-network-key")
	require.NoError(t, db.Model(&model.MeshLegacyNetwork{}).Where("code = ?", "old").Update("secret_sealed", "not sealed at all").Error)
	require.Error(t, rootkeycheck.Check(ctx, db, rightKey, nil))
	require.NoError(t, db.Model(&model.MeshLegacyNetwork{}).Where("code = ?", "old").Update("secret_sealed", legacySealed).Error)

	// With a CA the root key opens, a mesh key it does not open is a warning.
	require.NoError(t, db.Model(&model.MeshRegion{}).Where("code = ?", "cn").Update("secret_sealed", regionSealed).Error)
	authority, err := modulepki.New(modulepki.Options{DB: db, Cluster: "default", KEK: wrongKey})
	require.NoError(t, err)
	require.NoError(t, authority.Ensure(ctx))
	var warned []string
	require.NoError(t, rootkeycheck.Check(ctx, db, wrongKey, func(what string, _ error) { warned = append(warned, what) }))
	assert.Equal(t, []string{"mesh region network key", "mesh legacy network key"}, warned)
}

// A database from before the migration that sealed the region keys has no
// secret_sealed column: there is nothing to check in it.
func TestCheckSkipsRegionsWithoutSealedKeys(t *testing.T) {
	db := openDB(t, &model.MeshRegion{}, &model.MeshLegacyNetwork{})
	require.NoError(t, db.Migrator().DropColumn(&model.MeshRegion{}, "secret_sealed"))
	require.NoError(t, rootkeycheck.Check(context.Background(), db, bytes.Repeat([]byte{8}, 32), nil))
}

// A snapshot of a release before migration 0062 holds the mesh network keys
// in the old forms (the additional data without the version and the kek_id;
// for a legacy network of 0059, the unprefixed AES-GCM). They open under the
// right root key, so they are accepted with a warning that says they need
// migration 0062, with a CA or without one; a key that opens in no form is
// still refused in a database without a CA.
func TestCheckAcceptsTheMeshKeysOfBeforeMigration0062(t *testing.T) {
	ctx := context.Background()
	rightKey, wrongKey := bytes.Repeat([]byte{9}, 32), bytes.Repeat([]byte{10}, 32)
	right, err := rootkey.FromBytes(rightKey)
	require.NoError(t, err)
	db := openDB(t, &model.ServiceCA{}, &model.ForwardLinkCA{}, &model.ACMECacheEntry{}, &model.NodeGroup{}, &model.MeshRegion{}, &model.MeshLegacyNetwork{})

	oldRegion := meshsecrettest.SealOldAAD(t, right.Base64(), rootkey.LabelMeshRegionSecret, "region:1", "region-network-key")
	require.NoError(t, db.Create(&model.MeshRegion{Code: "cn", Name: "cn", CIDR: "10.150.0.0/16", SecretSealed: oldRegion}).Error)
	oldLegacy := meshsecrettest.SealOldAAD(t, right.Base64(), rootkey.LabelMeshLegacySecret, "legacy:old", "legacy-network-key")
	require.NoError(t, db.Create(&model.MeshLegacyNetwork{Code: "old", Name: "Old", SecretSealed: oldLegacy, Cipher: "aes-gcm", CIDR: "10.126.0.0/16", ListenPort: 11011}).Error)

	// No CA: the old forms are the only evidence, and they are accepted.
	var warned []string
	var causes []error
	warn := func(what string, cause error) {
		warned = append(warned, what)
		causes = append(causes, cause)
	}
	require.NoError(t, rootkeycheck.Check(ctx, db, rightKey, warn))
	assert.Equal(t, []string{"mesh region network key", "mesh legacy network key"}, warned)
	for _, cause := range causes {
		assert.ErrorIs(t, cause, rootkeycheck.ErrOldForm)
		assert.NotContains(t, cause.Error(), "network-key")
	}
	require.NoError(t, rootkeycheck.Check(ctx, db, rightKey, nil), "a nil warning is allowed")

	// Another root key opens it in no form: refused, as before.
	err = rootkeycheck.Check(ctx, db, wrongKey, nil)
	var mismatch *rootkeycheck.Mismatch
	require.True(t, errors.As(err, &mismatch), "%v", err)
	assert.Equal(t, "mesh region network key", mismatch.What)
	assert.NotContains(t, err.Error(), oldRegion)

	// The unprefixed legacy key of 0059 (AES-256-GCM, no "v1:").
	require.NoError(t, db.Model(&model.MeshRegion{}).Where("code = ?", "cn").Update("secret_sealed", "").Error)
	unprefixed := sealUnprefixed(t, right, "legacy:old", "legacy-network-key")
	require.NoError(t, db.Model(&model.MeshLegacyNetwork{}).Where("code = ?", "old").Update("secret_sealed", unprefixed).Error)
	warned = nil
	require.NoError(t, rootkeycheck.Check(ctx, db, rightKey, warn))
	assert.Equal(t, []string{"mesh legacy network key"}, warned)
	err = rootkeycheck.Check(ctx, db, wrongKey, nil)
	require.True(t, errors.As(err, &mismatch), "%v", err)
	assert.Equal(t, "mesh legacy network key", mismatch.What)

	// With a CA the key opens, the old form is a warning of the same kind.
	authority, err := modulepki.New(modulepki.Options{DB: db, Cluster: "default", KEK: rightKey})
	require.NoError(t, err)
	require.NoError(t, authority.Ensure(ctx))
	warned = nil
	require.NoError(t, rootkeycheck.Check(ctx, db, rightKey, warn))
	assert.Equal(t, []string{"mesh legacy network key"}, warned)
}

// sealUnprefixed writes a legacy network key as migration 0059 did.
func sealUnprefixed(t *testing.T, key rootkey.Key, aad, plain string) string {
	t.Helper()
	derived := key.Derive(rootkey.LabelMeshLegacySecret)
	block, err := aes.NewCipher(derived)
	require.NoError(t, err)
	aead, err := cipher.NewGCM(block)
	require.NoError(t, err)
	nonce := make([]byte, aead.NonceSize())
	_, err = rand.Read(nonce)
	require.NoError(t, err)
	return base64.StdEncoding.EncodeToString(aead.Seal(nonce, nonce, []byte(plain), []byte(aad)))
}
