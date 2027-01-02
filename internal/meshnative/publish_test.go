package meshnative_test

import (
	"context"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/AnixOps/anix-control/v5/internal/meshnative"
	"github.com/AnixOps/anix-control/v5/internal/meshnative/wire"
	"github.com/AnixOps/anix-control/v5/internal/meshsecret/meshsecrettest"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

const (
	nodeMember   = "node:proxy-1"
	deviceMember = "device:1"
)

type keys struct {
	static [32]byte
	sign   ed25519.PrivateKey
}

func newKeys(t *testing.T) keys {
	t.Helper()
	static, err := ecdh.X25519().GenerateKey(rand.Reader)
	require.NoError(t, err)
	_, sign, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	return keys{static: [32]byte(static.PublicKey().Bytes()), sign: sign}
}

type fixture struct {
	t       *testing.T
	db      *gorm.DB
	network model.MeshNativeNetwork
	now     time.Time
}

// newFixture is a preparing network with a boundary node and an enrolled
// access device.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	meshsecrettest.Use(t)
	db := openDB(t)
	require.NoError(t, db.AutoMigrate(&model.Node{}, &model.ForwardNode{}))
	f := &fixture{t: t, db: db, now: time.Now().UTC().Truncate(time.Second)}
	require.NoError(t, db.Model(&model.MeshRegion{ID: 1}).Updates(map[string]any{"code": "cn", "cidr": "10.150.0.0/16"}).Error)
	require.NoError(t, db.Create(&model.Node{ID: 1, Name: "n1", Host: "192.0.2.1"}).Error)
	require.NoError(t, db.Create(&model.MeshMember{RegionID: 1, NodeRef: "proxy-1", Address: "10.150.0.1", Home: true, Boundary: true, CreatedAt: f.now}).Error)
	address := "10.150.128.1"
	require.NoError(t, db.Create(&model.MeshDevice{ID: 1, RegionID: 1, Hostname: "phone", Address: &address, CreatedAt: f.now, UpdatedAt: f.now}).Error)
	require.NoError(t, db.Create(&model.MeshDeviceToken{DeviceID: 1, TokenHash: "h", CreatedAt: f.now}).Error)
	network, err := meshnative.EnsureNetwork(context.Background(), db, 1, f.now)
	require.NoError(t, err)
	require.NoError(t, db.Model(&network).Update("state", model.MeshNativeStatePreparing).Error)
	f.network = network
	return f
}

// request asks for parameters and signs a request with next; old co-signs a
// signing key rotation.
func (f *fixture) request(member string, next keys, generation uint32, old ed25519.PrivateKey) []byte {
	f.t.Helper()
	p, err := meshnative.IssueParameters(context.Background(), f.db, f.network.ID, member, f.now)
	require.NoError(f.t, err)
	r := wire.EnrollRequest{NetworkID: p.NetworkID, InstanceID: "inst-1", StaticPublic: next.static,
		SignPublic: [32]byte(next.sign.Public().(ed25519.PublicKey)), RequestedGeneration: generation,
		CredentialID: p.CredentialID, PanelNonce: p.PanelNonce, Timestamp: p.RefTime}
	r.Signature = ed25519.Sign(next.sign, r.SigningMessage())
	if old != nil {
		r.AuthSignature = ed25519.Sign(old, r.SigningMessage())
	}
	return r.Encode()
}

func (f *fixture) enroll(member string, next keys, generation uint32, old ed25519.PrivateKey) error {
	f.t.Helper()
	return meshnative.Enroll(context.Background(), f.db, f.network.ID, member, f.request(member, next, generation, old), f.now)
}

func (f *fixture) publish(after time.Duration) bool {
	f.t.Helper()
	f.now = f.now.Add(after)
	published, err := meshnative.Publish(context.Background(), f.db, f.network.ID, f.now)
	require.NoError(f.t, err)
	return published
}

func (f *fixture) latest() model.MeshNativeGraph {
	f.t.Helper()
	var graph model.MeshNativeGraph
	require.NoError(f.t, f.db.Where("native_id = ?", f.network.ID).Order("version DESC").Take(&graph).Error)
	return graph
}

// records counts the records of the latest version by page kind.
func (f *fixture) records() map[wire.PageKind]int {
	f.t.Helper()
	var pages []model.MeshNativePage
	require.NoError(f.t, f.db.Where("native_id = ? AND last_version = ?", f.network.ID, f.latest().Version).Find(&pages).Error)
	counts := map[wire.PageKind]int{}
	for _, page := range pages {
		counts[wire.PageKind(page.Kind)] += int(binary.LittleEndian.Uint16(page.Data[3:5]))
	}
	return counts
}

func (f *fixture) certificate(member string) *wire.Certificate {
	f.t.Helper()
	raw, err := meshnative.Certificate(context.Background(), f.db, f.network.ID, member)
	require.NoError(f.t, err)
	if raw == nil {
		return nil
	}
	var key model.MeshNativeCAKey
	require.NoError(f.t, f.db.Where("native_id = ?", f.network.ID).Take(&key).Error)
	public, err := base64.StdEncoding.DecodeString(key.PublicKey)
	require.NoError(f.t, err)
	certificate, err := wire.VerifyCertificate(raw, public)
	require.NoError(f.t, err)
	return certificate
}

func TestIssueAndPublish(t *testing.T) {
	f := newFixture(t)
	node, device := newKeys(t), newKeys(t)
	require.NoError(t, f.enroll(nodeMember, node, 1, nil))
	require.NoError(t, f.enroll(deviceMember, device, 1, nil))
	assert.Nil(t, f.certificate(nodeMember), "not before a graph lists it")

	require.True(t, f.publish(0))
	graph := f.latest()
	assert.Equal(t, uint64(1), graph.Version)
	assert.Equal(t, 2, f.records()[wire.PageMembers])
	assert.Equal(t, 1, f.records()[wire.PageRelays])
	border := f.certificate(nodeMember)
	assert.Equal(t, wire.RoleFull|wire.RoleBorder|wire.RoleRelay, border.Role)
	access := f.certificate(deviceMember)
	assert.Equal(t, wire.RoleAccess, access.Role)
	assert.Equal(t, uint32(1), access.Generation)

	assert.False(t, f.publish(2*time.Minute), "unchanged")
	assert.True(t, f.publish(25*time.Minute), "refresh")
	assert.Equal(t, uint64(2), f.latest().Version)

	// A renewal waits for the merge window and keeps the old certificate.
	require.NoError(t, f.enroll(nodeMember, node, 2, nil))
	assert.False(t, f.publish(30*time.Second))
	assert.Equal(t, uint32(1), f.certificate(nodeMember).Generation)
	require.True(t, f.publish(30*time.Second))
	assert.Equal(t, uint32(2), f.certificate(nodeMember).Generation)
	assert.Equal(t, 1, f.records()[wire.PageRenewals])

	// A key rotation needs the old signing key and adds a rotation entry.
	rotated := newKeys(t)
	require.ErrorIs(t, f.enroll(nodeMember, rotated, 3, nil), meshnative.ErrInvalidRequest)
	require.NoError(t, f.enroll(nodeMember, rotated, 3, node.sign))
	require.True(t, f.publish(time.Minute))
	// Both older certificates hold the previous keys.
	assert.Equal(t, 2, f.records()[wire.PageRotations])
	// The previous key still belongs to the node.
	require.ErrorIs(t, f.enroll(deviceMember, node, 2, device.sign), meshnative.ErrKeyConflict)

	// Entries leave once the last graph listing the old certificate is gone.
	require.True(t, f.publish(30*time.Hour))
	require.True(t, f.publish(30*time.Hour))
	assert.Zero(t, f.records()[wire.PageRotations]+f.records()[wire.PageRenewals])
}

func TestRevocationAndSuspensionPublishAtOnce(t *testing.T) {
	f := newFixture(t)
	require.NoError(t, f.enroll(nodeMember, newKeys(t), 1, nil))
	require.NoError(t, f.enroll(deviceMember, newKeys(t), 1, nil))
	require.True(t, f.publish(0))

	var device model.MeshNativeNode
	require.NoError(t, f.db.Where("member_ref = ?", deviceMember).Take(&device).Error)
	require.NoError(t, f.db.Create(&model.MeshNativeSuspension{NativeID: f.network.ID, NodeID: device.NodeID, CreatedAt: f.now}).Error)
	require.True(t, f.publish(time.Second))
	var suspension model.MeshNativeSuspension
	require.NoError(t, f.db.Take(&suspension).Error)
	assert.Equal(t, uint64(2), suspension.Since)
	assert.ErrorIs(t, f.enroll2(deviceMember), meshnative.ErrSuspended)

	require.NoError(t, f.db.Create(&model.MeshNativeRevocation{NativeID: f.network.ID, Type: wire.RevokeNode, NodeID: 99, MinGeneration: 1, ExpiresAt: f.now.Add(time.Hour), CreatedAt: f.now}).Error)
	require.True(t, f.publish(time.Second))
	assert.Equal(t, 1, f.records()[wire.PageRevocations])
	assert.Equal(t, 1, f.records()[wire.PageSuspensions])
	assert.False(t, f.publish(time.Second))
}

// enroll2 only asks for parameters.
func (f *fixture) enroll2(member string) error {
	_, err := meshnative.IssueParameters(context.Background(), f.db, f.network.ID, member, f.now)
	return err
}

func TestReducedGrantIsReissuedAndRevoked(t *testing.T) {
	f := newFixture(t)
	require.NoError(t, f.enroll(nodeMember, newKeys(t), 1, nil))
	require.True(t, f.publish(0))
	require.NoError(t, f.db.Model(&model.MeshMember{}).Where("node_ref = ?", "proxy-1").Update("boundary", false).Error)
	require.True(t, f.publish(time.Second), "a revocation is published at once")
	certificate := f.certificate(nodeMember)
	assert.Equal(t, wire.RoleFull, certificate.Role)
	assert.Equal(t, uint32(2), certificate.Generation)
	var revocation model.MeshNativeRevocation
	require.NoError(t, f.db.Take(&revocation).Error)
	assert.Equal(t, uint32(2), revocation.MinGeneration)
	assert.Equal(t, f.latest().Version, revocation.Since)
	assert.Zero(t, f.records()[wire.PageRenewals])
}

func TestTransitionEntriesStayWithinFour(t *testing.T) {
	f := newFixture(t)
	node := newKeys(t)
	require.NoError(t, f.enroll(nodeMember, node, 1, nil))
	require.True(t, f.publish(0))
	for generation := uint32(2); generation <= 5; generation++ {
		require.NoError(t, f.enroll(nodeMember, node, generation, nil))
		require.True(t, f.publish(time.Minute))
	}
	assert.Equal(t, 4, f.records()[wire.PageRenewals])
	require.ErrorIs(t, f.enroll(nodeMember, node, 6, nil), meshnative.ErrRateLimited)
	require.True(t, f.publish(time.Hour))
	assert.Equal(t, 4, f.records()[wire.PageRenewals], "no entry is dropped early")
}

func TestNonceAndGeneration(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	node := newKeys(t)
	first := f.request(nodeMember, node, 1, nil)
	require.NoError(t, meshnative.Enroll(ctx, f.db, f.network.ID, nodeMember, first, f.now))
	require.ErrorIs(t, meshnative.Enroll(ctx, f.db, f.network.ID, nodeMember, first, f.now), meshnative.ErrNonce)
	require.ErrorIs(t, f.enroll(nodeMember, node, 1, nil), meshnative.ErrGeneration)
	late := f.request(nodeMember, node, 2, nil)
	require.ErrorIs(t, meshnative.Enroll(ctx, f.db, f.network.ID, nodeMember, late, f.now.Add(11*time.Minute)), meshnative.ErrNonce)
	require.ErrorIs(t, meshnative.Enroll(ctx, f.db, f.network.ID, nodeMember, []byte("x"), f.now), meshnative.ErrInvalidRequest)
	var err error
	for range 10 {
		if err = f.enroll2(nodeMember); err != nil {
			break
		}
	}
	require.ErrorIs(t, err, meshnative.ErrRateLimited)
	require.NoError(t, f.db.Model(&f.network).Update("state", model.MeshNativeStateDisabling).Error)
	require.ErrorIs(t, f.enroll2(deviceMember), meshnative.ErrDisabling)
}

func TestReplicasSignOnce(t *testing.T) {
	f := newFixture(t)
	require.NoError(t, f.enroll(nodeMember, newKeys(t), 1, nil))
	var group sync.WaitGroup
	results := make(chan bool, 4)
	for range 4 {
		group.Add(1)
		go func() {
			defer group.Done()
			published, err := meshnative.Publish(context.Background(), f.db, f.network.ID, f.now)
			assert.NoError(t, err)
			results <- published
		}()
	}
	group.Wait()
	close(results)
	count := 0
	for published := range results {
		if published {
			count++
		}
	}
	assert.Equal(t, 1, count)
	assert.Equal(t, uint64(1), f.latest().Version)
}

func TestVersionDoesNotReturnAfterRestore(t *testing.T) {
	f := newFixture(t)
	dir := t.TempDir()
	require.True(t, f.publish(0))
	require.NoError(t, meshnative.ApplyRestore(context.Background(), f.db, dir), "not restored: unchanged")
	require.NoError(t, meshnative.MarkRestored(dir))
	require.NoError(t, meshnative.ApplyRestore(context.Background(), f.db, dir))
	require.NoError(t, meshnative.ApplyRestore(context.Background(), f.db, dir), "once")
	require.True(t, f.publish(time.Hour))
	graph := f.latest()
	assert.Equal(t, uint64(2+1<<18), graph.Version, fmt.Sprint(hex.EncodeToString(graph.Manifest[:4])))
}
