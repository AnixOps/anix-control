package handler

import (
	"encoding/json"
	"net/http"

	"github.com/AnixOps/anix-control/v5/internal/meshregion"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/gin-gonic/gin"
)

// The mesh's legacy networks (internal/meshregion, migration 0059): the
// networks of the previous implementation registered for a migration and
// the mesh nodes that bridge them. Every route answers 404 feature_disabled
// while the gated feature "mesh" is off, and every change is audited (module
// mesh). The network key is never in an answer, an audit record or an error.

// legacyAudit is the audit record of a legacy network change: never the
// network key.
func legacyAudit(row model.MeshLegacyNetwork) string {
	content, _ := json.Marshal(map[string]any{"code": row.Code, "name": row.Name, "secure_mode": row.SecureMode, "cipher": row.Cipher, "cidr": row.CIDR, "subnets": row.Subnets, "peers": row.Peers, "listen_port": row.ListenPort})
	return string(content)
}

// ListMeshLegacyNetworks godoc
// @Summary The mesh's legacy networks
// @Description Every legacy network: code, name, mode (secure_mode, cipher), range (cidr), registered business subnets, peers, its bridge nodes with their address, home region, platform (the reported platform, else the system recorded when the node joined, empty when neither says) and whether they are online (the last status was received within 3 minutes and reports both the legacy network and the network of the node's home region running), and bridges_by_region (region_id, total, online). listen_port (the port of the network item at its bridge nodes), bridge_alerts ([{code, region_id, region_code, online, total}], one per region that has designated bridges and fewer than two online: legacy_bridge_missing when none is online (severe), legacy_bridge_insufficient when one is; a network with no bridge at all has one legacy_bridge_missing with region_id null; the configuration is delivered all the same), and warnings for the network (secret_unavailable: the network key cannot be unsealed, so the network is not delivered; bridge_address_conflict: a node's report shows another peer on the address of one of the network's bridges; legacy_bridge_platform_unsupported: a bridge node does not run Linux; a node that never got the network item is not given it, one that has it keeps it until the network is migrated out; legacy_bridge_platform_unknown: neither a report nor the join record of a bridge node says what it runs, the item is delivered all the same; legacy_port_conflict: the network's listen_port is also used on a bridge node by something else the panel knows, port_conflicts says where and by what). A bridge node that does not run Linux or of which the platform is unknown (forwards false) is never online and its home region network does not advertise the legacy ranges; its network item is delivered all the same. The network key is never answered.
// @Tags Kernel
// @Produce json
// @Security BearerAuth
// @Success 200 {array} meshregion.LegacyNetworkView
// @Router /api/v4/kernel/mesh/legacy-networks [get]
func (h *MeshHandler) ListMeshLegacyNetworks(c *gin.Context) {
	db, ok := h.database(c)
	if !ok {
		return
	}
	networks, err := meshregion.LegacyNetworks(c.Request.Context(), db, h.now())
	if err != nil {
		meshError(c, err)
		return
	}
	kernelData(c, http.StatusOK, networks)
}

// CreateMeshLegacyNetwork godoc
// @Summary Register a legacy network
// @Description code (like a region code, different from every region and legacy network code and not starting with legacy-local; never changes), name (the existing network's name, 1 to 64 bytes without control characters, kept as given and compared byte for byte; unique among the legacy networks, not mesh-<region code> of any region; never changes after registration), secret (the network key; sealed under the root key, 400 invalid_request while module_runtime.ca_kek is not configured), listen_port (required, 1024 to 65535: the port of the network item at its bridge nodes and of the peers that point to the network's other bridge nodes; not the region network port, the transition port or the responder port, 409 mesh_conflict when another legacy network has it; a changed port is compared with the known listening ports of the network's bridge nodes), secure_mode, cipher (aes-gcm, aes-256-gcm, chacha20 or none; none only without secure_mode), cidr (private IPv4 network that no region, host group supernet, full node subnet or external bridge route overlaps), subnets (at most 64 private IPv4 business subnets outside the regions and the host group supernet) and peers (at most 16 host:port). 409 mesh_conflict on a duplicate or an overlap. Answers the network as the list does. Audited (module mesh, action mesh_legacy_create).
// @Tags Kernel
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param request body meshregion.LegacyInput true "code, name, secret, listen_port, secure_mode, cipher, cidr, subnets, peers"
// @Success 201 {object} meshregion.LegacyNetworkView
// @Router /api/v4/kernel/mesh/legacy-networks [post]
func (h *MeshHandler) CreateMeshLegacyNetwork(c *gin.Context) {
	db, ok := h.database(c)
	if !ok {
		return
	}
	var input meshregion.LegacyInput
	if err := c.ShouldBindJSON(&input); err != nil {
		kernelError(c, http.StatusBadRequest, "invalid_request", "code, name, secret, listen_port, secure_mode, cipher, cidr, subnets and peers are expected")
		return
	}
	row, err := meshregion.CreateLegacyNetwork(c.Request.Context(), db, input, h.now())
	if err != nil {
		meshError(c, err)
		return
	}
	h.audit(c, db, "mesh_legacy_create", row.ID, legacyAudit(row))
	view, err := meshregion.LegacyNetwork(c.Request.Context(), db, row.ID, h.now())
	if err != nil {
		meshError(c, err)
		return
	}
	kernelData(c, http.StatusCreated, view)
}

// UpdateMeshLegacyNetwork godoc
// @Summary Change a legacy network
// @Description The same fields as the registration; code and name must be the network's code and name (400 invalid_request when either differs). A changed listen_port is compared with the known listening ports of the bridge nodes (inbound protocols, forward node ports, planned forwarding hops and reserved ports; 400 invalid_request naming the use). An empty secret keeps the network key, a value seals a new one. A range that leaves a bridge address outside is refused. Answers the network as the list does. Audited (module mesh, action mesh_legacy_update).
// @Tags Kernel
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param legacy_id path int true "legacy network id"
// @Param request body meshregion.LegacyInput true "code, name, secret, listen_port, secure_mode, cipher, cidr, subnets, peers"
// @Success 200 {object} meshregion.LegacyNetworkView
// @Router /api/v4/kernel/mesh/legacy-networks/{legacy_id} [put]
func (h *MeshHandler) UpdateMeshLegacyNetwork(c *gin.Context) {
	db, ok := h.database(c)
	if !ok {
		return
	}
	id, ok := pathID(c, "legacy_id")
	if !ok {
		return
	}
	var input meshregion.LegacyInput
	if err := c.ShouldBindJSON(&input); err != nil {
		kernelError(c, http.StatusBadRequest, "invalid_request", "code, name, secret, listen_port, secure_mode, cipher, cidr, subnets and peers are expected")
		return
	}
	row, err := meshregion.UpdateLegacyNetwork(c.Request.Context(), db, id, input, h.now())
	if err != nil {
		meshError(c, err)
		return
	}
	h.audit(c, db, "mesh_legacy_update", row.ID, legacyAudit(row))
	view, err := meshregion.LegacyNetwork(c.Request.Context(), db, row.ID, h.now())
	if err != nil {
		meshError(c, err)
		return
	}
	kernelData(c, http.StatusOK, view)
}

// DeleteMeshLegacyNetwork godoc
// @Summary Delete a legacy network
// @Description Deletes the network with its bridges and its sealed network key; the bridge nodes lose the network item and the advertised ranges. Audited (module mesh, action mesh_legacy_delete).
// @Tags Kernel
// @Produce json
// @Security BearerAuth
// @Param legacy_id path int true "legacy network id"
// @Success 204
// @Router /api/v4/kernel/mesh/legacy-networks/{legacy_id} [delete]
func (h *MeshHandler) DeleteMeshLegacyNetwork(c *gin.Context) {
	db, ok := h.database(c)
	if !ok {
		return
	}
	id, ok := pathID(c, "legacy_id")
	if !ok {
		return
	}
	if err := meshregion.DeleteLegacyNetwork(c.Request.Context(), db, id); err != nil {
		meshError(c, err)
		return
	}
	content, _ := json.Marshal(map[string]any{"legacy_id": id})
	h.audit(c, db, "mesh_legacy_delete", id, string(content))
	c.Status(http.StatusNoContent)
}

// AddMeshLegacyBridge godoc
// @Summary Make a node a bridge of a legacy network
// @Description node (a node in the mesh, which bridges next to its home region network) and address (its virtual address in the legacy network: inside its cidr and unique there). 400 invalid_request when the node is not in the mesh, the address is outside the range, or the node does not run Linux (legacy_bridge_linux_only; the platform is the one its latest mesh.status reports, else the system recorded when it joined), the node platform is unknown (legacy_bridge_platform_unknown: it must first report with a new Agent or be recorded when it joins), or the network's listen_port is already used on the node (inbound protocols, forward node ports, planned forwarding hops, reserved ports; the answer names the use), 409 mesh_conflict for a node or address already used. Audited (module mesh, action mesh_legacy_bridge_add).
// @Tags Kernel
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param legacy_id path int true "legacy network id"
// @Param request body meshregion.LegacyBridgeInput true "node, address"
// @Success 201 {object} model.MeshLegacyBridge
// @Router /api/v4/kernel/mesh/legacy-networks/{legacy_id}/bridges [post]
func (h *MeshHandler) AddMeshLegacyBridge(c *gin.Context) {
	db, ok := h.database(c)
	if !ok {
		return
	}
	id, ok := pathID(c, "legacy_id")
	if !ok {
		return
	}
	var input meshregion.LegacyBridgeInput
	if err := c.ShouldBindJSON(&input); err != nil {
		kernelError(c, http.StatusBadRequest, "invalid_request", "node and address are expected")
		return
	}
	row, err := meshregion.AddLegacyBridge(c.Request.Context(), db, id, input, h.now())
	if err != nil {
		meshError(c, err)
		return
	}
	content, _ := json.Marshal(map[string]any{"legacy_id": id, "node": row.NodeRef, "address": row.Address})
	h.audit(c, db, "mesh_legacy_bridge_add", row.ID, string(content))
	kernelData(c, http.StatusCreated, row)
}

// RemoveMeshLegacyBridge godoc
// @Summary Remove a bridge of a legacy network
// @Description The node no longer gets the network item. Audited (module mesh, action mesh_legacy_bridge_remove).
// @Tags Kernel
// @Produce json
// @Security BearerAuth
// @Param legacy_id path int true "legacy network id"
// @Param bridge_id path int true "bridge id"
// @Success 204
// @Router /api/v4/kernel/mesh/legacy-networks/{legacy_id}/bridges/{bridge_id} [delete]
func (h *MeshHandler) RemoveMeshLegacyBridge(c *gin.Context) {
	db, ok := h.database(c)
	if !ok {
		return
	}
	id, ok := pathID(c, "legacy_id")
	if !ok {
		return
	}
	bridgeID, ok := pathID(c, "bridge_id")
	if !ok {
		return
	}
	if err := meshregion.RemoveLegacyBridge(c.Request.Context(), db, id, bridgeID); err != nil {
		meshError(c, err)
		return
	}
	content, _ := json.Marshal(map[string]any{"legacy_id": id, "bridge_id": bridgeID})
	h.audit(c, db, "mesh_legacy_bridge_remove", bridgeID, string(content))
	c.Status(http.StatusNoContent)
}

// ListMeshLocalLegacy godoc
// @Summary The local legacy networks registered for a node
// @Description The names an administrator registered for the node: the legacy networks the installer of the previous implementation configured on the host. Each has id, node_ref, name, created_at and entered (a legacy network of the panel has the name). A node with a registration no legacy network has is held, that is, it gets no new mesh configuration, until its Agent reports mesh_legacy_keep (the member row says held_for_local_legacy). Names only, never a key. 404 not_found for a node that does not exist.
// @Tags Kernel
// @Produce json
// @Security BearerAuth
// @Param node_ref path string true "node ref, proxy-<id> or forward-<id>"
// @Success 200 {array} meshregion.LocalLegacyRegistration
// @Router /api/v4/kernel/mesh/nodes/{node_ref}/local-legacy [get]
func (h *MeshHandler) ListMeshLocalLegacy(c *gin.Context) {
	db, ok := h.database(c)
	if !ok {
		return
	}
	rows, err := meshregion.ListLocalLegacy(c.Request.Context(), db, c.Param("node_ref"))
	if err != nil {
		meshError(c, err)
		return
	}
	kernelData(c, http.StatusOK, rows)
}

// AddMeshLocalLegacy godoc
// @Summary Register a local legacy network of a node
// @Description name (the legacy network's name: 1 to 64 bytes without control characters, kept as given). While no legacy network of the panel has the name and the node's Agent has not reported mesh_legacy_keep, the panel does not send the node a new mesh configuration (the one it has stays as it is); a node that never reported features gets only the waiting member. A node has at most 16 registrations. 400 invalid_request for a bad node or name, 404 not_found for a node that does not exist, 409 mesh_conflict for a name the node has already. Audited (module mesh, action mesh_local_legacy_add).
// @Tags Kernel
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param node_ref path string true "node ref, proxy-<id> or forward-<id>"
// @Param request body meshregion.LocalLegacyInput true "name"
// @Success 201 {object} meshregion.LocalLegacyRegistration
// @Router /api/v4/kernel/mesh/nodes/{node_ref}/local-legacy [post]
func (h *MeshHandler) AddMeshLocalLegacy(c *gin.Context) {
	db, ok := h.database(c)
	if !ok {
		return
	}
	var input meshregion.LocalLegacyInput
	if err := c.ShouldBindJSON(&input); err != nil {
		kernelError(c, http.StatusBadRequest, "invalid_request", "name is expected")
		return
	}
	row, err := meshregion.AddLocalLegacy(c.Request.Context(), db, c.Param("node_ref"), input.Name, h.now())
	if err != nil {
		meshError(c, err)
		return
	}
	content, _ := json.Marshal(map[string]any{"node": row.NodeRef, "name": row.Name})
	h.audit(c, db, "mesh_local_legacy_add", row.ID, string(content))
	kernelData(c, http.StatusCreated, row)
}

// RemoveMeshLocalLegacy godoc
// @Summary Remove a local legacy network registration of a node
// @Description Removes the registration; a node without one is no longer held. 404 not_found when the node has no such registration. Audited (module mesh, action mesh_local_legacy_remove).
// @Tags Kernel
// @Produce json
// @Security BearerAuth
// @Param node_ref path string true "node ref, proxy-<id> or forward-<id>"
// @Param local_legacy_id path int true "registration id"
// @Success 204
// @Router /api/v4/kernel/mesh/nodes/{node_ref}/local-legacy/{local_legacy_id} [delete]
func (h *MeshHandler) RemoveMeshLocalLegacy(c *gin.Context) {
	db, ok := h.database(c)
	if !ok {
		return
	}
	id, ok := pathID(c, "local_legacy_id")
	if !ok {
		return
	}
	row, err := meshregion.RemoveLocalLegacy(c.Request.Context(), db, c.Param("node_ref"), id)
	if err != nil {
		meshError(c, err)
		return
	}
	content, _ := json.Marshal(map[string]any{"node": row.NodeRef, "name": row.Name})
	h.audit(c, db, "mesh_local_legacy_remove", row.ID, string(content))
	c.Status(http.StatusNoContent)
}
