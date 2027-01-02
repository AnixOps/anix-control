### Changed

- Native mesh protocol (dev-channel feature `mesh-native`): removing, moving,
  deleting or retiring a node or device, revoking a device's token and
  enrolling a device again now write the certificate revocation in the same
  transaction and publish the network graph at once instead of on the next
  worker run. Nothing is issued in a disabled region.
