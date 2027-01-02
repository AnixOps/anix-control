package wire

import (
	"crypto/ed25519"
	"encoding/hex"
	"fmt"
	"math/big"
	"net/netip"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func prefixes(values ...string) []netip.Prefix {
	var out []netip.Prefix
	for _, v := range values {
		out = append(out, netip.MustParsePrefix(v))
	}
	return out
}

// typical mirrors the Certificate defaults of reference.py.
func typical(changes ...func(*Certificate)) Certificate {
	c := Certificate{
		CAKeyID: 7, NetworkID: [16]byte([]byte("mesh-vector-net1")), NodeID: 0x01020304,
		InstanceID: "sample-node", StaticPublic: small32(9), SignPublic: vectorPublic("member"),
		Region: "r01", Role: RoleFull, Groups: []uint16{0x1234}, AllowedSources: prefixes("10.20.0.0/16"),
		Caps: 1, VAddr4: netip.MustParseAddr("10.20.4.5"),
		NotBefore: vectorStart, NotAfter: vectorStart + 3600, Generation: 3,
	}
	for _, change := range changes {
		change(&c)
	}
	return c
}

// doubledStatic is a second X25519 coordinate: Montgomery doubling of u = 9.
func doubledStatic() [32]byte {
	u := big.NewInt(9)
	square := new(big.Int).Sub(new(big.Int).Mul(u, u), big.NewInt(1))
	square.Mul(square, square)
	denominator := new(big.Int).Mul(u, u)
	denominator.Add(denominator, new(big.Int).Mul(big.NewInt(486662), u))
	denominator.Add(denominator, big.NewInt(1))
	denominator.Mul(denominator, new(big.Int).Mul(big.NewInt(4), u))
	return little32(fieldMul(square, new(big.Int).ModInverse(denominator, fieldP)))
}

func positives() map[string]Certificate {
	maximum := func(c *Certificate) {
		c.InstanceID = "A1" + strings.Repeat("-x", 31)
		c.Region = "regionsample0001"
		c.Groups = nil
		for g := uint16(0x100); g < 0x110; g++ {
			c.Groups = append(c.Groups, g)
		}
		c.AllowedSources = prefixes("10.0.0.0/8", "10.20.0.0/16", "10.21.0.0/16", "100.64.1.0/24",
			"172.16.0.0/12", "172.17.0.0/16", "192.168.0.0/16", "192.168.20.0/24",
			"fc00::/7", "fc00::/8", "fd00::/8", "fd00:1::/32")
		c.Advertise = prefixes("10.20.1.0/24", "10.21.1.0/24", "100.64.1.16/32", "172.16.4.0/24",
			"172.17.5.0/24", "192.168.1.0/24", "192.168.20.0/24", "fc00::/8",
			"fc00:1::/32", "fd00::/8", "fd00:1::/32", "fd00:1::/48")
		c.Role, c.Caps = 0x0e, 0x3f
		c.VAddr6 = netip.MustParseAddr("fd00:1::7")
		c.NotAfter = vectorStart + 2592000
	}
	rotated := func(static, signing bool) func(*Certificate) {
		return func(c *Certificate) {
			if static {
				c.StaticPublic = doubledStatic()
			}
			if signing {
				c.SignPublic = vectorPublic("rotated member")
			}
			c.Generation, c.NotBefore, c.NotAfter = 4, vectorStart+60, vectorStart+7200
		}
	}
	role := func(role uint8, caps uint32) Certificate {
		return typical(func(c *Certificate) { c.Role, c.Caps = role, caps })
	}
	return map[string]Certificate{
		"minimum_valid": typical(func(c *Certificate) { c.InstanceID, c.Region, c.Groups = "a", "r", nil }),
		"typical":       typical(),
		"typical_renewed": typical(func(c *Certificate) {
			c.CAKeyID, c.Generation, c.NotBefore, c.NotAfter = 19, 4, vectorStart+120, vectorStart+7200
		}),
		"typical_rotated":     typical(rotated(true, true)),
		"signing_key_rotated": typical(rotated(false, true)),
		"static_key_rotated":  typical(rotated(true, false)),
		"typical_authorization_changed": typical(func(c *Certificate) {
			c.Groups, c.Generation = []uint16{0x1235}, 4
		}),
		"advertising":        typical(func(c *Certificate) { c.Advertise = prefixes("10.20.4.0/24") }),
		"maximum":            typical(maximum),
		"access_native_only": role(1, 1),
		"access_low_power":   role(1, 0x21),
		"full_border":        role(6, 0x10),
		"full_relay":         role(10, 0x02),
		"dedicated_relay":    role(8, 0x12),
		"ipv6_only": typical(func(c *Certificate) {
			c.VAddr4, c.VAddr6 = netip.Addr{}, netip.MustParseAddr("fd00:43::7")
			c.AllowedSources = prefixes("fd00:43::/48")
		}),
		"shared_source": typical(func(c *Certificate) {
			c.VAddr4, c.AllowedSources = netip.MustParseAddr("100.64.1.9"), prefixes("100.64.1.0/24")
		}),
	}
}

func signCertificate(t *testing.T, c Certificate) []byte {
	t.Helper()
	wire, err := c.Sign(vectorKey(fmt.Sprintf("CA %d", c.CAKeyID)))
	require.NoError(t, err)
	return wire
}

func TestCertificateVectors(t *testing.T) {
	built := positives()
	ca := map[byte]ed25519.PublicKey{
		7:  vectorKey("CA 7").Public().(ed25519.PublicKey),
		19: vectorKey("CA 19").Public().(ed25519.PublicKey),
	}
	accepted := 0
	for _, row := range rows(t, "v1.tsv") {
		name, wire := row[0], unhex(t, row[2])
		if row[1] == "reject" {
			_, err := DecodeCertificate(wire)
			assert.Error(t, err, name)
			continue
		}
		accepted++
		c, ok := built[name]
		require.True(t, ok, "no input for vector %s", name)
		assert.Equal(t, row[2], hex.EncodeToString(signCertificate(t, c)), name)
		hashes, err := HashCertificate(wire)
		require.NoError(t, err, name)
		assert.Equal(t, row[3], hex.EncodeToString(hashes.Cert[:]), name)
		assert.Equal(t, row[4], hex.EncodeToString(hashes.Core[:]), name)
		assert.Equal(t, row[5], hex.EncodeToString(hashes.Auth[:]), name)
		decoded, err := VerifyCertificate(wire, ca[c.CAKeyID])
		require.NoError(t, err, name)
		assert.Equal(t, signCertificate(t, c), signCertificate(t, *decoded), name)
	}
	assert.Equal(t, len(built), accepted)
}

// The V2 vectors cover the strict signature rules and the CA key admission.
func TestSignatureVectors(t *testing.T) {
	for _, row := range rows(t, "v2.tsv") {
		keys := map[uint8]ed25519.PublicKey{}
		for _, entry := range strings.Split(row[2], ",") {
			id, public, _ := strings.Cut(entry, "=")
			n, err := strconv.Atoi(id)
			require.NoError(t, err)
			keys[uint8(n)] = unhex(t, public)
		}
		wire := unhex(t, row[3])
		_, err := VerifyCertificate(wire, keys[wire[1]])
		assert.Equal(t, row[1] == "accept", err == nil, "%s: %v", row[0], err)
	}
}

// mixedOrderKey is an honest key plus the point of order two.
func mixedOrderKey(t *testing.T) [32]byte {
	t.Helper()
	good := vectorPublic("member")
	point, ok := decodePoint(good[:])
	require.True(t, ok)
	orderTwo := edPoint{big.NewInt(0), fieldSub(big.NewInt(0), big.NewInt(1)), big.NewInt(1), big.NewInt(0)}
	mixed := point.add(orderTwo)
	inverse := new(big.Int).ModInverse(mixed.z, fieldP)
	x, y := fieldMul(mixed.x, inverse), fieldMul(mixed.y, inverse)
	encoded := little32(y.SetBit(y, 255, x.Bit(0)))
	_, ok = decodePoint(encoded[:])
	require.True(t, ok, "the mixed order point is on the curve")
	return encoded
}

func TestCertificateSignRefuses(t *testing.T) {
	c := typical()
	mixed := append(append(ed25519.PrivateKey{}, vectorKey("CA 7")[:32]...), vectorKey("CA 19")[32:]...)
	for name, key := range map[string]ed25519.PrivateKey{"none": nil, "short": make([]byte, 32), "mixed halves": mixed} {
		_, err := c.Sign(key)
		assert.ErrorIs(t, err, ErrSignerKey, name)
	}
	c.Generation = 1<<32 - 1
	_, err := c.Sign(vectorKey("CA 7"))
	assert.ErrorIs(t, err, ErrCertificate)
}

// The subgroup check refuses small order, mixed order and non canonical keys.
func TestPublicKeyAdmission(t *testing.T) {
	good := vectorPublic("member")
	require.NoError(t, CheckSigningKey(good[:]))

	encoded := mixedOrderKey(t)

	for name, key := range map[string][32]byte{
		"zero":            {},
		"identity":        small32(1),
		"order two":       little32(new(big.Int).Sub(fieldP, big.NewInt(1))),
		"mixed order":     encoded,
		"non canonical y": little32(fieldP),
		"negative zero":   little32(new(big.Int).SetBit(big.NewInt(1), 255, 1)),
	} {
		assert.ErrorIs(t, CheckSigningKey(key[:]), ErrPublicKey, name)
	}
	assert.ErrorIs(t, CheckSigningKey(good[:31]), ErrPublicKey)

	for name, key := range map[string][32]byte{
		"zero": {}, "one": small32(1), "p": little32(fieldP),
		"p minus one": little32(new(big.Int).Sub(fieldP, big.NewInt(1))),
		"high bit":    little32(new(big.Int).SetBit(big.NewInt(9), 255, 1)),
	} {
		assert.ErrorIs(t, CheckStaticKey(key[:]), ErrPublicKey, name)
	}
}
