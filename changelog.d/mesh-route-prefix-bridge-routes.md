### Changed

- Mesh: the limit of 256 route prefixes per node in one network now also counts the routes of the node's external network bridge (`external_bridge.routes`, home network only), as the kernel does. The build of the node's configuration holds it, the save of a bridge (create or update) and of every other change checks it and answers 409 `mesh_route_prefixes_exceeded` (the message lists the advertised ranges, the external bridge routes and the host groups), and the list of held nodes counts the same way.
