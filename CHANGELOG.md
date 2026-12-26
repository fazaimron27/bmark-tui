# Changelog

All notable changes to `bmark-tui` are documented here.

## [Unreleased]

### Fixed

- Bookmark aliases are canonical: live/tombstone duplicate rows for the same
  alias are consolidated across create, update, delete, and sync upsert, and
  renaming onto a tombstoned alias no longer leaves duplicate rows. Tag
  filtering and view counts use the same tag-splitting semantics as listing.
- Sync normalizes pulled tags and normalizes both sides of the merge, so
  legacy or remote tag formats do not propagate unnormalized or cause merge
  inconsistency.
- Turso HTTP requests never follow redirects, so the `Authorization` bearer
  token is not forwarded to a redirected host or across an HTTPS-to-HTTP
  downgrade; oversized response bodies are reported as remote errors instead
  of transport failures.
- Remote schema bootstrap propagates real `ALTER TABLE` failures, tolerates
  concurrent duplicate-column errors, verifies every column after
  backfilling, and adds a non-partial unique `short_alias` index when the
  table has no primary key or unique constraint. Malformed Hrana column
  metadata is rejected instead of silently shifting column/value mappings.
- Push upserts run in one explicit transaction (BEGIN/COMMIT/ROLLBACK), so a
  mid-pipeline failure rolls back instead of leaving partial remote writes.
- Purge deletes local tombstones before remote ones so an interrupted purge
  cannot resurrect deleted bookmarks on the next sync.
- A partial Turso configuration (only `TURSO_DATABASE_URL` or only
  `TURSO_AUTH_TOKEN` set) is reported as incomplete configuration instead of
  being treated as fully unconfigured.
- Shell completion asks the binary for saved aliases through a read-only
  helper instead of running `bmark-tui list`, so completing has no database
  side effects. Global `--db`/`--version` flags are only consumed before the
  command, so values such as `add x url --tags --db` or
  `edit x --rename --version` reach the command. The CLI `backup` command
  honors the configured backup directory.
- The TUI keeps the form open while a save is in flight so the result is
  surfaced instead of hiding a commit that may still happen; filter-input
  `Esc` restores the previous value for both search and prefix filters.
- Clipboard copy falls back to the next installed Linux tool when one fails
  at runtime, and distinguishes parent cancellation/deadline from clipboard
  tool timeouts. Browser launchers run in their own process group and are
  terminated as a tree on cancellation, with temp-output cleanup after
  detached launchers exit.
- Backups are created atomically with `O_EXCL` and never overwrite existing
  files; import validates `format_version` as JSON integer `1`. Stale
  `.old.<nano>` files from earlier Windows upgrades are cleaned up on later
  upgrades.
- Concurrent SQLite openers retry `SQLITE_BUSY` during migration.

### Changed

- CI dropped an unused coverage profile and a duplicate TUI race job. Release
  gates now match CI: `gofmt`, `go vet`, `golangci-lint`, `go mod tidy`
  verification, and `govulncheck`.

## [v0.3.2] — 2026-12-25

### Fixed

- TUI copy (`y`) no longer leaves the spinner hanging when clipboard helpers
  such as `wl-copy` or `xclip` fork a background owner process. Clipboard
  commands capture output through a temporary file instead of inherited pipes.
- Browser launchers are detached after a short grace period so long-running
  browser processes do not block the TUI, while immediate launcher failures
  are still reported. Windows opening uses `rundll32`, Windows incognito tries
  installed browsers directly, macOS falls back across `open -na` candidates,
  and Linux clipboard selection prefers `wl-copy` only on Wayland.
- Backup files are written atomically with owner-only permissions and no longer
  overwrite each other when multiple backups are taken within the same second.
  The database file, sidecars, and database/backup directories are restricted
  to owner-only permissions.
- Import now validates entries consistently in dry-run mode, cancels cleanly,
  and rejects files larger than 64 MiB.
- Terminal control sequences in aliases, URLs, tags, errors, and other dynamic
  CLI/TUI text are sanitized at display boundaries without changing stored
  data, JSON output, or compatibility formats.
- Concurrent database migrations are serialized and re-check migration state
  inside their transaction instead of racing on schema changes.
- Upgrade checks handle cancellation while waiting for progress, validate
  semantic versions strictly (including leading zeros), and cap decompressed
  archive size. Archive installation uses the target platform rather than the
  host runtime when deciding permissions and replacement behavior.
- Sync no longer prints a duplicate `Failed to sync` line when opening the
  local database fails.

### Security

- Non-loopback plaintext `http://` Turso URLs are rejected; loopback HTTP
  remains available for local test servers.
- Release workflow jobs now use least-privilege permissions, pin third-party
  actions to commit SHAs, verify that release tags point to `main`, and run
  vet, race tests, and binary smoke tests before publishing. CI adds a
  `govulncheck` scan, and Dependabot monitors Go modules and GitHub Actions.

### Changed

- `make build` now writes the local test binary to `./bmark-tui` in the
  repository root instead of `bin/bmark-tui`.
- Added `RELEASING.md` and updated contribution/security documentation for the
  release process, file permissions, and cleartext URL policy.

## [v0.3.1] — 2026-12-24

### Fixed

- Reopening the TUI upgrade modal after a successful in-place upgrade now
  checks against the version just installed and shows a restart reminder
  instead of offering the same update again.
- Release builds now display a `v`-prefixed version (for example `v0.3.0`) in
  `--version` and the TUI header.
- `upgrade --check` reports when the running version is newer than the latest
  published release instead of saying it is up to date.
- Update downloads reject non-regular zip entries, use a shorter timeout for
  GitHub API requests than for archive downloads, and use a unique backup name
  when replacing a running Windows executable.

### Changed

- CI now also runs on release tag pushes. The release workflow runs tests on
  Linux, macOS, and Windows before publishing and attests the release
  artifacts.

## [v0.3.0] — 2026-12-24

### Added

- `bmark-tui upgrade [--check]` and a TUI upgrade modal (`u` on the bookmark
  list or details) that checks the latest published GitHub release, compares
  semantic versions without downgrading, and on explicit confirmation
  downloads the platform archive, verifies its SHA-256 digest against
  `checksums.txt`, and atomically replaces the running binary. Read-only or
  package-managed installs fail with a clear message, and development builds
  are reported but not auto-upgraded. No storage, sync, encryption, or JSON
  format changes.

## [v0.2.0] — 2026-12-24

### Added

- TUI Views sidebar on terminals at least 100 columns wide with `All`,
  `Untagged`, and one view per tag. Selecting a view filters the bookmark list
  without changing storage, sync, encryption, or Elixir data compatibility;
  bookmarks with multiple tags appear in each matching tag view. Narrower
  terminals keep the `f` Views picker overlay, now including `Untagged`.

## [v0.1.1] — 2026-12-24

### Fixed

- `go install` builds now report the module version from Go build info instead
  of falling back to `dev` when ldflags metadata is absent; unavailable commit
  and build date fields are omitted.

## [v0.1.0] — 2026-12-24 (Go port)

Initial complete Go port of the Elixir `bmark` bookmark manager, packaged as
`bmark-tui` with an interactive terminal UI. It preserves data-format
compatibility (SQLite schema/migrations, JSON formats, Turso sync protocol,
and client-side encryption) while using its own command name, default paths,
and environment variables so it can coexist with the Elixir version.

### Added

- Full CLI surface: `add`, `edit`, `get`, `open` (normal/incognito/search),
  `rm` (soft/force), `list` (prefix/tag/search/top/sort/json), `tags`,
  `export`, `import` (skip/upsert/dry-run), `backup`, `sync` (dry-run),
  `purge` (dry-run), `help`, `completion fish`, and `tui`.
- Global `--db <path>` and `--version` flags; default DB path is
  `~/.config/bmark-tui/database.sqlite3` on every OS, separate from Elixir
  `bmark`; `BMARK_TUI_DB_PATH` overrides it.
- `.env` / `.env.local` loading with precedence `.env` < `.env.local` <
  process environment.
- SQLite storage using Ecto-compatible schema and migrations
  (`20260423000000`, `20260710000000`), including tombstones and alias
  resurrection.
- Turso HTTP/Hrana client, deterministic LWW sync plan, dry-run read-only
  schema inspection, legacy cleartext re-encryption, and remote/local tombstone
  purge.
- Optional AES-256-GCM field encryption (`bm1:` envelopes) with Argon2id key
  derivation compatible with the Elixir implementation (including the original
  `bmark.turso.sync/v1` salt so existing encrypted remotes still work).
- Timestamped backups use the `bmark-tui-backup-YYYYMMDD-HHMMSS.json` filename
  prefix.
- Bubble Tea v2 / Bubbles v2 / Lip Gloss v2 TUI: list, detail, debounced
  search, prefix/tag filters, sort cycle, add/edit forms, delete confirmation,
  open/copy, sync/purge modals with streaming progress and cancellation,
  backup/export modals, import preview/confirm wizard, help overlay, and
  `NO_COLOR` support.
- Shared `internal/errtext` user-facing messages used by both CLI and TUI.
- Compatibility fixtures under `testdata/compat/` for crypto, Hrana
  request/response, sync plan, Elixir databases, backup export/import, plus
  reverse-interop generator/verifier scripts for the Elixir oracle.
- Binary smoke test (`go test -tags=smoke ./test/smoke`), CI matrix
  (Linux/macOS/Windows), race/lint checks, cross-compilation matrix,
  GoReleaser configuration, and release workflow producing static binaries
  and `checksums.txt`.
- Documentation for installation, CLI/TUI reference, sync/encryption,
  backup/import/export, compatibility/migration, troubleshooting, and
  development.

### Intentional fixes and deviations from Elixir

- Binary and command are named `bmark-tui`; usage/help/restore hints use
  `bmark-tui`. Default database path is `~/.config/bmark-tui/database.sqlite3`,
  env vars are `BMARK_TUI_DB_PATH` and `BMARK_TUI_SYNC_KEY`, and backups use the
  `bmark-tui-backup-` prefix. Old Elixir defaults are not read automatically;
  existing data remains usable via `--db`, a copied database, or import.
- Fish completion emits only the direct `bmark-tui` command surface (no legacy
  `mix bmark` block).
- Added `tui` command, bare `bmark-tui` TUI launch on TTY (help + exit 1 on
  non-TTY), `--db`, and `--version`.
- `sync --dry-run` and `purge --dry-run` use read-only remote schema
  inspection and perform no remote or local writes.
- Legacy cleartext remote rows are re-encrypted on sync when a key is
  configured.
- `get --json --copy` writes the copy confirmation/error to stderr so stdout
  stays valid JSON.
- Restore hints shell-quote arguments per platform (`platform.QuoteArg`).
- LIKE wildcards (`%`, `_`, `\`) are escaped in prefix/search/tag filters.
- Non-map import entries and malformed entries are counted as failed without
  panics; invalid/unparseable sync plan values return clean errors.
- Table/UI widths use terminal cell width (`go-runewidth`) for CJK/emoji
  rather than code-point slicing.
- TUI-specific decisions: edit form allows clearing tags by submitting an empty
  tags field (CLI still rejects `--tags ""`); mouse is disabled by default;
  `--top` is CLI-only; `/` uses list-filter substring semantics rather than
  `open --search` ranking; export overwrites without an extra prompt; backup
  defaults to `backups`; config errors are shown without secrets and block
  sync/purge runs until resolved; browser-open success is kept with a warning
  if visit-count increment fails.
- Remote purge happens before local purge; remote failure leaves local
  tombstones intact. Sync pushes before pulling; pull failure rolls back the
  local transaction and a rerun converges.

### Compatibility notes

- SQLite schema, migrations, timestamp format (`YYYY-MM-DDTHH:MM:SS`, naive
  UTC), link JSON, export/backup JSON (`format_version: 1`), Hrana wire
  requests, sync plan semantics, and encryption envelopes/derivation match the
  pinned Elixir reference commit
  `01b1e928119ddba5ea57aeb811b3cfac172b06b4`.
- Do not run the Elixir and Go writers concurrently against the same database
  file. Stop one before switching.
- Neither implementation supports changing the remote passphrase in place;
  the remote is unreadable without the original passphrase. Use
  `BMARK_TUI_SYNC_KEY` for `bmark-tui` and `BMARK_SYNC_KEY` for Elixir `bmark`
  with the same value when sharing an encrypted remote.

### Known limitations

- Mouse support is intentionally disabled in v0.1.0.
- `bmark-tui tui` requires an interactive terminal and at least 50×10 cells.
- Shell completion is fish-only.
- Full manual terminal smoke matrix (macOS/Windows terminals, tmux) and live
  remote/Elixir-peer cutover validation are deferred to release hardware and
  recorded in the release checklist.
- macOS release binaries are not code-signed/notarized; users may need
  `xattr -d com.apple.quarantine ./bmark-tui` after downloading.
- TUI key remapping/config file and additional package manager channels are
  future work.
