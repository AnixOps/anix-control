package meshregion

import (
	"encoding/json"
	"regexp"

	"github.com/AnixOps/anix-control/v5/internal/model"
	"gorm.io/gorm"
)

// Local legacy networks: a node whose Agent keeps the network that the
// installer on the host configured reports it in "mesh.status" next to the
// panel's networks, with the id "legacy-local" ("legacy-local-2", ... when
// the panel delivered an item of the same id) and the alert
// "legacy_network_unmanaged". The panel did not deliver it, so it is shown
// on the node and counted nowhere: not in a region, not in
// bridges_by_region, not in a bridge's online count, and never an error.
// agent-contract.md section 3.

const (
	// AlertLegacyNetworkUnmanaged is the alert on a kept local network. On a
	// network the panel delivered it means the Agent could not read the local
	// configuration (detail "local configuration unreadable").
	AlertLegacyNetworkUnmanaged = "legacy_network_unmanaged"
	// WarningLocalLegacyConfigUnreadable: the node's local legacy
	// configuration could not be read, so nothing of it is kept or reported.
	WarningLocalLegacyConfigUnreadable = "local_legacy_config_unreadable"
)

var legacyLocalPattern = regexp.MustCompile(`^legacy-local(-[0-9]+)?$`)

// isLegacyLocalID tells whether id is the id of a kept local legacy network.
func isLegacyLocalID(id string) bool { return legacyLocalPattern.MatchString(id) }

// LocalLegacyAlert is an alert of a kept local network, as reported.
type LocalLegacyAlert struct {
	Code    string `json:"code"`
	Address string `json:"address"`
	Peer    string `json:"peer"`
	Detail  string `json:"detail"`
}

// LocalLegacy is a local legacy network a node keeps, as it reported it.
type LocalLegacy struct {
	ID      string             `json:"id"`
	Running bool               `json:"running"`
	Address string             `json:"address"`
	Alerts  []LocalLegacyAlert `json:"alerts"`
}

// localLegacy reads the kept local networks a "mesh.status" payload reports
// (ids matching isLegacyLocalID and not in delivered, the ids the panel
// delivered to the node), and whether a delivered network carries the alert
// that the local configuration is unreadable.
func localLegacy(payload string, delivered map[string]bool) (items []LocalLegacy, unreadable bool) {
	items = []LocalLegacy{}
	var shape struct {
		Networks []struct {
			ID      string             `json:"id"`
			Running bool               `json:"running"`
			Address string             `json:"address"`
			Alerts  []LocalLegacyAlert `json:"alerts"`
		} `json:"networks"`
	}
	if json.Unmarshal([]byte(payload), &shape) != nil {
		return items, false
	}
	for _, network := range shape.Networks {
		if delivered[network.ID] {
			for _, alert := range network.Alerts {
				unreadable = unreadable || alert.Code == AlertLegacyNetworkUnmanaged
			}
			continue
		}
		if !isLegacyLocalID(network.ID) {
			continue
		}
		item := LocalLegacy{ID: network.ID, Running: network.Running, Address: network.Address, Alerts: network.Alerts}
		if item.Alerts == nil {
			item.Alerts = []LocalLegacyAlert{}
		}
		items = append(items, item)
	}
	return items, unreadable
}

// deliveredIDs answers, by node, the ids of the networks the panel delivers
// to it: its region codes and the codes of the legacy networks it bridges.
func deliveredIDs(db *gorm.DB, members []model.MeshMember, codes map[uint]string) (map[string]map[string]bool, error) {
	answer := map[string]map[string]bool{}
	add := func(ref, id string) {
		if answer[ref] == nil {
			answer[ref] = map[string]bool{}
		}
		answer[ref][id] = true
	}
	for _, member := range members {
		add(member.NodeRef, codes[member.RegionID])
	}
	var networks []model.MeshLegacyNetwork
	if err := db.Find(&networks).Error; err != nil {
		return nil, err
	}
	legacyCodes := map[uint]string{}
	for _, network := range networks {
		legacyCodes[network.ID] = network.Code
	}
	var bridges []model.MeshLegacyBridge
	if err := db.Find(&bridges).Error; err != nil {
		return nil, err
	}
	for _, bridge := range bridges {
		add(bridge.NodeRef, legacyCodes[bridge.LegacyNetworkID])
	}
	return answer, nil
}
