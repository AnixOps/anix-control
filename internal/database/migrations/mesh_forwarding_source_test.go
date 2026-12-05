package migrations_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/AnixOps/anix-control/v5/internal/database/migrations"
	"github.com/AnixOps/anix-control/v5/internal/meshregion"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestMeshForwardingSourceGeneration(t *testing.T) {
	forEachDialect(t, func(t *testing.T, open opener) {
		db := open(t)
		ctx := context.Background()
		history := steps(t)
		at := stepIndex(t, history, "0069_mesh_forwarding_source_generation")
		_, err := migrations.RunSteps(ctx, db, history[:at+1], migrateOptions())
		require.NoError(t, err)

		generation := func(tx *gorm.DB) uint64 {
			t.Helper()
			value, err := meshregion.LockLegacyForwardingSource(tx)
			require.NoError(t, err)
			return value
		}
		read := func() uint64 {
			t.Helper()
			var value uint64
			require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
				value = generation(tx)
				return nil
			}))
			return value
		}
		_, err = meshregion.LockLegacyForwardingSource(db)
		require.Error(t, err, "the fence needs a transaction")
		start := read()
		require.EqualValues(t, 1, start)

		now := time.Now().UTC()
		network := model.MeshLegacyNetwork{
			Code: "oldnet", Name: "Old network", SecretSealed: "",
			Cipher: "aes-gcm", CIDR: "10.95.0.0/16", CreatedAt: now, UpdatedAt: now,
		}
		require.NoError(t, db.Create(&network).Error)
		bridge := model.MeshLegacyBridge{LegacyNetworkID: network.ID, NodeRef: "proxy-123", Address: "10.95.0.1", CreatedAt: now}
		require.NoError(t, db.Create(&bridge).Error)
		current := start + 2
		require.Equal(t, current, read())

		require.NoError(t, db.Model(&network).Update("ready_checked_at", now).Error)
		require.NoError(t, db.Model(&bridge).Update("address", bridge.Address).Error)
		require.NoError(t, db.Create(&model.MeshStatus{NodeRef: bridge.NodeRef, Payload: `{"networks":[]}`, ObservedAt: now, ReceivedAt: now}).Error)
		require.Equal(t, current, read(), "readiness, observation and no-op writes leave the source generation intact")

		rollback := errors.New("rollback the candidate change")
		require.ErrorIs(t, db.Transaction(func(tx *gorm.DB) error {
			require.NoError(t, tx.Model(&network).Update("subnets", "172.20.1.0/24").Error)
			require.Equal(t, current+1, generation(tx))
			return rollback
		}), rollback)
		require.Equal(t, current, read())

		require.NoError(t, db.Model(&network).Update("decommission_state", "withdrawing").Error)
		require.Equal(t, current+1, read())
		require.NoError(t, db.Delete(&bridge).Error)
		require.Equal(t, current+2, read())
	})
}
