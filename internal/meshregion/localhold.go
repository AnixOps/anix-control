package meshregion

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/AnixOps/anix-control/sdk/agentcontrol"
	"github.com/AnixOps/anix-control/v5/internal/features"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"gorm.io/gorm"
)

// Local legacy registrations and the hold (docs/design/mesh-regions,
// "Local legacy networks"). The installer of the previous implementation does
// not talk to the panel, so an administrator registers the name of the legacy
// network such a host runs. A node with a registration whose name no entered
// legacy network has, and whose latest report does not list the Agent feature
// mesh_legacy_keep (an Agent that keeps the local network), is held: the panel
// preserves the stored mesh memberships, because an Agent that gets a member
// without a network would delete it and silently leave the old network.
// Only nodes with a registration are ever held.
//
// The hold never sends an empty "networks" and never drops the member of a
// node that has a mesh section: the stored section is kept with migration
// forwarding authorization and historical migration routes removed. A node
// that has none gets none. A node that never reported features and has
// no mesh section (or only the waiting one) gets the waiting
// member, the region object with no networks, so that it reports its features.

// maxLocalLegacyPerNode bounds the registrations of one node.
const maxLocalLegacyPerNode = 16

// checkLegacyName checks the name of a legacy network, and of a local legacy
// registration: 1 to 64 bytes without control characters, kept as given.
func checkLegacyName(name string) error {
	if n := len(name); n == 0 || n > 64 {
		return invalid("name: 1 to 64 bytes")
	}
	if strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return invalid("name: no control characters")
	}
	return nil
}

// LocalLegacyRegistration is a registered local legacy network name of a
// node. Entered tells whether a legacy network of the panel has the name.
type LocalLegacyRegistration struct {
	model.MeshNodeLocalLegacy
	Entered bool `json:"entered"`
	// TransitionPortConflict: the node is a member and something else known
	// listens on the transition port there (the registration is kept, the
	// region network of the node would clash); empty otherwise.
	TransitionPortConflict string `json:"transition_port_conflict,omitempty"`
}

// LocalLegacyInput registers a local legacy network name.
type LocalLegacyInput struct {
	// Name is the name of the legacy network the host runs: 1 to 64 bytes
	// without control characters, kept as given.
	Name string `json:"name"`
}

// parseRegisteredNode reads the node a registration is for.
func parseRegisteredNode(raw string) (agentcontrol.AgentNode, error) {
	node, err := agentcontrol.ParseAgentNode(strings.TrimSpace(raw))
	if err != nil {
		return agentcontrol.AgentNode{}, invalid("node: proxy-<id> or forward-<id>")
	}
	return node, nil
}

// ListLocalLegacy answers the registrations of nodeRef in order of
// registration. ErrNotFound when the node does not exist.
func ListLocalLegacy(ctx context.Context, db *gorm.DB, nodeRef string) ([]LocalLegacyRegistration, error) {
	db = db.WithContext(ctx)
	node, err := parseRegisteredNode(nodeRef)
	if err != nil {
		return nil, err
	}
	if _, err := lookupNode(db, node.String()); err != nil {
		return nil, err
	}
	var rows []model.MeshNodeLocalLegacy
	if err := db.Where("node_ref = ?", node.String()).Order("id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	entered, err := enteredLegacyNames(db)
	if err != nil {
		return nil, err
	}
	answer := make([]LocalLegacyRegistration, 0, len(rows))
	for _, row := range rows {
		answer = append(answer, LocalLegacyRegistration{MeshNodeLocalLegacy: row, Entered: entered[row.Name]})
	}
	return answer, nil
}

// AddLocalLegacy registers name, the name of a local legacy network, for
// nodeRef. The name is stored as given. ErrNotFound when the node does not
// exist, ErrConflict for a name the node has already.
func AddLocalLegacy(ctx context.Context, db *gorm.DB, nodeRef, name string, now time.Time) (LocalLegacyRegistration, error) {
	node, err := parseRegisteredNode(nodeRef)
	if err != nil {
		return LocalLegacyRegistration{}, err
	}
	if err := checkLegacyName(name); err != nil {
		return LocalLegacyRegistration{}, err
	}
	var row model.MeshNodeLocalLegacy
	err = change(ctx, db, func(tx *gorm.DB) error {
		if _, err := lookupNode(tx, node.String()); err != nil {
			return err
		}
		var rows []model.MeshNodeLocalLegacy
		if err := tx.Where("node_ref = ?", node.String()).Find(&rows).Error; err != nil {
			return err
		}
		if len(rows) >= maxLocalLegacyPerNode {
			return conflict("a node has at most %d registered local legacy networks", maxLocalLegacyPerNode)
		}
		for _, existing := range rows {
			if existing.Name == name {
				return conflict("the node has the local legacy network %q registered already", name)
			}
		}
		row = model.MeshNodeLocalLegacy{NodeRef: node.String(), Name: name, CreatedAt: now}
		return tx.Create(&row).Error
	})
	if err != nil {
		return LocalLegacyRegistration{}, err
	}
	// The node may not be a member, which change tells nothing.
	notify([]agentcontrol.AgentNode{node})
	entered, err := enteredLegacyNames(db.WithContext(ctx))
	if err != nil {
		return LocalLegacyRegistration{}, err
	}
	clash, err := transitionPortConflict(db.WithContext(ctx), node.String())
	if err != nil {
		return LocalLegacyRegistration{}, err
	}
	return LocalLegacyRegistration{MeshNodeLocalLegacy: row, Entered: entered[row.Name], TransitionPortConflict: clash}, nil
}

// transitionPortConflict answers what else listens on the transition port at
// nodeRef, which must be a member of a region; empty for none or for a node
// that is not a member.
func transitionPortConflict(db *gorm.DB, nodeRef string) (string, error) {
	if !db.Migrator().HasTable(&model.MeshMember{}) {
		return "", nil
	}
	var members int64
	if err := db.Model(&model.MeshMember{}).Where("node_ref = ?", nodeRef).Count(&members).Error; err != nil || members == 0 {
		return "", err
	}
	settings, err := loadSettings(db)
	if err != nil {
		return "", err
	}
	uses, err := nodeListenPorts(db, nodeRef)
	if err != nil {
		return "", err
	}
	for _, use := range uses {
		if use.Port == settings.TransitionPort {
			return use.Use, nil
		}
	}
	return "", nil
}

// RemoveLocalLegacy removes the registration id of nodeRef. ErrNotFound when
// the node has no such registration.
func RemoveLocalLegacy(ctx context.Context, db *gorm.DB, nodeRef string, id uint) (model.MeshNodeLocalLegacy, error) {
	node, err := parseRegisteredNode(nodeRef)
	if err != nil {
		return model.MeshNodeLocalLegacy{}, err
	}
	var removed model.MeshNodeLocalLegacy
	err = change(ctx, db, func(tx *gorm.DB) error {
		var rows []model.MeshNodeLocalLegacy
		if err := tx.Where("id = ? AND node_ref = ?", id, node.String()).Limit(1).Find(&rows).Error; err != nil {
			return err
		}
		if len(rows) == 0 {
			return fmt.Errorf("%w: local legacy registration %d of %s", ErrNotFound, id, node)
		}
		removed = rows[0]
		return tx.Delete(&model.MeshNodeLocalLegacy{}, id).Error
	})
	if err != nil {
		return model.MeshNodeLocalLegacy{}, err
	}
	notify([]agentcontrol.AgentNode{node})
	return removed, nil
}

// enteredLegacyNames answers the names of the legacy networks of the panel.
func enteredLegacyNames(db *gorm.DB) (map[string]bool, error) {
	var names []string
	if err := db.Model(&model.MeshLegacyNetwork{}).Pluck("name", &names).Error; err != nil {
		return nil, err
	}
	set := make(map[string]bool, len(names))
	for _, name := range names {
		set[name] = true
	}
	return set, nil
}

// localReport is what a "mesh.status" payload says about local legacy
// networks and the Agent's abilities.
type localReport struct {
	// featuresSeen: the report lists at least one feature. A node that never
	// did has not told the panel what its Agent does.
	featuresSeen bool
	// keep: the report lists mesh_legacy_keep.
	keep bool
	// legacyLocal: the report has an item with the id of a kept local
	// network (legacy-local, legacy-local-N).
	legacyLocal bool
	// keptAlert: a network of the report has legacy_network_unmanaged with
	// the reason kept or name_taken.
	keptAlert bool
}

// readLocalReport reads a payload; an empty or unreadable one says nothing.
func readLocalReport(payload string) localReport {
	var report localReport
	if payload == "" {
		return report
	}
	reported := reportedFeatures(payload)
	report.featuresSeen = len(reported) > 0
	report.keep = reported[FeatureAgentLegacyKeep]
	var shape struct {
		Networks []struct {
			ID     string             `json:"id"`
			Alerts []LocalLegacyAlert `json:"alerts"`
		} `json:"networks"`
	}
	if json.Unmarshal([]byte(payload), &shape) != nil {
		return report
	}
	for _, network := range shape.Networks {
		if isLegacyLocalID(network.ID) {
			report.legacyLocal = true
		}
		for _, alert := range network.Alerts {
			if alert.Code == AlertLegacyNetworkUnmanaged && (alert.Reason == ReasonKept || alert.Reason == ReasonNameTaken) {
				report.keptAlert = true
			}
		}
	}
	return report
}

// LocalHold is what the registrations and the latest report of a node make
// of its mesh member.
type LocalHold struct {
	// Registered are the names registered for the node, in order of
	// registration.
	Registered []string
	// Unmatched are the registered names no legacy network of the panel has.
	Unmatched []string
	// Held: Unmatched is not empty and the report does not list
	// mesh_legacy_keep (no report is no feature). The node's mesh member is
	// then not built again.
	Held bool
	// FeaturesSeen: the latest report lists features.
	FeaturesSeen bool
	// Machine: the node's legacy network comes from the machine, so the
	// region network listens on the transition port. In the order of core
	// #473: a registered name no legacy network has; a registration while
	// the node has told nothing of itself (the panel cannot know yet);
	// a reported legacy-local item; legacy_network_unmanaged with the reason
	// kept or name_taken. Once the report lists none of these and no
	// registration is unmatched, the node goes back to the region port.
	Machine bool
}

// computeLocalHold applies the rules to the registered names of a node and
// its report.
func computeLocalHold(registered []string, entered map[string]bool, report localReport) LocalHold {
	hold := LocalHold{Registered: registered, FeaturesSeen: report.featuresSeen}
	for _, name := range registered {
		if !entered[name] {
			hold.Unmatched = append(hold.Unmatched, name)
		}
	}
	hold.Held = len(hold.Unmatched) > 0 && !report.keep
	hold.Machine = len(hold.Unmatched) > 0 || (len(registered) > 0 && !report.featuresSeen) || report.legacyLocal || report.keptAlert
	return hold
}

// localHolds answers the LocalHold of each of refs. payloads are the latest
// reports by node ref; nil reads those of refs from the database.
func localHolds(db *gorm.DB, refs []string, payloads map[string]string) (map[string]LocalHold, error) {
	registered := map[string][]string{}
	if db.Migrator().HasTable(&model.MeshNodeLocalLegacy{}) {
		var rows []model.MeshNodeLocalLegacy
		if err := db.Order("id ASC").Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, row := range rows {
			registered[row.NodeRef] = append(registered[row.NodeRef], row.Name)
		}
	}
	entered := map[string]bool{}
	if len(registered) > 0 {
		var err error
		if entered, err = enteredLegacyNames(db); err != nil {
			return nil, err
		}
	}
	if payloads == nil {
		payloads = map[string]string{}
		if len(refs) > 0 {
			var rows []model.MeshStatus
			if err := db.Select("node_ref", "payload").Where("node_ref IN ?", refs).Find(&rows).Error; err != nil {
				return nil, err
			}
			for _, row := range rows {
				payloads[row.NodeRef] = row.Payload
			}
		}
	}
	answer := make(map[string]LocalHold, len(refs))
	for _, ref := range refs {
		answer[ref] = computeLocalHold(registered[ref], entered, readLocalReport(payloads[ref]))
	}
	return answer, nil
}

// nodeLocalHold answers the LocalHold of one node; the zero value while the
// mesh is off or its tables are missing.
func nodeLocalHold(db *gorm.DB, nodeRef string) (LocalHold, error) {
	if !features.Enabled(Feature) || !db.Migrator().HasTable(&model.MeshMember{}) {
		return LocalHold{}, nil
	}
	holds, err := localHolds(db, []string{nodeRef}, nil)
	if err != nil {
		return LocalHold{}, err
	}
	return holds[nodeRef], nil
}

// storedMesh answers the member "mesh" of the node's stored desired
// configuration exactly as it is written there. found is false when no
// configuration is stored or it has no mesh member. A stored document that
// cannot be read is an error: nothing is built from a guess.
func storedMesh(db *gorm.DB, nodeRef string) (raw json.RawMessage, found bool, err error) {
	node, err := agentcontrol.ParseAgentNode(nodeRef)
	if err != nil {
		return nil, false, err
	}
	if !db.Migrator().HasTable(&model.KernelNodeDesiredConfig{}) {
		return nil, false, nil
	}
	var rows []model.KernelNodeDesiredConfig
	if err := db.Select("config_json").Where("node_kind = ? AND node_id = ?", node.Kind, node.ID).Limit(1).Find(&rows).Error; err != nil {
		return nil, false, err
	}
	if len(rows) == 0 {
		return nil, false, nil
	}
	var document map[string]json.RawMessage
	if err := json.Unmarshal([]byte(rows[0].ConfigJSON), &document); err != nil {
		return nil, false, fmt.Errorf("the stored desired configuration of %s cannot be read: %w", nodeRef, err)
	}
	mesh, ok := document[Member]
	if !ok || string(mesh) == "null" {
		return nil, false, nil
	}
	return mesh, true, nil
}

// isWaitingMesh tells whether a stored mesh member is the waiting one: a
// "networks" array with no item (and no hold flag). It is the only member
// with an empty list: a node that has networks never gets one.
func isWaitingMesh(raw json.RawMessage) bool {
	var shape struct {
		Networks *[]json.RawMessage `json:"networks"`
		Hold     bool               `json:"hold"`
	}
	return json.Unmarshal(raw, &shape) == nil && shape.Networks != nil && len(*shape.Networks) == 0 && !shape.Hold
}

// waitingMember is the mesh member of a node that waits for its region, or
// for the panel to hear what its Agent can do: the region object (the
// directory to measure, no home region) and no network. It is for a node
// that has no network to lose.
func waitingMember(db *gorm.DB) (map[string]any, error) {
	directory, err := defaultDirectory(db)
	if err != nil {
		return nil, err
	}
	return map[string]any{"networks": []map[string]any{}, "region": regionObject(directory, nil, "", nil)}, nil
}

// DesiredMesh is the member "mesh" of node's desired configuration, as
// BuildDesiredConfig puts it: nil for none, a map built from the rows
// (NodeMember), or, for a node held for a local legacy network, the stored
// member (json.RawMessage) with migration authorization and historical routes
// removed. A held node that has no stored member gets none, except one that never reported
// features: it gets the waiting member.
func DesiredMesh(db *gorm.DB, node agentcontrol.AgentNode) (any, error) {
	hold, err := nodeLocalHold(db, node.String())
	if err != nil {
		return nil, err
	}
	if !hold.Held {
		member, err := NodeMember(db, node)
		if err != nil || member == nil {
			return nil, err
		}
		return member, nil
	}
	raw, found, err := storedMesh(db, node.String())
	if err != nil {
		return nil, err
	}
	if !hold.FeaturesSeen && (!found || isWaitingMesh(raw)) {
		return waitingMember(db)
	}
	if found {
		held, err := heldStoredMesh(raw)
		if err != nil {
			return nil, err
		}
		return storedWithNative(db, node.String(), held)
	}
	return nil, nil
}

// heldStoredMesh keeps the stored memberships while withdrawing any separate
// migration authorization. Raw values preserve the ordinary network document.
func heldStoredMesh(raw json.RawMessage) (json.RawMessage, error) {
	var member map[string]json.RawMessage
	if err := json.Unmarshal(raw, &member); err != nil {
		return nil, fmt.Errorf("invalid stored mesh member: %w", err)
	}
	changed, err := stripHistoricalHeldMigration(member)
	if err != nil {
		return nil, err
	}
	_, granted := member["legacy_forwarding"]
	if !changed && !granted {
		return raw, nil
	}
	delete(member, "legacy_forwarding")
	return json.Marshal(member)
}

// storedRegionPort reads the port a stored mesh member makes the node's
// region network listen on; 0 when it has none.
func storedRegionPort(raw json.RawMessage) int {
	var shape struct {
		Networks []struct {
			Kind   string `json:"kind"`
			Listen []struct {
				Port int `json:"port"`
			} `json:"listen"`
		} `json:"networks"`
	}
	if json.Unmarshal(raw, &shape) != nil {
		return 0
	}
	for _, network := range shape.Networks {
		if network.Kind == KindManaged && len(network.Listen) > 0 {
			return network.Listen[0].Port
		}
	}
	return 0
}

// regionPorts answers the port the region network listens on at each of
// refs, which is what the peers that point to the node name: the region
// network port, or the transition port while the node's legacy network comes
// from the machine (LocalHold.Machine). A node that is held keeps its stored
// member, so the port is the one that member has (the transition port when it
// has none).
func regionPorts(db *gorm.DB, refs []string) (map[string]int, error) {
	settings, err := loadSettings(db)
	if err != nil {
		return nil, err
	}
	holds, err := localHolds(db, refs, nil)
	if err != nil {
		return nil, err
	}
	ports := make(map[string]int, len(refs))
	for _, ref := range refs {
		hold := holds[ref]
		switch {
		case hold.Held:
			ports[ref] = settings.TransitionPort
			raw, found, err := storedMesh(db, ref)
			if err != nil {
				return nil, err
			}
			if port := storedRegionPort(raw); found && port > 0 {
				ports[ref] = port
			}
		case hold.Machine:
			ports[ref] = settings.TransitionPort
		default:
			ports[ref] = Port
		}
	}
	return ports, nil
}

// localReportChanged tells the listeners what a changed report means for
// configurations. A node that now reports (or no longer reports) a kept local
// legacy network changes the port its peers use (Machine), so every member
// is told; so is every member when a node's hold or Machine state changes
// (for instance when it starts to report mesh_legacy_keep); a node with
// registrations whose features changed is told itself. The refresh of every
// member a report asks for is limited per node (refreshlimit.go).
func localReportChanged(ctx context.Context, db *gorm.DB, node agentcontrol.AgentNode, member bool, before, after string) error {
	was, now := readLocalReport(before), readLocalReport(after)
	if was == now {
		return nil
	}
	if member && (was.legacyLocal != now.legacyLocal || was.keptAlert != now.keptAlert) {
		return reportRefresh(ctx, db, node.String())
	}
	if member {
		// The hold ending (or starting) changes the port its peers use: the
		// other members and devices are told, not the node alone.
		ref := node.String()
		held, err := localHolds(db.WithContext(ctx), []string{ref}, map[string]string{ref: before})
		if err != nil {
			return err
		}
		next, err := localHolds(db.WithContext(ctx), []string{ref}, map[string]string{ref: after})
		if err != nil {
			return err
		}
		if held[ref].Held != next[ref].Held || held[ref].Machine != next[ref].Machine {
			return reportRefresh(ctx, db, ref)
		}
	}
	if !db.Migrator().HasTable(&model.MeshNodeLocalLegacy{}) {
		return nil
	}
	var count int64
	if err := db.Model(&model.MeshNodeLocalLegacy{}).Where("node_ref = ?", node.String()).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		notify([]agentcontrol.AgentNode{node})
	}
	return nil
}

// checkTransitionPortOnNodes refuses a transition port that something else
// listens on at a node that keeps a local legacy network (the nodes whose
// region network uses it): ErrInvalid, naming the use.
func checkTransitionPortOnNodes(tx *gorm.DB, port int) error {
	var refs []string
	if err := tx.Model(&model.MeshMember{}).Distinct("node_ref").Pluck("node_ref", &refs).Error; err != nil {
		return err
	}
	holds, err := localHolds(tx, refs, nil)
	if err != nil {
		return err
	}
	for _, ref := range refs {
		if holds[ref].Machine {
			if err := checkNodePortFor(tx, "transition_port", ref, port); err != nil {
				return err
			}
		}
	}
	return nil
}
