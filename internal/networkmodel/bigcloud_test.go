package networkmodel

import (
	"context"
	"testing"

	"github.com/AnixOps/anix-control/v5/internal/bigcloud"
	"github.com/AnixOps/anix-control/v5/internal/features"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/stretchr/testify/require"
)

// A big-cloud node has no line, so no ingress, egress or exit.
func TestBigCloudNodeHasNoLine(t *testing.T) {
	features.SetVersion("5.0.0-rc.1.dev.1")
	t.Cleanup(func() { features.SetVersion("5.0.0") })
	s := newService(t)
	require.NoError(t, s.DB.Model(&model.Node{}).Where("id = ?", 2).Update("hosting_type", model.HostingBigCloud).Error)
	doc := twoHops()
	_, err := s.Replace(context.Background(), doc, nil, Actor{})
	require.ErrorIs(t, err, bigcloud.ErrBigCloudNode)
}
