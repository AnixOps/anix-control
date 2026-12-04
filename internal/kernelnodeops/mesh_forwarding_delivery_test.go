package kernelnodeops

import (
	"context"
	"testing"
	"time"

	"github.com/AnixOps/anix-control/sdk/agentcontrol"
	agentv1pb "github.com/AnixOps/anix-control/sdk/api/agent/v1"
	"github.com/AnixOps/anix-control/v5/internal/meshregion"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"gorm.io/gorm"
)

func TestMeshForwardingDeliveryBindsEpochSessionAndExactSnapshot(t *testing.T) {
	forEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		meshDeliverySource(t, db)
		ctx := context.Background()
		node := agentcontrol.AgentNode{Kind: agentcontrol.NodeKindProxy, ID: 1}
		cfg, err := newDesiredConfig(node, DesiredConfigFormat, map[string]any{
			"mesh": map[string]any{
				"networks":          []any{},
				"legacy_forwarding": map[string]any{"version": 1, "pairs": []any{}},
			},
		})
		require.NoError(t, err)
		_, _, err = StoreDesiredConfig(ctx, db, cfg, time.Now())
		require.ErrorContains(t, err, "invalid mesh forwarding delivery binding")

		var stored model.KernelNodeDesiredConfig
		require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
			generation, err := meshregion.LockLegacyForwardingSource(tx)
			if err != nil {
				return err
			}
			cfg.MeshForwardingGeneration, cfg.MeshForwardingSession = generation, "session-current"
			stored, _, err = StoreDesiredConfig(ctx, tx, cfg, time.Now())
			return err
		}))
		snapshot, err := ConfigSnapshotOf(stored)
		require.NoError(t, err)
		claim := func(session string) (func(), error) {
			return AcquireMeshForwardingDelivery(ctx, db, node, session, stored.MeshForwardingGeneration, snapshot)
		}
		release, err := claim("session-current")
		require.NoError(t, err)
		release()
		_, err = claim("session-replaced")
		require.ErrorIs(t, err, errStaleMeshForwardingDelivery)

		tampered := proto.Clone(snapshot).(*agentv1pb.ConfigSnapshot)
		tampered.ConfigJson = append(tampered.ConfigJson, ' ')
		_, err = AcquireMeshForwardingDelivery(ctx, db, node, "session-current", stored.MeshForwardingGeneration, tampered)
		require.ErrorIs(t, err, errStaleMeshForwardingDelivery)
		require.NoError(t, db.Model(&model.MeshForwardingSourceGeneration{}).
			Where("id = ?", 1).UpdateColumn("generation", gorm.Expr("generation + 1")).Error)
		_, err = claim("session-current")
		require.ErrorIs(t, err, errStaleMeshForwardingDelivery)
	})
}

func TestMeshForwardingRefreshKeepsMembershipWhenStreamLosesEligibility(t *testing.T) {
	forEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		meshDeliverySource(t, db)
		env := meshKeys(t, db)
		ctx := context.Background()
		require.NoError(t, db.Model(&model.MeshMember{}).
			Where("node_ref = ? AND home = ?", env.node.String(), true).
			Update("static_key", "AQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQE=").Error)
		withGrant, changed, err := RefreshDesiredConfigForStream(ctx, db, env.node, env.now, "session-opted-in")
		require.NoError(t, err)
		require.True(t, changed)
		require.True(t, hasLegacyForwardingMember(withGrant.ConfigJSON))
		require.Equal(t, "session-opted-in", withGrant.MeshForwardingSession)
		require.NotZero(t, withGrant.MeshForwardingGeneration)
		require.Equal(t, []string{"cn", "old"}, meshNetworkIDs(t, []byte(withGrant.ConfigJSON)))

		next, changed, err := RefreshDesiredConfig(ctx, db, env.node, env.now.Add(time.Minute))
		require.NoError(t, err)
		require.True(t, changed)
		require.Equal(t, withGrant.Revision+1, next.Revision)
		require.Zero(t, next.MeshForwardingGeneration)
		require.Empty(t, next.MeshForwardingSession)
		require.False(t, hasLegacyForwardingMember(next.ConfigJSON))
		require.Equal(t, []string{"cn", "old"}, meshNetworkIDs(t, []byte(next.ConfigJSON)))
		require.NotContains(t, next.ConfigJSON, "10.126.0.0/16")
	})
}

func meshDeliverySource(t *testing.T, db *gorm.DB) {
	t.Helper()
	require.NoError(t, db.AutoMigrate(&model.MeshForwardingSourceGeneration{}))
	require.NoError(t, db.Create(&model.MeshForwardingSourceGeneration{ID: 1, Generation: 1}).Error)
}
