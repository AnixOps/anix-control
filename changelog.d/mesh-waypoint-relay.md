### Added

- Control now sends `waypoint_relay: true` on a node's network entry only where the node is a waypoint of a delivered custom path in that region, so custom paths work in managed deployments. Other networks and nodes are sent no value.
- `waypoint_relay` delivery pairs with kernel 0.4.0, which enables `mesh_paths` by default, and ships with the matching Control and Agent release; with an older Control or Agent, a managed node used as a waypoint of a custom path does not relay and the path falls back.
