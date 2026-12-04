package migrations_test

import (
	"context"
	"testing"
	"time"

	"github.com/AnixOps/anix-control/v5/internal/database/migrations"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestMeshForwardingDeliveryMigrationDefaultsAndCheck(t *testing.T) {
	forEachDialect(t, func(t *testing.T, open opener) {
		db := open(t)
		ctx := context.Background()
		history := steps(t)
		at := stepIndex(t, history, "0070_mesh_forwarding_delivery_binding")
		_, err := migrations.RunSteps(ctx, db, history[:at], migrateOptions())
		require.NoError(t, err)

		now := time.Now().UTC()
		previous := baselineDesiredConfig{
			NodeKind: "proxy", NodeID: 1, Revision: 1, ConfigHash: "config", Format: "nodeconfig",
			ConfigJSON: "{}", BuiltAt: now, CreatedAt: now, UpdatedAt: now,
		}
		require.NoError(t, db.Create(&previous).Error)
		_, err = migrations.RunSteps(ctx, db, history[:at+1], migrateOptions())
		require.NoError(t, err)

		var current model.KernelNodeDesiredConfig
		require.NoError(t, db.First(&current, previous.ID).Error)
		require.Equal(t, previous.ConfigJSON, current.ConfigJSON)
		require.Equal(t, previous.Revision, current.Revision)
		require.Zero(t, current.MeshForwardingGeneration)
		require.Empty(t, current.MeshForwardingSession)
		require.Error(t, db.Model(&current).UpdateColumn("mesh_forwarding_generation", -1).Error)
	})
}
