package meshregion

import (
	"context"
	"testing"
	"time"

	"github.com/AnixOps/anix-control/v5/internal/meshnative"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// Deleting a region deletes its native network with every row that hangs off
// it, and leaves the network of another region alone.
func TestDeleteRegionDeletesTheNativeNetwork(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	now := time.Now().UTC()
	var ids []uint
	for _, code := range []string{"nx", "ny"} {
		region := model.MeshRegion{Code: code, Name: code, CIDR: code, CreatedAt: now, UpdatedAt: now}
		require.NoError(t, db.Create(&region).Error)
		network, err := meshnative.EnsureNetwork(ctx, db, region.ID, now)
		require.NoError(t, err)
		_, err = meshnative.AllocateNodeID(ctx, db, network.ID, "node:proxy-1", now)
		require.NoError(t, err)
		for _, row := range []any{
			&model.MeshNativeCertificate{NativeID: network.ID, NodeID: 1, Generation: 1, Certificate: []byte{1}},
			&model.MeshNativeRevocation{NativeID: network.ID, NodeID: 1, MinGeneration: 1},
			&model.MeshNativeSuspension{NativeID: network.ID, NodeID: 1},
			&model.MeshNativeGraph{NativeID: network.ID, Version: 1, Manifest: []byte{1}},
			&model.MeshNativePage{NativeID: network.ID, Hash: "h", Data: []byte{1}},
			&model.MeshNativeNonce{NativeID: network.ID, MemberRef: "node:proxy-1", NonceHash: code},
		} {
			require.NoError(t, db.Create(row).Error)
		}
		ids = append(ids, region.ID)
	}
	require.NoError(t, DeleteRegion(ctx, db, ids[0]))
	for _, table := range model.MeshNativeModels() {
		var count int64
		require.NoError(t, db.Model(table).Count(&count).Error)
		require.EqualValues(t, 1, count, "%T", table)
	}
	_, err := meshnative.EnsureNetwork(ctx, db, ids[0], now)
	require.ErrorIs(t, err, meshnative.ErrNoRegion)
}

// Networks created at the same time get different ports, a region deleted
// meanwhile leaves no network, and node ids stay distinct.
func TestPostgresConcurrentNativeNetworks(t *testing.T) {
	db := openPostgres(t)
	ctx := context.Background()
	now := time.Now().UTC()
	var fns []func() error
	for i := range 6 {
		region := model.MeshRegion{Code: string(rune('a' + i)), Name: "r", CIDR: string(rune('a' + i)), CreatedAt: now, UpdatedAt: now}
		require.NoError(t, db.Create(&region).Error)
		for range 2 {
			fns = append(fns, func() error { _, err := meshnative.EnsureNetwork(ctx, db, region.ID, now); return err })
		}
	}
	for _, err := range together(fns...) {
		require.NoError(t, err)
	}
	var networks []model.MeshNativeNetwork
	require.NoError(t, db.Order("listen_port").Find(&networks).Error)
	require.Len(t, networks, 6)
	for i, network := range networks {
		require.Equal(t, meshnative.DefaultListenPort+i, network.ListenPort)
	}

	fns = nil
	for i := range 6 {
		region := model.MeshRegion{Code: string(rune('m' + i)), Name: "r", CIDR: string(rune('m' + i)), CreatedAt: now, UpdatedAt: now}
		require.NoError(t, db.Create(&region).Error)
		fns = append(fns,
			func() error { _, _ = meshnative.EnsureNetwork(ctx, db, region.ID, now); return nil },
			func() error { return DeleteRegion(ctx, db, region.ID) },
			func() error { return allocateNode(db, networks[0].ID, string(rune('a'+i)), now) })
	}
	for _, err := range together(fns...) {
		require.NoError(t, err)
	}
	for _, table := range []any{&model.MeshNativeNetwork{}, &model.MeshNativeCAKey{}} {
		var count int64
		require.NoError(t, db.Model(table).Count(&count).Error)
		require.EqualValues(t, 6, count, "%T", table)
	}
	var nodes int64
	require.NoError(t, db.Model(&model.MeshNativeNode{}).Distinct("node_id").Count(&nodes).Error)
	require.EqualValues(t, 6, nodes)
}

func allocateNode(db *gorm.DB, id uint, member string, now time.Time) error {
	_, err := meshnative.AllocateNodeID(context.Background(), db, id, "node:"+member, now)
	return err
}
