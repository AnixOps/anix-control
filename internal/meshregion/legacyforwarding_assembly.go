package meshregion

import (
	"encoding/json"
	"maps"
	"net/netip"
	"slices"

	"github.com/AnixOps/anix-control/sdk/agentcontrol"
	"github.com/AnixOps/anix-control/v5/internal/model"
)

// legacyForwardingAssemblySource describes one committed mesh read. Members
// includes the delivered node, the home network's registered members and the
// current home rows of allocated group gateways and standbys. The caller must
// build the ordinary destination member from the same snapshot.
type legacyForwardingAssemblySource struct {
	generation uint64
	regions    []model.MeshRegion
	settings   Settings
	deliveries []legacyDelivery
	members    []model.MeshMember
	hostGroups []model.MeshHostGroup
}

// legacyForwardingAssembly keeps the final mesh member bytes next to the pair
// bindings built from those bytes. Publication must still bind the complete
// configuration's existing revision and delivered wire hash.
type legacyForwardingAssembly struct {
	member     json.RawMessage
	binding    legacyForwardingBinding
	generation uint64
}

// assembleLegacyForwardingMember prepares an inactive candidate from an
// ordinary finalized mesh member. It performs no publication or capability
// negotiation. A held member or a member without an eligible pair yields no
// candidate. Authoritative cross-region host-group exports are unavailable.
// A publisher withdrawing an active plan must keep the retired migration
// advertisements out of the ordinary replacement as well.
func assembleLegacyForwardingMember(node agentcontrol.AgentNode, member map[string]any, source legacyForwardingAssemblySource) (*legacyForwardingAssembly, error) {
	if member == nil {
		return nil, nil
	}
	if _, hasForwarding := member["legacy_forwarding"]; hasForwarding {
		return nil, invalid("legacy forwarding: ordinary mesh member already contains a forwarding plan")
	}
	if value, exists := member["hold"]; exists {
		hold, ok := value.(bool)
		if !ok {
			return nil, invalid("legacy forwarding: invalid mesh hold")
		}
		if hold {
			return nil, nil
		}
	}
	networks, valid := member["networks"].([]map[string]any)
	if !valid {
		return nil, invalid("legacy forwarding: invalid finalized mesh networks")
	}
	if len(networks) == 0 {
		return nil, nil
	}

	nodeRef := node.String()
	var home *model.MeshMember
	for i := range source.members {
		row := &source.members[i]
		if row.Home && row.NodeRef == nodeRef {
			if home != nil {
				return nil, invalid("legacy forwarding: ambiguous delivered node home")
			}
			home = row
		}
	}
	if home == nil {
		return nil, nil
	}
	binding, err := bindLegacyForwardingForHome(node, *home, source.regions, source.settings, source.deliveries, networks)
	if err != nil || len(binding.pairs) == 0 {
		return nil, err
	}
	authority, err := legacyForwardingAuthorityForSnapshot(source.regions, source.settings, source.hostGroups, source.members)
	if err != nil {
		return nil, err
	}
	var admittedKeys []string
	for _, network := range networks {
		if id, ok := network["id"].(string); ok && "mesh-"+id == binding.pairs[0].managedTag {
			admittedKeys, _ = network["native_keys"].([]string)
			break
		}
	}
	binding, err = addLegacyForwardingGateways(binding, authority, source.members, admittedKeys, nil)
	if err != nil {
		return nil, err
	}
	ordinary, err := withoutLegacyForwardingAdvertisements(networks, binding.plan)
	if err != nil {
		return nil, err
	}
	assembled := maps.Clone(member)
	assembled["networks"] = ordinary
	assembled["legacy_forwarding"] = binding.plan
	encoded, err := json.Marshal(assembled)
	if err != nil {
		return nil, err
	}
	return &legacyForwardingAssembly{member: encoded, binding: binding, generation: source.generation}, nil
}

// withoutLegacyForwardingAdvertisements leaves migration prefixes to the
// forwarding driver. An ordinary route with broader or narrower scope would
// still advertise the overlapping destinations outside that policy.
func withoutLegacyForwardingAdvertisements(networks []map[string]any, plan legacyForwardingPlan) ([]map[string]any, error) {
	byNetwork := make(map[string]map[netip.Prefix]bool)
	for _, pair := range plan.Pairs {
		for _, side := range []struct {
			tag      string
			prefixes []legacyForwardingPrefix
		}{{pair.Managed.Tag, pair.ToManaged}, {pair.Legacy.Tag, pair.ToLegacy}} {
			if byNetwork[side.tag] == nil {
				byNetwork[side.tag] = make(map[netip.Prefix]bool)
			}
			for _, prefix := range side.prefixes {
				byNetwork[side.tag][prefix.CIDR] = true
			}
		}
	}

	filtered := slices.Clone(networks)
	for i, network := range networks {
		id, _ := network["id"].(string)
		remove := byNetwork["mesh-"+id]
		if len(remove) == 0 {
			continue
		}
		updated, err := stripLegacyForwardingAdvertisements(network, remove)
		if err != nil {
			return nil, err
		}
		filtered[i] = updated
	}
	return filtered, nil
}

func stripLegacyForwardingAdvertisements(network map[string]any, migration map[netip.Prefix]bool) (map[string]any, error) {
	value, exists := network["subnets"]
	if !exists {
		return network, nil
	}
	subnets, ok := value.(map[string]any)
	if !ok {
		return nil, invalid("legacy forwarding: invalid ordinary subnet section")
	}
	value, exists = subnets["advertise"]
	if !exists {
		return network, nil
	}
	advertised, ok := value.([]string)
	if !ok {
		return nil, invalid("legacy forwarding: invalid ordinary subnet advertisements")
	}

	remaining := make([]string, 0, len(advertised))
	for _, raw := range advertised {
		prefix, err := netip.ParsePrefix(raw)
		if err != nil || prefix != prefix.Masked() || prefix.String() != raw {
			return nil, invalid("legacy forwarding: invalid ordinary advertised prefix")
		}
		if migration[prefix] {
			continue
		}
		for managed := range migration {
			if prefix.Overlaps(managed) {
				return nil, invalid("legacy forwarding: ordinary advertisement overlaps a migration prefix")
			}
		}
		remaining = append(remaining, raw)
	}
	if len(remaining) == len(advertised) {
		return network, nil
	}
	updated := maps.Clone(network)
	subnets = maps.Clone(subnets)
	subnets["advertise"] = remaining
	updated["subnets"] = subnets
	return updated, nil
}
