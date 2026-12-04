package meshregion

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

const (
	keepFeature = `"features":["mesh_region_probe","mesh_legacy_keep"]`
	probeOnly   = `"features":["mesh_region_probe"]`
)

func report(t *testing.T, db *gorm.DB, node, payload string) {
	t.Helper()
	require.NoError(t, db.Save(&model.MeshStatus{NodeRef: node, Payload: payload, ObservedAt: now, ReceivedAt: now}).Error)
}

func register(t *testing.T, db *gorm.DB, node, name string) {
	t.Helper()
	_, err := AddLocalLegacy(context.Background(), db, node, name, now)
	require.NoError(t, err)
}

// storeMesh stores a desired configuration of node holding mesh as its member
// "mesh", as the kernel does: canonical JSON of a map.
func storeMesh(t *testing.T, db *gorm.DB, node uint32, member any) string {
	t.Helper()
	encoded, err := json.Marshal(map[string]any{"kind": "proxy", "mesh": member, "protocols": []any{}})
	require.NoError(t, err)
	require.NoError(t, db.Create(&model.KernelNodeDesiredConfig{NodeKind: "proxy", NodeID: uint64(node), Revision: 3, ConfigHash: "stored", Format: "f",
		ConfigJSON: string(encoded), BuiltAt: now, CreatedAt: now, UpdatedAt: now}).Error)
	mesh, err := json.Marshal(member)
	require.NoError(t, err)
	return string(mesh)
}

// A node is held when it has a registration no legacy network has and its
// latest report does not list mesh_legacy_keep (no report lists nothing);
// every other node is built as usual.
func TestLocalHoldMatrix(t *testing.T) {
	db, _, _ := legacyEnv(t)
	newLegacy(t, db) // its name is "Old Net " (with the space)
	const kept = `{` + keepFeature + `,"networks":[{"id":"legacy-local","running":true}]}`
	cases := []struct {
		name      string
		register  []string
		report    string
		held      bool
		unmatched []string
		machine   bool
	}{
		{"no registration, no report", nil, "", false, nil, false},
		{"no registration, no capability", nil, `{` + probeOnly + `,"networks":[]}`, false, nil, false},
		{"no registration, a kept local network", nil, kept, false, nil, true},
		{"registered and entered, capability", []string{"Old Net "}, `{` + keepFeature + `,"networks":[]}`, false, nil, false},
		{"registered and entered, no capability", []string{"Old Net "}, `{` + probeOnly + `,"networks":[]}`, false, nil, false},
		{"registered and entered, no report", []string{"Old Net "}, "", false, nil, true},
		{"the name is compared byte for byte", []string{"Old Net"}, `{` + keepFeature + `,"networks":[]}`, false, []string{"Old Net"}, true},
		{"not entered, no capability", []string{"Other"}, `{` + probeOnly + `,"networks":[]}`, true, []string{"Other"}, true},
		{"not entered, capability", []string{"Other"}, `{` + keepFeature + `,"networks":[]}`, false, []string{"Other"}, true},
		{"not entered, no report", []string{"Other"}, "", true, []string{"Other"}, true},
		{"not entered, report without features", []string{"Other"}, `{"networks":[]}`, true, []string{"Other"}, true},
		{"one of two entered, no capability", []string{"Old Net ", "Other"}, `{` + probeOnly + `,"networks":[]}`, true, []string{"Other"}, true},
		{"name_taken on a delivered network", nil, `{` + keepFeature + `,"networks":[{"id":"old","running":true,"alerts":[{"code":"legacy_network_unmanaged","reason":"name_taken"}]}]}`, false, nil, true},
		{"kept on a delivered network", nil, `{` + keepFeature + `,"networks":[{"id":"old","running":true,"alerts":[{"code":"legacy_network_unmanaged","reason":"kept"}]}]}`, false, nil, true},
		{"another reason is not a local network", nil, `{` + keepFeature + `,"networks":[{"id":"old","running":true,"alerts":[{"code":"legacy_network_unmanaged","reason":"config_io"}]}]}`, false, nil, false},
	}
	for _, c := range cases {
		require.NoError(t, db.Where("1 = 1").Delete(&model.MeshNodeLocalLegacy{}).Error)
		require.NoError(t, db.Where("1 = 1").Delete(&model.MeshStatus{}).Error)
		for _, name := range c.register {
			register(t, db, "proxy-1", name)
		}
		if c.report != "" {
			report(t, db, "proxy-1", c.report)
		}
		hold, err := nodeLocalHold(db, "proxy-1")
		require.NoError(t, err, c.name)
		require.Equal(t, c.held, hold.Held, c.name)
		require.Equal(t, c.unmatched, hold.Unmatched, c.name)
		require.Equal(t, c.machine, hold.Machine, c.name)
		// Only a node with a registration is ever held.
		if len(c.register) == 0 {
			require.False(t, hold.Held, c.name)
		}
	}
}

// A held node that was delivered a mesh member keeps it byte for byte, and
// the member of the other nodes is not touched; the hold ends when the
// capability is reported.
func TestLocalHoldKeepsTheStoredMemberByteForByte(t *testing.T) {
	db, cn, _ := legacyEnv(t)
	ctx := context.Background()
	_, err := AddNode(ctx, db, cn.ID, proxy(1), false, now)
	require.NoError(t, err)
	member, err := NodeMember(db, proxy(1))
	require.NoError(t, err)
	stored := storeMesh(t, db, 1, member)

	register(t, db, "proxy-1", "Other")
	report(t, db, "proxy-1", `{`+probeOnly+`,"networks":[{"id":"cn","running":true}]}`)
	// The region settings change, a boundary node joins: the member the rows
	// make now differs ...
	_, err = AddNode(ctx, db, cn.ID, proxy(2), true, now)
	require.NoError(t, err)
	_, err = SaveSettings(ctx, db, SettingsInput{NameSuffix: "changed.internal", HostGroupSupernet: "10.127.0.0/16", HostGroupPrefix: 24, ReservedRanges: []string{}}, now)
	require.NoError(t, err)
	rebuilt, err := NodeMember(db, proxy(1))
	require.NoError(t, err)
	encoded, err := json.Marshal(rebuilt)
	require.NoError(t, err)
	require.NotEqual(t, stored, string(encoded), "the rows make another member")

	// ... and the held node still gets the stored one, as it was written.
	got, err := DesiredMesh(db, proxy(1))
	require.NoError(t, err)
	raw, ok := got.(json.RawMessage)
	require.True(t, ok, "the stored member is returned as it is")
	require.Equal(t, stored, string(raw))
	require.NotContains(t, string(raw), `"hold"`)
	// Never an empty networks list and never a dropped member.
	require.Contains(t, string(raw), `"id":"cn"`)

	// A node that is not held is built from the rows.
	other, err := DesiredMesh(db, proxy(2))
	require.NoError(t, err)
	_, isMap := other.(map[string]any)
	require.True(t, isMap)

	// The same with a report that has no features at all: the stored member
	// stays; the waiting member is for a node without one.
	report(t, db, "proxy-1", `{"networks":[{"id":"cn","running":true}]}`)
	got, err = DesiredMesh(db, proxy(1))
	require.NoError(t, err)
	require.Equal(t, stored, string(got.(json.RawMessage)))

	// The capability ends the hold: the member is built again.
	report(t, db, "proxy-1", `{`+keepFeature+`,"networks":[{"id":"cn","running":true}]}`)
	got, err = DesiredMesh(db, proxy(1))
	require.NoError(t, err)
	built, ok := got.(map[string]any)
	require.True(t, ok)
	networks := built["networks"].([]map[string]any)
	require.Len(t, networks, 1)
	// The Agent keeps the local network on the region port now: the region
	// network moves to the transition port.
	require.Equal(t, DefaultTransitionPort, networks[0]["listen"].([]map[string]any)[0]["port"])

	// Entering the legacy network ends it as well.
	report(t, db, "proxy-1", `{`+probeOnly+`,"networks":[{"id":"cn","running":true}]}`)
	got, err = DesiredMesh(db, proxy(1))
	require.NoError(t, err)
	require.Equal(t, stored, string(got.(json.RawMessage)))
	_, err = CreateLegacyNetwork(ctx, db, LegacyInput{Code: "oth", Name: "Other", Secret: legacySecret, Cipher: "aes-gcm", CIDR: "10.127.0.0/16", ListenPort: 11020}, now)
	require.Error(t, err, "10.127.0.0/16 is the host group supernet")
	_, err = CreateLegacyNetwork(ctx, db, LegacyInput{Code: "oth", Name: "Other", Secret: legacySecret, Cipher: "aes-gcm", CIDR: "10.131.0.0/16", ListenPort: 11020}, now)
	require.NoError(t, err)
	got, err = DesiredMesh(db, proxy(1))
	require.NoError(t, err)
	_, isMap = got.(map[string]any)
	require.True(t, isMap, "all registrations match an entered network")
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	encoded, err := json.Marshal(value)
	require.NoError(t, err)
	return encoded
}

// A node that never had a mesh section: a held node that reported features
// gets none; one that reported none gets only the waiting member (the region
// object, no networks) so that it reports its features. A node with a stored
// section is never given the waiting member.
func TestLocalHoldWaitingMember(t *testing.T) {
	db, cn, _ := legacyEnv(t)
	ctx := context.Background()
	_, err := AddNode(ctx, db, cn.ID, proxy(1), false, now)
	require.NoError(t, err)
	_, err = AddNode(ctx, db, cn.ID, proxy(2), false, now)
	require.NoError(t, err)
	register(t, db, "proxy-1", "Other")
	register(t, db, "proxy-2", "Other")

	// Never reported: the waiting member only.
	got, err := DesiredMesh(db, proxy(1))
	require.NoError(t, err)
	waitingMember, ok := got.(map[string]any)
	require.True(t, ok)
	require.Equal(t, []map[string]any{}, waitingMember["networks"])
	require.Contains(t, waitingMember, "region")
	require.NotContains(t, waitingMember, "hold")
	encoded := string(mustJSON(t, waitingMember))
	require.Contains(t, encoded, `"networks":[]`)
	require.NotContains(t, encoded, `"id":"cn"`)

	// The waiting member, once stored, is renewed while nothing is known.
	storeMesh(t, db, 1, waitingMember)
	got, err = DesiredMesh(db, proxy(1))
	require.NoError(t, err)
	_, ok = got.(map[string]any)
	require.True(t, ok, "a stored waiting member is not a section to keep")

	// Features without the capability: nothing is sent; no new member.
	report(t, db, "proxy-2", `{`+probeOnly+`,"networks":[]}`)
	got, err = DesiredMesh(db, proxy(2))
	require.NoError(t, err)
	require.Nil(t, got)
	// ... and the stored waiting member of proxy-1 stays as it is.
	report(t, db, "proxy-1", `{`+probeOnly+`,"networks":[]}`)
	got, err = DesiredMesh(db, proxy(1))
	require.NoError(t, err)
	require.Equal(t, string(mustJSON(t, waitingMember)), string(got.(json.RawMessage)))

	// With the capability the member is built (proxy-2 is in cn).
	report(t, db, "proxy-2", `{`+keepFeature+`,"networks":[]}`)
	got, err = DesiredMesh(db, proxy(2))
	require.NoError(t, err)
	built, ok := got.(map[string]any)
	require.True(t, ok)
	require.Len(t, built["networks"], 1)

	// A node with a delivered section and no report never gets the waiting
	// member: its stored member is kept, never an empty networks list.
	_, err = AddNode(ctx, db, cn.ID, proxy(3), false, now)
	require.NoError(t, err)
	member, err := NodeMember(db, proxy(3))
	require.NoError(t, err)
	stored := storeMesh(t, db, 3, member)
	register(t, db, "proxy-3", "Other")
	got, err = DesiredMesh(db, proxy(3))
	require.NoError(t, err)
	require.Equal(t, stored, string(got.(json.RawMessage)))
	require.Contains(t, stored, `"id":"cn"`)

	member["legacy_forwarding"] = json.RawMessage(`{"version":1,"pairs":[{}]}`)
	active := mustJSON(t, map[string]any{"mesh": member})
	require.NoError(t, db.Model(&model.KernelNodeDesiredConfig{}).Where("node_id = ?", 3).Update("config_json", string(active)).Error)
	got, err = DesiredMesh(db, proxy(3))
	require.NoError(t, err)
	require.JSONEq(t, stored, string(got.(json.RawMessage)))

	// A stored non-boundary member from before separate grants keeps both
	// memberships and loses their generated migration advertisements.
	const frozen = `{"region":{"current":"cn"},"networks":[{"id":"cn","kind":"managed","address":"10.150.0.10/16","subnets":{"advertise":["10.126.0.0/16"]}},{"id":"old","kind":"legacy","subnets":{"advertise":["10.127.0.0/16","10.150.0.0/16"]}}]}`
	require.NoError(t, db.Model(&model.KernelNodeDesiredConfig{}).Where("node_id = ?", 3).Update("config_json", `{"mesh":`+frozen+`}`).Error)
	got, err = DesiredMesh(db, proxy(3))
	require.NoError(t, err)
	require.JSONEq(t, `{"region":{"current":"cn"},"networks":[{"id":"cn","kind":"managed","address":"10.150.0.10/16","subnets":{"advertise":[]}},{"id":"old","kind":"legacy","subnets":{"advertise":[]}}]}`, string(got.(json.RawMessage)))

	// A stored document that cannot be read builds nothing from a guess.
	require.NoError(t, db.Model(&model.KernelNodeDesiredConfig{}).Where("node_id = ?", 3).Update("config_json", "{not json").Error)
	_, err = DesiredMesh(db, proxy(3))
	require.Error(t, err)
}

// Nodes of a mesh without registrations are not affected at all.
func TestLocalHoldOnlyForRegisteredNodes(t *testing.T) {
	db, cn, _ := legacyEnv(t)
	ctx := context.Background()
	_, err := AddNode(ctx, db, cn.ID, proxy(1), false, now)
	require.NoError(t, err)
	member, err := NodeMember(db, proxy(1))
	require.NoError(t, err)
	got, err := DesiredMesh(db, proxy(1))
	require.NoError(t, err)
	require.Equal(t, string(mustJSON(t, member)), string(mustJSON(t, got)))
	// A node in no region has none.
	got, err = DesiredMesh(db, proxy(4))
	require.NoError(t, err)
	require.Nil(t, got)
}

// Registrations: the name rules, one per node and name, the node must exist.
func TestLocalLegacyRegistrations(t *testing.T) {
	db, _, _ := legacyEnv(t)
	ctx := context.Background()
	row, err := AddLocalLegacy(ctx, db, "proxy-1", "  Old Net ", now)
	require.NoError(t, err)
	require.Equal(t, "  Old Net ", row.Name, "kept as given")
	require.False(t, row.Entered)
	newLegacy(t, db)
	row, err = AddLocalLegacy(ctx, db, "proxy-1", "Old Net ", now)
	require.NoError(t, err)
	require.True(t, row.Entered)
	_, err = AddLocalLegacy(ctx, db, "proxy-1", "Old Net ", now)
	require.ErrorIs(t, err, ErrConflict)
	_, err = AddLocalLegacy(ctx, db, "proxy-2", "Old Net ", now)
	require.NoError(t, err, "the same name on another node")

	for name, input := range map[string]string{
		"empty": "", "too long": strings.Repeat("n", 65), "control": "a\x00b", "newline": "a\nb", "tab": "a\tb", "delete": "a\x7fb",
	} {
		_, err := AddLocalLegacy(ctx, db, "proxy-1", input, now)
		require.ErrorIs(t, err, ErrInvalid, name)
	}
	_, err = AddLocalLegacy(ctx, db, "proxy-1", strings.Repeat("n", 64), now)
	require.NoError(t, err, "64 bytes")
	_, err = AddLocalLegacy(ctx, db, "proxy-1", "名称", now)
	require.NoError(t, err, "bytes, not characters")
	_, err = AddLocalLegacy(ctx, db, "proxy-99", "x", now)
	require.ErrorIs(t, err, ErrNotFound)
	_, err = AddLocalLegacy(ctx, db, "node-1", "x", now)
	require.ErrorIs(t, err, ErrInvalid)
	_, err = AddLocalLegacy(ctx, db, "device-1", "x", now)
	require.ErrorIs(t, err, ErrInvalid)

	rows, err := ListLocalLegacy(ctx, db, "proxy-1")
	require.NoError(t, err)
	require.Len(t, rows, 4)
	require.Equal(t, "  Old Net ", rows[0].Name)
	require.False(t, rows[0].Entered)
	require.True(t, rows[1].Entered)
	_, err = ListLocalLegacy(ctx, db, "proxy-99")
	require.ErrorIs(t, err, ErrNotFound)

	// At most 16 per node.
	for i := 0; i < 16; i++ {
		_, err := AddLocalLegacy(ctx, db, "proxy-4", strings.Repeat("a", i+1), now)
		require.NoError(t, err)
	}
	_, err = AddLocalLegacy(ctx, db, "proxy-4", "one more", now)
	require.ErrorIs(t, err, ErrConflict)

	_, err = RemoveLocalLegacy(ctx, db, "proxy-2", rows[0].ID)
	require.ErrorIs(t, err, ErrNotFound, "another node's registration")
	listed, err := ListLocalLegacy(ctx, db, "proxy-1")
	require.NoError(t, err)
	removed, err := RemoveLocalLegacy(ctx, db, "proxy-1", listed[0].ID)
	require.NoError(t, err)
	require.Equal(t, "  Old Net ", removed.Name)
	_, err = RemoveLocalLegacy(ctx, db, "proxy-1", listed[0].ID)
	require.ErrorIs(t, err, ErrNotFound)
}

// The list says which members are held and why.
func TestLocalHoldInTheList(t *testing.T) {
	db, cn, _ := legacyEnv(t)
	ctx := context.Background()
	_, err := AddNode(ctx, db, cn.ID, proxy(1), false, now)
	require.NoError(t, err)
	_, err = AddNode(ctx, db, cn.ID, proxy(2), false, now)
	require.NoError(t, err)
	held := func() map[string][]string {
		t.Helper()
		regions, err := List(ctx, db)
		require.NoError(t, err)
		answer := map[string][]string{}
		for _, region := range regions {
			for _, member := range region.Members {
				require.NotNil(t, member.HeldForLocalLegacy)
				answer[member.NodeRef] = member.HeldForLocalLegacy
			}
		}
		return answer
	}
	require.Equal(t, map[string][]string{"proxy-1": {}, "proxy-2": {}}, held())
	register(t, db, "proxy-1", "Other")
	register(t, db, "proxy-1", "Third")
	require.Equal(t, map[string][]string{"proxy-1": {"Other", "Third"}, "proxy-2": {}}, held())
	report(t, db, "proxy-1", `{`+keepFeature+`,"networks":[]}`)
	require.Equal(t, map[string][]string{"proxy-1": {}, "proxy-2": {}}, held())
}
