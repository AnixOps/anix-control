package meshregion

import (
	"github.com/AnixOps/anix-control/v5/internal/meshnative"
	"gorm.io/gorm"
)

// The check before a native network is switched on compares its listen port
// with what the panel knows each member node to listen on (nodeports.go).
func init() { meshnative.PortSource = nativePorts }

func nativePorts(db *gorm.DB, nodeRef string) ([]meshnative.PortUse, error) {
	uses, err := nodeListenPorts(db, nodeRef)
	if err != nil {
		return nil, err
	}
	ports := make([]meshnative.PortUse, len(uses))
	for i, use := range uses {
		ports[i] = meshnative.PortUse(use)
	}
	return ports, nil
}
