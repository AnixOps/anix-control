### Added

- Mesh: the setting `transition_port` (default 11012, 1024 to 65535). It differs from the region port, the responder port and every legacy `listen_port`, and the responder port and a legacy `listen_port` are refused when they equal it. A node whose legacy network comes from the machine (installer registration, a reported `legacy-local*` network, or a `legacy_network_unmanaged` alert with reason `kept` or `name_taken`) gets its region network on that port, and its peers use it too; the member view shows `on_transition_port`.
- Mesh: administrators register the names of the local legacy networks a node already runs (`GET/POST /api/v4/kernel/mesh/nodes/{node_ref}/local-legacy`, `DELETE .../local-legacy/{id}`, table `v5_mesh_node_local_legacy`, migration 0064, operation logs `mesh_local_legacy_add` and `mesh_local_legacy_remove`). A node with a registered name that is not yet entered under legacy networks, and whose Agent does not report `mesh_legacy_keep`, keeps its stored mesh section byte for byte (other sections update as usual); the member view lists the names in `held_for_local_legacy` and the page asks to enter the legacy network first. A registered node that never reported its features gets only the waiting member.
- Mesh: the legacy network list warns `legacy_port_conflict` when its listen port is another known listening port of a bridge node; the reverse proxy, temporary proxy, L2 standby and forwarding inventory ports avoid legacy listen ports and the transition port.
- Mesh: the settings page edits the responder port and the transition port.

### Changed

- Mesh: a legacy bridge node that is not known to run Linux is not counted online and its region network does not advertise the legacy subnets; the legacy network item itself is still delivered.
- Mesh: the suggested legacy listen port skips the saved responder and transition ports and the other known ports of the bridge nodes.
- Mesh: the design document describes the zeroing of unsealed keys as best-effort.
