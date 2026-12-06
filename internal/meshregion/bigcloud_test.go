package meshregion

import (
	"context"
	"testing"

	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/stretchr/testify/require"
)

// A big-cloud node (internal/bigcloud) runs only the Agent and forwards with
// nftables: it joins no region, waits for none and bridges nothing.
func TestBigCloudNodeCannotJoinTheMesh(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	cn := region(t, db, "cn", "10.150.0.0/16")
	require.NoError(t, db.Model(&model.Node{}).Where("id = ?", 1).Update("hosting_type", model.HostingBigCloud).Error)

	_, err := AddNode(ctx, db, cn.ID, proxy(1), false, now)
	require.ErrorIs(t, err, ErrConflict)
	require.Contains(t, err.Error(), "big-cloud")

	_, err = AddAutoNode(ctx, db, proxy(1), nil, now)
	require.ErrorIs(t, err, ErrConflict)

	var members int64
	require.NoError(t, db.Model(&model.MeshMember{}).Count(&members).Error)
	require.Zero(t, members)

	// Another node is not affected.
	_, err = AddNode(ctx, db, cn.ID, proxy(2), false, now)
	require.NoError(t, err)
}
