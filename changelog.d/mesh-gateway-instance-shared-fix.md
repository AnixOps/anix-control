### Fixed

- Mesh: a host group whose standby reports the gateway's instance id no longer
  delivers `backup_gateway`; the kernel rejected the region's configuration
  when it equalled the gateway.
- Mesh: the shared instance id warning of a host group also counts the boundary
  nodes of other regions that are members of the gateway's region.

### Changed

- Mesh: the host group list returns `gateway_shared_with` and
  `standby_shared_with`, the nodes that report the same instance id, and the
  standby has its own warning, `standby_instance_shared`. The page names the
  nodes and explains the usual cause.
