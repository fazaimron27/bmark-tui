# Releasing `bmark-tui`

Releases are published from tags on `main` by
`.github/workflows/release.yml` using GoReleaser. Published tags are immutable:
never move or delete a published tag. If a release is broken, fix it on `main`
and cut a new patch release.

## Release gates

Before a tag can publish:

- Release lint gates match CI: `gofmt`, `go vet ./...`, `golangci-lint`,
  `go mod tidy` verification, and `govulncheck`.
- The release test job runs `go vet ./...`, `go test -count=1 ./...`, race
  tests on Linux, and the binary smoke test on Linux, macOS, and Windows.
- The release job verifies that the tagged commit is an ancestor of
  `origin/main`.
- Only the release job receives `contents: write`, `id-token: write`, and
  `attestations: write`; the lint, test, govulncheck, and snapshot jobs are
  read-only.
- Third-party actions are pinned to commit SHAs. Dependabot updates Go modules
  and action pins weekly.
- Tags must point to a commit on `main` that passes the full CI matrix.

## Before tagging

1. Ensure `main` is green in CI (including `govulncheck`, smoke tests, and the
   Linux/macOS/Windows matrix).
2. Run the local preflight:

   ```bash
   make lint
   make test
   make test-race
   make smoke
   make release-snapshot
   ```

   The snapshot target checks that the Linux amd64 binary is static and
   exercises basic add/get commands against a temporary database.
3. Confirm compatibility invariants are unchanged: SQLite schema/migrations,
   JSON export/import formats, Turso/Hrana protocol and merge semantics, and
   the encryption envelope/key derivation (`bmark.turso.sync/v1` salt).
4. Move the `CHANGELOG.md` entries from `[Unreleased]` into a new
   `## [vX.Y.Z] — YYYY-MM-DD` section, then commit:

   ```bash
   git add CHANGELOG.md
   git commit -m "chore(release): prepare vX.Y.Z"
   ```

5. Verify the commit is on `main` and CI passes.

## Tag and publish

Create an annotated (and signed if available) tag on the release commit and
push the branch first, then the tag:

```bash
git tag -a vX.Y.Z -m "vX.Y.Z"
git push origin main
git push origin vX.Y.Z
```

Pushing the tag triggers the release workflow. Do not re-tag or force-push a
published tag; cut `vX.Y.(Z+1)` instead.

## Snapshot builds

Run the **Release** workflow manually (`workflow_dispatch`) to build and upload
a `bmark-tui-snapshot` artifact without creating a GitHub release. Snapshot
runs use read-only permissions and do not need release secrets.

## After publishing

1. Confirm the release workflow's test and GoReleaser jobs passed and the
   GitHub release contains Linux/macOS/Windows amd64/arm64 archives plus
   `checksums.txt`.
2. Download an archive and verify its SHA-256 digest and provenance:

   ```bash
   sha256sum -c checksums.txt --ignore-missing
   gh attestation verify <archive> --repo fazaimron27/bmark-tui
   ```

3. Smoke-test the released binary (`--version`, `help`, and
   `upgrade --check`) and confirm the release notes match `CHANGELOG.md`.
4. Announce the release and leave the previous release available for rollback.
