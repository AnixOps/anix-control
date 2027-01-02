package migrations_test

import (
	"context"
	"testing"
	"time"

	"github.com/AnixOps/anix-control/v5/internal/database/migrations"
	"github.com/AnixOps/anix-control/v5/internal/meshnative"
	"github.com/AnixOps/anix-control/v5/internal/meshsecret/meshsecrettest"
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
	})
}
