### Security

- Frontend dependencies are upgraded to fix npm audit findings. `vue-i18n` is
  raised to `^11.4.25`, with `@intlify/core-base`, `@intlify/shared`,
  `@intlify/message-compiler` and `@intlify/devtools-types` at 11.4.25
  (vue-i18n advisories GHSA-9qc3-h48f-7h96 and the escapeParameter sanitizer
  advisory). Development tooling is updated: `cross-spawn` 7.1.2, `ws` 8.23.1
  (GHSA-37g9-w4hg-h9qr), `eslint` 10.16.0 and `@eslint/config-array` 0.23.7
  (`minimatch` 11), and `glob` 15 and `editorconfig` 4 under `js-beautify`
  through package overrides. The two expiring audit waivers are removed.
