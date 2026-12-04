package kernelnodeops

import (
	"bytes"
	"context"
	"errors"

	"github.com/AnixOps/anix-control/sdk/agentcontrol"
	agentv1pb "github.com/AnixOps/anix-control/sdk/api/agent/v1"
	"github.com/AnixOps/anix-control/v5/internal/meshregion"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var errStaleMeshForwardingDelivery = errors.New("mesh migration authorization is stale")

// AcquireMeshForwardingDelivery is called at stream dispatch, after the
// queue wait. It locks both the current source epoch and the exact desired row
// until release. The writer sets the shorter deadline for its network send.
func AcquireMeshForwardingDelivery(ctx context.Context, db *gorm.DB, node agentcontrol.AgentNode, session string, sourceGeneration uint64, snapshot *agentv1pb.ConfigSnapshot) (release func(), err error) {
	if db == nil || session == "" || sourceGeneration == 0 || snapshot.GetConfigRevision() == 0 {
		return nil, errStaleMeshForwardingDelivery
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Acquisition follows ctx, including a blocked Begin. Once acquired, the
	// transaction must hold its locks until the writer returns from Send.
	lifetime, cancel := context.WithCancel(context.WithoutCancel(ctx))
	stopAcquisitionCancellation := context.AfterFunc(ctx, cancel)
	defer stopAcquisitionCancellation()
	tx := db.WithContext(lifetime).Begin()
	if tx.Error != nil {
		cancel()
		return nil, tx.Error
	}
	discard := func() {
		_ = tx.Rollback().Error
		cancel()
	}
	defer func() {
		if release == nil {
			discard()
		}
	}()

	query := tx.WithContext(ctx)
	generation, err := meshregion.LockLegacyForwardingSource(query)
	if err != nil {
		return nil, err
	}
	if generation != sourceGeneration {
		return nil, errStaleMeshForwardingDelivery
	}
	if query.Name() == "postgres" {
		query = query.Clauses(clause.Locking{Strength: "SHARE"})
	}
	var row model.KernelNodeDesiredConfig
	err = query.Where("node_kind = ? AND node_id = ?", node.Kind, node.ID).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errStaleMeshForwardingDelivery
	}
	if err != nil {
		return nil, err
	}
	if row.MeshForwardingGeneration != generation || row.MeshForwardingSession != session ||
		row.Revision != snapshot.GetConfigRevision() || !hasLegacyForwardingMember(row.ConfigJSON) {
		return nil, errStaleMeshForwardingDelivery
	}
	expected, err := ConfigSnapshotOf(row)
	if err != nil {
		return nil, err
	}
	if expected.GetConfigHash() != snapshot.GetConfigHash() ||
		expected.GetFormat() != snapshot.GetFormat() ||
		!bytes.Equal(expected.GetConfigJson(), snapshot.GetConfigJson()) {
		return nil, errStaleMeshForwardingDelivery
	}
	if !stopAcquisitionCancellation() || ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return discard, nil
}
