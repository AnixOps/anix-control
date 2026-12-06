package kernelforward

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"

	"github.com/AnixOps/anix-control/sdk/agentcontrol"
	forwardv1 "github.com/AnixOps/anix-control/sdk/api/forward/v1"
	networkv1 "github.com/AnixOps/anix-control/sdk/api/network/v1"
	"github.com/AnixOps/anix-control/sdk/forward/validate"
	"github.com/AnixOps/anix-control/v5/internal/bigcloud"
	"gorm.io/gorm"
)

// Big-cloud nodes (internal/bigcloud) run only the Agent and forward with
// its nftables: a route's hop on one is ENGINE_NFTABLES, and the DNAT rules
// the machine already holds are adopted as routes.

// CodeBigCloudEngine: a hop that names a big-cloud node uses an engine other
// than ENGINE_NFTABLES. It is a precondition (the node cannot host the hop),
// not a malformed field.
const CodeBigCloudEngine validate.Code = "big_cloud_requires_nftables"

// Labels of an adopted route.
const (
	// OriginLabel is the route label that says where the route came from;
	// a route an administrator wrote has none.
	OriginLabel = "origin"
	// OriginAdopted marks a route made from a rule the node already held.
	OriginAdopted = "adopted"
	// AdoptedNodeLabel names the node the rule was found on.
	AdoptedNodeLabel = "adopted-node"
)

// bigCloudViolations refuses a hop on a big-cloud node whose engine is not
// ENGINE_NFTABLES.
func bigCloudViolations(tx *gorm.DB, route *forwardv1.Route) ([]validate.Violation, error) {
	refs, err := bigcloud.Refs(tx)
	if err != nil || len(refs) == 0 {
		return nil, err
	}
	var out []validate.Violation
	for i, hop := range route.GetHops() {
		if hop.GetEngine() == forwardv1.Engine_ENGINE_NFTABLES {
			continue
		}
		for _, ref := range hop.GetNodeRefs() {
			if refs[ref] {
				out = append(out, validate.Violation{
					Field: fmt.Sprintf("hops[%d].engine", i), Code: CodeBigCloudEngine,
					Message: fmt.Sprintf("%s is a big-cloud node: its hops must use ENGINE_NFTABLES", ref),
				})
				break
			}
		}
	}
	return out, nil
}

// checkBigCloud refuses route when a hop on a big-cloud node does not use
// ENGINE_NFTABLES.
func checkBigCloud(tx *gorm.DB, route *forwardv1.Route) error {
	violations, err := bigCloudViolations(tx, route)
	if err != nil {
		return err
	}
	if len(violations) > 0 {
		return refused(routeViolations(route.GetId(), violations), route.GetId())
	}
	return nil
}

// usesPort tells whether route listens on port on node: the entry's listen
// port, or a later hop's port (the listen port when 0).
func usesPort(route *forwardv1.Route, node string, port uint32) bool {
	for i, hop := range route.GetHops() {
		on := false
		for _, ref := range hop.GetNodeRefs() {
			on = on || ref == node
		}
		if !on {
			continue
		}
		hopPort := route.GetListen().GetPort()
		if i > 0 && hop.GetPort() != 0 {
			hopPort = hop.GetPort()
		}
		if hopPort == port {
			return true
		}
	}
	return false
}

// adoption is one rule of a node, with the protocols that share its port and
// target.
type adoption struct {
	port, toPort uint32
	toHost       string
	udp, tcp     bool
}

// adoptions answers the rules to adopt for node from its foreign DNAT rules:
// the ones whose port no stored route uses on the node, tcp and udp of the
// same port and target in one entry. A port with two targets keeps the first
// in order (tcp before udp, then by host).
func adoptions(node string, firewall *networkv1.HostFirewall, routes []storedRoute) []adoption {
	byPort := map[uint32][]*networkv1.ForeignDnat{}
	for _, rule := range firewall.GetForeignDnats() {
		byPort[rule.GetPort()] = append(byPort[rule.GetPort()], rule)
	}
	ports := make([]uint32, 0, len(byPort))
	for port := range byPort {
		ports = append(ports, port)
	}
	sort.Slice(ports, func(i, j int) bool { return ports[i] < ports[j] })
	var out []adoption
	for _, port := range ports {
		taken := false
		for _, stored := range routes {
			taken = taken || usesPort(stored.route, node, port)
		}
		if taken {
			continue
		}
		rules := byPort[port]
		sort.SliceStable(rules, func(i, j int) bool {
			a, b := rules[i], rules[j]
			if a.GetProtocol() != b.GetProtocol() {
				return a.GetProtocol() < b.GetProtocol()
			}
			if a.GetToHost() != b.GetToHost() {
				return a.GetToHost() < b.GetToHost()
			}
			return a.GetToPort() < b.GetToPort()
		})
		first := rules[0]
		item := adoption{port: port, toHost: first.GetToHost(), toPort: first.GetToPort()}
		for _, rule := range rules {
			if rule.GetToHost() != item.toHost || rule.GetToPort() != item.toPort {
				continue
			}
			item.tcp = item.tcp || rule.GetProtocol() == "tcp"
			item.udp = item.udp || rule.GetProtocol() == "udp"
		}
		out = append(out, item)
	}
	return out
}

func (a adoption) protocol() forwardv1.L4Protocol {
	switch {
	case a.tcp && a.udp:
		return forwardv1.L4Protocol_L4_PROTOCOL_TCP_UDP
	case a.udp:
		return forwardv1.L4Protocol_L4_PROTOCOL_UDP
	}
	return forwardv1.L4Protocol_L4_PROTOCOL_TCP
}

// AdoptForeignDnats makes a forward route of each DNAT rule that a
// big-cloud node's Agent reported in an nft table it does not own, when no
// stored route uses the rule's port on the node: one entry hop on the node
// (ENGINE_NFTABLES) listening on the port, dialling the rule's target, with
// the labels OriginLabel and AdoptedNodeLabel. A port a route uses is never
// adopted, and a route is never removed when its rule disappears. It does
// nothing while the feature is off or for a node that is not a big-cloud
// node, and answers the number of routes made. A rule's target host is never
// logged above debug level.
func (s *Service) AdoptForeignDnats(ctx context.Context, node agentcontrol.AgentNode, status *networkv1.NetworkStatus) (int, error) {
	firewall := status.GetHostFirewall()
	if len(firewall.GetForeignDnats()) == 0 || node.Kind != agentcontrol.NodeKindProxy {
		return 0, nil
	}
	db, err := s.db(ctx)
	if err != nil {
		return 0, err
	}
	if big, err := bigcloud.Is(db, node.String()); err != nil || !big {
		return 0, err
	}
	routes, err := loadRoutes(db)
	if err != nil {
		return 0, err
	}
	made := 0
	for _, item := range adoptions(node.String(), firewall, routes) {
		route := &forwardv1.Route{
			Owner:  "admin",
			Name:   fmt.Sprintf("%s:%d", node.String(), item.port),
			Listen: &forwardv1.Listen{Port: item.port, Protocol: item.protocol()},
			Hops: []*forwardv1.Hop{{
				Role: forwardv1.HopRole_HOP_ROLE_ENTRY, Engine: forwardv1.Engine_ENGINE_NFTABLES, NodeRefs: []string{node.String()},
			}},
			Targets: []*forwardv1.Target{{Host: item.toHost, Port: item.toPort}},
			// The target is whatever the machine already forwards to, often
			// a private address of the provider's network.
			Policy: &forwardv1.Policy{TargetPolicy: forwardv1.TargetPolicy_TARGET_POLICY_ALLOW_PRIVATE},
			Labels: map[string]string{OriginLabel: OriginAdopted, AdoptedNodeLabel: node.String()},
		}
		// A fresh request id each time: a route that was deleted is adopted
		// again if its rule is still there.
		if _, err := s.CreateRoute(ctx, "adopt-"+newULID(s.now()), route); err != nil {
			attrs := []any{"component", "kernel-forward", "node", node.String(), "port", item.port}
			var refusal *RefusedError
			if errors.As(err, &refusal) {
				for _, v := range refusal.Violations {
					attrs = append(attrs, "violation", string(v.Code)+" "+v.Field)
				}
			}
			slog.Warn("kernel forward: a rule of a big-cloud node was not adopted", attrs...)
			continue
		}
		made++
		slog.Info("kernel forward: adopted a rule of a big-cloud node", "component", "kernel-forward", "node", node.String(),
			"port", item.port, "tcp", item.tcp, "udp", item.udp)
	}
	return made, nil
}
