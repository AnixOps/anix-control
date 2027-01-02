package handler

import (
	"context"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/AnixOps/anix-control/v5/internal/features"
	"github.com/AnixOps/anix-control/v5/internal/meshnative"
	"github.com/AnixOps/anix-control/v5/internal/meshnative/wire"
	"github.com/AnixOps/anix-control/v5/internal/meshregion"
	"github.com/AnixOps/anix-control/v5/internal/meshsecret/meshsecrettest"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// A device asks for parameters, submits a signed request, fetches its
// certificate and the graph once published, and withdraws; others see 404.
func TestMeshNativeDeviceAPI(t *testing.T) {
	env := newDiagnosticsEnv(t)
	meshsecrettest.Use(t)
	require.NoError(t, env.db.AutoMigrate(model.MeshModels()...))
	features.SetVersion("5.0.13.dev.1")
	t.Cleanup(func() { features.SetVersion("") })
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	handler := &MeshHandler{db: func() *gorm.DB { return env.db }, now: func() time.Time { return now }}
	router := gin.New()
	router.POST("/mesh/regions", handler.CreateRegion)
	router.POST("/mesh/enrollments", handler.CreateMeshEnrollment)
	router.POST("/device/enroll", handler.EnrollMeshDevice)
	router.GET("/device/config", handler.MeshDeviceConfig)
	native := router.Group("/device/native/:network")
	native.POST("/parameters", handler.MeshNativeParameters)
	native.POST("/certificate", handler.MeshNativeRequestCertificate)
	native.GET("/certificate", handler.MeshNativeCertificate)
	native.DELETE("/certificate", handler.MeshNativeWithdraw)
	native.GET("/head", handler.MeshNativeHead)
	native.GET("/manifest", handler.MeshNativeManifest)
	native.GET("/pages/:hash", handler.MeshNativePage)

	for _, body := range []string{`{"code":"cn","name":"cn","cidr":"10.150.0.0/16","enabled":true}`, `{"code":"eu","name":"eu","cidr":"10.152.0.0/16","enabled":true}`} {
		require.Equal(t, http.StatusCreated, serveJSON(router, http.MethodPost, "/mesh/regions", body).Code)
	}
	enroll := func(name, region, key string) meshregion.Enrolled {
		response := serveJSON(router, http.MethodPost, "/mesh/enrollments", `{"hostname":"`+name+`"}`)
		require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
		var issued meshregion.IssuedEnrollment
		require.NoError(t, json.Unmarshal(dataOf(t, response.Body.Bytes()), &issued))
		response = serveJSON(router, http.MethodPost, "/device/enroll",
			`{"token":"`+issued.Token+`","device_key":"`+strings.Repeat(key, 32)+`","latencies":{"`+region+`":10}}`)
		require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
		var enrolled meshregion.Enrolled
		require.NoError(t, json.Unmarshal(dataOf(t, response.Body.Bytes()), &enrolled))
		return enrolled
	}
	phone, stranger := enroll("phone", "cn", "a"), enroll("laptop", "eu", "b")
	var region model.MeshRegion
	require.NoError(t, env.db.Where("code = ?", "cn").Take(&region).Error)
	network, err := meshnative.EnsureNetwork(ctx, env.db, region.ID, now)
	require.NoError(t, err)

	call := func(method, path, token string, body []byte, header ...string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(method, path, strings.NewReader(string(body)))
		request.Header.Set("Authorization", "Bearer "+token)
		if len(header) == 2 {
			request.Header.Set(header[0], header[1])
		}
		router.ServeHTTP(recorder, request)
		return recorder
	}
	base := "/device/native/" + network.NetworkID
	token := phone.DeviceToken
	assert.Equal(t, http.StatusNotFound, call(http.MethodPost, base+"/parameters", token, nil).Code, "the network is off")
	require.NoError(t, env.db.Model(&network).Update("state", model.MeshNativeStatePreparing).Error)
	assert.Equal(t, http.StatusUnauthorized, call(http.MethodGet, base+"/head", "msd_wrong", nil).Code)
	for _, path := range []string{"/head", "/manifest", "/certificate", "/pages/" + strings.Repeat("0", 64), "/pages/%ff%00"} {
		response := call(http.MethodGet, base+path, stranger.DeviceToken, nil)
		assert.Equal(t, "not_found", errorCode(t, response), path)
		assert.Equal(t, http.StatusNotFound, response.Code, path)
	}
	assert.Equal(t, http.StatusNotFound, call(http.MethodDelete, base+"/certificate", stranger.DeviceToken, nil).Code)
	assert.Equal(t, http.StatusNotFound, call(http.MethodGet, base+"/head", token, nil).Code, "no graph yet")
	assert.Equal(t, http.StatusNotFound, call(http.MethodGet, "/device/native/%ff%00/head", token, nil).Code)
	assert.Equal(t, http.StatusNotFound, call(http.MethodGet, base+"/pages/%ff%00", token, nil).Code)

	response := call(http.MethodPost, base+"/parameters", token, nil)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var parameters meshNativeParameters
	require.NoError(t, json.Unmarshal(dataOf(t, response.Body.Bytes()), &parameters))
	assert.Equal(t, network.NetworkID, parameters.NetworkID)
	assert.Equal(t, parameters.PanelNonce, parameters.CredentialID)

	_, sign, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	static, err := ecdh.X25519().GenerateKey(rand.Reader)
	require.NoError(t, err)
	sixteen := func(value string) [16]byte {
		raw, err := hex.DecodeString(value)
		require.NoError(t, err)
		return [16]byte(raw)
	}
	enrollment := wire.EnrollRequest{NetworkID: sixteen(parameters.NetworkID), InstanceID: "inst-1",
		StaticPublic: [32]byte(static.PublicKey().Bytes()), SignPublic: [32]byte(sign.Public().(ed25519.PublicKey)),
		RequestedGeneration: 1, CredentialID: sixteen(parameters.CredentialID), PanelNonce: sixteen(parameters.PanelNonce), Timestamp: parameters.RefTime}
	enrollment.Signature = ed25519.Sign(sign, enrollment.SigningMessage())
	assert.Equal(t, http.StatusRequestEntityTooLarge, call(http.MethodPost, base+"/certificate", token, make([]byte, 318)).Code)
	assert.Equal(t, "invalid_request", errorCode(t, call(http.MethodPost, base+"/certificate", token, []byte("x"))))
	response = call(http.MethodPost, base+"/certificate", token, enrollment.Encode())
	require.Equal(t, http.StatusAccepted, response.Code, response.Body.String())
	response = call(http.MethodPost, base+"/certificate", token, enrollment.Encode())
	assert.Equal(t, http.StatusConflict, response.Code)
	assert.Equal(t, "nonce_invalid", errorCode(t, response))
	assert.Equal(t, http.StatusNoContent, call(http.MethodGet, base+"/certificate", token, nil).Code, "not before a graph lists it")

	published, err := meshnative.Publish(ctx, env.db, network.ID, now)
	require.NoError(t, err)
	require.True(t, published)
	response = call(http.MethodGet, base+"/certificate", token, nil)
	require.Equal(t, http.StatusOK, response.Code)
	assert.Equal(t, "application/octet-stream", response.Header().Get("Content-Type"))

	head := call(http.MethodGet, base+"/head", token, nil).Body.Bytes()
	require.Len(t, head, 40)
	assert.Equal(t, uint64(1), binary.LittleEndian.Uint64(head))
	response = call(http.MethodGet, base+"/manifest", token, nil)
	require.Equal(t, http.StatusOK, response.Code)
	etag := response.Header().Get("ETag")
	assert.Equal(t, `"`+hex.EncodeToString(head[8:])+`"`, etag)
	response = call(http.MethodGet, base+"/manifest", token, nil, "If-None-Match", etag)
	assert.Equal(t, http.StatusNotModified, response.Code)
	var page model.MeshNativePage
	require.NoError(t, env.db.Where("native_id = ?", network.ID).Take(&page).Error)
	response = call(http.MethodGet, base+"/pages/"+page.Hash, token, nil)
	require.Equal(t, http.StatusOK, response.Code)
	assert.Equal(t, page.Data, response.Body.Bytes())
	response = call(http.MethodGet, base+"/pages/"+page.Hash, token, nil, "If-None-Match", `"x", "`+page.Hash+`"`)
	assert.Equal(t, http.StatusNotModified, response.Code)
	assert.Equal(t, network.NetworkID+"=1", call(http.MethodGet, "/device/config", token, nil).Header().Get(meshNativeGraphHeader))
	assert.Empty(t, call(http.MethodGet, "/device/config", stranger.DeviceToken, nil).Header().Get(meshNativeGraphHeader))

	require.NoError(t, env.db.Model(&network).Update("state", model.MeshNativeStateActive).Error)
	assert.Equal(t, "mesh_conflict", errorCode(t, call(http.MethodDelete, base+"/certificate", token, nil)))
	require.NoError(t, env.db.Model(&network).Update("state", model.MeshNativeStateDisabling).Error)
	assert.Equal(t, "mesh_native_disabling", errorCode(t, call(http.MethodPost, base+"/parameters", token, nil)))
	assert.Equal(t, http.StatusOK, call(http.MethodGet, base+"/head", token, nil).Code)

	require.NoError(t, env.db.Model(&network).Update("state", model.MeshNativeStatePreparing).Error)
	assert.Equal(t, http.StatusNoContent, call(http.MethodDelete, base+"/certificate", token, nil).Code)
	assert.Equal(t, http.StatusNoContent, call(http.MethodDelete, base+"/certificate", token, nil).Code)
	assert.Equal(t, http.StatusNotFound, call(http.MethodGet, base+"/head", token, nil).Code)
	assert.Empty(t, call(http.MethodGet, "/device/config", token, nil).Header().Get(meshNativeGraphHeader))
	assert.Equal(t, http.StatusOK, call(http.MethodPost, base+"/parameters", token, nil).Code, "consents again")
	assert.Equal(t, http.StatusOK, call(http.MethodGet, base+"/head", token, nil).Code)

	features.SetVersion("5.0.13")
	assert.Equal(t, "feature_disabled", errorCode(t, call(http.MethodGet, base+"/head", token, nil)))
}
