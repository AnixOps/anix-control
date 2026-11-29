### Added

- Mesh: a managed network now carries `region_info` (the region's code, the directory of enabled regions with their subnets, and the virtual addresses of the region's border nodes) for a device or node whose kernel lists `mesh_region_info`. It is display information only; without the capability the key is absent, and legacy networks never have it.
