### Added

- Mesh: a host group is warned (`gateway_instance_shared`) when another
  node of its gateway's region reports the instance id of the gateway or
  the standby gateway, since the group names its gateways by instance id.
  Nodes of other regions are not counted. The configuration delivered to
  the nodes is unchanged.
