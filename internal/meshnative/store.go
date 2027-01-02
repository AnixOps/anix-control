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
	// DefaultListenPort is the first listen port a network gets.
	DefaultListenPort = 11020

	// listenPortLock is the PostgreSQL advisory lock of the choice of a
	// listen port.
	listenPortLock = 0x6d6e7074 // "mnpt"

	firstCAKeyID = 1
	// caLifetime is how long a CA key is valid. It is longer than any
	// certificate (30 days at most) by far; a CA is replaced by adding a
	// second key, not by waiting for this.
	caLifetime = 10 * 365 * 24 * time.Hour
)

var (
	// ErrNoNetwork: the native network does not exist.
	ErrNoNetwork = errors.New("mesh native: no such network")
	// ErrNoRegion: the region does not exist.
	ErrNoRegion = errors.New("mesh native: no such region")
	// ErrListenPorts: no listen port is left for another network.
	ErrListenPorts = errors.New("mesh native: no listen port left")
	// ErrNodeIDs: the network has given out every node id.
	ErrNodeIDs = errors.New("mesh native: no node id left")
	// ErrCAKey: the stored CA key does not match its public key.
	ErrCAKey = errors.New("mesh native: the stored CA key is inconsistent")
)

// EnsureNetwork answers the native network of the region, creating it, off,
// with a random network id, its first CA key and the first free listen port.
// Concurrent calls create one. It needs the root key (meshsecret.KEK) only to
// create.
func EnsureNetwork(ctx context.Context, db *gorm.DB, regionID uint, now time.Time) (model.MeshNativeNetwork, error) {
	var network model.MeshNativeNetwork
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// The region's row is locked until the end (PostgreSQL), so that the
		// region is not deleted meanwhile, which would leave a network and a
		// CA key without a region, and calls for one region are serial.
		query := tx
		if tx.Name() == "postgres" {
			query = tx.Clauses(clause.Locking{Strength: "UPDATE"})
		}
		var regions []model.MeshRegion
		if err := query.Select("id").Where("id = ?", regionID).Limit(1).Find(&regions).Error; err != nil {
			return err
		}
		if len(regions) == 0 {
			return ErrNoRegion
		}
		var existing []model.MeshNativeNetwork
		if err := tx.Where("region_id = ?", regionID).Limit(1).Find(&existing).Error; err != nil {
			return err
		}
		if len(existing) == 1 {
			network = existing[0]
			return nil
		}
		port, err := freeListenPort(tx)
		if err != nil {
			return err
		}
		var id [16]byte
		if _, err := rand.Read(id[:]); err != nil {
			return fmt.Errorf("mesh native: random network id: %w", err)
		}
		network = model.MeshNativeNetwork{
			RegionID: regionID, NetworkID: hex.EncodeToString(id[:]), State: model.MeshNativeStateOff,
			NextNodeID: 1, ListenPort: port, StateChangedAt: now, CreatedAt: now, UpdatedAt: now,
		}
		if err := tx.Create(&network).Error; err != nil {
			return err
		}
		return createCAKey(tx, network, firstCAKeyID, now)
	})
	if err != nil {
		return model.MeshNativeNetwork{}, err
	}
	return network, nil
}

// freeListenPort answers the first port from DefaultListenPort up that no
// native or legacy network listens on and that is not the saved responder or
// transition port. What else a member listens on is for the check before the
// network is switched on (agent-contract.md section 7.3, port_conflict).
func freeListenPort(tx *gorm.DB) (int, error) {
	if tx.Name() == "postgres" {
		// Held until the transaction ends: two networks created at the same
		// time do not choose one port.
		if err := tx.Exec("SELECT pg_advisory_xact_lock(?)", listenPortLock).Error; err != nil {
			return 0, err
		}
	}
	taken := map[int]bool{}
	for _, table := range []any{&model.MeshNativeNetwork{}, &model.MeshLegacyNetwork{}} {
		var ports []int
		if err := tx.Model(table).Pluck("listen_port", &ports).Error; err != nil {
			return 0, err
		}
		for _, port := range ports {
			taken[port] = true
		}
	}
	var settings []model.MeshSettings
	if err := tx.Select("responder_port", "transition_port").Find(&settings).Error; err != nil {
		return 0, err
	}
	for _, row := range settings {
		for _, port := range []*int{row.ResponderPort, row.TransitionPort} {
			if port != nil {
				taken[*port] = true
			}
		}
	}
	for port := DefaultListenPort; port <= math.MaxUint16; port++ {
		if !taken[port] {
			return port, nil
		}
	}
	return 0, ErrListenPorts
}

// DeleteNetwork deletes the native network of the region with everything that
// hangs off it, the sealed CA keys included; a region without one is no error.
// It is part of deleting the region: tx is the transaction that holds the
// region's row.
func DeleteNetwork(tx *gorm.DB, regionID uint) error {
	// Writing the row first locks it, as in AllocateNodeID: nothing is added
	// to the network between the deletes below.
	if err := tx.Exec("UPDATE v5_mesh_native_network SET next_node_id = next_node_id WHERE region_id = ?", regionID).Error; err != nil {
		return err
	}
	var ids []uint
	if err := tx.Model(&model.MeshNativeNetwork{}).Where("region_id = ?", regionID).Pluck("id", &ids).Error; err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	for _, table := range model.MeshNativeModels() {
		if _, network := table.(*model.MeshNativeNetwork); network {
			continue
		}
		if err := tx.Where("native_id IN ?", ids).Delete(table).Error; err != nil {
			return err
		}
	}
	return tx.Where("id IN ?", ids).Delete(&model.MeshNativeNetwork{}).Error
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
