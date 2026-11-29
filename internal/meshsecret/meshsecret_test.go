package meshsecret_test

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AnixOps/anix-control/v5/internal/meshsecret"
	"github.com/AnixOps/anix-control/v5/internal/meshsecret/meshsecrettest"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/AnixOps/anix-control/v5/internal/rootkey"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/chacha20poly1305"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const plain = "network-key-0123456789abcdef"

func keyOf(t *testing.T, kek string) rootkey.Key {
	t.Helper()
	key, err := rootkey.ParseKEK(kek)
	require.NoError(t, err)
	return key
}

func TestSealOpenRoundTripAndFormat(t *testing.T) {
	meshsecrettest.Use(t)
	sealed, err := meshsecret.Seal(rootkey.LabelMeshRegionSecret, "region:3", plain)
	require.NoError(t, err)
	// v1:<kek_id>:<base64(nonce24||ct)>
	parts := strings.SplitN(sealed, ":", 3)
	require.Len(t, parts, 3)
	assert.Equal(t, "v1", parts[0])
	assert.Equal(t, keyOf(t, meshsecrettest.KEK).KEKID(), parts[1])
	raw, err := base64.StdEncoding.DecodeString(parts[2])
	require.NoError(t, err)
	assert.Len(t, raw, 24+len(plain)+16, "a 24-byte nonce, the text and the 16-byte tag")
	assert.True(t, meshsecret.IsSealed(sealed))
	assert.NotContains(t, sealed, plain)

	opened, err := meshsecret.Open(rootkey.LabelMeshRegionSecret, "region:3", sealed)
	require.NoError(t, err)
	assert.Equal(t, plain, opened)
	require.NoError(t, meshsecret.Check(rootkey.LabelMeshRegionSecret, "region:3", sealed))

	again, err := meshsecret.Seal(rootkey.LabelMeshRegionSecret, "region:3", plain)
	require.NoError(t, err)
	assert.NotEqual(t, sealed, again, "a random nonce: two seals of one key differ")
}

// The additional data and the label bind a sealed value to its row and
// purpose: a value copied to another row, or opened for another purpose,
// does not open. Errors hold neither the key nor the sealed value.
func TestSealedValueIsBoundToItsRowAndLabel(t *testing.T) {
	meshsecrettest.Use(t)
	sealed, err := meshsecret.Seal(rootkey.LabelMeshRegionSecret, "region:3", plain)
	require.NoError(t, err)
	for name, attempt := range map[string]func() error{
		"another row":   func() error { _, err := meshsecret.Open(rootkey.LabelMeshRegionSecret, "region:4", sealed); return err },
		"another label": func() error { _, err := meshsecret.Open(rootkey.LabelMeshLegacySecret, "region:3", sealed); return err },
		"check":         func() error { return meshsecret.Check(rootkey.LabelMeshRegionSecret, "region:4", sealed) },
		"no data":       func() error { _, err := meshsecret.Open(rootkey.LabelMeshRegionSecret, "", sealed); return err },
	} {
		err := attempt()
		require.ErrorIs(t, err, meshsecret.ErrUnseal, name)
		assert.NotContains(t, err.Error(), plain, name)
		assert.NotContains(t, err.Error(), sealed, name)
	}
}

func TestSealedValueNeedsItsRootKey(t *testing.T) {
	meshsecrettest.Use(t)
	sealed, err := meshsecret.Seal(rootkey.LabelMeshLegacySecret, "legacy:old", plain)
	require.NoError(t, err)

	meshsecrettest.Use(t, meshsecrettest.Other)
	_, err = meshsecret.Open(rootkey.LabelMeshLegacySecret, "legacy:old", sealed)
	require.ErrorIs(t, err, meshsecret.ErrOtherKEK, "the kek id tells another root key from a corrupt value")
	assert.NotContains(t, err.Error(), plain)

	for _, kek := range []string{"", "  ", "not a key", "AAAA"} {
		meshsecrettest.Use(t, kek)
		_, err = meshsecret.Seal(rootkey.LabelMeshLegacySecret, "legacy:old", plain)
		require.ErrorIs(t, err, meshsecret.ErrNoKEK, kek)
		_, err = meshsecret.Open(rootkey.LabelMeshLegacySecret, "legacy:old", sealed)
		require.ErrorIs(t, err, meshsecret.ErrNoKEK, kek)
		assert.False(t, meshsecret.ValidKEK(kek), kek)
	}
	assert.True(t, meshsecret.ValidKEK(meshsecrettest.KEK))

	// SealWith and OpenWith take the key as an argument.
	other, err := meshsecret.SealWith(meshsecrettest.Other, rootkey.LabelMeshLegacySecret, "legacy:old", plain)
	require.NoError(t, err)
	opened, err := meshsecret.OpenWith(meshsecrettest.Other, rootkey.LabelMeshLegacySecret, "legacy:old", other)
	require.NoError(t, err)
	assert.Equal(t, plain, opened)
	require.NoError(t, meshsecret.CheckWith(meshsecrettest.Other, rootkey.LabelMeshLegacySecret, "legacy:old", other))
	require.Error(t, meshsecret.CheckWith(meshsecrettest.KEK, rootkey.LabelMeshLegacySecret, "legacy:old", other))
}

func TestCorruptValuesAreRefused(t *testing.T) {
	meshsecrettest.Use(t)
	valid, err := meshsecret.Seal(rootkey.LabelMeshRegionSecret, "region:1", plain)
	require.NoError(t, err)
	kekID := keyOf(t, meshsecrettest.KEK).KEKID()
	flipped := []byte(valid)
	flipped[len(flipped)-6] ^= 1 // a character of the base64 text
	for name, value := range map[string]string{
		"empty":        "",
		"no id":        "v1:",
		"no body":      "v1:" + kekID,
		"empty id":     "v1::AAAA",
		"not base64":   "v1:" + kekID + ":!!!!",
		"too short":    "v1:" + kekID + ":" + base64.StdEncoding.EncodeToString([]byte("short")),
		"unprefixed":   base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 60)),
		"changed text": string(flipped),
	} {
		_, err := meshsecret.Open(rootkey.LabelMeshRegionSecret, "region:1", value)
		require.Error(t, err, name)
		assert.NotContains(t, err.Error(), plain, name)
		if value != "" {
			assert.NotContains(t, err.Error(), value, name)
		}
	}
}

// The legacy network keys of migration 0059 are unprefixed AES-256-GCM
// under the legacy label. The runtime refuses the form (migration 0061
// wrote every such value again); OpenUnprefixed, for that migration, still
// reads it.
func TestUnprefixedValueFailsAtRuntime(t *testing.T) {
	meshsecrettest.Use(t)
	key := keyOf(t, meshsecrettest.KEK)
	derived := key.Derive(rootkey.LabelMeshLegacySecret)
	block, err := aes.NewCipher(derived)
	require.NoError(t, err)
	aead, err := cipher.NewGCM(block)
	require.NoError(t, err)
	nonce := make([]byte, aead.NonceSize())
	_, err = rand.Read(nonce)
	require.NoError(t, err)
	old := base64.StdEncoding.EncodeToString(aead.Seal(nonce, nonce, []byte(plain), []byte("legacy:old")))

	assert.False(t, meshsecret.IsSealed(old))
	_, err = meshsecret.Open(rootkey.LabelMeshLegacySecret, "legacy:old", old)
	require.ErrorIs(t, err, meshsecret.ErrCorrupt)
	require.ErrorIs(t, meshsecret.Check(rootkey.LabelMeshLegacySecret, "legacy:old", old), meshsecret.ErrCorrupt)
	_, err = meshsecret.OpenWith(meshsecrettest.KEK, rootkey.LabelMeshLegacySecret, "legacy:old", old)
	require.ErrorIs(t, err, meshsecret.ErrCorrupt)
	assert.NotContains(t, err.Error(), plain)

	opened, err := meshsecret.OpenUnprefixed(meshsecrettest.KEK, "legacy:old", old)
	require.NoError(t, err, "only the migration's reader opens it")
	assert.Equal(t, plain, opened)
	_, err = meshsecret.OpenUnprefixed(meshsecrettest.KEK, "legacy:other", old)
	require.ErrorIs(t, err, meshsecret.ErrUnseal)
}

// The additional data covers the format version and the root key's version
// (kek_id): a value whose ciphertext is intact but was sealed for another
// version, another kek_id, or without them does not open, and it is
// ErrUnseal, not just the parse layer's ErrOtherKEK.
func TestAdditionalDataCoversVersionAndKEKID(t *testing.T) {
	meshsecrettest.Use(t)
	key := keyOf(t, meshsecrettest.KEK)
	kekID := key.KEKID()
	assert.Equal(t, "v1|"+kekID+"|region:12", meshsecret.AssociatedData(kekID, "region:12"))

	// sealWith seals plain with exactly the additional data data, in the
	// "v1:<kek_id>:" form.
	sealWith := func(data string) string {
		derived := key.Derive(rootkey.LabelMeshRegionSecret)
		aead, err := chacha20poly1305.NewX(derived)
		require.NoError(t, err)
		nonce := make([]byte, aead.NonceSize())
		_, err = rand.Read(nonce)
		require.NoError(t, err)
		return "v1:" + kekID + ":" + base64.StdEncoding.EncodeToString(aead.Seal(nonce, nonce, []byte(plain), []byte(data)))
	}
	good := sealWith("v1|" + kekID + "|region:12")
	opened, err := meshsecret.Open(rootkey.LabelMeshRegionSecret, "region:12", good)
	require.NoError(t, err, "the helper seals as Seal does")
	assert.Equal(t, plain, opened)

	for name, value := range map[string]string{
		"another version":    sealWith("v2|" + kekID + "|region:12"),
		"another kek_id":     sealWith("v1|" + strings.Repeat("0", len(kekID)) + "|region:12"),
		"no version":         sealWith(kekID + "|region:12"),
		"the old data alone": sealWith("region:12"),
		"old release value":  meshsecrettest.SealOldAAD(t, meshsecrettest.KEK, rootkey.LabelMeshRegionSecret, "region:12", plain),
	} {
		_, err := meshsecret.Open(rootkey.LabelMeshRegionSecret, "region:12", value)
		require.ErrorIs(t, err, meshsecret.ErrUnseal, name)
		require.ErrorIs(t, meshsecret.Check(rootkey.LabelMeshRegionSecret, "region:12", value), meshsecret.ErrUnseal, name)
		assert.NotContains(t, err.Error(), plain, name)
	}

	// Seal's own value has the version and the kek_id in its data: it does
	// not open when the text says another kek_id and the data is rebuilt
	// for it, nor when the version prefix changes.
	sealed, err := meshsecret.Seal(rootkey.LabelMeshRegionSecret, "region:12", plain)
	require.NoError(t, err)
	_, err = meshsecret.Open(rootkey.LabelMeshRegionSecret, "region:12", strings.Replace(sealed, "v1:", "v2:", 1))
	require.Error(t, err, "a changed version prefix")
	_, err = meshsecret.Open(rootkey.LabelMeshRegionSecret, "region:12", strings.Replace(sealed, ":"+kekID+":", ":"+strings.Repeat("0", len(kekID))+":", 1))
	require.Error(t, err, "a changed kek_id")

	// The migration's reader opens the old form, and only that form.
	old := meshsecrettest.SealOldAAD(t, meshsecrettest.KEK, rootkey.LabelMeshRegionSecret, "region:12", plain)
	opened, err = meshsecret.OpenOldAAD(meshsecrettest.KEK, rootkey.LabelMeshRegionSecret, "region:12", old)
	require.NoError(t, err)
	assert.Equal(t, plain, opened)
	_, err = meshsecret.OpenOldAAD(meshsecrettest.KEK, rootkey.LabelMeshRegionSecret, "region:12", sealed)
	require.ErrorIs(t, err, meshsecret.ErrUnseal)
}

func TestReference(t *testing.T) {
	meshsecrettest.Use(t)
	sealed, err := meshsecret.Seal(rootkey.LabelMeshRegionSecret, "region:12", plain)
	require.NoError(t, err)
	reference := meshsecret.Reference(meshsecret.KindRegion, "12", sealed)
	assert.True(t, strings.HasPrefix(reference, "sealed:v1:region:12:v1:"), reference)
	assert.True(t, meshsecret.IsReference(reference))
	assert.False(t, meshsecret.IsReference(plain))
	kind, ref, blob, err := meshsecret.ParseReference(reference)
	require.NoError(t, err)
	assert.Equal(t, meshsecret.KindRegion, kind)
	assert.Equal(t, "12", ref)
	assert.Equal(t, sealed, blob, "the blob has colons of its own")
	opened, err := meshsecret.OpenReference(reference)
	require.NoError(t, err)
	assert.Equal(t, plain, opened)

	legacy, err := meshsecret.Seal(rootkey.LabelMeshLegacySecret, "legacy:old", plain)
	require.NoError(t, err)
	opened, err = meshsecret.OpenReference(meshsecret.Reference(meshsecret.KindLegacy, "old", legacy))
	require.NoError(t, err)
	assert.Equal(t, plain, opened)

	// A reference to another row's blob does not open: the data names the row.
	_, err = meshsecret.OpenReference(meshsecret.Reference(meshsecret.KindRegion, "13", sealed))
	require.ErrorIs(t, err, meshsecret.ErrUnseal)
	_, err = meshsecret.OpenReference(meshsecret.Reference(meshsecret.KindLegacy, "12", sealed))
	require.Error(t, err)
	for _, bad := range []string{"", plain, "sealed:v1:", "sealed:v1:region:12", "sealed:v1:region:12:", "sealed:v1:other:12:" + sealed, "sealed:v1:region::" + sealed} {
		_, _, _, err := meshsecret.ParseReference(bad)
		require.Error(t, err, bad)
	}
}

// An orphan reference is parsed and has a label and additional data (the hold
// and re-seal paths), and is never opened for delivery.
func TestOrphanReference(t *testing.T) {
	meshsecrettest.Use(t)
	ref := meshsecret.OrphanRef("proxy-1", "zz:odd")
	assert.NotContains(t, ref, ":")
	label, aad, err := meshsecret.LabelAndAAD(meshsecret.KindOrphan, ref)
	require.NoError(t, err)
	assert.Equal(t, rootkey.LabelMeshOrphanSecret, label)
	assert.Equal(t, "orphan:proxy-1:zz:odd", aad)
	sealed, err := meshsecret.Seal(label, aad, plain)
	require.NoError(t, err)
	reference := meshsecret.Reference(meshsecret.KindOrphan, ref, sealed)
	assert.True(t, strings.HasPrefix(reference, "sealed:v1:orphan:"+ref+":v1:"), reference)
	kind, parsedRef, blob, err := meshsecret.ParseReference(reference)
	require.NoError(t, err)
	assert.Equal(t, meshsecret.KindOrphan, kind)
	assert.Equal(t, ref, parsedRef)
	assert.Equal(t, sealed, blob)
	_, err = meshsecret.OpenReference(reference)
	require.ErrorIs(t, err, meshsecret.ErrOrphan)
	_, err = meshsecret.OpenReferenceWith(meshsecrettest.KEK, reference)
	require.ErrorIs(t, err, meshsecret.ErrOrphan)
	for _, bad := range []string{"", "!", meshsecret.OrphanRef("", "x"), "cHJveHktMQ"} {
		_, _, err := meshsecret.LabelAndAAD(meshsecret.KindOrphan, bad)
		require.Error(t, err, bad)
	}
}

// RewriteNetworks changes the secrets and the items it is asked to and
// nothing else: the result is what the builder would have encoded.
func TestRewriteNetworks(t *testing.T) {
	type region struct{ Z, A int } // a struct member keeps its field order
	document := func(secrets ...string) map[string]any {
		networks := []map[string]any{}
		for i, secret := range secrets {
			kind := "managed"
			if i > 0 {
				kind = "legacy"
			}
			networks = append(networks, map[string]any{"id": "n" + string(rune('a'+i)), "kind": kind, "secret": secret, "port": 11010 + i, "big": json.Number("12345678901234567890")})
		}
		return map[string]any{"kind": "proxy", "ratio": json.Number("1.50"), "protocols": []any{map[string]any{"secret": "kept"}},
			"mesh": map[string]any{"networks": networks, "region": region{Z: 1, A: 2}}}
	}
	encode := func(value any) string {
		encoded, err := json.Marshal(value)
		require.NoError(t, err)
		return string(encoded)
	}
	original := encode(document("p<&>1", "", "p3"))

	// Nothing to do: the same text.
	same, changed, err := meshsecret.RewriteNetworks(original, func(_ map[string]any, secret string) (string, bool, error) { return secret, true, nil })
	require.NoError(t, err)
	assert.False(t, changed)
	assert.Equal(t, original, same)
	noSecret := encode(map[string]any{"kind": "forward"})
	same, changed, err = meshsecret.RewriteNetworks(noSecret, nil)
	require.NoError(t, err)
	assert.False(t, changed)
	assert.Equal(t, noSecret, same)

	// Replace and leave out; the empty secret is not visited.
	var visited []string
	rewritten, changed, err := meshsecret.RewriteNetworks(original, func(item map[string]any, secret string) (string, bool, error) {
		visited = append(visited, item["id"].(string)+"/"+item["kind"].(string)+"/"+secret)
		if secret == "p3" {
			return "", false, nil
		}
		return "new<&>\"1", true, nil
	})
	require.NoError(t, err)
	assert.True(t, changed)
	assert.Equal(t, []string{"na/managed/p<&>1", "nc/legacy/p3"}, visited)
	want := document("new<&>\"1", "")
	want["mesh"].(map[string]any)["networks"] = want["mesh"].(map[string]any)["networks"].([]map[string]any)[:2]
	assert.Equal(t, encode(want), rewritten, "the same bytes as a document built with the new secrets")

	// Errors hold no secret.
	_, _, err = meshsecret.RewriteNetworks(`{"secret": nope`, nil)
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "nope")
	_, _, err = meshsecret.RewriteNetworks(original, func(map[string]any, string) (string, bool, error) {
		return "", false, assert.AnError
	})
	require.ErrorIs(t, err, assert.AnError)
}

func openResealDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "reseal.db")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&model.MeshRegion{}, &model.MeshLegacyNetwork{}, &model.KernelNodeDesiredConfig{}))
	return db
}

// Reseal opens every key under the old root key and seals it under the new
// one, in one transaction, and the desired configurations follow.
func TestReseal(t *testing.T) {
	ctx := context.Background()
	oldKEK, newKEK := meshsecrettest.KEK, meshsecrettest.Other
	db := openResealDB(t)
	regionSealed, err := meshsecret.SealWith(oldKEK, rootkey.LabelMeshRegionSecret, "region:1", "region-key")
	require.NoError(t, err)
	legacySealed, err := meshsecret.SealWith(oldKEK, rootkey.LabelMeshLegacySecret, "legacy:old", "legacy-key")
	require.NoError(t, err)
	require.NoError(t, db.Create(&model.MeshRegion{Code: "cn", Name: "cn", CIDR: "10.150.0.0/16", SecretSealed: regionSealed}).Error)
	// A region that was never enabled has no key: left alone.
	require.NoError(t, db.Create(&model.MeshRegion{Code: "eu", Name: "eu", CIDR: "10.152.0.0/16"}).Error)
	require.NoError(t, db.Create(&model.MeshLegacyNetwork{Code: "old", Name: "Old", SecretSealed: legacySealed, Cipher: "aes-gcm", CIDR: "10.126.0.0/16", Subnets: "", Peers: "", ListenPort: 11011}).Error)

	document := `{"kind":"proxy","mesh":{"networks":[` +
		`{"id":"cn","kind":"managed","secret":"` + meshsecret.Reference(meshsecret.KindRegion, "1", regionSealed) + `"},` +
		`{"id":"old","kind":"legacy","secret":"` + meshsecret.Reference(meshsecret.KindLegacy, "old", legacySealed) + `"},` +
		`{"id":"gone","kind":"legacy","secret":"` + meshsecret.Reference(meshsecret.KindLegacy, "gone", legacySealed) + `"}]}}`
	require.NoError(t, db.Create(&model.KernelNodeDesiredConfig{NodeKind: "proxy", NodeID: 1, Revision: 4, ConfigHash: strings.Repeat("a", 64), Format: "f", ConfigJSON: document}).Error)
	require.NoError(t, db.Create(&model.KernelNodeDesiredConfig{NodeKind: "proxy", NodeID: 2, Revision: 1, ConfigHash: strings.Repeat("b", 64), Format: "f", ConfigJSON: `{"kind":"proxy"}`}).Error)
	// A held orphan key (migration 0061), sealed under the old root key.
	orphanRef := meshsecret.OrphanRef("proxy-3", "zz")
	orphanLabel, orphanAAD, err := meshsecret.LabelAndAAD(meshsecret.KindOrphan, orphanRef)
	require.NoError(t, err)
	orphanSealed, err := meshsecret.SealWith(oldKEK, orphanLabel, orphanAAD, "orphan-key")
	require.NoError(t, err)
	require.NoError(t, db.Create(&model.KernelNodeDesiredConfig{NodeKind: "proxy", NodeID: 3, Revision: 2, ConfigHash: strings.Repeat("c", 64), Format: "f",
		ConfigJSON: `{"kind":"proxy","mesh":{"networks":[{"id":"zz","kind":"legacy","secret":"` + meshsecret.Reference(meshsecret.KindOrphan, orphanRef, orphanSealed) + `"}]}}`}).Error)

	// A key sealed under neither root key fails the whole run, and nothing
	// changes.
	stranger, err := meshsecret.SealWith(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{9}, 32)), rootkey.LabelMeshRegionSecret, "region:3", "stranger")
	require.NoError(t, err)
	require.NoError(t, db.Create(&model.MeshRegion{Code: "na", Name: "na", CIDR: "10.153.0.0/16", SecretSealed: stranger}).Error)
	_, err = meshsecret.Reseal(ctx, db, oldKEK, newKEK)
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "region-key")
	assert.NotContains(t, err.Error(), "stranger")
	assert.NotContains(t, err.Error(), stranger)
	var unchanged model.MeshRegion
	require.NoError(t, db.Where("code = ?", "cn").First(&unchanged).Error)
	assert.Equal(t, regionSealed, unchanged.SecretSealed, "rolled back")
	require.NoError(t, db.Where("code = ?", "na").Delete(&model.MeshRegion{}).Error)

	// Unusable keys are refused before anything is read.
	_, err = meshsecret.Reseal(ctx, db, "", newKEK)
	require.ErrorIs(t, err, meshsecret.ErrNoKEK)
	_, err = meshsecret.Reseal(ctx, db, oldKEK, "bad")
	require.ErrorIs(t, err, meshsecret.ErrNoKEK)

	counts, err := meshsecret.Reseal(ctx, db, oldKEK, newKEK)
	require.NoError(t, err)
	assert.Equal(t, meshsecret.Counts{Regions: 1, Legacy: 1, Desired: 2}, counts)

	var region, empty model.MeshRegion
	require.NoError(t, db.Where("code = ?", "cn").First(&region).Error)
	require.NoError(t, db.Where("code = ?", "eu").First(&empty).Error)
	assert.Empty(t, empty.SecretSealed)
	opened, err := meshsecret.OpenWith(newKEK, rootkey.LabelMeshRegionSecret, "region:1", region.SecretSealed)
	require.NoError(t, err)
	assert.Equal(t, "region-key", opened)
	_, err = meshsecret.OpenWith(oldKEK, rootkey.LabelMeshRegionSecret, "region:1", region.SecretSealed)
	require.Error(t, err, "the old root key no longer opens it")
	var legacy model.MeshLegacyNetwork
	require.NoError(t, db.Where("code = ?", "old").First(&legacy).Error)
	assert.True(t, meshsecret.IsSealed(legacy.SecretSealed))
	opened, err = meshsecret.OpenWith(newKEK, rootkey.LabelMeshLegacySecret, "legacy:old", legacy.SecretSealed)
	require.NoError(t, err)
	assert.Equal(t, "legacy-key", opened)

	// The orphan reference is sealed again under the new root key and stays
	// an orphan.
	var held model.KernelNodeDesiredConfig
	require.NoError(t, db.Where("node_id = ?", 3).First(&held).Error)
	assert.Equal(t, uint64(3), held.Revision)
	assert.NotContains(t, held.ConfigJSON, orphanSealed)
	var heldDoc struct {
		Mesh struct {
			Networks []struct{ Secret string } `json:"networks"`
		} `json:"mesh"`
	}
	require.NoError(t, json.Unmarshal([]byte(held.ConfigJSON), &heldDoc))
	orphanKind, _, orphanBlob, err := meshsecret.ParseReference(heldDoc.Mesh.Networks[0].Secret)
	require.NoError(t, err)
	assert.Equal(t, meshsecret.KindOrphan, orphanKind)
	opened, err = meshsecret.OpenWith(newKEK, orphanLabel, orphanAAD, orphanBlob)
	require.NoError(t, err)
	assert.Equal(t, "orphan-key", opened)
	_, err = meshsecret.OpenWith(oldKEK, orphanLabel, orphanAAD, orphanBlob)
	require.Error(t, err)

	var row model.KernelNodeDesiredConfig
	require.NoError(t, db.Where("node_id = ?", 1).First(&row).Error)
	assert.Contains(t, row.ConfigJSON, meshsecret.Reference(meshsecret.KindRegion, "1", region.SecretSealed))
	assert.Contains(t, row.ConfigJSON, meshsecret.Reference(meshsecret.KindLegacy, "old", legacy.SecretSealed))
	assert.NotContains(t, row.ConfigJSON, regionSealed)
	assert.Contains(t, row.ConfigJSON, meshsecret.Reference(meshsecret.KindLegacy, "gone", legacySealed),
		"a network that no longer exists is not dropped (the Agent would retire it for good); it keeps its reference, which no longer opens")
	assert.NotContains(t, row.ConfigJSON, "region-key")
	assert.Equal(t, uint64(5), row.Revision)
	sum := sha256.Sum256([]byte(row.ConfigJSON))
	assert.Equal(t, hex.EncodeToString(sum[:]), row.ConfigHash)
	var other model.KernelNodeDesiredConfig
	require.NoError(t, db.Where("node_id = ?", 2).First(&other).Error)
	assert.Equal(t, uint64(1), other.Revision, "a configuration without keys is untouched")

	// A second run finds the keys under the old root key gone.
	_, err = meshsecret.Reseal(ctx, db, oldKEK, newKEK)
	require.Error(t, err)
	counts, err = meshsecret.Reseal(ctx, db, newKEK, newKEK)
	require.NoError(t, err)
	assert.Equal(t, 1, counts.Regions)
}
