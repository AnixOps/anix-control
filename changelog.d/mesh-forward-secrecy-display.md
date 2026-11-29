### Added

- Mesh: the node list marks nodes whose network has no forward secrecy, is not encrypted, or has original-implementation peers, and shows the progress of the old network migration (nodes that report both an old and a region network are bridges and are counted on neither side; core spec 15.11.3). Nothing is shown for kernels that do not report these fields.
