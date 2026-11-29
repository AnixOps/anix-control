package meshregion

import (
	"encoding/json"
	"fmt"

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
//     (v4_kernel_forward_node.reserved_ports_json).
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
	uses, err := nodeListenPorts(db, nodeRef)
	if err != nil {
		return err
	}
	for _, use := range uses {
		if use.Port == port {
			return invalid("listen_port: %d is already used on %s by %s", port, nodeRef, use.Use)
		}
	}
	return nil
}

// SuggestLegacyListenPort answers the port the form offers for a new legacy
// network: the first from DefaultLegacyListenPort up that no network in used
// listens on and that is not the region network port, the transition port or
// the responder port (responder, and the default one, which the panel keeps
// free as well). It is 0 when no port is left. The form of the panel
// (web/src/components/forward/mesh/MeshLegacy.vue) makes the same choice with
// the same fixed ports.
func SuggestLegacyListenPort(used []int, responder int) int {
	taken := map[int]bool{Port: true, DefaultTransitionPort: true, DefaultResponderPort: true, responder: true}
	for _, port := range used {
		taken[port] = true
	}
	for port := DefaultLegacyListenPort; port <= maxLegacyListenPort; port++ {
		if !taken[port] {
			return port
		}
	}
	return 0
}
