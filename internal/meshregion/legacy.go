package meshregion

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/AnixOps/anix-control/sdk/agentcontrol"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"gorm.io/gorm"
)

// Legacy networks (migration 0059, spec section 15.11.3): the networks of
// the previous implementation an administrator registers for a migration,
// and the mesh nodes that bridge them. The panel keeps the network key
// sealed (secrets.go) and gives it only to the bridge nodes, as an
// extra network item of kind "legacy" next to the node's home region
// network. The home region network advertises the legacy range and the
// registered business subnets, the legacy item advertises the regions and
// the host group supernet.

// KindLegacy is the kind of a legacy network item.
const KindLegacy = "legacy"

// statusFresh is how long after its last report a node counts as online. It
// is the value of STATUS_STALE_MS in web/src/components/forward/meshModel.js.
const statusFresh = 3 * time.Minute

// Legacy limits.
const (
	maxLegacySubnets = 64
	maxLegacyPeers   = 16
	maxLegacySecret  = 256
	// The port of a legacy network item at the bridge nodes: 1024 to 65535,
	// a value of its own (not the region network port), and the first one
	// the panel suggests.
	minLegacyListenPort     = 1024
	maxLegacyListenPort     = 65535
	DefaultLegacyListenPort = 11011
	// DefaultTransitionPort is the default of the transition port setting:
	// the port of the region network while a node still keeps a local
	// network of the previous implementation on the region port (R3).
	DefaultTransitionPort = 11012
	// minBridgesPerRegion is the number of online bridge nodes a legacy
	// network needs in each region.
	minBridgesPerRegion = 2
)

// Legacy bridge alert codes (LegacyBridgeAlert.Code). The configuration is
// delivered all the same.
const (
	// AlertLegacyBridgeMissing: no bridge node of the network is online in a
	// region that has bridges (severe), or no bridge is designated at all.
	AlertLegacyBridgeMissing = "legacy_bridge_missing"
	// AlertLegacyBridgeInsufficient: only one bridge node is online in a
	// region that has bridges.
	AlertLegacyBridgeInsufficient = "legacy_bridge_insufficient"
)

// Legacy warnings (network level only; the bridge counts are alerts).
const (
	// WarningLegacyBridgeAddressConflict: a node's report shows another peer
	// using the address of one of the network's bridges. Saving is not
	// refused.
	WarningLegacyBridgeAddressConflict = "bridge_address_conflict"
	// WarningLegacySecretUnavailable: the network key cannot be unsealed (no
	// usable key-encryption key, or it changed), so the network is not
	// delivered.
	WarningLegacySecretUnavailable = WarningSecretUnavailable
	// WarningLegacyBridgePlatformUnsupported: a bridge node does not run
	// Linux (its report, else the system recorded when it joined). A node
	// that was not given the legacy network item is not given it; one that
	// had it keeps it until the network is migrated out.
	WarningLegacyBridgePlatformUnsupported = "legacy_bridge_platform_unsupported"
	// WarningLegacyBridgePlatformUnknown: neither the report of a bridge
	// node nor the system recorded when it joined says what it runs. The
	// network item is delivered all the same.
	WarningLegacyBridgePlatformUnknown = "legacy_bridge_platform_unknown"
	// WarningLegacyPortConflict: the network's listen port is also used on
	// a bridge node by something else the panel knows (port_conflicts says
	// what and where). It covers a port the migration of the first release
	// assigned, and a port another feature took after the bridge was
	// designated. The item is delivered all the same.
	WarningLegacyPortConflict = "legacy_port_conflict"
)

// legacyCiphers are the encryption modes a legacy network may use.
var legacyCiphers = map[string]bool{"aes-gcm": true, "aes-256-gcm": true, "chacha20": true, "none": true}

var hostLabelPattern = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)

// LegacyInput creates or changes a legacy network. Secret is the network
// key; empty on an update leaves it as it is. Code never changes.
type LegacyInput struct {
	Code       string   `json:"code"`
	Name       string   `json:"name"`
	Secret     string   `json:"secret"`
	SecureMode bool     `json:"secure_mode"`
	Cipher     string   `json:"cipher"`
	CIDR       string   `json:"cidr"`
	Subnets    []string `json:"subnets"`
	Peers      []string `json:"peers"`
	// ListenPort is the port of the legacy item at the bridge nodes and of
	// the peers that point to the network's other bridge nodes: 1024 to
	// 65535, not the region network port, the transition port or the
	// responder port, unique among the legacy networks. Required.
	ListenPort int `json:"listen_port"`
}

// LegacyBridgeInput makes a node a bridge of a legacy network with its
// virtual address there.
type LegacyBridgeInput struct {
	Node    string `json:"node"`
	Address string `json:"address"`
}

// LegacyBridgeView is a bridge with its node, region and state.
type LegacyBridgeView struct {
	model.MeshLegacyBridge
	NodeName   string `json:"node_name"`
	RegionID   uint   `json:"region_id"`
	RegionCode string `json:"region_code"`
	// Online: the node runs Linux, its last status was received within the
	// freshness window and reports both the legacy network and the network
	// of the node's home region (id = the region code) running.
	Online bool `json:"online"`
	// Platform is the operating system of the node as GOOS names it: the
	// reported "platform", else the system recorded when the node joined,
	// empty when neither says.
	Platform string `json:"platform"`
	// Forwards: the node can bridge, that is, its platform is Linux. A
	// node of another or an unknown platform is never online, and its home
	// region network does not advertise the legacy ranges; its legacy item
	// is still delivered (an item that is dropped is retired for good).
	Forwards bool `json:"forwards"`
}

// LegacyRegionBridges counts the bridges of a network in a region.
type LegacyRegionBridges struct {
	RegionID   uint   `json:"region_id"`
	RegionCode string `json:"region_code"`
	Total      int    `json:"total"`
	Online     int    `json:"online"`
}

// LegacyBridgeAlert is the state of one (legacy network, region) pair that
// has designated bridges: Online of Total designated nodes. A network with
// no bridge at all has one alert without a region (RegionID nil, RegionCode
// empty, Online and Total 0).
type LegacyBridgeAlert struct {
	// Code is AlertLegacyBridgeMissing (no node online) or
	// AlertLegacyBridgeInsufficient (one node online).
	Code       string `json:"code"`
	RegionID   *uint  `json:"region_id"`
	RegionCode string `json:"region_code"`
	Online     int    `json:"online"`
	Total      int    `json:"total"`
}

// LegacyPortConflict is a use of the legacy network's listen port by
// something else on one of its bridge nodes.
type LegacyPortConflict struct {
	NodeRef string `json:"node_ref"`
	Port    int    `json:"port"`
	// Use names what else listens on the port.
	Use string `json:"use"`
}

// LegacyNetworkView is a legacy network with its bridges. The network key
// is never part of it.
type LegacyNetworkView struct {
	model.MeshLegacyNetwork
	Subnets         []string              `json:"subnets"`
	Peers           []string              `json:"peers"`
	Bridges         []LegacyBridgeView    `json:"bridges"`
	BridgesByRegion []LegacyRegionBridges `json:"bridges_by_region"`
	// BridgeAlerts: one per region with designated bridges that has fewer
	// than two online, or the one without a region when there is no bridge.
	BridgeAlerts []LegacyBridgeAlert `json:"bridge_alerts"`
	// Warnings (network level): WarningLegacySecretUnavailable,
	// WarningLegacyBridgeAddressConflict, WarningLegacyPortConflict, the
	// platform warnings.
	Warnings []string `json:"warnings"`
	// PortConflicts: the stored listen_port against the other known
	// listening ports of each bridge node (see nodeListenPorts).
	PortConflicts []LegacyPortConflict `json:"port_conflicts"`
	// MemberCount: the member rows of the network, whatever their state.
	MemberCount int `json:"member_count"`
	// CanDelete: the network can be deleted: it is decommissioned, or it was
	// never delivered (no bridge row and no member row).
	CanDelete bool `json:"can_delete"`
}

// parsePeer reads a legacy peer, host:port with a domain name or an IP
// address as the host, and answers its canonical text.
func parsePeer(raw string) (host string, port int, text string, err error) {
	bad := invalid("peers: %q is not host:port (a domain name or an address, port 1 to 65535)", raw)
	h, p, splitErr := net.SplitHostPort(strings.TrimSpace(raw))
	if splitErr != nil || h == "" {
		return "", 0, "", bad
	}
	port, convErr := strconv.Atoi(p)
	if convErr != nil || port < 1 || port > 65535 || strconv.Itoa(port) != p {
		return "", 0, "", bad
	}
	if address, parseErr := netip.ParseAddr(h); parseErr == nil {
		if address.Zone() != "" {
			return "", 0, "", bad
		}
		h = address.String()
	} else {
		if len(h) > 253 {
			return "", 0, "", bad
		}
		for _, label := range strings.Split(h, ".") {
			if !hostLabelPattern.MatchString(label) {
				return "", 0, "", bad
			}
		}
	}
	return h, port, net.JoinHostPort(h, strconv.Itoa(port)), nil
}

// normalizeLegacy checks the fields that need no database and answers the
// range, the business subnets and the peers in canonical form. create
// requires the network key.
func normalizeLegacy(input *LegacyInput, create bool) (netip.Prefix, []string, []string, error) {
	var none netip.Prefix
	if !codePattern.MatchString(input.Code) {
		return none, nil, nil, invalid("code: 2 to 16 lowercase letters, digits or dashes, starting with a letter and ending with a letter or digit")
	}
	if isReservedLocalCode(input.Code) {
		return none, nil, nil, invalid("code: codes starting with %q are reserved", reservedLocalPrefix)
	}
	if input.ListenPort < minLegacyListenPort || input.ListenPort > maxLegacyListenPort {
		return none, nil, nil, invalid("listen_port: %d to %d", minLegacyListenPort, maxLegacyListenPort)
	}
	if input.ListenPort == Port {
		return none, nil, nil, invalid("listen_port: not %d (the region network port)", Port)
	}
	if err := checkLegacyName(input.Name); err != nil {
		return none, nil, nil, err
	}
	if create && input.Secret == "" {
		return none, nil, nil, invalid("secret: the network key is required")
	}
	if len(input.Secret) > maxLegacySecret {
		return none, nil, nil, invalid("secret: at most %d bytes", maxLegacySecret)
	}
	if !legacyCiphers[input.Cipher] {
		return none, nil, nil, invalid("cipher: aes-gcm, aes-256-gcm, chacha20 or none")
	}
	if input.Cipher == "none" && input.SecureMode {
		return none, nil, nil, invalid("cipher: none is allowed only without secure mode")
	}
	prefix, err := netip.ParsePrefix(strings.TrimSpace(input.CIDR))
	if err != nil || !prefix.Addr().Is4() || prefix.Masked() != prefix {
		return none, nil, nil, invalid("cidr: an IPv4 network such as 10.126.0.0/16")
	}
	if prefix.Bits() < 8 || prefix.Bits() > 30 || !isPrivate(prefix) {
		return none, nil, nil, invalid("cidr: a prefix length of 8 to 30 inside 10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16 or 100.64.0.0/10")
	}
	input.CIDR = prefix.String()
	subnets, err := parseSubnets("subnets", input.Subnets, maxLegacySubnets)
	if err != nil {
		return none, nil, nil, err
	}
	peers := []string{}
	seen := map[string]bool{}
	for _, entry := range input.Peers {
		if strings.TrimSpace(entry) == "" {
			continue
		}
		_, _, text, err := parsePeer(entry)
		if err != nil {
			return none, nil, nil, err
		}
		if !seen[text] {
			seen[text] = true
			peers = append(peers, text)
		}
	}
	if len(peers) > maxLegacyPeers {
		return none, nil, nil, invalid("peers: at most %d", maxLegacyPeers)
	}
	return prefix, subnets, peers, nil
}

// checkLegacyNames refuses a code or name another legacy network (not id)
// has, a code a region has, and a name that is a region network's.
func checkLegacyNames(tx *gorm.DB, id uint, code, name string) error {
	var regions []model.MeshRegion
	if err := tx.Select("code").Find(&regions).Error; err != nil {
		return err
	}
	for _, region := range regions {
		if region.Code == code {
			return conflict("a region has the code %q", code)
		}
		if "mesh-"+region.Code == name {
			return conflict("the name %q is the network name of region %q", name, region.Code)
		}
	}
	var others []model.MeshLegacyNetwork
	if err := tx.Where("id <> ?", id).Find(&others).Error; err != nil {
		return err
	}
	for _, other := range others {
		if other.Code == code {
			return conflict("another legacy network has the code %q", code)
		}
		if other.Name == name {
			return conflict("another legacy network has the name %q", name)
		}
	}
	return nil
}

// checkRegionAgainstLegacy refuses a region code that is a legacy network's
// code, and a region whose network name "mesh-<code>" is a legacy
// network's name.
func checkRegionAgainstLegacy(tx *gorm.DB, code string) error {
	var count int64
	if err := tx.Model(&model.MeshLegacyNetwork{}).Where("code = ? OR name = ?", code, "mesh-"+code).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return conflict("a legacy network has the code or the name of region %q", code)
	}
	return nil
}

// checkLegacyOverlap refuses ranges that overlap a legacy network's range
// or one of its registered business subnets (the other direction of
// checkLegacyRanges): a region, the host group supernet, a full node's
// subnets and an external bridge's routes keep out of them.
func checkLegacyOverlap(tx *gorm.DB, field string, ranges ...netip.Prefix) error {
	var rows []model.MeshLegacyNetwork
	if err := tx.Find(&rows).Error; err != nil {
		return err
	}
	for _, row := range rows {
		for _, raw := range append([]string{row.CIDR}, splitSubnets(row.Subnets)...) {
			other, err := netip.ParsePrefix(raw)
			if err != nil {
				continue
			}
			for _, prefix := range ranges {
				if prefix.Overlaps(other) {
					return conflict("%s: %s overlaps %s of the legacy network %q", field, prefix, raw, row.Code)
				}
			}
		}
	}
	return nil
}

// checkLegacyPort refuses a listen port that is the responder port or the
// transition port, or that
// another legacy network (not id) has: one node may bridge several legacy
// networks, so the ports differ across all of them.
func checkLegacyPort(tx *gorm.DB, id uint, port int) error {
	settings, err := loadSettings(tx)
	if err != nil {
		return err
	}
	if port == settings.ResponderPort {
		return invalid("listen_port: not %d (the responder port)", port)
	}
	if port == settings.TransitionPort {
		return invalid("listen_port: not %d (the transition port)", port)
	}
	var count int64
	if err := tx.Model(&model.MeshLegacyNetwork{}).Where("id <> ? AND listen_port = ?", id, port).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return conflict("listen_port: another legacy network listens on %d", port)
	}
	return nil
}

// checkLegacyRanges refuses a legacy range or business subnets that overlap
// a region, the host group supernet, a full node's subnets, an external
// bridge's routes, or the range or business subnets of another legacy
// network. Registered reserved ranges are not compared: they keep regions
// out of a range, and a legacy network is an existing one.
func checkLegacyRanges(tx *gorm.DB, id uint, prefix netip.Prefix, subnets []string) error {
	var regions []model.MeshRegion
	if err := tx.Find(&regions).Error; err != nil {
		return err
	}
	settings, err := loadSettings(tx)
	if err != nil {
		return err
	}
	ours := map[string]string{settings.HostGroupSupernet: "the host group supernet"}
	for _, region := range regions {
		ours[region.CIDR] = fmt.Sprintf("region %q", region.Code)
	}
	against := func(name string, candidate netip.Prefix) error {
		for raw, what := range ours {
			if other, err := netip.ParsePrefix(raw); err == nil && other.Overlaps(candidate) {
				return conflict("%s: %s overlaps %s (%s)", name, candidate, what, raw)
			}
		}
		return nil
	}
	var others []model.MeshLegacyNetwork
	if err := tx.Where("id <> ?", id).Find(&others).Error; err != nil {
		return err
	}
	// Every range of this network against every range of the others, the
	// same both ways round.
	candidates := []struct {
		name   string
		prefix netip.Prefix
	}{{"cidr", prefix}}
	for _, raw := range subnets {
		candidates = append(candidates, struct {
			name   string
			prefix netip.Prefix
		}{"subnets", netip.MustParsePrefix(raw)})
	}
	for _, candidate := range candidates {
		if err := against(candidate.name, candidate.prefix); err != nil {
			return err
		}
		if err := checkFullNodeSubnets(tx, candidate.name, candidate.prefix); err != nil {
			return err
		}
		if err := checkBridgeRoutes(tx, candidate.name, candidate.prefix); err != nil {
			return err
		}
		for _, other := range others {
			for _, raw := range append([]string{other.CIDR}, splitSubnets(other.Subnets)...) {
				if o, err := netip.ParsePrefix(raw); err == nil && o.Overlaps(candidate.prefix) {
					return conflict("%s: %s overlaps %s of the legacy network %q", candidate.name, candidate.prefix, raw, other.Code)
				}
			}
		}
	}
	return nil
}

// CreateLegacyNetwork registers a legacy network. It refuses while no key-
// encryption key is configured.
func CreateLegacyNetwork(ctx context.Context, db *gorm.DB, input LegacyInput, now time.Time) (model.MeshLegacyNetwork, error) {
	prefix, subnets, peers, err := normalizeLegacy(&input, true)
	if err != nil {
		return model.MeshLegacyNetwork{}, err
	}
	sealed, err := sealLegacySecret(input.Code, input.Secret)
	if err != nil {
		return model.MeshLegacyNetwork{}, err
	}
	row := model.MeshLegacyNetwork{Code: input.Code, Name: input.Name, SecretSealed: sealed, SecureMode: input.SecureMode, Cipher: input.Cipher,
		CIDR: input.CIDR, Subnets: strings.Join(subnets, ","), Peers: strings.Join(peers, ","), ListenPort: input.ListenPort, CreatedAt: now, UpdatedAt: now}
	err = change(ctx, db, func(tx *gorm.DB) error {
		if err := lockAddressPlan(tx); err != nil {
			return err
		}
		if err := checkLegacyNames(tx, 0, input.Code, input.Name); err != nil {
			return err
		}
		if err := checkLegacyPort(tx, 0, input.ListenPort); err != nil {
			return err
		}
		if err := checkLegacyRanges(tx, 0, prefix, subnets); err != nil {
			return err
		}
		return tx.Create(&row).Error
	})
	return row, err
}

// UpdateLegacyNetwork changes a legacy network; its code never changes. An
// empty Secret keeps the network key.
func UpdateLegacyNetwork(ctx context.Context, db *gorm.DB, id uint, input LegacyInput, now time.Time) (model.MeshLegacyNetwork, error) {
	prefix, subnets, peers, err := normalizeLegacy(&input, false)
	if err != nil {
		return model.MeshLegacyNetwork{}, err
	}
	var row model.MeshLegacyNetwork
	err = change(ctx, db, func(tx *gorm.DB) error {
		if err := lockAddressPlan(tx); err != nil {
			return err
		}
		if err := findLegacy(tx, id, &row, true); err != nil {
			return err
		}
		if input.Code != row.Code {
			return invalid("code: the code of a legacy network never changes")
		}
		// The name is the existing network's: the bridge nodes' agents tell
		// the item by it, so a changed name would be another network.
		if input.Name != row.Name {
			return invalid("name: the name of a legacy network never changes")
		}
		// A network that is being decommissioned or is takes no new key or port.
		if input.Secret != "" || input.ListenPort != row.ListenPort {
			if err := decommissioning(row); err != nil {
				return err
			}
		}
		if err := checkLegacyNames(tx, id, row.Code, input.Name); err != nil {
			return err
		}
		if err := checkLegacyPort(tx, id, input.ListenPort); err != nil {
			return err
		}
		if err := checkLegacyRanges(tx, id, prefix, subnets); err != nil {
			return err
		}
		var bridges []model.MeshLegacyBridge
		if err := tx.Where("legacy_network_id = ?", id).Find(&bridges).Error; err != nil {
			return err
		}
		// A changed port is compared with what the bridge nodes already
		// listen on.
		var members []model.MeshLegacyMember
		if err := tx.Where("legacy_id = ? AND state <> ?", id, MemberMigrated).Find(&members).Error; err != nil {
			return err
		}
		if input.ListenPort != row.ListenPort {
			for _, bridge := range bridges {
				if err := checkNodePort(tx, bridge.NodeRef, input.ListenPort); err != nil {
					return err
				}
			}
			for _, member := range members {
				if err := checkNodePort(tx, member.NodeRef, input.ListenPort); err != nil {
					return err
				}
			}
		}
		for _, bridge := range bridges {
			if address, err := netip.ParseAddr(bridge.Address); err != nil || !prefix.Contains(address) {
				return conflict("cidr: the bridge address %s is outside the new range; remove the bridge first", bridge.Address)
			}
		}
		for _, member := range members {
			if address, err := netip.ParseAddr(member.Address); err != nil || !prefix.Contains(address) {
				return conflict("cidr: the address %s of a member is outside the new range", member.Address)
			}
		}
		if input.Secret != "" {
			sealed, err := sealLegacySecret(row.Code, input.Secret)
			if err != nil {
				return err
			}
			row.SecretSealed = sealed
		}
		row.Name, row.SecureMode, row.Cipher, row.CIDR = input.Name, input.SecureMode, input.Cipher, input.CIDR
		row.Subnets, row.Peers, row.UpdatedAt = strings.Join(subnets, ","), strings.Join(peers, ","), now
		row.ListenPort = input.ListenPort
		if err := saveExisting(tx, &row, "legacy network"); err != nil {
			return err
		}
		// More business subnets are advertised by the bridges' home region
		// networks.
		refs := make([]string, 0, len(bridges))
		for _, bridge := range bridges {
			refs = append(refs, bridge.NodeRef)
		}
		return checkRoutePrefixes(tx, refs...)
	})
	return row, err
}

// DeleteLegacyNetwork deletes a legacy network with its bridges, its members,
// its membership record and its sealed network key. It is allowed only for a
// network that is decommissioned (done) or was never delivered (it has no
// bridge row and no member row); otherwise the item would be taken from the
// nodes without the confirmation the decommissioning waits for
// (ErrDeleteNotDecommissioned).
func DeleteLegacyNetwork(ctx context.Context, db *gorm.DB, id uint) error {
	return change(ctx, db, func(tx *gorm.DB) error {
		var row model.MeshLegacyNetwork
		if err := findLegacy(tx, id, &row, true); err != nil {
			return err
		}
		if row.DecommissionState != DecommissionDone {
			var bridges, members int64
			if err := tx.Model(&model.MeshLegacyBridge{}).Where("legacy_network_id = ?", id).Count(&bridges).Error; err != nil {
				return err
			}
			if tx.Migrator().HasTable(&model.MeshLegacyMember{}) {
				if err := tx.Model(&model.MeshLegacyMember{}).Where("legacy_id = ?", id).Count(&members).Error; err != nil {
					return err
				}
			}
			if bridges > 0 || members > 0 {
				return fmt.Errorf("%w: the legacy network %q has bridges or members; decommission it first", ErrDeleteNotDecommissioned, row.Code)
			}
		}
		if err := tx.Where("legacy_network_id = ?", id).Delete(&model.MeshLegacyBridge{}).Error; err != nil {
			return err
		}
		if tx.Migrator().HasTable(&model.MeshLegacyMember{}) {
			if err := tx.Where("legacy_id = ?", id).Delete(&model.MeshLegacyMember{}).Error; err != nil {
				return err
			}
		}
		if tx.Migrator().HasTable(&model.MeshLegacySeen{}) {
			if err := tx.Where("legacy_id = ?", id).Delete(&model.MeshLegacySeen{}).Error; err != nil {
				return err
			}
		}
		return tx.Delete(&model.MeshLegacyNetwork{}, id).Error
	})
}

func findLegacy(tx *gorm.DB, id uint, row *model.MeshLegacyNetwork, lock bool) error {
	var rows []model.MeshLegacyNetwork
	query := tx
	if lock {
		query = forUpdate(tx)
	}
	if err := query.Where("id = ?", id).Limit(1).Find(&rows).Error; err != nil {
		return err
	}
	if len(rows) == 0 {
		return fmt.Errorf("%w: legacy network %d", ErrNotFound, id)
	}
	*row = rows[0]
	return nil
}

// broadcastOf answers the last address of prefix.
func broadcastOf(prefix netip.Prefix) netip.Addr {
	raw := prefix.Addr().As4()
	host := uint32(1)<<(32-prefix.Bits()) - 1
	for i := 3; i >= 0 && host > 0; i-- {
		raw[i] |= byte(host)
		host >>= 8
	}
	return netip.AddrFrom4(raw)
}

// AddLegacyBridge makes a node of the mesh a bridge of the legacy network
// id, with address in the network's range.
func AddLegacyBridge(ctx context.Context, db *gorm.DB, id uint, input LegacyBridgeInput, now time.Time) (model.MeshLegacyBridge, error) {
	node, err := agentcontrol.ParseAgentNode(strings.TrimSpace(input.Node))
	if err != nil {
		return model.MeshLegacyBridge{}, invalid("node: proxy-<id> or forward-<id>")
	}
	var row model.MeshLegacyBridge
	err = change(ctx, db, func(tx *gorm.DB) error {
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
		address, err := netip.ParseAddr(strings.TrimSpace(input.Address))
		if err != nil || !address.Is4() || !prefix.Contains(address) ||
			(prefix.Bits() < 31 && (address == prefix.Addr() || address == broadcastOf(prefix))) {
			return invalid("address: a host address inside %s", prefix)
		}
		// Locked, as removing a node locks it: a node leaving at the same
		// time is not made a bridge.
		if _, err := homeOf(forUpdate(tx), node.String()); err != nil {
			return err
		}
		// Legacy bridge nodes must run Linux (code legacy_bridge_linux_only).
		// The platform is the reported one, else the system recorded when the
		// node joined; a node that has neither is refused too
		// (legacy_bridge_platform_unknown).
		platforms, err := nodePlatforms(tx, []string{node.String()}, nil)
		if err != nil {
			return err
		}
		switch platform := platforms[node.String()]; platform {
		case platformLinux:
		case platformUnknown:
			return invalid("legacy_bridge_platform_unknown: the node platform is unknown; it must first report with a new Agent or be recorded when it joins")
		default:
			return invalid("legacy_bridge_linux_only: legacy bridge nodes must run Linux (node reports %s)", platform)
		}
		// The port of the item against what the node already listens on.
		if err := checkNodePort(tx, node.String(), network.ListenPort); err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&model.MeshLegacyBridge{}).Where("legacy_network_id = ? AND node_ref = ?", id, node.String()).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return conflict("the node is a bridge of this legacy network already")
		}
		if err := tx.Model(&model.MeshLegacyBridge{}).Where("legacy_network_id = ? AND address = ?", id, address.String()).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return conflict("the address %s is taken in this legacy network", address)
		}
		// A member of the network is no bridge of it (and a node that left it
		// is put back as a member, not made a bridge).
		if err := tx.Model(&model.MeshLegacyMember{}).Where("legacy_id = ? AND node_ref = ? AND state <> ?", id, node.String(), MemberMigrated).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return conflict("the node is a member of this legacy network")
		}
		if err := tx.Model(&model.MeshLegacyMember{}).Where("legacy_id = ? AND address = ? AND state <> ?", id, address.String(), MemberMigrated).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return conflict("the address %s is taken in this legacy network", address)
		}
		row = model.MeshLegacyBridge{LegacyNetworkID: id, NodeRef: node.String(), Address: address.String(), CreatedAt: now}
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
		// The node's home region network now advertises the network's range
		// and business subnets.
		return checkRoutePrefixes(tx, node.String())
	})
	return row, err
}

// RemoveLegacyBridge removes a bridge of the legacy network id. A bridge whose
// node has the network item in its stored desired configuration is refused
// (ErrBridgeDelivered): the item leaves the node by decommissioning the
// network. A network that is being withdrawn keeps its bridge rows.
func RemoveLegacyBridge(ctx context.Context, db *gorm.DB, id, bridgeID uint) error {
	return change(ctx, db, func(tx *gorm.DB) error {
		var network model.MeshLegacyNetwork
		if err := findLegacy(tx, id, &network, true); err != nil {
			return err
		}
		var bridges []model.MeshLegacyBridge
		if err := tx.Where("id = ? AND legacy_network_id = ?", bridgeID, id).Limit(1).Find(&bridges).Error; err != nil {
			return err
		}
		if len(bridges) == 0 {
			return fmt.Errorf("%w: bridge %d", ErrNotFound, bridgeID)
		}
		if network.DecommissionState == DecommissionWithdrawing {
			return decommissioning(network)
		}
		stored, err := storedLegacyItems(tx, bridges[0].NodeRef)
		if err != nil {
			return err
		}
		if stored[network.Code] {
			return fmt.Errorf("%w: %s has the network item; decommission the legacy network instead", ErrBridgeDelivered, bridges[0].NodeRef)
		}
		result := tx.Where("id = ? AND legacy_network_id = ?", bridgeID, id).Delete(&model.MeshLegacyBridge{})
		if result.Error == nil && result.RowsAffected == 0 {
			return fmt.Errorf("%w: bridge %d", ErrNotFound, bridgeID)
		}
		return result.Error
	})
}

// isLegacyBridge tells whether nodeRef bridges a legacy network.
func isLegacyBridge(tx *gorm.DB, nodeRef string) (bool, error) {
	var count int64
	err := tx.Model(&model.MeshLegacyBridge{}).Where("node_ref = ?", nodeRef).Count(&count).Error
	return count > 0, err
}

// Platforms of a node, as runtime.GOOS names them. platformUnknown is a node
// of which neither the report nor the join record says.
const (
	platformLinux   = "linux"
	platformUnknown = ""
)

// reportedPlatform reads the top-level "platform" (runtime.GOOS of the Agent)
// of a "mesh.status" payload, lowercased. A missing or empty field, or a
// payload that cannot be read, is platformUnknown: an older Agent does not
// report it, so the system recorded when the node joined is asked next
// (nodePlatforms).
func reportedPlatform(payload string) string {
	var shape struct {
		Platform string `json:"platform"`
	}
	if json.Unmarshal([]byte(payload), &shape) != nil {
		return platformUnknown
	}
	return strings.ToLower(strings.TrimSpace(shape.Platform))
}

// knownSystems are the runtime.GOOS values a recorded system text may start
// with. A text that starts with anything else says nothing certain.
var knownSystems = map[string]bool{
	"aix": true, "android": true, "darwin": true, "dragonfly": true, "freebsd": true, "illumos": true, "ios": true,
	"js": true, "linux": true, "netbsd": true, "openbsd": true, "plan9": true, "solaris": true, "wasip1": true, "windows": true,
}

// recordedPlatform reads the system the node recorded when it joined
// (v5_node.server_os, "<os>/<arch>" such as "linux/amd64"): the part before
// the slash when it is a runtime.GOOS value, platformUnknown otherwise.
func recordedPlatform(serverOS string) string {
	system, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(serverOS)), "/")
	if system = strings.TrimSpace(system); knownSystems[system] {
		return system
	}
	return platformUnknown
}

// recordedPlatforms answers, by node ref, the platform recorded when each of
// refs joined. Only a proxy node has the record (the node group join writes
// it to v5_node.server_os); a forward node, a node without one and a text that
// is no known system are left out.
func recordedPlatforms(db *gorm.DB, refs []string) (map[string]string, error) {
	answer := map[string]string{}
	refOf := map[uint]string{}
	ids := []uint{}
	for _, ref := range refs {
		node, err := agentcontrol.ParseAgentNode(ref)
		if err != nil || node.Kind != agentcontrol.NodeKindProxy {
			continue
		}
		refOf[uint(node.ID)] = ref
		ids = append(ids, uint(node.ID))
	}
	if len(ids) == 0 {
		return answer, nil
	}
	var rows []struct {
		ID       uint
		ServerOS *string
	}
	if err := db.Model(&model.Node{}).Select("id", "server_os").Where("id IN ?", ids).Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		if row.ServerOS == nil {
			continue
		}
		if platform := recordedPlatform(*row.ServerOS); platform != platformUnknown {
			answer[refOf[row.ID]] = platform
		}
	}
	return answer, nil
}

// nodePlatforms answers the platform of each of refs: the reported one (the
// "platform" of the latest mesh.status), else the system recorded when the
// node joined, else platformUnknown. payloads are the latest reports by node
// ref; nil reads them from the database.
func nodePlatforms(db *gorm.DB, refs []string, payloads map[string]string) (map[string]string, error) {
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
	answer := make(map[string]string, len(refs))
	var unreported []string
	for _, ref := range refs {
		if platform := reportedPlatform(payloads[ref]); platform != platformUnknown {
			answer[ref] = platform
		} else {
			unreported = append(unreported, ref)
		}
	}
	recorded, err := recordedPlatforms(db, unreported)
	if err != nil {
		return nil, err
	}
	for _, ref := range unreported {
		answer[ref] = recorded[ref]
	}
	return answer, nil
}

// legacyRunning tells whether a "mesh.status" payload reports the network
// of id running: the legacy code for a legacy item, the region code for the
// region network (its id is the code).
func legacyRunning(payload, id string) bool {
	var shape struct {
		Networks []struct {
			ID      string `json:"id"`
			Running bool   `json:"running"`
		} `json:"networks"`
	}
	if json.Unmarshal([]byte(payload), &shape) != nil {
		return false
	}
	for _, network := range shape.Networks {
		if network.ID == id && network.Running {
			return true
		}
	}
	return false
}

// reportedLegacyPeers reads the peer addresses (without a prefix length) a
// "mesh.status" payload reports for the network id, and its own address;
// running is false when the network is missing or not running.
func reportedLegacyPeers(payload, id string) (own string, peers []string, running bool) {
	var shape struct {
		Networks []struct {
			ID      string `json:"id"`
			Running bool   `json:"running"`
			Address string `json:"address"`
			Peers   []struct {
				Address string `json:"address"`
			} `json:"peers"`
		} `json:"networks"`
	}
	if json.Unmarshal([]byte(payload), &shape) != nil {
		return "", nil, false
	}
	bare := func(address string) string {
		address, _, _ = strings.Cut(strings.TrimSpace(address), "/")
		return address
	}
	for _, network := range shape.Networks {
		if network.ID != id || !network.Running {
			continue
		}
		for _, peer := range network.Peers {
			if address := bare(peer.Address); address != "" {
				peers = append(peers, address)
			}
		}
		return bare(network.Address), peers, true
	}
	return "", nil, false
}

// legacyAddressConflict tells whether a fresh report of one of the bridges
// shows another peer on a bridge address of the network. A report does not
// say which node a peer is, so only addresses are compared: a peer on the
// reporting bridge's own address, one address twice among the peers, or a
// peer on the address of a bridge that is not online itself.
func legacyAddressConflict(row model.MeshLegacyNetwork, bridges []LegacyBridgeView, statusOf map[string]model.MeshStatus, now time.Time) bool {
	ours := map[string]LegacyBridgeView{}
	for _, bridge := range bridges {
		ours[bridge.Address] = bridge
	}
	for _, bridge := range bridges {
		status, ok := statusOf[bridge.NodeRef]
		if !ok || now.Sub(status.ReceivedAt) > statusFresh {
			continue
		}
		own, peers, running := reportedLegacyPeers(status.Payload, row.Code)
		if !running {
			continue
		}
		seen := map[string]int{}
		for _, address := range peers {
			seen[address]++
			if address == bridge.Address || (own != "" && address == own) {
				return true
			}
			if holder, isBridge := ours[address]; isBridge && (seen[address] > 1 || !holder.Online) {
				return true
			}
		}
	}
	return false
}

// LegacyNetworks answers every legacy network with its bridges, their
// state at now, the bridge alerts and the warnings.
func LegacyNetworks(ctx context.Context, db *gorm.DB, now time.Time) ([]LegacyNetworkView, error) {
	return legacyViews(ctx, db, 0, now)
}

// LegacyNetwork answers the legacy network id as LegacyNetworks does.
func LegacyNetwork(ctx context.Context, db *gorm.DB, id uint, now time.Time) (LegacyNetworkView, error) {
	views, err := legacyViews(ctx, db, id, now)
	if err != nil {
		return LegacyNetworkView{}, err
	}
	if len(views) == 0 {
		return LegacyNetworkView{}, fmt.Errorf("%w: legacy network %d", ErrNotFound, id)
	}
	return views[0], nil
}

// legacyViews builds the views of every legacy network, or of the network
// only (not 0).
func legacyViews(ctx context.Context, db *gorm.DB, only uint, now time.Time) ([]LegacyNetworkView, error) {
	db = db.WithContext(ctx)
	var rows []model.MeshLegacyNetwork
	query := db.Order("id ASC")
	if only != 0 {
		query = query.Where("id = ?", only)
	}
	if err := query.Find(&rows).Error; err != nil {
		return nil, err
	}
	var bridges []model.MeshLegacyBridge
	if err := db.Order("id ASC").Find(&bridges).Error; err != nil {
		return nil, err
	}
	var regions []model.MeshRegion
	if err := db.Order("sort ASC, id ASC").Find(&regions).Error; err != nil {
		return nil, err
	}
	var statuses []model.MeshStatus
	if err := db.Select("node_ref", "payload", "received_at").Find(&statuses).Error; err != nil {
		return nil, err
	}
	statusOf := make(map[string]model.MeshStatus, len(statuses))
	for _, status := range statuses {
		statusOf[status.NodeRef] = status
	}
	homes, err := homeRegions(db)
	if err != nil {
		return nil, err
	}
	payloads := make(map[string]string, len(statuses))
	for _, status := range statuses {
		payloads[status.NodeRef] = status.Payload
	}
	bridgeRefs := make([]string, 0, len(bridges))
	for _, bridge := range bridges {
		bridgeRefs = append(bridgeRefs, bridge.NodeRef)
	}
	platforms, err := nodePlatforms(db, bridgeRefs, payloads)
	if err != nil {
		return nil, err
	}
	infos := map[string]nodeInfo{}
	answer := make([]LegacyNetworkView, 0, len(rows))
	for _, row := range rows {
		view := LegacyNetworkView{MeshLegacyNetwork: row, Subnets: splitSubnets(row.Subnets), Peers: splitSubnets(row.Peers),
			Bridges: []LegacyBridgeView{}, BridgesByRegion: []LegacyRegionBridges{}, BridgeAlerts: []LegacyBridgeAlert{}, Warnings: []string{}, PortConflicts: []LegacyPortConflict{}}
		perRegion := map[uint]*LegacyRegionBridges{}
		for _, bridge := range bridges {
			if bridge.LegacyNetworkID != row.ID {
				continue
			}
			info, done := infos[bridge.NodeRef]
			if !done {
				info, err = lookupNode(db, bridge.NodeRef)
				if err != nil && !isNotFound(err) {
					return nil, err
				}
				infos[bridge.NodeRef] = info
			}
			item := LegacyBridgeView{MeshLegacyBridge: bridge, NodeName: info.name, RegionID: homes[bridge.NodeRef], Platform: platforms[bridge.NodeRef]}
			item.Forwards = item.Platform == platformLinux
			for _, region := range regions {
				if region.ID == item.RegionID {
					item.RegionCode = region.Code
				}
			}
			// Online: a Linux node (one of another or an unknown platform
			// does not forward), with a fresh report in which both the legacy
			// item and the network of the node's home region (id = the region
			// code) run. A running network that withdrew its subnet
			// advertisements cannot establish forwarding readiness.
			status, ok := statusOf[bridge.NodeRef]
			item.Online = item.Forwards && ok && now.Sub(status.ReceivedAt) <= statusFresh && item.RegionCode != "" &&
				legacyRunning(status.Payload, row.Code) && legacyRunning(status.Payload, item.RegionCode) &&
				!networkAlert(status.Payload, row.Code, "advertise_withdrawn") &&
				!networkAlert(status.Payload, item.RegionCode, "advertise_withdrawn")
			view.Bridges = append(view.Bridges, item)
			if item.RegionID != 0 {
				entry := perRegion[item.RegionID]
				if entry == nil {
					entry = &LegacyRegionBridges{RegionID: item.RegionID, RegionCode: item.RegionCode}
					perRegion[item.RegionID] = entry
				}
				entry.Total++
				if item.Online {
					entry.Online++
				}
			}
		}
		// Every enabled region is listed with its counts, and so is a region
		// that has bridges; only a region that has bridges is alerted (a
		// region without any is allowed).
		for _, region := range regions {
			entry := perRegion[region.ID]
			if entry == nil && region.Enabled {
				entry = &LegacyRegionBridges{RegionID: region.ID, RegionCode: region.Code}
			}
			if entry == nil {
				continue
			}
			view.BridgesByRegion = append(view.BridgesByRegion, *entry)
			if entry.Total == 0 || entry.Online >= minBridgesPerRegion {
				continue
			}
			regionID := region.ID
			alert := LegacyBridgeAlert{Code: AlertLegacyBridgeInsufficient, RegionID: &regionID, RegionCode: region.Code, Online: entry.Online, Total: entry.Total}
			if entry.Online == 0 {
				alert.Code = AlertLegacyBridgeMissing
			}
			view.BridgeAlerts = append(view.BridgeAlerts, alert)
		}
		// No bridge designated at all: one alert without a region.
		if row.DecommissionState != "" {
			// Delivered to nobody: no bridge is expected online.
			view.BridgeAlerts = []LegacyBridgeAlert{}
		} else if len(view.Bridges) == 0 {
			view.BridgeAlerts = append(view.BridgeAlerts, LegacyBridgeAlert{Code: AlertLegacyBridgeMissing})
		}
		// A network that is being decommissioned is delivered to nobody and one
		// that is done has no key, so neither is checked.
		if row.DecommissionState == "" {
			if err := checkLegacySecret(row.Code, row.SecretSealed); err != nil {
				view.Warnings = append(view.Warnings, WarningLegacySecretUnavailable)
			}
		}
		if db.Migrator().HasTable(&model.MeshLegacyMember{}) {
			var count int64
			if err := db.Model(&model.MeshLegacyMember{}).Where("legacy_id = ?", row.ID).Count(&count).Error; err != nil {
				return nil, err
			}
			view.MemberCount = int(count)
		}
		view.CanDelete = row.DecommissionState == DecommissionDone || (len(view.Bridges) == 0 && view.MemberCount == 0)
		unsupported, unknown := false, false
		for _, bridge := range view.Bridges {
			switch bridge.Platform {
			case platformLinux:
			case platformUnknown:
				unknown = true
			default:
				unsupported = true
			}
		}
		if unsupported {
			view.Warnings = append(view.Warnings, WarningLegacyBridgePlatformUnsupported)
		}
		if unknown {
			view.Warnings = append(view.Warnings, WarningLegacyBridgePlatformUnknown)
		}
		for _, bridge := range view.Bridges {
			uses, err := nodeListenPorts(db, bridge.NodeRef)
			if err != nil {
				return nil, err
			}
			for _, use := range uses {
				if use.Port == row.ListenPort {
					view.PortConflicts = append(view.PortConflicts, LegacyPortConflict{NodeRef: bridge.NodeRef, Port: use.Port, Use: use.Use})
				}
			}
		}
		memberRows, err := deliveredMemberRows(db, "", row.ID)
		if err != nil {
			return nil, err
		}
		for _, member := range memberRows {
			uses, err := nodeListenPorts(db, member.NodeRef)
			if err != nil {
				return nil, err
			}
			for _, use := range uses {
				if use.Port == row.ListenPort {
					view.PortConflicts = append(view.PortConflicts, LegacyPortConflict{NodeRef: member.NodeRef, Port: use.Port, Use: use.Use})
				}
			}
		}
		if len(view.PortConflicts) > 0 {
			view.Warnings = append(view.Warnings, WarningLegacyPortConflict)
		}
		if legacyAddressConflict(row, view.Bridges, statusOf, now) {
			view.Warnings = append(view.Warnings, WarningLegacyBridgeAddressConflict)
		}
		answer = append(answer, view)
	}
	return answer, nil
}

func contains(list []string, item string) bool {
	for _, entry := range list {
		if entry == item {
			return true
		}
	}
	return false
}

// legacyDelivery is a legacy network a node gets: one it bridges, or one it is
// a delivered member of (legacymember.go). The key stays sealed: the item holds
// a reference to it (secrets.go), which kernelnodeops replaces with the key
// when it sends the document.
type legacyDelivery struct {
	network model.MeshLegacyNetwork
	// bridgeID identifies the explicit assignment. Ordinary members have none.
	bridgeID uint
	// nodeRef and address are the node and its virtual address in the network.
	nodeRef string
	address string
	// forwards: the node bridges and runs Linux. Only such a node's home
	// region network advertises the legacy ranges (legacyHomeAdvertise), and
	// only its item advertises the region ranges. A member never forwards, and
	// the item is delivered to a bridge that does not all the same.
	forwards bool
}

// legacyDeliveries answers the legacy networks nodeRef bridges and those it is a
// delivered member of (active, or migrating out in the replacing phase), each
// with a key that can be opened (checked, and nothing kept), by network id. A
// network whose key cannot be opened holds the node's whole mesh configuration
// (ErrConfigHeld): it is not skipped, because the Agent retires an item that is
// dropped and never brings it back.
//
// A bridge that is known not to run Linux (nodePlatforms: the reported platform,
// else the system recorded when it joined) is not given an item it never had:
// the region network is delivered as usual and the list says
// legacy_bridge_platform_unsupported. An item the node already has, that is,
// one in its stored desired configuration, is kept: the Agent retires an
// item that is left out of a configuration, so only migrating the network out
// takes it from a node. A node of which the platform is unknown gets every
// item (the list says legacy_bridge_platform_unknown). A member does not
// forward, so its platform does not matter: it gets the item on any platform.
func legacyDeliveries(db *gorm.DB, nodeRef string) ([]legacyDelivery, error) {
	var bridges []model.MeshLegacyBridge
	if err := db.Where("node_ref = ?", nodeRef).Order("legacy_network_id ASC").Find(&bridges).Error; err != nil {
		return nil, err
	}
	members, err := deliveredMemberRows(db, nodeRef, 0)
	if err != nil {
		return nil, err
	}
	answer := []legacyDelivery{}
	if len(bridges) == 0 && len(members) == 0 {
		return answer, nil
	}
	platforms, err := nodePlatforms(db, []string{nodeRef}, nil)
	if err != nil {
		return nil, err
	}
	nonLinux := platforms[nodeRef] != platformLinux && platforms[nodeRef] != platformUnknown
	var delivered map[string]bool // the legacy item ids of the stored desired configuration, read once
	bridged := map[uint]bool{}
	for _, bridge := range bridges {
		var network model.MeshLegacyNetwork
		if err := findLegacy(db, bridge.LegacyNetworkID, &network, false); err != nil {
			return nil, err
		}
		// The decommissioning withdraws the network from every node, an
		// administrator's explicit action (no hold, the key is not checked).
		if network.DecommissionState != "" {
			bridged[network.ID] = true
			continue
		}
		if nonLinux {
			if delivered == nil {
				if delivered, err = storedLegacyItems(db, nodeRef); err != nil {
					return nil, err
				}
			}
			if !delivered[network.Code] {
				continue
			}
		}
		if err := checkLegacySecret(network.Code, network.SecretSealed); err != nil {
			slog.Warn("mesh: the node's mesh configuration is held, a legacy network key cannot be unsealed", "code", network.Code, "node", nodeRef, "error", err)
			return nil, fmt.Errorf("%w: legacy network %q of %s", ErrConfigHeld, network.Code, nodeRef)
		}
		bridged[network.ID] = true
		answer = append(answer, legacyDelivery{network: network, bridgeID: bridge.ID, nodeRef: nodeRef, address: bridge.Address, forwards: platforms[nodeRef] == platformLinux})
	}
	for _, member := range members {
		if bridged[member.LegacyID] {
			continue // a bridge of the network is no member of it
		}
		var network model.MeshLegacyNetwork
		if err := findLegacy(db, member.LegacyID, &network, false); err != nil {
			return nil, err
		}
		if network.DecommissionState != "" {
			continue
		}
		if err := checkLegacySecret(network.Code, network.SecretSealed); err != nil {
			slog.Warn("mesh: the node's mesh configuration is held, a legacy network key cannot be unsealed", "code", network.Code, "node", nodeRef, "error", err)
			return nil, fmt.Errorf("%w: legacy network %q of %s", ErrConfigHeld, network.Code, nodeRef)
		}
		answer = append(answer, legacyDelivery{network: network, nodeRef: nodeRef, address: member.Address})
	}
	sort.SliceStable(answer, func(i, j int) bool { return answer[i].network.ID < answer[j].network.ID })
	return answer, nil
}

// storedLegacyItems answers the ids of the legacy network items (kind
// "legacy") in the mesh member of the node's stored desired configuration:
// what the Agent was given and would retire if it were left out. A stored
// document that cannot be read is an error, so that nothing is built from a
// guess.
func storedLegacyItems(db *gorm.DB, nodeRef string) (map[string]bool, error) {
	found := map[string]bool{}
	node, err := agentcontrol.ParseAgentNode(nodeRef)
	if err != nil {
		return nil, err
	}
	if !db.Migrator().HasTable(&model.KernelNodeDesiredConfig{}) {
		return found, nil
	}
	var rows []model.KernelNodeDesiredConfig
	if err := db.Select("config_json").Where("node_kind = ? AND node_id = ?", node.Kind, node.ID).Limit(1).Find(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return found, nil
	}
	return legacyItemsIn(rows[0].ConfigJSON, nodeRef)
}

// legacyItemsIn answers the ids of the legacy network items in the mesh member
// of a stored desired configuration document.
func legacyItemsIn(configJSON, nodeRef string) (map[string]bool, error) {
	found := map[string]bool{}
	var document struct {
		Mesh struct {
			Networks []struct {
				ID   string `json:"id"`
				Kind string `json:"kind"`
			} `json:"networks"`
		} `json:"mesh"`
	}
	if err := json.Unmarshal([]byte(configJSON), &document); err != nil {
		return nil, fmt.Errorf("the stored desired configuration of %s cannot be read: %w", nodeRef, err)
	}
	for _, network := range document.Mesh.Networks {
		if network.Kind == KindLegacy {
			found[network.ID] = true
		}
	}
	return found, nil
}

// mergeAdvertise answers base and extra as one list of networks without
// duplicates, in address order.
func mergeAdvertise(base, extra []string) []string {
	set := map[netip.Prefix]bool{}
	for _, raw := range append(append([]string{}, base...), extra...) {
		if prefix, err := netip.ParsePrefix(raw); err == nil {
			set[prefix.Masked()] = true
		}
	}
	return sortedPrefixes(set)
}

// legacyHomeAdvertise are the legacy ranges and business subnets the home
// region network advertises for the delivered legacy networks. A node that
// does not forward (its platform is not Linux or is unknown) advertises
// none: others would send it traffic that it drops.
func legacyHomeAdvertise(deliveries []legacyDelivery) []string {
	list := []string{}
	for _, delivery := range deliveries {
		if !delivery.forwards {
			continue
		}
		list = append(list, delivery.network.CIDR)
		list = append(list, splitSubnets(delivery.network.Subnets)...)
	}
	return list
}

// legacyItems are the legacy network items of a bridge node's member
// "mesh": the item has the keys of agent-contract.md section 2 and none of
// native_keys, routing, dns, host_groups, external_bridge or region_request.
func legacyItems(db *gorm.DB, deliveries []legacyDelivery, regions []model.MeshRegion) ([]map[string]any, error) {
	if len(deliveries) == 0 {
		return nil, nil
	}
	settings, err := loadSettings(db)
	if err != nil {
		return nil, err
	}
	ours := []string{settings.HostGroupSupernet}
	for _, region := range regions {
		if region.Enabled {
			ours = append(ours, region.CIDR)
		}
	}
	advertise := mergeAdvertise(ours, nil)
	items := make([]map[string]any, 0, len(deliveries))
	for _, delivery := range deliveries {
		network := delivery.network
		// A node that does not forward (a member, or a bridge that is not
		// Linux) still gets the item, but advertises no region range through
		// it: legacy nodes would route to it and be dropped.
		itemAdvertise := advertise
		if !delivery.forwards {
			itemAdvertise = []string{}
		}
		prefix, err := netip.ParsePrefix(network.CIDR)
		if err != nil {
			return nil, fmt.Errorf("legacy network %q: %w", network.Code, err)
		}
		peers := []map[string]any{}
		for _, raw := range splitSubnets(network.Peers) {
			host, port, _, err := parsePeer(raw)
			if err != nil {
				continue
			}
			peers = append(peers, map[string]any{"server": host, "port": port, "transport": "tcp"})
		}
		// The other nodes of the delivery set (the bridges, then the members
		// that get the item) listen on the network's port.
		var others []model.MeshLegacyBridge
		if err := db.Where("legacy_network_id = ? AND node_ref <> ?", network.ID, delivery.nodeRef).Order("id ASC").Find(&others).Error; err != nil {
			return nil, err
		}
		otherRefs := make([]string, 0, len(others))
		for _, other := range others {
			otherRefs = append(otherRefs, other.NodeRef)
		}
		delivering, err := deliveredMemberRows(db, "", network.ID)
		if err != nil {
			return nil, err
		}
		for _, other := range delivering {
			if other.NodeRef != delivery.nodeRef && !contains(otherRefs, other.NodeRef) {
				otherRefs = append(otherRefs, other.NodeRef)
			}
		}
		for _, ref := range otherRefs {
			info, err := lookupNode(db, ref)
			if err != nil && !isNotFound(err) {
				return nil, err
			}
			if info.host != "" {
				peers = append(peers, map[string]any{"server": info.host, "port": network.ListenPort, "transport": "tcp"})
			}
		}
		items = append(items, map[string]any{
			"id": network.Code, "name": network.Name, "kind": KindLegacy,
			"secret": legacySecretReference(network), "secure_mode": network.SecureMode, "cipher": network.Cipher,
			"address": fmt.Sprintf("%s/%d", delivery.address, prefix.Bits()), "role": "full",
			"listen":  []map[string]any{{"transport": "tcp", "port": network.ListenPort}, {"transport": "udp", "port": network.ListenPort}},
			"peers":   peers,
			"subnets": map[string]any{"accept": []string{}, "advertise": itemAdvertise},
		})
	}
	return items, nil
}
