### Fixed

- Mesh: the `paths_deleted` count in the `mesh_device_delete` and
  `mesh_member_remove` audit records is now the number of paths the
  deletion itself removed. Before, it was read before the deletion
  transaction.
