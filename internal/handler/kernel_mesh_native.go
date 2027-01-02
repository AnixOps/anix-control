package handler

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/AnixOps/anix-control/v5/internal/features"
	"github.com/AnixOps/anix-control/v5/internal/meshnative"
	"github.com/AnixOps/anix-control/v5/internal/meshsecret"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// The administrator's switch of the native mesh protocol of a region network
// (agent-contract.md section 7, internal/meshnative). The routes are
// administrator-only at the router and answer 404 feature_disabled while the
// gated feature "mesh" or "mesh-native" is off.

// nativeRegion answers the database and the region id of a native route,
// after answering an error itself.
func (h *MeshHandler) nativeRegion(c *gin.Context) (*gorm.DB, uint, bool) {
	db, ok := h.database(c)
	if !ok {
		return nil, 0, false
	}
	if !features.Enabled(meshnative.Feature) {
		kernelError(c, http.StatusNotFound, "feature_disabled", "the native mesh protocol is not available in this build")
		return nil, 0, false
	}
	id, ok := pathID(c, "id")
	return db, id, ok
}

func meshNativeError(c *gin.Context, err error) {
	var blocked *meshnative.BlockedError
	switch {
	case errors.As(err, &blocked):
		c.JSON(http.StatusConflict, gin.H{"error": gin.H{"code": "mesh_native_blocked", "message": err.Error(), "blockers": blocked.Blockers}})
	case errors.Is(err, meshnative.ErrNoRegion), errors.Is(err, meshnative.ErrNoNetwork), errors.Is(err, meshnative.ErrNotMember):
		kernelError(c, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, meshnative.ErrTransition), errors.Is(err, meshnative.ErrRegionDisabled),
		errors.Is(err, meshnative.ErrListenPorts), errors.Is(err, meshnative.ErrNodeIDs):
		kernelError(c, http.StatusConflict, "mesh_conflict", err.Error())
	case errors.Is(err, meshnative.ErrCAUnavailable), errors.Is(err, meshsecret.ErrNoKEK):
		kernelError(c, http.StatusServiceUnavailable, "mesh_config_held", "the CA key of the network cannot be created or used")
	default:
		kernelDBError(c, err)
	}
}

func (h *MeshHandler) nativeStatus(c *gin.Context, db *gorm.DB, regionID uint) {
	status, err := meshnative.Check(c.Request.Context(), db, regionID, h.now())
	if err != nil {
		meshNativeError(c, err)
		return
	}
	kernelData(c, http.StatusOK, status)
}

// GetMeshNative godoc
// @Summary The native protocol of a mesh region
// @Description The state of the region's native protocol network (off, preparing, active or disabling; off by default), since when, its members (ref node:<node ref> or device:<id>, name, ready, suspended, and the native object of the member's latest mesh.status) and what keeps it from being switched on (blockers: code member_unsupported, member_not_ready, member_offline, member_declined, feature_unsupported or port_conflict; ref; detail). 404 feature_disabled while the native protocol is not available in this build.
// @Tags Kernel
// @Produce json
// @Security BearerAuth
// @Param id path int true "region id"
// @Success 200 {object} meshnative.Status
// @Router /api/v4/kernel/mesh/regions/{id}/native [get]
func (h *MeshHandler) GetMeshNative(c *gin.Context) {
	db, id, ok := h.nativeRegion(c)
	if !ok {
		return
	}
	h.nativeStatus(c, db, id)
}

// switchNative takes one step of the switch, audits it and answers the status.
func (h *MeshHandler) switchNative(c *gin.Context, action string, step func(context.Context, *gorm.DB, uint, time.Time) error) {
	db, id, ok := h.nativeRegion(c)
	if !ok {
		return
	}
	if err := step(c.Request.Context(), db, id, h.now()); err != nil {
		meshNativeError(c, err)
		return
	}
	h.audit(c, db, action, id, fmt.Sprintf(`{"region_id":%d}`, id))
	h.nativeStatus(c, db, id)
}

// PrepareMeshNative godoc
// @Summary Switch a region's native protocol on
// @Description off to preparing: the members enroll and load the network graph while they stay on the compatibility protocol. 409 mesh_native_blocked with blockers (feature_unsupported, port_conflict), 409 mesh_conflict in another state or for a disabled region. Audited (module mesh, action mesh_native_prepare).
// @Tags Kernel
// @Produce json
// @Security BearerAuth
// @Param id path int true "region id"
// @Success 200 {object} meshnative.Status
// @Router /api/v4/kernel/mesh/regions/{id}/native/prepare [post]
func (h *MeshHandler) PrepareMeshNative(c *gin.Context) {
	h.switchNative(c, "mesh_native_prepare", meshnative.Prepare)
}

// ActivateMeshNative godoc
// @Summary Move a region's network to the native protocol
// @Description preparing to active, only when the check passes in the same transaction: otherwise 409 mesh_native_blocked with blockers, and the network stays preparing. 409 mesh_conflict in another state. Audited (module mesh, action mesh_native_activate).
// @Tags Kernel
// @Produce json
// @Security BearerAuth
// @Param id path int true "region id"
// @Success 200 {object} meshnative.Status
// @Router /api/v4/kernel/mesh/regions/{id}/native/activate [post]
func (h *MeshHandler) ActivateMeshNative(c *gin.Context) {
	h.switchNative(c, "mesh_native_activate", meshnative.Activate)
}

// CancelMeshNative godoc
// @Summary Cancel switching a region's native protocol on
// @Description preparing to off; the network never left the compatibility protocol. 409 mesh_conflict in another state. Audited (module mesh, action mesh_native_cancel).
// @Tags Kernel
// @Produce json
// @Security BearerAuth
// @Param id path int true "region id"
// @Success 200 {object} meshnative.Status
// @Router /api/v4/kernel/mesh/regions/{id}/native/cancel [post]
func (h *MeshHandler) CancelMeshNative(c *gin.Context) {
	h.switchNative(c, "mesh_native_cancel", meshnative.Cancel)
}

// DisableMeshNative godoc
// @Summary Switch a region's native protocol off
// @Description active to disabling: the members return to the compatibility protocol, and the network is off once each of them reported off, was not heard of for 24 hours or never ran the native protocol. Nothing is checked. 409 mesh_conflict in another state. Audited (module mesh, action mesh_native_disable).
// @Tags Kernel
// @Produce json
// @Security BearerAuth
// @Param id path int true "region id"
// @Success 200 {object} meshnative.Status
// @Router /api/v4/kernel/mesh/regions/{id}/native/disable [post]
func (h *MeshHandler) DisableMeshNative(c *gin.Context) {
	h.switchNative(c, "mesh_native_disable", meshnative.Disable)
}

// changeNativeMember changes one member of the network, audits it and answers
// the status.
func (h *MeshHandler) changeNativeMember(c *gin.Context, action string, change func(context.Context, *gorm.DB, uint, string, time.Time) error) {
	db, id, ok := h.nativeRegion(c)
	if !ok {
		return
	}
	ctx, ref := c.Request.Context(), c.Param("ref")
	network, err := meshnative.Network(ctx, db, id)
	if err == nil {
		err = change(ctx, db, network.ID, ref, h.now())
	}
	if err != nil {
		meshNativeError(c, err)
		return
	}
	// The change found the member, so ref is a member reference.
	h.audit(c, db, action, id, fmt.Sprintf(`{"region_id":%d,"member":%q}`, id, ref))
	h.nativeStatus(c, db, id)
}

// SuspendMeshNativeMember godoc
// @Summary Suspend a member of a region's native network
// @Description Peers end the member's sessions, it gets no certificate and it leaves native_keys of the compatibility protocol, until it is resumed; a suspended member is not waited for. 404 for a network that never existed or a ref that is no member. Audited (module mesh, action mesh_native_suspend).
// @Tags Kernel
// @Produce json
// @Security BearerAuth
// @Param id path int true "region id"
// @Param ref path string true "node:<node ref> or device:<id>"
// @Success 200 {object} meshnative.Status
// @Router /api/v4/kernel/mesh/regions/{id}/native/members/{ref}/suspend [post]
func (h *MeshHandler) SuspendMeshNativeMember(c *gin.Context) {
	h.changeNativeMember(c, "mesh_native_suspend", meshnative.Suspend)
}

// ResumeMeshNativeMember godoc
// @Summary Resume a suspended member of a region's native network
// @Description Lifts the suspension; the network graph follows within a minute. Audited (module mesh, action mesh_native_resume).
// @Tags Kernel
// @Produce json
// @Security BearerAuth
// @Param id path int true "region id"
// @Param ref path string true "node:<node ref> or device:<id>"
// @Success 200 {object} meshnative.Status
// @Router /api/v4/kernel/mesh/regions/{id}/native/members/{ref}/resume [post]
func (h *MeshHandler) ResumeMeshNativeMember(c *gin.Context) {
	h.changeNativeMember(c, "mesh_native_resume", meshnative.Resume)
}

// ResetMeshNativeMember godoc
// @Summary Reset a member's native identity
// @Description Revokes the member's certificates; it enrolls again with new keys. Audited (module mesh, action mesh_native_reset).
// @Tags Kernel
// @Produce json
// @Security BearerAuth
// @Param id path int true "region id"
// @Param ref path string true "node:<node ref> or device:<id>"
// @Success 200 {object} meshnative.Status
// @Router /api/v4/kernel/mesh/regions/{id}/native/members/{ref}/reset [post]
func (h *MeshHandler) ResetMeshNativeMember(c *gin.Context) {
	h.changeNativeMember(c, "mesh_native_reset", meshnative.Reset)
}
