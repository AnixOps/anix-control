### Changed

- Enabling a mesh region also counts the route prefixes of the nodes in it and
  answers `409 mesh_route_prefixes_exceeded` when one of them would carry more
  than 256, instead of leaving its mesh configuration held when it is built.
