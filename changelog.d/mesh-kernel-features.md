### Changed

- Mesh: the kernel capabilities of a node are read from the `kernel_features` array of its `mesh.status` report when the Agent sends it (Agent #224), apart from the Agent's own `features`. A report without the key is read as before. An empty `kernel_features` means the kernel status was unreadable and is treated as unknown, so it never shows the external bridge as unsupported.
