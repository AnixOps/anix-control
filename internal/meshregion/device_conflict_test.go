package meshregion

import (
	"context"
	"fmt"
	"net/netip"
	"testing"
	"time"

	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func deviceConflictFixture(t *testing.T, db *gorm.DB, id uint) (model.MeshDevice, string) {
	t.Helper()
	ctx := context.Background()
	device, err := CreateDevice(ctx, db, id, DeviceInput{Hostname: "device"}, now)
	require.NoError(t, err)
	require.NotNil(t, device.Address)
	token := "msd_test_conflict_owner"
	require.NoError(t, db.Create(&model.MeshDeviceToken{DeviceID: device.ID, TokenHash: hashToken(token), CreatedAt: now}).Error)
	return device, token
}

func TestDeviceConflictReassignsOnlyItsOwnAddress(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	region := region(t, db, "cn", "10.150.0.0/24")
	device, token := deviceConflictFixture(t, db, region.ID)
	old := *device.Address
	at := now.Add(time.Minute)

	require.ErrorIs(t, RequestAddressReassignment(ctx, db, "bad", region.Code, old, at), ErrUnauthorized)
	require.ErrorIs(t, RequestAddressReassignment(ctx, db, token, "eu", old, at), ErrConflict)
	require.NoError(t, RequestAddressReassignment(ctx, db, token, region.Code, old, at))
	var current model.MeshDevice
	require.NoError(t, findDevice(db, device.ID, &current))
	require.NotNil(t, current.Address)
	replacement := *current.Address
	require.NotEqual(t, old, replacement)

	require.NoError(t, RequestAddressReassignment(ctx, db, token, region.Code, old, at))
	require.ErrorIs(t, RequestAddressReassignment(ctx, db, token, region.Code, replacement, at), ErrConflict)
	require.NoError(t, findDevice(db, device.ID, &current))
	require.Equal(t, replacement, *current.Address)

	next, err := CreateDevice(ctx, db, region.ID, DeviceInput{Hostname: "other"}, at)
	require.NoError(t, err)
	require.NotEqual(t, old, *next.Address)
	late, err := CreateDevice(ctx, db, region.ID, DeviceInput{Hostname: "late"}, at.Add(deviceConflictHold))
	require.NoError(t, err)
	require.Equal(t, old, *late.Address)

	require.NoError(t, RevokeDevice(ctx, db, device.ID))
	require.ErrorIs(t, RequestAddressReassignment(ctx, db, token, region.Code, replacement, at), ErrUnauthorized)
}

func TestDeviceConflictDoesNotReclaimFromAnotherDeviceWhenPoolFull(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	region := region(t, db, "cn", "10.150.0.0/24")
	device, token := deviceConflictFixture(t, db, region.ID)
	first, last := pool(netip.MustParsePrefix(region.CIDR))
	oldUse := now.Add(-PoolReclaimAfter - time.Hour)
	for number := first; number <= last; number++ {
		address := addrOf(number).String()
		if address == *device.Address {
			continue
		}
		require.NoError(t, db.Create(&model.MeshDevice{
			RegionID: region.ID, Hostname: "idle", Address: &address, AddressUsedAt: &oldUse,
		}).Error)
	}
	require.ErrorIs(t, RequestAddressReassignment(ctx, db, token, region.Code, *device.Address, now), ErrPoolFull)
	var occupied, held int64
	require.NoError(t, db.Model(&model.MeshDevice{}).Where("region_id = ? AND address IS NOT NULL", region.ID).Count(&occupied).Error)
	require.Equal(t, int64(last-first+1), occupied)
	require.NoError(t, db.Model(&model.MeshDeviceConflictHold{}).Count(&held).Error)
	require.Zero(t, held)
}

func TestDeviceConflictDoesNotChangeFixedAddress(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	cn := region(t, db, "cn", "10.150.0.0/24")
	const fixed = "10.150.0.42"
	issued, err := CreateEnrollment(ctx, db, EnrollmentInput{RegionID: cn.ID, Hostname: "router", Role: RoleFull, Address: fixed}, nil, now)
	require.NoError(t, err)
	enrolled, err := Enroll(ctx, db, EnrollRequest{Token: issued.Token, DeviceKey: laptopKey, Features: meshFeatures}, now)
	require.NoError(t, err)
	require.ErrorIs(t, RequestAddressReassignment(ctx, db, enrolled.DeviceToken, cn.Code, fixed, now), ErrConflict)
	var device model.MeshDevice
	require.NoError(t, findDevice(db, enrolled.DeviceID, &device))
	require.NotNil(t, device.Address)
	require.Equal(t, fixed, *device.Address)
	var held int64
	require.NoError(t, db.Model(&model.MeshDeviceConflictHold{}).Count(&held).Error)
	require.Zero(t, held)
}

func TestPostgresConcurrentDeviceConflictOnlyMovesOnce(t *testing.T) {
	db := openPostgres(t)
	ctx := context.Background()
	region := region(t, db, "cn", "10.150.0.0/24")
	device, token := deviceConflictFixture(t, db, region.ID)
	reassign := func() error {
		return RequestAddressReassignment(ctx, db, token, region.Code, *device.Address, now)
	}
	for _, err := range together(reassign, reassign) {
		require.NoError(t, err)
	}
	var current model.MeshDevice
	require.NoError(t, findDevice(db, device.ID, &current))
	require.NotNil(t, current.Address)
	require.Equal(t, "10.150.0.129", *current.Address)
	var holds []model.MeshDeviceConflictHold
	require.NoError(t, db.Find(&holds).Error)
	require.Len(t, holds, 1)
	require.Equal(t, *device.Address, holds[0].Address)
}

func TestDeviceConflictKeepsBothAddressHolds(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	cn := region(t, db, "cn", "10.150.0.0/24")
	_, err := AddNode(ctx, db, cn.ID, proxy(1), false, now)
	require.NoError(t, err)
	device, token := deviceConflictFixture(t, db, cn.ID)
	admitted(t, db, device, 1)
	old := *device.Address
	_, err = CreateBridge(ctx, db, BridgeInput{
		Node: "proxy-1", Interface: "eth1", Routes: []string{"192.168.50.0/24"},
		Allow: []string{fmt.Sprintf("device:%d", device.ID)},
	}, now)
	require.NoError(t, err)
	require.Equal(t, []string{old + "/32"}, bridgeView(t, db, "proxy-1").Expanded)

	at := time.Now().UTC().Add(time.Minute)
	require.NoError(t, RequestAddressReassignment(ctx, db, token, cn.Code, old, at))
	view := bridgeView(t, db, "proxy-1")
	require.Equal(t, []string{old + "/32"}, view.Held)
	require.Equal(t, []string{"10.150.0.129/32"}, view.Expanded)
	available := func(at time.Time) string {
		t.Helper()
		var address string
		require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
			var err error
			address, err = allocatePoolAddress(tx, cn, at, false)
			return err
		}))
		return address
	}
	require.NotEqual(t, old, available(at.Add(deviceConflictHold)), "bridge hold outlives the temporary conflict hold")
	for _, elapsed := range []time.Duration{time.Second, 2 * time.Second} {
		received := at.Add(elapsed)
		require.NoError(t, RecordStatus(ctx, db, proxy(1), bridgeStatus(cn.Code, received, view.Expanded...), received, received))
		if elapsed == time.Second {
			require.Equal(t, []string{old + "/32"}, bridgeView(t, db, "proxy-1").Held)
		}
	}
	require.Empty(t, bridgeView(t, db, "proxy-1").Held)
	require.NotEqual(t, old, available(at.Add(time.Minute)), "bridge confirmation cannot clear the temporary conflict hold")
	require.Equal(t, old, available(at.Add(deviceConflictHold)))
}
