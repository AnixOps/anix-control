### Added
- Add the operator key `mesh.legacy_forwarding` (default `false`, read at start). Only when it is enabled does Control negotiate mesh migration forwarding support on the current authenticated Agent stream, which must also support configuration, mesh and package reports. With it off, the capability is not answered and no grant is sent.
