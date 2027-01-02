package meshnative

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/AnixOps/anix-control/v5/internal/model"
	"gorm.io/gorm"
)

// The switch of a network (agent-contract.md section 7.2): off, preparing,
// active, disabling and off again. The panel alone moves it, on an
// administrator's word, except for the last step, which the worker takes when
// every member is back on the compatibility protocol (settleDisabling). What
// blocks a step is checked in preflight.go.

var (
	// ErrTransition: the network's state does not allow the step.
	ErrTransition = errors.New("mesh native: the network's state does not allow this")
	// ErrRegionDisabled: a disabled region's network cannot be switched on.
	ErrRegionDisabled = errors.New("mesh native: the region is disabled")
)

// BlockedError is a step the check before it refuses.
type BlockedError struct{ Blockers []Blocker }

func (e *BlockedError) Error() string {
	return fmt.Sprintf("mesh native: %d blockers prevent the switch", len(e.Blockers))
}

// Network answers the native network of the region, ErrNoNetwork while it
// never had one.
func Network(ctx context.Context, db *gorm.DB, regionID uint) (model.MeshNativeNetwork, error) {
	var rows []model.MeshNativeNetwork
	if err := db.WithContext(ctx).Where("region_id = ?", regionID).Limit(1).Find(&rows).Error; err != nil {
		return model.MeshNativeNetwork{}, err
	}
	if len(rows) == 0 {
		return model.MeshNativeNetwork{}, ErrNoNetwork
	}
	return rows[0], nil
}

// Prepare switches the region's network on: off to preparing. The members stay
// on the compatibility protocol while they enroll. It creates the native
// network the first time. The caller has authorized the administrator, here
// and for every other step.
func Prepare(ctx context.Context, db *gorm.DB, regionID uint, now time.Time) error {
	// Checked first, so that a refused call creates no network and no CA key.
	status, err := Check(ctx, db, regionID, now)
	if err != nil {
		return err
	}
	if status.State != model.MeshNativeStateOff {
		return ErrTransition
	}
	if blockers := status.blocking(false); len(blockers) > 0 {
		return &BlockedError{Blockers: blockers}
	}
	network, err := EnsureNetwork(ctx, db, regionID, now.UTC())
	if err != nil {
		return err
	}
	if err := step(ctx, db, network.ID, model.MeshNativeStateOff, model.MeshNativeStatePreparing, now, gate(ctx, now, false)); err != nil {
		return err
	}
	// The members get their certificates only once a graph exists; a failure
	// here only leaves it to the worker.
	if _, err := Publish(context.WithoutCancel(ctx), db, network.ID, now); err != nil {
		slog.Warn("mesh native: the first graph was not published, the worker retries", "network", network.ID, "error", err)
	}
	tellMembers(ctx, db)
	return nil
}

// Activate moves the whole network to the native protocol: preparing to
// active, refused with a BlockedError unless the check passes in the same
// transaction.
func Activate(ctx context.Context, db *gorm.DB, regionID uint, now time.Time) error {
	network, err := Network(ctx, db, regionID)
	if errors.Is(err, ErrNoNetwork) {
		return ErrTransition
	}
	if err != nil {
		return err
	}
	return step(ctx, db, network.ID, model.MeshNativeStatePreparing, model.MeshNativeStateActive, now, gate(ctx, now, true))
}

// Cancel takes a preparing network back to off; nothing was switched over.
func Cancel(ctx context.Context, db *gorm.DB, regionID uint, now time.Time) error {
	return stepBack(ctx, db, regionID, model.MeshNativeStatePreparing, model.MeshNativeStateOff, now)
}

// Disable takes an active network back to the compatibility protocol: active
// to disabling. Nothing is checked, as it is also the way out when the native
// protocol fails.
func Disable(ctx context.Context, db *gorm.DB, regionID uint, now time.Time) error {
	return stepBack(ctx, db, regionID, model.MeshNativeStateActive, model.MeshNativeStateDisabling, now)
}

func stepBack(ctx context.Context, db *gorm.DB, regionID uint, from, to string, now time.Time) error {
	network, err := Network(ctx, db, regionID)
	if errors.Is(err, ErrNoNetwork) {
		return ErrTransition
	}
	if err != nil {
		return err
	}
	return step(ctx, db, network.ID, from, to, now, nil)
}

// gate refuses a step while the check finds blockers: all of them for the
// switch to active, those of the network itself before that.
func gate(ctx context.Context, now time.Time, members bool) func(tx *gorm.DB, network model.MeshNativeNetwork) error {
	return func(tx *gorm.DB, network model.MeshNativeNetwork) error {
		status, err := Check(ctx, tx, network.RegionID, now)
		if err != nil {
			return err
		}
		if blockers := status.blocking(members); len(blockers) > 0 {
			return &BlockedError{Blockers: blockers}
		}
		return nil
	}
}

// step moves the network from one state to another, with the network locked so
// that concurrent calls take one step.
func step(ctx context.Context, db *gorm.DB, nativeID uint, from, to string, now time.Time,
	check func(tx *gorm.DB, network model.MeshNativeNetwork) error) error {
	now = now.UTC()
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		network, err := lockNetwork(tx, nativeID)
		if err != nil {
			return err
		}
		if network.State != from {
			return ErrTransition
		}
		if check != nil {
			var enabled int64
			if err := tx.Model(&model.MeshRegion{}).Where("id = ? AND enabled = ?", network.RegionID, true).Count(&enabled).Error; err != nil {
				return err
			}
			if enabled == 0 {
				return ErrRegionDisabled
			}
			if err := check(tx, network); err != nil {
				return err
			}
		}
		return tx.Model(&network).Updates(map[string]any{"state": to, "state_changed_at": now, "updated_at": now}).Error
	})
	// Preparing is announced once its first graph is published.
	if err == nil && to != model.MeshNativeStatePreparing {
		tellMembers(ctx, db)
	}
	return err
}

// settleDisabling switches off the disabling networks whose members are all
// done: each reported off since the switch began, never ran the native
// protocol, or was not heard of for 24 hours. A member heard of later is still told off.
func settleDisabling(ctx context.Context, db *gorm.DB, now time.Time) error {
	var ids []uint
	if err := db.WithContext(ctx).Model(&model.MeshNativeNetwork{}).Where("state = ?", model.MeshNativeStateDisabling).
		Order("id ASC").Pluck("id", &ids).Error; err != nil {
		return err
	}
	var failures []error
	for _, id := range ids {
		if err := settleNetwork(ctx, db, id, now.UTC()); err != nil {
			failures = append(failures, fmt.Errorf("network %d: switching off: %w", id, err))
		}
	}
	return errors.Join(failures...)
}

func settleNetwork(ctx context.Context, db *gorm.DB, nativeID uint, now time.Time) error {
	switched := false
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		network, err := lockNetwork(tx, nativeID)
		if err != nil || network.State != model.MeshNativeStateDisabling {
			return err
		}
		var region model.MeshRegion
		if err := tx.Take(&region, network.RegionID).Error; err != nil {
			return err
		}
		profiles, err := regionProfiles(tx, network)
		if err != nil {
			return err
		}
		refs := make([]string, 0, len(profiles))
		for ref := range profiles {
			refs = append(refs, ref)
		}
		slices.Sort(refs)
		reports, err := memberReports(tx, region.Code, refs)
		if err != nil {
			return err
		}
		ids, err := loadIdentities(tx, network)
		if err != nil {
			return err
		}
		for _, ref := range refs {
			report, heard := reports[ref]
			if !heard || now.Sub(report.received) > offlineAfter {
				continue
			}
			// A disabled region gives its members no network at all, so
			// none of them reports a state any more.
			gone := !region.Enabled && !report.listed
			off := report.native != nil && report.native.State == model.MeshNativeStateOff
			// A member without the capability (it was suspended for the switch)
			// or that never had a certificate (an unapproved node) has no
			// native plane to leave and reports no state.
			never := report.native == nil && (report.incapable || ids.nodes[ref].Generation == 0)
			if !report.received.After(network.StateChangedAt) || !gone && !off && !never {
				return nil
			}
		}
		if err := tx.Model(&network).Updates(map[string]any{"state": model.MeshNativeStateOff, "state_changed_at": now, "updated_at": now}).Error; err != nil {
			return err
		}
		regionID := region.ID
		switched = true
		return tx.Create(&model.OperationLog{Username: "system", Action: "mesh_native_off", Module: "mesh",
			TargetType: "mesh", TargetID: &regionID, Content: fmt.Sprintf(`{"region_id":%d,"from":"disabling"}`, regionID), Status: 1}).Error
	})
	if err == nil && switched {
		tellMembers(ctx, db)
	}
	return err
}
