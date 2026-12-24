# Migrating from Elixir `bmark` to `bmark-tui`

`bmark-tui` uses the same SQLite schema, timestamp format, JSON export/backup
format, Turso remote schema and merge rules, and encryption envelope/key
derivation as the Elixir version of `bmark`. It deliberately uses its own
command name, default database path, and environment variables so the two
tools do not collide:

| Setting | Elixir `bmark` | `bmark-tui` |
|---|---|---|
| Command | `mix bmark` | `bmark-tui` |
| Default database | `~/.config/bmark/database.sqlite3` | `~/.config/bmark-tui/database.sqlite3` |
| Database override | `BMARK_DB_PATH` | `BMARK_TUI_DB_PATH` |
| Encryption passphrase | `BMARK_SYNC_KEY` | `BMARK_TUI_SYNC_KEY` |
| Backup filename prefix | `bmark-backup-` | `bmark-tui-backup-` |

The old `BMARK_*` environment variables are not read automatically by
`bmark-tui`. Your Turso variables (`TURSO_DATABASE_URL`, `TURSO_AUTH_TOKEN`)
stay the same.

Always back up first, and never run the Elixir and Go versions as writers on
the same database file at the same time.

## 1. Pre-cutover checks

- Confirm `bmark-tui --version`, `bmark-tui help`, and `bmark-tui list` work
  against a copy of your database.
- Review the intentional differences in the README/CHANGELOG (for example:
  dry-run performs no remote schema writes, legacy cleartext remote rows are
  re-encrypted when a key is configured, restore hints use `bmark-tui`, fish
  completion is direct-only, and TUI behavior is documented in the README).
- Note that `bmark-tui` writes backups with the `bmark-tui-backup-` prefix and
  uses `BMARK_TUI_SYNC_KEY` for the passphrase.

## 2. Back up first (while Elixir `bmark` is not running)

Using the existing Elixir installation:

```bash
mix bmark backup --dir backups
mix bmark export pre-go.json
cp ~/.config/bmark/database.sqlite3 ~/.config/bmark/database.sqlite3.pre-go
```

Also copy the SQLite WAL/SHM files if they exist and the database is not
checkpointed, or use:

```bash
sqlite3 ~/.config/bmark/database.sqlite3 ".backup backup-pre-go.sqlite3"
```

Keep the JSON export and raw DB copy until you are confident in
`bmark-tui`.

## 3. Point `bmark-tui` at your data

You have two options:

### Option A: copy the database to the new default path (recommended)

Stop using `mix bmark`, then copy the existing database to the new location:

```bash
mkdir -p ~/.config/bmark-tui
sqlite3 ~/.config/bmark/database.sqlite3 ".backup $HOME/.config/bmark-tui/database.sqlite3"
```

Using `.backup` produces a clean copy even if WAL files exist. The original
Elixir database stays untouched as a rollback copy.

### Option B: keep using the existing file explicitly

Pass `--db` on each command or set `BMARK_TUI_DB_PATH`:

```bash
export BMARK_TUI_DB_PATH="$HOME/.config/bmark/database.sqlite3"
```

This is convenient for a quick trial, but remember not to run both versions as
writers against that file at the same time.

## 4. Update sync and encryption settings

Set the Turso variables exactly as before, and rename the passphrase variable
for `bmark-tui`:

```bash
export TURSO_DATABASE_URL="libsql://your-database.turso.io"
export TURSO_AUTH_TOKEN="your-token"
export BMARK_TUI_SYNC_KEY="your-existing-passphrase"
```

Keep the same passphrase value you used with Elixir `bmark`. The encryption
format and key derivation are unchanged, so an existing encrypted remote stays
readable. If you put variables in `.env` or `.env.local`, update them there
too.

## 5. Install and verify read-only

1. Install `bmark-tui` from GitHub Releases (verify `checksums.txt`) or build
   it with `make build`.
2. Run read-only checks against the copied/selected database:

   ```bash
   bmark-tui --version
   bmark-tui list
   bmark-tui list --json
   bmark-tui get <alias> --json
   bmark-tui tags
   bmark-tui export after-install.json
   bmark-tui backup --dir backups
   ```

3. Compare `bmark-tui list` / `export` counts with expectations from the
   Elixir installation.

## 6. Check sync configuration with a dry run

```bash
bmark-tui sync --dry-run
```

Verify the reported pulled/pushed/unchanged counts match expectations and that
no remote schema or data was written. Dry-run is read-only on both local and
remote sides. If the remote is encrypted without a key, or the key is wrong,
fix `BMARK_TUI_SYNC_KEY` before proceeding; the error messages are shared with
the Elixir implementation.

## 7. Switch over

1. Stop using `mix bmark`.
2. Update shell aliases/wrappers and fish completion to invoke `bmark-tui`:

   ```fish
   bmark-tui completion fish > ~/.config/fish/completions/bmark-tui.fish
   ```

3. Do not run Elixir `bmark` and `bmark-tui` as writers on the same database
   file concurrently. Read-only inspection is safe; serializing writers avoids
   lock contention and timestamp/sync surprises.
4. Optional but recommended first real sync:

   ```bash
   bmark-tui sync
   ```

   Spot-check counts and, on another device or an Elixir peer sharing the same
   passphrase and remote URL, verify rows remain readable. The Elixir peer uses
   `BMARK_SYNC_KEY`; `bmark-tui` uses `BMARK_TUI_SYNC_KEY` with the same value.
   Confirm remote rows are still encrypted with `bm1:` envelopes and readable
   by an Elixir peer.
5. Use the TUI with `bmark-tui` (or `bmark-tui tui`) as needed.

## 8. Rollback

Rollback is low-risk because v0.1 keeps the same SQLite schema, timestamp
format, remote schema, merge rules, and crypto envelope/key derivation.

1. Stop running `bmark-tui`.
2. Reinstall/run the pinned Elixir implementation (`elixir-final` tag or your
   existing Mix install). It can read the Go-written SQLite DB and remote
   directly.
3. If you used Option A and want Elixir to see changes made by `bmark-tui`,
   copy the new database back to the Elixir path while both tools are stopped:

   ```bash
   cp ~/.config/bmark-tui/database.sqlite3 ~/.config/bmark/database.sqlite3
   rm -f ~/.config/bmark/database.sqlite3-wal ~/.config/bmark/database.sqlite3-shm
   ```

   If you used Option B (shared explicit file), Elixir can open that file
   directly at `~/.config/bmark/database.sqlite3`. If you prefer to restore
   the pre-cutover copy, remember that it discards Go-era local changes and can
   cause new data to be re-synced from the remote.
4. Use the same passphrase value in `BMARK_SYNC_KEY` (Elixir's variable name).
   Neither implementation supports changing the remote passphrase in place;
   old ciphertext under a different key is not readable.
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
  v0.1 adds none. Restore from backup before rolling back across future
  migrations.
- Shell completion and restore hints differ (`bmark-tui` vs `mix bmark`); keep
  both surfaces during a transition if needed.
- `bmark-tui` and Elixir `bmark` use different default database paths and
  environment variable names; keep the two configurations straight.
- Do not restore a pre-cutover DB blindly after new data has synced; check
  remote state first.

## 9. Post-cutover monitoring

- Monitor issues for data compatibility/crypto/sync regressions; prioritize
  any report involving data loss or decryption.
- Keep the pinned Elixir reference commit and compat fixtures; regenerate
  fixtures only with deliberate review.
- Plan subsequent releases (mouse support, packaging channels, additional
  completions, config file/keybindings, etc.) separately from parity work.
