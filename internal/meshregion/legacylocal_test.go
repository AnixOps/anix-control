package meshregion

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"testing"

	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/stretchr/testify/require"
)

func TestIsLegacyLocalID(t *testing.T) {
	for id, want := range map[string]bool{
		"legacy-local": true, "legacy-local-2": true, "legacy-local-13": true,
		"legacy-local-": false, "legacy-local-x": false, "legacy-local-2-3": false, "xlegacy-local": false,
		"legacy-local2": false, "cn": false, "old": false, "": false, "legacy-local\n": false,
	} {
		require.Equal(t, want, isLegacyLocalID(id), "%q", id)
	}
}

// localStatus builds a mesh.status payload shaped like agent-contract.md
// section 3 from network items.
func localStatus(items ...string) string {
	list := ""
	for i, item := range items {
		if i > 0 {
			list += ","
		}
		list += item
	}
	return `{"instance_id":"2f6d7c1e-0b8a-4c55-9e0e-6a1f3b9d2c10","networks":[` + list + `],"takeover":{"found":true,"stopped":["anixops-mesh.service"],"error":""}}`
}

func statusItem(id string, running bool, address, alerts string) string {
	return fmt.Sprintf(`{"id":%q,"running":%t,"error":"","static_key":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=","address":%q,"forward_secrecy":true,`+
		`"peers":[{"address":"10.126.0.1","subnets":[],"via":[],"hops":1,"latency_ms":9,"forward_secrecy":false}],"rejected_advertisements":0,"overlaps":[],"alerts":[%s]}`,
		id, running, address, alerts)
}

const unmanagedAlert = `{"code":"legacy_network_unmanaged","address":"","peer":"","detail":""}`
const unreadableAlert = `{"code":"legacy_network_unmanaged","address":"","peer":"","detail":"local configuration unreadable"}`

func TestLocalLegacyReading(t *testing.T) {
	delivered := map[string]bool{"cn": true, "old": true}
	cases := []struct {
		name       string
		payload    string
		want       []LocalLegacy
		unreadable bool
	}{
		{"legacy-local shown", localStatus(statusItem("cn", true, "10.150.0.5/16", ""), statusItem("legacy-local", true, "10.126.0.7/16", unmanagedAlert)),
			[]LocalLegacy{{ID: "legacy-local", Running: true, Address: "10.126.0.7/16", Alerts: []LocalLegacyAlert{{Code: AlertLegacyNetworkUnmanaged}}}}, false},
		{"legacy-local and legacy-local-2",
			localStatus(statusItem("legacy-local", true, "10.126.0.7/16", unmanagedAlert), statusItem("legacy-local-2", false, "10.130.0.7/16", unmanagedAlert)),
			[]LocalLegacy{
				{ID: "legacy-local", Running: true, Address: "10.126.0.7/16", Alerts: []LocalLegacyAlert{{Code: AlertLegacyNetworkUnmanaged}}},
				{ID: "legacy-local-2", Running: false, Address: "10.130.0.7/16", Alerts: []LocalLegacyAlert{{Code: AlertLegacyNetworkUnmanaged}}},
			}, false},
		{"no alerts array content", localStatus(`{"id":"legacy-local","running":true,"address":"10.126.0.7/16"}`),
			[]LocalLegacy{{ID: "legacy-local", Running: true, Address: "10.126.0.7/16", Alerts: []LocalLegacyAlert{}}}, false},
		{"unknown id is not a local legacy network", localStatus(statusItem("mystery", true, "10.9.0.1/16", "")), []LocalLegacy{}, false},
		{"id near the pattern", localStatus(statusItem("legacy-local-x", true, "10.9.0.1/16", "")), []LocalLegacy{}, false},
		{"delivered id with the alert warns", localStatus(statusItem("cn", true, "10.150.0.5/16", unreadableAlert), statusItem("old", true, "10.126.0.5/16", unreadableAlert)),
			[]LocalLegacy{}, true},
		{"delivered id with another alert", localStatus(statusItem("cn", true, "10.150.0.5/16", `{"code":"address_conflict","address":"10.150.0.9","peer":"","detail":""}`)), []LocalLegacy{}, false},
		{"delivered id named like a local network is not local", localStatus(statusItem("old", true, "10.126.0.5/16", "")), []LocalLegacy{}, false},
		{"not json", `{"networks": [`, []LocalLegacy{}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, unreadable := localLegacy(tc.payload, delivered)
			require.Equal(t, tc.want, got)
			require.Equal(t, tc.unreadable, unreadable)
		})
	}
	// A panel-delivered item whose id has the local form is the panel's.
	got, _ := localLegacy(localStatus(statusItem("legacy-local", true, "10.1.0.1/16", unmanagedAlert)), map[string]bool{"legacy-local": true})
	require.Empty(t, got)
}

func TestLocalLegacyInMemberViewAndBridgeCounts(t *testing.T) {
	useLegacyKEK(t, base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)))
	db := openDB(t)
	ctx := context.Background()
	cn := region(t, db, "cn", "10.150.0.0/16")
	row := newLegacy(t, db)
	for _, node := range []uint32{1, 2} {
		_, err := AddNode(ctx, db, cn.ID, proxy(node), false, now)
		require.NoError(t, err)
	}
	_, err := AddLegacyBridge(ctx, db, row.ID, LegacyBridgeInput{Node: "proxy-1", Address: "10.126.0.5"}, now)
	require.NoError(t, err)
	save := func(node, payload string) {
		require.NoError(t, db.Save(&model.MeshStatus{NodeRef: node, Payload: payload, ObservedAt: now, ReceivedAt: now}).Error)
	}
	view := func(node string) MemberView {
		regions, err := List(ctx, db)
		require.NoError(t, err)
		for _, member := range regions[0].Members {
			if member.NodeRef == node {
				return member
			}
		}
		t.Fatalf("no member %s", node)
		return MemberView{}
	}

	// proxy-2 keeps two local legacy networks; the report is accepted and
	// the networks show on the member.
	payload := localStatus(statusItem("cn", true, "10.150.0.6/16", ""), statusItem("legacy-local", true, "10.126.0.7/16", unmanagedAlert),
		statusItem("legacy-local-2", true, "10.130.0.7/16", unmanagedAlert))
	require.NoError(t, RecordStatus(ctx, db, proxy(2), []byte(payload), now, now))
	member := view("proxy-2")
	require.Len(t, member.LocalLegacy, 2)
	require.Equal(t, "legacy-local", member.LocalLegacy[0].ID)
	require.Equal(t, "legacy-local-2", member.LocalLegacy[1].ID)
	require.Empty(t, member.Warnings)

	// They count in no bridge statistics, even when running: proxy-1 is the
	// bridge, proxy-2 is not, and a running local network on the bridge is
	// not the legacy network "old".
	save("proxy-1", localStatus(statusItem("cn", true, "10.150.0.5/16", ""), statusItem("legacy-local", true, "10.126.0.8/16", unmanagedAlert)))
	views, err := LegacyNetworks(ctx, db, now)
	require.NoError(t, err)
	require.Equal(t, []LegacyRegionBridges{{RegionID: cn.ID, RegionCode: "cn", Total: 1, Online: 0}}, views[0].BridgesByRegion)
	require.False(t, views[0].Bridges[0].Online)
	require.Len(t, view("proxy-1").LocalLegacy, 1)

	// The delivered legacy network running still counts.
	save("proxy-1", localStatus(statusItem("cn", true, "10.150.0.5/16", ""), statusItem("old", true, "10.126.0.5/16", ""), statusItem("legacy-local", true, "10.126.0.8/16", unmanagedAlert)))
	views, err = LegacyNetworks(ctx, db, now)
	require.NoError(t, err)
	require.Equal(t, 1, views[0].BridgesByRegion[0].Online)

	// A non-matching unknown id behaves as before: not shown, no warning.
	save("proxy-2", localStatus(statusItem("cn", true, "10.150.0.6/16", ""), statusItem("mystery", true, "10.9.0.1/16", unmanagedAlert)))
	member = view("proxy-2")
	require.Empty(t, member.LocalLegacy)
	require.Empty(t, member.Warnings)

	// A delivered network with the alert warns.
	save("proxy-2", localStatus(statusItem("cn", true, "10.150.0.6/16", unreadableAlert)))
	member = view("proxy-2")
	require.Empty(t, member.LocalLegacy)
	require.Equal(t, []string{WarningLocalLegacyConfigUnreadable}, member.Warnings)
	save("proxy-1", localStatus(statusItem("old", true, "10.126.0.5/16", unreadableAlert)))
	require.Equal(t, []string{WarningLocalLegacyConfigUnreadable}, view("proxy-1").Warnings)
}

func TestTakeoverData(t *testing.T) {
	want := map[string][]string{
		"service_names": {"anixops-mesh.service"},
		"process_names": {"anixops-mesh"},
		"config_paths":  {"/etc/anixops-mesh/mesh.json"},
	}
	require.Equal(t, want, takeoverData(nil))

	// Existing entries and their order stay; nothing repeats.
	got := takeoverData(map[string][]string{
		"service_names": {"other.service", "anixops-mesh.service"},
		"process_names": {"other"},
		"config_paths":  {"/etc/other.json"},
	})
	require.Equal(t, map[string][]string{
		"service_names": {"other.service", "anixops-mesh.service"},
		"process_names": {"other", "anixops-mesh"},
		"config_paths":  {"/etc/other.json", "/etc/anixops-mesh/mesh.json"},
	}, got)
	require.Equal(t, got, takeoverData(got))
}

func TestNodeMemberTakeover(t *testing.T) {
	db := openDB(t)
	cn := region(t, db, "cn", "10.150.0.0/16")
	_, err := AddNode(context.Background(), db, cn.ID, proxy(1), false, now)
	require.NoError(t, err)
	member, err := NodeMember(db, proxy(1))
	require.NoError(t, err)
	require.Equal(t, map[string][]string{
		"service_names": {"anixops-mesh.service"},
		"process_names": {"anixops-mesh"},
		"config_paths":  {"/etc/anixops-mesh/mesh.json"},
	}, member["takeover"])
}
