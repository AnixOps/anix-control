package meshregion

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"github.com/AnixOps/anix-control/v5/internal/meshnative"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"gorm.io/gorm"
)

// The native protocol in the configurations (agent-contract.md sections 7.2
// and 7.4). While a region's network is active, its members get their
// configuration with the section "native" or none at all, and nobody who
// cannot run the protocol joins it.

const nativeMember = "native"

// nativeSection answers the section "native" of a member of region's network,
// nil for none. It answers ErrConfigHeld, and logs why, when the network may
// not be delivered to the member.
func nativeSection(db *gorm.DB, region model.MeshRegion, ref string, input meshnative.SectionInput) (map[string]any, error) {
	section, err := meshnative.Section(db, region.ID, input)
	if errors.Is(err, meshnative.ErrMemberIncapable) || errors.Is(err, meshnative.ErrCAUnavailable) {
		slog.Warn("mesh: the member's mesh configuration is held for the native protocol", "region", region.Code, "member", ref, "error", err)
		return nil, fmt.Errorf("%w: region %q of %s: %w", ErrConfigHeld, region.Code, ref, err)
	}
	return section, err
}

// requireNativeNode refuses a node that cannot run the native protocol as a
// new member of a network that is active.
func requireNativeNode(tx *gorm.DB, region model.MeshRegion, nodeRef string) error {
	active, err := meshnative.Active(tx, region.ID)
	if err != nil || !active {
		return err
	}
	capable, err := meshnative.NodeCapable(tx, nodeRef)
	if err != nil || capable {
		return err
	}
	return conflict("the region %q runs the native protocol, which the node has not reported it can run", region.Code)
}

// requireNativeDevice is requireNativeNode for a device with the named
// capabilities.
func requireNativeDevice(tx *gorm.DB, regionID uint, capabilities map[string]bool) error {
	active, err := meshnative.Active(tx, regionID)
	if err != nil || !active || meshnative.Capable(capabilities) {
		return err
	}
	return conflict("the region runs the native protocol, which the device has not said it can run")
}

// storedWithNative brings the sections "native" of a stored member "mesh" up
// to date: it is delivered as stored, but never without the section of an
// active network, nor with a state the network has left. It answers raw
// itself when nothing changes.
func storedWithNative(db *gorm.DB, nodeRef string, raw json.RawMessage) (any, error) {
	var member map[string]json.RawMessage
	if err := json.Unmarshal(raw, &member); err != nil {
		return nil, fmt.Errorf("invalid stored mesh member: %w", err)
	}
	if member["networks"] == nil {
		return raw, nil
	}
	var networks []map[string]json.RawMessage
	if err := json.Unmarshal(member["networks"], &networks); err != nil {
		return nil, fmt.Errorf("invalid stored mesh networks: %w", err)
	}
	capable, err := meshnative.NodeCapable(db, nodeRef)
	if err != nil {
		return nil, err
	}
	status, err := latestStatus(db, nodeRef)
	if err != nil {
		return nil, err
	}
	changed := false
	for _, network := range networks {
		var id, kind string
		if json.Unmarshal(network["id"], &id) != nil || json.Unmarshal(network["kind"], &kind) != nil || kind != KindManaged {
			continue
		}
		var regions []model.MeshRegion
		if err := db.Where("code = ?", id).Limit(1).Find(&regions).Error; err != nil {
			return nil, err
		}
		if len(regions) == 0 {
			continue
		}
		section, err := nativeSection(db, regions[0], nodeRef, meshnative.SectionInput{
			Capable: capable, Reports: meshnative.NodeReportsNative(status.Payload, id),
		})
		if errors.Is(err, ErrConfigHeld) {
			hold, holdErr := nodeHonoursHold(db, nodeRef)
			if holdErr != nil {
				return nil, holdErr
			}
			if hold {
				return heldMember(db, nodeRef)
			}
		}
		if err != nil {
			return nil, err
		}
		if meshnative.SectionEquals(network[nativeMember], section) {
			continue
		}
		changed = true
		delete(network, nativeMember)
		if section != nil {
			if network[nativeMember], err = json.Marshal(section); err != nil {
				return nil, err
			}
		}
	}
	if !changed {
		return raw, nil
	}
	if member["networks"], err = json.Marshal(networks); err != nil {
		return nil, err
	}
	updated, err := json.Marshal(member)
	return json.RawMessage(updated), err
}
