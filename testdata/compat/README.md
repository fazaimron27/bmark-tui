# Compatibility fixtures

This directory holds committed cross-language fixtures generated from the
Elixir reference implementation (frozen tag):

- `crypto_vectors.json` — Argon2id derived keys, `bm1:` AES-256-GCM envelopes,
  failure cases, mixed-state expectations.
- `hrana_request.json` / `hrana_response_*.json` — Hrana `/v2/pipeline` wire
  shapes and decode cases.
- `sync_plan_vectors.json` — pure merge-plan inputs/outputs.
- `elixir_db.sqlite3` / `elixir_db_v1.sqlite3` — migrated/seeded SQLite fixtures.
- `backup_export.golden.json` — fixed-clock JSON export of the live links in
  `elixir_db.sqlite3` (used by the backup golden test).
- `backup_import_*.json` — committed import fixtures (array/object forms,
  duplicates, malformed/non-map entries, invalid JSON/format) consumed by
  `internal/backup` tests.
- `scripts/gen_go_compat_vectors.exs` and `scripts/verify_go_interop.exs` —
  Elixir generator and Go→Elixir verifier kept with the Go repo so they can be
  run from the Elixir reference checkout.

See the Go port planning notes and `testdata/compat/scripts/` for the
generator and verification scripts. Do not commit real credentials, production
URLs, or personal bookmarks.

## Phase 4 sync/crypto fixtures

Generated from the Elixir reference repository at commit
`01b1e928119ddba5ea57aeb811b3cfac172b06b4` using
`scripts/gen_go_compat_vectors.exs` (the same script is kept here under
`testdata/compat/scripts/`):

```sh
# From the Go repo root (uses ../bmark as the Elixir reference checkout)
make compat-vectors

# Equivalent manual invocation from the Elixir repo
cd ../bmark
GO_COMPAT_DIR=../bmark-tui/testdata/compat \
  MIX_ENV=test mix run --no-start ../bmark-tui/testdata/compat/scripts/gen_go_compat_vectors.exs
```

- `crypto_vectors.json`: pinned passphrase/derived key, Elixir `bm1:`
  envelopes for URL/tags/unicode/empty, failure cases, and mixed-state
  expectations. Ciphertext envelopes use fresh random IVs on regeneration.
- `hrana_request.json`: exact `/v2/pipeline` body for representative statements
  plus the trailing `close` op.
- `hrana_response_{success,error,close,malformed,unknown}.json`: Hrana decode
  cases.
- `sync_plan_vectors.json`: `Bmark.Sync.plan/2` inputs and expected
  pull/push/unchanged outputs.

Go tests in `internal/turso` and `internal/sync` consume these fixtures
directly.

## Reverse interop verification (Go → Elixir)

`internal/compat/cmd/compatgen` writes Go-produced fixtures for the Elixir
verifier; it is a development helper, not part of the shipped `bmark-tui` binary.

```sh
# Go repo root (or simply `make compat-verify`)
go run ./internal/compat/cmd/compatgen -out /tmp/bmark-tui-interop
go test ./internal/compat/...   # hermetic self-check of the generator

# Elixir reference repo root
MIX_ENV=test mix run --no-start ../bmark-tui/testdata/compat/scripts/verify_go_interop.exs /tmp/bmark-tui-interop
```

The helper writes:

- `go_db.sqlite3`: Go store-created database with live links, a tombstone, a
  unicode URL, tags, and fixed timestamps.
- `go_crypto.json`: Go-derived key and Go-produced `bm1:` envelopes with
  plaintext/AAD.
- `go_hrana.json`: representative statements plus the Go-built request body.

`testdata/compat/scripts/verify_go_interop.exs` opens `go_db.sqlite3` read-only
via `Exqlite` and checks schema/migrations/rows, decrypts every Go envelope
with `Bmark.Turso.Crypto` (and asserts wrong key/AAD failures), and compares
`go_hrana.json` request bodies against `Bmark.Turso.Client.build_requests/1`.
The directory can also be passed via `GO_INTEROP_DIR`.

## SQLite fixtures

Generated from the Elixir reference repository at commit
`01b1e928119ddba5ea57aeb811b3cfac172b06b4` (working tree clean apart from
untracked planning docs).

- `elixir_db.sqlite3`: both migrations applied
  (`20260423000000`, `20260710000000`) and seeded through
  `Bmark.Links.upsert_synced_link/1` with three live links (`gh`, `hex`,
  `ecto`) and one tombstone (`old`). `schema_migrations.inserted_at` is pinned
  to `2026-01-01T00:00:00`.
- `elixir_db_v1.sqlite3`: only migration `20260423000000` applied, seeded with
  two live rows (`legacy`, `second`) using the v1 schema (no `deleted_at`).
  Opening it with the Go store must apply only `20260710000000`.

Generator outline (run from the Elixir repo):

```sh
MIX_ENV=test mix ecto.drop --quiet
MIX_ENV=test mix ecto.create --quiet
MIX_ENV=test mix ecto.migrate --quiet
MIX_ENV=test mix run -e '
alias Bmark.Links
seed = fn alias_name, url, tags, visits, inserted, updated, deleted ->
  {:ok, _} = Links.upsert_synced_link(%{
    short_alias: alias_name, original_url: url, tags: tags, visit_count: visits,
    inserted_at: NaiveDateTime.from_iso8601!(inserted),
    updated_at: NaiveDateTime.from_iso8601!(updated),
    deleted_at: if(deleted, do: NaiveDateTime.from_iso8601!(deleted), else: nil)
  })
end
seed.("gh", "https://github.com", "dev,git", 3, "2026-01-01T00:00:00", "2026-01-01T00:00:00", nil)
seed.("hex", "https://hex.pm", "elixir,package", 1, "2026-01-02T03:04:05", "2026-01-02T03:04:05", nil)
seed.("ecto", "https://hexdocs.pm/ecto", "db,elixir", 2, "2026-02-01T00:00:00", "2026-02-02T00:00:00", nil)
seed.("old", "https://old.example", "gone", 0, "2026-01-01T00:00:00", "2026-03-01T12:00:00", "2026-03-01T12:00:00")
'
sqlite3 /tmp/bmark-tui_test.sqlite3 \
  "UPDATE schema_migrations SET inserted_at = '2026-01-01T00:00:00'; PRAGMA wal_checkpoint(TRUNCATE);"
sqlite3 /tmp/bmark-tui_test.sqlite3 ".backup 'testdata/compat/elixir_db.sqlite3'"

MIX_ENV=test mix ecto.drop --quiet
MIX_ENV=test mix ecto.create --quiet
MIX_ENV=test mix ecto.migrate --to 20260423000000 --quiet
sqlite3 /tmp/bmark-tui_test.sqlite3 "
  INSERT INTO links (short_alias, original_url, tags, visit_count, inserted_at, updated_at)
  VALUES ('legacy', 'https://legacy.example', 'old,tag', 5, '2026-01-01T00:00:00', '2026-01-01T00:00:00');
  INSERT INTO links (short_alias, original_url, tags, visit_count, inserted_at, updated_at)
  VALUES ('second', 'https://second.example', '', 0, '2026-01-02T00:00:00', '2026-01-02T00:00:00');
  UPDATE schema_migrations SET inserted_at = '2026-01-01T00:00:00';
  PRAGMA wal_checkpoint(TRUNCATE);"
sqlite3 /tmp/bmark-tui_test.sqlite3 ".backup 'testdata/compat/elixir_db_v1.sqlite3'"
```

`backup_export.golden.json` mirrors the payload produced by
`Bmark.Backup.export_to_file/1` for `elixir_db.sqlite3` (three live links in
alias order, `format_version: 1`, `exported_at` pinned to
`2026-12-24T10:00:00Z` for the Go fixed-clock test).
