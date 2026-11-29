package meshregion

import (
	"context"
	"encoding/binary"
	"fmt"
	"net/netip"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/AnixOps/anix-control/v5/internal/model"
	"gorm.io/gorm"
)

// HostGroupInput creates or changes a host group (R21). Segment is empty
// to take the next free segment of the supernet; it never changes.
type HostGroupInput struct {
	Name    string `json:"name"`
	Segment string `json:"segment"`
	// Gateway and Standby are nodes (proxy-<id>, forward-<id>) in the
	// mesh; Standby is empty for none and has the gateway's home region.
	Gateway string `json:"gateway"`
	Standby string `json:"standby"`
}

// HostGroupView is a host group with its gateways' region.
type HostGroupView struct {
	model.MeshHostGroup
	RegionID   uint   `json:"region_id"`
	RegionCode string `json:"region_code"`
	// GatewaySharedWith and StandbySharedWith list the other nodes that
	// report the gateway's or the standby's instance id in the gateway's
	// region, boundary nodes of other regions included; never null.
	GatewaySharedWith []string `json:"gateway_shared_with"`
	StandbySharedWith []string `json:"standby_shared_with"`
	// Warnings: WarningSharedAddressSpace when the segment lies in
	// 100.64.0.0/10; WarningGatewayInstanceShared when GatewaySharedWith is
	// not empty; WarningStandbyInstanceShared when StandbySharedWith is not
	// empty, in this order.
	// WarningGatewayWindows follows them when the gateway or the standby
	// runs Windows.
	Warnings []string `json:"warnings"`
}

// ErrGatewayWindows: a Windows node cannot be a host group's gateway or
// standby; it cannot carry the group's range and yields it.
var ErrGatewayWindows = fmt.Errorf("%w: a Windows node cannot be a host group gateway or backup gateway", ErrInvalid)

// WarningGatewayWindows: a stored host group's gateway or standby runs
// Windows, so the range is not advertised. The data is left as it is.
const WarningGatewayWindows = "gateway_windows"

// WarningGatewayInstanceShared: a host group names its gateways by
// instance id, and another node with a membership in the gateway's region
// reports the gateway's id, so the segment's gateway is ambiguous.
const WarningGatewayInstanceShared = "gateway_instance_shared"

// WarningStandbyInstanceShared: the same for the standby's instance id. A
// standby reporting the gateway's id is not delivered as backup gateway.
const WarningStandbyInstanceShared = "standby_instance_shared"

// instanceHolder is an instance id in a region.
type instanceHolder struct {
	region uint
	id     string
}

// sharedWith answers the nodes other than self that report id in region,
// sorted; never nil.
func sharedWith(holders map[instanceHolder]map[string]struct{}, region uint, id, self string) []string {
	answer := []string{}
	if id == "" {
		return answer
	}
	for ref := range holders[instanceHolder{region, id}] {
		if ref != self {
			answer = append(answer, ref)
		}
	}
	sort.Strings(answer)
	return answer
}

// homeOf answers the home membership of nodeRef.
func homeOf(tx *gorm.DB, nodeRef string) (model.MeshMember, error) {
	var rows []model.MeshMember
	if err := tx.Where("node_ref = ? AND home = ?", nodeRef, true).Limit(1).Find(&rows).Error; err != nil {
		return model.MeshMember{}, err
	}
	if len(rows) == 0 {
		return model.MeshMember{}, invalid("%s is not in the mesh", nodeRef)
	}
	return rows[0], nil
}

// checkGateways answers the gateway's home membership and the normalized
// standby; the standby is another node of the same home region.
func checkGateways(tx *gorm.DB, gateway, standby string) (model.MeshMember, *string, error) {
	// Locked, as removing a node locks it before it checks the node is no
	// gateway: a node leaving at the same time is not made a gateway.
	home, err := homeOf(forUpdate(tx), strings.TrimSpace(gateway))
	if err != nil {
		return home, nil, err
	}
	if err := refuseWindows(tx, home.NodeRef); err != nil {
		return home, nil, err
	}
	standby = strings.TrimSpace(standby)
	if standby == "" {
		return home, nil, nil
	}
	if standby == home.NodeRef {
		return home, nil, invalid("standby: another node than the gateway")
	}
	other, err := homeOf(forUpdate(tx), standby)
	if err != nil {
		return home, nil, err
	}
	if other.RegionID != home.RegionID {
		return home, nil, invalid("standby: a node of the gateway's region")
	}
	if err := refuseWindows(tx, other.NodeRef); err != nil {
		return home, nil, err
	}
	return home, &other.NodeRef, nil
}

// refuseWindows answers ErrGatewayWindows when nodeRef runs Windows: by its
// last reported platform, else the system recorded when it joined. A node
// whose platform is unknown stays allowed.
func refuseWindows(tx *gorm.DB, nodeRef string) error {
	platforms, err := nodePlatforms(tx, []string{nodeRef}, nil)
	if err != nil {
		return err
	}
	if platforms[nodeRef] == "windows" {
		return fmt.Errorf("%w: %s", ErrGatewayWindows, nodeRef)
	}
	return nil
}

// pickSegment answers the segment of a new host group: raw, checked, or
// the first free segment of the supernet.
func pickSegment(tx *gorm.DB, settings Settings, raw string) (netip.Prefix, error) {
	supernet, err := netip.ParsePrefix(settings.HostGroupSupernet)
	if err != nil {
		return netip.Prefix{}, err
	}
	var segments []string
	if err := tx.Model(&model.MeshHostGroup{}).Pluck("segment", &segments).Error; err != nil {
		return netip.Prefix{}, err
	}
	// A segment an external bridge has not confirmed it dropped from its
	// allow list stays out of use (heldPrefixes, read after the segments).
	held, err := heldPrefixes(tx, 0)
	if err != nil {
		return netip.Prefix{}, err
	}
	// A custom path's subnet target may not end up inside a segment with a
	// shorter prefix: the kernel would refuse the source's configuration.
	targets, err := subnetTargets(tx)
	if err != nil {
		return netip.Prefix{}, err
	}
	holdsTarget := func(candidate netip.Prefix) (netip.Prefix, bool) {
		for _, target := range targets {
			if target.Overlaps(candidate) && target.Bits() > candidate.Bits() {
				return target, true
			}
		}
		return netip.Prefix{}, false
	}
	free := func(candidate netip.Prefix) bool {
		for _, raw := range segments {
			if other, err := netip.ParsePrefix(raw); err == nil && other.Overlaps(candidate) {
				return false
			}
		}
		for _, other := range held {
			if other.Overlaps(candidate) {
				return false
			}
		}
		_, taken := holdsTarget(candidate)
		return !taken
	}
	if strings.TrimSpace(raw) != "" {
		segment, err := parseRange("segment", raw)
		if err != nil {
			return segment, err
		}
		if segment.Bits() != settings.HostGroupPrefix || !supernet.Contains(segment.Addr()) {
			return segment, invalid("segment: a /%d inside the host group supernet %s", settings.HostGroupPrefix, supernet)
		}
		if target, taken := holdsTarget(segment); taken {
			return segment, conflict("segment: %s holds %s, the subnet target of a custom path; change or delete the path first", segment, target)
		}
		if !free(segment) {
			return segment, conflict("segment: %s overlaps another host group", segment)
		}
		return segment, nil
	}
	step := uint32(1) << (32 - settings.HostGroupPrefix)
	base := supernet.Masked().Addr().As4()
	start := binary.BigEndian.Uint32(base[:])
	count := uint32(1) << (settings.HostGroupPrefix - supernet.Bits())
	for i := uint32(0); i < count; i++ {
		segment := netip.PrefixFrom(addrOf(start+i*step), settings.HostGroupPrefix)
		if free(segment) {
			return segment, nil
		}
	}
	return netip.Prefix{}, conflict("the host group supernet %s has no free segment", supernet)
}

func checkGroupName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if n := utf8.RuneCountInString(name); n == 0 || n > 63 {
		return "", invalid("name: 1 to 63 characters")
	}
	return name, nil
}

// CreateHostGroup adds a host group behind a gateway node.
func CreateHostGroup(ctx context.Context, db *gorm.DB, input HostGroupInput, now time.Time) (model.MeshHostGroup, error) {
	name, err := checkGroupName(input.Name)
	if err != nil {
		return model.MeshHostGroup{}, err
	}
	var row model.MeshHostGroup
	err = change(ctx, db, func(tx *gorm.DB) error {
		// Paths are saved under the same lock: a path's subnet target and a
		// group's segment are checked against each other.
		if err := lockAddressPlan(tx); err != nil {
			return err
		}
		home, standby, err := checkGateways(tx, input.Gateway, input.Standby)
		if err != nil {
			return err
		}
		settings, err := loadSettings(tx)
		if err != nil {
			return err
		}
		segment, err := pickSegment(tx, settings, input.Segment)
		if err != nil {
			return err
		}
		row = model.MeshHostGroup{Name: name, Segment: segment.String(), GatewayRef: home.NodeRef, StandbyRef: standby, CreatedAt: now, UpdatedAt: now}
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
		return checkRoutePrefixes(tx, groupNodes(row)...)
	})
	return row, err
}

// groupNodes are the gateway and the standby of a host group.
func groupNodes(row model.MeshHostGroup) []string {
	if row.StandbyRef == nil {
		return []string{row.GatewayRef}
	}
	return []string{row.GatewayRef, *row.StandbyRef}
}

// UpdateHostGroup changes a host group's name and gateways; its segment
// stays. The names published for its hosts follow the new gateway.
func UpdateHostGroup(ctx context.Context, db *gorm.DB, id uint, input HostGroupInput, now time.Time) (model.MeshHostGroup, error) {
	name, err := checkGroupName(input.Name)
	if err != nil {
		return model.MeshHostGroup{}, err
	}
	var row model.MeshHostGroup
	err = change(ctx, db, func(tx *gorm.DB) error {
		if err := findHostGroup(tx, id, &row); err != nil {
			return err
		}
		if strings.TrimSpace(input.Segment) != "" && strings.TrimSpace(input.Segment) != row.Segment {
			return invalid("segment: a host group's segment does not change")
		}
		home, standby, err := checkGateways(tx, input.Gateway, input.Standby)
		if err != nil {
			return err
		}
		if home.NodeRef != row.GatewayRef {
			if err := tx.Model(&model.MeshDeviceName{}).Where("host_group_id = ?", id).
				Updates(map[string]any{"gateway_ref": home.NodeRef, "updated_at": now}).Error; err != nil {
				return err
			}
		}
		row.Name, row.GatewayRef, row.StandbyRef, row.UpdatedAt = name, home.NodeRef, standby, now
		if err := saveExisting(tx, &row, "host group"); err != nil {
			return err
		}
		return checkRoutePrefixes(tx, groupNodes(row)...)
	})
	return row, err
}

// DeleteHostGroup removes a host group and the names of its hosts.
func DeleteHostGroup(ctx context.Context, db *gorm.DB, id uint) error {
	return change(ctx, db, func(tx *gorm.DB) error {
		var row model.MeshHostGroup
		if err := findHostGroup(tx, id, &row); err != nil {
			return err
		}
		if err := tx.Where("host_group_id = ?", id).Delete(&model.MeshDeviceName{}).Error; err != nil {
			return err
		}
		return tx.Delete(&row).Error
	})
}

// HostGroups answers every host group by segment.
func HostGroups(ctx context.Context, db *gorm.DB) ([]HostGroupView, error) {
	db = db.WithContext(ctx)
	var rows []model.MeshHostGroup
	if err := db.Order("segment ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	homes, err := homeRegions(db)
	if err != nil {
		return nil, err
	}
	codes, err := regionCodes(db)
	if err != nil {
		return nil, err
	}
	// Every member and status, not a list of nodes: a mesh may hold more
	// nodes than a query takes parameters.
	var members []model.MeshMember
	if err := db.Select("region_id", "node_ref").Find(&members).Error; err != nil {
		return nil, err
	}
	regionsOf := map[string][]uint{}
	for _, member := range members {
		regionsOf[member.NodeRef] = append(regionsOf[member.NodeRef], member.RegionID)
	}
	var statuses []model.MeshStatus
	if err := db.Select("node_ref", "payload").Find(&statuses).Error; err != nil {
		return nil, err
	}
	payloads := map[string]string{}
	ids := map[string]string{}
	holders := map[instanceHolder]map[string]struct{}{}
	for _, status := range statuses {
		payloads[status.NodeRef] = status.Payload
		id := statusInstanceID(status.Payload)
		if id == "" {
			continue
		}
		ids[status.NodeRef] = id
		for _, region := range regionsOf[status.NodeRef] {
			key := instanceHolder{region, id}
			if holders[key] == nil {
				holders[key] = map[string]struct{}{}
			}
			holders[key][status.NodeRef] = struct{}{}
		}
	}
	var gatewayRefs []string
	for _, row := range rows {
		gatewayRefs = append(gatewayRefs, groupNodes(row)...)
	}
	platforms, err := nodePlatforms(db, gatewayRefs, payloads)
	if err != nil {
		return nil, err
	}
	views := make([]HostGroupView, 0, len(rows))
	for _, row := range rows {
		region := homes[row.GatewayRef]
		view := HostGroupView{MeshHostGroup: row, RegionID: region, RegionCode: codes[region], Warnings: []string{}}
		view.GatewaySharedWith = sharedWith(holders, region, ids[row.GatewayRef], row.GatewayRef)
		view.StandbySharedWith = []string{}
		if row.StandbyRef != nil {
			view.StandbySharedWith = sharedWith(holders, region, ids[*row.StandbyRef], *row.StandbyRef)
		}
		if inSharedSpace(row.Segment) {
			view.Warnings = append(view.Warnings, WarningSharedAddressSpace)
		}
		if len(view.GatewaySharedWith) > 0 {
			view.Warnings = append(view.Warnings, WarningGatewayInstanceShared)
		}
		if len(view.StandbySharedWith) > 0 {
			view.Warnings = append(view.Warnings, WarningStandbyInstanceShared)
		}
		for _, ref := range groupNodes(row) {
			if platforms[ref] == "windows" {
				view.Warnings = append(view.Warnings, WarningGatewayWindows)
				break
			}
		}
		views = append(views, view)
	}
	return views, nil
}

// homeRegions maps every node in the mesh to its home region.
func homeRegions(tx *gorm.DB) (map[string]uint, error) {
	var homes []model.MeshMember
	if err := tx.Where("home = ?", true).Find(&homes).Error; err != nil {
		return nil, err
	}
	answer := make(map[string]uint, len(homes))
	for _, home := range homes {
		answer[home.NodeRef] = home.RegionID
	}
	return answer, nil
}

func findHostGroup(tx *gorm.DB, id uint, row *model.MeshHostGroup) error {
	var rows []model.MeshHostGroup
	if err := tx.Where("id = ?", id).Limit(1).Find(&rows).Error; err != nil {
		return err
	}
	if len(rows) == 0 {
		return fmt.Errorf("%w: host group %d", ErrNotFound, id)
	}
	*row = rows[0]
	return nil
}

// checkGatewayStays refuses to move or remove a node that is a host
// group's gateway or standby, publishes names, is an external network
// bridge or bridges a legacy network: change those first.
func checkGatewayStays(tx *gorm.DB, nodeRef string) error {
	var groups int64
	if err := tx.Model(&model.MeshHostGroup{}).Where("gateway_ref = ? OR standby_ref = ?", nodeRef, nodeRef).Count(&groups).Error; err != nil {
		return err
	}
	if groups > 0 {
		return conflict("the node is the gateway or standby of %d host groups; change them first", groups)
	}
	var names int64
	if err := tx.Model(&model.MeshDeviceName{}).Where("gateway_ref = ?", nodeRef).Count(&names).Error; err != nil {
		return err
	}
	if names > 0 {
		return conflict("the node publishes %d device names; remove them first", names)
	}
	bridge, err := isBridge(tx, nodeRef)
	if err != nil {
		return err
	}
	if bridge {
		return conflict("the node is an external network bridge; remove the bridge first")
	}
	legacy, err := isLegacyBridge(tx, nodeRef)
	if err != nil {
		return err
	}
	if legacy {
		return conflict("the node bridges a legacy network; remove the bridge first")
	}
	// A node that gets a legacy network item as a member of its delivery set
	// leaves it only by migrating out: moving it out of its region would drop
	// the item.
	members, err := deliveredMemberRows(tx, nodeRef, 0)
	if err != nil {
		return err
	}
	if len(members) > 0 {
		return conflict("the node is a member of a legacy network's delivery set; migrate it out first")
	}
	return nil
}
