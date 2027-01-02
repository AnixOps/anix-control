package migrations_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/AnixOps/anix-control/v5/internal/database/migrations"
	"github.com/AnixOps/anix-control/v5/internal/lease"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"gorm.io/plugin/soft_delete"
)

// The legacy oracle: how Control prepared its schema before the migration
// runner (cmd/server bootstrapDatabase at go_dev 4eb87485, release 4.2.1):
// migrateSchema (AutoMigrate of the application models; in production only
// the missing tables), then the Ensure* schema steps at every start. It is
// kept here, schema statements only, as the oracle the baseline was
// recorded from and is compared with (TestBaselineEqualsTheLegacySchema).
//
// legacyModelsPrepare builds the schema from today's models, which later
// migrations change, plus the tables later migrations create (laterModels).
// legacyFluxPrepare is the legacy start's schema work on the flux
// forwarding tables, which 0028_drop_flux_tables dropped: the v4.2
// upgrade's own tables (forwardlegacy.EnsureSchema), the flux models of
// migrateSchema and the Ensure* steps of the flux runtime.
func legacyFluxPrepare(db *gorm.DB) error {
	migrator := db.Migrator()
	for _, value := range []any{&retiredForwardLegacyArchive{}, &retiredForwardLegacyNode{}, &retiredForwardLegacyDrop{}} {
		if !migrator.HasTable(value) {
			if err := migrator.CreateTable(value); err != nil {
				return err
			}
		}
	}
	if err := db.AutoMigrate(
		&retiredForwardRule{}, &retiredForwardRoute{}, &retiredForwardLog{}, &retiredForwardStats{},
		&retiredForwardTunnel{}, &retiredForwardUserTunnel{}, &retiredForward{}, &retiredForwardPortBinding{}, &retiredSpeedLimit{},
		&retiredForwardTrafficCursor{}, &retiredForwardAgentBridgeTask{}, &retiredForwardRuntimeJob{},
	); err != nil {
		return err
	}
	if !migrator.HasIndex(&retiredForwardRuntimeJob{}, "idx_forward_runtime_job_active_forward") {
		// The active statuses: pending 0, running 1.
		return db.Exec("CREATE UNIQUE INDEX IF NOT EXISTS idx_forward_runtime_job_active_forward ON v2_forward_runtime_job (forward_id) WHERE forward_id IS NOT NULL AND status IN (0, 1)").Error
	}
	return nil
}

// retiredForwardLegacyArchive, retiredForwardLegacyNode and
// retiredForwardLegacyDrop are the v4.2 upgrade's models
// (model.ForwardLegacy*) as the baseline created them;
// 0028_drop_flux_tables dropped the tables and the models.
type retiredForwardLegacyArchive struct {
	ID        uint   `gorm:"primaryKey"`
	Path      string `gorm:"size:1024;not null"`
	SHA256    string `gorm:"size:64;not null"`
	SizeBytes int64
	Schema    string    `gorm:"size:64;not null"`
	Trigger   string    `gorm:"size:16;not null"`
	Actor     string    `gorm:"size:255"`
	RowCounts string    `gorm:"type:text"`
	CreatedAt time.Time `gorm:"index"`
}

func (retiredForwardLegacyArchive) TableName() string { return "v4_forward_legacy_archive" }

type retiredForwardLegacyNode struct {
	ID            uint   `gorm:"primaryKey"`
	NodeID        uint   `gorm:"not null;uniqueIndex"`
	NodeRef       string `gorm:"size:64;not null"`
	NodeName      string `gorm:"size:255"`
	State         string `gorm:"size:16;not null;index"`
	Checks        string `gorm:"type:text"`
	Detail        string `gorm:"type:text"`
	CheckedAt     *time.Time
	AbandonedAt   *time.Time
	AbandonedBy   string `gorm:"size:255"`
	AbandonReason string `gorm:"type:text"`
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

func (retiredForwardLegacyNode) TableName() string { return "v4_forward_legacy_node" }

type retiredForwardLegacyDrop struct {
	ID             uint `gorm:"primaryKey"`
	ArchiveID      uint
	ArchivePath    string `gorm:"size:1024"`
	ArchiveSHA256  string `gorm:"size:64"`
	Backup         string `gorm:"type:text"`
	Dropped        string `gorm:"type:text"`
	AlreadyMissing string `gorm:"type:text"`
	Actor          string `gorm:"size:255"`
	CreatedAt      time.Time
}

func (retiredForwardLegacyDrop) TableName() string { return "v4_forward_legacy_drop" }

// baselineDesiredConfig is the desired-config table before 0070 added the
// migration generation and authenticated session binding.
type baselineDesiredConfig struct {
	ID                uint64    `gorm:"primaryKey;autoIncrement"`
	NodeKind          string    `gorm:"size:16;not null;uniqueIndex:idx_kernel_node_desired_config_node,priority:1"`
	NodeID            uint64    `gorm:"not null;uniqueIndex:idx_kernel_node_desired_config_node,priority:2"`
	Revision          uint64    `gorm:"not null;default:0"`
	ConfigHash        string    `gorm:"size:64;not null"`
	Format            string    `gorm:"size:40;not null"`
	ConfigJSON        string    `gorm:"type:text;not null"`
	ExcludedProtocols uint32    `gorm:"not null;default:0"`
	BuiltAt           time.Time `gorm:"not null"`
	CreatedAt         time.Time `gorm:"not null"`
	UpdatedAt         time.Time `gorm:"not null"`
}

func (baselineDesiredConfig) TableName() string { return "v4_kernel_node_desired_config" }

// legacyPrepare is the legacy start as it was at the baseline: the same,
// less what later migrations added to the models (postBaselineIndexes),
// without the later tables, plus the tables later migrations dropped with
// their models (retiredKernelModels). A migration that changes a model
// records what it added in postBaselineIndexes, one that creates a table
// lists its model in laterModels, one that drops a table with its model
// keeps a frozen copy in retiredKernelModels
// (docs/reference/database-migrations.md, "Changing a model").

// legacySchemaModels is cmd/server's schemaModels() at 4eb87485.
func legacySchemaModels() []any {
	return []any{
		&model.User{}, &model.Plan{}, &model.Order{}, &model.Payment{}, &model.PaymentLog{},
		&model.ServerVMess{}, &model.ServerVLESS{}, &model.ServerTrojan{}, &model.ServerShadowsocks{},
		&model.Node{}, &model.NodeProtocol{}, &model.WireGuardPeer{},
		&model.TrafficLog{}, &model.OnlineLog{}, &model.StatUser{}, &model.StatServer{}, &model.NodeLog{},
		&model.SubscriptionGroup{}, &model.SubscriptionTemplate{}, &model.UserSubscriptionGroup{}, &model.PlanSubscriptionGroup{},
		&model.Event{},
		&model.Ticket{}, &model.TicketMessage{},
		&model.Coupon{}, &model.CouponUsage{},
		&model.Knowledge{},
		&model.ForwardNode{},
		&model.ForwardLatencyBucket{},
		&model.PaymentGateway{}, &model.PaymentRecord{},
		&model.TelegramBot{}, &model.TelegramUser{}, &model.TelegramChat{}, &model.TelegramCommand{}, &model.TelegramNotification{},
		&model.NotificationTemplate{}, &model.NotificationLog{},
		&model.UserMFA{},
		&model.UserLevel{}, &model.InviteCode{}, &model.CommissionRecord{}, &model.CommissionWithdraw{}, &model.InviteConfig{},
		&model.SystemConfig{}, &keptBackupRecord{}, &keptBackupConfig{}, &model.OperationLog{}, &model.AuditLog{},
	}
}

// keptBackupRecord is model.BackupRecord as the baseline created it (as v2_,
// undoTablePrefix gives it that name back). The
// model went with the old backup service (Control's backups are v5_backup);
// its table stays in the schema, unused, until a cleanup migration drops
// it, so both the baseline's start and today's create it.
type keptBackupRecord struct {
	ID        uint   `gorm:"primaryKey"`
	Name      string `gorm:"size:100"`
	Type      string `gorm:"size:20"`
	Size      int64
	Path      string `gorm:"size:255"`
	Status    int    `gorm:"default:0"`
	Error     string `gorm:"type:text"`
	Auto      bool   `gorm:"default:false"`
	CreatedBy *uint

	CompletedAt *time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func (keptBackupRecord) TableName() string { return "v5_backup_record" }

// keptBackupConfig is model.BackupConfig as the baseline created it: the
// schedule, retention and S3 settings nothing executed. Kept like
// keptBackupRecord.
type keptBackupConfig struct {
	ID             uint   `gorm:"primaryKey"`
	Enabled        bool   `gorm:"default:false"`
	AutoBackup     bool   `gorm:"default:false"`
	Schedule       string `gorm:"size:50"`
	RetentionDays  int    `gorm:"default:7"`
	BackupDatabase bool   `gorm:"default:true"`
	BackupFiles    bool   `gorm:"default:false"`
	StorageType    string `gorm:"size:20;default:local"`
	StoragePath    string `gorm:"size:255"`
	S3Bucket       string `gorm:"size:100"`
	S3Region       string `gorm:"size:50"`
	S3Endpoint     string `gorm:"size:255"`
	S3AccessKey    string `gorm:"size:100"`
	S3SecretKey    string `gorm:"size:100"`

	CreatedAt time.Time
	UpdatedAt time.Time
}

func (keptBackupConfig) TableName() string { return "v5_backup_config" }

// postBaselineIndexes are the indexes later migrations added to the models:
// the legacy start of the baseline did not create them. legacyPrepare drops
// them after building from the models, so the databases it prepares are the
// baseline's and the adoption tests keep describing databases earlier
// releases left (an index is dropped here; a column a migration adds would
// be dropped the same way, after its index).
var postBaselineIndexes = []struct{ table, index string }{
	{"v2_server_log", "idx_v2_server_log_bucket"}, // 0002_server_log_buckets
}

// laterModels are the models of the tables later migrations create: the
// legacy start never had them, so legacyPrepare does not create them and
// legacyModelsPrepare does.
func laterModels() []any {
	return []any{
		&model.ACMECacheEntry{},            // 0003_acme_cache
		&model.Backup{},                    // 0005_backups
		&model.DestinationStat{},           // 0006_destination_stats
		&model.EgressRoute{},               // 0007_egress_routes
		&model.RealityTargetProbe{},        // 0008_reality_target_probes
		&model.RealityTargetAuto{},         // 0009_reality_target_auto
		&model.NodeEntry{},                 // 0010_node_entries
		&model.SubscriptionGroupProtocol{}, // 0011_subscription_group_protocols
		&model.ForwardRouteSubscription{},  // 0012_forward_route_subscriptions
		&model.IWANLine{},                  // 0013_iwan_lines
		&model.KernelForwardLatency{},      // 0014_forward_latency
		&model.KernelForwardDNSVantage{},   // 0015_forward_dns_vantage
		&model.NetworkModel{},              // 0016_network_model
		&model.NetworkTransportKey{},       // 0016_network_model
		&model.NetworkDevice{},             // 0016_network_model
		&model.NodeNetwork{},               // 0018_node_network
		&model.ReverseProxy{},              // 0022_reverse_proxies
		&model.ReverseProxyACMEAccount{},   // 0022_reverse_proxies
		&model.NodeUplinks{},               // 0023_node_uplinks
		&model.TrafficCategoryRule{},       // 0024_traffic_categories
		&model.TrafficCategorySource{},     // 0024_traffic_categories
		&model.NodeExitPolicy{},            // 0029_node_exit_policy
		&model.UserSS2022Key{},             // 0030_ss2022_user_keys
		&model.L2Standby{},                 // 0032_cross_border_standby_and_entry_pools
		&model.EntryPoolPolicy{},           // 0032_cross_border_standby_and_entry_pools
		&model.UserEntryPool{},             // 0032_cross_border_standby_and_entry_pools
		&model.ClientFailureReport{},       // 0032_cross_border_standby_and_entry_pools
		&model.Line{},                      // 0035_network_lines, 0036_forward_routes_as_lines
		&model.Transport{},                 // 0035_network_lines
		&model.EntitlementDevice{},         // 0037_entitlement_devices
		&model.ReachVantage{},              // 0039_reach_probes
		&model.ReachProbe{},                // 0039_reach_probes
		&model.NodeTemporaryProxy{},        // 0044_node_temporary_proxies
		&model.MeshRegion{},                // 0045_mesh_regions
		&model.MeshMember{},                // 0045_mesh_regions
		&model.MeshStatus{},                // 0045_mesh_regions
		&model.MeshSettings{},              // 0046_mesh_addresses
		&model.MeshDevice{},                // 0046_mesh_addresses
		&model.MeshHostGroup{},             // 0046_mesh_addresses
		&model.MeshDeviceName{},            // 0046_mesh_addresses
		&model.MeshRegionChange{},          // 0046_mesh_addresses
		&model.MeshEnrollment{},            // 0047_mesh_enrollment
		&model.MeshDeviceToken{},           // 0047_mesh_enrollment
		&model.MeshFullNode{},              // 0048_mesh_full_nodes
		&model.MeshExternalBridge{},        // 0051_mesh_external_bridges
		&model.MeshBridgeHold{},            // 0051_mesh_external_bridges
		&model.MeshPath{},                  // 0054_mesh_paths
		&model.MeshAutoNode{},              // 0058_mesh_auto_nodes
		&model.MeshLegacyNetwork{},         // 0059_mesh_legacy_networks
		&model.MeshLegacyBridge{},          // 0059_mesh_legacy_networks
		&model.MeshNodeLocalLegacy{},       // 0064_mesh_local_legacy_transition_port
		&model.MeshLegacyMember{},          // 0065_mesh_legacy_members
		&model.MeshLegacySeen{},            // 0066_mesh_legacy_progress
		&model.MeshDeviceConflictHold{},    // 0068_mesh_device_conflict_hold

		&model.MeshForwardingSourceGeneration{}, // 0069_mesh_forwarding_source_generation
		&model.MeshNativeNetwork{},              // 0072_mesh_native
		&model.MeshNativeCAKey{},                // 0072_mesh_native
		&model.MeshNativeNode{},                 // 0072_mesh_native
		&model.MeshNativeCertificate{},          // 0072_mesh_native
		&model.MeshNativeRevocation{},           // 0072_mesh_native
		&model.MeshNativeSuspension{},           // 0072_mesh_native
		&model.MeshNativeGraph{},                // 0072_mesh_native
		&model.MeshNativePage{},                 // 0072_mesh_native
		&model.MeshNativeNonce{},                // 0072_mesh_native
	}
}

// retiredRouteModeRevision is model.RouteModeRevision as the baseline
// created it; 0004_drop_route_modes dropped the table and the model.
type retiredRouteModeRevision struct {
	ID             uint      `gorm:"primaryKey"`
	GroupID        string    `gorm:"size:36;not null;index"`
	PackageID      string    `gorm:"size:120;not null;index"`
	RouteID        string    `gorm:"size:191;not null"`
	Action         string    `gorm:"size:16;not null"`
	FromMode       string    `gorm:"size:16;not null"`
	ToMode         string    `gorm:"size:16;not null"`
	ActorUserID    uint      `gorm:"not null;default:0"`
	Actor          string    `gorm:"size:191;not null;default:''"`
	Reason         string    `gorm:"type:text;not null;default:''"`
	ConfigRevision int64     `gorm:"not null"`
	CreatedAt      time.Time `gorm:"not null;index"`
}

func (retiredRouteModeRevision) TableName() string { return "v4_kernel_route_mode_revision" }

// retiredShadowMismatchSample is model.ShadowMismatchSample as the
// baseline created it; 0004_drop_route_modes dropped the table and the
// model.
type retiredShadowMismatchSample struct {
	ID             uint      `gorm:"primaryKey"`
	PackageID      string    `gorm:"size:120;not null;uniqueIndex:idx_v4_shadow_sample_key,priority:1;index:idx_v4_shadow_sample_route,priority:1"`
	SampleID       string    `gorm:"size:32;not null;uniqueIndex:idx_v4_shadow_sample_key,priority:2"`
	RouteID        string    `gorm:"size:191;not null;index:idx_v4_shadow_sample_route,priority:2"`
	PackageVersion string    `gorm:"size:64;not null;default:''"`
	Method         string    `gorm:"size:16;not null;default:''"`
	Path           string    `gorm:"size:512;not null;default:''"`
	LegacyStatus   int       `gorm:"not null;default:0"`
	NativeStatus   int       `gorm:"not null;default:0"`
	DiffJSON       string    `gorm:"type:text;not null"`
	DiffTruncated  bool      `gorm:"not null;default:false"`
	RequestID      string    `gorm:"size:128;not null;default:''"`
	ObservedAt     time.Time `gorm:"not null;index;index:idx_v4_shadow_sample_route,priority:3"`
	CreatedAt      time.Time `gorm:"not null"`
}

func (retiredShadowMismatchSample) TableName() string { return "v4_kernel_shadow_mismatch_sample" }

// retiredLoadBalancer is model.LoadBalancer as the baseline created it;
// 0021_drop_load_balancer dropped the table and the model.
type retiredLoadBalancer struct {
	ID            uint   `gorm:"primaryKey"`
	Name          string `gorm:"size:100"`
	GroupID       uint   `gorm:"index"`
	Strategy      string `gorm:"size:20;default:round-robin"`
	HealthCheck   bool   `gorm:"default:true"`
	CheckInterval int    `gorm:"default:60"`
	CheckTimeout  int    `gorm:"default:10"`
	NodeWeights   string `gorm:"type:text"`
	Enabled       bool   `gorm:"default:true"`
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

func (retiredLoadBalancer) TableName() string { return "v2_load_balancer" }

// retiredAuthorizedKey is model.AuthorizedKey as the baseline created it;
// 0025_drop_registration_keys dropped the table and the model.
type retiredAuthorizedKey struct {
	ID        uint   `gorm:"primaryKey"`
	Name      string `gorm:"size:100"`
	Key       string `gorm:"size:64;uniqueIndex"`
	KeyHash   string `gorm:"size:64"`
	Used      int    `gorm:"default:0"`
	ExpireAt  *int64
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (retiredAuthorizedKey) TableName() string { return "v2_authorized_key" }

// retiredKernelModels are the kernel models later migrations dropped with
// their tables, frozen as the baseline had them: the legacy start of the
// baseline created them, today's models do not. legacyPrepare creates them,
// legacyModelsPrepare does not (a regenerated baseline file would list them
// after the other kernel tables).
func retiredKernelModels() []any {
	return []any{
		&retiredRouteModeRevision{}, &retiredShadowMismatchSample{}, // 0004_drop_route_modes
		&retiredLoadBalancer{},                         // 0021_drop_load_balancer
		&retiredAuthorizedKey{},                        // 0025_drop_registration_keys
		&retiredCleanAgent{}, &retiredNodeCredential{}, // 0027_drop_node_credentials
		&retiredMFALoginAttempt{}, &retiredIdentityCutoverEvent{}, // 0034_drop_identity_leftovers
		&retiredKernelForwardRoute{},                                               // 0036_forward_routes_as_lines
		&retiredPluginWebUIAsset{}, &retiredTopology{}, &retiredTopologyRevision{}, // 0042_drop_topology_and_plugin_leftovers
		&retiredTopologyVertex{}, &retiredTopologyEdge{}, &retiredTopologyDeployment{},
		&retiredTopologyDeploymentStep{}, &retiredTopologyObservedState{},
		&retiredPluginLifecyclePlan{}, &retiredPluginLifecyclePlanStep{},
		&retiredModuleEnrollment{}, &retiredModuleCertificate{}, &retiredPluginRuntime{},
	}
}

// retiredKernelForwardRoute is model.KernelForwardRoute as the baseline
// created it; 0036_forward_routes_as_lines moved the routes into v5_line
// and dropped the table and the model.
type retiredKernelForwardRoute struct {
	ID        string    `gorm:"primaryKey;size:64"`
	Owner     string    `gorm:"size:64;not null;index"`
	Revision  uint64    `gorm:"not null"`
	RouteJSON string    `gorm:"type:text;not null"`
	Enforced  string    `gorm:"size:16;not null;default:''"`
	CreatedAt time.Time `gorm:"not null"`
	UpdatedAt time.Time `gorm:"not null"`
}

func (retiredKernelForwardRoute) TableName() string { return "v4_kernel_forward_route" }

// retiredMFALoginAttempt is model.MFALoginAttempt as the baseline created
// it; 0034_drop_identity_leftovers dropped the table and the model.
type retiredMFALoginAttempt struct {
	ID        uint   `gorm:"primaryKey"`
	UserID    uint   `gorm:"index"`
	IP        string `gorm:"size:50"`
	UserAgent string `gorm:"size:255"`
	Success   bool
	Method    string    `gorm:"size:20"`
	CreatedAt time.Time `gorm:"index"`
}

func (retiredMFALoginAttempt) TableName() string { return "v2_mfa_login_attempt" }

// retiredIdentityCutoverEvent is model.IdentityCutoverEvent as the baseline
// created it; 0034_drop_identity_leftovers dropped the table and the model.
type retiredIdentityCutoverEvent struct {
	ID        uint      `gorm:"primaryKey"`
	Action    string    `gorm:"size:32;not null;index"`
	ActorID   uint      `gorm:"not null;default:0"`
	Detail    string    `gorm:"type:text;not null;default:''"`
	CreatedAt time.Time `gorm:"not null;index"`
}

func (retiredIdentityCutoverEvent) TableName() string { return "v4_kernel_identity_cutover" }

// retiredCleanAgent is model.ForwardCleanAgent as the baseline created it;
// 0027_drop_node_credentials dropped the table and the model.
type retiredCleanAgent struct {
	ID           uint       `gorm:"primaryKey"`
	NodeID       *uint      `gorm:"index"`
	Name         string     `gorm:"size:100;not null"`
	Token        string     `gorm:"size:160;not null;uniqueIndex"`
	Version      string     `gorm:"size:50"`
	Hostname     string     `gorm:"size:255"`
	OS           string     `gorm:"size:50"`
	Arch         string     `gorm:"size:50"`
	Kernel       string     `gorm:"size:120"`
	PublicIP     string     `gorm:"size:64"`
	PrivateIP    string     `gorm:"size:64"`
	Capabilities string     `gorm:"type:text"`
	Status       int        `gorm:"default:0;index"`
	LastSeen     *time.Time `gorm:"index"`
	LastError    string     `gorm:"type:text"`
	RevokedAt    *time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

func (retiredCleanAgent) TableName() string { return "v2_forward_clean_agent" }

// retiredNodeCredential is model.NodeCredential as the baseline created it;
// 0027_drop_node_credentials dropped the table and the model.
type retiredNodeCredential struct {
	ID          uint64 `gorm:"primaryKey;autoIncrement"`
	SubjectKind string `gorm:"size:32;not null;uniqueIndex:idx_v4_kernel_node_credential_subject,priority:1"`
	SubjectID   uint64 `gorm:"not null;uniqueIndex:idx_v4_kernel_node_credential_subject,priority:2"`
	Kind        string `gorm:"size:32;not null;uniqueIndex:idx_v4_kernel_node_credential_subject,priority:3;index:idx_v4_kernel_node_credential_lookup,priority:1"`
	Version     int    `gorm:"not null;default:1;uniqueIndex:idx_v4_kernel_node_credential_subject,priority:4"`
	KeyHash     string `gorm:"size:64;not null;default:'';index:idx_v4_kernel_node_credential_lookup,priority:2"`
	Value       string `gorm:"type:text;not null;default:''"`
	Sealed      bool   `gorm:"not null;default:false"`
	KEKID       string `gorm:"column:kek_id;size:64;not null;default:''"`
	Endpoint    string `gorm:"size:300;not null;default:''"`
	Status      string `gorm:"size:16;not null;default:'active';index"`
	ExpiresAt   *time.Time
	Source      string    `gorm:"size:16;not null;default:''"`
	CreatedAt   time.Time `gorm:"not null"`
	RotatedAt   *time.Time
	RevokedAt   *time.Time
}

func (retiredNodeCredential) TableName() string { return "v4_kernel_node_credential" }

// baselineNodeCredentials are the v2_node columns that
// 0027_drop_node_credentials dropped with model.Node's fields.
type baselineNodeCredentials struct {
	APIKey     string `gorm:"size:64;uniqueIndex"`
	APIKeyHash string `gorm:"size:64"`
	Secret     string `gorm:"size:255"`
}

func (baselineNodeCredentials) TableName() string { return "v2_node" }

// baselineForwardNodeToken is the v2_forward_node column that
// 0027_drop_node_credentials dropped with model.ForwardNode's field.
type baselineForwardNodeToken struct {
	APIToken string `gorm:"size:100"`
}

func (baselineForwardNodeToken) TableName() string { return "v2_forward_node" }

// baselineNodeGroup is model.NodeGroup as the baseline created it, with the
// kind, the protocol template and the subscription groups that
// 0020_node_groups_without_templates dropped with the model's fields.
type baselineNodeGroup struct {
	ID                   uint      `gorm:"primaryKey"`
	Name                 string    `gorm:"size:100;not null;uniqueIndex:ux_v5_node_group_live_name,where:deleted = 0"`
	Kind                 string    `gorm:"size:16;not null"`
	JoinTokenHash        string    `gorm:"size:64;not null;uniqueIndex"`
	JoinTokenSealed      string    `gorm:"type:text;not null"`
	TokenResetAt         time.Time `gorm:"not null"`
	TokenExpiresAt       *time.Time
	MaxNodes             int                   `gorm:"not null;default:0"`
	RequireApproval      bool                  `gorm:"not null;default:false"`
	Rate                 float64               `gorm:"not null;default:1"`
	Tags                 string                `gorm:"type:text"`
	MonthlyLimitBytes    int64                 `gorm:"not null;default:0"`
	ResetDay             int                   `gorm:"not null;default:1"`
	Sort                 int                   `gorm:"not null;default:0"`
	ProtocolTemplate     string                `gorm:"type:text"`
	SubscriptionGroupIDs string                `gorm:"type:text"`
	Deleted              soft_delete.DeletedAt `gorm:"column:deleted;not null;default:0;softDelete:flag,DeletedAtField:DeletedAt"`
	DeletedAt            *time.Time
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

func (baselineNodeGroup) TableName() string { return "v5_node_group" }

// legacyPrepare is the legacy start's schema work at the baseline on db.
// production is the env: "production" only creates missing tables of the
// application models, development and test AutoMigrate them all. The
// Ensure* steps run in both.
func legacyPrepare(t *testing.T, db *gorm.DB, production bool) {
	t.Helper()
	require.NoError(t, legacyPrepareErr(db, production, true))
	require.NoError(t, legacyFluxPrepare(db))
	require.NoError(t, db.AutoMigrate(retiredKernelModels()...))
	undoTablePrefix(t, db)
	// 0020_node_groups_without_templates dropped columns of v5_node_group:
	// the baseline's table is built from the frozen copy.
	require.NoError(t, db.Migrator().DropTable(&model.NodeGroup{}))
	require.NoError(t, db.AutoMigrate(&baselineNodeGroup{}))
	// 0027_drop_node_credentials dropped columns of v2_node and
	// v2_forward_node: the baseline's tables had them.
	require.NoError(t, db.AutoMigrate(&baselineNodeCredentials{}, &baselineForwardNodeToken{}))
	// 0042_drop_topology_and_plugin_leftovers dropped columns of
	// v3_kernel_operation.
	require.NoError(t, db.AutoMigrate(&baselineKernelOperationLinks{}))
	for _, added := range postBaselineIndexes {
		require.NoError(t, db.Exec("DROP INDEX "+added.index).Error)
	}
	// 0030_ss2022_user_keys added v4_kernel_agent_transport.protocol_revision.
	require.NoError(t, db.Exec("ALTER TABLE v4_kernel_agent_transport DROP COLUMN protocol_revision").Error)
	// 0067_agent_cert_lifetime added the node certificate lifetime columns.
	for _, table := range []string{"v2_node", "v2_forward_node"} {
		require.NoError(t, db.Exec("ALTER TABLE "+table+" DROP COLUMN agent_cert_lifetime_days").Error)
	}
	// 0071_node_hosting_type added v2_node.hosting_type.
	require.NoError(t, db.Exec("ALTER TABLE v2_node DROP COLUMN hosting_type").Error)
	// 0043_lease_generation added v4_kernel_lease.generation.
	require.NoError(t, db.Exec("ALTER TABLE v4_kernel_lease DROP COLUMN generation").Error)
	// 0062_mesh_secret_aad widened v4_kernel_node_config_status.reported_hash
	// and applied_hash from 64 characters (SQLite keeps no length).
	if dialectName(db) == migrations.DialectPostgres {
		for _, column := range []string{"reported_hash", "applied_hash"} {
			require.NoError(t, db.Exec(`ALTER TABLE "v4_kernel_node_config_status" ALTER COLUMN "`+column+`" TYPE varchar(64)`).Error)
		}
	}
}

// undoTablePrefix gives the tables 0040_table_prefix renamed their names of
// the baseline back: today's models create them as v5_, the baseline had
// v2_. It inverts the step's own statements, then (PostgreSQL) its Go part.
func undoTablePrefix(t *testing.T, db *gorm.DB) {
	t.Helper()
	var step migrations.Step
	for _, candidate := range steps(t) {
		if candidate.Name == "table_prefix" {
			step = candidate
		}
	}
	list, err := migrations.Statements(step.SQL[dialectName(db)])
	require.NoError(t, err)
	renamed := regexp.MustCompile(`^ALTER (TABLE|INDEX) "([a-z0-9_]+)" RENAME TO "([a-z0-9_]+)"$`)
	var tables, indexes []string
	for _, statement := range list {
		if match := renamed.FindStringSubmatch(statement); match != nil {
			inverse := fmt.Sprintf(`ALTER %s "%s" RENAME TO "%s"`, match[1], match[3], match[2])
			if match[1] == "TABLE" {
				tables = append(tables, inverse)
			} else {
				indexes = append(indexes, inverse)
			}
			continue
		}
		if strings.HasPrefix(statement, "CREATE ") { // SQLite: the index created again, with its former name
			index := recordedIndex.FindStringSubmatch(statement)
			require.NotNil(t, index, statement)
			former := strings.Replace(index[1], "idx_v5_", "idx_v2_", 1)
			indexes = append(indexes, `DROP INDEX "`+index[1]+`"`, strings.NewReplacer(
				"`"+index[1]+"`", "`"+former+"`", "`"+index[2]+"`", "`v2_"+strings.TrimPrefix(index[2], "v5_")+"`").Replace(statement))
		}
	}
	require.Len(t, tables, 51)
	for _, statement := range append(tables, indexes...) {
		require.NoError(t, db.Exec(statement).Error, statement)
	}
	if db.Name() == "postgres" {
		require.NoError(t, migrations.RenameDerived(db, "v5_", "v2_"))
	}
}

// legacyModelsPrepare is the legacy start's schema work with today's
// models, plus the tables later migrations create: the schema
// TestFreshSchemaEqualsTheLegacySchema compares with the migrations', so a
// model changed or added without a migration fails there.
func legacyModelsPrepare(t *testing.T, db *gorm.DB, production bool) {
	t.Helper()
	require.NoError(t, legacyPrepareErr(db, production, false))
	require.NoError(t, db.AutoMigrate(laterModels()...))
}

func legacyPrepareErr(db *gorm.DB, production, baseline bool) error {
	migrator := db.Migrator()
	// migrateSchema (less the flux tables: legacyFluxPrepare)
	models := legacySchemaModels()
	if production {
		var missing []any
		for _, value := range models {
			if !migrator.HasTable(value) {
				missing = append(missing, value)
			}
		}
		if len(missing) == len(models) {
			if err := db.AutoMigrate(models...); err != nil {
				return err
			}
		} else {
			for _, value := range missing {
				if err := migrator.CreateTable(value); err != nil {
					return err
				}
			}
		}
	} else if err := db.AutoMigrate(models...); err != nil {
		return err
	}
	// EnsureWireGuardPeerSchema, EnsureNodeRuntimeHealthSchema
	if err := db.AutoMigrate(&model.WireGuardPeer{}); err != nil {
		return err
	}
	if err := db.AutoMigrate(&model.Node{}); err != nil {
		return err
	}
	// EnsureKernelSchema (its seeding is SeedKernelDefaults now)
	kernelModels := model.KernelModels()
	if baseline {
		for i, value := range kernelModels {
			if _, desired := value.(*model.KernelNodeDesiredConfig); desired {
				kernelModels[i] = &baselineDesiredConfig{}
			}
		}
	}
	if err := db.AutoMigrate(kernelModels...); err != nil {
		return err
	}
	// (its topology tables, and their name index swap, are
	// retiredKernelModels' since 0042_drop_topology_and_plugin_leftovers)
	// nodesecrets.EnsureSchema (its state rows are EnsureStateRows now)
	if err := db.AutoMigrate(&model.ProtocolSecret{}, &model.NodeSecretSplit{}); err != nil {
		return err
	}
	// lease.EnsureSchema
	if err := db.AutoMigrate(&lease.Record{}); err != nil {
		return err
	}
	// EnsureObservabilitySchema
	if !migrator.HasTable(&model.ForwardLatencyBucket{}) {
		if err := db.AutoMigrate(&model.ForwardLatencyBucket{}); err != nil {
			return err
		}
	}
	// EnsureStatsSchema
	for _, value := range []any{&model.TrafficLog{}, &model.OnlineLog{}, &model.StatUser{}, &model.StatServer{}} {
		if err := db.AutoMigrate(value); err != nil {
			return err
		}
	}
	// EnsureForwardNodeColumns
	for _, field := range []string{"MetricsPort", "NodeGroupID", "MachineFingerprint", "Approval", "LastPublicAddress"} {
		if !migrator.HasColumn(&model.ForwardNode{}, field) {
			if err := migrator.AddColumn(&model.ForwardNode{}, field); err != nil {
				return err
			}
		}
	}
	for _, field := range []string{"NodeGroupID", "MachineFingerprint"} {
		if !migrator.HasIndex(&model.ForwardNode{}, field) {
			if err := migrator.CreateIndex(&model.ForwardNode{}, field); err != nil {
				return err
			}
		}
	}
	// EnsureAgentDiagnosticTaskSchema
	if !migrator.HasTable(&model.AgentDiagnosticTask{}) {
		if err := db.AutoMigrate(&model.AgentDiagnosticTask{}); err != nil {
			return err
		}
	}
	return nil
}

// ddlRecorder keeps the schema statements a GORM session executes.
type ddlRecorder struct {
	logger.Interface
	statements *[]string
}

func (r ddlRecorder) LogMode(logger.LogLevel) logger.Interface { return r }

func (r ddlRecorder) Trace(_ context.Context, _ time.Time, fc func() (string, int64), err error) {
	if err != nil {
		return
	}
	statement, _ := fc()
	upper := strings.ToUpper(strings.TrimSpace(statement))
	for _, prefix := range []string{"CREATE ", "ALTER ", "DROP "} {
		if strings.HasPrefix(upper, prefix) {
			*r.statements = append(*r.statements, strings.TrimSpace(statement))
			return
		}
	}
}

var (
	recordedTable = regexp.MustCompile("^CREATE TABLE [`\"]?([A-Za-z0-9_]+)[`\"]? \\((.*)\\)$")
	recordedIndex = regexp.MustCompile("^CREATE (?:UNIQUE )?INDEX (?:IF NOT EXISTS )?[`\"]?([A-Za-z0-9_]+)[`\"]? ON [`\"]?([A-Za-z0-9_]+)[`\"]?")
)

// orderBaseline makes the recorded statements deterministic: GORM emits a
// table's indexes and foreign keys in map order. The tables keep the order
// they were created in (GORM orders them by dependency); the constraints of
// a table are sorted; the indexes follow all tables, by table and name.
func orderBaseline(t *testing.T, recorded []string) []string {
	t.Helper()
	var tables []string
	indexes := map[string][]string{}
	indexName := map[string]string{}
	for _, statement := range recorded {
		if match := recordedTable.FindStringSubmatch(statement); match != nil {
			parts, err := migrations.SplitTopLevel(match[2])
			require.NoError(t, err)
			var columns, constraints []string
			for _, part := range parts {
				if strings.HasPrefix(part, "CONSTRAINT ") {
					constraints = append(constraints, part)
				} else {
					columns = append(columns, part)
				}
			}
			sort.Strings(constraints)
			prefix := strings.TrimSuffix(statement, "("+match[2]+")")
			tables = append(tables, prefix+"("+strings.Join(append(columns, constraints...), ",")+")")
			continue
		}
		match := recordedIndex.FindStringSubmatch(statement)
		require.NotNil(t, match, "the legacy start executed a statement that is neither a table nor an index: %s", statement)
		indexes[match[2]] = append(indexes[match[2]], statement)
		indexName[statement] = match[1]
	}
	ordered := append([]string(nil), tables...)
	for _, table := range tables {
		name := recordedTable.FindStringSubmatch(table)[1]
		list := indexes[name]
		sort.Slice(list, func(i, j int) bool { return indexName[list[i]] < indexName[list[j]] })
		ordered = append(ordered, list...)
		delete(indexes, name)
	}
	require.Empty(t, indexes, "indexes on tables the legacy start did not create")
	return ordered
}

// TestWriteBaselineFromTheLegacyOracle is how sql/0001_baseline.*.sql were
// produced: the statements the legacy start executed on an empty database.
// It only runs when ANIX_MIGRATIONS_WRITE_BASELINE names a directory, and
// it writes there, never into sql/: a released migration is never
// regenerated. The PostgreSQL file needs ANIX_TEST_POSTGRES_DSN.
func TestWriteBaselineFromTheLegacyOracle(t *testing.T) {
	dir := strings.TrimSpace(os.Getenv("ANIX_MIGRATIONS_WRITE_BASELINE"))
	if dir == "" {
		t.Skip("ANIX_MIGRATIONS_WRITE_BASELINE is not set")
	}
	headers := map[string]string{
		migrations.DialectSQLite:   "SQLite",
		migrations.DialectPostgres: "PostgreSQL",
	}
	forEachDialect(t, func(t *testing.T, open opener) {
		db := open(t)
		dialect := migrations.DialectSQLite
		if db.Name() == "postgres" {
			dialect = migrations.DialectPostgres
		}
		var recorded []string
		session := db.Session(&gorm.Session{Logger: ddlRecorder{Interface: db.Logger, statements: &recorded}})
		legacyPrepare(t, session, true)
		var body strings.Builder
		fmt.Fprintf(&body, `-- 0001_baseline (%s): the schema a fresh AnixOps Control created before
-- the migration runner (go_dev 4eb87485, release 4.2.1): the tables and
-- indexes of the application models, the kernel models and the startup
-- schema steps, in the order that start created them, flux tables included
-- (they go with the forwarding cleanup). The kernel API views are not part
-- of it: packagestore creates them at every start.
--
-- Recorded once from that start on an empty database (legacy_oracle_test.go)
-- and never edited: every database records this file's checksum
-- (docs/reference/database-migrations.md).
`, headers[dialect])
		for _, statement := range orderBaseline(t, recorded) {
			require.NotContains(t, statement, "\n", "one statement per line")
			body.WriteString(statement + ";\n")
		}
		path := filepath.Join(dir, "0001_baseline."+dialect+".sql")
		require.NoError(t, os.WriteFile(path, []byte(body.String()), 0o644))
		t.Logf("wrote %s (%d statements)", path, len(recorded))
	})
}
