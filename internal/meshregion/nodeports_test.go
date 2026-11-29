package meshregion

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// R6 and P2 of the review: besides the inbound protocols, forwarding ports
// and reservations, a reverse proxy that has the node as an entry (its port
// and its redirect port, while enabled), an open temporary proxy and the
// relay port of an L2 standby channel that leaves by the node are known
// listening ports; the bridge is refused on any of them.
func TestLegacyListenPortAgainstTheFeaturePortsOfANode(t *testing.T) {
	// Every case has an environment of its own: none depends on what
	// another one left in the database.
	env := func(t *testing.T) (*gorm.DB, func(node string) error) {
		t.Helper()
		db, cn, _ := legacyEnv(t)
		ctx := context.Background()
		require.NoError(t, db.AutoMigrate(&model.ReverseProxy{}, &model.NodeTemporaryProxy{}, &model.L2Standby{}))
		row := newLegacy(t, db) // listens on 11011
		for _, node := range []uint32{1, 2, 3, 4} {
			_, err := AddNode(ctx, db, cn.ID, proxy(node), false, now)
			require.NoError(t, err)
		}
		return db, func(node string) error {
			_, err := AddLegacyBridge(ctx, db, row.ID, LegacyBridgeInput{Node: node, Address: "10.126.0.5"}, now)
			return err
		}
	}

	t.Run("reverse proxy", func(t *testing.T) {
		// Its port and its redirect port, only while enabled.
		db, bridge := env(t)
		rp := model.ReverseProxy{Name: "blog", Enabled: true, EntriesJSON: `["proxy-9","proxy-1"]`, ListenPort: 11011, TLSMode: "none"}
		require.NoError(t, db.Create(&rp).Error)
		err := bridge("proxy-1")
		require.ErrorIs(t, err, ErrInvalid)
		require.ErrorContains(t, err, `the reverse proxy "blog"`)
		require.NoError(t, db.Model(&rp).Updates(map[string]any{"listen_port": 443, "http_port": 11011}).Error)
		err = bridge("proxy-1")
		require.ErrorIs(t, err, ErrInvalid)
		require.ErrorContains(t, err, "(redirect)")
		require.NoError(t, db.Model(&rp).Update("enabled", false).Error)
		require.NoError(t, bridge("proxy-1"), "a disabled reverse proxy listens on nothing")
	})
	t.Run("reverse proxy of another node", func(t *testing.T) {
		db, bridge := env(t)
		rp := model.ReverseProxy{Name: "blog", Enabled: true, EntriesJSON: `["proxy-2"]`, ListenPort: 11011, TLSMode: "none"}
		require.NoError(t, db.Create(&rp).Error)
		require.NoError(t, bridge("proxy-1"), "another node's reverse proxy")
	})
	t.Run("temporary proxy", func(t *testing.T) {
		// While it is open.
		db, bridge := env(t)
		open := model.NodeTemporaryProxy{NodeID: 3, Listen: "10.150.0.9", Port: 11011, Username: "tmp-a", Password: "p", ExpiresAt: time.Now().Add(time.Hour).UTC(), CreatedAt: now}
		require.NoError(t, db.Create(&open).Error)
		err := bridge("proxy-3")
		require.ErrorIs(t, err, ErrInvalid)
		require.ErrorContains(t, err, "a temporary proxy")
		require.NoError(t, db.Model(&open).Update("closed_at", now).Error)
		require.NoError(t, bridge("proxy-3"), "closed")
	})
	t.Run("expired temporary proxy", func(t *testing.T) {
		db, bridge := env(t)
		expired := model.NodeTemporaryProxy{NodeID: 3, Listen: "10.150.0.9", Port: 11011, Username: "tmp-a", Password: "p", ExpiresAt: time.Now().Add(-time.Hour).UTC(), CreatedAt: now}
		require.NoError(t, db.Create(&expired).Error)
		require.NoError(t, bridge("proxy-3"), "expired")
	})
	t.Run("L2 standby relay", func(t *testing.T) {
		// A channel that leaves by the node.
		db, bridge := env(t)
		standby := model.L2Standby{TransportID: "t", Tier: model.L2StandbyTierReality, SourceNodeID: 1, ExitNodeID: 4, RelayPort: 11011, UUID: strings.Repeat("a", 36)}
		require.NoError(t, db.Create(&standby).Error)
		err := bridge("proxy-4")
		require.ErrorIs(t, err, ErrInvalid)
		require.ErrorContains(t, err, "an L2 standby relay (reality)")
		require.NoError(t, bridge("proxy-1"), "its source node (proxy-1) listens on nothing")
	})
}

// The other direction: the ports the mesh uses on a node are what other
// features keep off: a legacy network the node bridges, and the transition
// port while the node is in the mesh.
func TestMeshPortsOfANode(t *testing.T) {
	db, cn, _ := legacyEnv(t)
	ctx := context.Background()
	row := newLegacy(t, db)
	_, err := AddNode(ctx, db, cn.ID, proxy(1), false, now)
	require.NoError(t, err)
	_, err = AddNode(ctx, db, cn.ID, proxy(2), false, now)
	require.NoError(t, err)
	_, err = AddLegacyBridge(ctx, db, row.ID, LegacyBridgeInput{Node: "proxy-1", Address: "10.126.0.5"}, now)
	require.NoError(t, err)

	ports, err := MeshPorts(db, "proxy-1")
	require.NoError(t, err)
	require.Equal(t, []MeshPort{{Port: 11011, Use: `the mesh legacy network "old"`}, {Port: DefaultTransitionPort, Use: "the mesh transition port"}}, ports)
	ports, err = MeshPorts(db, "proxy-2")
	require.NoError(t, err)
	require.Equal(t, []MeshPort{{Port: DefaultTransitionPort, Use: "the mesh transition port"}}, ports, "not a bridge: the transition port only")
	ports, err = MeshPorts(db, "proxy-4")
	require.NoError(t, err)
	require.Empty(t, ports, "not in the mesh")
	use, err := MeshPortUse(db, "proxy-1", 11011)
	require.NoError(t, err)
	require.Contains(t, use, "legacy network")
	use, err = MeshPortUse(db, "proxy-1", 11010)
	require.NoError(t, err)
	require.Empty(t, use)

	save := baseSettings()
	save.TransitionPort = 12000
	_, err = SaveSettings(ctx, db, save, now)
	require.NoError(t, err)
	ports, err = MeshPorts(db, "proxy-2")
	require.NoError(t, err)
	require.Equal(t, 12000, ports[0].Port)
}

// A transition port that something else listens on at a node that keeps a
// local legacy network is refused.
func TestTransitionPortAgainstTheNodesPorts(t *testing.T) {
	db, cn, _ := legacyEnv(t)
	ctx := context.Background()
	_, err := AddNode(ctx, db, cn.ID, proxy(1), false, now)
	require.NoError(t, err)
	_, err = AddNode(ctx, db, cn.ID, proxy(2), false, now)
	require.NoError(t, err)
	require.NoError(t, db.Create(&model.NodeProtocol{NodeID: 1, Name: "vless-in", Type: model.ProtocolVLESS, Port: 12000, Enable: 1}).Error)
	require.NoError(t, db.Create(&model.NodeProtocol{NodeID: 2, Name: "vless-in", Type: model.ProtocolVLESS, Port: 12001, Enable: 1}).Error)
	save := baseSettings()
	save.TransitionPort = 12000
	_, err = SaveSettings(ctx, db, save, now)
	require.NoError(t, err, "no node keeps a local network: nothing to compare")
	register(t, db, "proxy-1", "Other")
	save.TransitionPort = 12001
	_, err = SaveSettings(ctx, db, save, now)
	require.NoError(t, err, "proxy-2 is not a node that keeps one")
	save.TransitionPort = 12000
	_, err = SaveSettings(ctx, db, save, now)
	require.ErrorIs(t, err, ErrInvalid)
	require.ErrorContains(t, err, "transition_port: 12000 is already used on proxy-1")
}

// P3: the stored listen port of a network is compared with the other known
// ports of each bridge node when the list is read, which also covers a port
// the migration of the first release assigned.
func TestLegacyListViewWarnsOfAPortConflict(t *testing.T) {
	db, cn, _ := legacyEnv(t)
	ctx := context.Background()
	row := newLegacy(t, db)
	_, err := AddNode(ctx, db, cn.ID, proxy(1), false, now)
	require.NoError(t, err)
	_, err = AddLegacyBridge(ctx, db, row.ID, LegacyBridgeInput{Node: "proxy-1", Address: "10.126.0.5"}, now)
	require.NoError(t, err)
	views, err := LegacyNetworks(ctx, db, now)
	require.NoError(t, err)
	require.Empty(t, views[0].PortConflicts)
	require.NotContains(t, views[0].Warnings, WarningLegacyPortConflict)
	require.NotNil(t, views[0].PortConflicts)

	// Something else takes the port on the bridge node afterwards.
	require.NoError(t, db.Create(&model.NodeProtocol{NodeID: 1, Name: "vless-in", Type: model.ProtocolVLESS, Port: 11011, Enable: 1}).Error)
	views, err = LegacyNetworks(ctx, db, now)
	require.NoError(t, err)
	require.Equal(t, []LegacyPortConflict{{NodeRef: "proxy-1", Port: 11011, Use: `the inbound protocol "vless-in" (vless)`}}, views[0].PortConflicts)
	require.Contains(t, views[0].Warnings, WarningLegacyPortConflict)
	one, err := LegacyNetwork(ctx, db, row.ID, now)
	require.NoError(t, err)
	require.Contains(t, one.Warnings, WarningLegacyPortConflict)
}
