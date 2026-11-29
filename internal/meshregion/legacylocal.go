package meshregion

import (
	"encoding/json"
	"regexp"
	"strings"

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
	// network the panel delivered, its reason says what it means.
	AlertLegacyNetworkUnmanaged = "legacy_network_unmanaged"
	// WarningLocalLegacyConfigUnreadable: the node's local legacy
	// configuration could not be read, so nothing of it is kept or reported.
	WarningLocalLegacyConfigUnreadable = "local_legacy_config_unreadable"
	// WarningLocalLegacyNameTaken: a network the panel delivered has the
	// name of a local network the node keeps, so the Agent does not apply
	// the panel's.
	WarningLocalLegacyNameTaken = "local_legacy_name_taken"
	// WarningLocalLegacyPortConflict: a network the panel delivered clashes
	// with the port of a kept local network, so the Agent holds it.
	WarningLocalLegacyPortConflict = "local_legacy_port_conflict"
	// WarningLocalLegacyUnmanaged: legacy_network_unmanaged on a delivered
	// network with no reason or one the panel does not know.
	WarningLocalLegacyUnmanaged = "local_legacy_unmanaged"
)

var legacyLocalPattern = regexp.MustCompile(`^legacy-local(-[0-9]+)?$`)

// reservedLocalPrefix is the prefix of the ids the Agent gives kept local
// networks; no region or legacy network code starts with it.
const reservedLocalPrefix = "legacy-local"

// isReservedLocalCode tells whether code is reserved for kept local
// networks: "legacy-local" itself and everything that starts with it.
func isReservedLocalCode(code string) bool { return strings.HasPrefix(code, reservedLocalPrefix) }

// isLegacyLocalID tells whether id is the id of a kept local legacy network.
func isLegacyLocalID(id string) bool { return legacyLocalPattern.MatchString(id) }

// LocalLegacyAlert is an alert of a kept local network, as reported. Reason
// is an optional machine readable sub-code of legacy_network_unmanaged on a
// network the panel delivered (the Agent may leave it out).
type LocalLegacyAlert struct {
	Code    string `json:"code"`
	Address string `json:"address"`
	Peer    string `json:"peer"`
	Detail  string `json:"detail"`
	Reason  string `json:"reason,omitempty"`
}

// LocalLegacy is a local legacy network a node keeps, as it reported it.
// Name is the name of the kept network (the one an administrator registers
// it under) as the entry reports it, empty when it does not: the alerts are
// classified by their reason alone and their detail text is never read, so
// no name is taken from it.
type LocalLegacy struct {
	ID      string             `json:"id"`
	Name    string             `json:"name,omitempty"`
	Running bool               `json:"running"`
	Address string             `json:"address"`
	Alerts  []LocalLegacyAlert `json:"alerts"`
	// Refused: the kernel refused the kept network, so it is not applied.
	Refused bool `json:"refused"`
}

// Reasons of legacy_network_unmanaged (LocalLegacyAlert.Reason). On a
// network the panel delivered: the local configuration cannot be used
// (config_*), the delivered network has the name of a kept one and is held
// back (name_taken), or it clashes with the listening port of a kept one and
// the Agent holds it (port_conflict; the detail is the port number). On a
// kept local entry: kernel_refused, or kept (informational; the name of the
// kept network is the entry's own "name", never read from the detail).
const (
	ReasonConfigPermission = "config_permission"
	ReasonConfigInvalid    = "config_invalid"
	ReasonConfigIO         = "config_io"
	ReasonNameTaken        = "name_taken"
	ReasonPortConflict     = "port_conflict"
	ReasonKernelRefused    = "kernel_refused"
	ReasonKept             = "kept"
)

// unmanagedKind classifies legacy_network_unmanaged on a delivered network
// by its reason alone; the detail is for display and is never read. A
// missing or unknown reason is WarningLocalLegacyUnmanaged.
func unmanagedKind(alert LocalLegacyAlert) string {
	switch alert.Reason {
	case ReasonConfigPermission, ReasonConfigInvalid, ReasonConfigIO:
		return WarningLocalLegacyConfigUnreadable
	case ReasonNameTaken:
		return WarningLocalLegacyNameTaken
	case ReasonPortConflict:
		return WarningLocalLegacyPortConflict
	}
	return WarningLocalLegacyUnmanaged
}

// localLegacy reads the kept local networks a "mesh.status" payload reports
// (ids matching isLegacyLocalID and not in delivered, the ids the panel
// delivers to the node), and the member warnings the delivered networks'
// legacy_network_unmanaged alerts make: WarningLocalLegacyConfigUnreadable
// (the local configuration cannot be used), WarningLocalLegacyNameTaken (a
// delivered network has the name of a kept one and is held back),
// WarningLocalLegacyPortConflict (it clashes with the port of a kept one) or
// WarningLocalLegacyUnmanaged (no reason, or an unknown one).
func localLegacy(payload string, delivered map[string]bool) (items []LocalLegacy, warnings []string) {
	items = []LocalLegacy{}
	var shape struct {
		Networks []struct {
			ID      string             `json:"id"`
			Name    string             `json:"name"`
			Running bool               `json:"running"`
			Address string             `json:"address"`
			Alerts  []LocalLegacyAlert `json:"alerts"`
		} `json:"networks"`
	}
	if json.Unmarshal([]byte(payload), &shape) != nil {
		return items, nil
	}
	for _, network := range shape.Networks {
		if delivered[network.ID] {
			for _, alert := range network.Alerts {
				if alert.Code != AlertLegacyNetworkUnmanaged {
					continue
				}
				if kind := unmanagedKind(alert); !contains(warnings, kind) {
					warnings = append(warnings, kind)
				}
			}
			continue
		}
		if !isLegacyLocalID(network.ID) {
			continue
		}
		item := LocalLegacy{ID: network.ID, Name: network.Name, Running: network.Running, Address: network.Address, Alerts: network.Alerts}
		if item.Alerts == nil {
			item.Alerts = []LocalLegacyAlert{}
		}
		for _, alert := range item.Alerts {
			if alert.Reason == ReasonKernelRefused {
				item.Refused = true
			}
		}
		items = append(items, item)
	}
	return items, warnings
}

// deliveredIDs answers, by node, the ids of the networks the panel
// delivers to it: the codes of its enabled regions and the codes of the
// legacy networks it bridges or is a delivered member of, which are delivered only while the node's home
// region is enabled (as NodeMember does).
func deliveredIDs(db *gorm.DB, members []model.MeshMember, regions []model.MeshRegion) (map[string]map[string]bool, error) {
	answer := map[string]map[string]bool{}
	add := func(ref, id string) {
		if answer[ref] == nil {
			answer[ref] = map[string]bool{}
		}
		answer[ref][id] = true
	}
	enabled := map[uint]string{}
	for _, region := range regions {
		if region.Enabled {
			enabled[region.ID] = region.Code
		}
	}
	homeEnabled := map[string]bool{}
	for _, member := range members {
		if code, ok := enabled[member.RegionID]; ok {
			add(member.NodeRef, code)
			if member.Home {
				homeEnabled[member.NodeRef] = true
			}
		}
	}
	var networks []model.MeshLegacyNetwork
	if err := db.Find(&networks).Error; err != nil {
		return nil, err
	}
	legacyCodes := map[uint]string{}
	for _, network := range networks {
		// A network that is being decommissioned is delivered to nobody.
		if network.DecommissionState == "" {
			legacyCodes[network.ID] = network.Code
		}
	}
	var bridges []model.MeshLegacyBridge
	if err := db.Find(&bridges).Error; err != nil {
		return nil, err
	}
	for _, bridge := range bridges {
		if homeEnabled[bridge.NodeRef] && legacyCodes[bridge.LegacyNetworkID] != "" {
			add(bridge.NodeRef, legacyCodes[bridge.LegacyNetworkID])
		}
	}
	delivering, err := deliveredMemberRows(db, "", 0)
	if err != nil {
		return nil, err
	}
	for _, row := range delivering {
		if homeEnabled[row.NodeRef] && legacyCodes[row.LegacyID] != "" {
			add(row.NodeRef, legacyCodes[row.LegacyID])
		}
	}
	return answer, nil
}
