### Added

- Mesh: legacy networks for a migration (`/api/v4/kernel/mesh/legacy-networks`, migration 0059). An administrator registers the name, key, mode, virtual subnet, business subnets and access addresses of an existing network; the key is stored sealed and never appears in an answer, an audit record or an error. Mesh nodes designated as bridges get the legacy network next to their home region network, and the home region network advertises the legacy ranges.
- Mesh: a legacy network warns with `legacy_bridge_insufficient` while a region has fewer than two online bridge nodes; the configuration is delivered all the same. Region, host group, full node and external bridge ranges are checked against the legacy ranges in both directions, and a bridge node cannot move or leave the mesh until its bridge is removed.
- Mesh: a "Legacy networks" section on the mesh page to register, edit and delete legacy networks and to add and remove their bridge nodes.
