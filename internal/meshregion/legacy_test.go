package meshregion

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/AnixOps/anix-control/sdk/agentcontrol"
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
		input.ListenPort = 11022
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
	input.SecureMode = true
	input.Cipher = "chacha20"
	input.Peers = nil
	updated, err := UpdateLegacyNetwork(ctx, db, row.ID, input, now.Add(time.Hour))
	require.NoError(t, err)
	require.Equal(t, row.SecretSealed, updated.SecretSealed, "an empty secret keeps the network key")
	require.Equal(t, "Old Net ", updated.Name)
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
	// The name never changes either, not even by a space or the case, and a
	// refused change leaves the row as it was.
	for _, name := range []string{"Renamed", "Old Net", "old net ", "Old Net  ", "mesh-cn"} {
		input = legacyInput()
		input.Secret = ""
		input.Name = name
		_, err = UpdateLegacyNetwork(ctx, db, row.ID, input, now)
		require.ErrorIs(t, err, ErrInvalid, "the name never changes: "+name)
		require.Contains(t, err.Error(), "never changes", name)
	}
	var unchanged model.MeshLegacyNetwork
	require.NoError(t, db.First(&unchanged, row.ID).Error)
	require.Equal(t, "Old Net ", unchanged.Name)
	input = legacyInput()
	input.CIDR = "10.130.0.0/16"
	_, err = UpdateLegacyNetwork(ctx, db, row.ID, input, now)
	require.ErrorIs(t, err, ErrConflict, "a range that leaves a bridge address outside")
	_, err = UpdateLegacyNetwork(ctx, db, 99, legacyInput(), now)
	require.ErrorIs(t, err, ErrNotFound)

	// A network with a bridge row is deleted only once it is decommissioned; a
	// bridge that never got the item can be removed first (decommissioning has
	// its own tests: legacydecommission_test.go).
	require.ErrorIs(t, DeleteLegacyNetwork(ctx, db, row.ID), ErrDeleteNotDecommissioned)
	require.NoError(t, RemoveLegacyBridge(ctx, db, row.ID, bridge.ID))
	require.NoError(t, DeleteLegacyNetwork(ctx, db, row.ID))
	require.ErrorIs(t, DeleteLegacyNetwork(ctx, db, row.ID), ErrNotFound)
	var count int64
	require.NoError(t, db.Model(&model.MeshLegacyBridge{}).Where("id = ?", bridge.ID).Count(&count).Error)
	require.Zero(t, count)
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
	// Cross-network routes are delivered only through the forwarding plan.
	require.Equal(t, []string{}, home["subnets"].(map[string]any)["advertise"])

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
	require.Equal(t, map[string]any{"accept": []string{}, "advertise": []string{}}, legacy["subnets"])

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
	input.ListenPort = 11022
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
		input.ListenPort = 11022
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
		// The bridge is online while its home region network runs as well.
		payload := fmt.Sprintf(`{"networks":[{"id":"cn","running":true},{"id":"old","running":true,"address":%q,"peers":[%s]}]}`, own, list)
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
		input.Code, input.Name, input.CIDR, input.ListenPort = code, "Other", "10.131.0.0/16", 11022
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
	require.ErrorIs(t, create("a1", "10.130.0.0/16", 11022, "192.168.0.0/16"), ErrConflict, "F first, subnets around it")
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

// platformNode adds a proxy node of the id with the system it recorded when
// it joined (nil: none), puts it in the region and, when report is not empty,
// stores that report as its latest status.
func platformNode(t *testing.T, db *gorm.DB, region model.MeshRegion, id uint32, serverOS *string, report string) string {
	t.Helper()
	require.NoError(t, db.Create(&model.Node{ID: uint(id), Name: fmt.Sprintf("n%d", id), Host: fmt.Sprintf("n%d.example.com", id), ServerOS: serverOS}).Error)
	node := proxy(id)
	_, err := AddNode(context.Background(), db, region.ID, node, false, now)
	require.NoError(t, err)
	if report != "" {
		require.NoError(t, db.Save(&model.MeshStatus{NodeRef: node.String(), Payload: report, ObservedAt: now, ReceivedAt: now}).Error)
	}
	return node.String()
}

// The platform of a bridge node: the reported "platform", else the system
// recorded when the node joined, else unknown. Linux is allowed, another
// known system is legacy_bridge_linux_only, an unknown platform is refused
// with its own message. Every combination of the sources.
func TestLegacyBridgePlatform(t *testing.T) {
	db, cn, _ := legacyEnv(t)
	ctx := context.Background()
	row := newLegacy(t, db)
	const (
		allowed = ""
		other   = "legacy_bridge_linux_only"
		unknown = "legacy_bridge_platform_unknown"
	)
	cases := []struct {
		name     string
		report   string
		serverOS *string
		want     string
	}{
		{"reported linux, nothing recorded", `{"platform":"linux","networks":[]}`, nil, allowed},
		{"reported linux over a recorded windows", `{"platform":"linux","networks":[]}`, ptr("windows/amd64"), allowed},
		{"reported windows over a recorded linux", `{"platform":"windows","networks":[]}`, ptr("linux/amd64"), other},
		{"reported darwin, nothing recorded", `{"platform":"darwin","networks":[]}`, nil, other},
		{"reported with capitals and spaces", `{"platform":" Linux ","networks":[]}`, nil, allowed},
		{"no platform, recorded linux", `{"networks":[]}`, ptr("linux/arm64"), allowed},
		{"no platform, recorded linux without an architecture", `{"networks":[]}`, ptr("Linux"), allowed},
		{"empty platform, recorded windows", `{"platform":"","networks":[]}`, ptr("windows/amd64"), other},
		{"no platform, recorded freebsd", `{"networks":[]}`, ptr("freebsd/amd64"), other},
		{"no platform, recorded text that is no system", `{"networks":[]}`, ptr("Ubuntu 22.04"), unknown},
		{"no platform, recorded empty", `{"networks":[]}`, ptr(""), unknown},
		{"no platform, nothing recorded", `{"networks":[]}`, nil, unknown},
		{"no status, recorded linux", "", ptr("linux/amd64"), allowed},
		{"no status, recorded windows", "", ptr("windows/amd64"), other},
		{"no status, nothing recorded", "", nil, unknown},
	}
	for i, tc := range cases {
		node := platformNode(t, db, cn, uint32(20+i), tc.serverOS, tc.report)
		_, err := AddLegacyBridge(ctx, db, row.ID, LegacyBridgeInput{Node: node, Address: fmt.Sprintf("10.126.1.%d", i+5)}, now)
		switch tc.want {
		case allowed:
			require.NoError(t, err, tc.name)
		case other:
			require.ErrorIs(t, err, ErrInvalid, tc.name)
			require.Contains(t, err.Error(), other, tc.name)
			require.Contains(t, err.Error(), "legacy bridge nodes must run Linux", tc.name)
		case unknown:
			require.ErrorIs(t, err, ErrInvalid, tc.name)
			require.Contains(t, err.Error(), unknown, tc.name)
			require.Contains(t, err.Error(), "platform is unknown", tc.name)
			require.Contains(t, err.Error(), "report with a new Agent or be recorded when it joins", tc.name)
		}
	}
	// A forward node has no recorded system: only its report counts.
	require.NoError(t, db.Create(&model.ForwardNode{ID: 7, Name: "f7", Host: "f7.example.com"}).Error)
	_, err := AddNode(ctx, db, cn.ID, forwardNode(7), false, now)
	require.NoError(t, err)
	_, err = AddLegacyBridge(ctx, db, row.ID, LegacyBridgeInput{Node: "forward-7", Address: "10.126.2.5"}, now)
	require.ErrorIs(t, err, ErrInvalid)
	require.Contains(t, err.Error(), unknown)
	require.NoError(t, db.Save(&model.MeshStatus{NodeRef: "forward-7", Payload: `{"platform":"linux","networks":[]}`, ObservedAt: now, ReceivedAt: now}).Error)
	_, err = AddLegacyBridge(ctx, db, row.ID, LegacyBridgeInput{Node: "forward-7", Address: "10.126.2.5"}, now)
	require.NoError(t, err)
}

func TestLegacyBridgePlatformWarning(t *testing.T) {
	db, cn, _ := legacyEnv(t)
	ctx := context.Background()
	row := newLegacy(t, db)
	_, err := AddNode(ctx, db, cn.ID, proxy(1), false, now)
	require.NoError(t, err)
	_, err = AddLegacyBridge(ctx, db, row.ID, LegacyBridgeInput{Node: "proxy-1", Address: "10.126.0.5"}, now)
	require.NoError(t, err)
	warnings := func() []string {
		t.Helper()
		views, err := LegacyNetworks(ctx, db, now)
		require.NoError(t, err)
		return views[0].Warnings
	}
	platform := func() string {
		t.Helper()
		views, err := LegacyNetworks(ctx, db, now)
		require.NoError(t, err)
		return views[0].Bridges[0].Platform
	}
	// The recorded system alone (a Linux node that reports no platform).
	require.NotContains(t, warnings(), WarningLegacyBridgePlatformUnsupported)
	require.NotContains(t, warnings(), WarningLegacyBridgePlatformUnknown)
	require.Equal(t, "linux", platform())
	// Reported windows: unsupported, whatever was recorded.
	require.NoError(t, db.Save(&model.MeshStatus{NodeRef: "proxy-1", Payload: `{"platform":"windows","networks":[]}`, ObservedAt: now, ReceivedAt: now}).Error)
	require.Contains(t, warnings(), WarningLegacyBridgePlatformUnsupported)
	require.NotContains(t, warnings(), WarningLegacyBridgePlatformUnknown)
	require.Equal(t, "windows", platform())
	// The report says linux over a recorded windows.
	require.NoError(t, db.Model(&model.Node{}).Where("id = ?", 1).Update("server_os", "windows/amd64").Error)
	require.NoError(t, db.Save(&model.MeshStatus{NodeRef: "proxy-1", Payload: `{"platform":"linux","networks":[]}`, ObservedAt: now, ReceivedAt: now}).Error)
	require.NotContains(t, warnings(), WarningLegacyBridgePlatformUnsupported)
	// No report and a recorded windows: unsupported.
	require.NoError(t, db.Where("node_ref = ?", "proxy-1").Delete(&model.MeshStatus{}).Error)
	require.Contains(t, warnings(), WarningLegacyBridgePlatformUnsupported)
	require.Equal(t, "windows", platform())
	// Neither: unknown, and only that.
	require.NoError(t, db.Model(&model.Node{}).Where("id = ?", 1).Update("server_os", nil).Error)
	require.Equal(t, []string{WarningLegacyBridgePlatformUnknown}, warnings())
	require.Equal(t, "", platform())
}

// A bridge is online only while its report is fresh and both the legacy item
// and the network of its home region (id = the region code) run without
// reporting withdrawn subnet advertisements.
func TestLegacyBridgeOnlineNeedsTheHomeRegionNetwork(t *testing.T) {
	db, cn, _ := legacyEnv(t)
	ctx := context.Background()
	row := newLegacy(t, db)
	_, err := AddNode(ctx, db, cn.ID, proxy(1), false, now)
	require.NoError(t, err)
	_, err = AddLegacyBridge(ctx, db, row.ID, LegacyBridgeInput{Node: "proxy-1", Address: "10.126.0.5"}, now)
	require.NoError(t, err)
	check := func(payload string, received time.Time) LegacyBridgeView {
		t.Helper()
		require.NoError(t, db.Save(&model.MeshStatus{NodeRef: "proxy-1", Payload: payload, ObservedAt: received, ReceivedAt: received}).Error)
		views, err := LegacyNetworks(ctx, db, now)
		require.NoError(t, err)
		require.Len(t, views[0].Bridges, 1)
		return views[0].Bridges[0]
	}
	require.True(t, check(`{"networks":[{"id":"cn","running":true},{"id":"old","running":true}]}`, now).Online)
	require.False(t, check(`{"networks":[{"id":"cn","running":false},{"id":"old","running":true}]}`, now).Online, "legacy running, region not running")
	require.False(t, check(`{"networks":[{"id":"old","running":true}]}`, now).Online, "legacy running, region absent")
	require.False(t, check(`{"networks":[{"id":"cn","running":true},{"id":"old","running":false}]}`, now).Online, "region running, legacy not")
	require.False(t, check(`{"networks":[{"id":"eu","running":true},{"id":"old","running":true}]}`, now).Online, "another region's network does not count")
	require.False(t, check(`{"networks":[{"id":"cn","running":true,"alerts":[{"code":"advertise_withdrawn"}]},{"id":"old","running":true}]}`, now).Online, "home reports withdrawn routes")
	require.False(t, check(`{"networks":[{"id":"cn","running":true},{"id":"old","running":true,"alerts":[{"code":"advertise_withdrawn"}]}]}`, now).Online, "legacy reports withdrawn routes")
	require.True(t, check(`{"networks":[{"id":"cn","running":true},{"id":"old","running":true},{"id":"eu","running":true,"alerts":[{"code":"advertise_withdrawn"}]}]}`, now).Online, "an unrelated network does not affect the pair")
	require.False(t, check(`{"networks":[{"id":"cn","running":true},{"id":"old","running":true}]}`, now.Add(-statusFresh-time.Second)).Online, "stale")
	require.True(t, check(`{"networks":[{"id":"cn","running":true},{"id":"old","running":true}]}`, now.Add(-statusFresh)).Online, "the window includes three minutes")
	// The bridge counts follow.
	require.NoError(t, db.Save(&model.MeshStatus{NodeRef: "proxy-1", Payload: `{"networks":[{"id":"cn","running":false},{"id":"old","running":true}]}`, ObservedAt: now, ReceivedAt: now}).Error)
	views, err := LegacyNetworks(ctx, db, now)
	require.NoError(t, err)
	require.Equal(t, 0, views[0].BridgesByRegion[0].Online)
	require.Equal(t, AlertLegacyBridgeMissing, views[0].BridgeAlerts[0].Code)
}

// The platform decides which legacy items a node is given. A node known not
// to run Linux is not given an item it never had (the region network is
// delivered as usual); an item it already has is kept as it is, because the
// Agent retires an item that is left out and a held configuration is never
// built from an empty or partial document; a node with an unknown platform
// gets every item.
func TestLegacyDeliveryByPlatform(t *testing.T) {
	db, cn, _ := legacyEnv(t)
	ctx := context.Background()
	row := newLegacy(t, db)
	// Every node starts as Linux, is made a bridge, and is changed after.
	for i, address := range []string{"10.126.0.5", "10.126.0.6", "10.126.0.7", "10.126.0.8", "10.126.0.9"} {
		id := uint32(i + 1)
		if id > 4 {
			platformNode(t, db, cn, id, ptr("linux/amd64"), "")
		} else {
			_, err := AddNode(ctx, db, cn.ID, proxy(id), false, now)
			require.NoError(t, err)
		}
		_, err := AddLegacyBridge(ctx, db, row.ID, LegacyBridgeInput{Node: proxy(id).String(), Address: address}, now)
		require.NoError(t, err)
	}
	legacyIDs := func(node uint32) []string {
		t.Helper()
		member, err := NodeMember(db, proxy(node))
		require.NoError(t, err)
		ids := []string{}
		for _, network := range member["networks"].([]map[string]any) {
			ids = append(ids, network["id"].(string))
		}
		return ids
	}
	encode := func(node uint32) string {
		t.Helper()
		member, err := NodeMember(db, proxy(node))
		require.NoError(t, err)
		encoded, err := json.Marshal(map[string]any{"mesh": member})
		require.NoError(t, err)
		return string(encoded)
	}
	store := func(node uint32, document string) {
		t.Helper()
		require.NoError(t, db.Create(&model.KernelNodeDesiredConfig{NodeKind: "proxy", NodeID: uint64(node), Revision: 3, ConfigHash: "stored", Format: "f",
			ConfigJSON: document, BuiltAt: now, CreatedAt: now, UpdatedAt: now}).Error)
	}
	// itemOf is the legacy network item of the node's member as JSON.
	itemOf := func(node uint32) string {
		t.Helper()
		member, err := NodeMember(db, proxy(node))
		require.NoError(t, err)
		for _, network := range member["networks"].([]map[string]any) {
			if network["kind"] == KindLegacy {
				encoded, err := json.Marshal(network)
				require.NoError(t, err)
				return string(encoded)
			}
		}
		return ""
	}
	// proxy-2 and proxy-4 were delivered the item as Linux nodes.
	deliveredBefore := map[uint32]string{2: encode(2), 4: encode(4)}
	itemBefore := map[uint32]string{2: itemOf(2), 4: itemOf(4)}
	for node, document := range deliveredBefore {
		require.Contains(t, document, `"kind":"legacy"`)
		store(node, document)
	}
	// proxy-1: reports windows; proxy-2: reports windows and had the item;
	// proxy-3: nothing says what it runs; proxy-4: recorded freebsd and had
	// the item; proxy-5: recorded darwin, never given it.
	for node, report := range map[uint32]string{1: `{"platform":"windows","networks":[]}`, 2: `{"platform":"windows","networks":[]}`} {
		require.NoError(t, db.Save(&model.MeshStatus{NodeRef: proxy(node).String(), Payload: report, ObservedAt: now, ReceivedAt: now}).Error)
	}
	require.NoError(t, db.Model(&model.Node{}).Where("id = ?", 3).Update("server_os", nil).Error)
	require.NoError(t, db.Model(&model.Node{}).Where("id = ?", 4).Update("server_os", "freebsd/amd64").Error)
	require.NoError(t, db.Model(&model.Node{}).Where("id = ?", 5).Update("server_os", "darwin/arm64").Error)

	// Never given the item: the region network only, advertising nothing of
	// the legacy network.
	require.Equal(t, []string{"cn"}, legacyIDs(1))
	member, err := NodeMember(db, proxy(1))
	require.NoError(t, err)
	require.Equal(t, []string{}, member["networks"].([]map[string]any)[0]["subnets"].(map[string]any)["advertise"])
	require.Equal(t, []string{"cn"}, legacyIDs(5))
	// Had the item: it is kept byte for byte, with no migration routes.
	require.Equal(t, []string{"cn", "old"}, legacyIDs(2))
	require.Equal(t, itemBefore[2], itemOf(2))
	require.Contains(t, itemOf(2), `"advertise":[]`)
	require.Equal(t, []string{"cn", "old"}, legacyIDs(4))
	require.Equal(t, itemBefore[4], itemOf(4))
	require.Contains(t, itemOf(4), `"advertise":[]`)
	for _, node := range []uint32{2, 4} {
		member, err := NodeMember(db, proxy(node))
		require.NoError(t, err)
		require.Equal(t, []string{}, member["networks"].([]map[string]any)[0]["subnets"].(map[string]any)["advertise"], "proxy-%d", node)
	}
	// Unknown platform: delivered, but it advertises nothing either.
	require.Equal(t, []string{"cn", "old"}, legacyIDs(3))
	member, err = NodeMember(db, proxy(3))
	require.NoError(t, err)
	require.Equal(t, []string{}, member["networks"].([]map[string]any)[0]["subnets"].(map[string]any)["advertise"])

	// The list says so: the platforms and both alerts, the unknown one as an
	// alert only.
	views, err := LegacyNetworks(ctx, db, now)
	require.NoError(t, err)
	require.Contains(t, views[0].Warnings, WarningLegacyBridgePlatformUnsupported)
	require.Contains(t, views[0].Warnings, WarningLegacyBridgePlatformUnknown)
	platforms := map[string]string{}
	for _, bridge := range views[0].Bridges {
		platforms[bridge.NodeRef] = bridge.Platform
	}
	require.Equal(t, map[string]string{"proxy-1": "windows", "proxy-2": "windows", "proxy-3": "", "proxy-4": "freebsd", "proxy-5": "darwin"}, platforms)
	for _, bridge := range views[0].Bridges {
		require.False(t, bridge.Forwards, bridge.NodeRef)
	}

	// Nothing is ever replaced by an empty or partial member: a stored
	// document that cannot be read builds nothing instead of a guess.
	require.NoError(t, db.Model(&model.KernelNodeDesiredConfig{}).Where("node_id = ?", 2).Update("config_json", "{not json").Error)
	_, err = NodeMember(db, proxy(2))
	require.Error(t, err)
	require.NotErrorIs(t, err, ErrConfigHeld)
	// A Linux node does not read the stored document at all.
	require.Equal(t, []string{"cn", "old"}, legacyIDs(3))
}

// What a legacy item needs a port for: the known listening ports of a node
// are compared when a bridge is assigned and when the port of a network with
// bridges changes; the error names the conflicting use.
func TestLegacyListenPortAgainstTheNodesPorts(t *testing.T) {
	db, cn, _ := legacyEnv(t)
	ctx := context.Background()
	row := newLegacy(t, db)
	for _, node := range []uint32{1, 2, 3} {
		_, err := AddNode(ctx, db, cn.ID, proxy(node), false, now)
		require.NoError(t, err)
	}
	require.NoError(t, db.Create(&model.ForwardNode{ID: 7, Name: "f7", Host: "f7.example.com", Port: 11011, APIPort: 11030, MetricsPort: 11031}).Error)
	_, err := AddNode(ctx, db, cn.ID, forwardNode(7), false, now)
	require.NoError(t, err)
	require.NoError(t, db.Save(&model.MeshStatus{NodeRef: "forward-7", Payload: `{"platform":"linux","networks":[]}`, ObservedAt: now, ReceivedAt: now}).Error)

	// A proxy node's inbound protocol on the port.
	require.NoError(t, db.Create(&model.NodeProtocol{NodeID: 1, Name: "vless-in", Type: model.ProtocolVLESS, Port: 11011, Enable: 1}).Error)
	_, err = AddLegacyBridge(ctx, db, row.ID, LegacyBridgeInput{Node: "proxy-1", Address: "10.126.0.5"}, now)
	require.ErrorIs(t, err, ErrInvalid)
	require.Contains(t, err.Error(), "11011")
	require.Contains(t, err.Error(), "vless-in")
	require.Contains(t, err.Error(), "proxy-1")
	// A disabled protocol is not listening.
	require.NoError(t, db.Model(&model.NodeProtocol{}).Where("node_id = ?", 1).Update("enable", 0).Error)
	_, err = AddLegacyBridge(ctx, db, row.ID, LegacyBridgeInput{Node: "proxy-1", Address: "10.126.0.5"}, now)
	require.NoError(t, err)
	// Another node's protocol is not this node's.
	require.NoError(t, db.Create(&model.NodeProtocol{NodeID: 2, Name: "ss", Type: model.ProtocolVLESS, Port: 11011, Enable: 1}).Error)
	_, err = AddLegacyBridge(ctx, db, row.ID, LegacyBridgeInput{Node: "proxy-3", Address: "10.126.0.7"}, now)
	require.NoError(t, err)
	// proxy-2 listens on 11011 too.
	_, err = AddLegacyBridge(ctx, db, row.ID, LegacyBridgeInput{Node: "proxy-2", Address: "10.126.0.6"}, now)
	require.ErrorIs(t, err, ErrInvalid)
	require.Contains(t, err.Error(), `"ss"`)

	// A forward node's own ports, a planned hop, the hop ingress port and a
	// reserved port.
	_, err = AddLegacyBridge(ctx, db, row.ID, LegacyBridgeInput{Node: "forward-7", Address: "10.126.0.8"}, now)
	require.ErrorIs(t, err, ErrInvalid)
	require.Contains(t, err.Error(), "forward node's port")

	// Changing the port of a network that has bridges: against each bridge.
	update := func(port int) error {
		input := legacyInput()
		input.Secret, input.ListenPort = "", port
		_, err := UpdateLegacyNetwork(ctx, db, row.ID, input, now)
		return err
	}
	require.NoError(t, db.Create(&model.NodeProtocol{NodeID: 3, Name: "trojan-in", Type: model.ProtocolVLESS, Port: 12001, Enable: 1}).Error)
	err = update(12001)
	require.ErrorIs(t, err, ErrInvalid)
	require.Contains(t, err.Error(), "trojan-in")
	require.Contains(t, err.Error(), "proxy-3")
	require.NoError(t, db.Create(&model.KernelForwardAllocation{RouteID: "r1", HopIndex: 0, NodeRef: "proxy-1", Port: 12002, Mark: 1, UpdatedAt: now}).Error)
	err = update(12002)
	require.ErrorIs(t, err, ErrInvalid)
	require.Contains(t, err.Error(), "forwarding route r1")
	released := now
	require.NoError(t, db.Create(&model.KernelForwardAllocation{RouteID: "r2", HopIndex: 0, NodeRef: "proxy-1", Port: 12003, Mark: 2, ReleasedAt: &released, UpdatedAt: now}).Error)
	require.NoError(t, update(12003), "a released allocation is not listening")
	require.NoError(t, db.Create(&model.NodeNetwork{NodeRef: "proxy-1", HopPort: 12004, UpdatedAt: now}).Error)
	err = update(12004)
	require.ErrorIs(t, err, ErrInvalid)
	require.Contains(t, err.Error(), "hop ingress")
	require.NoError(t, db.Create(&model.KernelForwardNode{NodeRef: "proxy-3", NodeKind: "proxy", NodeID: 3, ReservedPortsJSON: "[12005,22]", CreatedAt: now, UpdatedAt: now}).Error)
	err = update(12005)
	require.ErrorIs(t, err, ErrInvalid)
	require.Contains(t, err.Error(), "reserves")
	// An unchanged port is not compared again (a node that already has the
	// conflict can still have its other fields saved), a free one is saved.
	require.NoError(t, update(12010))
	require.NoError(t, db.Model(&model.NodeProtocol{}).Where("node_id = ?", 3).Update("port", 12010).Error)
	require.NoError(t, update(12010))
	// A network with no bridge is compared with nothing.
	other := legacyInput()
	other.Code, other.Name, other.CIDR, other.Subnets, other.ListenPort = "two", "Two", "10.131.0.0/16", nil, 12001
	two, err := CreateLegacyNetwork(ctx, db, other, now)
	require.NoError(t, err)
	other.Secret = ""
	other.ListenPort = 12002
	_, err = UpdateLegacyNetwork(ctx, db, two.ID, other, now)
	require.NoError(t, err)
}

func TestSuggestLegacyListenPort(t *testing.T) {
	const responder, transition = DefaultResponderPort, DefaultTransitionPort
	require.Equal(t, 11011, SuggestLegacyListenPort(nil, responder, transition, nil))
	require.Equal(t, 11014, SuggestLegacyListenPort([]int{11011}, responder, transition, nil), "11012 transition, 11013 responder")
	require.Equal(t, 11015, SuggestLegacyListenPort([]int{11011, 11014}, responder, transition, nil))
	require.Equal(t, 11014, SuggestLegacyListenPort([]int{11011, 11012}, responder, transition, nil))
	require.Equal(t, 11011, SuggestLegacyListenPort([]int{11010}, responder, transition, nil), "11010 is skipped whether used or not")
	// Saved responder and transition ports are skipped as well as the default ones.
	require.Equal(t, 11016, SuggestLegacyListenPort([]int{11011, 11014}, 11015, transition, nil))
	require.Equal(t, 11017, SuggestLegacyListenPort([]int{11011, 11014}, 11015, 11016, nil))
	// So is every other port the bridge nodes listen on.
	require.Equal(t, 11016, SuggestLegacyListenPort([]int{11011}, responder, transition, []int{11014, 11015}))
	require.Equal(t, 0, SuggestLegacyListenPort(func() []int {
		all := make([]int, 0, 65535-11011+1)
		for port := 11011; port <= 65535; port++ {
			all = append(all, port)
		}
		return all
	}(), responder, transition, nil))
}

// The suggestion of the database: the saved legacy ports, the saved responder
// and transition ports and what the bridge nodes listen on.
func TestSuggestListenPortOfTheDatabase(t *testing.T) {
	db, cn, _ := legacyEnv(t)
	ctx := context.Background()
	port, err := SuggestListenPort(ctx, db)
	require.NoError(t, err)
	require.Equal(t, 11011, port)
	row := newLegacy(t, db)
	_, err = AddNode(ctx, db, cn.ID, proxy(1), false, now)
	require.NoError(t, err)
	_, err = AddLegacyBridge(ctx, db, row.ID, LegacyBridgeInput{Node: "proxy-1", Address: "10.126.0.5"}, now)
	require.NoError(t, err)
	require.NoError(t, db.Create(&model.NodeProtocol{NodeID: 1, Name: "vless-in", Type: model.ProtocolVLESS, Port: 11014, Enable: 1}).Error)
	port, err = SuggestListenPort(ctx, db)
	require.NoError(t, err)
	require.Equal(t, 11015, port, "11011 and 11012 to 11014 are taken: 11011 by the network, 11012 and 11013 reserved, 11014 by the node")
	save := baseSettings()
	save.TransitionPort, save.ResponderPort = 11015, 11016
	_, err = SaveSettings(ctx, db, save, now)
	require.NoError(t, err)
	port, err = SuggestListenPort(ctx, db)
	require.NoError(t, err)
	require.Equal(t, 11017, port)
}

func ptr(s string) *string { return &s }

func forwardNode(id uint32) agentcontrol.AgentNode {
	return agentcontrol.AgentNode{Kind: agentcontrol.NodeKindForward, ID: id}
}

// P1 of the review of the first legacy network release: a bridge node that
// does not run Linux, or of which the platform is unknown, is not counted
// online (so the bridge alerts fire). The ordinary mesh members of all
// platforms leave migration route advertisements to the forwarding plan.
func TestLegacyBridgeThatDoesNotForward(t *testing.T) {
	db, cn, _ := legacyEnv(t)
	ctx := context.Background()
	row := newLegacy(t, db)
	for i, address := range []string{"10.126.0.5", "10.126.0.6", "10.126.0.7"} {
		id := uint32(i + 1)
		_, err := AddNode(ctx, db, cn.ID, proxy(id), false, now)
		require.NoError(t, err)
		_, err = AddLegacyBridge(ctx, db, row.ID, LegacyBridgeInput{Node: proxy(id).String(), Address: address}, now)
		require.NoError(t, err)
		report := `{"platform":"linux","networks":[{"id":"cn","running":true},{"id":"old","running":true}]}`
		require.NoError(t, db.Save(&model.MeshStatus{NodeRef: proxy(id).String(), Payload: report, ObservedAt: now, ReceivedAt: now}).Error)
	}
	advertiseOf := func(node uint32, items int) []string {
		t.Helper()
		member, err := NodeMember(db, proxy(node))
		require.NoError(t, err)
		networks := member["networks"].([]map[string]any)
		require.Len(t, networks, items)
		return networks[0]["subnets"].(map[string]any)["advertise"].([]string)
	}
	// legacyItemAdvertise is what the legacy item itself advertises.
	legacyItemAdvertise := func(node uint32, items int) []string {
		t.Helper()
		member, err := NodeMember(db, proxy(node))
		require.NoError(t, err)
		networks := member["networks"].([]map[string]any)
		require.Len(t, networks, items)
		require.Equal(t, KindLegacy, networks[items-1]["kind"])
		return networks[items-1]["subnets"].(map[string]any)["advertise"].([]string)
	}
	// The legacy item is delivered to a Linux node and to one of which the
	// platform is unknown.
	advertise := func(node uint32) []string { t.Helper(); return advertiseOf(node, 2) }
	online := func() (int, []bool) {
		t.Helper()
		views, err := LegacyNetworks(ctx, db, now)
		require.NoError(t, err)
		flags := []bool{}
		for _, bridge := range views[0].Bridges {
			flags = append(flags, bridge.Online)
		}
		return views[0].BridgesByRegion[0].Online, flags
	}
	count, flags := online()
	require.Equal(t, 3, count)
	require.Equal(t, []bool{true, true, true}, flags)
	require.Empty(t, advertise(1))
	require.Empty(t, legacyItemAdvertise(1, 2))
	// proxy-2 had the legacy item delivered while it was a Linux node.
	stored, err := NodeMember(db, proxy(2))
	require.NoError(t, err)

	// proxy-2 reports windows, proxy-3 reports nothing about its platform and
	// joined without one: neither is online, neither advertises the range.
	require.NoError(t, db.Save(&model.MeshStatus{NodeRef: "proxy-2", Payload: `{"platform":"windows","networks":[{"id":"cn","running":true},{"id":"old","running":true}]}`, ObservedAt: now, ReceivedAt: now}).Error)
	require.NoError(t, db.Save(&model.MeshStatus{NodeRef: "proxy-3", Payload: `{"networks":[{"id":"cn","running":true},{"id":"old","running":true}]}`, ObservedAt: now, ReceivedAt: now}).Error)
	require.NoError(t, db.Model(&model.Node{}).Where("id = ?", 3).Update("server_os", nil).Error)
	count, flags = online()
	require.Equal(t, 1, count)
	require.Equal(t, []bool{true, false, false}, flags)
	require.Empty(t, advertise(1))
	// A known non-Linux node that was never given the legacy item does not
	// get it (an item it already has is kept: see the desired configuration
	// tests); either way it advertises no legacy range.
	require.Equal(t, []string{}, advertiseOf(2, 1))
	require.Equal(t, []string{}, advertise(3))
	// Q2 of the review of #690: the legacy item that is delivered anyway (to
	// the node of unknown platform, and to the non-Linux node that has it in
	// its stored configuration) advertises no region range either.
	require.Equal(t, []string{}, legacyItemAdvertise(3, 2))
	storeMesh(t, db, 2, stored)
	require.Equal(t, []string{}, advertiseOf(2, 2), "the item it already has is kept, advertising nothing")
	require.Equal(t, []string{}, legacyItemAdvertise(2, 2))
	require.Empty(t, legacyItemAdvertise(1, 2))
	views, err := LegacyNetworks(ctx, db, now)
	require.NoError(t, err)
	require.Equal(t, AlertLegacyBridgeInsufficient, views[0].BridgeAlerts[0].Code, "only one Linux bridge counts")
	require.Equal(t, []bool{true, false, false}, []bool{views[0].Bridges[0].Forwards, views[0].Bridges[1].Forwards, views[0].Bridges[2].Forwards})
}

func TestLegacyBridgePreservesOrdinaryRoutesWithoutMigrationAdvertisements(t *testing.T) {
	db, cn, eu := legacyEnv(t)
	ctx := context.Background()
	row := newLegacy(t, db)
	_, err := AddNode(ctx, db, cn.ID, proxy(1), true, now)
	require.NoError(t, err)
	_, err = AddLegacyBridge(ctx, db, row.ID, LegacyBridgeInput{Node: "proxy-1", Address: "10.126.0.5"}, now)
	require.NoError(t, err)
	lan := "192.168.60.0/24"
	_, err = CreateBridge(ctx, db, BridgeInput{Node: "proxy-1", Interface: "eth1", Routes: []string{lan}}, now)
	require.NoError(t, err)

	member, err := NodeMember(db, proxy(1))
	require.NoError(t, err)
	items := make(map[string]map[string]any)
	for _, item := range member["networks"].([]map[string]any) {
		items[item["id"].(string)] = item
	}
	require.Len(t, items, 3)
	require.Equal(t, []string{eu.CIDR}, items[cn.Code]["subnets"].(map[string]any)["advertise"])
	require.Equal(t, []string{cn.CIDR}, items[eu.Code]["subnets"].(map[string]any)["advertise"])
	require.Equal(t, []string{lan}, items[cn.Code]["external_bridge"].(map[string]any)["routes"])
	require.Empty(t, items[row.Code]["subnets"].(map[string]any)["advertise"])
	require.NotContains(t, member, "legacy_forwarding")
}
