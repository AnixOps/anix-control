package model

import "time"

// The tables of the native mesh protocol (0072_mesh_native,
// internal/meshnative). Everything hangs off MeshNativeNetwork: the rows of
// the other tables name it in NativeID. Node ids are the protocol's: unique
// within one network, never 0 and never given to another member. Public keys
// are standard base64, hashes lower-case hex; no table holds a node's private
// key, and the only private keys are the network CA keys, sealed.

// MeshNativeNetwork is the native protocol network of a region.
type MeshNativeNetwork struct {
	ID       uint `gorm:"primaryKey" json:"id"`
	RegionID uint `gorm:"not null;uniqueIndex:idx_v5_mesh_native_network_region" json:"region_id"`
	// NetworkID is the 16 random bytes of the protocol, in hex.
	NetworkID string `gorm:"size:32;not null;uniqueIndex:idx_v5_mesh_native_network_network" json:"network_id"`
	// State is one of the MeshNativeState values.
	State string `gorm:"size:16;not null" json:"state"`
	// NextNodeID is the node id the next new member gets.
	NextNodeID uint64 `gorm:"not null" json:"-"`
	// GraphVersion is the latest published graph version, 0 before the first;
	// it only grows.
	GraphVersion uint64 `gorm:"not null" json:"graph_version"`
	// ListenPort is the UDP and TCP port the members of the network listen on
	// (an access member listens on none). It is unique over the networks: a
	// boundary node is in all of them.
	ListenPort     int       `gorm:"not null;uniqueIndex:idx_v5_mesh_native_network_port" json:"listen_port"`
	StateChangedAt time.Time `gorm:"not null" json:"state_changed_at"`
	CreatedAt      time.Time `gorm:"not null" json:"created_at"`
	UpdatedAt      time.Time `gorm:"not null" json:"updated_at"`
}

func (MeshNativeNetwork) TableName() string { return "v5_mesh_native_network" }

// The states of a native network; the panel alone moves between them.
const (
	MeshNativeStateOff       = "off"
	MeshNativeStatePreparing = "preparing"
	MeshNativeStateActive    = "active"
	MeshNativeStateDisabling = "disabling"
)

// The values of MeshNativeNode.Consent.
const (
	MeshNativeConsentGranted   = "granted"
	MeshNativeConsentWithdrawn = "withdrawn"
)

// MeshNativeCAKey is a CA key of a network.
type MeshNativeCAKey struct {
	ID       uint  `gorm:"primaryKey" json:"id"`
	NativeID uint  `gorm:"not null;uniqueIndex:idx_v5_mesh_native_ca_key_id,priority:1" json:"native_id"`
	KeyID    uint8 `gorm:"not null;uniqueIndex:idx_v5_mesh_native_ca_key_id,priority:2" json:"key_id"`
	// PublicKey is the Ed25519 public key.
	PublicKey string `gorm:"size:44;not null" json:"public_key"`
	// PrivateSealed is the private key's seed sealed under the root key
	// (meshsecret.SealNativeCAKey).
	PrivateSealed string     `gorm:"type:text;not null" json:"-"`
	NotAfter      time.Time  `gorm:"not null" json:"not_after"`
	CreatedAt     time.Time  `gorm:"not null" json:"created_at"`
	RetiredAt     *time.Time `json:"retired_at"`
}

func (MeshNativeCAKey) TableName() string { return "v5_mesh_native_ca_key" }

// MeshNativeNode gives a member its node id in a network and holds the
// identity of its current certificate. MemberRef is "node:<node ref>" or
// "device:<device id>". A row stays when its member leaves, so that the id is
// not given out again. The identity fields are nil before the first
// enrollment; no two nodes of a network hold the same key.
type MeshNativeNode struct {
	ID           uint    `gorm:"primaryKey" json:"id"`
	NativeID     uint    `gorm:"not null;uniqueIndex:idx_v5_mesh_native_node_id,priority:1;uniqueIndex:idx_v5_mesh_native_node_member,priority:1;uniqueIndex:idx_v5_mesh_native_node_static,priority:1;uniqueIndex:idx_v5_mesh_native_node_sign,priority:1" json:"native_id"`
	NodeID       uint32  `gorm:"not null;uniqueIndex:idx_v5_mesh_native_node_id,priority:2" json:"node_id"`
	MemberRef    string  `gorm:"size:40;not null;uniqueIndex:idx_v5_mesh_native_node_member,priority:2" json:"member_ref"`
	InstanceID   *string `gorm:"size:64" json:"instance_id"`
	StaticPublic *string `gorm:"size:44;uniqueIndex:idx_v5_mesh_native_node_static,priority:2" json:"static_public"`
	SignPublic   *string `gorm:"size:44;uniqueIndex:idx_v5_mesh_native_node_sign,priority:2" json:"sign_public"`
	Generation   uint32  `gorm:"not null" json:"generation"`
	// Consent is the choice of a device's user to take part in the network's
	// native protocol (agent-contract.md section 7.9), one of the
	// MeshNativeConsent values, and ConsentAt when it was made. Both are nil
	// while the user has not chosen, and always for an Agent node, for which
	// the administrator decides.
	Consent   *string    `gorm:"size:16" json:"consent"`
	ConsentAt *time.Time `json:"consent_at"`
	CreatedAt time.Time  `gorm:"not null" json:"created_at"`
	UpdatedAt time.Time  `gorm:"not null" json:"updated_at"`
}

func (MeshNativeNode) TableName() string { return "v5_mesh_native_node" }

// MeshNativeCertificate is an issued node certificate, as the node gets it.
type MeshNativeCertificate struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	NativeID     uint      `gorm:"not null;uniqueIndex:idx_v5_mesh_native_certificate_generation,priority:1" json:"native_id"`
	NodeID       uint32    `gorm:"not null;uniqueIndex:idx_v5_mesh_native_certificate_generation,priority:2" json:"node_id"`
	Generation   uint32    `gorm:"not null;uniqueIndex:idx_v5_mesh_native_certificate_generation,priority:3" json:"generation"`
	CAKeyID      uint8     `gorm:"not null" json:"ca_key_id"`
	Certificate  []byte    `gorm:"not null" json:"-"`
	CertHash     string    `gorm:"size:64;not null" json:"cert_hash"`
	CoreHash     string    `gorm:"size:64;not null" json:"core_hash"`
	AuthHash     string    `gorm:"size:64;not null" json:"auth_hash"`
	StaticPublic string    `gorm:"size:44;not null" json:"static_public"`
	SignPublic   string    `gorm:"size:44;not null" json:"sign_public"`
	NotBefore    time.Time `gorm:"not null" json:"not_before"`
	NotAfter     time.Time `gorm:"not null" json:"not_after"`
	// GraphVersion is the first graph version that lists the certificate, 0
	// while none does: it is delivered only after that.
	GraphVersion uint64    `gorm:"not null" json:"graph_version"`
	CreatedAt    time.Time `gorm:"not null" json:"created_at"`
}

func (MeshNativeCertificate) TableName() string { return "v5_mesh_native_certificate" }

// MeshNativeRevocation is a revocation item of a network's graph. Type 0
// revokes the node NodeID below MinGeneration (KeyHash empty); type 1 revokes
// the static key whose 16 byte hash is KeyHash (NodeID and MinGeneration 0).
type MeshNativeRevocation struct {
	ID            uint   `gorm:"primaryKey" json:"id"`
	NativeID      uint   `gorm:"not null;uniqueIndex:idx_v5_mesh_native_revocation_item,priority:1" json:"native_id"`
	Type          uint8  `gorm:"not null;uniqueIndex:idx_v5_mesh_native_revocation_item,priority:2" json:"type"`
	NodeID        uint32 `gorm:"not null;uniqueIndex:idx_v5_mesh_native_revocation_item,priority:3" json:"node_id"`
	MinGeneration uint32 `gorm:"not null;uniqueIndex:idx_v5_mesh_native_revocation_item,priority:4" json:"min_generation"`
	KeyHash       string `gorm:"size:32;not null;uniqueIndex:idx_v5_mesh_native_revocation_item,priority:5" json:"key_hash"`
	// Since is the graph version that first listed the item, 0 while none
	// does; it never changes once set.
	Since uint64 `gorm:"not null" json:"since"`
	// ExpiresAt is when the panel may drop the item: 30 days after the last
	// certificate it revokes has expired.
	ExpiresAt time.Time `gorm:"not null" json:"expires_at"`
	CreatedAt time.Time `gorm:"not null" json:"created_at"`
}

func (MeshNativeRevocation) TableName() string { return "v5_mesh_native_revocation" }

// MeshNativeSuspension suspends a node; Since is as for a revocation.
type MeshNativeSuspension struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	NativeID  uint      `gorm:"not null;uniqueIndex:idx_v5_mesh_native_suspension_node,priority:1" json:"native_id"`
	NodeID    uint32    `gorm:"not null;uniqueIndex:idx_v5_mesh_native_suspension_node,priority:2" json:"node_id"`
	Since     uint64    `gorm:"not null" json:"since"`
	CreatedAt time.Time `gorm:"not null" json:"created_at"`
}

func (MeshNativeSuspension) TableName() string { return "v5_mesh_native_suspension" }

// MeshNativeGraph is a published graph version: its signed manifest. The
// pages it lists are rows of MeshNativePage.
type MeshNativeGraph struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	NativeID     uint      `gorm:"not null;uniqueIndex:idx_v5_mesh_native_graph_version,priority:1" json:"native_id"`
	Version      uint64    `gorm:"not null;uniqueIndex:idx_v5_mesh_native_graph_version,priority:2" json:"version"`
	Manifest     []byte    `gorm:"not null" json:"-"`
	ManifestHash string    `gorm:"size:64;not null" json:"manifest_hash"`
	IssuedAt     time.Time `gorm:"not null" json:"issued_at"`
	ValidUntil   time.Time `gorm:"not null" json:"valid_until"`
	CreatedAt    time.Time `gorm:"not null" json:"created_at"`
}

func (MeshNativeGraph) TableName() string { return "v5_mesh_native_graph" }

// MeshNativePage is a graph page, stored once per content.
type MeshNativePage struct {
	ID       uint   `gorm:"primaryKey" json:"id"`
	NativeID uint   `gorm:"not null;uniqueIndex:idx_v5_mesh_native_page_hash,priority:1" json:"native_id"`
	Hash     string `gorm:"size:64;not null;uniqueIndex:idx_v5_mesh_native_page_hash,priority:2" json:"hash"`
	Kind     uint8  `gorm:"not null" json:"kind"`
	Data     []byte `gorm:"not null" json:"-"`
	// LastVersion is the latest graph version that lists the page.
	LastVersion uint64    `gorm:"not null" json:"last_version"`
	CreatedAt   time.Time `gorm:"not null" json:"created_at"`
}

func (MeshNativePage) TableName() string { return "v5_mesh_native_page" }

// MeshNativeNonce is a panel nonce issued to a member for one enrollment or
// renewal request. Only its SHA-256 is kept.
type MeshNativeNonce struct {
	ID        uint       `gorm:"primaryKey" json:"id"`
	NativeID  uint       `gorm:"not null" json:"native_id"`
	MemberRef string     `gorm:"size:40;not null" json:"member_ref"`
	NonceHash string     `gorm:"size:64;not null;uniqueIndex:idx_v5_mesh_native_nonce_hash" json:"-"`
	ExpiresAt time.Time  `gorm:"not null;index:idx_v5_mesh_native_nonce_expiry" json:"expires_at"`
	UsedAt    *time.Time `json:"used_at"`
	CreatedAt time.Time  `gorm:"not null" json:"created_at"`
}

func (MeshNativeNonce) TableName() string { return "v5_mesh_native_nonce" }

// MeshNativeModels are the tables of 0072_mesh_native.
func MeshNativeModels() []any {
	return []any{&MeshNativeNetwork{}, &MeshNativeCAKey{}, &MeshNativeNode{}, &MeshNativeCertificate{}, &MeshNativeRevocation{}, &MeshNativeSuspension{}, &MeshNativeGraph{}, &MeshNativePage{}, &MeshNativeNonce{}}
}
