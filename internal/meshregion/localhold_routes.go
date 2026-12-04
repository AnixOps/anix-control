package meshregion

import (
	"encoding/json"
	"maps"
	"net/netip"
	"slices"
)

type heldRouteNetwork struct {
	Kind    string `json:"kind"`
	ID      string `json:"id"`
	Address string `json:"address"`
	Subnets struct {
		Advertise []string `json:"advertise"`
	} `json:"subnets"`
}

// stripHistoricalHeldMigration uses only the stored document. Before separate
// migration grants, nonempty advertisements on a legacy item contained every
// enabled region and the host-group aggregate. Only the managed home item got
// reciprocal migration advertisements. Other members' routes are independent.
func stripHistoricalHeldMigration(member map[string]json.RawMessage) (bool, error) {
	networks, present := member["networks"]
	if !present {
		return false, nil
	}
	var items []json.RawMessage
	if err := json.Unmarshal(networks, &items); err != nil {
		return false, invalid("invalid stored mesh networks")
	}
	var managed, bridging []int
	shape := make([]heldRouteNetwork, len(items))
	var shared map[netip.Prefix]bool
	for i, item := range items {
		if err := json.Unmarshal(item, &shape[i]); err != nil {
			return false, invalid("invalid stored mesh network")
		}
		advertise := shape[i].Subnets.Advertise
		switch shape[i].Kind {
		case KindManaged:
			managed = append(managed, i)
		case KindLegacy:
			if len(advertise) == 0 {
				continue
			}
			regions, err := historicalHeldPrefixSet(advertise)
			if err != nil || shared != nil && !maps.Equal(shared, regions) {
				return false, invalid("ambiguous historical migration advertisements")
			}
			shared = regions
			bridging = append(bridging, i)
		default:
			if len(advertise) != 0 {
				return false, invalid("unknown stored mesh network kind with advertisements")
			}
		}
	}
	if shared == nil {
		return false, nil
	}
	if len(shared) < 2 || legacyForwardingScopeOverlaps(shared) {
		return false, invalid("stored migration ranges do not establish distinct regions and aggregate")
	}
	for prefix := range shared {
		if !isPrivate(prefix) {
			return false, invalid("stored migration region or aggregate is outside the private ranges")
		}
	}

	var region struct {
		Current   string          `json:"current"`
		Responder json.RawMessage `json:"responder"`
	}
	if err := json.Unmarshal(member["region"], &region); err != nil || region.Current == "" {
		return false, invalid("missing stored migration home or boundary provenance")
	}
	boundary := len(region.Responder) != 0 && string(region.Responder) != "null"
	if boundary {
		var responder struct {
			Listen []string `json:"listen"`
		}
		if err := json.Unmarshal(region.Responder, &responder); err != nil || len(responder.Listen) == 0 {
			return false, invalid("invalid stored migration boundary responder")
		}
	}

	home := -1
	var homeRange netip.Prefix
	seenRanges := make(map[netip.Prefix]bool, len(managed))
	seenIDs := make(map[string]bool, len(managed))
	var enabled map[netip.Prefix]bool
	for _, i := range managed {
		item := shape[i]
		address, err := netip.ParsePrefix(item.Address)
		if err != nil || !address.Addr().Is4() || address.Bits() < 8 || address.Bits() > 24 || item.ID == "" || seenIDs[item.ID] {
			return false, invalid("ambiguous stored migration region identity")
		}
		cidr := address.Masked()
		if !shared[cidr] || seenRanges[cidr] {
			return false, invalid("ambiguous stored migration region range")
		}
		seenRanges[cidr], seenIDs[item.ID] = true, true
		if item.ID == region.Current {
			home, homeRange = i, cidr
			continue
		}
		if !boundary {
			return false, invalid("stored non-boundary migration has multiple managed regions")
		}
		sibling, err := historicalHeldPrefixSet(item.Subnets.Advertise)
		if err != nil || sibling[cidr] {
			return false, invalid("invalid stored boundary advertisements")
		}
		sibling[cidr] = true
		if enabled != nil && !maps.Equal(enabled, sibling) {
			return false, invalid("inconsistent stored boundary advertisements")
		}
		enabled = sibling
	}
	if home < 0 {
		return false, invalid("stored migration home network is missing")
	}

	ordinary := []string{}
	if boundary {
		if enabled == nil {
			enabled = map[netip.Prefix]bool{homeRange: true}
		}
		// Exactly one prefix was the aggregate. Every enabled region,
		// including the home, must be independently proven by the siblings.
		if !enabled[homeRange] || len(shared) != len(enabled)+1 {
			return false, invalid("stored boundary ranges do not establish the migration aggregate")
		}
		for prefix := range enabled {
			if prefix.Bits() < 8 || prefix.Bits() > 24 || !shared[prefix] {
				return false, invalid("stored boundary range is outside the migration scope")
			}
		}
		for prefix := range seenRanges {
			if !enabled[prefix] {
				return false, invalid("stored boundary ranges omit a delivered region")
			}
		}
		homeAds, err := historicalHeldPrefixSet(shape[home].Subnets.Advertise)
		if err != nil || homeAds[homeRange] {
			return false, invalid("invalid stored home advertisements")
		}
		delete(enabled, homeRange)
		for prefix := range enabled {
			if !homeAds[prefix] {
				return false, invalid("stored home lacks an ordinary boundary route")
			}
		}
		ordinary = slices.DeleteFunc(slices.Clone(shape[home].Subnets.Advertise), func(raw string) bool {
			prefix, _ := netip.ParsePrefix(raw)
			return !enabled[prefix]
		})
	}
	if err := rewriteHeldAdvertise(items, home, ordinary); err != nil {
		return false, err
	}
	for _, i := range bridging {
		if err := rewriteHeldAdvertise(items, i, []string{}); err != nil {
			return false, err
		}
	}
	encoded, err := json.Marshal(items)
	if err != nil {
		return false, err
	}
	member["networks"] = encoded
	return true, nil
}

func historicalHeldPrefixSet(items []string) (map[netip.Prefix]bool, error) {
	prefixes := make(map[netip.Prefix]bool, len(items))
	for _, raw := range items {
		prefix, err := netip.ParsePrefix(raw)
		if err != nil || !prefix.Addr().Is4() || prefix != prefix.Masked() || prefix.String() != raw || prefixes[prefix] {
			return nil, invalid("invalid stored migration prefix")
		}
		prefixes[prefix] = true
	}
	return prefixes, nil
}

func rewriteHeldAdvertise(items []json.RawMessage, index int, advertise []string) error {
	var network, subnets map[string]json.RawMessage
	if err := json.Unmarshal(items[index], &network); err != nil {
		return err
	}
	if err := json.Unmarshal(network["subnets"], &subnets); err != nil || subnets == nil {
		return invalid("stored migration network has no subnet section")
	}
	encoded, err := json.Marshal(advertise)
	if err != nil {
		return err
	}
	subnets["advertise"] = encoded
	network["subnets"], err = json.Marshal(subnets)
	if err != nil {
		return err
	}
	items[index], err = json.Marshal(network)
	return err
}
