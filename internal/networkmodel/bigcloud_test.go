package networkmodel

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/AnixOps/anix-control/sdk/agentcontrol"
	networkv1 "github.com/AnixOps/anix-control/sdk/api/network/v1"
	"github.com/AnixOps/anix-control/v5/internal/bigcloud"
	"github.com/AnixOps/anix-control/v5/internal/features"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"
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

// A foreign DNAT rule's target address is used by adoption from the report in
// memory and never stored or answered: not in status_json, not in the
// devices view, not in a row an earlier build stored with it.
func TestForeignDnatTargetIsNeverStoredOrShown(t *testing.T) {
	s := newService(t)
	seenAgents(t, s, 1)
	ctx := context.Background()
	node := agentcontrol.AgentNode{Kind: agentcontrol.NodeKindProxy, ID: 1}
	require.NoError(t, s.RecordHello(ctx, node, &networkv1.DeviceCapabilities{DeviceRef: "proxy-1"}))
	status := &networkv1.NetworkStatus{DeviceRef: "proxy-1", HostFirewall: &networkv1.HostFirewall{
		CloudProvider: "aliyun",
		ForeignDnats: []*networkv1.ForeignDnat{
			{Table: "nat", Family: "ip", Protocol: "tcp", Port: 10000, ToHost: "192.0.2.10", ToPort: 10001},
			{Table: "nat", Family: "ip", Protocol: "udp", Port: 10002, ToHost: "198.51.100.77", ToPort: 10002},
		},
	}}
	require.NoError(t, s.RecordStatus(ctx, node, status, time.Date(2026, 12, 6, 8, 0, 0, 0, time.UTC)))

	// The report in memory, which adoption reads, keeps its targets.
	require.Equal(t, "192.0.2.10", status.GetHostFirewall().GetForeignDnats()[0].GetToHost())

	var row model.NetworkDevice
	require.NoError(t, s.DB.Where("node_ref = ?", "proxy-1").First(&row).Error)
	for _, text := range []string{row.StatusJSON, string(statusView(row.StatusJSON))} {
		require.NotContains(t, text, "to_host")
		require.NotContains(t, text, "192.0.2.10")
		require.NotContains(t, text, "198.51.100.77")
		require.Contains(t, text, "10000", "ports stay")
		require.Contains(t, text, "udp", "protocols stay")
	}
	stored, _, err := s.latestStatus(ctx, "proxy-1")
	require.NoError(t, err)
	require.Len(t, stored.GetHostFirewall().GetForeignDnats(), 2, "the rule count stays")

	// A row an earlier build stored with the address is redacted on the way out.
	legacy, err := protojson.MarshalOptions{UseProtoNames: true}.Marshal(status)
	require.NoError(t, err)
	require.Contains(t, string(legacy), "192.0.2.10")
	require.NoError(t, s.DB.Model(&model.NetworkDevice{}).Where("node_ref = ?", "proxy-1").Update("status_json", string(legacy)).Error)
	var rows []model.NetworkDevice
	require.NoError(t, s.DB.Find(&rows).Error)
	shown, err := json.Marshal(deviceViews(rows))
	require.NoError(t, err)
	require.NotContains(t, string(shown), "to_host")
	require.NotContains(t, string(shown), "192.0.2.10")
}
