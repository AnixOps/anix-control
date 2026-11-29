### Added

- The mesh refuses a configuration in which a node would carry more than 256
  route prefixes in one network (its advertised ranges plus the host groups it
  is gateway or backup gateway of), which the kernel would reject as a whole.
  Creating or changing a host group, adding a legacy network bridge, changing a
  legacy network's business subnets and making a node a boundary node answer
  `409 mesh_route_prefixes_exceeded` with the node, the network and the count.

### Fixed

- A node that would still exceed 256 route prefixes when its configuration is
  built (for example after a new region) keeps the configuration it has: the
  mesh configuration is held, nothing is cut, and the member shows
  `route_prefixes_exceeded` and `mesh_config_held`.
