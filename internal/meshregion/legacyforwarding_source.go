package meshregion

import (
	"github.com/AnixOps/anix-control/sdk/agentcontrol"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"gorm.io/gorm"
)

// readLegacyForwardingAssemblyInput reads the ordinary member and every row
// used to authorize its inactive forwarding candidate through the supplied DB
// handle. The handle must be a single coherent snapshot, including reads made
// by NodeMember and legacyDeliveries. In PostgreSQL a default READ COMMITTED
// transaction is not sufficient: its statements may see different commits.
//
// The desired-config rebuild uses a transaction snapshot through commit.
// Before enabling publication, a source generation fence must also serialize
// authorization writes against publication, including stream dispatch. The
// publisher must retain the previous plan's route exclusions after revocation.
func readLegacyForwardingAssemblyInput(db *gorm.DB, node agentcontrol.AgentNode) (map[string]any, legacyForwardingAssemblySource, error) {
	var source legacyForwardingAssemblySource
	member, err := NodeMember(db, node)
	if err != nil || member == nil {
		return member, source, err
	}
	if err := db.Where("enabled = ?", true).Order("sort ASC, id ASC").Find(&source.regions).Error; err != nil {
		return nil, source, err
	}
	if source.settings, err = loadSettings(db); err != nil {
		return nil, source, err
	}
	if source.deliveries, err = legacyDeliveries(db, node.String()); err != nil {
		return nil, source, err
	}
	// All rows include the delivered node's home, its home-region members,
	// and gateway/standby homes. Retaining duplicate homes lets the binder
	// reject ambiguity instead of choosing one by query order.
	if err := db.Order("id ASC").Find(&source.members).Error; err != nil {
		return nil, source, err
	}
	if err := db.Order("id ASC").Find(&source.hostGroups).Error; err != nil {
		return nil, source, err
	}
	return member, source, nil
}
