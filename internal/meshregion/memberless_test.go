package meshregion

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/stretchr/testify/require"
)

// A node that is in no region and not waiting for one reports platform and
// features with no networks (Agent #223): the report is accepted and kept as
// platform and features only; no member, region row, address or error comes
// of it.
func TestMemberlessStatusIsAcceptedAndKeepsPlatformAndFeatures(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	cn := region(t, db, "cn", "10.150.0.0/16")
	_, err := AddNode(ctx, db, cn.ID, proxy(1), false, now)
	require.NoError(t, err)

	report := `{"networks":[],"platform":"windows","features":["mesh_legacy_keep","mesh"],"instance_id":"2f6d7c1e-0b8a-4c55-9e0e-6a1f3b9d2c10","takeover":{"found":true}}`
	require.NoError(t, RecordStatus(ctx, db, proxy(2), []byte(report), now, now))

	var stored model.MeshStatus
	require.NoError(t, db.Where("node_ref = ?", "proxy-2").Take(&stored).Error)
	var kept map[string]any
	require.NoError(t, json.Unmarshal([]byte(stored.Payload), &kept))
	require.Equal(t, map[string]any{"networks": []any{}, "platform": "windows", "features": []any{"mesh_legacy_keep", "mesh"}}, kept)
	require.Equal(t, "windows", reportedPlatform(stored.Payload))
	require.True(t, reportedFeatures(stored.Payload)["mesh_legacy_keep"])

	// Not a member: no member row, no auto node, no member view.
	var members, marks int64
	require.NoError(t, db.Model(&model.MeshMember{}).Where("node_ref = ?", "proxy-2").Count(&members).Error)
	require.NoError(t, db.Model(&model.MeshAutoNode{}).Where("node_ref = ?", "proxy-2").Count(&marks).Error)
	require.Zero(t, members+marks)
	regions, err := List(ctx, db)
	require.NoError(t, err)
	require.Len(t, regions, 1)
	require.Len(t, regions[0].Members, 1)
	require.Equal(t, "proxy-1", regions[0].Members[0].NodeRef)

	// The next report replaces it.
	require.NoError(t, RecordStatus(ctx, db, proxy(2), []byte(`{"networks":[],"platform":"linux","features":[]}`), now.Add(1), now.Add(1)))
	require.NoError(t, db.Where("node_ref = ?", "proxy-2").Take(&stored).Error)
	require.Equal(t, "linux", reportedPlatform(stored.Payload))
	require.Empty(t, reportedFeatures(stored.Payload))
}

// A node outside every region that reports networks is still refused: only
// the empty report is the memberless form.
func TestMemberlessStatusWithNetworksIsStillRefused(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	report := `{"networks":[{"id":"cn","running":true}],"platform":"linux","features":["mesh"]}`
	require.ErrorIs(t, RecordStatus(ctx, db, proxy(3), []byte(report), now, now), ErrNotMember)
	var count int64
	require.NoError(t, db.Model(&model.MeshStatus{}).Where("node_ref = ?", "proxy-3").Count(&count).Error)
	require.Zero(t, count)
	require.Error(t, RecordStatus(ctx, db, proxy(3), []byte(`{"platform":"linux"}`), now, now), "a networks array is still required")
}

// mesh_legacy_keep is an Agent feature, not a kernel capability: a bridge
// node whose features list it next to mesh_external_bridge, or lists it
// alone, is not flagged as unsupported.
func TestAgentOnlyFeatureIsNotAKernelCapability(t *testing.T) {
	require.Equal(t, map[string]bool{"mesh_external_bridge": true}, reportedKernelFeatures(`{"features":["mesh_legacy_keep","mesh_external_bridge"]}`))
	require.Empty(t, reportedKernelFeatures(`{"features":["mesh_legacy_keep"]}`))
	require.Equal(t, map[string]bool{"mesh_external_bridge": true}, reportedKernelFeatures(`{"features":["mesh_hold","mesh_external_bridge"]}`))
	require.Empty(t, reportedKernelFeatures(`{"features":["mesh_hold"]}`))
	require.Empty(t, reportedKernelFeatures(`{"features":["mesh_native"]}`))

	db := openDB(t)
	ctx := context.Background()
	cn := region(t, db, "cn", "10.150.0.0/24")
	for _, i := range []uint32{1, 2} {
		_, err := AddNode(ctx, db, cn.ID, proxy(i), false, now)
		require.NoError(t, err)
	}
	_, err := CreateBridge(ctx, db, BridgeInput{Node: "proxy-1", Interface: "eth1", Routes: []string{"192.168.50.0/24"}, Allow: []string{"node:proxy-2"}}, now)
	require.NoError(t, err)

	for _, features := range []string{
		`["mesh_legacy_keep","mesh","mesh_native_keys","mesh_external_bridge"]`,
		`["mesh_legacy_keep"]`,
		`["mesh_hold"]`,
		`["mesh_hold","mesh_external_bridge"]`,
	} {
		report := `{"features":` + features + `,"platform":"linux","networks":[{"id":"cn","running":true}]}`
		require.NoError(t, RecordStatus(ctx, db, proxy(1), []byte(report), now, now))
		require.NotContains(t, bridgeView(t, db, "proxy-1").Warnings, WarningBridgeUnsupported, features)
	}

	// A kernel that lists other capabilities but not the bridge still is.
	report := `{"features":["mesh_legacy_keep","mesh"],"networks":[{"id":"cn","running":true}]}`
	require.NoError(t, RecordStatus(ctx, db, proxy(1), []byte(report), now, now))
	require.Contains(t, bridgeView(t, db, "proxy-1").Warnings, WarningBridgeUnsupported)
}

// An Agent that sends kernel_features (Agent #224) names the kernel's
// capabilities there; the Agent's own features say nothing of the kernel.
func TestBridgeUnsupportedUsesKernelFeatures(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	cn := region(t, db, "cn", "10.150.0.0/24")
	for _, i := range []uint32{1, 2} {
		_, err := AddNode(ctx, db, cn.ID, proxy(i), false, now)
		require.NoError(t, err)
	}
	_, err := CreateBridge(ctx, db, BridgeInput{Node: "proxy-1", Interface: "eth1", Routes: []string{"192.168.50.0/24"}, Allow: []string{"node:proxy-2"}}, now)
	require.NoError(t, err)
	networks := `"networks":[{"id":"cn","running":true}]`
	warned := func(report string) bool {
		require.NoError(t, RecordStatus(ctx, db, proxy(1), []byte(report), now, now))
		return slices.Contains(bridgeView(t, db, "proxy-1").Warnings, WarningBridgeUnsupported)
	}

	// The kernel lists the bridge; the Agent features do not.
	require.False(t, warned(`{"features":["mesh_hold"],"kernel_features":["mesh","mesh_external_bridge"],`+networks+`}`))
	// The kernel lists other capabilities only, whatever the Agent says.
	require.True(t, warned(`{"features":["mesh_external_bridge"],"kernel_features":["mesh"],`+networks+`}`))
	// Empty: the kernel status was unreadable, so nothing is known.
	require.False(t, warned(`{"features":["mesh_hold"],"kernel_features":[],`+networks+`}`))
	// No key: the older reading of features.
	require.False(t, warned(`{"features":["mesh_hold","mesh_external_bridge"],`+networks+`}`))
	require.True(t, warned(`{"features":["mesh_hold","mesh"],`+networks+`}`))

	require.Equal(t, map[string]bool{"mesh": true}, reportedKernelFeatures(`{"features":["mesh_external_bridge"],"kernel_features":["mesh"]}`))
	require.Empty(t, reportedKernelFeatures(`{"features":["mesh_external_bridge"],"kernel_features":[]}`))
}
