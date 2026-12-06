// Package bigcloud is the hosting type of a node: "standard", or "big_cloud"
// for a mainland big-cloud machine (a virtual machine of a large cloud
// provider) that runs only the Agent, reaches Control through its node
// group's region relay and forwards with the Agent's nftables (forward.v1
// ENGINE_NFTABLES) and nothing else. It holds the hosting type's
// vocabulary and the checks the other packages ask; the feature is gated
// behind features "big-cloud-nft".
//
// Only proxy nodes (v5_node) have a hosting type.
package bigcloud

import (
	"errors"
	"fmt"
	"strings"

	"github.com/AnixOps/anix-control/sdk/agentcontrol"
	"github.com/AnixOps/anix-control/v5/internal/features"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"gorm.io/gorm"
)

// Feature is the name of the feature gate.
const Feature = "big-cloud-nft"

var (
	// ErrInvalidHostingType: the hosting type is neither standard nor big_cloud.
	ErrInvalidHostingType = errors.New("hosting_type must be standard or big_cloud")
	// ErrFeatureDisabled: the build does not run big-cloud nodes yet.
	ErrFeatureDisabled = errors.New("big-cloud nodes are not available in this build")
	// ErrBigCloudNode: the node is a big-cloud node, which only forwards with
	// nftables.
	ErrBigCloudNode = errors.New("a big-cloud node runs only the Agent and forwards with nftables")
)

// Enabled reports whether the running build runs the feature.
func Enabled() bool { return features.Enabled(Feature) }

// Normalize answers the hosting type value: empty is standard; anything but
// standard or big_cloud is ErrInvalidHostingType. big_cloud is refused while
// the feature is off.
func Normalize(value string) (string, error) {
	switch strings.TrimSpace(value) {
	case "", model.HostingStandard:
		return model.HostingStandard, nil
	case model.HostingBigCloud:
		if !Enabled() {
			return "", ErrFeatureDisabled
		}
		return model.HostingBigCloud, nil
	}
	return "", ErrInvalidHostingType
}

// hasColumn tells whether the nodes table has the hosting type; a database
// that is older (or a test database that is partial) has no big-cloud node.
func hasColumn(db *gorm.DB) bool {
	return db.Migrator().HasTable(&model.Node{}) && db.Migrator().HasColumn(&model.Node{}, "hosting_type")
}

// Refs answers the node references ("proxy-<id>") of every big-cloud node;
// empty while the feature is off.
func Refs(db *gorm.DB) (map[string]bool, error) {
	refs := map[string]bool{}
	if !Enabled() || !hasColumn(db) {
		return refs, nil
	}
	var ids []uint
	if err := db.Model(&model.Node{}).Where("hosting_type = ?", model.HostingBigCloud).Pluck("id", &ids).Error; err != nil {
		return nil, fmt.Errorf("big-cloud nodes: %w", err)
	}
	for _, id := range ids {
		refs[agentcontrol.AgentNode{Kind: agentcontrol.NodeKindProxy, ID: uint32(id)}.String()] = true // #nosec G115 -- node ids are uint32 on every agent channel.
	}
	return refs, nil
}

// Is tells whether the node reference names a big-cloud node.
func Is(db *gorm.DB, ref string) (bool, error) {
	node, err := agentcontrol.ParseAgentNode(ref)
	if err != nil || node.Kind != agentcontrol.NodeKindProxy || !Enabled() || !hasColumn(db) {
		return false, nil
	}
	var count int64
	err = db.Model(&model.Node{}).Where("id = ? AND hosting_type = ?", node.ID, model.HostingBigCloud).Count(&count).Error
	return count > 0, err
}

// Refuse answers ErrBigCloudNode (naming what is refused) when ref is a
// big-cloud node, nil otherwise. what finishes "a big-cloud node cannot ...".
func Refuse(db *gorm.DB, ref, what string) error {
	big, err := Is(db, ref)
	if err != nil {
		return err
	}
	if big {
		return fmt.Errorf("%w: %s cannot %s", ErrBigCloudNode, ref, what)
	}
	return nil
}
