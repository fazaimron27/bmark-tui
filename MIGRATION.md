# Migrating from Elixir `bmark` (cutover and rollback)

The Go `bmark` binary is designed as a drop-in replacement for the Elixir
implementation. It uses the same database path and schema, timestamp format,
JSON export/backup format, Turso remote schema, merge plan, and encryption
envelope/key derivation. Migration is therefore low-risk, but always back up
first and never run the Elixir and Go writers concurrently on the same
database file.

## 1. Pre-cutover checks

- Confirm `bmark --version`, `bmark help`, and `bmark list` work against a
  copy of your database.
- Ensure `TURSO_DATABASE_URL`, `TURSO_AUTH_TOKEN`, and (if used)
  `BMARK_SYNC_KEY` are available exactly as before through the environment or
  `.env`/`.env.local`.
- Review the intentional differences in the README/CHANGELOG (for example:
  dry-run performs no remote schema writes, legacy cleartext remote rows are
  re-encrypted when a key is configured, restore hints use `bmark`, and TUI
  behavior is documented in the README).

## 2. Back up first (while bmark is not running)

Using the existing Elixir installation:

```bash
mix bmark backup --dir backups
mix bmark export pre-go.json
cp ~/.config/bmark/database.sqlite3 ~/.config/bmark/database.sqlite3.pre-go
```

Also copy the SQLite WAL/SHM files if they exist and the database is not
checkpointed, or use `sqlite3 ~/.config/bmark/database.sqlite3 ".backup
backup-pre-go.sqlite3"`. Keep the JSON export and raw DB copy until you are
confident in the Go binary.

## 3. Install and verify read-only

1. Install the Go `bmark` from GitHub Releases (verify `checksums.txt`) or
   build it with `make build`.
2. Point it at the copied database first (optional) or the real one for
   read-only checks:
   ```bash
   bmark --version
   bmark list
   bmark list --json
   bmark get <alias> --json
   bmark tags
   bmark export after-install.json
   bmark backup --dir backups
   ```
3. Compare `bmark list` / `export` counts with expectations from the Elixir
   installation.

## 4. Check sync configuration with a dry run

```bash
bmark sync --dry-run
```

Verify the reported pulled/pushed/unchanged counts match expectations and that
no remote schema or data was written. Dry-run is read-only on both local and
remote sides. If the remote is encrypted without a key, or the key is wrong,
fix `BMARK_SYNC_KEY` before proceeding; the error messages are shared with the
Elixir implementation.

## 5. Switch over

1. Stop using `mix bmark`.
2. Update shell aliases/wrappers and fish completion to invoke `bmark`:
   ```fish
   bmark completion fish > ~/.config/fish/completions/bmark.fish
   ```
3. Do not run Elixir and Go commands that write to the same DB file
   concurrently. Read-only inspection is safe; serializing writers avoids
   lock contention and timestamp/sync surprises.
4. Optional but recommended first real sync:
   ```bash
   bmark sync
   ```
   Spot-check counts and, on another device or Elixir peer sharing the same
   passphrase, verify rows remain readable. If encryption is configured,
   confirm remote rows are still encrypted with `bm1:` envelopes and readable
   by an Elixir peer using the same `BMARK_SYNC_KEY`.
5. Use the TUI with `bmark` (or `bmark tui`) as needed.

## 6. Rollback

Rollback is low-risk because v1 adds no schema migrations beyond the existing
Ecto migrations and keeps the same remote schema/merge/crypto formats.

1. Stop running the Go binary.
2. Reinstall/run the pinned Elixir implementation (for v1, the reference tag
   corresponds to commit `01b1e928119ddba5ea57aeb811b3cfac172b06b4` or your
   existing Mix install). It can read the Go-written SQLite DB and remote
   directly.
3. Prefer letting Elixir read the Go-written DB unless corruption is suspected:
   restoring the pre-cutover DB copy discards Go-era local changes and can
   cause new data to be re-synced from the remote.
4. Keep using the same `BMARK_SYNC_KEY`. If you changed the passphrase in Go,
   use the new passphrase in Elixir; old ciphertext under a different key is
   not readable. Neither implementation supports changing the remote
   passphrase in place.
5. Verify with:
   ```bash
   mix bmark list
   mix bmark sync --dry-run
   ```
   Then resume using Elixir.
6. If you must restore the pre-cutover backup, restore both the SQLite file
   (and remove stale `-wal`/`-shm` sidecars) and re-import `pre-go.json` if
   needed.

### Rollback caveats

- Future Go schema migrations may not be understood by older Elixir versions;
  v1 adds none. Restore from backup before rolling back across future
  migrations.
- Shell completion and restore hints differ (`bmark` vs `mix bmark`); keep
  both surfaces during a transition if needed.
- Do not restore a pre-cutover DB blindly after new data has synced; check
  remote state first.

## 7. Post-cutover monitoring

Prioritize reports involving data loss, decryption, or sync merge behavior.
Keep `testdata/compat` fixtures and the frozen Elixir reference commit for
regression checks; regenerate fixtures only deliberately and review the diff.
