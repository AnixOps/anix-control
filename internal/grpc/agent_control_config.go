package grpc

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	agentcontrol "github.com/AnixOps/anix-control/sdk/agentcontrol"
	agentv1pb "github.com/AnixOps/anix-control/sdk/api/agent/v1"
	"github.com/AnixOps/anix-control/v5/internal/agentstreams"
	"github.com/AnixOps/anix-control/v5/internal/kernelnodeops"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/AnixOps/anix-control/v5/internal/nodegroup"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gorm.io/gorm"
)

// Configuration push on the Agent Control stream (A2-3; PROTOCOL.md,
// "Data plane"). When an agent's Hello lists config.v1, the HelloAck lists
// it back, for proxy and forward nodes, and the kernel sends the node's
// stored desired configuration (v4_kernel_node_desired_config) as a
// ConfigSnapshot:
//
//   - after the HelloAck, when Hello.config_revision differs from the
//     desired revision (0, older, or from another database), with the
//     desired configuration rebuilt from the node's rows first;
//   - when node.sync stores or forces a configuration
//     (kernelnodeops.SyncNode, through AgentStreams.PushConfig), in place
//     of node.reload;
//   - every minute (defaultConfigRefreshInterval), when a rebuild from the node's rows
//     moved the desired revision: the kernel writes that change what a node
//     runs reach the agent as the legacy pull would read them.
//
// The agent answers ConfigStatus, which the kernel records in
// v4_kernel_node_config_status (kernelnodeops.RecordConfigStatus) and
// hands to the node.sync waiting for it. A session is never sent a
// revision older than one it was already sent.

// defaultConfigRefreshInterval is how often a config.v1 session's desired
// configuration is rebuilt: as often as an agent pulls on the legacy
// transports (pull_interval).
const defaultConfigRefreshInterval = time.Minute

// configRefreshNanos holds the refresh interval; tests lower it
// (setConfigRefreshInterval) while sessions run.
var configRefreshNanos = func() *atomic.Int64 {
	nanos := &atomic.Int64{}
	nanos.Store(int64(defaultConfigRefreshInterval))
	return nanos
}()

func setConfigRefreshInterval(interval time.Duration) { configRefreshNanos.Store(int64(interval)) }

func configRefreshInterval() time.Duration { return time.Duration(configRefreshNanos.Load()) }

// Why a snapshot was sent: the label of anixops_agent_config_snapshots_sent_total.
const (
	configTriggerHello   = "hello"
	configTriggerSync    = "sync"
	configTriggerRefresh = "refresh"
	// configTriggerForward: a plan moved the node's forwarding generation
	// (agent_control_forward.go).
	configTriggerForward = "forward"
	// configTriggerNetwork: a write moved the device's network plan
	// generation (agent_control_network.go).
	configTriggerNetwork = "network"
	// configTriggerApproval: an administrator approved a node that was
	// pending approval (nodegroup.OnApproval).
	configTriggerApproval = "approval"
)

// configStatusTimeout bounds the recording of a ConfigStatus that outlives
// its stream.
const configStatusTimeout = 10 * time.Second

// configStatusUnrecorded labels a ConfigStatus the kernel could not record.
const configStatusUnrecorded = "unrecorded"

// servesConfig tells whether the HelloAck advertises config.v1: when the
// agent lists it, for a proxy or a forward node, both of which have a
// desired configuration.
func (s *AgentControlGRPCServer) servesConfig(node agentcontrol.AgentNode, agent []*agentv1pb.Capability) bool {
	return (node.Kind == agentcontrol.NodeKindProxy || node.Kind == agentcontrol.NodeKindForward) &&
		agentcontrol.HasCapabilityVersion(agent, agentcontrol.CapabilityConfig, agentcontrol.CapabilityVersionV1)
}

// sendConfig sends snapshot on the session unless the session was sent a
// newer revision, or, without force, the agent already has this revision
// (it reported it in Hello, or was sent it). It reports whether it sent.
func (c *AgentControlConnection) sendConfig(snapshot *agentv1pb.ConfigSnapshot, force bool, trigger string) (bool, error) {
	return c.sendConfigSnapshot(snapshot, force, trigger, nil)
}

func (c *AgentControlConnection) sendMeshForwardingConfig(ctx context.Context, manager *AgentControlManager, node agentcontrol.AgentNode, sessionID string,
	snapshot *agentv1pb.ConfigSnapshot, force bool, trigger string, acquireSource func(context.Context) (func(), error),
) (bool, error) {
	current := func() bool {
		return manager != nil && sessionID != "" && c.SessionID == sessionID && c.NodeID == node.ID &&
			c.principal.Node == node && c.principal.Serial != "" && c.principal.SPIFFEID != "" &&
			time.Now().Before(c.principal.NotAfter) && c.configNegotiated &&
			agentcontrol.Negotiated(c.Capabilities, c.ServerCapabilities, agentcontrol.CapabilityMeshLegacyForwarding) &&
			manager.isCurrent(c)
	}
	if acquireSource == nil || !current() {
		return false, errMeshForwardingConfigRejected
	}
	return c.sendConfigSnapshot(snapshot, force, trigger, &meshForwardingWrite{
		ctx:         ctx,
		lockCurrent: func() func() { return manager.lockMeshDispatch(c) },
		acquire: func(ctx context.Context) (func(), error) {
			if !current() {
				return nil, errMeshForwardingConfigRejected
			}
			return acquireSource(ctx)
		},
	})
}

func (c *AgentControlConnection) sendConfigSnapshot(snapshot *agentv1pb.ConfigSnapshot, force bool, trigger string, mesh *meshForwardingWrite) (bool, error) {
	c.configMu.Lock()
	defer c.configMu.Unlock()
	revision := snapshot.GetConfigRevision()
	if revision < c.configSentMax || (!force && revision == c.configRevision) {
		if hasMeshForwardingGrant(snapshot) != (mesh != nil) {
			return false, errMeshForwardingConfigRejected
		}
		return false, nil
	}
	if err := c.writer().enqueue(&agentv1pb.ControlToAgent{
		RequestId:    newAgentControlID("config"),
		NodeId:       c.NodeID,
		SentAtUnixMs: time.Now().UnixMilli(),
		Payload:      &agentv1pb.ControlToAgent_Config{Config: snapshot},
	}, mesh); err != nil {
		return false, fmt.Errorf("send config snapshot: %w", err)
	}
	c.configRevision, c.configSentMax = revision, revision
	agentConfigMetrics.sent(trigger)
	return true, nil
}

// pushDesiredConfig rebuilds the node's desired configuration from its rows
// (stored when it changed) and sends it unless the agent has it. A database
// error is logged and nothing is sent; only a send error is returned.
//
// At the Hello (configTriggerHello) a snapshot the agent says it already runs
// is sent again when the kernel never recorded it as applied: the agent's
// ConfigStatus can be lost with the session that carried it (a session the
// data plane ends right after applying), and nothing else would ever ask the
// agent to report that revision again. The agent answers an unchanged
// snapshot without a reload, with the status the kernel is missing.
//
// A node pending approval is sent nothing (approvalPending): approving it
// pushes the configuration (followApprovals).
func pushDesiredConfig(ctx context.Context, connection *AgentControlConnection, node agentcontrol.AgentNode, trigger string) error {
	if connection.manager != nil && !connection.manager.isCurrent(connection) {
		return nil
	}
	if approvalPending(ctx, node) {
		return nil
	}
	db := databaseForAgentChecks()
	session := connection.meshForwardingSession()
	row, _, err := kernelnodeops.RefreshDesiredConfigForStream(ctx, db, node, time.Now(), session)
	if err != nil {
		if ctx.Err() == nil {
			slog.Warn("agent config: the desired configuration could not be built", "component", "agent-control", "node", node.String(), "trigger", trigger, "error", err)
		}
		return nil
	}
	force := false
	switch trigger {
	case configTriggerHello:
		applied, err := kernelnodeops.ConfigApplied(ctx, db, node, row)
		force = row.MeshForwardingGeneration != 0 || (err == nil && !applied)
	case configTriggerRefresh:
		// A snapshot the agent could not apply for a passing reason
		// (config_apply_failed) is sent again at each refresh until it
		// applies; one it refused as invalid waits for a new revision
		// (CT-009).
		status, found, err := kernelnodeops.LoadConfigStatus(ctx, db, node)
		force = err == nil && found && !status.ReportedApplied &&
			status.ReportedRevision == row.Revision && kernelnodeops.StoredHashMatches(row, status.ReportedHash) &&
			status.ReportedErrorCode == agentcontrol.ConfigErrorCodeApplyFailed
	}
	snapshot, err := kernelnodeops.ConfigSnapshotOf(row)
	if err != nil {
		// The stored document cannot be prepared for the node (it is not a
		// JSON object, or a mesh network key does not open): nothing is
		// sent, not even a document without that network, as when it cannot
		// be built.
		slog.Warn("agent config: the desired configuration could not be prepared for sending", "component", "agent-control", "node", node.String(), "trigger", trigger, "error", err)
		return nil
	}
	if connection.withholdsNative(snapshot) {
		slog.Warn("agent config: withheld, a mesh network runs the native protocol and the session's Agent does not list mesh-native.v1", "component", "agent-control", "node", node.String(), "trigger", trigger)
		return nil
	}
	_, err = connection.sendBoundConfig(ctx, db, node, row, snapshot, force, trigger)
	if errors.Is(err, errMeshForwardingConfigRejected) {
		// The next rebuild uses the current session and source. A queue-time
		// rejection must not cause the same snapshot to be sent without a grant fence.
		return nil
	}
	return err
}

func (c *AgentControlConnection) meshForwardingSession() string {
	if c.manager == nil || !c.manager.isCurrent(c) ||
		!agentcontrol.Negotiated(c.Capabilities, c.ServerCapabilities, agentcontrol.CapabilityMeshLegacyForwarding) {
		return ""
	}
	return c.SessionID
}

func (c *AgentControlConnection) sendBoundConfig(ctx context.Context, db *gorm.DB, node agentcontrol.AgentNode,
	row model.KernelNodeDesiredConfig, snapshot *agentv1pb.ConfigSnapshot, force bool, trigger string,
) (bool, error) {
	if !hasMeshForwardingGrant(snapshot) {
		return c.sendConfig(snapshot, force, trigger)
	}
	return c.sendMeshForwardingConfig(ctx, c.manager, node, row.MeshForwardingSession, snapshot, force, trigger,
		func(ctx context.Context) (func(), error) {
			return kernelnodeops.AcquireMeshForwardingDelivery(ctx, db, node,
				row.MeshForwardingSession, row.MeshForwardingGeneration, snapshot)
		},
	)
}

// approvalPending tells whether node joined a group requiring approval and
// waits for it (nodegroup, owner decision D4): Control then sends it no
// configuration (config.v1) and no users (users.v1). A node whose approval
// cannot be read counts as pending, so a database failure never releases a
// pending node's users.
func approvalPending(ctx context.Context, node agentcontrol.AgentNode) bool {
	db := databaseForAgentChecks()
	if db == nil {
		return true
	}
	pending, err := nodegroup.PendingApproval(ctx, db, node)
	if err != nil {
		if ctx.Err() == nil {
			slog.Warn("agent control: the node's approval could not be read; its configuration and users are withheld", "component", "agent-control", "node", node.String(), "error", err)
		}
		return true
	}
	return pending
}

// approvalStateManagers are the managers whose sessions an approval
// reaches: every AgentControlGRPCServer's.
var (
	approvalStateOnce     sync.Once
	approvalStateMu       sync.Mutex
	approvalStateManagers = map[*AgentControlManager]string{}
)

// followApprovals makes an administrator's approval of a pending node push
// the node's configuration on the managers' sessions at once. Its users
// start within a poll interval (waitForApproval).
func followApprovals(proxy, forward *AgentControlManager) {
	approvalStateMu.Lock()
	if proxy != nil {
		approvalStateManagers[proxy] = agentcontrol.NodeKindProxy
	}
	if forward != nil {
		approvalStateManagers[forward] = agentcontrol.NodeKindForward
	}
	approvalStateMu.Unlock()
	approvalStateOnce.Do(func() { nodegroup.OnApproval(pushApprovedConfig) })
}

// pushApprovedConfig pushes an approved node's configuration on its
// session, when it has one that negotiated config.v1.
func pushApprovedConfig(node agentcontrol.AgentNode) {
	approvalStateMu.Lock()
	var targets []*AgentControlConnection
	for manager, kind := range approvalStateManagers {
		if kind != node.Kind {
			continue
		}
		manager.mu.RLock()
		connection := manager.connections[node.ID]
		manager.mu.RUnlock()
		if connection != nil && connection.configNegotiated {
			targets = append(targets, connection)
		}
	}
	approvalStateMu.Unlock()
	for _, connection := range targets {
		go func(connection *AgentControlConnection) {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(connection.stream.Context()), forwardHelloTimeout)
			defer cancel()
			if err := pushDesiredConfig(ctx, connection, node, configTriggerApproval); err != nil {
				slog.Debug("agent config: the push after an approval failed", "component", "agent-control", "node", node.String(), "error", err)
			}
		}(connection)
	}
}

// approvalPoll is how often a pending node's user sender checks whether the
// node was approved. A variable so tests can lower it.
var approvalPoll = time.Second

// waitForApproval returns once node is not pending approval, or with ctx's
// error when the session ends first.
func waitForApproval(ctx context.Context, node agentcontrol.AgentNode) error {
	for approvalPending(ctx, node) {
		timer := time.NewTimer(approvalPoll)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return ctx.Err()
}

// startConfigRefresh rebuilds the session's desired configuration every
// configRefreshInterval() and sends it when its revision moved. The returned
// function stops the refresher and waits for it.
func (s *AgentControlGRPCServer) startConfigRefresh(ctx context.Context, connection *AgentControlConnection, node agentcontrol.AgentNode) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(configRefreshInterval())
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := pushDesiredConfig(ctx, connection, node, configTriggerRefresh); err != nil {
					// The stream is gone; the session ends on its own.
					return
				}
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}

// handleConfigStatus records an agent's ConfigStatus and hands it to the
// node syncs waiting for it. It returns an error only when the stream must
// end: the session did not negotiate config.v1, or the status is malformed.
// A status the kernel cannot record (its database failed) is still handed
// on, without a verdict.
func (s *AgentControlGRPCServer) handleConfigStatus(ctx context.Context, manager *AgentControlManager, connection *AgentControlConnection, node agentcontrol.AgentNode, configStatus *agentv1pb.ConfigStatus) error {
	if !agentcontrol.Negotiated(connection.Capabilities, connection.ServerCapabilities, agentcontrol.CapabilityConfig) {
		return unnegotiatedPayload("config_status", agentcontrol.CapabilityConfig)
	}
	if configStatus == nil {
		return status.Error(codes.InvalidArgument, "config_status payload is required")
	}
	if configStatus.GetConfigRevision() == 0 {
		return status.Error(codes.InvalidArgument, "config_status config_revision is required")
	}
	// The status is recorded whole even when the stream ends meanwhile: the
	// agent sent it before the session ended (the data plane ends a session
	// right after applying a snapshot it cannot hold users for), and no later
	// message repeats it.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), configStatusTimeout)
	defer cancel()
	verdict, err := kernelnodeops.RecordConfigStatus(ctx, databaseForAgentChecks(), node, connection.SessionID, configStatus, time.Now())
	if err != nil {
		slog.Warn("agent config: the configuration status could not be recorded", "component", "agent-control", "node", node.String(), "config_revision", configStatus.GetConfigRevision(), "error", err)
		verdict = ""
	}
	if verdict == model.ConfigVerdictFailed {
		slog.Warn("agent config: the agent could not apply the configuration", "component", "agent-control", "node", node.String(), "config_revision", configStatus.GetConfigRevision(), "error_code", kernelnodeops.ConfigStatusErrorCode(configStatus), "error", configStatus.GetError())
	}
	agentConfigMetrics.status(verdict)
	manager.deliverConfigStatus(connection.NodeID, connection.SessionID, configStatus, verdict)
	return nil
}

// configStatusHandler receives every ConfigStatus of a manager's nodes.
type configStatusHandler func(nodeID uint32, sessionID string, status *agentv1pb.ConfigStatus, verdict string)

// addConfigStatusHandler registers handler for every ConfigStatus.
func (m *AgentControlManager) addConfigStatusHandler(handler configStatusHandler) {
	m.mu.Lock()
	m.configHandlers = append(m.configHandlers, handler)
	m.mu.Unlock()
}

func (m *AgentControlManager) deliverConfigStatus(nodeID uint32, sessionID string, configStatus *agentv1pb.ConfigStatus, verdict string) {
	m.mu.RLock()
	handlers := append([]configStatusHandler(nil), m.configHandlers...)
	m.mu.RUnlock()
	for _, handler := range handlers {
		handler(nodeID, sessionID, configStatus, verdict)
	}
}

// ConfigNegotiated reports whether the node's current session negotiated
// config.v1 (agentstreams.ConfigStreams).
func (s *AgentStreams) ConfigNegotiated(node agentcontrol.AgentNode) bool {
	connection := s.connection(node)
	return connection != nil && connection.configNegotiated
}

// MeshLegacyForwardingNegotiated reports whether the named stream is
// current and negotiated mesh migration forwarding. The evidence belongs
// to the authenticated Hello and cannot be inherited by a replacement stream.
func (s *AgentStreams) MeshLegacyForwardingNegotiated(node agentcontrol.AgentNode, sessionID string) bool {
	manager := s.manager(node)
	if manager == nil || sessionID == "" {
		return false
	}
	manager.mu.RLock()
	defer manager.mu.RUnlock()
	connection := manager.connections[node.ID]
	return connection != nil && connection.SessionID == sessionID &&
		agentcontrol.Negotiated(connection.Capabilities, connection.ServerCapabilities, agentcontrol.CapabilityMeshLegacyForwarding)
}

// PushConfig sends snapshot on the node's session (agentstreams.ConfigStreams).
func (s *AgentStreams) PushConfig(ctx context.Context, node agentcontrol.AgentNode, snapshot *agentv1pb.ConfigSnapshot) (string, bool, error) {
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	connection := s.connection(node)
	if connection == nil {
		return "", false, classified{sentinel: agentstreams.ErrNotConnected, cause: fmt.Errorf("agent node %s is not connected", node)}
	}
	if !connection.configNegotiated {
		return "", false, classified{sentinel: agentstreams.ErrCapabilityMissing, cause: fmt.Errorf("agent node %s does not advertise capability %q", node, agentcontrol.CapabilityConfig+"."+agentcontrol.CapabilityVersionV1)}
	}
	if approvalPending(ctx, node) {
		return "", false, classified{sentinel: agentstreams.ErrPendingApproval, cause: fmt.Errorf("agent node %s is pending approval: Control sends it no configuration until an administrator approves it", node)}
	}
	if connection.withholdsNative(snapshot) {
		return "", false, classified{sentinel: agentstreams.ErrCapabilityMissing, cause: fmt.Errorf("agent node %s does not advertise capability %q, which its active mesh network needs", node, agentcontrol.CapabilityMeshNative+"."+agentcontrol.CapabilityVersionV1)}
	}
	var row model.KernelNodeDesiredConfig
	db := databaseForAgentChecks()
	if hasMeshForwardingGrant(snapshot) {
		stored, found, err := kernelnodeops.LoadDesiredConfig(ctx, db, node)
		if err != nil {
			return "", false, err
		}
		if !found {
			return "", false, errMeshForwardingConfigRejected
		}
		row = stored
	}
	sent, err := connection.sendBoundConfig(ctx, db, node, row, snapshot, true, configTriggerSync)
	if err != nil {
		return "", false, classified{sentinel: agentstreams.ErrNotConnected, cause: err}
	}
	return connection.SessionID, sent, nil
}

// OnConfigStatus registers handler with both managers
// (agentstreams.ConfigStreams).
func (s *AgentStreams) OnConfigStatus(handler agentstreams.ConfigStatusHandler) {
	if handler == nil {
		return
	}
	for _, entry := range []struct {
		kind    string
		manager *AgentControlManager
	}{{agentcontrol.NodeKindProxy, s.proxy}, {agentcontrol.NodeKindForward, s.forward}} {
		if entry.manager == nil {
			continue
		}
		kind := entry.kind
		entry.manager.addConfigStatusHandler(func(nodeID uint32, sessionID string, configStatus *agentv1pb.ConfigStatus, verdict string) {
			handler(agentstreams.ConfigStatusReport{
				Node: agentcontrol.AgentNode{Kind: kind, ID: nodeID}, SessionID: sessionID, Status: configStatus, Verdict: verdict,
			})
		})
	}
}

// connection returns the node's current connection, nil when none.
func (s *AgentStreams) connection(node agentcontrol.AgentNode) *AgentControlConnection {
	manager := s.manager(node)
	if manager == nil {
		return nil
	}
	manager.mu.RLock()
	defer manager.mu.RUnlock()
	return manager.connections[node.ID]
}

var _ agentstreams.ConfigStreams = (*AgentStreams)(nil)

// configMetrics counts what the configuration push sent and received.
type configMetrics struct {
	snapshots map[string]*atomic.Uint64
	statuses  map[string]*atomic.Uint64
}

// configTriggers and configResults are the label values, in the order the
// metrics are written.
var (
	configTriggers = []string{configTriggerHello, configTriggerSync, configTriggerRefresh, configTriggerForward, configTriggerNetwork, configTriggerApproval, configTriggerTemporaryProxy, configTriggerMesh}
	configResults  = []string{model.ConfigVerdictApplied, model.ConfigVerdictFailed, model.ConfigVerdictStale, model.ConfigVerdictMismatch, configStatusUnrecorded}
)

var agentConfigMetrics = newConfigMetrics()

func newConfigMetrics() *configMetrics {
	metrics := &configMetrics{snapshots: map[string]*atomic.Uint64{}, statuses: map[string]*atomic.Uint64{}}
	for _, trigger := range configTriggers {
		metrics.snapshots[trigger] = &atomic.Uint64{}
	}
	for _, result := range configResults {
		metrics.statuses[result] = &atomic.Uint64{}
	}
	return metrics
}

func (m *configMetrics) sent(trigger string) {
	if counter := m.snapshots[trigger]; counter != nil {
		counter.Add(1)
	}
}

func (m *configMetrics) status(verdict string) {
	if verdict == "" {
		verdict = configStatusUnrecorded
	}
	if counter := m.statuses[verdict]; counter != nil {
		counter.Add(1)
	}
}

// WriteAgentConfigPrometheus renders the configuration push counters and
// the lagging-node gauge in the Prometheus text format.
func WriteAgentConfigPrometheus(body *strings.Builder) {
	body.WriteString("# HELP anixops_agent_config_snapshots_sent_total ConfigSnapshot messages sent on the Agent Control stream, by trigger: hello (reconcile), sync (node.sync), refresh (a rebuild moved the revision), forward (a plan moved the node's forwarding generation) or approval (an administrator approved a pending node).\n")
	body.WriteString("# TYPE anixops_agent_config_snapshots_sent_total counter\n")
	for _, trigger := range configTriggers {
		body.WriteString("anixops_agent_config_snapshots_sent_total{trigger=\"" + trigger + "\"} " + strconv.FormatUint(agentConfigMetrics.snapshots[trigger].Load(), 10) + "\n")
	}
	body.WriteString("# HELP anixops_agent_config_statuses_total ConfigStatus messages received, by result: applied, failed, stale, mismatch or unrecorded.\n")
	body.WriteString("# TYPE anixops_agent_config_statuses_total counter\n")
	for _, result := range configResults {
		body.WriteString("anixops_agent_config_statuses_total{result=\"" + result + "\"} " + strconv.FormatUint(agentConfigMetrics.statuses[result].Load(), 10) + "\n")
	}
	db := databaseForAgentChecks()
	if db == nil {
		return
	}
	lagging, err := kernelnodeops.ConfigLaggingNodes(context.Background(), db)
	if err != nil {
		// The database is down or not migrated: no gauge.
		slog.Debug("agent config: lagging nodes could not be counted", "component", "agent-control", "error", err)
		return
	}
	body.WriteString("# HELP anixops_agent_config_lagging_nodes Nodes whose agent's applied configuration revision is behind the desired one.\n")
	body.WriteString("# TYPE anixops_agent_config_lagging_nodes gauge\n")
	body.WriteString("anixops_agent_config_lagging_nodes " + strconv.FormatInt(lagging, 10) + "\n")
}
