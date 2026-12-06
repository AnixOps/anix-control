package handler

import (
	"encoding/json"
	"testing"
	"time"

	networkv1 "github.com/AnixOps/anix-control/sdk/api/network/v1"
	"github.com/AnixOps/anix-control/v5/internal/features"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func hostingDB(t *testing.T) *gorm.DB {
	t.Helper()
	features.SetVersion("5.0.0-rc.1.dev.1")
	t.Cleanup(func() { features.SetVersion("5.0.0") })
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&model.Node{}, &model.NodeGroup{}, &model.NetworkDevice{}))
	return db
}

func hostingRecord(t *testing.T, db *gorm.DB, ref string, caps *networkv1.DeviceCapabilities, status *networkv1.NetworkStatus) {
	t.Helper()
	capsJSON, err := protojson.Marshal(caps)
	require.NoError(t, err)
	statusJSON, err := protojson.Marshal(status)
	require.NoError(t, err)
	require.NoError(t, db.Create(&model.NetworkDevice{NodeRef: ref, Negotiated: true, CapabilitiesJSON: string(capsJSON), StatusJSON: string(statusJSON)}).Error)
}

func hostingCodes(view NodeHostingView) []string {
	out := []string{}
	for _, warning := range view.Warnings {
		out = append(out, warning.Code)
	}
	return out
}

func TestNodeHostingViewOfABigCloudNode(t *testing.T) {
	db := hostingDB(t)
	group := model.NodeGroup{Name: "cn", JoinTokenHash: "h", JoinTokenSealed: "s", ResetDay: 1, Rate: 1}
	require.NoError(t, db.Create(&group).Error)
	node := model.Node{ID: 5, Name: "cloud", Host: "a.example.com", HostingType: model.HostingBigCloud, NodeGroupID: &group.ID}
	require.NoError(t, db.Create(&node).Error)

	// No relay, no report yet.
	view, err := nodeHostingView(db, 5)
	require.NoError(t, err)
	require.Equal(t, model.HostingBigCloud, view.HostingType)
	require.True(t, view.FeatureEnabled)
	require.Equal(t, []string{HostingWarningNoRelay, HostingWarningUpgradeAgent}, hostingCodes(view))
	require.Nil(t, view.HostFirewall)

	// A relay, an Agent that applies kernel forwards, a boot config that
	// flushes the ruleset.
	require.NoError(t, db.Model(&group).Update("relays", `["relay.example.com:7443"]`).Error)
	hostingRecord(t, db, "proxy-5", &networkv1.DeviceCapabilities{KernelForwards: true}, &networkv1.NetworkStatus{
		HostFirewall: &networkv1.HostFirewall{
			FlushRulesetAtBoot: true, BootConfigPath: "/etc/nftables.conf", TableRestoredAtUnixMs: 1700000000000, CloudProvider: "aliyun",
			ForeignDnats: []*networkv1.ForeignDnat{{Table: "nat", Family: "ip", Protocol: "tcp", Port: 10000, ToHost: "192.0.2.10", ToPort: 10000}},
		},
	})
	view, err = nodeHostingView(db, 5)
	require.NoError(t, err)
	require.Equal(t, []string{HostingWarningFlushRuleset}, hostingCodes(view))
	require.Equal(t, 1, view.HostFirewall.ForeignDnatCount)
	shown, err := json.Marshal(view)
	require.NoError(t, err)
	require.NotContains(t, string(shown), "to_host")
	require.NotContains(t, string(shown), "192.0.2.10", "the rule's target is never shown")
	require.Equal(t, int64(1700000000000), view.HostFirewall.TableRestoredAtUnixMs)
	require.False(t, view.SuggestBigCloud, "it is one already")
}

func TestNodeHostingViewSuggestsBigCloud(t *testing.T) {
	db := hostingDB(t)
	require.NoError(t, db.Create(&model.Node{ID: 6, Name: "plain", Host: "b.example.com"}).Error)
	view, err := nodeHostingView(db, 6)
	require.NoError(t, err)
	require.Equal(t, model.HostingStandard, view.HostingType)
	require.False(t, view.SuggestBigCloud)
	require.Empty(t, view.Warnings)

	hostingRecord(t, db, "proxy-6", &networkv1.DeviceCapabilities{}, &networkv1.NetworkStatus{HostFirewall: &networkv1.HostFirewall{CloudProvider: "tencent"}})
	view, err = nodeHostingView(db, 6)
	require.NoError(t, err)
	require.True(t, view.SuggestBigCloud)
	require.Equal(t, "tencent", view.HostFirewall.CloudProvider)

	_, err = nodeHostingView(db, 99)
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)

	features.SetVersion("5.0.0")
	view, err = nodeHostingView(db, 6)
	require.NoError(t, err)
	require.False(t, view.FeatureEnabled)
	require.False(t, view.SuggestBigCloud)
}

func TestNodeHostingViewWarnsOfAnAgentInstalledBeforeTheLastChange(t *testing.T) {
	db := hostingDB(t)
	require.NoError(t, db.AutoMigrate(&model.AgentEnrollment{}))
	group := model.NodeGroup{Name: "cn", JoinTokenHash: "h", JoinTokenSealed: "s", ResetDay: 1, Rate: 1, Relays: `["relay.example.com:7443"]`}
	require.NoError(t, db.Create(&group).Error)
	node := model.Node{ID: 8, Name: "cloud", Host: "c.example.com", HostingType: model.HostingBigCloud, NodeGroupID: &group.ID}
	require.NoError(t, db.Create(&node).Error)
	hostingRecord(t, db, "proxy-8", &networkv1.DeviceCapabilities{KernelForwards: true}, &networkv1.NetworkStatus{})

	view, err := nodeHostingView(db, 8)
	require.NoError(t, err)
	require.Empty(t, view.Warnings, "no Agent enrolled")

	// An Agent enrolled before the node's last update (the switch).
	used := node.UpdatedAt.Add(-time.Hour)
	enrollment := model.AgentEnrollment{
		ID: "e1", NodeKind: "proxy", NodeID: 8, Cluster: "c", Method: model.AgentEnrollmentMethodCredential, UsedAt: &used, CreatedAt: used,
	}
	require.NoError(t, db.Create(&enrollment).Error)
	view, err = nodeHostingView(db, 8)
	require.NoError(t, err)
	require.Equal(t, []string{HostingWarningReinstallViaRelay}, hostingCodes(view))

	// A reinstall after the switch, or a revoked enrollment, clears it.
	later := node.UpdatedAt.Add(time.Hour)
	require.NoError(t, db.Model(&enrollment).Update("used_at", later).Error)
	view, err = nodeHostingView(db, 8)
	require.NoError(t, err)
	require.Empty(t, view.Warnings)
	require.NoError(t, db.Model(&enrollment).Updates(map[string]any{"used_at": used, "revoked_at": later}).Error)
	view, err = nodeHostingView(db, 8)
	require.NoError(t, err)
	require.Empty(t, view.Warnings)
}
