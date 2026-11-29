### Fixed

- Mesh: a legacy network item no longer listens on the same port as the region network of its bridge node. Each legacy network has a required `listen_port` (migration 0060, 1024 to 65535, not the region network port or the responder port, unique among the legacy networks); the item's `listen` and the peers that point to the network's other bridge nodes use it, and registered peers keep the port as entered. The form suggests the first unused port from 11011.
- Mesh: the bridge counts are `bridge_alerts` (`legacy_bridge_missing` when no designated bridge of a region is online, `legacy_bridge_insufficient` with one, one `legacy_bridge_missing` without a region when no bridge is designated); `legacy_bridge_insufficient` is no longer in `warnings`. Regions without designated bridges are not alerted.
- Mesh: business subnets of a legacy network are checked against full node subnets, external bridge routes and the other legacy networks, and the range against their subnets, in both orders.
- Mesh: creating or changing a legacy network answers the same view as the list. Region and legacy network codes starting with `legacy-local` are refused. The list zeroes the opened key bytes at once. `bridge_address_conflict` warns when a report shows another peer on a bridge address. The page asks before the designated bridges of a region stay or drop below two.
- Mesh: the ids the panel delivers to a node (`delivered_ids`) skip disabled regions and the legacy networks bridged from them; the page treats a reported network as a kept local one only outside them. A delivered network held back by the name of a kept local network warns with `local_legacy_name_taken`, the Agent's text is a hint, each kept network shows whether it runs and whether the kernel refused it, and the takeover and registration hints are corrected.

### Known limitations

- Bridge nodes are not yet checked to be Linux nodes: the panel has no node platform source.
