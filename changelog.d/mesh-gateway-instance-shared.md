### Added

- Mesh: a host group is warned (`gateway_instance_shared`) when another
  node of its gateway's region reports the instance id of the gateway or
  the standby gateway, since the group names its gateways by instance id.
  Nodes without a membership in that region are not counted.
