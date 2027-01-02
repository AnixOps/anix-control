### Added

- Development builds deliver the native mesh protocol to Agents and devices:
  the network section `native` in their configurations, the new
  `AgentMeshNative` gRPC service (`mesh-native.v1`) with new-graph notices,
  and an immediate configuration push when a network is switched. While a
  network is active, a member that cannot run the protocol keeps its last
  configuration (`mesh_config_held`) and none may join.
