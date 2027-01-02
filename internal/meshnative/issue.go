package meshnative

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/AnixOps/anix-control/sdk/agentcontrol"
	"github.com/AnixOps/anix-control/v5/internal/meshnative/wire"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"gorm.io/gorm"
)

const (
	// certLifetime is how long a certificate is valid, graphLifetime a graph
	// (protocol sections 2.5 and 11.2). They keep the retained transition
	// entries of a node within four (section 2.6 item 8).
	certLifetime  = 7 * 24 * time.Hour
	graphLifetime = 24 * time.Hour
	// transitionGrace is how long a transition entry stays after the last
	// graph listing the old certificate expired.
	transitionGrace = time.Hour
	// clockSkew is the tolerance of section 2.5.
	clockSkew = 300 * time.Second

	nonceLifetime  = 10 * time.Minute
	noncesPerMin   = 6
	revocationKept = 30 * 24 * time.Hour
	// generationAhead bounds how far a requested generation may lead the
	// stored one (protocol section 2.9). It is ahead only when the database
	// was restored from a backup taken before the node's certificate and not
	// marked so (ApplyRestore).
	generationAhead = 1 << 10

	maxTransitionsPerNode = 4
	maxRotationEntries    = 1024
	maxRenewalEntries     = 4096

	maxAllowedSources = 12

	memberNodePrefix   = "node:"
	memberDevicePrefix = "device:"
)

// The refusals of agent-contract.md section 7.6.
var (
	ErrNotMember      = errors.New("mesh native: not a member of the network")
	ErrDisabling      = errors.New("mesh native: the network is being switched off")
	ErrSuspended      = errors.New("mesh native: the member is suspended or revoked")
	ErrInvalidRequest = errors.New("mesh native: invalid request")
	ErrNonce          = errors.New("mesh native: unknown, used or expired nonce")
	ErrGeneration     = errors.New("mesh native: generation conflict")
	ErrKeyConflict    = errors.New("mesh native: the public key is taken or revoked")
	ErrRateLimited    = errors.New("mesh native: too many requests")
	// ErrCAUnavailable: no CA key can sign (section 7.6, mesh_config_held).
	ErrCAUnavailable = errors.New("mesh native: no usable CA key")
)

// Parameters are the enrollment parameters of one request (protocol section
// 2.9).
type Parameters struct {
	NetworkID       [16]byte
	CAKeyHash       [32]byte
	MinGraphVersion uint64
	RefTime         uint64
	CredentialID    [16]byte
	PanelNonce      [16]byte
}

// profile is what the panel currently grants a member: everything a
// certificate holds besides keys, numbers and times.
type profile struct {
	role      uint8
	caps      uint32
	address   netip.Addr
	advertise []netip.Prefix
	// host is the host name or address of an Agent node, "" for a device.
	host string
}

func (p profile) allowedSources() []netip.Prefix {
	list := append([]netip.Prefix{netip.PrefixFrom(p.address, p.address.BitLen())}, p.advertise...)
	slices.SortFunc(list, wire.ComparePrefix)
	return slices.Compact(list)
}

func (p profile) certificate(c *wire.Certificate) {
	c.Role, c.Caps, c.VAddr4 = p.role, p.caps, p.address
	c.AllowedSources, c.Advertise = p.allowedSources(), p.advertise
}

// memberProfiles answers, by member reference, the members of the region's
// network: its nodes, and its enrolled devices that did not withdraw.
func memberProfiles(tx *gorm.DB, network model.MeshNativeNetwork) (map[string]profile, error) {
	profiles, err := regionProfiles(tx, network)
	if err != nil {
		return nil, err
	}
	var withdrawn []string
	if err := tx.Model(&model.MeshNativeNode{}).Where("native_id = ? AND consent = ?", network.ID, model.MeshNativeConsentWithdrawn).
		Pluck("member_ref", &withdrawn).Error; err != nil {
		return nil, err
	}
	for _, ref := range withdrawn {
		delete(profiles, ref)
	}
	return profiles, nil
}

// regionProfiles answers the members of the region's network, the devices that
// withdrew included: the check before the network is switched on names them.
func regionProfiles(tx *gorm.DB, network model.MeshNativeNetwork) (map[string]profile, error) {
	profiles := map[string]profile{}
	var members []model.MeshMember
	if err := tx.Where("region_id = ?", network.RegionID).Find(&members).Error; err != nil {
		return nil, err
	}
	hosts, err := nodeHosts(tx, members)
	if err != nil {
		return nil, err
	}
	for _, member := range members {
		address, err := netip.ParseAddr(member.Address)
		if err != nil || !address.Is4() {
			continue
		}
		p := profile{role: wire.RoleFull, caps: wire.CapNativeOnly, address: address, host: hosts[member.NodeRef]}
		// A row that is not a home row is a boundary node's.
		if !member.Home || member.Boundary {
			p.role |= wire.RoleBorder | wire.RoleRelay
			p.caps |= wire.CapReflect
		}
		profiles[memberNodePrefix+member.NodeRef] = p
	}
	var devices []model.MeshDevice
	if err := tx.Where("region_id = ? AND address IS NOT NULL AND id IN (?)", network.RegionID,
		tx.Model(&model.MeshDeviceToken{}).Select("device_id")).Find(&devices).Error; err != nil {
		return nil, err
	}
	var full []model.MeshFullNode
	if err := tx.Where("device_id IS NOT NULL").Find(&full).Error; err != nil {
		return nil, err
	}
	subnets := map[uint]string{}
	for _, row := range full {
		subnets[*row.DeviceID] = row.Subnets
	}
	for _, device := range devices {
		address, err := netip.ParseAddr(*device.Address)
		if err != nil || !address.Is4() {
			continue
		}
		p := profile{role: wire.RoleAccess, caps: wire.CapNativeOnly, address: address}
		if list, ok := subnets[device.ID]; ok {
			p.role, p.advertise = wire.RoleFull, advertisable(list)
		}
		profiles[memberDevicePrefix+strconv.FormatUint(uint64(device.ID), 10)] = p
	}
	return profiles, nil
}

// advertisable keeps the prefixes of a comma separated list that a
// certificate may advertise, in canonical order, as many as fit beside the
// member's own address. The shared block needs an external bridge, which the
// native plane does not have yet.
func advertisable(list string) []netip.Prefix {
	shared := netip.MustParsePrefix("100.64.0.0/10")
	var prefixes []netip.Prefix
	for raw := range strings.SplitSeq(list, ",") {
		prefix, err := netip.ParsePrefix(strings.TrimSpace(raw))
		if err != nil || !prefix.Addr().Is4() || !prefix.Addr().IsPrivate() || shared.Contains(prefix.Addr()) ||
			prefix != prefix.Masked() || prefix.Bits() < 8 {
			continue
		}
		prefixes = append(prefixes, prefix)
	}
	slices.SortFunc(prefixes, wire.ComparePrefix)
	prefixes = slices.Compact(prefixes)
	return prefixes[:min(len(prefixes), maxAllowedSources-1)]
}

// nodeHosts answers the hosts of the members' nodes, by node reference.
func nodeHosts(tx *gorm.DB, members []model.MeshMember) (map[string]string, error) {
	ids := map[string][]uint64{}
	for _, member := range members {
		if node, err := agentcontrol.ParseAgentNode(member.NodeRef); err == nil {
			ids[node.Kind] = append(ids[node.Kind], uint64(node.ID))
		}
	}
	hosts := map[string]string{}
	for kind, list := range ids {
		var table any = &model.Node{}
		if kind == agentcontrol.NodeKindForward {
			table = &model.ForwardNode{}
		}
		var rows []struct {
			ID   uint64
			Host string
		}
		if err := tx.Model(table).Select("id", "host").Where("id IN ?", list).Scan(&rows).Error; err != nil {
			return nil, err
		}
		for _, row := range rows {
			hosts[kind+"-"+strconv.FormatUint(row.ID, 10)] = row.Host
		}
	}
	return hosts, nil
}

// pendingApproval reports an Agent node that joined a group requiring approval
// and has none yet (nodegroup.PendingApproval, which imports this package).
func pendingApproval(tx *gorm.DB, memberRef string) (bool, error) {
	ref, ok := strings.CutPrefix(memberRef, memberNodePrefix)
	if !ok {
		return false, nil
	}
	node, err := agentcontrol.ParseAgentNode(ref)
	if err != nil {
		return false, nil
	}
	var table any = &model.Node{}
	if node.Kind == agentcontrol.NodeKindForward {
		table = &model.ForwardNode{}
	}
	var count int64
	err = tx.Model(table).Where("id = ? AND approval = ?", node.ID, model.NodeApprovalPending).Count(&count).Error
	return count > 0, err
}

// lockNetwork reads the network with its row written first, which makes
// issuing and publishing of one network serial over every replica.
func lockNetwork(tx *gorm.DB, nativeID uint) (model.MeshNativeNetwork, error) {
	var network model.MeshNativeNetwork
	locked := tx.Exec("UPDATE v5_mesh_native_network SET next_node_id = next_node_id WHERE id = ?", nativeID)
	if locked.Error != nil {
		return network, locked.Error
	}
	if locked.RowsAffected == 0 {
		return network, ErrNoNetwork
	}
	return network, tx.Take(&network, nativeID).Error
}

// issuing answers the profile of a member that may ask for a certificate.
func issuing(tx *gorm.DB, network model.MeshNativeNetwork, memberRef string) (profile, model.MeshNativeNode, error) {
	var node model.MeshNativeNode
	switch network.State {
	case model.MeshNativeStatePreparing, model.MeshNativeStateActive:
	case model.MeshNativeStateDisabling:
		return profile{}, node, ErrDisabling
	default:
		return profile{}, node, ErrNoNetwork
	}
	// The members of a disabled region get no network: nothing is issued in
	// it. Their certificates are not revoked, as the region may come back.
	var disabled int64
	if err := tx.Model(&model.MeshRegion{}).Where("id = ? AND enabled = ?", network.RegionID, false).Count(&disabled).Error; err != nil {
		return profile{}, node, err
	}
	if disabled > 0 {
		return profile{}, node, ErrNoNetwork
	}
	profiles, err := memberProfiles(tx, network)
	if err != nil {
		return profile{}, node, err
	}
	p, ok := profiles[memberRef]
	if !ok {
		return profile{}, node, ErrNotMember
	}
	// A node that waits for an administrator's approval is sent nothing.
	pending, err := pendingApproval(tx, memberRef)
	if err != nil {
		return profile{}, node, err
	}
	if pending {
		return profile{}, node, ErrNotMember
	}
	if err := tx.Where("native_id = ? AND member_ref = ?", network.ID, memberRef).Take(&node).Error; err != nil {
		return p, node, err
	}
	var blocked int64
	if err := tx.Model(&model.MeshNativeSuspension{}).Where("native_id = ? AND node_id = ?", network.ID, node.NodeID).Count(&blocked).Error; err != nil {
		return p, node, err
	}
	if blocked == 0 {
		if err := tx.Model(&model.MeshNativeRevocation{}).Where("native_id = ? AND type = ? AND node_id = ? AND min_generation = ?",
			network.ID, wire.RevokeNode, node.NodeID, uint32(math.MaxUint32)).Count(&blocked).Error; err != nil {
			return p, node, err
		}
	}
	if blocked > 0 {
		return p, node, ErrSuspended
	}
	return p, node, nil
}

// IssueParameters answers fresh enrollment parameters for a member, with a
// nonce that one request may use within ten minutes. A device that asks has
// consented again (agent-contract.md section 7.9). The caller has
// authenticated the member.
func IssueParameters(ctx context.Context, db *gorm.DB, nativeID uint, memberRef string, now time.Time) (Parameters, error) {
	db, now = db.WithContext(ctx), now.UTC()
	var out Parameters
	var network model.MeshNativeNetwork
	if err := db.Take(&network, nativeID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return out, ErrNoNetwork
		}
		return out, err
	}
	if network.State == model.MeshNativeStateOff {
		return out, ErrNoNetwork
	}
	if strings.HasPrefix(memberRef, memberDevicePrefix) && network.State != model.MeshNativeStateDisabling {
		if err := db.Model(&model.MeshNativeNode{}).Where("native_id = ? AND member_ref = ? AND consent = ?", nativeID, memberRef, model.MeshNativeConsentWithdrawn).
			Updates(map[string]any{"consent": model.MeshNativeConsentGranted, "consent_at": now}).Error; err != nil {
			return out, err
		}
	}
	// Only a member gets a node id.
	profiles, err := memberProfiles(db, network)
	if err != nil {
		return out, err
	}
	if _, ok := profiles[memberRef]; !ok {
		return out, ErrNotMember
	}
	if _, err := AllocateNodeID(ctx, db, nativeID, memberRef, now); err != nil {
		return out, err
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		network, err := lockNetwork(tx, nativeID)
		if err != nil {
			return err
		}
		_, node, err := issuing(tx, network, memberRef)
		if err != nil {
			return err
		}
		if strings.HasPrefix(memberRef, memberDevicePrefix) && node.Consent == nil {
			if err := tx.Model(&node).Updates(map[string]any{"consent": model.MeshNativeConsentGranted, "consent_at": now}).Error; err != nil {
				return err
			}
		}
		if err := tx.Where("native_id = ? AND expires_at < ?", nativeID, now.Add(-time.Minute)).Delete(&model.MeshNativeNonce{}).Error; err != nil {
			return err
		}
		var recent int64
		if err := tx.Model(&model.MeshNativeNonce{}).Where("native_id = ? AND member_ref = ? AND created_at > ?", nativeID, memberRef, now.Add(-time.Minute)).
			Count(&recent).Error; err != nil {
			return err
		}
		if recent >= noncesPerMin {
			return ErrRateLimited
		}
		_, ca, err := signingKey(tx, network, now)
		if err != nil {
			return err
		}
		out = Parameters{CAKeyHash: wire.CAKeyHash(ca), MinGraphVersion: network.GraphVersion, RefTime: unix(now)}
		if out.NetworkID, err = networkID(network); err != nil {
			return err
		}
		if _, err := rand.Read(out.PanelNonce[:]); err != nil {
			return fmt.Errorf("mesh native: nonce: %w", err)
		}
		if node.SignPublic == nil {
			out.CredentialID = out.PanelNonce
		}
		return tx.Create(&model.MeshNativeNonce{NativeID: nativeID, MemberRef: memberRef, NonceHash: nonceHash(out.PanelNonce),
			ExpiresAt: now.Add(nonceLifetime), CreatedAt: now}).Error
	})
	if err != nil {
		return Parameters{}, err
	}
	return out, nil
}

// Enroll verifies an enrollment or renewal request of a member and issues its
// certificate, which is delivered once a published graph lists it
// (Certificate). A request whose signatures verify uses up its nonce, whether
// or not a certificate is issued.
func Enroll(ctx context.Context, db *gorm.DB, nativeID uint, memberRef string, request []byte, now time.Time) error {
	now = now.UTC()
	r, err := wire.DecodeEnrollRequest(request)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidRequest, err)
	}
	var refused error
	err = db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		network, err := lockNetwork(tx, nativeID)
		if err != nil {
			return err
		}
		p, node, err := issuing(tx, network, memberRef)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNonce // no node id: no parameters were issued
		}
		if err != nil {
			return err
		}
		id, err := networkID(network)
		if err != nil {
			return err
		}
		var nonces []model.MeshNativeNonce
		if err := tx.Where("native_id = ? AND member_ref = ? AND nonce_hash = ? AND used_at IS NULL", nativeID, memberRef, nonceHash(r.PanelNonce)).
			Limit(1).Find(&nonces).Error; err != nil {
			return err
		}
		if len(nonces) == 0 || !now.Before(nonces[0].ExpiresAt) {
			return ErrNonce
		}
		policy := wire.EnrollPolicy{NetworkID: id, Now: unix(now)}
		if node.SignPublic != nil {
			current, err := publicKey(*node.SignPublic)
			if err != nil {
				return err
			}
			if r.RequestedGeneration <= node.Generation {
				return ErrGeneration
			}
			policy.Current = &wire.EnrolledIdentity{SignPublic: current, Generation: node.Generation}
		} else if r.CredentialID != r.PanelNonce {
			return fmt.Errorf("%w: credential id", ErrInvalidRequest)
		}
		if err := r.Verify(policy); err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidRequest, err)
		}
		if err := tx.Model(&nonces[0]).Update("used_at", now).Error; err != nil {
			return err
		}
		// From here on a refusal commits, so that the nonce stays used;
		// every refusal comes before the first write of issue.
		err = issue(tx, network, node, p, r, now)
		for _, refusal := range []error{ErrInvalidRequest, ErrKeyConflict, ErrRateLimited, ErrGeneration, ErrCAUnavailable} {
			if errors.Is(err, refusal) {
				refused = err
				return nil
			}
		}
		return err
	})
	if err != nil {
		return err
	}
	return refused
}

// issue checks a verified request against what is stored and stores the new
// certificate.
func issue(tx *gorm.DB, network model.MeshNativeNetwork, node model.MeshNativeNode, p profile, r *wire.EnrollRequest, now time.Time) error {
	if node.InstanceID != nil && node.SignPublic != nil && *node.InstanceID != r.InstanceID {
		return fmt.Errorf("%w: instance id", ErrInvalidRequest)
	}
	static := base64.StdEncoding.EncodeToString(r.StaticPublic[:])
	sign := base64.StdEncoding.EncodeToString(r.SignPublic[:])
	// A key another member holds or held, as its current one or as one still
	// in a transition entry, would make every later graph invalid. A key the
	// node itself gave up, by a rotation or a reset, does not come back.
	var taken int64
	if err := tx.Model(&model.MeshNativeNode{}).Where("native_id = ? AND node_id <> ? AND (static_public = ? OR sign_public = ?)", network.ID, node.NodeID, static, sign).
		Count(&taken).Error; err != nil {
		return err
	}
	if taken > 0 {
		return ErrKeyConflict
	}
	held := func(key *string) string {
		if key == nil {
			return ""
		}
		return *key
	}
	if err := tx.Model(&model.MeshNativeCertificate{}).
		Where("native_id = ? AND ((static_public = ? AND (node_id <> ? OR static_public <> ?)) OR (sign_public = ? AND (node_id <> ? OR sign_public <> ?)))",
			network.ID, static, node.NodeID, held(node.StaticPublic), sign, node.NodeID, held(node.SignPublic)).
		Count(&taken).Error; err != nil {
		return err
	}
	if taken > 0 {
		return ErrKeyConflict
	}
	hash := wire.StaticKeyHash(r.StaticPublic)
	if err := tx.Model(&model.MeshNativeRevocation{}).Where("native_id = ? AND type = ? AND key_hash = ?", network.ID, wire.RevokeKey, hex.EncodeToString(hash[:])).
		Count(&taken).Error; err != nil {
		return err
	}
	if taken > 0 {
		return ErrKeyConflict
	}
	if node.Generation >= math.MaxUint32-generationAhead {
		return ErrGeneration
	}
	generation := node.Generation + 1
	if node.SignPublic != nil && r.RequestedGeneration > generation {
		if r.RequestedGeneration-node.Generation > generationAhead {
			return ErrGeneration // the node would not accept a lower one
		}
		generation = r.RequestedGeneration
	}
	minimum, err := minimumGenerations(tx, network.ID)
	if err != nil {
		return err
	}
	generation = max(generation, minimum[node.NodeID])
	certificate := wire.Certificate{NodeID: node.NodeID, InstanceID: r.InstanceID, StaticPublic: r.StaticPublic, SignPublic: r.SignPublic, Generation: generation}
	p.certificate(&certificate)
	// A reset identity: the graph that lists the new certificate revokes the
	// older ones. So it does when the grant shrank since the last certificate
	// and the member asks before reissue ran.
	revokeOlder := node.SignPublic == nil && node.Generation > 0
	if node.SignPublic != nil {
		var last []model.MeshNativeCertificate
		if err := tx.Where("native_id = ? AND node_id = ?", network.ID, node.NodeID).Order("generation DESC").Limit(1).Find(&last).Error; err != nil {
			return err
		}
		if len(last) == 1 {
			old, err := wire.DecodeCertificate(last[0].Certificate)
			if err != nil {
				return err
			}
			revokeOlder = reduces(old, &certificate)
		}
	}
	return storeCertificate(tx, network, node, certificate, storeOptions{revokeOlder: revokeOlder, checkRoom: !revokeOlder}, now)
}

// reduces reports that next takes away something old grants.
func reduces(old, next *wire.Certificate) bool {
	missing := func(old, current []netip.Prefix) bool {
		return slices.ContainsFunc(old, func(p netip.Prefix) bool { return !slices.Contains(current, p) })
	}
	return old.Role&^next.Role != 0 || old.Caps&^next.Caps != 0 || old.VAddr4 != next.VAddr4 ||
		missing(old.AllowedSources, next.AllowedSources) || missing(old.Advertise, next.Advertise)
}

// minimumGenerations answers, by node id, the generation below which the
// node's certificates are revoked.
func minimumGenerations(tx *gorm.DB, nativeID uint) (map[uint32]uint32, error) {
	var rows []model.MeshNativeRevocation
	if err := tx.Where("native_id = ? AND type = ?", nativeID, wire.RevokeNode).Find(&rows).Error; err != nil {
		return nil, err
	}
	minimum := map[uint32]uint32{}
	for _, r := range rows {
		minimum[r.NodeID] = max(minimum[r.NodeID], r.MinGeneration)
	}
	return minimum, nil
}

// revokeBelow revokes the certificates of the node below generation. The item
// replaces the node's lower ones, which it covers: a node has one item at most,
// so that repeated changes cannot fill the table of the graph.
func revokeBelow(tx *gorm.DB, nativeID uint, nodeID, generation uint32, now time.Time) error {
	items := tx.Where("native_id = ? AND type = ? AND node_id = ?", nativeID, wire.RevokeNode, nodeID).Session(&gorm.Session{})
	var covered int64
	if err := items.Model(&model.MeshNativeRevocation{}).Where("min_generation >= ?", generation).Count(&covered).Error; err != nil || covered > 0 {
		return err
	}
	if err := items.Delete(&model.MeshNativeRevocation{}).Error; err != nil {
		return err
	}
	return tx.Create(&model.MeshNativeRevocation{NativeID: nativeID, Type: wire.RevokeNode, NodeID: nodeID,
		MinGeneration: generation, ExpiresAt: now.Add(certLifetime + revocationKept), CreatedAt: now}).Error
}

// storeOptions: revokeOlder also revokes every earlier generation, checkRoom
// refuses a certificate that would need more transition entries than a graph
// holds.
type storeOptions struct{ revokeOlder, checkRoom bool }

// storeCertificate signs and stores a certificate and makes its keys the
// node's. It refuses only before writing.
func storeCertificate(tx *gorm.DB, network model.MeshNativeNetwork, node model.MeshNativeNode, c wire.Certificate, options storeOptions, now time.Time) error {
	keyID, _, err := signingKey(tx, network, now)
	if err != nil {
		return err
	}
	var region model.MeshRegion
	if err := tx.Take(&region, network.RegionID).Error; err != nil {
		return err
	}
	if c.NetworkID, err = networkID(network); err != nil {
		return err
	}
	c.CAKeyID, c.Region = keyID, region.Code
	c.NotBefore, c.NotAfter = unix(now), unix(now.Add(certLifetime))
	ca, err := CASigner(tx.Statement.Context, tx, network.ID, keyID)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrCAUnavailable, err)
	}
	defer clear(ca)
	signed, err := c.Sign(ca)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidRequest, err)
	}
	hashes, err := wire.HashCertificate(signed)
	if err != nil {
		return err
	}
	row := model.MeshNativeCertificate{
		NativeID: network.ID, NodeID: node.NodeID, Generation: c.Generation, CAKeyID: keyID, Certificate: signed,
		CertHash: hex.EncodeToString(hashes.Cert[:]), CoreHash: hex.EncodeToString(hashes.Core[:]), AuthHash: hex.EncodeToString(hashes.Auth[:]),
		StaticPublic: base64.StdEncoding.EncodeToString(c.StaticPublic[:]), SignPublic: base64.StdEncoding.EncodeToString(c.SignPublic[:]),
		NotBefore: now, NotAfter: now.Add(certLifetime), CreatedAt: now,
	}
	if options.checkRoom {
		if err := checkTransitionRoom(tx, network.ID, row, now); err != nil {
			return err
		}
	}
	if err := tx.Create(&row).Error; err != nil {
		return err
	}
	if options.revokeOlder {
		if err := revokeBelow(tx, network.ID, node.NodeID, c.Generation, now); err != nil {
			return err
		}
	}
	return tx.Model(&model.MeshNativeNode{}).Where("id = ?", node.ID).Updates(map[string]any{
		"instance_id": c.InstanceID, "static_public": row.StaticPublic, "sign_public": row.SignPublic,
		"generation": c.Generation, "updated_at": now,
	}).Error
}

// checkTransitionRoom refuses next when the graph could not keep every old
// certificate that has to stay acceptable beside it (section 2.6 item 8):
// no entry is ever dropped early to make room.
func checkTransitionRoom(tx *gorm.DB, nativeID uint, next model.MeshNativeCertificate, now time.Time) error {
	certificates, err := liveCertificates(tx, nativeID, now)
	if err != nil {
		return err
	}
	latest := latestCertificates(certificates)
	latest[next.NodeID] = next
	entries, err := transitionEntries(tx, nativeID, certificates, latest, now)
	if err != nil {
		return err
	}
	perNode, rotations, renewals := 0, 0, 0
	for _, entry := range entries {
		if entry.previous.NodeID == next.NodeID {
			perNode++
		}
		if entry.rotation() {
			rotations++
		} else {
			renewals++
		}
	}
	if perNode > maxTransitionsPerNode || rotations > maxRotationEntries || renewals > maxRenewalEntries {
		return fmt.Errorf("%w: too many certificates of the node are still in transition", ErrRateLimited)
	}
	return nil
}

// Certificate answers the certificate a member may use now: its latest one
// that a published graph lists, nil when there is none, also when that one is
// revoked or the identity was reset. The caller has checked the member.
func Certificate(ctx context.Context, db *gorm.DB, nativeID uint, memberRef string) ([]byte, error) {
	var rows []model.MeshNativeCertificate
	err := db.WithContext(ctx).Where("native_id = ? AND graph_version > 0 AND node_id IN (?)", nativeID,
		db.Model(&model.MeshNativeNode{}).Select("node_id").Where("native_id = ? AND member_ref = ? AND sign_public IS NOT NULL", nativeID, memberRef)).
		Order("generation DESC").Limit(1).Find(&rows).Error
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	minimum, err := minimumGenerations(db.WithContext(ctx), nativeID)
	if err != nil || rows[0].Generation < minimum[rows[0].NodeID] {
		return nil, err
	}
	return rows[0].Certificate, nil
}

// signingKey answers the id and public key of the CA key that signs now: the
// oldest one that is neither retired nor expired.
func signingKey(tx *gorm.DB, network model.MeshNativeNetwork, now time.Time) (uint8, ed25519.PublicKey, error) {
	var rows []model.MeshNativeCAKey
	if err := tx.Where("native_id = ? AND retired_at IS NULL", network.ID).Order("key_id ASC").Find(&rows).Error; err != nil {
		return 0, nil, err
	}
	for _, row := range rows {
		if !now.Before(row.NotAfter) {
			continue
		}
		public, err := publicKey(row.PublicKey)
		if err != nil {
			return 0, nil, err
		}
		return row.KeyID, public[:], nil
	}
	return 0, nil, ErrCAUnavailable
}

func networkID(network model.MeshNativeNetwork) ([16]byte, error) {
	raw, err := hex.DecodeString(network.NetworkID)
	if err != nil || len(raw) != 16 {
		return [16]byte{}, fmt.Errorf("mesh native: network %d has a malformed id", network.ID)
	}
	return [16]byte(raw), nil
}

func publicKey(encoded string) ([32]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(raw) != 32 {
		return [32]byte{}, errors.New("mesh native: a stored public key is malformed")
	}
	return [32]byte(raw), nil
}

func nonceHash(nonce [16]byte) string {
	sum := sha256.Sum256(nonce[:])
	return hex.EncodeToString(sum[:])
}

// unix is t in Unix seconds, 0 before 1970.
func unix(t time.Time) uint64 {
	seconds := t.Unix()
	if seconds < 0 {
		return 0
	}
	return uint64(seconds)
}
