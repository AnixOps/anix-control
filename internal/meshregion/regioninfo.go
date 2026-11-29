package meshregion

import (
	"log/slog"
	"net/netip"
	"sort"

	"github.com/AnixOps/anix-control/v5/internal/model"
	"gorm.io/gorm"
)

// The bounds of the network's "region_info" (mesh-module.md): the kernel
// rejects a configuration with more.
const (
	maxRegionInfoDirectory = 256
	maxRegionInfoBorders   = 64
)

// regionInfo is the "region_info" of the managed network of region, whose
// virtual segment is prefix (spec section 15.6 item 8): the region's code,
// the directory of every enabled region (the region itself included) with its
// virtual subnet, and the virtual addresses of the boundary nodes in this
// network (its own and those of other regions, chosen as its peers are).
// It is display information only: no route, advertisement or access rule
// follows from it. A device gets it when its kernel lists
// mesh_region_info, an Agent node always (the Agent passes it on only to a
// kernel that lists it); a legacy network never has one.
func regionInfo(db *gorm.DB, region model.MeshRegion, prefix netip.Prefix) (map[string]any, error) {
	var regions []model.MeshRegion
	if err := db.Where("enabled = ?", true).Order("code ASC").Find(&regions).Error; err != nil {
		return nil, err
	}
	type entry struct {
		code   string
		subnet string
	}
	segment := prefix.Masked().String()
	entries := make([]entry, 0, len(regions)+1)
	seen := false
	for _, other := range regions {
		if other.ID == region.ID {
			// The region itself lists the network's own segment.
			seen = true
			entries = append(entries, entry{other.Code, segment})
			continue
		}
		subnet, err := netip.ParsePrefix(other.CIDR)
		if err != nil || !subnet.Addr().Is4() {
			continue
		}
		entries = append(entries, entry{other.Code, subnet.Masked().String()})
	}
	if !seen {
		entries = append(entries, entry{region.Code, segment})
	}
	// Byte order of the code, whatever the database collation says.
	sort.Slice(entries, func(i, j int) bool { return entries[i].code < entries[j].code })
	if len(entries) > maxRegionInfoDirectory {
		slog.Warn("mesh: the region directory of region_info is cut", "region", region.Code, "regions", len(entries), "kept", maxRegionInfoDirectory)
		// The region itself stays; the last other regions go.
		kept := make([]entry, 0, maxRegionInfoDirectory)
		spare := len(entries) - maxRegionInfoDirectory
		for i := len(entries) - 1; i >= 0; i-- {
			if spare > 0 && entries[i].code != region.Code {
				spare--
				entries[i].code = ""
			}
		}
		for _, item := range entries {
			if item.code != "" {
				kept = append(kept, item)
			}
		}
		entries = kept
	}
	directory := make([]map[string]any, 0, len(entries))
	for _, item := range entries {
		directory = append(directory, map[string]any{"code": item.code, "subnet": item.subnet})
	}
	var borders []model.MeshMember
	// The boundary nodes of the network, as its peers are chosen: the
	// region's own boundary nodes (a home row with the flag) and the
	// boundary nodes of other regions in it (a row that is not a home row).
	if err := db.Where("region_id = ? AND (home = ? OR boundary = ?)", region.ID, false, true).Find(&borders).Error; err != nil {
		return nil, err
	}
	addresses := make([]netip.Addr, 0, len(borders))
	taken := map[netip.Addr]bool{}
	for _, border := range borders {
		address, err := netip.ParseAddr(border.Address)
		if err != nil || !address.Is4() || !prefix.Contains(address) || taken[address] {
			continue
		}
		taken[address] = true
		addresses = append(addresses, address)
	}
	sort.Slice(addresses, func(i, j int) bool { return addresses[i].Less(addresses[j]) })
	if len(addresses) > maxRegionInfoBorders {
		addresses = addresses[:maxRegionInfoBorders]
	}
	border := make([]string, 0, len(addresses))
	for _, address := range addresses {
		border = append(border, address.String())
	}
	return map[string]any{"code": region.Code, "directory": directory, "border_addresses": border}, nil
}
