package grpc

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/AnixOps/anix-control/sdk/agentcontrol"
	agentv1pb "github.com/AnixOps/anix-control/sdk/api/agent/v1"
	"github.com/AnixOps/anix-control/v5/internal/features"
	"github.com/AnixOps/anix-control/v5/internal/meshnative"
	"github.com/AnixOps/anix-control/v5/internal/meshregion"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gorm.io/gorm"
)

// AgentMeshNative (mesh-native.v1; PROTOCOL.md, "Native mesh";
// docs/design/mesh-regions/agent-contract.md sections 7.5 and 7.6) is the
// device routes of the native mesh protocol for Agent nodes, behind the
// feature mesh-native. Only a client certificate authenticates a call, and
// the node it names is the member: a request names the network only.

const (
	// meshNativeMaxRequest is the largest enrollment request, as on the
	// device route.
	meshNativeMaxRequest = 317
	// meshNativeMaxPages is the most pages one call asks for.
	meshNativeMaxPages = 512
	// meshNativeWatches is the most graph watches a node holds for one
	// network, so that one that reconnects is not refused at once.
	meshNativeWatches = 2
)

// meshNativeWatchEvery is how often a watch looks for a version another
// replica published, and rechecks that the node may still read. A variable so
// tests can lower it.
var meshNativeWatchEvery = 5 * time.Second

// AgentMeshNativeGRPCServer serves AgentMeshNative on the agent listener.
type AgentMeshNativeGRPCServer struct {
	agentv1pb.UnimplementedAgentMeshNativeServer
	auth    *AgentAuthenticator
	mu      sync.Mutex
	watches map[string]int
}

var _ agentv1pb.AgentMeshNativeServer = (*AgentMeshNativeGRPCServer)(nil)

// NewAgentMeshNativeGRPCServer returns the native mesh service of auth's agent
// PKI. Without one, every call is refused with agent_cert_invalid.
func NewAgentMeshNativeGRPCServer(auth *AgentAuthenticator) *AgentMeshNativeGRPCServer {
	return &AgentMeshNativeGRPCServer{auth: auth, watches: map[string]int{}}
}

// servesMeshNative tells whether the HelloAck advertises mesh-native.v1.
func servesMeshNative(node agentcontrol.AgentNode, agent []*agentv1pb.Capability) bool {
	return features.Enabled(meshnative.Feature) && features.Enabled(meshregion.Feature) &&
		(node.Kind == agentcontrol.NodeKindProxy || node.Kind == agentcontrol.NodeKindForward) &&
		agentcontrol.HasCapabilityVersion(agent, agentcontrol.CapabilityMeshNative, agentcontrol.CapabilityVersionV1)
}

// withholdsNative tells whether snapshot has a network that runs the native
// protocol while the session's Agent does not list mesh-native.v1. The
// configuration is built from the node's latest mesh.status, which after a
// downgrade is still the newer Agent's until the older one reports: that one
// would drop the section "native" it does not know and run the compatibility
// protocol in a network that left it.
func (c *AgentControlConnection) withholdsNative(snapshot *agentv1pb.ConfigSnapshot) bool {
	if agentcontrol.HasCapabilityVersion(c.Capabilities, agentcontrol.CapabilityMeshNative, agentcontrol.CapabilityVersionV1) {
		return false
	}
	var document struct {
		Mesh struct {
			Networks []struct {
				Native struct {
					State string `json:"state"`
				} `json:"native"`
			} `json:"networks"`
		} `json:"mesh"`
	}
	if json.Unmarshal(snapshot.GetConfigJson(), &document) != nil {
		return false
	}
	for _, network := range document.Mesh.Networks {
		if network.Native.State == model.MeshNativeStateActive {
			return true
		}
	}
	return false
}

// member authenticates the call and answers the node and its network.
func (s *AgentMeshNativeGRPCServer) member(ctx context.Context, networkID string) (string, model.MeshNativeNetwork, *gorm.DB, error) {
	var none model.MeshNativeNetwork
	node, err := s.auth.enabledCertificateNode(ctx, "AgentMeshNative")
	if err != nil {
		return "", none, nil, err
	}
	db := databaseForAgentChecks()
	if !features.Enabled(meshnative.Feature) || db == nil {
		return "", none, nil, meshNativeStatus(node.String(), meshnative.ErrNoNetwork)
	}
	db = db.WithContext(ctx)
	network, err := meshnative.NodeNetwork(ctx, db, networkID, node.String())
	if err != nil {
		return "", none, nil, meshNativeStatus(node.String(), err)
	}
	return node.String(), network, db, nil
}

// meshNativeStatus is the refusal of agent-contract.md section 7.6. An answer
// never says why something was not found.
func meshNativeStatus(node string, err error) error {
	for _, refusal := range []struct {
		err     error
		grpc    codes.Code
		code    string
		message string
	}{
		{meshnative.ErrNoNetwork, codes.NotFound, agentcontrol.ErrorCodeMeshNotFound, "resource not found"},
		{meshnative.ErrNotMember, codes.NotFound, agentcontrol.ErrorCodeMeshNotFound, "resource not found"},
		{meshnative.ErrNoObject, codes.NotFound, agentcontrol.ErrorCodeMeshNotFound, "resource not found"},
		{meshnative.ErrInvalidRequest, codes.InvalidArgument, agentcontrol.ErrorCodeMeshInvalidRequest, "the request was refused"},
		{meshnative.ErrNonce, codes.FailedPrecondition, agentcontrol.ErrorCodeMeshNonceInvalid, "the nonce is unknown, used or expired; read new parameters"},
		{meshnative.ErrGeneration, codes.FailedPrecondition, agentcontrol.ErrorCodeMeshGenerationConflict, "read the certificate first"},
		{meshnative.ErrKeyConflict, codes.FailedPrecondition, agentcontrol.ErrorCodeMeshKeyConflict, "the public key is taken or revoked"},
		{meshnative.ErrSuspended, codes.FailedPrecondition, agentcontrol.ErrorCodeMeshMemberSuspended, "the member is suspended"},
		{meshnative.ErrDisabling, codes.FailedPrecondition, agentcontrol.ErrorCodeMeshNativeDisabling, "the network is being switched off"},
		{meshnative.ErrRateLimited, codes.ResourceExhausted, agentcontrol.ErrorCodeMeshRateLimited, "too many requests"},
		{meshnative.ErrCAUnavailable, codes.Unavailable, agentcontrol.ErrorCodeMeshConfigHeld, "the certificate authority is not available; try again later"},
	} {
		if errors.Is(err, refusal.err) {
			return refuseAgent(refusal.code, refusal.grpc, refusal.message)
		}
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return status.FromContextError(err).Err()
	}
	slog.Warn("agent mesh native: the request failed", "component", "agent-mesh-native", "node", node, "error", err)
	return status.Error(codes.Unavailable, "the native mesh data could not be read")
}

// GetEnrollmentParameters returns parameters for one request of the node.
func (s *AgentMeshNativeGRPCServer) GetEnrollmentParameters(ctx context.Context, request *agentv1pb.GetEnrollmentParametersRequest) (*agentv1pb.GetEnrollmentParametersResponse, error) {
	response, err := s.getEnrollmentParameters(ctx, request)
	return answer(ctx, response, err)
}

func (s *AgentMeshNativeGRPCServer) getEnrollmentParameters(ctx context.Context, request *agentv1pb.GetEnrollmentParametersRequest) (*agentv1pb.GetEnrollmentParametersResponse, error) {
	node, network, db, err := s.member(ctx, request.GetNetworkId())
	if err != nil {
		return nil, err
	}
	p, err := meshnative.IssueParameters(ctx, db, network.ID, meshnative.NodeMember(node), time.Now())
	if err != nil {
		return nil, meshNativeStatus(node, err)
	}
	return &agentv1pb.GetEnrollmentParametersResponse{
		NetworkId: hex.EncodeToString(p.NetworkID[:]), CaKeyHash: hex.EncodeToString(p.CAKeyHash[:]),
		MinGraphVersion: p.MinGraphVersion, RefTime: p.RefTime,
		CredentialId: hex.EncodeToString(p.CredentialID[:]), PanelNonce: hex.EncodeToString(p.PanelNonce[:]),
	}, nil
}

// RequestCertificate takes the kernel's signed request.
func (s *AgentMeshNativeGRPCServer) RequestCertificate(ctx context.Context, request *agentv1pb.RequestCertificateRequest) (*agentv1pb.RequestCertificateResponse, error) {
	response, err := s.requestCertificate(ctx, request)
	return answer(ctx, response, err)
}

func (s *AgentMeshNativeGRPCServer) requestCertificate(ctx context.Context, request *agentv1pb.RequestCertificateRequest) (*agentv1pb.RequestCertificateResponse, error) {
	node, network, db, err := s.member(ctx, request.GetNetworkId())
	if err != nil {
		return nil, err
	}
	if len(request.GetRequest()) > meshNativeMaxRequest {
		return nil, meshNativeStatus(node, meshnative.ErrInvalidRequest)
	}
	if err := meshnative.Enroll(ctx, db, network.ID, meshnative.NodeMember(node), request.GetRequest(), time.Now()); err != nil {
		return nil, meshNativeStatus(node, err)
	}
	return &agentv1pb.RequestCertificateResponse{}, nil
}

// GetCertificate returns the node's certificate, empty while there is none.
func (s *AgentMeshNativeGRPCServer) GetCertificate(ctx context.Context, request *agentv1pb.GetCertificateRequest) (*agentv1pb.GetCertificateResponse, error) {
	node, network, db, err := s.member(ctx, request.GetNetworkId())
	if err != nil {
		return answer[*agentv1pb.GetCertificateResponse](ctx, nil, err)
	}
	certificate, err := meshnative.Certificate(ctx, db, network.ID, meshnative.NodeMember(node))
	if err != nil {
		return answer[*agentv1pb.GetCertificateResponse](ctx, nil, meshNativeStatus(node, err))
	}
	return &agentv1pb.GetCertificateResponse{Certificate: certificate}, nil
}

// GetGraphHead returns the head of the latest graph.
func (s *AgentMeshNativeGRPCServer) GetGraphHead(ctx context.Context, request *agentv1pb.GetGraphHeadRequest) (*agentv1pb.GraphHead, error) {
	node, network, db, err := s.member(ctx, request.GetNetworkId())
	if err != nil {
		return answer[*agentv1pb.GraphHead](ctx, nil, err)
	}
	head, err := meshnative.GraphHead(ctx, db, network.ID)
	if err != nil {
		return answer[*agentv1pb.GraphHead](ctx, nil, meshNativeStatus(node, err))
	}
	return &agentv1pb.GraphHead{Head: head}, nil
}

// GetGraphManifest returns the latest signed manifest.
func (s *AgentMeshNativeGRPCServer) GetGraphManifest(ctx context.Context, request *agentv1pb.GetGraphManifestRequest) (*agentv1pb.GetGraphManifestResponse, error) {
	node, network, db, err := s.member(ctx, request.GetNetworkId())
	if err != nil {
		return answer[*agentv1pb.GetGraphManifestResponse](ctx, nil, err)
	}
	manifest, _, err := meshnative.GraphManifest(ctx, db, network.ID)
	if err != nil {
		return answer[*agentv1pb.GetGraphManifestResponse](ctx, nil, meshNativeStatus(node, err))
	}
	return &agentv1pb.GetGraphManifestResponse{Manifest: manifest}, nil
}

// GetGraphPages streams the asked pages.
func (s *AgentMeshNativeGRPCServer) GetGraphPages(request *agentv1pb.GetGraphPagesRequest, stream agentv1pb.AgentMeshNative_GetGraphPagesServer) error {
	err := s.getGraphPages(request, stream)
	setRefusalTrailer(err, stream.SetTrailer)
	return err
}

func (s *AgentMeshNativeGRPCServer) getGraphPages(request *agentv1pb.GetGraphPagesRequest, stream agentv1pb.AgentMeshNative_GetGraphPagesServer) error {
	ctx := stream.Context()
	node, network, db, err := s.member(ctx, request.GetNetworkId())
	if err != nil {
		return err
	}
	if len(request.GetHashes()) > meshNativeMaxPages {
		return meshNativeStatus(node, meshnative.ErrInvalidRequest)
	}
	for _, hash := range request.GetHashes() {
		page, err := meshnative.GraphPage(ctx, db, network.ID, hash)
		if err != nil {
			return meshNativeStatus(node, err)
		}
		if err := stream.Send(&agentv1pb.GraphPage{Hash: hash, Data: page}); err != nil {
			return err
		}
	}
	return nil
}

// WatchGraphHeads sends the head at once and after every new version.
func (s *AgentMeshNativeGRPCServer) WatchGraphHeads(request *agentv1pb.WatchGraphHeadsRequest, stream agentv1pb.AgentMeshNative_WatchGraphHeadsServer) error {
	err := s.watchGraphHeads(request, stream)
	setRefusalTrailer(err, stream.SetTrailer)
	return err
}

func (s *AgentMeshNativeGRPCServer) watchGraphHeads(request *agentv1pb.WatchGraphHeadsRequest, stream agentv1pb.AgentMeshNative_WatchGraphHeadsServer) error {
	ctx := stream.Context()
	node, _, _, err := s.member(ctx, request.GetNetworkId())
	if err != nil {
		return err
	}
	key := node + "/" + request.GetNetworkId()
	if !s.acquire(key) {
		return meshNativeStatus(node, meshnative.ErrRateLimited)
	}
	defer s.release(key)
	ticker := time.NewTicker(meshNativeWatchEvery)
	defer ticker.Stop()
	var sent []byte
	for {
		// Taken before the head is read, so that no version is missed.
		published := meshnative.Published()
		// The certificate, the membership and the network are checked again
		// each time: a stream outlives none of them.
		_, network, db, err := s.member(ctx, request.GetNetworkId())
		if err != nil {
			return err
		}
		head, err := meshnative.GraphHead(ctx, db, network.ID)
		switch {
		case errors.Is(err, meshnative.ErrNoObject):
		case err != nil:
			return meshNativeStatus(node, err)
		case !slices.Equal(head, sent):
			if err := stream.Send(&agentv1pb.GraphHead{Head: head}); err != nil {
				return err
			}
			sent = head
		}
		select {
		case <-ctx.Done():
			return status.FromContextError(ctx.Err()).Err()
		case <-published:
		case <-ticker.C:
		}
	}
}

func (s *AgentMeshNativeGRPCServer) acquire(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.watches[key] >= meshNativeWatches {
		return false
	}
	s.watches[key]++
	return true
}

func (s *AgentMeshNativeGRPCServer) release(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.watches[key] <= 1 {
		delete(s.watches, key)
		return
	}
	s.watches[key]--
}
