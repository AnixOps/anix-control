package meshregion

import (
	"context"

	"github.com/AnixOps/anix-control/sdk/agentcontrol"
	"github.com/AnixOps/anix-control/v5/internal/meshnative"
	"gorm.io/gorm"
)

// The native network graphs carry the intranet names (R28) of this package, and
// a suspension or a switch changes the configurations; meshnative cannot import it.
func init() {
	meshnative.NameSource = nativeNames
	meshnative.ConfigChanged = notifyMembers
}

// notifyMembers tells the listeners about every node that is a member.
func notifyMembers(ctx context.Context, db *gorm.DB) error {
	refs, err := memberNodes(db.WithContext(ctx))
	if err != nil {
		return err
	}
	nodes := make([]agentcontrol.AgentNode, 0, len(refs))
	for ref := range refs {
		if node, err := agentcontrol.ParseAgentNode(ref); err == nil {
			nodes = append(nodes, node)
		}
	}
	notify(nodes)
	return nil
}

func nativeNames(ctx context.Context, db *gorm.DB, regionCode string) (map[string]string, error) {
	list, err := Names(ctx, db)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, entry := range list.Entries {
		if entry.RegionCode == regionCode {
			names[entry.Address] = entry.Name
		}
	}
	return names, nil
}
