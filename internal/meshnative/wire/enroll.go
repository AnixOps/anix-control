package wire

import (
	"errors"
	"fmt"
	"math"
)

// ErrEnroll reports an enrollment or renewal request the panel must refuse.
var ErrEnroll = errors.New("mesh native: invalid enrollment request")

// enrollSkew is the largest difference between the request time and the panel
// clock, in seconds (§2.9).
const enrollSkew = 300

// EnrollRequest is the request of §2.9. The specification lists its fields but
// not their widths; they are encoded like the certificate's: instance_id with
// a one byte length, integers little endian, requested_generation a u32 and ts
// a u64. On the wire sig follows the fields and auth_sig, when present,
// follows sig; both sign the fields only.
type EnrollRequest struct {
	NetworkID    [16]byte
	InstanceID   string
	StaticPublic [32]byte
	SignPublic   [32]byte
	// RequestedGeneration is the node's wish. The caller decides the issued
	// generation and must not copy an arbitrary request: a large one would use
	// up the numbers that revocation by generation needs.
	RequestedGeneration uint32
	// CredentialID is zero in a renewal.
	CredentialID [16]byte
	PanelNonce   [16]byte
	Timestamp    uint64
	Signature    []byte
	// AuthSignature is the old signing key's signature of a signing key
	// rotation, empty otherwise.
	AuthSignature []byte
}

// SigningMessage is what sig and auth_sig sign.
func (r *EnrollRequest) SigningMessage() []byte { return domain("enroll", r.fields()) }

func (r *EnrollRequest) fields() []byte {
	b := append([]byte{}, r.NetworkID[:]...)
	b = appendCounted(b, r.InstanceID)
	b = append(append(b, r.StaticPublic[:]...), r.SignPublic[:]...)
	b = le32(b, r.RequestedGeneration)
	b = append(append(b, r.CredentialID[:]...), r.PanelNonce[:]...)
	return le64(b, r.Timestamp)
}

// Encode returns the wire form.
func (r *EnrollRequest) Encode() []byte {
	return append(append(r.fields(), r.Signature...), r.AuthSignature...)
}

// DecodeEnrollRequest parses the wire form. It checks no signature.
func DecodeEnrollRequest(data []byte) (*EnrollRequest, error) {
	in := &reader{data: data}
	r := &EnrollRequest{}
	r.NetworkID = [16]byte(in.take(16))
	r.InstanceID = in.counted()
	r.StaticPublic = [32]byte(in.take(32))
	r.SignPublic = [32]byte(in.take(32))
	r.RequestedGeneration = in.u32()
	r.CredentialID = [16]byte(in.take(16))
	r.PanelNonce = [16]byte(in.take(16))
	r.Timestamp = in.u64()
	r.Signature = append([]byte{}, in.take(signatureLen)...)
	if !in.failed && len(in.data) == signatureLen {
		r.AuthSignature = append([]byte{}, in.take(signatureLen)...)
	}
	if in.failed || len(in.data) != 0 || !validInstanceID(r.InstanceID) {
		return nil, fmt.Errorf("%w: encoding", ErrEnroll)
	}
	return r, nil
}

// EnrolledIdentity is what the panel holds for a node that renews.
type EnrolledIdentity struct {
	SignPublic [32]byte
	Generation uint32
}

// EnrollPolicy is what a request is checked against.
type EnrollPolicy struct {
	NetworkID [16]byte
	// Now is the panel clock in Unix seconds.
	Now uint64
	// Current is nil for a first enrollment.
	Current *EnrolledIdentity
}

// Verify checks the format, the keys, the time and the signatures.
//
// The checks that need storage stay with the caller, and a request is not
// acceptable without them: PanelNonce was issued to this node in the last ten
// minutes and is consumed once, CredentialID (first enrollment) is a live
// credential of this network, InstanceID matches the credential or the node,
// the node is neither revoked nor suspended, StaticKeyHash(StaticPublic) is not
// revoked, and no other node holds StaticPublic or SignPublic, neither as its
// current key nor as a previous key in a Rotation. Graph.Validate refuses such
// a repeated key, so storing one would block every later graph of the network.
func (r *EnrollRequest) Verify(policy EnrollPolicy) error {
	fail := func(reason string) error { return fmt.Errorf("%w: %s", ErrEnroll, reason) }
	switch {
	case r.NetworkID != policy.NetworkID:
		return fail("network")
	case !validInstanceID(r.InstanceID):
		return fail("instance id")
	case r.Timestamp+enrollSkew < policy.Now || r.Timestamp > policy.Now+enrollSkew:
		return fail("time")
	case (r.CredentialID == [16]byte{}) != (policy.Current != nil):
		return fail("credential id")
	case policy.Current != nil && r.RequestedGeneration <= policy.Current.Generation:
		return fail("generation")
	case r.RequestedGeneration == math.MaxUint32:
		return fail("generation")
	// The subgroup check is the expensive one, so it comes last.
	case CheckStaticKey(r.StaticPublic[:]) != nil:
		return fail("static public key")
	case CheckSigningKey(r.SignPublic[:]) != nil:
		return fail("signing public key")
	}
	message := r.SigningMessage()
	if err := Verify(r.SignPublic[:], message, r.Signature); err != nil {
		return fmt.Errorf("%w: sig: %w", ErrEnroll, err)
	}
	rotation := policy.Current != nil && policy.Current.SignPublic != r.SignPublic
	if !rotation {
		if len(r.AuthSignature) != 0 {
			return fail("unexpected auth_sig")
		}
		return nil
	}
	if err := Verify(policy.Current.SignPublic[:], message, r.AuthSignature); err != nil {
		return fmt.Errorf("%w: auth_sig: %w", ErrEnroll, err)
	}
	return nil
}
