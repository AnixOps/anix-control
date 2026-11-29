package meshregion

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"strconv"
	"testing"
	"time"

	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// admitted gives a device a static key, which an enrolled device names, so
// that an allow list expands it.
func admitted(t *testing.T, db *gorm.DB, device model.MeshDevice, b byte) {
	t.Helper()
	require.NoError(t, db.Model(&model.MeshDevice{}).Where("id = ?", device.ID).Update("static_key", testStaticKey(b)).Error)
}

// bridgeStatus is a bridge node's report that the allow list allow is in
// force in network code since appliedAt (externalBridge, mesh-status.md).
func bridgeStatus(code string, appliedAt time.Time, allow ...string) []byte {
	set := map[netip.Prefix]bool{}
	for _, entry := range allow {
		set[netip.MustParsePrefix(entry)] = true
	}
	bridge, _ := json.Marshal(map[string]any{"allowDigest": AllowDigest(set), "allowCount": len(set), "routesDigest": "", "appliedAt": appliedAt.Format(time.RFC3339Nano)})
	return fmt.Appendf(nil, `{"features":["mesh","mesh_native_keys","mesh_external_bridge"],"networks":[{"id":%q,"running":true,"externalBridge":%s}]}`, code, bridge)
}

func TestAllowDigest(t *testing.T) {
	// The vectors of mesh-status.md (externalBridge): bytewise order, so
	// 10.150.0.128/32 before 10.150.0.2/32.
	require.Equal(t, "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855", AllowDigest(nil))
	set := map[netip.Prefix]bool{}
	for _, entry := range []string{"10.150.0.2/32", "10.127.0.0/24", "fd7a:115c:a1e0::5/128", "10.150.0.128/32"} {
		set[netip.MustParsePrefix(entry)] = true
	}
	require.Equal(t, "c2125301582f23d00252ec7ea3ae881359c66f9333fcae94ba95c64931257366", AllowDigest(set))
	// The table of mesh-status.md ("externalBridge 摘要测试向量"), read as
	// delivered entries are.
	for _, vector := range []struct {
		entries []string
		digest  string
	}{
		{nil, "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"},
		{[]string{"10.0.0.5"}, "65078d8a7bd32b6934150b573cfa67ab5eace9b47601e86deb978ac3be4ba6fc"},
		{[]string{"10.0.0.5/32", "192.168.1.0/24", "10.0.0.5"}, "f8eb52bad06ba0dc556b78371a449a2fea20c61b8810fff1fff7fc5877065d06"},
		{[]string{"FD7A:115C:A1E0:0:0:0:0:1", "10.150.0.7/32", "fd7a:115c:a1e0::1/128", "192.168.10.0/24", "FD00:AA:0:0::/64"}, "f4843004a47d48528d070b5e98e8526e14e22a0b73c7b907f2622f0c009e947b"},
	} {
		set := map[netip.Prefix]bool{}
		for _, entry := range vector.entries {
			prefix, err := parseRoute(entry)
			require.NoError(t, err, entry)
			set[prefix] = true
		}
		require.Equal(t, vector.digest, AllowDigest(set), "%v", vector.entries)
	}
}

func bridgeView(t *testing.T, db *gorm.DB, nodeRef string) BridgeView {
	t.Helper()
	views, err := Bridges(context.Background(), db)
	require.NoError(t, err)
	for _, view := range views {
		if view.NodeRef == nodeRef {
			return view
		}
	}
	t.Fatalf("no bridge %s", nodeRef)
	return BridgeView{}
}

func TestBridgeRoutes(t *testing.T) {
	for _, raw := range [][]string{
		{"8.8.8.8"},
		{"0.0.0.0/0"},
		{"100.64.0.0/10"},
		{"100.64.0.0/24"},
		{"100.100.0.0/32", "100.100.0.0/31"},
		{"fd7a:115c:a1e0::/48"},
		{"fd7a:115c:a1e0::/64"},
		{"fd7a::/16"},
		{"2001:db8::1"},
		{"192.168.50.1/24"},
		{"::ffff:10.0.0.1"},
		{"fe80::1%eth0"},
		{"not an address"},
	} {
		_, err := checkRoutes(raw)
		require.ErrorIs(t, err, ErrInvalid, "%v", raw)
	}
	routes, err := checkRoutes([]string{" 100.100.1.2 ", "192.168.50.0/24", "fd7a:115c:a1e0::5", "fd00:1::/64", "100.100.1.2/32", ""})
	require.NoError(t, err)
	require.Equal(t, []netip.Prefix{
		netip.MustParsePrefix("100.100.1.2/32"), netip.MustParsePrefix("192.168.50.0/24"),
		netip.MustParsePrefix("fd7a:115c:a1e0::5/128"), netip.MustParsePrefix("fd00:1::/64"),
	}, routes, "single addresses become /32 and /128, duplicates go")
	many := make([]string, maxBridgeRoutes+1)
	for i := range many {
		many[i] = fmt.Sprintf("192.168.%d.0/24", i)
	}
	_, err = checkRoutes(many)
	require.ErrorIs(t, err, ErrInvalid)
}

func TestExternalBridge(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	cn := region(t, db, "cn", "10.150.0.0/24")
	eu := region(t, db, "eu", "10.152.0.0/24")
	nodeHome, err := AddNode(ctx, db, cn.ID, proxy(1), false, now)
	require.NoError(t, err)
	_, err = AddNode(ctx, db, cn.ID, proxy(2), false, now)
	require.NoError(t, err)
	_, err = AddNode(ctx, db, eu.ID, proxy(3), false, now)
	require.NoError(t, err)
	phone, err := CreateDevice(ctx, db, cn.ID, DeviceInput{Hostname: "phone"}, now)
	require.NoError(t, err)
	admitted(t, db, phone, 1)
	laptop, err := CreateDevice(ctx, db, eu.ID, DeviceInput{Hostname: "laptop"}, now)
	require.NoError(t, err)
	group, err := CreateHostGroup(ctx, db, HostGroupInput{Name: "vms", Gateway: "proxy-2"}, now)
	require.NoError(t, err)

	device := func(row model.MeshDevice) string { return "device:" + strconv.FormatUint(uint64(row.ID), 10) }
	hostGroup := "host_group:" + strconv.FormatUint(uint64(group.ID), 10)
	input := BridgeInput{Node: "proxy-1", Interface: "ext0", Routes: []string{"100.100.1.2", "192.168.50.0/24", "fd7a:115c:a1e0::5"}, Allow: []string{"node:proxy-2", device(phone), hostGroup}}
	for _, bad := range []BridgeInput{
		{Node: "proxy-1", Interface: "bad name", Routes: input.Routes},
		{Node: "proxy-1", Interface: "a-name-of-16-byte", Routes: input.Routes},
		{Node: "proxy-1", Interface: "eth1"},
		{Node: "proxy-1", Interface: "eth1", Routes: []string{"8.8.8.8"}},
		{Node: "proxy-1", Interface: "eth1", Routes: input.Routes, Allow: []string{"node:proxy-3"}},
		{Node: "proxy-1", Interface: "eth1", Routes: input.Routes, Allow: []string{device(laptop)}},
		{Node: "proxy-1", Interface: "eth1", Routes: input.Routes, Allow: []string{"device:999"}},
		{Node: "proxy-1", Interface: "eth1", Routes: input.Routes, Allow: []string{"user:1"}},
		{Node: "proxy-4", Interface: "eth1", Routes: input.Routes},
	} {
		_, err := CreateBridge(ctx, db, bad, now)
		require.ErrorIs(t, err, ErrInvalid, "%+v", bad)
	}
	_, err = CreateBridge(ctx, db, BridgeInput{Node: "proxy-1", Interface: "eth1", Routes: []string{"10.150.0.0/25"}}, now)
	require.ErrorIs(t, err, ErrConflict, "a route of a region's range")
	_, err = CreateBridge(ctx, db, BridgeInput{Node: "proxy-1", Interface: "eth1", Routes: []string{"10.127.9.0/24"}}, now)
	require.ErrorIs(t, err, ErrConflict, "a route of the host group supernet")

	bridge, err := CreateBridge(ctx, db, input, now)
	require.NoError(t, err)
	_, err = CreateBridge(ctx, db, input, now)
	require.ErrorIs(t, err, ErrConflict, "a node is one bridge")

	network := nodeNetwork(t, db, proxy(1), "cn")
	require.Equal(t, map[string]any{
		"interface": "ext0",
		"routes":    []string{"100.100.1.2/32", "192.168.50.0/24", "fd7a:115c:a1e0::5/128"},
		"allow":     []string{"10.127.0.0/24", "10.150.0.2/32", *phone.Address + "/32"},
	}, network["external_bridge"])
	require.NotContains(t, nodeNetwork(t, db, proxy(2), "cn"), "external_bridge", "only the bridge node bridges")

	regions, err := List(ctx, db)
	require.NoError(t, err)
	for _, member := range regions[0].Members {
		require.Equal(t, member.NodeRef == "proxy-1", member.ExternalBridge)
	}
	view := bridgeView(t, db, "proxy-1")
	require.Equal(t, cn.ID, view.RegionID)
	require.Nil(t, view.AppliedDigest, "not reported yet")
	require.Equal(t, []string{WarningBridgeUnconfirmed}, view.Warnings)
	require.NoError(t, RecordStatus(ctx, db, proxy(1), bridgeStatus("cn", now, network["external_bridge"].(map[string]any)["allow"].([]string)...), now, now))
	view = bridgeView(t, db, "proxy-1")
	require.True(t, view.Confirmed)
	require.Equal(t, view.Digest, *view.AppliedDigest)
	require.Empty(t, view.Warnings, "confirmed")

	// Our ranges stay clear of the bridge's routes, and the bridge node
	// stays while it bridges.
	_, err = CreateRegion(ctx, db, RegionInput{Code: "lab", Name: "lab", CIDR: "192.168.50.0/24"}, now)
	require.ErrorIs(t, err, ErrConflict)
	require.ErrorIs(t, RemoveNode(ctx, db, nodeHome.ID), ErrConflict)
	_, err = UpdateMember(ctx, db, nodeHome.ID, eu.ID, false, nil, now)
	require.ErrorIs(t, err, ErrConflict)

	// An entry that leaves the region is left out and marked.
	_, err = UpdateHostGroup(ctx, db, group.ID, HostGroupInput{Name: "vms", Gateway: "proxy-1"}, now)
	require.NoError(t, err)
	require.NoError(t, RemoveNode(ctx, db, mustHome(t, db, "proxy-2")))
	view = bridgeView(t, db, "proxy-1")
	require.Contains(t, view.Warnings, WarningAllowOutsideRegion)
	require.Equal(t, []string{"10.150.0.2/32"}, view.Held, "the former member's address is held")

	updated, err := UpdateBridge(ctx, db, bridge.ID, BridgeInput{Node: "proxy-9", Interface: "eth1", Routes: []string{"192.168.60.0/24"}, Allow: []string{device(phone)}}, now)
	require.NoError(t, err)
	require.Equal(t, "proxy-1", updated.NodeRef, "the node never changes")
	require.NoError(t, DeleteBridge(ctx, db, bridge.ID))
	require.NotContains(t, nodeNetwork(t, db, proxy(1), "cn"), "external_bridge")
	require.ErrorIs(t, DeleteBridge(ctx, db, bridge.ID), ErrNotFound)
	var holds int64
	require.NoError(t, db.Model(&model.MeshBridgeHold{}).Where("node_ref = ?", "proxy-1").Count(&holds).Error)
	require.EqualValues(t, 3, holds, "the phone, the host group and the former member wait for the node")
	later := time.Now().UTC().Add(time.Minute)
	// A missing externalBridge, or a network missing from the report, is
	// unknown: the node may still bridge with the old list.
	for _, unknown := range []string{`{"networks":[{"id":"cn","running":true}]}`, `{"networks":[]}`, `{"networks":[{"id":"cn","externalBridge":{"allowDigest":""}}]}`} {
		require.NoError(t, RecordStatus(ctx, db, proxy(1), []byte(unknown), later, later))
		require.NoError(t, db.Model(&model.MeshBridgeHold{}).Where("node_ref = ?", "proxy-1").Count(&holds).Error)
		require.EqualValues(t, 3, holds, unknown)
	}
	require.NoError(t, RecordStatus(ctx, db, proxy(1), []byte(`{"networks":[{"id":"cn","running":true,"externalBridge":null}]}`), now.Add(-time.Hour), now.Add(-time.Hour)))
	require.NoError(t, db.Model(&model.MeshBridgeHold{}).Count(&holds).Error)
	require.EqualValues(t, 3, holds, "a null observed before the bridge was removed")
	var stored model.MeshStatus
	require.NoError(t, db.Where("node_ref = ?", "proxy-1").First(&stored).Error)
	require.True(t, stored.ObservedAt.Equal(later), "a report observed before the stored one is dropped")
	require.NoError(t, RecordStatus(ctx, db, proxy(1), []byte(`{"networks":[{"id":"cn","running":true,"externalBridge":null}]}`), later, later))
	require.NoError(t, db.Model(&model.MeshBridgeHold{}).Count(&holds).Error)
	require.EqualValues(t, 3, holds, "one report alone releases nothing")
	require.NoError(t, RecordStatus(ctx, db, proxy(1), []byte(`{"networks":[{"id":"cn","running":true,"externalBridge":null}]}`), later, later.Add(time.Second)))
	require.NoError(t, db.Model(&model.MeshBridgeHold{}).Count(&holds).Error)
	require.Zero(t, holds, "the node reports the bridge gone")
	require.NoError(t, DeleteHostGroup(ctx, db, group.ID))
	require.NoError(t, RemoveNode(ctx, db, nodeHome.ID))
}

func mustHome(t *testing.T, db *gorm.DB, nodeRef string) uint {
	t.Helper()
	home, err := homeOf(db, nodeRef)
	require.NoError(t, err)
	return home.ID
}

func TestBridgeHoldsAReleasedAddress(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	cn := region(t, db, "cn", "10.150.0.0/24")
	_, err := AddNode(ctx, db, cn.ID, proxy(1), false, now)
	require.NoError(t, err)
	_, err = AddNode(ctx, db, cn.ID, proxy(2), false, now)
	require.NoError(t, err)
	phone, err := CreateDevice(ctx, db, cn.ID, DeviceInput{Hostname: "phone"}, now)
	require.NoError(t, err)
	admitted(t, db, phone, 1)
	group, err := CreateHostGroup(ctx, db, HostGroupInput{Name: "vms", Gateway: "proxy-2"}, now)
	require.NoError(t, err)
	_, err = CreateBridge(ctx, db, BridgeInput{Node: "proxy-1", Interface: "eth1", Routes: []string{"192.168.50.0/24"},
		Allow: []string{"device:" + strconv.FormatUint(uint64(phone.ID), 10), "host_group:" + strconv.FormatUint(uint64(group.ID), 10)}}, now)
	require.NoError(t, err)
	address := *phone.Address
	require.NoError(t, RecordStatus(ctx, db, proxy(1), bridgeStatus("cn", now, "10.127.0.0/24", address+"/32"), now, now))

	// Removed, the phone's address and the group's segment are held until
	// the bridge node reports a list without them.
	require.NoError(t, DeleteDevice(ctx, db, phone.ID, now))
	require.NoError(t, DeleteHostGroup(ctx, db, group.ID))
	require.Equal(t, []string{"10.127.0.0/24", address + "/32"}, bridgeView(t, db, "proxy-1").Held)
	tablet, err := CreateDevice(ctx, db, cn.ID, DeviceInput{Hostname: "tablet"}, now)
	require.NoError(t, err)
	require.NotEqual(t, address, *tablet.Address)
	next, err := CreateHostGroup(ctx, db, HostGroupInput{Name: "lab", Gateway: "proxy-2"}, now)
	require.NoError(t, err)
	require.Equal(t, "10.127.1.0/24", next.Segment)

	// A list applied before the release does not count, nor one other
	// than the list the node is given now.
	require.NoError(t, RecordStatus(ctx, db, proxy(1), bridgeStatus("cn", now), now, now))
	require.Len(t, bridgeView(t, db, "proxy-1").Held, 2)
	later := time.Now().UTC().Add(time.Minute)
	require.NoError(t, RecordStatus(ctx, db, proxy(1), bridgeStatus("cn", later, address+"/32"), later, later))
	require.Len(t, bridgeView(t, db, "proxy-1").Held, 2)
	// Received after the hold, the list without them releases them, even
	// when the node's clock puts appliedAt a day earlier.
	require.NoError(t, RecordStatus(ctx, db, proxy(1), bridgeStatus("cn", now.Add(-24*time.Hour)), later.Add(time.Second), later.Add(time.Second)))
	require.NoError(t, RecordStatus(ctx, db, proxy(1), bridgeStatus("cn", now.Add(-24*time.Hour)), later.Add(2*time.Second), later.Add(2*time.Second)))
	view := bridgeView(t, db, "proxy-1")
	require.Empty(t, view.Held)
	require.True(t, view.Confirmed)
	again, err := CreateDevice(ctx, db, cn.ID, DeviceInput{Hostname: "again"}, now)
	require.NoError(t, err)
	require.Equal(t, address, *again.Address, "a confirmed address is free again")
}

func TestPoolReclaimWaitsForTheBridge(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	lab := region(t, db, "lab", "192.168.9.0/24")
	_, err := AddNode(ctx, db, lab.ID, proxy(1), false, now)
	require.NoError(t, err)
	old := now.Add(-PoolReclaimAfter - 1)
	idle, err := CreateDevice(ctx, db, lab.ID, DeviceInput{Hostname: "idle"}, old)
	require.NoError(t, err)
	admitted(t, db, idle, 1)
	for i := 1; i < PoolSize(netip.MustParsePrefix(lab.CIDR)); i++ {
		_, err := CreateDevice(ctx, db, lab.ID, DeviceInput{Hostname: fmt.Sprintf("d%d", i)}, now)
		require.NoError(t, err)
	}
	_, err = CreateBridge(ctx, db, BridgeInput{Node: "proxy-1", Interface: "eth1", Routes: []string{"10.20.0.0/24"},
		Allow: []string{"device:" + strconv.FormatUint(uint64(idle.ID), 10)}}, now)
	require.NoError(t, err)

	// The only idle address is allowed through the bridge: it is taken
	// from its device first and given out after the bridge confirms.
	_, err = CreateDevice(ctx, db, lab.ID, DeviceInput{Hostname: "next"}, now)
	require.ErrorIs(t, err, ErrPoolFull)
	var row model.MeshDevice
	require.NoError(t, db.First(&row, idle.ID).Error)
	require.Nil(t, row.Address, "released")
	require.Equal(t, []string{*idle.Address + "/32"}, bridgeView(t, db, "proxy-1").Held)
	_, err = CreateDevice(ctx, db, lab.ID, DeviceInput{Hostname: "next"}, now)
	require.ErrorIs(t, err, ErrPoolFull, "still held")

	later := time.Now().UTC().Add(time.Minute)
	require.NoError(t, RecordStatus(ctx, db, proxy(1), bridgeStatus("lab", later), later, later))
	require.NoError(t, RecordStatus(ctx, db, proxy(1), bridgeStatus("lab", later), later, later.Add(time.Second)))
	next, err := CreateDevice(ctx, db, lab.ID, DeviceInput{Hostname: "next"}, now)
	require.NoError(t, err)
	require.Equal(t, *idle.Address, *next.Address)
}

// A prefix removed again waits again: a report received between the two
// removals confirms nothing about the second.
func TestBridgeHoldWaitsAgainWhenRemovedAgain(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	cn := region(t, db, "cn", "10.150.0.0/24")
	for _, i := range []uint32{1, 2} {
		_, err := AddNode(ctx, db, cn.ID, proxy(i), false, now)
		require.NoError(t, err)
	}
	input := BridgeInput{Interface: "eth1", Routes: []string{"192.168.50.0/24"}, Allow: []string{"node:proxy-2"}}
	input.Node = "proxy-1"
	bridge, err := CreateBridge(ctx, db, input, now)
	require.NoError(t, err)
	without := BridgeInput{Interface: "eth1", Routes: []string{"192.168.50.0/24"}, Allow: []string{}}
	_, err = UpdateBridge(ctx, db, bridge.ID, without, now)
	require.NoError(t, err)
	first := time.Now().UTC().Add(-time.Hour)
	require.NoError(t, db.Model(&model.MeshBridgeHold{}).Where("node_ref = ?", "proxy-1").Update("created_at", first).Error)
	_, err = UpdateBridge(ctx, db, bridge.ID, input, now)
	require.NoError(t, err)
	_, err = UpdateBridge(ctx, db, bridge.ID, without, now)
	require.NoError(t, err)
	var hold model.MeshBridgeHold
	require.NoError(t, db.Where("node_ref = ?", "proxy-1").First(&hold).Error)
	require.True(t, hold.CreatedAt.After(first.Add(30*time.Minute)), "the wait starts again")

	between := first.Add(time.Minute)
	require.NoError(t, RecordStatus(ctx, db, proxy(1), bridgeStatus("cn", between), between, between))
	require.Len(t, bridgeView(t, db, "proxy-1").Held, 1, "received before the second removal")
	later := time.Now().UTC().Add(time.Minute)
	require.NoError(t, RecordStatus(ctx, db, proxy(1), bridgeStatus("cn", later), later, later))
	require.NoError(t, RecordStatus(ctx, db, proxy(1), bridgeStatus("cn", later), later, later.Add(time.Second)))
	require.Empty(t, bridgeView(t, db, "proxy-1").Held)
}

// The Agent's alert shows a kernel without external network bridges, and
// counts as a node running no bridge: what was held for it is released.
func TestBridgeUnsupportedAlert(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	cn := region(t, db, "cn", "10.150.0.0/24")
	for _, i := range []uint32{1, 2} {
		_, err := AddNode(ctx, db, cn.ID, proxy(i), false, now)
		require.NoError(t, err)
	}
	bridge, err := CreateBridge(ctx, db, BridgeInput{Node: "proxy-1", Interface: "eth1", Routes: []string{"192.168.50.0/24"}, Allow: []string{"node:proxy-2"}}, now)
	require.NoError(t, err)
	require.NotContains(t, bridgeView(t, db, "proxy-1").Warnings, WarningBridgeUnsupported)
	unsupported := []byte(`{"networks":[{"id":"cn","running":true,"alerts":[{"code":"external_bridge_unsupported"}]}]}`)
	require.NoError(t, RecordStatus(ctx, db, proxy(1), unsupported, now, now))
	view := bridgeView(t, db, "proxy-1")
	require.Contains(t, view.Warnings, WarningBridgeUnsupported)
	require.False(t, view.Confirmed)

	_, err = UpdateBridge(ctx, db, bridge.ID, BridgeInput{Interface: "eth1", Routes: []string{"192.168.50.0/24"}, Allow: []string{}}, now)
	require.NoError(t, err)
	require.Len(t, bridgeView(t, db, "proxy-1").Held, 1)
	before := time.Now().UTC().Add(-time.Hour)
	require.NoError(t, RecordStatus(ctx, db, proxy(1), unsupported, before, before))
	require.Len(t, bridgeView(t, db, "proxy-1").Held, 1, "received before the removal")
	later := time.Now().UTC().Add(time.Minute)
	require.NoError(t, RecordStatus(ctx, db, proxy(1), unsupported, later, later))
	require.NoError(t, RecordStatus(ctx, db, proxy(1), unsupported, later, later.Add(time.Second)))
	require.Empty(t, bridgeView(t, db, "proxy-1").Held)
}

// A hold is released by two consecutive reports that show the release:
// never by the first report of a node, nor across one that does not.
func TestBridgeHoldNeedsTwoConsecutiveReports(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	cn := region(t, db, "cn", "10.150.0.0/24")
	for _, i := range []uint32{1, 2} {
		_, err := AddNode(ctx, db, cn.ID, proxy(i), false, now)
		require.NoError(t, err)
	}
	bridge, err := CreateBridge(ctx, db, BridgeInput{Node: "proxy-1", Interface: "eth1", Routes: []string{"192.168.50.0/24"}, Allow: []string{"node:proxy-2"}}, now)
	require.NoError(t, err)
	_, err = UpdateBridge(ctx, db, bridge.ID, BridgeInput{Interface: "eth1", Routes: []string{"192.168.50.0/24"}, Allow: []string{}}, now)
	require.NoError(t, err)

	at := time.Now().UTC().Add(time.Minute)
	report := func(payload []byte) {
		t.Helper()
		at = at.Add(time.Second)
		require.NoError(t, RecordStatus(ctx, db, proxy(1), payload, at, at))
	}
	released, other := bridgeStatus("cn", at), bridgeStatus("cn", at, "10.150.0.9/32")
	report(released)
	require.Len(t, bridgeView(t, db, "proxy-1").Held, 1, "the node's first report has none before it")
	report(other)
	report(released)
	require.Len(t, bridgeView(t, db, "proxy-1").Held, 1, "yes, no, yes")
	report(released)
	require.Empty(t, bridgeView(t, db, "proxy-1").Held)
}

// A node whose clock is set back keeps reporting: an earlier observedAt
// counts as out of order only within reorderWindow of the stored report
// by receive time, and its reports release holds again.
func TestStatusAfterClockSetBack(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	cn := region(t, db, "cn", "10.150.0.0/24")
	for _, i := range []uint32{1, 2} {
		_, err := AddNode(ctx, db, cn.ID, proxy(i), false, now)
		require.NoError(t, err)
	}
	bridge, err := CreateBridge(ctx, db, BridgeInput{Node: "proxy-1", Interface: "eth1", Routes: []string{"192.168.50.0/24"}, Allow: []string{"node:proxy-2"}}, now)
	require.NoError(t, err)
	_, err = UpdateBridge(ctx, db, bridge.ID, BridgeInput{Interface: "eth1", Routes: []string{"192.168.50.0/24"}, Allow: []string{}}, now)
	require.NoError(t, err)
	released := bridgeStatus("cn", now)
	stored := func() model.MeshStatus {
		t.Helper()
		var row model.MeshStatus
		require.NoError(t, db.Where("node_ref = ?", "proxy-1").First(&row).Error)
		return row
	}

	received := time.Now().UTC().Add(time.Minute)
	observed := received
	require.NoError(t, RecordStatus(ctx, db, proxy(1), bridgeStatus("cn", now, "10.150.0.9/32"), observed, received))
	dropped := droppedReports.Load()
	back := observed.Add(-2 * time.Hour)
	require.NoError(t, RecordStatus(ctx, db, proxy(1), released, back, received.Add(time.Minute)))
	require.True(t, stored().ObservedAt.Equal(observed), "out of order within the window")
	require.Equal(t, dropped+1, droppedReports.Load())

	// Set back by two hours: taken once the window has passed.
	require.NoError(t, RecordStatus(ctx, db, proxy(1), released, back, received.Add(3*time.Minute)))
	require.True(t, stored().ObservedAt.Equal(back))
	require.Len(t, bridgeView(t, db, "proxy-1").Held, 1)
	require.NoError(t, RecordStatus(ctx, db, proxy(1), released, back.Add(time.Minute), received.Add(4*time.Minute)))
	require.Empty(t, bridgeView(t, db, "proxy-1").Held, "the set-back node still releases")
	require.Equal(t, dropped+1, droppedReports.Load())
}

// While a network reports external_bridge_downgrade_residue, old bridge
// rules may remain: nothing held there is released, even with null or
// external_bridge_unsupported in two consecutive reports.
func TestBridgeDowngradeResidueKeepsHolds(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	cn := region(t, db, "cn", "10.150.0.0/24")
	for _, i := range []uint32{1, 2} {
		_, err := AddNode(ctx, db, cn.ID, proxy(i), false, now)
		require.NoError(t, err)
	}
	bridge, err := CreateBridge(ctx, db, BridgeInput{Node: "proxy-1", Interface: "eth1", Routes: []string{"192.168.50.0/24"}, Allow: []string{"node:proxy-2"}}, now)
	require.NoError(t, err)
	require.NoError(t, DeleteBridge(ctx, db, bridge.ID))
	var holds int64
	count := func() int64 {
		t.Helper()
		require.NoError(t, db.Model(&model.MeshBridgeHold{}).Where("node_ref = ?", "proxy-1").Count(&holds).Error)
		return holds
	}
	require.EqualValues(t, 1, count())

	at := time.Now().UTC().Add(time.Minute)
	report := func(payload string) {
		t.Helper()
		at = at.Add(time.Second)
		require.NoError(t, RecordStatus(ctx, db, proxy(1), []byte(payload), at, at))
	}
	for _, residue := range []string{
		`{"networks":[{"id":"cn","running":true,"externalBridge":null,"alerts":[{"code":"external_bridge_downgrade_residue"}]}]}`,
		`{"networks":[{"id":"cn","running":true,"alerts":[{"code":"external_bridge_unsupported"},{"code":"external_bridge_downgrade_residue"}]}]}`,
	} {
		report(residue)
		report(residue)
		require.EqualValues(t, 1, count(), residue)
	}
	// Cleared: the next two reports without the alert release.
	report(`{"networks":[{"id":"cn","running":true,"externalBridge":null}]}`)
	require.EqualValues(t, 1, count(), "the report before still had the alert")
	report(`{"networks":[{"id":"cn","running":true,"externalBridge":null}]}`)
	require.Zero(t, count())
}

// external_bridge_lock_held marks the bridge unsupported and, since the
// process holding the lock may be an old instance that still bridges,
// releases nothing while reported, even with null in two consecutive
// reports; once it clears, two reports without it release.
func TestBridgeLockHeldAlert(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	cn := region(t, db, "cn", "10.150.0.0/24")
	for _, i := range []uint32{1, 2} {
		_, err := AddNode(ctx, db, cn.ID, proxy(i), false, now)
		require.NoError(t, err)
	}
	bridge, err := CreateBridge(ctx, db, BridgeInput{Node: "proxy-1", Interface: "eth1", Routes: []string{"192.168.50.0/24"}, Allow: []string{"node:proxy-2"}}, now)
	require.NoError(t, err)
	_, err = UpdateBridge(ctx, db, bridge.ID, BridgeInput{Interface: "eth1", Routes: []string{"192.168.50.0/24"}, Allow: []string{}}, now)
	require.NoError(t, err)
	require.Len(t, bridgeView(t, db, "proxy-1").Held, 1)

	at := time.Now().UTC().Add(time.Minute)
	report := func(payload string) {
		t.Helper()
		at = at.Add(time.Second)
		require.NoError(t, RecordStatus(ctx, db, proxy(1), []byte(payload), at, at))
	}
	for _, held := range []string{
		`{"networks":[{"id":"cn","running":true,"alerts":[{"code":"external_bridge_lock_held"}]}]}`,
		`{"networks":[{"id":"cn","running":true,"externalBridge":null,"alerts":[{"code":"external_bridge_lock_held"}]}]}`,
		`{"networks":[{"id":"cn","running":true,"alerts":[{"code":"external_bridge_unsupported"},{"code":"external_bridge_lock_held"}]}]}`,
	} {
		report(held)
		report(held)
		view := bridgeView(t, db, "proxy-1")
		require.Contains(t, view.Warnings, WarningBridgeUnsupported, held)
		require.Len(t, view.Held, 1, held)
	}
	report(`{"networks":[{"id":"cn","running":true,"externalBridge":null}]}`)
	require.Len(t, bridgeView(t, db, "proxy-1").Held, 1, "the report before still had the alert")
	report(`{"networks":[{"id":"cn","running":true,"externalBridge":null}]}`)
	require.Empty(t, bridgeView(t, db, "proxy-1").Held)
}

// A name the bridge node publishes for one of its external addresses is
// listed as an external device's and delivered like the others (spec
// section 15.12 item 5). Only the gateway's own bridge counts: a name
// another gateway publishes for a bridged address stays local and names
// the bridge nodes. The kind follows the bridge as it is now, and a
// duplicate is marked whatever its kind (R28). Only bridge nodes of the
// gateway's own region are listed in bridged_by.
func TestExternalDeviceNames(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	cn := region(t, db, "cn", "10.150.0.0/24")
	eu := region(t, db, "eu", "10.152.0.0/24")
	for _, i := range []uint32{1, 2, 3} {
		_, err := AddNode(ctx, db, cn.ID, proxy(i), false, now)
		require.NoError(t, err)
	}
	bridge, err := CreateBridge(ctx, db, BridgeInput{Node: "proxy-1", Interface: "eth1", Routes: []string{"192.168.50.0/24", "100.100.1.1/32"}, Allow: []string{"node:proxy-3"}}, now)
	require.NoError(t, err)
	// A bridge advertises its routes only in its own region: the bridge of
	// another region with the same addresses is not listed in bridged_by.
	_, err = AddNode(ctx, db, eu.ID, proxy(4), false, now)
	require.NoError(t, err)
	_, err = CreateBridge(ctx, db, BridgeInput{Node: "proxy-4", Interface: "eth1", Routes: []string{"192.168.50.0/24"}, Allow: []string{}}, now)
	require.NoError(t, err)
	for _, input := range []DeviceNameInput{
		{Gateway: "proxy-1", Name: "nas", Address: "192.168.50.7"},
		{Gateway: "proxy-1", Name: "edge", Address: "100.100.1.1"},
		{Gateway: "proxy-1", Name: "printer", Address: "192.168.60.1"},
		{Gateway: "proxy-2", Name: "camera", Address: "192.168.50.8"},
		{Gateway: "proxy-2", Name: "nas", Address: "192.168.70.1"},
	} {
		_, err := CreateDeviceName(ctx, db, input, now)
		require.NoError(t, err)
	}
	type kind struct {
		source    string
		bridgedBy []string
		duplicate bool
	}
	kinds := func() map[string]kind {
		list, err := Names(ctx, db)
		require.NoError(t, err)
		byAddress := map[string]kind{}
		for _, entry := range list.Entries {
			if entry.Source != NameNode {
				byAddress[entry.Address] = kind{entry.Source, entry.BridgedBy, entry.Duplicate}
			}
		}
		return byAddress
	}
	none := []string{}
	require.Equal(t, map[string]kind{
		"192.168.50.7": {NameExternal, none, true},
		"100.100.1.1":  {NameExternal, none, false},
		"192.168.60.1": {NameLocal, none, false},
		"192.168.50.8": {NameLocal, []string{"proxy-1"}, false},
		"192.168.70.1": {NameLocal, none, true},
	}, kinds())
	dns, err := dnsSection(db.WithContext(ctx))
	require.NoError(t, err)
	require.Contains(t, dns["names"], map[string]any{"name": "nas.cn", "address": "192.168.50.7"})
	require.Contains(t, dns["names"], map[string]any{"name": "nas.cn", "address": "192.168.70.1"})
	require.Contains(t, dns["names"], map[string]any{"name": "edge.cn", "address": "100.100.1.1"})

	_, err = UpdateBridge(ctx, db, bridge.ID, BridgeInput{Node: "proxy-1", Interface: "eth1", Routes: []string{"100.100.1.1/32"}, Allow: []string{"node:proxy-3"}}, now)
	require.NoError(t, err)
	got := kinds()
	require.Equal(t, kind{NameLocal, none, true}, got["192.168.50.7"], "a route taken out of the bridge")
	require.Equal(t, kind{NameLocal, none, false}, got["192.168.50.8"])
	require.Equal(t, kind{NameExternal, none, false}, got["100.100.1.1"])

	require.NoError(t, DeleteBridge(ctx, db, bridge.ID))
	require.Equal(t, kind{NameLocal, none, false}, kinds()["100.100.1.1"], "the bridge deleted")
}
