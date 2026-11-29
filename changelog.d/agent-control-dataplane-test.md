### Fixed

- TestAgentControlServerAdvertisesTheDataPlane and the other Agent Control tests that read the manager right after the HelloAck no longer fail at random: they now wait for the session, which the server registers just after the ack by design (test-only fix, no product change).
