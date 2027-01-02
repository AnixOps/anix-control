package meshregion

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/AnixOps/anix-control/v5/internal/meshnative"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const capableStatus = `{"networks":[],"features":["mesh_native","mesh_hold"],"kernel_features":["mesh_native_protocol_v1"]}`

func reportNode(t *testing.T, db *gorm.DB, ref, payload string) {
	t.Helper()
	require.NoError(t, db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "node_ref"}}, UpdateAll: true}).
		Create(&model.MeshStatus{NodeRef: ref, Payload: payload, ObservedAt: now, ReceivedAt: now}).Error)
}

func nativeOf(t *testing.T, db *gorm.DB, id uint32) any {
	t.Helper()
	member, err := NodeMember(db, proxy(id))
	require.NoError(t, err)
	return member["networks"].([]map[string]any)[0]["native"]
}

func setNativeState(t *testing.T, db *gorm.DB, id uint, state string) {
	t.Helper()
	require.NoError(t, db.Model(&model.MeshNativeNetwork{ID: id}).
		Updates(map[string]any{"state": state, "state_changed_at": now.Add(time.Minute)}).Error)
}

func TestNativeSectionOfTheConfigurations(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	cn := region(t, db, "cn", "10.150.0.0/16")
	_, err := AddNode(ctx, db, cn.ID, proxy(1), false, now)
	require.NoError(t, err)
	_, err = AddNode(ctx, db, cn.ID, proxy(2), false, now)
	require.NoError(t, err)
	reportNode(t, db, "proxy-1", capableStatus)
	before, err := NodeMember(db, proxy(2))
	require.NoError(t, err)
	require.Nil(t, nativeOf(t, db, 1), "no native network yet")

	network, err := meshnative.EnsureNetwork(ctx, db, cn.ID, now)
	require.NoError(t, err)
	require.Nil(t, nativeOf(t, db, 1), "off and never switched on")

	setNativeState(t, db, network.ID, model.MeshNativeStatePreparing)
	section := nativeOf(t, db, 1).(map[string]any)
	require.Equal(t, "preparing", section["state"])
	require.Equal(t, network.NetworkID, section["network_id"])
	require.Len(t, section["ca_key_hash"], 64)
	require.Equal(t, network.ListenPort, section["listen_port"])
	old, err := NodeMember(db, proxy(2))
	require.NoError(t, err)
	require.Equal(t, before, old, "an Agent without the capability gets what it got")

	// A new graph version does not change the configuration.
	document, err := NodeMember(db, proxy(1))
	require.NoError(t, err)
	published, err := meshnative.Publish(ctx, db, network.ID, now)
	require.NoError(t, err)
	require.True(t, published)
	again, err := NodeMember(db, proxy(1))
	require.NoError(t, err)
	require.Equal(t, document, again)

	setNativeState(t, db, network.ID, model.MeshNativeStateActive)
	require.Equal(t, "active", nativeOf(t, db, 1).(map[string]any)["state"])
	_, err = NodeMember(db, proxy(2))
	require.ErrorIs(t, err, ErrConfigHeld, "never a configuration without the section")

	// A stored member of a held node follows the network's state.
	stored, err := json.Marshal(document)
	require.NoError(t, err)
	updated, err := storedWithNative(db, "proxy-1", stored)
	require.NoError(t, err)
	require.Contains(t, string(updated.(json.RawMessage)), `"state":"active"`)
	_, err = storedWithNative(db, "proxy-2", stored)
	require.ErrorIs(t, err, ErrConfigHeld)

	// Nobody who cannot run the protocol joins.
	_, err = AddNode(ctx, db, cn.ID, proxy(3), false, now)
	require.ErrorIs(t, err, ErrConflict)
	reportNode(t, db, "proxy-3", capableStatus)
	_, err = AddNode(ctx, db, cn.ID, proxy(3), false, now)
	require.NoError(t, err)

	// A device gets the section the same way, on a port of its own choosing.
	address := "10.150.128.1"
	device := model.MeshDevice{RegionID: cn.ID, Hostname: "phone", Address: &address, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, db.Create(&device).Error)
	config, err := DeviceConfig(ctx, db, device, []string{FeatureNativeKeys, "mesh_native_protocol_v1"}, now)
	require.NoError(t, err)
	got := config["networks"].([]map[string]any)[0]["native"].(map[string]any)
	require.Equal(t, "active", got["state"])
	require.Equal(t, 0, got["listen_port"])
	_, err = DeviceConfig(ctx, db, device, []string{FeatureNativeKeys}, now)
	require.ErrorIs(t, err, ErrConfigHeld)

	for _, state := range []string{model.MeshNativeStateDisabling, model.MeshNativeStateOff} {
		setNativeState(t, db, network.ID, state)
		require.Equal(t, map[string]any{"state": "off"}, nativeOf(t, db, 1), state)
	}
}
