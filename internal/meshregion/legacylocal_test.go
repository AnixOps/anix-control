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

// The alerts of Agent #222 and later: classified by the reason alone; the
// detail is only shown.
const (
	unreadableAlert   = `{"code":"legacy_network_unmanaged","address":"","peer":"","detail":"the local legacy configuration cannot be read by the Agent; run anix-agent mesh takeover as root","reason":"config_permission"}`
	invalidAlert      = `{"code":"legacy_network_unmanaged","address":"","peer":"","detail":"the local legacy configuration is invalid; the legacy network is not kept","reason":"config_invalid"}`
	ioAlert           = `{"code":"legacy_network_unmanaged","address":"","peer":"","detail":"the local legacy configuration could not be read; retrying","reason":"config_io"}`
	nameTakenReason   = `{"code":"legacy_network_unmanaged","address":"","peer":"","detail":"text may change","reason":"name_taken"}`
	portConflictAlert = `{"code":"legacy_network_unmanaged","address":"","peer":"","detail":"11010","reason":"port_conflict"}`
	refusedAlert      = `{"code":"legacy_network_unmanaged","address":"","peer":"","detail":"the kernel refused the kept local legacy network; it is not applied","reason":"kernel_refused"}`
	keptAlert         = `{"code":"legacy_network_unmanaged","address":"","peer":"","detail":"Old Net","reason":"kept"}`
	// Without a reason, or with one the panel does not know, the detail is
	// never read, even when it is the text of a known reason.
	noReasonNameTaken = `{"code":"legacy_network_unmanaged","address":"","peer":"","detail":"a local legacy network has this name; the panel's network is not applied"}`
	noReasonPort      = `{"code":"legacy_network_unmanaged","address":"","peer":"","detail":"11010"}`
	unknownReason     = `{"code":"legacy_network_unmanaged","address":"","peer":"","detail":"11010","reason":"something_new"}`
	noReasonRefused   = `{"code":"legacy_network_unmanaged","address":"","peer":"","detail":"the kernel refused the kept local legacy network; it is not applied"}`
	noReasonLongKept  = `{"code":"legacy_network_unmanaged","address":"","peer":"","detail":"kept from the local installer configuration: legacy network Old Net is not delivered by the panel"}`
)

func TestLocalLegacyReading(t *testing.T) {
	delivered := map[string]bool{"cn": true, "old": true, "eu": true}
	cases := []struct {
		name     string
		payload  string
		want     []LocalLegacy
		warnings []string
	}{
		{"legacy-local shown", localStatus(statusItem("cn", true, "10.150.0.5/16", ""), statusItem("legacy-local", true, "10.126.0.7/16", unmanagedAlert)),
			[]LocalLegacy{{ID: "legacy-local", Running: true, Address: "10.126.0.7/16", Alerts: []LocalLegacyAlert{{Code: AlertLegacyNetworkUnmanaged}}}}, nil},
		{"legacy-local and legacy-local-2",
			localStatus(statusItem("legacy-local", true, "10.126.0.7/16", unmanagedAlert), statusItem("legacy-local-2", false, "10.130.0.7/16", unmanagedAlert)),
			[]LocalLegacy{
				{ID: "legacy-local", Running: true, Address: "10.126.0.7/16", Alerts: []LocalLegacyAlert{{Code: AlertLegacyNetworkUnmanaged}}},
				{ID: "legacy-local-2", Running: false, Address: "10.130.0.7/16", Alerts: []LocalLegacyAlert{{Code: AlertLegacyNetworkUnmanaged}}},
			}, nil},
		{"no alerts array content", localStatus(`{"id":"legacy-local","running":true,"address":"10.126.0.7/16"}`),
			[]LocalLegacy{{ID: "legacy-local", Running: true, Address: "10.126.0.7/16", Alerts: []LocalLegacyAlert{}}}, nil},
		{"unknown id is not a local legacy network", localStatus(statusItem("mystery", true, "10.9.0.1/16", "")), []LocalLegacy{}, nil},
		{"id near the pattern", localStatus(statusItem("legacy-local-x", true, "10.9.0.1/16", "")), []LocalLegacy{}, nil},
		{"delivered id with the alert warns", localStatus(statusItem("cn", true, "10.150.0.5/16", unreadableAlert), statusItem("old", true, "10.126.0.5/16", unreadableAlert)),
			[]LocalLegacy{}, []string{WarningLocalLegacyConfigUnreadable}},
		{"delivered id with another alert", localStatus(statusItem("cn", true, "10.150.0.5/16", `{"code":"address_conflict","address":"10.150.0.9","peer":"","detail":""}`)), []LocalLegacy{}, nil},
		{"delivered id named like a local network is not local", localStatus(statusItem("old", true, "10.126.0.5/16", "")), []LocalLegacy{}, nil},
		{"not json", `{"networks": [`, []LocalLegacy{}, nil},
		{"reason first, detail text ignored", localStatus(statusItem("cn", true, "10.150.0.5/16", nameTakenReason)), []LocalLegacy{}, []string{WarningLocalLegacyNameTaken}},
		{"name taken by detail without a reason is generic", localStatus(statusItem("old", false, "10.126.0.5/16", noReasonNameTaken)), []LocalLegacy{}, []string{WarningLocalLegacyUnmanaged}},
		{"port conflict by reason", localStatus(statusItem("cn", false, "10.150.0.5/16", portConflictAlert)), []LocalLegacy{}, []string{WarningLocalLegacyPortConflict}},
		{"port detail without a reason is generic", localStatus(statusItem("cn", false, "10.150.0.5/16", noReasonPort)), []LocalLegacy{}, []string{WarningLocalLegacyUnmanaged}},
		{"unknown reason is generic, not unreadable", localStatus(statusItem("cn", false, "10.150.0.5/16", unknownReason)), []LocalLegacy{}, []string{WarningLocalLegacyUnmanaged}},
		{"alert without detail or reason is generic", localStatus(statusItem("cn", true, "10.150.0.5/16", unmanagedAlert)), []LocalLegacy{}, []string{WarningLocalLegacyUnmanaged}},
		{"config_invalid reason", localStatus(statusItem("cn", true, "10.150.0.5/16", invalidAlert)), []LocalLegacy{}, []string{WarningLocalLegacyConfigUnreadable}},
		{"config_io reason", localStatus(statusItem("cn", true, "10.150.0.5/16", ioAlert)), []LocalLegacy{}, []string{WarningLocalLegacyConfigUnreadable}},
		{"three kinds on three networks", localStatus(statusItem("cn", true, "10.150.0.5/16", unreadableAlert), statusItem("old", false, "10.126.0.5/16", nameTakenReason), statusItem("eu", false, "10.152.0.5/16", portConflictAlert)),
			[]LocalLegacy{}, []string{WarningLocalLegacyConfigUnreadable, WarningLocalLegacyNameTaken, WarningLocalLegacyPortConflict}},
		{"kernel refused, no name from the kept alert", localStatus(statusItem("legacy-local", false, "10.126.0.7/16", refusedAlert+","+keptAlert)),
			[]LocalLegacy{{ID: "legacy-local", Name: "", Running: false, Address: "10.126.0.7/16", Refused: true,
				Alerts: []LocalLegacyAlert{
					{Code: AlertLegacyNetworkUnmanaged, Detail: "the kernel refused the kept local legacy network; it is not applied", Reason: ReasonKernelRefused},
					{Code: AlertLegacyNetworkUnmanaged, Detail: "Old Net", Reason: ReasonKept},
				}}}, nil},
		{"the detail of the kept reason is not a name", localStatus(statusItem("legacy-local", true, "10.126.0.7/16", `{"code":"legacy_network_unmanaged","address":"","peer":"","detail":"Old Net","reason":"kept"}`)),
			[]LocalLegacy{{ID: "legacy-local", Running: true, Address: "10.126.0.7/16", Alerts: []LocalLegacyAlert{{Code: AlertLegacyNetworkUnmanaged, Detail: "Old Net", Reason: ReasonKept}}}}, nil},
		{"the long detail without the reason kept gives no name", localStatus(statusItem("legacy-local", true, "10.126.0.7/16", noReasonLongKept)),
			[]LocalLegacy{{ID: "legacy-local", Running: true, Address: "10.126.0.7/16", Alerts: []LocalLegacyAlert{{Code: AlertLegacyNetworkUnmanaged, Detail: "kept from the local installer configuration: legacy network Old Net is not delivered by the panel"}}}}, nil},
		{"the refused text without the reason is not refused", localStatus(statusItem("legacy-local", false, "10.126.0.7/16", noReasonRefused)),
			[]LocalLegacy{{ID: "legacy-local", Running: false, Address: "10.126.0.7/16", Alerts: []LocalLegacyAlert{{Code: AlertLegacyNetworkUnmanaged, Detail: "the kernel refused the kept local legacy network; it is not applied"}}}}, nil},
		{"name field of the entry wins over the detail", localStatus(`{"id":"legacy-local","name":"Entry","running":true,"address":"10.126.0.7/16","alerts":[{"code":"legacy_network_unmanaged","address":"","peer":"","detail":"Old Net","reason":"kept"}]}`),
			[]LocalLegacy{{ID: "legacy-local", Name: "Entry", Running: true, Address: "10.126.0.7/16", Alerts: []LocalLegacyAlert{{Code: AlertLegacyNetworkUnmanaged, Detail: "Old Net", Reason: ReasonKept}}}}, nil},
		{"reported name wins", localStatus(`{"id":"legacy-local","name":"Reported","running":true,"address":"10.126.0.7/16","alerts":[` + keptAlert + `]}`),
			[]LocalLegacy{{ID: "legacy-local", Name: "Reported", Running: true, Address: "10.126.0.7/16", Alerts: []LocalLegacyAlert{{Code: AlertLegacyNetworkUnmanaged, Detail: "Old Net", Reason: ReasonKept}}}}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, warnings := localLegacy(tc.payload, delivered)
			require.Equal(t, tc.want, got)
			require.Equal(t, tc.warnings, warnings)
		})
	}
	// A panel-delivered item whose id has the local form is the panel's.
	got, _ := localLegacy(localStatus(statusItem("legacy-local", true, "10.1.0.1/16", unmanagedAlert)), map[string]bool{"legacy-local": true})
	require.Empty(t, got)
}

func TestLocalLegacyInMemberViewAndBridgeCounts(t *testing.T) {
	useTestKEK(t, base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)))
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

func TestDeliveredIDsSkipDisabledRegions(t *testing.T) {
	useTestKEK(t, base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)))
	db := openDB(t)
	ctx := context.Background()
	cn := region(t, db, "cn", "10.150.0.0/16")
	eu := region(t, db, "eu", "10.152.0.0/16")
	row := newLegacy(t, db)
	_, err := AddNode(ctx, db, cn.ID, proxy(1), false, now)
	require.NoError(t, err)
	_, err = AddNode(ctx, db, eu.ID, proxy(2), false, now)
	require.NoError(t, err)
	for node, address := range map[string]string{"proxy-1": "10.126.0.5", "proxy-2": "10.126.0.6"} {
		_, err = AddLegacyBridge(ctx, db, row.ID, LegacyBridgeInput{Node: node, Address: address}, now)
		require.NoError(t, err)
	}
	delivered := func() map[string][]string {
		regions, err := List(ctx, db)
		require.NoError(t, err)
		answer := map[string][]string{}
		for _, region := range regions {
			for _, member := range region.Members {
				if member.Home {
					answer[member.NodeRef] = member.DeliveredIDs
				}
			}
		}
		return answer
	}
	require.Equal(t, map[string][]string{"proxy-1": {"cn", "old"}, "proxy-2": {"eu", "old"}}, delivered())

	// A disabled region is not delivered, nor are the legacy networks its
	// bridge nodes bridge; the other node keeps its own.
	require.NoError(t, db.Model(&model.MeshRegion{}).Where("id = ?", eu.ID).Update("enabled", false).Error)
	require.Equal(t, map[string][]string{"proxy-1": {"cn", "old"}, "proxy-2": {}}, delivered())

	// A kept network with the id of the disabled region's legacy code is
	// shown as local, and counted nowhere else.
	require.NoError(t, RecordStatus(ctx, db, proxy(2), []byte(localStatus(statusItem("legacy-local", true, "10.126.0.7/16", keptAlert))), now, now))
	regions, err := List(ctx, db)
	require.NoError(t, err)
	for _, member := range regions[1].Members {
		require.Len(t, member.LocalLegacy, 1)
		require.Equal(t, "", member.LocalLegacy[0].Name, "no name is read from the detail of an alert")
	}
}

// A region or legacy code never has the legacy-local form (it is refused),
// so a reported legacy-local id is never a delivered one; the delivered
// ids are what the page uses to tell.
func TestNameTakenWarningOnMember(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	cn := region(t, db, "cn", "10.150.0.0/16")
	_, err := AddNode(ctx, db, cn.ID, proxy(1), false, now)
	require.NoError(t, err)
	require.NoError(t, RecordStatus(ctx, db, proxy(1), []byte(localStatus(statusItem("cn", false, "10.150.0.5/16", nameTakenReason), statusItem("legacy-local", true, "10.126.0.7/16", refusedAlert))), now, now))
	regions, err := List(ctx, db)
	require.NoError(t, err)
	member := regions[0].Members[0]
	require.Equal(t, []string{WarningLocalLegacyNameTaken}, member.Warnings)
	require.Len(t, member.LocalLegacy, 1)
	require.True(t, member.LocalLegacy[0].Refused)
}
