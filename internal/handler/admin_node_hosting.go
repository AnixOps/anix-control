package handler

import (
	"net/http"
	"strconv"
	"time"

	"github.com/AnixOps/anix-control/sdk/agentcontrol"
	networkv1 "github.com/AnixOps/anix-control/sdk/api/network/v1"
	"github.com/AnixOps/anix-control/sdk/network"
	"github.com/AnixOps/anix-control/v5/internal/bigcloud"
	"github.com/AnixOps/anix-control/v5/internal/database"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/AnixOps/anix-control/v5/internal/relayroute"
	"github.com/gin-gonic/gin"
	"google.golang.org/protobuf/encoding/protojson"
	"gorm.io/gorm"
)

// Warning codes of a node's hosting view.
const (
	HostingWarningNoRelay      = "no_relay"
	HostingWarningUpgradeAgent = "upgrade_agent"
	HostingWarningFlushRuleset = "flush_ruleset_at_boot"
	// HostingWarningReinstallViaRelay: the node's Agent was enrolled before
	// the node's last change, so it may have been installed directly.
	HostingWarningReinstallViaRelay = "reinstall_through_relay"
)

// AdminNodeHostingHandler answers a node's hosting view: its hosting type
// (internal/bigcloud) and, for a big-cloud node, what is wrong with its
// setup, with what its Agent reported of the host's firewall.
type AdminNodeHostingHandler struct {
	db func() *gorm.DB
}

// NewAdminNodeHostingHandler reads the kernel database.
func NewAdminNodeHostingHandler() *AdminNodeHostingHandler {
	return &AdminNodeHostingHandler{db: database.Get}
}

// HostingWarning is one thing wrong with a node's hosting.
type HostingWarning struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// HostFirewallView is the Agent's report on the host's firewall; the
// targets of the host's own rules stay out of it.
type HostFirewallView struct {
	CloudProvider         string `json:"cloud_provider"`
	FlushRulesetAtBoot    bool   `json:"flush_ruleset_at_boot"`
	BootConfigPath        string `json:"boot_config_path"`
	TableRestoredAtUnixMs int64  `json:"table_restored_at_unix_ms"`
	ForeignDnatCount      int    `json:"foreign_dnat_count"`
}

// NodeHostingView is the answer.
type NodeHostingView struct {
	HostingType string `json:"hosting_type"`
	// FeatureEnabled is false when this build does not run big-cloud nodes;
	// the hosting type then cannot be set to big_cloud.
	FeatureEnabled bool `json:"feature_enabled"`
	// SuggestBigCloud is true for a standard node whose Agent detected a
	// mainland big-cloud provider.
	SuggestBigCloud bool              `json:"suggest_big_cloud"`
	Warnings        []HostingWarning  `json:"warnings"`
	HostFirewall    *HostFirewallView `json:"host_firewall"`
}

// Get godoc
// @Summary 节点托管视图
// @Description 节点的托管类型 (standard 或 big_cloud)、告警 (大厂云节点未配置大陆中继、Agent 需升级、开机配置含 flush ruleset) 和 Agent 上报的主机防火墙信息 (云厂商提示、最近一次恢复时间、非面板 nftables 表中的 DNAT 规则数量; 不含规则目标)。
// @Tags 管理端-节点
// @Produce json
// @Security BearerAuth
// @Param id path int true "节点ID"
// @Success 200 {object} NodeHostingView
// @Failure 400 {object} map[string]any
// @Failure 404 {object} map[string]any
// @Router /api/v4/admin/nodes/{id}/hosting [get]
func (h *AdminNodeHostingHandler) Get(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || id == 0 {
		kernelError(c, http.StatusBadRequest, "invalid_request", "invalid node id")
		return
	}
	view, err := nodeHostingView(h.db(), uint32(id))
	if err != nil {
		kernelDBError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	kernelData(c, http.StatusOK, view)
}

func nodeHostingView(db *gorm.DB, id uint32) (NodeHostingView, error) {
	var nodes []model.Node
	if err := db.Select("id", "hosting_type", "updated_at").Where("id = ?", id).Limit(1).Find(&nodes).Error; err != nil {
		return NodeHostingView{}, err
	}
	if len(nodes) == 0 {
		return NodeHostingView{}, gorm.ErrRecordNotFound
	}
	view := NodeHostingView{HostingType: nodes[0].HostingType, FeatureEnabled: bigcloud.Enabled(), Warnings: []HostingWarning{}}
	if view.HostingType == "" {
		view.HostingType = model.HostingStandard
	}
	if !view.FeatureEnabled {
		return view, nil
	}
	node := agentcontrol.AgentNode{Kind: agentcontrol.NodeKindProxy, ID: id}
	var devices []model.NetworkDevice
	if db.Migrator().HasTable(&model.NetworkDevice{}) {
		if err := db.Where("node_ref = ?", node.String()).Limit(1).Find(&devices).Error; err != nil {
			return view, err
		}
	}
	var status *networkv1.NetworkStatus
	if len(devices) > 0 && devices[0].StatusJSON != "" {
		status = &networkv1.NetworkStatus{}
		if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal([]byte(devices[0].StatusJSON), status); err != nil {
			status = nil
		}
	}
	firewall := status.GetHostFirewall()
	if status != nil && status.HostFirewall != nil {
		view.HostFirewall = &HostFirewallView{
			CloudProvider: firewall.GetCloudProvider(), FlushRulesetAtBoot: firewall.GetFlushRulesetAtBoot(),
			BootConfigPath: firewall.GetBootConfigPath(), TableRestoredAtUnixMs: firewall.GetTableRestoredAtUnixMs(),
			ForeignDnatCount: len(firewall.GetForeignDnats()),
		}
	}
	if view.HostingType != model.HostingBigCloud {
		view.SuggestBigCloud = network.KnownCloudProvider(firewall.GetCloudProvider())
		return view, nil
	}
	route, err := relayroute.ForNode(db, node)
	if err != nil {
		return view, err
	}
	if len(route.Relays) == 0 {
		view.Warnings = append(view.Warnings, HostingWarning{Code: HostingWarningNoRelay, Message: "大厂云节点未配置大陆中继"})
	}
	caps := &networkv1.DeviceCapabilities{}
	if len(devices) > 0 && devices[0].Negotiated && devices[0].CapabilitiesJSON != "" {
		_ = (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal([]byte(devices[0].CapabilitiesJSON), caps)
	}
	if !caps.GetKernelForwards() {
		view.Warnings = append(view.Warnings, HostingWarning{Code: HostingWarningUpgradeAgent, Message: "需升级 Agent"})
	}
	if firewall.GetFlushRulesetAtBoot() {
		view.Warnings = append(view.Warnings, HostingWarning{
			Code: HostingWarningFlushRuleset, Message: "机器开机配置含 flush ruleset，重载会清掉面板规则；Agent 会自动恢复",
		})
	}
	direct, err := agentEnrolledBefore(db, node, nodes[0].UpdatedAt)
	if err != nil {
		return view, err
	}
	if direct {
		view.Warnings = append(view.Warnings, HostingWarning{
			Code: HostingWarningReinstallViaRelay, Message: "Agent 在节点最近一次变更前安装，可能直连面板；请通过中继以 --no-kernel 重新安装",
		})
	}
	return view, nil
}

// agentEnrolledBefore tells whether node has a live Agent enrollment that was
// used before changedAt. Control does not record the path an Agent connects
// by (a relay's PROXY v2 header replaces the peer address), so this is the
// signal that is knowable: the install predates the node's last update,
// which includes switching it to big_cloud, and so predates the relay
// requirement that update may have brought.
func agentEnrolledBefore(db *gorm.DB, node agentcontrol.AgentNode, changedAt time.Time) (bool, error) {
	if changedAt.IsZero() || !db.Migrator().HasTable(&model.AgentEnrollment{}) {
		return false, nil
	}
	var count int64
	err := db.Model(&model.AgentEnrollment{}).
		Where("node_kind = ? AND node_id = ? AND used_at IS NOT NULL AND used_at < ? AND revoked_at IS NULL", node.Kind, node.ID, changedAt).
		Count(&count).Error
	return count > 0, err
}
