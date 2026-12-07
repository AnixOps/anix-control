### Added
- Label the mesh refusal statuses reported by kernel 0.4.1 (`GET /v1/mesh`): `unencrypted_refused` and the new `handshake_refused` name the peer's underlay address, and `secret_mismatch` and `security_mismatch` now show it too; the label falls back to a no-address form when the kernel sends none. The panel only shows these statuses and offers no action to relax encryption.
