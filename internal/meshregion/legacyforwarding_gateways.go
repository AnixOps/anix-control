package meshregion

import (
	"cmp"
	"encoding/json"
	"net/netip"
	"slices"

	"github.com/AnixOps/anix-control/v5/internal/model"
)

type legacyForwardingGatewayKind string

const (
	legacyGatewayRemoteRegion legacyForwardingGatewayKind = "remote_region"
	legacyGatewayHostGroup    legacyForwardingGatewayKind = "host_group"
	zeroGatewayKey                                        = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
)

type legacyForwardingGateway struct {
	Kind legacyForwardingGatewayKind `json:"kind"`
	ID   string                      `json:"id"`
	CIDR netip.Prefix                `json:"cidr"`
	Key  string                      `json:"key"`
}

type legacyRemoteGroupCarrier struct {
	groupID  uint
	regionID uint
	prefix   netip.Prefix
	nodeRef  string
}

// addLegacyForwardingGateways uses the same configuration snapshot as the
// completed pair binding. homeMembers are the admitted native members of
// that pair's home region, with keys from the registry. Route reports can
// restrict runtime readiness, but cannot add a key, prefix, or gateway here.
func addLegacyForwardingGateways(binding legacyForwardingBinding, authority legacyForwardingRouteAuthority, homeMembers []model.MeshMember, admittedKeys []string, remoteGroupCarriers []legacyRemoteGroupCarrier) (legacyForwardingBinding, error) {
	if len(binding.plan.Pairs) != len(binding.pairs) {
		return legacyForwardingBinding{}, invalid("legacy forwarding: missing pair binding")
	}
	if len(binding.pairs) == 0 {
		return binding, nil
	}
	home := binding.pairs[0].managedID
	keys := make(map[string]string)
	owners := make(map[string]string)
	for _, member := range homeMembers {
		if member.RegionID != home || member.NodeRef == "" || member.StaticKey == nil {
			continue
		}
		key, valid := staticKey(*member.StaticKey)
		if !valid || key == zeroGatewayKey || !slices.Contains(admittedKeys, key) {
			continue
		}
		if existing, duplicate := owners[key]; duplicate && existing != member.NodeRef {
			return legacyForwardingBinding{}, invalid("legacy forwarding: gateway key belongs to more than one member")
		}
		if existing, duplicate := keys[member.NodeRef]; duplicate && existing != key {
			return legacyForwardingBinding{}, invalid("legacy forwarding: member has more than one gateway key")
		}
		keys[member.NodeRef], owners[key] = key, member.NodeRef
	}
	var borders []string
	borderKeys := make(map[string]string)
	for _, member := range homeMembers {
		if key := keys[member.NodeRef]; key != "" && member.RegionID == home && member.Home && member.Boundary {
			borders = append(borders, key)
			borderKeys[member.NodeRef] = key
		}
	}
	slices.Sort(borders)
	borders = slices.Compact(borders)
	remoteGroups := make(map[netip.Prefix][]string)
	for _, carrier := range remoteGroupCarriers {
		group, exists := authority.hostGroups[carrier.prefix]
		key := borderKeys[carrier.nodeRef]
		if !exists || group.id != carrier.groupID || group.region.id != carrier.regionID || group.region.id == home || key == "" {
			continue
		}
		if !slices.Contains(remoteGroups[carrier.prefix], key) {
			remoteGroups[carrier.prefix] = append(remoteGroups[carrier.prefix], key)
		}
	}
	binding.plan.Pairs = slices.Clone(binding.plan.Pairs)
	binding.pairs = slices.Clone(binding.pairs)
	total := 0
	for index := range binding.plan.Pairs {
		pair := &binding.plan.Pairs[index]
		identity := &binding.pairs[index]
		if home != identity.managedID || pair.BridgeID != legacyForwardingID("bridge", identity.bridgeID) ||
			pair.Managed.ID != legacyForwardingID("region", home) || pair.Managed.Tag != identity.managedTag ||
			pair.Legacy.ID != legacyForwardingID("legacy", identity.legacyID) || pair.Legacy.Tag != identity.legacyTag ||
			pair.Digest != identity.digest || pair.Digest != legacyForwardingDigest(*pair) {
			return legacyForwardingBinding{}, invalid("legacy forwarding: stale gateway pair binding")
		}
		gateways := make([]legacyForwardingGateway, 0)
		appendGateway := func(gateway legacyForwardingGateway) error {
			if total+len(gateways) >= maxLegacyForwardingRows {
				return invalid("legacy forwarding: too many managed gateway rows")
			}
			gateways = append(gateways, gateway)
			return nil
		}
		for prefix, region := range authority.regions {
			if region.id == home || !slices.Contains(pair.ToLegacy, legacyForwardingPrefix{Class: legacyForwardingRegion, CIDR: prefix}) {
				continue
			}
			for _, key := range borders {
				if err := appendGateway(legacyForwardingGateway{legacyGatewayRemoteRegion, legacyForwardingID("region", region.id), prefix, key}); err != nil {
					return legacyForwardingBinding{}, err
				}
			}
		}
		for prefix, group := range authority.hostGroups {
			if !slices.ContainsFunc(pair.ToLegacy, func(row legacyForwardingPrefix) bool {
				return row.Class == legacyForwardingHostGroup && row.CIDR.Bits() <= prefix.Bits() && row.CIDR.Contains(prefix.Addr())
			}) {
				continue
			}
			var candidates []string
			if group.region.id == home {
				candidates = []string{keys[group.gateway], keys[group.standby]}
			} else if slices.ContainsFunc(pair.ToLegacy, func(row legacyForwardingPrefix) bool {
				return row.Class == legacyForwardingRegion && authority.regions[row.CIDR].id == group.region.id
			}) {
				candidates = remoteGroups[prefix]
			}
			for _, key := range candidates {
				if key != "" {
					if err := appendGateway(legacyForwardingGateway{legacyGatewayHostGroup, legacyForwardingID("group", group.id), prefix, key}); err != nil {
						return legacyForwardingBinding{}, err
					}
				}
			}
		}
		slices.SortFunc(gateways, func(a, b legacyForwardingGateway) int {
			return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.ID, b.ID),
				cmp.Compare(a.CIDR.String(), b.CIDR.String()), cmp.Compare(a.Key, b.Key))
		})
		pair.ManagedGateways = gateways
		total += len(pair.ManagedGateways)
		pair.Digest = legacyForwardingDigest(*pair)
		identity.digest = pair.Digest
	}
	encoded, err := json.Marshal(binding.plan)
	if err != nil {
		return legacyForwardingBinding{}, err
	}
	if len(encoded) > maxLegacyForwardingBytes {
		return legacyForwardingBinding{}, invalid("legacy forwarding: plan exceeds wire size")
	}
	return binding, nil
}
