### Fixed

- The plugin host tests that check a lifecycle operation or shutdown cancels a
  pending watchdog restart no longer fail on a slow runner: the restart timer
  no longer races the operation; the test fires the pending restart by hand
  after the operation and checks it restarts nothing (test-only fix).
