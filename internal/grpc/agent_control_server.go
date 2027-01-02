package grpc

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	agentcontrol "github.com/AnixOps/anix-control/sdk/agentcontrol"
	agentv1pb "github.com/AnixOps/anix-control/sdk/api/agent/v1"
	"github.com/AnixOps/anix-control/v5/internal/agentstreams"
	"github.com/AnixOps/anix-control/v5/internal/agenttransport"
	"github.com/AnixOps/anix-control/v5/internal/config"
	"github.com/AnixOps/anix-control/v5/internal/exitpolicy"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/AnixOps/anix-control/v5/internal/service"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

const (
	AgentProtocolVersion = agentcontrol.ProtocolV1
	// MinAgentProtocolRevision and AgentProtocolRevision are the protocol
	// revisions this Control serves (agentcontrol.CheckCompatibility,
	// docs/reference/agent-versioning.md). An Agent below the minimum still
	// connects, so an upgrade campaign can reach it, but its node is shown
	// as incompatible.
	MinAgentProtocolRevision             = agentcontrol.ProtocolRevisionBaseline
	AgentProtocolRevision                = agentcontrol.ProtocolRevisionCurrent
	defaultAgentHeartbeatIntervalSeconds = uint32(20)
)

type agentOperationKey struct {
	nodeID      uint32
	operationID string
}

// DesiredOperationDispatcher lets durable runtime workers push desired state
// without depending on the gRPC stream implementation.
type DesiredOperationDispatcher interface {
	DispatchOperation(context.Context, uint32, *agentv1pb.DesiredOperation) (*agentv1pb.OperationAck, error)
	CancelOperation(context.Context, uint32, string, uint64) error
}

// ObservedStateHandler adapts terminal Agent state back into durable job state.
type ObservedStateHandler func(nodeID uint32, observed *agentv1pb.ObservedState)

// AgentControlConnection is the current bidirectional control stream for a node.
type AgentControlConnection struct {
	NodeID       uint32
	SessionID    string
	AgentVersion string
	// KernelVersion is the anx-node release the Hello's labels name
	// (agentcontrol.LabelKernelVersion), "" when the Agent named none.
	KernelVersion string
	// ProtocolRevision is the protocol revision the Hello's labels name
	// (agentcontrol.HelloProtocolRevision), the baseline for an Agent that
	// names none.
	ProtocolRevision uint32
	// KernelMinVersion is the oldest anx-node release the Agent says it
	// works with (agentcontrol.LabelKernelMinVersion), "" for none.
	KernelMinVersion string
	InstanceID       string
	Capabilities     []*agentv1pb.Capability
	ConnectedAt      time.Time
	LastSeen         time.Time
	DesiredRev       uint64
	ObservedRev      uint64
	// ServerCapabilities is what the HelloAck advertised to this agent
	// (serverCapabilities); Diagnostics is whether it advertised diag.v1,
	// for NO-8's vantage selection.
	ServerCapabilities []*agentv1pb.Capability
	Diagnostics        bool
	// Identity is the agent's SPIFFE ID.
	Identity string
	// principal is how the session authenticated, with its certificate;
	// set before the session is registered.
	principal agentPrincipal
	// manager is the registry owning this authenticated stream.
	manager *AgentControlManager
	// agentMetrics are the Agent health metrics of the latest heartbeat
	// that carried any, reported at agentMetricsAt; under stateMu
	// (agent_session_metrics.go).
	agentMetrics   map[string]float64
	agentMetricsAt time.Time
	stream         agentv1pb.AgentControlService_ControlStreamServer
	// sendMu orders desired-state changes with their writes (dispatch,
	// cancellation, replay); the writer serializes the writes themselves.
	sendMu sync.Mutex
	// awaitHelloAck holds every other message until the HelloAck is
	// written: the session is registered, and so reachable by pushes,
	// before that. Set before the session is registered.
	awaitHelloAck bool
	writerOnce    sync.Once
	out           *agentWriter
	stateMu       sync.RWMutex
	// configNegotiated is whether the session negotiated config.v1; set
	// before the session is registered. Under configMu, configRevision is
	// the configuration revision the agent has (its Hello's, then the last
	// one sent) and configSentMax the newest revision sent on the session
	// (agent_control_config.go).
	configNegotiated bool
	configMu         sync.Mutex
	configRevision   uint64
	configSentMax    uint64
	// forwardNegotiated is whether the session negotiated forward.v1
	// (agent_control_forward.go); set before the session is registered.
	forwardNegotiated bool
	// networkNegotiated is whether the session negotiated network.v1
	// (agent_control_network.go); set before the session is registered.
	networkNegotiated bool
	// meshNegotiated is whether the session negotiated mesh.v1
	// (agent_control_mesh.go); set before the session is registered.
	meshNegotiated bool
}

// send writes message through the session's writer (agent_control_writer.go).
func (c *AgentControlConnection) send(message *agentv1pb.ControlToAgent) error {
	return c.writer().write(message)
}

func (c *AgentControlConnection) writer() *agentWriter {
	c.writerOnce.Do(func() { c.out = newAgentWriter(c.stream, c.awaitHelloAck) })
	return c.out
}

func (c *AgentControlConnection) touch(observedRevision uint64) {
	c.stateMu.Lock()
	c.LastSeen = time.Now()
	if observedRevision > c.ObservedRev {
		c.ObservedRev = observedRevision
	}
	c.stateMu.Unlock()
}

// AgentControlSnapshot is a read-only view used by control-plane services.
type AgentControlSnapshot struct {
	NodeID       uint32 `json:"node_id"`
	SessionID    string `json:"session_id"`
	AgentVersion string `json:"agent_version"`
	// KernelVersion is the anx-node release the Agent named in its Hello.
	KernelVersion string `json:"kernel_version,omitempty"`
	// ProtocolRevision is the Agent's protocol revision and
	// KernelMinVersion the oldest anx-node release it works with.
	ProtocolRevision uint32    `json:"protocol_revision"`
	KernelMinVersion string    `json:"kernel_min_version,omitempty"`
	InstanceID       string    `json:"instance_id"`
	Capabilities     []string  `json:"capabilities"`
	ConnectedAt      time.Time `json:"connected_at"`
	LastSeen         time.Time `json:"last_seen"`
	DesiredRev       uint64    `json:"desired_revision"`
	ObservedRev      uint64    `json:"observed_revision"`
	// ServerCapabilities are the data-plane features the HelloAck advertised
	// to the agent (config.v1, users.v1, reports.v1); one is in use only when
	// Capabilities lists it too. Diagnostics is whether the agent advertised
	// diag.v1, so a diagnostic may run from the node's vantage.
	ServerCapabilities []string `json:"server_capabilities"`
	Diagnostics        bool     `json:"diagnostics"`
	// NegotiatedCapabilities are the data-plane capabilities in use on the
	// session, listed by both the Hello and the HelloAck (name.version).
	NegotiatedCapabilities []string `json:"negotiated_capabilities"`
	// Authentication is how the session authenticated: "mtls" (an agent
	// client certificate). Transport is the transport inventory's name for
	// it (mtls-stream) and Identity the SPIFFE ID.
	Authentication string `json:"authentication"`
	Transport      string `json:"transport"`
	Identity       string `json:"identity"`
	// Certificate is the session's client certificate (serial, expiry, URI
	// SAN).
	Certificate *agentstreams.SessionCertificate `json:"certificate"`
	// AgentMetrics are the Agent's own health metrics from its latest
	// heartbeat that carried any (agent_control_*, agent_identity_*,
	// agent_dataplane_*), reported at AgentMetricsAt; nil before one.
	AgentMetrics   map[string]float64 `json:"agent_metrics"`
	AgentMetricsAt *time.Time         `json:"agent_metrics_at"`
}

// AgentControlManager owns live streams and correlates desired operations with ACKs.
type AgentControlManager struct {
	mu          sync.RWMutex
	connections map[uint32]*AgentControlConnection
	// meshDispatch tracks grants in Send even after their stream unregisters.
	meshDispatch     map[uint32]chan struct{}
	desiredRevision  map[uint32]uint64
	desired          map[uint32]map[string]*agentv1pb.DesiredOperation
	observed         map[uint32]*agentv1pb.ObservedState
	pending          map[agentOperationKey]chan *agentv1pb.OperationAck
	observedHandlers []ObservedStateHandler
	configHandlers   []configStatusHandler
	// revisionStore, when set, allocates the revisions of operations
	// dispatched without one (agent_operation_revisions.go); allocLocks
	// serialize that allocation per node.
	revisionStore NodeRevisionStore
	allocLocks    map[uint32]*sync.Mutex
}

func NewAgentControlManager() *AgentControlManager {
	return &AgentControlManager{
		connections:     make(map[uint32]*AgentControlConnection),
		meshDispatch:    make(map[uint32]chan struct{}),
		desiredRevision: make(map[uint32]uint64),
		desired:         make(map[uint32]map[string]*agentv1pb.DesiredOperation),
		observed:        make(map[uint32]*agentv1pb.ObservedState),
		pending:         make(map[agentOperationKey]chan *agentv1pb.OperationAck),
	}
}

func (m *AgentControlManager) AddObservedStateHandler(handler ObservedStateHandler) {
	if handler == nil {
		return
	}
	m.mu.Lock()
	m.observedHandlers = append(m.observedHandlers, handler)
	m.mu.Unlock()
}

func (m *AgentControlManager) register(ctx context.Context, connection *AgentControlConnection) error {
	m.mu.Lock()
	for done := m.meshDispatch[connection.NodeID]; done != nil; done = m.meshDispatch[connection.NodeID] {
		m.mu.Unlock()
		select {
		case <-done:
		case <-ctx.Done():
			return ctx.Err()
		}
		m.mu.Lock()
	}
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if current := m.connections[connection.NodeID]; current != nil && current != connection {
		m.failPendingLocked(connection.NodeID)
	}
	connection.stateMu.Lock()
	connection.DesiredRev = m.desiredRevision[connection.NodeID]
	connection.stateMu.Unlock()
	m.connections[connection.NodeID] = connection
	return nil
}

// lockMeshDispatch prevents a replacement stream from registering during
// Send. Unregister can still return so gRPC can cancel a blocked Send.
func (m *AgentControlManager) lockMeshDispatch(connection *AgentControlConnection) func() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.connections[connection.NodeID] != connection ||
		m.meshDispatch[connection.NodeID] != nil || !time.Now().Before(connection.principal.NotAfter) {
		return nil
	}
	done := make(chan struct{})
	m.meshDispatch[connection.NodeID] = done
	return func() {
		m.mu.Lock()
		delete(m.meshDispatch, connection.NodeID)
		close(done)
		m.mu.Unlock()
	}
}

func (m *AgentControlManager) reconcileDesiredRevision(nodeID uint32, observedRevision uint64) uint64 {
	m.mu.Lock()
	if observedRevision > m.desiredRevision[nodeID] {
		m.desiredRevision[nodeID] = observedRevision
	}
	desiredRevision := m.desiredRevision[nodeID]
	m.mu.Unlock()
	return desiredRevision
}

func (m *AgentControlManager) unregister(connection *AgentControlConnection) {
	m.mu.Lock()
	if current := m.connections[connection.NodeID]; current == connection {
		delete(m.connections, connection.NodeID)
		m.failPendingLocked(connection.NodeID)
	}
	m.mu.Unlock()
}

func (m *AgentControlManager) failPendingLocked(nodeID uint32) {
	for key, waiter := range m.pending {
		if key.nodeID == nodeID {
			delete(m.pending, key)
			close(waiter)
		}
	}
}

func (m *AgentControlManager) isCurrent(connection *AgentControlConnection) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.connections[connection.NodeID] == connection
}

func (m *AgentControlManager) DesiredRevision(nodeID uint32) uint64 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.desiredRevision[nodeID]
}

func (m *AgentControlManager) Connection(nodeID uint32) (AgentControlSnapshot, bool) {
	m.mu.RLock()
	connection, ok := m.connections[nodeID]
	m.mu.RUnlock()
	if !ok {
		return AgentControlSnapshot{}, false
	}

	connection.stateMu.RLock()
	defer connection.stateMu.RUnlock()
	capabilities := make([]string, 0, len(connection.Capabilities))
	for _, capability := range connection.Capabilities {
		if capability != nil && capability.Name != "" {
			capabilities = append(capabilities, capability.Name)
		}
	}
	agentMetrics, agentMetricsAt := connection.agentMetricsCopyLocked()
	return AgentControlSnapshot{
		NodeID:                 connection.NodeID,
		SessionID:              connection.SessionID,
		AgentVersion:           connection.AgentVersion,
		KernelVersion:          connection.KernelVersion,
		ProtocolRevision:       connection.ProtocolRevision,
		KernelMinVersion:       connection.KernelMinVersion,
		InstanceID:             connection.InstanceID,
		Capabilities:           capabilities,
		ConnectedAt:            connection.ConnectedAt,
		LastSeen:               connection.LastSeen,
		DesiredRev:             connection.DesiredRev,
		ObservedRev:            connection.ObservedRev,
		ServerCapabilities:     capabilityVersions(connection.ServerCapabilities),
		Diagnostics:            connection.Diagnostics,
		NegotiatedCapabilities: connection.negotiatedCapabilities(),
		Authentication:         agentstreams.AuthenticationMTLS,
		Transport:              model.AgentTransportMTLSStream,
		Identity:               connection.Identity,
		Certificate:            connection.principal.certificate(),
		AgentMetrics:           agentMetrics,
		AgentMetricsAt:         agentMetricsAt,
	}, true
}

// negotiatedCapabilities lists the data-plane capabilities in use on the
// session, as name.version.
func (c *AgentControlConnection) negotiatedCapabilities() []string {
	return agentcontrol.NegotiatedCapabilities(c.Capabilities, c.ServerCapabilities)
}

func (m *AgentControlManager) ObservedState(nodeID uint32) (*agentv1pb.ObservedState, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	observed, ok := m.observed[nodeID]
	if !ok {
		return nil, false
	}
	return proto.Clone(observed).(*agentv1pb.ObservedState), true
}

// DispatchOperation pushes a desired operation and waits only for receipt ACK.
// Runtime completion is reported separately through ObservedState.
func (m *AgentControlManager) DispatchOperation(ctx context.Context, nodeID uint32, operation *agentv1pb.DesiredOperation) (*agentv1pb.OperationAck, error) {
	return m.dispatchOperation(ctx, nodeID, operation, false)
}

func (m *AgentControlManager) dispatchOperation(ctx context.Context, nodeID uint32, operation *agentv1pb.DesiredOperation, recovered bool) (*agentv1pb.OperationAck, error) {
	if operation == nil {
		return nil, fmt.Errorf("desired operation is nil")
	}
	if strings.TrimSpace(operation.OperationId) == "" {
		return nil, fmt.Errorf("operation_id is required")
	}
	if strings.TrimSpace(operation.Kind) == "" {
		return nil, fmt.Errorf("operation kind is required")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	cloned := proto.Clone(operation).(*agentv1pb.DesiredOperation)
	key := agentOperationKey{nodeID: nodeID, operationID: cloned.OperationId}
	waiter := make(chan *agentv1pb.OperationAck, 1)

	// A one-off operation takes its revision from the durable per-node
	// allocator, which durable plugin operations share. The allocation
	// lock is held until the revision is registered below, so the
	// in-memory guard sees one node's allocations in order.
	var allocation *sync.Mutex
	defer func() {
		if allocation != nil {
			allocation.Unlock()
		}
	}()
	if cloned.Revision == 0 {
		if store := m.currentRevisionStore(); store != nil {
			m.mu.RLock()
			connected := m.connections[nodeID] != nil
			m.mu.RUnlock()
			if !connected {
				return nil, fmt.Errorf("agent node %d is not connected", nodeID)
			}
			allocation = m.allocationLock(nodeID)
			allocation.Lock()
			m.mu.RLock()
			floor := m.desiredRevision[nodeID]
			m.mu.RUnlock()
			revision, ok, err := store.AllocateRevision(ctx, nodeID, floor)
			if err != nil {
				return nil, err
			}
			if ok {
				cloned.Revision = revision
			}
		}
	}

	var connection *AgentControlConnection
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		m.mu.RLock()
		connection = m.connections[nodeID]
		m.mu.RUnlock()
		if connection == nil {
			return nil, fmt.Errorf("agent node %d is not connected", nodeID)
		}

		// The replay path takes sendMu before publishing the connection. Taking
		// the same lock before mutating desired state keeps a newly dispatched
		// operation out of the replay snapshot and preserves wire ordering.
		connection.sendMu.Lock()
		if err := ctx.Err(); err != nil {
			connection.sendMu.Unlock()
			return nil, err
		}
		m.mu.Lock()
		if m.connections[nodeID] != connection {
			m.mu.Unlock()
			connection.sendMu.Unlock()
			continue
		}
		if !connectionSupportsOperation(connection, cloned.Kind) {
			m.mu.Unlock()
			connection.sendMu.Unlock()
			return nil, fmt.Errorf("agent node %d does not advertise capability %q", nodeID, cloned.Kind)
		}
		if _, exists := m.pending[key]; exists {
			m.mu.Unlock()
			connection.sendMu.Unlock()
			return nil, fmt.Errorf("operation %q is already pending", cloned.OperationId)
		}
		existing := m.desired[nodeID][cloned.OperationId]
		if existing != nil && (!recovered || !proto.Equal(existing, cloned)) {
			m.mu.Unlock()
			connection.sendMu.Unlock()
			if recovered {
				return nil, fmt.Errorf("recovered operation %q does not match retained desired state", cloned.OperationId)
			}
			return nil, fmt.Errorf("operation %q is already desired", cloned.OperationId)
		}
		if cloned.Revision == 0 {
			cloned.Revision = m.desiredRevision[nodeID] + 1
		} else if existing == nil && recovered && cloned.Revision == m.desiredRevision[nodeID] {
			for operationID, desired := range m.desired[nodeID] {
				if operationID != cloned.OperationId && desired != nil && desired.Revision == cloned.Revision {
					m.mu.Unlock()
					connection.sendMu.Unlock()
					return nil, fmt.Errorf("revision %d is already desired by operation %q", cloned.Revision, operationID)
				}
			}
		} else if existing == nil && cloned.Revision <= m.desiredRevision[nodeID] {
			m.mu.Unlock()
			connection.sendMu.Unlock()
			return nil, &staleOperationRevisionError{Revision: cloned.Revision, Latest: m.desiredRevision[nodeID]}
		}
		if cloned.Revision > m.desiredRevision[nodeID] {
			m.desiredRevision[nodeID] = cloned.Revision
		}
		if m.desired[nodeID] == nil {
			m.desired[nodeID] = make(map[string]*agentv1pb.DesiredOperation)
		}
		m.desired[nodeID][cloned.OperationId] = proto.Clone(cloned).(*agentv1pb.DesiredOperation)
		connection.stateMu.Lock()
		if cloned.Revision > connection.DesiredRev {
			connection.DesiredRev = cloned.Revision
		}
		connection.stateMu.Unlock()
		m.pending[key] = waiter
		m.mu.Unlock()
		break
	}
	if allocation != nil {
		allocation.Unlock()
		allocation = nil
	}

	requestID := newAgentControlID("request")
	message := &agentv1pb.ControlToAgent{
		RequestId:    requestID,
		NodeId:       nodeID,
		Revision:     cloned.Revision,
		SentAtUnixMs: time.Now().UnixMilli(),
		Payload: &agentv1pb.ControlToAgent_DesiredOperation{
			DesiredOperation: cloned,
		},
	}
	err := connection.send(message)
	connection.sendMu.Unlock()
	// The session's handler can return between the write and this goroutine
	// reading its result, and the writer then answers errAgentSessionEnded
	// even though the Agent got the operation. The handler also closes the
	// waiter, so wait for it as after a successful send: the caller gets the
	// acknowledgement if one arrived, and otherwise the one error for a
	// session that ended without it.
	if err != nil && !errors.Is(err, errAgentSessionEnded) {
		m.removePending(key, waiter)
		return nil, fmt.Errorf("send desired operation: %w", err)
	}

	select {
	case ack, ok := <-waiter:
		if !ok || ack == nil {
			return nil, fmt.Errorf("agent connection closed before operation ACK")
		}
		return ack, nil
	case <-ctx.Done():
		m.removePending(key, waiter)
		return nil, ctx.Err()
	}
}

// CancelOperation sends an out-of-band cancellation for an operation already
// present in desired state. It intentionally does not allocate another
// revision or desired record; the Agent reports the original operation's
// terminal observation after cancelling its execution context.
func (m *AgentControlManager) CancelOperation(ctx context.Context, nodeID uint32, operationID string, revision uint64) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if strings.TrimSpace(operationID) == "" || revision == 0 {
		return fmt.Errorf("operation cancellation identity is required")
	}
	m.mu.RLock()
	connection := m.connections[nodeID]
	m.mu.RUnlock()
	if connection == nil {
		return fmt.Errorf("agent node %d is not connected", nodeID)
	}
	connection.sendMu.Lock()
	defer connection.sendMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	current := m.connections[nodeID]
	desired := m.desired[nodeID][operationID]
	supported := connectionSupportsOperation(connection, "operation.cancel")
	if current == connection && supported && desired == nil {
		if m.desired[nodeID] == nil {
			m.desired[nodeID] = make(map[string]*agentv1pb.DesiredOperation)
		}
		desired = &agentv1pb.DesiredOperation{OperationId: operationID, Kind: "operation.cancel", Revision: revision}
		m.desired[nodeID][operationID] = desired
		if revision > m.desiredRevision[nodeID] {
			m.desiredRevision[nodeID] = revision
		}
	}
	m.mu.Unlock()
	if current != connection {
		return fmt.Errorf("agent node %d connection changed during cancellation", nodeID)
	}
	if !supported {
		return fmt.Errorf("agent node %d does not advertise capability %q", nodeID, "operation.cancel")
	}
	if desired == nil || desired.Revision != revision {
		return fmt.Errorf("operation %q is not active at revision %d", operationID, revision)
	}
	return connection.send(&agentv1pb.ControlToAgent{
		RequestId: newAgentControlID("cancel"), NodeId: nodeID, Revision: revision, SentAtUnixMs: time.Now().UnixMilli(),
		Payload: &agentv1pb.ControlToAgent_DesiredOperation{DesiredOperation: &agentv1pb.DesiredOperation{
			OperationId: operationID, Kind: "operation.cancel", Revision: revision,
		}},
	})
}

func (m *AgentControlManager) removePending(key agentOperationKey, waiter chan *agentv1pb.OperationAck) {
	m.mu.Lock()
	if current := m.pending[key]; current == waiter {
		delete(m.pending, key)
	}
	m.mu.Unlock()
}

func (m *AgentControlManager) resolveAck(connection *AgentControlConnection, ack *agentv1pb.OperationAck) error {
	if ack == nil || strings.TrimSpace(ack.OperationId) == "" {
		return status.Error(codes.InvalidArgument, "operation ACK operation_id is required")
	}
	if ack.SessionId != connection.SessionID {
		return status.Error(codes.FailedPrecondition, "operation ACK session_id does not match")
	}
	if ack.Revision == 0 {
		return status.Error(codes.InvalidArgument, "operation ACK revision is required")
	}

	key := agentOperationKey{nodeID: connection.NodeID, operationID: ack.OperationId}
	m.mu.Lock()
	if m.connections[connection.NodeID] != connection {
		m.mu.Unlock()
		return status.Error(codes.Aborted, "operation ACK belongs to a replaced agent session")
	}
	desired := m.desired[connection.NodeID][ack.OperationId]
	if desired == nil {
		m.mu.Unlock()
		return status.Error(codes.FailedPrecondition, "operation ACK does not match a desired operation")
	}
	if desired.Revision != ack.Revision {
		m.mu.Unlock()
		return status.Errorf(codes.FailedPrecondition, "operation ACK revision %d does not match desired revision %d", ack.Revision, desired.Revision)
	}
	waiter := m.pending[key]
	if waiter != nil {
		delete(m.pending, key)
	}
	if !ack.Accepted {
		m.removeDesiredLocked(connection.NodeID, ack.OperationId)
	}
	m.mu.Unlock()
	if waiter != nil {
		waiter <- proto.Clone(ack).(*agentv1pb.OperationAck)
	}
	return nil
}

func (m *AgentControlManager) recordObserved(connection *AgentControlConnection, observed *agentv1pb.ObservedState) error {
	if observed == nil || strings.TrimSpace(observed.OperationId) == "" {
		return status.Error(codes.InvalidArgument, "observed state operation_id is required")
	}
	if observed.SessionId != connection.SessionID {
		return status.Error(codes.FailedPrecondition, "observed state session_id does not match")
	}
	if observed.Revision == 0 {
		return status.Error(codes.InvalidArgument, "observed state revision is required")
	}

	m.mu.Lock()
	if m.connections[connection.NodeID] != connection {
		m.mu.Unlock()
		return status.Error(codes.Aborted, "observed state belongs to a replaced agent session")
	}
	desired := m.desired[connection.NodeID][observed.OperationId]
	if desired == nil {
		m.mu.Unlock()
		return status.Error(codes.FailedPrecondition, "observed state does not match a desired operation")
	}
	if desired.Revision != observed.Revision {
		m.mu.Unlock()
		return status.Errorf(codes.FailedPrecondition, "observed state revision %d does not match desired revision %d", observed.Revision, desired.Revision)
	}

	current := m.observed[connection.NodeID]
	accepted := current == nil || observed.Revision >= current.Revision
	if accepted {
		m.observed[connection.NodeID] = proto.Clone(observed).(*agentv1pb.ObservedState)
	}
	if isTerminalObservedPhase(observed.Phase) {
		m.removeDesiredLocked(connection.NodeID, observed.OperationId)
	}
	var handlers []ObservedStateHandler
	if accepted {
		handlers = append(handlers, m.observedHandlers...)
	}
	m.mu.Unlock()
	connection.touch(observed.Revision)
	for _, handler := range handlers {
		handler(connection.NodeID, proto.Clone(observed).(*agentv1pb.ObservedState))
	}
	return nil
}

func (m *AgentControlManager) removeDesiredLocked(nodeID uint32, operationID string) {
	operations := m.desired[nodeID]
	if operations == nil {
		return
	}
	delete(operations, operationID)
	if len(operations) == 0 {
		delete(m.desired, nodeID)
	}
}

// registerAndReplay registers the session, then writes its HelloAck and the
// retained operations. Registering first means an Agent that has its HelloAck
// is connected: a dispatch or cancellation from then on finds the session and
// waits on sendMu for the replay, instead of failing as "not connected".
func (m *AgentControlManager) registerAndReplay(ctx context.Context, connection *AgentControlConnection, helloAck *agentv1pb.ControlToAgent) error {
	connection.sendMu.Lock()
	defer connection.sendMu.Unlock()

	if err := m.register(ctx, connection); err != nil {
		return err
	}
	if err := connection.send(helloAck); err != nil {
		m.unregister(connection)
		return err
	}
	if err := m.replayDesiredLocked(connection); err != nil {
		m.unregister(connection)
		return err
	}
	return nil
}

func (m *AgentControlManager) replayDesiredLocked(connection *AgentControlConnection) error {
	m.mu.RLock()
	operations := make([]*agentv1pb.DesiredOperation, 0, len(m.desired[connection.NodeID]))
	for _, operation := range m.desired[connection.NodeID] {
		operations = append(operations, proto.Clone(operation).(*agentv1pb.DesiredOperation))
	}
	m.mu.RUnlock()

	sort.Slice(operations, func(i, j int) bool {
		return operations[i].Revision < operations[j].Revision
	})
	for _, operation := range operations {
		if operation.Kind == agentcontrol.OperationKindAgentUpgrade && !connectionSupportsOperation(connection, operation.Kind) {
			// The Agent that reconnected does not take upgrades (a rollback
			// to a release without upgrade.v1): the campaign reads its
			// Hello's version instead, so the operation is dropped.
			m.mu.Lock()
			m.removeDesiredLocked(connection.NodeID, operation.OperationId)
			m.mu.Unlock()
			continue
		}
		replayed, err := rebindKernelDesiredSession(operation, connection.SessionID)
		if err != nil {
			return err
		}
		m.mu.Lock()
		if current := m.desired[connection.NodeID][operation.OperationId]; current != nil {
			current.PayloadJson = append(current.PayloadJson[:0], replayed.PayloadJson...)
		}
		m.mu.Unlock()
		if err := connection.send(&agentv1pb.ControlToAgent{
			RequestId:    newAgentControlID("replay"),
			NodeId:       connection.NodeID,
			Revision:     replayed.Revision,
			SentAtUnixMs: time.Now().UnixMilli(),
			Payload: &agentv1pb.ControlToAgent_DesiredOperation{
				DesiredOperation: replayed,
			},
		}); err != nil {
			return fmt.Errorf("replay desired operation %q: %w", replayed.OperationId, err)
		}
	}
	return nil
}

func isTerminalObservedPhase(phase agentv1pb.ObservedPhase) bool {
	switch phase {
	case agentv1pb.ObservedPhase_OBSERVED_PHASE_SUCCEEDED,
		agentv1pb.ObservedPhase_OBSERVED_PHASE_FAILED,
		agentv1pb.ObservedPhase_OBSERVED_PHASE_SUPERSEDED:
		return true
	default:
		return false
	}
}

var (
	agentControlManager        = NewAgentControlManager()
	forwardAgentControlManager = NewAgentControlManager()
)

func GetAgentControlManager() *AgentControlManager {
	return agentControlManager
}

// GetForwardAgentControlManager returns the streams of forward-node agents.
// Forward and proxy node ids overlap, so they have managers of their own.
func GetForwardAgentControlManager() *AgentControlManager {
	return forwardAgentControlManager
}

// AgentControlGRPCServer implements the Agent-first control stream.
type AgentControlGRPCServer struct {
	agentv1pb.UnimplementedAgentControlServiceServer
	manager                  *AgentControlManager
	forwardManager           *AgentControlManager
	auth                     *AgentAuthenticator
	nodeService              *service.NodeService
	reports                  *agentReportSinks
	heartbeatIntervalSeconds uint32
	// liveness keeps the touches of a node's liveness from reaching the
	// database more than once per AgentLivenessWriteInterval.
	liveness *livenessThrottle
}

func NewAgentControlGRPCServer(manager *AgentControlManager) *AgentControlGRPCServer {
	if manager == nil {
		manager = GetAgentControlManager()
	}
	server := &AgentControlGRPCServer{
		manager:                  manager,
		forwardManager:           GetForwardAgentControlManager(),
		nodeService:              service.NewNodeService(),
		reports:                  newAgentReportSinks(),
		heartbeatIntervalSeconds: defaultAgentHeartbeatIntervalSeconds,
		liveness:                 newLivenessThrottle(AgentLivenessWriteInterval),
	}
	followForwardStates(server.manager, server.forwardManager)
	followNetworkPlans(server.manager, server.forwardManager)
	followApprovals(server.manager, server.forwardManager)
	followTemporaryProxies(server.manager)
	followMesh(server.manager, server.forwardManager)
	return server
}

// WithAuthenticator sets how agents authenticate: by client certificate
// and, unless agent_control.mtls is required, by node API key. Without it
// only node API keys authenticate.
func (s *AgentControlGRPCServer) WithAuthenticator(auth *AgentAuthenticator) *AgentControlGRPCServer {
	s.auth = auth
	return s
}

// touchNode records an agent's liveness in the table that owns its node, at
// most once per AgentLivenessWriteInterval: a heartbeat or a report inside
// the interval of the last write changes nothing in the database.
func (s *AgentControlGRPCServer) touchNode(node agentcontrol.AgentNode) error {
	if !s.liveness.due(node) {
		return nil
	}
	return s.writeLiveness(node)
}

// touchNodeNow writes an agent's liveness whatever was written before: its
// stream just started.
func (s *AgentControlGRPCServer) touchNodeNow(node agentcontrol.AgentNode) error {
	s.liveness.written(node)
	return s.writeLiveness(node)
}

func (s *AgentControlGRPCServer) writeLiveness(node agentcontrol.AgentNode) error {
	err := s.persistLiveness(node)
	if err != nil {
		// The next touch writes again instead of waiting out the interval.
		s.liveness.forget(node)
	}
	return err
}

func (s *AgentControlGRPCServer) persistLiveness(node agentcontrol.AgentNode) error {
	if node.Kind == agentcontrol.NodeKindForward {
		return databaseForAgentChecks().Model(&model.ForwardNode{}).Where("id = ?", node.ID).Updates(map[string]any{
			"status": model.ForwardNodeStatusOnline, "last_check": time.Now(),
		}).Error
	}
	return s.nodeService.UpdateLastCheckAt(uint(node.ID))
}

// ControlStream serves one agent's control stream. The stream's node comes
// from the client certificate (proxy or forward node) or from the legacy
// node API key (proxy nodes); every envelope's node_id must name it. A
// refusal ends the stream with its error code in the x-anix-error-code
// trailer (agent_refusals.go).
func (s *AgentControlGRPCServer) ControlStream(stream agentv1pb.AgentControlService_ControlStreamServer) error {
	err := s.controlStream(stream)
	setRefusalTrailer(err, stream.SetTrailer)
	return err
}

// agentStreamRecheck is how often an open stream's certificate is checked
// again (tests shorten it).
var agentStreamRecheck = 30 * time.Second

type receivedAgentMessage struct {
	message *agentv1pb.AgentToControl
	err     error
}

// receiveAgentMessages receives the stream's messages in the background,
// so that the stream's loop also serves its timers. It stops after the
// first error, or when the stream's context ends with the handler.
func receiveAgentMessages(stream agentv1pb.AgentControlService_ControlStreamServer) <-chan receivedAgentMessage {
	messages := make(chan receivedAgentMessage, 1)
	go func() {
		for {
			message, err := stream.Recv()
			select {
			case messages <- receivedAgentMessage{message, err}:
			case <-stream.Context().Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()
	return messages
}

// wrongNode refuses an envelope whose node_id is not the stream's node
// (agent_cert_wrong_node: the certificate named another node).
func wrongNode(_ agentPrincipal, message string) error {
	return refuseAgent(agentcontrol.ErrorCodeCertWrongNode, codes.PermissionDenied, message)
}

func (s *AgentControlGRPCServer) controlStream(stream agentv1pb.AgentControlService_ControlStreamServer) error {
	principal, err := s.auth.authenticateControlStream(stream)
	if err != nil {
		return err
	}
	agentNode := principal.Node
	nodeID := agentNode.ID
	manager := s.manager
	if agentNode.Kind == agentcontrol.NodeKindForward {
		manager = s.forwardManager
	}

	first, err := stream.Recv()
	if err != nil {
		return err
	}
	hello := first.GetHello()
	if hello == nil {
		return status.Error(codes.FailedPrecondition, "hello must be the first control message")
	}
	if first.NodeId != nodeID {
		return wrongNode(principal, "hello node_id does not match authenticated node")
	}
	if strings.TrimSpace(first.RequestId) == "" {
		return status.Error(codes.InvalidArgument, "hello request_id is required")
	}
	if hello.Protocol != AgentProtocolVersion {
		return status.Errorf(codes.FailedPrecondition, "unsupported agent protocol %q", hello.Protocol)
	}
	if strings.TrimSpace(hello.InstanceId) == "" {
		return status.Error(codes.InvalidArgument, "hello instance_id is required")
	}
	if strings.TrimSpace(hello.AgentVersion) == "" {
		return status.Error(codes.InvalidArgument, "hello agent_version is required")
	}
	if err := agentcontrol.ValidateCapabilities(hello.Capabilities); err != nil {
		return status.Error(codes.InvalidArgument, err.Error())
	}

	// The Hello revision is the revision the Agent last applied. After a
	// Control restart it can be above the durable cursor; raise the cursor
	// so the next allocated revision is newer than anything the Agent has
	// seen. A session that cannot record it would refuse or strand the
	// node's next operations, so it is refused and the Agent reconnects.
	if err := manager.raiseStoredRevision(stream.Context(), nodeID, first.Revision); err != nil {
		return status.Errorf(codes.Unavailable, "record agent revision: %v", err)
	}
	now := time.Now()
	desiredRevision := manager.reconcileDesiredRevision(nodeID, first.Revision)
	connection := &AgentControlConnection{
		NodeID:           nodeID,
		SessionID:        newAgentControlID("session"),
		AgentVersion:     hello.AgentVersion,
		KernelVersion:    agentcontrol.HelloKernelVersion(hello.GetLabels()),
		ProtocolRevision: agentcontrol.HelloProtocolRevision(hello.GetLabels()),
		KernelMinVersion: agentcontrol.HelloKernelMinVersion(hello.GetLabels()),
		InstanceID:       hello.InstanceId,
		Capabilities:     cloneCapabilities(hello.Capabilities),
		ConnectedAt:      now,
		LastSeen:         now,
		DesiredRev:       desiredRevision,
		ObservedRev:      first.Revision,
		Identity:         principal.SPIFFEID,
		principal:        principal,
		manager:          manager,
		stream:           stream,
		awaitHelloAck:    true,
	}
	// The writer stops with the handler (both defers: whichever path returns).
	defer connection.writer().end(errAgentSessionEnded)
	connection.ServerCapabilities = s.sessionCapabilities(principal, hello.Capabilities)
	// An Agent outside the protocol revisions this Control serves still
	// connects (an upgrade campaign reaches it on this stream); the node
	// inventory shows the judgement, and the log says so once per session.
	if compatibility := agentcontrol.CheckCompatibility(agentcontrol.CompatibilityInput{
		MinRevision: MinAgentProtocolRevision, MaxRevision: AgentProtocolRevision,
		AgentVersion: hello.AgentVersion, AgentRevision: connection.ProtocolRevision,
		KernelVersion: connection.KernelVersion, KernelMinVersion: connection.KernelMinVersion,
	}); compatibility.Status != agentcontrol.CompatibilityOK {
		for _, problem := range compatibility.Problems {
			slog.Warn("agent version compatibility", "component", "agent-control", "node", agentNode.String(),
				"agent_version", hello.AgentVersion, "code", problem.Code, "severity", problem.Severity, "problem", problem.Message)
		}
	}
	connection.Diagnostics = agentcontrol.HasCapabilityVersion(hello.Capabilities, agentcontrol.CapabilityDiag, agentcontrol.CapabilityVersionV1)
	connection.configNegotiated = agentcontrol.Negotiated(hello.Capabilities, connection.ServerCapabilities, agentcontrol.CapabilityConfig)
	if connection.configNegotiated {
		connection.configRevision = hello.GetConfigRevision()
	}
	connection.forwardNegotiated = agentcontrol.Negotiated(hello.Capabilities, connection.ServerCapabilities, agentcontrol.CapabilityForward)
	connection.networkNegotiated = agentcontrol.Negotiated(hello.Capabilities, connection.ServerCapabilities, agentcontrol.CapabilityNetwork)
	connection.meshNegotiated = agentcontrol.Negotiated(hello.Capabilities, connection.ServerCapabilities, agentcontrol.CapabilityMesh)

	// The revision decides, among others, whether the node's subscriptions
	// carry the users' stored Shadowsocks 2022 keys.
	sighting := principal.sighting(hello.AgentVersion)
	sighting.ProtocolRevision = agentcontrol.HelloProtocolRevision(hello.GetLabels())
	agenttransport.Seen(stream.Context(), sighting)
	if err := s.touchNodeNow(agentNode); err != nil {
		slog.Warn("failed to persist agent hello heartbeat", "component", "agent-control", "node", agentNode.String(), "error", err)
	}
	// The node's forwarding capabilities and configuration format, before
	// the session starts and the Hello reconcile builds its configuration.
	s.recordForwardHello(stream.Context(), connection, agentNode, hello)
	s.recordNetworkHello(stream.Context(), connection, agentNode, hello)

	helloAck := &agentv1pb.ControlToAgent{
		RequestId:    first.RequestId,
		NodeId:       nodeID,
		Revision:     desiredRevision,
		SentAtUnixMs: time.Now().UnixMilli(),
		Payload: &agentv1pb.ControlToAgent_HelloAck{
			HelloAck: &agentv1pb.HelloAck{
				SessionId:                connection.SessionID,
				ServerTimeUnixMs:         time.Now().UnixMilli(),
				HeartbeatIntervalSeconds: s.heartbeatInterval(agentNode, connection.forwardNegotiated),
				DesiredRevision:          desiredRevision,
				ServerCapabilities:       cloneCapabilities(connection.ServerCapabilities),
			},
		},
	}
	if err := manager.registerAndReplay(stream.Context(), connection, helloAck); err != nil {
		return err
	}
	defer manager.unregister(connection)
	// The data plane, per negotiated capability (PROTOCOL.md, "Data plane").
	// Each sender stops before the connection is unregistered.
	if connection.configNegotiated {
		// Hello reconcile: the desired configuration, unless the agent
		// reported its revision and the kernel recorded it as applied.
		if err := pushDesiredConfig(stream.Context(), connection, agentNode, configTriggerHello); err != nil {
			return err
		}
		stopConfigRefresh := s.startConfigRefresh(stream.Context(), connection, agentNode)
		defer stopConfigRefresh()
	}
	if agentcontrol.Negotiated(hello.Capabilities, connection.ServerCapabilities, agentcontrol.CapabilityUsers) {
		stopUserDeltas := s.startUserDeltas(stream.Context(), connection, agentNode, hello.UsersCursor)
		defer stopUserDeltas()
	}
	if agentcontrol.Negotiated(hello.Capabilities, connection.ServerCapabilities, agentcontrol.CapabilityAlive) {
		stopAliveList := s.startAliveList(stream.Context(), connection)
		defer stopAliveList()
	}

	// The server checks the session itself, whatever the agent sends: the
	// certificate every agentStreamRecheck (a revoked or expired one ends
	// the stream within a minute, revocation answers being cached 30 s),
	// and the agent's liveness (nothing received for three heartbeat
	// intervals ends it).
	messages := receiveAgentMessages(stream)
	// Ending the writer first releases senders waiting on a stuck write, so
	// the stops above do not wait for them.
	defer connection.writer().end(errAgentSessionEnded)
	recheck := time.NewTicker(agentStreamRecheck)
	defer recheck.Stop()
	idleLimit := 3 * time.Duration(s.heartbeatInterval(agentNode, connection.forwardNegotiated)) * time.Second
	idle := time.NewTimer(idleLimit)
	defer idle.Stop()
	verified := time.Now()
	for {
		var message *agentv1pb.AgentToControl
		select {
		case received := <-messages:
			if received.err == io.EOF {
				return nil
			}
			if received.err != nil {
				return received.err
			}
			message = received.message
			idle.Reset(idleLimit)
		case <-recheck.C:
			if err := s.auth.recheck(stream.Context(), principal, &verified); err != nil {
				return err
			}
			continue
		case <-idle.C:
			return status.Errorf(codes.DeadlineExceeded, "agent sent nothing for %s", idleLimit)
		case <-stream.Context().Done():
			return stream.Context().Err()
		case <-connection.writer().ended:
			return connection.writer().err
		}
		if !manager.isCurrent(connection) {
			return status.Error(codes.Aborted, "agent stream replaced by a newer session")
		}
		if message.NodeId != nodeID {
			return wrongNode(principal, "message node_id does not match authenticated node")
		}
		if strings.TrimSpace(message.RequestId) == "" {
			return status.Error(codes.InvalidArgument, "control message request_id is required")
		}
		connection.touch(message.Revision)

		switch payload := message.Payload.(type) {
		case *agentv1pb.AgentToControl_Heartbeat:
			if payload.Heartbeat == nil {
				return status.Error(codes.InvalidArgument, "heartbeat payload is required")
			}
			if payload.Heartbeat.SessionId != connection.SessionID {
				return status.Error(codes.FailedPrecondition, "heartbeat session_id does not match")
			}
			// The certificate is checked again at each heartbeat as well.
			if err := s.auth.recheck(stream.Context(), principal, &verified); err != nil {
				return err
			}
			connection.touch(payload.Heartbeat.ObservedRevision)
			connection.recordAgentMetrics(payload.Heartbeat.Metrics, time.Now())
			// Throttled by the recorder: at most one write a minute. The
			// liveness of the node is throttled the same way (touchNode).
			agenttransport.Seen(stream.Context(), principal.sighting(hello.AgentVersion))
			if err := s.touchNode(agentNode); err != nil {
				slog.Warn("failed to persist agent heartbeat", "component", "agent-control", "node", agentNode.String(), "error", err)
			}
			// Plugin telemetry and observations belong to proxy nodes
			// (v5_node); forward-node counters join with A5.
			if agentNode.Kind == agentcontrol.NodeKindProxy {
				s.recordHeartbeatPluginState(nodeID, payload.Heartbeat)
				// Connections the exit refused to mainland-China
				// destinations since the previous heartbeat.
				if blocked := payload.Heartbeat.Metrics[exitpolicy.MetricMainlandBlocked]; blocked >= 1 {
					if err := exitpolicy.RecordBlocked(databaseForAgentChecks(), uint(nodeID), int64(blocked), time.Now()); err != nil {
						slog.Warn("failed to record refused mainland destinations", "component", "agent-control", "node", agentNode.String(), "error", err)
					}
				}
			}
			if err := connection.send(&agentv1pb.ControlToAgent{
				RequestId:    message.RequestId,
				NodeId:       nodeID,
				Revision:     manager.DesiredRevision(nodeID),
				SentAtUnixMs: time.Now().UnixMilli(),
				Payload: &agentv1pb.ControlToAgent_HeartbeatAck{
					HeartbeatAck: &agentv1pb.HeartbeatAck{
						SessionId:        connection.SessionID,
						ServerTimeUnixMs: time.Now().UnixMilli(),
						DesiredRevision:  manager.DesiredRevision(nodeID),
					},
				},
			}); err != nil {
				return err
			}
		case *agentv1pb.AgentToControl_OperationAck:
			if payload.OperationAck == nil || payload.OperationAck.Revision != message.Revision {
				return status.Error(codes.InvalidArgument, "operation ACK envelope revision does not match payload")
			}
			if err := manager.resolveAck(connection, payload.OperationAck); err != nil {
				return err
			}
		case *agentv1pb.AgentToControl_ObservedState:
			if payload.ObservedState == nil || payload.ObservedState.Revision != message.Revision {
				return status.Error(codes.InvalidArgument, "observed state envelope revision does not match payload")
			}
			if err := manager.recordObserved(connection, payload.ObservedState); err != nil {
				return err
			}
		case *agentv1pb.AgentToControl_Hello:
			return status.Error(codes.InvalidArgument, "hello may only be sent once")
		case *agentv1pb.AgentToControl_ConfigStatus:
			if err := s.handleConfigStatus(stream.Context(), manager, connection, agentNode, payload.ConfigStatus); err != nil {
				return err
			}
		case *agentv1pb.AgentToControl_Traffic, *agentv1pb.AgentToControl_Logs, *agentv1pb.AgentToControl_Status, *agentv1pb.AgentToControl_Destinations:
			if err := s.handleReport(manager, connection, agentNode, message); err != nil {
				return err
			}
		case *agentv1pb.AgentToControl_PackageReport:
			if err := s.handlePackageReport(connection, agentNode, payload.PackageReport); err != nil {
				return err
			}
		case *agentv1pb.AgentToControl_MaintenanceEvents:
			if err := s.handleMaintenanceEvents(manager, connection, agentNode, message); err != nil {
				return err
			}
		default:
			return status.Error(codes.InvalidArgument, "control message payload is required")
		}
	}
}

// recordHeartbeatPluginState persists the plugin telemetry and runtime
// observations a proxy node's heartbeat carries.
func (s *AgentControlGRPCServer) recordHeartbeatPluginState(nodeID uint32, heartbeat *agentv1pb.Heartbeat) {
	if len(heartbeat.Metrics) > 0 {
		if accepted, err := s.nodeService.RecordPluginTelemetry(uint(nodeID), heartbeat.Metrics, time.Now()); err != nil {
			slog.Warn("failed to persist agent plugin telemetry", "component", "agent-control", "node_id", nodeID, "accepted_metrics", accepted, "error", err)
		}
	}
	if len(heartbeat.PluginObservations) > 0 {
		snapshots, snapshotErr := kernelPluginObservedSnapshots(heartbeat.PluginObservations)
		if snapshotErr != nil {
			slog.Warn("ignored malformed agent plugin observations", "component", "agent-control", "node_id", nodeID, "error", snapshotErr)
		}
		if len(snapshots) > 0 {
			s.recordHeartbeatPluginObservations(uint(nodeID), snapshots, time.Now())
		}
	}
}

const (
	maxAgentHeartbeatPluginObservations = 32
	maxAgentHeartbeatRuleCounters       = 1024
)

func kernelPluginObservedSnapshots(observations []*agentv1pb.PluginObservedState) ([]service.NodePluginObservedSnapshot, error) {
	if len(observations) > maxAgentHeartbeatPluginObservations {
		return nil, fmt.Errorf("plugin observations exceed %d entries", maxAgentHeartbeatPluginObservations)
	}
	snapshots := make([]service.NodePluginObservedSnapshot, 0, len(observations))
	var result error
	for index, observation := range observations {
		snapshot, err := kernelPluginObservedSnapshot(observation)
		if err != nil {
			result = errors.Join(result, fmt.Errorf("plugin observation at index %d: %w", index, err))
			continue
		}
		snapshots = append(snapshots, snapshot)
	}
	return snapshots, result
}

func kernelPluginObservedSnapshot(observation *agentv1pb.PluginObservedState) (service.NodePluginObservedSnapshot, error) {
	if observation == nil {
		return service.NodePluginObservedSnapshot{}, errors.New("plugin observation is nil")
	}
	if len(observation.RuleCounters) > maxAgentHeartbeatRuleCounters {
		return service.NodePluginObservedSnapshot{}, fmt.Errorf("plugin observation %q counters exceed %d entries", observation.PluginId, maxAgentHeartbeatRuleCounters)
	}
	counters := make([]service.NodePluginRuleCounter, 0, len(observation.RuleCounters))
	for _, counter := range observation.RuleCounters {
		if counter == nil {
			return service.NodePluginObservedSnapshot{}, fmt.Errorf("plugin observation %q contains a nil counter", observation.PluginId)
		}
		counters = append(counters, service.NodePluginRuleCounter{
			RuleID: counter.RuleId, Packets: counter.Packets, Bytes: counter.Bytes,
		})
	}
	return service.NodePluginObservedSnapshot{
		PluginID: observation.PluginId, Version: observation.Version,
		DesiredRevision: observation.DesiredRevision, ObservedRevision: observation.ObservedRevision,
		ConfigHash: observation.ConfigHash, Health: observation.Health,
		RulesetSHA256: observation.RulesetSha256, ObservedAt: time.UnixMilli(observation.ObservedAtUnixMs),
		RuleCounters: counters,
	}, nil
}

// recordHeartbeatPluginObservations makes each runtime observation an
// independent authorization and persistence attempt. A malformed or
// unauthorized record must not consume a plugin ID and prevent a later valid
// observation in the same bounded heartbeat from being stored.
func (s *AgentControlGRPCServer) recordHeartbeatPluginObservations(nodeID uint, snapshots []service.NodePluginObservedSnapshot, receivedAt time.Time) {
	acceptedPluginIDs := make(map[string]struct{}, len(snapshots))
	for _, snapshot := range snapshots {
		pluginID := strings.TrimSpace(snapshot.PluginID)
		if _, duplicate := acceptedPluginIDs[pluginID]; duplicate {
			slog.Warn("ignored duplicate accepted agent plugin observation", "component", "agent-control", "node_id", nodeID, "plugin_id", pluginID)
			continue
		}
		accepted, err := s.nodeService.RecordNodePluginObservedStates(nodeID, []service.NodePluginObservedSnapshot{snapshot}, receivedAt)
		if accepted > 0 {
			acceptedPluginIDs[pluginID] = struct{}{}
		}
		if err != nil {
			slog.Warn("failed to persist agent plugin observation", "component", "agent-control", "node_id", nodeID, "plugin_id", pluginID, "accepted_observations", accepted, "error", err)
		}
	}
}

// serverCapabilities lists the data-plane features this Control serves to
// node, HelloAck.server_capabilities (PROTOCOL.md, "Data plane"), given the
// Agent's Hello capabilities. Each feature appends its capability here,
// and only when the Agent's Hello lists it at v1: the list is the
// intersection of what the Agent implements and what Control serves the
// node, so it is the session's negotiated set (agentcontrol.Negotiated).
func (s *AgentControlGRPCServer) serverCapabilities(node agentcontrol.AgentNode, agent []*agentv1pb.Capability) []*agentv1pb.Capability {
	var capabilities []*agentv1pb.Capability
	if s.servesConfig(node, agent) {
		capabilities = append(capabilities, &agentv1pb.Capability{Name: agentcontrol.CapabilityConfig, Version: agentcontrol.CapabilityVersionV1})
	}
	if s.servesUserDeltas(node, agent) {
		capabilities = append(capabilities, &agentv1pb.Capability{Name: agentcontrol.CapabilityUsers, Version: agentcontrol.CapabilityVersionV1})
	}
	if s.servesReports(node, agent) {
		capabilities = append(capabilities, reportsServerCapability(agent))
	}
	if s.servesPackageReports(node, agent) {
		capabilities = append(capabilities, &agentv1pb.Capability{Name: agentcontrol.CapabilityPackageReports, Version: agentcontrol.CapabilityVersionV1})
	}
	if s.servesForward(node, agent) {
		capabilities = append(capabilities, &agentv1pb.Capability{Name: agentcontrol.CapabilityForward, Version: agentcontrol.CapabilityVersionV1})
	}
	if s.servesNetwork(node, agent) {
		capabilities = append(capabilities, &agentv1pb.Capability{Name: agentcontrol.CapabilityNetwork, Version: agentcontrol.CapabilityVersionV1})
	}
	if servesMesh(node, agent) {
		capabilities = append(capabilities, &agentv1pb.Capability{Name: agentcontrol.CapabilityMesh, Version: agentcontrol.CapabilityVersionV1})
	}
	if s.servesMaintenance(node, agent) {
		capabilities = append(capabilities, &agentv1pb.Capability{Name: agentcontrol.CapabilityMaintenance, Version: agentcontrol.CapabilityVersionV1})
	}
	if s.servesAlive(node, agent) {
		capabilities = append(capabilities, &agentv1pb.Capability{Name: agentcontrol.CapabilityAlive, Version: agentcontrol.CapabilityVersionV1})
	}
	if servesDestinations(node, agent) {
		capabilities = append(capabilities, &agentv1pb.Capability{Name: agentcontrol.CapabilityDestinations, Version: agentcontrol.CapabilityVersionV1})
	}
	if servesUpgrade(node, agent) {
		capabilities = append(capabilities, &agentv1pb.Capability{Name: agentcontrol.CapabilityUpgrade, Version: agentcontrol.CapabilityVersionV1})
	}
	return capabilities
}

// servesUpgrade reports whether the session is offered upgrade.v1 (Agent
// upgrades, PROTOCOL.md): proxy and forward nodes whose Hello lists it.
// Control then may send agent.upgrade operations (internal/agentupgrade).
func servesUpgrade(node agentcontrol.AgentNode, agent []*agentv1pb.Capability) bool {
	return (node.Kind == agentcontrol.NodeKindProxy || node.Kind == agentcontrol.NodeKindForward) &&
		agentcontrol.HasCapabilityVersion(agent, agentcontrol.CapabilityUpgrade, agentcontrol.CapabilityVersionV1)
}

// meshLegacyForwardingEnabled reports the administrator's switch
// mesh.legacy_forwarding (default off). Every delivery of migration
// forwarding grants requires the capability negotiated on the session, and
// the capability is answered only while this is true. A variable for tests.
var meshLegacyForwardingEnabled = func() bool {
	current := config.Get()
	return current != nil && current.Mesh.LegacyForwarding
}

// sessionCapabilities is HelloAck.server_capabilities of a session:
// serverCapabilities and the capabilities specific to the authenticated
// session (artifacts, release downloads, and mesh migration forwarding).
func (s *AgentControlGRPCServer) sessionCapabilities(principal agentPrincipal, agent []*agentv1pb.Capability) []*agentv1pb.Capability {
	capabilities := s.serverCapabilities(principal.Node, agent)
	if meshLegacyForwardingEnabled() &&
		agentcontrol.HasCapabilityVersion(agent, agentcontrol.CapabilityMeshLegacyForwarding, agentcontrol.CapabilityVersionV1) &&
		agentcontrol.Negotiated(agent, capabilities, agentcontrol.CapabilityConfig) &&
		agentcontrol.Negotiated(agent, capabilities, agentcontrol.CapabilityMesh) &&
		agentcontrol.Negotiated(agent, capabilities, agentcontrol.CapabilityPackageReports) {
		capabilities = append(capabilities, &agentv1pb.Capability{Name: agentcontrol.CapabilityMeshLegacyForwarding, Version: agentcontrol.CapabilityVersionV1})
	}
	if servesMeshNative(principal.Node, agent) {
		capabilities = append(capabilities, &agentv1pb.Capability{Name: agentcontrol.CapabilityMeshNative, Version: agentcontrol.CapabilityVersionV1})
	}
	if servesArtifacts(principal, agent) {
		capabilities = append(capabilities, &agentv1pb.Capability{Name: agentcontrol.CapabilityArtifacts, Version: agentcontrol.CapabilityVersionV1})
	}
	if servesReleases(principal, agent) {
		capabilities = append(capabilities, &agentv1pb.Capability{Name: agentcontrol.CapabilityReleases, Version: agentcontrol.CapabilityVersionV1})
	}
	return capabilities
}

// unnegotiatedPayload rejects a data-plane payload (PROTOCOL.md, "Data
// plane"). An Agent sends one only when HelloAck.server_capabilities lists its
// capability, and this server did not list it on the session. The answer is
// InvalidArgument, ending the stream, as from a Control built before these
// payloads existed: there they arrive as an unknown payload ("control
// message payload is required"). The trailer names
// agent_capability_not_negotiated.
func unnegotiatedPayload(payload, capability string) error {
	return refuseAgent(agentcontrol.ErrorCodeCapabilityNotNegotiated, codes.InvalidArgument,
		fmt.Sprintf("control message payload %s requires the %s.%s server capability, which this server does not advertise",
			payload, capability, agentcontrol.CapabilityVersionV1))
}

func cloneCapabilities(capabilities []*agentv1pb.Capability) []*agentv1pb.Capability {
	cloned := make([]*agentv1pb.Capability, 0, len(capabilities))
	for _, capability := range capabilities {
		if capability != nil {
			cloned = append(cloned, proto.Clone(capability).(*agentv1pb.Capability))
		}
	}
	return cloned
}

// capabilityVersions writes capabilities as name.version, as PROTOCOL.md
// does (reports.v1).
func capabilityVersions(capabilities []*agentv1pb.Capability) []string {
	names := make([]string, 0, len(capabilities))
	for _, capability := range capabilities {
		if capability != nil && capability.Name != "" {
			names = append(names, capability.Name+"."+capability.Version)
		}
	}
	return names
}

// connectionSupportsOperation reports whether the session takes an
// operation of kind: the Agent's Hello lists the kind as a capability, but
// agent.upgrade needs upgrade.v1 negotiated (both the Hello and the
// HelloAck list it).
func connectionSupportsOperation(connection *AgentControlConnection, kind string) bool {
	if kind == agentcontrol.OperationKindAgentUpgrade {
		return agentcontrol.Negotiated(connection.Capabilities, connection.ServerCapabilities, agentcontrol.CapabilityUpgrade)
	}
	return agentcontrol.HasCapability(connection.Capabilities, kind)
}

func newAgentControlID(prefix string) string {
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		return fmt.Sprintf("%s-%d", prefix, time.Now().UnixNano())
	}
	return prefix + "-" + hex.EncodeToString(random)
}
