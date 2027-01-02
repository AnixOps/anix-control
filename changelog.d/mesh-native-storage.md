### Added

- Storage for the native mesh protocol (migration `0072_mesh_native`, tables
  `v5_mesh_native_*`), not yet used by any page or API and gated behind the
  dev-channel feature `mesh-native`. Each network gets its own listen port from
  11020 up, and deleting a region deletes its native network with its CA keys.
  The network CA private keys are sealed under the root key; `anix-control mesh
  reseal-secrets` seals them again with the mesh network keys, and the start-up
  root key check covers them.
