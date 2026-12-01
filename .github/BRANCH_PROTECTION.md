# Branch Protection: `main` And Release Branch Rulesets

`main` is the integration branch of `AnixOps/anix-control` and the default
branch. The only other long-lived branches are the maintenance branches
`release/vX.Y` ([`docs/RELEASING.md`](../docs/RELEASING.md#release-branches)).
Both are protected by repository rulesets (Settings -> Rules -> Rulesets), not
by classic branch protection rules. This file documents the intended
configuration so that it can be reviewed and restored; the rulesets in GitHub
are the enforcing copy.

## Target

- Enforcement: active
- Target branches: `~DEFAULT_BRANCH` (`main`), so a later rename of the
  default branch keeps the ruleset in force
- Release branches have their own ruleset
  ([Release Branches](#release-branches-release)). Do not recreate
  `production` or `master`.

## Rules

| Rule | Setting |
|------|---------|
| Require a pull request before merging | on |
| Required approvals | 0 |
| Dismiss stale approvals / require Code Owner review | off (`CODEOWNERS` only requests review) |
| Allowed merge method | squash |
| Require status checks to pass | on |
| Require merge queue | on (squash; checks are required on both the PR and the queue) |
| Block force pushes | on |
| Restrict deletions | on |

## Required Status Checks

One job name from `.github/workflows/ci.yml` must match exactly:

- `CI summary`: reports on `pull_request` and `merge_group` runs and fails when
  any job it needs (every test and check job, such as Go Quality Gates, Go
  Lint Gate, Backend Tests, Frontend Build, Documentation Sync Check, Release
  Workflow Policy Check, Frontend Visual Regression) failed or was cancelled.
  Skipped jobs count as passed, so a PR runs the fast lane and the merge
  queue the full lane.

Merge queue: merge with "Merge when ready" (or auto-merge); GitHub then builds
the temporary merge commit and `ci.yml` runs the full lane on it
(`merge_group`, `checks_requested`). A push to `main` does not run `ci.yml`
again; the nightly schedule runs the full lane on `main`. `edge-image.yml`
publishes the `:edge` image on each push to `main`.

Deliberately not required:

- `Go Security Scans` is a `CI summary` input, but `govulncheck` reads a
  vulnerability database that changes daily, so triage a new advisory quickly:
  it blocks the queue while it fails.
- The race detector runs only in the nightly and manual runs.

If `CI summary` is renamed in `ci.yml`, update the ruleset and this file in
the same PR.

## Bypass

- Repository administrators are on the bypass list with mode "pull requests
  only": they may merge a PR whose checks are pending or failing, but they
  cannot push directly to `main`.
- Nobody pushes directly to `main` or a release branch, including release
  preparation. Release tags (`v*`) are created on commits that already landed through a PR, on
  `main` or on a release branch.

## Release Branches (`release/**`)

A second ruleset, "release branches", protects every `release/vX.Y` branch
with the same rules as `main`:

- Enforcement: active
- Target branches: include `refs/heads/release/**`
- Rules: require a pull request (0 approvals, squash), require the same
  status checks as `main` (the list above), block force pushes, restrict
  deletions
- Bypass: repository administrators, mode "pull requests only"

`ci.yml` runs on pull requests to and pushes on `release/**`, so `CI summary`
reports there as on `main`. Enable the merge queue on that ruleset too, or the
pushes on `release/**` remain the only full-lane evidence. A release branch is cut only with the
owner's approval. Create the branch before the ruleset, or set "Do not enforce
on create" on its status check rule, so that the first push is not refused for
missing checks.

## Contributor Workflow

1. Branch from the latest `main` (or from `release/vX.Y` for a change to a
   maintenance line).
2. Open a PR against that branch; include the documentation update required
   by `config/scripts/check_docs_updated.sh` in the same PR.
3. Wait for the fast lane, then use "Merge when ready" (or auto-merge): the
   PR enters the merge queue, which runs the full lane and squash-merges.
