package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/AnixOps/anix-control/v5/internal/features"
	"github.com/AnixOps/anix-control/v5/internal/meshregion"
	"github.com/AnixOps/anix-control/v5/internal/meshsecret"
	"github.com/AnixOps/anix-control/v5/internal/meshsecret/meshsecrettest"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/AnixOps/anix-control/v5/internal/rootkey"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// An administrator issues a credential; the device enrolls once, reads its
// network, reports and asks for another region; the administrator approves
// and finally revokes the device's token.
func TestMeshEnrollmentAPI(t *testing.T) {
	env := newDiagnosticsEnv(t)
	meshsecrettest.Use(t) // the network keys are sealed under the root key
	require.NoError(t, env.db.AutoMigrate(model.MeshModels()...))
	features.SetVersion("5.0.13.dev.1")
	t.Cleanup(func() { features.SetVersion("") })
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	handler := &MeshHandler{db: func() *gorm.DB { return env.db }, now: func() time.Time { return now }}
	router := gin.New()
	router.Use(func(c *gin.Context) { c.Set("user_id", uint(7)) })
	router.POST("/mesh/regions", handler.CreateRegion)
	router.GET("/mesh/enrollments", handler.ListMeshEnrollments)
	router.POST("/mesh/enrollments", handler.CreateMeshEnrollment)
	router.DELETE("/mesh/enrollments/:enrollment_id", handler.DeleteMeshEnrollment)
	router.POST("/mesh/devices/:device_id/revoke", handler.RevokeMeshDevice)
	router.POST("/mesh/changes/:change_id/approve", handler.ApproveMeshChange)
	router.POST("/device/enroll", handler.EnrollMeshDevice)
	router.GET("/device/config", handler.MeshDeviceConfig)
	router.GET("/device/directory", handler.MeshDeviceDirectory)
	router.POST("/device/report", handler.MeshDeviceReport)
	router.POST("/device/address-reassignment", handler.MeshDeviceAddressReassignment)
	router.POST("/device/region-change", handler.MeshDeviceChange)
	device := func(method, path, token, body string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(method, path, strings.NewReader(body))
		request.Header.Set("Authorization", "Bearer "+token)
		router.ServeHTTP(recorder, request)
		return recorder
	}

	for _, body := range []string{`{"code":"cn","name":"cn","cidr":"10.150.0.0/16","enabled":true}`, `{"code":"eu","name":"eu","cidr":"10.152.0.0/16","enabled":true}`} {
		response := serveJSON(router, http.MethodPost, "/mesh/regions", body)
		require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	}

	assert.Equal(t, "invalid_request", errorCode(t, serveJSON(router, http.MethodPost, "/mesh/enrollments", `{"hostname":"","hours":1}`)))
	response := serveJSON(router, http.MethodPost, "/mesh/enrollments", `{"hostname":"laptop"}`)
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	var issued meshregion.IssuedEnrollment
	require.NoError(t, json.Unmarshal(dataOf(t, response.Body.Bytes()), &issued))
	require.NotEmpty(t, issued.Token)
	response = serveJSON(router, http.MethodGet, "/mesh/enrollments", "")
	require.Equal(t, http.StatusOK, response.Code)
	assert.NotContains(t, response.Body.String(), issued.Token)

	body := `{"token":"` + issued.Token + `","device_key":"` + strings.Repeat("k", 32) + `","latencies":{"eu":20,"cn":90},"features":["mesh","mesh_native_keys"]}`
	response = serveJSON(router, http.MethodPost, "/device/enroll", body)
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	var enrolled meshregion.Enrolled
	require.NoError(t, json.Unmarshal(dataOf(t, response.Body.Bytes()), &enrolled))
	assert.Contains(t, response.Body.String(), `"address":"10.152.128.0/16"`)
	other := `{"token":"` + issued.Token + `","device_key":"` + strings.Repeat("o", 32) + `","latencies":{"eu":20}}`
	assert.Equal(t, http.StatusUnauthorized, serveJSON(router, http.MethodPost, "/device/enroll", other).Code, "used once")
	assert.Equal(t, http.StatusRequestEntityTooLarge, serveJSON(router, http.MethodPost, "/device/enroll", `{"token":"`+strings.Repeat("x", 20<<10)+`"}`).Code)
	assert.Equal(t, http.StatusRequestEntityTooLarge, device(http.MethodPost, "/device/region-change", enrolled.DeviceToken, `{"reason":"`+strings.Repeat("x", 20<<10)+`"}`).Code)

	assert.Equal(t, http.StatusUnauthorized, device(http.MethodGet, "/device/config", "msd_unknown", "").Code)
	assert.Equal(t, http.StatusUnauthorized, device(http.MethodGet, "/device/directory", "msd_unknown", "").Code)
	assert.Equal(t, http.StatusUnauthorized, device(http.MethodGet, "/device/directory", "", "").Code)
	response = device(http.MethodGet, "/device/directory", enrolled.DeviceToken, "")
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.JSONEq(t, `{"data":{"version":1,"preferred":null,"regions":[]}}`, response.Body.String())
	response = device(http.MethodGet, "/device/config", enrolled.DeviceToken, "")
	require.Equal(t, http.StatusOK, response.Code)
	assert.Contains(t, response.Body.String(), `"networks":[]`, "no network before the kernel names mesh_native_keys")
	assert.Empty(t, response.Header().Get("AnixOps-Mesh-Address-Reassignment"))
	assert.Equal(t, "invalid_request", errorCode(t, device(http.MethodGet, "/device/config?features="+strings.Repeat("x,", 64), enrolled.DeviceToken, "")))
	assert.Equal(t, "invalid_request", errorCode(t, device(http.MethodGet, "/device/config?features="+strings.Repeat("x", 5<<10), enrolled.DeviceToken, "")))
	response = device(http.MethodGet, "/device/config?features=mesh,+mesh_native_keys", enrolled.DeviceToken, "")
	require.Equal(t, http.StatusOK, response.Code)
	assert.Equal(t, "1", response.Header().Get("AnixOps-Mesh-Address-Reassignment"))
	assert.Contains(t, response.Body.String(), `"role":"access"`)
	const reassignment = "/device/address-reassignment"
	const collision = `{"region":"eu","address":"10.152.128.0"}`
	bare := httptest.NewRequest(http.MethodPost, reassignment, strings.NewReader(collision))
	bare.Header.Set("Authorization", enrolled.DeviceToken)
	bareResult := httptest.NewRecorder()
	router.ServeHTTP(bareResult, bare)
	assert.Equal(t, http.StatusUnauthorized, bareResult.Code)
	assert.Equal(t, http.StatusUnauthorized, device(http.MethodPost, reassignment, "msd_unknown", collision).Code)
	assert.Equal(t, http.StatusNoContent, device(http.MethodPost, reassignment, enrolled.DeviceToken, collision).Code)
	assert.Equal(t, http.StatusNoContent, device(http.MethodPost, reassignment, enrolled.DeviceToken, collision).Code)
	response = device(http.MethodGet, "/device/config?features=mesh,mesh_native_keys", enrolled.DeviceToken, "")
	require.Equal(t, http.StatusOK, response.Code)
	assert.Contains(t, response.Body.String(), `"address":"10.152.128.1/16"`)
	assert.Equal(t, "invalid_request", errorCode(t, device(http.MethodPost, "/device/report", enrolled.DeviceToken, `[]`)))
	assert.Equal(t, http.StatusRequestEntityTooLarge, device(http.MethodPost, "/device/report", enrolled.DeviceToken, `{"networks":["`+strings.Repeat("x", 1<<20)+`"]}`).Code)
	assert.Equal(t, http.StatusNoContent, device(http.MethodPost, "/device/report", enrolled.DeviceToken, `{"networks":[]}`).Code)

	response = device(http.MethodPost, "/device/region-change", enrolled.DeviceToken, `{"region":"cn","reason":"moved"}`)
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	var change model.MeshRegionChange
	require.NoError(t, json.Unmarshal(dataOf(t, response.Body.Bytes()), &change))
	response = serveJSON(router, http.MethodPost, "/mesh/changes/"+strconv.FormatUint(uint64(change.ID), 10)+"/approve", `{}`)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Contains(t, device(http.MethodGet, "/device/config?features=mesh,mesh_native_keys", enrolled.DeviceToken, "").Body.String(), `"address":"10.150.128.0/16"`)

	devicePath := "/mesh/devices/" + strconv.FormatUint(uint64(enrolled.DeviceID), 10)
	assert.Equal(t, http.StatusNoContent, serveJSON(router, http.MethodPost, devicePath+"/revoke", "").Code)
	assert.Equal(t, http.StatusNotFound, serveJSON(router, http.MethodPost, devicePath+"/revoke", "").Code)
	assert.Equal(t, http.StatusUnauthorized, device(http.MethodGet, "/device/config", enrolled.DeviceToken, "").Code)
	assert.Equal(t, "mesh_conflict", errorCode(t, serveJSON(router, http.MethodDelete, "/mesh/enrollments/"+strconv.FormatUint(uint64(issued.ID), 10), "")), "a used credential stays")
	response = serveJSON(router, http.MethodPost, "/mesh/enrollments", `{"device_id":`+strconv.FormatUint(uint64(enrolled.DeviceID), 10)+`}`)
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	var again meshregion.IssuedEnrollment
	require.NoError(t, json.Unmarshal(dataOf(t, response.Body.Bytes()), &again))
	assert.Equal(t, http.StatusNoContent, serveJSON(router, http.MethodDelete, "/mesh/enrollments/"+strconv.FormatUint(uint64(again.ID), 10), "").Code)

	var actions []string
	require.NoError(t, env.db.Model(&model.OperationLog{}).Where("module = ?", "mesh").Order("id").Pluck("action", &actions).Error)
	assert.Equal(t, []string{"mesh_region_create", "mesh_region_create", "mesh_enrollment_create", "mesh_change_approve", "mesh_device_revoke", "mesh_enrollment_create", "mesh_enrollment_delete"}, actions)

	features.SetVersion("5.0.13") // stable: a release build serves it
	assert.NotContains(t, serveJSON(router, http.MethodPost, "/device/enroll", body).Body.String(), "feature_disabled")
}

func TestMeshFullNodeAPI(t *testing.T) {
	env := newDiagnosticsEnv(t)
	meshsecrettest.Use(t) // the network keys are sealed under the root key
	require.NoError(t, env.db.AutoMigrate(model.MeshModels()...))
	features.SetVersion("5.0.13.dev.1")
	t.Cleanup(func() { features.SetVersion("") })
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	handler := &MeshHandler{db: func() *gorm.DB { return env.db }, now: func() time.Time { return now }}
	router := gin.New()
	router.POST("/mesh/regions", handler.CreateRegion)
	router.GET("/mesh/enrollments", handler.ListMeshEnrollments)
	router.POST("/mesh/enrollments", handler.CreateMeshEnrollment)
	router.PUT("/mesh/devices/:device_id/subnets", handler.SetMeshDeviceSubnets)
	router.POST("/device/enroll", handler.EnrollMeshDevice)
	router.GET("/device/config", handler.MeshDeviceConfig)
	router.POST("/device/subnet-request", handler.MeshDeviceSubnetRequest)
	router.GET("/mesh/devices", handler.ListMeshDevices)
	router.POST("/mesh/devices/:device_id/subnet-request/approve", handler.ApproveMeshDeviceSubnets)
	router.DELETE("/mesh/devices/:device_id/subnet-request", handler.RejectMeshDeviceSubnets)

	response := serveJSON(router, http.MethodPost, "/mesh/regions", `{"code":"cn","name":"cn","cidr":"10.150.0.0/16","enabled":true}`)
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	var region model.MeshRegion
	require.NoError(t, json.Unmarshal(dataOf(t, response.Body.Bytes()), &region))
	regionID := strconv.FormatUint(uint64(region.ID), 10)

	assert.Equal(t, "invalid_request", errorCode(t, serveJSON(router, http.MethodPost, "/mesh/enrollments", `{"hostname":"router","role":"full"}`)), "a full node needs a region")
	assert.Equal(t, "invalid_request", errorCode(t, serveJSON(router, http.MethodPost, "/mesh/enrollments", `{"hostname":"router","region_id":`+regionID+`,"role":"full","address":"10.150.200.1"}`)))
	response = serveJSON(router, http.MethodPost, "/mesh/enrollments", `{"hostname":"router","region_id":`+regionID+`,"role":"full","address":"10.150.0.7"}`)
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	var issued meshregion.IssuedEnrollment
	require.NoError(t, json.Unmarshal(dataOf(t, response.Body.Bytes()), &issued))
	assert.Equal(t, "full", issued.Role)
	assert.Equal(t, "mesh_conflict", errorCode(t, serveJSON(router, http.MethodPost, "/mesh/enrollments", `{"hostname":"nas","region_id":`+regionID+`,"role":"full","address":"10.150.0.7"}`)))
	assert.Contains(t, serveJSON(router, http.MethodGet, "/mesh/enrollments", "").Body.String(), `"role":"full","address":"10.150.0.7"`)

	response = serveJSON(router, http.MethodPost, "/device/enroll", `{"token":"`+issued.Token+`","device_key":"`+strings.Repeat("r", 32)+`","features":["mesh_native_keys"]}`)
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	var enrolled meshregion.Enrolled
	require.NoError(t, json.Unmarshal(dataOf(t, response.Body.Bytes()), &enrolled))
	assert.Contains(t, response.Body.String(), `"address":"10.150.0.7/16"`)
	assert.Contains(t, response.Body.String(), `"role":"full"`)

	path := "/mesh/devices/" + strconv.FormatUint(uint64(enrolled.DeviceID), 10) + "/subnets"
	assert.Equal(t, "invalid_request", errorCode(t, serveJSON(router, http.MethodPut, path, `{"subnets":"192.168.1.0/24"}`)))
	assert.Equal(t, "invalid_request", errorCode(t, serveJSON(router, http.MethodPut, path, `{"subnets":["8.8.8.0/24"]}`)))
	assert.Equal(t, "mesh_conflict", errorCode(t, serveJSON(router, http.MethodPut, path, `{"subnets":["10.150.9.0/24"]}`)))
	tooLarge := serveJSON(router, http.MethodPut, path, `{"subnets":["`+strings.Repeat("x", 20<<10)+`"]}`)
	assert.Equal(t, http.StatusRequestEntityTooLarge, tooLarge.Code)
	assert.Equal(t, "payload_too_large", errorCode(t, tooLarge))
	response = serveJSON(router, http.MethodPut, path, `{"subnets":["192.168.1.0/24"]}`)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.JSONEq(t, `["192.168.1.0/24"]`, string(dataOf(t, response.Body.Bytes())))
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/device/config?features=mesh_native_keys", nil)
	request.Header.Set("Authorization", "Bearer "+enrolled.DeviceToken)
	router.ServeHTTP(recorder, request)
	require.Equal(t, http.StatusOK, recorder.Code)
	assert.Contains(t, recorder.Body.String(), `"advertise":["192.168.1.0/24"]`)

	// The node asks for other subnets; an administrator decides.
	ask := func(body, token string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/device/subnet-request", strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Authorization", "Bearer "+token)
		router.ServeHTTP(recorder, request)
		return recorder
	}
	assert.Equal(t, http.StatusUnauthorized, ask(`{"cidrs":[]}`, "msd_unknown").Code)
	assert.Equal(t, "invalid_request", errorCode(t, ask(`{"cidrs":["192.168.5.1/24"]}`, enrolled.DeviceToken)))
	assert.Equal(t, "invalid_request", errorCode(t, ask(`{}`, enrolled.DeviceToken)))
	assert.Equal(t, http.StatusRequestEntityTooLarge, ask(`{"cidrs":["`+strings.Repeat("x", 20<<10)+`"]}`, enrolled.DeviceToken).Code)
	accepted := ask(`{"cidrs":["192.168.5.0/24"]}`, enrolled.DeviceToken)
	require.Equal(t, http.StatusAccepted, accepted.Code, accepted.Body.String())
	assert.Empty(t, accepted.Body.String())
	assert.Contains(t, serveJSON(router, http.MethodGet, "/mesh/devices", "").Body.String(), `"subnet_request":{"subnets":["192.168.5.0/24"]`)
	requestPath := "/mesh/devices/" + strconv.FormatUint(uint64(enrolled.DeviceID), 10) + "/subnet-request"
	assert.Equal(t, "mesh_conflict", errorCode(t, serveJSON(router, http.MethodPost, requestPath+"/approve", `{"subnets":["192.168.6.0/24"]}`)))
	response = serveJSON(router, http.MethodPost, requestPath+"/approve", `{"subnets":["192.168.5.0/24"]}`)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.JSONEq(t, `["192.168.5.0/24"]`, string(dataOf(t, response.Body.Bytes())))
	assert.Equal(t, "not_found", errorCode(t, serveJSON(router, http.MethodDelete, requestPath, "")))
	require.Equal(t, http.StatusAccepted, ask(`{"cidrs":["192.168.7.0/24"]}`, enrolled.DeviceToken).Code)
	assert.Equal(t, http.StatusNoContent, serveJSON(router, http.MethodDelete, requestPath, "").Code)
	assert.NotContains(t, serveJSON(router, http.MethodGet, "/mesh/devices", "").Body.String(), `"subnet_request"`)

	var actions []string
	require.NoError(t, env.db.Model(&model.OperationLog{}).Where("module = ?", "mesh").Order("id").Pluck("action", &actions).Error)
	assert.Equal(t, []string{"mesh_region_create", "mesh_enrollment_create", "mesh_device_subnets", "mesh_device_subnets_approve", "mesh_device_subnets_reject"}, actions)
}

// A device that reads its configuration while its region's network key does
// not open gets 503 mesh_config_held, never an empty "networks" (which a
// device reads as "stop this network") and never 401 (a refused token). The
// answer holds no network and no key; the read works again when the key
// opens.
func TestMeshDeviceConfigHeldIs503(t *testing.T) {
	env := newDiagnosticsEnv(t)
	meshsecrettest.Use(t)
	require.NoError(t, env.db.AutoMigrate(model.MeshModels()...))
	features.SetVersion("5.0.13.dev.1")
	t.Cleanup(func() { features.SetVersion("") })
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	handler := &MeshHandler{db: func() *gorm.DB { return env.db }, now: func() time.Time { return now }}
	router := gin.New()
	router.Use(func(c *gin.Context) { c.Set("user_id", uint(7)) })
	router.POST("/mesh/regions", handler.CreateRegion)
	router.POST("/mesh/enrollments", handler.CreateMeshEnrollment)
	router.POST("/device/enroll", handler.EnrollMeshDevice)
	router.GET("/device/config", handler.MeshDeviceConfig)
	device := func(path, token string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, path, nil)
		request.Header.Set("Authorization", "Bearer "+token)
		router.ServeHTTP(recorder, request)
		return recorder
	}

	response := serveJSON(router, http.MethodPost, "/mesh/regions", `{"code":"cn","name":"cn","cidr":"10.150.0.0/16","enabled":true}`)
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	response = serveJSON(router, http.MethodPost, "/mesh/enrollments", `{"hostname":"laptop"}`)
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	var issued meshregion.IssuedEnrollment
	require.NoError(t, json.Unmarshal(dataOf(t, response.Body.Bytes()), &issued))
	response = serveJSON(router, http.MethodPost, "/device/enroll",
		`{"token":"`+issued.Token+`","device_key":"`+strings.Repeat("k", 32)+`","latencies":{"cn":20},"features":["mesh","mesh_native_keys"]}`)
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	var enrolled meshregion.Enrolled
	require.NoError(t, json.Unmarshal(dataOf(t, response.Body.Bytes()), &enrolled))

	const path = "/device/config?features=mesh,mesh_native_keys"
	normal := device(path, enrolled.DeviceToken)
	require.Equal(t, http.StatusOK, normal.Code, normal.Body.String())
	assert.Contains(t, normal.Body.String(), `"role":"access"`)

	var row model.MeshRegion
	require.NoError(t, env.db.Where("code = ?", "cn").First(&row).Error)
	plain, err := meshsecret.Open(rootkey.LabelMeshRegionSecret, "region:"+strconv.FormatUint(uint64(row.ID), 10), row.SecretSealed)
	require.NoError(t, err)
	require.NoError(t, env.db.Model(&model.MeshRegion{}).Where("id = ?", row.ID).Update("secret_sealed", "v1:"+"0000000000000000"+":AAAA").Error)

	held := device(path, enrolled.DeviceToken)
	require.Equal(t, http.StatusServiceUnavailable, held.Code, held.Body.String())
	assert.Equal(t, "mesh_config_held", errorCode(t, held))
	assert.NotContains(t, held.Body.String(), "networks")
	assert.NotContains(t, held.Body.String(), plain)
	assert.NotContains(t, held.Body.String(), "secret")

	require.NoError(t, env.db.Model(&model.MeshRegion{}).Where("id = ?", row.ID).Update("secret_sealed", row.SecretSealed).Error)
	assert.Equal(t, http.StatusOK, device(path, enrolled.DeviceToken).Code, "the read works again when the key opens")
}
