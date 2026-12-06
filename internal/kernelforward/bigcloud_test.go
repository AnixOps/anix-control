package kernelforward

import (
	"errors"
	"strings"
	"testing"

	forwardv1 "github.com/AnixOps/anix-control/sdk/api/forward/v1"
	networkv1 "github.com/AnixOps/anix-control/sdk/api/network/v1"
	"github.com/AnixOps/anix-control/v5/internal/features"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/AnixOps/anix-control/v5/internal/networkmodel"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// bigCloudFixture is the network fixture with proxy-21 a big-cloud node and
// the feature on.
func bigCloudFixture(t *testing.T) (*fixture, *gorm.DB, *networkmodel.Service) {
	t.Helper()
	features.SetVersion("5.0.0-rc.1.dev.1")
	t.Cleanup(func() { features.SetVersion("5.0.0") })
	f, db, network := networkFixture(t)
	require.NoError(t, db.Model(&model.Node{}).Where("id = ?", proxy.ID).Update("hosting_type", model.HostingBigCloud).Error)
	return f, db, network
}

func nftRoute(port uint32, protocol forwardv1.L4Protocol) *forwardv1.Route {
	return &forwardv1.Route{
		Owner: "admin", Name: "nft",
		Listen: &forwardv1.Listen{Port: port, Protocol: protocol},
		Hops: []*forwardv1.Hop{{
			Role: forwardv1.HopRole_HOP_ROLE_ENTRY, Engine: forwardv1.Engine_ENGINE_NFTABLES, NodeRefs: []string{proxy.String()},
		}},
		Targets: []*forwardv1.Target{{Host: "198.51.100.10", Port: 22}},
	}
}

func foreignStatus(rules ...*networkv1.ForeignDnat) *networkv1.NetworkStatus {
	return &networkv1.NetworkStatus{DeviceRef: proxy.String(), HostFirewall: &networkv1.HostFirewall{ForeignDnats: rules}}
}

func dnat(protocol string, port uint32, host string, toPort uint32) *networkv1.ForeignDnat {
	return &networkv1.ForeignDnat{Table: "nat", Family: "ip", Protocol: protocol, Port: port, ToHost: host, ToPort: toPort}
}

func TestBigCloudHopMustBeNftables(t *testing.T) {
	f, _, _ := bigCloudFixture(t)
	_, err := f.service.CreateRoute(f.ctx, "bc-1", networkRoute(&forwardv1.Route{}))
	var refusal *RefusedError
	require.True(t, errors.As(err, &refusal), "%v", err)
	require.True(t, refusal.Precondition)
	require.Len(t, refusal.Violations, 1)
	require.Equal(t, CodeBigCloudEngine, refusal.Violations[0].Code)
	require.Equal(t, "hops[0].engine", refusal.Violations[0].Field)

	created, err := f.service.CreateRoute(f.ctx, "bc-2", nftRoute(10000, forwardv1.L4Protocol_L4_PROTOCOL_TCP))
	require.NoError(t, err)

	// An update to another engine is refused as well.
	changed := networkRoute(&forwardv1.Route{Id: created.GetId()})
	_, err = f.service.UpdateRoute(f.ctx, "bc-3", changed, created.GetRevision())
	require.True(t, errors.As(err, &refusal), "%v", err)
	require.Equal(t, CodeBigCloudEngine, refusal.Violations[0].Code)
}

func TestBigCloudRulesAreOpenWhenTheFeatureIsOff(t *testing.T) {
	f, db, _ := networkFixture(t)
	require.NoError(t, db.Model(&model.Node{}).Where("id = ?", proxy.ID).Update("hosting_type", model.HostingBigCloud).Error)
	f.create("bc-off", networkRoute(&forwardv1.Route{}))
}

func TestBigCloudKernelForwardsWaitForTheAgent(t *testing.T) {
	f, _, network := bigCloudFixture(t)
	route := f.create("bc-1", nftRoute(10000, forwardv1.L4Protocol_L4_PROTOCOL_TCP))

	plan, _, err := network.DevicePlan(f.ctx, proxy.String())
	require.NoError(t, err)
	require.Empty(t, plan.GetKernelForwards(), "the Agent has not said it applies them")
	view, err := network.Get(f.ctx)
	require.NoError(t, err)
	require.Len(t, view.Pending, 1)
	require.Equal(t, route.GetId(), view.Pending[0].Forward)
	require.True(t, strings.HasPrefix(view.Pending[0].Reason, networkmodel.UpgradeAgentReason), view.Pending[0].Reason)

	// An Agent that negotiated network.v1 without the capability is held.
	require.NoError(t, network.RecordHello(f.ctx, proxy, &networkv1.DeviceCapabilities{DeviceRef: proxy.String()}))
	plan, _, err = network.DevicePlan(f.ctx, proxy.String())
	require.NoError(t, err)
	require.Empty(t, plan.GetKernelForwards())

	// Saying so delivers them.
	require.NoError(t, network.RecordHello(f.ctx, proxy, &networkv1.DeviceCapabilities{DeviceRef: proxy.String(), KernelForwards: true}))
	plan, _, err = network.DevicePlan(f.ctx, proxy.String())
	require.NoError(t, err)
	require.Len(t, plan.GetKernelForwards(), 1)
	require.Equal(t, route.GetId(), plan.GetKernelForwards()[0].GetId())
	view, err = network.Get(f.ctx)
	require.NoError(t, err)
	require.Empty(t, view.Pending)
}

func TestAdoptForeignDnats(t *testing.T) {
	f, _, _ := bigCloudFixture(t)
	status := foreignStatus(
		dnat("tcp", 10000, "192.0.2.10", 10000), dnat("udp", 10000, "192.0.2.10", 10000),
		dnat("tcp", 10001, "192.0.2.11", 22), dnat("udp", 10002, "192.0.2.12", 53),
		// The same port to another target is a clash within the report.
		dnat("udp", 10001, "192.0.2.13", 22),
	)
	made, err := f.service.AdoptForeignDnats(f.ctx, proxy, status)
	require.NoError(t, err)
	require.Equal(t, 3, made)

	routes, _, err := f.service.ListRoutes(f.ctx, ListOptions{NodeRef: proxy.String()})
	require.NoError(t, err)
	require.Len(t, routes, 3)
	byPort := map[uint32]*forwardv1.Route{}
	for _, route := range routes {
		byPort[route.GetListen().GetPort()] = route
		require.Equal(t, OriginAdopted, route.GetLabels()[OriginLabel])
		require.Equal(t, proxy.String(), route.GetLabels()[AdoptedNodeLabel])
		require.Len(t, route.GetHops(), 1)
		require.Equal(t, forwardv1.Engine_ENGINE_NFTABLES, route.GetHops()[0].GetEngine())
		require.Equal(t, []string{proxy.String()}, route.GetHops()[0].GetNodeRefs())
	}
	require.Equal(t, forwardv1.L4Protocol_L4_PROTOCOL_TCP_UDP, byPort[10000].GetListen().GetProtocol())
	require.Equal(t, "192.0.2.10", byPort[10000].GetTargets()[0].GetHost())
	require.Equal(t, uint32(10000), byPort[10000].GetTargets()[0].GetPort())
	require.Equal(t, forwardv1.L4Protocol_L4_PROTOCOL_TCP, byPort[10001].GetListen().GetProtocol())
	require.Equal(t, "192.0.2.11", byPort[10001].GetTargets()[0].GetHost())
	require.Equal(t, forwardv1.L4Protocol_L4_PROTOCOL_UDP, byPort[10002].GetListen().GetProtocol())

	// Reported again: every port is covered now.
	made, err = f.service.AdoptForeignDnats(f.ctx, proxy, status)
	require.NoError(t, err)
	require.Zero(t, made)

	// The rules disappear: the routes stay.
	made, err = f.service.AdoptForeignDnats(f.ctx, proxy, foreignStatus())
	require.NoError(t, err)
	require.Zero(t, made)
	routes, _, err = f.service.ListRoutes(f.ctx, ListOptions{NodeRef: proxy.String()})
	require.NoError(t, err)
	require.Len(t, routes, 3)

	// A deleted route is adopted again while its rule is there.
	require.NoError(t, f.service.DeleteRoute(f.ctx, "bc-del", byPort[10001].GetId()))
	made, err = f.service.AdoptForeignDnats(f.ctx, proxy, status)
	require.NoError(t, err)
	require.Equal(t, 1, made)
}

func TestAdoptNeverClashesWithARoute(t *testing.T) {
	f, _, _ := bigCloudFixture(t)
	own := f.create("bc-own", nftRoute(10000, forwardv1.L4Protocol_L4_PROTOCOL_UDP))
	made, err := f.service.AdoptForeignDnats(f.ctx, proxy, foreignStatus(dnat("tcp", 10000, "192.0.2.10", 10000)))
	require.NoError(t, err)
	require.Zero(t, made, "the port is used by a route, whatever its protocol")
	routes, _, err := f.service.ListRoutes(f.ctx, ListOptions{})
	require.NoError(t, err)
	require.Len(t, routes, 1)
	require.Equal(t, own.GetId(), routes[0].GetId())
	require.Empty(t, routes[0].GetLabels()[OriginLabel])
}

func TestAdoptOnlyOnBigCloudNodes(t *testing.T) {
	f, db, _ := bigCloudFixture(t)
	status := foreignStatus(dnat("tcp", 10000, "192.0.2.10", 10000))

	require.NoError(t, db.Model(&model.Node{}).Where("id = ?", proxy.ID).Update("hosting_type", model.HostingStandard).Error)
	made, err := f.service.AdoptForeignDnats(f.ctx, proxy, status)
	require.NoError(t, err)
	require.Zero(t, made, "a standard node")

	require.NoError(t, db.Model(&model.Node{}).Where("id = ?", proxy.ID).Update("hosting_type", model.HostingBigCloud).Error)
	features.SetVersion("5.0.0")
	made, err = f.service.AdoptForeignDnats(f.ctx, proxy, status)
	require.NoError(t, err)
	require.Zero(t, made, "the feature is off")

	made, err = f.service.AdoptForeignDnats(f.ctx, entry, status)
	require.NoError(t, err)
	require.Zero(t, made, "a forward node")
}
