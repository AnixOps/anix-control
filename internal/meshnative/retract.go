package meshnative

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"strconv"
	"time"

	"github.com/AnixOps/anix-control/v5/internal/features"
	"github.com/AnixOps/anix-control/v5/internal/meshnative/wire"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Taking a member's access away writes the revocation or suspension in the
// transaction that takes it away, and publishes after the commit
// (PublishPending). The worker (Publisher) only catches what that misses.

// ErrActive: consent is not withdrawn while the network is active
// (agent-contract.md section 7.9).
var ErrActive = errors.New("mesh native: the network is active")

// NodeMember and DeviceMember are the member references of an Agent node
// ("proxy-1") and of a device.
func NodeMember(nodeRef string) string { return memberNodePrefix + nodeRef }

// DeviceMember is the member reference of the device id.
func DeviceMember(id uint) string {
	return memberDevicePrefix + strconv.FormatUint(uint64(id), 10)
}

// Retract writes, in tx, the revocations a change of the memberships made in tx
// calls for, in every network: of every node that is no member any more, whose
// identity is also reset, and of every certificate that grants more than its
// member now has. It needs no CA key, so a removal never fails for the lack of
// one; the reduced members get new certificates when the graph is published.
func Retract(tx *gorm.DB, now time.Time) error {
	var ids []uint
	if err := tx.Model(&model.MeshNativeNetwork{}).Order("id ASC").Pluck("id", &ids).Error; err != nil {
		return err
	}
	now = now.UTC().Truncate(time.Second)
	for _, id := range ids {
		network, err := lockNetwork(tx, id)
		if err != nil {
			return err
		}
		var issued int64
		if err := tx.Model(&model.MeshNativeNode{}).Where("native_id = ? AND generation > 0", id).Count(&issued).Error; err != nil {
			return err
		}
		if issued == 0 {
			continue
		}
		profiles, err := memberProfiles(tx, network)
		if err != nil {
			return err
		}
		if err := revokeDeparted(tx, network, profiles, now); err != nil {
			return err
		}
		if err := revokeReduced(tx, network, profiles, now); err != nil {
			return err
		}
	}
	return nil
}

// revokeReduced revokes the certificates of the members whose grant shrank.
func revokeReduced(tx *gorm.DB, network model.MeshNativeNetwork, profiles map[string]profile, now time.Time) error {
	nodes, certificates, err := currentCertificates(tx, network.ID)
	if err != nil {
		return err
	}
	for _, node := range nodes {
		p, member := profiles[node.MemberRef]
		row, issued := certificates[node.NodeID]
		if !member || !issued || node.Generation >= math.MaxUint32-generationAhead {
			continue
		}
		c, err := wire.DecodeCertificate(row.Certificate)
		if err != nil {
			return err
		}
		next := *c
		p.certificate(&next)
		if !reduces(c, &next) {
			continue
		}
		if err := revokeBelow(tx, network.ID, node.NodeID, node.Generation+1, now); err != nil {
			return err
		}
	}
	return nil
}

// RetireNodeTx revokes, in tx, the native identity of an Agent node that is
// being retired or deleted, in every network, whether or not its memberships
// are removed too.
func RetireNodeTx(tx *gorm.DB, nodeRef string, now time.Time) error {
	if !tx.Migrator().HasTable(&model.MeshNativeNetwork{}) {
		return nil
	}
	return resetEverywhere(tx, NodeMember(nodeRef), now)
}

// ResetDeviceTx revokes, in tx, the native identity of a device that enrolls
// again: it starts over with new keys (agent-contract.md section 7.6).
func ResetDeviceTx(tx *gorm.DB, deviceID uint, now time.Time) error {
	return resetEverywhere(tx, DeviceMember(deviceID), now)
}

func resetEverywhere(tx *gorm.DB, memberRef string, now time.Time) error {
	var ids []uint
	if err := tx.Model(&model.MeshNativeNetwork{}).Order("id ASC").Pluck("id", &ids).Error; err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := lockNetwork(tx, id); err != nil {
			return err
		}
		var nodes []model.MeshNativeNode
		if err := tx.Where("native_id = ? AND member_ref = ?", id, memberRef).Limit(1).Find(&nodes).Error; err != nil {
			return err
		}
		if len(nodes) == 0 {
			continue
		}
		if err := resetIdentity(tx, nodes[0], now.UTC().Truncate(time.Second)); err != nil {
			return err
		}
	}
	return nil
}

// resetIdentity drops the keys of the node and revokes its certificates. The
// parameters handed out before end with it: a request that was authenticated
// before the reset does not enroll the node again after it. They are marked
// used, not deleted, so that they still count for the rate limit.
func resetIdentity(tx *gorm.DB, node model.MeshNativeNode, now time.Time) error {
	if err := tx.Model(&model.MeshNativeNonce{}).Where("native_id = ? AND member_ref = ? AND used_at IS NULL", node.NativeID, node.MemberRef).
		Update("used_at", now).Error; err != nil {
		return err
	}
	if node.Generation == 0 || node.Generation == math.MaxUint32 {
		return nil
	}
	if err := tx.Model(&model.MeshNativeNode{}).Where("id = ?", node.ID).
		Updates(map[string]any{"instance_id": nil, "static_public": nil, "sign_public": nil, "updated_at": now}).Error; err != nil {
		return err
	}
	var live int64
	if err := tx.Model(&model.MeshNativeCertificate{}).Where("native_id = ? AND node_id = ? AND not_after > ?", node.NativeID, node.NodeID, now.Add(-clockSkew)).
		Count(&live).Error; err != nil || live == 0 {
		return err
	}
	return revokeBelow(tx, node.NativeID, node.NodeID, node.Generation+1, now)
}

// memberChange runs write on the node of a current member of the network, with
// the network locked, and publishes. A device that withdrew counts: an
// administrator suspends it so that the switch does not wait for it, and
// resumes it, as a suspension also keeps it out of the compatibility plane.
func memberChange(ctx context.Context, db *gorm.DB, nativeID uint, memberRef string, now time.Time,
	write func(tx *gorm.DB, network model.MeshNativeNetwork, node model.MeshNativeNode) error) error {
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		network, err := lockNetwork(tx, nativeID)
		if err != nil {
			return err
		}
		profiles, err := regionProfiles(tx, network)
		if err != nil {
			return err
		}
		if _, ok := profiles[memberRef]; !ok {
			return ErrNotMember
		}
		if _, err := AllocateNodeID(ctx, tx, nativeID, memberRef, now.UTC()); err != nil {
			return err
		}
		var node model.MeshNativeNode
		if err := tx.Where("native_id = ? AND member_ref = ?", nativeID, memberRef).Take(&node).Error; err != nil {
			return err
		}
		return write(tx, network, node)
	})
	if err != nil {
		return err
	}
	PublishPending(ctx, db, now)
	return nil
}

// ConfigChanged tells the members that their configurations changed: the
// admission list of the compatibility plane or the state of a network.
// internal/meshregion, which owns the configurations and imports this package,
// sets it.
var ConfigChanged func(ctx context.Context, db *gorm.DB) error

// tellMembers calls ConfigChanged after a change committed. A failure only
// delays the members' next configuration.
func tellMembers(ctx context.Context, db *gorm.DB) {
	if ConfigChanged == nil {
		return
	}
	if err := ConfigChanged(context.WithoutCancel(ctx), db); err != nil {
		slog.Warn("mesh native: telling the members of a change failed", "error", err)
	}
}

// admissionChange is memberChange for a change of the suspensions, which also
// decide who the compatibility plane admits (SuspendedMembers).
func admissionChange(ctx context.Context, db *gorm.DB, nativeID uint, memberRef string, now time.Time,
	write func(tx *gorm.DB, network model.MeshNativeNetwork, node model.MeshNativeNode) error) error {
	if err := memberChange(ctx, db, nativeID, memberRef, now, write); err != nil {
		return err
	}
	tellMembers(ctx, db)
	return nil
}

// SuspendedMembers answers, by region id, the references of the suspended
// members (NodeMember, DeviceMember). The compatibility plane does not admit
// them either, whatever the state of the native protocol: switching it off
// does not lift a suspension (protocol section 13.9).
func SuspendedMembers(db *gorm.DB, regionIDs []uint) (map[uint]map[string]bool, error) {
	var rows []struct {
		RegionID  uint
		MemberRef string
	}
	if err := db.Table(model.MeshNativeSuspension{}.TableName()+" AS s").
		Select("w.region_id AS region_id", "n.member_ref AS member_ref").
		Joins("JOIN "+model.MeshNativeNode{}.TableName()+" AS n ON n.native_id = s.native_id AND n.node_id = s.node_id").
		Joins("JOIN "+model.MeshNativeNetwork{}.TableName()+" AS w ON w.id = s.native_id").
		Where("w.region_id IN ?", regionIDs).Scan(&rows).Error; err != nil {
		return nil, err
	}
	suspended := map[uint]map[string]bool{}
	for _, row := range rows {
		if suspended[row.RegionID] == nil {
			suspended[row.RegionID] = map[string]bool{}
		}
		suspended[row.RegionID][row.MemberRef] = true
	}
	return suspended, nil
}

// Suspend refuses the member until Resume: peers end its sessions, it gets no
// certificate and it leaves the admission list of the compatibility plane. The
// caller has authorized the administrator.
func Suspend(ctx context.Context, db *gorm.DB, nativeID uint, memberRef string, now time.Time) error {
	return admissionChange(ctx, db, nativeID, memberRef, now, func(tx *gorm.DB, _ model.MeshNativeNetwork, node model.MeshNativeNode) error {
		return tx.Clauses(clause.OnConflict{DoNothing: true}).
			Create(&model.MeshNativeSuspension{NativeID: nativeID, NodeID: node.NodeID, CreatedAt: now.UTC()}).Error
	})
}

// Resume lifts a suspension; the graph follows within a minute.
func Resume(ctx context.Context, db *gorm.DB, nativeID uint, memberRef string, now time.Time) error {
	return admissionChange(ctx, db, nativeID, memberRef, now, func(tx *gorm.DB, _ model.MeshNativeNetwork, node model.MeshNativeNode) error {
		return tx.Where("native_id = ? AND node_id = ?", nativeID, node.NodeID).Delete(&model.MeshNativeSuspension{}).Error
	})
}

// Reset revokes the member's certificates; it enrolls again with new keys
// (agent-contract.md section 7.6). The caller has authorized the
// administrator.
func Reset(ctx context.Context, db *gorm.DB, nativeID uint, memberRef string, now time.Time) error {
	return memberChange(ctx, db, nativeID, memberRef, now, func(tx *gorm.DB, _ model.MeshNativeNetwork, node model.MeshNativeNode) error {
		return resetIdentity(tx, node, now.UTC().Truncate(time.Second))
	})
}

// WithdrawConsent takes a device out of the network's native protocol and
// revokes its certificates (agent-contract.md section 7.9). The caller has
// authenticated the device.
func WithdrawConsent(ctx context.Context, db *gorm.DB, nativeID, deviceID uint, now time.Time) error {
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		network, err := lockNetwork(tx, nativeID)
		if err != nil {
			return err
		}
		if network.State == model.MeshNativeStateActive {
			return ErrActive
		}
		updated := tx.Model(&model.MeshNativeNode{}).Where("native_id = ? AND member_ref = ?", nativeID, DeviceMember(deviceID)).
			Updates(map[string]any{"consent": model.MeshNativeConsentWithdrawn, "consent_at": now.UTC()})
		if updated.Error != nil {
			return updated.Error
		}
		// A device that never asked for parameters has nothing to withdraw.
		if updated.RowsAffected == 0 {
			return nil
		}
		var node model.MeshNativeNode
		if err := tx.Where("native_id = ? AND member_ref = ?", nativeID, DeviceMember(deviceID)).Take(&node).Error; err != nil {
			return err
		}
		return resetIdentity(tx, node, now.UTC().Truncate(time.Second))
	})
	if err != nil {
		return err
	}
	PublishPending(ctx, db, now)
	return nil
}

// PublishPending publishes at once the graph of every network that has a
// revocation or suspension no version carries yet. It is called after the
// change committed, so it does not end with the request's context, and it only
// logs a failure: the change stands, and the worker tries again.
func PublishPending(ctx context.Context, db *gorm.DB, now time.Time) {
	if !features.Enabled(Feature) {
		return
	}
	db = db.WithContext(context.WithoutCancel(ctx))
	if !db.Migrator().HasTable(&model.MeshNativeNetwork{}) {
		return
	}
	var ids []uint
	if err := db.Model(&model.MeshNativeNetwork{}).
		Where("state IN ? AND (id IN (?) OR id IN (?))", publishedStates,
			db.Model(&model.MeshNativeRevocation{}).Select("native_id").Where("since = 0"),
			db.Model(&model.MeshNativeSuspension{}).Select("native_id").Where("since = 0")).
		Order("id ASC").Pluck("id", &ids).Error; err != nil {
		slog.Warn("mesh native: publishing at once failed, the worker retries", "error", err)
		return
	}
	for _, id := range ids {
		if _, err := Publish(db.Statement.Context, db, id, now); err != nil {
			slog.Warn("mesh native: publishing at once failed, the worker retries", "network", id, "error", err)
		}
	}
}
