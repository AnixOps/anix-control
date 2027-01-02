### Added

- Native mesh protocol (dev-channel feature `mesh-native`, off for every
  network by default): administrator-only switch per region under
  `/api/v4/kernel/mesh/regions/{id}/native` (`prepare`, `activate`, `cancel`,
  `disable`, and `members/{ref}/suspend|resume|reset`). The status lists the
  members that are not ready or long offline, features the native protocol
  does not support yet and port conflicts; a network cannot become active
  while that check fails, and switching it off returns it to the
  compatibility protocol. Changes are written to the operation log.
