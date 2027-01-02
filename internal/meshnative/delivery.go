package meshnative

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/AnixOps/anix-control/v5/internal/features"
	"github.com/AnixOps/anix-control/v5/internal/meshnative/wire"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"gorm.io/gorm"
)

// What goes to a member outside the graph (agent-contract.md sections 7.1,
// 7.2 and 7.4): the section "native" of its configuration and who may take
// part. The section holds nothing that changes with a new graph version or a
// renewal, so neither moves the revision of a configuration.

// ErrMemberIncapable: the network is active and the member cannot be given
// the native protocol. It gets no configuration then, never one without the
// section.
var ErrMemberIncapable = errors.New("mesh native: the network is active and the member cannot run the native protocol")

// Capable tells whether the capabilities a device names include the native
// protocol.
func Capable(capabilities map[string]bool) bool { return capabilities[capabilityKernel] }

// NodeCapable tells whether an Agent node's latest report lists both the
// kernel's and the Agent's capability (section 7.1).
func NodeCapable(tx *gorm.DB, nodeRef string) (bool, error) {
	var rows []model.MeshStatus
	if err := tx.Where("node_ref = ?", nodeRef).Limit(1).Find(&rows).Error; err != nil || len(rows) == 0 {
		return false, err
	}
	return parseReport(rows[0].Payload, "", false).supports, nil
}

// NodeReportsNative tells whether the payload of a member's report has the
// section "native" for the network of the region code.
func NodeReportsNative(payload, code string) bool {
	return parseReport(payload, code, false).native != nil
}

// Active tells whether the region's network runs the native protocol, so that
// only members that can run it may join.
func Active(tx *gorm.DB, regionID uint) (bool, error) {
	if !tx.Migrator().HasTable(&model.MeshNativeNetwork{}) {
		return false, nil
	}
	var count int64
	err := tx.Model(&model.MeshNativeNetwork{}).Where("region_id = ? AND state = ?", regionID, model.MeshNativeStateActive).Count(&count).Error
	return count > 0, err
}

// SectionInput is the member a section is built for.
type SectionInput struct {
	// Capable: the member lists the capabilities of section 7.1. Only such a
	// member is sent the section; any other refuses a field it does not know.
	Capable bool
	// Access members listen on a port the system chooses.
	Access bool
	// Reports: the member's last report has the native object of the network.
	Reports bool
}

// Section answers the section "native" of a member of the region's network,
// nil when it gets none. ErrMemberIncapable while the network is active and
// the member cannot be given it, also when the feature is off in this build;
// ErrCAUnavailable while no CA key can be named.
func Section(tx *gorm.DB, regionID uint, member SectionInput) (map[string]any, error) {
	if !tx.Migrator().HasTable(&model.MeshNativeNetwork{}) {
		return nil, nil
	}
	var networks []model.MeshNativeNetwork
	if err := tx.Where("region_id = ?", regionID).Limit(1).Find(&networks).Error; err != nil {
		return nil, err
	}
	var network model.MeshNativeNetwork
	state := model.MeshNativeStateOff
	if len(networks) == 1 {
		network, state = networks[0], networks[0].State
	}
	enabled := features.Enabled(Feature)
	if state == model.MeshNativeStateActive && (!member.Capable || !enabled) {
		return nil, ErrMemberIncapable
	}
	if !enabled || !member.Capable {
		return nil, nil
	}
	switch state {
	case model.MeshNativeStatePreparing, model.MeshNativeStateActive:
		_, ca, err := signingKey(tx, network, tx.NowFunc().UTC())
		if err != nil {
			return nil, err
		}
		id, err := networkID(network)
		if err != nil {
			return nil, err
		}
		hash := wire.CAKeyHash(ca)
		port := network.ListenPort
		if member.Access {
			port = 0
		}
		return map[string]any{"state": state, "network_id": hex.EncodeToString(id[:]),
			"ca_key_hash": hex.EncodeToString(hash[:]), "listen_port": port}, nil
	}
	// Off, or being switched off. A network that was switched on once says so
	// for good, and so is a member told that still runs the protocol, as after
	// a restore (section 7.2).
	opened := network.ID != 0 && (network.GraphVersion > 0 || !network.StateChangedAt.Equal(network.CreatedAt))
	if state == model.MeshNativeStateDisabling || opened || member.Reports {
		return map[string]any{"state": model.MeshNativeStateOff}, nil
	}
	return nil, nil
}

// SectionEquals tells whether the stored section is the one to send.
func SectionEquals(stored json.RawMessage, section map[string]any) bool {
	if section == nil || stored == nil {
		return section == nil && stored == nil
	}
	want, err := json.Marshal(section)
	if err != nil {
		return false
	}
	var have map[string]any
	if json.Unmarshal(stored, &have) != nil {
		return false
	}
	got, err := json.Marshal(have)
	return err == nil && slices.Equal(want, got)
}

// NodeNetwork answers the network networkHex for the authenticated Agent node
// nodeRef: the network of a region the node is a member of, while it is not
// off. A node that waits for an administrator's approval reads nothing.
// Everything else is ErrNoNetwork, without saying why.
func NodeNetwork(ctx context.Context, db *gorm.DB, networkHex, nodeRef string) (model.MeshNativeNetwork, error) {
	var none model.MeshNativeNetwork
	if !isHex(networkHex, 32) {
		return none, ErrNoNetwork
	}
	db = db.WithContext(ctx)
	var networks []model.MeshNativeNetwork
	if err := db.Where("network_id = ? AND state IN ? AND region_id IN (?)", networkHex, publishedStates,
		db.Model(&model.MeshMember{}).Select("region_id").Where("node_ref = ?", nodeRef)).
		Limit(1).Find(&networks).Error; err != nil {
		return none, err
	}
	if len(networks) == 0 {
		return none, ErrNoNetwork
	}
	pending, err := pendingApproval(db, NodeMember(nodeRef))
	if err != nil {
		return none, fmt.Errorf("mesh native: approval of %s: %w", nodeRef, err)
	}
	if pending {
		return none, ErrNoNetwork
	}
	return networks[0], nil
}
