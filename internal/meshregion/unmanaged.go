package meshregion

import (
	"database/sql"
	"encoding/json"
	"net/netip"
	"sort"
	"strings"
	"time"

	"github.com/AnixOps/anix-control/v5/internal/model"
	"gorm.io/gorm"
	"gorm.io/plugin/dbresolver"
)

// WarningAddressUnmanaged marks a reported peer in a regional network whose
// virtual address has no current Control allocation in that region.
const WarningAddressUnmanaged = "address_unmanaged"

// addressSnapshot keeps reports and both allocation tables on one committed
// snapshot, including during moves and reassignments. SQLite's reader uses
// deferred transactions, so it does not take the writer lock.
func addressSnapshot(db *gorm.DB, read func(*gorm.DB) error) error {
	if db.Name() == "postgres" {
		return db.Transaction(read, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	}
	return db.Clauses(dbresolver.Read).Transaction(read)
}

// regionAllocations indexes fixed member addresses and all assigned device
// addresses, including full nodes and allocations awaiting enrollment.
func regionAllocations(members []model.MeshMember, devices []model.MeshDevice) map[uint]map[string]bool {
	allocated := map[uint]map[string]bool{}
	add := func(regionID uint, address string) {
		if allocated[regionID] == nil {
			allocated[regionID] = map[string]bool{}
		}
		allocated[regionID][address] = true
	}
	for _, member := range members {
		add(member.RegionID, member.Address)
	}
	for _, device := range devices {
		if device.Address != nil {
			add(device.RegionID, *device.Address)
		}
	}
	return allocated
}

func unmanagedPeerAddresses(status model.MeshStatus, region model.MeshRegion, allocated map[string]bool, now time.Time) []string {
	prefix, report := currentRegionalReport(status, region, now)
	if report == nil {
		return nil
	}
	var addresses []string
	seen := map[string]bool{}
	for _, peer := range report.Peers {
		text := reportedRegionalAddress(peer.Address, prefix)
		if text != "" && !allocated[text] && !seen[text] {
			addresses = append(addresses, text)
			seen[text] = true
		}
	}
	sort.Strings(addresses)
	return addresses
}

func currentRegionalReport(status model.MeshStatus, region model.MeshRegion, now time.Time) (netip.Prefix, *reportedNet) {
	if !region.Enabled || isLegacyLocalID(region.Code) || status.ReceivedAt.IsZero() ||
		now.Sub(status.ReceivedAt) > statusFresh || reportedHeld(status.Payload) {
		return netip.Prefix{}, nil
	}
	prefix, err := netip.ParsePrefix(region.CIDR)
	if err != nil || !prefix.Addr().Is4() || prefix != prefix.Masked() {
		return netip.Prefix{}, nil
	}
	networks := reportedNets(status.Payload)
	var matched *reportedNet
	for i := range networks {
		if networks[i].ID == region.Code {
			if matched != nil {
				return netip.Prefix{}, nil
			}
			matched = &networks[i]
		}
	}
	if matched == nil || !matched.Running {
		return netip.Prefix{}, nil
	}
	if matched.Kind != nil {
		var kind string
		if json.Unmarshal(matched.Kind, &kind) != nil || kind != "managed" {
			return netip.Prefix{}, nil
		}
	}
	return prefix, matched
}

func reportedRegionalAddress(raw string, prefix netip.Prefix) string {
	raw = strings.TrimSpace(raw)
	address, err := netip.ParseAddr(raw)
	if err != nil {
		withPrefix, err := netip.ParsePrefix(raw)
		if err != nil {
			return ""
		}
		address = withPrefix.Addr()
	}
	// A peer outside this virtual range may be reached through a region
	// boundary. Its presence here is insufficient to classify it.
	if !prefix.Contains(address) || address == prefix.Addr() || address == broadcastOf(prefix) {
		return ""
	}
	return address.String()
}
