package wire

import (
	"crypto/ed25519"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"net/netip"
	"slices"
)

// ErrCertificate reports a certificate that breaks a rule of §2.2.
var ErrCertificate = errors.New("mesh native: invalid certificate")

// Role bits (§2.3). RoleAccess excludes the others.
const (
	RoleAccess uint8 = 1
	RoleFull   uint8 = 2
	RoleBorder uint8 = 4
	RoleRelay  uint8 = 8
)

// Capability bits (§2.3).
const (
	CapNativeOnly  uint32 = 1
	CapWaypoint    uint32 = 2
	CapExtBridge   uint32 = 4
	CapHostGateway uint32 = 8
	CapReflect     uint32 = 16
	CapLowPower    uint32 = 32

	capsDefined uint32 = 0x3f
)

const (
	certVersion      = 1
	signatureLen     = 64
	minCertLen       = 204
	maxCertLen       = 768
	maxGroups        = 16
	maxCertPrefixes  = 12
	reservedGroup    = 0xffff
	minCertLifetime  = 3600
	maxCertLifetime  = 30 * 24 * 3600
	maxInstanceIDLen = 64
)

// Certificate is the content of a node certificate (§2.2). The zero netip.Addr
// (or the unspecified address) means no virtual address of that family.
type Certificate struct {
	CAKeyID        uint8
	NetworkID      [16]byte
	NodeID         uint32
	InstanceID     string
	StaticPublic   [32]byte
	SignPublic     [32]byte
	Region         string
	Role           uint8
	Groups         []uint16
	AllowedSources []netip.Prefix
	Advertise      []netip.Prefix
	Caps           uint32
	VAddr4         netip.Addr
	VAddr6         netip.Addr
	NotBefore      uint64
	NotAfter       uint64
	Generation     uint32
}

// CertificateHashes are the three digests a member record keeps (§2.2).
type CertificateHashes struct {
	Cert [32]byte
	Core [32]byte
	Auth [32]byte
}

func validRole(role uint8) bool {
	switch role {
	case RoleAccess, RoleFull, RoleFull | RoleBorder, RoleFull | RoleRelay,
		RoleFull | RoleBorder | RoleRelay, RoleRelay:
		return true
	}
	return false
}

func validInstanceID(id string) bool {
	if id == "" || len(id) > maxInstanceIDLen || id[0] == '-' {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '-' {
			return false
		}
	}
	return true
}

func present(a netip.Addr) bool { return a.IsValid() && !a.IsUnspecified() }

func certificateError(reason string) error { return fmt.Errorf("%w: %s", ErrCertificate, reason) }

// Validate applies the canonical rules of §2.2.
func (c *Certificate) Validate() error {
	switch {
	case c.NodeID == 0:
		return certificateError("node id 0")
	case !validInstanceID(c.InstanceID):
		return certificateError("instance id")
	case !isRegionCode(c.Region):
		return certificateError("region code")
	case CheckStaticKey(c.StaticPublic[:]) != nil:
		return certificateError("static public key")
	case CheckSigningKey(c.SignPublic[:]) != nil:
		return certificateError("signing public key")
	case len(c.Groups) > maxGroups || !slices.IsSorted(c.Groups) ||
		len(slices.Compact(slices.Clone(c.Groups))) != len(c.Groups) ||
		slices.Contains(c.Groups, reservedGroup):
		return certificateError("group list")
	case !checkPrefixes(c.AllowedSources, maxCertPrefixes):
		return certificateError("allowed source list")
	case !checkPrefixes(c.Advertise, maxCertPrefixes):
		return certificateError("advertise list")
	case c.NotAfter <= c.NotBefore || c.NotAfter-c.NotBefore < minCertLifetime ||
		c.NotAfter-c.NotBefore > maxCertLifetime:
		return certificateError("validity period")
	}
	if err := c.validateRole(); err != nil {
		return err
	}
	return c.validateAddresses()
}

// validateRole applies the cross field rules of §2.2 rules 5, 7, 8 and 9.
func (c *Certificate) validateRole() error {
	if !validRole(c.Role) || c.Caps&^capsDefined != 0 {
		return certificateError("role or capabilities")
	}
	if c.Role == RoleAccess &&
		(len(c.Advertise) != 0 || c.Caps&CapNativeOnly == 0 || c.Caps&^(CapNativeOnly|CapLowPower) != 0) {
		return certificateError("access node restrictions")
	}
	if c.Caps&(CapExtBridge|CapHostGateway) != 0 && c.Role&RoleFull == 0 {
		return certificateError("capability requires a full node")
	}
	for _, p := range c.Advertise {
		if !containsPrefix(c.AllowedSources, p) {
			return certificateError("advertised prefix outside the allowed sources")
		}
		if sharedBlock.Contains(p.Addr()) && (c.Caps&CapExtBridge == 0 || p.Bits() != 32) {
			return certificateError("shared address advertisement")
		}
	}
	return nil
}

// validateAddresses applies §2.2 rule 10.
func (c *Certificate) validateAddresses() error {
	if c.VAddr4.IsValid() && !c.VAddr4.Is4() {
		return certificateError("IPv4 virtual address")
	}
	if c.VAddr6.IsValid() && (!c.VAddr6.Is6() || c.VAddr6.Zone() != "") {
		return certificateError("IPv6 virtual address")
	}
	if !present(c.VAddr4) && !present(c.VAddr6) {
		return certificateError("no virtual address")
	}
	for _, a := range []netip.Addr{c.VAddr4, c.VAddr6} {
		if present(a) && (!privateAddress(a) || !containsAddr(c.AllowedSources, a)) {
			return certificateError("virtual address not covered")
		}
	}
	return nil
}

func appendAddr4(b []byte, a netip.Addr) []byte {
	var v [4]byte
	if a.IsValid() {
		v = a.As4()
	}
	return append(b, v[:]...)
}

func appendAddr6(b []byte, a netip.Addr) []byte {
	var v [16]byte
	if a.IsValid() {
		v = a.As16()
	}
	return append(b, v[:]...)
}

// body is the certificate without its signature.
func (c *Certificate) body() []byte {
	b := []byte{certVersion, c.CAKeyID, 0, 0}
	b = append(b, c.NetworkID[:]...)
	b = le32(b, c.NodeID)
	b = appendCounted(b, c.InstanceID)
	b = append(b, c.StaticPublic[:]...)
	b = append(b, c.SignPublic[:]...)
	b = appendCounted(b, c.Region)
	b = append(b, c.Role, count8(len(c.Groups)))
	for _, group := range c.Groups {
		b = le16(b, group)
	}
	b = appendPrefixes(b, c.AllowedSources)
	b = appendPrefixes(b, c.Advertise)
	b = le32(b, c.Caps)
	b = appendAddr4(b, c.VAddr4)
	b = appendAddr6(b, c.VAddr6)
	b = le64(b, c.NotBefore)
	b = le64(b, c.NotAfter)
	b = le32(b, c.Generation)
	binary.LittleEndian.PutUint16(b[2:4], count16(len(b)-4))
	return b
}

// Sign validates the certificate and returns its signed wire form. ca is the
// network CA key that CAKeyID names.
//
// The last generation is refused: no later certificate could replace it, and a
// revocation by generation could not single it out, because min_generation
// 0xffffffff revokes the whole node (§2.7).
func (c *Certificate) Sign(ca ed25519.PrivateKey) ([]byte, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	if c.Generation == math.MaxUint32 {
		return nil, certificateError("generation")
	}
	b := c.body()
	signature, err := signDomain(ca, domain("cert", b))
	if err != nil {
		return nil, err
	}
	return append(b, signature...), nil
}

// VerifyCertificate decodes a certificate and checks the CA signature. It
// does not check the validity period against a clock.
func VerifyCertificate(wire []byte, ca ed25519.PublicKey) (*Certificate, error) {
	c, err := DecodeCertificate(wire)
	if err != nil {
		return nil, err
	}
	split := len(wire) - signatureLen
	if err := Verify(ca, domain("cert", wire[:split]), wire[split:]); err != nil {
		return nil, err
	}
	return c, nil
}

// HashCertificate returns the three digests of a well formed certificate.
func HashCertificate(wire []byte) (CertificateHashes, error) {
	c, err := DecodeCertificate(wire)
	if err != nil {
		return CertificateHashes{}, err
	}
	hashes := CertificateHashes{Cert: digest("certhash", wire)}
	masked := slices.Clone(wire)
	n := len(masked)
	// ca_key_id, then not_before, not_after, generation and signature, which
	// end the certificate.
	masked[1] = 0
	clear(masked[n-signatureLen-4-8-8:])
	hashes.Core = digest("corehash", masked)
	keys := 25 + len(c.InstanceID)
	clear(masked[keys : keys+64])
	hashes.Auth = digest("authhash", masked)
	return hashes, nil
}
