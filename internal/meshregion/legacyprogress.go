package meshregion

import (
	"context"
	"fmt"
	"net/netip"
	"sort"
	"time"

	"github.com/AnixOps/anix-control/v5/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// The membership record and the migration progress of a legacy network
// (migration 0066, spec section 15.11.3 item 5). The kernel gives no progress
// figure, so the panel counts what the Agents report: every virtual address
// seen in the network is recorded with the node of ours that has it (when one
// is known), and the progress is counted from that record, the members' states
// and the latest reports. Nothing of it holds a key.

// Sources of a membership record (v5_mesh_legacy_seen.source).
const (
	// SeenReport: the node reported the network item with its address.
	SeenReport = "report"
	// SeenBridgePeers: the address is a peer of a bridge node's running item.
	SeenBridgePeers = "bridge_peers"
	// SeenLocal: the node reported a kept local network (legacy-local*) with
	// the network's name.
	SeenLocal = "local"
)

const (
	// seenRetention is how long an address stays in the record: a row not seen
	// for longer is ignored when reading and deleted when the network is
	// written next.
	seenRetention = 30 * 24 * time.Hour
	// seenWriteInterval limits the writes: a row that was written less than
	// this long ago is not written again unless its node became known.
	seenWriteInterval = 5 * time.Minute
	// onlineWindow is how long after the last time an address was seen it still
	// counts as online when no report of a node of ours says: the time is
	// written at most once per seenWriteInterval, so the window holds one
	// interval besides a report's freshness.
	onlineWindow = statusFresh + seenWriteInterval
	// maxSeenListed bounds the rows of the decommission answer.
	maxSeenListed = 1000
)

// seenEntry is an address a report shows in a network.
type seenEntry struct {
	address string
	nodeRef string
	source  string
}

// seenEntries reads the addresses of the legacy network that a node's report
// shows: the node's own item (its address), the peers of a running item of a
// bridge, and a kept local network of the network's name. Only addresses inside
// the network's range are taken.
func seenEntries(network model.MeshLegacyNetwork, nodeRef string, bridge bool, nets []reportedNet) []seenEntry {
	prefix, err := netip.ParsePrefix(network.CIDR)
	if err != nil {
		return nil
	}
	var list []seenEntry
	index := map[string]int{}
	add := func(raw, ref, source string) {
		address, err := netip.ParseAddr(bareAddr(raw))
		if err != nil || !address.Is4() || !prefix.Contains(address) {
			return
		}
		text := address.String()
		if at, ok := index[text]; ok {
			if list[at].nodeRef == "" {
				list[at].nodeRef = ref
			}
			return
		}
		index[text] = len(list)
		list = append(list, seenEntry{address: text, nodeRef: ref, source: source})
	}
	for _, item := range nets {
		switch {
		case item.ID == network.Code:
			add(item.Address, nodeRef, SeenReport)
			if bridge && item.Running {
				for _, peer := range item.Peers {
					add(peer.Address, "", SeenBridgePeers)
				}
			}
		case isLegacyLocalID(item.ID) && item.Name == network.Name:
			add(item.Address, nodeRef, SeenLocal)
		}
	}
	return list
}

// recordLegacySeen writes what a node's report shows into the membership
// record of every legacy network that is not being decommissioned. A row that
// exists is written again only when it was written 5 minutes ago or more, or
// when the node of the address became known; a row keeps the source it was
// first seen by. The rows of the network that were last seen more than 30 days
// ago are deleted after a write.
func recordLegacySeen(ctx context.Context, db *gorm.DB, nodeRef, payload string, now time.Time) error {
	if !db.Migrator().HasTable(&model.MeshLegacySeen{}) {
		return nil
	}
	nets := reportedNets(payload)
	if len(nets) == 0 {
		return nil
	}
	db = db.WithContext(ctx)
	var networks []model.MeshLegacyNetwork
	if err := db.Where("decommission_state = ?", "").Order("id ASC").Find(&networks).Error; err != nil {
		return err
	}
	if len(networks) == 0 {
		return nil
	}
	var bridged []uint
	if err := db.Model(&model.MeshLegacyBridge{}).Where("node_ref = ?", nodeRef).Pluck("legacy_network_id", &bridged).Error; err != nil {
		return err
	}
	bridgedSet := map[uint]bool{}
	for _, id := range bridged {
		bridgedSet[id] = true
	}
	for _, network := range networks {
		if err := recordNetworkSeen(db, network, nodeRef, bridgedSet[network.ID], nets, now); err != nil {
			return err
		}
	}
	return nil
}

func recordNetworkSeen(db *gorm.DB, network model.MeshLegacyNetwork, nodeRef string, bridge bool, nets []reportedNet, now time.Time) error {
	entries := seenEntries(network, nodeRef, bridge, nets)
	if len(entries) == 0 {
		return nil
	}
	var existing []model.MeshLegacySeen
	if err := db.Where("legacy_id = ?", network.ID).Find(&existing).Error; err != nil {
		return err
	}
	byAddress := make(map[string]model.MeshLegacySeen, len(existing))
	owners := map[string]string{} // address -> node of ours that has it
	for _, row := range existing {
		byAddress[row.Address] = row
		if row.NodeRef != nil {
			owners[row.Address] = *row.NodeRef
		}
	}
	// The addresses the panel itself assigned to nodes of ours.
	var bridges []model.MeshLegacyBridge
	if err := db.Where("legacy_network_id = ?", network.ID).Find(&bridges).Error; err != nil {
		return err
	}
	for _, row := range bridges {
		owners[row.Address] = row.NodeRef
	}
	if db.Migrator().HasTable(&model.MeshLegacyMember{}) {
		var members []model.MeshLegacyMember
		if err := db.Where("legacy_id = ?", network.ID).Find(&members).Error; err != nil {
			return err
		}
		for _, row := range members {
			owners[row.Address] = row.NodeRef
		}
	}
	var fresh []model.MeshLegacySeen
	wrote := false
	for _, entry := range entries {
		ref := entry.nodeRef
		if ref == "" {
			ref = owners[entry.address]
		}
		row, found := byAddress[entry.address]
		if !found {
			created := model.MeshLegacySeen{LegacyID: network.ID, Address: entry.address, Source: entry.source, FirstSeenAt: now, LastSeenAt: now}
			if ref != "" {
				created.NodeRef = &ref
			}
			fresh = append(fresh, created)
			continue
		}
		updates := map[string]any{}
		if now.Sub(row.LastSeenAt) >= seenWriteInterval {
			updates["last_seen_at"] = now
		}
		if row.NodeRef == nil && ref != "" {
			updates["node_ref"] = ref
		}
		if len(updates) == 0 {
			continue
		}
		if err := db.Model(&model.MeshLegacySeen{}).Where("id = ?", row.ID).Updates(updates).Error; err != nil {
			return err
		}
		wrote = true
	}
	if len(fresh) > 0 {
		// A report of another node that adds the same address at the same
		// time wins by the unique index; its row is as good.
		if err := db.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(&fresh, 200).Error; err != nil {
			return err
		}
		wrote = true
	}
	if wrote {
		return db.Where("legacy_id = ? AND last_seen_at < ?", network.ID, now.Add(-seenRetention)).Delete(&model.MeshLegacySeen{}).Error
	}
	return nil
}

// LegacyProgressItem is an address that is still in the legacy network.
type LegacyProgressItem struct {
	Address string `json:"address"`
	// NodeRef and NodeName name the node of ours that has the address; empty
	// for an address of a node of the previous implementation.
	NodeRef  string `json:"node_ref"`
	NodeName string `json:"node_name"`
	// LastSeenAt is nil for a member that was never seen in the network.
	LastSeenAt *time.Time `json:"last_seen_at"`
	// Online: the node's latest report is fresh and lists the network; for an
	// address without a node of ours, the address was seen within the freshness
	// window of a report and the interval the record is written at.
	Online bool `json:"online"`
	// MigratingOut: the node is migrating out and its report still lists the
	// network.
	MigratingOut bool `json:"migrating_out"`
	// Local: the node's latest report lists a kept local network with the
	// network's name.
	Local bool `json:"local"`
}

// LegacyProgressStill counts the addresses that are still in the network.
type LegacyProgressStill struct {
	Online  int                  `json:"online"`
	Offline int                  `json:"offline"`
	Items   []LegacyProgressItem `json:"items"`
}

// LegacyProgress is the migration progress of a legacy network (spec section
// 15.11.3 item 5). Bridges are shown on their own and are in no other figure.
type LegacyProgress struct {
	// Bridges: the number of bridge nodes.
	Bridges int `json:"bridges"`
	// Migrated: the addresses of members that migrated out and whose report
	// does not list the network any more.
	Migrated int `json:"migrated"`
	// Still: the addresses seen within 30 days that are not migrated and not a
	// bridge's.
	Still LegacyProgressStill `json:"still"`
	// Total = Migrated + Still.
	Total int `json:"total"`
	// LocalUnlisted: the nodes whose latest report (received within 30 days)
	// lists a kept local network that has no name or the name of no legacy
	// network (or of several). The same number is shown for every network.
	LocalUnlisted int `json:"local_unlisted"`
	// Incomplete: LocalUnlisted is more than 0, so the figures miss some nodes.
	Incomplete bool `json:"incomplete"`
}

// statusesOf answers the latest reports of refs by node ref.
func statusesOf(db *gorm.DB, refs []string) (map[string]model.MeshStatus, error) {
	answer := make(map[string]model.MeshStatus, len(refs))
	if len(refs) == 0 {
		return answer, nil
	}
	var rows []model.MeshStatus
	if err := db.Select("node_ref", "payload", "received_at").Where("node_ref IN ?", refs).Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		answer[row.NodeRef] = row
	}
	return answer, nil
}

// nodeOwners answers, for each of refs, the legacy network the node counts in:
// the one whose delivery set it is in now, else the one it was added to first,
// else the one it was seen in first (the lowest id breaks a tie). A node
// counts in one legacy network only.
func nodeOwners(db *gorm.DB, refs []string, now time.Time) (map[string]uint, error) {
	owner := map[string]uint{}
	if len(refs) == 0 {
		return owner, nil
	}
	type claim struct {
		current bool
		at      time.Time
		legacy  uint
	}
	best := map[string]claim{}
	better := func(a, b claim) bool { // a before b
		if a.current != b.current {
			return a.current
		}
		if !a.at.Equal(b.at) {
			return a.at.Before(b.at)
		}
		return a.legacy < b.legacy
	}
	offer := func(ref string, c claim) {
		if previous, ok := best[ref]; !ok || better(c, previous) {
			best[ref] = c
		}
	}
	isMember := map[string]bool{}
	if db.Migrator().HasTable(&model.MeshLegacyMember{}) {
		var members []model.MeshLegacyMember
		if err := db.Where("node_ref IN ?", refs).Find(&members).Error; err != nil {
			return nil, err
		}
		for _, row := range members {
			isMember[row.NodeRef] = true
			offer(row.NodeRef, claim{current: row.State != MemberMigrated, at: row.AddedAt, legacy: row.LegacyID})
		}
	}
	// A node that is no member counts where it was seen first; a member is
	// decided by its membership, so only nodes without one are offered here.
	var seen []model.MeshLegacySeen
	if err := db.Where("node_ref IN ? AND last_seen_at >= ?", refs, now.Add(-seenRetention)).Find(&seen).Error; err != nil {
		return nil, err
	}
	for _, row := range seen {
		if isMember[*row.NodeRef] {
			continue
		}
		offer(*row.NodeRef, claim{at: row.FirstSeenAt, legacy: row.LegacyID})
	}
	for ref, c := range best {
		owner[ref] = c.legacy
	}
	return owner, nil
}

// localUnlisted counts the nodes whose latest report lists a kept local network
// that no legacy network of the panel claims by name.
func localUnlisted(db *gorm.DB, now time.Time) (int, error) {
	var names []string
	if err := db.Model(&model.MeshLegacyNetwork{}).Pluck("name", &names).Error; err != nil {
		return 0, err
	}
	named := map[string]int{}
	for _, name := range names {
		named[name]++
	}
	var rows []model.MeshStatus
	if err := db.Select("node_ref", "payload").Where("payload LIKE ? AND received_at >= ?", "%"+reservedLocalPrefix+"%", now.Add(-seenRetention)).Find(&rows).Error; err != nil {
		return 0, err
	}
	count := 0
	for _, row := range rows {
		for _, item := range reportedNets(row.Payload) {
			if isLegacyLocalID(item.ID) && (item.Name == "" || named[item.Name] != 1) {
				count++
				break
			}
		}
	}
	return count, nil
}

// legacyProgress counts the progress of the network at now.
func legacyProgress(db *gorm.DB, network model.MeshLegacyNetwork, now time.Time) (LegacyProgress, error) {
	progress := LegacyProgress{Still: LegacyProgressStill{Items: []LegacyProgressItem{}}}
	var bridges []model.MeshLegacyBridge
	if err := db.Where("legacy_network_id = ?", network.ID).Find(&bridges).Error; err != nil {
		return progress, err
	}
	progress.Bridges = len(bridges)
	bridgeAddress, bridgeRef := map[string]bool{}, map[string]bool{}
	owners := map[string]string{} // address -> node of ours, from the panel's own rows
	for _, bridge := range bridges {
		bridgeAddress[bridge.Address], bridgeRef[bridge.NodeRef] = true, true
		owners[bridge.Address] = bridge.NodeRef
	}
	members := map[string]model.MeshLegacyMember{}
	if db.Migrator().HasTable(&model.MeshLegacyMember{}) {
		var rows []model.MeshLegacyMember
		if err := db.Where("legacy_id = ?", network.ID).Order("id ASC").Find(&rows).Error; err != nil {
			return progress, err
		}
		for _, row := range rows {
			members[row.NodeRef] = row
			owners[row.Address] = row.NodeRef
		}
	}
	var seen []model.MeshLegacySeen
	if db.Migrator().HasTable(&model.MeshLegacySeen{}) {
		if err := db.Where("legacy_id = ? AND last_seen_at >= ?", network.ID, now.Add(-seenRetention)).Find(&seen).Error; err != nil {
			return progress, err
		}
	}
	refOf := func(row model.MeshLegacySeen) string {
		if row.NodeRef != nil {
			return *row.NodeRef
		}
		return owners[row.Address]
	}
	refSet := map[string]bool{}
	for _, row := range seen {
		if ref := refOf(row); ref != "" {
			refSet[ref] = true
		}
	}
	for ref, member := range members {
		if member.State != MemberMigrated {
			refSet[ref] = true
		}
	}
	refs := make([]string, 0, len(refSet))
	for ref := range refSet {
		refs = append(refs, ref)
	}
	sort.Strings(refs)
	statuses, err := statusesOf(db, refs)
	if err != nil {
		return progress, err
	}
	counted, err := nodeOwners(db, refs, now)
	if err != nil {
		return progress, err
	}
	infos := map[string]nodeInfo{}
	itemOf := func(address, ref string, last *time.Time, migrating bool) (LegacyProgressItem, bool) {
		item := LegacyProgressItem{Address: address, NodeRef: ref, LastSeenAt: last, MigratingOut: migrating}
		status, hasStatus := statuses[ref]
		if ref != "" {
			info, done := infos[ref]
			if !done {
				var err error
				if info, err = lookupNode(db, ref); err != nil && !isNotFound(err) {
					return item, false
				}
				infos[ref] = info
			}
			item.NodeName = info.name
			item.Online = hasStatus && now.Sub(status.ReceivedAt) <= statusFresh && reportLists(status.Payload, network)
			item.Local = hasStatus && len(keptLocalItems(status.Payload, network.Name)) > 0
		} else if last != nil {
			item.Online = now.Sub(*last) <= onlineWindow
		}
		return item, true
	}
	included := map[string]bool{} // the nodes of ours that have a row
	migrated := map[string]bool{}
	for _, row := range seen {
		ref := refOf(row)
		if bridgeAddress[row.Address] || (ref != "" && bridgeRef[ref]) {
			continue
		}
		if ref != "" {
			if owner, ok := counted[ref]; ok && owner != network.ID {
				continue
			}
		}
		member, isMember := members[ref]
		status, hasStatus := statuses[ref]
		listed := hasStatus && reportLists(status.Payload, network)
		if ref != "" && isMember && member.State == MemberMigrated && !listed {
			migrated[row.Address] = true
			continue
		}
		last := row.LastSeenAt
		item, ok := itemOf(row.Address, ref, &last, isMember && member.State == MemberMigratingOut && listed)
		if !ok {
			return progress, fmt.Errorf("the node %s cannot be looked up", ref)
		}
		if ref != "" {
			included[ref] = true
		}
		progress.Still.Items = append(progress.Still.Items, item)
	}
	// A member that is in the delivery set but was never seen in the network
	// is not left out: it is about to get the item.
	for ref, member := range members {
		if member.State == MemberMigrated || included[ref] {
			continue
		}
		item, ok := itemOf(member.Address, ref, nil, member.State == MemberMigratingOut)
		if !ok {
			return progress, fmt.Errorf("the node %s cannot be looked up", ref)
		}
		progress.Still.Items = append(progress.Still.Items, item)
	}
	sort.SliceStable(progress.Still.Items, func(i, j int) bool {
		a, errA := netip.ParseAddr(progress.Still.Items[i].Address)
		b, errB := netip.ParseAddr(progress.Still.Items[j].Address)
		if errA != nil || errB != nil {
			return progress.Still.Items[i].Address < progress.Still.Items[j].Address
		}
		return a.Less(b)
	})
	for _, item := range progress.Still.Items {
		if item.Online {
			progress.Still.Online++
		} else {
			progress.Still.Offline++
		}
	}
	progress.Migrated = len(migrated)
	progress.Total = progress.Migrated + progress.Still.Online + progress.Still.Offline
	if progress.LocalUnlisted, err = localUnlisted(db, now); err != nil {
		return progress, err
	}
	progress.Incomplete = progress.LocalUnlisted > 0
	return progress, nil
}

// LegacyProgressOf answers the migration progress of the legacy network id at
// now.
func LegacyProgressOf(ctx context.Context, db *gorm.DB, id uint, now time.Time) (LegacyProgress, error) {
	db = db.WithContext(ctx)
	var network model.MeshLegacyNetwork
	if err := findLegacy(db, id, &network, false); err != nil {
		return LegacyProgress{}, err
	}
	return legacyProgress(db, network, now)
}
