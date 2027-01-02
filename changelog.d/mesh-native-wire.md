### Added

- Internal groundwork for the native mesh protocol (not reachable from any
  API or setting yet): `internal/meshnative/wire` encodes node certificates
  and the signed network graph byte for byte as the kernel reads them, and
  checks enrollment requests.
