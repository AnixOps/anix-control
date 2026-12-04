package meshregion

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/AnixOps/anix-control/v5/internal/model"
)

const (
	legacyForwardingVersion    = 1
	legacyForwardingDigestName = "mesh_legacy_forwarding_v1"
	maxLegacyForwardingPairs   = 32
	maxLegacyForwardingRows    = 256
	maxLegacyForwardingBytes   = 64 * 1024
)

type legacyForwardingClass string

const (
	legacyForwardingVirtual   legacyForwardingClass = "legacy_virtual"
	legacyForwardingSubnet    legacyForwardingClass = "legacy_subnet"
	legacyForwardingRegion    legacyForwardingClass = "region"
	legacyForwardingHostGroup legacyForwardingClass = "host_group_supernet"
)

type legacyForwardingPlan struct {
	Version int                    `json:"version"`
	Pairs   []legacyForwardingPair `json:"pairs"`
}

type legacyForwardingPair struct {
	BridgeID        string                    `json:"bridge_id"`
	Managed         legacyForwardingEndpoint  `json:"managed"`
	Legacy          legacyForwardingEndpoint  `json:"legacy"`
	ToManaged       []legacyForwardingPrefix  `json:"to_managed"`
	ToLegacy        []legacyForwardingPrefix  `json:"to_legacy"`
	ManagedGateways []legacyForwardingGateway `json:"managed_gateways,omitempty"`
	Digest          string                    `json:"digest"`
}

type legacyForwardingEndpoint struct {
	ID  string `json:"id"`
	Tag string `json:"tag"`
}

type legacyForwardingPrefix struct {
	Class legacyForwardingClass `json:"class"`
	CIDR  netip.Prefix          `json:"cidr"`
}

type legacyForwardingHome struct {
	id            uint
	code          string
	virtual       []netip.Prefix
	remoteRegions []netip.Prefix
	hostGroups    []netip.Prefix
}

type legacyForwardingSource struct {
	bridgeID uint
	legacyID uint
	code     string
	virtual  []netip.Prefix
	subnets  []netip.Prefix
}

// legacyForwardingForHome compiles a candidate from the authenticated node's
// assigned bridge deliveries and the same region/settings snapshot as its
// network items. Publication and capability negotiation are separate.
func legacyForwardingForHome(nodeRef string, member model.MeshMember, regions []model.MeshRegion, settings Settings, deliveries []legacyDelivery) (legacyForwardingPlan, error) {
	var home legacyForwardingHome
	if nodeRef == "" || !member.Home || member.NodeRef != nodeRef {
		return compileLegacyForwarding(home, nil)
	}
	homeIndex := slices.IndexFunc(regions, func(region model.MeshRegion) bool { return region.Enabled && region.ID == member.RegionID })
	if homeIndex < 0 {
		return compileLegacyForwarding(home, nil)
	}
	var sources []legacyForwardingSource
	for _, delivery := range deliveries {
		if delivery.nodeRef != nodeRef || delivery.bridgeID == 0 || !delivery.forwards || delivery.network.DecommissionState != "" {
			continue
		}
		virtual, err := parseRange("legacy forwarding network", delivery.network.CIDR)
		if err != nil {
			return legacyForwardingPlan{}, err
		}
		source := legacyForwardingSource{
			bridgeID: delivery.bridgeID, legacyID: delivery.network.ID, code: delivery.network.Code,
			virtual: []netip.Prefix{virtual},
		}
		for _, raw := range splitSubnets(delivery.network.Subnets) {
			prefix, err := parseRange("legacy forwarding subnet", raw)
			if err != nil {
				return legacyForwardingPlan{}, err
			}
			source.subnets = append(source.subnets, prefix)
		}
		sources = append(sources, source)
	}
	if len(sources) == 0 {
		return compileLegacyForwarding(home, nil)
	}
	for _, region := range regions {
		if !region.Enabled {
			continue
		}
		prefix, err := parseRange("legacy forwarding region", region.CIDR)
		if err != nil {
			return legacyForwardingPlan{}, err
		}
		if region.ID == member.RegionID {
			home.id, home.code, home.virtual = region.ID, region.Code, []netip.Prefix{prefix}
		} else {
			home.remoteRegions = append(home.remoteRegions, prefix)
		}
	}
	hostGroups, err := parseRange("legacy forwarding host-group supernet", settings.HostGroupSupernet)
	if err != nil {
		return legacyForwardingPlan{}, err
	}
	home.hostGroups = []netip.Prefix{hostGroups}
	return compileLegacyForwarding(home, sources)
}

// compileLegacyForwarding serializes typed range sources. It also accepts
// canonical IPv6 for the shared wire, while Control's current model supplies
// IPv4 only. The receiver still checks the exact delivered network items.
func compileLegacyForwarding(home legacyForwardingHome, sources []legacyForwardingSource) (legacyForwardingPlan, error) {
	if len(sources) == 0 {
		return legacyForwardingPlan{Version: legacyForwardingVersion, Pairs: []legacyForwardingPair{}}, nil
	}
	if len(sources) > maxLegacyForwardingPairs || home.id == 0 || !codePattern.MatchString(home.code) || isReservedLocalCode(home.code) {
		return legacyForwardingPlan{}, invalid("legacy forwarding: invalid home or too many pairs")
	}
	plan := legacyForwardingPlan{Version: legacyForwardingVersion, Pairs: make([]legacyForwardingPair, 0, len(sources))}
	total := len(sources) * (len(home.virtual) + len(home.remoteRegions) + len(home.hostGroups))
	for _, source := range sources {
		total += len(source.virtual) + len(source.subnets)
	}
	if total > maxLegacyForwardingRows {
		return legacyForwardingPlan{}, invalid("legacy forwarding: too many prefix rows")
	}
	managed := legacyForwardingEndpoint{ID: legacyForwardingID("region", home.id), Tag: "mesh-" + home.code}
	toLegacy := appendForwardingRows(nil, legacyForwardingRegion, home.virtual)
	toLegacy = appendForwardingRows(toLegacy, legacyForwardingRegion, home.remoteRegions)
	toLegacy = appendForwardingRows(toLegacy, legacyForwardingHostGroup, home.hostGroups)
	if err := sortLegacyForwardingRows(toLegacy); err != nil {
		return legacyForwardingPlan{}, err
	}
	ordered := slices.Clone(sources)
	slices.SortFunc(ordered, func(a, b legacyForwardingSource) int { return cmp.Compare(a.legacyID, b.legacyID) })
	bridges := make(map[uint]bool, len(sources))
	legacyIDs := make(map[uint]bool, len(sources))
	tags := map[string]bool{managed.Tag: true}
	var legacyPrefixes []legacyForwardingPrefix
	for _, source := range ordered {
		legacy := legacyForwardingEndpoint{ID: legacyForwardingID("legacy", source.legacyID), Tag: "mesh-" + source.code}
		if source.bridgeID == 0 || source.legacyID == 0 || !codePattern.MatchString(source.code) || isReservedLocalCode(source.code) ||
			bridges[source.bridgeID] || legacyIDs[source.legacyID] || tags[legacy.Tag] {
			return legacyForwardingPlan{}, invalid("legacy forwarding: invalid or repeated bridge or endpoint")
		}
		bridges[source.bridgeID], legacyIDs[source.legacyID], tags[legacy.Tag] = true, true, true
		toManaged := appendForwardingRows(nil, legacyForwardingVirtual, source.virtual)
		toManaged = appendForwardingRows(toManaged, legacyForwardingSubnet, source.subnets)
		if err := sortLegacyForwardingRows(toManaged); err != nil {
			return legacyForwardingPlan{}, err
		}
		if !validLegacyForwardingFamilies(home, source, toLegacy, toManaged) {
			return legacyForwardingPlan{}, invalid("legacy forwarding: each granted family needs both virtual prefixes")
		}
		for _, row := range toManaged {
			if forwardingOverlaps(toLegacy, row.CIDR) || forwardingOverlaps(legacyPrefixes, row.CIDR) {
				return legacyForwardingPlan{}, invalid("legacy forwarding: overlapping prefixes across networks")
			}
		}
		legacyPrefixes = append(legacyPrefixes, toManaged...)
		pair := legacyForwardingPair{
			BridgeID: legacyForwardingID("bridge", source.bridgeID), Managed: managed, Legacy: legacy,
			ToManaged: toManaged, ToLegacy: slices.Clone(toLegacy),
		}
		pair.Digest = legacyForwardingDigest(pair)
		plan.Pairs = append(plan.Pairs, pair)
	}
	encoded, err := json.Marshal(plan)
	if err != nil {
		return legacyForwardingPlan{}, err
	}
	if len(encoded) > maxLegacyForwardingBytes {
		return legacyForwardingPlan{}, invalid("legacy forwarding: section exceeds 64 KiB")
	}
	return plan, nil
}

func legacyForwardingID(kind string, id uint) string {
	return kind + "-" + strconv.FormatUint(uint64(id), 10)
}

func appendForwardingRows(rows []legacyForwardingPrefix, class legacyForwardingClass, prefixes []netip.Prefix) []legacyForwardingPrefix {
	for _, prefix := range prefixes {
		rows = append(rows, legacyForwardingPrefix{Class: class, CIDR: prefix})
	}
	return rows
}

func sortLegacyForwardingRows(rows []legacyForwardingPrefix) error {
	for i, row := range rows {
		prefix := row.CIDR
		private := isPrivate(prefix) || (prefix.Bits() >= privateRangeV6.Bits() && privateRangeV6.Contains(prefix.Addr()))
		if !private || prefix != prefix.Masked() || forwardingOverlaps(rows[:i], prefix) {
			return invalid("legacy forwarding: prefixes must be disjoint canonical intranet CIDRs")
		}
	}
	slices.SortFunc(rows, func(a, b legacyForwardingPrefix) int {
		return cmp.Or(cmp.Compare(a.Class, b.Class), cmp.Compare(a.CIDR.String(), b.CIDR.String()))
	})
	return nil
}

func forwardingOverlaps(rows []legacyForwardingPrefix, prefix netip.Prefix) bool {
	return slices.ContainsFunc(rows, func(row legacyForwardingPrefix) bool { return row.CIDR.Overlaps(prefix) })
}

func validLegacyForwardingFamilies(home legacyForwardingHome, source legacyForwardingSource, toLegacy, toManaged []legacyForwardingPrefix) bool {
	count := func(prefixes []netip.Prefix, ipv4 bool) int {
		total := 0
		for _, prefix := range prefixes {
			if prefix.Addr().Is4() == ipv4 {
				total++
			}
		}
		return total
	}
	hasIPv6 := func(row legacyForwardingPrefix) bool { return row.CIDR.Addr().Is6() }
	if count(home.virtual, true) != 1 || count(source.virtual, true) != 1 || count(home.hostGroups, true) > 1 || count(home.hostGroups, false) > 1 {
		return false
	}
	return (!slices.ContainsFunc(toLegacy, hasIPv6) && !slices.ContainsFunc(toManaged, hasIPv6)) ||
		(count(home.virtual, false) == 1 && count(source.virtual, false) == 1)
}

// The rows have already been validated and sorted in canonical wire order.
func legacyForwardingDigest(pair legacyForwardingPair) string {
	var record strings.Builder
	_, _ = record.WriteString(legacyForwardingDigestName + "\npair\t" + strings.Join([]string{
		pair.BridgeID, pair.Managed.ID, pair.Managed.Tag, pair.Legacy.ID, pair.Legacy.Tag,
	}, "\t") + "\n")
	for _, direction := range []struct {
		name string
		rows []legacyForwardingPrefix
	}{{"to_managed", pair.ToManaged}, {"to_legacy", pair.ToLegacy}} {
		for _, row := range direction.rows {
			_, _ = record.WriteString(direction.name + "\t" + string(row.Class) + "\t" + row.CIDR.String() + "\n")
		}
	}
	for _, gateway := range pair.ManagedGateways {
		_, _ = record.WriteString("managed_gateway\t" + strings.Join([]string{
			string(gateway.Kind), gateway.ID, gateway.CIDR.String(), gateway.Key,
		}, "\t") + "\n")
	}
	digest := sha256.Sum256([]byte(record.String()))
	return hex.EncodeToString(digest[:])
}
