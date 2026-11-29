### Added

- Mesh: the host groups page shows which node advertises each group now (the gateway, the backup gateway or none), and notes when the gateway withholds the range because its host cannot carry it. It reads the `hostGroups` of the status each node reports; a node without it shows nothing extra.
- Mesh: alert labels for `subnets_left_out`, `advertise_withdrawn`, `ipv6_forwarding_off`, `subnet_router_lock_held` and `reverse_zones_truncated`.
