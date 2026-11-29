package meshregion

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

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
	// WarningLegacyBridgePlatformUnsupported: a bridge node's latest report
	// says it does not run Linux. Legacy bridge nodes must be Linux.
	WarningLegacyBridgePlatformUnsupported = "legacy_bridge_platform_unsupported"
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
	// 65535, not the region network port or the responder port, unique among
	// the legacy networks. Required.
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
	// Online: the node's last status was received within the freshness
	// window and reports the network running.
	Online bool `json:"online"`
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
	// WarningLegacyBridgeAddressConflict.
	Warnings []string `json:"warnings"`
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
	if n := len(input.Name); n == 0 || n > 64 {
		return none, nil, nil, invalid("name: 1 to 64 bytes")
	}
	if strings.IndexFunc(input.Name, unicode.IsControl) >= 0 {
		return none, nil, nil, invalid("name: no control characters")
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

// checkLegacyPort refuses a listen port that is the responder port, or that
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
		for _, bridge := range bridges {
			if address, err := netip.ParseAddr(bridge.Address); err != nil || !prefix.Contains(address) {
				return conflict("cidr: the bridge address %s is outside the new range; remove the bridge first", bridge.Address)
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
		return saveExisting(tx, &row, "legacy network")
	})
	return row, err
}

// DeleteLegacyNetwork deletes a legacy network with its bridges and its
// sealed network key.
func DeleteLegacyNetwork(ctx context.Context, db *gorm.DB, id uint) error {
	return change(ctx, db, func(tx *gorm.DB) error {
		var row model.MeshLegacyNetwork
		if err := findLegacy(tx, id, &row, true); err != nil {
			return err
		}
		if err := tx.Where("legacy_network_id = ?", id).Delete(&model.MeshLegacyBridge{}).Error; err != nil {
			return err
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
		// No status, or a report without "platform" (an older Agent, Linux
		// only), is allowed.
		var status model.MeshStatus
		switch err := tx.Select("node_ref", "payload").Where("node_ref = ?", node.String()).Take(&status).Error; {
		case err == nil:
			if platform := reportedPlatform(status.Payload); platform != "linux" {
				return invalid("legacy_bridge_linux_only: legacy bridge nodes must run Linux (node reports %s)", platform)
			}
		case !errors.Is(err, gorm.ErrRecordNotFound):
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
		row = model.MeshLegacyBridge{LegacyNetworkID: id, NodeRef: node.String(), Address: address.String(), CreatedAt: now}
		return tx.Create(&row).Error
	})
	return row, err
}

// RemoveLegacyBridge removes a bridge of the legacy network id.
func RemoveLegacyBridge(ctx context.Context, db *gorm.DB, id, bridgeID uint) error {
	return change(ctx, db, func(tx *gorm.DB) error {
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

// reportedPlatform reads the top-level "platform" (runtime.GOOS of the Agent)
// of a "mesh.status" payload, lowercased. A missing or empty field, or a
// payload that cannot be read, is "linux": older Agents are Linux-only
// builds.
func reportedPlatform(payload string) string {
	var shape struct {
		Platform string `json:"platform"`
	}
	if json.Unmarshal([]byte(payload), &shape) != nil {
		return "linux"
	}
	if platform := strings.ToLower(strings.TrimSpace(shape.Platform)); platform != "" {
		return platform
	}
	return "linux"
}

// legacyRunning tells whether a "mesh.status" payload reports the network
// of id (the legacy code) running.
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
	infos := map[string]nodeInfo{}
	answer := make([]LegacyNetworkView, 0, len(rows))
	for _, row := range rows {
		view := LegacyNetworkView{MeshLegacyNetwork: row, Subnets: splitSubnets(row.Subnets), Peers: splitSubnets(row.Peers),
			Bridges: []LegacyBridgeView{}, BridgesByRegion: []LegacyRegionBridges{}, BridgeAlerts: []LegacyBridgeAlert{}, Warnings: []string{}}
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
			item := LegacyBridgeView{MeshLegacyBridge: bridge, NodeName: info.name, RegionID: homes[bridge.NodeRef]}
			status, ok := statusOf[bridge.NodeRef]
			item.Online = ok && now.Sub(status.ReceivedAt) <= statusFresh && legacyRunning(status.Payload, row.Code)
			for _, region := range regions {
				if region.ID == item.RegionID {
					item.RegionCode = region.Code
				}
			}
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
		if len(view.Bridges) == 0 {
			view.BridgeAlerts = append(view.BridgeAlerts, LegacyBridgeAlert{Code: AlertLegacyBridgeMissing})
		}
		if err := checkLegacySecret(row.Code, row.SecretSealed); err != nil {
			view.Warnings = append(view.Warnings, WarningLegacySecretUnavailable)
		}
		for _, bridge := range view.Bridges {
			if status, ok := statusOf[bridge.NodeRef]; ok && reportedPlatform(status.Payload) != "linux" {
				view.Warnings = append(view.Warnings, WarningLegacyBridgePlatformUnsupported)
				break
			}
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

// legacyDelivery is a legacy network a node bridges. The key stays sealed:
// the item holds a reference to it (secrets.go), which kernelnodeops
// replaces with the key when it sends the document.
type legacyDelivery struct {
	network model.MeshLegacyNetwork
	bridge  model.MeshLegacyBridge
}

// legacyDeliveries answers the legacy networks nodeRef bridges, each with a
// key that can be opened (checked, and nothing kept). A network whose key
// cannot be opened holds the node's whole mesh configuration (ErrConfigHeld):
// it is not skipped, because the Agent retires an item that is dropped and
// never brings it back.
func legacyDeliveries(db *gorm.DB, nodeRef string) ([]legacyDelivery, error) {
	var bridges []model.MeshLegacyBridge
	if err := db.Where("node_ref = ?", nodeRef).Order("legacy_network_id ASC").Find(&bridges).Error; err != nil {
		return nil, err
	}
	answer := []legacyDelivery{}
	for _, bridge := range bridges {
		var network model.MeshLegacyNetwork
		if err := findLegacy(db, bridge.LegacyNetworkID, &network, false); err != nil {
			return nil, err
		}
		if err := checkLegacySecret(network.Code, network.SecretSealed); err != nil {
			slog.Warn("mesh: the node's mesh configuration is held, a legacy network key cannot be unsealed", "code", network.Code, "node", nodeRef, "error", err)
			return nil, fmt.Errorf("%w: legacy network %q of %s", ErrConfigHeld, network.Code, nodeRef)
		}
		answer = append(answer, legacyDelivery{network: network, bridge: bridge})
	}
	return answer, nil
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
// region network advertises for the delivered legacy networks.
func legacyHomeAdvertise(deliveries []legacyDelivery) []string {
	list := []string{}
	for _, delivery := range deliveries {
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
		var others []model.MeshLegacyBridge
		if err := db.Where("legacy_network_id = ? AND node_ref <> ?", network.ID, delivery.bridge.NodeRef).Order("id ASC").Find(&others).Error; err != nil {
			return nil, err
		}
		for _, other := range others {
			info, err := lookupNode(db, other.NodeRef)
			if err != nil && !isNotFound(err) {
				return nil, err
			}
			if info.host != "" {
				// The other bridge nodes of this network listen on its port.
				peers = append(peers, map[string]any{"server": info.host, "port": network.ListenPort, "transport": "tcp"})
			}
		}
		items = append(items, map[string]any{
			"id": network.Code, "name": network.Name, "kind": KindLegacy,
			"secret": legacySecretReference(network), "secure_mode": network.SecureMode, "cipher": network.Cipher,
			"address": fmt.Sprintf("%s/%d", delivery.bridge.Address, prefix.Bits()), "role": "full",
			"listen":  []map[string]any{{"transport": "tcp", "port": network.ListenPort}, {"transport": "udp", "port": network.ListenPort}},
			"peers":   peers,
			"subnets": map[string]any{"accept": []string{}, "advertise": advertise},
		})
	}
	return items, nil
}
