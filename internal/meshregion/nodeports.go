package meshregion

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/AnixOps/anix-control/sdk/agentcontrol"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"gorm.io/gorm"
)

// The listening ports of a node that the panel knows. A legacy network item
// listens on its port on every bridge node, so assigning a bridge and
// changing the port compare it with these (R6 of the legacy review). Only
// ports the panel has in its own rows are listed; what else runs on the host
// (the operating system's services, a raw configuration that is not parsed)
// is not known and not compared.
//
//   - a proxy node's enabled inbound protocols (v5_node_protocol.port);
//   - a forward node's own ports (v5_forward_node.port, api_port and
//     metrics_port);
//   - the ports of the forwarding hops planned on the node
//     (v4_kernel_forward_allocation, rows not released), the hop ingress port
//     of its network settings (v4_kernel_node_network.hop_port) and the ports
//     the forwarding inventory reserves on it
//     (v4_kernel_forward_node.reserved_ports_json);
//   - the listen_port and http_port of an enabled reverse proxy that has the
//     node as an entry (v5_reverse_proxy, entries_json);
//   - a temporary proxy of the node that is open (v5_node_temporary_proxy:
//     not closed, not expired);
//   - the relay port of an L2 standby channel that leaves by the node
//     (v5_l2_standby.relay_port).
//
// The other direction: the features that allocate or save a port on a node
// (the temporary proxy, the reverse proxy, the L2 standby relay port, the
// forwarding inventory's reserved ports) ask MeshPorts for the ports the mesh
// uses there, so that they keep off them.
//
// The mesh's own ports need no row: the region network port and the
// responder port are compared when a legacy port is saved, for all nodes.

// portUse is a listening port of a node and what it is for.
type portUse struct {
	Port int
	Use  string
}

// nodeListenPorts answers the known listening ports of nodeRef.
func nodeListenPorts(db *gorm.DB, nodeRef string) ([]portUse, error) {
	node, err := agentcontrol.ParseAgentNode(nodeRef)
	if err != nil {
		return nil, invalid("node: proxy-<id> or forward-<id>")
	}
	var uses []portUse
	add := func(port int, use string) {
		if port >= 1 && port <= 65535 {
			uses = append(uses, portUse{Port: port, Use: use})
		}
	}
	switch node.Kind {
	case agentcontrol.NodeKindProxy:
		if db.Migrator().HasTable(&model.NodeProtocol{}) {
			var protocols []model.NodeProtocol
			if err := db.Select("name", "type", "port").Where("node_id = ? AND enable = ?", node.ID, 1).Order("id ASC").Find(&protocols).Error; err != nil {
				return nil, err
			}
			for _, protocol := range protocols {
				add(protocol.Port, fmt.Sprintf("the inbound protocol %q (%s)", protocol.Name, protocol.Type))
			}
		}
	case agentcontrol.NodeKindForward:
		var rows []model.ForwardNode
		if err := db.Select("port", "api_port", "metrics_port").Where("id = ?", node.ID).Limit(1).Find(&rows).Error; err != nil {
			return nil, err
		}
		if len(rows) > 0 {
			add(rows[0].Port, "the forward node's port")
			add(rows[0].APIPort, "the forward node's management API")
			add(rows[0].MetricsPort, "the forward node's metrics endpoint")
		}
	}
	if node.Kind == agentcontrol.NodeKindProxy {
		more, err := proxyFeaturePorts(db, nodeRef, uint(node.ID))
		if err != nil {
			return nil, err
		}
		uses = append(uses, more...)
	}
	if db.Migrator().HasTable(&model.KernelForwardAllocation{}) {
		var hops []model.KernelForwardAllocation
		if err := db.Select("route_id", "port").Where("node_ref = ? AND released_at IS NULL", nodeRef).Order("route_id ASC, hop_index ASC").Find(&hops).Error; err != nil {
			return nil, err
		}
		for _, hop := range hops {
			add(int(hop.Port), fmt.Sprintf("the forwarding route %s", hop.RouteID))
		}
	}
	if db.Migrator().HasTable(&model.NodeNetwork{}) {
		var rows []model.NodeNetwork
		if err := db.Select("hop_port").Where("node_ref = ?", nodeRef).Limit(1).Find(&rows).Error; err != nil {
			return nil, err
		}
		if len(rows) > 0 {
			add(int(rows[0].HopPort), "the forwarding hop ingress")
		}
	}
	if db.Migrator().HasTable(&model.KernelForwardNode{}) {
		var rows []model.KernelForwardNode
		if err := db.Select("reserved_ports_json").Where("node_ref = ?", nodeRef).Limit(1).Find(&rows).Error; err != nil {
			return nil, err
		}
		if len(rows) > 0 && rows[0].ReservedPortsJSON != "" {
			var reserved []int
			if json.Unmarshal([]byte(rows[0].ReservedPortsJSON), &reserved) == nil {
				for _, port := range reserved {
					add(port, "a port the forwarding inventory reserves")
				}
			}
		}
	}
	return uses, nil
}

// checkNodePort refuses a legacy listen port that something else already
// listens on at nodeRef (ErrInvalid, naming the use).
func checkNodePort(db *gorm.DB, nodeRef string, port int) error {
	return checkNodePortFor(db, "listen_port", nodeRef, port)
}

// checkNodePortFor is checkNodePort for the field of the request named field.
func checkNodePortFor(db *gorm.DB, field, nodeRef string, port int) error {
	uses, err := nodeListenPorts(db, nodeRef)
	if err != nil {
		return err
	}
	for _, use := range uses {
		if use.Port == port {
			return invalid("%s: %d is already used on %s by %s", field, port, nodeRef, use.Use)
		}
	}
	return nil
}

// SuggestLegacyListenPort answers the port the form offers for a new legacy
// network: the first from DefaultLegacyListenPort up that no network in used
// listens on, that nothing in known (the other listening ports of the nodes
// that bridge legacy networks) uses, and that is not the region network port,
// the transition port or the responder port (responder and transition are
// the saved ones; the default ones are skipped as well, which the panel keeps
// free). It is 0 when no port is left. The form of the panel
// (web/src/components/forward/mesh/MeshLegacy.vue) makes the same choice from
// the saved settings and the legacy networks it lists.
func SuggestLegacyListenPort(used []int, responder, transition int, known []int) int {
	taken := map[int]bool{Port: true, DefaultTransitionPort: true, DefaultResponderPort: true, responder: true, transition: true}
	for _, port := range used {
		taken[port] = true
	}
	for _, port := range known {
		taken[port] = true
	}
	for port := DefaultLegacyListenPort; port <= maxLegacyListenPort; port++ {
		if !taken[port] {
			return port
		}
	}
	return 0
}

// SuggestListenPort is SuggestLegacyListenPort for the legacy networks and
// settings in db: the ports of the saved networks, the saved responder and
// transition ports, and every other port the nodes that already bridge a
// legacy network listen on.
func SuggestListenPort(ctx context.Context, db *gorm.DB) (int, error) {
	db = db.WithContext(ctx)
	settings, err := loadSettings(db)
	if err != nil {
		return 0, err
	}
	var used []int
	if err := db.Model(&model.MeshLegacyNetwork{}).Pluck("listen_port", &used).Error; err != nil {
		return 0, err
	}
	var refs []string
	if err := db.Model(&model.MeshLegacyBridge{}).Distinct("node_ref").Pluck("node_ref", &refs).Error; err != nil {
		return 0, err
	}
	if db.Migrator().HasTable(&model.MeshLegacyMember{}) {
		var memberRefs []string
		if err := db.Model(&model.MeshLegacyMember{}).Where("state <> ?", MemberMigrated).Distinct("node_ref").Pluck("node_ref", &memberRefs).Error; err != nil {
			return 0, err
		}
		refs = append(refs, memberRefs...)
	}
	var known []int
	for _, ref := range refs {
		uses, err := nodeListenPorts(db, ref)
		if err != nil {
			return 0, err
		}
		for _, use := range uses {
			known = append(known, use.Port)
		}
	}
	return SuggestLegacyListenPort(used, settings.ResponderPort, settings.TransitionPort, known), nil
}

// proxyFeaturePorts are the ports the panel's other features have on the
// proxy node nodeRef (id): reverse proxies, temporary proxies and L2 standby
// channels.
func proxyFeaturePorts(db *gorm.DB, nodeRef string, id uint) ([]portUse, error) {
	var uses []portUse
	add := func(port int, use string) {
		if port >= 1 && port <= 65535 {
			uses = append(uses, portUse{Port: port, Use: use})
		}
	}
	if db.Migrator().HasTable(&model.ReverseProxy{}) {
		var rows []model.ReverseProxy
		if err := db.Select("name", "entries_json", "listen_port", "http_port").Where("enabled = ?", true).Order("id ASC").Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, row := range rows {
			var entries []string
			if json.Unmarshal([]byte(row.EntriesJSON), &entries) != nil || !contains(entries, nodeRef) {
				continue
			}
			add(int(row.ListenPort), fmt.Sprintf("the reverse proxy %q", row.Name))
			add(int(row.HTTPPort), fmt.Sprintf("the reverse proxy %q (redirect)", row.Name))
		}
	}
	if db.Migrator().HasTable(&model.NodeTemporaryProxy{}) {
		var rows []model.NodeTemporaryProxy
		if err := db.Select("port").Where("node_id = ? AND closed_at IS NULL AND expires_at > ?", id, time.Now().UTC()).Order("id ASC").Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, row := range rows {
			add(row.Port, "a temporary proxy")
		}
	}
	if db.Migrator().HasTable(&model.L2Standby{}) {
		var rows []model.L2Standby
		if err := db.Select("tier", "relay_port").Where("exit_node_id = ?", id).Order("id ASC").Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, row := range rows {
			add(row.RelayPort, fmt.Sprintf("an L2 standby relay (%s)", row.Tier))
		}
	}
	return uses, nil
}

// MeshPort is a port the mesh listens on at a node.
type MeshPort struct {
	Port int
	Use  string
}

// MeshPorts answers the ports the mesh uses on nodeRef that other features
// must keep off: the listen port of each legacy network the node bridges or is a delivered member of,
// and, when the node is in the mesh, the transition port. The region network
// port and the responder port are not listed. A database without the mesh
// tables answers none.
func MeshPorts(db *gorm.DB, nodeRef string) ([]MeshPort, error) {
	if !db.Migrator().HasTable(&model.MeshLegacyBridge{}) || !db.Migrator().HasTable(&model.MeshLegacyNetwork{}) {
		return nil, nil
	}
	var answer []MeshPort
	var bridges []model.MeshLegacyBridge
	if err := db.Select("legacy_network_id").Where("node_ref = ?", nodeRef).Find(&bridges).Error; err != nil {
		return nil, err
	}
	ids := make([]uint, 0, len(bridges))
	for _, bridge := range bridges {
		ids = append(ids, bridge.LegacyNetworkID)
	}
	delivering, err := deliveredMemberRows(db, nodeRef, 0)
	if err != nil {
		return nil, err
	}
	for _, member := range delivering {
		ids = append(ids, member.LegacyID)
	}
	if len(ids) > 0 {
		var networks []model.MeshLegacyNetwork
		if err := db.Select("code", "listen_port").Where("id IN ?", ids).Order("id ASC").Find(&networks).Error; err != nil {
			return nil, err
		}
		for _, network := range networks {
			answer = append(answer, MeshPort{Port: network.ListenPort, Use: fmt.Sprintf("the mesh legacy network %q", network.Code)})
		}
	}
	if db.Migrator().HasTable(&model.MeshMember{}) && db.Migrator().HasTable(&model.MeshSettings{}) {
		var members int64
		if err := db.Model(&model.MeshMember{}).Where("node_ref = ?", nodeRef).Count(&members).Error; err != nil {
			return nil, err
		}
		if members > 0 {
			settings, err := loadSettings(db)
			if err != nil {
				return nil, err
			}
			answer = append(answer, MeshPort{Port: settings.TransitionPort, Use: "the mesh transition port"})
		}
	}
	return answer, nil
}

// MeshPortUse answers what the mesh uses port for on nodeRef (a phrase that
// names it), empty when it does not use it.
func MeshPortUse(db *gorm.DB, nodeRef string, port int) (string, error) {
	ports, err := MeshPorts(db, nodeRef)
	if err != nil {
		return "", err
	}
	for _, use := range ports {
		if use.Port == port {
			return use.Use, nil
		}
	}
	return "", nil
}
