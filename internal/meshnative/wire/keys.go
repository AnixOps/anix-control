package wire

import (
	"bytes"
	"crypto/ed25519"
	"errors"
	"math/big"
	"slices"
	"sync"

	"golang.org/x/crypto/blake2s"
)

// Key and signature failures.
var (
	ErrPublicKey = errors.New("mesh native: inadmissible public key")
	ErrSignature = errors.New("mesh native: invalid signature")
	ErrSignerKey = errors.New("mesh native: malformed signing private key")
)

// Edwards25519 arithmetic for the admission of public values (§2.2 rule 11).
// The standard library does not export its point type. Only public keys and
// signature commitments pass through here, so it need not run in constant
// time.
var (
	fieldP     = new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 255), big.NewInt(19))
	groupOrder = mustBig("7237005577332262213973186563042994240857116359379907606001950938285454250989")
	curveD     = fieldMul(big.NewInt(-121665), new(big.Int).ModInverse(big.NewInt(121666), fieldP))
	sqrtMinus1 = new(big.Int).Exp(big.NewInt(2), new(big.Int).Rsh(new(big.Int).Sub(fieldP, big.NewInt(1)), 2), fieldP)
)

// edPoint is a point in extended coordinates: x = X/Z, y = Y/Z, T = XY/Z.
type edPoint struct{ x, y, z, t *big.Int }

func mustBig(s string) *big.Int {
	v, ok := new(big.Int).SetString(s, 10)
	if !ok {
		panic("wire: bad constant")
	}
	return v
}

func fieldMul(a, b *big.Int) *big.Int { return new(big.Int).Mod(new(big.Int).Mul(a, b), fieldP) }
func fieldAdd(a, b *big.Int) *big.Int { return new(big.Int).Mod(new(big.Int).Add(a, b), fieldP) }
func fieldSub(a, b *big.Int) *big.Int { return new(big.Int).Mod(new(big.Int).Sub(a, b), fieldP) }

func identityPoint() edPoint {
	return edPoint{new(big.Int), big.NewInt(1), big.NewInt(1), new(big.Int)}
}

func (a edPoint) add(b edPoint) edPoint {
	minus := fieldMul(fieldSub(a.y, a.x), fieldSub(b.y, b.x))
	plus := fieldMul(fieldAdd(a.y, a.x), fieldAdd(b.y, b.x))
	cross := fieldMul(fieldMul(big.NewInt(2), curveD), fieldMul(a.t, b.t))
	scales := fieldMul(big.NewInt(2), fieldMul(a.z, b.z))
	e, f := fieldSub(plus, minus), fieldSub(scales, cross)
	g, h := fieldAdd(scales, cross), fieldAdd(plus, minus)
	return edPoint{fieldMul(e, f), fieldMul(g, h), fieldMul(f, g), fieldMul(e, h)}
}

func (a edPoint) multiply(scalar *big.Int) edPoint {
	result := identityPoint()
	for i := scalar.BitLen() - 1; i >= 0; i-- {
		result = result.add(result)
		if scalar.Bit(i) == 1 {
			result = result.add(a)
		}
	}
	return result
}

func (a edPoint) isIdentity() bool { return a.x.Sign() == 0 && a.y.Cmp(a.z) == 0 }

func littleEndianInt(b []byte) *big.Int {
	reversed := slices.Clone(b)
	slices.Reverse(reversed)
	return new(big.Int).SetBytes(reversed)
}

// decodePoint accepts only the canonical encoding of a curve point.
func decodePoint(encoded []byte) (edPoint, bool) {
	if len(encoded) != 32 {
		return edPoint{}, false
	}
	y := littleEndianInt(encoded)
	sign := y.Bit(255)
	y.SetBit(y, 255, 0)
	if y.Cmp(fieldP) >= 0 {
		return edPoint{}, false
	}
	one := big.NewInt(1)
	ySquared := fieldMul(y, y)
	denominator := new(big.Int).ModInverse(fieldAdd(fieldMul(curveD, ySquared), one), fieldP)
	if denominator == nil {
		return edPoint{}, false
	}
	xSquared := fieldMul(fieldSub(ySquared, one), denominator)
	exponent := new(big.Int).Rsh(new(big.Int).Add(fieldP, big.NewInt(3)), 3)
	x := new(big.Int).Exp(xSquared, exponent, fieldP)
	if fieldMul(x, x).Cmp(xSquared) != 0 {
		x = fieldMul(x, sqrtMinus1)
	}
	if fieldMul(x, x).Cmp(xSquared) != 0 || (x.Sign() == 0 && sign == 1) {
		return edPoint{}, false
	}
	if x.Bit(0) != sign {
		x = fieldSub(new(big.Int), x)
	}
	return edPoint{x, y, one, fieldMul(x, y)}, true
}

// admitted remembers the keys that passed the subgroup check: a graph with
// thousands of members is published repeatedly (§2.2 asks to check once).
var admitted = struct {
	sync.Mutex
	keys map[[32]byte]struct{}
}{keys: map[[32]byte]struct{}{}}

const admittedCacheLimit = 1 << 14

// CheckSigningKey admits an Ed25519 public key (§2.2 rule 11): canonical, not
// the identity and in the prime order subgroup. Small order and mixed order
// points are refused.
func CheckSigningKey(public []byte) error {
	if len(public) != ed25519.PublicKeySize {
		return ErrPublicKey
	}
	key := [32]byte(public)
	admitted.Lock()
	_, known := admitted.keys[key]
	admitted.Unlock()
	if known {
		return nil
	}
	point, ok := decodePoint(public)
	if !ok || point.isIdentity() || !point.multiply(groupOrder).isIdentity() {
		return ErrPublicKey
	}
	admitted.Lock()
	defer admitted.Unlock()
	if len(admitted.keys) >= admittedCacheLimit {
		clear(admitted.keys)
	}
	admitted.keys[key] = struct{}{}
	return nil
}

// lowOrderX25519 are the five small order u coordinates of §2.2 rule 11.
var lowOrderX25519 = func() [][]byte {
	encode := func(u *big.Int) []byte {
		out := u.FillBytes(make([]byte, 32))
		slices.Reverse(out)
		return out
	}
	return [][]byte{
		encode(big.NewInt(0)),
		encode(big.NewInt(1)),
		encode(mustBig("325606250916557431795983626356110631294008115727848805560023387167927233504")),
		encode(mustBig("39382357235489614581723060781553021112529911719440698176882885853963445705823")),
		encode(new(big.Int).Sub(fieldP, big.NewInt(1))),
	}
}()

// CheckStaticKey admits an X25519 public key (§2.2 rule 11): canonical (u < p)
// and not of small order.
func CheckStaticKey(public []byte) error {
	if len(public) != 32 || littleEndianInt(public).Cmp(fieldP) >= 0 {
		return ErrPublicKey
	}
	for _, point := range lowOrderX25519 {
		if bytes.Equal(public, point) {
			return ErrPublicKey
		}
	}
	return nil
}

// signDomain signs with a private key whose two halves belong together. The
// public half enters the signature hash, so a damaged or mixed up key would
// yield signatures that no node accepts and that can reveal the private half.
func signDomain(key ed25519.PrivateKey, message []byte) ([]byte, error) {
	if len(key) != ed25519.PrivateKeySize || !key.Equal(ed25519.NewKeyFromSeed(key.Seed())) {
		return nil, ErrSignerKey
	}
	return ed25519.Sign(key, message), nil
}

// Verify checks one Ed25519 signature with the rules of §2.2: an admitted key,
// S < L, a canonical commitment that is not of small order and the
// uncofactored equation.
func Verify(public, message, signature []byte) error {
	if err := CheckSigningKey(public); err != nil {
		return err
	}
	if len(signature) != ed25519.SignatureSize {
		return ErrSignature
	}
	commitment, ok := decodePoint(signature[:32])
	if !ok || commitment.multiply(big.NewInt(8)).isIdentity() {
		return ErrSignature
	}
	// The standard library requires S < L and compares [S]B - [k]A with the
	// commitment bytes, without the cofactor.
	if !ed25519.Verify(public, message, signature) {
		return ErrSignature
	}
	return nil
}

// CAKeyHash is the hash of a network CA public key that enrollment credentials
// and the region directory carry (§11.4 item 8): no domain label.
func CAKeyHash(public ed25519.PublicKey) [32]byte { return blake2s.Sum256(public) }

// StaticKeyHash is the key of a revocation by static public key (§2.7).
func StaticKeyHash(public [32]byte) [16]byte {
	sum := blake2s.Sum256(public[:])
	return [16]byte(sum[:16])
}
