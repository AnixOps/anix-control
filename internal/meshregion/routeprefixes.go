package meshregion

import (
	"errors"
	"fmt"
	"log/slog"

	"github.com/AnixOps/anix-control/v5/internal/model"
	"gorm.io/gorm"
)

// maxRoutePrefixes is how many prefixes a node carries in one network: the
// route info of the kernel holds at most 256 (field 5), and a configuration
// over it makes the kernel refuse the whole mesh configuration. The count of
// a node in a network is its subnets.advertise plus the host groups of the
// network of which it is the gateway or the backup gateway.
const maxRoutePrefixes = 256

// ErrRoutePrefixesExceeded reports a change after which a node would carry
// more than maxRoutePrefixes prefixes in a network. It is an ErrConflict;
// the handler answers it as 409 mesh_route_prefixes_exceeded.
var ErrRoutePrefixesExceeded = fmt.Errorf("%w: too many route prefixes", ErrConflict)

// WarningRoutePrefixesExceeded: a warning of a member row. The node would
// carry more than maxRoutePrefixes prefixes in one network (advertised
// ranges plus host groups it is gateway or backup of), so its whole mesh
// configuration is held (mesh_config_held too) until a range or a host group
// is removed.
const WarningRoutePrefixesExceeded = "route_prefixes_exceeded"

// routePrefixes counts the prefixes a node carries in a network: the
// advertised ones and the host groups it is gateway or backup gateway of
// (the groups the network lists for it).
func routePrefixes(advertise, hostGroups int) int {
	return advertise + hostGroups
}

// boundaryAdvertise are the ranges of the other regions a boundary node
// advertises in the network of region.
func boundaryAdvertise(regions []model.MeshRegion, region model.MeshRegion, boundary bool) []string {
	advertise := []string{}
	if boundary {
		for _, other := range regions {
			if other.ID != region.ID {
				advertise = append(advertise, other.CIDR)
			}
		}
	}
	return advertise
}

// groupsOfInstance counts the host groups of a network's section in which
// the instance is the gateway or the backup gateway. A node that has not
// reported an instance id is named by none.
func groupsOfInstance(groups []map[string]any, instance string) int {
	if instance == "" {
		return 0
	}
	count := 0
	for _, group := range groups {
		if group["gateway"] == instance || group["backup_gateway"] == instance {
			count++
		}
	}
	return count
}

// holdOverRoutePrefixes holds the node's whole mesh configuration (the same
// ErrConfigHeld as for a key that cannot be unsealed) when it would carry too
// many prefixes in the network of region: the kernel would refuse it, and
// dropping or cutting prefixes would change what the mesh routes. The
// configuration the node has stays.
func holdOverRoutePrefixes(node string, region model.MeshRegion, count int) error {
	if count <= maxRoutePrefixes {
		return nil
	}
	slog.Warn("mesh: the node's mesh configuration is held, it would carry too many route prefixes in a network", "node", node, "region", region.Code, "prefixes", count, "limit", maxRoutePrefixes)
	return fmt.Errorf("%w: %s would carry %d route prefixes in region %q, at most %d", ErrConfigHeld, node, count, region.Code, maxRoutePrefixes)
}

// checkRoutePrefixes refuses a change after which one of the nodes carries
// more than maxRoutePrefixes prefixes in a network of its memberships, in the
// transaction of the change. A node whose legacy network key does not open is
// not counted here: its configuration is held anyway.
func checkRoutePrefixes(tx *gorm.DB, nodeRefs ...string) error {
	done := map[string]bool{}
	for _, ref := range nodeRefs {
		if done[ref] {
			continue
		}
		done[ref] = true
		if err := checkNodeRoutePrefixes(tx, ref); err != nil {
			return err
		}
	}
	return nil
}

func checkNodeRoutePrefixes(tx *gorm.DB, ref string) error {
	var own []model.MeshMember
	if err := tx.Where("node_ref = ?", ref).Find(&own).Error; err != nil {
		return err
	}
	if len(own) == 0 {
		return nil
	}
	var regions []model.MeshRegion
	if err := tx.Where("enabled = ?", true).Order("sort ASC, id ASC").Find(&regions).Error; err != nil {
		return err
	}
	boundary := false
	for _, member := range own {
		boundary = boundary || (member.Home && member.Boundary)
	}
	var groups []model.MeshHostGroup
	if err := tx.Where("gateway_ref = ? OR standby_ref = ?", ref, ref).Find(&groups).Error; err != nil {
		return err
	}
	homes, err := homeRegions(tx)
	if err != nil {
		return err
	}
	for _, region := range regions {
		var member *model.MeshMember
		for i := range own {
			if own[i].RegionID == region.ID {
				member = &own[i]
			}
		}
		if member == nil {
			continue
		}
		advertise := boundaryAdvertise(regions, region, boundary)
		if member.Home {
			deliveries, err := legacyDeliveries(tx, ref)
			if errors.Is(err, ErrConfigHeld) {
				return nil
			}
			if err != nil {
				return err
			}
			advertise = mergeAdvertise(advertise, legacyHomeAdvertise(deliveries))
		}
		hosted := 0
		for _, group := range groups {
			if homes[group.GatewayRef] == region.ID {
				hosted++
			}
		}
		if count := routePrefixes(len(advertise), hosted); count > maxRoutePrefixes {
			name := ref
			if info, err := lookupNode(tx, ref); err == nil && info.name != "" {
				name = fmt.Sprintf("%s (%s)", info.name, ref)
			}
			return fmt.Errorf("%w: node %s carries %d route prefixes in network %q (%d advertised, %d host groups), at most %d", ErrRoutePrefixesExceeded, name, count, region.Code, len(advertise), hosted, maxRoutePrefixes)
		}
	}
	return nil
}

// nodesOverRoutePrefixes answers the nodes (by node ref) whose mesh
// configuration is held for carrying too many prefixes. An upper bound that
// needs no further query (every other region, every legacy range and business
// subnet of the networks the node bridges, every host group it is named in)
// leaves out the nodes that cannot be over; the rest are counted exactly.
func nodesOverRoutePrefixes(db *gorm.DB, regions []model.MeshRegion, members []model.MeshMember) (map[string]bool, error) {
	enabled := 0
	for _, region := range regions {
		if region.Enabled {
			enabled++
		}
	}
	bound := map[string]int{}
	var groups []model.MeshHostGroup
	if err := db.Find(&groups).Error; err != nil {
		return nil, err
	}
	for _, group := range groups {
		bound[group.GatewayRef]++
		if group.StandbyRef != nil {
			bound[*group.StandbyRef]++
		}
	}
	var bridges []model.MeshLegacyBridge
	if err := db.Find(&bridges).Error; err != nil {
		return nil, err
	}
	var networks []model.MeshLegacyNetwork
	if err := db.Find(&networks).Error; err != nil {
		return nil, err
	}
	ranges := map[uint]int{}
	for _, network := range networks {
		ranges[network.ID] = 1 + len(splitSubnets(network.Subnets))
	}
	for _, bridge := range bridges {
		bound[bridge.NodeRef] += ranges[bridge.LegacyNetworkID]
	}
	over := map[string]bool{}
	for _, member := range members {
		if over[member.NodeRef] || enabled+bound[member.NodeRef] <= maxRoutePrefixes {
			continue
		}
		err := checkNodeRoutePrefixes(db, member.NodeRef)
		if errors.Is(err, ErrRoutePrefixesExceeded) {
			over[member.NodeRef] = true
		} else if err != nil {
			return nil, err
		}
	}
	return over, nil
}
