# bmark-tui

`bmark` is a local bookmark and shortlink manager with an interactive terminal
UI (TUI). It is a Go port of [bmark](https://github.com/fazaimron27/bmark) that
preserves the existing CLI behavior, SQLite schema/migrations, JSON formats,
Turso sync protocol, and client-side encryption format, so existing databases
and encrypted remotes remain compatible.

Built with [Bubble Tea v2](https://github.com/charmbracelet/bubbletea),
[Bubbles v2](https://github.com/charmbracelet/bubbles), and
[Lip Gloss v2](https://github.com/charmbracelet/lipgloss).

## Features

- Local SQLite storage with Ecto-compatible schema and migrations
- Full CLI: add, edit, get, open (normal/incognito/search), rm (soft/force),
  list (filter/search/sort/top/json), tags, export, import, backup, sync,
  purge, completion, tui
- Interactive TUI: browse, search, filter, sort, detail view, add/edit/delete,
  open/copy, sync/purge with streaming progress and cancellation, backup/export,
  and an import preview/confirm wizard
- Turso remote sync with dry-run, deterministic LWW merge plan, and optional
  AES-256-GCM field encryption (`bm1:` envelope, Argon2id-derived key)
- Single static binary (`CGO_ENABLED=0`); no Mix/Elixir runtime required
- Cross-platform release archives for Linux, macOS, and Windows on amd64/arm64

## Installation

### Prebuilt binaries (GitHub Releases)

Download the archive matching your OS/architecture from the repository's
GitHub Releases page:

- `bmark_<version>_Linux_x86_64.tar.gz` / `bmark_<version>_Linux_arm64.tar.gz`
- `bmark_<version>_Darwin_x86_64.tar.gz` / `bmark_<version>_Darwin_arm64.tar.gz`
- `bmark_<version>_Windows_x86_64.zip` / `bmark_<version>_Windows_arm64.zip`
- `checksums.txt`

Extract the archive and place `bmark` (or `bmark.exe` on Windows) on your
`PATH`. Archives also contain `README.md`, `LICENSE`, `CHANGELOG.md`,
`MIGRATION.md`, `SECURITY.md`, and `.env.example`.

Verify the download against `checksums.txt` before running it:

```bash
# Linux
sha256sum -c checksums.txt --ignore-missing

# macOS
shasum -a 256 -c checksums.txt --ignore-missing
```

```powershell
# Windows PowerShell: compare the printed hash with checksums.txt
Get-FileHash .\bmark_<version>_Windows_x86_64.zip -Algorithm SHA256
```

The release binaries are unsigned. On macOS, Gatekeeper may require
`xattr -d com.apple.quarantine ./bmark` after downloading; signing/notarization
is a future option, so do not assume downloaded artifacts are signed.

### Build from source / `go install`

Requires Go 1.26+.

```bash
make build          # builds static bin/bmark (CGO_ENABLED=0)
./bin/bmark --version
./bin/bmark help

# or directly
go build -trimpath -o bin/bmark ./cmd/bmark
go install github.com/fazaimron27/bmark-tui/cmd/bmark@latest
```

`make build` sets `CGO_ENABLED=0` and produces a static binary (the SQLite
driver is pure Go). Direct `go build` works too; set `CGO_ENABLED=0` for a
static binary.

## Quick start

```bash
# CLI
bmark add gh https://github.com --tags work,dev
bmark get gh
bmark list --tag work --sort visits --top 10
bmark open gh

# TUI (interactive terminal required)
bmark
```

## Configuration

`.env` and `.env.local` are loaded at startup with precedence
`.env` < `.env.local` < real process environment. See `.env.example` for all
variables.

| Variable | Purpose |
|---|---|
| `BMARK_DB_PATH` | Override the SQLite database path |
| `TURSO_DATABASE_URL` | Turso database URL (`libsql://` is normalized to `https://`) |
| `TURSO_AUTH_TOKEN` | Turso auth token |
| `BMARK_SYNC_KEY` | Optional passphrase for field encryption |

The default database path is `~/.config/bmark/database.sqlite3` on every OS
for drop-in compatibility. Parent directories are created automatically.
Global flags `--db <path>` and `--version` are also supported.

## CLI reference

Run `bmark help` for the canonical usage text. All commands exit `0` on
success and `1` on any error; user-facing output goes to stdout, except that
`get --json --copy` writes the copy confirmation/error to stderr so stdout
stays valid JSON.

Global flags: `--db <path>` (override database path), `--version` (print
`bmark <version> (commit <short>, built <date>)`), `--help`/`-h`.

| Command (aliases) | Usage and flags |
|---|---|
| `add` (`a`) | `bmark add <short_alias> <original_url> [--tags <comma_separated_tags>]` (`--tags`/`-T`). Normalizes tags (trim/lowercase/dedupe), validates alias/URL/tags; prints `Saved <alias> -> <url>`. |
| `edit` (`e`) | `bmark edit <short_alias> [--url <original_url>] [--tags <comma_separated_tags>] [--rename <new_alias>]` (`--url`/`-u`, `--tags`/`-T`, `--rename`/`-r`). Requires at least one flag; empty values are rejected; prints `Updated <old> -> <new> (<url>)`. |
| `get` (`g`) | `bmark get <short_alias> [--json] [--copy]` (`--json`/`-j`, `--copy`/`-c`). Default prints the raw URL; `--copy` copies it to the clipboard; `--json` prints the link object. |
| `open` (`o`) | `bmark open [--incognito] <short_alias>` or `bmark open [--incognito] --search <text>` (`--incognito`/`-i`, `--search`/`-s`). Opens in the platform browser (incognito when requested), increments visit count, and prints `Opened <alias> -> <url>`. Multiple `--search` matches show a numbered selection menu (`q` cancels). |
| `rm` (`r`, `del`, `delete`) | `bmark rm [--force] <short_alias>` (`--force`/`-f`). Default is a soft delete (tombstone, syncs); `--force` hard-deletes now. Prints a platform-quoted restore hint. |
| `list` (`ls`) | `bmark list [--prefix <alias_prefix>] [--tag <tag>] [--search <text>] [--top <count>] [--sort <field>] [--json]` (`--prefix`/`-p`, `--tag`/`-T`, `--search`/`-s`, `--top`/`-t`, `--sort`/`-S` in `alias|visits|recent|created`, `--json`/`-j`). Filters combine; LIKE wildcards are escaped. |
| `tags` (`tg`) | `bmark tags [--json]` (`--json`/`-j`). Lists live tags with counts (count desc, tag asc). |
| `export` (`ex`) | `bmark export <file_path>`. Writes the `format_version: 1` JSON export (overwrites existing file). |
| `import` (`im`) | `bmark import <file_path> [--mode <skip|upsert>] [--dry-run]` (`--mode`/`-m`, `--dry-run`/`-n`). Accepts a top-level array or object with `links`; `--dry-run` prints a preview and counts without writing. |
| `backup` (`bk`) | `bmark backup [--dir <directory>]` (`--dir`/`-d`, default `backups`). Writes `<dir>/bmark-backup-YYYYMMDD-HHMMSS.json` (UTC) with the export payload. |
| `sync` (`sy`) | `bmark sync [--dry-run]` (`--dry-run`/`-n`). Resolves Turso config, merges via LWW plan, pushes then pulls in a transaction; dry-run is read-only. |
| `purge` (`pu`) | `bmark purge [--dry-run]` (`--dry-run`/`-n`). Permanently deletes tombstones; configured remote is purged before local; unconfigured remote does a local-only purge. |
| `help` | `bmark help` prints usage and exits `0`. |
| `completion` (`c`) | `bmark completion fish` prints a fish completion script. |
| `tui` | `bmark tui` launches the interactive TUI on a TTY. |

Examples:

```bash
bmark add gh https://github.com --tags work,dev
bmark get gh --json
bmark list --tag work --sort visits --top 10
bmark open gh
bmark open --incognito --search github
bmark edit gh --url https://github.com/fazaimron27/bmark --tags dev --rename gh-bmark
bmark rm gh            # soft delete (tombstone, syncs)
bmark rm --force gh    # hard delete now
bmark tags --json
bmark backup --dir backups
bmark export bookmarks.json
bmark import bookmarks.json --mode upsert --dry-run
bmark sync --dry-run
bmark purge --dry-run
bmark completion fish
```

### JSON output formats

- Link JSON (`get --json`, `list --json`): fields in order `short_alias`,
  `original_url`, `tags` (array of normalized tags), `visit_count`,
  `inserted_at`, `updated_at`; timestamps are naive UTC
  `YYYY-MM-DDTHH:MM:SS` (no `Z`); pretty-printed with 2-space indent and a
  trailing newline.
- Tags JSON (`tags --json`): array of `{"tag": "...", "count": N}` objects.
- Export/backup JSON: `format_version: 1`, UTC `exported_at` ISO-8601 with
  `Z`, and `links` whose `tags` field is a comma-separated string (not an
  array), stable key order, and a trailing newline.
- HTML characters (`&`, `<`, `>`) in URLs are not escaped, matching Jason.

### Shell completion (fish)

`bmark completion fish` (or `bmark c fish`) prints a fish completion script.
During the transition it includes both the legacy `mix bmark` and direct
`bmark` command surfaces (a direct-only script is an owner decision before
release). Install it with:

```fish
bmark completion fish > ~/.config/fish/completions/bmark.fish
```

## TUI

### Launching and terminal requirements

- `bmark` with no arguments launches the TUI when both stdin and stdout are
  TTYs. On a non-TTY it prints help and exits `1`, so scripts and pipes never
  hang waiting for input.
- `bmark tui` launches the TUI on a TTY. On a non-TTY it prints
  `bmark tui requires an interactive terminal` and exits `1`.
- Minimum terminal size is 50×10 cells; below that a centered
  `Terminal too small (need at least 50x10)` message is shown and navigation
  keys are ignored (resize and `ctrl+c` still work).
- The TUI runs in the alternate screen, disables mouse handling by default so
  terminal text selection/copy still works, and restores the terminal on quit,
  `ctrl+c`, and program errors.
- Set `NO_COLOR=1` to disable color and text styling (alternate-screen/cursor
  control sequences still apply).

### Keymap

The keymap is defined in one table used for handling, footer hints, and the
`?` help overlay. Press `?` anywhere outside a text input to see all keys.

| Context | Key | Action |
|---|---|---|
| Global | `?` | Toggle help overlay |
| Global | `ctrl+c` | Cancel in-flight work and quit |
| Global | `q` | Quit from list/detail; close read-only modal; cancel confirm; types in inputs |
| Global | `esc` | Back/cancel/close overlay; on list clears active filters first |
| List | `j`/`down`, `k`/`up` | Move selection (clamped at ends) |
| List | `g`/`home`, `G`/`end` | First / last row |
| List | `enter` | Open detail view |
| List/Detail | `o`, `O` | Open in browser (normal / incognito) |
| List/Detail | `y` | Copy URL to clipboard |
| List | `a`, `e`, `d`/`delete` | Add, edit, delete (confirm modal) |
| List | `/` | Search input (debounced live filter) |
| List | `p` | Prefix filter input |
| List | `f` | Tag picker filter |
| List | `s` | Cycle sort: `alias` -> `visits` -> `recent` -> `created` |
| List | `c` | Clear search/prefix/tag filters |
| List | `r` | Refresh links and tags (keeps old rows while loading) |
| List | `S`, `P` | Sync modal, purge modal |
| List | `b`, `x`, `i` | Backup modal, export modal, import wizard |
| Detail | `j`/`k`/arrows | Next / previous bookmark |
| Detail | `esc`/`backspace`/`h`/`left` | Back to list at same selection |
| Form | `tab`/`shift+tab` | Next / previous field |
| Form | `enter`/`ctrl+s` | Submit |
| Form | `esc` | Cancel and discard changes |
| Delete confirm | `enter`/`y`, `f`, `n`/`esc`/`q` | Confirm current mode, toggle force, cancel |
| Tag picker / help | `j`/`k`, `pgup`/`pgdown`, `enter`, `esc` | Navigate/scroll, select, close |
| Sync / Purge | `d`, `enter` (or `y` for purge), `esc` | Toggle dry-run, run, cancel/close |
| Import wizard | `m`, `enter`, `esc` | Toggle skip/upsert (re-runs preview), preview/confirm, cancel |
| Import preview | `j`/`k`, `pgup`/`pgdown` | Scroll preview table |

### Screen behavior

- **List:** async load with spinner and stale-while-revalidate refresh; empty
  DB vs empty-filter messages; selection preserved by alias across refreshes
  and filters; width-aware columns (`TAGS` hidden below 80 columns, `URL`/`TAGS`
  hidden below 60; alias and visits remain). Wide/CJK/emoji text is truncated
  by terminal cell width.
- **Detail:** alias, full URL (wrapped), tags, visits, raw naive ISO
  `inserted_at`/`updated_at`, and actions identical to list actions.
- **Add/Edit form:** inline field errors plus formatted banner, focus moves to
  the first invalid field, inputs stay intact on failure, double-submit guard.
  Edit supports renaming and clearing tags by submitting an empty tags field.
- **Delete confirm:** soft delete default (with shell-quoted restore hint),
  `f` toggles force delete with a stronger warning.
- **Sync modal:** shows remote host only (never token/passphrase), setup
  message when unconfigured, dry-run toggle, streamed progress lines (bounded
  scrollback), cancellation via `esc`, shared CLI error mapping, and refreshes
  the list on success. Config errors are shown without secrets and block runs
  until resolved.
- **Purge modal:** shows local tombstone count and remote configured/not
  configured status (local-only purge still allowed), dry-run toggle, explicit
  `enter`/`y` run confirmation, progress/cancellation, and refresh on success.
- **Backup/Export:** editable path inputs with paste support; backup builds a
  timestamped path in the chosen directory; export rejects an empty path and
  allows overwrite like the CLI.
- **Import wizard:** path -> dry-run preview table/summary -> mode toggle
  re-preview -> confirm real import; cancel before confirm performs no writes.
- **Too-small terminal:** below 50×10 shows the size notice described above.
- **Colors:** selected rows use reverse/bold; errors, success, and warnings use
  color plus text labels. `NO_COLOR=1` disables colors and text styling.

### TUI-specific behavior and deviations

- `--top` is CLI-only; the TUI shows all rows matching the active filters.
- TUI search uses the same substring filter semantics as `list --search`, not
  the ranking used by `open --search`.
- The TUI edit form allows clearing tags by submitting an empty tags field.
  This is valid at the domain level; CLI `edit --tags ""` remains rejected.
- Mouse support is intentionally disabled in v1.
- If the browser opens successfully but incrementing the visit count fails, the
  TUI shows a warning toast and refreshes instead of reporting total failure.
- `open --search` keeps the CLI's numbered interactive menu; in the TUI you
  filter with `/` and press `o` on the selected row.
- Export overwrite is allowed without an extra confirmation prompt, matching
  the CLI. The backup modal defaults to `backups` (editable) and writes
  `<dir>/bmark-backup-YYYYMMDD-HHMMSS.json`; there is no extra env var.
- Config errors are displayed without secrets and block sync/purge runs until
  the configuration is valid (purge with unconfigured remote remains
  local-only).

## Backup, export, and import

Export/backup JSON uses `format_version: 1`, UTC `exported_at`, and links with
`tags` as a comma-separated string; key order and trailing newline are stable:

```json
{
  "format_version": 1,
  "exported_at": "2026-12-24T10:00:00Z",
  "links": [
    {
      "short_alias": "gh",
      "original_url": "https://github.com",
      "tags": "dev,git",
      "visit_count": 3,
      "inserted_at": "2026-01-01T00:00:00",
      "updated_at": "2026-01-01T00:00:00"
    }
  ]
}
```

`backup` writes the same payload to
`<dir>/bmark-backup-YYYYMMDD-HHMMSS.json` (UTC timestamp, default directory
`backups`). Exports overwrite an existing file without an extra prompt.

Import accepts either a top-level array or an object with a `links` array.
`--mode skip` skips existing aliases; `--mode upsert` updates them. `--dry-run`
parses and validates without writing and prints a preview table and
`Dry run import completed: created=..., updated=..., skipped=..., failed=...`.
Invalid JSON/format, missing files, and malformed entries are reported without
panics; malformed entries (including non-map entries) count as failed. In real
imports, import runs in a transaction.

## Sync, purge, and encryption

Set `TURSO_DATABASE_URL` and `TURSO_AUTH_TOKEN` to enable remote sync. If
`BMARK_SYNC_KEY` is set, `original_url` and `tags` are encrypted with
AES-256-GCM in a `bm1:` base64 envelope using a key derived with Argon2id
(t=3, m=64 MiB, p=1), lowercase hex digest, then SHA-256. The derivation and
envelope format match the Elixir implementation, so encrypted remotes are
interchangeable.

- `sync` runs schema setup (read-only inspect in `--dry-run`), fetches remote
  rows, plans per-alias LWW merges (`updated_at`, visit count max, tombstone
  propagation/resurrection), and pushes then pulls in a transaction. `--dry-run`
  performs no writes. Legacy cleartext remote rows are re-encrypted when a key
  is configured.
- `purge` permanently deletes soft-deleted tombstones. When remote is
  configured it purges remote then local; when unconfigured it performs a
  local-only purge. `--dry-run` counts without writing.
- Remote errors (encrypted remote, wrong/missing key, HTTP 401/403, other HTTP
  errors with body detail, transport failures) map to the same user-facing
  messages in CLI and TUI.

### Zero-knowledge caveats

- Only `original_url` and `tags` are encrypted client-side. Remote metadata
  remains visible to the remote operator: `short_alias`, `visit_count`,
  `inserted_at`, `updated_at`, `deleted_at` (tombstones), plus schema and row
  counts.
- Losing `BMARK_SYNC_KEY` makes encrypted remote `original_url`/`tags` values
  permanently unrecoverable; there is no escrow or backdoor.
- Neither implementation supports changing the remote passphrase in place.
  Switching keys requires a new remote or a separate migration; old ciphertext
  cannot be read with a different key.
- The local SQLite database and JSON backups/exports are not encrypted by
  bmark; protect them with filesystem permissions/disk encryption.
- See [`SECURITY.md`](SECURITY.md) for reporting and security details.

## Compatibility and migration

- Existing Elixir SQLite databases open directly; migrations are idempotent and
  schema/index DDL matches the Ecto schema. v1 adds no new schema migrations.
- Link JSON timestamps are naive UTC `YYYY-MM-DDTHH:MM:SS` (no `Z`); export
  `exported_at` is UTC ISO-8601 with `Z`.
- Restore hints use platform-aware shell quoting (`platform.QuoteArg`) rather
  than raw argument concatenation.
- LIKE wildcards in `--prefix`/`--search`/`--tag` filters are escaped.
- Display-width-aware padding/truncation uses terminal cell width (wide CJK
  and emoji differ from Elixir code-point slicing).
- Remote sync schema, Hrana wire shapes, LWW plan, and encryption envelopes are
  verified against fixtures generated from the pinned Elixir reference commit
  `01b1e928119ddba5ea57aeb811b3cfac172b06b4`; a reverse-interop helper verifies
  Go-produced DB/ciphertext/Hrana with the Elixir oracle.

### Differences from Elixir / intentional fixes

- Binary name/help/restore hints use `bmark` instead of `mix bmark`; fish
  completion currently emits both legacy and direct blocks.
- Added `tui`, `--db`, and `--version`.
- `sync --dry-run` and `purge --dry-run` perform read-only schema inspection
  and never create/alter remote schema (Elixir could write during dry-run).
- Legacy cleartext remote rows are re-encrypted when a key is configured.
- `get --json --copy` keeps stdout pure JSON by writing copy output to stderr.
- Restore hints shell-quote arguments; LIKE wildcards are escaped.
- Non-map/malformed import entries are counted failed without panics;
  unparseable sync-plan values return clean errors instead of raising.
- Unicode table/UI widths use terminal cell width rather than code points.
- TUI deviations: empty-tags edit allowed, no mouse, no `--top`, list-filter
  search semantics, export overwrite without prompt, open increment-failure
  warning, and config-error run blocking (see TUI section above).
- See [`CHANGELOG.md`](CHANGELOG.md) for the full list and rationale.

### Migration and rollback

Keep a copy of the live DB, run `bmark backup` and `bmark export`, verify
`bmark list`/`get --json`, then run `bmark sync --dry-run` before a real sync.
Stop the Elixir writer before switching; do not run Elixir and Go writers
concurrently on the same DB file. To roll back, stop Go and run the pinned
Elixir implementation against the same DB (or restore the pre-cutover copy if
corruption is suspected). Full step-by-step instructions are in
[`MIGRATION.md`](MIGRATION.md).

## Troubleshooting

- **`bmark tui requires an interactive terminal`**: run from an interactive
  terminal (TTY stdin and stdout), not a pipe or CI job.
- **`Terminal too small (need at least 50x10)`**: resize the terminal; the view
  updates on resize.
- **Sync not configured**: set `TURSO_DATABASE_URL` and `TURSO_AUTH_TOKEN`
  (check `.env`/`.env.local` precedence and exported env). The exact setup
  message is shown in CLI and TUI without exposing secrets.
- **Encrypted remote / wrong key**: set `BMARK_SYNC_KEY` to the passphrase used
  when the remote was encrypted. `The remote database is encrypted...` means
  no key was set; `Decryption failed — wrong BMARK_SYNC_KEY...` means the key
  does not match (or the remote was tampered with).
- **HTTP 401/403**: the Turso auth token is missing, expired, or lacks
  permission; create a new token and update `TURSO_AUTH_TOKEN`.
- **Other sync HTTP/transport errors**: check the remote URL (including
  `libsql://` → `https://` normalization), network connectivity, and the
  detailed response body included in the error.
- **Open/copy failures**: the TUI/CLI uses platform browser/clipboard helpers
  (`xdg-open`, `open`, Windows launchers; `wl-copy`/`xclip`, `pbcopy`, `clip`).
  On headless or SSH sessions install the helper or expect an error banner; no
  crash occurs.
- **Terminal left in a strange state**: the TUI restores the alternate screen
  and cursor on quit, `ctrl+c`, and errors. If a terminal is killed
  externally, run `reset` or start a new terminal session.
- **Database busy/locked**: writes are serialized per connection; let any
  in-flight sync/purge or slow query finish, and never run the Elixir and Go
  writers concurrently. The TUI keeps old rows visible during refreshes and
  shows an error banner on failure.
- **macOS Gatekeeper warning**: downloaded unsigned binaries may need
  `xattr -d com.apple.quarantine ./bmark`.

## Development

```bash
make build            # static binary at bin/bmark (CGO_ENABLED=0)
make test             # go test ./...
make test-race        # go test -race ./...
make smoke            # go test -tags=smoke -count=1 ./test/smoke
make lint             # gofmt -l, go vet, golangci-lint
make fmt
make compat-vectors   # regenerate testdata/compat fixtures from ../bmark (Elixir)
make compat-verify    # verify Go DB/crypto/Hrana with the Elixir oracle
make release-snapshot # GoReleaser snapshot + Linux binary smoke/static check
```

TUI tests use fakes for the store, backup service, opener, clipboard,
sync/purge runners, TTY check, and clock; they do not use real timers, network,
browser, clipboard, or database. View snapshots live in
`internal/tui/testdata/golden/` and are updated with:

```bash
go test ./internal/tui -run TestViewGoldens -update
```

Golden tests run in no-color mode and assert exact dimensions, line widths, and
absence of ANSI escapes. Compatibility fixtures live under
`testdata/compat/` and are consumed by the domain package tests; generator and
Elixir verifier scripts live in `testdata/compat/scripts/` and are documented
in `testdata/compat/README.md`. CI runs Linux/macOS/Windows tests, race/lint,
binary smoke tests, cross-compilation for all targets, and a scheduled/manual
Elixir compat workflow. Package boundaries, invariants, and test hygiene are
described in [`CONTRIBUTING.md`](CONTRIBUTING.md).

Manual terminal smoke testing (Linux/macOS/Windows terminals and tmux) is
recommended before release; see the release checklist for the full matrix.

## License

MIT — see [`LICENSE`](LICENSE).
