package meshregion

import (
	"encoding/json"
	"net/netip"
	"os"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/AnixOps/anix-control/v5/internal/model"
)

func TestLegacyForwardingContract(t *testing.T) {
	data, err := os.ReadFile("../../contracts/agent/v1/mesh-legacy-forwarding.json")
	require.NoError(t, err)
	var golden struct {
		Empty json.RawMessage `json:"empty"`
		Valid []struct {
			Name           string          `json:"name"`
			ManagedVirtual []netip.Prefix  `json:"managed_virtual"`
			LegacyVirtual  []netip.Prefix  `json:"legacy_virtual"`
			Section        json.RawMessage `json:"section"`
		} `json:"valid"`
	}
	require.NoError(t, json.Unmarshal(data, &golden))
	require.Len(t, golden.Valid, 2)
	assertSection := func(t *testing.T, plan legacyForwardingPlan, want json.RawMessage) {
		t.Helper()
		encoded, err := json.Marshal(plan)
		require.NoError(t, err)
		require.JSONEq(t, string(want), string(encoded))
	}
	for _, fixture := range golden.Valid {
		t.Run(fixture.Name, func(t *testing.T) {
			if fixture.Name == "ipv4" {
				const nodeRef = "proxy-2"
				member := model.MeshMember{NodeRef: nodeRef, RegionID: 4, Home: true}
				regions := []model.MeshRegion{
					{ID: 5, Code: "eu", Enabled: true, CIDR: "10.151.0.0/16"},
					{ID: 8, Code: "na", Enabled: false, CIDR: "10.152.0.0/16"},
					{ID: 4, Code: "cn", Enabled: true, CIDR: "10.150.0.0/16"},
				}
				settings := Settings{HostGroupSupernet: "10.127.0.0/16"}
				legacy := model.MeshLegacyNetwork{ID: 7, Code: "old", CIDR: "10.80.0.0/24", Subnets: "172.20.40.0/24"}
				deliveries := []legacyDelivery{
					{nodeRef: nodeRef, bridgeID: 9, forwards: true, network: legacy},
					{nodeRef: nodeRef, network: legacy},
					{nodeRef: nodeRef, bridgeID: 10, network: legacy},
					{nodeRef: "proxy-1", bridgeID: 11, forwards: true, network: legacy},
				}
				plan, err := legacyForwardingForHome(nodeRef, member, regions, settings, deliveries)
				require.NoError(t, err)
				assertSection(t, plan, fixture.Section)
				member.Home = false
				clear, err := legacyForwardingForHome(nodeRef, member, regions, settings, deliveries)
				require.NoError(t, err)
				assertSection(t, clear, golden.Empty)
				return
			}
			require.Equal(t, "dual-stack", fixture.Name)
			home := legacyForwardingHome{
				id: 4, code: "cn", virtual: fixture.ManagedVirtual,
				remoteRegions: []netip.Prefix{netip.MustParsePrefix("fd00:151::/48"), netip.MustParsePrefix("10.151.0.0/16")},
				hostGroups:    []netip.Prefix{netip.MustParsePrefix("fd00:127::/48"), netip.MustParsePrefix("10.127.0.0/16")},
			}
			sources := []legacyForwardingSource{{
				bridgeID: 9, legacyID: 7, code: "old", virtual: fixture.LegacyVirtual,
				subnets: []netip.Prefix{netip.MustParsePrefix("fd00:8020::/48"), netip.MustParsePrefix("172.20.40.0/24")},
			}}
			plan, err := compileLegacyForwarding(home, sources)
			require.NoError(t, err)
			assertSection(t, plan, fixture.Section)

			slices.Reverse(home.virtual)
			slices.Reverse(home.remoteRegions)
			slices.Reverse(home.hostGroups)
			slices.Reverse(sources[0].virtual)
			slices.Reverse(sources[0].subnets)
			permuted, err := compileLegacyForwarding(home, sources)
			require.NoError(t, err)
			require.Equal(t, plan, permuted)
		})
	}
}

func TestLegacyForwardingRejectsInvalidPairs(t *testing.T) {
	home := legacyForwardingHome{id: 4, code: "cn", virtual: []netip.Prefix{netip.MustParsePrefix("10.150.0.0/16")}}
	first := legacyForwardingSource{bridgeID: 9, legacyID: 7, code: "old", virtual: []netip.Prefix{netip.MustParsePrefix("10.80.0.0/24")}}
	second := legacyForwardingSource{bridgeID: 8, legacyID: 10, code: "other", virtual: []netip.Prefix{netip.MustParsePrefix("10.90.0.0/24")}}
	plan, err := compileLegacyForwarding(home, []legacyForwardingSource{second, first})
	require.NoError(t, err)
	require.Equal(t, "legacy-7", plan.Pairs[0].Legacy.ID)
	require.Equal(t, "legacy-10", plan.Pairs[1].Legacy.ID)

	second.subnets = []netip.Prefix{netip.MustParsePrefix("10.80.0.64/26")}
	_, err = compileLegacyForwarding(home, []legacyForwardingSource{first, second})
	require.ErrorContains(t, err, "overlapping prefixes")

	second.subnets = []netip.Prefix{netip.MustParsePrefix("fd00:90::/48")}
	_, err = compileLegacyForwarding(home, []legacyForwardingSource{second})
	require.ErrorContains(t, err, "each granted family")

	second.subnets = []netip.Prefix{netip.MustParsePrefix("10.0.0.1/8")}
	_, err = compileLegacyForwarding(home, []legacyForwardingSource{second})
	require.ErrorContains(t, err, "canonical intranet CIDRs")
}
