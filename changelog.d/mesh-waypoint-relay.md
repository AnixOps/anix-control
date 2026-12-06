### Added

- Control now sends `waypoint_relay: true` on a node's network entry only where the node is a waypoint of a delivered custom path in that region, so custom paths work in managed deployments. Other networks and nodes are sent no value.
