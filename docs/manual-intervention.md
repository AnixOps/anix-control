# Manual Intervention Register

Date: 2026-07-10

The project can continue automated code, test, and CI hardening without asking for routine confirmation. The items below still require operator or owner action because they involve credentials, money, infrastructure, legal exposure, or destructive production changes.

## Credentials And Secrets

Manual action required:

- Production JWT secret.
- Admin bootstrap password policy.
- Node API keys and rotation policy.
- gRPC API token and TLS materials.
- Payment gateway credentials.
- Telegram bot token or notification credentials.
- Docker registry credentials.
- SSH keys and Ansible inventory secrets.

Rules:

- Do not commit real secrets.
- Use environment variables, secret stores, or deployment-specific config files.
- Rotate any credential that was ever pasted into logs, chat, CI output, or a public repository.

Shadowsocks 2022 legacy keys:

- Nodes still accept every user's legacy Shadowsocks 2022 key (derived from
  the UUID) next to the stored random one. Refusing legacy keys breaks
  clients that have not pulled a new subscription; decide it separately,
  after the users have moved.
- Server keys are still derived from the node's creation time. A relay child
  node runs no Agent and derives its parent's key, while a protocol has no
  link to the parent protocol it relays, so random server keys need one key
  per node that the parent and its children share (and a client migration).

## Database And Migrations

Manual action required:

- Confirm the production database driver and location.
- Take a backup before schema changes.
- Approve SQLite-to-PostgreSQL migration on production data.
- Approve rollback windows and maintenance windows.
- Confirm retention policy for traffic logs and audit logs.

Database backups taken before migration 0061 (mesh network key sealing) hold network keys in plaintext. Operators must destroy or encrypt them according to the backup policy (a backup also carries its own `root.key`, so sealing alone does not protect a backup bundle). This includes the pre-migration backup written automatically at the upgrade, and every earlier daily and manual backup. Affected tables and columns:

- `v5_mesh_region.secret`: the plaintext network key of each region (the column is emptied by 0061).
- `v4_kernel_node_desired_config.config_json`: the `mesh.networks[].secret` of each stored desired configuration (region keys and legacy network keys).
- `v4_kernel_node_config_status.reported_hash` and `applied_hash`: before migration 0062 these held the SHA-256 of such a document, from which a weak legacy network key can be guessed offline.
- `v5_mesh_legacy_network.secret_sealed`: sealed under the root key, so only as strong as the protection of the `root.key` in the same backup.

Migration 0062 (sealing with version and root key in the additional data, hash MACs) needs the root key whenever a sealed mesh key or a reported configuration hash exists: without `root.key` (data_dir) or `module_runtime.ca_kek` the upgrade stops and changes nothing. 0062 cannot be rolled back: an earlier release cannot open the new sealed values, holds every mesh node and pushes their configuration again.

`v5_mesh_native_ca_key.private_sealed` (migration 0072, native mesh CA private keys) is likewise only as strong as the protection of the `root.key` in the same backup: whoever holds both can sign certificates and network graphs for the network. Deleting a region removes its CA keys from the database, not from earlier backups.

Restoring a backup also sets back the counters of the native mesh protocol (graph version, node ids, certificate generations), while members refuse a graph whose version is not above the one they hold, and a node id given out after the backup could go to another member. `anix-control backup restore` marks the data directory, and the next server start advances all three and signs every member's certificate again; members fetch it by themselves. Only a member that changed its keys after the backup must have its native identity reset. After a database restored any other way (for example with `pg_restore` alone), create the empty file `mesh-native.restored` in the data directory before starting Control. Revocations and suspensions written after the backup are lost in either case: repeat them.

Region keys can be rotated (`rotate-secret`). Legacy network keys cannot be rotated by the panel alone; control access to the old backups.

Required evidence before production migration:

- Migration dry run on a copy of production data.
- Rollback procedure.
- Application version that understands both old and new schema where needed.
- Health checks after migration.

## Domain, TLS, And Reverse Proxy

Manual action required:

- Confirm production domain names.
- Configure TLS certificates.
- Configure trusted proxies: list every reverse proxy that is not on the
  Control host in `server.trusted_proxies`, keeping loopback; forwarding
  headers from any other peer are ignored (`docs/DEPLOYMENT.md` section 6.1).
- Configure Nginx/Caddy to set (overwrite) `X-Forwarded-Proto`,
  `X-Forwarded-Host` and `X-Forwarded-For`, and the WebSocket upgrade.
- Confirm HSTS and redirect policy.

## Payment And Legal/Compliance

Manual action required:

- Enable or disable payment providers.
- Confirm callback URLs and signatures.
- Confirm refund, invoice, tax, and compliance requirements.
- Confirm acceptable use policy for proxy and forwarding features.
- Confirm whether forwarding products can be sold automatically.

## Production Deployment

Manual action required:

- Choose deployment method: binary, Docker, or orchestration platform.
- Confirm service manager: systemd, Docker Compose, Kubernetes, or another supervisor.
- Confirm database backup and restore location.
- Confirm log retention and monitoring.
- Confirm health check endpoint and alerting.
- Confirm release rollback procedure.

Current state:

- CI can build binaries and Docker images.
- The release workflow intentionally does not deploy to production.
- GitHub Releases include `RELEASE_NOTES.md` generated from `CHANGELOG.md` and `RELEASE_MANIFEST.json` with GitHub Actions run metadata and artifact hashes. The upgrade and deployment runbooks are `docs/UPGRADE.md` and `docs/DEPLOYMENT.md` in the tagged tree; releases carry no runbook or migration dry-run assets.

## High-Risk Operations

Manual approval required before:

- Deleting or rewriting production database records.
- Running destructive migration or rollback commands.
- Rotating production secrets.
- Enabling global MFA enforcement for all users or admins before confirming enrollment and recovery procedures.
- Enabling automatic payments or paid forwarding products.
- Opening new public TCP/UDP forwarding ranges.
- Disabling authentication, rate limiting, or audit logging.
- Replacing production reverse proxy or TLS configuration.

MFA enforcement note:

- Global `enforce_for_all` and `enforce_for_admin` login policies now block JWT issuance for covered accounts that have not enabled MFA.
- Operators must confirm an administrator recovery path and user enrollment communication before enabling the policy in production.

## Release Build Policy

- All release binaries and frontend assets must be produced by GitHub Actions.
- Operators must deploy GitHub Release artifacts after reviewing `RELEASE_NOTES.md`, verifying `SHA256SUMS.txt`, and checking `RELEASE_MANIFEST.json`.
- Do not build release artifacts on the production host or from a local checkout.
- `config/deploy/deploy_panel.sh` performs a local source-tree build and is guarded by `ALLOW_LOCAL_BUILD=1`; use it only for explicitly approved development or emergency operator work, not release builds.
- Legacy local entrypoints `config/scripts/deploy.sh` and `config/scripts/pre-deploy.sh` are also guarded by `ALLOW_LOCAL_BUILD=1`; they are not approved release build paths.
- CI enforces the local deployment build guard with `config/deploy/check_release_build_policy.sh`.

Root-only cleanup for old local build outputs:

```bash
cd /path/to/anix-control
bash config/deploy/clean_local_build_artifacts.sh --dry-run
bash config/deploy/clean_local_build_artifacts.sh
# Optional: remove ignored local deploy archive leftovers after reviewing dry-run.
bash config/deploy/clean_local_build_artifacts.sh --dry-run --include-deploy-backups
bash config/deploy/clean_local_build_artifacts.sh --include-deploy-backups
# If the script reports root-owned artifacts, run the exact sudo command it prints.
```

The deploy-backup cleanup mode removes stale archive leftovers in the checkout
only. It keeps database backups, config, certificates, and `web/node_modules`.

## ANX client downloads (2026-11-14)

The ANX edition of AnixOps Net is downloaded from Control
(docs/reference/client-downloads.md). On the production Control:

- [ ] Set `agent_install.artifact_dir` (already set where Control hosts
  anx-node releases).
- [ ] Let the reverse proxy accept large uploads on
  `/api/v4/kernel/client-releases` (nginx `client_max_body_size 600m;`).
- [ ] Create an admin API token (`admin` scope) of a super administrator and
  store it, with the Control address, in the anx repository Environment the
  client release workflows use, so they can upload releases.
