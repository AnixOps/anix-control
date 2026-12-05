package meshregion

import (
	"cmp"
	"net/netip"
	"slices"

	"github.com/AnixOps/anix-control/sdk/agentcontrol"
	"github.com/AnixOps/anix-control/v5/internal/model"
)

// legacyForwardingBinding binds the declared scope to items of one desired
// document. It carries no claim about current interfaces or reachability.
// The document's existing revision/hash identifies the accepted replacement.
type legacyForwardingBinding struct {
	node  agentcontrol.AgentNode
	plan  legacyForwardingPlan
	pairs []legacyForwardingPairBinding
}

type legacyForwardingPairBinding struct {
	bridgeID       uint
	managedID      uint
	legacyID       uint
	managedTag     string
	legacyTag      string
	managedAddress netip.Prefix
	legacyAddress  netip.Prefix
	digest         string
}

type legacyForwardingNetworkIdentity struct {
	kind    string
	name    string
	secret  string
	secure  bool
	cipher  string
	address string
	cidr    string
}

// bindLegacyForwardingForHome takes the same authoritative rows used to
// generate networks and the final flat items of that document. It validates
// the candidate only; a failed bind must never omit the ordinary items.
func bindLegacyForwardingForHome(node agentcontrol.AgentNode, member model.MeshMember, regions []model.MeshRegion, settings Settings, deliveries []legacyDelivery, networks []map[string]any) (legacyForwardingBinding, error) {
	if node.ID == 0 || (node.Kind != agentcontrol.NodeKindProxy && node.Kind != agentcontrol.NodeKindForward) {
		return legacyForwardingBinding{}, invalid("legacy forwarding: missing Control node identity")
	}
	plan, err := legacyForwardingForHome(node.String(), member, regions, settings, deliveries)
	if err != nil {
		return legacyForwardingBinding{}, err
	}
	binding := legacyForwardingBinding{node: node, plan: plan}
	if len(plan.Pairs) == 0 {
		return binding, nil
	}
	byID := make(map[string]map[string]any, len(networks))
	for _, item := range networks {
		id, ok := item["id"].(string)
		if !ok || id == "" || byID[id] != nil {
			return legacyForwardingBinding{}, invalid("legacy forwarding: missing or ambiguous final network id")
		}
		byID[id] = item
	}
	index := slices.IndexFunc(regions, func(region model.MeshRegion) bool {
		return region.Enabled && region.ID == member.RegionID
	})
	if index < 0 {
		return legacyForwardingBinding{}, invalid("legacy forwarding: missing current home region")
	}
	home := regions[index]
	managed, err := bindLegacyForwardingNetwork(byID[home.Code], legacyForwardingNetworkIdentity{
		kind: KindManaged, name: "mesh-" + home.Code, secret: regionSecretReference(home), secure: true, cipher: networkCipher,
		address: member.Address, cidr: home.CIDR,
	})
	if err != nil {
		return legacyForwardingBinding{}, err
	}
	keys, _ := byID[home.Code]["native_keys"].([]string)
	registered, validKey := "", false
	if member.StaticKey != nil {
		registered, validKey = staticKey(*member.StaticKey)
	}
	if !validKey || !slices.Contains(keys, registered) {
		return legacyForwardingBinding{}, invalid("legacy forwarding: final managed network lacks admission for this node")
	}
	byBridge := make(map[string]legacyDelivery, len(deliveries))
	for _, delivery := range deliveries {
		if delivery.nodeRef == node.String() && delivery.forwards && delivery.bridgeID != 0 && delivery.network.DecommissionState == "" {
			byBridge[legacyForwardingID("bridge", delivery.bridgeID)] = delivery
		}
	}
	for _, pair := range plan.Pairs {
		delivery, ok := byBridge[pair.BridgeID]
		if !ok || pair.Managed.ID != legacyForwardingID("region", home.ID) || pair.Managed.Tag != "mesh-"+home.Code ||
			pair.Legacy.ID != legacyForwardingID("legacy", delivery.network.ID) || pair.Legacy.Tag != "mesh-"+delivery.network.Code {
			return legacyForwardingBinding{}, invalid("legacy forwarding: pair does not match its Control assignment")
		}
		legacy, err := bindLegacyForwardingNetwork(byID[delivery.network.Code], legacyForwardingNetworkIdentity{
			kind: KindLegacy, name: delivery.network.Name, secret: legacySecretReference(delivery.network),
			secure: delivery.network.SecureMode, cipher: delivery.network.Cipher, address: delivery.address, cidr: delivery.network.CIDR,
		})
		if err != nil {
			return legacyForwardingBinding{}, err
		}
		binding.pairs = append(binding.pairs, legacyForwardingPairBinding{
			bridgeID: delivery.bridgeID, managedID: home.ID, legacyID: delivery.network.ID,
			managedTag: pair.Managed.Tag, legacyTag: pair.Legacy.Tag,
			managedAddress: managed, legacyAddress: legacy, digest: pair.Digest,
		})
	}
	return binding, nil
}

func bindLegacyForwardingNetwork(item map[string]any, identity legacyForwardingNetworkIdentity) (netip.Prefix, error) {
	address, err := netip.ParseAddr(identity.address)
	if err != nil {
		return netip.Prefix{}, invalid("legacy forwarding: invalid assigned address")
	}
	rangePrefix, err := parseRange("legacy forwarding network", identity.cidr)
	if err != nil {
		return netip.Prefix{}, err
	}
	expected := netip.PrefixFrom(address, rangePrefix.Bits())
	if !rangePrefix.Contains(address) || item["kind"] != identity.kind || item["role"] != "full" || item["address"] != expected.String() ||
		item["name"] != identity.name || item["secret"] != identity.secret || item["secure_mode"] != identity.secure || item["cipher"] != identity.cipher {
		return netip.Prefix{}, invalid("legacy forwarding: final network does not match the assignment")
	}
	return expected, nil
}

// This lookup defines which remote region ranges and host-group segments are
// actually registered. The supernet remains an authorization ceiling only.
// Use the exact allocated keys, together with an independently verified
// runtime route owner. A report or a route under the supernet is insufficient.
type legacyForwardingRouteAuthority struct {
	regions    map[netip.Prefix]legacyForwardingRegionScope
	hostGroups map[netip.Prefix]legacyForwardingHostGroupScope
}

type legacyForwardingRegionScope struct {
	id  uint
	tag string
}

type legacyForwardingHostGroupScope struct {
	id      uint
	region  legacyForwardingRegionScope
	gateway string
	standby string
}

// legacyForwardingAuthorityForSnapshot uses actual allocation and regional
// membership rows. Homes must be the current rows of the group gateways and
// standbys, from the same snapshot. Instance IDs and readiness are resolved
// later on the specific routes; they do not establish Control authority.
func legacyForwardingAuthorityForSnapshot(regions []model.MeshRegion, settings Settings, groups []model.MeshHostGroup, homes []model.MeshMember) (legacyForwardingRouteAuthority, error) {
	authority := legacyForwardingRouteAuthority{
		regions: make(map[netip.Prefix]legacyForwardingRegionScope), hostGroups: make(map[netip.Prefix]legacyForwardingHostGroupScope),
	}
	regionIDs := make(map[uint]legacyForwardingRegionScope)
	regionTags := make(map[string]bool)
	for _, region := range regions {
		if !region.Enabled {
			continue
		}
		prefix, err := parseRange("legacy forwarding region", region.CIDR)
		if err != nil {
			return legacyForwardingRouteAuthority{}, err
		}
		tag := "mesh-" + region.Code
		if !isPrivate(prefix) || region.ID == 0 || !codePattern.MatchString(region.Code) || isReservedLocalCode(region.Code) ||
			regionIDs[region.ID].id != 0 || regionTags[tag] || authority.regions[prefix].id != 0 {
			return legacyForwardingRouteAuthority{}, invalid("legacy forwarding: invalid or ambiguous enabled region")
		}
		scope := legacyForwardingRegionScope{id: region.ID, tag: tag}
		regionIDs[region.ID], regionTags[tag], authority.regions[prefix] = scope, true, scope
	}
	supernet, err := parseRange("legacy forwarding host-group supernet", settings.HostGroupSupernet)
	if err != nil {
		return legacyForwardingRouteAuthority{}, err
	}
	if !isPrivate(supernet) || settings.HostGroupPrefix < supernet.Bits() || settings.HostGroupPrefix > 30 ||
		settings.HostGroupPrefix-supernet.Bits() > 16 {
		return legacyForwardingRouteAuthority{}, invalid("legacy forwarding: invalid host-group address plan")
	}
	for prefix := range authority.regions {
		if prefix.Overlaps(supernet) {
			return legacyForwardingRouteAuthority{}, invalid("legacy forwarding: host-group supernet overlaps an enabled region")
		}
	}
	homeRegion := make(map[string]uint, len(homes))
	for _, row := range homes {
		if !row.Home {
			continue
		}
		if _, duplicate := homeRegion[row.NodeRef]; duplicate {
			return legacyForwardingRouteAuthority{}, invalid("legacy forwarding: ambiguous host-group gateway home")
		}
		homeRegion[row.NodeRef] = row.RegionID
	}
	groupIDs := make(map[uint]bool, len(groups))
	for _, group := range groups {
		region := regionIDs[homeRegion[group.GatewayRef]]
		if region.id == 0 {
			continue
		}
		segment, err := parseRange("legacy forwarding host-group segment", group.Segment)
		if err != nil {
			return legacyForwardingRouteAuthority{}, err
		}
		if group.ID == 0 || groupIDs[group.ID] || group.GatewayRef == "" || authority.hostGroups[segment].id != 0 ||
			segment.Bits() != settings.HostGroupPrefix || !supernet.Contains(segment.Addr()) {
			return legacyForwardingRouteAuthority{}, invalid("legacy forwarding: invalid or ambiguous allocated host-group segment")
		}
		scope := legacyForwardingHostGroupScope{id: group.ID, region: region, gateway: group.GatewayRef}
		if group.StandbyRef != nil && *group.StandbyRef != group.GatewayRef && homeRegion[*group.StandbyRef] == region.id {
			scope.standby = *group.StandbyRef
		}
		groupIDs[group.ID], authority.hostGroups[segment] = true, scope
	}
	if legacyForwardingScopeOverlaps(authority.regions) || legacyForwardingScopeOverlaps(authority.hostGroups) {
		return legacyForwardingRouteAuthority{}, invalid("legacy forwarding: authoritative route scopes overlap")
	}
	return authority, nil
}

func legacyForwardingScopeOverlaps[T any](byPrefix map[netip.Prefix]T) bool {
	prefixes := make([]netip.Prefix, 0, len(byPrefix))
	for prefix := range byPrefix {
		prefixes = append(prefixes, prefix)
	}
	slices.SortFunc(prefixes, func(a, b netip.Prefix) int {
		return cmp.Or(a.Addr().Compare(b.Addr()), cmp.Compare(a.Bits(), b.Bits()))
	})
	for i := 1; i < len(prefixes); i++ {
		if prefixes[i].Overlaps(prefixes[i-1]) {
			return true
		}
	}
	return false
}
