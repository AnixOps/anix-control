package handler

import (
	"net/http"
	"testing"
	"time"

	"github.com/AnixOps/anix-control/v5/internal/features"
	"github.com/AnixOps/anix-control/v5/internal/meshsecret/meshsecrettest"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestMeshNativeAPI(t *testing.T) {
	env := newDiagnosticsEnv(t)
	meshsecrettest.Use(t)
	require.NoError(t, env.db.AutoMigrate(model.MeshModels()...))
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	handler := &MeshHandler{db: func() *gorm.DB { return env.db }, now: func() time.Time { return now }}
	router := gin.New()
	router.Use(func(c *gin.Context) { c.Set("user_id", uint(7)); c.Set("email", "root@example.com") })
	router.POST("/mesh/regions", handler.CreateRegion)
	router.POST("/mesh/regions/:id/members", handler.AddMember)
	router.GET("/mesh/regions/:id/native", handler.GetMeshNative)
	router.POST("/mesh/regions/:id/native/prepare", handler.PrepareMeshNative)
	router.POST("/mesh/regions/:id/native/activate", handler.ActivateMeshNative)
	router.POST("/mesh/regions/:id/native/cancel", handler.CancelMeshNative)
	router.POST("/mesh/regions/:id/native/members/:ref/suspend", handler.SuspendMeshNativeMember)

	features.SetVersion("5.0.13")
	t.Cleanup(func() { features.SetVersion("") })
	response := serveJSON(router, http.MethodPost, "/mesh/regions", `{"code":"cn","name":"cn","cidr":"10.150.0.0/16","enabled":true}`)
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	response = serveJSON(router, http.MethodPost, "/mesh/regions/1/members", `{"node":"forward-5"}`)
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	assert.Equal(t, "feature_disabled", errorCode(t, serveJSON(router, http.MethodGet, "/mesh/regions/1/native", "")), "a release build")

	features.SetVersion("5.0.13.dev.1")
	response = serveJSON(router, http.MethodGet, "/mesh/regions/1/native", "")
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Contains(t, response.Body.String(), `"state":"off"`)
	assert.Contains(t, response.Body.String(), `"ref":"node:forward-5","name":"relay"`)
	assert.Equal(t, "not_found", errorCode(t, serveJSON(router, http.MethodGet, "/mesh/regions/9/native", "")))
	assert.Equal(t, "not_found", errorCode(t, serveJSON(router, http.MethodPost, "/mesh/regions/1/native/members/node:forward-5/suspend", "")))
	assert.Equal(t, "mesh_conflict", errorCode(t, serveJSON(router, http.MethodPost, "/mesh/regions/1/native/activate", "")))

	response = serveJSON(router, http.MethodPost, "/mesh/regions/1/native/prepare", "")
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Contains(t, response.Body.String(), `"state":"preparing"`)
	response = serveJSON(router, http.MethodPost, "/mesh/regions/1/native/activate", "")
	assert.Equal(t, http.StatusConflict, response.Code, response.Body.String())
	assert.Equal(t, "mesh_native_blocked", errorCode(t, response))
	assert.Contains(t, response.Body.String(), `"blockers":[{"code":"member_offline","ref":"node:forward-5","detail":""}]`)
	require.Equal(t, http.StatusOK, serveJSON(router, http.MethodPost, "/mesh/regions/1/native/members/node:forward-5/suspend", "").Code)
	require.Equal(t, http.StatusOK, serveJSON(router, http.MethodPost, "/mesh/regions/1/native/cancel", "").Code)

	var actions []string
	require.NoError(t, env.db.Model(&model.OperationLog{}).Where("action LIKE ?", "mesh_native_%").Order("id").Pluck("action", &actions).Error)
	assert.Equal(t, []string{"mesh_native_prepare", "mesh_native_suspend", "mesh_native_cancel"}, actions)
}
