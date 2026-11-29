### Changed

- Creating a mesh region, enabling it, changing its range, adding a boundary
  node and moving a node to another region (also by approving a region change)
  answer `409 mesh_route_prefixes_exceeded` when a node would carry more than
  256 route prefixes in a network, instead of leaving the node's mesh
  configuration held when it is built.

### Fixed

- The list of nodes held for carrying too many route prefixes now counts host
  groups as the built configuration does: a node that has not reported an
  instance id is not shown as held for its host groups.
