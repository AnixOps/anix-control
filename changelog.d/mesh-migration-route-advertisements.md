### Changed
- Reserve migration route advertisements for mesh migration forwarding and keep independent boundary and LAN routes in ordinary mesh configuration. After the upgrade, ordinary configuration no longer carries the routes between legacy and region networks; they come only from forwarding grants, which stay off until `mesh.legacy_forwarding` is enabled.
