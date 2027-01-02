### Fixed

- An Agent's control stream is registered before its HelloAck is sent. A
  dispatch or cancellation arriving right after an Agent connected no longer
  fails with "agent node is not connected".
