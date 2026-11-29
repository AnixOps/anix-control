package meshregion

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/AnixOps/anix-control/sdk/agentcontrol"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// Delivery set members of a legacy network (migration 0065, spec section
// 15.11.3, PR-B1).

const (
	// lmRunning: the region network and the legacy network run.
	lmRunning = `{"networks":[{"id":"cn","running":true},{"id":"old","running":true}]}`
	// lmRegionOnly: only the region network runs and no legacy network is listed.
	lmRegionOnly = `{"networks":[{"id":"cn","running":true}]}`
	// lmKept: a kept local network of the legacy network's name (with its trailing
	// space) next to the running region network, from an Agent that keeps it.
	lmKept = `{` + keepFeature + `,"networks":[{"id":"cn","running":true},{"id":"legacy-local","name":"Old Net ","running":true,"address":"10.126.0.12/16"}]}`
	// lmReplaced: the local network is gone and the panel item runs.
	lmReplaced = `{` + keepFeature + `,"networks":[{"id":"cn","running":true},{"id":"old","name":"Old Net ","running":true}]}`
)

// lmEnv is the legacy network "old" (10.126.0.0/16, port 11011) with the bridge
// proxy-1 and the nodes proxy-2 and proxy-3 in region cn; proxy-4 is in the
// mesh without being anything of the network.
func lmEnv(t *testing.T) (*gorm.DB, model.MeshLegacyNetwork, model.MeshRegion) {
	t.Helper()
	db, cn, _ := legacyEnv(t)
	ctx := context.Background()
	row := newLegacy(t, db)
	// A refresh a report asked for and the limit holds back must not leave a
	// timer that fires after the test.
	previous := refreshAfter
	refreshAfter = func(time.Duration, func()) {}
	t.Cleanup(func() { refreshAfter = previous })
	for _, id := range []uint32{1, 2, 3, 4} {
		_, err := AddNode(ctx, db, cn.ID, proxy(id), false, now)
		require.NoError(t, err)
	}
	_, err := AddLegacyBridge(ctx, db, row.ID, LegacyBridgeInput{Node: "proxy-1", Address: "10.126.0.5"}, now)
	require.NoError(t, err)
	return db, row, cn
}

func lmAdd(t *testing.T, db *gorm.DB, legacyID uint, ref, address string) model.MeshLegacyMember {
	t.Helper()
	rows, err := AddLegacyMembers(context.Background(), db, legacyID, []LegacyMemberInput{{NodeRef: ref, Address: address}}, now)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	return rows[0]
}

// lmReport stores a report received at the given time.
func lmReport(t *testing.T, db *gorm.DB, ref, payload string, received time.Time) {
	t.Helper()
	require.NoError(t, db.Save(&model.MeshStatus{NodeRef: ref, Payload: payload, ObservedAt: received, ReceivedAt: received}).Error)
}

func lmRow(t *testing.T, db *gorm.DB, legacyID uint, ref string) model.MeshLegacyMember {
	t.Helper()
	var rows []model.MeshLegacyMember
	require.NoError(t, db.Where("legacy_id = ? AND node_ref = ?", legacyID, ref).Find(&rows).Error)
	require.Len(t, rows, 1, ref)
	return rows[0]
}

func lmItems(t *testing.T, db *gorm.DB, ref string) []map[string]any {
	t.Helper()
	node, err := agentcontrol.ParseAgentNode(ref)
	require.NoError(t, err)
	member, err := NodeMember(db, node)
	require.NoError(t, err)
	require.NotNil(t, member)
	return member["networks"].([]map[string]any)
}

// lmLegacyItem answers the legacy item of the node's member, nil for none.
func lmLegacyItem(t *testing.T, db *gorm.DB, ref string) map[string]any {
	t.Helper()
	for _, item := range lmItems(t, db, ref) {
		if item["kind"] == KindLegacy {
			return item
		}
	}
	return nil
}

func lmPeerHosts(item map[string]any) []string {
	var hosts []string
	for _, peer := range item["peers"].([]map[string]any) {
		hosts = append(hosts, fmt.Sprintf("%v:%v", peer["server"], peer["port"]))
	}
	return hosts
}

func lmTold(t *testing.T) func() []string {
	t.Helper()
	var told []string
	cancel := OnChange(func(nodes []agentcontrol.AgentNode) {
		for _, node := range nodes {
			told = append(told, node.String())
		}
	})
	t.Cleanup(cancel)
	return func() []string { out := told; told = nil; return out }
}

func TestLegacyMemberAddConditions(t *testing.T) {
	db, row, _ := lmEnv(t)
	ctx := context.Background()
	add := func(ref, address string) error {
		_, err := AddLegacyMembers(ctx, db, row.ID, []LegacyMemberInput{{NodeRef: ref, Address: address}}, now)
		return err
	}

	// The node is in a region, is no bridge, and the address is a free host
	// address of the network.
	require.ErrorIs(t, add("bad", "10.126.0.7"), ErrInvalid)
	require.ErrorIs(t, add("proxy-9", "10.126.0.7"), ErrInvalid, "a node that is in no region")
	require.ErrorIs(t, add("proxy-1", "10.126.0.7"), ErrConflict, "a bridge of the network")
	for _, address := range []string{"", "x", "10.127.0.7", "10.126.0.0", "10.126.255.255", "fd00::1"} {
		require.ErrorIs(t, add("proxy-2", address), ErrInvalid, address)
	}
	require.ErrorIs(t, add("proxy-2", "10.126.0.5"), ErrConflict, "the address of a bridge")
	require.ErrorIs(t, add("forward-3", "10.126.0.7"), ErrInvalid)
	var count int64
	require.NoError(t, db.Model(&model.MeshLegacyMember{}).Count(&count).Error)
	require.Zero(t, count)

	// The listen port of the network must be free on the node.
	require.NoError(t, db.Create(&model.NodeProtocol{NodeID: 3, Name: "vless-in", Type: model.ProtocolVLESS, Port: 11011, Enable: 1}).Error)
	err := add("proxy-3", "10.126.0.8")
	require.ErrorIs(t, err, ErrInvalid)
	require.Contains(t, err.Error(), "vless-in")
	require.NoError(t, db.Where("node_id = ?", 3).Delete(&model.NodeProtocol{}).Error)

	// Added: active, with its address and time, no phase and no dates.
	member, err := AddLegacyMembers(ctx, db, row.ID, []LegacyMemberInput{{NodeRef: "proxy-2", Address: " 10.126.0.7 "}}, now)
	require.NoError(t, err)
	stored := lmRow(t, db, row.ID, "proxy-2")
	require.Equal(t, member[0].ID, stored.ID)
	require.Equal(t, row.ID, stored.LegacyID)
	require.Equal(t, "10.126.0.7", stored.Address)
	require.Equal(t, MemberActive, stored.State)
	require.Nil(t, stored.Phase)
	require.True(t, stored.AddedAt.Equal(now))
	require.Nil(t, stored.MigrateRequestedAt)
	require.Nil(t, stored.MigratedAt)
	require.ErrorIs(t, add("proxy-2", "10.126.0.9"), ErrConflict, "a member already")
	require.ErrorIs(t, add("proxy-4", "10.126.0.7"), ErrConflict, "the address of another member")

	// Any platform is accepted: a member does not forward.
	lmReport(t, db, "proxy-4", `{"platform":"windows","networks":[]}`, now)
	require.NoError(t, add("proxy-4", "10.126.0.9"))
	views, err := ListLegacyMembers(ctx, db, row.ID)
	require.NoError(t, err)
	require.Len(t, views, 2)
	require.Equal(t, "windows", views[1].Platform)
	require.Equal(t, "cn", views[1].RegionCode)
	_, err = ListLegacyMembers(ctx, db, 999)
	require.ErrorIs(t, err, ErrNotFound)

	// A batch is all or none, has no node twice and is bounded.
	_, err = AddLegacyMembers(ctx, db, row.ID, []LegacyMemberInput{{NodeRef: "proxy-3", Address: "10.126.0.10"}, {NodeRef: "proxy-2", Address: "10.126.0.11"}}, now)
	require.ErrorIs(t, err, ErrConflict)
	require.NoError(t, db.Model(&model.MeshLegacyMember{}).Where("node_ref = ?", "proxy-3").Count(&count).Error)
	require.Zero(t, count, "the first of a failed batch was not kept")
	_, err = AddLegacyMembers(ctx, db, row.ID, []LegacyMemberInput{{NodeRef: "proxy-3", Address: "10.126.0.10"}, {NodeRef: "proxy-3", Address: "10.126.0.11"}}, now)
	require.ErrorIs(t, err, ErrInvalid)
	_, err = AddLegacyMembers(ctx, db, row.ID, nil, now)
	require.ErrorIs(t, err, ErrInvalid)
	_, err = AddLegacyMembers(ctx, db, row.ID, make([]LegacyMemberInput, maxMemberBatch+1), now)
	require.ErrorIs(t, err, ErrInvalid)
	_, err = AddLegacyMembers(ctx, db, 999, []LegacyMemberInput{{NodeRef: "proxy-3", Address: "10.126.0.10"}}, now)
	require.ErrorIs(t, err, ErrNotFound)
}

// A node is a member of the delivery set of at most one legacy network; a
// bridge of one network may be a member of another.
func TestLegacyMemberInOneDeliverySetOnly(t *testing.T) {
	db, row, _ := lmEnv(t)
	ctx := context.Background()
	two := legacyInput()
	two.Code, two.Name, two.CIDR, two.ListenPort, two.Subnets = "two", "Two Net", "10.133.0.0/16", 11022, nil
	other, err := CreateLegacyNetwork(ctx, db, two, now)
	require.NoError(t, err)
	lmAdd(t, db, row.ID, "proxy-2", "10.126.0.7")

	_, err = AddLegacyMembers(ctx, db, other.ID, []LegacyMemberInput{{NodeRef: "proxy-2", Address: "10.133.0.7"}}, now)
	require.ErrorIs(t, err, ErrConflict)
	require.Contains(t, err.Error(), "another legacy network")
	var count int64
	require.NoError(t, db.Model(&model.MeshLegacyMember{}).Where("legacy_id = ?", other.ID).Count(&count).Error)
	require.Zero(t, count)

	// A bridge of the first network is no member of it, and may be one of the other.
	lmAdd(t, db, other.ID, "proxy-1", "10.133.0.5")
	// The migration out of the first network frees the node: it was delivered
	// the item (replacing), then it is migrated.
	lmReport(t, db, "proxy-2", lmRunning, now)
	_, err = MigrateOutLegacyMembers(ctx, db, row.ID, []LegacyMemberInput{{NodeRef: "proxy-2"}}, now)
	require.NoError(t, err)
	// Still migrating out (the report lists the network), the node is in no
	// delivery set already: it can join the other network.
	lmAdd(t, db, other.ID, "proxy-2", "10.133.0.7")
}

func TestLegacyMemberDelivery(t *testing.T) {
	db, row, cn := lmEnv(t)
	ctx := context.Background()
	alertsBefore, err := LegacyNetwork(ctx, db, row.ID, now)
	require.NoError(t, err)
	member := lmAdd(t, db, row.ID, "proxy-2", "10.126.0.7")

	networks := lmItems(t, db, "proxy-2")
	require.Len(t, networks, 2)
	home, item := networks[0], networks[1]
	require.Equal(t, "cn", home["id"])
	// No legacy range is advertised by the region network of a member.
	require.Empty(t, home["subnets"].(map[string]any)["advertise"])
	// The item has the keys of a bridge's item, the member's address and the
	// network's port; it advertises nothing (a member does not forward).
	require.Equal(t, []string{"address", "cipher", "id", "kind", "listen", "name", "peers", "role", "secret", "secure_mode", "subnets"}, legacyKeys(item))
	require.Equal(t, "old", item["id"])
	require.Equal(t, KindLegacy, item["kind"])
	require.Equal(t, member.Address+"/16", item["address"])
	require.Equal(t, []map[string]any{{"transport": "tcp", "port": 11011}, {"transport": "udp", "port": 11011}}, item["listen"])
	require.Equal(t, map[string]any{"accept": []string{}, "advertise": []string{}}, item["subnets"])
	require.Equal(t, legacySecretReference(row), item["secret"])
	require.NotContains(t, fmt.Sprint(item), legacySecret)
	// The registered peer keeps its port; the bridge node is a peer on the
	// network's port.
	require.Equal(t, []string{"old.example.com:11010", "a.example.com:11011"}, lmPeerHosts(item))

	// The bridge's item has the member among its peers, still advertises the
	// regions, and its home network the legacy ranges.
	bridgeItems := lmItems(t, db, "proxy-1")
	require.Equal(t, []string{"10.126.0.0/16", "192.168.50.0/24"}, bridgeItems[0]["subnets"].(map[string]any)["advertise"])
	require.Equal(t, []string{"old.example.com:11010", "b.example.com:11011"}, lmPeerHosts(bridgeItems[1]))
	require.Equal(t, []string{"10.127.0.0/16", "10.150.0.0/16", "10.152.0.0/16"}, bridgeItems[1]["subnets"].(map[string]any)["advertise"])
	// A second member lists the bridge and the first member.
	lmAdd(t, db, row.ID, "proxy-3", "10.126.0.8")
	require.Equal(t, []string{"old.example.com:11010", "a.example.com:11011", "b.example.com:11011"}, lmPeerHosts(lmLegacyItem(t, db, "proxy-3")))
	// A node that is nothing of the network has no item.
	require.Nil(t, lmLegacyItem(t, db, "proxy-4"))

	// A member counts in no bridge figure, even when it reports the network running.
	lmReport(t, db, "proxy-2", lmRunning, now)
	lmReport(t, db, "proxy-3", lmRunning, now)
	view, err := LegacyNetwork(ctx, db, row.ID, now)
	require.NoError(t, err)
	require.Len(t, view.Bridges, 1)
	require.Equal(t, alertsBefore.BridgeAlerts, view.BridgeAlerts)
	for _, entry := range view.BridgesByRegion {
		if entry.RegionID == cn.ID {
			require.Equal(t, LegacyRegionBridges{RegionID: cn.ID, RegionCode: "cn", Total: 1, Online: 0}, entry)
		}
	}

	// The member view lists the network among the ids delivered to the node.
	regions, err := List(ctx, db)
	require.NoError(t, err)
	delivered := map[string][]string{}
	for _, region := range regions {
		for _, view := range region.Members {
			if view.Home {
				delivered[view.NodeRef] = view.DeliveredIDs
			}
		}
	}
	require.Equal(t, []string{"cn", "old"}, delivered["proxy-2"])
	require.Equal(t, []string{"cn"}, delivered["proxy-4"])

	// A network key that cannot be opened holds the member's configuration like
	// a bridge's: nothing is dropped.
	require.NoError(t, db.Model(&model.MeshLegacyNetwork{}).Where("id = ?", row.ID).Update("secret_sealed", "damaged").Error)
	node, err := agentcontrol.ParseAgentNode("proxy-2")
	require.NoError(t, err)
	held, err := NodeMember(db, node)
	require.ErrorIs(t, err, ErrConfigHeld)
	require.Nil(t, held)
	regions, err = List(ctx, db)
	require.NoError(t, err)
	heldBy := map[string]bool{}
	for _, region := range regions {
		for _, view := range region.Members {
			heldBy[view.NodeRef] = contains(view.Warnings, WarningMeshConfigHeld)
		}
	}
	require.True(t, heldBy["proxy-2"])
	require.False(t, heldBy["proxy-4"])
}

func TestLegacyMemberMigrateOut(t *testing.T) {
	db, row, _ := lmEnv(t)
	ctx := context.Background()
	lmAdd(t, db, row.ID, "proxy-2", "10.126.0.7")
	lmAdd(t, db, row.ID, "proxy-3", "10.126.0.8")
	migrate := func(at time.Time, refs ...string) ([]LegacyMigrateResult, error) {
		inputs := make([]LegacyMemberInput, 0, len(refs))
		for _, ref := range refs {
			inputs = append(inputs, LegacyMemberInput{NodeRef: ref})
		}
		return MigrateOutLegacyMembers(ctx, db, row.ID, inputs, at)
	}

	// A bridge is handled when the network is decommissioned, even when
	// everything else is in order.
	lmReport(t, db, "proxy-1", lmRunning, now)
	_, err := migrate(now, "proxy-1")
	require.ErrorIs(t, err, ErrBridgeCannotMigrate)

	// The region network of the node must be running in a fresh report.
	_, err = migrate(now, "proxy-2")
	require.ErrorIs(t, err, ErrMigrateRegionNotRunning, "no report")
	lmReport(t, db, "proxy-2", `{"networks":[{"id":"old","running":true}]}`, now)
	_, err = migrate(now, "proxy-2")
	require.ErrorIs(t, err, ErrMigrateRegionNotRunning, "the legacy network runs, the region network is not listed")
	lmReport(t, db, "proxy-2", `{"networks":[{"id":"cn","running":false},{"id":"old","running":true}]}`, now)
	_, err = migrate(now, "proxy-2")
	require.ErrorIs(t, err, ErrMigrateRegionNotRunning, "the region network does not run")
	lmReport(t, db, "proxy-2", lmRunning, now.Add(-statusFresh-time.Second))
	_, err = migrate(now, "proxy-2")
	require.ErrorIs(t, err, ErrMigrateRegionNotRunning, "a stale report")
	require.Equal(t, MemberActive, lmRow(t, db, row.ID, "proxy-2").State)
	require.NotNil(t, lmLegacyItem(t, db, "proxy-2"))

	// A node that is no member is not found; nothing of a failed batch is kept.
	lmReport(t, db, "proxy-2", lmRunning, now)
	lmReport(t, db, "proxy-3", lmRunning, now)
	lmReport(t, db, "proxy-4", lmRunning, now)
	_, err = migrate(now, "proxy-2", "proxy-4")
	require.ErrorIs(t, err, ErrNotFound)
	require.Equal(t, MemberActive, lmRow(t, db, row.ID, "proxy-2").State)

	// Migrating out: the state, the time, and the item is gone from the next
	// build of the node and from its peers' items; every member is told.
	told := lmTold(t)
	at := now.Add(time.Minute)
	lmReport(t, db, "proxy-2", lmRunning, at)
	results, err := migrate(at, "proxy-2")
	require.NoError(t, err)
	require.Len(t, results, 1)
	require.False(t, results[0].Replacing)
	require.False(t, results[0].Added)
	stored := lmRow(t, db, row.ID, "proxy-2")
	require.Equal(t, MemberMigratingOut, stored.State)
	require.Nil(t, stored.Phase)
	require.NotNil(t, stored.MigrateRequestedAt)
	require.True(t, stored.MigrateRequestedAt.Equal(at))
	require.Nil(t, stored.MigratedAt)
	require.Nil(t, lmLegacyItem(t, db, "proxy-2"))
	require.Len(t, lmItems(t, db, "proxy-2"), 1)
	require.Equal(t, []string{"old.example.com:11010", "a.example.com:11011"}, lmPeerHosts(lmLegacyItem(t, db, "proxy-3")))
	require.Equal(t, []string{"old.example.com:11010", "c.example.com:11011"}, lmPeerHosts(lmLegacyItem(t, db, "proxy-1")), "the bridge no longer points to the node")
	require.Subset(t, told(), []string{"proxy-1", "proxy-2", "proxy-3"})
	views, err := ListLegacyMembers(ctx, db, row.ID)
	require.NoError(t, err)
	require.True(t, views[0].Reported, "its report still lists the network")

	// Asking again changes nothing.
	again, err := migrate(at.Add(time.Minute), "proxy-2")
	require.NoError(t, err)
	require.True(t, again[0].Member.MigrateRequestedAt.Equal(at))

	// It stays migrating out while its reports list the network, and an
	// active member is not touched by a report without it.
	require.NoError(t, RecordStatus(ctx, db, proxy(2), []byte(lmRunning), at.Add(time.Minute), at.Add(time.Minute)))
	require.Equal(t, MemberMigratingOut, lmRow(t, db, row.ID, "proxy-2").State)
	require.NoError(t, RecordStatus(ctx, db, proxy(3), []byte(lmRegionOnly), at.Add(time.Minute), at.Add(time.Minute)))
	require.Equal(t, MemberActive, lmRow(t, db, row.ID, "proxy-3").State)
	require.NotNil(t, lmLegacyItem(t, db, "proxy-3"))

	// Once its report no longer lists the network (by code, or by the name of a
	// local network), it is migrated.
	local := `{"networks":[{"id":"cn","running":true},{"id":"legacy-local","name":"Old Net ","running":true}]}`
	require.NoError(t, RecordStatus(ctx, db, proxy(2), []byte(local), at.Add(2*time.Minute), at.Add(2*time.Minute)))
	require.Equal(t, MemberMigratingOut, lmRow(t, db, row.ID, "proxy-2").State, "a local network of the name still lists it")
	done := at.Add(3 * time.Minute)
	require.NoError(t, RecordStatus(ctx, db, proxy(2), []byte(lmRegionOnly), done, done))
	stored = lmRow(t, db, row.ID, "proxy-2")
	require.Equal(t, MemberMigrated, stored.State)
	require.NotNil(t, stored.MigratedAt)
	require.True(t, stored.MigratedAt.Equal(done))
	views, err = ListLegacyMembers(ctx, db, row.ID)
	require.NoError(t, err)
	require.Equal(t, MemberMigrated, views[0].State)
	require.False(t, views[0].Reported)

	// A migrated node cannot be migrated again; it can be put back.
	lmReport(t, db, "proxy-2", lmRunning, done)
	_, err = migrate(done, "proxy-2")
	require.ErrorIs(t, err, ErrConflict)
	back := lmAdd(t, db, row.ID, "proxy-2", "10.126.0.20")
	require.Equal(t, MemberActive, back.State)
	require.Nil(t, back.MigratedAt)
	require.Equal(t, "10.126.0.20/16", lmLegacyItem(t, db, "proxy-2")["address"])
}

// A node that keeps a local network of the legacy network's name: the panel
// item is delivered first and withdrawn once the local one is gone.
func TestLegacyMemberReplaceThenMigrate(t *testing.T) {
	db, row, _ := lmEnv(t)
	ctx := context.Background()
	migrate := func(address string, refs ...string) ([]LegacyMigrateResult, error) {
		inputs := make([]LegacyMemberInput, 0, len(refs))
		for _, ref := range refs {
			inputs = append(inputs, LegacyMemberInput{NodeRef: ref, Address: address})
		}
		return MigrateOutLegacyMembers(ctx, db, row.ID, inputs, now)
	}

	// Without mesh_legacy_keep the panel item cannot replace the local one.
	lmReport(t, db, "proxy-2", `{`+probeOnly+`,"networks":[{"id":"cn","running":true},{"id":"legacy-local","name":"Old Net ","running":true,"address":"10.126.0.12/16"}]}`, now)
	_, err := migrate("", "proxy-2")
	require.ErrorIs(t, err, ErrMigrateNeedsKeep)
	var count int64
	require.NoError(t, db.Model(&model.MeshLegacyMember{}).Count(&count).Error)
	require.Zero(t, count, "nothing is added")

	// A local network of another name is no replacement: the node is no member.
	lmReport(t, db, "proxy-2", `{`+keepFeature+`,"networks":[{"id":"cn","running":true},{"id":"legacy-local","name":"Other","running":true}]}`, now)
	_, err = migrate("", "proxy-2")
	require.ErrorIs(t, err, ErrNotFound)

	// The name of several legacy networks cannot be replaced.
	require.NoError(t, db.Exec("DROP INDEX idx_v5_mesh_legacy_network_name").Error)
	require.NoError(t, db.Create(&model.MeshLegacyNetwork{Code: "dup", Name: row.Name, SecretSealed: row.SecretSealed, Cipher: "aes-gcm", CIDR: "10.133.0.0/16",
		ListenPort: 11022, CreatedAt: now, UpdatedAt: now}).Error)
	lmReport(t, db, "proxy-2", lmKept, now)
	_, err = migrate("", "proxy-2")
	require.ErrorIs(t, err, ErrMigrateNameAmbiguous)
	require.NoError(t, db.Where("code = ?", "dup").Delete(&model.MeshLegacyNetwork{}).Error)

	// With it: the node is put in the delivery set at the address the local
	// network reports, migrating out in the replacing phase, and gets the item.
	told := lmTold(t)
	results, err := migrate("", "proxy-2")
	require.NoError(t, err)
	require.True(t, results[0].Replacing)
	require.True(t, results[0].Added)
	stored := lmRow(t, db, row.ID, "proxy-2")
	require.Equal(t, MemberMigratingOut, stored.State)
	require.NotNil(t, stored.Phase)
	require.Equal(t, PhaseReplacing, *stored.Phase)
	require.Equal(t, "10.126.0.12", stored.Address)
	require.NotNil(t, stored.MigrateRequestedAt)
	item := lmLegacyItem(t, db, "proxy-2")
	require.NotNil(t, item, "the item is delivered while it replaces the local one")
	require.Equal(t, "10.126.0.12/16", item["address"])
	require.Contains(t, told(), "proxy-1")
	// The bridge points to it.
	require.Contains(t, lmPeerHosts(lmLegacyItem(t, db, "proxy-1")), "b.example.com:11011")
	// Asking again changes nothing.
	again, err := migrate("", "proxy-2")
	require.NoError(t, err)
	require.True(t, again[0].Replacing)

	// While the report lists the local network, or the panel item does not run
	// yet, the item stays.
	at := now.Add(time.Minute)
	require.NoError(t, RecordStatus(ctx, db, proxy(2), []byte(lmKept), at, at))
	require.NotNil(t, lmLegacyItem(t, db, "proxy-2"))
	at = at.Add(time.Minute)
	notRunning := `{` + keepFeature + `,"networks":[{"id":"cn","running":true},{"id":"old","name":"Old Net ","running":false}]}`
	require.NoError(t, RecordStatus(ctx, db, proxy(2), []byte(notRunning), at, at))
	require.NotNil(t, lmLegacyItem(t, db, "proxy-2"))
	require.NotNil(t, lmRow(t, db, row.ID, "proxy-2").Phase)

	// The local network is gone and the panel item runs: withdrawn, and the
	// peers follow.
	told()
	at = at.Add(time.Minute)
	require.NoError(t, RecordStatus(ctx, db, proxy(2), []byte(lmReplaced), at, at))
	stored = lmRow(t, db, row.ID, "proxy-2")
	require.Equal(t, MemberMigratingOut, stored.State)
	require.Nil(t, stored.Phase)
	require.Nil(t, lmLegacyItem(t, db, "proxy-2"))
	require.NotContains(t, lmPeerHosts(lmLegacyItem(t, db, "proxy-1")), "b.example.com:11011")
	require.Contains(t, told(), "proxy-1")
	// And it is migrated once its report no longer lists the network.
	at = at.Add(time.Minute)
	require.NoError(t, RecordStatus(ctx, db, proxy(2), []byte(lmReplaced), at, at))
	require.Equal(t, MemberMigratingOut, lmRow(t, db, row.ID, "proxy-2").State)
	at = at.Add(time.Minute)
	require.NoError(t, RecordStatus(ctx, db, proxy(2), []byte(`{`+keepFeature+`,"networks":[{"id":"cn","running":true}]}`), at, at))
	require.Equal(t, MemberMigrated, lmRow(t, db, row.ID, "proxy-2").State)

	// A member that is active already, with a local network of the name:
	// the same flow without adding it, at the address it has.
	lmAdd(t, db, row.ID, "proxy-3", "10.126.0.8")
	lmReport(t, db, "proxy-3", lmKept, at)
	results, err = MigrateOutLegacyMembers(ctx, db, row.ID, []LegacyMemberInput{{NodeRef: "proxy-3"}}, at)
	require.NoError(t, err)
	require.True(t, results[0].Replacing)
	require.False(t, results[0].Added)
	require.Equal(t, "10.126.0.8", lmRow(t, db, row.ID, "proxy-3").Address)
	require.NotNil(t, lmLegacyItem(t, db, "proxy-3"))
}

// Regression: nothing but migrating out takes a delivered item from a node.
func TestLegacyMemberItemIsOnlyWithdrawnByMigratingOut(t *testing.T) {
	db, row, _ := lmEnv(t)
	ctx := context.Background()
	lmAdd(t, db, row.ID, "proxy-2", "10.126.0.7")
	delivered := func(what string) {
		t.Helper()
		item := lmLegacyItem(t, db, "proxy-2")
		require.NotNil(t, item, what)
		require.Equal(t, "10.126.0.7/16", item["address"], what)
		require.Equal(t, MemberActive, lmRow(t, db, row.ID, "proxy-2").State, what)
	}
	at := now
	record := func(payload string) {
		t.Helper()
		at = at.Add(time.Minute)
		require.NoError(t, RecordStatus(ctx, db, proxy(2), []byte(payload), at, at))
	}

	// Reports of every kind: another system, no network, the network not
	// running, a local network, the Agent without mesh_legacy_keep.
	record(`{"platform":"windows","networks":[{"id":"cn","running":true}]}`)
	delivered("a report from another system")
	record(`{"networks":[]}`)
	delivered("a report without networks")
	record(`{"networks":[{"id":"cn","running":true},{"id":"old","running":false}]}`)
	delivered("the network not running")
	record(lmKept)
	delivered("a local network of the name")
	record(`{` + probeOnly + `,"networks":[{"id":"cn","running":true}]}`)
	delivered("an Agent without mesh_legacy_keep")
	record(lmRunning)
	delivered("the network running")
	// A registered local network no legacy network has: the hold keeps the
	// stored configuration (DesiredMesh), and the builder still builds the item.
	_, err := AddLocalLegacy(ctx, db, "proxy-2", "Elsewhere", now)
	require.NoError(t, err)
	delivered("a hold")
	// The platform recorded when the node joined changes.
	require.NoError(t, db.Model(&model.Node{}).Where("id = ?", 2).Update("server_os", "windows/amd64").Error)
	delivered("another recorded platform")

	// The network's settings: a new port (also when something else listens on
	// it, which is only warned about).
	input := legacyInput()
	input.ListenPort = 11033
	require.NoError(t, db.Create(&model.NodeProtocol{NodeID: 2, Name: "vless-in", Type: model.ProtocolVLESS, Port: 11033, Enable: 1}).Error)
	_, err = UpdateLegacyNetwork(ctx, db, row.ID, input, now)
	require.ErrorIs(t, err, ErrInvalid, "a port that something else listens on is refused")
	input.ListenPort = 11044
	_, err = UpdateLegacyNetwork(ctx, db, row.ID, input, now)
	require.NoError(t, err)
	delivered("a new listen port")
	require.Equal(t, []map[string]any{{"transport": "tcp", "port": 11044}, {"transport": "udp", "port": 11044}}, lmLegacyItem(t, db, "proxy-2")["listen"])
	require.NoError(t, db.Model(&model.NodeProtocol{}).Where("node_id = ?", 2).Update("port", 11044).Error)
	view, err := LegacyNetwork(ctx, db, row.ID, now)
	require.NoError(t, err)
	require.Contains(t, view.Warnings, WarningLegacyPortConflict)
	require.Equal(t, []LegacyPortConflict{{NodeRef: "proxy-2", Port: 11044, Use: fmt.Sprintf("the inbound protocol %q (%s)", "vless-in", model.ProtocolVLESS)}}, view.PortConflicts)
	delivered("a port conflict")
	// A range that would leave the member's address outside is refused.
	input.CIDR = "10.126.1.0/24"
	_, err = UpdateLegacyNetwork(ctx, db, row.ID, input, now)
	require.ErrorIs(t, err, ErrConflict)

	// The node cannot leave its region or the mesh, the network cannot be
	// deleted, and the node cannot be made a bridge of it.
	home, err := homeOf(db, "proxy-2")
	require.NoError(t, err)
	require.ErrorIs(t, RemoveNode(ctx, db, home.ID), ErrConflict)
	var eu model.MeshRegion
	require.NoError(t, db.Where("code = ?", "eu").First(&eu).Error)
	_, err = UpdateMember(ctx, db, home.ID, eu.ID, false, nil, now)
	require.ErrorIs(t, err, ErrConflict)
	require.ErrorIs(t, DeleteLegacyNetwork(ctx, db, row.ID), ErrDeleteNotDecommissioned)
	require.NoError(t, db.Where("node_id = ?", 2).Delete(&model.NodeProtocol{}).Error)
	require.NoError(t, db.Model(&model.Node{}).Where("id = ?", 2).Update("server_os", "linux/amd64").Error)
	_, err = AddLegacyBridge(ctx, db, row.ID, LegacyBridgeInput{Node: "proxy-2", Address: "10.126.0.30"}, now)
	require.ErrorIs(t, err, ErrConflict)
	delivered("the attempts to remove it")

	// Only migrating out takes it.
	record(lmRunning)
	_, err = MigrateOutLegacyMembers(ctx, db, row.ID, []LegacyMemberInput{{NodeRef: "proxy-2"}}, at)
	require.NoError(t, err)
	require.Nil(t, lmLegacyItem(t, db, "proxy-2"))
}

// The refresh of every member that a report asks for is limited per node: a
// hold that flips back and forth in a window is one refresh, and the last
// state is not lost.
func TestReportRefreshIsLimited(t *testing.T) {
	const (
		held = `{` + probeOnly + `,"networks":[{"id":"cn","running":true}]}`
		kept = `{` + keepFeature + `,"networks":[{"id":"cn","running":true}]}`
	)
	db, cn, _ := legacyEnv(t)
	ctx := context.Background()
	for _, id := range []uint32{1, 2} {
		_, err := AddNode(ctx, db, cn.ID, proxy(id), false, now)
		require.NoError(t, err)
	}
	register(t, db, "proxy-1", "Other")

	clock := now
	var timers []func()
	var waits []time.Duration
	previousClock, previousAfter := refreshClock, refreshAfter
	refreshClock = func() time.Time { return clock }
	refreshAfter = func(wait time.Duration, run func()) { waits = append(waits, wait); timers = append(timers, run) }
	t.Cleanup(func() { refreshClock, refreshAfter = previousClock, previousAfter })

	reportAt := now
	record := func(payload string) {
		t.Helper()
		reportAt = reportAt.Add(time.Minute)
		require.NoError(t, RecordStatus(ctx, db, proxy(1), []byte(payload), reportAt, reportAt))
	}
	record(held)
	var refreshes int
	cancel := OnChange(func(nodes []agentcontrol.AgentNode) {
		for _, node := range nodes {
			if node.String() == "proxy-2" {
				refreshes++
			}
		}
	})
	t.Cleanup(cancel)
	// Forget what the first report did.
	timers, waits, refreshes = nil, nil, 0
	clock = clock.Add(time.Hour)

	// The first flip in a window refreshes at once; the flips back and forth
	// that follow in it ask for one more, at its end.
	record(kept)
	require.Equal(t, 1, refreshes)
	for i, payload := range []string{held, kept, held, kept, held} {
		clock = clock.Add(2 * time.Second)
		record(payload)
		require.Equal(t, 1, refreshes, "flip %d", i)
	}
	require.Len(t, timers, 1, "one refresh waits for the end of the window")
	require.Equal(t, reportRefreshWindow-2*time.Second, waits[0])
	clock = clock.Add(waits[0])
	timers[0]()
	require.Equal(t, 2, refreshes, "at most two refreshes for the whole burst")

	// A flip after a quiet window refreshes at once again.
	clock = clock.Add(reportRefreshWindow)
	record(kept)
	require.Equal(t, 3, refreshes)
	require.Len(t, timers, 1)

	// A change an administrator makes is not limited.
	for _, id := range []uint32{3, 4} {
		_, err := AddNode(ctx, db, cn.ID, proxy(id), false, now)
		require.NoError(t, err)
	}
	require.Equal(t, 5, refreshes)
}

// Reports of other nodes do not share the window.
func TestReportRefreshWindowIsPerNode(t *testing.T) {
	db, _, _ := legacyEnv(t)
	clock := now
	var timers int
	previousClock, previousAfter := refreshClock, refreshAfter
	refreshClock = func() time.Time { return clock }
	refreshAfter = func(time.Duration, func()) { timers++ }
	t.Cleanup(func() { refreshClock, refreshAfter = previousClock, previousAfter })
	ctx := context.Background()
	// The mesh has no member, so a refresh tells nobody; the timers the limit
	// asks for are what is checked.
	require.NoError(t, reportRefresh(ctx, db, "proxy-1"))
	require.NoError(t, reportRefresh(ctx, db, "proxy-2"))
	require.Zero(t, timers)
	require.NoError(t, reportRefresh(ctx, db, "proxy-1"))
	require.NoError(t, reportRefresh(ctx, db, "proxy-1"))
	require.Equal(t, 1, timers, "the second node did not wait, the first waits once")
}
