### Fixed

- An Agent that disconnects while Control is still writing an operation to it
  now fails the operation as `NODE_OFFLINE` (retryable, "agent connection
  closed before operation ACK"), as a disconnect after the write does. It
  could be reported as `BACKEND_FAILED` with "send desired operation: ...
  agent session ended".
