package meshregion

import (
	"encoding/json"
	"maps"

	"github.com/AnixOps/anix-control/sdk/agentcontrol"
	"github.com/AnixOps/anix-control/v5/internal/model"
)

// legacyForwardingAssemblySource describes one committed mesh read. Members
// includes the delivered node, the home network's registered members and the
// current home rows of allocated group gateways and standbys. The caller must
// build the ordinary destination member from the same snapshot.
type legacyForwardingAssemblySource struct {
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
	member  json.RawMessage
	binding legacyForwardingBinding
}

// assembleLegacyForwardingMember prepares an inactive candidate from an
// ordinary finalized mesh member. It performs no publication or capability
// negotiation. A held member or a member without an eligible pair yields no
// candidate. Authoritative cross-region host-group exports are unavailable.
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
	assembled := maps.Clone(member)
	assembled["legacy_forwarding"] = binding.plan
	encoded, err := json.Marshal(assembled)
	if err != nil {
		return nil, err
	}
	return &legacyForwardingAssembly{member: encoded, binding: binding}, nil
}
