### Security

- Frontend dependencies are upgraded to fix npm audit findings. `vue-i18n` is
  raised to `^11.4.25`, with `@intlify/core-base`, `@intlify/shared`,
  `@intlify/message-compiler` and `@intlify/devtools-types` at 11.4.25
  (GHSA-9qc3-h48f-7h96, GHSA-786j-gfwp-vhm5). Development tooling is updated:
  `cross-spawn` (GHSA-ghv9-86vm-4v8m, GHSA-m6qr-m48x-3xhh, GHSA-w3gc-668g-rf8f),
  `ws` (GHSA-37g9-w4hg-h9qr), `eslint` and `@eslint/config-array`
  (`minimatch` GHSA-g3hv-75wg-m249, GHSA-c859-jr93-m5j4), and `glob` and
  `editorconfig` under `js-beautify` through package overrides (GHSA-3g3m-2fjr-6pw4,
  GHSA-c6wh-w8c3-cv3g). The two expiring audit waivers are removed.
