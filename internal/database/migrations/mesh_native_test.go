package migrations_test

import (
	"context"
	"testing"
	"time"

	"github.com/AnixOps/anix-control/v5/internal/database/migrations"
	"github.com/AnixOps/anix-control/v5/internal/meshnative"
	"github.com/AnixOps/anix-control/v5/internal/meshsecret/meshsecrettest"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/stretchr/testify/require"
)

// The migrated schema takes the native protocol's rows on both dialects.
func TestMeshNativeStoreOnTheMigratedSchema(t *testing.T) {
	meshsecrettest.Use(t)
	forEachDialect(t, func(t *testing.T, open opener) {
		db := open(t)
		ctx := context.Background()
		_, err := migrations.RunSteps(ctx, db, steps(t), migrateOptions())
		require.NoError(t, err)
		now := time.Now().UTC()
		network, err := meshnative.EnsureNetwork(ctx, db, 1, now)
		require.NoError(t, err)
		again, err := meshnative.EnsureNetwork(ctx, db, 1, now)
		require.NoError(t, err)
		require.Equal(t, network.ID, again.ID)
		signer, err := meshnative.CASigner(ctx, db, network.ID, 1)
		require.NoError(t, err)
		require.Len(t, signer, 64)
		for want, member := range []string{"node:proxy-1", "device:1"} {
			id, err := meshnative.AllocateNodeID(ctx, db, network.ID, member, now)
			require.NoError(t, err)
			require.EqualValues(t, want+1, id)
		}
		require.Equal(t, 11020, network.ListenPort)
		require.NoError(t, db.Model(&model.MeshNativeNode{}).Where("member_ref = ?", "device:1").
			Updates(map[string]any{"consent": model.MeshNativeConsentGranted, "consent_at": now}).Error)
		var nodes []model.MeshNativeNode
		require.NoError(t, db.Order("node_id").Find(&nodes).Error)
		require.Len(t, nodes, 2)
		require.Nil(t, nodes[0].Consent)
		require.Equal(t, model.MeshNativeConsentGranted, *nodes[1].Consent)
		require.NotNil(t, nodes[1].ConsentAt)
	})
}
