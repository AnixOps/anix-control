package meshregion

import (
	"context"
	"testing"
	"time"

	"github.com/AnixOps/anix-control/sdk/agentcontrol"
	"github.com/AnixOps/anix-control/v5/internal/meshnative"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A suspended member leaves native_keys too, so that the compatibility plane
// does not admit it once the native protocol is switched off.
func TestSuspendedMemberLeavesNativeKeys(t *testing.T) {
	db := openDB(t)
	ctx, now := context.Background(), time.Now()
	region := model.MeshRegion{Code: "nx", Name: "nx", CIDR: "10.190.0.0/16", Enabled: true, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, db.Create(&region).Error)
	node := agentcontrol.AgentNode{Kind: agentcontrol.NodeKindProxy, ID: 1}
	member, err := AddNode(ctx, db, region.ID, node, false, now)
	require.NoError(t, err)
	require.NoError(t, db.Model(&model.MeshMember{}).Where("id = ?", member.ID).Update("static_key", "node-key").Error)
	address, key := "10.190.200.1", "device-key"
	device := model.MeshDevice{RegionID: region.ID, Hostname: "phone", Address: &address, StaticKey: &key, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, db.Create(&device).Error)
	require.NoError(t, db.Create(&model.MeshDeviceToken{DeviceID: device.ID, TokenHash: "h", CreatedAt: now}).Error)
	network, err := meshnative.EnsureNetwork(ctx, db, region.ID, now)
	require.NoError(t, err)
	list := func() []string {
		keys, err := nativeKeys(db, []uint{region.ID})
		require.NoError(t, err)
		return keys[region.ID]
	}
	require.Equal(t, []string{"device-key", "node-key"}, list())
	told := 0
	t.Cleanup(OnChange(func([]agentcontrol.AgentNode) { told++ }))

	require.NoError(t, meshnative.Suspend(ctx, db, network.ID, meshnative.DeviceMember(device.ID), now))
	assert.Equal(t, []string{"node-key"}, list())
	assert.Equal(t, 1, told)
	require.NoError(t, meshnative.Suspend(ctx, db, network.ID, meshnative.NodeMember(node.String()), now))
	assert.Empty(t, list())
	require.NoError(t, meshnative.Resume(ctx, db, network.ID, meshnative.DeviceMember(device.ID), now))
	assert.Equal(t, []string{"device-key"}, list())
	assert.Equal(t, 3, told)
}
