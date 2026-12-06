package service

import (
	"github.com/AnixOps/anix-control/v5/internal/bigcloud"
	"github.com/AnixOps/anix-control/v5/internal/features"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/stretchr/testify/assert"
)

func (s *NodeServiceTestSuite) TestNodeHostingType() {
	features.SetVersion("5.0.0-rc.1.dev.1")
	defer features.SetVersion("5.0.0")

	plain := &model.Node{Name: "plain", Host: "192.0.2.1", Port: 443}
	assert.NoError(s.T(), s.svc.CreateNode(plain))
	found, err := s.svc.GetNode(plain.ID)
	assert.NoError(s.T(), err)
	assert.Equal(s.T(), model.HostingStandard, found.HostingType, "the default")

	cloud := &model.Node{Name: "cloud", Host: "192.0.2.2", Port: 443, HostingType: model.HostingBigCloud}
	assert.NoError(s.T(), s.svc.CreateNode(cloud))
	found, err = s.svc.GetNode(cloud.ID)
	assert.NoError(s.T(), err)
	assert.Equal(s.T(), model.HostingBigCloud, found.HostingType)

	assert.ErrorIs(s.T(), s.svc.CreateNode(&model.Node{Name: "bad", Host: "192.0.2.3", HostingType: "cloud"}), bigcloud.ErrInvalidHostingType)

	var protocols int64
	assert.NoError(s.T(), s.svc.db.Model(&model.NodeProtocol{}).Where("node_id = ?", cloud.ID).Count(&protocols).Error)
	assert.Zero(s.T(), protocols, "a big-cloud node gets no default protocol")
	assert.ErrorIs(s.T(), s.svc.CreateProtocol(&model.NodeProtocol{NodeID: cloud.ID, Name: "x", Type: model.ProtocolVMess, Port: 10000, Enable: 1}), bigcloud.ErrBigCloudNode)

	// A node that serves protocols cannot become a big-cloud node.
	assert.ErrorIs(s.T(), s.svc.UpdateNode(plain.ID, map[string]any{"hosting_type": "big_cloud"}), bigcloud.ErrBigCloudNode)
	assert.NoError(s.T(), s.svc.db.Where("node_id = ?", plain.ID).Delete(&model.NodeProtocol{}).Error)
	assert.NoError(s.T(), s.svc.UpdateNode(plain.ID, map[string]any{"hosting_type": "big_cloud"}))
	found, _ = s.svc.GetNode(plain.ID)
	assert.Equal(s.T(), model.HostingBigCloud, found.HostingType)
	assert.NoError(s.T(), s.svc.UpdateNode(plain.ID, map[string]any{"hosting_type": ""}))
	found, _ = s.svc.GetNode(plain.ID)
	assert.Equal(s.T(), model.HostingStandard, found.HostingType)

	assert.ErrorIs(s.T(), s.svc.UpdateNode(plain.ID, map[string]any{"hosting_type": "cloud"}), bigcloud.ErrInvalidHostingType)
	assert.ErrorIs(s.T(), s.svc.UpdateNode(plain.ID, map[string]any{"hosting_type": 3}), bigcloud.ErrInvalidHostingType)

	features.SetVersion("5.0.0")
	assert.ErrorIs(s.T(), s.svc.UpdateNode(plain.ID, map[string]any{"hosting_type": "big_cloud"}), bigcloud.ErrFeatureDisabled)
}
