package handler

import (
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/AnixOps/anix-control/v5/internal/features"
	"github.com/AnixOps/anix-control/v5/internal/meshnative"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// The native mesh protocol routes of devices without an Agent
// (docs/design/mesh-regions/agent-contract.md, sections 7.5 and 7.6), behind
// the dev-channel feature mesh-native. The device and its network come from
// the device token; the network id of the path only has to be that network.
// The bytes are the protocol's: Control does not read what it serves.

const (
	// meshNativeRequestBytes is the largest enrollment request.
	meshNativeRequestBytes = 317
	// meshNativeGraphHeader announces the graph on a configuration read.
	meshNativeGraphHeader = "AnixOps-Mesh-Native-Graph"
	octetStream           = "application/octet-stream"
)

// announceNativeGraph adds the graph notice to a configuration answer. A
// failure only delays the device: it also asks on its own every ten minutes.
func announceNativeGraph(c *gin.Context, db *gorm.DB, deviceID uint) {
	if !features.Enabled(meshnative.Feature) {
		return
	}
	notice, err := meshnative.DeviceGraphNotice(c.Request.Context(), db, deviceID)
	if err != nil {
		slog.Warn("mesh native: the graph notice could not be read", "device", deviceID, "error", err)
		return
	}
	if notice != "" {
		c.Header(meshNativeGraphHeader, notice)
	}
}

// meshNative authenticates the device and answers the network of the path, if
// it is the device's. withdrawn also admits a device that withdrew consent.
func (h *MeshHandler) meshNative(c *gin.Context, withdrawn bool) (model.MeshDevice, model.MeshNativeNetwork, *gorm.DB, bool) {
	var network model.MeshNativeNetwork
	if !features.Enabled(meshnative.Feature) {
		kernelError(c, http.StatusNotFound, "feature_disabled", "the native mesh protocol is not available in this build")
		return model.MeshDevice{}, network, nil, false
	}
	device, ok := h.device(c)
	if !ok {
		return device, network, nil, false
	}
	db := h.db()
	network, err := meshnative.DeviceNetwork(c.Request.Context(), db, c.Param("network"), device.ID, withdrawn)
	if err != nil {
		meshNativeDeviceError(c, err)
		return device, network, nil, false
	}
	return device, network, db, true
}

// meshNativeDeviceError answers the refusals of agent-contract.md section 7.6. An
// answer never says why something was not found.
func meshNativeDeviceError(c *gin.Context, err error) {
	for _, refusal := range []struct {
		err     error
		status  int
		code    string
		message string
	}{
		{meshnative.ErrNoNetwork, http.StatusNotFound, "not_found", "resource not found"},
		{meshnative.ErrNotMember, http.StatusNotFound, "not_found", "resource not found"},
		{meshnative.ErrNoObject, http.StatusNotFound, "not_found", "resource not found"},
		{meshnative.ErrInvalidRequest, http.StatusBadRequest, "invalid_request", "the request was refused"},
		{meshnative.ErrNonce, http.StatusConflict, "nonce_invalid", "the nonce is unknown, used or expired; read new parameters"},
		{meshnative.ErrGeneration, http.StatusConflict, "generation_conflict", "read the certificate first"},
		{meshnative.ErrKeyConflict, http.StatusConflict, "key_conflict", "the public key is taken or revoked"},
		{meshnative.ErrSuspended, http.StatusConflict, "member_suspended", "the member is suspended"},
		{meshnative.ErrDisabling, http.StatusConflict, "mesh_native_disabling", "the network is being switched off"},
		{meshnative.ErrActive, http.StatusConflict, "mesh_conflict", "consent is not withdrawn while the network is active"},
		{meshnative.ErrRateLimited, http.StatusTooManyRequests, "rate_limited", "too many requests"},
		{meshnative.ErrCAUnavailable, http.StatusServiceUnavailable, "mesh_config_held", "the certificate authority is not available; try again later"},
	} {
		if errors.Is(err, refusal.err) {
			if refusal.status == http.StatusTooManyRequests {
				c.Header("Retry-After", "60")
			}
			kernelError(c, refusal.status, refusal.code, refusal.message)
			return
		}
	}
	kernelDBError(c, err)
}

type meshNativeParameters struct {
	NetworkID       string `json:"network_id"`
	CAKeyHash       string `json:"ca_key_hash"`
	MinGraphVersion uint64 `json:"min_graph_version"`
	RefTime         uint64 `json:"ref_time"`
	CredentialID    string `json:"credential_id"`
	PanelNonce      string `json:"panel_nonce"`
}

// MeshNativeParameters godoc
// @Summary Enrollment parameters of the native mesh protocol
// @Description Fresh parameters for one enrollment or renewal request, with a nonce that one request may use within ten minutes (byte fields in lower-case hex). Asking is the device user's consent to take part. 401 for an unknown or revoked device token; 404 not_found unless the network is the one of the device's region and is not off; 409 mesh_native_disabling or member_suspended; 429 rate_limited (at most 6 a minute). 404 feature_disabled unless the dev feature mesh-native is on.
// @Tags Mesh
// @Produce json
// @Security BearerAuth
// @Param network path string true "network_id"
// @Success 200 {object} meshNativeParameters
// @Router /api/v5/mesh/device/native/{network}/parameters [post]
func (h *MeshHandler) MeshNativeParameters(c *gin.Context) {
	device, network, db, ok := h.meshNative(c, true)
	if !ok {
		return
	}
	p, err := meshnative.IssueParameters(c.Request.Context(), db, network.ID, meshnative.DeviceMember(device.ID), h.now())
	if err != nil {
		meshNativeDeviceError(c, err)
		return
	}
	kernelData(c, http.StatusOK, meshNativeParameters{
		NetworkID: hex.EncodeToString(p.NetworkID[:]), CAKeyHash: hex.EncodeToString(p.CAKeyHash[:]),
		MinGraphVersion: p.MinGraphVersion, RefTime: p.RefTime,
		CredentialID: hex.EncodeToString(p.CredentialID[:]), PanelNonce: hex.EncodeToString(p.PanelNonce[:]),
	})
}

// MeshNativeRequestCertificate godoc
// @Summary Submit a native mesh enrollment or renewal request
// @Description The body is the kernel's signed request, as it produced it (at most 317 bytes, else 413). 202 with no body; the certificate is delivered once a published graph lists it. 400 invalid_request, 404 not_found, 409 nonce_invalid, generation_conflict, key_conflict, member_suspended or mesh_native_disabling, 429 rate_limited, 503 mesh_config_held.
// @Tags Mesh
// @Accept application/octet-stream
// @Security BearerAuth
// @Param network path string true "network_id"
// @Success 202
// @Router /api/v5/mesh/device/native/{network}/certificate [post]
func (h *MeshHandler) MeshNativeRequestCertificate(c *gin.Context) {
	device, network, db, ok := h.meshNative(c, false)
	if !ok {
		return
	}
	request, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, meshNativeRequestBytes))
	if err != nil {
		if tooLarge(err) {
			kernelError(c, http.StatusRequestEntityTooLarge, "payload_too_large", "the request is too large")
			return
		}
		kernelError(c, http.StatusBadRequest, "invalid_request", "the request could not be read")
		return
	}
	if err := meshnative.Enroll(c.Request.Context(), db, network.ID, meshnative.DeviceMember(device.ID), request, h.now()); err != nil {
		meshNativeDeviceError(c, err)
		return
	}
	c.Status(http.StatusAccepted)
}

// MeshNativeCertificate godoc
// @Summary The device's native mesh certificate
// @Description The latest certificate of the device that a published graph lists, as bytes; 204 while there is none. 404 not_found for a network that is not the device's.
// @Tags Mesh
// @Produce application/octet-stream
// @Security BearerAuth
// @Param network path string true "network_id"
// @Success 200
// @Success 204
// @Router /api/v5/mesh/device/native/{network}/certificate [get]
func (h *MeshHandler) MeshNativeCertificate(c *gin.Context) {
	device, network, db, ok := h.meshNative(c, false)
	if !ok {
		return
	}
	certificate, err := meshnative.Certificate(c.Request.Context(), db, network.ID, meshnative.DeviceMember(device.ID))
	if err != nil {
		meshNativeDeviceError(c, err)
		return
	}
	if certificate == nil {
		c.Status(http.StatusNoContent)
		return
	}
	c.Data(http.StatusOK, octetStream, certificate)
}

// MeshNativeWithdraw godoc
// @Summary Withdraw a device from the native mesh protocol
// @Description Withdraws the device's consent and revokes its certificates; the network stays as it is. 409 mesh_conflict while the network is active. 404 not_found for a network that is not the device's.
// @Tags Mesh
// @Security BearerAuth
// @Param network path string true "network_id"
// @Success 204
// @Router /api/v5/mesh/device/native/{network}/certificate [delete]
func (h *MeshHandler) MeshNativeWithdraw(c *gin.Context) {
	device, network, db, ok := h.meshNative(c, true)
	if !ok {
		return
	}
	if err := meshnative.WithdrawConsent(c.Request.Context(), db, network.ID, device.ID, h.now()); err != nil {
		meshNativeDeviceError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// MeshNativeHead godoc
// @Summary The head of the native mesh network graph
// @Description 40 bytes: the latest version (u64 little endian) and the manifest hash. 404 not_found while there is none or the network is not the device's.
// @Tags Mesh
// @Produce application/octet-stream
// @Security BearerAuth
// @Param network path string true "network_id"
// @Success 200
// @Router /api/v5/mesh/device/native/{network}/head [get]
func (h *MeshHandler) MeshNativeHead(c *gin.Context) {
	_, network, db, ok := h.meshNative(c, false)
	if !ok {
		return
	}
	head, err := meshnative.GraphHead(c.Request.Context(), db, network.ID)
	if err != nil {
		meshNativeDeviceError(c, err)
		return
	}
	c.Data(http.StatusOK, octetStream, head)
}

// MeshNativeManifest godoc
// @Summary The manifest of the native mesh network graph
// @Description The latest signed manifest, with its hash as ETag; If-None-Match answers 304.
// @Tags Mesh
// @Produce application/octet-stream
// @Security BearerAuth
// @Param network path string true "network_id"
// @Success 200
// @Success 304
// @Router /api/v5/mesh/device/native/{network}/manifest [get]
func (h *MeshHandler) MeshNativeManifest(c *gin.Context) {
	_, network, db, ok := h.meshNative(c, false)
	if !ok {
		return
	}
	manifest, hash, err := meshnative.GraphManifest(c.Request.Context(), db, network.ID)
	if err != nil {
		meshNativeDeviceError(c, err)
		return
	}
	conditionalData(c, hash, manifest)
}

// MeshNativePage godoc
// @Summary A page of the native mesh network graph
// @Description The page of that hash from any stored version, with the hash as ETag; If-None-Match answers 304. 404 not_found: read the head again.
// @Tags Mesh
// @Produce application/octet-stream
// @Security BearerAuth
// @Param network path string true "network_id"
// @Param hash path string true "page hash, lower-case hex"
// @Success 200
// @Success 304
// @Router /api/v5/mesh/device/native/{network}/pages/{hash} [get]
func (h *MeshHandler) MeshNativePage(c *gin.Context) {
	_, network, db, ok := h.meshNative(c, false)
	if !ok {
		return
	}
	hash := c.Param("hash")
	page, err := meshnative.GraphPage(c.Request.Context(), db, network.ID, hash)
	if err != nil {
		meshNativeDeviceError(c, err)
		return
	}
	conditionalData(c, hash, page)
}

// conditionalData answers data whose ETag is its content hash, or 304 when the
// request's If-None-Match names it.
func conditionalData(c *gin.Context, hash string, data []byte) {
	etag := strconv.Quote(hash)
	c.Header("ETag", etag)
	for _, candidate := range strings.Split(c.GetHeader("If-None-Match"), ",") {
		candidate = strings.TrimPrefix(strings.TrimSpace(candidate), "W/")
		if candidate == etag || candidate == hash || candidate == "*" {
			c.Status(http.StatusNotModified)
			return
		}
	}
	c.Data(http.StatusOK, octetStream, data)
}
