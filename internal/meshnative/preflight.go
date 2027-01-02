package meshnative

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/AnixOps/anix-control/sdk/agentcontrol"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"gorm.io/gorm"
)

// The check before a network is switched on (agent-contract.md section 7.3):
// which members are not ready, what the network uses that the native protocol
// cannot do yet and which ports collide. A member is only waited for,
// suspended or removed: nothing is overridden.

// The codes of Blocker.
const (
	BlockerMemberUnsupported  = "member_unsupported"
	BlockerMemberNotReady     = "member_not_ready"
	BlockerMemberOffline      = "member_offline"
	BlockerMemberDeclined     = "member_declined"
	BlockerFeatureUnsupported = "feature_unsupported"
	BlockerPortConflict       = "port_conflict"
)

// The values of a feature_unsupported blocker's detail. offline_root is not
// one of them yet: the panel has no offline root to configure.
const (
	FeatureCrossRegion       = "cross_region"
	FeatureAgentlessFullNode = "agentless_full_node"
	FeatureHostGroups        = "host_groups"
	FeatureExternalBridge    = "external_bridge"
	FeatureLegacyBridge      = "legacy_bridge"
	FeaturePaths             = "paths"
)

// The capability names of agent-contract.md section 7.1.
const (
	capabilityKernel = "mesh_native_protocol_v1"
	capabilityAgent  = "mesh_native"
)

const (
	offlineAfter = 24 * time.Hour
	// The ports of the mesh itself (internal/meshregion): the region networks
	// and the defaults of the responder and transition ports.
	compatPort            = 11010
	defaultTransitionPort = 11012
	defaultResponderPort  = 11013

	maxReportedPeers  = 1024
	maxReportedString = 128
)

// PortUse is a port something listens on, on a node.
type PortUse struct {
	Port int
	Use  string
}

// PortSource answers the ports the panel knows a node to listen on.
// internal/meshregion, which knows them and imports this package, sets it.
var PortSource func(db *gorm.DB, nodeRef string) ([]PortUse, error)

// Blocker is one reason a network cannot be switched on. Ref is the member's
// ("" when it is the network's own) and Detail a failure code, a feature name
// or what holds the port.
type Blocker struct {
	Code   string `json:"code"`
	Ref    string `json:"ref"`
	Detail string `json:"detail"`
}

// MemberStatus is a member of a network as the check sees it.
type MemberStatus struct {
	// Ref is "node:<node ref>" or "device:<device id>".
	Ref   string `json:"ref"`
	Name  string `json:"name"`
	Ready bool   `json:"ready"`
	// Suspended members are not waited for.
	Suspended bool `json:"suspended"`
	// Native is the native object of the member's latest report, null
	// without one.
	Native *ReportedNative `json:"native"`
}

// Status is the state of a region's native network and what keeps it from
// being switched on.
type Status struct {
	State          string         `json:"state"`
	StateChangedAt *time.Time     `json:"state_changed_at"`
	Members        []MemberStatus `json:"members"`
	Blockers       []Blocker      `json:"blockers"`
}

// blocking answers the blockers of a step: every one for the switch to active,
// the network's own (features and ports) for switching it on.
func (s Status) blocking(members bool) []Blocker {
	if members {
		return s.Blockers
	}
	return slices.DeleteFunc(slices.Clone(s.Blockers), func(b Blocker) bool {
		return b.Code != BlockerFeatureUnsupported && b.Code != BlockerPortConflict
	})
}

// ReportedNative is the native object of a member's mesh.status
// (agent-contract.md section 7.8). Only these fields are kept of a report.
type ReportedNative struct {
	State   string `json:"state"`
	Failure *struct {
		Code   string `json:"code"`
		Detail string `json:"detail"`
	} `json:"failure"`
	Certificate *struct {
		Generation uint32 `json:"generation"`
		NotAfter   int64  `json:"not_after"`
	} `json:"certificate"`
	Graph *struct {
		Version    uint64 `json:"version"`
		ValidUntil int64  `json:"valid_until"`
		Expired    bool   `json:"expired"`
	} `json:"graph"`
	Peers []struct {
		Address string  `json:"address"`
		Session bool    `json:"session"`
		Path    *string `json:"path"`
	} `json:"peers"`
}

// memberReport is what a member's latest mesh.status says of a network.
type memberReport struct {
	received time.Time
	supports bool
	// incapable: the kernel names its capabilities, and the native protocol is
	// not among them. An empty list only means that they are not known.
	incapable bool
	// listed: the report has the region's network.
	listed bool
	native *ReportedNative
}

func short(s string) string { return s[:min(len(s), maxReportedString)] }

// parseReport reads the parts of a mesh.status payload about the region code.
// A payload that does not parse says nothing.
func parseReport(payload, code string, device bool) memberReport {
	var shape struct {
		Features       []string `json:"features"`
		KernelFeatures []string `json:"kernel_features"`
		Networks       []struct {
			ID     string          `json:"id"`
			Native *ReportedNative `json:"native"`
		} `json:"networks"`
	}
	var report memberReport
	if json.Unmarshal([]byte(payload), &shape) != nil {
		return report
	}
	kernel := shape.KernelFeatures
	if device && len(kernel) == 0 {
		kernel = shape.Features
	}
	report.incapable = len(kernel) > 0 && !slices.Contains(kernel, capabilityKernel)
	if device {
		report.supports = slices.Contains(shape.Features, capabilityKernel) || slices.Contains(shape.KernelFeatures, capabilityKernel)
	} else {
		report.supports = slices.Contains(shape.KernelFeatures, capabilityKernel) && slices.Contains(shape.Features, capabilityAgent)
	}
	for _, network := range shape.Networks {
		if network.ID != code {
			continue
		}
		report.listed, report.native = true, network.Native
		if n := report.native; n != nil {
			n.State = short(n.State)
			if n.Failure != nil {
				n.Failure.Code, n.Failure.Detail = short(n.Failure.Code), short(n.Failure.Detail)
			}
			n.Peers = n.Peers[:min(len(n.Peers), maxReportedPeers)]
		}
	}
	return report
}

// statusRef is the key a member's reports are stored under: the node
// reference, or "device-<id>".
func statusRef(memberRef string) string {
	if id, device := strings.CutPrefix(memberRef, memberDevicePrefix); device {
		return "device-" + id
	}
	return strings.TrimPrefix(memberRef, memberNodePrefix)
}

// memberReports answers, by member reference, the latest reports of the
// members that ever sent one.
func memberReports(tx *gorm.DB, code string, refs []string) (map[string]memberReport, error) {
	members := map[string]string{}
	for _, ref := range refs {
		members[statusRef(ref)] = ref
	}
	var rows []model.MeshStatus
	for chunk := range slices.Chunk(refs, 500) {
		keys := make([]string, len(chunk))
		for i, ref := range chunk {
			keys[i] = statusRef(ref)
		}
		var part []model.MeshStatus
		if err := tx.Where("node_ref IN ?", keys).Find(&part).Error; err != nil {
			return nil, err
		}
		rows = append(rows, part...)
	}
	reports := map[string]memberReport{}
	for _, row := range rows {
		ref := members[row.NodeRef]
		report := parseReport(row.Payload, code, strings.HasPrefix(ref, memberDevicePrefix))
		report.received = row.ReceivedAt
		reports[ref] = report
	}
	return reports, nil
}

// identities is what the panel holds of the members' certificates.
type identities struct {
	nodes     map[string]model.MeshNativeNode
	suspended map[uint32]bool
	// listed is, by node id, the first graph version with the node's current
	// keys, 0 while none has them.
	listed map[uint32]uint64
	// usable are, by node id, the generations of the listed certificates that
	// peers accept: the current one and those a renewal alone replaced.
	usable map[uint32]map[uint32]bool
	// required is the graph version a member has to hold: that of the latest
	// change of the members or of a member's keys. Renewals and refreshes do
	// not raise it.
	required uint64
}

func loadIdentities(tx *gorm.DB, network model.MeshNativeNetwork) (identities, error) {
	out := identities{nodes: map[string]model.MeshNativeNode{}, suspended: map[uint32]bool{}, listed: map[uint32]uint64{}, usable: map[uint32]map[uint32]bool{}}
	if network.ID == 0 {
		return out, nil
	}
	var nodes []model.MeshNativeNode
	if err := tx.Where("native_id = ?", network.ID).Find(&nodes).Error; err != nil {
		return out, err
	}
	var suspensions []uint32
	if err := tx.Model(&model.MeshNativeSuspension{}).Where("native_id = ?", network.ID).Pluck("node_id", &suspensions).Error; err != nil {
		return out, err
	}
	for _, id := range suspensions {
		out.suspended[id] = true
	}
	var certificates []model.MeshNativeCertificate
	if err := tx.Omit("certificate").Where("native_id = ?", network.ID).Find(&certificates).Error; err != nil {
		return out, err
	}
	keys := map[uint32]model.MeshNativeNode{}
	for _, node := range nodes {
		out.nodes[node.MemberRef] = node
		keys[node.NodeID] = node
	}
	minimum, err := minimumGenerations(tx, network.ID)
	if err != nil {
		return out, err
	}
	latest := latestCertificates(certificates)
	for _, c := range certificates {
		if c.GraphVersion == 0 {
			continue
		}
		node := keys[c.NodeID]
		if node.SignPublic == nil || node.StaticPublic == nil || c.SignPublic != *node.SignPublic || c.StaticPublic != *node.StaticPublic {
			continue
		}
		if version := out.listed[c.NodeID]; version == 0 || c.GraphVersion < version {
			out.listed[c.NodeID] = c.GraphVersion
		}
		if c.Generation >= minimum[c.NodeID] && c.AuthHash == latest[c.NodeID].AuthHash {
			if out.usable[c.NodeID] == nil {
				out.usable[c.NodeID] = map[uint32]bool{}
			}
			out.usable[c.NodeID][c.Generation] = true
		}
	}
	for _, node := range nodes {
		if !out.suspended[node.NodeID] {
			out.required = max(out.required, out.listed[node.NodeID])
		}
	}
	var revocations []model.MeshNativeRevocation
	if err := tx.Where("native_id = ?", network.ID).Find(&revocations).Error; err != nil {
		return out, err
	}
	for _, r := range revocations {
		since := r.Since
		if since == 0 {
			since = network.GraphVersion + 1
		}
		out.required = max(out.required, since)
	}
	return out, nil
}

// unready answers why a member that reports is not ready, "" when it is: its
// own failure, or what Control misses (the codes of section 7.8).
func unready(network model.MeshNativeNetwork, ids identities, ref string, n *ReportedNative, now time.Time) string {
	node := ids.nodes[ref]
	// After a restore the members may already be active while the network is
	// preparing again (section 7.2): they stay so, and the administrator can
	// switch. An unreachable peer does not count against them then.
	ahead := n != nil && network.State == model.MeshNativeStatePreparing && n.State == model.MeshNativeStateActive
	harmless := ahead && n.Failure != nil && slices.Contains([]string{"native_path_unavailable", "downgrade_refused"}, n.Failure.Code)
	switch {
	case n != nil && n.Failure != nil && !harmless:
		return n.Failure.Code
	case n == nil || node.SignPublic == nil || n.Certificate == nil || !ids.usable[node.NodeID][n.Certificate.Generation]:
		return "certificate_pending"
	case n.Certificate.NotAfter <= now.Unix():
		return "certificate_expired"
	case n.Graph == nil || n.Graph.Version < ids.required || n.Graph.Version > network.GraphVersion:
		return "graph_missing"
	case n.Graph.Expired || n.Graph.ValidUntil <= now.Unix():
		return "graph_expired"
	case n.State != network.State && !ahead:
		// The member has not taken up the network's state.
		return "state_pending"
	}
	return ""
}

// memberBlocker answers what keeps one member from the switch.
func memberBlocker(network model.MeshNativeNetwork, ids identities, ref string, report memberReport, heard bool, now time.Time) (Blocker, bool) {
	blocker := Blocker{Ref: ref}
	node := ids.nodes[ref]
	switch {
	case heard && !report.supports:
		blocker.Code = BlockerMemberUnsupported
	case !heard || now.Sub(report.received) > offlineAfter:
		blocker.Code = BlockerMemberOffline
	case strings.HasPrefix(ref, memberDevicePrefix) && network.State != model.MeshNativeStateActive &&
		(node.Consent == nil || *node.Consent != model.MeshNativeConsentGranted):
		blocker.Code = BlockerMemberDeclined
	default:
		blocker.Code = BlockerMemberNotReady
		if blocker.Detail = unready(network, ids, ref, report.native, now); blocker.Detail == "" {
			return Blocker{}, false
		}
	}
	return blocker, true
}

// Check answers the state of the region's native network, its members and what
// keeps it from being switched on. It changes nothing: a region that never had
// a native network is off.
func Check(ctx context.Context, db *gorm.DB, regionID uint, now time.Time) (Status, error) {
	db = db.WithContext(ctx)
	status := Status{State: model.MeshNativeStateOff, Members: []MemberStatus{}, Blockers: []Blocker{}}
	var regions []model.MeshRegion
	if err := db.Where("id = ?", regionID).Limit(1).Find(&regions).Error; err != nil {
		return status, err
	}
	if len(regions) == 0 {
		return status, ErrNoRegion
	}
	region := regions[0]
	network, err := Network(ctx, db, regionID)
	switch {
	case errors.Is(err, ErrNoNetwork):
		network = model.MeshNativeNetwork{RegionID: regionID, State: model.MeshNativeStateOff}
	case err != nil:
		return status, err
	default:
		status.State, status.StateChangedAt = network.State, &network.StateChangedAt
	}
	profiles, err := regionProfiles(db, network)
	if err != nil {
		return status, err
	}
	refs := make([]string, 0, len(profiles))
	for ref := range profiles {
		refs = append(refs, ref)
	}
	slices.Sort(refs)
	reports, err := memberReports(db, region.Code, refs)
	if err != nil {
		return status, err
	}
	ids, err := loadIdentities(db, network)
	if err != nil {
		return status, err
	}
	names, err := memberNames(db, refs)
	if err != nil {
		return status, err
	}
	var active []string
	for _, ref := range refs {
		report, heard := reports[ref]
		member := MemberStatus{Ref: ref, Name: names[ref], Native: report.native}
		if node, known := ids.nodes[ref]; known && ids.suspended[node.NodeID] {
			member.Suspended = true
		} else {
			active = append(active, ref)
			blocker, blocked := memberBlocker(network, ids, ref, report, heard, now)
			if blocked {
				status.Blockers = append(status.Blockers, blocker)
			}
			member.Ready = !blocked
		}
		status.Members = append(status.Members, member)
	}
	features, err := unsupportedFeatures(db, region, profiles)
	if err != nil {
		return status, err
	}
	for _, feature := range features {
		status.Blockers = append(status.Blockers, Blocker{Code: BlockerFeatureUnsupported, Detail: feature})
	}
	conflicts, err := portConflicts(db, network, active)
	if err != nil {
		return status, err
	}
	status.Blockers = append(status.Blockers, conflicts...)
	return status, nil
}

// memberNames answers the names of the members' nodes and devices.
func memberNames(tx *gorm.DB, refs []string) (map[string]string, error) {
	names := map[string]string{}
	for _, ref := range refs {
		var table any = &model.MeshDevice{}
		column, raw := "hostname", ""
		if id, device := strings.CutPrefix(ref, memberDevicePrefix); device {
			raw = id
		} else {
			node, err := agentcontrol.ParseAgentNode(strings.TrimPrefix(ref, memberNodePrefix))
			if err != nil {
				continue
			}
			column, raw, table = "name", strconv.FormatUint(uint64(node.ID), 10), &model.Node{}
			if node.Kind == agentcontrol.NodeKindForward {
				table = &model.ForwardNode{}
			}
		}
		var found []string
		if err := tx.Model(table).Where("id = ?", raw).Limit(1).Pluck(column, &found).Error; err != nil {
			return nil, err
		}
		if len(found) == 1 {
			names[ref] = found[0]
		}
	}
	return names, nil
}

// unsupportedFeatures answers what the region's network uses that the native
// plane does not do yet (section 7.3).
func unsupportedFeatures(tx *gorm.DB, region model.MeshRegion, profiles map[string]profile) ([]string, error) {
	var nodes, members []string
	var devices []uint
	for ref := range profiles {
		if id, device := strings.CutPrefix(ref, memberDevicePrefix); device {
			n, err := strconv.ParseUint(id, 10, 32)
			if err != nil {
				return nil, fmt.Errorf("mesh native: member %q: %w", ref, err)
			}
			devices = append(devices, uint(n))
		} else {
			nodes = append(nodes, statusRef(ref))
		}
		members = append(members, ref)
	}
	used := []struct {
		feature string
		query   *gorm.DB
	}{
		{FeatureAgentlessFullNode, tx.Model(&model.MeshFullNode{}).Where("device_id IN ?", devices)},
		{FeatureHostGroups, tx.Model(&model.MeshHostGroup{}).Where("gateway_ref IN ? OR standby_ref IN ?", nodes, nodes)},
		{FeatureExternalBridge, tx.Model(&model.MeshExternalBridge{}).Where("node_ref IN ?", nodes)},
		{FeatureLegacyBridge, tx.Model(&model.MeshLegacyBridge{}).Where("node_ref IN ?", nodes)},
		{FeaturePaths, tx.Model(&model.MeshPath{}).Where("source_ref IN ?", members)},
	}
	var features []string
	crossing, err := crossesRegions(tx, region)
	if err != nil {
		return nil, err
	}
	if crossing {
		features = append(features, FeatureCrossRegion)
	}
	for _, use := range used {
		var count int64
		if err := use.query.Count(&count).Error; err != nil {
			return nil, err
		}
		if count > 0 {
			features = append(features, use.feature)
		}
	}
	return features, nil
}

// crossesRegions: there is another enabled region and a boundary node in this
// one, which carries traffic between them.
func crossesRegions(tx *gorm.DB, region model.MeshRegion) (bool, error) {
	var others, borders int64
	if err := tx.Model(&model.MeshRegion{}).Where("id <> ? AND enabled = ?", region.ID, true).Count(&others).Error; err != nil || others == 0 {
		return false, err
	}
	err := tx.Model(&model.MeshMember{}).Where("region_id = ? AND (home = ? OR boundary = ?)", region.ID, false, true).Count(&borders).Error
	return borders > 0, err
}

// portConflicts compares the network's listen port, or the one it would get,
// with the ports of the mesh and of the Agent nodes among the members.
func portConflicts(tx *gorm.DB, network model.MeshNativeNetwork, members []string) ([]Blocker, error) {
	port := network.ListenPort
	if network.ID == 0 {
		// Not in a transaction of its own: nothing is taken, so nothing has
		// to be serial.
		err := tx.Transaction(func(tx *gorm.DB) error {
			free, err := freeListenPort(tx)
			port = free
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	var blockers []Blocker
	conflict := func(ref, use string) {
		blockers = append(blockers, Blocker{Code: BlockerPortConflict, Ref: ref, Detail: strconv.Itoa(port) + ": " + use})
	}
	responder, transition := defaultResponderPort, defaultTransitionPort
	var settings []model.MeshSettings
	if err := tx.Select("responder_port", "transition_port").Limit(1).Find(&settings).Error; err != nil {
		return nil, err
	}
	if len(settings) == 1 {
		if p := settings[0].ResponderPort; p != nil {
			responder = *p
		}
		if p := settings[0].TransitionPort; p != nil {
			transition = *p
		}
	}
	for _, own := range []struct {
		port int
		use  string
	}{{compatPort, "the mesh region port"}, {responder, "the mesh responder port"}, {transition, "the mesh transition port"}} {
		if port == own.port {
			conflict("", own.use)
		}
	}
	var legacy []model.MeshLegacyNetwork
	if err := tx.Select("code").Where("listen_port = ?", port).Find(&legacy).Error; err != nil {
		return nil, err
	}
	for _, row := range legacy {
		conflict("", "the legacy network "+row.Code)
	}
	if PortSource == nil {
		return blockers, nil
	}
	for _, ref := range members {
		node, isNode := strings.CutPrefix(ref, memberNodePrefix)
		if !isNode {
			continue
		}
		uses, err := PortSource(tx, node)
		if err != nil {
			return nil, err
		}
		for _, use := range uses {
			if use.Port == port {
				conflict(ref, use.Use)
			}
		}
	}
	return blockers, nil
}
