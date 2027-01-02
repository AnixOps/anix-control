package meshnative_test

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"math"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/AnixOps/anix-control/v5/internal/meshnative"
	"github.com/AnixOps/anix-control/v5/internal/meshsecret"
	"github.com/AnixOps/anix-control/v5/internal/meshsecret/meshsecrettest"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/AnixOps/anix-control/v5/internal/rootkeycheck"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func openDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "native.db")+"?_pragma=busy_timeout(5000)&_txlock=immediate"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(model.MeshModels()...))
	for _, id := range []uint{1, 7, 8} {
		require.NoError(t, db.Create(&model.MeshRegion{ID: id, Code: "r" + string(rune('0'+id))}).Error)
	}
	return db
}

func TestEnsureNetworkAndCAKey(t *testing.T) {
	meshsecrettest.Use(t)
	db := openDB(t)
	ctx := context.Background()
	now := time.Now().UTC()

	network, err := meshnative.EnsureNetwork(ctx, db, 7, now)
	require.NoError(t, err)
	assert.Len(t, network.NetworkID, 32)
	assert.Equal(t, model.MeshNativeStateOff, network.State)
	again, err := meshnative.EnsureNetwork(ctx, db, 7, now.Add(time.Hour))
	require.NoError(t, err)
	assert.Equal(t, network.NetworkID, again.NetworkID)
	other, err := meshnative.EnsureNetwork(ctx, db, 8, now)
	require.NoError(t, err)
	assert.NotEqual(t, network.NetworkID, other.NetworkID)

	var keys []model.MeshNativeCAKey
	require.NoError(t, db.Order("id").Find(&keys).Error)
	require.Len(t, keys, 2)
	signer, err := meshnative.CASigner(ctx, db, network.ID, 1)
	require.NoError(t, err)
	public, err := base64.StdEncoding.DecodeString(keys[0].PublicKey)
	require.NoError(t, err)
	assert.Equal(t, ed25519.PublicKey(public), signer.Public())

	encoded, err := json.Marshal(keys[0])
	require.NoError(t, err)
	assert.NotContains(t, string(encoded), keys[0].PrivateSealed)

	// A sealed key opens only as the key of its own network and id.
	_, err = meshsecret.OpenNativeCAKey(other.NetworkID, 1, keys[0].PrivateSealed)
	assert.ErrorIs(t, err, meshsecret.ErrUnseal)
	_, err = meshsecret.OpenNativeCAKey(network.NetworkID, 2, keys[0].PrivateSealed)
	assert.ErrorIs(t, err, meshsecret.ErrUnseal)
}

func TestEnsureNetworkWithoutRootKeyCreatesNothing(t *testing.T) {
	meshsecrettest.Use(t, "")
	db := openDB(t)
	_, err := meshnative.EnsureNetwork(context.Background(), db, 1, time.Now())
	require.ErrorIs(t, err, meshsecret.ErrNoKEK)
	var count int64
	require.NoError(t, db.Model(&model.MeshNativeNetwork{}).Count(&count).Error)
	assert.Zero(t, count)
}

func TestListenPorts(t *testing.T) {
	meshsecrettest.Use(t)
	db := openDB(t)
	ctx := context.Background()
	responder := 11022
	require.NoError(t, db.Create(&model.MeshLegacyNetwork{Code: "old", Name: "Old", ListenPort: 11021}).Error)
	require.NoError(t, db.Create(&model.MeshSettings{ID: 1, ResponderPort: &responder}).Error)
	network, err := meshnative.EnsureNetwork(ctx, db, 1, time.Now())
	require.NoError(t, err)
	assert.Equal(t, 11020, network.ListenPort)
	network, err = meshnative.EnsureNetwork(ctx, db, 7, time.Now())
	require.NoError(t, err)
	assert.Equal(t, 11023, network.ListenPort, "the legacy network's and the responder's port are skipped")
	require.Error(t, db.Model(&network).Update("listen_port", 11020).Error, "two networks never share a port")

	_, err = meshnative.EnsureNetwork(ctx, db, 99, time.Now())
	assert.ErrorIs(t, err, meshnative.ErrNoRegion)
}

func TestAllocateNodeID(t *testing.T) {
	meshsecrettest.Use(t)
	db := openDB(t)
	ctx := context.Background()
	now := time.Now().UTC()
	network, err := meshnative.EnsureNetwork(ctx, db, 1, now)
	require.NoError(t, err)

	first, err := meshnative.AllocateNodeID(ctx, db, network.ID, "node:proxy-1", now)
	require.NoError(t, err)
	assert.Equal(t, uint32(1), first)
	var wait sync.WaitGroup
	ids := make([]uint32, 8)
	for i := range ids {
		wait.Add(1)
		go func() {
			defer wait.Done()
			id, err := meshnative.AllocateNodeID(ctx, db, network.ID, "device:"+string(rune('1'+i%4)), now)
			assert.NoError(t, err)
			ids[i] = id
		}()
	}
	wait.Wait()
	assert.ElementsMatch(t, []uint32{2, 2, 3, 3, 4, 4, 5, 5}, ids)
	same, err := meshnative.AllocateNodeID(ctx, db, network.ID, "node:proxy-1", now)
	require.NoError(t, err)
	assert.Equal(t, first, same)

	require.NoError(t, db.Model(&network).Update("next_node_id", uint64(math.MaxUint32)+1).Error)
	_, err = meshnative.AllocateNodeID(ctx, db, network.ID, "node:proxy-2", now)
	assert.ErrorIs(t, err, meshnative.ErrNodeIDs)
	_, err = meshnative.AllocateNodeID(ctx, db, network.ID+100, "node:proxy-2", now)
	assert.ErrorIs(t, err, meshnative.ErrNoNetwork)
}

func TestResealAndRootKeyCheckCoverCAKeys(t *testing.T) {
	meshsecrettest.Use(t)
	db := openDB(t)
	ctx := context.Background()
	network, err := meshnative.EnsureNetwork(ctx, db, 1, time.Now())
	require.NoError(t, err)
	before, err := meshnative.CASigner(ctx, db, network.ID, 1)
	require.NoError(t, err)

	right, other := decode(t, meshsecrettest.KEK), decode(t, meshsecrettest.Other)
	require.NoError(t, rootkeycheck.Check(ctx, db, right, nil))
	var mismatch *rootkeycheck.Mismatch
	require.ErrorAs(t, rootkeycheck.Check(ctx, db, other, nil), &mismatch)
	assert.Equal(t, "mesh native CA key", mismatch.What)

	counts, err := meshsecret.Reseal(ctx, db, meshsecrettest.KEK, meshsecrettest.Other)
	require.NoError(t, err)
	assert.Equal(t, 1, counts.NativeCA)
	require.NoError(t, rootkeycheck.Check(ctx, db, other, nil))
	meshsecrettest.Use(t, meshsecrettest.Other)
	after, err := meshnative.CASigner(ctx, db, network.ID, 1)
	require.NoError(t, err)
	assert.Equal(t, before, after)
}

func decode(t *testing.T, value string) []byte {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString(value)
	require.NoError(t, err)
	return raw
}
