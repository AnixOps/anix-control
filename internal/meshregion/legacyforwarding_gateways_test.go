package meshregion

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/AnixOps/anix-control/v5/internal/model"
)

func TestLegacyForwardingBindsRegisteredManagedGateways(t *testing.T) {
	parse := netip.MustParsePrefix
	home := legacyForwardingHome{
		id: 4, code: "cn", virtual: []netip.Prefix{parse("10.150.0.0/16")},
		remoteRegions: []netip.Prefix{parse("10.151.0.0/16")},
		hostGroups:    []netip.Prefix{parse("10.127.0.0/16")},
	}
	plan, err := compileLegacyForwarding(home, []legacyForwardingSource{{
		bridgeID: 9, legacyID: 7, code: "old", virtual: []netip.Prefix{parse("10.80.0.0/24")},
		subnets: []netip.Prefix{parse("172.20.40.0/24")},
	}})
	require.NoError(t, err)
	binding := legacyForwardingBinding{plan: plan, pairs: []legacyForwardingPairBinding{{
		bridgeID: 9, managedID: 4, legacyID: 7, managedTag: "mesh-cn", legacyTag: "mesh-old",
		digest: plan.Pairs[0].Digest,
	}}}
	region := legacyForwardingRegionScope{id: 4, tag: "mesh-cn"}
	group := parse("10.127.2.0/24")
	authority := legacyForwardingRouteAuthority{
		regions: map[netip.Prefix]legacyForwardingRegionScope{
			parse("10.150.0.0/16"): region,
			parse("10.151.0.0/16"): {id: 5, tag: "mesh-eu"},
			parse("10.152.0.0/16"): {id: 6, tag: "mesh-na"},
		},
		hostGroups: map[netip.Prefix]legacyForwardingHostGroupScope{
			group: {id: 12, region: region, gateway: "proxy-2", standby: "proxy-3"},
		},
	}
	borderKey, hostKey, standbyKey := testStaticKey(1), testStaticKey(2), testStaticKey(3)
	foreignKey := testStaticKey(4)
	members := []model.MeshMember{
		{RegionID: 4, NodeRef: "proxy-1", Home: true, Boundary: true, StaticKey: &borderKey},
		{RegionID: 4, NodeRef: "proxy-2", Home: true, StaticKey: &hostKey},
		{RegionID: 4, NodeRef: "proxy-3", Home: true, StaticKey: &standbyKey},
		{RegionID: 5, NodeRef: "proxy-4", Home: true, Boundary: true, StaticKey: &foreignKey},
	}

	bound, err := addLegacyForwardingGateways(binding, authority, members, []string{borderKey, hostKey, foreignKey}, nil)
	require.NoError(t, err)
	require.Equal(t, []legacyForwardingGateway{
		{legacyGatewayHostGroup, "group-12", group, hostKey},
		{legacyGatewayRemoteRegion, "region-5", parse("10.151.0.0/16"), borderKey},
	}, bound.plan.Pairs[0].ManagedGateways)
	require.Equal(t, "67104e1bb360fd3713898b6cae28fa3841fdbb475dbec9022b72c0587b3e96d9", bound.plan.Pairs[0].Digest)
	require.Equal(t, bound.plan.Pairs[0].Digest, bound.pairs[0].digest)
	require.Empty(t, binding.plan.Pairs[0].ManagedGateways)
	require.Equal(t, "7f4985ac4684f9819b159d91d724ffb9e9f284def80a312d7ae6c395c169c39a", binding.plan.Pairs[0].Digest)

	withStandby, err := addLegacyForwardingGateways(binding, authority, members, []string{standbyKey, hostKey, borderKey}, nil)
	require.NoError(t, err)
	require.Len(t, withStandby.plan.Pairs[0].ManagedGateways, 3)
	require.NotEqual(t, bound.pairs[0].digest, withStandby.pairs[0].digest)

	remoteGroup := parse("10.127.3.0/24")
	ungrantedGroup := parse("10.127.4.0/24")
	remoteRegion := authority.regions[parse("10.151.0.0/16")]
	ungrantedRegion := authority.regions[parse("10.152.0.0/16")]
	authority.hostGroups[remoteGroup] = legacyForwardingHostGroupScope{id: 13, region: remoteRegion}
	authority.hostGroups[ungrantedGroup] = legacyForwardingHostGroupScope{id: 14, region: ungrantedRegion}
	secondBorderKey := testStaticKey(5)
	members = append(members, model.MeshMember{
		RegionID: 4, NodeRef: "proxy-6", Home: true, Boundary: true, StaticKey: &secondBorderKey,
	})
	admitted := []string{borderKey, hostKey, secondBorderKey, foreignKey}
	withoutCarrier, err := addLegacyForwardingGateways(binding, authority, members, admitted, nil)
	require.NoError(t, err)

	carriers := []legacyRemoteGroupCarrier{
		{groupID: 13, regionID: 5, prefix: remoteGroup, nodeRef: "proxy-6"},
		{groupID: 13, regionID: 5, prefix: remoteGroup, nodeRef: "proxy-6"},
		{groupID: 13, regionID: 5, prefix: remoteGroup, nodeRef: "proxy-4"},
		{groupID: 13, regionID: 6, prefix: remoteGroup, nodeRef: "proxy-1"},
		{groupID: 14, regionID: 5, prefix: remoteGroup, nodeRef: "proxy-1"},
		{groupID: 14, regionID: 6, prefix: ungrantedGroup, nodeRef: "proxy-1"},
	}
	withCarrier, err := addLegacyForwardingGateways(binding, authority, members, admitted, carriers)
	require.NoError(t, err)
	expected := append([]legacyForwardingGateway(nil), withoutCarrier.plan.Pairs[0].ManagedGateways...)
	expected = append(expected, legacyForwardingGateway{legacyGatewayHostGroup, "group-13", remoteGroup, secondBorderKey})
	require.ElementsMatch(t, expected, withCarrier.plan.Pairs[0].ManagedGateways)
	require.NotEqual(t, withoutCarrier.pairs[0].digest, withCarrier.pairs[0].digest)

	members = append(members, model.MeshMember{RegionID: 4, NodeRef: "proxy-5", Home: true, StaticKey: &borderKey})
	_, err = addLegacyForwardingGateways(binding, authority, members, []string{borderKey, hostKey}, nil)
	require.ErrorContains(t, err, "more than one member")
}
