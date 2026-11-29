### Added

- Mesh: a managed network now carries `region_info` (the region's code, the directory of enabled regions with their subnets, and the virtual addresses of the region's border nodes) for a device whose kernel lists `mesh_region_info`, and always for Agent nodes (the Agent passes it on only to a kernel that lists the capability). It is display information only; a device without the capability gets no key, and legacy networks never have it.
