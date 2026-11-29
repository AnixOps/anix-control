### Fixed

- Agent Control now registers a session before it sends the HelloAck, so an Agent that received its ack is already reachable for operations (this also stops TestAgentControlServerAdvertisesTheDataPlane from failing at random); this is a product fix.
