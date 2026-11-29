package kernelnodeops

import (
	"context"
	"testing"
	"time"

	"github.com/AnixOps/anix-control/sdk/agentcontrol"
	"github.com/AnixOps/anix-control/v5/internal/meshregion"
	"github.com/AnixOps/anix-control/v5/internal/meshsecret"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// A member of a legacy network's delivery set (migration 0065) is given the
// network item without advertising anything; the stored desired configuration
// holds the reference to the sealed key, never the key; and only migrating the
// node out takes the item from its configuration: the next build leaves it
// out, and the bridge no longer has the node among its peers.
func TestDesiredConfigOfALegacyMember(t *testing.T) {
	forEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		env := meshKeys(t, db)
		ctx := context.Background()
		member := agentcontrol.AgentNode{Kind: agentcontrol.NodeKindProxy, ID: 2}
		require.NoError(t, db.Model(&model.Node{}).Where("id = ?", 1).Update("host", "bridge.example.com").Error)
		require.NoError(t, db.Model(&model.Node{}).Where("id = ?", 2).Updates(map[string]any{"host": "member.example.com", "server_os": "linux/amd64"}).Error)
		_, err := meshregion.AddNode(ctx, db, env.region.ID, member, false, env.now)
		require.NoError(t, err)
		_, err = meshregion.AddLegacyMembers(ctx, db, env.legacy.ID, []meshregion.LegacyMemberInput{{NodeRef: member.String(), Address: "10.126.0.7"}}, env.now)
		require.NoError(t, err)

		build := func(node agentcontrol.AgentNode) (*DesiredConfig, model.KernelNodeDesiredConfig) {
			t.Helper()
			cfg, err := BuildDesiredConfig(db, node)
			require.NoError(t, err)
			row, _, err := StoreDesiredConfig(ctx, db, cfg, env.now)
			require.NoError(t, err)
			return cfg, row
		}
		cfg, stored := build(member)
		assert.Equal(t, []string{"cn", "old"}, meshNetworkIDs(t, cfg.JSON))
		item := string(meshNetworkItems(t, cfg.JSON)["old"])
		assert.Contains(t, item, `"address":"10.126.0.7/16"`)
		assert.Contains(t, item, `"advertise":[]`, "a member forwards nothing")
		assert.Contains(t, item, `"port":11011,"server":"bridge.example.com"`)
		assert.NotContains(t, string(meshNetworkItems(t, cfg.JSON)["cn"]), `"10.126.0.0/16"`)
		assert.NotContains(t, stored.ConfigJSON, meshLegacyKey)
		assert.True(t, meshsecret.IsReference(meshSecrets(t, []byte(stored.ConfigJSON))["old"]))
		snapshot, err := ConfigSnapshotOf(stored)
		require.NoError(t, err)
		assert.Equal(t, meshLegacyKey, meshSecrets(t, snapshot.GetConfigJson())["old"], "the Agent is sent the key")
		bridge, _ := build(env.node)
		assert.Contains(t, string(meshNetworkItems(t, bridge.JSON)["old"]), `"port":11011,"server":"member.example.com"`)

		// Nothing but migrating out changes the item: the system the node
		// joined with, a report without the network, a report with a local
		// network of its name.
		for name, payload := range map[string]string{
			"another system":     `{"platform":"windows","networks":[{"id":"cn","running":true}]}`,
			"no network":         `{"networks":[]}`,
			"a local network":    `{"features":["mesh_region_probe","mesh_legacy_keep"],"networks":[{"id":"cn","running":true},{"id":"legacy-local","name":"Old","running":true}]}`,
			"the network absent": `{"networks":[{"id":"cn","running":true}]}`,
		} {
			require.NoError(t, db.Save(&model.MeshStatus{NodeRef: member.String(), Payload: payload, ObservedAt: env.now, ReceivedAt: env.now}).Error)
			require.NoError(t, db.Model(&model.Node{}).Where("id = ?", 2).Update("server_os", "windows/amd64").Error)
			again, err := BuildDesiredConfig(db, member)
			require.NoError(t, err)
			assert.Equal(t, item, string(meshNetworkItems(t, again.JSON)["old"]), name)
		}
		require.NoError(t, db.Model(&model.Node{}).Where("id = ?", 2).Update("server_os", "linux/amd64").Error)

		// Migrating out: its region network must run in a fresh report.
		require.NoError(t, db.Save(&model.MeshStatus{NodeRef: member.String(), Payload: `{"networks":[{"id":"cn","running":true},{"id":"old","running":true}]}`,
			ObservedAt: env.now, ReceivedAt: env.now}).Error)
		results, err := meshregion.MigrateOutLegacyMembers(ctx, db, env.legacy.ID, []meshregion.LegacyMemberInput{{NodeRef: member.String()}}, env.now.Add(time.Second))
		require.NoError(t, err)
		require.Len(t, results, 1)
		after, afterRow := build(member)
		assert.Equal(t, []string{"cn"}, meshNetworkIDs(t, after.JSON), "the item is left out")
		assert.Equal(t, stored.Revision+1, afterRow.Revision)
		bridgeAfter, _ := build(env.node)
		assert.NotContains(t, string(meshNetworkItems(t, bridgeAfter.JSON)["old"]), "member.example.com")
		assert.Contains(t, string(meshNetworkItems(t, bridgeAfter.JSON)["old"]), `"address":"10.126.0.5/16"`, "the bridge keeps its item")
	})
}
