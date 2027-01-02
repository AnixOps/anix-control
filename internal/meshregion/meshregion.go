// Package meshregion keeps the regions of the intranet mesh (组网;
// docs/design/mesh-regions): each region is a network of its own with a
// virtual IPv4 range that no other region overlaps. Its lower half is the
// server segment, from which Control gives servers and boundary nodes a
// fixed address; the upper half is the device pool (allocated to devices
// by a later step).
//
// A node has one home region. A boundary node joins every region: it has a
// fixed address in each, the other boundary nodes of a region are the
// region's initial peers, and in each region it advertises the ranges of the
// other regions, so traffic between regions goes through it.
//
// The mesh runs in the node's kernel; Control only plans it. The member
// "mesh" of a node's desired configuration (NodeMember) lists the networks
// of the node's enabled regions, and the node's Agent reports their status
// as the package report "mesh.status" (RecordStatus). The contract with the
// Agent is docs/design/mesh-regions/agent-contract.md. The whole feature
// is the gated feature "mesh" (internal/features): off in releases until the
// kernel runs the mesh.
package meshregion

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/AnixOps/anix-control/sdk/agentcontrol"
	"github.com/AnixOps/anix-control/v5/internal/bigcloud"
	"github.com/AnixOps/anix-control/v5/internal/features"
	"github.com/AnixOps/anix-control/v5/internal/meshnative"
	"github.com/AnixOps/anix-control/v5/internal/meshsecret"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Feature is the gated feature of the mesh.
const Feature = "mesh"

// The desired configuration member and the status report.
const (
	Member         = "mesh"
	StatusPluginID = "mesh"
	StatusKind     = "mesh.status"
	StatusVersion  = "v1"
)

// Network settings Control fixes for every region network.
const (
	// Port is the TCP and UDP port the nodes listen on.
	Port          = 11010
	networkCipher = "aes-gcm"
	policy        = "latency"
)

var (
	ErrNotFound = errors.New("not found")
	ErrInvalid  = errors.New("invalid mesh request")
	// ErrConflict: the change collides with another region or member.
	ErrConflict = errors.New("mesh conflict")
	// ErrFull: the region's server segment has no free address.
	ErrFull = errors.New("the region's server segment is full")
	// ErrNotMember: a report of a node that is in no region.
	ErrNotMember = errors.New("the node is not in the mesh")
)

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
}

func conflict(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrConflict, fmt.Sprintf(format, args...))
}

var codePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,14}[a-z0-9]$`)

// privateRanges are the ranges a region's range must fall in.
var privateRanges = []netip.Prefix{
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("100.64.0.0/10"),
}

// RegionInput creates or changes a region.
type RegionInput struct {
	Code    string `json:"code"`
	Name    string `json:"name"`
	CIDR    string `json:"cidr"`
	Enabled bool   `json:"enabled"`
	Sort    int    `json:"sort"`
}

// Region is a region with its members, for the administrator.
type Region struct {
	model.MeshRegion
	Members []MemberView `json:"members"`
	// ResolverAddress is the region's fixed resolver address, which no
	// node is given (ResolverAddress).
	ResolverAddress string `json:"resolver_address"`
	// Warnings: WarningFewBoundaryNodes when the region is enabled with
	// fewer than two boundary nodes (R19); WarningSharedAddressSpace when
	// its range lies in 100.64.0.0/10; WarningResolverAddressHeld while a
	// device holds its resolver address, which is then not delivered;
	// WarningSecretUnavailable when the region is enabled and its sealed
	// network key is missing or does not open, so that the region is not
	// delivered.
	Warnings []string `json:"warnings"`
}

// WarningFewBoundaryNodes: an enabled region has fewer than two boundary
// nodes, so a failing one cuts it off from the other regions.
const WarningFewBoundaryNodes = "few_boundary_nodes"

// WarningResolverAddressHeld: a device holds the region's resolver
// address from before it was reserved, so the nodes are not given it
// (dns.resolver_address) until the device takes another address.
const WarningResolverAddressHeld = "resolver_address_held"

// WarningMeshConfigHeld: a warning of a member row. The node's mesh
// configuration is held because a network key it should get cannot be
// unsealed (ErrConfigHeld): the node keeps the configuration it has until
// the key opens again. The region's (or the legacy network's) own warning is
// secret_unavailable.
const WarningMeshConfigHeld = "mesh_config_held"

// WarningMeshHeld: a warning of a member row. The node's Agent reported the
// top-level "held": true of its status: it keeps the network state it has
// because the panel sent the held mesh member ({"hold": true}).
const WarningMeshHeld = "mesh_held"

// reportedHeld tells whether a node's report has the top-level "held": true.
func reportedHeld(payload string) bool {
	var shape struct {
		Held bool `json:"held"`
	}
	return json.Unmarshal([]byte(payload), &shape) == nil && shape.Held
}

// WarningSecretUnavailable: an enabled region's network key is missing or
// cannot be unsealed (no usable root key, or a key sealed under another),
// so the region network is delivered to no node and no device. The legacy
// networks have the same warning (WarningLegacySecretUnavailable).
const WarningSecretUnavailable = "secret_unavailable"

// MemberView is a membership with its node and the node's last status.
type MemberView struct {
	model.MeshMember
	NodeName string `json:"node_name"`
	NodeHost string `json:"node_host"`
	// Status is the node's last report as the Agent sent it, nil before
	// the first.
	Status           json.RawMessage `json:"status" swaggertype:"object"`
	StatusObservedAt *time.Time      `json:"status_observed_at"`
	StatusReceivedAt *time.Time      `json:"status_received_at"`
	// RegionSuggestion is the move the node's kernel suggests in its last
	// status (region_probe.suggestion, appendix D.6): null for none.
	RegionSuggestion *RegionSuggestion `json:"region_suggestion"`
	// LocalLegacy: the local legacy networks the node's Agent keeps
	// (legacylocal.go), on the home row only.
	LocalLegacy []LocalLegacy `json:"local_legacy"`
	// HeldForLocalLegacy: on the home row, the registered names of local
	// legacy networks no legacy network of the panel has, while the node's
	// mesh member is held for them (it has such a registration and its report
	// does not list mesh_legacy_keep); empty otherwise.
	HeldForLocalLegacy []string `json:"held_for_local_legacy"`
	// OnTransitionPort: on the home row, the node's region network listens on
	// the transition port, because its legacy network comes from the machine (a
	// held node keeps the member it has, so it is false there).
	OnTransitionPort bool `json:"on_transition_port"`
	// TransitionPortConflict: with OnTransitionPort, what else listens on
	// the transition port at the node (a phrase naming the use); empty when
	// nothing known does.
	TransitionPortConflict string `json:"transition_port_conflict,omitempty"`
	// DeliveredIDs: the ids of the networks the panel delivers to the node
	// (its enabled regions and the legacy networks it bridges); a reported
	// id outside them that has the form legacy-local[-N] is a kept local
	// network.
	DeliveredIDs []string `json:"delivered_ids"`
	// ExternalBridge: the node is an external network bridge of its home
	// region (R36).
	ExternalBridge bool `json:"external_bridge"`
	// UnmanagedPeerAddresses lists currently reported peer addresses without
	// a Control allocation in this membership's region.
	UnmanagedPeerAddresses []string `json:"unmanaged_peer_addresses,omitempty"`
	// Warnings: WarningStaticKeyTaken when the node's static key in
	// this region is a device's or another node's.
	Warnings []string `json:"warnings"`
}

// List answers every region in order with its members.
func List(ctx context.Context, db *gorm.DB) ([]Region, error) {
	var answer []Region
	err := addressSnapshot(db.WithContext(ctx), func(tx *gorm.DB) error {
		var err error
		answer, err = listRegions(tx, tx.NowFunc())
		return err
	})
	return answer, err
}

func listRegions(db *gorm.DB, now time.Time) ([]Region, error) {
	var regions []model.MeshRegion
	if err := db.Order("sort ASC, id ASC").Find(&regions).Error; err != nil {
		return nil, err
	}
	var members []model.MeshMember
	if err := db.Order("home DESC, address ASC").Find(&members).Error; err != nil {
		return nil, err
	}
	var devices []model.MeshDevice
	if err := db.Select("region_id", "address").Where("address IS NOT NULL").Find(&devices).Error; err != nil {
		return nil, err
	}
	allocated := regionAllocations(members, devices)
	var statuses []model.MeshStatus
	if err := db.Find(&statuses).Error; err != nil {
		return nil, err
	}
	byNode := map[string]model.MeshStatus{}
	for _, status := range statuses {
		byNode[status.NodeRef] = status
	}
	infos := map[string]nodeInfo{}
	for _, member := range members {
		if _, done := infos[member.NodeRef]; done {
			continue
		}
		info, err := lookupNode(db, member.NodeRef)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return nil, err
		}
		infos[member.NodeRef] = info
	}
	payloads := make(map[string]string, len(statuses))
	for _, status := range statuses {
		payloads[status.NodeRef] = status.Payload
	}
	codes := make(map[uint]string, len(regions))
	for _, region := range regions {
		codes[region.ID] = region.Code
	}
	keyWarnings, err := memberKeyWarnings(db, members, payloads, codes)
	if err != nil {
		return nil, err
	}
	memberRefs := make([]string, 0, len(infos))
	for ref := range infos {
		memberRefs = append(memberRefs, ref)
	}
	holds, err := localHolds(db, memberRefs, payloads)
	if err != nil {
		return nil, err
	}
	resolvers, err := resolverAddresses(db, regions)
	if err != nil {
		return nil, err
	}
	held, err := heldNodes(db, regions, members)
	if err != nil {
		return nil, err
	}
	over, err := nodesOverRoutePrefixes(db, regions, members)
	if err != nil {
		return nil, err
	}
	delivered, err := deliveredIDs(db, members, regions)
	if err != nil {
		return nil, err
	}
	var bridgeRefs []string
	if err := db.Model(&model.MeshExternalBridge{}).Pluck("node_ref", &bridgeRefs).Error; err != nil {
		return nil, err
	}
	bridges := make(map[string]bool, len(bridgeRefs))
	for _, ref := range bridgeRefs {
		bridges[ref] = true
	}
	answer := make([]Region, len(regions))
	index := map[uint]int{}
	for i, region := range regions {
		answer[i] = Region{MeshRegion: region, Members: []MemberView{}, Warnings: []string{}}
		if prefix, err := netip.ParsePrefix(region.CIDR); err == nil {
			answer[i].ResolverAddress = ResolverAddress(prefix).String()
		}
		if inSharedSpace(region.CIDR) {
			answer[i].Warnings = append(answer[i].Warnings, WarningSharedAddressSpace)
		}
		if answer[i].ResolverAddress != "" && resolvers[region.ID] == "" {
			answer[i].Warnings = append(answer[i].Warnings, WarningResolverAddressHeld)
		}
		// Only whether the key opens is asked: nothing of it is kept.
		if region.Enabled && checkRegionSecret(region) != nil {
			answer[i].Warnings = append(answer[i].Warnings, WarningSecretUnavailable)
		}
		index[region.ID] = i
	}
	for _, member := range members {
		i, ok := index[member.RegionID]
		if !ok {
			continue
		}
		view := MemberView{MeshMember: member, NodeName: infos[member.NodeRef].name, NodeHost: infos[member.NodeRef].host, ExternalBridge: member.Home && bridges[member.NodeRef], Warnings: []string{}}
		if warnings, ok := keyWarnings[member.ID]; ok {
			view.Warnings = warnings
		}
		if (held[member.NodeRef] || over[member.NodeRef]) && !contains(view.Warnings, WarningMeshConfigHeld) {
			view.Warnings = append(view.Warnings, WarningMeshConfigHeld)
		}
		if over[member.NodeRef] {
			view.Warnings = append(view.Warnings, WarningRoutePrefixesExceeded)
		}
		view.LocalLegacy = []LocalLegacy{}
		view.HeldForLocalLegacy = []string{}
		if hold := holds[member.NodeRef]; member.Home {
			view.OnTransitionPort = hold.Machine && !hold.Held
			if view.OnTransitionPort {
				if view.TransitionPortConflict, err = transitionPortConflict(db, member.NodeRef); err != nil {
					return nil, err
				}
			}
			if hold.Held {
				view.HeldForLocalLegacy = hold.Unmatched
			}
		}
		view.DeliveredIDs = make([]string, 0, len(delivered[member.NodeRef]))
		for id := range delivered[member.NodeRef] {
			view.DeliveredIDs = append(view.DeliveredIDs, id)
		}
		sort.Strings(view.DeliveredIDs)
		if status, ok := byNode[member.NodeRef]; ok {
			if member.Home {
				var warnings []string
				view.LocalLegacy, warnings = localLegacy(status.Payload, delivered[member.NodeRef])
				view.Warnings = append(view.Warnings, warnings...)
			}
			if reportedHeld(status.Payload) && !contains(view.Warnings, WarningMeshHeld) {
				view.Warnings = append(view.Warnings, WarningMeshHeld)
			}
			if !held[member.NodeRef] && !over[member.NodeRef] && !holds[member.NodeRef].Held {
				view.UnmanagedPeerAddresses = unmanagedPeerAddresses(status, answer[i].MeshRegion, allocated[member.RegionID], now)
				if len(view.UnmanagedPeerAddresses) != 0 {
					view.Warnings = append(view.Warnings, WarningAddressUnmanaged)
				}
			}
			view.Status = json.RawMessage(status.Payload)
			view.RegionSuggestion = suggestionOf(status.Payload)
			view.StatusObservedAt, view.StatusReceivedAt = &status.ObservedAt, &status.ReceivedAt
		}
		answer[i].Members = append(answer[i].Members, view)
	}
	for i := range answer {
		boundaries := 0
		for _, member := range answer[i].Members {
			if !member.Home || member.Boundary {
				boundaries++
			}
		}
		if answer[i].Enabled && boundaries < 2 {
			answer[i].Warnings = append(answer[i].Warnings, WarningFewBoundaryNodes)
		}
	}
	return answer, nil
}

// normalize checks input and answers its canonical range.
func normalize(input *RegionInput) (netip.Prefix, error) {
	if !codePattern.MatchString(input.Code) {
		return netip.Prefix{}, invalid("code: 2 to 16 lowercase letters, digits or dashes, starting with a letter and ending with a letter or digit")
	}
	if isReservedLocalCode(input.Code) {
		return netip.Prefix{}, invalid("code: codes starting with %q are reserved", reservedLocalPrefix)
	}
	if n := utf8.RuneCountInString(input.Name); n == 0 || n > 32 {
		return netip.Prefix{}, invalid("name: 1 to 32 characters")
	}
	prefix, err := netip.ParsePrefix(input.CIDR)
	if err != nil || !prefix.Addr().Is4() || prefix.Masked() != prefix {
		return netip.Prefix{}, invalid("cidr: an IPv4 network such as 10.150.0.0/16")
	}
	if prefix.Bits() < 8 || prefix.Bits() > 24 {
		return netip.Prefix{}, invalid("cidr: a prefix length of 8 to 24")
	}
	inside := false
	for _, private := range privateRanges {
		inside = inside || (private.Bits() <= prefix.Bits() && private.Contains(prefix.Addr()))
	}
	if !inside {
		return netip.Prefix{}, invalid("cidr: inside 10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16 or 100.64.0.0/10")
	}
	input.CIDR = prefix.String()
	return prefix, nil
}

// checkRegion refuses a code or range another region (not id) has, and a
// prefix length other than the other regions': every region network has
// the same one, or nodes of one region drop traffic for another.
func checkRegion(tx *gorm.DB, id uint, input RegionInput, prefix netip.Prefix) error {
	var others []model.MeshRegion
	if err := tx.Where("id <> ?", id).Find(&others).Error; err != nil {
		return err
	}
	for _, other := range others {
		if other.Code == input.Code {
			return conflict("another region has the code %q", input.Code)
		}
		otherPrefix, err := netip.ParsePrefix(other.CIDR)
		if err != nil {
			continue
		}
		if otherPrefix.Overlaps(prefix) {
			return conflict("the range overlaps region %q (%s)", other.Code, other.CIDR)
		}
		if otherPrefix.Bits() != prefix.Bits() {
			return conflict("every region has the same prefix length: /%d like region %q", otherPrefix.Bits(), other.Code)
		}
	}
	if err := checkOutsideSettings(tx, prefix); err != nil {
		return err
	}
	if err := checkBridgeRoutes(tx, "cidr", prefix); err != nil {
		return err
	}
	if err := checkRegionAgainstLegacy(tx, input.Code); err != nil {
		return err
	}
	if err := checkLegacyOverlap(tx, "cidr", prefix); err != nil {
		return err
	}
	return checkFullNodeSubnets(tx, "cidr", prefix)
}

// CreateRegion creates a region; every boundary node gets an address in it.
func CreateRegion(ctx context.Context, db *gorm.DB, input RegionInput, now time.Time) (model.MeshRegion, error) {
	prefix, err := normalize(&input)
	if err != nil {
		return model.MeshRegion{}, err
	}
	row := model.MeshRegion{Code: input.Code, Name: input.Name, CIDR: input.CIDR, Enabled: input.Enabled, Sort: input.Sort, CreatedAt: now, UpdatedAt: now}
	err = change(ctx, db, func(tx *gorm.DB) error {
		if err := lockAddressPlan(tx); err != nil {
			return err
		}
		if err := checkRegion(tx, 0, input, prefix); err != nil {
			return err
		}
		// The key is sealed with the row id (the code can change, the id
		// does not), so the row is inserted first and sealed in the same
		// transaction: no plaintext key is ever written. Without a usable
		// root key nothing is created.
		if !meshsecret.ValidKEK(meshsecret.KEK()) {
			return errNoKEK()
		}
		row.ID, row.SecretSealed = 0, "" // a retried change starts from a clean row
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
		sealedKey, err := sealRegionSecret(row.ID, rand.Text())
		if err != nil {
			return err
		}
		if err := updateExisting(tx, &model.MeshRegion{}, row.ID, map[string]any{"secret_sealed": sealedKey}, "region"); err != nil {
			return err
		}
		row.SecretSealed = sealedKey
		var boundaries []model.MeshMember
		if err := tx.Where("home = ? AND boundary = ?", true, true).Order("id ASC").Find(&boundaries).Error; err != nil {
			return err
		}
		for _, boundary := range boundaries {
			if _, err := join(tx, row, boundary.NodeRef, false, false, now); err != nil {
				return err
			}
		}
		// Every boundary node advertises the range of the new region.
		return checkBoundaryRoutePrefixes(tx)
	})
	return row, err
}

// checkBoundaryRoutePrefixes checks the route prefixes of every boundary node
// (and so refuses a change of the regions that would put one over the limit).
func checkBoundaryRoutePrefixes(tx *gorm.DB) error {
	refs, err := boundaryNodeRefs(tx)
	if err != nil {
		return err
	}
	return checkRoutePrefixes(tx, refs...)
}

// UpdateRegion changes a region. Its range changes only while it has no
// members; enabling it gives it a network key when it has none.
func UpdateRegion(ctx context.Context, db *gorm.DB, id uint, input RegionInput, now time.Time) (model.MeshRegion, error) {
	prefix, err := normalize(&input)
	if err != nil {
		return model.MeshRegion{}, err
	}
	var row model.MeshRegion
	err = change(ctx, db, func(tx *gorm.DB) error {
		if err := lockAddressPlan(tx); err != nil {
			return err
		}
		// Locked first, so that no member or device joins the region
		// between the checks below and the change.
		if err := findLockedRegion(tx, id, &row); err != nil {
			return err
		}
		if err := checkRegion(tx, id, input, prefix); err != nil {
			return err
		}
		// Disabling delivers no network to its nodes: a legacy item would go too.
		if row.Enabled && !input.Enabled {
			if err := checkRegionLegacyNodes(tx, id); err != nil {
				return err
			}
		}
		// The code names the network and every name in the region.
		if input.CIDR != row.CIDR || input.Code != row.Code {
			var count int64
			if err := tx.Model(&model.MeshMember{}).Where("region_id = ?", id).Count(&count).Error; err != nil {
				return err
			}
			if count > 0 {
				return conflict("the range and the code of a region with members cannot change")
			}
			if err := regionHasDevices(tx, id); err != nil {
				return err
			}
		}
		if input.CIDR != row.CIDR {
			// A full node credential not yet used takes the lowest free
			// address of the new range.
			if err := tx.Model(&model.MeshFullNode{}).Where("device_id IS NULL AND enrollment_id IN (?)", unusedEnrollments(tx, id)).
				Updates(map[string]any{"address": "", "updated_at": now}).Error; err != nil {
				return err
			}
		}
		if row.SecretSealed == "" {
			sealedKey, err := sealRegionSecret(row.ID, rand.Text())
			if err != nil {
				return err
			}
			row.SecretSealed = sealedKey
		}
		// The old plaintext column stays empty (0061_mesh_secret_sealing).
		row.PlainSecret = ""
		changesAdvertise := input.Enabled && (!row.Enabled || input.CIDR != row.CIDR)
		row.Code, row.Name, row.CIDR, row.Enabled, row.Sort, row.UpdatedAt = input.Code, input.Name, input.CIDR, input.Enabled, input.Sort, now
		if err := saveExisting(tx, &row, "region"); err != nil {
			return err
		}
		// Enabling a region or changing its range changes what every
		// boundary node advertises. Enabling also counts the host groups and
		// legacy bridges of the region's own nodes, which were not counted
		// while it was disabled (they can pile up on a non-boundary node).
		if changesAdvertise {
			refs, err := boundaryNodeRefs(tx)
			if err != nil {
				return err
			}
			var members []string
			if err := tx.Model(&model.MeshMember{}).Where("region_id = ?", row.ID).Pluck("node_ref", &members).Error; err != nil {
				return err
			}
			return checkRoutePrefixes(tx, append(refs, members...)...)
		}
		return nil
	})
	return row, err
}

// RotateRegionSecret gives a region a new network key, so that a device
// whose token was revoked or that was deleted no longer joins with the key
// it kept. Every member gets the new key at once; devices read it with
// their next configuration.
func RotateRegionSecret(ctx context.Context, db *gorm.DB, id uint, now time.Time) error {
	return change(ctx, db, func(tx *gorm.DB) error {
		var row model.MeshRegion
		if err := findLockedRegion(tx, id, &row); err != nil {
			return err
		}
		sealedKey, err := sealRegionSecret(row.ID, rand.Text())
		if err != nil {
			return err
		}
		return tx.Model(&row).Updates(map[string]any{"secret_sealed": sealedKey, "secret": "", "updated_at": now}).Error
	})
}

// DeleteRegion deletes a region that is no node's home region; the boundary
// nodes leave it. Its native network goes with it, CA keys included.
func DeleteRegion(ctx context.Context, db *gorm.DB, id uint) error {
	return change(ctx, db, func(tx *gorm.DB) error {
		// Locked first, so that no member or device joins the region
		// between the checks below and the delete.
		var row model.MeshRegion
		if err := findLockedRegion(tx, id, &row); err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&model.MeshMember{}).Where("region_id = ? AND home = ?", id, true).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return conflict("the region is the home region of %d nodes; move or remove them first", count)
		}
		if err := regionHasDevices(tx, id); err != nil {
			return err
		}
		if err := regionHasPendingChanges(tx, id); err != nil {
			return err
		}
		if err := tx.Where("region_id = ?", id).Delete(&model.MeshMember{}).Error; err != nil {
			return err
		}
		// Unused credentials for the region can no longer be used.
		if err := tx.Where("device_id IS NULL AND enrollment_id IN (?)", unusedEnrollments(tx, id)).Delete(&model.MeshFullNode{}).Error; err != nil {
			return err
		}
		if err := tx.Where("region_id = ? AND used_at IS NULL", id).Delete(&model.MeshEnrollment{}).Error; err != nil {
			return err
		}
		// Nothing can name the native network again: its sealed CA keys go
		// with the region.
		if err := meshnative.DeleteNetwork(tx, id); err != nil {
			return err
		}
		return tx.Delete(&row).Error
	})
}

// AddNode makes regionID the home region of node, with a fixed address
// from its server segment; a boundary node joins every other region too.
func AddNode(ctx context.Context, db *gorm.DB, regionID uint, node agentcontrol.AgentNode, boundary bool, now time.Time) (model.MeshMember, error) {
	return addNode(ctx, db, regionID, node, boundary, model.MeshBasisAdmin, now)
}

// addNode is AddNode with the basis of the node's region (appendix D.9.1).
func addNode(ctx context.Context, db *gorm.DB, regionID uint, node agentcontrol.AgentNode, boundary bool, basis string, now time.Time) (model.MeshMember, error) {
	var row model.MeshMember
	err := change(ctx, db, func(tx *gorm.DB) error {
		if boundary {
			if err := lockAllRegions(tx); err != nil {
				return err
			}
		}
		if _, err := lookupNode(tx, node.String()); err != nil {
			return err
		}
		if err := refuseBigCloud(tx, node.String()); err != nil {
			return err
		}
		var region model.MeshRegion
		if err := findRegion(tx, regionID, &region); err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&model.MeshMember{}).Where("node_ref = ?", node.String()).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return conflict("the node is already in a region")
		}
		// An administrator's choice replaces waiting for the latencies.
		if err := tx.Where("node_ref = ?", node.String()).Delete(&model.MeshAutoNode{}).Error; err != nil {
			return err
		}
		var err error
		if row, err = join(tx, region, node.String(), true, boundary, now); err != nil {
			return err
		}
		if err := setBasis(tx, &row, basis); err != nil {
			return err
		}
		if boundary {
			if err := joinOthers(tx, node.String(), regionID, now); err != nil {
				return err
			}
			// A boundary node advertises the range of every other region.
			return checkRoutePrefixes(tx, node.String())
		}
		return nil
	})
	return row, err
}

// UpdateMember changes the node of the home membership memberID: it moves
// to the region regionID (0 keeps its region), where it gets a new fixed
// address, and becomes a boundary node (an address in every other region)
// or an ordinary member. It answers the node's home membership. actor is
// the administrator recorded on a move.
func UpdateMember(ctx context.Context, db *gorm.DB, memberID, regionID uint, boundary bool, actor *uint, now time.Time) (model.MeshMember, error) {
	var row model.MeshMember
	err := change(ctx, db, func(tx *gorm.DB) error {
		// A move or a boundary node chooses addresses in more than one
		// region.
		if err := lockAllRegions(tx); err != nil {
			return err
		}
		home, err := findHome(tx, memberID)
		if err != nil {
			return err
		}
		row = home
		moved := regionID != 0 && regionID != home.RegionID
		if moved {
			if row, err = moveNode(tx, home, regionID, boundary, model.MeshBasisAdmin, now); err != nil {
				return err
			}
			if err := recordMove(tx, &home.NodeRef, nil, home.RegionID, regionID, home.Address, row.Address, actor, now); err != nil {
				return err
			}
		} else if home.Boundary != boundary {
			if err := tx.Model(&row).Update("boundary", boundary).Error; err != nil {
				return err
			}
		}
		if boundary {
			if err := joinOthers(tx, home.NodeRef, row.RegionID, now); err != nil {
				return err
			}
		} else if err := tx.Where("node_ref = ? AND home = ?", home.NodeRef, false).Delete(&model.MeshMember{}).Error; err != nil {
			return err
		}
		// A boundary node advertises the range of every other region, and a
		// node that moved counts the host groups of its new region.
		if boundary || moved {
			return checkRoutePrefixes(tx, home.NodeRef)
		}
		return nil
	})
	return row, err
}

// moveNode makes regionID the home region of the node of home, with a new
// fixed address there; the caller rejoins the other regions of a boundary
// node.
func moveNode(tx *gorm.DB, home model.MeshMember, regionID uint, boundary bool, basis string, now time.Time) (model.MeshMember, error) {
	if err := checkGatewayStays(tx, home.NodeRef); err != nil {
		return model.MeshMember{}, err
	}
	var region model.MeshRegion
	if err := findRegion(tx, regionID, &region); err != nil {
		return model.MeshMember{}, err
	}
	// Its paths were of the region it leaves.
	if err := deleteSourcePaths(tx, AllowNode+":"+home.NodeRef); err != nil {
		return model.MeshMember{}, err
	}
	result := tx.Where("node_ref = ? AND region_id IN ?", home.NodeRef, []uint{home.RegionID, regionID}).Delete(&model.MeshMember{})
	if result.Error != nil {
		return model.MeshMember{}, result.Error
	}
	if result.RowsAffected == 0 {
		return model.MeshMember{}, conflict("the node left the mesh meanwhile")
	}
	row, err := join(tx, region, home.NodeRef, true, boundary, now)
	if err != nil {
		return row, err
	}
	return row, setBasis(tx, &row, basis)
}

// setBasis records why the home membership row is in its region.
func setBasis(tx *gorm.DB, row *model.MeshMember, basis string) error {
	row.RegionBasis = &basis
	return updateExisting(tx, &model.MeshMember{}, row.ID, map[string]any{"region_basis": basis}, "member")
}

// RemoveNode takes the node of the home membership memberID out of the
// mesh.
func RemoveNode(ctx context.Context, db *gorm.DB, memberID uint) error {
	_, err := RemoveNodeWithPaths(ctx, db, memberID)
	return err
}

// RemoveNodeWithPaths is RemoveNode that answers how many custom paths
// naming the node it deleted, as the transaction deleted them.
func RemoveNodeWithPaths(ctx context.Context, db *gorm.DB, memberID uint) (int, error) {
	paths := 0
	err := change(ctx, db, func(tx *gorm.DB) error {
		home, err := findHome(tx, memberID)
		if err != nil {
			return err
		}
		if err := checkGatewayStays(tx, home.NodeRef); err != nil {
			return err
		}
		// The node's member rows before its changes, in the order an
		// approval of a change takes them.
		if err := lockRows(tx, &model.MeshMember{}, "node_ref = ?", home.NodeRef); err != nil {
			return err
		}
		if err := rejectPendingOf(tx, home.NodeRef, "the node left the mesh", time.Now().UTC()); err != nil {
			return err
		}
		deleted, err := deleteMemberPaths(tx, AllowNode+":"+home.NodeRef)
		if err != nil {
			return err
		}
		paths = deleted
		return tx.Where("node_ref = ?", home.NodeRef).Delete(&model.MeshMember{}).Error
	})
	return paths, err
}

// findRegion reads a region a change is about to use, after locking its
// row (findLockedRegion): a range or a state read before the lock could
// change before the transaction ends.
func findRegion(tx *gorm.DB, id uint, row *model.MeshRegion) error {
	return findLockedRegion(tx, id, row)
}

// forUpdate makes tx's next read lock the rows it reads until the
// transaction ends (PostgreSQL).
func forUpdate(tx *gorm.DB) *gorm.DB {
	if tx.Name() != "postgres" {
		return tx
	}
	return tx.Clauses(clause.Locking{Strength: "UPDATE"})
}

// saveExisting writes every field of row, which must still exist. Unlike
// Save, which inserts a row when its update matches none, it refuses a row
// a change at the same time deleted, instead of bringing it back.
func saveExisting(tx *gorm.DB, row any, what string) error {
	result := tx.Model(row).Select("*").Updates(row)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return conflict("the %s was removed meanwhile", what)
	}
	return nil
}

// updateExisting writes only the given columns of the row of table with
// id, which must still exist. A change writes the columns it owns, so
// that it does not write back another change's columns from a row read
// before that change.
func updateExisting(tx *gorm.DB, table any, id uint, columns map[string]any, what string) error {
	result := tx.Model(table).Where("id = ?", id).Updates(columns)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return conflict("the %s was removed meanwhile", what)
	}
	return nil
}

// lockRows locks the rows of table that match the condition until the
// transaction ends (PostgreSQL).
func lockRows(tx *gorm.DB, table any, query string, args ...any) error {
	if tx.Name() != "postgres" {
		return nil
	}
	var ids []uint
	return tx.Model(table).Clauses(clause.Locking{Strength: "UPDATE"}).Where(query, args...).Order("id ASC").Pluck("id", &ids).Error
}

// readRegion reads a region without locking it, for an answer that
// changes nothing.
func readRegion(db *gorm.DB, id uint, row *model.MeshRegion) error {
	var rows []model.MeshRegion
	if err := db.Where("id = ?", id).Limit(1).Find(&rows).Error; err != nil {
		return err
	}
	if len(rows) == 0 {
		return fmt.Errorf("%w: region %d", ErrNotFound, id)
	}
	*row = rows[0]
	return nil
}

func findHome(tx *gorm.DB, memberID uint) (model.MeshMember, error) {
	var rows []model.MeshMember
	// Locked: a node removed or moved at the same time is not changed
	// again from a row read before.
	if err := forUpdate(tx).Where("id = ? AND home = ?", memberID, true).Limit(1).Find(&rows).Error; err != nil {
		return model.MeshMember{}, err
	}
	if len(rows) == 0 {
		return model.MeshMember{}, fmt.Errorf("%w: member %d", ErrNotFound, memberID)
	}
	return rows[0], nil
}

// joinOthers gives a boundary node an address in every region but home
// where it has none.
func joinOthers(tx *gorm.DB, nodeRef string, home uint, now time.Time) error {
	var regions []model.MeshRegion
	if err := tx.Where("id <> ? AND id NOT IN (?)", home,
		tx.Model(&model.MeshMember{}).Select("region_id").Where("node_ref = ?", nodeRef)).Order("id ASC").Find(&regions).Error; err != nil {
		return err
	}
	for _, region := range regions {
		if _, err := join(tx, region, nodeRef, false, false, now); err != nil {
			return err
		}
	}
	return nil
}

// join gives nodeRef the lowest free address of region's server segment.
func join(tx *gorm.DB, region model.MeshRegion, nodeRef string, home, boundary bool, now time.Time) (model.MeshMember, error) {
	if err := requireNativeNode(tx, region, nodeRef); err != nil {
		return model.MeshMember{}, err
	}
	prefix, err := netip.ParsePrefix(region.CIDR)
	if err != nil {
		return model.MeshMember{}, fmt.Errorf("region %q: %w", region.Code, err)
	}
	used, err := usedServerAddresses(tx, region.ID, 0, now)
	if err != nil {
		return model.MeshMember{}, err
	}
	address, ok := freeServerAddress(prefix, used)
	if !ok {
		return model.MeshMember{}, fmt.Errorf("%w: %s", ErrFull, region.Code)
	}
	row := model.MeshMember{RegionID: region.ID, NodeRef: nodeRef, Address: address.String(), Home: home, Boundary: boundary, CreatedAt: now}
	return row, tx.Create(&row).Error
}

// freeServerAddress is the lowest address of the lower half of prefix, after
// the network address, that used does not hold.
func freeServerAddress(prefix netip.Prefix, used []string) (netip.Addr, bool) {
	taken := make(map[string]bool, len(used))
	for _, address := range used {
		taken[address] = true
	}
	half := uint32(1) << (31 - prefix.Bits())
	base := prefix.Addr().As4()
	start := binary.BigEndian.Uint32(base[:])
	for offset := uint32(1); offset < half; offset++ {
		var b [4]byte
		binary.BigEndian.PutUint32(b[:], start+offset)
		address := netip.AddrFrom4(b)
		if !taken[address.String()] {
			return address, true
		}
	}
	return netip.Addr{}, false
}

type nodeInfo struct{ name, host string }

// lookupNode answers a node's name and host; ErrNotFound when it does not
// exist.
// refuseBigCloud refuses a big-cloud node (internal/bigcloud) as a member,
// bridge or boundary of the mesh: it runs only the Agent and forwards with
// nftables.
func refuseBigCloud(tx *gorm.DB, ref string) error {
	if err := bigcloud.Refuse(tx, ref, "join the mesh"); err != nil {
		if errors.Is(err, bigcloud.ErrBigCloudNode) {
			return conflict("%v", err)
		}
		return err
	}
	return nil
}

func lookupNode(tx *gorm.DB, ref string) (nodeInfo, error) {
	node, err := agentcontrol.ParseAgentNode(ref)
	if err != nil {
		return nodeInfo{}, invalid("node: proxy-<id> or forward-<id>")
	}
	var table any = &model.Node{}
	if node.Kind == agentcontrol.NodeKindForward {
		table = &model.ForwardNode{}
	}
	var rows []struct{ Name, Host string }
	if err := tx.Model(table).Select("name", "host").Where("id = ?", node.ID).Limit(1).Find(&rows).Error; err != nil {
		return nodeInfo{}, err
	}
	if len(rows) == 0 {
		return nodeInfo{}, fmt.Errorf("%w: node %s", ErrNotFound, ref)
	}
	return nodeInfo{name: rows[0].Name, host: rows[0].Host}, nil
}

// heldNodes answers the nodes (by node ref) whose mesh configuration NodeMember
// holds: a member of an enabled region whose network key does not open, or
// the home member of one whose legacy network key does not. Only whether a
// key opens is asked.
func heldNodes(db *gorm.DB, regions []model.MeshRegion, members []model.MeshMember) (map[string]bool, error) {
	held := map[string]bool{}
	enabled := map[uint]model.MeshRegion{}
	for _, region := range regions {
		if region.Enabled {
			enabled[region.ID] = region
		}
	}
	var bridges []model.MeshLegacyBridge
	if err := db.Order("id ASC").Find(&bridges).Error; err != nil {
		return nil, err
	}
	var networks []model.MeshLegacyNetwork
	if err := db.Find(&networks).Error; err != nil {
		return nil, err
	}
	broken := map[uint]bool{}
	for _, network := range networks {
		// A network that is being decommissioned is delivered to nobody, and one
		// that is done has no key: neither holds a node.
		broken[network.ID] = network.DecommissionState == "" && checkLegacySecret(network.Code, network.SecretSealed) != nil
	}
	bridged := map[string]bool{}
	for _, bridge := range bridges {
		bridged[bridge.NodeRef] = bridged[bridge.NodeRef] || broken[bridge.LegacyNetworkID]
	}
	delivering, err := deliveredMemberRows(db, "", 0)
	if err != nil {
		return nil, err
	}
	for _, row := range delivering {
		bridged[row.NodeRef] = bridged[row.NodeRef] || broken[row.LegacyID]
	}
	for _, member := range members {
		region, ok := enabled[member.RegionID]
		if !ok {
			continue
		}
		if checkRegionSecret(region) != nil || (member.Home && bridged[member.NodeRef]) {
			held[member.NodeRef] = true
		}
	}
	return held, nil
}

// NodeMember is the member "mesh" of node's desired configuration: the
// networks of its enabled regions (agent-contract.md section 2), nil when
// it is in none, when the feature is off, or before the tables exist. When
// a network key the node should get (a region's, or the legacy network's of
// a bridge it is) cannot be unsealed, a node whose report lists mesh_hold
// (FeatureAgentHold) gets the held member {"hold": true, "region": ...}, with
// no "networks" at all (the Agent keeps the network state it has, and the
// other members of its configuration are built and pushed as usual); any
// other node gets ErrConfigHeld and no member: the whole configuration is
// held, no item is dropped, and never an empty "networks" (which the Agent
// reads as "retire every network").
func NodeMember(db *gorm.DB, node agentcontrol.AgentNode) (map[string]any, error) {
	member, err := nodeMember(db, node)
	if !errors.Is(err, ErrConfigHeld) {
		return member, err
	}
	capable, featuresErr := nodeHonoursHold(db, node.String())
	if featuresErr != nil {
		return nil, featuresErr
	}
	if !capable {
		return nil, err
	}
	slog.Warn("mesh: only the node's mesh configuration is held, the rest of its configuration is built as usual", "node", node.String())
	return heldMember(db, node.String())
}

// nodeHonoursHold tells whether the node's latest report lists the Agent
// feature mesh_hold: an older Agent ignores the flag and would apply the rest
// of the snapshot as if the mesh member were empty, so it is never sent one.
func nodeHonoursHold(db *gorm.DB, nodeRef string) (bool, error) {
	var rows []model.MeshStatus
	if err := db.Where("node_ref = ?", nodeRef).Limit(1).Find(&rows).Error; err != nil {
		return false, err
	}
	return len(rows) > 0 && reportedFeatures(rows[0].Payload)[FeatureAgentHold], nil
}

// heldMember is the member "mesh" of a node whose mesh configuration is held
// (NodeMember): the flag, and the region object as it is for a delivered
// network (the home region's code and basis, the directory, the border
// node's responder). It has no "networks".
func heldMember(db *gorm.DB, nodeRef string) (map[string]any, error) {
	var homes []model.MeshMember
	if err := db.Where("node_ref = ? AND home = ?", nodeRef, true).Order("id ASC").Limit(1).Find(&homes).Error; err != nil {
		return nil, err
	}
	var home *model.MeshRegion
	var homeMember model.MeshMember
	if len(homes) > 0 {
		var regions []model.MeshRegion
		if err := db.Where("id = ? AND enabled = ?", homes[0].RegionID, true).Limit(1).Find(&regions).Error; err != nil {
			return nil, err
		}
		if len(regions) > 0 {
			home, homeMember = &regions[0], homes[0]
		}
	}
	directory, err := defaultDirectory(db)
	if err != nil {
		return nil, err
	}
	var responder map[string]any
	if home != nil && homeMember.Boundary {
		if responder, err = responderSection(db); err != nil {
			return nil, err
		}
	}
	return map[string]any{"hold": true, "region": regionObject(directory, home, basisValue(homeMember.RegionBasis), responder)}, nil
}

// nodeMember is NodeMember without the held form.
func nodeMember(db *gorm.DB, node agentcontrol.AgentNode) (map[string]any, error) {
	if !features.Enabled(Feature) || !db.Migrator().HasTable(&model.MeshMember{}) {
		return nil, nil
	}
	var own []model.MeshMember
	if err := db.Where("node_ref = ?", node.String()).Find(&own).Error; err != nil {
		return nil, err
	}
	if len(own) == 0 {
		// A node added without a region has no network until its
		// latencies place it (autoassign.go); its region object gives it
		// the directory to measure.
		wait, err := waiting(db, node.String())
		if err != nil || !wait {
			return nil, err
		}
		return waitingMember(db)
	}
	boundary := false
	ids := make([]uint, 0, len(own))
	for _, member := range own {
		boundary = boundary || (member.Home && member.Boundary)
		ids = append(ids, member.RegionID)
	}
	var regions []model.MeshRegion
	if err := db.Where("enabled = ?", true).Order("sort ASC, id ASC").Find(&regions).Error; err != nil {
		return nil, err
	}
	mine := map[uint]model.MeshMember{}
	for _, member := range own {
		mine[member.RegionID] = member
	}
	// The boundary nodes of each region: a home row with the flag, or a
	// row that is not a home row.
	var boundaries []model.MeshMember
	if err := db.Where("region_id IN ? AND node_ref <> ? AND (home = ? OR boundary = ?)", ids, node.String(), false, true).
		Order("id ASC").Find(&boundaries).Error; err != nil {
		return nil, err
	}
	// The port of the region network at each node that is a peer, and at
	// this one: the transition port where the node keeps a local legacy
	// network on the region port (localhold.go).
	portRefs := []string{node.String()}
	for _, peer := range boundaries {
		portRefs = append(portRefs, peer.NodeRef)
	}
	ports, err := regionPorts(db, portRefs)
	if err != nil {
		return nil, err
	}
	peers := map[uint][]map[string]any{}
	hosts := map[string]string{}
	for _, peer := range boundaries {
		host, done := hosts[peer.NodeRef]
		if !done {
			info, err := lookupNode(db, peer.NodeRef)
			if err != nil && !errors.Is(err, ErrNotFound) {
				return nil, err
			}
			host, hosts[peer.NodeRef] = info.host, info.host
		}
		if host != "" {
			peers[peer.RegionID] = append(peers[peer.RegionID], map[string]any{"server": host, "port": ports[peer.NodeRef], "transport": "tcp"})
		}
	}
	dns, err := dnsSection(db)
	if err != nil {
		return nil, err
	}
	hostGroups, err := hostGroupSections(db)
	if err != nil {
		return nil, err
	}
	status, err := latestStatus(db, node.String())
	if err != nil {
		return nil, err
	}
	instanceID := statusInstanceID(status.Payload)
	capable, err := meshnative.NodeCapable(db, node.String())
	if err != nil {
		return nil, err
	}
	keys, err := nativeKeys(db, ids)
	if err != nil {
		return nil, err
	}
	resolvers, err := resolverAddresses(db, regions)
	if err != nil {
		return nil, err
	}
	// The regions in which the node is a waypoint of a delivered custom
	// path (paths.go): their networks carry waypoint_relay.
	waypoints, err := waypointRegions(db, AllowNode+":"+node.String())
	if err != nil {
		return nil, err
	}
	networks := []map[string]any{}
	var evidenceNetworks []addressEvidenceNetwork
	var home *model.MeshRegion
	var homeMember model.MeshMember
	for _, region := range regions {
		member, ok := mine[region.ID]
		if !ok {
			continue
		}
		// A region whose network key does not open holds the node's whole
		// mesh configuration (ErrConfigHeld; the list says
		// secret_unavailable and the node mesh_config_held): the item is
		// not dropped, because the Agent retires a dropped item for good.
		// Only the check is made here: the item holds a reference, and the
		// key is put in when the document is sent (kernelnodeops).
		if err := checkRegionSecret(region); err != nil {
			slog.Warn("mesh: the node's mesh configuration is held, a region network key cannot be unsealed", "region", region.Code, "node", node.String(), "error", err)
			return nil, fmt.Errorf("%w: region %q of %s", ErrConfigHeld, region.Code, node.String())
		}
		prefix, err := netip.ParsePrefix(region.CIDR)
		if err != nil {
			return nil, fmt.Errorf("region %q: %w", region.Code, err)
		}
		advertise := boundaryAdvertise(regions, region, boundary)
		budgetedAdvertisements := len(advertise)
		// Deliver the legacy network memberships after the home region.
		// Their migration routes belong to the separate forwarding plan.
		var legacyItemList []map[string]any
		if member.Home {
			deliveries, err := legacyDeliveries(db, node.String())
			if err != nil {
				return nil, err
			}
			if len(deliveries) > 0 {
				// Reserve the cross-network forwarding budget even when the
				// snapshot only carries ordinary advertisements.
				budgetedAdvertisements = len(mergeAdvertise(advertise, legacyHomeAdvertise(deliveries)))
				if legacyItemList, err = legacyItems(db, deliveries); err != nil {
					return nil, err
				}
			}
		}
		regionPeers := peers[region.ID]
		if regionPeers == nil {
			regionPeers = []map[string]any{}
		}
		groups := hostGroups[region.ID]
		if groups == nil {
			groups = []map[string]any{}
		}
		// The kernel refuses a network with more than maxRoutePrefixes
		// prefixes, and so the whole configuration: it is held, never cut.
		// The external bridge routes of the home network count too.
		var bridge map[string]any
		bridged := 0
		if member.Home {
			if bridge, err = bridgeSection(db, node.String(), region.ID); err != nil {
				return nil, err
			}
			if routes, ok := bridge["routes"].([]string); ok {
				bridged = len(routes)
			}
		}
		if err := holdOverRoutePrefixes(node.String(), region, routePrefixes(budgetedAdvertisements, bridged, groupsOfInstance(groups, instanceID))); err != nil {
			return nil, err
		}
		native, err := nativeSection(db, region, node.String(), meshnative.SectionInput{
			Capable: capable, Reports: meshnative.NodeReportsNative(status.Payload, region.Code),
		})
		if err != nil {
			return nil, err
		}
		network := map[string]any{
			"id": region.Code, "name": "mesh-" + region.Code, "kind": KindManaged, "native_keys": regionKeys(keys, region.ID),
			"secret": regionSecretReference(region), "secure_mode": true, "cipher": networkCipher,
			"address": fmt.Sprintf("%s/%d", member.Address, prefix.Bits()), "role": "full",
			"listen":      []map[string]any{{"transport": "tcp", "port": ports[node.String()]}, {"transport": "udp", "port": ports[node.String()]}},
			"peers":       regionPeers,
			"subnets":     map[string]any{"accept": []string{}, "advertise": advertise},
			"routing":     map[string]any{"policy": policy, "paths": []any{}},
			"dns":         regionDNS(dns, resolvers[region.ID]),
			"host_groups": groups,
		}
		if native != nil {
			network[nativeMember] = native
		}
		// The region's display information goes to every Agent node: an
		// Agent passes it to its kernel only when the kernel lists
		// mesh_region_info, and an older Agent leaves it out (it copies the
		// known fields of a network only).
		info, err := regionInfo(db, region, prefix)
		if err != nil {
			return nil, err
		}
		network["region_info"] = info
		// Custom paths belong to the node's home region (paths.go).
		if member.Home {
			paths, err := deliveredPaths(db, AllowNode+":"+node.String(), region.ID)
			if err != nil {
				return nil, err
			}
			network["routing"] = map[string]any{"policy": policy, "paths": pathsValue(paths)}
		}
		// The node layer's waypoint_relay, only true and only on the network
		// of a region where the node is a waypoint; left out otherwise.
		if waypoints[region.ID] {
			network["waypoint_relay"] = true
		}
		// An external network bridge bridges in its home region only
		// (spec section 15.12).
		if member.Home {
			if bridge != nil {
				network["external_bridge"] = bridge
			}
			// The region request of the node, on its home network only
			// (appendix D.7); the Agent leaves it out of a kernel
			// without mesh_region_request_state.
			request, err := regionRequestValue(db, node.String(), 0)
			if err != nil {
				return nil, err
			}
			network["region_request"] = request
			region := region
			home, homeMember = &region, member
		}
		networks = append(networks, network)
		networks = append(networks, legacyItemList...)
		evidenceNetworks = append(evidenceNetworks, addressEvidenceNetwork{region: region, address: member.Address, config: network})
	}
	if len(networks) == 0 {
		return nil, nil
	}
	if reportsAddressAllocations(status.Payload) {
		if err := addAddressAllocations(db, node.String(), 0, evidenceNetworks, db.NowFunc()); err != nil {
			slog.Debug("mesh: address evidence could not be prepared", "node", node.String(), "error", err)
		}
	}
	// The region object (appendix D.9.1), which the Agent leaves out of a
	// kernel without mesh_region_probe: the node's home region while its
	// network is delivered, the directory and, for a border node, the
	// probe responder.
	directory, err := defaultDirectory(db)
	if err != nil {
		return nil, err
	}
	var responder map[string]any
	if home != nil && homeMember.Boundary {
		if responder, err = responderSection(db); err != nil {
			return nil, err
		}
	}
	return map[string]any{"networks": networks, "region": regionObject(directory, home, basisValue(homeMember.RegionBasis), responder)}, nil
}

// memberlessPayload keeps of a report of a node that has no mesh member only
// "platform" and "features" (at most MaxFeatures names), with no networks:
// the report is not a member's status and nothing else of it is stored.
func memberlessPayload(payload []byte) ([]byte, error) {
	var shape struct {
		Platform       string   `json:"platform"`
		Features       []string `json:"features"`
		KernelFeatures []string `json:"kernel_features"`
	}
	if err := json.Unmarshal(payload, &shape); err != nil {
		return nil, invalid("payload: a JSON object with a networks array")
	}
	kept := map[string]any{"networks": []any{}}
	if platform := strings.TrimSpace(shape.Platform); platform != "" && len(platform) <= 32 {
		kept["platform"] = platform
	}
	if len(shape.Features) > 0 {
		names := make([]string, 0, len(shape.Features))
		for i, name := range shape.Features {
			if i == MaxFeatures {
				break
			}
			names = append(names, name)
		}
		kept["features"] = names
	}
	// The kernel's capabilities decide whether the node may join a network
	// that runs the native protocol.
	if len(shape.KernelFeatures) > 0 {
		kept["kernel_features"] = shape.KernelFeatures[:min(len(shape.KernelFeatures), MaxFeatures)]
	}
	return json.Marshal(kept)
}

// RecordStatus keeps payload, a "mesh.status" report of node, as the
// node's latest status. payload must be a JSON object with a "networks"
// array; its "instance_id", when valid, names the node in the host groups.
// A node that is in no region and not waiting for one is taken only with an
// empty array, and only its "platform" and "features" are kept
// (memberlessPayload): no member view, region row or error comes of it.
func RecordStatus(ctx context.Context, db *gorm.DB, node agentcontrol.AgentNode, payload []byte, observedAt, receivedAt time.Time) error {
	var shape struct {
		Networks []json.RawMessage `json:"networks"`
	}
	if err := json.Unmarshal(payload, &shape); err != nil || shape.Networks == nil {
		return invalid("payload: a JSON object with a networks array")
	}
	db = db.WithContext(ctx)
	var members int64
	if err := db.Model(&model.MeshMember{}).Where("node_ref = ?", node.String()).Count(&members).Error; err != nil {
		return err
	}
	// memberless: a report of a node that is in no region and is not waiting
	// for one, with no networks. It carries only platform and features.
	memberless := false
	if members == 0 {
		// A node waiting for its region reports the latencies it measured.
		wait, err := waiting(db, node.String())
		if err != nil {
			return err
		}
		if !wait {
			if len(shape.Networks) > 0 {
				return ErrNotMember
			}
			memberless = true
			if payload, err = memberlessPayload(payload); err != nil {
				return err
			}
		}
	}
	before, err := instanceIDs(db, []string{node.String()})
	if err != nil {
		return err
	}
	// Reading the node's report before this one, writing this one and
	// releasing holds happen under a lock on the node's row (PostgreSQL):
	// a hold is released by two consecutive reports, and a report observed
	// before the stored one and received within reorderWindow of it (late,
	// or out of order between two connections) is dropped. Later than
	// that, an earlier observedAt is the node's clock set back, and the
	// report is taken.
	dropped := false
	previousPayload := ""
	err = db.Transaction(func(tx *gorm.DB) error {
		var previous []model.MeshStatus
		if err := forUpdate(tx).Where("node_ref = ?", node.String()).Limit(1).Find(&previous).Error; err != nil {
			return err
		}
		var last *model.MeshStatus
		if len(previous) > 0 {
			last = &previous[0]
			previousPayload = last.Payload
			if observedAt.Before(last.ObservedAt) && receivedAt.Sub(last.ReceivedAt) < reorderWindow {
				droppedReports.Add(1)
				slog.Warn("mesh: dropped a status report observed before the stored one", "node", node.String(),
					"stored_observed_at", last.ObservedAt, "observed_at", observedAt, "dropped_total", droppedReports.Load())
				dropped = true
				return nil
			}
		}
		row := model.MeshStatus{NodeRef: node.String(), Payload: string(payload), ObservedAt: observedAt, ReceivedAt: receivedAt}
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "node_ref"}},
			DoUpdates: clause.AssignmentColumns([]string{"payload", "observed_at", "received_at"}),
		}).Create(&row).Error; err != nil {
			return err
		}
		if members == 0 {
			return nil
		}
		if err := touchDevices(tx, payload, observedAt); err != nil {
			return err
		}
		// The allow list the node reports applied releases the
		// addresses held for it (spec section 15.12 item 4).
		return releaseHolds(tx, node.String(), last, row.Payload, receivedAt)
	})
	if err != nil || dropped {
		return err
	}
	if err := localReportChanged(ctx, db, node, members > 0, previousPayload, string(payload)); err != nil {
		return err
	}
	// A member that is migrating out leaves the delivery set, or is migrated,
	// by what this report lists (legacymember.go).
	if err := settleLegacyMembers(ctx, db, node.String(), string(payload), receivedAt); err != nil {
		return err
	}
	// The membership record, the nodes a decommissioning waits for and the
	// decommission readiness (legacyprogress.go, legacydecommission.go). They are
	// bookkeeping: a failure is logged and never fails the report.
	if err := recordLegacySeen(ctx, db, node.String(), string(payload), receivedAt); err != nil {
		slog.Warn("mesh: the membership record of a legacy network was not written", "node", node.String(), "error", err)
	}
	settleAfterReport(ctx, db, node.String(), receivedAt)
	evaluateAfterReport(db, node.String(), receivedAt)
	if memberless {
		return nil
	}
	if members == 0 {
		return placeAutoNode(ctx, db, node, payload, receivedAt)
	}
	// A new or changed static key of the node changes its regions'
	// native_keys.
	if err := recordMemberKeys(ctx, db, node.String(), payload); err != nil {
		return err
	}
	// A host group names its gateways by instance id: a new or changed id
	// of a gateway changes the configuration of its region's nodes.
	if statusInstanceID(string(payload)) == before[node.String()] {
		return nil
	}
	gateway, err := isGateway(db, node.String())
	if err != nil || !gateway {
		return err
	}
	return change(ctx, db, func(*gorm.DB) error { return nil })
}

// change runs write in a transaction and then tells the listeners every
// node that was or is a member, whose configurations may have changed.
// Addresses are taken by reading the free ones and inserting, guarded by
// unique indexes: a write that collides with a concurrent one runs again,
// up to three times, and is then a conflict.
func change(ctx context.Context, db *gorm.DB, write func(tx *gorm.DB) error) error {
	return changeLast(ctx, db, "", write)
}

// changeLast is change that tells the listeners about the node last,
// after every other node, when last is not empty: a node's new static key
// reaches the other members before the node itself starts to use it.
func changeLast(ctx context.Context, db *gorm.DB, last string, write func(tx *gorm.DB) error) error {
	db = db.WithContext(ctx)
	before, err := memberNodes(db)
	if err != nil {
		return err
	}
	for attempt := 1; ; attempt++ {
		err = db.Transaction(func(tx *gorm.DB) error {
			if err := withBridgeHolds(tx, write); err != nil {
				return err
			}
			// The native protocol revokes what the change took away in the
			// same transaction.
			return meshnative.Retract(tx, time.Now())
		})
		if err == nil || !isUniqueViolation(err) && !isRetryable(err) {
			break
		}
		changeRetries.Add(1)
		if attempt == 3 {
			return conflict("a concurrent change conflicted with this one; try again")
		}
		// A short, growing and random pause, so that the transactions
		// that collided do not collide again at once.
		var jitter [1]byte
		_, _ = rand.Read(jitter[:])
		time.Sleep(time.Duration(attempt)*10*time.Millisecond + time.Duration(jitter[0]%10)*time.Millisecond)
	}
	// The only address to reclaim is in an external bridge's allow
	// list: it is taken from its device first (releaseFirst).
	var release *releaseFirst
	if errors.As(err, &release) {
		return release.release(ctx, db)
	}
	if err != nil {
		return err
	}
	meshnative.PublishPending(ctx, db, time.Now())
	after, err := memberNodes(db)
	if err != nil {
		return err
	}
	for ref := range before {
		after[ref] = true
	}
	nodes := make([]agentcontrol.AgentNode, 0, len(after))
	for ref := range after {
		if node, err := agentcontrol.ParseAgentNode(ref); err == nil {
			nodes = append(nodes, node)
		}
	}
	sort.Slice(nodes, func(i, j int) bool { return nodes[i].String() < nodes[j].String() })
	if last == "" {
		notify(nodes)
		return nil
	}
	others := make([]agentcontrol.AgentNode, 0, len(nodes))
	var self []agentcontrol.AgentNode
	for _, node := range nodes {
		if node.String() == last {
			self = append(self, node)
		} else {
			others = append(others, node)
		}
	}
	notify(others)
	notify(self)
	return nil
}

func memberNodes(db *gorm.DB) (map[string]bool, error) {
	var refs []string
	if err := db.Model(&model.MeshMember{}).Distinct("node_ref").Pluck("node_ref", &refs).Error; err != nil {
		return nil, err
	}
	set := make(map[string]bool, len(refs))
	for _, ref := range refs {
		set[ref] = true
	}
	return set, nil
}

// Listener is told the nodes whose mesh configuration may have changed.
type Listener func(nodes []agentcontrol.AgentNode)

var (
	listenersMu sync.Mutex
	listeners   = map[int]Listener{}
	nextID      int
)

// OnChange registers listener for every change; cancel removes it.
func OnChange(listener Listener) (cancel func()) {
	listenersMu.Lock()
	defer listenersMu.Unlock()
	nextID++
	id := nextID
	listeners[id] = listener
	return func() {
		listenersMu.Lock()
		delete(listeners, id)
		listenersMu.Unlock()
	}
}

func notify(nodes []agentcontrol.AgentNode) {
	if len(nodes) == 0 {
		return
	}
	listenersMu.Lock()
	called := make([]Listener, 0, len(listeners))
	for _, listener := range listeners {
		called = append(called, listener)
	}
	listenersMu.Unlock()
	for _, listener := range called {
		listener(nodes)
	}
}

// reorderWindow is how long after the stored report, by the panel's
// receive time, a report observed earlier counts as out of order.
const reorderWindow = 2 * time.Minute

// droppedReports counts the out-of-order status reports RecordStatus
// dropped.
var droppedReports atomic.Int64

// changeRetries counts the transactions change ran again, which the
// PostgreSQL tests read: with the regions locked in one order, changes at
// the same time wait for each other instead of colliding.
var changeRetries atomic.Int64

// isRetryable tells whether PostgreSQL ended the transaction for a
// deadlock (40P01) or a serialization failure (40001), after which the
// whole transaction can run again.
func isRetryable(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code == "40P01" || pgErr.Code == "40001"
	}
	text := err.Error()
	return strings.Contains(text, "SQLSTATE 40P01") || strings.Contains(text, "SQLSTATE 40001")
}

// isUniqueViolation tells whether err is a unique index violation.
func isUniqueViolation(err error) bool {
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	text := strings.ToLower(err.Error())
	return strings.Contains(text, "unique constraint") || strings.Contains(text, "duplicate key")
}
