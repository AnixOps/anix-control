package meshregion

import (
	"context"

	"github.com/AnixOps/anix-control/v5/internal/meshnative"
	"gorm.io/gorm"
)

// The native network graphs carry the intranet names (R28) of this package,
// which meshnative cannot import.
func init() { meshnative.NameSource = nativeNames }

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
