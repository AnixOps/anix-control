package meshregion

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/AnixOps/anix-control/sdk/agentcontrol"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// LockLegacyForwardingSource returns the authority generation and fences
// source writes until tx ends. Call it within the same snapshot that read the
// source. PostgreSQL rejects a stale transaction snapshot when locking a row
// replaced since that snapshot began. SQLite needs the writer transaction.
func LockLegacyForwardingSource(tx *gorm.DB) (uint64, error) {
	if _, inTransaction := tx.Statement.ConnPool.(gorm.TxCommitter); !inTransaction {
		return 0, invalid("mesh forwarding source lock requires a transaction")
	}
	switch tx.Name() {
	case "postgres":
		tx = tx.Clauses(clause.Locking{Strength: "SHARE"})
	case "sqlite":
		// Production begins IMMEDIATE. Ensure even a caller's deferred
		// transaction takes the writer lock or fails on a stale read snapshot.
		if err := tx.Model(&model.MeshForwardingSourceGeneration{}).Where("id = ?", 1).
			UpdateColumn("generation", gorm.Expr("generation")).Error; err != nil {
			return 0, fmt.Errorf("lock mesh forwarding source generation: %w", err)
		}
	default:
		return 0, invalid("unsupported mesh forwarding source dialect %q", tx.Name())
	}
	var row model.MeshForwardingSourceGeneration
	if err := tx.Where("id = ?", 1).Take(&row).Error; err != nil {
		return 0, fmt.Errorf("read mesh forwarding source generation: %w", err)
	}
	if row.Generation == 0 {
		return 0, invalid("invalid mesh forwarding source generation")
	}
	return row.Generation, nil
}

// PrepareLegacyForwardingMember binds an ordinary mesh member read in tx
// to the authorization rows from the same database snapshot. Only the
// authenticated stream publisher supplies an eligible recipient.
//
// The returned generation fences the database source through commit. The
// publisher must also fence stream dispatch and retain the previous plan's
// route exclusions after revocation.
func PrepareLegacyForwardingMember(db *gorm.DB, node agentcontrol.AgentNode, desired any) (json.RawMessage, uint64, error) {
	member, ordinary := desired.(map[string]any)
	if !ordinary || member["hold"] == true {
		return nil, 0, nil
	}
	var source legacyForwardingAssemblySource
	var err error
	if source.deliveries, err = legacyDeliveries(db, node.String()); err != nil {
		return nil, 0, err
	}
	if !slices.ContainsFunc(source.deliveries, func(delivery legacyDelivery) bool {
		return delivery.bridgeID != 0 && delivery.forwards
	}) {
		return nil, 0, nil
	}
	if err := db.Where("enabled = ?", true).Order("sort ASC, id ASC").Find(&source.regions).Error; err != nil {
		return nil, 0, err
	}
	if source.settings, err = loadSettings(db); err != nil {
		return nil, 0, err
	}
	// All rows include the delivered node's home, its home-region members,
	// and gateway/standby homes. Retaining duplicate homes lets the binder
	// reject ambiguity instead of choosing one by query order.
	if err := db.Order("id ASC").Find(&source.members).Error; err != nil {
		return nil, 0, err
	}
	if err := db.Order("id ASC").Find(&source.hostGroups).Error; err != nil {
		return nil, 0, err
	}
	if source.generation, err = LockLegacyForwardingSource(db); err != nil {
		return nil, 0, err
	}
	prepared, err := assembleLegacyForwardingMember(node, member, source)
	if err != nil || prepared == nil {
		return nil, 0, err
	}
	return prepared.member, prepared.generation, nil
}
