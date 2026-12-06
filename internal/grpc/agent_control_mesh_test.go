package grpc

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/AnixOps/anix-control/sdk/agentcontrol"
	agentv1pb "github.com/AnixOps/anix-control/sdk/api/agent/v1"
	"github.com/AnixOps/anix-control/v5/internal/database"
	"github.com/AnixOps/anix-control/v5/internal/features"
	"github.com/AnixOps/anix-control/v5/internal/kernelnodeops"
	"github.com/AnixOps/anix-control/v5/internal/meshregion"
	"github.com/AnixOps/anix-control/v5/internal/meshsecret"
	"github.com/AnixOps/anix-control/v5/internal/meshsecret/meshsecrettest"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/AnixOps/anix-control/v5/internal/service"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func enableMesh(t *testing.T) {
	t.Helper()
	meshsecrettest.Use(t) // the network keys are sealed under the root key
	features.SetVersion("5.0.13.dev.1")
	t.Cleanup(func() { features.SetVersion("") })
}

func meshHello() []*agentv1pb.Capability {
	return append(configCapabilities(), &agentv1pb.Capability{Name: agentcontrol.CapabilityMesh, Version: agentcontrol.CapabilityVersionV1})
}

func meshStatusReport(payload string) *agentv1pb.PackageReport {
	return &agentv1pb.PackageReport{PluginId: meshregion.StatusPluginID, Kind: meshregion.StatusKind, Version: meshregion.StatusVersion,
		ObservedAtUnixMs: time.Now().UnixMilli(), PayloadJson: []byte(payload)}
}

// mesh.v1 is offered only while the feature runs, to proxy and forward
// nodes whose Hello lists it; a forward node gets package-reports.v1 with it.
func TestAgentControlMeshNegotiation(t *testing.T) {
	server := newTestAgentControlServer(NewAgentControlManager())
	listed := func(node agentcontrol.AgentNode, agent []*agentv1pb.Capability, name string) bool {
		return agentcontrol.HasCapabilityVersion(server.serverCapabilities(node, agent), name, agentcontrol.CapabilityVersionV1)
	}
	forwardNode := agentcontrol.AgentNode{Kind: agentcontrol.NodeKindForward, ID: 1}
	proxyNode := agentcontrol.AgentNode{Kind: agentcontrol.NodeKindProxy, ID: 1}
	features.SetVersion("5.0.13")
	t.Cleanup(func() { features.SetVersion("") })
	assert.True(t, listed(proxyNode, meshHello(), agentcontrol.CapabilityMesh), "the feature is stable: a release offers it")
	enableMesh(t)
	for _, node := range []agentcontrol.AgentNode{forwardNode, proxyNode} {
		assert.True(t, listed(node, meshHello(), agentcontrol.CapabilityMesh), node.String())
		assert.True(t, listed(node, meshHello(), agentcontrol.CapabilityPackageReports), node.String())
		assert.False(t, listed(node, configCapabilities(), agentcontrol.CapabilityMesh), node.String())
	}
}

func meshLegacyForwardingHello() []*agentv1pb.Capability {
	return append(meshHello(), &agentv1pb.Capability{
		Name: agentcontrol.CapabilityMeshLegacyForwarding, Version: agentcontrol.CapabilityVersionV1,
	})
}

// setMeshLegacyForwarding sets the administrator's switch
// mesh.legacy_forwarding for the test (it is off by default) and restores
// the previous reading when the test ends.
func setMeshLegacyForwarding(t *testing.T, on bool) {
	t.Helper()
	previous := meshLegacyForwardingEnabled
	meshLegacyForwardingEnabled = func() bool { return on }
	t.Cleanup(func() { meshLegacyForwardingEnabled = previous })
}

func enableMeshLegacyForwarding(t *testing.T) {
	t.Helper()
	setMeshLegacyForwarding(t, true)
}

// bridgeLegacyNetwork puts the environment's node in a region and bridges a
// legacy network through it, so that a session which negotiated
// mesh_legacy_forwarding_v1 is sent a forwarding grant. The source
// generation row and the member's static key mirror the kernelnodeops
// fixture meshKeys.
func bridgeLegacyNetwork(t *testing.T, env *agentControlTestEnvironment) {
	t.Helper()
	requireAutoMigrate(t, model.MeshModels()...)
	requireAutoMigrate(t, &model.MeshForwardingSourceGeneration{})
	db := database.GetDB()
	require.NoError(t, db.Create(&model.MeshForwardingSourceGeneration{ID: 1, Generation: 1}).Error)
	ctx := context.Background()
	now := time.Now()
	node := env.agentNode()
	region, err := meshregion.CreateRegion(ctx, db, meshregion.RegionInput{Code: "cn", Name: "cn", CIDR: "10.150.0.0/16", Enabled: true}, now)
	require.NoError(t, err)
	_, err = meshregion.AddNode(ctx, db, region.ID, node, false, now)
	require.NoError(t, err)
	legacy, err := meshregion.CreateLegacyNetwork(ctx, db, meshregion.LegacyInput{
		Code: "old", Name: "Old", Secret: "legacy-network-key-0123456789", Cipher: "aes-gcm", CIDR: "10.126.0.0/16", ListenPort: 11011,
	}, now)
	require.NoError(t, err)
	// A bridge needs a known platform.
	require.NoError(t, db.Model(&model.Node{}).Where("id = ?", env.node.ID).Update("server_os", "linux/amd64").Error)
	_, err = meshregion.AddLegacyBridge(ctx, db, legacy.ID, meshregion.LegacyBridgeInput{Node: node.String(), Address: "10.126.0.5"}, now)
	require.NoError(t, err)
	require.NoError(t, db.Model(&model.MeshMember{}).
		Where("node_ref = ? AND home = ?", node.String(), true).
		Update("static_key", "AQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQE=").Error)
}

// With the switch off (the default) the capability is not answered, whatever
// the Agent offers, and no grant reaches the session, though the node bridges
// a legacy network and so would be granted forwarding with the switch on.
func TestAgentControlMeshLegacyForwardingSwitchOff(t *testing.T) {
	enableMesh(t)
	require.False(t, meshLegacyForwardingEnabled())
	server := newTestAgentControlServer(NewAgentControlManager())
	for _, kind := range []string{agentcontrol.NodeKindProxy, agentcontrol.NodeKindForward} {
		principal := agentPrincipal{Node: agentcontrol.AgentNode{Kind: kind, ID: 1}}
		offered := server.sessionCapabilities(principal, meshLegacyForwardingHello())
		require.False(t, agentcontrol.HasCapabilityVersion(offered, agentcontrol.CapabilityMeshLegacyForwarding, agentcontrol.CapabilityVersionV1), kind)
	}

	env := newConfigTestEnvironment(t)
	bridgeLegacyNetwork(t, env)
	streams := NewAgentStreams(env.manager, nil)
	session := openConfigSession(t, env, 0, meshLegacyForwardingHello()...)
	require.False(t, agentcontrol.HasCapabilityVersion(session.helloAck.GetServerCapabilities(),
		agentcontrol.CapabilityMeshLegacyForwarding, agentcontrol.CapabilityVersionV1))
	snapshot := session.next().GetConfig()
	require.NotNil(t, snapshot)
	require.False(t, streams.MeshLegacyForwardingNegotiated(env.agentNode(), session.helloAck.GetSessionId()))
	require.NotContains(t, string(snapshot.GetConfigJson()), `"legacy_forwarding"`)
	stored, found, err := kernelnodeops.LoadDesiredConfig(context.Background(), database.GetDB(), env.agentNode())
	require.NoError(t, err)
	require.True(t, found)
	require.NotContains(t, stored.ConfigJSON, `"legacy_forwarding"`)
	require.Empty(t, stored.MeshForwardingSession)
	require.Zero(t, stored.MeshForwardingGeneration)

	// The same data does produce a grant for a negotiated stream, so the
	// assertions above are not vacuous.
	granted, _, err := kernelnodeops.RefreshDesiredConfigForStream(context.Background(), database.GetDB(), env.agentNode(), time.Now(), "probe-session")
	require.NoError(t, err)
	require.Contains(t, granted.ConfigJSON, `"legacy_forwarding"`)
}

// Turning the switch on and then off, and restarting Control (every stream
// reconnects and reads the switch again), withdraws the grant: the new
// session does not negotiate the capability and receives a newer revision
// without a grant, and the stored row no longer carries one.
func TestAgentControlMeshLegacyForwardingSwitchOnThenOffWithdrawsGrant(t *testing.T) {
	enableMesh(t)
	env := newConfigTestEnvironment(t)
	bridgeLegacyNetwork(t, env)
	streams := NewAgentStreams(env.manager, nil)
	node := env.agentNode()

	setMeshLegacyForwarding(t, true)
	granted := openConfigSession(t, env, 0, meshLegacyForwardingHello()...)
	grantedConfig := granted.next().GetConfig()
	require.NotNil(t, grantedConfig)
	require.True(t, streams.MeshLegacyForwardingNegotiated(node, granted.helloAck.GetSessionId()))
	require.Contains(t, string(grantedConfig.GetConfigJson()), `"legacy_forwarding"`)
	stored, found, err := kernelnodeops.LoadDesiredConfig(context.Background(), database.GetDB(), node)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, granted.helloAck.GetSessionId(), stored.MeshForwardingSession)
	require.NotZero(t, stored.MeshForwardingGeneration)

	setMeshLegacyForwarding(t, false)
	withdrawn := openConfigSession(t, env, 0, meshLegacyForwardingHello()...)
	require.False(t, agentcontrol.HasCapabilityVersion(withdrawn.helloAck.GetServerCapabilities(),
		agentcontrol.CapabilityMeshLegacyForwarding, agentcontrol.CapabilityVersionV1))
	withdrawnConfig := withdrawn.next().GetConfig()
	require.NotNil(t, withdrawnConfig)
	require.False(t, streams.MeshLegacyForwardingNegotiated(node, withdrawn.helloAck.GetSessionId()))
	require.NotContains(t, string(withdrawnConfig.GetConfigJson()), `"legacy_forwarding"`)
	require.Equal(t, grantedConfig.GetConfigRevision()+1, withdrawnConfig.GetConfigRevision(), "the withdrawal is a new revision")
	stored, found, err = kernelnodeops.LoadDesiredConfig(context.Background(), database.GetDB(), node)
	require.NoError(t, err)
	require.True(t, found)
	require.NotContains(t, stored.ConfigJSON, `"legacy_forwarding"`)
	require.Empty(t, stored.MeshForwardingSession)
	require.Zero(t, stored.MeshForwardingGeneration)
}

func TestAgentControlMeshLegacyForwardingNegotiation(t *testing.T) {
	enableMesh(t)
	enableMeshLegacyForwarding(t)
	server := newTestAgentControlServer(NewAgentControlManager())
	for _, kind := range []string{agentcontrol.NodeKindProxy, agentcontrol.NodeKindForward} {
		principal := agentPrincipal{Node: agentcontrol.AgentNode{Kind: kind, ID: 1}}
		negotiates := func(offer []*agentv1pb.Capability) bool {
			serverOffer := server.sessionCapabilities(principal, offer)
			return agentcontrol.HasCapabilityVersion(serverOffer, agentcontrol.CapabilityMeshLegacyForwarding, agentcontrol.CapabilityVersionV1)
		}
		require.True(t, negotiates(meshLegacyForwardingHello()), kind)
		for _, capability := range []string{
			agentcontrol.CapabilityConfig, agentcontrol.CapabilityMesh, agentcontrol.CapabilityPackageReports,
			agentcontrol.CapabilityMeshLegacyForwarding,
		} {
			missing := slices.DeleteFunc(meshLegacyForwardingHello(), func(offered *agentv1pb.Capability) bool {
				return offered.GetName() == capability
			})
			require.False(t, negotiates(missing), "%s missing %s", kind, capability)
			newer := append(missing, &agentv1pb.Capability{Name: capability, Version: "v2"})
			require.False(t, negotiates(newer), "%s unknown %s version", kind, capability)
		}
	}
}

func TestAgentControlMeshLegacyForwardingSessionSupersession(t *testing.T) {
	enableMesh(t)
	enableMeshLegacyForwarding(t)
	env := newConfigTestEnvironment(t)
	streams := NewAgentStreams(env.manager, nil)
	node := env.agentNode()

	first := openConfigSession(t, env, 0, meshLegacyForwardingHello()...)
	firstConfig := first.next().GetConfig()
	require.NotNil(t, firstConfig)
	require.NotContains(t, string(firstConfig.GetConfigJson()), `"legacy_forwarding"`)
	firstID := first.helloAck.GetSessionId()
	require.True(t, streams.MeshLegacyForwardingNegotiated(node, firstID))

	second := openConfigSession(t, env, 0, meshHello()...)
	require.NotNil(t, second.next().GetConfig())
	secondID := second.helloAck.GetSessionId()
	require.NotEqual(t, firstID, secondID)
	require.False(t, streams.MeshLegacyForwardingNegotiated(node, firstID))
	require.False(t, streams.MeshLegacyForwardingNegotiated(node, secondID))

	third := openConfigSession(t, env, 0, meshLegacyForwardingHello()...)
	require.NotNil(t, third.next().GetConfig())
	require.False(t, streams.MeshLegacyForwardingNegotiated(node, firstID))
	require.False(t, streams.MeshLegacyForwardingNegotiated(node, secondID))
	require.True(t, streams.MeshLegacyForwardingNegotiated(node, third.helloAck.GetSessionId()))
}

// A node in an enabled region gets the member "mesh"; a membership change
// pushes its configuration; its mesh status is recorded only on a session
// that negotiated mesh.v1.
func TestAgentControlMeshMemberAndStatus(t *testing.T) {
	enableMesh(t)
	env := newConfigTestEnvironment(t)
	requireAutoMigrate(t, append(model.MeshModels(), &model.ForwardNode{})...)
	node := env.agentNode()
	db := database.GetDB()
	ctx := context.Background()
	region, err := meshregion.CreateRegion(ctx, db, meshregion.RegionInput{Code: "cn", Name: "中国大陆", CIDR: "10.150.0.0/16", Enabled: true}, time.Now())
	require.NoError(t, err)

	session := openConfigSession(t, env, 0, meshHello()...)
	require.True(t, agentcontrol.HasCapabilityVersion(session.helloAck.ServerCapabilities, agentcontrol.CapabilityMesh, agentcontrol.CapabilityVersionV1))
	first := session.next().GetConfig()
	require.NotNil(t, first)
	assert.NotContains(t, string(first.GetConfigJson()), `"mesh"`, "not in a region yet")

	before := snapshotsSent(configTriggerMesh)
	_, err = meshregion.AddNode(ctx, db, region.ID, node, true, time.Now())
	require.NoError(t, err)
	pushed := session.next().GetConfig()
	require.NotNil(t, pushed, "the membership pushed the node's configuration")
	assert.Equal(t, before+1, snapshotsSent(configTriggerMesh))
	var document struct {
		Mesh struct {
			Networks []map[string]any `json:"networks"`
		} `json:"mesh"`
	}
	require.NoError(t, json.Unmarshal(pushed.GetConfigJson(), &document))
	require.Len(t, document.Mesh.Networks, 1)
	assert.Equal(t, "cn", document.Mesh.Networks[0]["id"])
	assert.Equal(t, "10.150.0.1/16", document.Mesh.Networks[0]["address"])
	// The node is sent the network key itself; the stored document, and the
	// hash the Agent echoes, hold a reference to the sealed key.
	secret, _ := document.Mesh.Networks[0]["secret"].(string)
	assert.NotEmpty(t, secret)
	assert.False(t, meshsecret.IsReference(secret), "the node gets the key, not the reference")
	var stored model.KernelNodeDesiredConfig
	require.NoError(t, db.Where("node_kind = ? AND node_id = ?", node.Kind, node.ID).First(&stored).Error)
	assert.NotContains(t, stored.ConfigJSON, secret, "the stored document never holds the key")
	assert.Contains(t, stored.ConfigJSON, meshsecret.ReferencePrefix+meshsecret.KindRegion+":")
	sum := sha256.Sum256(pushed.GetConfigJson())
	assert.Equal(t, hex.EncodeToString(sum[:]), pushed.GetConfigHash(), "the hash is that of the delivered bytes")
	assert.NotEqual(t, stored.ConfigHash, pushed.GetConfigHash(), "the stored hash covers the reference form")

	accepted := readPackageReportCounts().results[packageReportAccepted]
	session.send(packageReportMessage("", uint32(node.ID), meshStatusReport(`{"networks":[{"id":"cn","running":true}]}`)))
	session.heartbeat()
	assert.Empty(t, session.untilHeartbeatAck(), "never acknowledged")
	assert.Equal(t, accepted+1, readPackageReportCounts().results[packageReportAccepted])
	var status model.MeshStatus
	require.NoError(t, db.First(&status, "node_ref = ?", node.String()).Error)
	assert.JSONEq(t, `{"networks":[{"id":"cn","running":true}]}`, status.Payload)

	// The node's own request for another region waits for the manager.
	eu, err := meshregion.CreateRegion(ctx, db, meshregion.RegionInput{Code: "eu", Name: "欧洲", CIDR: "10.152.0.0/16", Enabled: true}, time.Now())
	require.NoError(t, err)
	accepted = readPackageReportCounts().results[packageReportAccepted]
	request := meshStatusReport(`{"region":"eu","reason":"relocated"}`)
	request.Kind = meshregion.RegionRequestKind
	session.send(packageReportMessage("", uint32(node.ID), request))
	session.heartbeat()
	session.untilHeartbeatAck()
	assert.Equal(t, accepted+1, readPackageReportCounts().results[packageReportAccepted])
	var asked model.MeshRegionChange
	require.NoError(t, db.First(&asked, "node_ref = ?", node.String()).Error)
	assert.Equal(t, model.MeshChangeMember, asked.Source)
	assert.Equal(t, eu.ID, asked.ToRegionID)
	assert.Equal(t, model.MeshChangePending, asked.Status)
	badRequests := readPackageReportCounts().reasons[service.PackageReportRefusedBadPayload]
	session.send(packageReportMessage("", uint32(node.ID), request))
	session.heartbeat()
	session.untilHeartbeatAck()
	assert.Equal(t, badRequests+1, readPackageReportCounts().reasons[service.PackageReportRefusedBadPayload], "one pending request at a time")

	bad := readPackageReportCounts().reasons[service.PackageReportRefusedBadPayload]
	session.send(packageReportMessage("", uint32(node.ID), meshStatusReport(`{"peers":[]}`)))
	session.heartbeat()
	session.untilHeartbeatAck()
	assert.Equal(t, bad+1, readPackageReportCounts().reasons[service.PackageReportRefusedBadPayload])
	require.NoError(t, session.stream.CloseSend())

	legacy := openConfigSession(t, env, pushed.GetConfigRevision(), configCapabilities()...)
	unnegotiated := readPackageReportCounts().reasons[service.PackageReportRefusedUnnegotiated]
	legacy.send(packageReportMessage("", uint32(node.ID), meshStatusReport(`{"networks":[]}`)))
	legacy.heartbeat()
	legacy.untilHeartbeatAck()
	assert.Equal(t, unnegotiated+1, readPackageReportCounts().reasons[service.PackageReportRefusedUnnegotiated])
}
