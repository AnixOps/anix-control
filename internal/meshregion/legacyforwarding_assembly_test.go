package meshregion

import (
	"encoding/json"
	"maps"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/AnixOps/anix-control/v5/internal/model"
)

func TestAssembleLegacyForwardingMemberBindsGatewayAndOrdinaryDelivery(t *testing.T) {
	node := proxy(1)
	home := model.MeshRegion{ID: 4, Code: "cn", Enabled: true, CIDR: "10.150.0.0/16"}
	remote := model.MeshRegion{ID: 5, Code: "eu", Enabled: true, CIDR: "10.151.0.0/16"}
	legacy := model.MeshLegacyNetwork{ID: 7, Code: "old", Name: "old", CIDR: "10.80.0.0/24",
		Subnets: "172.20.40.0/24"}
	borderKey, groupKey, standbyKey, remoteKey := testStaticKey(1), testStaticKey(2), testStaticKey(3), testStaticKey(4)
	standby := "proxy-3"
	source := legacyForwardingAssemblySource{
		regions:  []model.MeshRegion{home, remote},
		settings: Settings{HostGroupSupernet: "10.127.0.0/16", HostGroupPrefix: 24},
		deliveries: []legacyDelivery{
			{nodeRef: node.String(), bridgeID: 9, network: legacy, address: "10.80.0.5", forwards: true},
		},
		members: []model.MeshMember{
			{RegionID: home.ID, NodeRef: node.String(), Home: true, Boundary: true, Address: "10.150.0.5", StaticKey: &borderKey},
			{RegionID: home.ID, NodeRef: "proxy-2", Home: true, StaticKey: &groupKey},
			{RegionID: home.ID, NodeRef: standby, Home: true, StaticKey: &standbyKey},
			{RegionID: remote.ID, NodeRef: "proxy-4", Home: true, Boundary: true},
			{RegionID: home.ID, NodeRef: "proxy-4", StaticKey: &remoteKey},
		},
		hostGroups: []model.MeshHostGroup{
			{ID: 12, Segment: "10.127.2.0/24", GatewayRef: "proxy-2", StandbyRef: &standby},
			{ID: 13, Segment: "10.127.3.0/24", GatewayRef: "proxy-4"},
		},
	}
	networks := []map[string]any{
		{
			"id": home.Code, "name": "mesh-cn", "secret": regionSecretReference(home),
			"kind": KindManaged, "secure_mode": true, "cipher": networkCipher, "address": "10.150.0.5/16",
			"role": "full", "native_keys": []string{borderKey, groupKey, remoteKey},
			"subnets": map[string]any{
				"advertise": []string{"10.151.0.0/16", "10.80.0.0/24", "172.20.40.0/24", "172.25.0.0/24"},
				"accept":    []string{"172.26.0.0/24"},
			},
		},
		{
			"id": legacy.Code, "name": legacy.Name, "secret": legacySecretReference(legacy),
			"kind": KindLegacy, "secure_mode": legacy.SecureMode, "cipher": legacy.Cipher,
			"address": "10.80.0.5/24", "role": "full",
			"subnets": map[string]any{
				"advertise": []string{"10.127.0.0/16", "10.150.0.0/16", "10.151.0.0/16", "192.168.48.0/24"},
				"accept":    []string{"192.168.49.0/24"},
			},
		},
	}
	ordinary := map[string]any{"networks": networks, "region": map[string]any{"code": home.Code}}
	ordinaryNetworks, err := json.Marshal(networks)
	require.NoError(t, err)
	candidate, err := assembleLegacyForwardingMember(node, ordinary, source)
	require.NoError(t, err)
	require.NotNil(t, candidate)
	require.NotContains(t, ordinary, "legacy_forwarding")

	var wire map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(candidate.member, &wire))
	require.JSONEq(t, `{"code":"cn"}`, string(wire["region"]))
	var plan legacyForwardingPlan
	require.NoError(t, json.Unmarshal(wire["legacy_forwarding"], &plan))
	require.Len(t, plan.Pairs, 1)
	require.Len(t, candidate.binding.pairs, 1)
	require.Equal(t, []legacyForwardingGateway{
		{Kind: legacyGatewayHostGroup, ID: "group-12", CIDR: netip.MustParsePrefix("10.127.2.0/24"), Key: groupKey},
		{Kind: legacyGatewayRemoteRegion, ID: "region-5", CIDR: netip.MustParsePrefix("10.151.0.0/16"), Key: borderKey},
	}, plan.Pairs[0].ManagedGateways)
	require.Equal(t, "67104e1bb360fd3713898b6cae28fa3841fdbb475dbec9022b72c0587b3e96d9", plan.Pairs[0].Digest)
	require.Equal(t, plan.Pairs[0].Digest, candidate.binding.pairs[0].digest)
	require.Equal(t, candidate.binding.plan, plan)

	var assembledNetworks []struct {
		Subnets struct {
			Advertise []string
			Accept    []string
		}
	}
	require.NoError(t, json.Unmarshal(wire["networks"], &assembledNetworks))
	require.Len(t, assembledNetworks, 2)
	require.Equal(t, []string{"10.151.0.0/16", "172.25.0.0/24"}, assembledNetworks[0].Subnets.Advertise)
	require.Equal(t, []string{"172.26.0.0/24"}, assembledNetworks[0].Subnets.Accept)
	require.Equal(t, []string{"192.168.48.0/24"}, assembledNetworks[1].Subnets.Advertise)
	require.Equal(t, []string{"192.168.49.0/24"}, assembledNetworks[1].Subnets.Accept)
	unchanged, err := json.Marshal(networks)
	require.NoError(t, err)
	require.JSONEq(t, string(ordinaryNetworks), string(unchanged), "the source network maps and advertisement slices are unchanged")

	assembledPayload := string(wire["networks"])
	networks[0]["native_keys"] = []string{borderKey, standbyKey, remoteKey}
	next, err := assembleLegacyForwardingMember(node, ordinary, source)
	require.NoError(t, err)
	require.NotNil(t, next)
	require.Contains(t, next.binding.plan.Pairs[0].ManagedGateways, legacyForwardingGateway{
		Kind: legacyGatewayHostGroup, ID: "group-12", CIDR: netip.MustParsePrefix("10.127.2.0/24"), Key: standbyKey,
	})
	require.NotEqual(t, plan.Pairs[0].Digest, next.binding.pairs[0].digest)
	require.NoError(t, json.Unmarshal(candidate.member, &wire))
	require.JSONEq(t, assembledPayload, string(wire["networks"]), "the prepared body owns its serialized network roster")

	for _, overlap := range []struct {
		index int
		cidr  string
	}{
		{index: 0, cidr: "10.80.0.0/23"},
		{index: 0, cidr: "172.20.40.0/25"},
		{index: 1, cidr: "10.0.0.0/8"},
		{index: 1, cidr: "10.127.2.0/24"},
	} {
		t.Run("overlap "+overlap.cidr, func(t *testing.T) {
			changed := maps.Clone(ordinary)
			items := []map[string]any{maps.Clone(networks[0]), maps.Clone(networks[1])}
			items[overlap.index]["subnets"] = map[string]any{"advertise": []string{overlap.cidr}}
			changed["networks"] = items
			candidate, err := assembleLegacyForwardingMember(node, changed, source)
			require.Nil(t, candidate)
			require.ErrorIs(t, err, ErrInvalid)
			require.ErrorContains(t, err, "overlaps a migration prefix")
		})
	}

	changed := maps.Clone(ordinary)
	changed["networks"] = networks[:1]
	_, err = assembleLegacyForwardingMember(node, changed, source)
	require.ErrorIs(t, err, ErrInvalid, "the paired legacy network must be in the finalized ordinary member")
}

func TestAssembleLegacyForwardingMemberSkipsHeldOrUnassignedInput(t *testing.T) {
	for name, member := range map[string]map[string]any{
		"absent":     nil,
		"held":       {"hold": true},
		"waiting":    {"networks": []map[string]any{}},
		"unassigned": {"networks": []map[string]any{{"id": "cn"}}},
	} {
		t.Run(name, func(t *testing.T) {
			candidate, err := assembleLegacyForwardingMember(proxy(1), member, legacyForwardingAssemblySource{})
			require.NoError(t, err)
			require.Nil(t, candidate)
		})
	}
	for _, member := range []map[string]any{
		{"hold": true, "legacy_forwarding": json.RawMessage(`{"version":1,"pairs":[]}`)},
		{"hold": "true"},
		{"networks": "invalid"},
	} {
		candidate, err := assembleLegacyForwardingMember(proxy(1), member, legacyForwardingAssemblySource{})
		require.ErrorIs(t, err, ErrInvalid)
		require.Nil(t, candidate)
	}
}
