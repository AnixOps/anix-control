package meshregion

import (
	"encoding/json"
	"slices"
	"sort"
	"time"

	"github.com/AnixOps/anix-control/sdk/agentcontrol"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"gorm.io/gorm"
)

// FeatureAddressAllocations lets a kernel read address evidence for a managed
// network. This evidence is only for reporting, separate from native_keys.
const FeatureAddressAllocations = "mesh_address_allocations"

// AddressAllocationsField names the optional managed network evidence.
const AddressAllocationsField = "address_allocations"

type addressAllocationEntry struct {
	Address   string `json:"address"`
	Allocated bool   `json:"allocated"`
}

type addressAllocations struct {
	Subnet     string                   `json:"subnet"`
	ValidUntil int64                    `json:"valid_until"`
	Entries    []addressAllocationEntry `json:"entries"`
}

type addressEvidenceNetwork struct {
	region  model.MeshRegion
	address string
	config  map[string]any
}

// addAddressAllocations uses only this reporter's latest status. The query for
// allocations looks up the observed addresses via the region/address indexes.
// A refresh also reads the current claims, so an assignment change takes
// effect without waiting for the reporter to see the same address again.
func addAddressAllocations(db *gorm.DB, ref string, deviceID uint, networks []addressEvidenceNetwork, now time.Time) error {
	sections := make(map[string]*addressAllocations)
	err := addressSnapshot(db, func(tx *gorm.DB) error {
		status, err := latestStatus(tx, ref)
		if err != nil {
			return err
		}
		if status.Payload == "" || (deviceID == 0 && !reportsAddressAllocations(status.Payload)) {
			return nil
		}
		for _, network := range networks {
			section, err := addressAllocationsFor(tx, ref, deviceID, network, status, now)
			if err != nil {
				return err
			}
			if section != nil {
				sections[network.region.Code] = section
			}
		}
		if deviceID == 0 && len(sections) > 0 {
			keepAddressDeadlines(tx, ref, sections, now)
		}
		return nil
	})
	if err != nil {
		return err
	}
	// Keep the optional sections within the size already allowed for a mesh
	// status report, even on a boundary node with many regional networks.
	remaining := agentcontrol.MaxPackageReportPayloadBytes
	for _, network := range networks {
		section := sections[network.region.Code]
		if section == nil {
			continue
		}
		encoded, err := json.Marshal(section)
		if err != nil {
			return err
		}
		cost := len(encoded) + len(AddressAllocationsField) + 4
		if cost <= remaining {
			remaining -= cost
			network.config[AddressAllocationsField] = section
		}
	}
	return nil
}

// Only the Agent's kernel capabilities advertise support for this field.
func reportsAddressAllocations(payload string) bool {
	var report struct {
		KernelFeatures []string `json:"kernel_features"`
	}
	return json.Unmarshal([]byte(payload), &report) == nil && featureSet(report.KernelFeatures)[FeatureAddressAllocations]
}

func addressAllocationsFor(tx *gorm.DB, ref string, deviceID uint, network addressEvidenceNetwork, status model.MeshStatus, now time.Time) (*addressAllocations, error) {
	prefix, report := currentRegionalReport(status, network.region, now)
	if report == nil || network.address == "" || reportedRegionalAddress(report.Address, prefix) != network.address {
		return nil, nil
	}
	deadline := status.ReceivedAt.Add(statusFresh)
	if limit := now.Add(statusFresh); deadline.After(limit) {
		deadline = limit
	}
	if deadline.Unix() <= now.Unix() {
		return nil, nil
	}
	seen := map[string]bool{network.address: true}
	var peers []string
	for _, peer := range report.Peers {
		address := reportedRegionalAddress(peer.Address, prefix)
		if address != "" && !seen[address] {
			seen[address] = true
			peers = append(peers, address)
		}
	}
	sort.Strings(peers)
	if len(peers) > maxReportPeers {
		peers = peers[:maxReportPeers]
	}
	// Verify the reporter still has its own address in the enabled region.
	// Delivery and the report must describe the same regional assignment.
	region := tx.Model(&model.MeshRegion{}).Select("id").
		Where("id = ? AND enabled = ? AND code = ? AND cidr = ?", network.region.ID, true, network.region.Code, network.region.CIDR)
	own := tx.Where("region_id IN (?) AND address = ?", region, network.address)
	if deviceID != 0 {
		// Revoking a token preserves the stored device status for history.
		// Only a report from the current credential's lifetime is evidence.
		token := tx.Model(&model.MeshDeviceToken{}).Select("1").
			Where("device_id = ? AND created_at <= ?", deviceID, status.ReceivedAt)
		own = own.Model(&model.MeshDevice{}).Where("id = ? AND EXISTS (?)", deviceID, token)
	} else {
		own = own.Model(&model.MeshMember{}).Where("node_ref = ?", ref)
	}
	var owned int64
	if err := own.Count(&owned).Error; err != nil || owned == 0 {
		return nil, err
	}
	section := &addressAllocations{Subnet: prefix.String(), ValidUntil: deadline.Unix(), Entries: make([]addressAllocationEntry, 1, len(peers)+1)}
	section.Entries[0] = addressAllocationEntry{Address: network.address, Allocated: true}
	if len(peers) == 0 {
		return section, nil
	}
	var members, devices []string
	if err := tx.Model(&model.MeshMember{}).Where("region_id = ? AND address IN ?", network.region.ID, peers).Pluck("address", &members).Error; err != nil {
		return nil, err
	}
	if err := tx.Model(&model.MeshDevice{}).Where("region_id = ? AND address IN ?", network.region.ID, peers).Pluck("address", &devices).Error; err != nil {
		return nil, err
	}
	allocated := make(map[string]bool, len(members)+len(devices))
	for _, address := range members {
		allocated[address] = true
	}
	for _, address := range devices {
		allocated[address] = true
	}
	for _, address := range peers {
		section.Entries = append(section.Entries, addressAllocationEntry{Address: address, Allocated: allocated[address]})
	}
	return section, nil
}

// Keep a still-useful deadline when the classifications did not change. The
// existing session refresh runs each minute, so it can renew stable evidence
// without creating a desired-config revision for each identical report.
func keepAddressDeadlines(db *gorm.DB, ref string, sections map[string]*addressAllocations, now time.Time) {
	raw, found, err := storedMesh(db, ref)
	if err != nil || !found {
		return
	}
	var previous struct {
		Networks []struct {
			ID          string              `json:"id"`
			Kind        string              `json:"kind"`
			Allocations *addressAllocations `json:"address_allocations"`
		} `json:"networks"`
	}
	if json.Unmarshal(raw, &previous) != nil {
		return
	}
	for _, network := range previous.Networks {
		current, old := sections[network.ID], network.Allocations
		if network.Kind == KindManaged && current != nil && old != nil &&
			old.ValidUntil > now.Add(time.Minute).Unix() && old.ValidUntil <= current.ValidUntil &&
			current.Subnet == old.Subnet && slices.Equal(current.Entries, old.Entries) {
			current.ValidUntil = old.ValidUntil
		}
	}
}
