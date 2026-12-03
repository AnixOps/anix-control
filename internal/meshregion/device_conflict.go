package meshregion

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"time"

	"github.com/AnixOps/anix-control/v5/internal/model"
	"gorm.io/gorm"
)

// Give peers time to withdraw the stale route. The same device can hold
// only its last disputed address, and the region reserves a bounded share.
const deviceConflictHold = 15 * time.Minute

var errDeviceAddressChanged = errors.New("mesh device address already changed")

// RequestAddressReassignment changes only the active credential's own pool
// address. The caller must re-read configuration before using a new address.
func RequestAddressReassignment(ctx context.Context, db *gorm.DB, token, regionCode, rawAddress string, now time.Time) error {
	expected, err := netip.ParseAddr(rawAddress)
	if err != nil || !expected.Is4() {
		return invalid("address: expected an IPv4 address")
	}
	if !strings.HasPrefix(token, deviceTokenPrefix) {
		return ErrUnauthorized
	}
	// Reject an unauthenticated request before acquiring the bridge lock.
	tokenHash := hashToken(token)
	var owner model.MeshDeviceToken
	if err := db.WithContext(ctx).Select("device_id").Where("token_hash = ?", tokenHash).Take(&owner).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrUnauthorized
		}
		return err
	}
	err = change(ctx, db, func(tx *gorm.DB) error {
		var auth model.MeshDeviceToken
		if err := tx.Where("device_id = ? AND token_hash = ?", owner.DeviceID, tokenHash).Take(&auth).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrUnauthorized
			}
			return err
		}
		var device model.MeshDevice
		if err := findDevice(tx, auth.DeviceID, &device); err != nil {
			return err
		}
		var region model.MeshRegion
		if err := findLockedRegion(tx, device.RegionID, &region); err != nil {
			return err
		}
		if err := lockRows(tx, &model.MeshDevice{}, "id = ?", device.ID); err != nil {
			return err
		}
		if err := findDevice(tx, device.ID, &device); err != nil {
			return err
		}
		if device.RegionID != region.ID || region.Code != regionCode || !region.Enabled || device.Address == nil {
			return conflict("the device has no active address in the reported region")
		}
		if *device.Address != expected.String() {
			return errDeviceAddressChanged
		}
		if _, full, err := isFullNode(tx, device.ID); err != nil {
			return err
		} else if full {
			return conflict("a fixed address cannot be reassigned by the device")
		}
		prefix, err := netip.ParsePrefix(region.CIDR)
		if err != nil {
			return err
		}
		first, last := pool(prefix)
		if expected.Less(addrOf(first)) || addrOf(last).Less(expected) {
			return conflict("the reported address is outside the device pool")
		}
		if err := takeDeviceConflictHold(tx, device.ID, region.ID, expected, PoolSize(prefix), now); err != nil {
			return err
		}
		replacement, err := allocatePoolAddress(tx, region, now, false)
		if err != nil {
			return err
		}
		return updateExisting(tx, &model.MeshDevice{}, device.ID, map[string]any{
			"address": replacement, "address_used_at": now, "updated_at": now,
		}, "device")
	})
	if errors.Is(err, errDeviceAddressChanged) {
		return nil
	}
	return err
}

func takeDeviceConflictHold(tx *gorm.DB, deviceID, regionID uint, oldAddress netip.Addr, poolSize int, now time.Time) error {
	if err := tx.Where("expires_at <= ?", now).Delete(&model.MeshDeviceConflictHold{}).Error; err != nil {
		return err
	}
	var recent int64
	if err := tx.Model(&model.MeshDeviceConflictHold{}).Where("device_id = ?", deviceID).Count(&recent).Error; err != nil {
		return err
	}
	if recent > 0 {
		return conflict("the device recently changed its conflicted address")
	}
	if err := tx.Model(&model.MeshDeviceConflictHold{}).Where("region_id = ?", regionID).Count(&recent).Error; err != nil {
		return err
	}
	// A contention storm must not reserve most of a region's free pool.
	if recent >= int64(max(1, poolSize/4)) {
		return conflict("the region has too many recently conflicted addresses")
	}
	return tx.Create(&model.MeshDeviceConflictHold{
		DeviceID: deviceID, RegionID: regionID, Address: oldAddress.String(), ExpiresAt: now.Add(deviceConflictHold),
	}).Error
}
