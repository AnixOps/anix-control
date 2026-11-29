### Added

- Mesh: migration 0066 adds the legacy membership record (`v5_mesh_legacy_seen`) and the decommission columns of a legacy network. Each bridge report, bridge peer list and local legacy item is recorded per address (kept 30 days, written at most every 5 minutes per row).
- Mesh: `GET /admin/kernel/mesh/legacy/:id/progress` shows migrated, still-in-legacy and offline counts, the nodes that still use the legacy network and the readiness conditions (a bridge is present, all bridges report, no member remains, statistics are complete) held for 24 hours.
- Mesh: `GET` and `POST /admin/kernel/mesh/legacy/:id/decommission` and `POST .../decommission/cancel` start, inspect and cancel the decommission. While withdrawing, the network is delivered to nobody and no region advertises its ranges, without holding any node. When every node of the confirmation set has confirmed the withdrawal, the sealed secret is deleted, the members become migrated and the system writes the operation log `mesh_legacy_key_deleted` (legacy id, code and nodes, never the key). A node confirms only when its report received after the confirmation no longer lists the network and shows its home region network running, its stored desired configuration has no item of the network, and the configuration it applied (revision and hash) is that configuration; a failed apply or a restart that reports no networks never counts.
- Mesh: `POST .../decommission/drop-nodes` (`node_refs`, `confirm: true`) stops waiting for nodes of the confirmation set while the network is withdrawing, for nodes that will never confirm, and then settles at once (the key is deleted when no node is left pending). It is audited per node (`mesh_legacy_decommission_drop_node`); the web UI offers it as "Stop waiting" on the pending nodes with a dialog that states the consequences.
- Mesh: the legacy members list shows `unmanaged_reason`, the reason of the Agent alert on the network item, for a member in the replacing phase, and the web UI shows why the replacement does not end.
- Mesh: `POST .../members/cancel-replace` returns a member in the replacing phase to active.
- Mesh: the web UI has a progress and decommission sheet, a cancel-replace button, and a node picker with an optional address to replace a non-member.
- Mesh: error codes `legacy_decommission_not_ready`, `legacy_decommission_done`, `legacy_decommissioning`, `legacy_delete_not_decommissioned`, `legacy_bridge_delivered`, `legacy_region_has_legacy_nodes` and `legacy_member_address_mismatch` (409) have zh-CN and en text, as do the PR-B1 codes.

### Changed

- Mesh: a legacy network can be deleted only when it is decommissioned or has no bridge or member, and a bridge whose node still has the network delivered cannot be removed.
- Mesh: the reported local address of a kept legacy item wins when a member is added or replaced; a different given address is refused, and an address used by another node is refused.

### Fixed

- Mesh: a region with live legacy bridge or delivered member nodes can no longer be disabled.
- Mesh: migrating out checks the member state before the region and freshness checks, and one address belongs to at most one non-migrated member of a network (partial unique index).

### Security

- Mesh: the sealed legacy secret is cleared once the decommission completes; the decommission operation logs never contain secrets.
