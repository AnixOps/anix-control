package handler

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/AnixOps/anix-control/v5/internal/bigcloud"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/AnixOps/anix-control/v5/internal/quota"
	"github.com/AnixOps/anix-control/v5/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
)

// NodeHandler 节点处理器
type NodeHandler struct {
	nodeService    *service.NodeService
	nodeLogService *service.NodeLogService
}

// NewNodeHandler 创建节点处理器
func NewNodeHandler() *NodeHandler {
	return &NodeHandler{
		nodeService:    service.NewNodeService(),
		nodeLogService: service.NewNodeLogService(),
	}
}

// ========== 管理员节点管理 ==========

// CreateNode godoc
// @Summary 创建节点
// @Description 管理员手动创建节点
// @Tags 管理端-节点
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param request body model.Node true "节点信息 (hosting_type: standard 或 big_cloud)"
// @Success 200 {object} map[string]any
// @Failure 400 {object} map[string]any
// @Failure 500 {object} map[string]any
// @Router /admin/nodes [post]
func (h *NodeHandler) CreateNode(c *gin.Context) {
	// hosting_type is not a field of the node's JSON (it stays out of every
	// node answer), so the body is bound twice: the node, then the hosting type.
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"message": "参数错误", "error": err.Error()})
		return
	}
	var node model.Node
	var hosting struct {
		HostingType *string `json:"hosting_type"`
	}
	if err := binding.JSON.BindBody(body, &node); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"message": "参数错误", "error": err.Error()})
		return
	}
	if err := json.Unmarshal(body, &hosting); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"message": "参数错误", "error": err.Error()})
		return
	}
	if hosting.HostingType != nil {
		node.HostingType = *hosting.HostingType
	}

	if err := h.nodeService.CreateNode(&node); err != nil {
		if errors.Is(err, quota.ErrExceeded) {
			c.JSON(http.StatusForbidden, gin.H{"message": "已达到授权的节点数上限", "error": err.Error()})
			return
		}
		if hostingTypeRefused(err) {
			c.JSON(http.StatusBadRequest, gin.H{"message": "托管类型无效或不可用", "error": err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"message": "创建失败", "error": err.Error()})
		return
	}

	panelSuccess(c, gin.H{"node_id": node.ID})
}

// UpdateNode godoc
// @Summary 更新节点
// @Description 管理员更新指定节点的信息
// @Tags 管理端-节点
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path int true "节点ID"
// @Param request body map[string]any true "节点更新信息"
// @Success 200 {object} map[string]any
// @Failure 400 {object} map[string]any
// @Failure 500 {object} map[string]any
// @Router /admin/nodes/{id} [put]
func (h *NodeHandler) UpdateNode(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"message": "无效的节点ID"})
		return
	}

	var updates map[string]any
	if err := c.ShouldBindJSON(&updates); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"message": "参数错误"})
		return
	}

	// The service never updates the node's id or credentials (id, api_key,
	// api_key_hash, secret), in any spelling.
	if err := h.nodeService.UpdateNode(uint(id), updates); err != nil {
		if hostingTypeRefused(err) {
			c.JSON(http.StatusBadRequest, gin.H{"message": "托管类型无效或不可用", "error": err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"message": "更新失败"})
		return
	}

	panelSuccess(c, gin.H{"message": "更新成功"})
}

// hostingTypeRefused tells whether err refuses a node's hosting type.
func hostingTypeRefused(err error) bool {
	return errors.Is(err, bigcloud.ErrInvalidHostingType) || errors.Is(err, bigcloud.ErrFeatureDisabled) || errors.Is(err, bigcloud.ErrBigCloudNode)
}
