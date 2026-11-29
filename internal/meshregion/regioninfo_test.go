package meshregion

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/AnixOps/anix-control/sdk/agentcontrol"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// reportFeatures stores the latest report of ref, which names features.
func reportFeatures(t *testing.T, db *gorm.DB, ref string, names ...string) {
	t.Helper()
	list, err := json.Marshal(names)
	require.NoError(t, err)
	row := model.MeshStatus{NodeRef: ref, Payload: fmt.Sprintf(`{"features":%s,"networks":[]}`, list), ObservedAt: now, ReceivedAt: now}
	require.NoError(t, db.Clauses(clause.OnConflict{UpdateAll: true}).Create(&row).Error)
}

// networksByID answers the networks of a member by their id.
func networksByID(networks []map[string]any) map[string]map[string]any {
	answer := map[string]map[string]any{}
	for _, network := range networks {
		answer[network["id"].(string)] = network
	}
	return answer
}

func regionInfoOf(t *testing.T, network map[string]any) map[string]any {
	t.Helper()
	info, ok := network["region_info"].(map[string]any)
	require.True(t, ok, "the network has a region_info object")
	return info
}

func sortedAddresses(addresses ...string) []string {
	sort.Slice(addresses, func(i, j int) bool { return netip.MustParseAddr(addresses[i]).Less(netip.MustParseAddr(addresses[j])) })
	return addresses
}

// An Agent node gets region_info on its managed networks when its latest
// report lists mesh_region_info, never on a legacy network, and without the
// capability the key is absent. Region, border and capability changes
// change what is built, and a capability change tells the node.
func TestRegionInfoOfANode(t *testing.T) {
	db, cn, eu := legacyEnv(t)
	ctx := context.Background()
	row := newLegacy(t, db)
	border, err := AddNode(ctx, db, cn.ID, proxy(1), true, now)
	require.NoError(t, err)
	plain, err := AddNode(ctx, db, cn.ID, proxy(2), false, now)
	require.NoError(t, err)
	_, err = AddNode(ctx, db, eu.ID, proxy(3), false, now)
	require.NoError(t, err)
	for node, address := range map[string]string{"proxy-1": "10.126.0.5", "proxy-2": "10.126.0.6"} {
		_, err := AddLegacyBridge(ctx, db, row.ID, LegacyBridgeInput{Node: node, Address: address}, now)
		require.NoError(t, err)
	}
	networksOf := func(node uint32) map[string]map[string]any {
		t.Helper()
		member, err := NodeMember(db, proxy(node))
		require.NoError(t, err)
		return networksByID(member["networks"].([]map[string]any))
	}

	// No report, or a report without the capability: no key at all.
	for _, network := range networksOf(2) {
		require.NotContains(t, network, "region_info")
	}
	reportFeatures(t, db, "proxy-2", "mesh", FeatureNativeKeys)
	reportFeatures(t, db, "proxy-1", "mesh", FeatureRegionInfo)
	encoded, err := json.Marshal(networksOf(2))
	require.NoError(t, err)
	require.NotContains(t, string(encoded), "region_info")
	require.Contains(t, networksOf(2), "old", "the node has its legacy network")

	// With the capability: managed networks only. The reports are per node.
	reportFeatures(t, db, "proxy-2", "mesh", FeatureRegionInfo)
	directory := []map[string]any{{"code": "cn", "subnet": "10.150.0.0/16"}, {"code": "eu", "subnet": "10.152.0.0/16"}}
	networks := networksOf(2)
	require.Equal(t, map[string]any{"code": "cn", "directory": directory, "border_addresses": []string{border.Address}}, regionInfoOf(t, networks["cn"]))
	require.Equal(t, KindLegacy, networks["old"]["kind"])
	require.NotContains(t, networks["old"], "region_info", "a legacy network never has it")
	// The boundary node is in eu as well: its network there lists eu's
	// own code, the same directory and no border node (it is not eu's home).
	networks = networksOf(1)
	require.Equal(t, map[string]any{"code": "eu", "directory": directory, "border_addresses": []string{}}, regionInfoOf(t, networks["eu"]))
	require.NotContains(t, networks["old"], "region_info")

	// A second boundary node, and a new region, change what is built.
	_, err = UpdateMember(ctx, db, plain.ID, 0, true, nil, now)
	require.NoError(t, err)
	us := region(t, db, "us", "10.153.0.0/16")
	info := regionInfoOf(t, networksOf(2)["cn"])
	require.Equal(t, sortedAddresses(border.Address, plain.Address), info["border_addresses"])
	require.Equal(t, append(append([]map[string]any{}, directory...), map[string]any{"code": "us", "subnet": "10.153.0.0/16"}), info["directory"])
	// A disabled region leaves the directory.
	_, err = UpdateRegion(ctx, db, us.ID, RegionInput{Code: "us", Name: "us", CIDR: "10.153.0.0/16", Enabled: false}, now)
	require.NoError(t, err)
	require.Equal(t, directory, regionInfoOf(t, networksOf(2)["cn"])["directory"])
	// A node that stops being a boundary node leaves the list.
	_, err = UpdateMember(ctx, db, border.ID, 0, false, nil, now)
	require.NoError(t, err)
	require.Equal(t, []string{plain.Address}, regionInfoOf(t, networksOf(2)["cn"])["border_addresses"])

	// A report that starts or stops to list the capability tells its node.
	var told []string
	cancel := OnChange(func(nodes []agentcontrol.AgentNode) {
		for _, node := range nodes {
			told = append(told, node.String())
		}
	})
	defer cancel()
	at := now
	report := func(features string) {
		t.Helper()
		at = at.Add(time.Minute)
		require.NoError(t, RecordStatus(ctx, db, proxy(2), fmt.Appendf(nil, `{"features":%s,"networks":[]}`, features), at, at))
	}
	report(`["mesh","mesh_region_info"]`)
	told = nil
	report(`["mesh"]`)
	require.Contains(t, told, "proxy-2")
	for _, network := range networksOf(2) {
		require.NotContains(t, network, "region_info", "the latest report rules")
	}
	told = nil
	report(`["mesh","mesh_region_info"]`)
	require.Contains(t, told, "proxy-2")
	require.Contains(t, networksOf(2)["cn"], "region_info")
}

// The device path: the key follows the capabilities the read names, else the
// latest report's, and is absent (never null) without mesh_region_info.
func requireDeviceRegionInfo(t *testing.T, db *gorm.DB) {
	t.Helper()
	ctx := context.Background()
	cn := region(t, db, "cn", "10.150.0.0/24")
	region(t, db, "eu", "10.152.0.0/24")
	border, err := AddNode(ctx, db, cn.ID, proxy(1), true, now)
	require.NoError(t, err)
	issued, err := CreateEnrollment(ctx, db, EnrollmentInput{Hostname: "laptop", RegionID: cn.ID}, nil, now)
	require.NoError(t, err)
	enrolled, err := Enroll(ctx, db, EnrollRequest{Features: meshFeatures, Token: issued.Token, DeviceKey: strings.Repeat("r", 32), StaticKey: testStaticKey(3)}, now)
	require.NoError(t, err)
	device, err := Authenticate(ctx, db, enrolled.DeviceToken, now)
	require.NoError(t, err)
	first := func(config map[string]any) map[string]any {
		t.Helper()
		return config["networks"].([]map[string]any)[0]
	}

	require.NotContains(t, first(enrolled.Config), "region_info")
	encoded, err := json.Marshal(enrolled.Config)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), "region_info")

	with := append([]string{FeatureRegionInfo}, meshFeatures...)
	config, err := DeviceConfig(ctx, db, device, with, now)
	require.NoError(t, err)
	want := map[string]any{
		"code":             "cn",
		"directory":        []map[string]any{{"code": "cn", "subnet": "10.150.0.0/24"}, {"code": "eu", "subnet": "10.152.0.0/24"}},
		"border_addresses": []string{border.Address},
	}
	require.Equal(t, want, regionInfoOf(t, first(config)))
	// The region's own entry is the network's segment.
	require.Equal(t, "10.150.0.0/24", regionInfoOf(t, first(config))["directory"].([]map[string]any)[0]["subnet"])

	// The latest report, when the read names nothing.
	reportFeatures(t, db, DeviceRef(device.ID), append([]string{FeatureRegionInfo}, meshFeatures...)...)
	config, err = DeviceConfig(ctx, db, device, nil, now)
	require.NoError(t, err)
	require.Equal(t, want, regionInfoOf(t, first(config)))
	config, err = DeviceConfig(ctx, db, device, meshFeatures, now)
	require.NoError(t, err)
	require.NotContains(t, first(config), "region_info", "the read's names rule over the report")

	// A border node leaving and a region added change the answer.
	_, err = UpdateMember(ctx, db, border.ID, 0, false, nil, now)
	require.NoError(t, err)
	region(t, db, "as", "10.153.0.0/24")
	config, err = DeviceConfig(ctx, db, device, with, now)
	require.NoError(t, err)
	info := regionInfoOf(t, first(config))
	require.Equal(t, []string{}, info["border_addresses"])
	require.Equal(t, []map[string]any{{"code": "as", "subnet": "10.153.0.0/24"}, {"code": "cn", "subnet": "10.150.0.0/24"}, {"code": "eu", "subnet": "10.152.0.0/24"}}, info["directory"])
}

func TestRegionInfoOfADevice(t *testing.T) {
	requireDeviceRegionInfo(t, openDB(t))
}

func TestPostgresRegionInfoOfADevice(t *testing.T) {
	requireDeviceRegionInfo(t, openPostgres(t))
}

// The directory holds 256 regions at most and keeps the network's own; the
// border list holds 64 addresses at most, inside the network's segment.
func TestRegionInfoLimits(t *testing.T) {
	db := openDB(t)
	cn := region(t, db, "cn", "10.150.0.0/24")
	for i := 0; i < 256; i++ {
		// All sort before "cn": the region itself is the last of 257.
		row := model.MeshRegion{Code: fmt.Sprintf("a%03d", i), Name: "a", CIDR: fmt.Sprintf("10.%d.%d.0/24", 200+i/250, i%250), Enabled: true, CreatedAt: now, UpdatedAt: now}
		require.NoError(t, db.Create(&row).Error)
	}
	for i := 0; i < 66; i++ {
		address := fmt.Sprintf("10.150.0.%d", i+1)
		if i == 65 {
			address = "10.9.9.9" // outside the segment
		}
		member := model.MeshMember{RegionID: cn.ID, NodeRef: fmt.Sprintf("proxy-%d", 100+i), Address: address, Home: true, Boundary: true, CreatedAt: now}
		require.NoError(t, db.Create(&member).Error)
	}
	info, err := regionInfo(db, cn, netip.MustParsePrefix("10.150.0.0/24"))
	require.NoError(t, err)
	directory := info["directory"].([]map[string]any)
	require.Len(t, directory, 256)
	require.Equal(t, map[string]any{"code": "cn", "subnet": "10.150.0.0/24"}, directory[255])
	require.Equal(t, "a254", directory[254]["code"], "the last other region is cut")
	borders := info["border_addresses"].([]string)
	require.Len(t, borders, 64)
	require.Equal(t, "10.150.0.1", borders[0])
	require.Equal(t, "10.150.0.64", borders[63])
}
