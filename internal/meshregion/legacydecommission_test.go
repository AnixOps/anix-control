package meshregion

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// The membership record, the migration progress, the decommissioning and the
// fixes of the audit of PR-B1 (migration 0066, spec section 15.11.3 items 4 and 5).

// ldItem is a report of a node whose region network and legacy network "old"
// run, the legacy item with the given address and peers.
func ldItem(address string, peers ...string) string {
	list := make([]string, 0, len(peers))
	for _, peer := range peers {
		list = append(list, fmt.Sprintf(`{"address":%q}`, peer))
	}
	return fmt.Sprintf(`{"networks":[{"id":"cn","running":true},{"id":"old","running":true,"address":%q,"peers":[%s]}]}`, address, strings.Join(list, ","))
}

func ldRecord(t *testing.T, db *gorm.DB, node uint32, payload string, at time.Time) {
	t.Helper()
	require.NoError(t, RecordStatus(context.Background(), db, proxy(node), []byte(payload), at, at))
}

func ldSeen(t *testing.T, db *gorm.DB, id uint) map[string]model.MeshLegacySeen {
	t.Helper()
	var rows []model.MeshLegacySeen
	require.NoError(t, db.Where("legacy_id = ?", id).Find(&rows).Error)
	answer := map[string]model.MeshLegacySeen{}
	for _, row := range rows {
		answer[row.Address] = row
	}
	return answer
}

func ldNet(t *testing.T, db *gorm.DB, id uint) model.MeshLegacyNetwork {
	t.Helper()
	var row model.MeshLegacyNetwork
	require.NoError(t, db.First(&row, id).Error)
	return row
}

func ldItemOf(progress LegacyProgress, address string) LegacyProgressItem {
	for _, item := range progress.Still.Items {
		if item.Address == address {
			return item
		}
	}
	return LegacyProgressItem{}
}

func ldMet(view LegacyDecommissionView, code string) bool {
	for _, condition := range view.Conditions {
		if condition.Code == code {
			return condition.Met
		}
	}
	return false
}

func ldAddress(t *testing.T, db *gorm.DB, id uint, ref string) string {
	t.Helper()
	return lmRow(t, db, id, ref).Address
}

// The three sources write the record; an address is kept once, its node is
// filled in when it becomes known, a row is written at most every 5 minutes
// and a row not seen for 30 days is deleted.
func TestLegacySeenRecord(t *testing.T) {
	db, row, _ := lmEnv(t)
	ctx := context.Background()
	lmAdd(t, db, row.ID, "proxy-2", "10.126.0.7")
	t0 := now

	// A bridge reports its own address and the peers it reaches (report and
	// bridge_peers); an address outside the range is not recorded.
	ldRecord(t, db, 1, ldItem("10.126.0.5/16", "10.126.0.30", "10.126.0.7", "10.126.0.40", "8.8.8.8"), t0)
	seen := ldSeen(t, db, row.ID)
	require.Len(t, seen, 4)
	require.Equal(t, SeenReport, seen["10.126.0.5"].Source)
	require.Equal(t, "proxy-1", *seen["10.126.0.5"].NodeRef)
	require.Equal(t, SeenBridgePeers, seen["10.126.0.30"].Source)
	require.Nil(t, seen["10.126.0.30"].NodeRef, "a node of the previous implementation")
	require.NotNil(t, seen["10.126.0.7"].NodeRef)
	require.Equal(t, "proxy-2", *seen["10.126.0.7"].NodeRef, "the address of a member row is a node of ours")

	// The node of an address that becomes known is filled in; the source stays.
	ldRecord(t, db, 3, ldItem("10.126.0.40/16"), t0.Add(time.Minute))
	seen = ldSeen(t, db, row.ID)
	require.Len(t, seen, 4, "an address is recorded once")
	require.Equal(t, "proxy-3", *seen["10.126.0.40"].NodeRef)
	require.Equal(t, SeenBridgePeers, seen["10.126.0.40"].Source)

	// A row that was written less than 5 minutes ago is not written again.
	ldRecord(t, db, 1, ldItem("10.126.0.5/16", "10.126.0.30"), t0.Add(2*time.Minute))
	require.True(t, ldSeen(t, db, row.ID)["10.126.0.30"].LastSeenAt.Equal(t0))
	ldRecord(t, db, 1, ldItem("10.126.0.5/16", "10.126.0.30"), t0.Add(6*time.Minute))
	require.True(t, ldSeen(t, db, row.ID)["10.126.0.30"].LastSeenAt.Equal(t0.Add(6*time.Minute)))

	// A kept local network with the name of the network is the third source,
	// one with another name is not recorded; a peer is recorded only from a
	// bridge's running item.
	local := `{"networks":[{"id":"cn","running":true},{"id":"legacy-local","name":"Old Net ","running":true,"address":"10.126.0.50/16"},{"id":"legacy-local-1","name":"Other","running":true,"address":"10.126.0.60/16"}]}`
	ldRecord(t, db, 4, local, t0.Add(7*time.Minute))
	seen = ldSeen(t, db, row.ID)
	require.Equal(t, SeenLocal, seen["10.126.0.50"].Source)
	require.Equal(t, "proxy-4", *seen["10.126.0.50"].NodeRef)
	require.NotContains(t, seen, "10.126.0.60")
	ldRecord(t, db, 3, ldItem("10.126.0.41/16", "10.126.0.99"), t0.Add(7*time.Minute))
	require.NotContains(t, ldSeen(t, db, row.ID), "10.126.0.99", "a member's peers are not recorded")

	// 30 days: a row not seen for longer is ignored and deleted by the next write.
	require.NoError(t, db.Create(&model.MeshLegacySeen{LegacyID: row.ID, Address: "10.126.0.99", Source: SeenReport,
		FirstSeenAt: t0.Add(-40 * 24 * time.Hour), LastSeenAt: t0.Add(-31 * 24 * time.Hour)}).Error)
	progress, err := LegacyProgressOf(ctx, db, row.ID, t0.Add(8*time.Minute))
	require.NoError(t, err)
	require.Equal(t, LegacyProgressItem{}, ldItemOf(progress, "10.126.0.99"))
	ldRecord(t, db, 1, ldItem("10.126.0.5/16", "10.126.0.30", "10.126.0.42"), t0.Add(12*time.Minute))
	require.NotContains(t, ldSeen(t, db, row.ID), "10.126.0.99")
	require.Contains(t, ldSeen(t, db, row.ID), "10.126.0.42")
}

// The figures of the progress: migrated, still (online and offline, with the
// flags), the total, the bridges on their own, the kept local networks that are
// not entered, and a node that counts in one legacy network only.
func TestLegacyProgress(t *testing.T) {
	db, row, _ := lmEnv(t)
	ctx := context.Background()
	lmAdd(t, db, row.ID, "proxy-2", "10.126.0.7")
	lmAdd(t, db, row.ID, "proxy-3", "10.126.0.8")
	lmAdd(t, db, row.ID, "proxy-4", "10.126.0.9")
	t0 := now
	ldRecord(t, db, 2, `{"networks":[{"id":"cn","running":true},{"id":"old","running":true,"address":"10.126.0.7/16"},{"id":"legacy-local","name":"Old Net ","running":true,"address":"10.126.0.7/16"}]}`, t0)
	ldRecord(t, db, 3, ldItem("10.126.0.8/16"), t0)
	ldRecord(t, db, 4, ldItem("10.126.0.9/16"), t0)
	_, err := MigrateOutLegacyMembers(ctx, db, row.ID, []LegacyMemberInput{{NodeRef: "proxy-3"}, {NodeRef: "proxy-4"}}, t0)
	require.NoError(t, err)
	ldRecord(t, db, 3, lmRegionOnly, t0.Add(time.Minute))
	require.Equal(t, MemberMigrated, lmRow(t, db, row.ID, "proxy-3").State)
	ldRecord(t, db, 1, ldItem("10.126.0.5/16", "10.126.0.30", "10.126.0.7"), t0.Add(time.Minute))

	at := t0.Add(2 * time.Minute)
	progress, err := LegacyProgressOf(ctx, db, row.ID, at)
	require.NoError(t, err)
	require.Equal(t, 1, progress.Bridges, "the bridge is shown on its own")
	require.Equal(t, 1, progress.Migrated, "proxy-3 migrated out and its report no longer lists the network")
	require.Equal(t, 3, progress.Still.Online)
	require.Zero(t, progress.Still.Offline)
	require.Equal(t, 4, progress.Total)
	require.Zero(t, progress.LocalUnlisted)
	require.False(t, progress.Incomplete)
	require.Equal(t, LegacyProgressItem{}, ldItemOf(progress, "10.126.0.5"), "a bridge address is in no figure")
	require.Equal(t, LegacyProgressItem{}, ldItemOf(progress, "10.126.0.8"), "a migrated address is not still")
	home := ldItemOf(progress, "10.126.0.7")
	require.Equal(t, "proxy-2", home.NodeRef)
	require.Equal(t, "b", home.NodeName)
	require.True(t, home.Online)
	require.True(t, home.Local, "its report lists a kept local network of the name")
	require.False(t, home.MigratingOut)
	out := ldItemOf(progress, "10.126.0.9")
	require.True(t, out.MigratingOut, "migrating out while its report still lists the network")
	require.True(t, out.Online)
	original := ldItemOf(progress, "10.126.0.30")
	require.Empty(t, original.NodeRef, "a node of the previous implementation has no node of ours")
	require.True(t, original.Online)

	// Nothing reports any more: the addresses are offline, the migrated one stays.
	later, err := LegacyProgressOf(ctx, db, row.ID, t0.Add(20*time.Minute))
	require.NoError(t, err)
	require.Zero(t, later.Still.Online)
	require.Equal(t, 3, later.Still.Offline)
	require.Equal(t, 1, later.Migrated)
	require.Equal(t, 4, later.Total)

	// A kept local network without a name, or with a name no legacy network has,
	// makes the statistics incomplete; one with the name of a legacy network does not.
	lmReport(t, db, "forward-9", `{"networks":[{"id":"legacy-local","name":"Unknown","running":true}]}`, at)
	lmReport(t, db, "forward-8", `{"networks":[{"id":"legacy-local-2","running":true}]}`, at)
	lmReport(t, db, "forward-7", `{"networks":[{"id":"legacy-local","name":"Old Net ","running":true}]}`, at)
	progress, err = LegacyProgressOf(ctx, db, row.ID, at)
	require.NoError(t, err)
	require.Equal(t, 2, progress.LocalUnlisted)
	require.True(t, progress.Incomplete)

	// A node counts in one legacy network only: proxy-4 is a member of "old", so
	// its address in another network is not counted there.
	other := legacyInput()
	other.Code, other.Name, other.CIDR, other.Subnets, other.Peers, other.ListenPort = "oth", "Other", "10.133.0.0/16", nil, nil, 11022
	created, err := CreateLegacyNetwork(ctx, db, other, now)
	require.NoError(t, err)
	ldRecord(t, db, 4, `{"networks":[{"id":"cn","running":true},{"id":"old","running":true,"address":"10.126.0.9/16"},{"id":"oth","running":true,"address":"10.133.0.9/16"}]}`, at)
	count, err := LegacyProgressOf(ctx, db, created.ID, at)
	require.NoError(t, err)
	require.Empty(t, count.Still.Items)
	require.Zero(t, count.Total)
}

// The decommission conditions are kept by the time they began to hold: a break
// clears it, a gap longer than a report's freshness is a missed report, and the
// network can be decommissioned 24 hours after.
func TestLegacyReadiness(t *testing.T) {
	ctx := context.Background()
	t.Run("the 24 hour boundary", func(t *testing.T) {
		db, row, _ := lmEnv(t)
		b := now
		ldRecord(t, db, 1, lmRunning, b)
		require.NotNil(t, ldNet(t, db, row.ID).ReadySince)
		require.True(t, ldNet(t, db, row.ID).ReadySince.Equal(b), "the report of the only bridge starts the time")
		view, err := LegacyDecommissionOf(ctx, db, row.ID, b.Add(time.Minute))
		require.NoError(t, err)
		require.True(t, view.Met)
		require.False(t, view.Ready)
		for _, code := range []string{ReadyBridgesPresent, ReadyBridgesReporting, ReadyNoMembersRemaining, ReadyStatisticsComplete} {
			require.True(t, ldMet(view, code), code)
		}

		before := b.Add(24*time.Hour - time.Second)
		require.NoError(t, db.Model(&model.MeshLegacyNetwork{}).Where("id = ?", row.ID).UpdateColumns(map[string]any{"ready_checked_at": before.Add(-time.Minute)}).Error)
		lmReport(t, db, "proxy-1", lmRunning, before.Add(-30*time.Second))
		view, err = LegacyDecommissionOf(ctx, db, row.ID, before)
		require.NoError(t, err)
		require.True(t, view.ReadySince.Equal(b))
		require.False(t, view.Ready, "one second short of 24 hours")
		view, err = LegacyDecommissionOf(ctx, db, row.ID, b.Add(24*time.Hour))
		require.NoError(t, err)
		require.True(t, view.Ready)
		require.True(t, view.ReadyAt.Equal(b.Add(24*time.Hour)))
	})
	t.Run("a missed report starts again", func(t *testing.T) {
		db, row, _ := lmEnv(t)
		b := now
		ldRecord(t, db, 1, lmRunning, b)
		later := b.Add(30 * time.Hour)
		lmReport(t, db, "proxy-1", lmRunning, later.Add(-10*time.Second))
		view, err := LegacyDecommissionOf(ctx, db, row.ID, later)
		require.NoError(t, err)
		require.True(t, view.Met)
		require.True(t, view.ReadySince.Equal(later), "nothing was evaluated for longer than a report stays fresh")
		require.False(t, view.Ready)
	})
	t.Run("an address still in the network", func(t *testing.T) {
		db, row, _ := lmEnv(t)
		b := now
		ldRecord(t, db, 1, lmRunning, b)
		lmAdd(t, db, row.ID, "proxy-2", "10.126.0.7")
		view, err := LegacyDecommissionOf(ctx, db, row.ID, b.Add(time.Minute))
		require.NoError(t, err)
		require.False(t, ldMet(view, ReadyNoMembersRemaining), "a member that is not migrated counts, online or not")
		require.Nil(t, view.ReadySince)
		require.False(t, view.Ready)
	})
	t.Run("a bridge that does not report", func(t *testing.T) {
		db, row, _ := lmEnv(t)
		b := now
		lmReport(t, db, "proxy-1", lmRunning, b.Add(-10*time.Minute))
		view, err := LegacyDecommissionOf(ctx, db, row.ID, b)
		require.NoError(t, err)
		require.False(t, ldMet(view, ReadyBridgesReporting))
		require.Nil(t, view.ReadySince)
	})
	t.Run("incomplete statistics", func(t *testing.T) {
		db, row, _ := lmEnv(t)
		b := now
		lmReport(t, db, "proxy-1", lmRunning, b)
		lmReport(t, db, "forward-9", `{"networks":[{"id":"legacy-local","name":"Unknown","running":true}]}`, b)
		view, err := LegacyDecommissionOf(ctx, db, row.ID, b)
		require.NoError(t, err)
		require.False(t, ldMet(view, ReadyStatisticsComplete))
		require.Nil(t, view.ReadySince)
	})
}

// ldReady makes the conditions of the network hold for more than 24 hours at at
// and the bridges report within the freshness window.
func ldReady(t *testing.T, db *gorm.DB, id uint, at time.Time, bridges ...string) {
	t.Helper()
	require.NoError(t, db.Model(&model.MeshLegacyNetwork{}).Where("id = ?", id).UpdateColumns(map[string]any{
		"ready_since": at.Add(-25 * time.Hour), "ready_checked_at": at.Add(-time.Minute)}).Error)
	for _, ref := range bridges {
		lmReport(t, db, ref, lmRunning, at.Add(-10*time.Second))
	}
}

// ldCheckMigrationRoute checks both places a decommissioned route could escape:
// the ordinary home advertisements and the bridge's migration forwarding plan.
func ldCheckMigrationRoute(t *testing.T, db *gorm.DB, ref string, network model.MeshLegacyNetwork, eligible bool) {
	t.Helper()
	advertise := lmItems(t, db, ref)[0]["subnets"].(map[string]any)["advertise"].([]string)
	require.NotContains(t, advertise, network.CIDR, ref)

	var home model.MeshMember
	require.NoError(t, db.Where("node_ref = ? AND home = ?", ref, true).Take(&home).Error)
	var regions []model.MeshRegion
	require.NoError(t, db.Where("enabled = ?", true).Find(&regions).Error)
	settings, err := loadSettings(db)
	require.NoError(t, err)
	deliveries, err := legacyDeliveries(db, ref)
	require.NoError(t, err)
	plan, err := legacyForwardingForHome(ref, home, regions, settings, deliveries)
	require.NoError(t, err)
	if !eligible {
		require.Empty(t, plan.Pairs, ref)
		return
	}
	require.Len(t, plan.Pairs, 1, ref)
	require.Equal(t, legacyForwardingID("legacy", network.ID), plan.Pairs[0].Legacy.ID)
	require.Contains(t, plan.Pairs[0].ToManaged, legacyForwardingPrefix{
		Class: legacyForwardingVirtual, CIDR: netip.MustParsePrefix(network.CIDR),
	})
}

// The decommissioning: refused until ready; then no node gets the network and no
// region network advertises its range, the rows stay, the key is kept until
// every node of the confirmation set reported without the network, and only then
// deleted.
func TestLegacyDecommissionFlow(t *testing.T) {
	db, row, _ := lmEnv(t)
	ctx := context.Background()
	_, err := AddLegacyBridge(ctx, db, row.ID, LegacyBridgeInput{Node: "proxy-3", Address: "10.126.0.6"}, now)
	require.NoError(t, err)
	t0 := now
	require.NotNil(t, lmLegacyItem(t, db, "proxy-1"))
	ldCheckMigrationRoute(t, db, "proxy-1", row, true)

	lmReport(t, db, "proxy-1", lmRunning, t0)
	lmReport(t, db, "proxy-3", lmRunning, t0)
	_, err = DecommissionLegacyNetwork(ctx, db, row.ID, t0)
	require.ErrorIs(t, err, ErrDecommissionNotReady)
	require.Empty(t, ldNet(t, db, row.ID).DecommissionState)
	require.NotNil(t, lmLegacyItem(t, db, "proxy-1"), "a refused decommissioning withdraws nothing")

	ldReady(t, db, row.ID, t0, "proxy-1", "proxy-3")
	told := lmTold(t)
	confirmed, err := DecommissionLegacyNetwork(ctx, db, row.ID, t0)
	require.NoError(t, err)
	require.Equal(t, DecommissionWithdrawing, confirmed.DecommissionState)
	stored := ldNet(t, db, row.ID)
	require.Equal(t, DecommissionWithdrawing, stored.DecommissionState)
	require.Equal(t, "proxy-1,proxy-3", stored.DecommissionNodes, "the confirmation set is the bridges")
	require.True(t, stored.DecommissionRequestedAt.Equal(t0))
	require.NotEmpty(t, stored.SecretSealed, "the key is kept while the nodes have the network")
	require.Subset(t, told(), []string{"proxy-1", "proxy-3"})

	// Delivered to nobody, advertised by no region network, no hold; the rows stay.
	for _, ref := range []string{"proxy-1", "proxy-3"} {
		require.Nil(t, lmLegacyItem(t, db, ref), ref)
		ldCheckMigrationRoute(t, db, ref, row, false)
	}
	var count int64
	require.NoError(t, db.Model(&model.MeshLegacyBridge{}).Where("legacy_network_id = ?", row.ID).Count(&count).Error)
	require.EqualValues(t, 2, count)

	// While it is withdrawn the network takes no bridge, member, migration out,
	// key or port, no bridge leaves, and it is not deleted or decommissioned again.
	_, err = AddLegacyBridge(ctx, db, row.ID, LegacyBridgeInput{Node: "proxy-2", Address: "10.126.0.9"}, now)
	require.ErrorIs(t, err, ErrDecommissioning)
	_, err = AddLegacyMembers(ctx, db, row.ID, []LegacyMemberInput{{NodeRef: "proxy-2", Address: "10.126.0.9"}}, now)
	require.ErrorIs(t, err, ErrDecommissioning)
	_, err = MigrateOutLegacyMembers(ctx, db, row.ID, []LegacyMemberInput{{NodeRef: "proxy-2"}}, now)
	require.ErrorIs(t, err, ErrDecommissioning)
	input := legacyInput()
	input.Secret = "another-key"
	_, err = UpdateLegacyNetwork(ctx, db, row.ID, input, now)
	require.ErrorIs(t, err, ErrDecommissioning)
	input = legacyInput()
	input.Secret = ""
	input.ListenPort = 11044
	_, err = UpdateLegacyNetwork(ctx, db, row.ID, input, now)
	require.ErrorIs(t, err, ErrDecommissioning)
	bridges := ldBridgeIDs(t, db, row.ID)
	require.ErrorIs(t, RemoveLegacyBridge(ctx, db, row.ID, bridges[0]), ErrDecommissioning)
	require.ErrorIs(t, DeleteLegacyNetwork(ctx, db, row.ID), ErrDeleteNotDecommissioned)
	_, err = DecommissionLegacyNetwork(ctx, db, row.ID, t0)
	require.ErrorIs(t, err, ErrDecommissioning)

	// A report received before the confirmation does not confirm; one that still
	// lists the network does not; one that does not, after it, confirms only
	// with the applied configuration (below).
	ldProof(t)
	lmReport(t, db, "proxy-3", lmRegionOnly, t0.Add(-time.Second))
	view, err := LegacyDecommissionOf(ctx, db, row.ID, t0.Add(time.Second))
	require.NoError(t, err)
	require.Equal(t, DecommissionWithdrawing, view.State)
	require.Len(t, view.PendingNodes, 2)
	ldRecord(t, db, 1, lmRunning, t0.Add(time.Minute))
	require.Equal(t, DecommissionWithdrawing, ldNet(t, db, row.ID).DecommissionState)
	// A report without the network is not enough: proxy-1 has not applied the
	// configuration without the network (nothing is known of what it applied).
	ldRecord(t, db, 1, lmRegionOnly, t0.Add(2*time.Minute))
	view, err = LegacyDecommissionOf(ctx, db, row.ID, t0.Add(2*time.Minute))
	require.NoError(t, err)
	require.Len(t, view.PendingNodes, 2)
	ldApplied(t, db, 1, 4, false)
	ldRecord(t, db, 1, lmRegionOnly, t0.Add(2*time.Minute+30*time.Second))
	view, err = LegacyDecommissionOf(ctx, db, row.ID, t0.Add(3*time.Minute))
	require.NoError(t, err)
	require.Len(t, view.PendingNodes, 1)
	require.Equal(t, "proxy-3", view.PendingNodes[0].NodeRef)
	require.Equal(t, "bridge", view.PendingNodes[0].Role)
	require.NotEmpty(t, ldNet(t, db, row.ID).SecretSealed, "one node has not confirmed")

	ldApplied(t, db, 3, 4, false)
	ldRecord(t, db, 3, lmRegionOnly, t0.Add(3*time.Minute))
	done := ldNet(t, db, row.ID)
	require.Equal(t, DecommissionDone, done.DecommissionState)
	require.Empty(t, done.SecretSealed, "the key is deleted")
	require.NotNil(t, done.SecretDeletedAt)
	require.True(t, done.SecretDeletedAt.Equal(t0.Add(3*time.Minute)))
	logs := ldKeyLogs(t, db)
	require.Len(t, logs, 1)
	require.Equal(t, "system", logs[0].Username)
	require.Nil(t, logs[0].UserID)
	require.Contains(t, logs[0].Content, `"code":"old"`)
	require.Contains(t, logs[0].Content, `"nodes":["proxy-1","proxy-3"]`)
	require.NotContains(t, logs[0].Content, legacySecret)

	// Done: no cancel, no key or port, no hold or warning for the deleted key,
	// the nodes still build.
	_, err = CancelLegacyDecommission(ctx, db, row.ID, t0)
	require.ErrorIs(t, err, ErrDecommissionDone)
	_, err = DecommissionLegacyNetwork(ctx, db, row.ID, t0)
	require.ErrorIs(t, err, ErrDecommissionDone)
	_, err = AddLegacyMembers(ctx, db, row.ID, []LegacyMemberInput{{NodeRef: "proxy-2", Address: "10.126.0.9"}}, now)
	require.ErrorIs(t, err, ErrDecommissioning)
	require.Nil(t, lmLegacyItem(t, db, "proxy-1"))
	views, err := LegacyNetworks(ctx, db, t0.Add(4*time.Minute))
	require.NoError(t, err)
	require.Empty(t, views[0].Warnings)
	require.Empty(t, views[0].BridgeAlerts)
	require.True(t, views[0].CanDelete)

	// A decommissioned network is deleted with its rows and its record.
	require.NoError(t, DeleteLegacyNetwork(ctx, db, row.ID))
	require.NoError(t, db.Model(&model.MeshLegacyBridge{}).Count(&count).Error)
	require.Zero(t, count)
	require.NoError(t, db.Model(&model.MeshLegacySeen{}).Count(&count).Error)
	require.Zero(t, count)
}

// ldProof makes the stored form of an applied hash "h1:" and the stored hash of
// the desired configuration (kernelnodeops compares the HMAC of the wire hash;
// this package cannot import it, so the test stands in for it).
func ldProof(t *testing.T) {
	t.Helper()
	previous := AppliedHashMatches
	AppliedHashMatches = func(row model.KernelNodeDesiredConfig, stored string) bool { return stored == "h1:"+row.ConfigHash }
	t.Cleanup(func() { AppliedHashMatches = previous })
}

// ldDesired stores the desired configuration of proxy node, revision rev, with
// or without the legacy item "old".
func ldDesired(t *testing.T, db *gorm.DB, node uint32, rev uint64, withItem bool) model.KernelNodeDesiredConfig {
	t.Helper()
	networks := []any{map[string]any{"id": "cn", "kind": KindManaged}}
	if withItem {
		networks = append(networks, map[string]any{"id": "old", "kind": KindLegacy})
	}
	encoded, err := json.Marshal(map[string]any{"kind": "proxy", "mesh": map[string]any{"networks": networks}})
	require.NoError(t, err)
	require.NoError(t, db.Where("node_kind = ? AND node_id = ?", "proxy", node).Delete(&model.KernelNodeDesiredConfig{}).Error)
	row := model.KernelNodeDesiredConfig{NodeKind: "proxy", NodeID: uint64(node), Revision: rev, ConfigHash: fmt.Sprintf("hash-%d-%d-%t", node, rev, withItem),
		Format: "f", ConfigJSON: string(encoded), BuiltAt: now, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, db.Create(&row).Error)
	return row
}

// ldApplied stores the desired configuration of the node (revision rev, with or
// without the item) and an applied status that names it.
func ldApplied(t *testing.T, db *gorm.DB, node uint32, rev uint64, withItem bool) {
	t.Helper()
	row := ldDesired(t, db, node, rev, withItem)
	ldStatus(t, db, node, row.Revision, "h1:"+row.ConfigHash)
}

// ldStatus stores the configuration status of the node: what the kernel
// verified as applied.
func ldStatus(t *testing.T, db *gorm.DB, node uint32, rev uint64, hash string) {
	t.Helper()
	require.NoError(t, db.Where("node_kind = ? AND node_id = ?", "proxy", node).Delete(&model.KernelNodeConfigStatus{}).Error)
	require.NoError(t, db.Create(&model.KernelNodeConfigStatus{NodeKind: "proxy", NodeID: uint64(node), SessionID: "s", Verdict: "applied",
		ReportedAt: now, AppliedRevision: rev, AppliedHash: hash, CreatedAt: now, UpdatedAt: now}).Error)
}

func ldKeyLogs(t *testing.T, db *gorm.DB) []model.OperationLog {
	t.Helper()
	var logs []model.OperationLog
	require.NoError(t, db.Where("action = ?", "mesh_legacy_key_deleted").Order("id").Find(&logs).Error)
	return logs
}

// M1 of the audit of PR-B2: deleting the key cannot be undone, so a report
// without the network is not enough. The node must show its home region network
// running, have a desired configuration without the item, and have applied that
// very configuration.
func TestLegacyDecommissionNeedsAppliedProof(t *testing.T) {
	ctx := context.Background()
	// begin confirms the decommissioning of the network (one bridge, proxy-1) at
	// now and answers it.
	begin := func(t *testing.T) (*gorm.DB, model.MeshLegacyNetwork) {
		db, row, _ := lmEnv(t)
		ldProof(t)
		ldReady(t, db, row.ID, now, "proxy-1")
		_, err := DecommissionLegacyNetwork(ctx, db, row.ID, now)
		require.NoError(t, err)
		return db, row
	}
	kept := func(t *testing.T, db *gorm.DB, row model.MeshLegacyNetwork) {
		t.Helper()
		stored := ldNet(t, db, row.ID)
		require.Equal(t, DecommissionWithdrawing, stored.DecommissionState)
		require.NotEmpty(t, stored.SecretSealed, "the key is kept")
		require.Empty(t, ldKeyLogs(t, db))
		view, err := LegacyDecommissionOf(ctx, db, row.ID, now.Add(2*time.Minute))
		require.NoError(t, err)
		require.Len(t, view.PendingNodes, 1)
	}
	after := now.Add(time.Minute)

	t.Run("region network not running", func(t *testing.T) {
		db, row := begin(t)
		ldApplied(t, db, 1, 4, false)
		ldRecord(t, db, 1, `{"networks":[{"id":"cn","running":false}]}`, after)
		kept(t, db, row)
		ldRecord(t, db, 1, `{"networks":[{"id":"eu","running":true}]}`, after.Add(time.Second))
		kept(t, db, row)
	})
	t.Run("fresh restart reports no networks", func(t *testing.T) {
		db, row := begin(t)
		ldApplied(t, db, 1, 4, false)
		ldRecord(t, db, 1, `{"networks":[]}`, after)
		kept(t, db, row)
	})
	t.Run("applied hash differs from the desired one", func(t *testing.T) {
		db, row := begin(t)
		desired := ldDesired(t, db, 1, 4, false)
		ldStatus(t, db, 1, desired.Revision, "h1:another")
		ldRecord(t, db, 1, lmRegionOnly, after)
		kept(t, db, row)
		ldStatus(t, db, 1, desired.Revision, desired.ConfigHash) // not a stored (h1:) hash
		ldRecord(t, db, 1, lmRegionOnly, after.Add(time.Second))
		kept(t, db, row)
		ldStatus(t, db, 1, desired.Revision-1, "h1:"+desired.ConfigHash) // an older revision
		ldRecord(t, db, 1, lmRegionOnly, after.Add(2*time.Second))
		kept(t, db, row)
	})
	t.Run("desired configuration still has the item", func(t *testing.T) {
		db, row := begin(t)
		ldApplied(t, db, 1, 4, true)
		ldRecord(t, db, 1, lmRegionOnly, after)
		kept(t, db, row)
	})
	t.Run("unknown applied configuration", func(t *testing.T) {
		db, row := begin(t)
		ldRecord(t, db, 1, lmRegionOnly, after)
		kept(t, db, row) // no desired configuration, no status
		ldDesired(t, db, 1, 4, false)
		ldRecord(t, db, 1, lmRegionOnly, after.Add(time.Second))
		kept(t, db, row) // no status
		ldApplied(t, db, 1, 4, false)
		AppliedHashMatches = nil
		ldRecord(t, db, 1, lmRegionOnly, after.Add(2*time.Second))
		kept(t, db, row) // nothing to compare the hash with
	})
	t.Run("everything holds", func(t *testing.T) {
		db, row := begin(t)
		ldApplied(t, db, 1, 4, false)
		ldRecord(t, db, 1, lmRegionOnly, after)
		stored := ldNet(t, db, row.ID)
		require.Equal(t, DecommissionDone, stored.DecommissionState)
		require.Empty(t, stored.SecretSealed)
		logs := ldKeyLogs(t, db)
		require.Len(t, logs, 1)
		require.Equal(t, row.ID, *logs[0].TargetID)
		require.Equal(t, "mesh", logs[0].Module)
		require.JSONEq(t, fmt.Sprintf(`{"legacy_id":%d,"code":"old","nodes":["proxy-1"]}`, row.ID), logs[0].Content)
		// A later report does not write it again.
		ldRecord(t, db, 1, lmRegionOnly, after.Add(time.Minute))
		require.Len(t, ldKeyLogs(t, db), 1)
	})
}

// M2 of the audit of PR-B2: an administrator stops waiting for nodes that never
// confirm.
func TestLegacyDropDecommissionNodes(t *testing.T) {
	db, row, _ := lmEnv(t)
	ctx := context.Background()
	ldProof(t)
	_, err := AddLegacyBridge(ctx, db, row.ID, LegacyBridgeInput{Node: "proxy-3", Address: "10.126.0.6"}, now)
	require.NoError(t, err)
	_, _, err = DropDecommissionNodes(ctx, db, row.ID, []string{"proxy-3"}, now)
	require.ErrorIs(t, err, ErrConflict, "not being decommissioned")
	ldReady(t, db, row.ID, now, "proxy-1", "proxy-3")
	_, err = DecommissionLegacyNetwork(ctx, db, row.ID, now)
	require.NoError(t, err)

	_, _, err = DropDecommissionNodes(ctx, db, row.ID, nil, now)
	require.ErrorIs(t, err, ErrInvalid)
	_, _, err = DropDecommissionNodes(ctx, db, row.ID, []string{"proxy-2"}, now)
	require.ErrorIs(t, err, ErrConflict, "not in the confirmation set")
	require.Contains(t, err.Error(), "proxy-2")
	_, _, err = DropDecommissionNodes(ctx, db, row.ID, []string{"proxy-3", "proxy-2"}, now)
	require.ErrorIs(t, err, ErrConflict)
	require.Equal(t, "proxy-1,proxy-3", ldNet(t, db, row.ID).DecommissionNodes, "all or none")
	_, _, err = DropDecommissionNodes(ctx, db, 999, []string{"proxy-3"}, now)
	require.ErrorIs(t, err, ErrNotFound)

	// proxy-1 confirms; proxy-3 is gone. Dropping proxy-3 settles at once.
	ldApplied(t, db, 1, 4, false)
	ldRecord(t, db, 1, lmRegionOnly, now.Add(time.Minute))
	require.Equal(t, DecommissionWithdrawing, ldNet(t, db, row.ID).DecommissionState)
	// A node that has confirmed is not pending, so it is not dropped.
	_, _, err = DropDecommissionNodes(ctx, db, row.ID, []string{"proxy-1"}, now.Add(time.Minute))
	require.ErrorIs(t, err, ErrConflict)
	updated, dropped, err := DropDecommissionNodes(ctx, db, row.ID, []string{" proxy-3", "proxy-3"}, now.Add(2*time.Minute))
	require.NoError(t, err)
	require.Equal(t, []string{"proxy-3"}, dropped)
	require.Equal(t, "proxy-1", updated.DecommissionNodes)
	stored := ldNet(t, db, row.ID)
	require.Equal(t, DecommissionDone, stored.DecommissionState)
	require.Empty(t, stored.SecretSealed)
	require.Len(t, ldKeyLogs(t, db), 1)
	_, _, err = DropDecommissionNodes(ctx, db, row.ID, []string{"proxy-1"}, now)
	require.ErrorIs(t, err, ErrDecommissionDone)
}

// Dropping a node while another is still pending keeps the key.
func TestLegacyDropKeepsTheKeyWhileANodeIsPending(t *testing.T) {
	db, row, _ := lmEnv(t)
	ctx := context.Background()
	ldProof(t)
	_, err := AddLegacyBridge(ctx, db, row.ID, LegacyBridgeInput{Node: "proxy-3", Address: "10.126.0.6"}, now)
	require.NoError(t, err)
	ldReady(t, db, row.ID, now, "proxy-1", "proxy-3")
	_, err = DecommissionLegacyNetwork(ctx, db, row.ID, now)
	require.NoError(t, err)
	_, dropped, err := DropDecommissionNodes(ctx, db, row.ID, []string{"proxy-3"}, now.Add(time.Minute))
	require.NoError(t, err)
	require.Equal(t, []string{"proxy-3"}, dropped)
	stored := ldNet(t, db, row.ID)
	require.Equal(t, DecommissionWithdrawing, stored.DecommissionState)
	require.Equal(t, "proxy-1", stored.DecommissionNodes)
	require.NotEmpty(t, stored.SecretSealed)
	require.Empty(t, ldKeyLogs(t, db))
	view, err := LegacyDecommissionOf(ctx, db, row.ID, now.Add(2*time.Minute))
	require.NoError(t, err)
	require.Len(t, view.PendingNodes, 1)
	require.Equal(t, "proxy-1", view.PendingNodes[0].NodeRef)
}

func ldBridgeIDs(t *testing.T, db *gorm.DB, id uint) []uint {
	t.Helper()
	var ids []uint
	require.NoError(t, db.Model(&model.MeshLegacyBridge{}).Where("legacy_network_id = ?", id).Order("id ASC").Pluck("id", &ids).Error)
	return ids
}

// The decommissioning can be cancelled while it is withdrawn: the network is
// delivered again and the 24 hours start again.
func TestLegacyDecommissionCancel(t *testing.T) {
	db, row, _ := lmEnv(t)
	ctx := context.Background()
	t0 := now
	_, err := CancelLegacyDecommission(ctx, db, row.ID, t0)
	require.ErrorIs(t, err, ErrConflict, "nothing to cancel")
	ldReady(t, db, row.ID, t0, "proxy-1")
	_, err = DecommissionLegacyNetwork(ctx, db, row.ID, t0)
	require.NoError(t, err)
	require.Nil(t, lmLegacyItem(t, db, "proxy-1"))

	told := lmTold(t)
	_, err = CancelLegacyDecommission(ctx, db, row.ID, t0.Add(time.Minute))
	require.NoError(t, err)
	stored := ldNet(t, db, row.ID)
	require.Empty(t, stored.DecommissionState)
	require.Nil(t, stored.DecommissionRequestedAt)
	require.Empty(t, stored.DecommissionNodes)
	require.Nil(t, stored.ReadySince, "the 24 hours start again")
	require.NotEmpty(t, stored.SecretSealed)
	require.NotNil(t, lmLegacyItem(t, db, "proxy-1"), "delivered again")
	ldCheckMigrationRoute(t, db, "proxy-1", row, true)
	require.Contains(t, told(), "proxy-1")

	// A report that does not list the network after a cancelled decommissioning
	// finishes nothing.
	ldRecord(t, db, 1, lmRegionOnly, t0.Add(2*time.Minute))
	require.Empty(t, ldNet(t, db, row.ID).DecommissionState)
}

// A legacy network is deleted when it is decommissioned or was never delivered;
// a bridge whose node has the item is not removed.
func TestLegacyDeleteAndBridgeRemoval(t *testing.T) {
	db, row, _ := lmEnv(t)
	ctx := context.Background()
	require.ErrorIs(t, DeleteLegacyNetwork(ctx, db, row.ID), ErrDeleteNotDecommissioned, "a bridge row")
	bridges := ldBridgeIDs(t, db, row.ID)
	require.Len(t, bridges, 1)

	// The node has the item in its stored desired configuration.
	storeMesh(t, db, 1, map[string]any{"networks": []any{map[string]any{"id": "old", "kind": KindLegacy}}})
	require.ErrorIs(t, RemoveLegacyBridge(ctx, db, row.ID, bridges[0]), ErrBridgeDelivered)
	require.NoError(t, db.Where("node_id = ?", 1).Delete(&model.KernelNodeDesiredConfig{}).Error)
	storeMesh(t, db, 1, map[string]any{"networks": []any{map[string]any{"id": "cn", "kind": KindManaged}}})
	require.NoError(t, RemoveLegacyBridge(ctx, db, row.ID, bridges[0]), "a bridge that never got the item can go")

	// A member row also keeps the network.
	lmAdd(t, db, row.ID, "proxy-2", "10.126.0.7")
	require.ErrorIs(t, DeleteLegacyNetwork(ctx, db, row.ID), ErrDeleteNotDecommissioned)
	require.NoError(t, db.Where("legacy_id = ?", row.ID).Delete(&model.MeshLegacyMember{}).Error)
	require.NoError(t, DeleteLegacyNetwork(ctx, db, row.ID), "never delivered")
}

// Regression: nothing but migrating out and decommissioning takes the item, and
// a network that is being withdrawn does not hold the node when its key cannot
// be opened.
func TestLegacyWithdrawnNetworkDoesNotHold(t *testing.T) {
	db, row, _ := lmEnv(t)
	require.NoError(t, db.Model(&model.MeshLegacyNetwork{}).Where("id = ?", row.ID).Update("secret_sealed", "not-a-sealed-key").Error)
	node := proxy(1)
	_, err := NodeMember(db, node)
	require.ErrorIs(t, err, ErrConfigHeld, "a key that cannot be opened holds the node")
	require.NoError(t, db.Model(&model.MeshLegacyNetwork{}).Where("id = ?", row.ID).Updates(map[string]any{
		"decommission_state": DecommissionWithdrawing, "decommission_requested_at": now}).Error)
	member, err := NodeMember(db, node)
	require.NoError(t, err)
	require.NotNil(t, member)
	require.Nil(t, lmLegacyItem(t, db, "proxy-1"))
	require.Equal(t, DecommissionWithdrawing, ldNet(t, db, row.ID).DecommissionState)
}

// M1: a region is not disabled while a node homed in it bridges, or is a
// delivered member of, a legacy network that is not decommissioned.
func TestLegacyRegionDisableIsRefused(t *testing.T) {
	db, row, cn := lmEnv(t)
	ctx := context.Background()
	disable := func() error {
		_, err := UpdateRegion(ctx, db, cn.ID, RegionInput{Code: cn.Code, Name: cn.Name, CIDR: cn.CIDR, Enabled: false, Sort: cn.Sort}, now)
		return err
	}
	err := disable()
	require.ErrorIs(t, err, ErrRegionHasLegacyNodes, "a bridge is homed in the region")
	require.Contains(t, err.Error(), "decommission")
	require.NotNil(t, lmLegacyItem(t, db, "proxy-1"), "the item stays")
	var stored model.MeshRegion
	require.NoError(t, db.First(&stored, cn.ID).Error)
	require.True(t, stored.Enabled)

	// A delivered member blocks it too.
	require.NoError(t, db.Where("legacy_network_id = ?", row.ID).Delete(&model.MeshLegacyBridge{}).Error)
	lmAdd(t, db, row.ID, "proxy-2", "10.126.0.7")
	require.ErrorIs(t, disable(), ErrRegionHasLegacyNodes)
	require.NotNil(t, lmLegacyItem(t, db, "proxy-2"))

	// Once the network is being decommissioned (or is decommissioned) it does not block.
	require.NoError(t, db.Model(&model.MeshLegacyNetwork{}).Where("id = ?", row.ID).Update("decommission_state", DecommissionWithdrawing).Error)
	require.NoError(t, disable())
	require.NoError(t, db.First(&stored, cn.ID).Error)
	require.False(t, stored.Enabled)
}

// M2 (a): the address the node's kept local network reports wins; a requested
// address that differs is refused, and without one the reported address is used.
func TestLegacyMemberAddressFollowsLocalNetwork(t *testing.T) {
	db, row, _ := lmEnv(t)
	ctx := context.Background()
	lmReport(t, db, "proxy-2", lmKept, now) // reports 10.126.0.12
	_, err := AddLegacyMembers(ctx, db, row.ID, []LegacyMemberInput{{NodeRef: "proxy-2", Address: "10.126.0.20"}}, now)
	require.ErrorIs(t, err, ErrMemberAddressMismatch)
	require.Contains(t, err.Error(), "10.126.0.12")
	var count int64
	require.NoError(t, db.Model(&model.MeshLegacyMember{}).Count(&count).Error)
	require.Zero(t, count)
	added, err := AddLegacyMembers(ctx, db, row.ID, []LegacyMemberInput{{NodeRef: "proxy-2"}}, now)
	require.NoError(t, err)
	require.Equal(t, "10.126.0.12", added[0].Address)

	// The same on the replace path of migrating out.
	lmReport(t, db, "proxy-3", lmKept, now)
	_, err = MigrateOutLegacyMembers(ctx, db, row.ID, []LegacyMemberInput{{NodeRef: "proxy-3", Address: "10.126.0.21"}}, now)
	require.ErrorIs(t, err, ErrMemberAddressMismatch)
	_, err = MigrateOutLegacyMembers(ctx, db, row.ID, []LegacyMemberInput{{NodeRef: "proxy-3", Address: "10.126.0.12"}}, now)
	require.ErrorIs(t, err, ErrConflict, "the address of proxy-2 now")
	require.NoError(t, db.Model(&model.MeshStatus{}).Where("node_ref = ?", "proxy-3").Update("payload",
		strings.Replace(lmKept, "10.126.0.12/16", "10.126.0.13/16", 1)).Error)
	results, err := MigrateOutLegacyMembers(ctx, db, row.ID, []LegacyMemberInput{{NodeRef: "proxy-3", Address: "10.126.0.13"}}, now)
	require.NoError(t, err)
	require.Equal(t, "10.126.0.13", results[0].Member.Address)
}

// M2 (b): an address another node uses is refused: it is a peer in a fresh
// report of a bridge, or in the record within 30 days with another node or none.
func TestLegacyMemberAddressIsNotUsedByAnotherNode(t *testing.T) {
	db, row, _ := lmEnv(t)
	ctx := context.Background()
	t0 := now
	add := func(ref, address string) error {
		_, err := AddLegacyMembers(ctx, db, row.ID, []LegacyMemberInput{{NodeRef: ref, Address: address}}, t0)
		return err
	}
	ref := func(value string) *string { return &value }

	// A peer of a fresh bridge report.
	lmReport(t, db, "proxy-1", ldItem("10.126.0.5/16", "10.126.0.30"), t0)
	err := add("proxy-2", "10.126.0.30")
	require.ErrorIs(t, err, ErrConflict)
	require.Contains(t, err.Error(), "10.126.0.30")
	// A stale report says nothing.
	lmReport(t, db, "proxy-1", ldItem("10.126.0.5/16", "10.126.0.34"), t0.Add(-10*time.Minute))
	require.NoError(t, add("proxy-2", "10.126.0.34"))

	// The record: no node, another node, this node, and too old.
	for address, owner := range map[string]*string{"10.126.0.31": nil, "10.126.0.32": ref("proxy-4")} {
		require.NoError(t, db.Create(&model.MeshLegacySeen{LegacyID: row.ID, Address: address, NodeRef: owner, Source: SeenBridgePeers, FirstSeenAt: t0, LastSeenAt: t0}).Error)
		err = add("proxy-3", address)
		require.ErrorIs(t, err, ErrConflict, address)
		require.Contains(t, err.Error(), address)
	}
	require.NoError(t, db.Create(&model.MeshLegacySeen{LegacyID: row.ID, Address: "10.126.0.33", NodeRef: ref("proxy-3"), Source: SeenReport, FirstSeenAt: t0, LastSeenAt: t0}).Error)
	require.NoError(t, add("proxy-3", "10.126.0.33"), "seen with this node")
	require.NoError(t, db.Create(&model.MeshLegacySeen{LegacyID: row.ID, Address: "10.126.0.35", Source: SeenReport,
		FirstSeenAt: t0.Add(-60 * 24 * time.Hour), LastSeenAt: t0.Add(-31 * 24 * time.Hour)}).Error)
	require.NoError(t, add("proxy-4", "10.126.0.35"), "not seen for 30 days")

	// The address the node's own local network reports is its own, even though
	// the bridge sees it as a peer.
	db2, row2, _ := lmEnv(t)
	lmReport(t, db2, "proxy-1", ldItem("10.126.0.5/16", "10.126.0.12"), t0)
	lmReport(t, db2, "proxy-2", lmKept, t0)
	added, err := AddLegacyMembers(ctx, db2, row2.ID, []LegacyMemberInput{{NodeRef: "proxy-2"}}, t0)
	require.NoError(t, err)
	require.Equal(t, "10.126.0.12", added[0].Address)
}

// L1: an address is held by one member that is not migrated; a migrated member
// keeps its address, which is free again, and a member that comes back is the
// same row.
func TestLegacyMemberAddressIsUnique(t *testing.T) {
	db, row, _ := lmEnv(t)
	ctx := context.Background()
	first := lmAdd(t, db, row.ID, "proxy-2", "10.126.0.7")
	duplicate := model.MeshLegacyMember{LegacyID: row.ID, NodeRef: "proxy-3", Address: "10.126.0.7", State: MemberActive, AddedAt: now}
	require.Error(t, db.Create(&duplicate).Error, "the unique index refuses the same address twice")

	require.NoError(t, db.Model(&model.MeshLegacyMember{}).Where("id = ?", first.ID).Updates(map[string]any{"state": MemberMigrated, "migrated_at": now}).Error)
	taken := lmAdd(t, db, row.ID, "proxy-3", "10.126.0.7")
	require.Equal(t, "10.126.0.7", taken.Address)
	require.Equal(t, "10.126.0.7", ldAddress(t, db, row.ID, "proxy-2"), "a migrated row keeps its address")

	// proxy-2 comes back: the same row, at an address that is free.
	back, err := AddLegacyMembers(ctx, db, row.ID, []LegacyMemberInput{{NodeRef: "proxy-2", Address: "10.126.0.20"}}, now)
	require.NoError(t, err)
	require.Equal(t, first.ID, back[0].ID)
	require.Equal(t, MemberActive, back[0].State)
	_, err = AddLegacyMembers(ctx, db, row.ID, []LegacyMemberInput{{NodeRef: "proxy-4", Address: "10.126.0.20"}}, now)
	require.ErrorIs(t, err, ErrConflict)
}

// L3: the state of a member is checked before the report: a member that is
// migrating out is returned as it is, and one that migrated out is refused,
// whatever the report says.
func TestLegacyMigrateOutChecksTheStateFirst(t *testing.T) {
	db, row, _ := lmEnv(t)
	ctx := context.Background()
	lmAdd(t, db, row.ID, "proxy-2", "10.126.0.7")
	lmAdd(t, db, row.ID, "proxy-3", "10.126.0.8")
	require.NoError(t, db.Model(&model.MeshLegacyMember{}).Where("node_ref = ?", "proxy-2").Updates(map[string]any{
		"state": MemberMigratingOut, "migrate_requested_at": now}).Error)
	require.NoError(t, db.Model(&model.MeshLegacyMember{}).Where("node_ref = ?", "proxy-3").Updates(map[string]any{
		"state": MemberMigrated, "migrated_at": now}).Error)
	// No report of either node at all.
	results, err := MigrateOutLegacyMembers(ctx, db, row.ID, []LegacyMemberInput{{NodeRef: "proxy-2"}}, now)
	require.NoError(t, err)
	require.Equal(t, MemberMigratingOut, results[0].Member.State)
	_, err = MigrateOutLegacyMembers(ctx, db, row.ID, []LegacyMemberInput{{NodeRef: "proxy-3"}}, now)
	require.ErrorIs(t, err, ErrConflict)
	require.NotErrorIs(t, err, ErrMigrateRegionNotRunning)
}

// L4: a replacing phase that does not end is cancelled: the member is active
// again and nothing is withdrawn.
func TestLegacyCancelReplace(t *testing.T) {
	db, row, _ := lmEnv(t)
	ctx := context.Background()
	lmAdd(t, db, row.ID, "proxy-2", "10.126.0.7")
	lmAdd(t, db, row.ID, "proxy-3", "10.126.0.8")
	lmReport(t, db, "proxy-2", lmKept, now)
	lmReport(t, db, "proxy-3", lmRunning, now)
	_, err := MigrateOutLegacyMembers(ctx, db, row.ID, []LegacyMemberInput{{NodeRef: "proxy-2"}, {NodeRef: "proxy-3"}}, now)
	require.NoError(t, err)
	require.Equal(t, PhaseReplacing, *lmRow(t, db, row.ID, "proxy-2").Phase)

	// L1 of the audit of PR-B2: a replacing member shows why the Agent does not end
	// the replacement (the reason of the alert on the panel item); another reason
	// and a member that does not replace show none.
	reasonOf := func(ref string) string {
		members, err := ListLegacyMembers(ctx, db, row.ID)
		require.NoError(t, err)
		for _, member := range members {
			if member.NodeRef == ref {
				return member.UnmanagedReason
			}
		}
		t.Fatalf("%s is no member", ref)
		return ""
	}
	require.Empty(t, reasonOf("proxy-2"))
	withAlert := func(reason string) string {
		return `{` + keepFeature + `,"networks":[{"id":"cn","running":true},{"id":"old","running":true,"alerts":[{"code":"legacy_network_unmanaged","reason":"` + reason + `"}]},` +
			`{"id":"legacy-local","name":"Old Net ","running":true,"address":"10.126.0.12/16"}]}`
	}
	lmReport(t, db, "proxy-2", withAlert("name_taken"), now)
	require.Equal(t, "name_taken", reasonOf("proxy-2"))
	lmReport(t, db, "proxy-2", withAlert("port_conflict"), now)
	require.Equal(t, "port_conflict", reasonOf("proxy-2"))
	lmReport(t, db, "proxy-2", withAlert("something_new"), now)
	require.Empty(t, reasonOf("proxy-2"), "an unknown reason is not passed on")
	lmReport(t, db, "proxy-3", withAlert("name_taken"), now)
	require.Empty(t, reasonOf("proxy-3"), "a member that does not replace shows none")
	lmReport(t, db, "proxy-2", lmKept, now)
	lmReport(t, db, "proxy-3", lmRunning, now)

	// A member that is migrating out in the ordinary way is not cancelled, and
	// nothing of a failed batch is kept.
	_, err = CancelReplaceLegacyMembers(ctx, db, row.ID, []LegacyMemberInput{{NodeRef: "proxy-2"}, {NodeRef: "proxy-3"}})
	require.ErrorIs(t, err, ErrConflict)
	require.Equal(t, MemberMigratingOut, lmRow(t, db, row.ID, "proxy-2").State)
	_, err = CancelReplaceLegacyMembers(ctx, db, row.ID, []LegacyMemberInput{{NodeRef: "proxy-4"}})
	require.ErrorIs(t, err, ErrNotFound)

	told := lmTold(t)
	rows, err := CancelReplaceLegacyMembers(ctx, db, row.ID, []LegacyMemberInput{{NodeRef: "proxy-2"}})
	require.NoError(t, err)
	require.Equal(t, MemberActive, rows[0].State)
	stored := lmRow(t, db, row.ID, "proxy-2")
	require.Equal(t, MemberActive, stored.State)
	require.Nil(t, stored.Phase)
	require.Nil(t, stored.MigrateRequestedAt)
	require.NotNil(t, lmLegacyItem(t, db, "proxy-2"), "the item stays delivered")
	require.Contains(t, told(), "proxy-2")
	_, err = CancelReplaceLegacyMembers(ctx, db, row.ID, []LegacyMemberInput{{NodeRef: "proxy-2"}})
	require.ErrorIs(t, err, ErrConflict, "it is not replacing any more")
}
