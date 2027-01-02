package wire

import (
	"crypto/ed25519"
	"encoding/hex"
	"fmt"
	"net/netip"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The names below mirror tests/vectors/graph_reference.py.
const (
	vectorNow    = vectorStart + 1800
	day          = 86400
	vectorIssued = vectorNow - 60
)

var (
	homeNetwork = [16]byte([]byte("mesh-vector-net1"))
	awayNetwork = [16]byte([]byte("mesh-vector-net2"))
)

// vectorGraph is a Graph with the explicit page split of the fixtures, which is
// not the greedy one.
type vectorGraph struct {
	Graph
	signer      uint8
	memberPages [][]Member
	regionPages [][]Region
	relayPages  [][]Relay
	namePages   [][]Name
}

func endpoint(address string) Endpoint {
	return Endpoint{Carrier: CarrierUDP, Addr: netip.AddrPortFrom(netip.MustParseAddr(address), 51900)}
}

func member(t *testing.T, c Certificate, host string) Member {
	t.Helper()
	m, err := MemberFromCertificate(signCertificate(t, c))
	require.NoError(t, err)
	m.Hostname = host
	m.Endpoints = []Endpoint{endpoint("10.20.0.9")}
	return m
}

func peerMember(t *testing.T) Member {
	t.Helper()
	return member(t, typical(func(c *Certificate) {
		c.NodeID, c.InstanceID, c.StaticPublic = 5, "peer", small32(1000)
		c.SignPublic, c.VAddr4 = vectorPublic("peer member"), netip.MustParseAddr("10.20.4.6")
	}), "peer")
}

func targetMember(t *testing.T, name string) Member {
	t.Helper()
	return member(t, positives()[name], "node")
}

func region(code string, network [16]byte, subnets []netip.Prefix, borders ...uint32) Region {
	r := Region{Code: code, NetworkID: network, Subnets: subnets,
		CAKeyHash: CAKeyHash(vectorKey("CA 7").Public().(ed25519.PublicKey))}
	for _, node := range borders {
		r.Borders = append(r.Borders, Border{
			NodeID: node, StaticPublic: small32(2000 + int64(network[15]) + int64(node) - 900),
			Endpoints: []Endpoint{endpoint("192.168.1.1")},
		})
	}
	return r
}

func homeRegion() Region {
	return region("r01", homeNetwork, prefixes("10.20.0.0/16"), 900)
}

func awayRegion() Region {
	return region("r02", awayNetwork, prefixes("10.30.0.0/16"), 900)
}

func caKeys(until uint64, ids ...uint8) []CAKey {
	var out []CAKey
	for _, id := range ids {
		out = append(out, CAKey{ID: id, Public: vectorKey(fmt.Sprintf("CA %d", id)).Public().(ed25519.PublicKey), NotAfter: until})
	}
	return out
}

func printer(owner uint32, address, label string) Name {
	return Name{OwnerNode: owner, Address: netip.MustParsePrefix(address), Label: label}
}

func baseRule() Rule {
	return Rule{Protocol: 6, SrcGroups: []uint16{0x1234}, Ports: []PortRange{{22, 22}}}
}

func baseGraph(t *testing.T) vectorGraph {
	t.Helper()
	return vectorGraph{
		Graph: Graph{
			NetworkID: homeNetwork, Version: 10, IssuedAt: vectorIssued, ValidUntil: vectorIssued + day,
			CAKeys: caKeys(vectorStart+365*day, 7, 19), ACL: ACL{Rules: []Rule{baseRule()}},
		},
		signer:      7,
		memberPages: [][]Member{{peerMember(t)}, {targetMember(t, "typical")}},
		regionPages: [][]Region{{homeRegion(), awayRegion()}},
		relayPages:  [][]Relay{{{NodeID: 5, Region: "r01"}}},
		namePages:   [][]Name{{printer(5, "10.20.9.9/32", "printer")}},
	}
}

func recordPages[T any](kind PageKind, pages [][]T, encode func(T) ([]byte, []byte), first func(T) uint32) []draft {
	var out []draft
	for _, page := range pages {
		d := draft{kind: kind, count: len(page), firstID: first(page[0])}
		for _, item := range page {
			data, projection := encode(item)
			d.body = append(d.body, data...)
			d.projection = append(d.projection, projection...)
		}
		out = append(out, d)
	}
	return out
}

// encode flattens the page split, validates and signs it.
func (v vectorGraph) encode(t *testing.T) *SignedGraph {
	t.Helper()
	g := v.Graph
	for _, page := range v.memberPages {
		g.Members = append(g.Members, page...)
	}
	for _, page := range v.regionPages {
		g.Regions = append(g.Regions, page...)
	}
	for _, page := range v.relayPages {
		g.Relays = append(g.Relays, page...)
	}
	for _, page := range v.namePages {
		g.Names = append(g.Names, page...)
	}
	require.NoError(t, g.Validate())

	suspended := g.suspended()
	members := recordPages(PageMembers, v.memberPages,
		func(m Member) ([]byte, []byte) { return m.encode(suspended[m.NodeID]) },
		func(m Member) uint32 { return m.NodeID })
	regions := recordPages(PageDirectory, v.regionPages,
		func(r Region) ([]byte, []byte) { return r.encode() }, func(Region) uint32 { return 0 })
	relays := recordPages(PageRelays, v.relayPages,
		func(r Relay) ([]byte, []byte) { return r.encode(), nil }, func(Relay) uint32 { return 0 })
	names := recordPages(PageNames, v.namePages,
		func(n Name) ([]byte, []byte) { return n.encode(), nil }, func(Name) uint32 { return 0 })
	layout := append(append(members, regions...), relays...)
	layout = append(layout, g.aclDrafts()...)
	layout = append(layout, plain(PageRevocations, g.Revocations, Revocation.encode)...)
	layout = append(layout, plain(PageCAKeys, g.CAKeys, CAKey.encode)...)
	layout = append(layout, g.rotationDrafts()...)
	layout = append(layout, names...)
	layout = append(layout, g.renewalDrafts()...)
	layout = append(layout, plain(PageSuspensions, g.Suspensions, Suspension.encode)...)

	key := vectorKey(fmt.Sprintf("CA %d", v.signer))
	if g.Root != nil {
		pages, err := seal(layout)
		require.NoError(t, err)
		g.Root.Signature = ed25519.Sign(vectorKey("graph root"), g.rootMessage(pages))
	}
	signed, err := g.sign(layout, v.signer, key)
	require.NoError(t, err)
	return signed
}

func (v vectorGraph) with(change func(*vectorGraph)) vectorGraph {
	change(&v)
	return v
}

func (v vectorGraph) version(version uint64) vectorGraph {
	v.Version = version
	return v
}

func (v vectorGraph) rooted(rcVersion, signedAt uint64) vectorGraph {
	v.Root = &RootAttestation{
		Public:  vectorKey("graph root").Public().(ed25519.PublicKey),
		Version: rcVersion, SignedAt: signedAt,
	}
	return v
}

func graphOf(v vectorGraph, members ...Member) vectorGraph {
	v.memberPages = [][]Member{members}
	return v
}

// acceptedSteps are the inputs of every step the kernel accepts.
func acceptedSteps(t *testing.T) map[string]vectorGraph {
	t.Helper()
	base := baseGraph(t)
	peer, target := peerMember(t), targetMember(t, "typical")

	rootedBase := base.version(20)
	rootedBase.Revocations = []Revocation{
		{Type: RevokeNode, NodeID: 77, MinGeneration: 2, Since: 15},
		{Type: RevokeKey, KeyHash: [16]byte{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15}, Since: 18},
	}
	appended := []Revocation{
		rootedBase.Revocations[0],
		{Type: RevokeNode, NodeID: 88, MinGeneration: 1, Since: 22},
		rootedBase.Revocations[1],
	}
	withItems := func(version uint64, rc, signedAt uint64) vectorGraph {
		v := rootedBase.version(version).rooted(rc, signedAt)
		v.Revocations = appended
		return v
	}

	staleSigned := uint64(vectorNow - 10*day)
	late := staleSigned + 14*day + 301
	stale := func(version, now uint64) vectorGraph {
		v := base.version(version).rooted(30, staleSigned)
		v.IssuedAt, v.ValidUntil = now-60, now+day
		return v
	}

	oldHash, err := HashCertificate(signCertificate(t, positives()["typical"]))
	require.NoError(t, err)
	old := positives()["typical"]

	var four []Renewal
	for n := range 4 {
		r := Renewal{NodeID: target.NodeID}
		r.PrevCertHash[31] = byte(n)
		four = append(four, r)
	}

	return map[string]vectorGraph{
		"base":            base,
		"version 11":      base.version(11),
		"version step":    base.version(11 + 1<<20),
		"ca rollover":     base.version(11).with(func(v *vectorGraph) { v.signer, v.CAKeys = 19, caKeys(vectorStart+365*day, 19) }),
		"ca short":        base.with(func(v *vectorGraph) { v.CAKeys = caKeys(vectorNow+100, 7, 19) }),
		"ca short rooted": base.version(20).rooted(20, vectorIssued-30).with(func(v *vectorGraph) { v.CAKeys = caKeys(vectorNow+100, 7, 19) }),
		"ca extended":     base.version(21).rooted(21, vectorIssued-30),
		"rooted":          rootedBase.rooted(20, vectorIssued-30),
		"rooted refresh":  rootedBase.version(21).rooted(20, vectorIssued-30),
		"rooted appended": withItems(22, 20, vectorIssued-30),
		"rooted reviewed": rootedBase.version(23).rooted(23, vectorIssued-10),
		"stale":           stale(30, vectorNow),
		"stale refresh":   stale(31, late),
		"renewal limit":   graphOf(base, peer, target).with(func(v *vectorGraph) { v.Renewals = four }),
		"admit renewal":   graphOf(base, peer, targetMember(t, "typical_renewed")).with(func(v *vectorGraph) { v.Renewals = []Renewal{{old.NodeID, oldHash.Cert}} }),
		"admit rotation": graphOf(base, peer, targetMember(t, "typical_rotated")).with(func(v *vectorGraph) {
			v.Rotations = []Rotation{{old.NodeID, oldHash.Cert, old.StaticPublic, old.SignPublic}}
		}),
		"admit revoked": base.with(func(v *vectorGraph) {
			v.Revocations = []Revocation{{Type: RevokeNode, NodeID: target.NodeID, MinGeneration: 4, Since: 10}}
		}),
		"admit suspended": graphOf(base, peer, target).with(func(v *vectorGraph) { v.Suspensions = []Suspension{{target.NodeID, 10}} }),
		"compat member":   graphOf(base, compatMember(), target),
		"revoked below": base.with(func(v *vectorGraph) {
			v.Revocations = []Revocation{{Type: RevokeNode, NodeID: 4, MinGeneration: 1, Since: 10}}
		}),
		"lists ascending": orderedLists(t, base),
	}
}

func compatMember() Member {
	m := Member{NodeID: 5, Flags: MemberCompat, VAddr4: netip.MustParseAddr("10.20.4.6"), Hostname: "compat",
		Endpoints: []Endpoint{endpoint("10.20.0.9")}}
	for i := range m.CompatStaticKey {
		m.CompatStaticKey[i] = 7
	}
	return m
}

func orderedLists(t *testing.T, base vectorGraph) vectorGraph {
	t.Helper()
	low, high := "10.20.8.0/24", "10.20.9.0/24"
	wide := region("r01", homeNetwork, prefixes("10.20.0.0/16", "10.40.0.0/16"), 900, 901)
	peer := peerMember(t)
	peer.Advertise = prefixes("192.168.10.0/24", "192.168.20.0/24", "fd00:1::/64")
	target := targetMember(t, "typical")
	target.Endpoints = []Endpoint{endpoint("10.20.0.9"), endpoint("10.20.0.8")}
	first := baseRule()
	first.SrcGroups, first.DstGroups = []uint16{2, 3}, []uint16{1, 2}
	first.SrcPrefixes, first.DstPrefixes = prefixes("10.20.0.0/16", "10.20.0.0/24"), prefixes(low, high)
	first.Ports = []PortRange{{22, 22}, {22, 30}, {80, 80}}
	second := baseRule()
	second.SrcGroups, second.Action = []uint16{1}, ActionDeny
	v := graphOf(base, peer, target)
	v.regionPages = [][]Region{{wide}, {awayRegion()}}
	v.relayPages = [][]Relay{{{4, "r01"}, {5, "r01"}}, {{6, "r01"}}}
	v.ACL = ACL{Rules: []Rule{first, second}}
	v.namePages = [][]Name{
		{printer(5, "10.20.9.9/32", "a"), printer(5, "10.20.9.9/32", "b"), printer(5, "10.20.9.10/32", "a")},
		{printer(6, "10.20.9.1/32", "a")},
	}
	return v
}

// Every manifest the kernel accepts in graph.tsv, with its pages, is
// reproduced byte for byte; nothing else is needed for the kernel to adopt
// what this package signs.
func TestGraphVectors(t *testing.T) {
	pages := map[string]string{}
	accepted := map[string][]string{}
	names := map[string]string{}
	for _, row := range rows(t, "graph.tsv") {
		switch row[0] {
		case "P":
			pages[row[1]] = row[2]
		case "S":
			if row[8] != "accept" {
				continue
			}
			// page_optional_absent delivers a subset of the same graph.
			if row[1] != "page_optional_absent" {
				var held []string
				for _, name := range strings.Split(row[10], ",") {
					held = append(held, pages[name])
				}
				accepted[row[9]] = held
				names[row[9]] = row[1]
			}
		}
	}
	reproduced := map[string]bool{}
	for name, v := range acceptedSteps(t) {
		signed := v.encode(t)
		manifest := hex.EncodeToString(signed.Manifest)
		want, ok := accepted[manifest]
		if !assert.True(t, ok, "%s: manifest differs from every accepted vector: %s", name, manifest) {
			continue
		}
		var got []string
		for _, page := range signed.Pages {
			got = append(got, hex.EncodeToString(page.Data))
		}
		assert.Equal(t, want, got, name)
		reproduced[manifest] = true
	}
	for manifest := range accepted {
		assert.True(t, reproduced[manifest], "no input reproduces the accepted graph of %s", names[manifest])
	}
}

// The public entry point packs greedily and keeps the records of a node
// together.
func TestSignPacksPages(t *testing.T) {
	base := baseGraph(t)
	g := base.Graph
	g.Regions = []Region{homeRegion()}
	for n := uint32(1); n <= 100; n++ {
		m := compatMember()
		m.NodeID, m.Hostname = n, "n"
		m.VAddr4 = netip.AddrFrom4([4]byte{10, 20, 1, byte(n)})
		g.Members = append(g.Members, m)
	}
	signed, err := g.Sign(7, vectorKey("CA 7"))
	require.NoError(t, err)
	first, projection := g.Members[0].encode(false)
	perPage := pageCapacity / (len(projection) + memberReserve)
	var members []Page
	for _, page := range signed.Pages {
		assert.LessOrEqual(t, len(page.Data), maxPageLen)
		if page.Kind == PageMembers {
			members = append(members, page)
		}
	}
	require.Len(t, members, (100+perPage-1)/perPage)
	for i, page := range members {
		assert.Equal(t, uint16(i), page.Index)
		assert.Equal(t, uint32(i*perPage+1), page.firstID)
	}
	assert.Len(t, members[0].Data, pageHeaderLen+perPage*len(first))

	var transitions []record
	for node := uint32(1); node <= 30; node++ {
		for range 4 {
			transitions = append(transitions, record{size: 101, node: node})
		}
	}
	split := pack(transitions, pageCapacity, 81)
	require.Len(t, split, 2)
	assert.Len(t, split[0], 80)
	assert.Len(t, split[1], 40)

	again, err := g.Sign(7, vectorKey("CA 7"))
	require.NoError(t, err)
	assert.Equal(t, signed.Manifest, again.Manifest)
}

func TestSignRefuses(t *testing.T) {
	peer, target := peerMember(t), targetMember(t, "typical")
	valid := func() Graph {
		g := baseGraph(t).Graph
		g.Regions = []Region{homeRegion()}
		g.Members = []Member{peer, target}
		return g
	}
	g := valid()
	require.NoError(t, g.Validate())
	for name, change := range map[string]func(*Graph){
		"members out of order": func(g *Graph) { g.Members = []Member{target, peer} },
		"duplicate address":    func(g *Graph) { g.Members[0].VAddr4 = g.Members[1].VAddr4 },
		"duplicate static key": func(g *Graph) { g.Members[0].StaticPublic = g.Members[1].StaticPublic },
		"prefix covers member": func(g *Graph) { g.Members[0].Advertise = prefixes("10.20.4.0/24") },
		"window":               func(g *Graph) { g.ValidUntil = g.IssuedAt + 7*day + 1 },
		"unknown suspension":   func(g *Graph) { g.Suspensions = []Suspension{{6, 10}} },
		"future revocation":    func(g *Graph) { g.Revocations = []Revocation{{NodeID: 5, MinGeneration: 1, Since: 11}} },
		"unsorted rule groups": func(g *Graph) { g.ACL.Rules = []Rule{{SrcGroups: []uint16{2, 1}}} },
		"no own region":        func(g *Graph) { g.Regions = []Region{awayRegion()} },
		"same rotation keys": func(g *Graph) {
			g.Rotations = []Rotation{{NodeID: 5, PrevStaticPublic: peer.StaticPublic, PrevSignPublic: peer.SignPublic}}
		},
	} {
		g := valid()
		change(&g)
		assert.ErrorIs(t, g.Validate(), ErrGraph, name)
	}
	g = valid()
	_, err := g.Sign(19, vectorKey("CA 7"))
	assert.ErrorIs(t, err, ErrGraph)
	g.Root = &RootAttestation{Public: vectorKey("graph root").Public().(ed25519.PublicKey), Version: 10, SignedAt: vectorIssued,
		Signature: make([]byte, 64)}
	_, err = g.Sign(7, vectorKey("CA 7"))
	assert.ErrorIs(t, err, ErrSignature)
	message, err := g.RootMessage()
	require.NoError(t, err)
	g.Root.Signature = ed25519.Sign(vectorKey("graph root"), message)
	_, err = g.Sign(7, vectorKey("CA 7"))
	assert.NoError(t, err)
}

// Each case mirrors content that a graph the kernel rejects would carry.
func TestValidateRefusesKernelRejects(t *testing.T) {
	revoke := func(node, generation uint32, since uint64) Revocation {
		return Revocation{NodeID: node, MinGeneration: generation, Since: since}
	}
	rule := func(change func(*Rule)) func(*Graph) {
		return func(g *Graph) {
			r := baseRule()
			change(&r)
			g.ACL.Rules = []Rule{r}
		}
	}
	// The members are 5 (peer) and 0x01020304 (target).
	const target = 0x01020304
	for name, change := range map[string]func(*Graph){
		"version zero":     func(g *Graph) { g.Version = 0 },
		"version too high": func(g *Graph) { g.Version = 1<<62 + 1 },
		"empty window":     func(g *Graph) { g.ValidUntil = g.IssuedAt },
		"root above version": func(g *Graph) {
			g.Root = &RootAttestation{Version: g.Version + 1, SignedAt: g.IssuedAt}
		},
		"root signed in future": func(g *Graph) {
			g.Root = &RootAttestation{Version: g.Version, SignedAt: g.IssuedAt + 301}
		},
		"root unsigned time": func(g *Graph) { g.Root = &RootAttestation{Version: g.Version} },
		"no CA key":          func(g *Graph) { g.CAKeys = nil },
		"three CA keys":      func(g *Graph) { g.CAKeys = caKeys(vectorStart+365*day, 7, 19, 20) },
		"CA key order":       func(g *Graph) { g.CAKeys = caKeys(vectorStart+365*day, 19, 7) },
		"CA key repeated":    func(g *Graph) { g.CAKeys[1].Public = g.CAKeys[0].Public },
		"CA key mixed order": func(g *Graph) { k := mixedOrderKey(t); g.CAKeys[1].Public = k[:] },

		"region order":         func(g *Graph) { g.Regions = []Region{awayRegion(), homeRegion()} },
		"region network twice": func(g *Graph) { g.Regions = append(g.Regions, region("r02", homeNetwork, nil)) },
		"subnet order":         func(g *Graph) { g.Regions[0].Subnets = prefixes("10.40.0.0/16", "10.20.0.0/16") },
		"five subnets": func(g *Graph) {
			g.Regions[0].Subnets = prefixes("10.20.0.0/16", "10.21.0.0/16", "10.22.0.0/16", "10.23.0.0/16", "10.24.0.0/16")
		},
		"border order":      func(g *Graph) { g.Regions[0] = region("r01", homeNetwork, prefixes("10.20.0.0/16"), 901, 900) },
		"border low order":  func(g *Graph) { g.Regions[0].Borders[0].StaticPublic = small32(1) },
		"border endpoints":  func(g *Graph) { g.Regions[0].Borders[0].Endpoints = make([]Endpoint, 5) },
		"node zero":         func(g *Graph) { g.Members[0].NodeID = 0 },
		"reserved flag":     func(g *Graph) { g.Members[0].Flags |= 8 },
		"role":              func(g *Graph) { g.Members[0].Role = 4 },
		"reserved cap":      func(g *Graph) { g.Members[0].Caps = 64 },
		"native only dual":  func(g *Graph) { g.Members[0].Flags |= MemberCompat },
		"transit alone":     func(g *Graph) { g.Members[0].Flags |= MemberTransit },
		"no address":        func(g *Graph) { g.Members[0].VAddr4 = netip.Addr{} },
		"foreign address":   func(g *Graph) { g.Members[0].VAddr4 = netip.MustParseAddr("10.30.0.1") },
		"host label":        func(g *Graph) { g.Members[0].Hostname = "-peer" },
		"upper case label":  func(g *Graph) { g.Members[0].Hostname = "Peer" },
		"carrier":           func(g *Graph) { g.Members[0].Endpoints[0].Carrier = 4 },
		"endpoint repeated": func(g *Graph) { g.Members[0].Endpoints = []Endpoint{endpoint("10.20.0.9"), endpoint("10.20.0.9")} },
		"same signing key":  func(g *Graph) { g.Members[0].SignPublic = g.Members[1].SignPublic },
		"mixed order key":   func(g *Graph) { g.Members[0].SignPublic = mixedOrderKey(t) },
		"low order key":     func(g *Graph) { g.Members[0].StaticPublic = small32(0) },
		"advertise order":   func(g *Graph) { g.Members[0].Advertise = prefixes("192.168.20.0/24", "192.168.10.0/24") },
		"advertise twice":   func(g *Graph) { g.Members[0].Advertise = prefixes("192.168.10.0/24", "192.168.10.0/24") },
		"compat advertises": func(g *Graph) {
			g.Members[0] = compatMember()
			g.Members[0].Advertise = prefixes("192.168.10.0/24")
		},
		"compat with key": func(g *Graph) {
			g.Members[0] = compatMember()
			g.Members[0].StaticPublic = small32(1000)
		},

		"relay order":  func(g *Graph) { g.Relays = []Relay{{5, "r01"}, {4, "r01"}} },
		"relay region": func(g *Graph) { g.Relays = []Relay{{5, ""}} },
		"name order":   func(g *Graph) { g.Names = []Name{printer(5, "10.20.9.9/32", "b"), printer(5, "10.20.9.9/32", "a")} },
		"name network": func(g *Graph) { g.Names = []Name{printer(5, "10.20.9.0/24", "a")} },
		"name empty":   func(g *Graph) { g.Names = []Name{printer(5, "10.20.9.9/32", "")} },

		"rule action":        rule(func(r *Rule) { r.Action = 2 }),
		"rule protocol":      rule(func(r *Rule) { r.Protocol, r.Ports = 58, nil }),
		"rule ports on any":  rule(func(r *Rule) { r.Protocol = 0 }),
		"rule forwarded":     rule(func(r *Rule) { r.ForwardedOK = true }),
		"rule port reversed": rule(func(r *Rule) { r.Ports = []PortRange{{80, 22}} }),
		"rule port order":    rule(func(r *Rule) { r.Ports = []PortRange{{80, 80}, {22, 22}} }),
		"rule prefix order":  rule(func(r *Rule) { r.DstPrefixes = prefixes("10.20.9.0/24", "10.20.8.0/24") }),
		"rule public prefix": rule(func(r *Rule) { r.SrcPrefixes = prefixes("8.8.8.0/24") }),
		"rule group twice":   rule(func(r *Rule) { r.DstGroups = []uint16{1, 1} }),
		"too many rules":     func(g *Graph) { g.ACL.Rules = make([]Rule, 513) },

		"revocation order":  func(g *Graph) { g.Revocations = []Revocation{revoke(6, 1, 10), revoke(5, 1, 10)} },
		"revocation twice":  func(g *Graph) { g.Revocations = []Revocation{revoke(5, 1, 9), revoke(5, 1, 10)} },
		"revocation type":   func(g *Graph) { g.Revocations = []Revocation{{Type: 2}} },
		"future suspension": func(g *Graph) { g.Suspensions = []Suspension{{5, 11}} },
		"suspension twice":  func(g *Graph) { g.Suspensions = []Suspension{{5, 9}, {5, 10}} },

		"renewal unknown": func(g *Graph) { g.Renewals = []Renewal{{NodeID: 6}} },
		"renewal of compat": func(g *Graph) {
			g.Members[0] = compatMember()
			g.Renewals = []Renewal{{NodeID: 5}}
		},
		"five transitions": func(g *Graph) {
			for n := range byte(4) {
				g.Renewals = append(g.Renewals, Renewal{NodeID: 5, PrevCertHash: [32]byte{n}})
			}
			g.Rotations = []Rotation{{NodeID: 5, PrevStaticPublic: small32(1001), PrevSignPublic: vectorPublic("old")}}
		},
		"rotation foreign key": func(g *Graph) {
			g.Rotations = []Rotation{{NodeID: 5, PrevStaticPublic: g.Members[1].StaticPublic, PrevSignPublic: vectorPublic("old")}}
		},
		"rotations share key": func(g *Graph) {
			g.Rotations = []Rotation{
				{NodeID: 5, PrevStaticPublic: small32(1001), PrevSignPublic: vectorPublic("old")},
				{NodeID: target, PrevStaticPublic: small32(1001), PrevSignPublic: vectorPublic("older")},
			}
		},
	} {
		g := baseGraph(t).Graph
		g.Regions = []Region{homeRegion()}
		g.Members = []Member{peerMember(t), targetMember(t, "typical")}
		require.NoError(t, g.Validate())
		change(&g)
		assert.ErrorIs(t, g.Validate(), ErrGraph, name)
	}
}

func TestSignRefusesUnusableKeys(t *testing.T) {
	valid := func() Graph {
		g := baseGraph(t).Graph
		g.Regions = []Region{homeRegion()}
		g.Members = []Member{peerMember(t)}
		return g
	}
	g := valid()
	mixed := append(append(ed25519.PrivateKey{}, vectorKey("CA 19")[:32]...), vectorKey("CA 7")[32:]...)
	for name, key := range map[string]ed25519.PrivateKey{"none": nil, "mixed halves": mixed} {
		_, err := g.Sign(7, key)
		assert.ErrorIs(t, err, ErrSignerKey, name)
	}
	_, err := g.Sign(19, vectorKey("CA 19"))
	assert.ErrorIs(t, err, ErrGraph, "the directory lists the other CA key")
	g.Regions[0].CAKeyHash = CAKeyHash(g.CAKeys[1].Public)
	_, err = g.Sign(19, vectorKey("CA 19"))
	assert.NoError(t, err)

	g = valid()
	g.CAKeys[0].NotAfter = g.IssuedAt - 1
	_, err = g.Sign(7, vectorKey("CA 7"))
	assert.ErrorIs(t, err, ErrGraph, "expired signing key")
	g.CAKeys[0].NotAfter = g.IssuedAt
	_, err = g.Sign(7, vectorKey("CA 7"))
	assert.NoError(t, err)
}
