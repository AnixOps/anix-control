package meshsecret

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"strconv"

	"github.com/AnixOps/anix-control/v5/internal/rootkey"
	"gorm.io/gorm"
)

// The CA keys of the native mesh protocol (v5_mesh_native_ca_key): what is
// sealed is the 32 byte Ed25519 seed, with the label
// rootkey.LabelMeshNativeCA and the additional data
// "native-ca:<network id>:<key id>", so that a sealed key opens only as the
// key of its own network and id. No reference to it is ever stored in a
// desired configuration: the key never leaves Control.

// nativeCAData is the row's part of the additional data.
func nativeCAData(networkID string, keyID uint8) string {
	return "native-ca:" + networkID + ":" + strconv.Itoa(int(keyID))
}

// SealNativeCAKey seals the seed of key under KEK.
func SealNativeCAKey(networkID string, keyID uint8, key ed25519.PrivateKey) (string, error) {
	if len(key) != ed25519.PrivateKeySize {
		return "", errors.New("meshsecret: not an Ed25519 private key")
	}
	seed := key.Seed()
	defer clear(seed) // best effort, as in SealWith
	return SealWith(KEK(), rootkey.LabelMeshNativeCA, nativeCAData(networkID, keyID), string(seed))
}

// OpenNativeCAKey opens a CA key under KEK. The caller zeroes it after use.
func OpenNativeCAKey(networkID string, keyID uint8, sealed string) (ed25519.PrivateKey, error) {
	return openNativeCAKey(KEK(), networkID, keyID, sealed)
}

func openNativeCAKey(kek, networkID string, keyID uint8, sealed string) (ed25519.PrivateKey, error) {
	seed, err := openBytes(kek, rootkey.LabelMeshNativeCA, nativeCAData(networkID, keyID), sealed)
	if err != nil {
		return nil, err
	}
	defer clear(seed)
	if len(seed) != ed25519.SeedSize {
		return nil, ErrCorrupt
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

type nativeCARow struct {
	ID            uint
	NetworkID     string
	KeyID         uint8
	PrivateSealed string
}

// nativeCAKeys reads every sealed CA key with its network's id. A database
// before 0072_mesh_native has none.
func nativeCAKeys(tx *gorm.DB) ([]nativeCARow, error) {
	if !tx.Migrator().HasTable(tableCAKey) {
		return nil, nil
	}
	var rows []nativeCARow
	err := tx.Raw("SELECT k.id, n.network_id, k.key_id, k.private_sealed FROM " + tableCAKey +
		" k LEFT JOIN " + tableNative + " n ON n.id = k.native_id ORDER BY k.id").Scan(&rows).Error
	return rows, err
}

func resealNativeCAKeys(tx *gorm.DB, oldKEK, newKEK string) (int, error) {
	rows, err := nativeCAKeys(tx)
	if err != nil {
		return 0, err
	}
	for _, row := range rows {
		key, err := openNativeCAKey(oldKEK, row.NetworkID, row.KeyID, row.PrivateSealed)
		if err != nil {
			return 0, fmt.Errorf("native CA key %d: it does not open under the old root key: %w", row.ID, err)
		}
		seed := key.Seed()
		sealed, err := SealWith(newKEK, rootkey.LabelMeshNativeCA, nativeCAData(row.NetworkID, row.KeyID), string(seed))
		clear(seed)
		clear(key)
		if err != nil {
			return 0, fmt.Errorf("native CA key %d: %w", row.ID, err)
		}
		if err := tx.Exec("UPDATE "+tableCAKey+" SET private_sealed = ? WHERE id = ?", sealed, row.ID).Error; err != nil {
			return 0, err
		}
	}
	return len(rows), nil
}

// VerifyNativeCAKeys opens every native CA key under the root key's bytes kek,
// keeping nothing of them (internal/rootkeycheck). It answers whether there
// was a key to open.
func VerifyNativeCAKeys(ctx context.Context, db *gorm.DB, kek []byte) (bool, error) {
	root, err := rootkey.FromBytes(kek)
	if err != nil {
		return false, err
	}
	rows, err := nativeCAKeys(db.WithContext(ctx))
	if err != nil {
		return false, err
	}
	for _, row := range rows {
		key, err := openNativeCAKey(root.Base64(), row.NetworkID, row.KeyID, row.PrivateSealed)
		if err != nil {
			return false, fmt.Errorf("native CA key %d: %w", row.ID, err)
		}
		clear(key)
	}
	return len(rows) > 0, nil
}
