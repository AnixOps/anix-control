### Added

- Mesh: a local device name whose address lies inside the external
  routes of another bridge node lists those nodes (`bridged_by`), shown
  as 「经 … 桥接」 in the name list, since the traffic goes through their
  bridge. The device name form says to pick the bridge node as the
  gateway of an external network device. The design document lists every
  name source.
- Mesh: `bridged_by` lists only the bridge nodes of the gateway's own
  region, since a bridge advertises its routes only in its home region.
