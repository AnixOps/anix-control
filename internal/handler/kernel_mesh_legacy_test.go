package handler

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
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

	features.SetVersion("5.0.13") // stable: a release build serves it
	assert.NotContains(t, serveJSON(router, http.MethodGet, "/mesh/legacy-networks", "").Body.String(), "feature_disabled")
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

	response = serveJSON(router, http.MethodPut, base, `{"code":"old","name":"Old","secret":"","secure_mode":true,"cipher":"aes-256-gcm","listen_port":11022,"cidr":"10.126.0.0/16","subnets":["192.168.50.0/24"]}`)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.NotContains(t, response.Body.String(), secret)
	assert.NotContains(t, response.Body.String(), "secret")
	var updated meshregion.LegacyNetworkView
	require.NoError(t, json.Unmarshal(dataOf(t, response.Body.Bytes()), &updated))
	assert.Equal(t, 11022, updated.ListenPort)
	assert.Equal(t, []string{"192.168.50.0/24"}, updated.Subnets)
	require.Len(t, updated.Bridges, 1, "the answer has the bridges")
	assert.True(t, updated.SecureMode)
	response = serveJSON(router, http.MethodPut, base, `{"code":"old","name":"Old","secret":"","cipher":"aes-gcm","listen_port":11010,"cidr":"10.126.0.0/16"}`)
	assert.Equal(t, "invalid_request", errorCode(t, response))
	response = serveJSON(router, http.MethodPut, base, `{"code":"old","name":"Renamed","secret":"","cipher":"aes-gcm","listen_port":11022,"cidr":"10.126.0.0/16"}`)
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

// The local legacy registrations of a node: names only, the name rules, the
// node must exist, and every change is in the operation log.
func TestMeshLocalLegacyAPI(t *testing.T) {
	env := newDiagnosticsEnv(t)
	require.NoError(t, env.db.AutoMigrate(model.MeshModels()...))
	now := time.Date(2026, 11, 29, 8, 0, 0, 0, time.UTC)
	handler := &MeshHandler{db: func() *gorm.DB { return env.db }, now: func() time.Time { return now }}
	router := gin.New()
	router.Use(func(c *gin.Context) { c.Set("user_id", uint(7)); c.Set("email", "root@example.com") })
	router.GET("/mesh/nodes/:node_ref/local-legacy", handler.ListMeshLocalLegacy)
	router.POST("/mesh/nodes/:node_ref/local-legacy", handler.AddMeshLocalLegacy)
	router.DELETE("/mesh/nodes/:node_ref/local-legacy/:local_legacy_id", handler.RemoveMeshLocalLegacy)

	features.SetVersion("5.0.13") // stable: a release build serves it
	assert.NotContains(t, serveJSON(router, http.MethodGet, "/mesh/nodes/forward-5/local-legacy", "").Body.String(), "feature_disabled")
	t.Cleanup(func() { features.SetVersion("") })

	base := "/mesh/nodes/forward-5/local-legacy"
	response := serveJSON(router, http.MethodPost, base, `{"name":" Old Net "}`)
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	var created meshregion.LocalLegacyRegistration
	require.NoError(t, json.Unmarshal(dataOf(t, response.Body.Bytes()), &created))
	assert.Equal(t, " Old Net ", created.Name, "kept as given")
	assert.Equal(t, "forward-5", created.NodeRef)
	assert.False(t, created.Entered)

	assert.Equal(t, "mesh_conflict", errorCode(t, serveJSON(router, http.MethodPost, base, `{"name":" Old Net "}`)))
	for name, body := range map[string]string{
		"empty": `{"name":""}`, "missing": `{}`, "too long": `{"name":"` + strings.Repeat("n", 65) + `"}`,
		"control": `{"name":"a\u0000b"}`, "not json": `{"name":`,
	} {
		assert.Equal(t, "invalid_request", errorCode(t, serveJSON(router, http.MethodPost, base, body)), name)
	}
	assert.Equal(t, "not_found", errorCode(t, serveJSON(router, http.MethodPost, "/mesh/nodes/forward-99/local-legacy", `{"name":"x"}`)))
	assert.Equal(t, "invalid_request", errorCode(t, serveJSON(router, http.MethodPost, "/mesh/nodes/other-1/local-legacy", `{"name":"x"}`)))

	response = serveJSON(router, http.MethodGet, base, "")
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var listed []meshregion.LocalLegacyRegistration
	require.NoError(t, json.Unmarshal(dataOf(t, response.Body.Bytes()), &listed))
	require.Len(t, listed, 1)
	assert.Equal(t, created.ID, listed[0].ID)
	assert.Equal(t, "not_found", errorCode(t, serveJSON(router, http.MethodGet, "/mesh/nodes/forward-99/local-legacy", "")))

	path := base + "/" + strconv.FormatUint(uint64(created.ID), 10)
	assert.Equal(t, "invalid_request", errorCode(t, serveJSON(router, http.MethodDelete, base+"/0", "")))
	assert.Equal(t, "not_found", errorCode(t, serveJSON(router, http.MethodDelete, "/mesh/nodes/proxy-1/local-legacy/"+strconv.FormatUint(uint64(created.ID), 10), "")), "another node's registration")
	assert.Equal(t, http.StatusNoContent, serveJSON(router, http.MethodDelete, path, "").Code)
	assert.Equal(t, "not_found", errorCode(t, serveJSON(router, http.MethodDelete, path, "")))

	var logs []model.OperationLog
	require.NoError(t, env.db.Where("module = ? AND action LIKE ?", "mesh", "mesh_local_legacy_%").Order("id").Find(&logs).Error)
	require.Len(t, logs, 2)
	assert.Equal(t, "mesh_local_legacy_add", logs[0].Action)
	assert.Equal(t, "mesh_local_legacy_remove", logs[1].Action)
	for _, entry := range logs {
		require.NotNil(t, entry.UserID)
		assert.Equal(t, uint(7), *entry.UserID)
		assert.Contains(t, entry.Content, "forward-5")
		assert.Contains(t, entry.Content, "Old Net")
	}
}

// The delivery set of a legacy network: adding nodes with their address, the
// migration out with its own error codes, and the operation log (no key in
// any of it).
func TestMeshLegacyMembersAPI(t *testing.T) {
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
	require.NoError(t, env.db.Create(&[]model.ForwardNode{
		{ID: 6, Name: "relay-6", Host: "192.0.2.6", Port: 22, Enabled: true},
		{ID: 7, Name: "relay-7", Host: "192.0.2.7", Port: 22, Enabled: true},
	}).Error)
	now := time.Date(2026, 11, 29, 8, 0, 0, 0, time.UTC)
	handler := &MeshHandler{db: func() *gorm.DB { return env.db }, now: func() time.Time { return now }}
	router := gin.New()
	router.Use(func(c *gin.Context) { c.Set("user_id", uint(7)); c.Set("email", "root@example.com") })
	router.POST("/mesh/regions", handler.CreateRegion)
	router.POST("/mesh/regions/:id/members", handler.AddMember)
	router.POST("/mesh/legacy-networks", handler.CreateMeshLegacyNetwork)
	router.POST("/mesh/legacy-networks/:legacy_id/bridges", handler.AddMeshLegacyBridge)
	router.GET("/mesh/legacy-networks/:legacy_id/members", handler.ListMeshLegacyMembers)
	router.POST("/mesh/legacy-networks/:legacy_id/members", handler.AddMeshLegacyMembers)
	router.POST("/mesh/legacy-networks/:legacy_id/members/migrate-out", handler.MigrateOutMeshLegacyMembers)

	features.SetVersion("5.0.13") // stable: a release build serves it
	assert.NotContains(t, serveJSON(router, http.MethodGet, "/mesh/legacy-networks/1/members", "").Body.String(), "feature_disabled")
	t.Cleanup(func() { features.SetVersion("") })

	response := serveJSON(router, http.MethodPost, "/mesh/regions", `{"code":"cn","name":"中国大陆","cidr":"10.150.0.0/16","enabled":true}`)
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	var region model.MeshRegion
	require.NoError(t, json.Unmarshal(dataOf(t, response.Body.Bytes()), &region))
	for _, node := range []string{"forward-5", "forward-6", "forward-7"} {
		response = serveJSON(router, http.MethodPost, "/mesh/regions/"+strconv.FormatUint(uint64(region.ID), 10)+"/members", `{"node":"`+node+`"}`)
		require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	}
	response = serveJSON(router, http.MethodPost, "/mesh/legacy-networks", `{"code":"old","name":"Old","secret":"`+secret+`","cipher":"aes-gcm","listen_port":11011,"cidr":"10.126.0.0/16"}`)
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	var network meshregion.LegacyNetworkView
	require.NoError(t, json.Unmarshal(dataOf(t, response.Body.Bytes()), &network))
	base := "/mesh/legacy-networks/" + strconv.FormatUint(uint64(network.ID), 10)
	require.NoError(t, env.db.Create(&model.MeshStatus{NodeRef: "forward-5", Payload: `{"platform":"linux","networks":[]}`, ObservedAt: now, ReceivedAt: now}).Error)
	response = serveJSON(router, http.MethodPost, "/mesh/legacy-networks/"+strconv.FormatUint(uint64(network.ID), 10)+"/bridges", `{"node":"forward-5","address":"10.126.0.5"}`)
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())

	// Adding: one node with its address, or several; a bridge, a bad address and
	// a bad body are refused.
	assert.Equal(t, "mesh_conflict", errorCode(t, serveJSON(router, http.MethodPost, base+"/members", `{"node_ref":"forward-5","address":"10.126.0.9"}`)))
	assert.Equal(t, "invalid_request", errorCode(t, serveJSON(router, http.MethodPost, base+"/members", `{"node_ref":"forward-6","address":"10.127.0.9"}`)))
	assert.Equal(t, "invalid_request", errorCode(t, serveJSON(router, http.MethodPost, base+"/members", `{"node_ref":`)))
	assert.Equal(t, "invalid_request", errorCode(t, serveJSON(router, http.MethodPost, base+"/members", `{}`)))
	assert.Equal(t, "not_found", errorCode(t, serveJSON(router, http.MethodPost, "/mesh/legacy-networks/99/members", `{"node_ref":"forward-6","address":"10.126.0.9"}`)))
	response = serveJSON(router, http.MethodPost, base+"/members", `{"node_ref":"forward-6","address":"10.126.0.9"}`)
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	assert.NotContains(t, response.Body.String(), secret)
	response = serveJSON(router, http.MethodPost, base+"/members", `{"members":[{"node_ref":"forward-7","address":"10.126.0.10"}]}`)
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	response = serveJSON(router, http.MethodGet, base+"/members", "")
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.NotContains(t, response.Body.String(), secret)
	var listed []meshregion.LegacyMemberView
	require.NoError(t, json.Unmarshal(dataOf(t, response.Body.Bytes()), &listed))
	require.Len(t, listed, 2)
	assert.Equal(t, "forward-6", listed[0].NodeRef)
	assert.Equal(t, meshregion.MemberActive, listed[0].State)
	assert.Equal(t, "10.126.0.9", listed[0].Address)
	assert.Equal(t, "cn", listed[0].RegionCode)

	// Migrating out: a bridge is a 400 of its own, the region network must run
	// in a fresh report, a node that is no member is not found.
	migrate := base + "/members/migrate-out"
	response = serveJSON(router, http.MethodPost, migrate, `{"node_ref":"forward-5"}`)
	assert.Equal(t, http.StatusBadRequest, response.Code)
	assert.Equal(t, "legacy_bridge_cannot_migrate", errorCode(t, response))
	response = serveJSON(router, http.MethodPost, migrate, `{"node_ref":"forward-6"}`)
	assert.Equal(t, http.StatusConflict, response.Code)
	assert.Equal(t, "legacy_migrate_region_not_running", errorCode(t, response))
	assert.Equal(t, "invalid_request", errorCode(t, serveJSON(router, http.MethodPost, migrate, `{}`)))
	require.NoError(t, env.db.Create(&model.MeshStatus{NodeRef: "forward-6", Payload: `{"networks":[{"id":"cn","running":true},{"id":"old","running":true}]}`, ObservedAt: now, ReceivedAt: now}).Error)
	response = serveJSON(router, http.MethodPost, migrate, `{"node_refs":["forward-6"]}`)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var results []meshregion.LegacyMigrateResult
	require.NoError(t, json.Unmarshal(dataOf(t, response.Body.Bytes()), &results))
	require.Len(t, results, 1)
	assert.Equal(t, meshregion.MemberMigratingOut, results[0].Member.State)
	assert.False(t, results[0].Replacing)

	// A local network of the name without mesh_legacy_keep cannot be replaced.
	require.NoError(t, env.db.Create(&model.MeshStatus{NodeRef: "forward-7", Payload: `{"features":["mesh_region_probe"],"networks":[{"id":"cn","running":true},{"id":"legacy-local","name":"Old","running":true}]}`, ObservedAt: now, ReceivedAt: now}).Error)
	response = serveJSON(router, http.MethodPost, migrate, `{"node_ref":"forward-7"}`)
	assert.Equal(t, http.StatusConflict, response.Code)
	assert.Equal(t, "legacy_migrate_needs_keep", errorCode(t, response))
	assert.NotContains(t, response.Body.String(), secret)

	var logs []model.OperationLog
	require.NoError(t, env.db.Where("module = ? AND action LIKE ?", "mesh", "mesh_legacy_member_%").Order("id").Find(&logs).Error)
	actions := make([]string, len(logs))
	for i, entry := range logs {
		actions[i] = entry.Action
		assert.NotContains(t, entry.Content, secret)
		assert.NotContains(t, entry.Content, "secret")
	}
	assert.Equal(t, []string{"mesh_legacy_member_add", "mesh_legacy_member_add", "mesh_legacy_member_migrate_out"}, actions)
}

// The progress and decommission endpoints, their error codes (B2 and the fixes
// of the audit of B1), and the audit records without the network key.
func TestMeshLegacyDecommissionAPI(t *testing.T) {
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
	require.NoError(t, env.db.AutoMigrate(append(model.MeshModels(), &model.KernelNodeDesiredConfig{}, &model.KernelNodeConfigStatus{})...))
	require.NoError(t, env.db.Create(&[]model.ForwardNode{
		{ID: 6, Name: "relay-6", Host: "192.0.2.6", Port: 22, Enabled: true},
	}).Error)
	now := time.Date(2026, 11, 29, 8, 0, 0, 0, time.UTC)
	handler := &MeshHandler{db: func() *gorm.DB { return env.db }, now: func() time.Time { return now }}
	router := gin.New()
	router.Use(func(c *gin.Context) { c.Set("user_id", uint(7)); c.Set("email", "root@example.com") })
	router.POST("/mesh/regions", handler.CreateRegion)
	router.PUT("/mesh/regions/:id", handler.UpdateRegion)
	router.POST("/mesh/regions/:id/members", handler.AddMember)
	router.POST("/mesh/legacy-networks", handler.CreateMeshLegacyNetwork)
	router.DELETE("/mesh/legacy-networks/:legacy_id", handler.DeleteMeshLegacyNetwork)
	router.POST("/mesh/legacy-networks/:legacy_id/bridges", handler.AddMeshLegacyBridge)
	router.DELETE("/mesh/legacy-networks/:legacy_id/bridges/:bridge_id", handler.RemoveMeshLegacyBridge)
	router.POST("/mesh/legacy-networks/:legacy_id/members", handler.AddMeshLegacyMembers)
	router.POST("/mesh/legacy-networks/:legacy_id/members/cancel-replace", handler.CancelReplaceMeshLegacyMembers)
	router.GET("/mesh/legacy-networks/:legacy_id/progress", handler.GetMeshLegacyProgress)
	router.GET("/mesh/legacy-networks/:legacy_id/decommission", handler.GetMeshLegacyDecommission)
	router.POST("/mesh/legacy-networks/:legacy_id/decommission", handler.DecommissionMeshLegacyNetwork)
	router.POST("/mesh/legacy-networks/:legacy_id/decommission/cancel", handler.CancelMeshLegacyDecommission)
	router.POST("/mesh/legacy-networks/:legacy_id/decommission/drop-nodes", handler.DropMeshLegacyDecommissionNodes)

	features.SetVersion("5.0.13.dev.1")
	t.Cleanup(func() { features.SetVersion("") })
	response := serveJSON(router, http.MethodPost, "/mesh/regions", `{"code":"cn","name":"中国大陆","cidr":"10.150.0.0/16","enabled":true}`)
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	var region model.MeshRegion
	require.NoError(t, json.Unmarshal(dataOf(t, response.Body.Bytes()), &region))
	for _, node := range []string{"forward-5", "forward-6"} {
		response = serveJSON(router, http.MethodPost, "/mesh/regions/"+strconv.FormatUint(uint64(region.ID), 10)+"/members", `{"node":"`+node+`"}`)
		require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	}
	response = serveJSON(router, http.MethodPost, "/mesh/legacy-networks", `{"code":"old","name":"Old","secret":"`+secret+`","cipher":"aes-gcm","listen_port":11011,"cidr":"10.126.0.0/16"}`)
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	var network meshregion.LegacyNetworkView
	require.NoError(t, json.Unmarshal(dataOf(t, response.Body.Bytes()), &network))
	base := "/mesh/legacy-networks/" + strconv.FormatUint(uint64(network.ID), 10)
	reported := `{"platform":"linux","networks":[{"id":"cn","running":true},{"id":"old","running":true}]}`
	require.NoError(t, env.db.Create(&model.MeshStatus{NodeRef: "forward-5", Payload: reported, ObservedAt: now, ReceivedAt: now}).Error)
	response = serveJSON(router, http.MethodPost, base+"/bridges", `{"node":"forward-5","address":"10.126.0.5"}`)
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	var bridge model.MeshLegacyBridge
	require.NoError(t, json.Unmarshal(dataOf(t, response.Body.Bytes()), &bridge))

	// A network with a bridge row is not deleted; the progress and the state are read.
	response = serveJSON(router, http.MethodDelete, base, "")
	assert.Equal(t, http.StatusConflict, response.Code)
	assert.Equal(t, "legacy_delete_not_decommissioned", errorCode(t, response))
	response = serveJSON(router, http.MethodGet, base+"/progress", "")
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.NotContains(t, response.Body.String(), secret)
	var progress meshregion.LegacyProgress
	require.NoError(t, json.Unmarshal(dataOf(t, response.Body.Bytes()), &progress))
	assert.Equal(t, 1, progress.Bridges)
	assert.Equal(t, 0, progress.Total)
	assert.Equal(t, "not_found", errorCode(t, serveJSON(router, http.MethodGet, "/mesh/legacy-networks/99/progress", "")))
	response = serveJSON(router, http.MethodGet, base+"/decommission", "")
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var view meshregion.LegacyDecommissionView
	require.NoError(t, json.Unmarshal(dataOf(t, response.Body.Bytes()), &view))
	assert.Empty(t, view.State)
	assert.False(t, view.Ready)
	assert.Len(t, view.Conditions, 4)

	// Not confirmed, not ready, nothing to cancel.
	assert.Equal(t, "invalid_request", errorCode(t, serveJSON(router, http.MethodPost, base+"/decommission", `{}`)))
	assert.Equal(t, "invalid_request", errorCode(t, serveJSON(router, http.MethodPost, base+"/decommission", `{"confirm":false}`)))
	response = serveJSON(router, http.MethodPost, base+"/decommission", `{"confirm":true}`)
	assert.Equal(t, http.StatusConflict, response.Code)
	assert.Equal(t, "legacy_decommission_not_ready", errorCode(t, response))
	assert.Equal(t, "mesh_conflict", errorCode(t, serveJSON(router, http.MethodPost, base+"/decommission/cancel", "")))

	// A region with a bridge of a legacy network is not disabled.
	response = serveJSON(router, http.MethodPut, "/mesh/regions/"+strconv.FormatUint(uint64(region.ID), 10), `{"code":"cn","name":"中国大陆","cidr":"10.150.0.0/16","enabled":false}`)
	assert.Equal(t, http.StatusConflict, response.Code)
	assert.Equal(t, "legacy_region_has_legacy_nodes", errorCode(t, response))

	// The address the node's local network reports wins.
	require.NoError(t, env.db.Create(&model.MeshStatus{NodeRef: "forward-6", ObservedAt: now, ReceivedAt: now,
		Payload: `{"features":["mesh_region_probe","mesh_legacy_keep"],"networks":[{"id":"cn","running":true},{"id":"legacy-local","name":"Old","running":true,"address":"10.126.0.12/16"}]}`}).Error)
	response = serveJSON(router, http.MethodPost, base+"/members", `{"node_ref":"forward-6","address":"10.126.0.20"}`)
	assert.Equal(t, http.StatusConflict, response.Code)
	assert.Equal(t, "legacy_member_address_mismatch", errorCode(t, response))
	assert.Equal(t, "not_found", errorCode(t, serveJSON(router, http.MethodPost, base+"/members/cancel-replace", `{"node_ref":"forward-6"}`)), "no member")
	assert.Equal(t, "invalid_request", errorCode(t, serveJSON(router, http.MethodPost, base+"/members/cancel-replace", `{}`)))

	// A bridge whose node has the network item is not removed.
	require.NoError(t, env.db.Create(&model.KernelNodeDesiredConfig{NodeKind: "forward", NodeID: 5, Revision: 1, ConfigHash: "h", Format: "f",
		ConfigJSON: `{"mesh":{"networks":[{"id":"old","kind":"legacy"}]}}`, BuiltAt: now, CreatedAt: now, UpdatedAt: now}).Error)
	response = serveJSON(router, http.MethodDelete, base+"/bridges/"+strconv.FormatUint(uint64(bridge.ID), 10), "")
	assert.Equal(t, http.StatusConflict, response.Code)
	assert.Equal(t, "legacy_bridge_delivered", errorCode(t, response))

	// Ready for 24 hours: the decommissioning is confirmed, and refuses what follows.
	require.NoError(t, env.db.Model(&model.MeshLegacyNetwork{}).Where("id = ?", network.ID).UpdateColumns(map[string]any{
		"ready_since": now.Add(-25 * time.Hour), "ready_checked_at": now.Add(-time.Minute)}).Error)
	response = serveJSON(router, http.MethodPost, base+"/decommission", `{"confirm":true}`)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.NotContains(t, response.Body.String(), secret)
	require.NoError(t, json.Unmarshal(dataOf(t, response.Body.Bytes()), &view))
	assert.Equal(t, meshregion.DecommissionWithdrawing, view.State)
	assert.Len(t, view.PendingNodes, 1)
	for _, request := range []struct{ method, path, body string }{
		{http.MethodPost, base + "/bridges", `{"node":"forward-6","address":"10.126.0.6"}`},
		{http.MethodPost, base + "/members", `{"node_ref":"forward-6","address":"10.126.0.12"}`},
		{http.MethodPost, base + "/decommission", `{"confirm":true}`},
		{http.MethodDelete, base + "/bridges/" + strconv.FormatUint(uint64(bridge.ID), 10), ""},
	} {
		response = serveJSON(router, request.method, request.path, request.body)
		assert.Equal(t, http.StatusConflict, response.Code, request.path)
		assert.Equal(t, "legacy_decommissioning", errorCode(t, response), request.path)
	}
	// Stopping to wait for a node: confirm is required, the node must be pending.
	drop := base + "/decommission/drop-nodes"
	assert.Equal(t, "invalid_request", errorCode(t, serveJSON(router, http.MethodPost, drop, `{"node_refs":["forward-5"]}`)))
	assert.Equal(t, "invalid_request", errorCode(t, serveJSON(router, http.MethodPost, drop, `{"node_refs":["forward-5"],"confirm":false}`)))
	assert.Equal(t, "invalid_request", errorCode(t, serveJSON(router, http.MethodPost, drop, `{"node_refs":[],"confirm":true}`)))
	response = serveJSON(router, http.MethodPost, drop, `{"node_refs":["forward-6"],"confirm":true}`)
	assert.Equal(t, http.StatusConflict, response.Code)
	assert.Equal(t, "mesh_conflict", errorCode(t, response), "a node that is not waited for")
	assert.Contains(t, response.Body.String(), "forward-6")
	response = serveJSON(router, http.MethodPost, base+"/decommission/cancel", "")
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.NoError(t, json.Unmarshal(dataOf(t, response.Body.Bytes()), &view))
	assert.Empty(t, view.State)
	assert.Equal(t, "mesh_conflict", errorCode(t, serveJSON(router, http.MethodPost, drop, `{"node_refs":["forward-5"],"confirm":true}`)), "not withdrawing")
	require.NoError(t, env.db.Model(&model.MeshLegacyNetwork{}).Where("id = ?", network.ID).UpdateColumns(map[string]any{
		"ready_since": now.Add(-25 * time.Hour), "ready_checked_at": now.Add(-time.Minute)}).Error)
	response = serveJSON(router, http.MethodPost, base+"/decommission", `{"confirm":true}`)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	response = serveJSON(router, http.MethodPost, drop, `{"node_refs":["forward-5"],"confirm":true}`)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.NotContains(t, response.Body.String(), "secret")
	require.NoError(t, json.Unmarshal(dataOf(t, response.Body.Bytes()), &view))
	assert.Equal(t, meshregion.DecommissionDone, view.State, "no node is left to wait for: the key is deleted")
	assert.Empty(t, view.PendingNodes)
	assert.Equal(t, "legacy_decommission_done", errorCode(t, serveJSON(router, http.MethodPost, drop, `{"node_refs":["forward-5"],"confirm":true}`)))
	assert.Equal(t, "legacy_decommission_done", errorCode(t, serveJSON(router, http.MethodPost, base+"/decommission/cancel", "")))

	// Done: no cancel, no second decommissioning.
	assert.Equal(t, "legacy_decommission_done", errorCode(t, serveJSON(router, http.MethodPost, base+"/decommission", `{"confirm":true}`)))

	var logs []model.OperationLog
	require.NoError(t, env.db.Where("module = ? AND action LIKE ?", "mesh", "mesh_legacy_decommission%").Order("id").Find(&logs).Error)
	actions := make([]string, len(logs))
	for i, entry := range logs {
		actions[i] = entry.Action
		assert.NotContains(t, entry.Content, secret)
		assert.NotContains(t, entry.Content, "secret")
	}
	assert.Equal(t, []string{"mesh_legacy_decommission", "mesh_legacy_decommission_cancel", "mesh_legacy_decommission", "mesh_legacy_decommission_drop_node"}, actions)
	var system model.OperationLog
	require.NoError(t, env.db.Where("action = ?", "mesh_legacy_key_deleted").First(&system).Error, "the system wrote the key deletion")
	assert.Nil(t, system.UserID)
	assert.NotContains(t, system.Content, secret)
	assert.NotContains(t, system.Content, "secret")
}
