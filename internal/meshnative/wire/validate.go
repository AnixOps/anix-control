package wire

import (
	"cmp"
	"errors"
	"fmt"
	"net/netip"
	"slices"
)

// ErrGraph reports graph content a node would refuse (§11.2).
var ErrGraph = errors.New("mesh native: invalid graph")

const (
	maxMembers         = 4096
	maxRegions         = 32
	maxSubnets         = 4
	maxBorders         = 8
	maxBorderEndpoints = 4
	maxMemberEndpoints = 8
	maxAdvertise       = 12
	maxRelays          = 256
	maxRules           = 512
	maxRuleGroups      = 8
	maxRulePrefixes    = 4
	maxPortRanges      = 4
	maxNodeRevocations = 4096
	maxKeyRevocations  = 1024
	maxSuspensions     = 4096
	maxRotations       = 1024
	maxRenewals        = 4096
	maxNodeTransitions = 4
	maxNames           = 4096
)

func graphError(reason string) error { return fmt.Errorf("%w: %s", ErrGraph, reason) }

// Validate applies the rules a node checks on a graph (§11.2), except those
// that need a node's stored state (§11.4) or the members' certificates.
func (g *Graph) Validate() error {
	lifetime := g.ValidUntil - g.IssuedAt
	if g.Version == 0 || g.Version > maxGraphVersion {
		return graphError("version")
	}
	if g.ValidUntil <= g.IssuedAt || lifetime > maxGraphValidity {
		return graphError("validity window")
	}
	if g.Root != nil && (g.Root.Version == 0 || g.Root.Version > g.Version ||
		g.Root.SignedAt == 0 || g.Root.SignedAt > g.IssuedAt+rootSignedSkew) {
		return graphError("root version or signing time")
	}
	if err := g.validateCAKeys(); err != nil {
		return err
	}
	subnets, err := g.validateRegions()
	if err != nil {
		return err
	}
	members, err := g.validateMembers(subnets)
	if err != nil {
		return err
	}
	for _, check := range []func() error{
		g.validateRelays, g.validateACL, g.validateRevocations, g.validateNames,
		func() error { return g.validateSuspensions(members) },
		func() error { return g.validateTransitions(members) },
	} {
		if err := check(); err != nil {
			return err
		}
	}
	return nil
}

func (g *Graph) validateCAKeys() error {
	if len(g.CAKeys) < 1 || len(g.CAKeys) > 2 ||
		!strictlyAscending(g.CAKeys, func(a, b CAKey) int { return cmp.Compare(a.ID, b.ID) }) {
		return graphError("CA key list")
	}
	for i, key := range g.CAKeys {
		if CheckSigningKey(key.Public) != nil || (i > 0 && key.Public.Equal(g.CAKeys[0].Public)) {
			return graphError("CA public key")
		}
	}
	return nil
}

func validEndpoints(list []Endpoint, limit int) bool {
	if len(list) > limit {
		return false
	}
	for i, e := range list {
		a := e.Addr.Addr()
		if e.Carrier < CarrierUDP || e.Carrier > CarrierQUIC || !a.IsValid() || a.Zone() != "" ||
			slices.Contains(list[:i], e) {
			return false
		}
	}
	return true
}

// validateRegions returns the virtual subnets of the graph's own region.
func (g *Graph) validateRegions() ([]netip.Prefix, error) {
	if len(g.Regions) > maxRegions ||
		!strictlyAscending(g.Regions, func(a, b Region) int { return cmp.Compare(a.Code, b.Code) }) {
		return nil, graphError("region list")
	}
	var local []netip.Prefix
	found := false
	networks := map[[16]byte]bool{}
	for _, region := range g.Regions {
		if !isRegionCode(region.Code) || networks[region.NetworkID] ||
			!checkPrefixes(region.Subnets, maxSubnets) || len(region.Borders) > maxBorders ||
			!strictlyAscending(region.Borders, func(a, b Border) int { return cmp.Compare(a.NodeID, b.NodeID) }) {
			return nil, graphError("region record " + region.Code)
		}
		for _, border := range region.Borders {
			if border.NodeID == 0 || CheckStaticKey(border.StaticPublic[:]) != nil ||
				!validEndpoints(border.Endpoints, maxBorderEndpoints) {
				return nil, graphError("border node of region " + region.Code)
			}
		}
		networks[region.NetworkID] = true
		if region.NetworkID == g.NetworkID {
			local, found = region.Subnets, true
		}
	}
	if !found {
		return nil, graphError("the directory does not list this network")
	}
	return local, nil
}

// validMember applies the consistency rules of one record.
func validMember(m *Member) bool {
	native := m.Flags&MemberNative != 0
	compat := m.Flags&MemberCompat != 0
	transit := m.Flags&MemberTransit != 0
	if m.NodeID == 0 || m.Flags&^(MemberNative|MemberCompat|MemberTransit) != 0 ||
		!isHostLabel(m.Hostname) || !validEndpoints(m.Endpoints, maxMemberEndpoints) ||
		!checkPrefixes(m.Advertise, maxAdvertise) || (!compat && m.CompatStaticKey != [32]byte{}) ||
		(m.VAddr4.IsValid() && !m.VAddr4.Is4()) ||
		(m.VAddr6.IsValid() && (!m.VAddr6.Is6() || m.VAddr6.Zone() != "")) {
		return false
	}
	if !native {
		return compat && !transit && len(m.Advertise) == 0 && m.Role == 0 && m.Caps == 0 &&
			m.StaticPublic == [32]byte{} && m.SignPublic == [32]byte{} && m.Hashes == CertificateHashes{}
	}
	return validRole(m.Role) && m.Caps&^capsDefined == 0 &&
		(!compat || m.Caps&CapNativeOnly == 0) &&
		(!transit || (compat && m.Role&RoleFull != 0)) &&
		(present(m.VAddr4) || present(m.VAddr6)) &&
		CheckStaticKey(m.StaticPublic[:]) == nil && CheckSigningKey(m.SignPublic[:]) == nil
}

// validateMembers checks the records, the uniqueness of keys and addresses and
// that no advertised prefix covers another member's address.
func (g *Graph) validateMembers(subnets []netip.Prefix) (map[uint32]*Member, error) {
	if len(g.Members) > maxMembers ||
		!strictlyAscending(g.Members, func(a, b Member) int { return cmp.Compare(a.NodeID, b.NodeID) }) {
		return nil, graphError("member list")
	}
	members := make(map[uint32]*Member, len(g.Members))
	statics := map[[32]byte]bool{}
	signing := map[[32]byte]bool{}
	addresses := map[netip.Addr]uint32{}
	for i := range g.Members {
		m := &g.Members[i]
		if !validMember(m) {
			return nil, graphError(fmt.Sprintf("member %d", m.NodeID))
		}
		members[m.NodeID] = m
		if m.Flags&MemberNative != 0 {
			if statics[m.StaticPublic] || signing[m.SignPublic] {
				return nil, graphError(fmt.Sprintf("member %d repeats a public key", m.NodeID))
			}
			statics[m.StaticPublic], signing[m.SignPublic] = true, true
		}
		for _, a := range []netip.Addr{m.VAddr4, m.VAddr6} {
			if !present(a) {
				continue
			}
			if _, taken := addresses[a]; taken || !containsAddr(subnets, a) {
				return nil, graphError(fmt.Sprintf("member %d virtual address", m.NodeID))
			}
			addresses[a] = m.NodeID
		}
	}
	return members, g.checkCoverage(addresses)
}

func (g *Graph) checkCoverage(addresses map[netip.Addr]uint32) error {
	advertisers := map[netip.Prefix][]uint32{}
	for i := range g.Members {
		for _, p := range g.Members[i].Advertise {
			advertisers[p] = append(advertisers[p], g.Members[i].NodeID)
		}
	}
	if len(advertisers) == 0 {
		return nil
	}
	for a, owner := range addresses {
		for bits := 1; bits <= a.BitLen(); bits++ {
			p, err := a.Prefix(bits)
			if err != nil {
				return graphError("virtual address prefix")
			}
			if slices.ContainsFunc(advertisers[p], func(node uint32) bool { return node != owner }) {
				return graphError(fmt.Sprintf("prefix %s covers member %d", p, owner))
			}
		}
	}
	return nil
}

func (g *Graph) validateRelays() error {
	if len(g.Relays) > maxRelays ||
		!strictlyAscending(g.Relays, func(a, b Relay) int { return cmp.Compare(a.NodeID, b.NodeID) }) {
		return graphError("relay list")
	}
	for _, r := range g.Relays {
		if r.NodeID == 0 || !isRegionCode(r.Region) {
			return graphError("relay record")
		}
	}
	return nil
}

func comparePorts(a, b PortRange) int {
	return cmp.Or(cmp.Compare(a.Low, b.Low), cmp.Compare(a.High, b.High))
}

func validRule(r *Rule) bool {
	switch r.Protocol {
	case 0, 1:
		if len(r.Ports) != 0 {
			return false
		}
	case 6, 17:
	default:
		return false
	}
	for _, groups := range [][]uint16{r.SrcGroups, r.DstGroups} {
		if len(groups) > maxRuleGroups || !strictlyAscending(groups, cmp.Compare[uint16]) {
			return false
		}
	}
	for _, port := range r.Ports {
		if port.Low > port.High {
			return false
		}
	}
	return r.Action <= ActionDeny && (!r.ForwardedOK || len(r.SrcPrefixes) > 0) &&
		checkPrefixes(r.SrcPrefixes, maxRulePrefixes) && checkPrefixes(r.DstPrefixes, maxRulePrefixes) &&
		len(r.Ports) <= maxPortRanges && strictlyAscending(r.Ports, comparePorts)
}

func (g *Graph) validateACL() error {
	if len(g.ACL.Rules) > maxRules {
		return graphError("too many access rules")
	}
	for i := range g.ACL.Rules {
		if !validRule(&g.ACL.Rules[i]) {
			return graphError(fmt.Sprintf("access rule %d", i))
		}
	}
	return nil
}

func (g *Graph) validateRevocations() error {
	if !strictlyAscending(g.Revocations, CompareRevocation) {
		return graphError("revocation order")
	}
	nodes, keys := 0, 0
	for _, r := range g.Revocations {
		switch r.Type {
		case RevokeNode:
			nodes++
		case RevokeKey:
			keys++
		default:
			return graphError("revocation type")
		}
		if r.Since > g.Version {
			return graphError("revocation written after this version")
		}
	}
	if nodes > maxNodeRevocations || keys > maxKeyRevocations {
		return graphError("too many revocations")
	}
	return nil
}

func (g *Graph) validateSuspensions(members map[uint32]*Member) error {
	if len(g.Suspensions) > maxSuspensions ||
		!strictlyAscending(g.Suspensions, func(a, b Suspension) int { return cmp.Compare(a.NodeID, b.NodeID) }) {
		return graphError("suspension list")
	}
	for _, s := range g.Suspensions {
		if members[s.NodeID] == nil || s.Since > g.Version {
			return graphError(fmt.Sprintf("suspension of %d", s.NodeID))
		}
	}
	return nil
}

func compareTransition(aNode uint32, aHash [32]byte, bNode uint32, bHash [32]byte) int {
	return cmp.Or(cmp.Compare(aNode, bNode), slices.Compare(aHash[:], bHash[:]))
}

func (g *Graph) validateTransitions(members map[uint32]*Member) error {
	if len(g.Rotations) > maxRotations || len(g.Renewals) > maxRenewals ||
		!strictlyAscending(g.Rotations, func(a, b Rotation) int {
			return compareTransition(a.NodeID, a.PrevCertHash, b.NodeID, b.PrevCertHash)
		}) ||
		!strictlyAscending(g.Renewals, func(a, b Renewal) int {
			return compareTransition(a.NodeID, a.PrevCertHash, b.NodeID, b.PrevCertHash)
		}) {
		return graphError("transition list")
	}
	perNode := map[uint32]int{}
	count := func(node uint32) error {
		perNode[node]++
		m := members[node]
		if m == nil || m.Flags&MemberNative == 0 || perNode[node] > maxNodeTransitions {
			return graphError(fmt.Sprintf("transition of %d", node))
		}
		return nil
	}
	// A previous key identifies one member only.
	statics, signing := map[[32]byte]uint32{}, map[[32]byte]uint32{}
	for _, m := range g.Members {
		if m.Flags&MemberNative != 0 {
			statics[m.StaticPublic], signing[m.SignPublic] = m.NodeID, m.NodeID
		}
	}
	claim := func(owners map[[32]byte]uint32, key [32]byte, node uint32) bool {
		owner, taken := owners[key]
		owners[key] = node
		return !taken || owner == node
	}
	for _, r := range g.Rotations {
		if err := count(r.NodeID); err != nil {
			return err
		}
		m := members[r.NodeID]
		if CheckStaticKey(r.PrevStaticPublic[:]) != nil || CheckSigningKey(r.PrevSignPublic[:]) != nil ||
			(r.PrevStaticPublic == m.StaticPublic && r.PrevSignPublic == m.SignPublic) ||
			!claim(statics, r.PrevStaticPublic, r.NodeID) || !claim(signing, r.PrevSignPublic, r.NodeID) {
			return graphError(fmt.Sprintf("rotation keys of %d", r.NodeID))
		}
	}
	for _, r := range g.Renewals {
		if err := count(r.NodeID); err != nil {
			return err
		}
	}
	return nil
}

func (g *Graph) validateNames() error {
	if len(g.Names) > maxNames || !strictlyAscending(g.Names, compareName) {
		return graphError("name list")
	}
	for _, n := range g.Names {
		if n.OwnerNode == 0 || !validPrefix(n.Address) || n.Address.Bits() != n.Address.Addr().BitLen() ||
			n.Label == "" || !isHostLabel(n.Label) {
			return graphError("name record")
		}
	}
	return nil
}
