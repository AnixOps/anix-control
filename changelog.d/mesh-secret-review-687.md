### Fixed

- Mesh: a device enrollment whose region network key cannot be unsealed is answered `503` with the error code `mesh_config_held` and rolls back as a whole: the one-time enrollment credential is not used up, no device or token is written, and the device enrolls again with the same credential while it is valid, once the key opens. `401` is never used for this case, and neither the answer nor the log holds a key.
- Backup: `backup verify` (and the verification of a restore) accepts a snapshot taken before migration 0062 whose mesh network keys are still in the old sealed form (additional data without the version and the key id, or the unprefixed legacy keys of migration 0059) when the bundle's root key opens them in that form. It reports that the snapshot needs migration 0062 instead of failing with "the bundle's root.key and database are not a pair", also when the snapshot has no CA. A key the root key opens in no form still fails.

### Changed

- Migration 0062 is one-way: it seals the mesh network keys in the new form and converts the stored configuration hashes to `h1:` MACs, and a program from before it opens neither (every mesh node would be held, and each node's configuration pushed again every minute). Restore a backup instead of running an older release on a migrated database; see `docs/manual-intervention.md`.
