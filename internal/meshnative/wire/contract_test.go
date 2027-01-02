package wire

import (
	"crypto/ecdh"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/netip"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// contractSample is contracts/agent/v1/mesh-native.json, the samples Control,
// the Agent, the kernel and the clients share (agent-contract.md section 7).
// Its bytes come from a separate implementation, so this also checks the
// encoder against one.
type contractSample struct {
	Keys map[string]struct {
		Seed   string `json:"seed"`
		Public string `json:"public"`
	} `json:"keys"`
	Enrollment []struct {
		Name       string `json:"name"`
		Parameters struct {
			NetworkID    string `json:"network_id"`
			CAKeyHash    string `json:"ca_key_hash"`
			RefTime      uint64 `json:"ref_time"`
			CredentialID string `json:"credential_id"`
			PanelNonce   string `json:"panel_nonce"`
		} `json:"parameters"`
		StaticKey           string `json:"static_key"`
		SignKey             string `json:"sign_key"`
		OldSignKey          string `json:"old_sign_key"`
		CurrentGeneration   uint32 `json:"current_generation"`
		RequestedGeneration uint32 `json:"requested_generation"`
		Timestamp           uint64 `json:"ts"`
		Request             string `json:"request_hex"`
	} `json:"enrollment"`
	Certificates []struct {
		Certificate string `json:"certificate_hex"`
		CertHash    string `json:"cert_hash"`
		CoreHash    string `json:"core_hash"`
		AuthHash    string `json:"auth_hash"`
	} `json:"certificates"`
	Graph struct {
		Version      uint64 `json:"version"`
		IssuedAt     uint64 `json:"issued_at"`
		ValidUntil   uint64 `json:"valid_until"`
		Head         string `json:"head_hex"`
		ManifestHash string `json:"manifest_hash"`
		Manifest     string `json:"manifest_hex"`
		Pages        []struct {
			Hash string `json:"hash"`
			Page string `json:"page_hex"`
		} `json:"pages"`
	} `json:"graph"`
	Kernel struct {
		Request struct {
			Output struct {
				Request string `json:"request"`
			} `json:"output"`
		} `json:"request"`
	} `json:"kernel"`
}

func loadContract(t *testing.T) contractSample {
	t.Helper()
	data, err := os.ReadFile("../../../contracts/agent/v1/mesh-native.json")
	require.NoError(t, err)
	var sample contractSample
	require.NoError(t, json.Unmarshal(data, &sample))
	return sample
}

func (s contractSample) signer(t *testing.T, name string) ed25519.PrivateKey {
	t.Helper()
	require.Contains(t, s.Keys, name)
	key := ed25519.NewKeyFromSeed(unhex(t, s.Keys[name].Seed))
	require.Equal(t, s.Keys[name].Public, hex.EncodeToString(key[32:]))
	return key
}

func TestContractEnrollment(t *testing.T) {
	sample := loadContract(t)
	require.Len(t, sample.Enrollment, 4)
	for _, item := range sample.Enrollment {
		static, err := ecdh.X25519().NewPrivateKey(unhex(t, sample.Keys[item.StaticKey].Seed))
		require.NoError(t, err)
		want := EnrollRequest{
			NetworkID:           [16]byte(unhex(t, item.Parameters.NetworkID)),
			InstanceID:          "phone-1-instance",
			StaticPublic:        [32]byte(static.PublicKey().Bytes()),
			SignPublic:          [32]byte(sample.signer(t, item.SignKey)[32:]),
			RequestedGeneration: item.RequestedGeneration,
			CredentialID:        [16]byte(unhex(t, item.Parameters.CredentialID)),
			PanelNonce:          [16]byte(unhex(t, item.Parameters.PanelNonce)),
			Timestamp:           item.Timestamp,
		}
		want.Signature = ed25519.Sign(sample.signer(t, item.SignKey), want.SigningMessage())
		policy := EnrollPolicy{NetworkID: want.NetworkID, Now: item.Parameters.RefTime}
		if item.CurrentGeneration > 0 {
			current := item.SignKey
			if item.OldSignKey != "" {
				current = item.OldSignKey
				want.AuthSignature = ed25519.Sign(sample.signer(t, current), want.SigningMessage())
			}
			policy.Current = &EnrolledIdentity{
				SignPublic: [32]byte(sample.signer(t, current)[32:]), Generation: item.CurrentGeneration,
			}
		}
		assert.Equal(t, item.Request, hex.EncodeToString(want.Encode()), item.Name)
		got, err := DecodeEnrollRequest(unhex(t, item.Request))
		require.NoError(t, err, item.Name)
		assert.NoError(t, got.Verify(policy), item.Name)
	}
	first, err := base64.StdEncoding.DecodeString(sample.Kernel.Request.Output.Request)
	require.NoError(t, err)
	assert.Equal(t, sample.Enrollment[0].Request, hex.EncodeToString(first))
}

func TestContractCertificatesAndGraph(t *testing.T) {
	sample := loadContract(t)
	ca := sample.signer(t, "ca")
	public := ca.Public().(ed25519.PublicKey)
	caHash := CAKeyHash(public)
	assert.Equal(t, sample.Enrollment[0].Parameters.CAKeyHash, hex.EncodeToString(caHash[:]))

	require.Len(t, sample.Certificates, 2)
	members := make([]Member, 0, 2)
	for _, item := range sample.Certificates {
		data := unhex(t, item.Certificate)
		certificate, err := VerifyCertificate(data, public)
		require.NoError(t, err)
		again, err := certificate.Sign(ca)
		require.NoError(t, err)
		assert.Equal(t, data, again)
		member, err := MemberFromCertificate(data)
		require.NoError(t, err)
		assert.Equal(t, item.CertHash, hex.EncodeToString(member.Hashes.Cert[:]))
		assert.Equal(t, item.CoreHash, hex.EncodeToString(member.Hashes.Core[:]))
		assert.Equal(t, item.AuthHash, hex.EncodeToString(member.Hashes.Auth[:]))
		members = append(members, member)
	}
	address := netip.MustParseAddrPort("192.0.2.10:11020")
	endpoints := []Endpoint{{Carrier: CarrierUDP, Addr: address}, {Carrier: CarrierTCP, Addr: address}}
	members[0].Hostname, members[0].Endpoints = "edge-1", endpoints
	members[1].Hostname = "phone-1"
	network := [16]byte(unhex(t, sample.Enrollment[0].Parameters.NetworkID))
	graph := Graph{
		NetworkID: network, Version: sample.Graph.Version,
		IssuedAt: sample.Graph.IssuedAt, ValidUntil: sample.Graph.ValidUntil,
		CAKeys:  []CAKey{{ID: 1, Public: public, NotAfter: 1800000000 + 365*24*3600}},
		Members: members,
		Regions: []Region{{
			Code: "cn", NetworkID: network, CAKeyHash: caHash, Subnets: prefixes("10.150.0.0/16"),
			Borders: []Border{{NodeID: 1, StaticPublic: members[0].StaticPublic, Endpoints: endpoints}},
		}},
		Relays: []Relay{{NodeID: 1, Region: "cn"}},
		ACL:    ACL{Rules: []Rule{{Action: ActionAllow}}},
	}
	signed, err := graph.Sign(1, ca)
	require.NoError(t, err)
	assert.Equal(t, sample.Graph.Manifest, hex.EncodeToString(signed.Manifest))
	assert.Equal(t, sample.Graph.ManifestHash, hex.EncodeToString(signed.Hash[:]))
	assert.Equal(t, sample.Graph.Head, hex.EncodeToString(append(le64(nil, graph.Version), signed.Hash[:]...)))
	require.Len(t, signed.Pages, len(sample.Graph.Pages))
	for i, page := range signed.Pages {
		assert.Equal(t, sample.Graph.Pages[i].Hash, hex.EncodeToString(page.Hash[:]))
		assert.Equal(t, sample.Graph.Pages[i].Page, hex.EncodeToString(page.Data))
	}
}
