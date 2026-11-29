### Added

- Mesh: a legacy bridge node's platform is the `platform` its Agent reports, else the system recorded when the node joined (`v5_node.server_os`, `<os>/<arch>`), else unknown. The legacy network list shows it for each bridge (`platform`) and warns `legacy_bridge_platform_unknown` when neither source says what a bridge node runs; the item is delivered to such a node all the same.
- Mesh: assigning a bridge and changing the `listen_port` of a network that has bridges are compared with the listening ports the panel knows of the node: the enabled inbound protocols of a proxy node, the ports of a forward node (port, API, metrics), the forwarding hops planned on it, its hop ingress port and the ports the forwarding inventory reserves. A conflict is refused with 400 and names the use. Ports of the host that the panel has no row for (other services, raw configuration, temporary proxies) are not compared.

### Changed

- Mesh: a legacy bridge is online only when its report is fresh and both the legacy network item and the network of the node's home region (its id is the region code) are running, so a bridge whose region network is down no longer counts toward the bridge alerts.
- Mesh: assigning a legacy bridge is refused with 400 `legacy_bridge_platform_unknown` when neither the report nor the join record says what the node runs (it must first report with a new Agent or be recorded when it joins); a known non-Linux node is still refused with `legacy_bridge_linux_only`. A bridge node that is known not to run Linux is not given a legacy network item it never had (the region network is delivered as usual) and the list warns `legacy_bridge_platform_unsupported`. An item it already has is kept in its configuration as it is until the network is migrated out, because the Agent retires an item that is left out.
- Mesh: the name of a legacy network never changes after registration (an update with another name is refused with 400), it is unique among the legacy networks by bytes and is never the network name `mesh-<code>` of a region.
- Mesh: the form suggests a free port from 11011 that is not 11010 (region network), 11012 (transition) or 11013 (responder).
- Mesh: the local legacy networks a node keeps are classified by the reason of their alert alone; the name of a kept network is the one the entry reports, and none is taken from the text of an alert.
- Mesh: the comments and the README state that zeroing opened network keys is best effort, because Go strings and the runtime may keep copies.

### Fixed

- Migration 0063 gives each legacy network after the first one a listen port of its own. Migration 0060 had given every existing network 11011, so a node that bridged two of them listened on one port twice. By id, the first network keeps 11011 and each later one that has the same, an invalid or a reserved port gets the next free one that is not 11010, 11012 or the saved responder port (default 11013). A second run changes nothing; bridge nodes get the configuration again with the new port.
