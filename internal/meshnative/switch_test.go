package meshnative_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/AnixOps/anix-control/v5/internal/features"
	"github.com/AnixOps/anix-control/v5/internal/meshnative"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm/clause"
)

// report stores a mesh.status of the member with the given native object.
func (f *fixture) report(statusRef string, received time.Time, native any) {
	f.t.Helper()
	payload, err := json.Marshal(map[string]any{
		"features":        []string{"mesh_native", "mesh_native_protocol_v1"},
		"kernel_features": []string{"mesh_native_protocol_v1"},
		"networks":        []any{map[string]any{"id": "cn", "native": native}},
	})
	require.NoError(f.t, err)
	require.NoError(f.t, f.db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "node_ref"}}, UpdateAll: true}).
		Create(&model.MeshStatus{NodeRef: statusRef, Payload: string(payload), ObservedAt: received, ReceivedAt: received}).Error)
}

// ready is what a member that holds its certificate and the graph reports.
func (f *fixture) ready(member, state string) map[string]any {
	f.t.Helper()
	var node model.MeshNativeNode
	require.NoError(f.t, f.db.Where("native_id = ? AND member_ref = ?", f.network.ID, member).Take(&node).Error)
	var network model.MeshNativeNetwork
	require.NoError(f.t, f.db.Take(&network, f.network.ID).Error)
	return map[string]any{"state": state, "failure": nil,
		"certificate": map[string]any{"generation": node.Generation, "not_after": f.now.Add(time.Hour).Unix()},
		"graph":       map[string]any{"version": network.GraphVersion, "valid_until": f.now.Add(time.Hour).Unix(), "expired": false}}
}

func (f *fixture) state() string {
	f.t.Helper()
	status, err := meshnative.Check(context.Background(), f.db, 1, f.now)
	require.NoError(f.t, err)
	return status.State
}

// blockers answers "code ref detail" of what keeps the network from active.
func (f *fixture) blockers() []string {
	f.t.Helper()
	status, err := meshnative.Check(context.Background(), f.db, 1, f.now)
	require.NoError(f.t, err)
	var out []string
	for _, b := range status.Blockers {
		out = append(out, b.Code+" "+b.Ref+" "+b.Detail)
	}
	return out
}

func TestSwitch(t *testing.T) {
	features.SetVersion("5.0.0.dev.1")
	t.Cleanup(func() { features.SetVersion("") })
	f := newFixture(t)
	require.NoError(t, f.db.AutoMigrate(&model.OperationLog{}))
	ctx := context.Background()
	require.NoError(t, f.db.Model(&f.network).Update("state", model.MeshNativeStateOff).Error)

	// Off: only prepare is a step.
	for _, step := range []func(context.Context) error{
		func(ctx context.Context) error { return meshnative.Activate(ctx, f.db, 1, f.now) },
		func(ctx context.Context) error { return meshnative.Cancel(ctx, f.db, 1, f.now) },
		func(ctx context.Context) error { return meshnative.Disable(ctx, f.db, 1, f.now) },
	} {
		assert.ErrorIs(t, step(ctx), meshnative.ErrTransition)
	}
	require.NoError(t, meshnative.Prepare(ctx, f.db, 1, f.now))
	assert.Equal(t, model.MeshNativeStatePreparing, f.state())
	require.NoError(t, meshnative.Cancel(ctx, f.db, 1, f.now))
	require.NoError(t, meshnative.Prepare(ctx, f.db, 1, f.now))

	assert.Equal(t, []string{"member_offline device:1 ", "member_offline node:proxy-1 "}, f.blockers())
	var blocked *meshnative.BlockedError
	require.True(t, errors.As(meshnative.Activate(ctx, f.db, 1, f.now), &blocked))
	assert.Len(t, blocked.Blockers, 2)
	assert.Equal(t, model.MeshNativeStatePreparing, f.state())

	// An old report and a member without the capability.
	f.report("device-1", f.now.Add(-25*time.Hour), nil)
	require.NoError(t, f.db.Create(&model.MeshStatus{NodeRef: "proxy-1", Payload: `{"networks":[]}`, ObservedAt: f.now, ReceivedAt: f.now}).Error)
	assert.Equal(t, []string{"member_offline device:1 ", "member_unsupported node:proxy-1 "}, f.blockers())

	// Reporting, without consent or certificates.
	f.report("device-1", f.now, nil)
	f.report("proxy-1", f.now, map[string]any{"state": "preparing", "failure": map[string]any{"code": "native_port_in_use"}})
	assert.Equal(t, []string{"member_declined device:1 ", "member_not_ready node:proxy-1 native_port_in_use"}, f.blockers())

	for _, member := range []string{nodeMember, deviceMember} {
		require.NoError(t, f.enroll(member, newKeys(t), 1, nil))
	}
	require.True(t, f.publish(2*time.Minute))
	f.report("proxy-1", f.now, f.ready(nodeMember, "preparing"))
	stale := f.ready(deviceMember, "preparing")
	stale["graph"].(map[string]any)["version"] = 1
	f.report("device-1", f.now, stale)
	assert.Equal(t, []string{"member_not_ready device:1 graph_missing"}, f.blockers())

	// A suspended member is not waited for.
	require.NoError(t, meshnative.Suspend(ctx, f.db, f.network.ID, deviceMember, f.now))
	f.report("proxy-1", f.now, f.ready(nodeMember, "preparing"))
	assert.Empty(t, f.blockers())
	require.NoError(t, meshnative.Resume(ctx, f.db, f.network.ID, deviceMember, f.now))
	f.report("proxy-1", f.now, f.ready(nodeMember, "preparing"))
	f.report("device-1", f.now, f.ready(deviceMember, "preparing"))
	require.Empty(t, f.blockers())

	require.NoError(t, meshnative.Activate(ctx, f.db, 1, f.now))
	assert.Equal(t, model.MeshNativeStateActive, f.state())
	assert.ErrorIs(t, meshnative.Cancel(ctx, f.db, 1, f.now), meshnative.ErrTransition)
	require.NoError(t, meshnative.Disable(ctx, f.db, 1, f.now))

	// Disabling ends when every member reported off since, or is long gone.
	publisher := &meshnative.Publisher{DB: f.db}
	later := f.now.Add(time.Minute)
	require.NoError(t, publisher.RunOnce(ctx, later))
	assert.Equal(t, model.MeshNativeStateDisabling, f.state())
	f.report("proxy-1", later, map[string]any{"state": "off"})
	require.NoError(t, publisher.RunOnce(ctx, later))
	assert.Equal(t, model.MeshNativeStateDisabling, f.state(), "the device still reports preparing")
	f.report("device-1", f.now.Add(-24*time.Hour), map[string]any{"state": "active"})
	require.NoError(t, publisher.RunOnce(ctx, later))
	assert.Equal(t, model.MeshNativeStateOff, f.state())
	var audited int64
	require.NoError(t, f.db.Model(&model.OperationLog{}).Where("action = ?", "mesh_native_off").Count(&audited).Error)
	assert.EqualValues(t, 1, audited)
}

func TestSwitchNetworkBlockers(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	require.NoError(t, f.db.Model(&f.network).Update("state", model.MeshNativeStateOff).Error)
	meshnative.PortSource = nil
	require.NoError(t, f.db.Create(&model.MeshRegion{ID: 2, Code: "eu", CIDR: "10.151.0.0/16", Enabled: true, Name: "eu"}).Error)
	require.NoError(t, f.db.Create(&model.MeshHostGroup{Name: "g", Segment: "10.200.0.0/24", GatewayRef: "proxy-1"}).Error)
	require.NoError(t, f.db.Create(&model.MeshPath{SourceRef: deviceMember, TargetKind: "peer", Target: nodeMember, Via: nodeMember}).Error)
	require.NoError(t, f.db.Create(&model.MeshSettings{ID: 1, ResponderPort: &f.network.ListenPort}).Error)

	err := meshnative.Prepare(ctx, f.db, 1, f.now)
	var blocked *meshnative.BlockedError
	require.True(t, errors.As(err, &blocked), "%v", err)
	var got []string
	for _, b := range blocked.Blockers {
		got = append(got, b.Code+" "+b.Detail)
	}
	assert.Equal(t, []string{
		"feature_unsupported cross_region", "feature_unsupported host_groups", "feature_unsupported paths",
		"port_conflict 11020: the mesh responder port",
	}, got)
	assert.Equal(t, model.MeshNativeStateOff, f.state())

	_, err = meshnative.Check(ctx, f.db, 99, f.now)
	assert.ErrorIs(t, err, meshnative.ErrNoRegion)
}

// preparedFixture is a preparing network whose members both hold their
// certificates and the graph.
func preparedFixture(t *testing.T) (*fixture, map[string]keys) {
	t.Helper()
	features.SetVersion("5.0.0.dev.1")
	t.Cleanup(func() { features.SetVersion("") })
	f := newFixture(t)
	require.NoError(t, f.db.AutoMigrate(&model.OperationLog{}))
	held := map[string]keys{nodeMember: newKeys(t), deviceMember: newKeys(t)}
	for _, member := range []string{nodeMember, deviceMember} {
		require.NoError(t, f.enroll(member, held[member], 1, nil))
	}
	require.True(t, f.publish(2*time.Minute))
	f.report("proxy-1", f.now, f.ready(nodeMember, "preparing"))
	f.report("device-1", f.now, f.ready(deviceMember, "preparing"))
	require.Empty(t, f.blockers())
	return f, held
}

func TestRenewalKeepsAMemberReady(t *testing.T) {
	f, held := preparedFixture(t)
	require.NoError(t, f.enroll(deviceMember, held[deviceMember], 2, nil))
	assert.Empty(t, f.blockers(), "renewed, not listed yet")
	require.True(t, f.publish(2*time.Minute))
	assert.Empty(t, f.blockers(), "listed, not fetched yet")
	require.NoError(t, meshnative.Reset(context.Background(), f.db, f.network.ID, deviceMember, f.now))
	assert.Equal(t, []string{"member_not_ready device:1 certificate_pending", "member_not_ready node:proxy-1 graph_missing"}, f.blockers())
}

func TestWithdrawnDeviceIsSuspendedAndResumed(t *testing.T) {
	f, _ := preparedFixture(t)
	ctx := context.Background()
	require.NoError(t, meshnative.WithdrawConsent(ctx, f.db, f.network.ID, 1, f.now))
	f.report("proxy-1", f.now, f.ready(nodeMember, "preparing"))
	assert.Equal(t, []string{"member_declined device:1 "}, f.blockers())
	require.NoError(t, meshnative.Suspend(ctx, f.db, f.network.ID, deviceMember, f.now))
	assert.Empty(t, f.blockers())
	require.NoError(t, meshnative.Resume(ctx, f.db, f.network.ID, deviceMember, f.now))
	assert.Equal(t, []string{"member_declined device:1 "}, f.blockers())
}

// After a restore the members are active and the network is preparing.
func TestActivateWithMembersAlreadyActive(t *testing.T) {
	f, _ := preparedFixture(t)
	native := f.ready(nodeMember, "active")
	native["failure"] = map[string]any{"code": "native_path_unavailable", "detail": "10.150.128.1"}
	f.report("proxy-1", f.now, native)
	f.report("device-1", f.now, f.ready(deviceMember, "active"))
	require.NoError(t, meshnative.Activate(context.Background(), f.db, 1, f.now))
	native["failure"] = map[string]any{"code": "certificate_refused"}
	f.report("proxy-1", f.now, native)
	assert.Equal(t, []string{"member_not_ready node:proxy-1 certificate_refused"}, f.blockers())
}

// A member that cannot run the native protocol never reports off.
func TestDisablingDoesNotWaitForIncapableMembers(t *testing.T) {
	for name, payload := range map[string]string{
		"incapable": `{"features":["mesh_native_keys"],"networks":[{"id":"cn"}]}`,
		"unknown":   `{"networks":[{"id":"cn"}]}`,
		"active":    `{"features":["mesh_native_keys"],"networks":[{"id":"cn","native":{"state":"active"}}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			f, _ := preparedFixture(t)
			ctx := context.Background()
			require.NoError(t, meshnative.Suspend(ctx, f.db, f.network.ID, deviceMember, f.now))
			f.report("proxy-1", f.now, f.ready(nodeMember, "preparing"))
			require.NoError(t, meshnative.Activate(ctx, f.db, 1, f.now))
			require.NoError(t, meshnative.Disable(ctx, f.db, 1, f.now))
			later := f.now.Add(time.Minute)
			f.report("proxy-1", later, map[string]any{"state": "off"})
			require.NoError(t, f.db.Model(&model.MeshStatus{}).Where("node_ref = ?", "device-1").
				Updates(map[string]any{"payload": payload, "received_at": later}).Error)
			require.NoError(t, (&meshnative.Publisher{DB: f.db}).RunOnce(ctx, later))
			want := model.MeshNativeStateDisabling
			if name == "incapable" {
				want = model.MeshNativeStateOff
			}
			assert.Equal(t, want, f.state())
		})
	}
}

// One of two administrators activates; a withdrawal at the same time either
// comes first and blocks the switch, or is refused.
func TestActivateIsSerialWithWithdrawal(t *testing.T) {
	f, _ := preparedFixture(t)
	ctx := context.Background()
	results := make(chan error, 3)
	for range 2 {
		go func() { results <- meshnative.Activate(ctx, f.db, 1, f.now) }()
	}
	go func() { results <- meshnative.WithdrawConsent(ctx, f.db, f.network.ID, 1, f.now) }()
	succeeded := 0
	for range 3 {
		if err := <-results; err == nil {
			succeeded++
		}
	}
	assert.Equal(t, 1, succeeded, "either one activation or the withdrawal")
}
