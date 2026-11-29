### Fixed

- Mesh: a device without an Agent that reads its configuration (or enrolls) while its region's network key cannot be unsealed now gets `503` with the error code `mesh_config_held`, instead of a configuration with an empty `networks` list, which a device reads as "stop this network". The answer holds no network and no key. The device keeps the configuration it has and reads again later; `401` is never used for this case.
- Mesh: the Agent feature `mesh_hold` is listed as an Agent-only name, so a bridge node that reports it is no longer flagged as `bridge_unsupported`.
