### Security

- Control, the SDK and the identity module build with Go 1.26.12 (standard
  library fixes in `net/http` and `mime/multipart`), `golang.org/x/net`
  v0.64.0 and `github.com/go-openapi/swag/yamlutils` v0.27.1.
- The web frontend ships axios 1.22.0. The development tools move to fixed
  releases of `domutils` (through `htmlparser2` 12.0.0 under `postcss-html`),
  `parse5`, `postcss-selector-parser` and `semver`.
