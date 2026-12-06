package service

import (
	"testing"
	"time"

	"github.com/AnixOps/anix-control/sdk/agentcontrol"
	"github.com/AnixOps/anix-control/v5/internal/agentpki"
	"github.com/AnixOps/anix-control/v5/internal/cache"
	"github.com/AnixOps/anix-control/v5/internal/features"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func agentPKIHookDB(t *testing.T) *gorm.DB {
	t.Helper()
	cache.InitMemory()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&model.Node{}, &model.NodeProtocol{}, &model.ForwardNode{},
		&model.AgentEnrollment{}, &model.AgentCertificate{}))
	return db
}

// seedAgentCertificate records an unrevoked certificate, with its
// enrollment, of a node.
func seedAgentCertificate(t *testing.T, db *gorm.DB, kind string, nodeID uint, serial string) {
	t.Helper()
	enrollment := model.AgentEnrollment{
		ID: serial + "-enrollment", NodeKind: kind, NodeID: nodeID, Cluster: "default",
		Method: model.AgentEnrollmentMethodCredential, CreatedAt: time.Now(),
	}
	require.NoError(t, db.Create(&enrollment).Error)
	require.NoError(t, db.Create(&model.AgentCertificate{
		Serial: serial, NodeKind: kind, NodeID: nodeID, Cluster: "default", EnrollmentID: enrollment.ID,
		IssuerKeyID: "issuer", NotAfter: time.Now().Add(time.Hour), CreatedAt: time.Now(),
	}).Error)
}

func agentCertificateRevocation(t *testing.T, db *gorm.DB, serial string) string {
	t.Helper()
	var record model.AgentCertificate
	require.NoError(t, db.First(&record, "serial = ?", serial).Error)
	if record.RevokedAt == nil {
		return ""
	}
	return record.RevokeReason
}

func TestProxyNodeChangesRevokeAgentCertificates(t *testing.T) {
	db := agentPKIHookDB(t)
	nodes := &NodeService{db: db}
	node := model.Node{Name: "proxy", Status: model.NodeStatusOnline}
	require.NoError(t, db.Create(&node).Error)
	seedAgentCertificate(t, db, agentcontrol.NodeKindProxy, node.ID, "proxy-cert")
	// A forward node with the same id is another node.
	seedAgentCertificate(t, db, agentcontrol.NodeKindForward, node.ID, "forward-cert")

	require.NoError(t, nodes.UpdateNode(node.ID, map[string]any{"name": "renamed"}))
	assert.Empty(t, agentCertificateRevocation(t, db, "proxy-cert"))
	require.NoError(t, nodes.UpdateNode(node.ID, map[string]any{"status": float64(model.NodeStatusOffline)}))
	assert.Empty(t, agentCertificateRevocation(t, db, "proxy-cert"))

	require.NoError(t, nodes.UpdateNode(node.ID, map[string]any{"status": float64(model.NodeStatusDisabled)}))
	assert.Equal(t, agentpki.RevokeReasonNodeDisabled, agentCertificateRevocation(t, db, "proxy-cert"))
	var enrollment model.AgentEnrollment
	require.NoError(t, db.First(&enrollment, "id = ?", "proxy-cert-enrollment").Error)
	assert.NotNil(t, enrollment.RevokedAt)
	assert.Empty(t, agentCertificateRevocation(t, db, "forward-cert"))

	seedAgentCertificate(t, db, agentcontrol.NodeKindProxy, node.ID, "proxy-cert-2")
	require.NoError(t, nodes.DeleteNode(node.ID))
	assert.Equal(t, agentpki.RevokeReasonNodeDeleted, agentCertificateRevocation(t, db, "proxy-cert-2"))
	assert.Empty(t, agentCertificateRevocation(t, db, "forward-cert"))
}

func TestForwardNodeChangesRevokeAgentCertificates(t *testing.T) {
	db := agentPKIHookDB(t)
	forwards := NewForwardNodeService(db)
	node := &model.ForwardNode{Name: "forward", Host: "198.51.100.30", Port: 8443, Enabled: true}
	require.NoError(t, forwards.Create(node))
	seedAgentCertificate(t, db, agentcontrol.NodeKindForward, node.ID, "forward-cert")

	node.Name = "renamed"
	require.NoError(t, forwards.Update(node))
	assert.Empty(t, agentCertificateRevocation(t, db, "forward-cert"), "an unrelated change keeps the certificates")

	seedAgentCertificate(t, db, agentcontrol.NodeKindForward, node.ID, "forward-cert-2")
	node.Enabled = false
	require.NoError(t, forwards.Update(node))
	assert.Equal(t, agentpki.RevokeReasonNodeDisabled, agentCertificateRevocation(t, db, "forward-cert-2"))

	seedAgentCertificate(t, db, agentcontrol.NodeKindForward, node.ID, "forward-cert-3")
	require.NoError(t, forwards.Delete(node.ID))
	assert.Equal(t, agentpki.RevokeReasonNodeDeleted, agentCertificateRevocation(t, db, "forward-cert-3"))
}

func TestNodeWritersWorkWithoutAgentPKITables(t *testing.T) {
	cache.InitMemory()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.Node{}, &model.NodeProtocol{}, &model.ForwardNode{}))
	node := model.Node{Name: "proxy"}
	require.NoError(t, db.Create(&node).Error)
	nodes := &NodeService{db: db}
	require.NoError(t, nodes.UpdateNode(node.ID, map[string]any{"status": float64(model.NodeStatusDisabled)}))
	require.NoError(t, nodes.DeleteNode(node.ID))
	forwards := NewForwardNodeService(db)
	forward := &model.ForwardNode{Name: "forward", Host: "198.51.100.31", Port: 1, Enabled: true}
	require.NoError(t, forwards.Create(forward))
	forward.Name = "renamed"
	require.NoError(t, forwards.Update(forward))
	require.NoError(t, forwards.Delete(forward.ID))
}

// TestRetireNodeRevokesLinkCertificates: RetireNode (and every other path
// through RevokeNode) revokes the node's forward link certificates with its
// Agent certificates.
func TestRetireNodeRevokesLinkCertificates(t *testing.T) {
	db := agentPKIHookDB(t)
	require.NoError(t, db.AutoMigrate(&model.ForwardLinkCertificate{}))
	forwards := NewForwardNodeService(db)
	node := &model.ForwardNode{Name: "forward", Host: "198.51.100.32", Port: 8443, Enabled: true}
	require.NoError(t, forwards.Create(node))
	seedAgentCertificate(t, db, agentcontrol.NodeKindForward, node.ID, "forward-cert")
	for _, link := range []model.ForwardLinkCertificate{
		{Serial: "forward-link", NodeKind: agentcontrol.NodeKindForward, NodeID: node.ID},
		{Serial: "proxy-link", NodeKind: agentcontrol.NodeKindProxy, NodeID: node.ID},
	} {
		link.Cluster, link.AgentSerial, link.IssuerKeyID, link.DNSName, link.SPIFFEID = "default", "forward-cert", "link-ca", "x", "x"
		link.NotAfter, link.CreatedAt = time.Now().Add(time.Hour), time.Now()
		require.NoError(t, db.Create(&link).Error)
	}

	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		_, err := RetireForwardNodeTx(tx, node.ID)
		return err
	}))
	var retired, kept model.ForwardLinkCertificate
	require.NoError(t, db.First(&retired, "serial = ?", "forward-link").Error)
	require.NotNil(t, retired.RevokedAt)
	assert.Equal(t, agentpki.RevokeReasonNodeDeleted, retired.RevokeReason)
	require.NoError(t, db.First(&kept, "serial = ?", "proxy-link").Error)
	assert.Nil(t, kept.RevokedAt, "a proxy node with the same id keeps its link certificate")
	assert.Equal(t, agentpki.RevokeReasonNodeDeleted, agentCertificateRevocation(t, db, "forward-cert"))
}

func TestAgentPKITablesAreProtected(t *testing.T) {
	for _, table := range []string{"v4_kernel_agent_enrollment", "v4_kernel_agent_certificate",
		"v4_kernel_forward_link_ca", "v4_kernel_forward_link_certificate"} {
		assert.True(t, protectedKernelTable(table), table)
		assert.Error(t, validateManifestCapabilities([]string{CapabilityStorage, "kernel.storage.adopt:" + table}), table)
	}
}

func TestSwitchToBigCloudRevokesUnusedInstallTokens(t *testing.T) {
	features.SetVersion("5.0.0-rc.1.dev.1")
	t.Cleanup(func() { features.SetVersion("5.0.0") })
	db := agentPKIHookDB(t)
	nodes := &NodeService{db: db}
	node := model.Node{Name: "proxy", Status: model.NodeStatusOnline}
	require.NoError(t, db.Create(&node).Error)
	other := model.Node{Name: "other", Status: model.NodeStatusOnline}
	require.NoError(t, db.Create(&other).Error)

	now := time.Now()
	seed := func(id string, nodeID uint, kind string, used bool) {
		row := model.AgentEnrollment{
			ID: id, NodeKind: kind, NodeID: nodeID, Cluster: "default",
			Method: model.AgentEnrollmentMethodCredential, CreatedAt: now,
		}
		if used {
			row.UsedAt = &now
		}
		require.NoError(t, db.Create(&row).Error)
	}
	seed("unused", node.ID, agentcontrol.NodeKindProxy, false)
	seed("used", node.ID, agentcontrol.NodeKindProxy, true)
	seed("forward", node.ID, agentcontrol.NodeKindForward, false)
	seed("other-node", other.ID, agentcontrol.NodeKindProxy, false)
	reason := func(id string) (bool, string) {
		var row model.AgentEnrollment
		require.NoError(t, db.First(&row, "id = ?", id).Error)
		return row.RevokedAt != nil, row.RevokeReason
	}

	// A change that is not the switch leaves the token alone.
	require.NoError(t, nodes.UpdateNode(node.ID, map[string]any{"name": "renamed"}))
	revoked, _ := reason("unused")
	assert.False(t, revoked)

	require.NoError(t, nodes.UpdateNode(node.ID, map[string]any{"hosting_type": "big_cloud"}))
	revoked, why := reason("unused")
	assert.True(t, revoked)
	assert.Equal(t, agentpki.RevokeReasonBigCloudHosting, why)
	for _, id := range []string{"used", "forward", "other-node"} {
		revoked, _ = reason(id)
		assert.False(t, revoked, id)
	}

	// A token issued for the big-cloud node (with a relay) survives a save
	// that keeps it big_cloud.
	seed("again", node.ID, agentcontrol.NodeKindProxy, false)
	require.NoError(t, nodes.UpdateNode(node.ID, map[string]any{"hosting_type": "big_cloud"}))
	revoked, _ = reason("again")
	assert.False(t, revoked)
}
