package wire

import (
	"crypto/ed25519"
	"fmt"
	"slices"
)

// PageKind is the kind of a graph page (§11.2).
type PageKind uint8

// The page kinds, in manifest order.
const (
	PageMembers PageKind = iota + 1
	PageDirectory
	PageRelays
	PageACL
	PageRevocations
	PageCAKeys
	PageRotations
	PageNames
	PageRenewals
	PageSuspensions
)

func (k PageKind) hasRCHash() bool { return k == PageMembers || k == PageDirectory }

func (k PageKind) rootControlled() bool {
	switch k {
	case PageMembers, PageDirectory, PageACL, PageCAKeys, PageRotations, PageNames:
		return true
	}
	return false
}

const (
	pageHeaderLen     = 5
	maxPageLen        = 8192
	pageCapacity      = maxPageLen - pageHeaderLen
	maxPages          = 512
	maxTotalPageBytes = 4 << 20
	maxManifestLen    = 40 * 1024
	maxGraphVersion   = 1 << 62
	maxGraphValidity  = 7 * 24 * 3600
	rootSignedSkew    = 300
	flagNativeOnly    = 1

	// The non root controlled bytes a record may grow by (§11.2 packing).
	memberReserve = 194
	borderReserve = 81
)

// Graph is the content of one network graph version. Every set-like list is in
// canonical order; ACL rules and endpoints keep the caller's order.
type Graph struct {
	NetworkID  [16]byte
	Version    uint64
	IssuedAt   uint64
	ValidUntil uint64
	NativeOnly bool

	CAKeys      []CAKey
	Members     []Member
	Regions     []Region
	Relays      []Relay
	ACL         ACL
	Revocations []Revocation
	Suspensions []Suspension
	Rotations   []Rotation
	Renewals    []Renewal
	Names       []Name

	// Root is set only for a network with an offline root.
	Root *RootAttestation
}

// RootAttestation carries what the offline root signed (§2.8). The panel never
// holds the root private key: it obtains the message from RootMessage and gets
// the signature from the offline tool.
type RootAttestation struct {
	Public    ed25519.PublicKey
	Version   uint64
	SignedAt  uint64
	Signature []byte
}

// Page is one encoded page and the hash the manifest lists it under.
type Page struct {
	Kind  PageKind
	Index uint16
	Data  []byte
	Hash  [32]byte

	firstID uint32
	rcHash  [32]byte
}

// SignedGraph is a manifest and its pages. Hash is manifest_hash, which does
// not cover the signatures.
type SignedGraph struct {
	Manifest []byte
	Hash     [32]byte
	Pages    []Page
}

// draft is one page before numbering and hashing.
type draft struct {
	kind       PageKind
	count      int
	body       []byte
	firstID    uint32
	projection []byte
}

// record is an encoded record with the information packing needs.
type record struct {
	data       []byte
	projection []byte
	// size is what the record costs in a page's budget.
	size int
	// node keeps one node's transition entries on one page; 0 otherwise.
	node uint32
	// first is the first_id of a page that starts with this record.
	first uint32
}

// pack fills pages greedily (§11.2 packing). maxCount 0 means no record limit.
// Records of one node stay together.
func pack(records []record, capacity, maxCount int) [][]record {
	var pages [][]record
	var current []record
	used := 0
	for start := 0; start < len(records); {
		end, size := start+1, records[start].size
		for end < len(records) && records[start].node != 0 && records[end].node == records[start].node {
			size += records[end].size
			end++
		}
		if len(current) > 0 && (used+size > capacity || (maxCount > 0 && len(current)+end-start > maxCount)) {
			pages = append(pages, current)
			current, used = nil, 0
		}
		current = append(current, records[start:end]...)
		used += size
		start = end
	}
	if len(current) > 0 {
		pages = append(pages, current)
	}
	return pages
}

func drafts(kind PageKind, pages [][]record) []draft {
	out := make([]draft, 0, len(pages))
	for _, page := range pages {
		d := draft{kind: kind, count: len(page), firstID: page[0].first}
		for _, r := range page {
			d.body = append(d.body, r.data...)
			d.projection = append(d.projection, r.projection...)
		}
		out = append(out, d)
	}
	return out
}

// plain packs records that have neither a projection nor grouping.
func plain[T any](kind PageKind, list []T, encode func(T) []byte) []draft {
	records := make([]record, len(list))
	for i, item := range list {
		data := encode(item)
		records[i] = record{data: data, size: len(data)}
	}
	return drafts(kind, pack(records, pageCapacity, 0))
}

func (g *Graph) suspended() map[uint32]bool {
	set := make(map[uint32]bool, len(g.Suspensions))
	for _, s := range g.Suspensions {
		set[s.NodeID] = true
	}
	return set
}

func (g *Graph) memberDrafts() []draft {
	suspended := g.suspended()
	records := make([]record, len(g.Members))
	for i := range g.Members {
		m := &g.Members[i]
		data, projection := m.encode(suspended[m.NodeID])
		records[i] = record{data: data, projection: projection, size: len(projection) + memberReserve, first: m.NodeID}
	}
	return drafts(PageMembers, pack(records, pageCapacity, 0))
}

func (g *Graph) directoryDrafts() []draft {
	records := make([]record, len(g.Regions))
	for i := range g.Regions {
		data, projection := g.Regions[i].encode()
		size := len(projection) + len(g.Regions[i].Borders)*borderReserve
		records[i] = record{data: data, projection: projection, size: size}
	}
	return drafts(PageDirectory, pack(records, pageCapacity, 0))
}

// aclDrafts always yields a page: its first one carries the default action and
// the total rule count, and may hold no rule.
func (g *Graph) aclDrafts() []draft {
	head := []byte{0}
	if g.ACL.DefaultAllow {
		head[0] = 1
	}
	head = le16(head, count16(len(g.ACL.Rules)))
	pages := []draft{{kind: PageACL, body: head}}
	for i := range g.ACL.Rules {
		data := g.ACL.Rules[i].encode()
		last := &pages[len(pages)-1]
		if len(last.body)+len(data) > pageCapacity {
			pages = append(pages, draft{kind: PageACL})
			last = &pages[len(pages)-1]
		}
		last.body = append(last.body, data...)
		last.count++
	}
	return pages
}

func (g *Graph) rotationDrafts() []draft {
	records := make([]record, len(g.Rotations))
	for i, r := range g.Rotations {
		data := r.encode()
		records[i] = record{data: data, size: len(data), node: r.NodeID, first: r.NodeID}
	}
	return drafts(PageRotations, pack(records, pageCapacity, 81))
}

func (g *Graph) renewalDrafts() []draft {
	records := make([]record, len(g.Renewals))
	for i, r := range g.Renewals {
		data := r.encode()
		records[i] = record{data: data, size: len(data), node: r.NodeID, first: r.NodeID}
	}
	return drafts(PageRenewals, pack(records, pageCapacity, 221))
}

// layout splits the graph into pages, in manifest order.
func (g *Graph) layout() []draft {
	return slices.Concat(
		g.memberDrafts(),
		g.directoryDrafts(),
		plain(PageRelays, g.Relays, Relay.encode),
		g.aclDrafts(),
		plain(PageRevocations, g.Revocations, Revocation.encode),
		plain(PageCAKeys, g.CAKeys, CAKey.encode),
		g.rotationDrafts(),
		plain(PageNames, g.Names, Name.encode),
		g.renewalDrafts(),
		plain(PageSuspensions, g.Suspensions, Suspension.encode),
	)
}

// seal numbers and hashes the pages and enforces the size limits.
func seal(layout []draft) ([]Page, error) {
	if len(layout) > maxPages {
		return nil, graphError("too many pages")
	}
	pages := make([]Page, 0, len(layout))
	index, total := 0, 0
	for i, d := range layout {
		if i > 0 && layout[i-1].kind == d.kind {
			index++
		} else {
			index = 0
		}
		data := le16(le16([]byte{byte(d.kind)}, count16(index)), count16(d.count))
		data = append(data, d.body...)
		total += len(data)
		if len(data) > maxPageLen || total > maxTotalPageBytes {
			return nil, graphError("page size limit")
		}
		page := Page{Kind: d.kind, Index: count16(index), Data: data, Hash: digest("page", data), firstID: d.firstID}
		if d.kind.hasRCHash() {
			page.rcHash = digest("rcpage", le16([]byte{byte(d.kind)}, page.Index), d.projection)
		}
		pages = append(pages, page)
	}
	return pages, nil
}

func (g *Graph) flags() byte {
	if g.NativeOnly {
		return flagNativeOnly
	}
	return 0
}

// rcDigest covers the root controlled content (§11.2 item 4).
func (g *Graph) rcDigest(pages []Page) [32]byte {
	var items []byte
	count := 0
	for _, p := range pages {
		if !p.Kind.rootControlled() {
			continue
		}
		reference := p.Hash
		if p.Kind.hasRCHash() {
			reference = p.rcHash
		}
		items = append(le16(append(items, byte(p.Kind)), p.Index), reference[:]...)
		count++
	}
	return digest("rcdigest", g.NetworkID[:], []byte{g.flags()}, le16(nil, count16(count)), items)
}

// rsDigest covers the revocations and suspensions written no later than
// rcVersion.
func (g *Graph) rsDigest(rcVersion uint64) [32]byte {
	var revocations, suspensions []byte
	r, s := uint32(0), uint32(0)
	for _, item := range g.Revocations {
		if item.Since <= rcVersion {
			revocations = append(revocations, item.encode()...)
			r++
		}
	}
	for _, item := range g.Suspensions {
		if item.Since <= rcVersion {
			suspensions = append(suspensions, item.encode()...)
			s++
		}
	}
	return digest("rsdigest", g.NetworkID[:], le32(nil, r), revocations, le32(nil, s), suspensions)
}

// rootFields are rc_version, rc_digest, rs_digest and rc_signed_at.
func (g *Graph) rootFields(pages []Page) (version uint64, rc, rs [32]byte, signedAt uint64) {
	if g.Root == nil {
		return 0, rc, rs, 0
	}
	return g.Root.Version, g.rcDigest(pages), g.rsDigest(g.Root.Version), g.Root.SignedAt
}

func (g *Graph) rootMessage(pages []Page) []byte {
	version, rc, rs, signedAt := g.rootFields(pages)
	return domain("graph-root", g.NetworkID[:], le64(nil, version), le64(nil, signedAt), rc[:], rs[:])
}

// manifest is the signed part of the manifest: everything before sig_count.
func (g *Graph) manifest(pages []Page) []byte {
	version, rc, rs, signedAt := g.rootFields(pages)
	b := []byte{'M', 'N', 'G', '1', 1, g.flags(), 0, 0}
	b = append(b, g.NetworkID[:]...)
	b = le64(le64(le64(b, g.Version), g.IssuedAt), g.ValidUntil)
	b = le64(b, version)
	b = append(append(b, rc[:]...), rs[:]...)
	b = le16(le64(b, signedAt), count16(len(pages)))
	for _, p := range pages {
		b = le16(append(b, byte(p.Kind)), p.Index)
		b = le32(le32(b, p.firstID), count32(len(p.Data)))
		b = append(b, p.Hash[:]...)
		if p.Kind.hasRCHash() {
			b = append(b, p.rcHash[:]...)
		}
	}
	return b
}

// RootMessage is what the offline root signs for this graph. Root.Version and
// Root.SignedAt must be set; Root.Signature is not used.
func (g *Graph) RootMessage() ([]byte, error) {
	if g.Root == nil {
		return nil, graphError("no root attestation")
	}
	if err := g.Validate(); err != nil {
		return nil, err
	}
	pages, err := seal(g.layout())
	if err != nil {
		return nil, err
	}
	return g.rootMessage(pages), nil
}

// Sign validates the graph, splits it into pages and signs the manifest with
// the network CA key listed under keyID.
//
// Replicas must sign a version once and share the result: equal content signed
// with equal keys yields equal bytes here, but differing timestamps do not.
//
// The directory record of this network must carry the hash of the signing key
// (§11.4 item 8): a node that moves here pins it and gives up on a mismatch.
func (g *Graph) Sign(keyID uint8, ca ed25519.PrivateKey) (*SignedGraph, error) {
	if err := g.Validate(); err != nil {
		return nil, err
	}
	signed, err := g.sign(g.layout(), keyID, ca)
	if err != nil {
		return nil, err
	}
	for _, region := range g.Regions {
		if region.NetworkID == g.NetworkID && region.CAKeyHash != CAKeyHash(ed25519.PublicKey(ca[ed25519.SeedSize:])) {
			return nil, graphError("the directory lists another CA key for this network")
		}
	}
	return signed, nil
}

// sign encodes a given page layout.
func (g *Graph) sign(layout []draft, keyID uint8, ca ed25519.PrivateKey) (*SignedGraph, error) {
	if len(ca) != ed25519.PrivateKeySize {
		return nil, ErrSignerKey
	}
	listed := slices.IndexFunc(g.CAKeys, func(k CAKey) bool {
		return k.ID == keyID && k.Public.Equal(ca.Public())
	})
	if listed < 0 {
		return nil, graphError(fmt.Sprintf("signing key %d is not in the CA key page", keyID))
	}
	if g.CAKeys[listed].NotAfter < g.IssuedAt {
		return nil, graphError(fmt.Sprintf("signing key %d expired before this version", keyID))
	}
	pages, err := seal(layout)
	if err != nil {
		return nil, err
	}
	signed := g.manifest(pages)
	out := &SignedGraph{Hash: digest("manifest", signed), Pages: pages}
	signature, err := signDomain(ca, domain("graph", signed))
	if err != nil {
		return nil, err
	}
	signatures := append([]byte{0, keyID}, signature...)
	count := byte(1)
	if g.Root != nil {
		if err := Verify(g.Root.Public, g.rootMessage(pages), g.Root.Signature); err != nil {
			return nil, fmt.Errorf("%w: root signature: %w", ErrGraph, err)
		}
		signatures = append(append(signatures, 1, 0), g.Root.Signature...)
		count = 2
	}
	out.Manifest = append(append(signed, count), signatures...)
	if len(out.Manifest) > maxManifestLen {
		return nil, graphError("manifest size limit")
	}
	return out, nil
}
