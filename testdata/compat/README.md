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
- backup export/import fixtures.

See `docs/go-port/04-sync-crypto.md` and `docs/go-port/06-testing-release.md`
for the generator and verification scripts. Do not commit real credentials,
production URLs, or personal bookmarks.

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
sqlite3 /tmp/bmark_test.sqlite3 \
  "UPDATE schema_migrations SET inserted_at = '2026-01-01T00:00:00'; PRAGMA wal_checkpoint(TRUNCATE);"
sqlite3 /tmp/bmark_test.sqlite3 ".backup 'testdata/compat/elixir_db.sqlite3'"

MIX_ENV=test mix ecto.drop --quiet
MIX_ENV=test mix ecto.create --quiet
MIX_ENV=test mix ecto.migrate --to 20260423000000 --quiet
sqlite3 /tmp/bmark_test.sqlite3 "
  INSERT INTO links (short_alias, original_url, tags, visit_count, inserted_at, updated_at)
  VALUES ('legacy', 'https://legacy.example', 'old,tag', 5, '2026-01-01T00:00:00', '2026-01-01T00:00:00');
  INSERT INTO links (short_alias, original_url, tags, visit_count, inserted_at, updated_at)
  VALUES ('second', 'https://second.example', '', 0, '2026-01-02T00:00:00', '2026-01-02T00:00:00');
  UPDATE schema_migrations SET inserted_at = '2026-01-01T00:00:00';
  PRAGMA wal_checkpoint(TRUNCATE);"
sqlite3 /tmp/bmark_test.sqlite3 ".backup 'testdata/compat/elixir_db_v1.sqlite3'"
```

`backup_export.golden.json` mirrors the payload produced by
`Bmark.Backup.export_to_file/1` for `elixir_db.sqlite3` (three live links in
alias order, `format_version: 1`, `exported_at` pinned to
`2026-12-24T10:00:00Z` for the Go fixed-clock test).
