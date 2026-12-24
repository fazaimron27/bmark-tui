# Changelog

All notable changes to the Go port of `bmark` are documented here.

## [v1.0.0] — Unreleased (Go port)

Initial complete Go port of the Elixir `bmark` bookmark manager with an
interactive terminal UI, preserving CLI output, SQLite schema/migrations, JSON
formats, Turso sync protocol, and client-side encryption compatibility.

### Added

- Full CLI surface: `add`, `edit`, `get`, `open` (normal/incognito/search),
  `rm` (soft/force), `list` (prefix/tag/search/top/sort/json), `tags`,
  `export`, `import` (skip/upsert/dry-run), `backup`, `sync` (dry-run),
  `purge` (dry-run), `help`, `completion fish`, and `tui`.
- Global `--db <path>` and `--version` flags; default DB path remains
  `~/.config/bmark/database.sqlite3` on every OS.
- `.env` / `.env.local` loading with precedence `.env` < `.env.local` <
  process environment.
- SQLite storage using Ecto-compatible schema and migrations
  (`20260423000000`, `20260710000000`), including tombstones and alias
  resurrection.
- Turso HTTP/Hrana client, deterministic LWW sync plan, dry-run read-only
  schema inspection, legacy cleartext re-encryption, and remote/local tombstone
  purge.
- Optional AES-256-GCM field encryption (`bm1:` envelopes) with Argon2id key
  derivation compatible with the Elixir implementation.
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

- Binary is named `bmark`; usage/help/restore hints use `bmark` instead of
  `mix bmark`. Fish completion currently emits both legacy `mix bmark` and
  direct `bmark` blocks during transition.
- Added `tui` command, bare `bmark` TUI launch on TTY (help + exit 1 on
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
  the remote is unreadable without the original `BMARK_SYNC_KEY`.

### Known limitations

- Mouse support is intentionally disabled in v1.
- `bmark tui` requires an interactive terminal and at least 50×10 cells.
- Shell completion is fish-only.
- Full manual terminal smoke matrix (macOS/Windows terminals, tmux) and live
  remote/Elixir-peer cutover validation are deferred to release hardware and
  recorded in the release checklist.
- macOS release binaries are not code-signed/notarized; users may need
  `xattr -d com.apple.quarantine` after downloading.
- TUI key remapping/config file and additional package manager channels are
  future work.
