package meshregion

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

const (
	instanceOne = "2f6d7c1e-0b8a-4c55-9e0e-6a1f3b9d2c10"
	instanceTwo = "c41b7d0e-9a2f-4e63-8d15-0f7e6b5a4c39"
)

// seedGroups writes count host groups straight into the database, with
// segments outside the host group supernet (so that the supernet stays free
// for CreateHostGroup): gateway is the node of the gateways, standby the node
// of the standbys (nil for none).
func seedGroups(t *testing.T, db *gorm.DB, count int, gateway string, standby *string) {
	t.Helper()
	var existing int64
	require.NoError(t, db.Model(&model.MeshHostGroup{}).Count(&existing).Error)
	for i := range count {
		n := int(existing) + i
		require.NoError(t, db.Create(&model.MeshHostGroup{
			Name: fmt.Sprintf("g%d", n), Segment: fmt.Sprintf("10.%d.%d.0/24", 200+n/256, n%256),
			GatewayRef: gateway, StandbyRef: standby, CreatedAt: now, UpdatedAt: now,
		}).Error)
	}
}

func groupCount(t *testing.T, db *gorm.DB) int64 {
	t.Helper()
	var count int64
	require.NoError(t, db.Model(&model.MeshHostGroup{}).Count(&count).Error)
	return count
}

func reportInstance(t *testing.T, db *gorm.DB, id uint32, instance string) {
	t.Helper()
	payload := fmt.Sprintf(`{"networks":[],"instance_id":%q}`, instance)
	require.NoError(t, RecordStatus(context.Background(), db, proxy(id), []byte(payload), now, now))
}

// Two nodes in cn, the first the gateway of the groups the test seeds.
func routeEnv(t *testing.T) (*gorm.DB, model.MeshRegion, model.MeshRegion) {
	t.Helper()
	db := openDB(t)
	cn := region(t, db, "cn", "10.150.0.0/16")
	eu := region(t, db, "eu", "10.152.0.0/16")
	for id := uint32(1); id <= 2; id++ {
		_, err := AddNode(context.Background(), db, cn.ID, proxy(id), false, now)
		require.NoError(t, err)
	}
	return db, cn, eu
}

// Exactly 256 prefixes are allowed, the 257th is refused with
// ErrRoutePrefixesExceeded (an ErrConflict) naming the node, the network and
// the count, and nothing of the refused change stays.
func TestHostGroupAtTheRoutePrefixLimit(t *testing.T) {
	db, _, _ := routeEnv(t)
	ctx := context.Background()
	seedGroups(t, db, maxRoutePrefixes-1, "proxy-1", nil)

	_, err := CreateHostGroup(ctx, db, HostGroupInput{Name: "last", Gateway: "proxy-1"}, now)
	require.NoError(t, err, "256 prefixes")
	require.EqualValues(t, maxRoutePrefixes, groupCount(t, db))

	_, err = CreateHostGroup(ctx, db, HostGroupInput{Name: "over", Gateway: "proxy-1"}, now)
	require.ErrorIs(t, err, ErrRoutePrefixesExceeded)
	require.ErrorIs(t, err, ErrConflict)
	assert.Contains(t, err.Error(), "proxy-1")
	assert.Contains(t, err.Error(), `"cn"`)
	assert.Contains(t, err.Error(), "257")
	require.EqualValues(t, maxRoutePrefixes, groupCount(t, db), "the refused group is not stored")
}

// Only the host groups of which the node is gateway or backup gateway count:
// a node that is neither is not limited by the groups of the others, and a
// backup gateway counts like a gateway.
func TestOnlyTheGroupsOfTheNodeCount(t *testing.T) {
	db, _, _ := routeEnv(t)
	ctx := context.Background()
	seedGroups(t, db, maxRoutePrefixes, "proxy-2", nil)

	_, err := CreateHostGroup(ctx, db, HostGroupInput{Name: "mine", Gateway: "proxy-1"}, now)
	require.NoError(t, err, "proxy-1 is gateway of one group, not of the 256 of proxy-2")

	_, err = CreateHostGroup(ctx, db, HostGroupInput{Name: "backup", Gateway: "proxy-1", Standby: "proxy-2"}, now)
	require.ErrorIs(t, err, ErrRoutePrefixesExceeded, "a backup gateway counts: 257 for proxy-2")
	assert.Contains(t, err.Error(), "proxy-2")

	// Changing a group's gateway to the full node is refused the same way.
	group, err := CreateHostGroup(ctx, db, HostGroupInput{Name: "plain", Gateway: "proxy-1"}, now)
	require.NoError(t, err)
	_, err = UpdateHostGroup(ctx, db, group.ID, HostGroupInput{Name: "plain", Gateway: "proxy-2"}, now)
	require.ErrorIs(t, err, ErrRoutePrefixesExceeded)
	var stored model.MeshHostGroup
	require.NoError(t, db.First(&stored, group.ID).Error)
	require.Equal(t, "proxy-1", stored.GatewayRef, "the refused change is rolled back")
}

// A boundary node advertises the range of every other region, which counts
// with its host groups.
func TestBoundaryNodeCountsTheOtherRegions(t *testing.T) {
	db, cn, _ := routeEnv(t)
	ctx := context.Background()
	var home model.MeshMember
	require.NoError(t, db.Where("node_ref = ? AND region_id = ?", "proxy-1", cn.ID).First(&home).Error)

	seedGroups(t, db, maxRoutePrefixes, "proxy-1", nil)
	_, err := UpdateMember(ctx, db, home.ID, 0, true, nil, now)
	require.ErrorIs(t, err, ErrRoutePrefixesExceeded, "256 groups and the range of eu")
	require.NoError(t, db.First(&home, home.ID).Error)
	require.False(t, home.Boundary)

	require.NoError(t, db.Delete(&model.MeshHostGroup{}, "name = ?", "g0").Error)
	_, err = UpdateMember(ctx, db, home.ID, 0, true, nil, now)
	require.NoError(t, err, "255 groups and the range of eu are 256")
}

// A legacy bridge adds the legacy range and its business subnets to the home
// region network, which a bridge and a change of the subnets check.
func TestLegacyBridgeCountsTheLegacyRanges(t *testing.T) {
	db, cn, _ := routeEnv(t)
	ctx := context.Background()
	linux := "linux/amd64"
	require.NoError(t, db.Model(&model.Node{}).Where("id = ?", 1).Update("server_os", linux).Error)
	row := newLegacy(t, db)

	// The range and one business subnet are two prefixes: 254 groups fill the rest.
	seedGroups(t, db, maxRoutePrefixes-2, "proxy-1", nil)
	_, err := AddLegacyBridge(ctx, db, row.ID, LegacyBridgeInput{Node: "proxy-1", Address: "10.126.0.5"}, now)
	require.NoError(t, err, "256 prefixes")
	var bridges int64
	require.NoError(t, db.Model(&model.MeshLegacyBridge{}).Count(&bridges).Error)
	require.EqualValues(t, 1, bridges)

	input := legacyInput()
	input.Secret = ""
	input.Name = row.Name
	input.Subnets = append(input.Subnets, "192.168.51.0/24")
	_, err = UpdateLegacyNetwork(ctx, db, row.ID, input, now)
	require.ErrorIs(t, err, ErrRoutePrefixesExceeded, "257 prefixes")
	assert.Contains(t, err.Error(), cn.Code)
	var stored model.MeshLegacyNetwork
	require.NoError(t, db.First(&stored, row.ID).Error)
	require.Equal(t, "192.168.50.0/24", stored.Subnets, "the refused subnets are not stored")

	// Two bridges of the network: the subnets are checked for both nodes, and
	// unchanged subnets are no more prefixes.
	seedGroups(t, db, maxRoutePrefixes-2, "proxy-2", nil)
	require.NoError(t, db.Model(&model.Node{}).Where("id = ?", 2).Update("server_os", linux).Error)
	_, err = AddLegacyBridge(ctx, db, row.ID, LegacyBridgeInput{Node: "proxy-2", Address: "10.126.0.6"}, now)
	require.NoError(t, err)
	input.Subnets = legacyInput().Subnets
	_, err = UpdateLegacyNetwork(ctx, db, row.ID, input, now)
	require.NoError(t, err, "the same subnets are not more")
}

// A state over the limit that was written straight into the database holds
// the node's whole mesh configuration: ErrConfigHeld and no network (not an
// empty one), a warning in the log naming the node, the network and the count,
// and the member's warnings in the list. A node that is not the gateway of the
// groups is not held, and 256 is not held.
func TestOverTheLimitHoldsTheBuild(t *testing.T) {
	var logged bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
	t.Cleanup(func() { slog.SetDefault(before) })

	db, _, _ := routeEnv(t)
	ctx := context.Background()
	reportInstance(t, db, 1, instanceOne)
	reportInstance(t, db, 2, instanceTwo)

	seedGroups(t, db, maxRoutePrefixes, "proxy-1", nil)
	member, err := NodeMember(db, proxy(1))
	require.NoError(t, err, "256 prefixes")
	require.Len(t, member["networks"], 1)

	seedGroups(t, db, 1, "proxy-1", nil)
	groupsBefore := groupCount(t, db)
	member, err = NodeMember(db, proxy(1))
	require.ErrorIs(t, err, ErrConfigHeld)
	assert.Nil(t, member, "no network is sent, not even an empty list")
	assert.Contains(t, err.Error(), "257")
	assert.Contains(t, logged.String(), "would carry too many route prefixes")
	assert.Contains(t, logged.String(), "node=proxy-1")
	assert.Contains(t, logged.String(), "region=cn")
	assert.Contains(t, logged.String(), "prefixes=257")
	require.Equal(t, groupsBefore, groupCount(t, db), "nothing is dropped")

	other, err := NodeMember(db, proxy(2))
	require.NoError(t, err, "proxy-2 is gateway of none of them")
	require.Len(t, other["networks"], 1)

	regions, err := List(ctx, db)
	require.NoError(t, err)
	warnings := map[string][]string{}
	for _, region := range regions {
		for _, view := range region.Members {
			warnings[view.NodeRef] = view.Warnings
		}
	}
	assert.Contains(t, warnings["proxy-1"], WarningRoutePrefixesExceeded)
	assert.Contains(t, warnings["proxy-1"], WarningMeshConfigHeld)
	assert.NotContains(t, warnings["proxy-2"], WarningRoutePrefixesExceeded)

	// A backup gateway is counted like a gateway: the same groups name
	// proxy-2 as backup and hold it too.
	require.NoError(t, db.Model(&model.MeshHostGroup{}).Where("1 = 1").Update("standby_ref", "proxy-2").Error)
	_, err = NodeMember(db, proxy(2))
	require.ErrorIs(t, err, ErrConfigHeld)
}

// Creating or enabling a region adds a prefix to every boundary node, so the
// save is refused when one of them would carry more than 256, and nothing of
// the refused change stays.
func TestRegionSaveCountsTheBoundaryNodes(t *testing.T) {
	db, cn, _ := routeEnv(t)
	ctx := context.Background()
	var home model.MeshMember
	require.NoError(t, db.Where("node_ref = ? AND region_id = ?", "proxy-1", cn.ID).First(&home).Error)

	// 255 groups and the range of eu are 256.
	seedGroups(t, db, maxRoutePrefixes-1, "proxy-1", nil)
	_, err := UpdateMember(ctx, db, home.ID, 0, true, nil, now)
	require.NoError(t, err)

	disabled, err := CreateRegion(ctx, db, RegionInput{Code: "us", Name: "us", CIDR: "10.154.0.0/16"}, now)
	require.NoError(t, err, "a disabled region is not advertised")

	input := RegionInput{Code: "us", Name: "us", CIDR: "10.154.0.0/16", Enabled: true}
	_, err = UpdateRegion(ctx, db, disabled.ID, input, now)
	require.ErrorIs(t, err, ErrRoutePrefixesExceeded, "enabling it is the 257th prefix of proxy-1")
	assert.Contains(t, err.Error(), "proxy-1")
	var stored model.MeshRegion
	require.NoError(t, db.First(&stored, disabled.ID).Error)
	require.False(t, stored.Enabled, "the refused change is rolled back")

	_, err = CreateRegion(ctx, db, RegionInput{Code: "ap", Name: "ap", CIDR: "10.156.0.0/16", Enabled: true}, now)
	require.ErrorIs(t, err, ErrRoutePrefixesExceeded)
	var count int64
	require.NoError(t, db.Model(&model.MeshRegion{}).Where("code = ?", "ap").Count(&count).Error)
	require.Zero(t, count, "the refused region is not stored")
}

// Enabling a region also counts the nodes in it: the host groups that piled up
// on a non-boundary node of the disabled region are refused, not held later.
func TestRegionEnableCountsItsMembers(t *testing.T) {
	db, _, _ := routeEnv(t)
	ctx := context.Background()
	disabled, err := CreateRegion(ctx, db, RegionInput{Code: "us", Name: "us", CIDR: "10.154.0.0/16"}, now)
	require.NoError(t, err)
	_, err = AddNode(ctx, db, disabled.ID, proxy(3), false, now)
	require.NoError(t, err)
	seedGroups(t, db, maxRoutePrefixes+1, "proxy-3", nil)

	input := RegionInput{Code: "us", Name: "us", CIDR: "10.154.0.0/16", Enabled: true}
	_, err = UpdateRegion(ctx, db, disabled.ID, input, now)
	require.ErrorIs(t, err, ErrRoutePrefixesExceeded)
	assert.Contains(t, err.Error(), "proxy-3")
	var stored model.MeshRegion
	require.NoError(t, db.First(&stored, disabled.ID).Error)
	require.False(t, stored.Enabled, "the refused change is rolled back")
}

// A boundary node added to a region is checked like one made a boundary node
// later; an ordinary member is not limited by the ranges.
func TestAddBoundaryNodeCountsTheRoutePrefixes(t *testing.T) {
	db, cn, _ := routeEnv(t)
	ctx := context.Background()
	seedGroups(t, db, maxRoutePrefixes, "proxy-3", nil)

	_, err := AddNode(ctx, db, cn.ID, proxy(3), true, now)
	require.ErrorIs(t, err, ErrRoutePrefixesExceeded, "256 groups and the range of eu")
	var members int64
	require.NoError(t, db.Model(&model.MeshMember{}).Where("node_ref = ?", "proxy-3").Count(&members).Error)
	require.Zero(t, members, "the refused node is not added")

	_, err = AddNode(ctx, db, cn.ID, proxy(3), false, now)
	require.NoError(t, err, "256 groups alone are allowed")
}

// The list counts host groups as the build does: a node that has not
// reported an instance id is named by no group, so it is not listed as held,
// while a save counts it by node ref.
func TestListCountsGroupsOnlyForAReportedInstance(t *testing.T) {
	db, _, _ := routeEnv(t)
	ctx := context.Background()
	seedGroups(t, db, maxRoutePrefixes+1, "proxy-1", nil)

	listed := func() []string {
		regions, err := List(ctx, db)
		require.NoError(t, err)
		var warnings []string
		for _, region := range regions {
			for _, view := range region.Members {
				if view.NodeRef == "proxy-1" {
					warnings = append(warnings, view.Warnings...)
				}
			}
		}
		return warnings
	}
	assert.NotContains(t, listed(), WarningRoutePrefixesExceeded, "no instance id reported")
	require.ErrorIs(t, checkRoutePrefixes(db, "proxy-1"), ErrRoutePrefixesExceeded, "a save counts by node ref")

	reportInstance(t, db, 1, instanceOne)
	assert.Contains(t, listed(), WarningRoutePrefixesExceeded)
}

// externalRoutes are n distinct external addresses for a bridge's routes.
func externalRoutes(n int) []string {
	routes := make([]string, n)
	for i := range routes {
		routes[i] = fmt.Sprintf("100.100.1.%d", i+1)
	}
	return routes
}

// The routes of an external bridge count with the host groups of the node: a
// save over the limit is refused as a whole and rolled back, and the build
// and the list count them as the save does.
func TestExternalBridgeRoutesCountTheRoutePrefixes(t *testing.T) {
	db, _, _ := routeEnv(t)
	ctx := context.Background()
	reportInstance(t, db, 1, instanceOne)
	reportInstance(t, db, 2, instanceTwo)

	// 192 groups and 64 routes are exactly 256.
	seedGroups(t, db, maxRoutePrefixes-maxBridgeRoutes, "proxy-1", nil)
	bridge, err := CreateBridge(ctx, db, BridgeInput{Node: "proxy-1", Interface: "eth1", Routes: externalRoutes(maxBridgeRoutes)}, now)
	require.NoError(t, err, "256 prefixes")
	member, err := NodeMember(db, proxy(1))
	require.NoError(t, err)
	require.Len(t, member["networks"], 1)

	// One more group is refused and nothing of it stays.
	_, err = CreateHostGroup(ctx, db, HostGroupInput{Name: "over", Gateway: "proxy-1"}, now)
	require.ErrorIs(t, err, ErrRoutePrefixesExceeded, "the bridge routes count for the host group save")
	assert.Contains(t, err.Error(), "257")
	assert.Contains(t, err.Error(), "64 external bridge routes")
	require.EqualValues(t, maxRoutePrefixes-maxBridgeRoutes, groupCount(t, db))

	// Shrinking the routes leaves room; growing them back over the limit
	// (193 groups and 64 routes) is refused and rolled back.
	_, err = UpdateBridge(ctx, db, bridge.ID, BridgeInput{Interface: "eth1", Routes: externalRoutes(10)}, now)
	require.NoError(t, err)
	seedGroups(t, db, 1, "proxy-1", nil)
	_, err = UpdateBridge(ctx, db, bridge.ID, BridgeInput{Interface: "eth1", Routes: externalRoutes(maxBridgeRoutes)}, now)
	require.ErrorIs(t, err, ErrRoutePrefixesExceeded)
	var stored model.MeshExternalBridge
	require.NoError(t, db.First(&stored, bridge.ID).Error)
	require.Len(t, splitSubnets(stored.Routes), 10, "the refused change is rolled back")

	// With the bridge at 64 routes and 193 groups the build holds the
	// configuration and the list says so: write the routes directly, as a
	// race the save check did not see.
	require.NoError(t, db.Model(&model.MeshExternalBridge{}).Where("id = ?", bridge.ID).Update("routes", joinRoutes(externalRoutes(maxBridgeRoutes))).Error)
	member, err = NodeMember(db, proxy(1))
	require.ErrorIs(t, err, ErrConfigHeld)
	assert.Nil(t, member)
	assert.Contains(t, err.Error(), "257")
	regions, err := List(ctx, db)
	require.NoError(t, err)
	warnings := map[string][]string{}
	for _, region := range regions {
		for _, view := range region.Members {
			warnings[view.NodeRef] = view.Warnings
		}
	}
	assert.Contains(t, warnings["proxy-1"], WarningRoutePrefixesExceeded)
	assert.NotContains(t, warnings["proxy-2"], WarningRoutePrefixesExceeded)
}

// A bridge saved over the limit by its own routes (and the host groups the
// node already has) is refused on create, and the row is not stored.
func TestExternalBridgeCreateOverTheLimit(t *testing.T) {
	db, _, _ := routeEnv(t)
	ctx := context.Background()
	seedGroups(t, db, maxRoutePrefixes-maxBridgeRoutes+1, "proxy-1", nil)

	_, err := CreateBridge(ctx, db, BridgeInput{Node: "proxy-1", Interface: "eth1", Routes: externalRoutes(maxBridgeRoutes)}, now)
	require.ErrorIs(t, err, ErrRoutePrefixesExceeded)
	require.ErrorIs(t, err, ErrConflict)
	assert.Contains(t, err.Error(), "proxy-1")
	var count int64
	require.NoError(t, db.Model(&model.MeshExternalBridge{}).Count(&count).Error)
	require.Zero(t, count, "the refused bridge is not stored")

	_, err = CreateBridge(ctx, db, BridgeInput{Node: "proxy-2", Interface: "eth1", Routes: externalRoutes(maxBridgeRoutes)}, now)
	require.NoError(t, err, "proxy-2 has no host groups")
}

func joinRoutes(routes []string) string {
	return strings.Join(routes, ",")
}
