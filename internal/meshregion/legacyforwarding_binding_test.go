package meshregion

import (
	"bytes"
	"context"
	"encoding/base64"
	"maps"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/AnixOps/anix-control/v5/internal/model"
)

func TestLegacyForwardingBindingUsesTheCompletedControlMember(t *testing.T) {
	db, home, remote := legacyEnv(t)
	ctx := context.Background()
	node := proxy(1)
	member, err := AddNode(ctx, db, home.ID, node, false, now)
	require.NoError(t, err)
	key := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32))
	require.NoError(t, db.Model(&model.MeshMember{}).Where("id = ?", member.ID).Update("static_key", key).Error)
	member.StaticKey = &key
	legacy := newLegacy(t, db)
	input := LegacyBridgeInput{Node: node.String(), Address: "10.126.0.5"}
	bridge, err := AddLegacyBridge(ctx, db, legacy.ID, input, now)
	require.NoError(t, err)
	settings, err := loadSettings(db)
	require.NoError(t, err)
	regions := []model.MeshRegion{home, remote}
	read := func(t *testing.T) ([]legacyDelivery, []map[string]any) {
		t.Helper()
		deliveries, err := legacyDeliveries(db, node.String())
		require.NoError(t, err)
		document, err := NodeMember(db, node)
		require.NoError(t, err)
		require.NotContains(t, document, "legacy_forwarding")
		networks, ok := document["networks"].([]map[string]any)
		require.True(t, ok)
		require.Len(t, networks, 2)
		return deliveries, networks
	}
	deliveries, networks := read(t)
	first, err := bindLegacyForwardingForHome(node, member, regions, settings, deliveries, networks)
	require.NoError(t, err)
	require.Len(t, first.pairs, 1)
	scope := first.pairs[0]
	require.Equal(t, bridge.ID, scope.bridgeID)
	require.Equal(t, home.ID, scope.managedID)
	require.Equal(t, legacy.ID, scope.legacyID)
	require.Equal(t, "mesh-cn", scope.managedTag)
	require.Equal(t, "mesh-old", scope.legacyTag)
	require.Equal(t, netip.MustParsePrefix(member.Address+"/16"), scope.managedAddress)
	require.Equal(t, netip.MustParsePrefix(input.Address+"/16"), scope.legacyAddress)
	require.Equal(t, first.plan.Pairs[0].Digest, scope.digest)

	_, err = bindLegacyForwardingForHome(node, member, regions, settings, deliveries, networks[:1])
	require.ErrorIs(t, err, ErrInvalid, "withholding the paired item cannot grant forwarding")
	_, err = bindLegacyForwardingForHome(node, member, regions, settings, deliveries, append(networks, networks[1]))
	require.ErrorIs(t, err, ErrInvalid, "a repeated final id is ambiguous")
	changed := []map[string]any{maps.Clone(networks[0]), maps.Clone(networks[1])}
	changed[0]["native_keys"] = []string{base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{2}, 32))}
	_, err = bindLegacyForwardingForHome(node, member, regions, settings, deliveries, changed)
	require.ErrorIs(t, err, ErrInvalid, "another member's key cannot stand in for this node's admission")
	changed[0] = maps.Clone(networks[0])
	changed[1]["address"] = "10.126.0.6/16"
	_, err = bindLegacyForwardingForHome(node, member, regions, settings, deliveries, changed)
	require.ErrorIs(t, err, ErrInvalid, "a different local address cannot take over the grant")

	require.NoError(t, RemoveLegacyBridge(ctx, db, legacy.ID, bridge.ID))
	replacement, err := AddLegacyBridge(ctx, db, legacy.ID, input, now.Add(time.Minute))
	require.NoError(t, err)
	deliveries, networks = read(t)
	second, err := bindLegacyForwardingForHome(node, member, regions, settings, deliveries, networks)
	require.NoError(t, err)
	require.Len(t, second.pairs, 1)
	require.NotEqual(t, bridge.ID, replacement.ID)
	require.Equal(t, replacement.ID, second.pairs[0].bridgeID)
	require.Equal(t, scope.managedTag, second.pairs[0].managedTag)
	require.Equal(t, scope.legacyTag, second.pairs[0].legacyTag)
	require.NotEqual(t, scope.digest, second.pairs[0].digest)
}

func TestLegacyForwardingAuthorityUsesExactAllocationsAndGatewayHomes(t *testing.T) {
	regions := []model.MeshRegion{
		{ID: 4, Code: "cn", Enabled: true, CIDR: "10.150.0.0/16"},
		{ID: 5, Code: "eu", Enabled: true, CIDR: "10.151.0.0/16"},
		{ID: 6, Code: "na", CIDR: "10.152.0.0/16"},
	}
	standby := "forward-8"
	homes := []model.MeshMember{
		{NodeRef: "proxy-2", Home: true, RegionID: 5},
		{NodeRef: standby, Home: true, RegionID: 5},
		{NodeRef: "proxy-3", Home: true, RegionID: 6},
		{NodeRef: "proxy-2", RegionID: 4},
	}
	groups := []model.MeshHostGroup{
		{ID: 7, Segment: "10.127.20.0/24", GatewayRef: "proxy-2", StandbyRef: &standby},
		{ID: 8, Segment: "10.127.21.0/24", GatewayRef: "proxy-3"},
		{ID: 9, Segment: "10.127.22.0/24", GatewayRef: "proxy-99"},
	}
	settings := Settings{HostGroupSupernet: "10.127.0.0/16", HostGroupPrefix: 24}
	authority, err := legacyForwardingAuthorityForSnapshot(regions, settings, groups, homes)
	require.NoError(t, err)
	remote := legacyForwardingRegionScope{id: 5, tag: "mesh-eu"}
	require.Equal(t, remote, authority.regions[netip.MustParsePrefix("10.151.0.0/16")])
	require.NotContains(t, authority.regions, netip.MustParsePrefix("10.151.20.0/24"))
	require.NotContains(t, authority.regions, netip.MustParsePrefix("10.152.0.0/16"))
	allocated := netip.MustParsePrefix("10.127.20.0/24")
	require.Equal(t, map[netip.Prefix]legacyForwardingHostGroupScope{
		allocated: {id: 7, region: remote, gateway: "proxy-2", standby: standby},
	}, authority.hostGroups)
	require.NotContains(t, authority.hostGroups, netip.MustParsePrefix("10.127.0.0/16"))
	require.NotContains(t, authority.hostGroups, netip.MustParsePrefix("10.127.20.32/27"))

	// Moving the gateway updates its exact authority even when its segment
	// and the configured supernet have no changes.
	homes[0].RegionID = 4
	changed, err := legacyForwardingAuthorityForSnapshot(regions, settings, groups, homes)
	require.NoError(t, err)
	require.Equal(t, legacyForwardingRegionScope{id: 4, tag: "mesh-cn"}, changed.hostGroups[allocated].region)
	require.Empty(t, changed.hostGroups[allocated].standby)
	for _, corrupt := range []string{"10.127.0.0/16", "10.127.20.0/23", "10.127.20.0/25"} {
		_, err = legacyForwardingAuthorityForSnapshot(regions, settings, []model.MeshHostGroup{
			{ID: 10, Segment: corrupt, GatewayRef: "proxy-2"},
		}, homes)
		require.ErrorIs(t, err, ErrInvalid, "a stored segment must match the allocation prefix: %s", corrupt)
	}
}
