### Fixed

- The forward configuration push test no longer fails at random: it now waits for the snapshot counter, which is bumped just after the send, instead of reading it the instant the snapshot arrives.
