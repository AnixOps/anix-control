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
	// network the panel delivered it means the Agent could not read the local
	// configuration (detail "local configuration unreadable").
	AlertLegacyNetworkUnmanaged = "legacy_network_unmanaged"
	// WarningLocalLegacyConfigUnreadable: the node's local legacy
	// configuration could not be read, so nothing of it is kept or reported.
	WarningLocalLegacyConfigUnreadable = "local_legacy_config_unreadable"
	// WarningLocalLegacyNameTaken: a network the panel delivered has the
	// name of a local network the node keeps, so the Agent does not apply
	// the panel's.
	WarningLocalLegacyNameTaken = "local_legacy_name_taken"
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
// it under): the reported name, else the one in the "kept" alert detail,
// empty when neither says.
type LocalLegacy struct {
	ID      string             `json:"id"`
	Name    string             `json:"name,omitempty"`
	Running bool               `json:"running"`
	Address string             `json:"address"`
	Alerts  []LocalLegacyAlert `json:"alerts"`
	// Refused: the kernel refused the kept network, so it is not applied.
	Refused bool `json:"refused"`
}

// Reasons of legacy_network_unmanaged on a delivered network
// (LocalLegacyAlert.Reason): the local configuration cannot be used, or the
// delivered network has the name of a kept one and is held back.
const (
	ReasonConfigPermission = "config_permission"
	ReasonConfigInvalid    = "config_invalid"
	ReasonConfigIO         = "config_io"
	ReasonNameTaken        = "name_taken"
)

// The fixed details the Agent gives legacy_network_unmanaged (and the
// alerts of a kept local entry); matched exactly, and only when the alert
// has no Reason. Detail is otherwise for display.
const (
	AgentDetailConfigPermission = "the local legacy configuration cannot be read by the Agent; run anix-agent mesh takeover as root"
	AgentDetailConfigInvalid    = "the local legacy configuration is invalid; the legacy network is not kept"
	AgentDetailConfigIO         = "the local legacy configuration could not be read; retrying"
	AgentDetailNameTaken        = "a local legacy network has this name; the panel's network is not applied"
	AgentDetailKernelRefused    = "the kernel refused the kept local legacy network; it is not applied"
	agentDetailKeptPrefix       = "kept from the local installer configuration: legacy network "
	agentDetailKeptSuffix       = " is not delivered by the panel"
)

// ReasonKernelRefused is the reason of the alert on a kept local entry the
// kernel refused. The reason "kept" marks a kept entry (informational).
const (
	ReasonKernelRefused = "kernel_refused"
	ReasonKept          = "kept"
)

// unmanagedKind classifies legacy_network_unmanaged on a delivered network:
// the reason first, the Agent's fixed detail when there is none. Anything
// else counts as an unreadable configuration, as before.
func unmanagedKind(alert LocalLegacyAlert) string {
	switch alert.Reason {
	case ReasonConfigPermission, ReasonConfigInvalid, ReasonConfigIO:
		return WarningLocalLegacyConfigUnreadable
	case ReasonNameTaken:
		return WarningLocalLegacyNameTaken
	case "":
		if alert.Detail == AgentDetailNameTaken {
			return WarningLocalLegacyNameTaken
		}
	}
	return WarningLocalLegacyConfigUnreadable
}

// keptName reads the name of a kept network from a kept alert. Agent #222
// reports only the name as the detail of the reason "kept"; builds of #221
// (no reason) report the old long form, which is matched exactly, and an
// old long form under the reason "kept" is unwrapped too.
func keptName(alert LocalLegacyAlert) string {
	if name := keptLongFormName(alert.Detail); name != "" {
		return name
	}
	if alert.Reason == ReasonKept {
		return strings.TrimSpace(alert.Detail)
	}
	return ""
}

// keptLongFormName extracts the name from the old long detail.
func keptLongFormName(detail string) string {
	if rest, ok := strings.CutPrefix(detail, agentDetailKeptPrefix); ok {
		if name, ok := strings.CutSuffix(rest, agentDetailKeptSuffix); ok {
			return name
		}
	}
	return ""
}

// localLegacy reads the kept local networks a "mesh.status" payload reports
// (ids matching isLegacyLocalID and not in delivered, the ids the panel
// delivers to the node), and the member warnings the delivered networks'
// legacy_network_unmanaged alerts make: WarningLocalLegacyConfigUnreadable
// (the local configuration cannot be used) or WarningLocalLegacyNameTaken
// (a delivered network has the name of a kept one and is held back).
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
			if item.Name == "" && (alert.Reason == ReasonKept || alert.Reason == "") {
				item.Name = keptName(alert)
			}
			if alert.Reason == ReasonKernelRefused || (alert.Reason == "" && alert.Detail == AgentDetailKernelRefused) {
				item.Refused = true
			}
		}
		items = append(items, item)
	}
	return items, warnings
}

// deliveredIDs answers, by node, the ids of the networks the panel
// delivers to it: the codes of its enabled regions and the codes of the
// legacy networks it bridges, which are delivered only while the node's home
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
		legacyCodes[network.ID] = network.Code
	}
	var bridges []model.MeshLegacyBridge
	if err := db.Find(&bridges).Error; err != nil {
		return nil, err
	}
	for _, bridge := range bridges {
		if homeEnabled[bridge.NodeRef] {
			add(bridge.NodeRef, legacyCodes[bridge.LegacyNetworkID])
		}
	}
	return answer, nil
}
