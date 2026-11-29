package meshregion

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/AnixOps/anix-control/v5/internal/model"
	"gorm.io/gorm"
)

// Decommissioning a legacy network (migration 0066, spec section 15.11.3
// item 4). The panel only says when the conditions hold; an administrator
// confirms. Once confirmed the network is delivered to nobody (a withdrawal an
// administrator asked for, so no hold), its bridge and member rows are kept,
// and the network key is deleted only after every node of the confirmation set
// reports that it no longer has the network. Until then the decommissioning can
// be cancelled.

// States of a decommissioning (v5_mesh_legacy_network.decommission_state).
const (
	// DecommissionWithdrawing: confirmed; the network is delivered to nobody
	// and the key is kept until the nodes confirm.
	DecommissionWithdrawing = "withdrawing"
	// DecommissionDone: every node confirmed and the key is deleted.
	DecommissionDone = "done"
)

// readyAfter is how long the conditions must hold without a break before the
// panel offers the decommissioning.
const readyAfter = 24 * time.Hour

// Codes of the conditions of a decommissioning (LegacyReadyCondition.Code).
const (
	// ReadyBridgesPresent: the network has at least one bridge node.
	ReadyBridgesPresent = "bridges_present"
	// ReadyBridgesReporting: every bridge node's latest report is fresh.
	ReadyBridgesReporting = "bridges_reporting"
	// ReadyNoMembersRemaining: no address is still in the network (online or
	// offline).
	ReadyNoMembersRemaining = "no_members_remaining"
	// ReadyStatisticsComplete: no node keeps a local network the panel cannot
	// attribute to a legacy network.
	ReadyStatisticsComplete = "statistics_complete"
)

// Errors of the decommissioning; the handler gives each its own code.
var (
	// ErrDecommissionNotReady: the conditions do not hold, or have not held for
	// 24 hours.
	ErrDecommissionNotReady = errors.New("legacy_decommission_not_ready")
	// ErrDecommissionDone: the decommissioning is done and cannot be cancelled.
	ErrDecommissionDone = errors.New("legacy_decommission_done")
	// ErrDecommissioning: the network is being decommissioned (or is), so it
	// takes no new bridge, member or migration out, and no new key or port.
	ErrDecommissioning = errors.New("legacy_decommissioning")
	// ErrDeleteNotDecommissioned: the network was delivered and is not
	// decommissioned, so it is not deleted.
	ErrDeleteNotDecommissioned = errors.New("legacy_delete_not_decommissioned")
	// ErrBridgeDelivered: the bridge's node has the network item; it leaves the
	// node by decommissioning the network.
	ErrBridgeDelivered = errors.New("legacy_bridge_delivered")
)

// decommissioning refuses a network that is being decommissioned or is.
func decommissioning(network model.MeshLegacyNetwork) error {
	if network.DecommissionState != "" {
		return fmt.Errorf("%w: the legacy network %q is %s", ErrDecommissioning, network.Code, network.DecommissionState)
	}
	return nil
}

// LegacyReadyCondition is one condition of the decommissioning.
type LegacyReadyCondition struct {
	Code string `json:"code"`
	Met  bool   `json:"met"`
}

// LegacyReadiness is whether the network may be decommissioned.
type LegacyReadiness struct {
	Conditions []LegacyReadyCondition `json:"conditions"`
	// Met: every condition holds now.
	Met bool `json:"met"`
	// ReadySince is when they began to hold without a break; ReadyAt is 24
	// hours later; Ready: that time has come.
	ReadySince *time.Time `json:"ready_since"`
	ReadyAt    *time.Time `json:"ready_at"`
	Ready      bool       `json:"ready"`
}

// legacyReadiness evaluates the conditions of the network at now and keeps the
// time they began to hold. They hold when the network has a bridge, every
// bridge's latest report is fresh, no address is still in the network and the
// statistics are complete. A break clears the time; so does a gap longer than a
// report's freshness since the last evaluation (a missed report). A network
// that is being decommissioned or is is not evaluated.
func legacyReadiness(db *gorm.DB, network model.MeshLegacyNetwork, now time.Time) (LegacyReadiness, error) {
	answer := LegacyReadiness{Conditions: []LegacyReadyCondition{}}
	if network.DecommissionState != "" {
		return answer, nil
	}
	progress, err := legacyProgress(db, network, now)
	if err != nil {
		return answer, err
	}
	var bridges []model.MeshLegacyBridge
	if err := db.Where("legacy_network_id = ?", network.ID).Find(&bridges).Error; err != nil {
		return answer, err
	}
	refs := make([]string, 0, len(bridges))
	for _, bridge := range bridges {
		refs = append(refs, bridge.NodeRef)
	}
	statuses, err := statusesOf(db, refs)
	if err != nil {
		return answer, err
	}
	reporting := len(bridges) > 0
	for _, ref := range refs {
		if status, ok := statuses[ref]; !ok || now.Sub(status.ReceivedAt) > statusFresh {
			reporting = false
		}
	}
	answer.Conditions = []LegacyReadyCondition{
		{Code: ReadyBridgesPresent, Met: len(bridges) > 0},
		{Code: ReadyBridgesReporting, Met: reporting},
		{Code: ReadyNoMembersRemaining, Met: progress.Still.Online+progress.Still.Offline == 0},
		{Code: ReadyStatisticsComplete, Met: !progress.Incomplete},
	}
	answer.Met = true
	for _, condition := range answer.Conditions {
		answer.Met = answer.Met && condition.Met
	}
	since := network.ReadySince
	if network.ReadyCheckedAt != nil && now.Sub(*network.ReadyCheckedAt) > statusFresh {
		since = nil
	}
	switch {
	case !answer.Met:
		since = nil
	case since == nil:
		at := now
		since = &at
	}
	columns := map[string]any{"ready_checked_at": now, "ready_since": gorm.Expr("NULL")}
	if since != nil {
		columns["ready_since"] = *since
	}
	// UpdateColumns: the evaluation is not a change of the network.
	if err := db.Model(&model.MeshLegacyNetwork{}).Where("id = ?", network.ID).UpdateColumns(columns).Error; err != nil {
		return answer, err
	}
	answer.ReadySince = since
	if since != nil {
		at := since.Add(readyAfter)
		answer.ReadyAt = &at
		answer.Ready = !now.Before(at)
	}
	return answer, nil
}

// evaluateAfterReport evaluates the networks the reporting node bridges. A
// bridge reports about every minute, so the evaluation follows the reports
// that matter; a failure is logged and never fails the report.
func evaluateAfterReport(db *gorm.DB, nodeRef string, now time.Time) {
	var ids []uint
	if err := db.Model(&model.MeshLegacyBridge{}).Where("node_ref = ?", nodeRef).Pluck("legacy_network_id", &ids).Error; err != nil || len(ids) == 0 {
		if err != nil {
			slog.Warn("mesh: the decommission readiness of a legacy network was not evaluated", "node", nodeRef, "error", err)
		}
		return
	}
	var networks []model.MeshLegacyNetwork
	if err := db.Where("id IN ? AND decommission_state = ?", ids, "").Find(&networks).Error; err != nil {
		slog.Warn("mesh: the decommission readiness of a legacy network was not evaluated", "node", nodeRef, "error", err)
		return
	}
	for _, network := range networks {
		if _, err := legacyReadiness(db, network, now); err != nil {
			slog.Warn("mesh: the decommission readiness of a legacy network was not evaluated", "code", network.Code, "node", nodeRef, "error", err)
		}
	}
}

// confirmationSet reads the node references recorded when the decommissioning
// was confirmed.
func confirmationSet(network model.MeshLegacyNetwork) []string {
	var refs []string
	for _, ref := range strings.Split(network.DecommissionNodes, ",") {
		if ref = strings.TrimSpace(ref); ref != "" {
			refs = append(refs, ref)
		}
	}
	return refs
}

// pendingNodes answers the nodes of the confirmation set that have not
// confirmed: one has when its latest report was received after the
// decommissioning was confirmed and no longer lists the network. A node that
// never reported, or reports the network still, is waited for.
func pendingNodes(db *gorm.DB, network model.MeshLegacyNetwork) ([]string, error) {
	refs := confirmationSet(network)
	statuses, err := statusesOf(db, refs)
	if err != nil {
		return nil, err
	}
	var pending []string
	for _, ref := range refs {
		status, ok := statuses[ref]
		if ok && network.DecommissionRequestedAt != nil && !status.ReceivedAt.Before(*network.DecommissionRequestedAt) && !reportLists(status.Payload, network) {
			continue
		}
		pending = append(pending, ref)
	}
	sort.Strings(pending)
	return pending, nil
}

// settleDecommission finishes the decommissioning of a network that is being
// withdrawn once no node of its confirmation set is pending: the network key is
// deleted (secret_sealed is emptied, secret_deleted_at recorded), the state
// becomes done and the members become migrated. It answers the nodes still
// pending, none when the network is done.
func settleDecommission(ctx context.Context, db *gorm.DB, network model.MeshLegacyNetwork, now time.Time) ([]string, error) {
	if network.DecommissionState != DecommissionWithdrawing {
		return nil, nil
	}
	db = db.WithContext(ctx)
	pending, err := pendingNodes(db, network)
	if err != nil || len(pending) > 0 {
		return pending, err
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		var row model.MeshLegacyNetwork
		if err := findLegacy(tx, network.ID, &row, true); err != nil {
			return err
		}
		// Cancelled, or cancelled and confirmed again, meanwhile.
		if row.DecommissionState != DecommissionWithdrawing || row.DecommissionRequestedAt == nil || network.DecommissionRequestedAt == nil ||
			!row.DecommissionRequestedAt.Equal(*network.DecommissionRequestedAt) {
			return nil
		}
		if err := tx.Model(&model.MeshLegacyNetwork{}).Where("id = ?", row.ID).Updates(map[string]any{
			"secret_sealed": "", "secret_deleted_at": now, "decommission_state": DecommissionDone, "updated_at": now,
		}).Error; err != nil {
			return err
		}
		if !tx.Migrator().HasTable(&model.MeshLegacyMember{}) {
			return nil
		}
		return tx.Model(&model.MeshLegacyMember{}).Where("legacy_id = ? AND state <> ?", row.ID, MemberMigrated).
			Updates(map[string]any{"state": MemberMigrated, "phase": gorm.Expr("NULL"), "migrated_at": now}).Error
	})
	if err != nil {
		return nil, err
	}
	slog.Info("mesh: a legacy network is decommissioned and its network key is deleted", "code", network.Code)
	return nil, nil
}

// settleAfterReport applies a node's report to the networks that are being
// withdrawn and wait for it; a failure is logged and never fails the report.
func settleAfterReport(ctx context.Context, db *gorm.DB, nodeRef string, now time.Time) {
	var networks []model.MeshLegacyNetwork
	if err := db.Where("decommission_state = ?", DecommissionWithdrawing).Find(&networks).Error; err != nil {
		slog.Warn("mesh: the decommissioning of a legacy network was not settled", "node", nodeRef, "error", err)
		return
	}
	for _, network := range networks {
		if !contains(confirmationSet(network), nodeRef) {
			continue
		}
		if _, err := settleDecommission(ctx, db, network, now); err != nil {
			slog.Warn("mesh: the decommissioning of a legacy network was not settled", "code", network.Code, "node", nodeRef, "error", err)
		}
	}
}

// LegacySeenView is a row of the membership record with its node's name.
type LegacySeenView struct {
	Address     string    `json:"address"`
	NodeRef     string    `json:"node_ref"`
	NodeName    string    `json:"node_name"`
	Source      string    `json:"source"`
	FirstSeenAt time.Time `json:"first_seen_at"`
	LastSeenAt  time.Time `json:"last_seen_at"`
}

// LegacyDecommissionNode is a node of the delivery set (Role bridge or member)
// with the time of its latest report, nil when it never reported.
type LegacyDecommissionNode struct {
	NodeRef      string     `json:"node_ref"`
	NodeName     string     `json:"node_name"`
	Role         string     `json:"role"`
	LastReportAt *time.Time `json:"last_report_at"`
}

// LegacyDecommissionView is the state of the decommissioning of a network.
type LegacyDecommissionView struct {
	// State is empty, withdrawing or done.
	State string `json:"decommission_state"`
	LegacyReadiness
	RequestedAt     *time.Time `json:"decommission_requested_at"`
	SecretDeletedAt *time.Time `json:"secret_deleted_at"`
	// RecentMembers: the addresses seen in the last 30 days.
	RecentMembers []LegacySeenView `json:"recent_members"`
	// OfflineNodes: the nodes of the delivery set (bridges and delivered
	// members) whose latest report is not fresh.
	OfflineNodes []LegacyDecommissionNode `json:"offline_nodes"`
	// PendingNodes: while withdrawing, the nodes of the confirmation set that
	// have not confirmed yet.
	PendingNodes []LegacyDecommissionNode `json:"pending_nodes"`
}

// LegacyDecommissionOf answers the decommissioning state of the network id at
// now. Asking evaluates the conditions and, while the network is withdrawn,
// applies the reports received so far.
func LegacyDecommissionOf(ctx context.Context, db *gorm.DB, id uint, now time.Time) (LegacyDecommissionView, error) {
	db = db.WithContext(ctx)
	var network model.MeshLegacyNetwork
	if err := findLegacy(db, id, &network, false); err != nil {
		return LegacyDecommissionView{}, err
	}
	var pending []string
	if network.DecommissionState == DecommissionWithdrawing {
		var err error
		if pending, err = settleDecommission(ctx, db, network, now); err != nil {
			return LegacyDecommissionView{}, err
		}
		if err := findLegacy(db, id, &network, false); err != nil {
			return LegacyDecommissionView{}, err
		}
	}
	readiness, err := legacyReadiness(db, network, now)
	if err != nil {
		return LegacyDecommissionView{}, err
	}
	view := LegacyDecommissionView{State: network.DecommissionState, LegacyReadiness: readiness, RequestedAt: network.DecommissionRequestedAt,
		SecretDeletedAt: network.SecretDeletedAt, RecentMembers: []LegacySeenView{}, OfflineNodes: []LegacyDecommissionNode{}, PendingNodes: []LegacyDecommissionNode{}}

	var bridges []model.MeshLegacyBridge
	if err := db.Where("legacy_network_id = ?", id).Order("id ASC").Find(&bridges).Error; err != nil {
		return view, err
	}
	roles := map[string]string{}
	var deliverySet []string
	for _, bridge := range bridges {
		roles[bridge.NodeRef] = "bridge"
		deliverySet = append(deliverySet, bridge.NodeRef)
	}
	delivering, err := deliveredMemberRows(db, "", id)
	if err != nil {
		return view, err
	}
	for _, row := range delivering {
		if _, bridged := roles[row.NodeRef]; !bridged {
			roles[row.NodeRef] = "member"
			deliverySet = append(deliverySet, row.NodeRef)
		}
	}
	var seen []model.MeshLegacySeen
	if db.Migrator().HasTable(&model.MeshLegacySeen{}) {
		if err := db.Where("legacy_id = ? AND last_seen_at >= ?", id, now.Add(-seenRetention)).Order("last_seen_at DESC, id ASC").Limit(maxSeenListed).Find(&seen).Error; err != nil {
			return view, err
		}
	}
	refs := append([]string{}, deliverySet...)
	refs = append(refs, confirmationSet(network)...)
	for _, row := range seen {
		if row.NodeRef != nil {
			refs = append(refs, *row.NodeRef)
		}
	}
	statuses, err := statusesOf(db, refs)
	if err != nil {
		return view, err
	}
	infos := map[string]nodeInfo{}
	nameOf := func(ref string) (string, error) {
		info, done := infos[ref]
		if !done {
			var err error
			if info, err = lookupNode(db, ref); err != nil && !isNotFound(err) {
				return "", err
			}
			infos[ref] = info
		}
		return info.name, nil
	}
	nodeOf := func(ref, role string) (LegacyDecommissionNode, error) {
		name, err := nameOf(ref)
		if err != nil {
			return LegacyDecommissionNode{}, err
		}
		node := LegacyDecommissionNode{NodeRef: ref, NodeName: name, Role: role}
		if status, ok := statuses[ref]; ok {
			at := status.ReceivedAt
			node.LastReportAt = &at
		}
		return node, nil
	}
	for _, row := range seen {
		item := LegacySeenView{Address: row.Address, Source: row.Source, FirstSeenAt: row.FirstSeenAt, LastSeenAt: row.LastSeenAt}
		if row.NodeRef != nil {
			item.NodeRef = *row.NodeRef
			if item.NodeName, err = nameOf(item.NodeRef); err != nil {
				return view, err
			}
		}
		view.RecentMembers = append(view.RecentMembers, item)
	}
	if network.DecommissionState != DecommissionDone {
		for _, ref := range deliverySet {
			if status, ok := statuses[ref]; ok && now.Sub(status.ReceivedAt) <= statusFresh {
				continue
			}
			node, err := nodeOf(ref, roles[ref])
			if err != nil {
				return view, err
			}
			view.OfflineNodes = append(view.OfflineNodes, node)
		}
	}
	for _, ref := range pending {
		role := roles[ref]
		if role == "" {
			role = "member"
		}
		node, err := nodeOf(ref, role)
		if err != nil {
			return view, err
		}
		view.PendingNodes = append(view.PendingNodes, node)
	}
	return view, nil
}

// DecommissionLegacyNetwork confirms the decommissioning of the legacy network
// id. The conditions must have held for 24 hours (ErrDecommissionNotReady). The
// confirmation set is recorded: the bridges and the members that are delivered
// now. From the next build on the network is delivered to nobody and no region
// network advertises its ranges; the bridge and member rows stay. Every member
// is told.
func DecommissionLegacyNetwork(ctx context.Context, db *gorm.DB, id uint, now time.Time) (model.MeshLegacyNetwork, error) {
	var row model.MeshLegacyNetwork
	err := change(ctx, db, func(tx *gorm.DB) error {
		if err := lockAddressPlan(tx); err != nil {
			return err
		}
		if err := findLegacy(tx, id, &row, true); err != nil {
			return err
		}
		switch row.DecommissionState {
		case DecommissionDone:
			return fmt.Errorf("%w: the legacy network %q is decommissioned", ErrDecommissionDone, row.Code)
		case DecommissionWithdrawing:
			return decommissioning(row)
		}
		readiness, err := legacyReadiness(tx, row, now)
		if err != nil {
			return err
		}
		if !readiness.Ready {
			var unmet []string
			for _, condition := range readiness.Conditions {
				if !condition.Met {
					unmet = append(unmet, condition.Code)
				}
			}
			if len(unmet) == 0 {
				unmet = []string{"the conditions have not held for 24 hours"}
			}
			return fmt.Errorf("%w: %s", ErrDecommissionNotReady, strings.Join(unmet, ", "))
		}
		var bridges []model.MeshLegacyBridge
		if err := tx.Where("legacy_network_id = ?", id).Find(&bridges).Error; err != nil {
			return err
		}
		set := map[string]bool{}
		for _, bridge := range bridges {
			set[bridge.NodeRef] = true
		}
		delivering, err := deliveredMemberRows(tx, "", id)
		if err != nil {
			return err
		}
		for _, member := range delivering {
			set[member.NodeRef] = true
		}
		refs := make([]string, 0, len(set))
		for ref := range set {
			refs = append(refs, ref)
		}
		sort.Strings(refs)
		columns := map[string]any{"decommission_state": DecommissionWithdrawing, "decommission_requested_at": now,
			"decommission_nodes": strings.Join(refs, ","), "updated_at": now}
		if err := tx.Model(&model.MeshLegacyNetwork{}).Where("id = ?", id).Updates(columns).Error; err != nil {
			return err
		}
		row.DecommissionState, row.DecommissionRequestedAt, row.DecommissionNodes = DecommissionWithdrawing, &now, strings.Join(refs, ",")
		return nil
	})
	return row, err
}

// CancelLegacyDecommission cancels a decommissioning that is being withdrawn:
// the network is delivered again (the Agents take it off their withdrawn
// list), and the 24 hours start again. A decommissioning that is done cannot be
// cancelled.
func CancelLegacyDecommission(ctx context.Context, db *gorm.DB, id uint, now time.Time) (model.MeshLegacyNetwork, error) {
	var row model.MeshLegacyNetwork
	err := change(ctx, db, func(tx *gorm.DB) error {
		if err := lockAddressPlan(tx); err != nil {
			return err
		}
		if err := findLegacy(tx, id, &row, true); err != nil {
			return err
		}
		switch row.DecommissionState {
		case DecommissionDone:
			return fmt.Errorf("%w: the legacy network %q is decommissioned", ErrDecommissionDone, row.Code)
		case DecommissionWithdrawing:
		default:
			return conflict("the legacy network %q is not being decommissioned", row.Code)
		}
		if err := tx.Model(&model.MeshLegacyNetwork{}).Where("id = ?", id).Updates(map[string]any{
			"decommission_state": "", "decommission_requested_at": gorm.Expr("NULL"), "decommission_nodes": "",
			"ready_since": gorm.Expr("NULL"), "ready_checked_at": gorm.Expr("NULL"), "updated_at": now,
		}).Error; err != nil {
			return err
		}
		row.DecommissionState, row.DecommissionRequestedAt, row.DecommissionNodes = "", nil, ""
		row.ReadySince, row.ReadyCheckedAt = nil, nil
		return nil
	})
	return row, err
}
