// Package meshnative is the panel side of the native mesh protocol: the
// network of a region, its CA key and the node ids of its members. The byte
// formats are internal/meshnative/wire, the tables internal/model
// (mesh_native.go).
//
// The protocol is still being built: whatever exposes it (a route, a worker, a
// field sent to a node or device) checks features.Enabled(Feature) first.
package meshnative

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/AnixOps/anix-control/v5/internal/meshsecret"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Feature is the feature gate of the native protocol (internal/features).
const Feature = "mesh-native"

const (
	firstCAKeyID = 1
	// caLifetime is how long a CA key is valid. It is longer than any
	// certificate (30 days at most) by far; a CA is replaced by adding a
	// second key, not by waiting for this.
	caLifetime = 10 * 365 * 24 * time.Hour
)

var (
	// ErrNoNetwork: the native network does not exist.
	ErrNoNetwork = errors.New("mesh native: no such network")
	// ErrNodeIDs: the network has given out every node id.
	ErrNodeIDs = errors.New("mesh native: no node id left")
	// ErrCAKey: the stored CA key does not match its public key.
	ErrCAKey = errors.New("mesh native: the stored CA key is inconsistent")
)

// EnsureNetwork answers the native network of the region, creating it, off,
// with a random network id and its first CA key. Concurrent calls create one.
// It needs the root key (meshsecret.KEK) only to create.
func EnsureNetwork(ctx context.Context, db *gorm.DB, regionID uint, now time.Time) (model.MeshNativeNetwork, error) {
	var network model.MeshNativeNetwork
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var id [16]byte
		if _, err := rand.Read(id[:]); err != nil {
			return fmt.Errorf("mesh native: random network id: %w", err)
		}
		created := model.MeshNativeNetwork{
			RegionID: regionID, NetworkID: hex.EncodeToString(id[:]), State: model.MeshNativeStateOff,
			NextNodeID: 1, StateChangedAt: now, CreatedAt: now, UpdatedAt: now,
		}
		result := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "region_id"}}, DoNothing: true}).Create(&created)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return tx.Where("region_id = ?", regionID).Take(&network).Error
		}
		network = created
		return createCAKey(tx, created, firstCAKeyID, now)
	})
	if err != nil {
		return model.MeshNativeNetwork{}, err
	}
	return network, nil
}

// createCAKey generates a CA key and stores it sealed.
func createCAKey(tx *gorm.DB, network model.MeshNativeNetwork, keyID uint8, now time.Time) error {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return fmt.Errorf("mesh native: CA key: %w", err)
	}
	defer clear(private) // best effort, as in meshsecret
	sealed, err := meshsecret.SealNativeCAKey(network.NetworkID, keyID, private)
	if err != nil {
		return err
	}
	return tx.Create(&model.MeshNativeCAKey{
		NativeID: network.ID, KeyID: keyID, PublicKey: base64.StdEncoding.EncodeToString(public),
		PrivateSealed: sealed, NotAfter: now.Add(caLifetime), CreatedAt: now,
	}).Error
}

// CASigner opens the private CA key keyID of the network. The caller zeroes it
// once it has signed.
func CASigner(ctx context.Context, db *gorm.DB, nativeID uint, keyID uint8) (ed25519.PrivateKey, error) {
	var network model.MeshNativeNetwork
	if err := db.WithContext(ctx).Take(&network, nativeID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNoNetwork
		}
		return nil, err
	}
	var row model.MeshNativeCAKey
	if err := db.WithContext(ctx).Where("native_id = ? AND key_id = ?", nativeID, keyID).Take(&row).Error; err != nil {
		return nil, fmt.Errorf("mesh native: CA key %d: %w", keyID, err)
	}
	key, err := meshsecret.OpenNativeCAKey(network.NetworkID, keyID, row.PrivateSealed)
	if err != nil {
		return nil, err
	}
	public, ok := key.Public().(ed25519.PublicKey)
	if !ok || base64.StdEncoding.EncodeToString(public) != row.PublicKey {
		clear(key)
		return nil, ErrCAKey
	}
	return key, nil
}

// AllocateNodeID answers the node id of the member memberRef ("node:<node
// ref>" or "device:<device id>") in the network, giving it the next one the
// first time. An id is never given to another member.
func AllocateNodeID(ctx context.Context, db *gorm.DB, nativeID uint, memberRef string, now time.Time) (uint32, error) {
	var nodeID uint32
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Writing the network row first locks it (PostgreSQL) or the database
		// (SQLite) until the end, so allocations of one network are serial.
		locked := tx.Exec("UPDATE v5_mesh_native_network SET next_node_id = next_node_id WHERE id = ?", nativeID)
		if locked.Error != nil {
			return locked.Error
		}
		if locked.RowsAffected == 0 {
			return ErrNoNetwork
		}
		var existing []model.MeshNativeNode
		if err := tx.Where("native_id = ? AND member_ref = ?", nativeID, memberRef).Limit(1).Find(&existing).Error; err != nil {
			return err
		}
		if len(existing) == 1 {
			nodeID = existing[0].NodeID
			return nil
		}
		var network model.MeshNativeNetwork
		if err := tx.Take(&network, nativeID).Error; err != nil {
			return err
		}
		if network.NextNodeID == 0 || network.NextNodeID > math.MaxUint32 {
			return ErrNodeIDs
		}
		nodeID = uint32(network.NextNodeID)
		if err := tx.Create(&model.MeshNativeNode{NativeID: nativeID, NodeID: nodeID, MemberRef: memberRef, CreatedAt: now, UpdatedAt: now}).Error; err != nil {
			return err
		}
		return tx.Model(&network).Updates(map[string]any{"next_node_id": network.NextNodeID + 1, "updated_at": now}).Error
	})
	if err != nil {
		return 0, err
	}
	return nodeID, nil
}
