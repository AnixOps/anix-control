package handler

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/AnixOps/anix-control/v5/internal/config"
	"github.com/AnixOps/anix-control/v5/internal/features"
	"github.com/AnixOps/anix-control/v5/internal/meshregion"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// The legacy network key is in no answer, no audit record and no error.
func TestMeshLegacyNetworksAPI(t *testing.T) {
	const secret = "legacy-key-do-not-leak"
	before := config.Get()
	cfg := &config.Config{}
	cfg.ModuleRuntime.CAKEK = base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{5}, 32))
	config.Set(cfg)
	t.Cleanup(func() {
		if before != nil {
			config.Set(before)
		}
	})

	env := newDiagnosticsEnv(t)
	require.NoError(t, env.db.AutoMigrate(model.MeshModels()...))
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	handler := &MeshHandler{db: func() *gorm.DB { return env.db }, now: func() time.Time { return now }}
	router := gin.New()
	router.Use(func(c *gin.Context) { c.Set("user_id", uint(7)); c.Set("email", "root@example.com") })
	router.POST("/mesh/regions", handler.CreateRegion)
	router.POST("/mesh/regions/:id/members", handler.AddMember)
	router.GET("/mesh/legacy-networks", handler.ListMeshLegacyNetworks)
	router.POST("/mesh/legacy-networks", handler.CreateMeshLegacyNetwork)
	router.PUT("/mesh/legacy-networks/:legacy_id", handler.UpdateMeshLegacyNetwork)
	router.DELETE("/mesh/legacy-networks/:legacy_id", handler.DeleteMeshLegacyNetwork)
	router.POST("/mesh/legacy-networks/:legacy_id/bridges", handler.AddMeshLegacyBridge)
	router.DELETE("/mesh/legacy-networks/:legacy_id/bridges/:bridge_id", handler.RemoveMeshLegacyBridge)

	features.SetVersion("5.0.13")
	assert.Equal(t, "feature_disabled", errorCode(t, serveJSON(router, http.MethodGet, "/mesh/legacy-networks", "")))
	features.SetVersion("5.0.13.dev.1")
	t.Cleanup(func() { features.SetVersion("") })

	response := serveJSON(router, http.MethodPost, "/mesh/regions", `{"code":"cn","name":"中国大陆","cidr":"10.150.0.0/16","enabled":true}`)
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	var region model.MeshRegion
	require.NoError(t, json.Unmarshal(dataOf(t, response.Body.Bytes()), &region))
	response = serveJSON(router, http.MethodPost, "/mesh/regions/"+strconv.FormatUint(uint64(region.ID), 10)+"/members", `{"node":"forward-5"}`)
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())

	// Errors do not echo the key.
	body := `{"code":"old","name":"Old","secret":"` + secret + `","secure_mode":false,"cipher":"aes-gcm","listen_port":11011,"cidr":"8.8.0.0/16"}`
	response = serveJSON(router, http.MethodPost, "/mesh/legacy-networks", body)
	assert.Equal(t, "invalid_request", errorCode(t, response))
	assert.NotContains(t, response.Body.String(), secret)
	response = serveJSON(router, http.MethodPost, "/mesh/legacy-networks", `{"code":"old","name":"Old","secret":"`+secret+`","cipher":"aes-gcm","listen_port":11011,"cidr":"10.150.0.0/16"}`)
	assert.Equal(t, "mesh_conflict", errorCode(t, response))
	assert.NotContains(t, response.Body.String(), secret)
	response = serveJSON(router, http.MethodPost, "/mesh/legacy-networks", `{"code":"old","secret":"`+secret+`","cipher":`)
	assert.Equal(t, "invalid_request", errorCode(t, response))
	assert.NotContains(t, response.Body.String(), secret)

	body = `{"code":"old","name":"Old","secret":"` + secret + `","secure_mode":false,"cipher":"aes-gcm","listen_port":11011,"cidr":"10.126.0.0/16","subnets":["192.168.50.0/24"],"peers":["old.example.com:11010"]}`
	response = serveJSON(router, http.MethodPost, "/mesh/legacy-networks", body)
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	assert.NotContains(t, response.Body.String(), secret)
	assert.NotContains(t, response.Body.String(), "secret")
	// The answer is the view the list gives: subnets, peers and the bridge
	// state, never the key.
	var created meshregion.LegacyNetworkView
	require.NoError(t, json.Unmarshal(dataOf(t, response.Body.Bytes()), &created))
	assert.Equal(t, 11011, created.ListenPort)
	assert.Equal(t, []string{"192.168.50.0/24"}, created.Subnets)
	assert.Equal(t, []string{"old.example.com:11010"}, created.Peers)
	assert.Empty(t, created.Bridges)
	require.Len(t, created.BridgeAlerts, 1)
	assert.Equal(t, meshregion.AlertLegacyBridgeMissing, created.BridgeAlerts[0].Code)
	assert.Nil(t, created.BridgeAlerts[0].RegionID)
	var fields map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(dataOf(t, response.Body.Bytes()), &fields))
	for _, key := range []string{"subnets", "peers", "bridges", "bridges_by_region", "bridge_alerts", "warnings", "listen_port"} {
		assert.Contains(t, fields, key)
	}
	assert.NotContains(t, fields, "secret")
	assert.NotContains(t, fields, "secret_sealed")
	base := "/mesh/legacy-networks/" + strconv.FormatUint(uint64(created.ID), 10)

	response = serveJSON(router, http.MethodPost, base+"/bridges", `{"node":"forward-5","address":"10.150.0.9"}`)
	assert.Equal(t, "invalid_request", errorCode(t, response))
	// A node that has reported nothing about its platform is refused with its own message.
	response = serveJSON(router, http.MethodPost, base+"/bridges", `{"node":"forward-5","address":"10.126.0.5"}`)
	assert.Equal(t, "invalid_request", errorCode(t, response))
	assert.Contains(t, response.Body.String(), "legacy_bridge_platform_unknown")
	require.NoError(t, env.db.Create(&model.MeshStatus{NodeRef: "forward-5", Payload: `{"platform":"linux","networks":[]}`, ObservedAt: now, ReceivedAt: now}).Error)
	response = serveJSON(router, http.MethodPost, base+"/bridges", `{"node":"forward-5","address":"10.126.0.5"}`)
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	var bridge model.MeshLegacyBridge
	require.NoError(t, json.Unmarshal(dataOf(t, response.Body.Bytes()), &bridge))

	response = serveJSON(router, http.MethodGet, "/mesh/legacy-networks", "")
	require.Equal(t, http.StatusOK, response.Code)
	assert.NotContains(t, response.Body.String(), secret)
	assert.NotContains(t, response.Body.String(), "secret_sealed")
	var views []meshregion.LegacyNetworkView
	require.NoError(t, json.Unmarshal(dataOf(t, response.Body.Bytes()), &views))
	require.Len(t, views, 1)
	assert.Equal(t, []string{"192.168.50.0/24"}, views[0].Subnets)
	assert.Equal(t, []string{"old.example.com:11010"}, views[0].Peers)
	require.Len(t, views[0].Bridges, 1)
	assert.False(t, views[0].Bridges[0].Online)
	assert.Empty(t, views[0].Warnings)
	require.Len(t, views[0].BridgeAlerts, 1)
	alert := views[0].BridgeAlerts[0]
	assert.Equal(t, meshregion.AlertLegacyBridgeMissing, alert.Code)
	require.NotNil(t, alert.RegionID)
	assert.Equal(t, region.ID, *alert.RegionID)
	assert.Equal(t, "cn", alert.RegionCode)
	assert.Equal(t, 0, alert.Online)
	assert.Equal(t, 1, alert.Total)

	response = serveJSON(router, http.MethodPut, base, `{"code":"old","name":"Old","secret":"","secure_mode":true,"cipher":"aes-256-gcm","listen_port":11012,"cidr":"10.126.0.0/16","subnets":["192.168.50.0/24"]}`)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.NotContains(t, response.Body.String(), secret)
	assert.NotContains(t, response.Body.String(), "secret")
	var updated meshregion.LegacyNetworkView
	require.NoError(t, json.Unmarshal(dataOf(t, response.Body.Bytes()), &updated))
	assert.Equal(t, 11012, updated.ListenPort)
	assert.Equal(t, []string{"192.168.50.0/24"}, updated.Subnets)
	require.Len(t, updated.Bridges, 1, "the answer has the bridges")
	assert.True(t, updated.SecureMode)
	response = serveJSON(router, http.MethodPut, base, `{"code":"old","name":"Old","secret":"","cipher":"aes-gcm","listen_port":11010,"cidr":"10.126.0.0/16"}`)
	assert.Equal(t, "invalid_request", errorCode(t, response))
	response = serveJSON(router, http.MethodPut, base, `{"code":"old","name":"Renamed","secret":"","cipher":"aes-gcm","listen_port":11012,"cidr":"10.126.0.0/16"}`)
	assert.Equal(t, "invalid_request", errorCode(t, response))
	assert.Contains(t, response.Body.String(), "never changes")
	response = serveJSON(router, http.MethodPost, "/mesh/legacy-networks", `{"code":"legacy-local","name":"Other","secret":"`+secret+`","cipher":"aes-gcm","listen_port":11013,"cidr":"10.131.0.0/16"}`)
	assert.Equal(t, "invalid_request", errorCode(t, response))
	assert.NotContains(t, response.Body.String(), secret)
	response = serveJSON(router, http.MethodPut, base, `{"code":"new","name":"Old","secret":"`+secret+`","cipher":"aes-gcm","listen_port":11011,"cidr":"10.126.0.0/16"}`)
	assert.Equal(t, "invalid_request", errorCode(t, response))
	assert.NotContains(t, response.Body.String(), secret)
	assert.Equal(t, "not_found", errorCode(t, serveJSON(router, http.MethodPut, "/mesh/legacy-networks/99", body)))

	bridgePath := base + "/bridges/" + strconv.FormatUint(uint64(bridge.ID), 10)
	assert.Equal(t, http.StatusNoContent, serveJSON(router, http.MethodDelete, bridgePath, "").Code)
	assert.Equal(t, "not_found", errorCode(t, serveJSON(router, http.MethodDelete, bridgePath, "")))
	assert.Equal(t, http.StatusNoContent, serveJSON(router, http.MethodDelete, base, "").Code)
	assert.Equal(t, "not_found", errorCode(t, serveJSON(router, http.MethodDelete, base, "")))

	var logs []model.OperationLog
	require.NoError(t, env.db.Where("module = ? AND action LIKE ?", "mesh", "mesh_legacy_%").Order("id").Find(&logs).Error)
	actions := make([]string, len(logs))
	for i, entry := range logs {
		actions[i] = entry.Action
		assert.NotContains(t, entry.Content, secret)
		assert.NotContains(t, entry.Content, "secret")
	}
	assert.Equal(t, []string{"mesh_legacy_create", "mesh_legacy_bridge_add", "mesh_legacy_update", "mesh_legacy_bridge_remove", "mesh_legacy_delete"}, actions)
}
