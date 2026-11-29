package handler

import (
	"encoding/json"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/AnixOps/anix-control/v5/internal/features"
	"github.com/AnixOps/anix-control/v5/internal/meshsecret"
	"github.com/AnixOps/anix-control/v5/internal/meshsecret/meshsecrettest"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/AnixOps/anix-control/v5/internal/rootkey"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestMeshAPI(t *testing.T) {
	env := newDiagnosticsEnv(t)
	meshsecrettest.Use(t) // the network keys are sealed under the root key
	require.NoError(t, env.db.AutoMigrate(model.MeshModels()...))
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	handler := &MeshHandler{db: func() *gorm.DB { return env.db }, now: func() time.Time { return now }}
	router := gin.New()
	router.Use(func(c *gin.Context) { c.Set("user_id", uint(7)); c.Set("email", "root@example.com") })
	router.GET("/mesh/regions", handler.ListRegions)
	router.POST("/mesh/regions", handler.CreateRegion)
	router.PUT("/mesh/regions/:id", handler.UpdateRegion)
	router.DELETE("/mesh/regions/:id", handler.DeleteRegion)
	router.POST("/mesh/regions/:id/members", handler.AddMember)
	router.PUT("/mesh/members/:member_id", handler.UpdateMember)
	router.DELETE("/mesh/members/:member_id", handler.RemoveMember)

	// The feature is stable: a release build serves the mesh too.
	features.SetVersion("5.0.13")
	t.Cleanup(func() { features.SetVersion("") })
	response := serveJSON(router, http.MethodGet, "/mesh/regions", "")
	assert.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.NotContains(t, response.Body.String(), "feature_disabled")

	response = serveJSON(router, http.MethodPost, "/mesh/regions", `{"code":"cn","name":"中国大陆","cidr":"10.150.0.0/16","enabled":true}`)
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	assert.NotContains(t, response.Body.String(), "secret")
	var region model.MeshRegion
	require.NoError(t, json.Unmarshal(dataOf(t, response.Body.Bytes()), &region))
	path := "/mesh/regions/" + strconv.FormatUint(uint64(region.ID), 10)

	for body, code := range map[string]string{
		`{"code":"eu","name":"欧洲","cidr":"10.150.0.0/17"}`: "mesh_conflict",
		`{"code":"eu","name":"欧洲","cidr":"8.8.8.0/24"}`:    "invalid_request",
	} {
		response = serveJSON(router, http.MethodPost, "/mesh/regions", body)
		assert.Equal(t, code, errorCode(t, response), body)
	}
	response = serveJSON(router, http.MethodPost, path+"/members", `{"node":"forward-5","boundary":true}`)
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	var member model.MeshMember
	require.NoError(t, json.Unmarshal(dataOf(t, response.Body.Bytes()), &member))
	assert.Equal(t, "10.150.0.1", member.Address)
	response = serveJSON(router, http.MethodPost, path+"/members", `{"node":"forward-5"}`)
	assert.Equal(t, "mesh_conflict", errorCode(t, response))
	response = serveJSON(router, http.MethodPost, path+"/members", `{"node":"proxy-404"}`)
	assert.Equal(t, http.StatusNotFound, response.Code)

	response = serveJSON(router, http.MethodGet, "/mesh/regions", "")
	require.Equal(t, http.StatusOK, response.Code)
	assert.Contains(t, response.Body.String(), `"node_name":"relay"`)

	memberPath := "/mesh/members/" + strconv.FormatUint(uint64(member.ID), 10)
	response = serveJSON(router, http.MethodPut, memberPath, `{"boundary":false}`)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Equal(t, "mesh_conflict", errorCode(t, serveJSON(router, http.MethodDelete, path, "")))
	assert.Equal(t, http.StatusNoContent, serveJSON(router, http.MethodDelete, memberPath, "").Code)
	assert.Equal(t, http.StatusNoContent, serveJSON(router, http.MethodDelete, path, "").Code)

	var actions []string
	require.NoError(t, env.db.Model(&model.OperationLog{}).Where("module = ?", "mesh").Order("id").Pluck("action", &actions).Error)
	assert.Equal(t, []string{"mesh_region_create", "mesh_member_add", "mesh_member_update", "mesh_member_remove", "mesh_region_delete"}, actions)
}

// A region's network key is in no answer, no audit record and no error, in
// the database only sealed, and a region whose key does not open is marked.
func TestMeshRegionNetworkKeyIsNeverAnswered(t *testing.T) {
	env := newDiagnosticsEnv(t)
	meshsecrettest.Use(t)
	require.NoError(t, env.db.AutoMigrate(model.MeshModels()...))
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	handler := &MeshHandler{db: func() *gorm.DB { return env.db }, now: func() time.Time { return now }}
	router := gin.New()
	router.Use(func(c *gin.Context) { c.Set("user_id", uint(7)); c.Set("email", "root@example.com") })
	router.GET("/mesh/regions", handler.ListRegions)
	router.POST("/mesh/regions", handler.CreateRegion)
	router.PUT("/mesh/regions/:id", handler.UpdateRegion)
	router.POST("/mesh/regions/:id/rotate-secret", handler.RotateRegionSecret)
	features.SetVersion("5.0.13.dev.1")
	t.Cleanup(func() { features.SetVersion("") })

	response := serveJSON(router, http.MethodPost, "/mesh/regions", `{"code":"cn","name":"中国大陆","cidr":"10.150.0.0/16","enabled":true}`)
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	var region model.MeshRegion
	require.NoError(t, json.Unmarshal(dataOf(t, response.Body.Bytes()), &region))
	path := "/mesh/regions/" + strconv.FormatUint(uint64(region.ID), 10)

	// The key as the database holds it: sealed, the old column empty.
	stored := func() (plain, sealed, column string) {
		var row model.MeshRegion
		require.NoError(t, env.db.First(&row, region.ID).Error)
		require.NoError(t, env.db.Raw("SELECT secret FROM v5_mesh_region WHERE id = ?", region.ID).Scan(&column).Error)
		plain, err := meshsecret.Open(rootkey.LabelMeshRegionSecret, "region:"+strconv.FormatUint(uint64(row.ID), 10), row.SecretSealed)
		require.NoError(t, err)
		return plain, row.SecretSealed, column
	}
	first, firstSealed, column := stored()
	assert.NotEmpty(t, first)
	assert.Empty(t, column, "the plaintext column is never written")
	assert.NotContains(t, firstSealed, first)

	require.Equal(t, http.StatusNoContent, serveJSON(router, http.MethodPost, path+"/rotate-secret", "").Code)
	second, secondSealed, column := stored()
	assert.NotEqual(t, first, second)
	assert.NotEqual(t, firstSealed, secondSealed)
	assert.Empty(t, column)
	// A change that keeps the key keeps the sealed value.
	response = serveJSON(router, http.MethodPut, path, `{"code":"cn","name":"CN","cidr":"10.150.0.0/16","enabled":true}`)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	_, sealed, _ := stored()
	assert.Equal(t, secondSealed, sealed)

	list := serveJSON(router, http.MethodGet, "/mesh/regions", "")
	require.Equal(t, http.StatusOK, list.Code)
	for name, body := range map[string]string{"list": list.Body.String(), "update": response.Body.String()} {
		for _, secret := range []string{first, second, firstSealed, secondSealed} {
			assert.NotContains(t, body, secret, name)
		}
		assert.NotContains(t, body, "secret", name)
	}
	assert.NotContains(t, list.Body.String(), "secret_unavailable")

	var logs []model.OperationLog
	require.NoError(t, env.db.Where("module = ?", "mesh").Find(&logs).Error)
	require.NotEmpty(t, logs)
	for _, entry := range logs {
		for _, secret := range []string{first, second, firstSealed, secondSealed} {
			assert.NotContains(t, entry.Content, secret)
		}
	}

	// Without a usable root key nothing is created and the error holds no key.
	meshsecrettest.Use(t, "")
	response = serveJSON(router, http.MethodPost, "/mesh/regions", `{"code":"eu","name":"欧洲","cidr":"10.152.0.0/16","enabled":true}`)
	assert.Equal(t, "invalid_request", errorCode(t, response))
	assert.Contains(t, response.Body.String(), "ca_kek")
	var count int64
	require.NoError(t, env.db.Model(&model.MeshRegion{}).Where("code = ?", "eu").Count(&count).Error)
	assert.Zero(t, count)
	// An enabled region whose key does not open is marked in the list.
	list = serveJSON(router, http.MethodGet, "/mesh/regions", "")
	require.Equal(t, http.StatusOK, list.Code)
	assert.Contains(t, list.Body.String(), `"secret_unavailable"`)
	for _, secret := range []string{first, second, secondSealed} {
		assert.NotContains(t, list.Body.String(), secret)
	}
}
