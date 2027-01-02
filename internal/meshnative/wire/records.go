package wire

import (
	"bytes"
	"cmp"
	"crypto/ed25519"
	"net/netip"
	"strings"
)

// Member flag bits (§11.2).
const (
	MemberNative  uint8 = 1
	MemberCompat  uint8 = 2
	MemberTransit uint8 = 4
)

// Endpoint carriers.
const (
	CarrierUDP  uint8 = 1
	CarrierTCP  uint8 = 2
	CarrierQUIC uint8 = 3
)

// Endpoint is a reachability hint. List order is preference order.
type Endpoint struct {
	Carrier uint8
	Addr    netip.AddrPort
}

// Member is a member record. Its status byte is not a field: it follows from
// Graph.Suspensions. A record without MemberNative has no certificate: Role,
// Caps, the keys and the hashes stay zero and MemberCompat is set.
type Member struct {
	NodeID       uint32
	Flags        uint8
	Role         uint8
	Caps         uint32
	StaticPublic [32]byte
	SignPublic   [32]byte
	Hashes       CertificateHashes
	VAddr4       netip.Addr
	VAddr6       netip.Addr
	Hostname     string
	// CompatStaticKey is encoded only with MemberCompat.
	CompatStaticKey [32]byte
	Endpoints       []Endpoint
	// Advertise lists the enabled advertised prefixes.
	Advertise []netip.Prefix
}

// MemberFromCertificate fills the fields of a native member record that the
// member's current certificate decides.
func MemberFromCertificate(wire []byte) (Member, error) {
	c, err := DecodeCertificate(wire)
	if err != nil {
		return Member{}, err
	}
	hashes, err := HashCertificate(wire)
	if err != nil {
		return Member{}, err
	}
	return Member{
		NodeID: c.NodeID, Flags: MemberNative, Role: c.Role, Caps: c.Caps,
		StaticPublic: c.StaticPublic, SignPublic: c.SignPublic, Hashes: hashes,
		VAddr4: c.VAddr4, VAddr6: c.VAddr6,
	}, nil
}

// Border is a border node of the region directory.
type Border struct {
	NodeID       uint32
	StaticPublic [32]byte
	Endpoints    []Endpoint
}

// Region is a region directory record. Regions ascend by Code; the graph's own
// network must be listed.
type Region struct {
	Code      string
	NetworkID [16]byte
	CAKeyHash [32]byte
	Subnets   []netip.Prefix
	Borders   []Border
}

// Relay is a relay hint. Relays ascend by NodeID.
type Relay struct {
	NodeID uint32
	Region string
}

// Rule actions (§12.2).
const (
	ActionAllow uint8 = 0
	ActionDeny  uint8 = 1
)

// PortRange is an inclusive destination port range.
type PortRange struct{ Low, High uint16 }

// Rule is an access rule. Empty lists mean any.
type Rule struct {
	Action      uint8
	Protocol    uint8
	ForwardedOK bool
	SrcGroups   []uint16
	DstGroups   []uint16
	SrcPrefixes []netip.Prefix
	DstPrefixes []netip.Prefix
	Ports       []PortRange
}

// ACL is the access list; rules keep their order.
type ACL struct {
	DefaultAllow bool
	Rules        []Rule
}

// Revocation types.
const (
	RevokeNode uint8 = 0
	RevokeKey  uint8 = 1
)

// Revocation is a revocation item: a node below MinGeneration (RevokeNode) or
// a static key hash (RevokeKey). Since is the graph version that first listed
// it and never changes afterwards.
type Revocation struct {
	Type          uint8
	NodeID        uint32
	MinGeneration uint32
	KeyHash       [16]byte
	Since         uint64
}

// CompareRevocation is the canonical order: type, then node and generation or
// hash bytes. Since is not part of it.
func CompareRevocation(a, b Revocation) int {
	if a.Type != b.Type {
		return cmp.Compare(a.Type, b.Type)
	}
	if a.Type == RevokeNode {
		return cmp.Or(cmp.Compare(a.NodeID, b.NodeID), cmp.Compare(a.MinGeneration, b.MinGeneration))
	}
	return bytes.Compare(a.KeyHash[:], b.KeyHash[:])
}

// Suspension suspends a member; Since is as for Revocation.
type Suspension struct {
	NodeID uint32
	Since  uint64
}

// CAKey is a network CA key. Keys ascend by ID.
type CAKey struct {
	ID       uint8
	Public   ed25519.PublicKey
	NotAfter uint64
}

// Rotation keeps the certificate and keys a member rotated away from
// acceptable (§2.6). Rotations ascend by NodeID, then PrevCertHash.
type Rotation struct {
	NodeID           uint32
	PrevCertHash     [32]byte
	PrevStaticPublic [32]byte
	PrevSignPublic   [32]byte
}

// Renewal keeps the certificate a member renewed acceptable, in the same
// order as Rotation.
type Renewal struct {
	NodeID       uint32
	PrevCertHash [32]byte
}

// Name is an administrator assigned name of a /32 or /128 address. Names
// ascend by owner, address and label.
type Name struct {
	OwnerNode uint32
	Address   netip.Prefix
	Label     string
}

func compareName(a, b Name) int {
	return cmp.Or(cmp.Compare(a.OwnerNode, b.OwnerNode), ComparePrefix(a.Address, b.Address),
		strings.Compare(a.Label, b.Label))
}

func appendEndpoints(b []byte, list []Endpoint) []byte {
	b = append(b, count8(len(list)))
	for _, e := range list {
		family, address := addr16(e.Addr.Addr())
		b = append(append(b, e.Carrier, family), address[:]...)
		b = le16(b, e.Addr.Port())
	}
	return b
}

// encode returns the record and its root controlled projection: the record
// without status, cert_hash and endpoints (§11.2).
func (m *Member) encode(suspended bool) (record, projection []byte) {
	head := le32(nil, m.NodeID)
	identity := append([]byte{m.Flags, m.Role}, le32(nil, m.Caps)...)
	identity = append(append(identity, m.StaticPublic[:]...), m.SignPublic[:]...)
	tail := append(append([]byte{}, m.Hashes.Core[:]...), m.Hashes.Auth[:]...)
	tail = appendAddr6(appendAddr4(tail, m.VAddr4), m.VAddr6)
	tail = appendCounted(tail, m.Hostname)
	if m.Flags&MemberCompat != 0 {
		tail = append(tail, m.CompatStaticKey[:]...)
	}
	advertise := appendPrefixes(nil, m.Advertise)

	status := byte(0)
	if suspended {
		status = 1
	}
	record = append(append(append([]byte{}, head...), status), identity...)
	record = append(append(record, m.Hashes.Cert[:]...), tail...)
	record = append(appendEndpoints(record, m.Endpoints), advertise...)
	projection = append(append(append(head, identity...), tail...), advertise...)
	return record, projection
}

func (r *Region) encode() (record, projection []byte) {
	fixed := appendCounted(nil, r.Code)
	fixed = append(append(fixed, r.NetworkID[:]...), r.CAKeyHash[:]...)
	fixed = append(appendPrefixes(fixed, r.Subnets), count8(len(r.Borders)))
	record = append([]byte{}, fixed...)
	projection = fixed
	for _, border := range r.Borders {
		identity := append(le32(nil, border.NodeID), border.StaticPublic[:]...)
		record = appendEndpoints(append(record, identity...), border.Endpoints)
		projection = append(projection, identity...)
	}
	return record, projection
}

func (r Relay) encode() []byte { return appendCounted(le32(nil, r.NodeID), r.Region) }

func (r *Rule) encode() []byte {
	forwarded := byte(0)
	if r.ForwardedOK {
		forwarded = 1
	}
	b := []byte{r.Action, r.Protocol, forwarded}
	for _, groups := range [][]uint16{r.SrcGroups, r.DstGroups} {
		b = append(b, count8(len(groups)))
		for _, group := range groups {
			b = le16(b, group)
		}
	}
	b = appendPrefixes(appendPrefixes(b, r.SrcPrefixes), r.DstPrefixes)
	b = append(b, count8(len(r.Ports)))
	for _, port := range r.Ports {
		b = le16(le16(b, port.Low), port.High)
	}
	return b
}

// encode is the full item, as pages and rs_digest carry it.
func (r Revocation) encode() []byte {
	b := []byte{r.Type}
	if r.Type == RevokeNode {
		b = le32(le32(b, r.NodeID), r.MinGeneration)
	} else {
		b = append(b, r.KeyHash[:]...)
	}
	return le64(b, r.Since)
}

func (s Suspension) encode() []byte { return le64(le32(nil, s.NodeID), s.Since) }

func (k CAKey) encode() []byte { return le64(append([]byte{k.ID}, k.Public...), k.NotAfter) }

func (r Rotation) encode() []byte {
	b := append(le32(nil, r.NodeID), 1)
	b = append(append(b, r.PrevCertHash[:]...), r.PrevStaticPublic[:]...)
	return append(b, r.PrevSignPublic[:]...)
}

func (r Renewal) encode() []byte { return append(append(le32(nil, r.NodeID), 0), r.PrevCertHash[:]...) }

func (n Name) encode() []byte {
	return appendCounted(appendPrefix(le32(nil, n.OwnerNode), n.Address), n.Label)
}
