package agentpki

import (
	"context"
	"fmt"

	"github.com/AnixOps/anix-control/sdk/agentcontrol"
	"gorm.io/gorm"
)

// AuditActionCertificateLifetimeSet is the operation log action of a change
// of a node's certificate lifetime (SetCertificateDays).
const AuditActionCertificateLifetimeSet = "agent_certificate_lifetime_set"

// ErrInvalidLifetime reports days outside MinCertificateDays..MaxCertificateDays.
var ErrInvalidLifetime = fmt.Errorf("certificate lifetime must be between %d and %d days", MinCertificateDays, MaxCertificateDays)

// LifetimeRequest sets a node's Agent certificate lifetime. CreatedBy, Actor
// and IP describe the administrator in the audit entry.
type LifetimeRequest struct {
	Node      agentcontrol.AgentNode
	Days      int
	CreatedBy uint
	Actor     string
	IP        string
}

// SetCertificateDays gives a node's Agent certificates a lifetime of Days,
// between MinCertificateDays and MaxCertificateDays, for machines that are
// expected to be offline for long periods. It takes effect at the node's next
// enrollment or renewal (the certificate it holds keeps its end); every Agent
// version renews at two thirds of whatever lifetime its certificate has.
// ErrInvalidLifetime reports days out of range and ErrInvalidNode a node that does not exist. Forward link
// certificates keep their own lifetime (link.go).
func SetCertificateDays(ctx context.Context, db *gorm.DB, req LifetimeRequest) error {
	if !req.Node.Valid() {
		return fmt.Errorf("%w: node %q", agentcontrol.ErrInvalidAgentIdentity, req.Node.String())
	}
	if req.Days < MinCertificateDays || req.Days > MaxCertificateDays {
		return ErrInvalidLifetime
	}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := tx.Model(nodeModel(req.Node)).Where("id = ?", req.Node.ID).Update("agent_cert_lifetime_days", req.Days)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return ErrInvalidNode
		}
		var userID *uint
		if req.CreatedBy != 0 {
			userID = &req.CreatedBy
		}
		return writeAudit(tx, auditEntry{
			UserID: userID, Actor: req.Actor, Action: AuditActionCertificateLifetimeSet, Node: req.Node, IP: req.IP,
			Content: map[string]any{"node": req.Node.String(), "days": req.Days},
		})
	})
}
