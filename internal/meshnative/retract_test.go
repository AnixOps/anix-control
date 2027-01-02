package meshnative_test

import (
	"context"
	"testing"
	"time"

	"github.com/AnixOps/anix-control/sdk/agentcontrol"
	"github.com/AnixOps/anix-control/v5/internal/features"
	"github.com/AnixOps/anix-control/v5/internal/meshnative"
	"github.com/AnixOps/anix-control/v5/internal/meshnative/wire"
	"github.com/AnixOps/anix-control/v5/internal/meshregion"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// enrolledFixture is a published network with both members enrolled, in a dev
// build, and a second region to move to.
func enrolledFixture(t *testing.T) *fixture {
	t.Helper()
	features.SetVersion("5.0.0.dev.1")
	t.Cleanup(func() { features.SetVersion("") })
	f := newFixture(t)
	require.NoError(t, f.db.Where("id = ?", 7).Delete(&model.MeshRegion{}).Error)
	require.NoError(t, f.db.Create(&model.MeshRegion{ID: 7, Code: "us", Name: "us", CIDR: "10.151.0.0/16", Enabled: true}).Error)
	require.NoError(t, f.enroll(nodeMember, newKeys(t), 1, nil))
	require.NoError(t, f.enroll(deviceMember, newKeys(t), 1, nil))
	require.True(t, f.publish(0))
	return f
}

func (f *fixture) homeMember() model.MeshMember {
	f.t.Helper()
	var row model.MeshMember
	require.NoError(f.t, f.db.Where("node_ref = ? AND home = ?", "proxy-1", true).Take(&row).Error)
	return row
}

func TestEveryRemovalPathPublishesAtOnce(t *testing.T) {
	ctx := context.Background()
	for name, test := range map[string]struct {
		member string
		remove func(f *fixture) error
	}{
		"device token revoked": {deviceMember, func(f *fixture) error { return meshregion.RevokeDevice(ctx, f.db, 1) }},
		"device deleted":       {deviceMember, func(f *fixture) error { return meshregion.DeleteDevice(ctx, f.db, 1, f.now) }},
		"device moved": {deviceMember, func(f *fixture) error {
			_, err := meshregion.MoveDevice(ctx, f.db, 1, 7, nil, f.now)
			return err
		}},
		"node removed": {nodeMember, func(f *fixture) error { return meshregion.RemoveNode(ctx, f.db, f.homeMember().ID) }},
		"node moved": {nodeMember, func(f *fixture) error {
			_, err := meshregion.UpdateMember(ctx, f.db, f.homeMember().ID, 7, false, nil, f.now)
			return err
		}},
		"node no longer a boundary": {nodeMember, func(f *fixture) error {
			_, err := meshregion.UpdateMember(ctx, f.db, f.homeMember().ID, 0, false, nil, f.now)
			return err
		}},
		"node retired": {nodeMember, func(f *fixture) error {
			node, err := agentcontrol.ParseAgentNode("proxy-1")
			if err != nil {
				return err
			}
			err = f.db.Transaction(func(tx *gorm.DB) error { return meshnative.RetireNodeTx(tx, node.String(), f.now) })
			meshnative.PublishPending(ctx, f.db, f.now)
			return err
		}},
		"suspended": {deviceMember, func(f *fixture) error {
			return meshnative.Suspend(ctx, f.db, f.network.ID, deviceMember, f.now)
		}},
		"identity reset": {deviceMember, func(f *fixture) error {
			return meshnative.Reset(ctx, f.db, f.network.ID, deviceMember, f.now)
		}},
		"consent withdrawn": {deviceMember, func(f *fixture) error {
			return meshnative.WithdrawConsent(ctx, f.db, f.network.ID, 1, f.now)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			f := enrolledFixture(t)
			f.now = f.now.Add(time.Second)
			require.NoError(t, test.remove(f))
			graph := f.latest()
			assert.Equal(t, uint64(2), graph.Version, "published by the call, without the worker")
			if name == "suspended" {
				assert.Equal(t, 1, f.records()[wire.PageSuspensions])
				return
			}
			rows := f.revocations()
			require.Len(t, rows, 1)
			assert.Equal(t, f.node(test.member).NodeID, rows[0].NodeID)
			assert.Equal(t, uint64(2), rows[0].Since)
			assert.Equal(t, 1, f.records()[wire.PageRevocations])
		})
	}
}

// Without the publisher (a stable build) the revocation is still written with
// the change, and a change that fails writes none.
func TestRevocationIsPartOfTheChange(t *testing.T) {
	f := enrolledFixture(t)
	features.SetVersion("")
	require.NoError(t, meshregion.RevokeDevice(context.Background(), f.db, 1))
	rows := f.revocations()
	require.Len(t, rows, 1)
	assert.Zero(t, rows[0].Since)
	assert.Equal(t, uint64(1), f.latest().Version)

	failed := f.db.Transaction(func(tx *gorm.DB) error {
		require.NoError(t, tx.Delete(&model.MeshMember{}, f.homeMember().ID).Error)
		require.NoError(t, meshnative.Retract(tx, f.now))
		return assert.AnError
	})
	require.ErrorIs(t, failed, assert.AnError)
	assert.Len(t, f.revocations(), 1)
}

func TestSuspendAndResume(t *testing.T) {
	f := enrolledFixture(t)
	ctx := context.Background()
	require.ErrorIs(t, meshnative.Suspend(ctx, f.db, f.network.ID, "device:9", f.now), meshnative.ErrNotMember)
	require.NoError(t, meshnative.Suspend(ctx, f.db, f.network.ID, deviceMember, f.now))
	require.NoError(t, meshnative.Suspend(ctx, f.db, f.network.ID, deviceMember, f.now), "again")
	require.ErrorIs(t, f.enroll2(deviceMember), meshnative.ErrSuspended)
	require.NoError(t, meshnative.Resume(ctx, f.db, f.network.ID, deviceMember, f.now))
	require.NoError(t, f.enroll2(deviceMember))
}

func TestNoConsentWithdrawalWhileActive(t *testing.T) {
	f := enrolledFixture(t)
	require.NoError(t, f.db.Model(&f.network).Update("state", model.MeshNativeStateActive).Error)
	require.ErrorIs(t, meshnative.WithdrawConsent(context.Background(), f.db, f.network.ID, 1, f.now), meshnative.ErrActive)
}

func TestDisabledRegionIssuesNothing(t *testing.T) {
	f := enrolledFixture(t)
	require.NoError(t, f.db.Model(&model.MeshRegion{ID: 1}).Update("enabled", false).Error)
	require.ErrorIs(t, f.enroll2(deviceMember), meshnative.ErrNoNetwork)
	assert.Empty(t, f.revocations())
}

func TestEnrollingAgainStartsOver(t *testing.T) {
	f := enrolledFixture(t)
	ctx := context.Background()
	issued, err := meshregion.CreateEnrollment(ctx, f.db, meshregion.EnrollmentInput{DeviceID: 1}, nil, f.now)
	require.NoError(t, err)
	f.now = f.now.Add(time.Second)
	_, err = meshregion.Enroll(ctx, f.db, meshregion.EnrollRequest{Token: issued.Token, DeviceKey: "device-key-0000000000000001"}, f.now)
	require.NoError(t, err)
	assert.Nil(t, f.node(deviceMember).SignPublic)
	assert.Nil(t, f.certificate(deviceMember))
	require.Len(t, f.revocations(), 1)
	assert.Equal(t, uint64(2), f.latest().Version)
}

// A grant that shrank and grew back before anything was published leaves the
// member with a revoked certificate: it gets a new one.
func TestGrantRestoredBeforePublishingIsReissued(t *testing.T) {
	f := enrolledFixture(t)
	ctx := context.Background()
	// A boundary node joins every region; the fixture's others have no range.
	require.NoError(t, f.db.Where("id NOT IN ?", []uint{1, 7}).Delete(&model.MeshRegion{}).Error)
	features.SetVersion("")
	for _, boundary := range []bool{false, true} {
		_, err := meshregion.UpdateMember(ctx, f.db, f.homeMember().ID, 0, boundary, nil, f.now)
		require.NoError(t, err)
	}
	require.Len(t, f.revocations(), 1)
	require.True(t, f.publish(time.Second))
	assert.Equal(t, 2, f.records()[wire.PageMembers])
	assert.Equal(t, uint32(2), f.certificate(nodeMember).Generation)
}

// The subnets of a full node are confirmed outside the shared change path.
func TestSubnetTakenAwayPublishesAtOnce(t *testing.T) {
	for name, set := range map[string]func(f *fixture) error{
		"set": func(f *fixture) error {
			_, err := meshregion.SetDeviceSubnets(context.Background(), f.db, 1, nil, f.now)
			return err
		},
		"approved": func(f *fixture) error {
			ctx, subnets := context.Background(), []string{"192.168.9.0/24"}
			if err := meshregion.RequestDeviceSubnets(ctx, f.db, model.MeshDevice{ID: 1}, subnets, f.now); err != nil {
				return err
			}
			_, err := meshregion.ApproveDeviceSubnets(ctx, f.db, 1, subnets, f.now)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := enrolledFixture(t)
			device := uint(1)
			require.NoError(t, f.db.Create(&model.MeshFullNode{EnrollmentID: 1, DeviceID: &device, Address: "10.150.128.1", Subnets: "192.168.7.0/24", CreatedAt: f.now, UpdatedAt: f.now}).Error)
			require.True(t, f.publish(time.Minute))
			require.Len(t, f.certificate(deviceMember).Advertise, 1)
			before, version := f.revocations(), f.latest().Version
			f.now = f.now.Add(time.Second)
			require.NoError(t, set(f))
			assert.Equal(t, version+1, f.latest().Version, "published by the call, without the worker")
			rows := f.revocations()
			require.Len(t, rows, 1)
			assert.NotEqual(t, before, rows)
			assert.Equal(t, f.node(deviceMember).NodeID, rows[0].NodeID)
			assert.Equal(t, version+1, rows[0].Since)
		})
	}
}

// Parameters handed out before a reset enroll nobody after it.
func TestResetEndsOutstandingParameters(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	request := f.request(deviceMember, newKeys(t), 1, nil)
	require.NoError(t, f.db.Transaction(func(tx *gorm.DB) error { return meshnative.ResetDeviceTx(tx, 1, f.now) }))
	require.ErrorIs(t, meshnative.Enroll(ctx, f.db, f.network.ID, deviceMember, request, f.now), meshnative.ErrNonce)
}
