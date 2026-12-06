package service

import (
	"context"
	"errors"

	"github.com/AnixOps/anix-control/sdk/agentcontrol"
	"github.com/AnixOps/anix-control/v5/internal/agentpki"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"gorm.io/gorm"
)

// The kernel paths that revoke, replace or disable a node's credentials, or
// delete the node, revoke the node's agent certificates and enrollments in
// the same transaction (node-ops-service.md, section 5.3).

// revokeProxyNodeAgentsIfDisabled revokes a proxy node's agent certificates
// when an update set its status to disabled.
func revokeProxyNodeAgentsIfDisabled(tx *gorm.DB, nodeID uint, updates map[string]any) error {
	if _, ok := updates["status"]; !ok {
		return nil
	}
	var row model.Node
	if err := tx.Select("id", "status").Where("id = ?", nodeID).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	}
	if row.Status != model.NodeStatusDisabled {
		return nil
	}
	return revokeNodeAgents(tx, agentcontrol.NodeKindProxy, nodeID, agentpki.RevokeReasonNodeDisabled)
}

// becomesBigCloudTx tells whether updates switch the proxy node from another
// hosting type to big_cloud, read under the same transaction as the update.
func becomesBigCloudTx(tx *gorm.DB, nodeID uint, updates map[string]any) (bool, error) {
	if hosting, ok := updates["hosting_type"].(string); !ok || hosting != model.HostingBigCloud {
		return false, nil
	}
	var rows []model.Node
	if err := tx.Select("id", "hosting_type").Where("id = ?", nodeID).Limit(1).Find(&rows).Error; err != nil {
		return false, err
	}
	return len(rows) == 1 && rows[0].HostingType != model.HostingBigCloud, nil
}

// revokeInstallTokensIfBigCloud revokes the unused install tokens of a proxy
// node that has just become a big-cloud node: a token issued while the node
// was standard may name a command that dials Control directly, and the
// relay check of CreateInstallToken ran when it was issued. The node's
// installed Agent and its certificates stay.
func revokeInstallTokensIfBigCloud(tx *gorm.DB, nodeID uint, becomesBigCloud bool) error {
	if !becomesBigCloud || nodeID == 0 || uint64(nodeID) > uint64(^uint32(0)) {
		return nil
	}
	return agentpki.RevokeUnusedEnrollmentCredentials(tx,
		agentcontrol.AgentNode{Kind: agentcontrol.NodeKindProxy, ID: uint32(nodeID)}, agentpki.RevokeReasonBigCloudHosting)
}

// forwardNodeAgentRevocation returns why saving node revokes its agent
// certificates: it is disabled.
func forwardNodeAgentRevocation(_ *gorm.DB, node *model.ForwardNode) (string, error) {
	if node == nil || node.ID == 0 || node.Enabled {
		return "", nil
	}
	return agentpki.RevokeReasonNodeDisabled, nil
}

// revokeNodeAgents revokes every agent certificate and enrollment of a node.
func revokeNodeAgents(tx *gorm.DB, kind string, nodeID uint, reason string) error {
	if nodeID == 0 || uint64(nodeID) > uint64(^uint32(0)) {
		return nil
	}
	ctx := tx.Statement.Context
	if ctx == nil {
		ctx = context.Background()
	}
	return agentpki.RevokeNode(ctx, tx, agentcontrol.AgentNode{Kind: kind, ID: uint32(nodeID)}, reason)
}
