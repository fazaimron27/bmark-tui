# Contributing

Thanks for helping improve `bmark-tui`. This repository is the Go
implementation of the Elixir `bmark` bookmark manager; the Elixir implementation
(pinned commit `01b1e928119ddba5ea57aeb811b3cfac172b06b4` for v0.1) is the
data-format compatibility oracle. `bmark-tui` intentionally uses its own
command name, default database path, and environment variables so it does not
collide with the Elixir installation.

## Package boundaries

- `cmd/bmark-tui` — process entrypoint: loads env/config, sets up signals and
  dependencies, calls `cli.Execute`.
- `internal/cli` — command dispatch, OptionParser-compatible flag parsing,
  help/completion generation, output rendering, CLI dependency seams. The TUI
  must never import this package.
- `internal/tui` — Bubble Tea v2 model/update/view, forms, modals, keymap
  table, and production adapters/composition root (`deps.go`, `RunDefault`).
- `internal/errtext` — shared user-facing operation messages/error mapping for
  CLI and TUI.
- `internal/sanitize` — terminal-control sanitization applied at CLI/TUI display
  boundaries (stored data and JSON/export output stay unchanged).
- `internal/config` — default paths and `.env`/`.env.local` loading.
- `internal/store` — SQLite schema/migrations, queries, transactions.
- `internal/model` — validation, tag normalization, URL validation.
- `internal/backup` — JSON export/backup/import and preview summaries.
- `internal/turso` — config resolution, Argon2id/AES-GCM crypto, Hrana
  codec/client, remote schema operations.
- `internal/sync` — LWW merge plan and sync orchestration.
- `internal/purge` — remote/local tombstone purge orchestration.
- `internal/platform` — OS opener/clipboard command selection, TTY check,
  shell quoting.
- `internal/update` — GitHub release checks, semantic-version comparison,
  SHA-256-verified archive download, and in-place executable replacement.
- `internal/version` — build metadata and version display from ldflags or Go
  build info.
- `internal/compat` — reverse-interop fixture generator (development helper,
  not shipped in the binary).
- `test/helpers` — shared fakes (clock, opener, clipboard, output capture).
- `test/smoke` — build-tagged binary smoke tests (`-tags=smoke`).
- `testdata/compat` — committed cross-language fixtures and Elixir
  generator/verifier scripts; `testdata/golden` — CLI golden outputs.

## Compatibility invariants

Changes must preserve these unless a documented decision in the parity
checklist says otherwise:

- Default DB path `~/.config/bmark-tui/database.sqlite3` and Ecto-compatible
  schema/migrations/index names. `BMARK_TUI_DB_PATH` and `BMARK_TUI_SYNC_KEY`
  are the supported env overrides; old Elixir `BMARK_*` vars are not read.
- Data formats remain compatible with the Elixir reference: SQLite schema,
  JSON export/backup, Turso protocol, and encryption envelope/derivation
  (including the original `bmark.turso.sync/v1` salt).
- Naive UTC timestamp format `YYYY-MM-DDTHH:MM:SS` for DB/JSON links;
  `exported_at` is UTC ISO-8601 with `Z`.
- CLI help/usage uses the `bmark-tui` prefix; aliases, exit codes (0 success,
  1 error), JSON field order, table formatting, and user-facing error messages
  stay aligned except for the intentional deviations documented in the
  README/CHANGELOG. Fish completion is direct-only (`bmark-tui`).
- Backup/export JSON `format_version: 1` with comma-separated tags strings;
  link JSON uses tags arrays.
- Hrana `/v2/pipeline` request/response shapes, sync LWW plan truth table,
  encryption envelope/AAD/key derivation (salt unchanged), and remote schema
  DDL.
- Do not run Elixir and Go writers concurrently on the same database.

## Development workflow

```bash
make build            # static binary at ./bmark-tui (CGO_ENABLED=0)
make test             # go test ./...
make test-race        # go test -race ./...
make smoke            # go test -tags=smoke -count=1 ./test/smoke
make lint             # gofmt -l, go vet, golangci-lint
make fmt
make release-snapshot # goreleaser snapshot + Linux binary smoke/static check
```

TUI tests use fakes only (store, backup, opener, clipboard, sync/purge
runners, updater, TTY check, clock); no real timers, network, browser,
clipboard, or database. Update-package tests use `httptest` and temporary
files. View goldens live in `internal/tui/testdata/golden/` and are updated
with:

```bash
go test ./internal/tui -run TestViewGoldens -update
```

Golden tests assert exact dimensions, display widths, and absence of ANSI
escapes in no-color mode.

## Compatibility fixtures and cross-language verification

Fixtures live in `testdata/compat/` and are consumed by domain package tests.
The Elixir scripts are kept in `testdata/compat/scripts/`:

```bash
# Regenerate fixtures from the Elixir reference repo (default ../bmark)
make compat-vectors

# Verify Go-produced DB/crypto/Hrana with the Elixir oracle
make compat-verify
```

CI runs hermetic Go fixture tests plus `govulncheck` in
`.github/workflows/ci.yml`, and the optional/nightly Elixir verification in
`.github/workflows/compat.yml`. Dependabot checks Go modules and GitHub Actions
weekly.
See `testdata/compat/README.md` for fixture details and generation notes.

## Test hygiene

- Use `t.TempDir()` for databases/files and inject clocks (`Now`) for
  deterministic timestamps and backup names.
- No real network/browser/clipboard/exec in unit tests; use fakes and
  `httptest` where needed.
- Env tests use `t.Setenv` and must not run in parallel; library packages never
  load `.env` automatically.
- Avoid sleeps; use synthetic messages/channels/contexts.
- Keep golden diffs intentional and review them.

## Commits and releases

Use conventional commit subjects (e.g. `feat(store): ...`, `fix(cli): ...`,
`test(compat): ...`, `docs(readme): ...`). Release tags match `v*` and trigger
`.github/workflows/release.yml` (GoReleaser) producing static archives for
Linux/macOS/Windows amd64/arm64 and `checksums.txt`. CI also runs on tag
pushes, and the release workflow runs vet, the full test suite, race tests on
Linux, and binary smoke tests on Linux, macOS, and Windows before GoReleaser
publishes and attests the release artifacts. Release tags must point to a
commit on `main`; see [`RELEASING.md`](RELEASING.md) for the complete release
checklist. See `MIGRATION.md` for the cutover and rollback runbook.
