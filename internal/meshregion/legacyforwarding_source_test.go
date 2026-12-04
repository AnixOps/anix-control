package meshregion

import (
	"context"
	"testing"

	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestLegacyForwardingSourceWithholdsUnavailableMembership(t *testing.T) {
	db, cn, _ := legacyEnv(t)
	ctx := context.Background()
	node := proxy(1)

	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		member, source, err := readLegacyForwardingAssemblyInput(tx, node)
		require.NoError(t, err)
		require.Nil(t, member)
		require.Empty(t, source.deliveries)
		return nil
	}))

	_, err := AddNode(ctx, db, cn.ID, node, false, now)
	require.NoError(t, err)
	legacy := newLegacy(t, db)
	_, err = AddLegacyBridge(ctx, db, legacy.ID, LegacyBridgeInput{Node: node.String(), Address: "10.126.0.5"}, now)
	require.NoError(t, err)
	require.NoError(t, db.Model(&model.MeshLegacyNetwork{}).Where("id = ?", legacy.ID).Update("secret_sealed", "invalid").Error)

	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		member, source, err := readLegacyForwardingAssemblyInput(tx, node)
		require.ErrorIs(t, err, ErrConfigHeld)
		require.Nil(t, member)
		require.Empty(t, source.deliveries)
		return nil
	}))
}
