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
// @Description The same fields as the registration; code and name must be the network's code and name (400 invalid_request when either differs). A changed listen_port is compared with the known listening ports of the bridge nodes (inbound protocols, forward node ports, planned forwarding hops and reserved ports; 400 invalid_request naming the use). An empty secret keeps the network key, a value seals a new one. A range that leaves a bridge address outside is refused. Answers the network as the list does. Audited (module mesh, action mesh_legacy_update). 409 mesh_route_prefixes_exceeded when a node would carry more than 256 route prefixes in a network (advertised ranges plus the external bridge routes plus the host groups it is gateway or backup gateway of); the message names the node, the network and the count.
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
// @Description Deletes the network with its bridge and member rows, its membership record and its sealed network key. Allowed only when the network is decommissioned (decommission_state done) or was never delivered (no bridge row and no member row); otherwise 409 legacy_delete_not_decommissioned. Audited (module mesh, action mesh_legacy_delete).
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
// @Description node (a node in the mesh, which bridges next to its home region network) and address (its virtual address in the legacy network: inside its cidr and unique there). 400 invalid_request when the node is not in the mesh, the address is outside the range, or the node does not run Linux (legacy_bridge_linux_only; the platform is the one its latest mesh.status reports, else the system recorded when it joined), the node platform is unknown (legacy_bridge_platform_unknown: it must first report with a new Agent or be recorded when it joins), or the network's listen_port is already used on the node (inbound protocols, forward node ports, planned forwarding hops, reserved ports; the answer names the use), 409 mesh_conflict for a node or address already used. Audited (module mesh, action mesh_legacy_bridge_add). 409 mesh_route_prefixes_exceeded when a node would carry more than 256 route prefixes in a network (advertised ranges plus the external bridge routes plus the host groups it is gateway or backup gateway of); the message names the node, the network and the count.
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
// @Description Removes a bridge that never got the network item. 409 legacy_bridge_delivered when the node's stored desired configuration has the network item (the item leaves it by decommissioning the network), 409 legacy_decommissioning while the network is being withdrawn. Audited (module mesh, action mesh_legacy_bridge_remove).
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

// ListMeshLegacyMembers godoc
// @Summary The members of a legacy network's delivery set
// @Description The nodes that get the legacy network item without bridging it, with their virtual address in the network, state (active; migrating_out while the node's latest report still lists the network or, with phase replacing, while the item keeps being delivered until the local network of the same name on the host is gone; migrated once the report no longer lists the network), added_at, migrate_requested_at, migrated_at, the node's name, home region and platform (a known system other than linux is worth a hint: a member does not forward, so any platform is accepted) and reported (the latest report still lists the network). The network key is never answered. 404 not_found for a network that does not exist.
// @Tags Kernel
// @Produce json
// @Security BearerAuth
// @Param legacy_id path int true "legacy network id"
// @Success 200 {array} meshregion.LegacyMemberView
// @Router /api/v4/kernel/mesh/legacy-networks/{legacy_id}/members [get]
func (h *MeshHandler) ListMeshLegacyMembers(c *gin.Context) {
	db, ok := h.database(c)
	if !ok {
		return
	}
	id, ok := pathID(c, "legacy_id")
	if !ok {
		return
	}
	rows, err := meshregion.ListLegacyMembers(c.Request.Context(), db, id)
	if err != nil {
		meshError(c, err)
		return
	}
	kernelData(c, http.StatusOK, rows)
}

// AddMeshLegacyMembers godoc
// @Summary Put nodes in the delivery set of a legacy network
// @Description One node (node_ref and address) or several (members: [{node_ref, address}]), all or none. The node gets the legacy network item with address (a host address inside the network's cidr that no bridge and no other member has) and the network's listen_port for its listen and for the peers that point to the other nodes of the delivery set; it does not forward, so the item advertises nothing, the home region network advertises no legacy range and the node counts in no bridge figure. Conditions: the node is in a region, is no bridge of this network, is not in the delivery set of another legacy network (409 mesh_conflict), and the network's listen_port is free on it (400 invalid_request naming the use, as for a bridge); any platform is accepted. A node that migrated out before is put back. There is no way to remove a member: it leaves only by migrating out. Answers the added members. Audited per node (module mesh, action mesh_legacy_member_add; no key).
// @Tags Kernel
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param legacy_id path int true "legacy network id"
// @Param request body meshregion.LegacyMembersRequest true "node_ref and address, or members"
// @Success 201 {array} model.MeshLegacyMember
// @Router /api/v4/kernel/mesh/legacy-networks/{legacy_id}/members [post]
func (h *MeshHandler) AddMeshLegacyMembers(c *gin.Context) {
	db, ok := h.database(c)
	if !ok {
		return
	}
	id, ok := pathID(c, "legacy_id")
	if !ok {
		return
	}
	var request meshregion.LegacyMembersRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		kernelError(c, http.StatusBadRequest, "invalid_request", "node_ref and address, or members, are expected")
		return
	}
	rows, err := meshregion.AddLegacyMembers(c.Request.Context(), db, id, request.Inputs(), h.now())
	if err != nil {
		meshError(c, err)
		return
	}
	for _, row := range rows {
		content, _ := json.Marshal(map[string]any{"legacy_id": id, "node": row.NodeRef, "address": row.Address})
		h.audit(c, db, "mesh_legacy_member_add", row.ID, string(content))
	}
	kernelData(c, http.StatusCreated, rows)
}

// MigrateOutMeshLegacyMembers godoc
// @Summary Migrate nodes out of a legacy network
// @Description One node (node_ref) or several (node_refs, or members: [{node_ref, address}]), all or none. The node leaves the network: from the next build it no longer gets the item, its legacy connections break and its Agent will not merge the local item back (it records the network as withdrawn). The node and the nodes that point to it are rebuilt. The state becomes migrating_out and turns migrated once the node's report no longer lists the network (an item with the network's code, or a legacy-local item with the network's name). Conditions: 400 legacy_bridge_cannot_migrate for a bridge (handled when the network is decommissioned); 404 not_found for a node that is no member; 409 legacy_migrate_region_not_running unless the node's latest report, received within 3 minutes, shows the network of its home region running. When the node's report lists a legacy-local item with the network's name, the panel never delivered it and cannot withdraw it: the node is put in the delivery set first when it is not in it (at the address that item reports, or the given address), the item keeps being delivered (phase replacing) and is withdrawn once the report no longer lists the local item and shows the item running. That needs mesh_legacy_keep in the report (409 legacy_migrate_needs_keep: upgrade the Agent) and one legacy network with that name (409 legacy_migrate_name_ambiguous). A node that is migrating out already is left as it is. Audited per node (module mesh, action mesh_legacy_member_migrate_out).
// @Tags Kernel
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param legacy_id path int true "legacy network id"
// @Param request body meshregion.LegacyMembersRequest true "node_ref, or node_refs"
// @Success 200 {array} meshregion.LegacyMigrateResult
// @Router /api/v4/kernel/mesh/legacy-networks/{legacy_id}/members/migrate-out [post]
func (h *MeshHandler) MigrateOutMeshLegacyMembers(c *gin.Context) {
	db, ok := h.database(c)
	if !ok {
		return
	}
	id, ok := pathID(c, "legacy_id")
	if !ok {
		return
	}
	var request meshregion.LegacyMembersRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		kernelError(c, http.StatusBadRequest, "invalid_request", "node_ref or node_refs is expected")
		return
	}
	results, err := meshregion.MigrateOutLegacyMembers(c.Request.Context(), db, id, request.Inputs(), h.now())
	if err != nil {
		meshError(c, err)
		return
	}
	for _, result := range results {
		content, _ := json.Marshal(map[string]any{"legacy_id": id, "node": result.Member.NodeRef, "state": result.Member.State,
			"replacing": result.Replacing, "added": result.Added})
		h.audit(c, db, "mesh_legacy_member_migrate_out", result.Member.ID, string(content))
	}
	kernelData(c, http.StatusOK, results)
}

// CancelReplaceMeshLegacyMembers godoc
// @Summary Cancel a replacing phase that does not end
// @Description One node (node_ref) or several (node_refs), all or none. Only a member that is migrating_out with phase replacing can be cancelled (409 mesh_conflict otherwise; 404 not_found for a node that is no member): it becomes active again and migrate_requested_at is cleared. The item is delivered the whole time, so nothing is withdrawn. 409 legacy_decommissioning while the network is being decommissioned. Audited per node (module mesh, action mesh_legacy_member_cancel_replace).
// @Tags Kernel
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param legacy_id path int true "legacy network id"
// @Param request body meshregion.LegacyMembersRequest true "node_ref, or node_refs"
// @Success 200 {array} model.MeshLegacyMember
// @Router /api/v4/kernel/mesh/legacy-networks/{legacy_id}/members/cancel-replace [post]
func (h *MeshHandler) CancelReplaceMeshLegacyMembers(c *gin.Context) {
	db, ok := h.database(c)
	if !ok {
		return
	}
	id, ok := pathID(c, "legacy_id")
	if !ok {
		return
	}
	var request meshregion.LegacyMembersRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		kernelError(c, http.StatusBadRequest, "invalid_request", "node_ref or node_refs is expected")
		return
	}
	rows, err := meshregion.CancelReplaceLegacyMembers(c.Request.Context(), db, id, request.Inputs())
	if err != nil {
		meshError(c, err)
		return
	}
	for _, row := range rows {
		content, _ := json.Marshal(map[string]any{"legacy_id": id, "node": row.NodeRef})
		h.audit(c, db, "mesh_legacy_member_cancel_replace", row.ID, string(content))
	}
	kernelData(c, http.StatusOK, rows)
}

// GetMeshLegacyProgress godoc
// @Summary The migration progress of a legacy network
// @Description Counted from the membership record (every virtual address seen in the network, kept 30 days) and the Agents' latest reports: bridges (the bridge nodes, in no other figure), migrated (addresses of members that migrated out and whose report no longer lists the network), still ({online, offline, items: [{address, node_ref, node_name, last_seen_at, online, migrating_out, local}]}: addresses seen within 30 days that are not migrated and not a bridge's; an address of a node of the previous implementation has no node_ref), total (migrated plus still), local_unlisted (nodes whose latest report lists a kept local network without a name or with the name of no legacy network; the same number for every network) and incomplete (local_unlisted is more than 0, so the figures miss some nodes). A node counts in one legacy network only. 404 not_found for a network that does not exist.
// @Tags Kernel
// @Produce json
// @Security BearerAuth
// @Param legacy_id path int true "legacy network id"
// @Success 200 {object} meshregion.LegacyProgress
// @Router /api/v4/kernel/mesh/legacy-networks/{legacy_id}/progress [get]
func (h *MeshHandler) GetMeshLegacyProgress(c *gin.Context) {
	db, ok := h.database(c)
	if !ok {
		return
	}
	id, ok := pathID(c, "legacy_id")
	if !ok {
		return
	}
	progress, err := meshregion.LegacyProgressOf(c.Request.Context(), db, id, h.now())
	if err != nil {
		meshError(c, err)
		return
	}
	kernelData(c, http.StatusOK, progress)
}

// GetMeshLegacyDecommission godoc
// @Summary The decommissioning state of a legacy network
// @Description decommission_state (empty, withdrawing or done), the conditions ([{code, met}]: bridges_present, bridges_reporting, no_members_remaining, statistics_complete) with met, ready_since (when they began to hold without a break; a bridge that misses a report clears it), ready_at (24 hours later) and ready (that time has come: the panel only says so, an administrator confirms), recent_members (the addresses seen in the last 30 days with their node, source and times), offline_nodes (nodes of the delivery set, bridges and delivered members, whose latest report is not fresh) and, while withdrawing, pending_nodes (the nodes of the confirmation set that have not confirmed yet: a node confirms when its latest report, received after the confirmation, does not list the network and shows the network of its home region running, its stored desired configuration has no item of the network, and the configuration it applied is that configuration). Asking evaluates the conditions and applies the reports received so far. 404 not_found for a network that does not exist.
// @Tags Kernel
// @Produce json
// @Security BearerAuth
// @Param legacy_id path int true "legacy network id"
// @Success 200 {object} meshregion.LegacyDecommissionView
// @Router /api/v4/kernel/mesh/legacy-networks/{legacy_id}/decommission [get]
func (h *MeshHandler) GetMeshLegacyDecommission(c *gin.Context) {
	db, ok := h.database(c)
	if !ok {
		return
	}
	id, ok := pathID(c, "legacy_id")
	if !ok {
		return
	}
	view, err := meshregion.LegacyDecommissionOf(c.Request.Context(), db, id, h.now())
	if err != nil {
		meshError(c, err)
		return
	}
	kernelData(c, http.StatusOK, view)
}

// LegacyDecommissionRequest is the body of the decommissioning.
type LegacyDecommissionRequest struct {
	Confirm bool `json:"confirm"`
}

// DecommissionMeshLegacyNetwork godoc
// @Summary Decommission a legacy network
// @Description Body {"confirm": true}. The conditions must have held for 24 hours (409 legacy_decommission_not_ready; 409 legacy_decommissioning when it is being withdrawn already, 409 legacy_decommission_done when it is done). The state becomes withdrawing: from the next build the network is delivered to nobody (bridges and members) and no region network advertises its ranges; the bridge and member rows stay. Every node leaves the network and its Agent records it as withdrawn, so it does not merge a local item back. The network key is deleted only after every bridge and every member that was delivered at confirmation has confirmed (a report without the network that shows its home region network running, and an applied configuration that is its current desired configuration without the network), and the deletion is written to the operation log by the system (action mesh_legacy_key_deleted: legacy id, code and the nodes; never the key); nodes that will never confirm are dropped with the drop-nodes route; until then the decommissioning can be cancelled. While it is withdrawing or done, a bridge, a member, a migration out and a new key or port are refused (409 legacy_decommissioning). Audited (module mesh, action mesh_legacy_decommission; never the key).
// @Tags Kernel
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param legacy_id path int true "legacy network id"
// @Param request body LegacyDecommissionRequest true "confirm"
// @Success 200 {object} meshregion.LegacyDecommissionView
// @Router /api/v4/kernel/mesh/legacy-networks/{legacy_id}/decommission [post]
func (h *MeshHandler) DecommissionMeshLegacyNetwork(c *gin.Context) {
	db, ok := h.database(c)
	if !ok {
		return
	}
	id, ok := pathID(c, "legacy_id")
	if !ok {
		return
	}
	var request LegacyDecommissionRequest
	if err := c.ShouldBindJSON(&request); err != nil || !request.Confirm {
		kernelError(c, http.StatusBadRequest, "invalid_request", "confirm: true is expected")
		return
	}
	row, err := meshregion.DecommissionLegacyNetwork(c.Request.Context(), db, id, h.now())
	if err != nil {
		meshError(c, err)
		return
	}
	content, _ := json.Marshal(map[string]any{"legacy_id": id, "code": row.Code, "nodes": row.DecommissionNodes})
	h.audit(c, db, "mesh_legacy_decommission", id, string(content))
	view, err := meshregion.LegacyDecommissionOf(c.Request.Context(), db, id, h.now())
	if err != nil {
		meshError(c, err)
		return
	}
	kernelData(c, http.StatusOK, view)
}

// LegacyDropNodesRequest is the body of dropping nodes from the confirmation set.
type LegacyDropNodesRequest struct {
	NodeRefs []string `json:"node_refs"`
	Confirm  bool     `json:"confirm"`
}

// DropMeshLegacyDecommissionNodes godoc
// @Summary Stop waiting for nodes of a decommissioning
// @Description Body {"node_refs": ["proxy-3", ...], "confirm": true}. Only while the state is withdrawing: the listed nodes leave the confirmation set (decommission_nodes), so the panel no longer waits for them; then the decommissioning is settled at once, and when no node is left pending the network key is deleted and the state becomes done, which cannot be undone. The dropped node may still run the network until it next applies a configuration, and the panel no longer waits for it. 400 invalid_request when confirm is not true or node_refs is empty, 409 legacy_decommission_done when it is done, 409 mesh_conflict when it is not being decommissioned or a listed node is not pending now (the answer names it). Answers the decommissioning as the read does. Audited per node (module mesh, action mesh_legacy_decommission_drop_node; never the key).
// @Tags Kernel
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param legacy_id path int true "legacy network id"
// @Param request body LegacyDropNodesRequest true "node_refs, confirm"
// @Success 200 {object} meshregion.LegacyDecommissionView
// @Router /api/v4/kernel/mesh/legacy-networks/{legacy_id}/decommission/drop-nodes [post]
func (h *MeshHandler) DropMeshLegacyDecommissionNodes(c *gin.Context) {
	db, ok := h.database(c)
	if !ok {
		return
	}
	id, ok := pathID(c, "legacy_id")
	if !ok {
		return
	}
	var request LegacyDropNodesRequest
	if err := c.ShouldBindJSON(&request); err != nil || !request.Confirm || len(request.NodeRefs) == 0 {
		kernelError(c, http.StatusBadRequest, "invalid_request", "node_refs and confirm: true are expected")
		return
	}
	row, dropped, err := meshregion.DropDecommissionNodes(c.Request.Context(), db, id, request.NodeRefs, h.now())
	if err != nil {
		meshError(c, err)
		return
	}
	for _, ref := range dropped {
		content, _ := json.Marshal(map[string]any{"legacy_id": id, "code": row.Code, "node": ref})
		h.audit(c, db, "mesh_legacy_decommission_drop_node", id, string(content))
	}
	view, err := meshregion.LegacyDecommissionOf(c.Request.Context(), db, id, h.now())
	if err != nil {
		meshError(c, err)
		return
	}
	kernelData(c, http.StatusOK, view)
}

// CancelMeshLegacyDecommission godoc
// @Summary Cancel the decommissioning of a legacy network
// @Description Only while the state is withdrawing: the network is delivered again to its bridges and members and the 24 hours start again. 409 legacy_decommission_done once it is done (the network key is deleted), 409 mesh_conflict when the network is not being decommissioned. Audited (module mesh, action mesh_legacy_decommission_cancel).
// @Tags Kernel
// @Produce json
// @Security BearerAuth
// @Param legacy_id path int true "legacy network id"
// @Success 200 {object} meshregion.LegacyDecommissionView
// @Router /api/v4/kernel/mesh/legacy-networks/{legacy_id}/decommission/cancel [post]
func (h *MeshHandler) CancelMeshLegacyDecommission(c *gin.Context) {
	db, ok := h.database(c)
	if !ok {
		return
	}
	id, ok := pathID(c, "legacy_id")
	if !ok {
		return
	}
	row, err := meshregion.CancelLegacyDecommission(c.Request.Context(), db, id, h.now())
	if err != nil {
		meshError(c, err)
		return
	}
	content, _ := json.Marshal(map[string]any{"legacy_id": id, "code": row.Code})
	h.audit(c, db, "mesh_legacy_decommission_cancel", id, string(content))
	view, err := meshregion.LegacyDecommissionOf(c.Request.Context(), db, id, h.now())
	if err != nil {
		meshError(c, err)
		return
	}
	kernelData(c, http.StatusOK, view)
}
