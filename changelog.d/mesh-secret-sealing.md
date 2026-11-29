### Security

- Mesh: network keys are sealed in the database. Region keys (new column `secret_sealed`, migration 0061) and legacy network keys use XChaCha20-Poly1305 under keys derived from the root key, stored as `v1:<kek_id>:<base64>` with the row as additional data. The old plaintext `secret` column is cleared and never written again, and the unprefixed AES-GCM values of migration 0059 are re-sealed to the new format.
- Mesh: the stored desired configuration holds a reference to the sealed key instead of the key. The key is opened in memory only when the configuration is pushed, so the document an Agent receives is unchanged. The stored hash covers the reference form; the hash sent and compared is that of the delivered document (the wire hash, computed from the stored row, never stored), which is what the Agent checks and echoes. A document without a reference has the same two hashes. Migration 0061 rewrites existing rows (no plaintext left, hash recomputed, revision raised).
- Mesh: a region whose key does not open is not delivered and is marked `secret_unavailable` (shown in the page). `rootkeycheck` verifies region and legacy keys.

### Added

- `anix-control mesh reseal-secrets --old-root-key <file>` re-seals both key tables and the stored desired configuration after a root key change; the nodes receive one full redelivery.
