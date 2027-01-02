package grpc

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/AnixOps/anix-control/sdk/agentcontrol"
	agentv1pb "github.com/AnixOps/anix-control/sdk/api/agent/v1"
	"github.com/AnixOps/anix-control/v5/internal/agentstreams"
	"github.com/AnixOps/anix-control/v5/internal/database"
	"github.com/AnixOps/anix-control/v5/internal/features"
	"github.com/AnixOps/anix-control/v5/internal/kernelnodeops"
	"github.com/AnixOps/anix-control/v5/internal/meshnative"
	"github.com/AnixOps/anix-control/v5/internal/meshregion"
	"github.com/AnixOps/anix-control/v5/internal/meshsecret/meshsecrettest"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
)

func TestAgentMeshNativeServesTheCertificatesNodeOnly(t *testing.T) {
	meshsecrettest.Use(t)
	features.SetVersion("5.0.13.dev.1")
	t.Cleanup(func() { features.SetVersion("") })
	l := startAgentListener(t, true)
	db := database.Get()
	require.NoError(t, db.AutoMigrate(append(model.MeshModels(), &model.NodeProtocol{})...))
	ctx := testContext(t)
	now := time.Now().UTC().Truncate(time.Second)
	region := model.MeshRegion{Code: "cn", Name: "cn", CIDR: "10.150.0.0/16", Enabled: true, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, db.Create(&region).Error)
	ref := l.proxyNode().String()
	require.NoError(t, db.Create(&model.MeshMember{RegionID: region.ID, NodeRef: ref, Address: "10.150.0.1", Home: true, CreatedAt: now}).Error)
	network, err := meshnative.EnsureNetwork(ctx, db, region.ID, now)
	require.NoError(t, err)
	require.NoError(t, db.Model(&network).Update("state", model.MeshNativeStatePreparing).Error)

	conn, _ := enrollNode(t, ctx, l, l.proxyNode())
	client := agentv1pb.NewAgentMeshNativeClient(conn)
	head := &agentv1pb.GetGraphHeadRequest{NetworkId: network.NetworkID}
	refused := func(err error, trailer metadata.MD, grpcCode codes.Code, code string) {
		t.Helper()
		gotCode, gotError := refusalOf(err, trailer)
		assert.Equal(t, grpcCode, gotCode)
		assert.Equal(t, code, gotError)
	}

	parameters, err := client.GetEnrollmentParameters(ctx, &agentv1pb.GetEnrollmentParametersRequest{NetworkId: network.NetworkID})
	require.NoError(t, err)
	assert.Equal(t, network.NetworkID, parameters.GetNetworkId())
	var trailer metadata.MD
	_, err = client.RequestCertificate(ctx, &agentv1pb.RequestCertificateRequest{NetworkId: network.NetworkID, Request: []byte("x")}, grpc.Trailer(&trailer))
	refused(err, trailer, codes.InvalidArgument, agentcontrol.ErrorCodeMeshInvalidRequest)
	certificate, err := client.GetCertificate(ctx, &agentv1pb.GetCertificateRequest{NetworkId: network.NetworkID})
	require.NoError(t, err)
	assert.Empty(t, certificate.GetCertificate())

	watch, err := client.WatchGraphHeads(ctx, &agentv1pb.WatchGraphHeadsRequest{NetworkId: network.NetworkID})
	require.NoError(t, err)
	published, err := meshnative.Publish(ctx, db, network.ID, now)
	require.NoError(t, err)
	require.True(t, published)
	notice, err := watch.Recv()
	require.NoError(t, err)
	got, err := client.GetGraphHead(ctx, head)
	require.NoError(t, err)
	assert.Len(t, got.GetHead(), 40)
	assert.Equal(t, got.GetHead(), notice.GetHead())
	manifest, err := client.GetGraphManifest(ctx, &agentv1pb.GetGraphManifestRequest{NetworkId: network.NetworkID})
	require.NoError(t, err)
	assert.NotEmpty(t, manifest.GetManifest())
	var page model.MeshNativePage
	require.NoError(t, db.Where("native_id = ?", network.ID).First(&page).Error)
	pages, err := client.GetGraphPages(ctx, &agentv1pb.GetGraphPagesRequest{NetworkId: network.NetworkID, Hashes: []string{page.Hash}})
	require.NoError(t, err)
	received, err := pages.Recv()
	require.NoError(t, err)
	assert.Equal(t, page.Data, received.GetData())
	_, err = pages.Recv()
	assert.True(t, errors.Is(err, io.EOF), err)

	// A forward node with the same id is no member.
	forwardConn, _ := enrollNode(t, ctx, l, l.forwardNode())
	_, err = agentv1pb.NewAgentMeshNativeClient(forwardConn).GetGraphHead(ctx, head, grpc.Trailer(&trailer))
	refused(err, trailer, codes.NotFound, agentcontrol.ErrorCodeMeshNotFound)
	// Without a certificate nothing is answered.
	_, err = agentv1pb.NewAgentMeshNativeClient(l.dial(t, nil)).GetGraphHead(ctx, head, grpc.Trailer(&trailer))
	refused(err, trailer, codes.Unauthenticated, agentcontrol.ErrorCodeCertInvalid)
	// A node that waits for approval reads no graph.
	require.NoError(t, db.Model(&model.Node{}).Where("id = ?", l.proxy.ID).Update("approval", model.NodeApprovalPending).Error)
	_, err = client.GetGraphHead(ctx, head, grpc.Trailer(&trailer))
	refused(err, trailer, codes.NotFound, agentcontrol.ErrorCodeMeshNotFound)
}

// A configuration with an active native network goes only to a session whose
// Agent lists mesh-native.v1: after a downgrade the latest report is still the
// newer Agent's.
func TestActiveNativeConfigurationNeedsTheSessionsCapability(t *testing.T) {
	enableMesh(t)
	env := newConfigTestEnvironment(t)
	requireAutoMigrate(t, model.MeshModels()...)
	db := database.GetDB()
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	region, err := meshregion.CreateRegion(ctx, db, meshregion.RegionInput{Code: "cn", Name: "cn", CIDR: "10.150.0.0/16", Enabled: true}, now)
	require.NoError(t, err)
	_, err = meshregion.AddNode(ctx, db, region.ID, env.agentNode(), false, now)
	require.NoError(t, err)
	require.NoError(t, db.Create(&model.MeshStatus{NodeRef: env.agentNode().String(), ObservedAt: now, ReceivedAt: now,
		Payload: `{"networks":[],"features":["mesh_native"],"kernel_features":["mesh_native_protocol_v1"]}`}).Error)
	network, err := meshnative.EnsureNetwork(ctx, db, region.ID, now)
	require.NoError(t, err)
	require.NoError(t, db.Model(&network).Update("state", model.MeshNativeStateActive).Error)

	old := openConfigSession(t, env, 0, meshHello()...)
	old.heartbeat()
	require.Empty(t, old.untilHeartbeatAck())
	snapshot, err := kernelnodeops.ConfigSnapshotOf(env.desiredConfig(t))
	require.NoError(t, err)
	_, _, err = NewAgentStreams(env.manager, nil).PushConfig(ctx, env.agentNode(), snapshot)
	require.ErrorIs(t, err, agentstreams.ErrCapabilityMissing)

	current := openConfigSession(t, env, 0, append(meshHello(), &agentv1pb.Capability{
		Name: agentcontrol.CapabilityMeshNative, Version: agentcontrol.CapabilityVersionV1,
	})...)
	require.Contains(t, string(current.next().GetConfig().GetConfigJson()), `"state":"active"`)
}
