### Fixed

- The Agent installer checks the host's identity as the Agent's user. Run as root, the check reported the identity as invalid, so running the same install command again without a token failed with "this host's Agent has no valid identity: a token (-t) is required".
