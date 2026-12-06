package model

import (
	"time"
)

// NodeStatus 节点状态
type NodeStatus int

const (
	NodeStatusPending  NodeStatus = 0 // 待审核
	NodeStatusOnline   NodeStatus = 1 // 在线
	NodeStatusOffline  NodeStatus = 2 // 离线
	NodeStatusDisabled NodeStatus = 3 // 已禁用
)

// Hosting types of a node (Node.HostingType).
const (
	HostingStandard = "standard"
	HostingBigCloud = "big_cloud"
)

// Node 节点模型 (物理服务器)
type Node struct {
	ID           uint       `gorm:"primaryKey" json:"id"`
	Name         string     `gorm:"size:255" json:"name"`           // 节点名称
	Host         string     `gorm:"size:255" json:"host"`           // 服务器地址 (IP或域名)
	Port         int        `gorm:"default:443" json:"port"`        // API通信端口
	Status       NodeStatus `gorm:"default:0" json:"status"`        // 节点状态
	Tags         *string    `gorm:"size:255" json:"tags"`           // 标签 (JSON array)
	GroupID      *uint      `gorm:"index" json:"group_id"`          // 节点分组
	Rate         float64    `gorm:"default:1" json:"rate"`          // 流量倍率
	TrafficRate  float64    `gorm:"default:1" json:"traffic_rate"`  // 计费倍率
	Sort         int        `gorm:"default:0" json:"sort"`          // 排序
	Show         int        `gorm:"default:1" json:"show"`          // 是否显示给用户
	AutoRegister int        `gorm:"default:0" json:"auto_register"` // 是否自动注册的节点

	// 父子节点 (中转链路: 落地节点为根, 转发节点为子, 支持多级)
	ParentID *uint `gorm:"index" json:"parent_id"` // 上级节点ID, nil=根节点(落地节点)

	// Node groups (internal/nodegroup): the group whose join token created
	// the node, the machine fingerprint it joined with (it selects the node
	// a reinstalled machine may rejoin, never authentication), its approval
	// (NodeApproval*) and the public address it joined from. They stay out
	// of the /api/v2 answers, which the packages' native routes must match
	// byte for byte; the node group API answers them.
	NodeGroupID        *uint  `gorm:"index" json:"-"`
	MachineFingerprint string `gorm:"size:64;index" json:"-"`
	Approval           string `gorm:"size:16;not null;default:'approved'" json:"-"`
	LastPublicAddress  string `gorm:"size:64" json:"-"`

	// AgentCertLifetimeDays is the lifetime of the Agent's mTLS certificate an
	// administrator chose for this node (agentpki.SetCertificateDays); 0 is the
	// default. It stays out of the /api/v2 answers.
	AgentCertLifetimeDays int `gorm:"not null;default:0" json:"-"`

	// HostingType is how the node's machine is hosted (internal/bigcloud):
	// HostingStandard, or HostingBigCloud for a mainland big-cloud machine
	// that runs only the Agent and forwards with its nftables.
	HostingType string `gorm:"size:16;not null;default:'standard'" json:"hosting_type"`

	// 月流量限额 (仅本节点自身, 不含子节点单独限额; 子节点流量会同时累加到父节点)
	MonthlyLimit    *int64 `json:"monthly_limit"`                      // 月流量限额(字节), nil=不限
	MonthlyUpload   int64  `gorm:"default:0" json:"monthly_upload"`    // 本月已用上传流量
	MonthlyDownload int64  `gorm:"default:0" json:"monthly_download"`  // 本月已用下载流量
	MonthlyResetDay int    `gorm:"default:1" json:"monthly_reset_day"` // 每月流量重置日 (1-28)

	// 高级配置 (直接JSON编辑)
	RawConfig *string `gorm:"type:text" json:"raw_config"` // 原始配置 (JSON, 优先级最高)

	// 服务器信息 (由节点上报)
	ServerIP      *string `gorm:"size:45" json:"server_ip"`      // 实际服务器IP
	ServerVersion *string `gorm:"size:50" json:"server_version"` // 节点程序版本
	ServerOS      *string `gorm:"size:100" json:"server_os"`     // 操作系统信息
	CPUUsage      float64 `gorm:"default:0" json:"cpu_usage"`    // CPU使用率
	MemoryUsage   float64 `gorm:"default:0" json:"memory_usage"` // 内存使用率
	DiskUsage     float64 `gorm:"default:0" json:"disk_usage"`   // 磁盘使用率
	Uptime        int64   `gorm:"default:0" json:"uptime"`       // 运行时间(秒)
	OnlineUsers   int     `gorm:"default:0" json:"online_users"` // 在线用户数

	// 运行时健康状态 (由支持运行时自愈的节点上报)
	RuntimeHealthy   bool   `gorm:"default:true" json:"runtime_healthy"`
	RuntimeError     string `gorm:"type:text" json:"runtime_error"`
	RuntimeCheckedAt *int64 `json:"runtime_checked_at"`

	// 流量统计
	TotalUpload   int64 `gorm:"default:0" json:"total_upload"`   // 总上传流量
	TotalDownload int64 `gorm:"default:0" json:"total_download"` // 总下载流量

	// 时间戳
	LastCheckAt *int64    `json:"last_check_at"` // 最后心跳时间
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`

	// 关联
	Protocols []NodeProtocol `gorm:"foreignKey:NodeID" json:"protocols,omitempty"`
}

func (Node) TableName() string {
	return "v5_node"
}

// IsOnline 检查节点是否在线 (5分钟内有心跳)
func (n *Node) IsOnline() bool {
	if n.LastCheckAt == nil {
		return false
	}
	return time.Now().Unix()-*n.LastCheckAt < 300
}

// ProtocolType 协议类型
type ProtocolType string

const (
	ProtocolVMess       ProtocolType = "vmess"
	ProtocolVLESS       ProtocolType = "vless"
	ProtocolTrojan      ProtocolType = "trojan"
	ProtocolShadowsocks ProtocolType = "shadowsocks"
	ProtocolHysteria2   ProtocolType = "hysteria2"
	ProtocolTUIC        ProtocolType = "tuic"
	ProtocolAnyTLS      ProtocolType = "anytls"
	ProtocolWireGuard   ProtocolType = "wireguard"
	// ProtocolIWAN is a Panabit iWAN layer-3 tunnel served by anixcore. It
	// has no encryption and no subscription link: users enter the login by
	// hand or use the iwand configuration (subscription format "iwan").
	ProtocolIWAN ProtocolType = "iwan"
	// ProtocolANX is ANX-A, AnixOps' private protocol with the A2 jacket,
	// served by anx-node on TCP. Users get an
	// anx:// link in the AnixOps Net subscription; other clients cannot
	// speak it.
	ProtocolANX ProtocolType = "anx"
	// ProtocolSnell is Snell served by anixcore: TCP with the protocol's
	// own encryption, no TLS and no transport. A protocol has one PSK and
	// a user's key is their UUID (the Surge userkey), so only a client
	// that names a user key can log in.
	ProtocolSnell ProtocolType = "snell"
)

// NodeProtocol 节点协议配置
type NodeProtocol struct {
	ID      uint         `gorm:"primaryKey" json:"id"`
	NodeID  uint         `gorm:"index" json:"node_id"`      // 所属节点
	Name    string       `gorm:"size:100" json:"name"`      // 协议名称
	Type    ProtocolType `gorm:"size:20;index" json:"type"` // 协议类型
	Port    int          `json:"port"`                      // 监听端口
	Enable  int          `gorm:"default:1" json:"enable"`   // 是否启用 (节点端是否运行)
	Show    int          `gorm:"default:1" json:"show"`     // 是否显示在订阅中
	Sort    int          `gorm:"default:0" json:"sort"`     // 排序
	GroupID *uint        `gorm:"index" json:"group_id"`     // 所属订阅分组 (如果为空则跟随节点)

	// 通用配置
	Host *string `gorm:"size:255" json:"host"` // 连接地址 (可覆盖节点host)
	TLS  int     `gorm:"default:0" json:"tls"` // TLS模式: 0=无, 1=TLS, 2=Reality
	ALPN *string `gorm:"size:100" json:"alpn"` // ALPN设置

	// 协议特定配置 (JSON)
	Settings          *string `gorm:"type:text" json:"settings"`           // 协议配置 (JSON)
	TLSSettings       *string `gorm:"type:text" json:"tls_settings"`       // TLS配置 (JSON)
	Transport         *string `gorm:"size:20" json:"transport"`            // 传输层: tcp, ws, grpc, quic, h2
	TransportSettings *string `gorm:"type:text" json:"transport_settings"` // 传输层配置 (JSON)

	// Reality 配置
	RealitySettings *string `gorm:"type:text" json:"reality_settings"` // Reality配置 (JSON)

	// 自定义配置 (全量覆盖)
	CustomConfig *string `gorm:"type:text" json:"custom_config"` // 自定义配置 (JSON, 优先级最高)

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`

	// 关联
	Node               *Node               `gorm:"foreignKey:NodeID" json:"node,omitempty"`
	SubscriptionGroups []SubscriptionGroup `gorm:"many2many:v5_subscription_group_node_protocols;" json:"subscription_groups,omitempty"`
}

func (NodeProtocol) TableName() string {
	return "v5_node_protocol"
}

// WireGuardPeer stores the panel-managed per-user WireGuard credentials for a
// concrete node protocol. It is keyed by protocol+user so subscriptions stay
// stable across refreshes.
type WireGuardPeer struct {
	ID             uint      `gorm:"primaryKey" json:"id"`
	NodeProtocolID uint      `gorm:"uniqueIndex:idx_wg_peer_protocol_user;index;uniqueIndex:idx_wg_peer_protocol_ip" json:"node_protocol_id"`
	UserID         uint      `gorm:"uniqueIndex:idx_wg_peer_protocol_user;index" json:"user_id"`
	PeerIP         string    `gorm:"size:64;uniqueIndex:idx_wg_peer_protocol_ip" json:"peer_ip"`
	PrivateKey     string    `gorm:"size:64" json:"-"`
	PublicKey      string    `gorm:"size:64" json:"public_key"`
	PresharedKey   string    `gorm:"size:64" json:"-"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`

	NodeProtocol *NodeProtocol `gorm:"foreignKey:NodeProtocolID" json:"node_protocol,omitempty"`
	User         *User         `gorm:"foreignKey:UserID" json:"user,omitempty"`
}

func (WireGuardPeer) TableName() string {
	return "v5_wireguard_peer"
}

// ProtocolTemplate 协议模板 (快速添加)
type ProtocolTemplate struct {
	Type        ProtocolType `json:"type"`
	Name        string       `json:"name"`
	Description string       `json:"description"`
	DefaultPort int          `json:"default_port"`
	Settings    string       `json:"settings"`         // 默认配置JSON
	TLS         int          `json:"tls"`              // 0=无, 1=TLS, 2=Reality
	TLSSettings string       `json:"tls_settings"`     // TLS配置JSON
	Transport   string       `json:"transport"`        // tcp, ws, etc.
	Reality     string       `json:"reality_settings"` // Reality配置JSON
}

// GetProtocolTemplates 获取协议模板列表
func GetProtocolTemplates() []ProtocolTemplate {
	return []ProtocolTemplate{
		{
			Type:        ProtocolVLESS,
			Name:        "VLESS + Reality (推荐)",
			Description: "目前推荐的协议组合，安全性和连接可靠性最好",
			DefaultPort: 443,
			TLS:         2, // Reality
			Settings:    `{"flow":"xtls-rprx-vision"}`,
			TLSSettings: `{"fingerprint":"chrome","server_name":"www.microsoft.com"}`,
			Reality:     `{"short_id":"6ba85179e30d4fc2","dest":"www.microsoft.com:443"}`,
			Transport:   "tcp",
		},
		{
			Type:        ProtocolVMess,
			Name:        "VMess + WebSocket + TLS",
			Description: "经典的 CDN 转发配置，适合配合 Cloudflare 等使用",
			DefaultPort: 443,
			TLS:         1, // TLS
			Settings:    `{}`,
			TLSSettings: `{"allowInsecure":false}`,
			Transport:   "ws",
		},
		{
			Type:        ProtocolTrojan,
			Name:        "Trojan",
			Description: "基于 TLS 的 HTTPS 端口协议，简单稳定",
			DefaultPort: 443,
			TLS:         1,
			Settings:    `{}`,
			Transport:   "tcp",
		},
		{
			Type:        ProtocolShadowsocks,
			Name:        "Shadowsocks (2022-Blake3)",
			Description: "高性能的加密传输协议",
			DefaultPort: 8388,
			TLS:         0,
			Settings:    `{"method":"2022-blake3-aes-128-gcm"}`,
			Transport:   "tcp",
		},
		{
			Type:        ProtocolHysteria2,
			Name:        "Hysteria2",
			Description: "基于 UDP 的高速传输协议，适合高丢包环境",
			DefaultPort: 443,
			TLS:         1,
			Settings:    `{"up_mbps":100,"down_mbps":100,"obfs":"salamander","obfs-password":"auth_password"}`,
			Transport:   "udp",
		},
		{
			Type:        ProtocolTUIC,
			Name:        "TUIC v5",
			Description: "基于 QUIC 的现代传输协议",
			DefaultPort: 443,
			TLS:         1,
			Settings:    `{"congestion_control":"bbr"}`,
			Transport:   "udp",
		},
		{
			Type:        ProtocolWireGuard,
			Name:        "WireGuard",
			Description: "WireGuard 用户接入，本机终止并出口（跨境链路走网络模型）",
			DefaultPort: 51820,
			TLS:         0,
			Settings:    `{"cidr":"10.66.0.0/24","server_address":"10.66.0.1/24","server_public_key":"","mtu":1280,"dns":["1.1.1.1","8.8.8.8"],"allowed_ips":["0.0.0.0/0"]}`,
			Transport:   "udp",
		},
		{
			Type:        ProtocolIWAN,
			Name:        "Panabit iWAN",
			Description: "UDP 三层隧道，接入 iwand、OpenWrt、Panabit 等 iWAN 客户端；协议不加密，只适合可信线路",
			DefaultPort: 4500,
			TLS:         0,
			Settings:    `{"pool":"10.66.0.0/16","mtu":1400,"dns_upstream":"1.1.1.1","allow_encrypt":true,"allow_client_to_client":false,"fixed_addresses":{}}`,
			Transport:   "udp",
		},
		{
			Type:        ProtocolANX,
			Name:        "ANX",
			Description: "AnixOps 私有协议 ANX-A（A2 外衣，TCP），只有 AnixOps Net 客户端能连；节点需运行 anx-node 内核",
			DefaultPort: 8443,
			TLS:         0,
			Settings:    `{"server_names":["www.apple.com"],"dest":"www.apple.com:443","alpn":["h2","http/1.1"]}`,
			Transport:   "tcp",
		},
		{
			Type:        ProtocolSnell,
			Name:        "Snell",
			Description: "Snell v4，TCP，自带加密；PSK 在表单里随机生成，用户用各自的密钥登录",
			DefaultPort: 6160,
			TLS:         0,
			Settings:    `{"version":4}`,
			Transport:   "tcp",
		},
	}
}
