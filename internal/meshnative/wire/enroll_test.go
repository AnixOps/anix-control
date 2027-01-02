package wire

import (
	"crypto/ed25519"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func enrollRequest() EnrollRequest {
	return EnrollRequest{
		NetworkID: homeNetwork, InstanceID: "sample-node", StaticPublic: small32(9),
		SignPublic: vectorPublic("member"), RequestedGeneration: 1,
		CredentialID: [16]byte{1}, PanelNonce: [16]byte{2}, Timestamp: vectorStart,
	}
}

func signRequest(r EnrollRequest, key string) EnrollRequest {
	r.Signature = ed25519.Sign(vectorKey(key), r.SigningMessage())
	return r
}

// The kernel has no enrollment vectors yet: this pins the layout chosen here.
func TestEnrollEncoding(t *testing.T) {
	r := signRequest(enrollRequest(), "member")
	data := r.Encode()
	require.Len(t, data, 16+1+11+32+32+4+16+16+8+64)
	assert.Equal(t, append([]byte("mesh-native/1 enroll\x00"), data[:len(data)-64]...), r.SigningMessage())
	decoded, err := DecodeEnrollRequest(data)
	require.NoError(t, err)
	assert.Equal(t, &r, decoded)
	for _, bad := range [][]byte{data[:len(data)-1], append(data, 0), nil} {
		_, err := DecodeEnrollRequest(bad)
		assert.ErrorIs(t, err, ErrEnroll)
	}
}

func TestEnrollVerify(t *testing.T) {
	policy := EnrollPolicy{NetworkID: homeNetwork, Now: vectorStart + 300}
	first := signRequest(enrollRequest(), "member")
	require.NoError(t, first.Verify(policy))

	for name, change := range map[string]func(*EnrollRequest){
		"network":       func(r *EnrollRequest) { r.NetworkID = awayNetwork },
		"instance":      func(r *EnrollRequest) { r.InstanceID = "-x" },
		"stale":         func(r *EnrollRequest) { r.Timestamp = vectorStart - 1 },
		"future":        func(r *EnrollRequest) { r.Timestamp = vectorStart + 601 },
		"low order key": func(r *EnrollRequest) { r.StaticPublic = small32(1) },
		"identity key":  func(r *EnrollRequest) { r.SignPublic = small32(1) },
		"generation":    func(r *EnrollRequest) { r.RequestedGeneration = 1<<32 - 1 },
		"mixed order":   func(r *EnrollRequest) { r.SignPublic = mixedOrderKey(t) },
		"no credential": func(r *EnrollRequest) { r.CredentialID = [16]byte{} },
	} {
		r := enrollRequest()
		change(&r)
		r = signRequest(r, "member")
		assert.ErrorIs(t, r.Verify(policy), ErrEnroll, name)
	}
	tampered := first
	tampered.RequestedGeneration = 9
	assert.ErrorIs(t, tampered.Verify(policy), ErrSignature)
	extra := first
	extra.AuthSignature = first.Signature
	assert.ErrorIs(t, extra.Verify(policy), ErrEnroll)

	renewal := enrollRequest()
	renewal.CredentialID, renewal.RequestedGeneration = [16]byte{}, 4
	renewal = signRequest(renewal, "member")
	assert.ErrorIs(t, renewal.Verify(policy), ErrEnroll, "a renewal is no first enrollment")
	policy.Current = &EnrolledIdentity{SignPublic: vectorPublic("member"), Generation: 3}
	require.NoError(t, renewal.Verify(policy))
	assert.ErrorIs(t, first.Verify(policy), ErrEnroll, "a first enrollment is no renewal")
	policy.Current.Generation = 4
	assert.ErrorIs(t, renewal.Verify(policy), ErrEnroll)

	// A signing key rotation needs the old key's signature as well.
	policy.Current = &EnrolledIdentity{SignPublic: vectorPublic("member"), Generation: 3}
	rotation := renewal
	rotation.SignPublic = vectorPublic("rotated member")
	rotation = signRequest(rotation, "rotated member")
	assert.ErrorIs(t, rotation.Verify(policy), ErrSignature)
	rotation.AuthSignature = ed25519.Sign(vectorKey("rotated member"), rotation.SigningMessage())
	assert.ErrorIs(t, rotation.Verify(policy), ErrSignature)
	rotation.AuthSignature = ed25519.Sign(vectorKey("member"), rotation.SigningMessage())
	require.NoError(t, rotation.Verify(policy))
	decoded, err := DecodeEnrollRequest(rotation.Encode())
	require.NoError(t, err)
	assert.Equal(t, &rotation, decoded)
}

// An over-long instance id cannot be encoded with a wrong length byte.
func TestEncodeNeverTruncatesLengths(t *testing.T) {
	r := enrollRequest()
	r.InstanceID = strings.Repeat("a", 256)
	assert.Panics(t, func() { r.Encode() })
	assert.ErrorIs(t, r.Verify(EnrollPolicy{NetworkID: homeNetwork, Now: vectorStart}), ErrEnroll)
}
