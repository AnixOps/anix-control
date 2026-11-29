### Fixed

- Frontend E2E: the axe sweep of the forward route editor (copy and HA scenarios) no longer samples the Save button half way through its enable fade, which reported a flaky `color-contrast` finding. The fixture waits for the preview to finish, the button to be enabled and its transitions to end; CI also prints per-test durations with the `list` reporter.
