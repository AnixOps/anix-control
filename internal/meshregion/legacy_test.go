package meshregion

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/AnixOps/anix-control/v5/internal/meshsecret"
	"github.com/AnixOps/anix-control/v5/internal/meshsecret/meshsecrettest"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

const legacySecret = "old-net-secret-value"

// legacyEnv opens a database with a key-encryption key and two regions.
func legacyEnv(t *testing.T) (*gorm.DB, model.MeshRegion, model.MeshRegion) {
	t.Helper()
	useTestKEK(t, base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)))
	db := openDB(t)
	return db, region(t, db, "cn", "10.150.0.0/16"), region(t, db, "eu", "10.152.0.0/16")
}

// useTestKEK makes kek the key-encryption key until the test ends ("" for
// none). openDB already installs the default test key.
func useTestKEK(t *testing.T, kek string) {
	t.Helper()
	meshsecrettest.Use(t, kek)
}

func legacyInput() LegacyInput {
	return LegacyInput{Code: "old", Name: "Old Net ", Secret: legacySecret, Cipher: "aes-gcm", CIDR: "10.126.0.0/16", ListenPort: 11011,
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
		"no port":           func(in *LegacyInput) { in.ListenPort = 0 },
		"port below range":  func(in *LegacyInput) { in.ListenPort = 1023 },
		"port above range":  func(in *LegacyInput) { in.ListenPort = 65536 },
		"negative port":     func(in *LegacyInput) { in.ListenPort = -1 },
		"region port":       func(in *LegacyInput) { in.ListenPort = Port },
		"responder port":    func(in *LegacyInput) { in.ListenPort = DefaultResponderPort },
		"reserved code":     func(in *LegacyInput) { in.Code = "legacy-local" },
		"reserved code 2":   func(in *LegacyInput) { in.Code = "legacy-local-2" },
		"reserved prefix":   func(in *LegacyInput) { in.Code = "legacy-localx" },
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
		input.ListenPort = 11012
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
	useTestKEK(t, base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{8}, 32)))
	_, err = openLegacySecret("old", stored.SecretSealed)
	require.Error(t, err)

	// Without a usable key-encryption key nothing is created.
	for _, kek := range []string{"", "not a key"} {
		useTestKEK(t, kek)
		input := legacyInput()
		input.Code, input.Name, input.CIDR = "second", "Second", "10.131.0.0/16"
		_, err = CreateLegacyNetwork(context.Background(), db, input, now)
		require.ErrorIs(t, err, ErrInvalid, kek)
		require.Contains(t, err.Error(), "ca_kek")
	}
	// An update that keeps the key does not need one; the list marks the
	// network as not deliverable.
	useTestKEK(t, "")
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
	// The stored document never holds the key: the item has a reference to
	// the sealed key, which opens to the key (kernelnodeops does that when it
	// sends the document).
	require.Equal(t, legacySecretReference(row), legacy["secret"])
	opened, err := meshsecret.OpenReference(legacy["secret"].(string))
	require.NoError(t, err)
	require.Equal(t, legacySecret, opened)
	require.NotContains(t, legacy["secret"], legacySecret)
	require.Equal(t, regionSecretReference(cn), home["secret"])
	require.NotContains(t, home["secret"], legacySecret)
	require.Equal(t, false, legacy["secure_mode"])
	require.Equal(t, "aes-gcm", legacy["cipher"])
	require.Equal(t, "10.126.0.5/16", legacy["address"])
	require.Equal(t, "full", legacy["role"])
	// The legacy item listens on the network's own port, not the region
	// network's, so that both run on the bridge node.
	require.Equal(t, []map[string]any{{"transport": "tcp", "port": 11011}, {"transport": "udp", "port": 11011}}, legacy["listen"])
	require.NotEqual(t, home["listen"], legacy["listen"])
	// A registered peer keeps the port as entered; a peer that is another
	// bridge node of the network uses the network's listen port.
	require.Equal(t, []map[string]any{
		{"server": "old.example.com", "port": 11010, "transport": "tcp"},
		{"server": "b.example.com", "port": 11011, "transport": "tcp"},
	}, legacy["peers"])
	require.Equal(t, map[string]any{"accept": []string{}, "advertise": []string{"10.127.0.0/16", "10.150.0.0/16", "10.152.0.0/16"}}, legacy["subnets"])

	// A member that is no bridge has no legacy item and an untouched list.
	member, err = NodeMember(db, proxy(3))
	require.NoError(t, err)
	networks = member["networks"].([]map[string]any)
	require.Len(t, networks, 1)
	require.Equal(t, "eu", networks[0]["id"])
	require.Equal(t, []string{}, networks[0]["subnets"].(map[string]any)["advertise"])

	// A legacy network whose key cannot be opened holds the whole mesh
	// configuration of every bridge node: no member is built, so the region
	// network is not delivered without the legacy item either (the Agent
	// would retire the dropped item for good). A node that is no bridge is
	// not affected. The list says secret_unavailable on the network and
	// mesh_config_held on the bridges' members.
	require.NoError(t, db.Model(&model.MeshLegacyNetwork{}).Where("id = ?", row.ID).Update("secret_sealed", "damaged").Error)
	for _, node := range []uint32{1, 2} {
		member, err = NodeMember(db, proxy(node))
		require.ErrorIs(t, err, ErrConfigHeld)
		require.Nil(t, member)
		require.NotContains(t, err.Error(), "damaged")
	}
	member, err = NodeMember(db, proxy(3))
	require.NoError(t, err)
	require.Len(t, member["networks"].([]map[string]any), 1)
	regions, err := List(ctx, db)
	require.NoError(t, err)
	held := map[string]bool{}
	for _, region := range regions {
		for _, view := range region.Members {
			held[view.NodeRef] = contains(view.Warnings, WarningMeshConfigHeld)
		}
	}
	require.Equal(t, map[string]bool{"proxy-1": true, "proxy-2": true, "proxy-3": false}, held)
	views, err := LegacyNetworks(ctx, db, now)
	require.NoError(t, err)
	require.Contains(t, views[0].Warnings, WarningLegacySecretUnavailable)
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
	input.ListenPort = 11012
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
		input.ListenPort = 11012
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

func TestLegacyBridgeAlerts(t *testing.T) {
	useTestKEK(t, base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)))
	db := openDB(t)
	ctx := context.Background()
	cn := region(t, db, "cn", "10.150.0.0/16")
	region(t, db, "eu", "10.152.0.0/16") // enabled, never given a bridge
	row := newLegacy(t, db)
	for _, node := range []uint32{1, 2} {
		_, err := AddNode(ctx, db, cn.ID, proxy(node), false, now)
		require.NoError(t, err)
	}
	report := func(node string, received time.Time, payload string) {
		require.NoError(t, db.Save(&model.MeshStatus{NodeRef: node, Payload: payload, ObservedAt: received, ReceivedAt: received}).Error)
	}
	running := `{"networks":[{"id":"cn","running":true},{"id":"old","running":true}]}`
	check := func(total, online int, want ...LegacyBridgeAlert) {
		t.Helper()
		views, err := LegacyNetworks(ctx, db, now)
		require.NoError(t, err)
		for _, entry := range views[0].BridgesByRegion {
			if entry.RegionID == cn.ID {
				require.Equal(t, LegacyRegionBridges{RegionID: cn.ID, RegionCode: "cn", Total: total, Online: online}, entry)
			}
		}
		if want == nil {
			want = []LegacyBridgeAlert{}
		}
		require.Equal(t, want, views[0].BridgeAlerts)
		// The bridge counts are alerts, not warnings.
		require.Empty(t, views[0].Warnings)
	}
	inCN := func(code string, online, total int) LegacyBridgeAlert {
		id := cn.ID
		return LegacyBridgeAlert{Code: code, RegionID: &id, RegionCode: "cn", Online: online, Total: total}
	}

	// No bridge at all: one alert without a region; the region "eu" without
	// bridges is not alerted when there are some, and not here either.
	check(0, 0, LegacyBridgeAlert{Code: AlertLegacyBridgeMissing})
	_, err := AddLegacyBridge(ctx, db, row.ID, LegacyBridgeInput{Node: "proxy-1", Address: "10.126.0.5"}, now)
	require.NoError(t, err)
	// One designated and none online.
	check(1, 0, inCN(AlertLegacyBridgeMissing, 0, 1))
	// One designated and online: below two, so insufficient.
	report("proxy-1", now.Add(-time.Minute), running)
	check(1, 1, inCN(AlertLegacyBridgeInsufficient, 1, 1))
	// Two designated, one online.
	_, err = AddLegacyBridge(ctx, db, row.ID, LegacyBridgeInput{Node: "proxy-2", Address: "10.126.0.6"}, now)
	require.NoError(t, err)
	check(2, 1, inCN(AlertLegacyBridgeInsufficient, 1, 2))

	// A report without the legacy network running does not count, nor does
	// a stale one; the window includes exactly three minutes.
	report("proxy-2", now, `{"networks":[{"id":"cn","running":true}]}`)
	check(2, 1, inCN(AlertLegacyBridgeInsufficient, 1, 2))
	report("proxy-2", now, `{"networks":[{"id":"old","running":false}]}`)
	check(2, 1, inCN(AlertLegacyBridgeInsufficient, 1, 2))
	report("proxy-2", now.Add(-statusFresh-time.Second), running)
	check(2, 1, inCN(AlertLegacyBridgeInsufficient, 1, 2))
	// Two online: no alert.
	report("proxy-2", now.Add(-statusFresh), running)
	check(2, 2)
	report("proxy-2", now, running)
	check(2, 2)
	// Two designated and none online.
	report("proxy-1", now.Add(-time.Hour), running)
	report("proxy-2", now.Add(-time.Hour), running)
	check(2, 0, inCN(AlertLegacyBridgeMissing, 0, 2))
	// The list and a single network answer the same.
	view, err := LegacyNetwork(ctx, db, row.ID, now)
	require.NoError(t, err)
	require.Equal(t, []LegacyBridgeAlert{inCN(AlertLegacyBridgeMissing, 0, 2)}, view.BridgeAlerts)
	_, err = LegacyNetwork(ctx, db, 99, now)
	require.ErrorIs(t, err, ErrNotFound)
}

// TestLegacyBridgeAddressConflict: a peer on a bridge's address in a node's
// report makes the warning; saving is never refused.
func TestLegacyBridgeAddressConflict(t *testing.T) {
	db, cn, _ := legacyEnv(t)
	ctx := context.Background()
	row := newLegacy(t, db)
	for _, node := range []uint32{1, 2} {
		_, err := AddNode(ctx, db, cn.ID, proxy(node), false, now)
		require.NoError(t, err)
	}
	for node, address := range map[string]string{"proxy-1": "10.126.0.5", "proxy-2": "10.126.0.6"} {
		_, err := AddLegacyBridge(ctx, db, row.ID, LegacyBridgeInput{Node: node, Address: address}, now)
		require.NoError(t, err)
	}
	report := func(node string, received time.Time, own string, peers ...string) {
		list := ""
		for i, peer := range peers {
			if i > 0 {
				list += ","
			}
			list += fmt.Sprintf(`{"address":%q}`, peer)
		}
		payload := fmt.Sprintf(`{"networks":[{"id":"old","running":true,"address":%q,"peers":[%s]}]}`, own, list)
		require.NoError(t, db.Save(&model.MeshStatus{NodeRef: node, Payload: payload, ObservedAt: received, ReceivedAt: received}).Error)
	}
	warned := func() bool {
		t.Helper()
		views, err := LegacyNetworks(ctx, db, now)
		require.NoError(t, err)
		return contains(views[0].Warnings, WarningLegacyBridgeAddressConflict)
	}

	require.False(t, warned(), "no report")
	// Both bridges online, each sees the other and an original node.
	report("proxy-1", now, "10.126.0.5/16", "10.126.0.6", "10.126.0.77")
	report("proxy-2", now, "10.126.0.6/16", "10.126.0.5", "10.126.0.77")
	require.False(t, warned())
	// An original node on the address of the node that reports.
	report("proxy-1", now, "10.126.0.5/16", "10.126.0.6", "10.126.0.5")
	require.True(t, warned(), "a peer on the reporting bridge's own address")
	// The address twice among the peers.
	report("proxy-1", now, "10.126.0.5/16", "10.126.0.6", "10.126.0.6")
	require.True(t, warned(), "one bridge address twice")
	report("proxy-1", now, "10.126.0.5/16", "10.126.0.6")
	require.False(t, warned())
	// A peer on the address of a bridge that is not online.
	report("proxy-2", now.Add(-time.Hour), "10.126.0.6/16")
	report("proxy-1", now, "10.126.0.5/16", "10.126.0.6")
	require.True(t, warned(), "a peer on the address of a bridge that is not online")
	// A stale report says nothing.
	report("proxy-1", now.Add(-time.Hour), "10.126.0.5/16", "10.126.0.6")
	require.False(t, warned())

	// Saving is not refused: an update still works.
	input := legacyInput()
	input.Secret = ""
	_, err := UpdateLegacyNetwork(ctx, db, row.ID, input, now)
	require.NoError(t, err)
}

func TestLegacyListenPort(t *testing.T) {
	db, cn, _ := legacyEnv(t)
	ctx := context.Background()
	first := newLegacy(t, db)
	require.Equal(t, 11011, first.ListenPort)

	second := legacyInput()
	second.Code, second.Name, second.CIDR, second.Subnets = "two", "Two", "10.131.0.0/16", nil
	second.ListenPort = 11011
	_, err := CreateLegacyNetwork(ctx, db, second, now)
	require.ErrorIs(t, err, ErrConflict, "unique among the legacy networks")
	second.ListenPort = 1024
	row2, err := CreateLegacyNetwork(ctx, db, second, now)
	require.NoError(t, err)
	require.Equal(t, 1024, row2.ListenPort)
	second.ListenPort = 65535
	updated, err := UpdateLegacyNetwork(ctx, db, row2.ID, second, now)
	require.NoError(t, err)
	require.Equal(t, 65535, updated.ListenPort)
	second.ListenPort = 11011
	_, err = UpdateLegacyNetwork(ctx, db, row2.ID, second, now)
	require.ErrorIs(t, err, ErrConflict)
	// A network keeps its own port on an update.
	again := legacyInput()
	again.Secret = ""
	_, err = UpdateLegacyNetwork(ctx, db, first.ID, again, now)
	require.NoError(t, err)

	// The responder port is a setting: a legacy port may not be the saved
	// one, and the setting may not become a legacy port.
	settings := SettingsInput{NameSuffix: DefaultNameSuffix, HostGroupSupernet: DefaultHostGroupSupernet, HostGroupPrefix: DefaultHostGroupPrefix, ReservedRanges: []string{}}
	settings.ResponderPort = 11011
	_, err = SaveSettings(ctx, db, settings, now)
	require.ErrorIs(t, err, ErrConflict, "a responder port that a legacy network listens on")
	settings.ResponderPort = 12000
	_, err = SaveSettings(ctx, db, settings, now)
	require.NoError(t, err)
	again.ListenPort = 12000
	_, err = UpdateLegacyNetwork(ctx, db, first.ID, again, now)
	require.ErrorIs(t, err, ErrInvalid, "the saved responder port")

	// One node that bridges two legacy networks gets two items with two
	// ports, none of them the region network's.
	for _, node := range []uint32{1, 2} {
		_, err = AddNode(ctx, db, cn.ID, proxy(node), false, now)
		require.NoError(t, err)
	}
	for _, bridge := range []struct {
		id         uint
		one, other string
	}{{first.ID, "10.126.0.5", "10.126.0.6"}, {row2.ID, "10.131.0.5", "10.131.0.6"}} {
		_, err = AddLegacyBridge(ctx, db, bridge.id, LegacyBridgeInput{Node: "proxy-1", Address: bridge.one}, now)
		require.NoError(t, err)
		_, err = AddLegacyBridge(ctx, db, bridge.id, LegacyBridgeInput{Node: "proxy-2", Address: bridge.other}, now)
		require.NoError(t, err)
	}
	member, err := NodeMember(db, proxy(1))
	require.NoError(t, err)
	networks := member["networks"].([]map[string]any)
	require.Len(t, networks, 3)
	listens := map[string]any{}
	peerPorts := map[string]any{}
	for _, network := range networks {
		id := network["id"].(string)
		listens[id] = network["listen"]
		peers := network["peers"].([]map[string]any)
		if len(peers) > 0 {
			peerPorts[id] = peers[len(peers)-1]["port"]
		}
	}
	listen := func(port int) []map[string]any {
		return []map[string]any{{"transport": "tcp", "port": port}, {"transport": "udp", "port": port}}
	}
	require.Equal(t, listen(Port), listens["cn"])
	require.Equal(t, listen(11011), listens["old"])
	require.Equal(t, listen(65535), listens["two"])
	require.Equal(t, 11011, peerPorts["old"], "the other bridge node of the network")
	require.Equal(t, 65535, peerPorts["two"], "the other bridge node of the network")
}

func TestLegacyReservedCodes(t *testing.T) {
	db, _, _ := legacyEnv(t)
	ctx := context.Background()
	row := newLegacy(t, db)
	for _, code := range []string{"legacy-local", "legacy-local-2", "legacy-local-x", "legacy-localnet"} {
		_, err := CreateRegion(ctx, db, RegionInput{Code: code, Name: "x", CIDR: "10.160.0.0/16"}, now)
		require.ErrorIs(t, err, ErrInvalid, "region "+code)
		input := legacyInput()
		input.Code, input.Name, input.CIDR, input.ListenPort = code, "Other", "10.131.0.0/16", 11012
		_, err = CreateLegacyNetwork(ctx, db, input, now)
		require.ErrorIs(t, err, ErrInvalid, "legacy "+code)
		// Updates are checked too: the legacy code never changes, so a
		// reserved code is refused before that.
		input = legacyInput()
		input.Secret, input.Code = "", code
		_, err = UpdateLegacyNetwork(ctx, db, row.ID, input, now)
		require.ErrorIs(t, err, ErrInvalid, "legacy update "+code)
	}
	cn, err := CreateRegion(ctx, db, RegionInput{Code: "ok", Name: "x", CIDR: "10.160.0.0/16"}, now)
	require.NoError(t, err)
	_, err = UpdateRegion(ctx, db, cn.ID, RegionInput{Code: "legacy-local-2", Name: "x", CIDR: "10.160.0.0/16"}, now)
	require.ErrorIs(t, err, ErrInvalid, "region update")
	// Other codes that merely contain it are fine.
	_, err = CreateRegion(ctx, db, RegionInput{Code: "my-legacy-local", Name: "x", CIDR: "10.161.0.0/16"}, now)
	require.NoError(t, err)
}

// TestLegacySubnetOverlapBothOrders: the business subnets are compared with
// everything the range is, whichever is saved first.
func TestLegacySubnetOverlapBothOrders(t *testing.T) {
	db, cn, _ := legacyEnv(t)
	ctx := context.Background()
	for _, node := range []uint32{1, 2} {
		_, err := AddNode(ctx, db, cn.ID, proxy(node), false, now)
		require.NoError(t, err)
	}
	create := func(code, cidr string, port int, subnets ...string) error {
		input := legacyInput()
		input.Code, input.Name, input.CIDR, input.ListenPort, input.Subnets = code, "N "+code, cidr, port, subnets
		_, err := CreateLegacyNetwork(ctx, db, input, now)
		return err
	}

	// A full node's subnets, F first and then business subnets that contain
	// F; and business subnets first and then an F inside them.
	issued, err := CreateEnrollment(ctx, db, EnrollmentInput{Hostname: "router", RegionID: cn.ID, Role: RoleFull}, nil, now)
	require.NoError(t, err)
	enrolled, err := Enroll(ctx, db, EnrollRequest{Features: meshFeatures, Token: issued.Token, DeviceKey: strings.Repeat("a", 32)}, now)
	require.NoError(t, err)
	_, err = SetDeviceSubnets(ctx, db, enrolled.DeviceID, []string{"192.168.77.0/24"}, now)
	require.NoError(t, err)
	require.ErrorIs(t, create("a1", "10.130.0.0/16", 11012, "192.168.0.0/16"), ErrConflict, "F first, subnets around it")
	require.NoError(t, create("a2", "10.130.0.0/16", 11023, "172.20.0.0/16"))
	_, err = SetDeviceSubnets(ctx, db, enrolled.DeviceID, []string{"192.168.77.0/24", "172.20.5.0/24"}, now)
	require.ErrorIs(t, err, ErrConflict, "subnets first, F inside them")

	// An external bridge's routes both ways.
	_, err = CreateBridge(ctx, db, BridgeInput{Node: "proxy-1", Interface: "ext0", Routes: []string{"192.168.88.0/24"}}, now)
	require.NoError(t, err)
	require.ErrorIs(t, create("a3", "10.132.0.0/16", 11014, "192.168.88.0/25"), ErrConflict, "route first")
	_, err = CreateBridge(ctx, db, BridgeInput{Node: "proxy-2", Interface: "ext1", Routes: []string{"172.20.9.0/24"}}, now)
	require.ErrorIs(t, err, ErrConflict, "subnets first, route inside them")

	// Two legacy networks: subnets against subnets, and range against
	// subnets, in both orders.
	require.ErrorIs(t, create("a4", "10.133.0.0/16", 11015, "172.20.1.0/24"), ErrConflict, "subnets overlap subnets")
	require.ErrorIs(t, create("a5", "172.20.0.0/16", 11015), ErrConflict, "range over another's subnets")
	require.ErrorIs(t, create("a6", "10.133.0.0/16", 11015, "10.130.1.0/24"), ErrConflict, "subnets inside another's range")
	require.NoError(t, create("a7", "10.133.0.0/16", 11015, "172.30.0.0/16"))
	require.ErrorIs(t, create("a8", "172.30.0.0/16", 11016), ErrConflict, "range over another's subnets, second")
	require.ErrorIs(t, create("a9", "10.134.0.0/16", 11016, "10.133.0.0/24"), ErrConflict, "subnets inside another's range, second")

	// An update is compared the same way.
	views, err := LegacyNetworks(ctx, db, now)
	require.NoError(t, err)
	var a2 LegacyNetworkView
	for _, view := range views {
		if view.Code == "a2" {
			a2 = view
		}
	}
	input := legacyInput()
	input.Code, input.Name, input.CIDR, input.ListenPort, input.Subnets, input.Secret = "a2", "N a2", "10.130.0.0/16", 11023, []string{"172.30.0.0/24"}, ""
	_, err = UpdateLegacyNetwork(ctx, db, a2.ID, input, now)
	require.ErrorIs(t, err, ErrConflict)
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

func TestLegacyBridgePlatform(t *testing.T) {
	db, cn, _ := legacyEnv(t)
	ctx := context.Background()
	row := newLegacy(t, db)
	cases := []struct {
		name    string
		status  *string
		refused bool
	}{
		{"linux", ptr(`{"platform":"linux","networks":[]}`), false},
		{"windows", ptr(`{"platform":"windows","networks":[]}`), true},
		{"darwin", ptr(`{"platform":"darwin","networks":[]}`), true},
		{"no platform", ptr(`{"networks":[]}`), false},
		{"no status", nil, false},
	}
	// openDB seeds four nodes; each case needs its own.
	for id := uint(5); id <= uint(len(cases)); id++ {
		require.NoError(t, db.Create(&model.Node{ID: id, Name: "n", Host: fmt.Sprintf("n%d.example.com", id)}).Error)
	}
	for i, tc := range cases {
		node := proxy(uint32(i + 1))
		_, err := AddNode(ctx, db, cn.ID, node, false, now)
		require.NoError(t, err, tc.name)
		if tc.status != nil {
			require.NoError(t, db.Save(&model.MeshStatus{NodeRef: node.String(), Payload: *tc.status, ObservedAt: now, ReceivedAt: now}).Error)
		}
		_, err = AddLegacyBridge(ctx, db, row.ID, LegacyBridgeInput{Node: node.String(), Address: fmt.Sprintf("10.126.0.%d", i+5)}, now)
		if tc.refused {
			require.ErrorIs(t, err, ErrInvalid, tc.name)
			require.Contains(t, err.Error(), "legacy bridge nodes must run Linux", tc.name)
		} else {
			require.NoError(t, err, tc.name)
		}
	}
}

func TestLegacyBridgePlatformWarning(t *testing.T) {
	db, cn, _ := legacyEnv(t)
	ctx := context.Background()
	row := newLegacy(t, db)
	_, err := AddNode(ctx, db, cn.ID, proxy(1), false, now)
	require.NoError(t, err)
	_, err = AddLegacyBridge(ctx, db, row.ID, LegacyBridgeInput{Node: "proxy-1", Address: "10.126.0.5"}, now)
	require.NoError(t, err)
	views, err := LegacyNetworks(ctx, db, now)
	require.NoError(t, err)
	require.NotContains(t, views[0].Warnings, WarningLegacyBridgePlatformUnsupported)
	require.NoError(t, db.Save(&model.MeshStatus{NodeRef: "proxy-1", Payload: `{"platform":"windows","networks":[]}`, ObservedAt: now, ReceivedAt: now}).Error)
	views, err = LegacyNetworks(ctx, db, now)
	require.NoError(t, err)
	require.Contains(t, views[0].Warnings, WarningLegacyBridgePlatformUnsupported)
}

func ptr(s string) *string { return &s }
