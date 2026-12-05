package kernelnodeops

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/AnixOps/anix-control/sdk/agentcontrol"
	"github.com/AnixOps/anix-control/sdk/forward/wire"
	"github.com/AnixOps/anix-control/sdk/network"
	"github.com/AnixOps/anix-control/v5/internal/egressroute"
	"github.com/AnixOps/anix-control/v5/internal/exitpolicy"
	"github.com/AnixOps/anix-control/v5/internal/kernelforward"
	"github.com/AnixOps/anix-control/v5/internal/meshregion"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/AnixOps/anix-control/v5/internal/networkmodel"
	"github.com/AnixOps/anix-control/v5/internal/nodesecrets"
	"github.com/AnixOps/anix-control/v5/internal/relayroute"
	"github.com/AnixOps/anix-control/v5/internal/service"
	"github.com/AnixOps/anix-control/v5/internal/tempproxy"
	"github.com/AnixOps/anix-control/v5/internal/trafficqos"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// DesiredConfigFormat names the desired configuration document's schema
// (node-ops-service.md section 5.5): a proxy node's protocols as the
// kernel's builder renders them for the node, with its raw configuration
// and its runtime configurations (runtime); a forward node's legacy rules
// and tunnels.
const DesiredConfigFormat = "anixops.nodeconfig/v1"

// ForwardConfigFormat is the format of a node whose Agent negotiated
// forward.v1 (forward-sdk.md section 8.1): DesiredConfigFormat plus the
// member "forward" holding the node's NodeForwardState
// (kernelforward.NodeConfigMember, sdk/forward/wire).
const ForwardConfigFormat = wire.NodeConfigFormat

// ErrNodeGone reports a node whose row no longer exists.
var ErrNodeGone = errors.New("node does not exist")

// DesiredConfig is a node's desired configuration as the kernel built it
// from the current rows. The document holds the node's runtime secrets; it
// is stored in the protected table and never answered.
type DesiredConfig struct {
	Node     agentcontrol.AgentNode
	Format   string
	Document map[string]any
	// JSON is the canonical document: sorted keys, no whitespace. Hash is
	// its SHA-256 (hex). The same configuration always has the same hash.
	JSON                     []byte
	Hash                     string
	MeshForwardingGeneration uint64
	MeshForwardingSession    string
	// ExcludedProtocols counts the protocol rows left out because they
	// failed validation; zero while validation is report-only (section 3.8).
	ExcludedProtocols uint32
}

// BuildDesiredConfig builds node's desired configuration from its rows.
// ErrNodeGone when the node does not exist.
func BuildDesiredConfig(db *gorm.DB, node agentcontrol.AgentNode) (*DesiredConfig, error) {
	return buildDesiredConfig(db, node, "")
}

func buildDesiredConfig(db *gorm.DB, node agentcontrol.AgentNode, meshForwardingSession string) (*DesiredConfig, error) {
	var document map[string]any
	var err error
	switch node.Kind {
	case agentcontrol.NodeKindProxy:
		document, err = buildProxyDesiredConfig(db, uint(node.ID))
	case agentcontrol.NodeKindForward:
		document, err = buildForwardDesiredConfig(db, uint(node.ID))
	default:
		return nil, fmt.Errorf("node kind %q has no desired configuration", node.Kind)
	}
	if err != nil {
		return nil, err
	}
	format := DesiredConfigFormat
	negotiated, member, err := kernelforward.NodeConfigMember(db, node)
	if err != nil {
		return nil, err
	}
	if negotiated {
		format = ForwardConfigFormat
		document[wire.NodeConfigMember] = member
	}
	// The device network plan (network.v1) is a member of either format.
	negotiated, member, err = networkmodel.NodeConfigMember(db, node)
	if err != nil {
		return nil, err
	}
	if negotiated {
		document[network.NodeConfigMember] = member
	}
	// The intranet mesh networks of the node's regions
	// (internal/meshregion), only when it is in an enabled one. A node held
	// for a local legacy network keeps the member of its stored configuration
	// with its existing networks, clearing forwarding authority. It is never
	// given an empty "networks" or a document without a member it had. The
	// optional address evidence is dropped if it no longer fits in the Agent envelope.
	mesh, err := meshregion.DesiredMesh(db, node)
	if err != nil {
		return nil, err
	}
	var meshForwardingGeneration uint64
	if meshForwardingSession != "" && mesh != nil {
		member, generation, err := meshregion.PrepareLegacyForwardingMember(db, node, mesh)
		switch {
		case errors.Is(err, meshregion.ErrInvalid):
			slog.Warn("mesh migration authorization withheld", "node", node.String(), "error", err)
		case err != nil:
			return nil, err
		case member != nil:
			mesh = member
			meshForwardingGeneration = generation
		}
	}
	if mesh != nil {
		document[meshregion.Member] = mesh
	}
	// The region relays the node reaches Control through, from its group
	// (internal/relayroute), only when the group has a route.
	route, err := relayroute.DesiredMember(db, node)
	if err != nil {
		return nil, err
	}
	if route != nil {
		document[relayroute.Member] = route
	}
	cfg, err := newDesiredConfig(node, format, document)
	if err != nil {
		return nil, err
	}
	if meshForwardingGeneration != 0 {
		cfg.MeshForwardingGeneration = meshForwardingGeneration
		cfg.MeshForwardingSession = meshForwardingSession
	}
	return cfg, nil
}

func newDesiredConfig(node agentcontrol.AgentNode, format string, document map[string]any) (*DesiredConfig, error) {
	encoded, err := json.Marshal(document)
	if err != nil {
		return nil, fmt.Errorf("encode desired configuration: %w", err)
	}
	encoded, err = limitAgentAddressEvidence(node, format, document, encoded)
	if err != nil {
		return nil, fmt.Errorf("encode desired configuration: %w", err)
	}
	sum := sha256.Sum256(encoded)
	return &DesiredConfig{Node: node, Format: format, Document: document, JSON: encoded, Hash: hex.EncodeToString(sum[:])}, nil
}

// buildProxyDesiredConfig renders a proxy node: its enabled protocols
// through the kernel's builder (service.BuildNodeProtocolConfig) and its
// raw configuration.
func buildProxyDesiredConfig(db *gorm.DB, id uint) (map[string]any, error) {
	var nodes []model.Node
	if err := db.Where("id = ?", id).Limit(1).Find(&nodes).Error; err != nil {
		return nil, err
	}
	if len(nodes) == 0 {
		return nil, ErrNodeGone
	}
	node := nodes[0]
	var protocols []model.NodeProtocol
	if err := db.Where("node_id = ?", id).Order("sort ASC, id ASC").Find(&protocols).Error; err != nil {
		return nil, err
	}
	document := map[string]any{
		"kind": agentcontrol.NodeKindProxy,
		"node": map[string]any{
			"id": node.ID, "name": node.Name, "host": node.Host, "port": node.Port, "status": int(node.Status),
			"group_id": node.GroupID, "parent_id": node.ParentID,
		},
		"raw_config": nil,
	}
	// The raw configuration as the node's pull reads it: its secrets
	// through the node credential split.
	nodesecrets.ResolveNodeRawConfig(db, &node)
	if node.RawConfig != nil && *node.RawConfig != "" {
		var raw map[string]any
		if err := json.Unmarshal([]byte(*node.RawConfig), &raw); err != nil || raw == nil {
			document["raw_config_error"] = "raw_config is not a JSON object"
		} else {
			document["raw_config"] = raw
		}
	}
	rendered := make([]map[string]any, 0, len(protocols))
	for i := range protocols {
		protocol := &protocols[i]
		if protocol.Enable != 1 {
			continue
		}
		rendered = append(rendered, map[string]any{
			"id": protocol.ID, "name": protocol.Name, "type": string(protocol.Type), "port": protocol.Port,
			"show": protocol.Show, "group_id": protocol.GroupID, "config": service.BuildNodeProtocolConfig(db, &node, protocol),
		})
	}
	document["protocols"] = rendered
	runtime := buildRuntime(db, id, rendered)
	document["runtime"] = runtime
	// The node's egress routes (internal/egressroute), only when it takes
	// part in one: the documents of the other nodes keep their hash.
	egress, err := egressroute.NodeMember(db, id)
	if err != nil {
		return nil, err
	}
	if egress != nil {
		document["egress"] = egress
	}
	// The traffic priorities and per-user class caps (internal/trafficqos),
	// only when they are on and name a class.
	qos, err := trafficqos.NodeMember(db, id)
	if err != nil {
		return nil, err
	}
	if qos != nil {
		document["qos"] = qos
	}
	// Whether the node refuses mainland-China destinations as an exit
	// (internal/exitpolicy), only when it does.
	exit, err := exitpolicy.NodeMember(db, id)
	if err != nil {
		return nil, err
	}
	if exit != nil {
		document["exit_policy"] = exit
	}
	// The SOCKS5 proxies the node serves for a limited time on an internal
	// address (internal/tempproxy), only while one is open.
	proxies, err := tempproxy.NodeMember(db, id, time.Now())
	if err != nil {
		return nil, err
	}
	if proxies != nil {
		document[tempproxy.Member] = proxies
	}
	return document, nil
}

// buildRuntime renders the node's runtime configurations
// (service.BuildNodeRuntimeConfig): "default" for no node type, and "types"
// for each node type the node serves (its enabled protocols' and the
// default's), by normalized type. A configuration that would fail leaves
// its entry out.
func buildRuntime(db *gorm.DB, id uint, protocols []map[string]any) map[string]any {
	pull := map[string]any{}
	candidates := make([]string, 0, len(protocols)+1)
	if answer, err := service.BuildNodeRuntimeConfig(db, id, ""); err == nil {
		pull["default"] = answer
		if nodeType, ok := answer["node_type"].(string); ok {
			candidates = append(candidates, nodeType)
		}
	}
	for _, protocol := range protocols {
		if nodeType, ok := protocol["type"].(string); ok {
			candidates = append(candidates, nodeType)
		}
	}
	types := map[string]any{}
	for _, candidate := range candidates {
		nodeType := service.NormalizeNodeType(candidate)
		if _, done := types[nodeType]; done || nodeType == "" {
			continue
		}
		if answer, err := service.BuildNodeRuntimeConfig(db, id, nodeType); err == nil {
			types[nodeType] = answer
		}
	}
	pull["types"] = types
	// "protocols": the configuration of each enabled protocol, by protocol
	// id, so an Agent runs every protocol of the node, also two of one type.
	// Left out with a raw configuration, which the node runs instead of its
	// protocols.
	answers := map[string]any{}
	for _, protocol := range protocols {
		protocolID, ok := protocol["id"].(uint)
		if !ok {
			continue
		}
		if answer, err := service.BuildNodeRuntimeProtocolConfig(db, id, protocolID); err == nil {
			answers[strconv.FormatUint(uint64(protocolID), 10)] = answer
		}
	}
	if len(answers) > 0 {
		pull["protocols"] = answers
	}
	return pull
}

// buildForwardDesiredConfig renders a forward node.
func buildForwardDesiredConfig(db *gorm.DB, id uint) (map[string]any, error) {
	var nodes []model.ForwardNode
	if err := db.Where("id = ?", id).Limit(1).Find(&nodes).Error; err != nil {
		return nil, err
	}
	if len(nodes) == 0 {
		return nil, ErrNodeGone
	}
	node := nodes[0]
	return map[string]any{
		"kind": agentcontrol.NodeKindForward,
		"node": map[string]any{
			"id": node.ID, "name": node.Name, "type": node.Type, "host": node.Host, "port": node.Port,
			"api_port": node.APIPort, "metrics_port": node.MetricsPort, "enabled": node.Enabled,
		},
	}, nil
}

// RefreshDesiredConfig commits changed configurations from one database
// snapshot. Periodic refreshes of unchanged ordinary configurations are read
// only, including on SQLite where BEGIN IMMEDIATE takes the sole writer lock.
func RefreshDesiredConfig(ctx context.Context, db *gorm.DB, node agentcontrol.AgentNode, now time.Time) (model.KernelNodeDesiredConfig, bool, error) {
	cfg, err := BuildDesiredConfig(db.WithContext(ctx), node)
	if err != nil {
		return model.KernelNodeDesiredConfig{}, false, err
	}
	stored, found, err := LoadDesiredConfig(ctx, db, node)
	if err != nil {
		return model.KernelNodeDesiredConfig{}, false, err
	}
	// A forwarding-bearing row always goes through the transaction. The
	// stored document is marshaled by the builder, so this includes the key in
	// its canonical spelling.
	if found && stored.ConfigHash == cfg.Hash && !hasLegacyForwardingMember(stored.ConfigJSON) {
		return stored, false, nil
	}
	_, row, changed, err := rebuildDesiredConfig(ctx, db, node, now, false, "")
	return row, changed, err
}

// RefreshDesiredConfigForStream prepares an authorization only for an
// authenticated, negotiated stream. This result still needs validation in
// the stream writer immediately before dispatch.
func RefreshDesiredConfigForStream(ctx context.Context, db *gorm.DB, node agentcontrol.AgentNode, now time.Time, session string) (model.KernelNodeDesiredConfig, bool, error) {
	if session == "" {
		return RefreshDesiredConfig(ctx, db, node, now)
	}
	_, row, changed, err := rebuildDesiredConfig(ctx, db, node, now, false, session)
	return row, changed, err
}

func hasLegacyForwardingMember(document string) bool {
	if !strings.Contains(document, `"legacy_forwarding"`) {
		return false
	}
	var config struct {
		Mesh struct {
			LegacyForwarding json.RawMessage `json:"legacy_forwarding"`
		} `json:"mesh"`
	}
	return json.Unmarshal([]byte(document), &config) == nil && len(config.Mesh.LegacyForwarding) > 0
}

// rebuildDesiredConfig is the write path shared by node.sync and stream refresh.
// PostgreSQL uses a transaction snapshot and retries a transaction aborted by
// another writer. SQLite production transactions take the writer lock at BEGIN.
func rebuildDesiredConfig(ctx context.Context, db *gorm.DB, node agentcontrol.AgentNode, now time.Time, stampUnchanged bool, meshForwardingSession string) (*DesiredConfig, model.KernelNodeDesiredConfig, bool, error) {
	var options sql.TxOptions
	if db.Name() == "postgres" {
		options.Isolation = sql.LevelSerializable
	}
	var lastErr error
	for attempt := 0; attempt < storeAttempts; attempt++ {
		var cfg *DesiredConfig
		var row model.KernelNodeDesiredConfig
		var changed bool
		err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			var err error
			cfg, err = buildDesiredConfig(tx, node, meshForwardingSession)
			if err != nil {
				return err
			}
			stored, found, err := LoadDesiredConfig(ctx, tx, node)
			if err != nil {
				return err
			}
			if hasLegacyForwardingMember(string(cfg.JSON)) || (found && hasLegacyForwardingMember(stored.ConfigJSON)) {
				if _, err := meshregion.LockLegacyForwardingSource(tx); err != nil {
					return err
				}
			}
			if !stampUnchanged && found && stored.ConfigHash == cfg.Hash &&
				stored.MeshForwardingGeneration == cfg.MeshForwardingGeneration &&
				stored.MeshForwardingSession == cfg.MeshForwardingSession {
				row = stored
				return nil
			}
			row, changed, err = StoreDesiredConfig(ctx, tx, cfg, now)
			return err
		}, &options)
		if err == nil {
			return cfg, row, changed, nil
		}
		var pgErr interface{ SQLState() string }
		if !errors.As(err, &pgErr) || (pgErr.SQLState() != "40001" && pgErr.SQLState() != "40P01") {
			return nil, model.KernelNodeDesiredConfig{}, false, err
		}
		lastErr = err
	}
	return nil, model.KernelNodeDesiredConfig{}, false, fmt.Errorf("rebuild desired configuration of %s: %w", node, lastErr)
}

// storeAttempts bounds the retries of a store that raced another writer
// of the same node.
const storeAttempts = 5

// StoreDesiredConfig records cfg as its node's desired configuration. The
// revision grows by one when the hash changed and stays when it did not,
// so it is monotonic per node and the same configuration keeps its
// revision. changed reports whether the hash moved. Two writers of one node
// are serialized by the row's revision: a lost race is retried.
func StoreDesiredConfig(ctx context.Context, db *gorm.DB, cfg *DesiredConfig, now time.Time) (model.KernelNodeDesiredConfig, bool, error) {
	if cfg == nil {
		return model.KernelNodeDesiredConfig{}, false, errors.New("desired configuration is required")
	}
	grant := hasLegacyForwardingMember(string(cfg.JSON))
	if grant != (cfg.MeshForwardingGeneration != 0) || grant != (cfg.MeshForwardingSession != "") ||
		len(cfg.MeshForwardingSession) > 96 {
		return model.KernelNodeDesiredConfig{}, false, errors.New("invalid mesh forwarding delivery binding")
	}
	if grant {
		generation, err := meshregion.LockLegacyForwardingSource(db)
		if err != nil {
			return model.KernelNodeDesiredConfig{}, false, err
		}
		if generation != cfg.MeshForwardingGeneration {
			return model.KernelNodeDesiredConfig{}, false, errors.New("stale mesh forwarding source generation")
		}
	}
	now = now.UTC()
	for attempt := 0; attempt < storeAttempts; attempt++ {
		var rows []model.KernelNodeDesiredConfig
		if err := db.WithContext(ctx).Where("node_kind = ? AND node_id = ?", cfg.Node.Kind, cfg.Node.ID).Limit(1).Find(&rows).Error; err != nil {
			return model.KernelNodeDesiredConfig{}, false, err
		}
		if len(rows) == 0 {
			row := model.KernelNodeDesiredConfig{
				NodeKind: cfg.Node.Kind, NodeID: uint64(cfg.Node.ID), Revision: 1, ConfigHash: cfg.Hash, Format: cfg.Format,
				ConfigJSON: string(cfg.JSON), ExcludedProtocols: cfg.ExcludedProtocols, BuiltAt: now, CreatedAt: now, UpdatedAt: now,
				MeshForwardingGeneration: cfg.MeshForwardingGeneration, MeshForwardingSession: cfg.MeshForwardingSession,
			}
			result := db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&row)
			if result.Error != nil {
				return model.KernelNodeDesiredConfig{}, false, result.Error
			}
			if result.RowsAffected == 0 {
				continue
			}
			return row, true, nil
		}
		row := rows[0]
		if row.ConfigHash == cfg.Hash {
			result := db.WithContext(ctx).Model(&model.KernelNodeDesiredConfig{}).Where("id = ? AND revision = ?", row.ID, row.Revision).
				Updates(map[string]any{
					"built_at": now, "updated_at": now, "format": cfg.Format, "excluded_protocols": cfg.ExcludedProtocols,
					"mesh_forwarding_generation": cfg.MeshForwardingGeneration, "mesh_forwarding_session": cfg.MeshForwardingSession,
				})
			if result.Error != nil {
				return model.KernelNodeDesiredConfig{}, false, result.Error
			}
			if result.RowsAffected == 0 {
				continue
			}
			row.BuiltAt, row.UpdatedAt, row.Format, row.ExcludedProtocols = now, now, cfg.Format, cfg.ExcludedProtocols
			row.MeshForwardingGeneration, row.MeshForwardingSession = cfg.MeshForwardingGeneration, cfg.MeshForwardingSession
			return row, false, nil
		}
		result := db.WithContext(ctx).Model(&model.KernelNodeDesiredConfig{}).Where("id = ? AND revision = ?", row.ID, row.Revision).
			Updates(map[string]any{
				"revision": row.Revision + 1, "config_hash": cfg.Hash, "format": cfg.Format, "config_json": string(cfg.JSON),
				"excluded_protocols": cfg.ExcludedProtocols, "built_at": now, "updated_at": now,
				"mesh_forwarding_generation": cfg.MeshForwardingGeneration, "mesh_forwarding_session": cfg.MeshForwardingSession,
			})
		if result.Error != nil {
			return model.KernelNodeDesiredConfig{}, false, result.Error
		}
		if result.RowsAffected == 0 {
			continue
		}
		row.Revision++
		row.ConfigHash, row.Format, row.ConfigJSON, row.ExcludedProtocols = cfg.Hash, cfg.Format, string(cfg.JSON), cfg.ExcludedProtocols
		row.MeshForwardingGeneration, row.MeshForwardingSession = cfg.MeshForwardingGeneration, cfg.MeshForwardingSession
		row.BuiltAt, row.UpdatedAt = now, now
		return row, true, nil
	}
	return model.KernelNodeDesiredConfig{}, false, fmt.Errorf("desired configuration of %s: another writer kept winning", cfg.Node)
}

// LoadDesiredConfig returns the stored desired configuration of node.
func LoadDesiredConfig(ctx context.Context, db *gorm.DB, node agentcontrol.AgentNode) (model.KernelNodeDesiredConfig, bool, error) {
	var rows []model.KernelNodeDesiredConfig
	if err := db.WithContext(ctx).Where("node_kind = ? AND node_id = ?", node.Kind, node.ID).Limit(1).Find(&rows).Error; err != nil {
		return model.KernelNodeDesiredConfig{}, false, err
	}
	if len(rows) == 0 {
		return model.KernelNodeDesiredConfig{}, false, nil
	}
	return rows[0], true, nil
}
