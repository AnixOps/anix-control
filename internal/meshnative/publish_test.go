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
	"math"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AnixOps/anix-control/v5/internal/meshnative"
	"github.com/AnixOps/anix-control/v5/internal/meshnative/wire"
	"github.com/AnixOps/anix-control/v5/internal/meshsecret/meshsecrettest"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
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

// openFixtureDB is a PostgreSQL schema when CI names a test database in
// ANIX_TEST_POSTGRES_DSN, a SQLite file otherwise.
func openFixtureDB(t *testing.T) *gorm.DB {
	t.Helper()
	base := strings.TrimSpace(os.Getenv("ANIX_TEST_POSTGRES_DSN"))
	if base == "" {
		db := openDB(t)
		require.NoError(t, db.AutoMigrate(&model.Node{}, &model.ForwardNode{}))
		return db
	}
	open := func(dsn string) *gorm.DB {
		db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
		require.NoError(t, err)
		sqlDB, err := db.DB()
		require.NoError(t, err)
		t.Cleanup(func() { _ = sqlDB.Close() })
		return db
	}
	admin := open(base)
	var name string
	require.NoError(t, admin.Raw("SELECT current_database()").Scan(&name).Error)
	require.Contains(t, strings.ToLower(name), "test", "refusing to change this database")
	schema := "meshnative_" + strings.ToLower(rand.Text()[:8])
	require.NoError(t, admin.Exec(`CREATE SCHEMA "`+schema+`"`).Error)
	t.Cleanup(func() { _ = admin.Exec(`DROP SCHEMA IF EXISTS "` + schema + `" CASCADE`).Error })
	db := open(base + " search_path=" + schema)
	require.NoError(t, db.AutoMigrate(append(model.MeshModels(), &model.Node{}, &model.ForwardNode{})...))
	require.NoError(t, db.Create(&model.MeshRegion{ID: 1, Code: "r1"}).Error)
	return db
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
	db := openFixtureDB(t)
	f := &fixture{t: t, db: db, now: time.Now().UTC().Truncate(time.Second)}
	require.NoError(t, db.Model(&model.MeshRegion{ID: 1}).Updates(map[string]any{"code": "cn", "cidr": "10.150.0.0/16", "enabled": true}).Error)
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

func (f *fixture) node(member string) model.MeshNativeNode {
	f.t.Helper()
	var node model.MeshNativeNode
	require.NoError(f.t, f.db.Where("member_ref = ?", member).Take(&node).Error)
	return node
}

func (f *fixture) revocations() []model.MeshNativeRevocation {
	f.t.Helper()
	var rows []model.MeshNativeRevocation
	require.NoError(f.t, f.db.Order("id").Find(&rows).Error)
	return rows
}

func TestDepartedMembersAreRevokedAtOnce(t *testing.T) {
	for name, depart := range map[string]func(f *fixture) error{
		"token revoked": func(f *fixture) error { return f.db.Where("device_id = 1").Delete(&model.MeshDeviceToken{}).Error },
		"deleted":       func(f *fixture) error { return f.db.Delete(&model.MeshDevice{}, 1).Error },
		"moved": func(f *fixture) error {
			return f.db.Model(&model.MeshDevice{}).Where("id = 1").Update("region_id", 7).Error
		},
		"consent withdrawn": func(f *fixture) error {
			return f.db.Model(&model.MeshNativeNode{}).Where("member_ref = ?", deviceMember).Update("consent", model.MeshNativeConsentWithdrawn).Error
		},
		"identity reset": func(f *fixture) error {
			return f.db.Model(&model.MeshNativeNode{}).Where("member_ref = ?", deviceMember).Updates(map[string]any{"static_public": nil, "sign_public": nil}).Error
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			require.NoError(t, f.enroll(nodeMember, newKeys(t), 1, nil))
			require.NoError(t, f.enroll(deviceMember, newKeys(t), 1, nil))
			require.True(t, f.publish(0))
			require.NoError(t, depart(f))
			require.True(t, f.publish(time.Second), "not after the merge window")
			rows := f.revocations()
			require.Len(t, rows, 1)
			assert.Equal(t, uint32(2), rows[0].MinGeneration)
			assert.Equal(t, uint64(2), rows[0].Since)
			assert.Equal(t, 1, f.records()[wire.PageMembers])
			assert.Nil(t, f.certificate(deviceMember))
			assert.False(t, f.publish(time.Second), "once")
		})
	}
}

func TestReturningDeviceNeedsNewKeys(t *testing.T) {
	f := newFixture(t)
	old := newKeys(t)
	require.NoError(t, f.enroll(deviceMember, old, 1, nil))
	require.True(t, f.publish(0))
	for generation := uint32(2); generation <= 4; generation++ {
		require.NoError(t, f.db.Model(&model.MeshNativeNode{}).Where("member_ref = ?", deviceMember).Update("consent", model.MeshNativeConsentWithdrawn).Error)
		require.True(t, f.publish(time.Minute))
		require.ErrorIs(t, f.enroll(deviceMember, old, 1, nil), meshnative.ErrKeyConflict)
		require.NoError(t, f.enroll(deviceMember, newKeys(t), 1, nil))
		require.True(t, f.publish(time.Minute))
		assert.Equal(t, generation, f.certificate(deviceMember).Generation)
		assert.Len(t, f.revocations(), 1, "a node has one item")
	}
}

func TestRenewalBeforeReissueStillRevokesAReducedGrant(t *testing.T) {
	f := newFixture(t)
	node := newKeys(t)
	require.NoError(t, f.enroll(nodeMember, node, 1, nil))
	require.True(t, f.publish(0))
	require.NoError(t, f.db.Model(&model.MeshMember{}).Where("node_ref = ?", "proxy-1").Update("boundary", false).Error)
	require.NoError(t, f.enroll(nodeMember, node, 2, nil))
	require.True(t, f.publish(time.Second), "a revocation is published at once")
	rows := f.revocations()
	require.Len(t, rows, 1)
	assert.Equal(t, uint32(2), rows[0].MinGeneration)
	assert.Equal(t, wire.RoleFull, f.certificate(nodeMember).Role)
}

func TestWholeNodeRevocationOutlivesItsGraphItem(t *testing.T) {
	f := newFixture(t)
	node := newKeys(t)
	require.NoError(t, f.enroll(nodeMember, node, 1, nil))
	require.True(t, f.publish(0))
	require.NoError(t, f.db.Create(&model.MeshNativeRevocation{NativeID: f.network.ID, Type: wire.RevokeNode, NodeID: f.node(nodeMember).NodeID,
		MinGeneration: math.MaxUint32, ExpiresAt: f.now.Add(time.Hour), CreatedAt: f.now}).Error)
	require.True(t, f.publish(time.Second))
	assert.Zero(t, f.records()[wire.PageMembers]+f.records()[wire.PageRelays])
	assert.Nil(t, f.certificate(nodeMember))
	require.NoError(t, f.db.Model(&model.MeshMember{}).Where("node_ref = ?", "proxy-1").Update("boundary", false).Error)
	require.True(t, f.publish(2*time.Hour))
	require.True(t, f.publish(2*time.Hour))
	assert.Zero(t, f.records()[wire.PageRevocations])
	assert.Equal(t, uint32(1), f.node(nodeMember).Generation, "not signed again")
	require.ErrorIs(t, f.enroll2(nodeMember), meshnative.ErrSuspended)
}

func TestRequestedGenerationAhead(t *testing.T) {
	f := newFixture(t)
	node := newKeys(t)
	require.NoError(t, f.enroll(nodeMember, node, 900, nil))
	assert.Equal(t, uint32(1), f.node(nodeMember).Generation, "a first request is not copied")
	require.NoError(t, f.enroll(nodeMember, node, 1025, nil))
	assert.Equal(t, uint32(1025), f.node(nodeMember).Generation)
	require.ErrorIs(t, f.enroll(nodeMember, node, 1025+1025, nil), meshnative.ErrGeneration)
	assert.Equal(t, uint32(1025), f.node(nodeMember).Generation)
}

func TestRestoreSignsEveryMemberAgain(t *testing.T) {
	f := newFixture(t)
	node := newKeys(t)
	require.NoError(t, f.enroll(nodeMember, node, 1, nil))
	require.NoError(t, f.enroll2(deviceMember))
	require.True(t, f.publish(0))
	dir := t.TempDir()
	require.NoError(t, meshnative.MarkRestored(dir))
	require.NoError(t, meshnative.ApplyRestore(context.Background(), f.db, dir))
	var nonces int64
	require.NoError(t, f.db.Model(&model.MeshNativeNonce{}).Count(&nonces).Error)
	assert.Zero(t, nonces)
	// The node renewed since the backup: it is sent to fetch its certificate.
	require.ErrorIs(t, f.enroll(nodeMember, node, 5, nil), meshnative.ErrGeneration)
	require.True(t, f.publish(time.Minute))
	certificate := f.certificate(nodeMember)
	assert.Equal(t, uint32(1026), certificate.Generation)
	assert.Equal(t, node.static, certificate.StaticPublic)
	assert.Equal(t, 1, f.records()[wire.PageRenewals], "the old certificate stays acceptable")
	assert.Empty(t, f.revocations())
	// The device may have enrolled since: its lost certificate is revoked.
	require.NoError(t, f.enroll(deviceMember, newKeys(t), 1, nil))
	require.True(t, f.publish(time.Second))
	assert.Equal(t, uint32(1025), f.certificate(deviceMember).Generation)
	assert.Len(t, f.revocations(), 1)
}

// A node that waits for approval gets neither parameters nor a certificate.
func TestNodePendingApprovalIsRefused(t *testing.T) {
	f := newFixture(t)
	require.NoError(t, f.db.Model(&model.Node{ID: 1}).Update("approval", model.NodeApprovalPending).Error)
	_, err := meshnative.IssueParameters(context.Background(), f.db, f.network.ID, nodeMember, f.now)
	assert.ErrorIs(t, err, meshnative.ErrNotMember)
}
