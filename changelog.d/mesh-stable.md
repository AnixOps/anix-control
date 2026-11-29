### Changed

- Mesh: the intranet mesh runs in release builds; feature `mesh` is now
  stable, so the mesh routes no longer answer `feature_disabled` and the Agent
  negotiation offers `mesh.v1` in releases. The four default regions stay
  disabled until an administrator enables them. A node receives a mesh
  configuration only as a member of an enabled region (or while it waits for
  its region), and a legacy network is delivered only to the bridge nodes and
  delivery members registered for it, so nothing changes on a node until a
  region is enabled or a legacy network is registered.
