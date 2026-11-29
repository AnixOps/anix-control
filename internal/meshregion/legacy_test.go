package meshregion

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"sort"
	"testing"
	"time"

	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

const legacySecret = "old-net-secret-value"

// legacyEnv opens a database with a key-encryption key and two regions.
func legacyEnv(t *testing.T) (*gorm.DB, model.MeshRegion, model.MeshRegion) {
	t.Helper()
	useLegacyKEK(t, base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)))
	db := openDB(t)
	return db, region(t, db, "cn", "10.150.0.0/16"), region(t, db, "eu", "10.152.0.0/16")
}

func useLegacyKEK(t *testing.T, kek string) {
	t.Helper()
	before := legacyKEK
	legacyKEK = func() string { return kek }
	t.Cleanup(func() { legacyKEK = before })
}

func legacyInput() LegacyInput {
	return LegacyInput{Code: "old", Name: "Old Net ", Secret: legacySecret, Cipher: "aes-gcm", CIDR: "10.126.0.0/16",
		Subnets: []string{"192.168.50.0/24"}, Peers: []string{"old.example.com:11010"}}
}

func newLegacy(t *testing.T, db *gorm.DB) model.MeshLegacyNetwork {
	t.Helper()
	row, err := CreateLegacyNetwork(context.Background(), db, legacyInput(), now)
	require.NoError(t, err)
	return row
}

func TestLegacyNetworkValidation(t *testing.T) {
	db, _, _ := legacyEnv(t)
	ctx := context.Background()
	manySubnets := make([]string, 65)
	for i := range manySubnets {
		manySubnets[i] = fmt.Sprintf("10.200.%d.0/24", i)
	}
	manyPeers := make([]string, 17)
	for i := range manyPeers {
		manyPeers[i] = fmt.Sprintf("h%d.example.com:11010", i)
	}
	for name, change := range map[string]func(*LegacyInput){
		"code":              func(in *LegacyInput) { in.Code = "C" },
		"code ends":         func(in *LegacyInput) { in.Code = "old-" },
		"empty name":        func(in *LegacyInput) { in.Name = "" },
		"long name":         func(in *LegacyInput) { in.Name = string(bytes.Repeat([]byte("n"), 65)) },
		"control in name":   func(in *LegacyInput) { in.Name = "a\nb" },
		"no secret":         func(in *LegacyInput) { in.Secret = "" },
		"long secret":       func(in *LegacyInput) { in.Secret = string(bytes.Repeat([]byte("s"), 257)) },
		"cipher":            func(in *LegacyInput) { in.Cipher = "rc4" },
		"no cipher":         func(in *LegacyInput) { in.Cipher = "" },
		"none and secure":   func(in *LegacyInput) { in.Cipher, in.SecureMode = "none", true },
		"public cidr":       func(in *LegacyInput) { in.CIDR = "8.8.0.0/16" },
		"host bits":         func(in *LegacyInput) { in.CIDR = "10.126.0.1/16" },
		"ipv6 cidr":         func(in *LegacyInput) { in.CIDR = "fd00::/64" },
		"short prefix":      func(in *LegacyInput) { in.CIDR = "10.0.0.0/7" },
		"public subnet":     func(in *LegacyInput) { in.Subnets = []string{"8.8.8.0/24"} },
		"too many subnets":  func(in *LegacyInput) { in.Subnets = manySubnets },
		"peer without port": func(in *LegacyInput) { in.Peers = []string{"old.example.com"} },
		"peer port 0":       func(in *LegacyInput) { in.Peers = []string{"old.example.com:0"} },
		"peer port":         func(in *LegacyInput) { in.Peers = []string{"old.example.com:70000"} },
		"peer host":         func(in *LegacyInput) { in.Peers = []string{"bad_host:1"} },
		"too many peers":    func(in *LegacyInput) { in.Peers = manyPeers },
	} {
		input := legacyInput()
		change(&input)
		_, err := CreateLegacyNetwork(ctx, db, input, now)
		require.ErrorIs(t, err, ErrInvalid, name)
		require.NotContains(t, fmt.Sprint(err), legacySecret, name)
	}
	// The name is kept as given, with its white space; duplicates are cleaned.
	input := legacyInput()
	input.Peers = []string{"old.example.com:11010", " old.example.com:11010 ", "", "[2001:db8::1]:11010"}
	input.Subnets = []string{"192.168.50.0/24", "192.168.50.0/24"}
	row, err := CreateLegacyNetwork(ctx, db, input, now)
	require.NoError(t, err)
	require.Equal(t, "Old Net ", row.Name)
	require.Equal(t, "old.example.com:11010,[2001:db8::1]:11010", row.Peers)
	require.Equal(t, "192.168.50.0/24", row.Subnets)

	// Codes and names are unique, and keep out of the regions'.
	for name, change := range map[string]func(*LegacyInput){
		"code":        func(in *LegacyInput) { in.Name = "Another"; in.CIDR = "10.130.0.0/16" },
		"name":        func(in *LegacyInput) { in.Code = "other"; in.CIDR = "10.130.0.0/16" },
		"region code": func(in *LegacyInput) { in.Code = "cn"; in.Name = "Another"; in.CIDR = "10.130.0.0/16" },
		"region name": func(in *LegacyInput) { in.Code = "other"; in.Name = "mesh-eu"; in.CIDR = "10.130.0.0/16" },
		"legacy cidr": func(in *LegacyInput) { in.Code = "other"; in.Name = "Another"; in.CIDR = "10.126.0.0/16" },
	} {
		input := legacyInput()
		change(&input)
		_, err := CreateLegacyNetwork(ctx, db, input, now)
		require.ErrorIs(t, err, ErrConflict, name)
	}
}

func TestLegacyNetworkUpdateAndDelete(t *testing.T) {
	db, cn, _ := legacyEnv(t)
	ctx := context.Background()
	row := newLegacy(t, db)
	node, err := AddNode(ctx, db, cn.ID, proxy(1), false, now)
	require.NoError(t, err)
	_ = node
	bridge, err := AddLegacyBridge(ctx, db, row.ID, LegacyBridgeInput{Node: "proxy-1", Address: "10.126.0.5"}, now)
	require.NoError(t, err)

	input := legacyInput()
	input.Secret = ""
	input.Name = "Renamed"
	input.SecureMode = true
	input.Cipher = "chacha20"
	input.Peers = nil
	updated, err := UpdateLegacyNetwork(ctx, db, row.ID, input, now.Add(time.Hour))
	require.NoError(t, err)
	require.Equal(t, row.SecretSealed, updated.SecretSealed, "an empty secret keeps the network key")
	require.Equal(t, "Renamed", updated.Name)
	require.Empty(t, updated.Peers)
	var stored model.MeshLegacyNetwork
	require.NoError(t, db.First(&stored, row.ID).Error)
	require.Equal(t, "chacha20", stored.Cipher)
	require.True(t, stored.SecureMode)

	input.Secret = "new-secret"
	updated, err = UpdateLegacyNetwork(ctx, db, row.ID, input, now)
	require.NoError(t, err)
	require.NotEqual(t, row.SecretSealed, updated.SecretSealed)
	plain, err := openLegacySecret("old", updated.SecretSealed)
	require.NoError(t, err)
	require.Equal(t, "new-secret", plain)

	input.Code = "changed"
	_, err = UpdateLegacyNetwork(ctx, db, row.ID, input, now)
	require.ErrorIs(t, err, ErrInvalid, "the code never changes")
	input = legacyInput()
	input.CIDR = "10.130.0.0/16"
	_, err = UpdateLegacyNetwork(ctx, db, row.ID, input, now)
	require.ErrorIs(t, err, ErrConflict, "a range that leaves a bridge address outside")
	_, err = UpdateLegacyNetwork(ctx, db, 99, legacyInput(), now)
	require.ErrorIs(t, err, ErrNotFound)

	require.NoError(t, DeleteLegacyNetwork(ctx, db, row.ID))
	require.ErrorIs(t, DeleteLegacyNetwork(ctx, db, row.ID), ErrNotFound)
	var count int64
	require.NoError(t, db.Model(&model.MeshLegacyBridge{}).Where("id = ?", bridge.ID).Count(&count).Error)
	require.Zero(t, count, "the bridges go with the network")
	require.NoError(t, db.Model(&model.MeshLegacyNetwork{}).Count(&count).Error)
	require.Zero(t, count)
}

func TestLegacySecretIsSealed(t *testing.T) {
	db, _, _ := legacyEnv(t)
	row := newLegacy(t, db)
	var stored model.MeshLegacyNetwork
	require.NoError(t, db.First(&stored, row.ID).Error)
	require.NotEqual(t, legacySecret, stored.SecretSealed)
	require.NotContains(t, stored.SecretSealed, legacySecret)
	plain, err := openLegacySecret("old", stored.SecretSealed)
	require.NoError(t, err)
	require.Equal(t, legacySecret, plain)

	// The code is bound as additional data.
	_, err = openLegacySecret("other", stored.SecretSealed)
	require.Error(t, err)
	require.NotContains(t, err.Error(), legacySecret)
	_, err = openLegacySecret("old", "not base64 !")
	require.Error(t, err)

	// Two seals of the same key differ (random nonce).
	again, err := sealLegacySecret("old", legacySecret)
	require.NoError(t, err)
	require.NotEqual(t, stored.SecretSealed, again)

	// A key-encryption key that changed cannot open it.
	useLegacyKEK(t, base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{8}, 32)))
	_, err = openLegacySecret("old", stored.SecretSealed)
	require.Error(t, err)

	// Without a usable key-encryption key nothing is created.
	for _, kek := range []string{"", "not a key"} {
		useLegacyKEK(t, kek)
		input := legacyInput()
		input.Code, input.Name, input.CIDR = "second", "Second", "10.131.0.0/16"
		_, err = CreateLegacyNetwork(context.Background(), db, input, now)
		require.ErrorIs(t, err, ErrInvalid, kek)
		require.Contains(t, err.Error(), "ca_kek")
	}
	// An update that keeps the key does not need one; the list marks the
	// network as not deliverable.
	useLegacyKEK(t, "")
	input := legacyInput()
	input.Secret = ""
	_, err = UpdateLegacyNetwork(context.Background(), db, row.ID, input, now)
	require.NoError(t, err)
	views, err := LegacyNetworks(context.Background(), db, now)
	require.NoError(t, err)
	require.Contains(t, views[0].Warnings, WarningLegacySecretUnavailable)
}

func TestLegacyBridges(t *testing.T) {
	db, cn, eu := legacyEnv(t)
	ctx := context.Background()
	row := newLegacy(t, db)
	_, err := AddNode(ctx, db, cn.ID, proxy(1), false, now)
	require.NoError(t, err)
	_, err = AddNode(ctx, db, eu.ID, proxy(2), false, now)
	require.NoError(t, err)

	add := func(node, address string) error {
		_, err := AddLegacyBridge(ctx, db, row.ID, LegacyBridgeInput{Node: node, Address: address}, now)
		return err
	}
	require.ErrorIs(t, add("proxy-3", "10.126.0.7"), ErrInvalid, "a node that is not in the mesh")
	require.ErrorIs(t, add("bad", "10.126.0.7"), ErrInvalid)
	for _, address := range []string{"", "x", "10.127.0.5", "10.126.0.0", "10.126.255.255", "fd00::1"} {
		require.ErrorIs(t, add("proxy-1", address), ErrInvalid, address)
	}
	_, err = AddLegacyBridge(ctx, db, 99, LegacyBridgeInput{Node: "proxy-1", Address: "10.126.0.5"}, now)
	require.ErrorIs(t, err, ErrNotFound)

	require.NoError(t, add("proxy-1", "10.126.0.5"))
	require.ErrorIs(t, add("proxy-1", "10.126.0.6"), ErrConflict, "the node is a bridge already")
	require.ErrorIs(t, add("proxy-2", "10.126.0.5"), ErrConflict, "the address is taken")
	require.NoError(t, add("proxy-2", "10.126.0.6"))

	views, err := LegacyNetworks(ctx, db, now)
	require.NoError(t, err)
	require.Len(t, views, 1)
	require.Len(t, views[0].Bridges, 2)
	require.Equal(t, "cn", views[0].Bridges[0].RegionCode)
	require.Equal(t, "eu", views[0].Bridges[1].RegionCode)
	require.Equal(t, []string{"192.168.50.0/24"}, views[0].Subnets)
	require.Equal(t, []string{"old.example.com:11010"}, views[0].Peers)

	require.ErrorIs(t, RemoveLegacyBridge(ctx, db, row.ID, 99), ErrNotFound)
	require.ErrorIs(t, RemoveLegacyBridge(ctx, db, 99, views[0].Bridges[0].ID), ErrNotFound)
	require.NoError(t, RemoveLegacyBridge(ctx, db, row.ID, views[0].Bridges[0].ID))
}

func legacyKeys(item map[string]any) []string {
	keys := make([]string, 0, len(item))
	for key := range item {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func TestLegacyNodeConfig(t *testing.T) {
	db, cn, eu := legacyEnv(t)
	ctx := context.Background()
	row := newLegacy(t, db)
	for node, home := range map[uint32]uint{1: cn.ID, 2: cn.ID, 3: eu.ID} {
		_, err := AddNode(ctx, db, home, proxy(node), false, now)
		require.NoError(t, err)
	}
	for node, address := range map[string]string{"proxy-1": "10.126.0.5", "proxy-2": "10.126.0.6"} {
		_, err := AddLegacyBridge(ctx, db, row.ID, LegacyBridgeInput{Node: node, Address: address}, now)
		require.NoError(t, err)
	}

	member, err := NodeMember(db, proxy(1))
	require.NoError(t, err)
	networks := member["networks"].([]map[string]any)
	require.Len(t, networks, 2)
	home := networks[0]
	require.Equal(t, "cn", home["id"])
	require.Equal(t, KindManaged, home["kind"])
	// The home network advertises the legacy range and the business subnets.
	require.Equal(t, []string{"10.126.0.0/16", "192.168.50.0/24"}, home["subnets"].(map[string]any)["advertise"])

	legacy := networks[1]
	require.Equal(t, []string{"address", "cipher", "id", "kind", "listen", "name", "peers", "role", "secret", "secure_mode", "subnets"}, legacyKeys(legacy))
	require.Equal(t, "old", legacy["id"])
	require.Equal(t, "Old Net ", legacy["name"])
	require.Equal(t, KindLegacy, legacy["kind"])
	require.Equal(t, legacySecret, legacy["secret"])
	require.Equal(t, false, legacy["secure_mode"])
	require.Equal(t, "aes-gcm", legacy["cipher"])
	require.Equal(t, "10.126.0.5/16", legacy["address"])
	require.Equal(t, "full", legacy["role"])
	require.Equal(t, home["listen"], legacy["listen"])
	require.Equal(t, []map[string]any{
		{"server": "old.example.com", "port": 11010, "transport": "tcp"},
		{"server": "b.example.com", "port": Port, "transport": "tcp"},
	}, legacy["peers"])
	require.Equal(t, map[string]any{"accept": []string{}, "advertise": []string{"10.127.0.0/16", "10.150.0.0/16", "10.152.0.0/16"}}, legacy["subnets"])

	// A member that is no bridge has no legacy item and an untouched list.
	member, err = NodeMember(db, proxy(3))
	require.NoError(t, err)
	networks = member["networks"].([]map[string]any)
	require.Len(t, networks, 1)
	require.Equal(t, "eu", networks[0]["id"])
	require.Equal(t, []string{}, networks[0]["subnets"].(map[string]any)["advertise"])

	// A network whose key cannot be opened is skipped.
	useLegacyKEK(t, "")
	member, err = NodeMember(db, proxy(1))
	require.NoError(t, err)
	networks = member["networks"].([]map[string]any)
	require.Len(t, networks, 1)
	require.Equal(t, []string{}, networks[0]["subnets"].(map[string]any)["advertise"])
}

func TestLegacyOverlapBothWays(t *testing.T) {
	db, cn, _ := legacyEnv(t)
	ctx := context.Background()
	newLegacy(t, db)

	// A region, the host group supernet, a full node's subnets and an
	// external bridge's routes keep out of the legacy range and subnets.
	_, err := CreateRegion(ctx, db, RegionInput{Code: "xx", Name: "x", CIDR: "10.126.0.0/16"}, now)
	require.ErrorIs(t, err, ErrConflict)
	_, err = CreateRegion(ctx, db, RegionInput{Code: "lan", Name: "x", CIDR: "192.168.0.0/16"}, now)
	require.ErrorIs(t, err, ErrConflict, "the registered business subnets")
	_, err = CreateRegion(ctx, db, RegionInput{Code: "old", Name: "x", CIDR: "10.140.0.0/16"}, now)
	require.ErrorIs(t, err, ErrConflict, "the legacy code")
	input := legacyInput()
	input.Code, input.Name, input.CIDR, input.Subnets = "foo", "x", "10.140.0.0/16", nil
	input.Name = "mesh-ap"
	input.Code = "bar"
	_, err = CreateLegacyNetwork(ctx, db, input, now)
	require.NoError(t, err)
	_, err = CreateRegion(ctx, db, RegionInput{Code: "ap", Name: "x", CIDR: "10.141.0.0/16"}, now)
	require.ErrorIs(t, err, ErrConflict, "a legacy network is named like the region network")
	_, err = SaveSettings(ctx, db, SettingsInput{NameSuffix: DefaultNameSuffix, HostGroupSupernet: "10.126.0.0/16", HostGroupPrefix: 24, ReservedRanges: []string{}}, now)
	require.ErrorIs(t, err, ErrConflict)

	_, err = AddNode(ctx, db, cn.ID, proxy(1), false, now)
	require.NoError(t, err)
	_, err = CreateBridge(ctx, db, BridgeInput{Node: "proxy-1", Interface: "ext0", Routes: []string{"10.126.1.0/24"}}, now)
	require.ErrorIs(t, err, ErrConflict)

	// And the other way round.
	for name, change := range map[string]func(*LegacyInput){
		"region range": func(in *LegacyInput) { in.Code, in.Name, in.CIDR, in.Subnets = "n1", "n1", "10.150.0.0/16", nil },
		"region subnet": func(in *LegacyInput) {
			in.Code, in.Name, in.CIDR, in.Subnets = "n2", "n2", "10.133.0.0/16", []string{"10.152.1.0/24"}
		},
		"host group": func(in *LegacyInput) { in.Code, in.Name, in.CIDR, in.Subnets = "n3", "n3", "10.127.0.0/16", nil },
		"host group sub": func(in *LegacyInput) {
			in.Code, in.Name, in.CIDR, in.Subnets = "n4", "n4", "10.134.0.0/16", []string{"10.127.4.0/24"}
		},
	} {
		input := legacyInput()
		change(&input)
		_, err := CreateLegacyNetwork(ctx, db, input, now)
		require.ErrorIs(t, err, ErrConflict, name)
	}
}

func TestLegacyBridgeNodeStays(t *testing.T) {
	db, cn, eu := legacyEnv(t)
	ctx := context.Background()
	row := newLegacy(t, db)
	member, err := AddNode(ctx, db, cn.ID, proxy(1), false, now)
	require.NoError(t, err)
	bridge, err := AddLegacyBridge(ctx, db, row.ID, LegacyBridgeInput{Node: "proxy-1", Address: "10.126.0.5"}, now)
	require.NoError(t, err)

	_, err = UpdateMember(ctx, db, member.ID, eu.ID, false, nil, now)
	require.ErrorIs(t, err, ErrConflict)
	require.ErrorIs(t, RemoveNode(ctx, db, member.ID), ErrConflict)

	require.NoError(t, RemoveLegacyBridge(ctx, db, row.ID, bridge.ID))
	_, err = UpdateMember(ctx, db, member.ID, eu.ID, false, nil, now)
	require.NoError(t, err)
	home, err := homeOf(db, "proxy-1")
	require.NoError(t, err)
	require.NoError(t, RemoveNode(ctx, db, home.ID))
}

func TestLegacyBridgeInsufficient(t *testing.T) {
	useLegacyKEK(t, base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)))
	db := openDB(t)
	ctx := context.Background()
	cn := region(t, db, "cn", "10.150.0.0/16")
	row := newLegacy(t, db)
	for _, node := range []uint32{1, 2} {
		_, err := AddNode(ctx, db, cn.ID, proxy(node), false, now)
		require.NoError(t, err)
	}
	report := func(node string, received time.Time, payload string) {
		require.NoError(t, db.Save(&model.MeshStatus{NodeRef: node, Payload: payload, ObservedAt: received, ReceivedAt: received}).Error)
	}
	running := `{"networks":[{"id":"cn","running":true},{"id":"old","running":true}]}`
	check := func(total, online int, warned bool) {
		t.Helper()
		views, err := LegacyNetworks(ctx, db, now)
		require.NoError(t, err)
		require.Equal(t, []LegacyRegionBridges{{RegionID: cn.ID, RegionCode: "cn", Total: total, Online: online}}, views[0].BridgesByRegion)
		require.Equal(t, warned, contains(views[0].Warnings, WarningLegacyBridgeInsufficient), "%v", views[0].Warnings)
	}

	check(0, 0, true)
	_, err := AddLegacyBridge(ctx, db, row.ID, LegacyBridgeInput{Node: "proxy-1", Address: "10.126.0.5"}, now)
	require.NoError(t, err)
	check(1, 0, true)
	report("proxy-1", now.Add(-time.Minute), running)
	check(1, 1, true)
	_, err = AddLegacyBridge(ctx, db, row.ID, LegacyBridgeInput{Node: "proxy-2", Address: "10.126.0.6"}, now)
	require.NoError(t, err)
	check(2, 1, true)

	// A report without the legacy network running does not count, nor does
	// a stale one; the window includes exactly three minutes.
	report("proxy-2", now, `{"networks":[{"id":"cn","running":true}]}`)
	check(2, 1, true)
	report("proxy-2", now, `{"networks":[{"id":"old","running":false}]}`)
	check(2, 1, true)
	report("proxy-2", now.Add(-statusFresh-time.Second), running)
	check(2, 1, true)
	report("proxy-2", now.Add(-statusFresh), running)
	check(2, 2, false)
	report("proxy-2", now, running)
	check(2, 2, false)
}

// TestLegacyRunningReportSample checks the legacy online rule against full
// "mesh.status" payloads shaped like the example in
// docs/design/mesh-regions/agent-contract.md. The kernel reports the legacy
// network under tag "mesh-<code>"; the Agent swaps that back to id "<code>"
// before reporting (networkcore_anixops docs/architecture/mesh-status.md:115),
// so the panel reads "id" only and a raw kernel tag does not count.
func TestLegacyRunningReportSample(t *testing.T) {
	const code = "old-net"
	entry := func(key, value string, running bool) string {
		return fmt.Sprintf(`{
      %q: %q,
      "running": %t,
      "error": "",
      "static_key": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
      "address": "10.150.0.5/16",
      "forward_secrecy": true,
      "peers": [{ "address": "10.150.0.1", "subnets": [], "via": [], "hops": 1, "latency_ms": 12, "forward_secrecy": true }],
      "rejected_advertisements": 0,
      "overlaps": [],
      "alerts": []
    }`, key, value, running)
	}
	payload := func(entries ...string) string {
		list := ""
		for i, e := range entries {
			if i > 0 {
				list += ","
			}
			list += e
		}
		return `{
  "instance_id": "2f6d7c1e-0b8a-4c55-9e0e-6a1f3b9d2c10",
  "networks": [` + list + `],
  "takeover": { "found": false, "stopped": [], "error": "" }
}`
	}

	cases := []struct {
		name    string
		payload string
		want    bool
	}{
		{"legacy id running", payload(entry("id", "cn", true), entry("id", code, true)), true},
		{"legacy id not running", payload(entry("id", "cn", true), entry("id", code, false)), false},
		{"raw kernel tag without id", payload(entry("id", "cn", true), entry("tag", "mesh-"+code, true)), false},
		{"only region running, legacy absent", payload(entry("id", "cn", true)), false},
		{"malformed json", `{"instance_id": "x", "networks": [`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, legacyRunning(tc.payload, code))
		})
	}
}
