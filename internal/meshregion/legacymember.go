package meshregion

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/AnixOps/anix-control/sdk/agentcontrol"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"gorm.io/gorm"
)

// Members of a legacy network's delivery set (migration 0065, spec section
// 15.11.3 item 1). The delivery set is the bridges plus the nodes that were
// taken over by us and have not migrated yet: a member gets the legacy network
// item (listen and peers on the network's listen_port) but does not forward,
// so its item advertises nothing, its home region network advertises no legacy
// range and it counts in no bridge figure.
//
// A delivered item leaves a node only by migrating the node out (an explicit
// administrator action) or, later, by decommissioning the network. Nothing
// else drops it: not a hold, a platform, a port clash or a changed setting. A
// member row is never deleted; there is no API for that.

// States of a member (v5_mesh_legacy_member.state).
const (
	// MemberActive: the node is in the delivery set.
	MemberActive = "active"
	// MemberMigratingOut: the migration out was requested. The node no longer
	// gets the item (unless Phase is PhaseReplacing), and is shown as
	// migrating out until its report no longer lists the network.
	MemberMigratingOut = "migrating_out"
	// MemberMigrated: the node's report no longer lists the network.
	MemberMigrated = "migrated"
)

// PhaseReplacing is the phase of a migrating out member whose host still keeps
// a local network of the same name (legacy-local*): the panel item keeps being
// delivered until the report no longer lists the local one (the panel item
// replaced it), and only then is withdrawn.
const PhaseReplacing = "replacing"

// maxMemberBatch bounds the nodes of one request.
const maxMemberBatch = 200

// Errors of the migration out; the handler gives each its own code.
var (
	// ErrBridgeCannotMigrate: a bridge is not migrated out on its own; it is
	// handled when the network is decommissioned.
	ErrBridgeCannotMigrate = errors.New("legacy_bridge_cannot_migrate")
	// ErrMigrateRegionNotRunning: the latest fresh report does not show the
	// region network of the node running, so the node must not leave the
	// legacy network yet.
	ErrMigrateRegionNotRunning = errors.New("legacy_migrate_region_not_running")
	// ErrMigrateNeedsKeep: the node keeps a local network of the same name and
	// its Agent does not list mesh_legacy_keep, so the panel item cannot
	// replace it.
	ErrMigrateNeedsKeep = errors.New("legacy_migrate_needs_keep")
	// ErrMigrateNameAmbiguous: the name of the kept local network is the name of
	// several legacy networks, so the panel cannot tell which one replaces it.
	ErrMigrateNameAmbiguous = errors.New("legacy_migrate_name_ambiguous")
	// ErrMemberAddressMismatch: the node's kept local network of the legacy
	// network's name reports another address than the one requested; the
	// reported one is the node's address in the network.
	ErrMemberAddressMismatch = errors.New("legacy_member_address_mismatch")
	// ErrRegionHasLegacyNodes: a region cannot be disabled while a node homed in
	// it bridges, or is a delivered member of, a legacy network that is not
	// decommissioned: disabling would withdraw the item from the node.
	ErrRegionHasLegacyNodes = errors.New("legacy_region_has_legacy_nodes")
)

// LegacyMemberInput names a node and its virtual address in the legacy network.
// Address is required to add a member; when migrating out a node that keeps a
// local network of the same name it may be left out (the reported address of
// the local network is used).
type LegacyMemberInput struct {
	NodeRef string `json:"node_ref"`
	Address string `json:"address"`
}

// LegacyMembersRequest is the body of the member requests: one node (node_ref
// and address), or several: members (node_ref and address each) or node_refs
// (nodes without an address, for migrating out).
type LegacyMembersRequest struct {
	NodeRef  string              `json:"node_ref"`
	Address  string              `json:"address"`
	NodeRefs []string            `json:"node_refs"`
	Members  []LegacyMemberInput `json:"members"`
}

// Inputs answers the nodes of the request in order: members, node_refs, then
// the single node.
func (r LegacyMembersRequest) Inputs() []LegacyMemberInput {
	inputs := append([]LegacyMemberInput{}, r.Members...)
	for _, ref := range r.NodeRefs {
		inputs = append(inputs, LegacyMemberInput{NodeRef: ref})
	}
	if strings.TrimSpace(r.NodeRef) != "" || strings.TrimSpace(r.Address) != "" {
		inputs = append(inputs, LegacyMemberInput{NodeRef: r.NodeRef, Address: r.Address})
	}
	return inputs
}

// LegacyMemberView is a member with its node, region and platform.
type LegacyMemberView struct {
	model.MeshLegacyMember
	NodeName   string `json:"node_name"`
	RegionID   uint   `json:"region_id"`
	RegionCode string `json:"region_code"`
	// Platform is the operating system of the node as GOOS names it (see
	// LegacyBridgeView); empty when unknown. A member need not run Linux, the
	// page only hints at a known other system.
	Platform string `json:"platform"`
	// Reported: the node's latest report still lists the network (an item
	// with the network's code, or a local one with its name).
	Reported bool `json:"reported"`
	// UnmanagedReason: while the member is replacing, why the Agent does not
	// end it (the reason of the legacy_network_unmanaged alert on the network's
	// item: name_taken, port_conflict, kept, config_permission, config_invalid
	// or config_io); empty otherwise.
	UnmanagedReason string `json:"unmanaged_reason"`
}

// LegacyMigrateResult is the outcome for one node of a migration out.
type LegacyMigrateResult struct {
	Member model.MeshLegacyMember `json:"member"`
	// Replacing: the node keeps a local network of the same name, so the item
	// keeps being delivered until the local one is gone.
	Replacing bool `json:"replacing"`
	// Added: the node was not in the delivery set and was put in it (the
	// replacing case).
	Added bool `json:"added"`
}

// deliveredMemberRows answers the members of the delivery set, optionally of
// one node (nodeRef not empty) or one network (legacyID not 0), by id.
func deliveredMemberRows(db *gorm.DB, nodeRef string, legacyID uint) ([]model.MeshLegacyMember, error) {
	if !db.Migrator().HasTable(&model.MeshLegacyMember{}) {
		return nil, nil
	}
	query := db.Where("(state = ? OR (state = ? AND phase = ?))", MemberActive, MemberMigratingOut, PhaseReplacing)
	if nodeRef != "" {
		query = query.Where("node_ref = ?", nodeRef)
	}
	if legacyID != 0 {
		query = query.Where("legacy_id = ?", legacyID)
	}
	var rows []model.MeshLegacyMember
	if err := query.Order("id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// reportedNet is a network of a "mesh.status" report. Peers are the peers
// that are reachable now, by their virtual address.
type reportedNet struct {
	ID      string          `json:"id"`
	Name    string          `json:"name"`
	Kind    json.RawMessage `json:"kind"`
	Running bool            `json:"running"`
	Address string          `json:"address"`
	Peers   []struct {
		Address string `json:"address"`
	} `json:"peers"`
	Alerts []struct {
		Code   string `json:"code"`
		Reason string `json:"reason"`
	} `json:"alerts"`
}

// unmanagedReason answers the reason of the legacy_network_unmanaged alert the
// node's report carries on the item of the network (the one the panel
// delivers), when it is one the panel knows: why a replacement does not end
// (name_taken, port_conflict, kept, config_*). Empty when there is none.
func unmanagedReason(payload string, network model.MeshLegacyNetwork) string {
	for _, item := range reportedNets(payload) {
		if item.ID != network.Code {
			continue
		}
		for _, alert := range item.Alerts {
			if alert.Code != AlertLegacyNetworkUnmanaged {
				continue
			}
			switch alert.Reason {
			case ReasonConfigPermission, ReasonConfigInvalid, ReasonConfigIO, ReasonNameTaken, ReasonPortConflict, ReasonKept:
				return alert.Reason
			}
		}
	}
	return ""
}

func reportedNets(payload string) []reportedNet {
	var shape struct {
		Networks []reportedNet `json:"networks"`
	}
	if payload == "" || json.Unmarshal([]byte(payload), &shape) != nil {
		return nil
	}
	return shape.Networks
}

// keptLocalItems are the kept local networks (legacy-local*) of a report whose
// name is name, byte for byte.
func keptLocalItems(payload, name string) []reportedNet {
	var found []reportedNet
	for _, network := range reportedNets(payload) {
		if isLegacyLocalID(network.ID) && network.Name == name {
			found = append(found, network)
		}
	}
	return found
}

// reportLists tells whether a report still lists the legacy network: an item
// with its code, or a kept local one with its name.
func reportLists(payload string, network model.MeshLegacyNetwork) bool {
	for _, item := range reportedNets(payload) {
		if item.ID == network.Code || (isLegacyLocalID(item.ID) && item.Name == network.Name) {
			return true
		}
	}
	return false
}

func bareAddr(address string) string {
	address, _, _ = strings.Cut(strings.TrimSpace(address), "/")
	return address
}

// checkMemberAddress checks that raw is a host address of the legacy network
// that no bridge and no other member of it has, and answers it in canonical
// form.
func checkMemberAddress(tx *gorm.DB, network model.MeshLegacyNetwork, prefix netip.Prefix, raw, ref, own string, now time.Time) (string, error) {
	address, err := netip.ParseAddr(strings.TrimSpace(raw))
	if err != nil || !address.Is4() || !prefix.Contains(address) ||
		(prefix.Bits() < 31 && (address == prefix.Addr() || address == broadcastOf(prefix))) {
		return "", invalid("address: a host address inside %s", prefix)
	}
	text := address.String()
	var count int64
	if err := tx.Model(&model.MeshLegacyBridge{}).Where("legacy_network_id = ? AND address = ?", network.ID, text).Count(&count).Error; err != nil {
		return "", err
	}
	if count > 0 {
		return "", conflict("the address %s is taken in this legacy network", text)
	}
	if err := tx.Model(&model.MeshLegacyMember{}).Where("legacy_id = ? AND address = ? AND node_ref <> ? AND state <> ?",
		network.ID, text, ref, MemberMigrated).Count(&count).Error; err != nil {
		return "", err
	}
	if count > 0 {
		return "", conflict("the address %s is taken in this legacy network", text)
	}
	if err := checkAddressUnused(tx, network, ref, text, own, now); err != nil {
		return "", err
	}
	return text, nil
}

// checkAddressUnused refuses an address that another node already uses in the
// legacy network: it is a peer in a fresh report of one of the bridges, or it
// was seen within 30 days with no node of ours or another node (the
// membership record). An address the node's own kept local network reports (own)
// is the node's, and an address seen with the node itself is fine.
func checkAddressUnused(tx *gorm.DB, network model.MeshLegacyNetwork, ref, address, own string, now time.Time) error {
	if own == address {
		return nil
	}
	var bridges []model.MeshLegacyBridge
	if err := tx.Where("legacy_network_id = ?", network.ID).Find(&bridges).Error; err != nil {
		return err
	}
	refs := make([]string, 0, len(bridges))
	for _, bridge := range bridges {
		refs = append(refs, bridge.NodeRef)
	}
	statuses, err := statusesOf(tx, refs)
	if err != nil {
		return err
	}
	for _, status := range statuses {
		if now.Sub(status.ReceivedAt) > statusFresh {
			continue
		}
		if _, peers, running := reportedLegacyPeers(status.Payload, network.Code); running && contains(peers, address) {
			return conflict("the address %s is used by another node of this legacy network", address)
		}
	}
	if !tx.Migrator().HasTable(&model.MeshLegacySeen{}) {
		return nil
	}
	var seen []model.MeshLegacySeen
	if err := tx.Where("legacy_id = ? AND address = ? AND last_seen_at >= ?", network.ID, address, now.Add(-seenRetention)).Find(&seen).Error; err != nil {
		return err
	}
	for _, row := range seen {
		if row.NodeRef == nil || *row.NodeRef != ref {
			return conflict("the address %s is used by another node of this legacy network", address)
		}
	}
	return nil
}

// reportedLocalAddress answers the address the kept local network of the
// network's name reports in payload, canonical, "" for none.
func reportedLocalAddress(payload string, network model.MeshLegacyNetwork) string {
	for _, item := range keptLocalItems(payload, network.Name) {
		if address, err := netip.ParseAddr(bareAddr(item.Address)); err == nil && address.Is4() {
			return address.String()
		}
	}
	return ""
}

// resolveMemberAddress answers the address a member gets: the address the
// node's kept local network of the network's name reports wins, and a requested
// address that differs is refused (ErrMemberAddressMismatch); without a
// reported address the requested one is used.
func resolveMemberAddress(payload string, network model.MeshLegacyNetwork, ref, requested string) (address, own string, err error) {
	own = reportedLocalAddress(payload, network)
	raw := strings.TrimSpace(requested)
	if own == "" {
		return raw, "", nil
	}
	if raw == "" {
		return own, own, nil
	}
	if given, parseErr := netip.ParseAddr(raw); parseErr == nil && given.String() != own {
		return "", own, fmt.Errorf("%w: the local network of %s reports the address %s", ErrMemberAddressMismatch, ref, own)
	}
	return raw, own, nil
}

// payloadOf answers the latest report of the node, "" for none.
func payloadOf(tx *gorm.DB, ref string) (string, error) {
	statuses, err := statusesOf(tx, []string{ref})
	return statuses[ref].Payload, err
}

// checkMemberJoin checks that the node may join the delivery set of network:
// it is in a region, does not bridge the network, is a member of no other
// network's delivery set, and nothing else the panel knows listens on the
// network's port there.
func checkMemberJoin(tx *gorm.DB, network model.MeshLegacyNetwork, ref string) error {
	if err := refuseBigCloud(tx, ref); err != nil {
		return err
	}
	if _, err := homeOf(forUpdate(tx), ref); err != nil {
		return err
	}
	var count int64
	if err := tx.Model(&model.MeshLegacyBridge{}).Where("legacy_network_id = ? AND node_ref = ?", network.ID, ref).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return conflict("the node is a bridge of this legacy network")
	}
	if err := tx.Model(&model.MeshLegacyMember{}).Where("node_ref = ? AND legacy_id <> ? AND (state = ? OR (state = ? AND phase = ?))",
		ref, network.ID, MemberActive, MemberMigratingOut, PhaseReplacing).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return conflict("the node is in the delivery set of another legacy network")
	}
	return checkNodePort(tx, ref, network.ListenPort)
}

// parseMemberRef reads a node reference of a request.
func parseMemberRef(raw string) (string, error) {
	node, err := agentcontrol.ParseAgentNode(strings.TrimSpace(raw))
	if err != nil {
		return "", invalid("node_ref: proxy-<id> or forward-<id>")
	}
	return node.String(), nil
}

// memberOf answers the member row of the node in the network, nil for none.
func memberOf(tx *gorm.DB, legacyID uint, ref string) (*model.MeshLegacyMember, error) {
	var rows []model.MeshLegacyMember
	if err := forUpdate(tx).Where("legacy_id = ? AND node_ref = ?", legacyID, ref).Limit(1).Find(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

// checkBatch refuses an empty or too large batch and a node twice in it.
func checkBatch(inputs []LegacyMemberInput) ([]string, error) {
	if len(inputs) == 0 {
		return nil, invalid("node_ref: at least one node is expected")
	}
	if len(inputs) > maxMemberBatch {
		return nil, invalid("node_ref: at most %d nodes in one request", maxMemberBatch)
	}
	refs := make([]string, 0, len(inputs))
	seen := map[string]bool{}
	for _, input := range inputs {
		ref, err := parseMemberRef(input.NodeRef)
		if err != nil {
			return nil, err
		}
		if seen[ref] {
			return nil, invalid("node_ref: %s is listed twice", ref)
		}
		seen[ref] = true
		refs = append(refs, ref)
	}
	return refs, nil
}

// AddLegacyMembers puts the nodes in the delivery set of the legacy network id,
// all or none. A node that migrated out of the network before is put back
// (active again, the network item is delivered again).
func AddLegacyMembers(ctx context.Context, db *gorm.DB, id uint, inputs []LegacyMemberInput, now time.Time) ([]model.MeshLegacyMember, error) {
	refs, err := checkBatch(inputs)
	if err != nil {
		return nil, err
	}
	var rows []model.MeshLegacyMember
	err = change(ctx, db, func(tx *gorm.DB) error {
		rows = rows[:0]
		if err := lockAddressPlan(tx); err != nil {
			return err
		}
		var network model.MeshLegacyNetwork
		if err := findLegacy(tx, id, &network, true); err != nil {
			return err
		}
		if err := decommissioning(network); err != nil {
			return err
		}
		prefix, err := netip.ParsePrefix(network.CIDR)
		if err != nil {
			return fmt.Errorf("legacy network %q: %w", network.Code, err)
		}
		for i, input := range inputs {
			ref := refs[i]
			existing, err := memberOf(tx, id, ref)
			if err != nil {
				return err
			}
			if existing != nil && existing.State != MemberMigrated {
				return conflict("%s is a member of this legacy network already", ref)
			}
			if err := checkMemberJoin(tx, network, ref); err != nil {
				return err
			}
			payload, err := payloadOf(tx, ref)
			if err != nil {
				return err
			}
			requested, own, err := resolveMemberAddress(payload, network, ref, input.Address)
			if err != nil {
				return err
			}
			address, err := checkMemberAddress(tx, network, prefix, requested, ref, own, now)
			if err != nil {
				return err
			}
			if existing != nil {
				// Back again: the item is delivered again, which also takes the
				// network off the Agent's list of withdrawn ones.
				if err := tx.Model(&model.MeshLegacyMember{}).Where("id = ?", existing.ID).Updates(map[string]any{
					"address": address, "state": MemberActive, "phase": gorm.Expr("NULL"), "added_at": now,
					"migrate_requested_at": gorm.Expr("NULL"), "migrated_at": gorm.Expr("NULL"),
				}).Error; err != nil {
					return err
				}
				existing.Address, existing.State, existing.Phase, existing.AddedAt = address, MemberActive, nil, now
				existing.MigrateRequestedAt, existing.MigratedAt = nil, nil
				rows = append(rows, *existing)
				continue
			}
			row := model.MeshLegacyMember{LegacyID: id, NodeRef: ref, Address: address, State: MemberActive, AddedAt: now}
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
			rows = append(rows, row)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// MigrateOutLegacyMembers migrates the nodes out of the legacy network id, all
// or none:
//
//   - a bridge is refused (ErrBridgeCannotMigrate);
//   - the node's latest fresh report must show the network of its home region
//     running (ErrMigrateRegionNotRunning);
//   - an ordinary member becomes migrating_out and the next build leaves the
//     item out;
//   - a node whose report lists a kept local network (legacy-local*) of the
//     network's name keeps being delivered the item (phase replacing, it is
//     put in the delivery set first when it is not in it) until the report no
//     longer lists the local one; it needs mesh_legacy_keep
//     (ErrMigrateNeedsKeep).
//
// A node that is migrating out already is left as it is.
func MigrateOutLegacyMembers(ctx context.Context, db *gorm.DB, id uint, inputs []LegacyMemberInput, now time.Time) ([]LegacyMigrateResult, error) {
	refs, err := checkBatch(inputs)
	if err != nil {
		return nil, err
	}
	var results []LegacyMigrateResult
	err = change(ctx, db, func(tx *gorm.DB) error {
		results = results[:0]
		if err := lockAddressPlan(tx); err != nil {
			return err
		}
		var network model.MeshLegacyNetwork
		if err := findLegacy(tx, id, &network, true); err != nil {
			return err
		}
		if err := decommissioning(network); err != nil {
			return err
		}
		prefix, err := netip.ParsePrefix(network.CIDR)
		if err != nil {
			return fmt.Errorf("legacy network %q: %w", network.Code, err)
		}
		for i, input := range inputs {
			result, err := migrateOutOne(tx, network, prefix, refs[i], input.Address, now)
			if err != nil {
				return err
			}
			results = append(results, result)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return results, nil
}

func migrateOutOne(tx *gorm.DB, network model.MeshLegacyNetwork, prefix netip.Prefix, ref, requested string, now time.Time) (LegacyMigrateResult, error) {
	var none LegacyMigrateResult
	var count int64
	if err := tx.Model(&model.MeshLegacyBridge{}).Where("legacy_network_id = ? AND node_ref = ?", network.ID, ref).Count(&count).Error; err != nil {
		return none, err
	}
	if count > 0 {
		return none, fmt.Errorf("%w: %s bridges this legacy network and is handled when the network is decommissioned", ErrBridgeCannotMigrate, ref)
	}
	member, err := memberOf(tx, network.ID, ref)
	if err != nil {
		return none, err
	}
	home, err := homeOf(tx, ref)
	if err != nil {
		return none, err
	}
	var regions []model.MeshRegion
	if err := tx.Select("code").Where("id = ?", home.RegionID).Limit(1).Find(&regions).Error; err != nil {
		return none, err
	}
	var statuses []model.MeshStatus
	if err := tx.Where("node_ref = ?", ref).Limit(1).Find(&statuses).Error; err != nil {
		return none, err
	}
	payload := ""
	if len(statuses) > 0 {
		payload = statuses[0].Payload
	}
	kept := keptLocalItems(payload, network.Name)

	// The member's state is checked before the report is: a node that is
	// migrating out already is left as it is, and one that migrated out is
	// refused (unless a kept local network of the name puts it back below).
	if member != nil && member.State == MemberMigratingOut {
		return LegacyMigrateResult{Member: *member, Replacing: member.Phase != nil && *member.Phase == PhaseReplacing}, nil
	}
	if member != nil && member.State == MemberMigrated && len(kept) == 0 {
		return none, conflict("%s migrated out of this legacy network already", ref)
	}
	if len(regions) == 0 || len(statuses) == 0 || now.Sub(statuses[0].ReceivedAt) > statusFresh || !legacyRunning(payload, regions[0].Code) {
		return none, fmt.Errorf("%w: the network of the home region of %s is not reported running by a recent report", ErrMigrateRegionNotRunning, ref)
	}

	if len(kept) == 0 {
		if member == nil {
			return none, fmt.Errorf("%w: %s is not a member of this legacy network", ErrNotFound, ref)
		}
		if err := tx.Model(&model.MeshLegacyMember{}).Where("id = ?", member.ID).Updates(map[string]any{
			"state": MemberMigratingOut, "phase": gorm.Expr("NULL"), "migrate_requested_at": now,
		}).Error; err != nil {
			return none, err
		}
		member.State, member.Phase, member.MigrateRequestedAt = MemberMigratingOut, nil, &now
		return LegacyMigrateResult{Member: *member}, nil
	}

	// The host keeps a local network of this name: the panel never delivered
	// the item, so there is nothing to withdraw yet. It is delivered first, and
	// withdrawn when the report no longer lists the local one.
	if !readLocalReport(payload).keep {
		return none, fmt.Errorf("%w: the Agent of %s does not list mesh_legacy_keep; upgrade it first", ErrMigrateNeedsKeep, ref)
	}
	var same int64
	if err := tx.Model(&model.MeshLegacyNetwork{}).Where("name = ?", network.Name).Count(&same).Error; err != nil {
		return none, err
	}
	if same > 1 {
		return none, fmt.Errorf("%w: several legacy networks have the name of the local network on %s", ErrMigrateNameAmbiguous, ref)
	}
	phase := PhaseReplacing
	if member != nil && member.State == MemberActive {
		if err := tx.Model(&model.MeshLegacyMember{}).Where("id = ?", member.ID).Updates(map[string]any{
			"state": MemberMigratingOut, "phase": phase, "migrate_requested_at": now,
		}).Error; err != nil {
			return none, err
		}
		member.State, member.Phase, member.MigrateRequestedAt = MemberMigratingOut, &phase, &now
		return LegacyMigrateResult{Member: *member, Replacing: true}, nil
	}
	// Not in the delivery set (or migrated out before): put it in, at the
	// address the local network reports unless the request gives one.
	if err := checkMemberJoin(tx, network, ref); err != nil {
		return none, err
	}
	raw, own, err := resolveMemberAddress(payload, network, ref, requested)
	if err != nil {
		return none, err
	}
	if raw == "" {
		return none, invalid("address: the local network of %s reports no address; give the address of the node in this legacy network", ref)
	}
	address, err := checkMemberAddress(tx, network, prefix, raw, ref, own, now)
	if err != nil {
		return none, err
	}
	if member != nil {
		if err := tx.Model(&model.MeshLegacyMember{}).Where("id = ?", member.ID).Updates(map[string]any{
			"address": address, "state": MemberMigratingOut, "phase": phase, "added_at": now,
			"migrate_requested_at": now, "migrated_at": gorm.Expr("NULL"),
		}).Error; err != nil {
			return none, err
		}
		member.Address, member.State, member.Phase, member.AddedAt = address, MemberMigratingOut, &phase, now
		member.MigrateRequestedAt, member.MigratedAt = &now, nil
		return LegacyMigrateResult{Member: *member, Replacing: true, Added: true}, nil
	}
	row := model.MeshLegacyMember{LegacyID: network.ID, NodeRef: ref, Address: address, State: MemberMigratingOut, Phase: &phase,
		AddedAt: now, MigrateRequestedAt: &now}
	if err := tx.Create(&row).Error; err != nil {
		return none, err
	}
	return LegacyMigrateResult{Member: row, Replacing: true, Added: true}, nil
}

// ListLegacyMembers answers the members of the legacy network id in the order
// they were added.
func ListLegacyMembers(ctx context.Context, db *gorm.DB, id uint) ([]LegacyMemberView, error) {
	db = db.WithContext(ctx)
	var network model.MeshLegacyNetwork
	if err := findLegacy(db, id, &network, false); err != nil {
		return nil, err
	}
	var rows []model.MeshLegacyMember
	if err := db.Where("legacy_id = ?", id).Order("id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	refs := make([]string, 0, len(rows))
	for _, row := range rows {
		refs = append(refs, row.NodeRef)
	}
	payloads := map[string]string{}
	if len(refs) > 0 {
		var statuses []model.MeshStatus
		if err := db.Select("node_ref", "payload").Where("node_ref IN ?", refs).Find(&statuses).Error; err != nil {
			return nil, err
		}
		for _, status := range statuses {
			payloads[status.NodeRef] = status.Payload
		}
	}
	platforms, err := nodePlatforms(db, refs, payloads)
	if err != nil {
		return nil, err
	}
	homes, err := homeRegions(db)
	if err != nil {
		return nil, err
	}
	var regions []model.MeshRegion
	if err := db.Find(&regions).Error; err != nil {
		return nil, err
	}
	codes := map[uint]string{}
	for _, region := range regions {
		codes[region.ID] = region.Code
	}
	answer := make([]LegacyMemberView, 0, len(rows))
	for _, row := range rows {
		info, err := lookupNode(db, row.NodeRef)
		if err != nil && !isNotFound(err) {
			return nil, err
		}
		view := LegacyMemberView{MeshLegacyMember: row, NodeName: info.name, RegionID: homes[row.NodeRef], RegionCode: codes[homes[row.NodeRef]],
			Platform: platforms[row.NodeRef], Reported: reportLists(payloads[row.NodeRef], network)}
		if row.State == MemberMigratingOut && row.Phase != nil && *row.Phase == PhaseReplacing {
			view.UnmanagedReason = unmanagedReason(payloads[row.NodeRef], network)
		}
		answer = append(answer, view)
	}
	return answer, nil
}

// settleLegacyMembers applies a node's new report to its migrating out members:
//
//   - in the replacing phase, once the report lists no kept local network of the
//     network's name and shows the panel item running, the item is withdrawn
//     (the phase is cleared and the node and the nodes that point to it are
//     rebuilt);
//   - otherwise, once the report no longer lists the network, the member is
//     migrated.
func settleLegacyMembers(ctx context.Context, db *gorm.DB, nodeRef, payload string, now time.Time) error {
	if !db.Migrator().HasTable(&model.MeshLegacyMember{}) {
		return nil
	}
	var rows []model.MeshLegacyMember
	if err := db.Where("node_ref = ? AND state = ?", nodeRef, MemberMigratingOut).Order("id ASC").Find(&rows).Error; err != nil {
		return err
	}
	for _, row := range rows {
		var networks []model.MeshLegacyNetwork
		if err := db.Where("id = ?", row.LegacyID).Limit(1).Find(&networks).Error; err != nil {
			return err
		}
		if len(networks) == 0 {
			continue
		}
		network := networks[0]
		if row.Phase != nil && *row.Phase == PhaseReplacing {
			if len(keptLocalItems(payload, network.Name)) > 0 || !legacyRunning(payload, network.Code) {
				continue
			}
			err := change(ctx, db, func(tx *gorm.DB) error {
				return tx.Model(&model.MeshLegacyMember{}).Where("id = ? AND state = ? AND phase = ?", row.ID, MemberMigratingOut, PhaseReplacing).
					Update("phase", gorm.Expr("NULL")).Error
			})
			if err != nil {
				return err
			}
			continue
		}
		if reportLists(payload, network) {
			continue
		}
		if err := db.WithContext(ctx).Model(&model.MeshLegacyMember{}).Where("id = ? AND state = ? AND phase IS NULL", row.ID, MemberMigratingOut).
			Updates(map[string]any{"state": MemberMigrated, "migrated_at": now}).Error; err != nil {
			return err
		}
	}
	return nil
}

// CancelReplaceLegacyMembers takes the nodes out of a replacing phase that does
// not end (the local network of the same name stays, or the panel item does not
// run), all or none: the member becomes active again and migrate_requested_at is
// cleared. Only a migrating out member in the replacing phase can be cancelled
// (409 otherwise). The item is delivered the whole time, so nothing is
// withdrawn.
func CancelReplaceLegacyMembers(ctx context.Context, db *gorm.DB, id uint, inputs []LegacyMemberInput) ([]model.MeshLegacyMember, error) {
	refs, err := checkBatch(inputs)
	if err != nil {
		return nil, err
	}
	var rows []model.MeshLegacyMember
	err = change(ctx, db, func(tx *gorm.DB) error {
		rows = rows[:0]
		var network model.MeshLegacyNetwork
		if err := findLegacy(tx, id, &network, true); err != nil {
			return err
		}
		if err := decommissioning(network); err != nil {
			return err
		}
		for _, ref := range refs {
			member, err := memberOf(tx, id, ref)
			if err != nil {
				return err
			}
			if member == nil {
				return fmt.Errorf("%w: %s is not a member of this legacy network", ErrNotFound, ref)
			}
			if member.State != MemberMigratingOut || member.Phase == nil || *member.Phase != PhaseReplacing {
				return conflict("%s is not replacing a local network", ref)
			}
			if err := tx.Model(&model.MeshLegacyMember{}).Where("id = ?", member.ID).Updates(map[string]any{
				"state": MemberActive, "phase": gorm.Expr("NULL"), "migrate_requested_at": gorm.Expr("NULL"),
			}).Error; err != nil {
				return err
			}
			member.State, member.Phase, member.MigrateRequestedAt = MemberActive, nil, nil
			rows = append(rows, *member)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// checkRegionLegacyNodes refuses to disable a region while a node homed in it
// bridges, or is a delivered member of, a legacy network that is not being
// decommissioned: a disabled region delivers no network to its nodes, which
// would withdraw the legacy item. A network that is being withdrawn or is done
// does not block.
func checkRegionLegacyNodes(tx *gorm.DB, regionID uint) error {
	var homed []string
	if err := tx.Model(&model.MeshMember{}).Where("region_id = ? AND home = ?", regionID, true).Pluck("node_ref", &homed).Error; err != nil {
		return err
	}
	if len(homed) == 0 {
		return nil
	}
	var networks []model.MeshLegacyNetwork
	if err := tx.Where("decommission_state = ?", "").Find(&networks).Error; err != nil {
		return err
	}
	codes := map[uint]string{}
	for _, network := range networks {
		codes[network.ID] = network.Code
	}
	if len(codes) == 0 {
		return nil
	}
	refuse := func(ref string, legacyID uint) error {
		return fmt.Errorf("%w: %s bridges or is a delivered member of the legacy network %q; migrate the members out or decommission the network first",
			ErrRegionHasLegacyNodes, ref, codes[legacyID])
	}
	var bridges []model.MeshLegacyBridge
	if err := tx.Where("node_ref IN ?", homed).Order("id ASC").Find(&bridges).Error; err != nil {
		return err
	}
	for _, bridge := range bridges {
		if _, live := codes[bridge.LegacyNetworkID]; live {
			return refuse(bridge.NodeRef, bridge.LegacyNetworkID)
		}
	}
	delivering, err := deliveredMemberRows(tx, "", 0)
	if err != nil {
		return err
	}
	for _, member := range delivering {
		if _, live := codes[member.LegacyID]; live && contains(homed, member.NodeRef) {
			return refuse(member.NodeRef, member.LegacyID)
		}
	}
	return nil
}
