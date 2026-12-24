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

## Build and install

Requires Go 1.26+.

```bash
make build          # builds bin/bmark
./bin/bmark --version
./bin/bmark help

# or directly
go build -trimpath -o bin/bmark ./cmd/bmark
go install github.com/fazaimron27/bmark-tui/cmd/bmark@latest
```

`make build` sets `CGO_ENABLED=0` and produces a static binary (the SQLite
driver is pure Go). Direct `go build` works too; set `CGO_ENABLED=0` for a
static binary.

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

## CLI

Run `bmark help` for the canonical usage text. All commands exit `0` on
success and `1` on any error; user-facing output goes to stdout, except that
`get --json --copy` writes the copy confirmation/error to stderr so stdout
stays valid JSON.

Common commands:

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

Aliases: `a` add, `e` edit, `g` get, `o` open, `r`/`del`/`delete` rm, `ls` list,
`tg` tags, `ex` export, `im` import, `bk` backup, `sy` sync, `pu` purge,
`c` completion.

### Shell completion (fish)

`bmark completion fish` (or `bmark c fish`) prints a fish completion script that
includes both the legacy `mix bmark` and direct `bmark` commands. Install it
with:

```fish
bmark completion fish > ~/.config/fish/completions/bmark.fish
```

### Launching the TUI

- `bmark` with no arguments launches the TUI when both stdin and stdout are
  TTYs. On a non-TTY it prints help and exits `1`, so scripts and pipes never
  hang waiting for input.
- `bmark tui` launches the TUI on a TTY. On a non-TTY it prints
  `bmark tui requires an interactive terminal` and exits `1`.

The TUI runs in the alternate screen, disables mouse handling by default so
terminal text selection/copy still works, and restores the terminal on quit,
`ctrl+c`, and program errors.

### TUI keymap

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

Screen behavior highlights:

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
  the list on success.
- **Purge modal:** shows local tombstone count and remote configured/not
  configured status (local-only purge still allowed), dry-run toggle, explicit
  `enter`/`y` run confirmation, progress/cancellation, and refresh on success.
- **Backup/Export:** editable path inputs with paste support; backup builds a
  timestamped path in the chosen directory; export rejects an empty path and
  allows overwrite like the CLI.
- **Import wizard:** path -> dry-run preview table/summary -> mode toggle
  re-preview -> confirm real import; cancel before confirm performs no writes.
- **Too-small terminal:** below 50x10 a centered
  `Terminal too small (need at least 50x10)` message is shown; navigation keys
  are ignored while resize and `ctrl+c` still work.
- **Colors:** selected rows use reverse/bold; errors, success, and warnings use
  color plus text labels. Set `NO_COLOR=1` to disable colors and text styling
  (terminal control sequences for the alternate screen and cursor still apply).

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
  the CLI.

## Backup, export, and import

Export/backup JSON uses `format_version: 1`, UTC `exported_at`, and links with
`tags` as a comma-separated string; key order and trailing newline are stable.
`backup` writes the same JSON payload to
`<dir>/bmark-backup-YYYYMMDD-HHMMSS.json` (UTC timestamp, default directory
`backups`).

Import accepts either a top-level array or an object with a `links` array.
`--mode skip` skips existing aliases; `--mode upsert` updates them. `--dry-run`
parses and validates without writing. Invalid JSON/format, missing files, and
malformed entries are reported without panics; malformed entries count as
failed.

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

## Compatibility and migration

- Existing Elixir SQLite databases open directly; migrations are idempotent and
  schema/index DDL matches the Ecto schema.
- Link JSON timestamps are naive UTC `YYYY-MM-DDTHH:MM:SS` (no `Z`); export
  `exported_at` is UTC ISO-8601 with `Z`.
- Restore hints use platform-aware shell quoting (`platform.QuoteArg`) rather
  than raw argument concatenation.
- LIKE wildcards in `--prefix`/`--search`/`--tag` filters are escaped.
- Display-width-aware padding/truncation uses terminal cell width (wide CJK
  and emoji differ from Elixir code-point slicing).
- Migration workflow: keep a copy of the live DB, run `bmark backup` and
  `bmark export`, verify `bmark list`/`get --json`, then run `bmark sync
  --dry-run` before a real sync. To roll back, restore the copied DB file.

## Troubleshooting

- **`bmark tui requires an interactive terminal`**: run from an interactive
  terminal (TTY stdin and stdout), not a pipe or CI job.
- **`Terminal too small (need at least 50x10)`**: resize the terminal; the view
  updates on resize.
- **Open/copy failures**: the TUI/CLI uses platform browser/clipboard helpers
  (`xdg-open`, `open`, Windows launchers; `wl-copy`/`xclip`, `pbcopy`, `clip`).
  On headless or SSH sessions install the helper or expect an error banner; no
  crash occurs.
- **Sync setup/errors**: check `TURSO_DATABASE_URL` and `TURSO_AUTH_TOKEN`; the
  sync modal shows the setup message without exposing secrets. A wrong
  `BMARK_SYNC_KEY` reports decryption failure without partial plaintext.
- **Database busy/locked**: writes are serialized per connection; let any
  in-flight sync/purge or slow query finish. The TUI keeps old rows visible
  during refreshes and shows an error banner on failure.

## Development

```bash
make test            # go test ./...
make test-race       # go test -race ./...
make lint            # gofmt -l, go vet, golangci-lint
make fmt
make build
```

TUI tests use fakes for the store, backup service, opener, clipboard,
sync/purge runners, TTY check, and clock; they do not use real timers, network,
browser, clipboard, or database. View snapshots live in
`internal/tui/testdata/golden/` and are updated with:

```bash
go test ./internal/tui -run TestViewGoldens -update
```

Golden tests run in no-color mode and assert exact dimensions, line widths, and
absence of ANSI escapes. Compatibility fixtures live under `testdata/` and are
consumed by the domain package tests; the Elixir reference repo can also be
used to verify reverse interop (Go DB/ciphertext/Hrana -> Elixir).

Manual terminal smoke testing (Linux/macOS/Windows terminals and tmux) is
recommended before release; see the release checklist for the full matrix.

## License

MIT — see [`LICENSE`](LICENSE).
