### Added

- Mesh: migration 0066 adds the legacy membership record (`v5_mesh_legacy_seen`) and the decommission columns of a legacy network. Each bridge report, bridge peer list and local legacy item is recorded per address (kept 30 days, written at most every 5 minutes per row).
- Mesh: `GET /admin/kernel/mesh/legacy/:id/progress` shows migrated, still-in-legacy and offline counts, the nodes that still use the legacy network and the readiness conditions (a bridge is present, all bridges report, no member remains, statistics are complete) held for 24 hours.
- Mesh: `GET` and `POST /admin/kernel/mesh/legacy/:id/decommission` and `POST .../decommission/cancel` start, inspect and cancel the decommission. While withdrawing, the network is delivered to nobody and no region advertises its ranges, without holding any node. When every node of the confirmation set reports without the network, the sealed secret is deleted and the members become migrated.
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
