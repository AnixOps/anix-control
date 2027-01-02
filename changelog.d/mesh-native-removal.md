### Changed

- Native mesh protocol (dev-channel feature `mesh-native`): removing, moving,
  deleting or retiring a node or device, revoking a device's token, enrolling
  a device again and taking a confirmed subnet away from a full node now write
  the certificate revocation in the same transaction and publish the network
  graph at once instead of on the next worker run. A suspended member also
  leaves `native_keys`. Members of a disabled region get no parameters and no
  certificate on request.
