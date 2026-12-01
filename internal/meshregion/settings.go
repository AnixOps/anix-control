package meshregion

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"strings"
	"time"

	"github.com/AnixOps/anix-control/v5/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Defaults of the global settings, until an administrator saves them.
const (
	DefaultNameSuffix        = "mesh.internal"
	DefaultHostGroupSupernet = "10.127.0.0/16"
	DefaultHostGroupPrefix   = 24
	settingsID               = 1
)

// Settings are the mesh's global settings.
type Settings struct {
	// NameSuffix: a name is <name>.<region code>.<suffix> (R28).
	NameSuffix string `json:"name_suffix"`
	// HostGroupSupernet and HostGroupPrefix: the host groups' segments
	// are /HostGroupPrefix ranges of the supernet (R21).
	HostGroupSupernet string `json:"host_group_supernet"`
	HostGroupPrefix   int    `json:"host_group_prefix"`
	// ReservedRanges: ranges no region or host group may overlap, such as
	// the range of a network the mesh replaces. They have the regions'
	// prefix length: during a migration the old network and the regions
	// carry traffic for each other (spec section 15.7, item 2).
	ReservedRanges []string `json:"reserved_ranges"`
	// PreferredRegion is the code of the default preferred region of the
	// automatic region choice (D.5: its latency counts 0.8 times), empty
	// for none; a region deleted since counts as none.
	PreferredRegion string `json:"preferred_region"`
	// PreferredRegionID is its id, 0 for none.
	PreferredRegionID uint `json:"preferred_region_id"`
	// ResponderPort is the UDP port of the border nodes' probe responders
	// (appendix D.9.3), DefaultResponderPort until saved.
	ResponderPort int `json:"responder_port"`
	// TransitionPort is the port of the region network at a node that keeps
	// a local legacy network on the region port, and of the peers that point
	// to it (R3), DefaultTransitionPort until saved.
	TransitionPort int        `json:"transition_port"`
	UpdatedAt      *time.Time `json:"updated_at"`
	// Warnings: WarningSharedAddressSpace when the host group supernet
	// lies in 100.64.0.0/10; WarningNameSuffixInvalid when the saved
	// suffix breaks the rule of checkSuffix.
	Warnings []string `json:"warnings"`
}

// WarningNameSuffixInvalid: the suffix, saved before the rule of spec
// section 15.9.2 item 1, breaks it. The kernel would refuse the whole
// configuration, so nodes get no intranet names (dns.enabled false) until
// an administrator saves a valid one.
const WarningNameSuffixInvalid = "name_suffix_invalid"

// withWarnings answers settings with their warnings.
func withWarnings(settings Settings) Settings {
	settings.Warnings = []string{}
	if inSharedSpace(settings.HostGroupSupernet) {
		settings.Warnings = append(settings.Warnings, WarningSharedAddressSpace)
	}
	if checkSuffix(settings.NameSuffix) != nil {
		settings.Warnings = append(settings.Warnings, WarningNameSuffixInvalid)
	}
	return settings
}

// maxSuffix keeps a full name <63-byte name>.<16-byte code>.<suffix>
// within the 253 bytes of a DNS name.
const maxSuffix = 253 - 63 - 1 - 16 - 1

// normalizeSuffix reads a suffix as the kernel compares it: without
// surrounding spaces and one final dot, with ASCII letters in lowercase.
// Other characters are left as they are (and then refused), so no
// Unicode case mapping turns them into ASCII: U+0130 or the Kelvin sign
// does not become i or k, as in the client and the settings form.
func normalizeSuffix(raw string) string {
	return strings.Map(func(r rune) rune {
		if 'A' <= r && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, strings.TrimSuffix(strings.TrimSpace(raw), "."))
}

// checkSuffix applies the rule of spec section 15.9.2 item 1 to a
// normalized suffix: DNS labels of lowercase letters, digits and inner
// hyphens, 1 to 63 bytes each, at most maxSuffix bytes in all, under
// internal with at least two labels, such as mesh.internal. The root, any
// single label (internal, local, com and the like), arpa and everything
// under it (home.arpa among them), local and everything under it, and
// every other domain are refused, so the names never shadow public ones.
// The kernel refuses them as well.
func checkSuffix(suffix string) error {
	if len(suffix) > maxSuffix {
		return invalid("name_suffix: at most %d characters", maxSuffix)
	}
	labels := strings.Split(suffix, ".")
	for _, label := range labels {
		if !labelPattern.MatchString(label) {
			return invalid("name_suffix: DNS labels of 1 to 63 lowercase letters, digits and inner hyphens, separated by dots, such as mesh.internal")
		}
	}
	if len(labels) < 2 || labels[len(labels)-1] != "internal" {
		return invalid("name_suffix: at least one label under internal, such as mesh.internal; a single label, arpa, local and other domains are refused")
	}
	return nil
}

var (
	labelPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
)

// normalizeLabel reads a name as one DNS label: lowercase letters, digits
// and inner hyphens, 1 to 63 characters.
func normalizeLabel(field, raw string) (string, error) {
	label := strings.ToLower(strings.TrimSpace(raw))
	if !labelPattern.MatchString(label) {
		return "", invalid("%s: letters, digits and inner hyphens, 1 to 63 characters (one DNS label)", field)
	}
	return label, nil
}

// parseRange reads an IPv4 network in its canonical form.
func parseRange(field, raw string) (netip.Prefix, error) {
	prefix, err := netip.ParsePrefix(strings.TrimSpace(raw))
	if err != nil || !prefix.Addr().Is4() || prefix.Masked() != prefix {
		return netip.Prefix{}, invalid("%s: an IPv4 network such as 10.127.0.0/16", field)
	}
	return prefix, nil
}

// isPrivate tells whether prefix lies inside one of the private ranges.
func isPrivate(prefix netip.Prefix) bool {
	for _, private := range privateRanges {
		if private.Bits() <= prefix.Bits() && private.Contains(prefix.Addr()) {
			return true
		}
	}
	return false
}

func defaultSettings() Settings {
	return Settings{NameSuffix: DefaultNameSuffix, HostGroupSupernet: DefaultHostGroupSupernet, HostGroupPrefix: DefaultHostGroupPrefix, ReservedRanges: []string{}, ResponderPort: DefaultResponderPort, TransitionPort: DefaultTransitionPort}
}

// loadSettings answers the saved settings, or the defaults.
func loadSettings(tx *gorm.DB) (Settings, error) {
	var rows []model.MeshSettings
	if err := tx.Where("id = ?", settingsID).Limit(1).Find(&rows).Error; err != nil {
		return Settings{}, err
	}
	if len(rows) == 0 {
		return withWarnings(defaultSettings()), nil
	}
	row := rows[0]
	settings := Settings{NameSuffix: row.NameSuffix, HostGroupSupernet: row.HostGroupSupernet, HostGroupPrefix: row.HostGroupPrefix, ReservedRanges: []string{}, ResponderPort: DefaultResponderPort, TransitionPort: DefaultTransitionPort, UpdatedAt: &row.UpdatedAt}
	if row.ResponderPort != nil && *row.ResponderPort > 0 && *row.ResponderPort <= 65535 {
		settings.ResponderPort = *row.ResponderPort
	}
	if row.TransitionPort != nil && *row.TransitionPort >= minLegacyListenPort && *row.TransitionPort <= maxLegacyListenPort {
		settings.TransitionPort = *row.TransitionPort
	}
	for _, raw := range strings.Split(row.ReservedRanges, ",") {
		if raw = strings.TrimSpace(raw); raw != "" {
			settings.ReservedRanges = append(settings.ReservedRanges, raw)
		}
	}
	if row.PreferredRegionID != nil {
		var regions []model.MeshRegion
		if err := tx.Where("id = ?", *row.PreferredRegionID).Limit(1).Find(&regions).Error; err != nil {
			return Settings{}, err
		}
		if len(regions) > 0 {
			settings.PreferredRegion, settings.PreferredRegionID = regions[0].Code, regions[0].ID
		}
	}
	return withWarnings(settings), nil
}

// LoadSettings answers the global settings.
func LoadSettings(ctx context.Context, db *gorm.DB) (Settings, error) {
	return loadSettings(db.WithContext(ctx))
}

// SettingsInput changes the global settings.
type SettingsInput struct {
	NameSuffix        string   `json:"name_suffix"`
	HostGroupSupernet string   `json:"host_group_supernet"`
	HostGroupPrefix   int      `json:"host_group_prefix"`
	ReservedRanges    []string `json:"reserved_ranges"`
	// PreferredRegion is the code of the default preferred region, empty
	// for none.
	PreferredRegion string `json:"preferred_region"`
	// ResponderPort is the UDP port of the border nodes' probe
	// responders, 1 to 65535 other than the network port; 0 for the
	// default.
	ResponderPort int `json:"responder_port"`
	// TransitionPort is the port of the region network at a node that keeps
	// a local legacy network on the region port: 1024 to 65535, not the
	// network port, the responder port or the port of a legacy network; 0
	// for the default.
	TransitionPort int `json:"transition_port"`

	// keepResponder and keepTransition: the request body did not have the
	// field, so the saved value stays (set by UnmarshalJSON). A caller that
	// builds the input in code has 0 for the default.
	keepResponder, keepTransition bool
}

// UnmarshalJSON reads a request body. A body without responder_port or
// transition_port keeps the saved value; 0 is still the default.
func (in *SettingsInput) UnmarshalJSON(data []byte) error {
	type plain SettingsInput
	shape := struct {
		plain
		Responder  *int `json:"responder_port"`
		Transition *int `json:"transition_port"`
	}{}
	if err := json.Unmarshal(data, &shape); err != nil {
		return err
	}
	*in = SettingsInput(shape.plain)
	in.keepResponder, in.keepTransition = shape.Responder == nil, shape.Transition == nil
	if shape.Responder != nil {
		in.ResponderPort = *shape.Responder
	}
	if shape.Transition != nil {
		in.TransitionPort = *shape.Transition
	}
	return nil
}

// SaveSettings changes the global settings. The supernet and the segment
// length change only while no host group exists; neither the supernet nor
// a reserved range may overlap a region.
func SaveSettings(ctx context.Context, db *gorm.DB, input SettingsInput, now time.Time) (Settings, error) {
	suffix := normalizeSuffix(input.NameSuffix)
	if err := checkSuffix(suffix); err != nil {
		return Settings{}, err
	}
	supernet, err := parseRange("host_group_supernet", input.HostGroupSupernet)
	if err != nil {
		return Settings{}, err
	}
	if supernet.Bits() < 8 || supernet.Bits() > 24 || !isPrivate(supernet) {
		return Settings{}, invalid("host_group_supernet: a private network of /8 to /24")
	}
	if input.HostGroupPrefix < supernet.Bits() || input.HostGroupPrefix > 30 || input.HostGroupPrefix-supernet.Bits() > 16 {
		return Settings{}, invalid("host_group_prefix: %d to %d", supernet.Bits(), min(30, supernet.Bits()+16))
	}
	reserved := []string{}
	for _, raw := range input.ReservedRanges {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		prefix, err := parseRange("reserved_ranges", raw)
		if err != nil {
			return Settings{}, err
		}
		if prefix.Overlaps(supernet) {
			return Settings{}, invalid("reserved_ranges: %s overlaps the host group supernet", prefix)
		}
		reserved = append(reserved, prefix.String())
	}
	if len(reserved) > 32 {
		return Settings{}, invalid("reserved_ranges: at most 32")
	}
	if input.keepResponder || input.keepTransition {
		saved, err := loadSettings(db.WithContext(ctx))
		if err != nil {
			return Settings{}, err
		}
		if input.keepResponder {
			input.ResponderPort = saved.ResponderPort
		}
		if input.keepTransition {
			input.TransitionPort = saved.TransitionPort
		}
	}
	port := input.ResponderPort
	if port == 0 {
		port = DefaultResponderPort
	}
	if port < 1 || port > 65535 || port == Port {
		return Settings{}, invalid("responder_port: 1 to 65535, not %d (the network port); 0 for %d", Port, DefaultResponderPort)
	}
	var savedPort *int
	if port != DefaultResponderPort {
		savedPort = &port
	}
	transition := input.TransitionPort
	if transition == 0 {
		transition = DefaultTransitionPort
	}
	if transition < minLegacyListenPort || transition > maxLegacyListenPort || transition == Port {
		return Settings{}, invalid("transition_port: %d to %d, not %d (the network port); 0 for %d", minLegacyListenPort, maxLegacyListenPort, Port, DefaultTransitionPort)
	}
	if transition == port {
		return Settings{}, invalid("transition_port: not %d (the responder port)", port)
	}
	var savedTransition *int
	if transition != DefaultTransitionPort {
		savedTransition = &transition
	}
	var answer Settings
	err = change(ctx, db, func(tx *gorm.DB) error {
		if err := lockAddressPlan(tx); err != nil {
			return err
		}
		var preferred *uint
		if code := strings.TrimSpace(input.PreferredRegion); code != "" {
			id, err := regionIDOfCode(tx, code)
			if errors.Is(err, ErrNotFound) {
				return invalid("preferred_region: a region code, or empty for none")
			}
			if err != nil {
				return err
			}
			preferred = &id
		}
		current, err := loadSettings(tx)
		if err != nil {
			return err
		}
		if supernet.String() != current.HostGroupSupernet || input.HostGroupPrefix != current.HostGroupPrefix {
			var groups int64
			if err := tx.Model(&model.MeshHostGroup{}).Count(&groups).Error; err != nil {
				return err
			}
			if groups > 0 {
				return conflict("the host group supernet and segment length change only while no host group exists")
			}
		}
		var regions []model.MeshRegion
		if err := tx.Find(&regions).Error; err != nil {
			return err
		}
		for _, region := range regions {
			prefix, err := netip.ParsePrefix(region.CIDR)
			if err != nil {
				continue
			}
			if prefix.Overlaps(supernet) {
				return conflict("host_group_supernet: overlaps region %q (%s)", region.Code, region.CIDR)
			}
			for _, raw := range reserved {
				if prefix.Overlaps(netip.MustParsePrefix(raw)) {
					return conflict("reserved_ranges: %s overlaps region %q (%s)", raw, region.Code, region.CIDR)
				}
				if bits := netip.MustParsePrefix(raw).Bits(); bits != prefix.Bits() {
					return conflict("reserved_ranges: %s has /%d; the regions have /%d", raw, bits, prefix.Bits())
				}
			}
		}
		if err := checkFullNodeSubnets(tx, "host_group_supernet", supernet); err != nil {
			return err
		}
		if err := checkBridgeRoutes(tx, "host_group_supernet", supernet); err != nil {
			return err
		}
		if err := checkLegacyOverlap(tx, "host_group_supernet", supernet); err != nil {
			return err
		}
		var listening int64
		if err := tx.Model(&model.MeshLegacyNetwork{}).Where("listen_port = ?", port).Count(&listening).Error; err != nil {
			return err
		}
		if listening > 0 {
			return conflict("responder_port: a legacy network listens on %d", port)
		}
		if transition != current.TransitionPort {
			if err := checkTransitionPortOnNodes(tx, transition); err != nil {
				return err
			}
		}
		if err := tx.Model(&model.MeshLegacyNetwork{}).Where("listen_port = ?", transition).Count(&listening).Error; err != nil {
			return err
		}
		if listening > 0 {
			return conflict("transition_port: a legacy network listens on %d", transition)
		}
		for _, raw := range reserved {
			if err := checkFullNodeSubnets(tx, "reserved_ranges", netip.MustParsePrefix(raw)); err != nil {
				return err
			}
		}
		row := model.MeshSettings{ID: settingsID, NameSuffix: suffix, HostGroupSupernet: supernet.String(), HostGroupPrefix: input.HostGroupPrefix, ReservedRanges: strings.Join(reserved, ","), PreferredRegionID: preferred, ResponderPort: savedPort, TransitionPort: savedTransition, UpdatedAt: now}
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "id"}},
			DoUpdates: clause.AssignmentColumns([]string{"name_suffix", "host_group_supernet", "host_group_prefix", "reserved_ranges", "preferred_region_id", "responder_port", "transition_port", "updated_at"}),
		}).Create(&row).Error; err != nil {
			return err
		}
		answer, err = loadSettings(tx)
		return err
	})
	return answer, err
}

// regionIDOfCode answers the id of the region of code, ErrNotFound when
// there is none. It does not lock the region: a region deleted meanwhile
// leaves a preferred id that counts as none.
func regionIDOfCode(tx *gorm.DB, code string) (uint, error) {
	var ids []uint
	if err := tx.Model(&model.MeshRegion{}).Where("code = ?", code).Limit(1).Pluck("id", &ids).Error; err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, fmt.Errorf("%w: region %q", ErrNotFound, code)
	}
	return ids[0], nil
}

// checkOutsideSettings refuses a region range that overlaps the host group
// supernet or a reserved range, or whose prefix length is not the reserved
// ranges'.
func checkOutsideSettings(tx *gorm.DB, prefix netip.Prefix) error {
	settings, err := loadSettings(tx)
	if err != nil {
		return err
	}
	if supernet, err := netip.ParsePrefix(settings.HostGroupSupernet); err == nil && supernet.Overlaps(prefix) {
		return conflict("the range overlaps the host group supernet %s", settings.HostGroupSupernet)
	}
	for _, raw := range settings.ReservedRanges {
		reserved, err := netip.ParsePrefix(raw)
		if err != nil {
			continue
		}
		if reserved.Overlaps(prefix) {
			return conflict("the range overlaps the reserved range %s", raw)
		}
		if reserved.Bits() != prefix.Bits() {
			return conflict("every region has the prefix length of the reserved ranges: /%d like %s", reserved.Bits(), raw)
		}
	}
	return nil
}
