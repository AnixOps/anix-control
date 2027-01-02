### Added

- Native mesh protocol (dev-channel feature `mesh-native`): device routes under
  `/api/v5/mesh/device/native/{network}` for enrollment parameters and
  requests, the certificate, consent withdrawal and the network graph (head,
  manifest and pages with `ETag`), and the `AnixOps-Mesh-Native-Graph` header
  on configuration reads. A node waiting for approval gets no parameters or
  certificate.
