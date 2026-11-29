### Added

- Mesh: a node that is in no region reports its platform and features with no networks (Agent #223). The report is accepted and only the platform and features are kept; it is not a member status, makes no member view and writes no warning log. A report with networks from such a node is still refused.
- Mesh: a delivered network held back because its port clashes with a kept local legacy network shows the danger warning "Conflicts with the port of a kept local legacy network" with the port and no takeover hint. A delivered network whose alert has no or an unknown reason shows "Local legacy network not managed (reason unknown)".

### Changed

- Mesh: `legacy_network_unmanaged` on a delivered network is classified by its reason alone and the detail is shown only; the exact-detail matching and the old long form of the kept-network detail are removed. A missing or unknown reason is no longer read as an unreadable configuration. A kept entry is named by its `name`, then by the detail of the reason `kept`.

### Fixed

- Mesh: Linux bridge nodes were reported as unsupported because the Agent feature `mesh_legacy_keep` was read as a kernel capability. Agent-only features are now excluded from the kernel capability checks.
