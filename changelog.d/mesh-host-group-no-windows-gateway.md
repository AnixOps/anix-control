### Changed

- Mesh: a Windows node can no longer be chosen as a host group gateway or backup gateway, because it cannot carry the group's range and yields it. Creating or changing a host group with such a node is refused with 400 `mesh_host_group_gateway_windows`; a node whose platform is unknown is still allowed. A stored host group whose gateway or backup gateway runs Windows shows the warning `gateway_windows` and is not changed. The gateway and backup gateway pickers disable Windows nodes.
