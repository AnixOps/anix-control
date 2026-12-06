### Changed
- Document that migrations 0068, 0069 and 0070 cannot be undone in place: roll back by restoring the pre-upgrade backup and starting the previous release, which loses data written after the upgrade.
