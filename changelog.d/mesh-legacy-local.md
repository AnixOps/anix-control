### Added

- Mesh: a node whose Agent keeps the legacy network configured by its local installer (reported as `legacy-local`, `legacy-local-2`, ...) is accepted. The network shows on the node as "Local legacy network kept" with a hint to register it under "Legacy networks"; it is not counted in region statistics, bridge online counts or the node state. A delivered network that reports the local legacy configuration unreadable shows the warning "Local legacy configuration unreadable".

### Changed

- Mesh: the configuration of every mesh node now names the installer's service, process and configuration file in `takeover`, so the Agent stops the installer service when it takes the node over.
