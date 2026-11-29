### Fixed

- Mesh: a legacy bridge node that does not forward (known non-Linux, or platform unknown) no longer advertises the region ranges in its legacy network item either; the item is still delivered under the usual rule.
- Mesh: when the hold of a node for its local legacy network ends, or its transition port state changes, every member is told to rebuild its configuration, so the peers that point to the node follow its port.
- Mesh: a settings request without `transition_port` or `responder_port` keeps the saved value (0 is still the default).

### Changed

- Mesh: the settings page asks for a second confirmation when the transition port or the responder port changes, because nodes switch ports and their connections are briefly asymmetric.
- Mesh: the member view (`transition_port_conflict`) and the registration of a local legacy network report another known listener on the transition port of the node; the registration is kept.
