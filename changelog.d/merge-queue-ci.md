### Changed

- CI runs through the GitHub merge queue. Pull requests run the fast lane, the
  merge queue runs the full lane once per batch, and a push to `main` no
  longer re-runs CI. The single required check is now "CI summary". The
  `:edge` image is published by `edge-image.yml`, and dev builds take the
  `main` head whose "CI summary" check succeeded.
