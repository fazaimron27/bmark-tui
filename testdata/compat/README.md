# Compatibility fixtures

This directory will hold committed cross-language fixtures generated from the
Elixir reference implementation (frozen tag):

- `crypto_vectors.json` — Argon2id derived keys, `bm1:` AES-256-GCM envelopes,
  failure cases, mixed-state expectations.
- `hrana_request.json` / `hrana_response_*.json` — Hrana `/v2/pipeline` wire
  shapes and decode cases.
- `sync_plan_vectors.json` — pure merge-plan inputs/outputs.
- `elixir_db.sqlite3` / `elixir_db_v1.sqlite3` — migrated/seeded SQLite fixtures.
- backup export/import fixtures.

See `docs/go-port/04-sync-crypto.md` and `docs/go-port/06-testing-release.md`
for the generator and verification scripts. Do not commit real credentials,
production URLs, or personal bookmarks.
