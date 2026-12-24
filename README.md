# bmark-tui

`bmark-tui` is a bookmark manager for your terminal. Save links under short
names, tag and search them, open them in your browser, and optionally keep them
in sync across machines with Turso.

You can use it as a regular command-line tool or launch a full-screen terminal
interface by running `bmark-tui` with no arguments.

If you already use the Elixir version of `bmark`, `bmark-tui` uses the same
database, backup, sync, and encryption formats. It has its own command name,
default paths, and environment variables, so it can sit alongside the Elixir
version without sharing files or settings by accident.

## What you can do

- Save links with short aliases and tags
- Search, filter, and sort your bookmarks
- Open links in your normal or private browser window
- Copy URLs to the clipboard
- Manage everything from a keyboard-driven terminal UI
- Back up, export, and import your bookmarks as JSON
- Sync with Turso, with optional end-to-end encryption
- Remove bookmarks softly (so deletions sync to other devices) or permanently
- Check for updates and upgrade `bmark-tui` from the command line or terminal UI

## Install

### Download a release

Download the archive for your system from the GitHub Releases page:

- Linux: `bmark-tui_<version>_linux_amd64.tar.gz` or `..._linux_arm64.tar.gz`
- macOS: `bmark-tui_<version>_darwin_amd64.tar.gz` or `..._darwin_arm64.tar.gz`
- Windows: `bmark-tui_<version>_windows_amd64.zip` or `..._windows_arm64.zip`

Each release also includes `checksums.txt` so you can verify your download.

```bash
# Linux
sha256sum -c checksums.txt --ignore-missing

# macOS
shasum -a 256 -c checksums.txt --ignore-missing
```

On Windows, compare the output of this command with the matching line in
`checksums.txt`:

```powershell
Get-FileHash .\bmark-tui_<version>_windows_amd64.zip -Algorithm SHA256
```

Extract the archive, then put `bmark-tui` (or `bmark-tui.exe` on Windows)
somewhere on your `PATH`.

The release binaries are not code-signed. On macOS, Gatekeeper may block the
first run. You can allow it with:

```bash
xattr -d com.apple.quarantine ./bmark-tui
```

### Build from source

You need Go 1.26 or newer.

```bash
make build
./bmark-tui --version
```

This produces a single static binary at `./bmark-tui` in the repository root
(ignored by git). You can also install
it with:

```bash
go install github.com/fazaimron27/bmark-tui/cmd/bmark-tui@latest
```

Package manager installs (Homebrew, Scoop, etc.) are not provided at this
time.

### Upgrade an installed binary

If you installed a release binary, you can check for a newer release and
replace the binary in place:

```bash
bmark-tui upgrade --check
bmark-tui upgrade
```

`bmark-tui upgrade` downloads the archive for your platform, verifies its
SHA-256 checksum against the release's `checksums.txt`, and only then replaces
the running executable. If `bmark-tui` is installed in a read-only location or
managed by a package manager, the upgrade fails with a clear error instead of
trying to use `sudo`; update through your package manager or reinstall manually.

You can also upgrade from the terminal UI: press `u` to check, then `enter` (or
`y`) to confirm. Development builds (`dev`) are not upgraded automatically,
because they cannot be safely compared with release versions. After a
successful in-app upgrade, restart `bmark-tui` to use the new binary. If you
installed with `go install`, `bmark-tui upgrade` can replace the installed
binary, but the next `go install` will overwrite it again.

GitHub's release API is rate-limited for unauthenticated requests; if you hit
that limit, try again later or download the release manually.

## Quick start

```bash
# Add a bookmark
bmark-tui add gh https://github.com --tags work,dev

# Print its URL
bmark-tui get gh

# List bookmarks tagged "work", most visited first
bmark-tui list --tag work --sort visits --top 10

# Open it in your browser
bmark-tui open gh

# Open the terminal UI
bmark-tui
```

## Where your bookmarks are stored

By default, `bmark-tui` keeps your bookmarks in:

```
~/.config/bmark-tui/database.sqlite3
```

The folder is created automatically the first time it is needed. You can use a
different database with the `--db` flag or the `BMARK_TUI_DB_PATH` environment
variable.

The Elixir version uses `~/.config/bmark/database.sqlite3` instead, so the two
tools do not share a database by default. To use an existing Elixir database,
see [Migrating from the Elixir version](#migrating-from-the-elixir-version).

## Configuration

`bmark-tui` reads `.env` and `.env.local` from the current directory when it
starts. If the same variable appears in more than one place, the later source
wins:

1. `.env`
2. `.env.local`
3. Variables already set in your shell

See `.env.example` for an example file.

| Variable | What it does |
|---|---|
| `BMARK_TUI_DB_PATH` | Use a different database file |
| `TURSO_DATABASE_URL` | Your Turso database URL (`libsql://` is accepted and converted to `https://`; plaintext `http://` is only allowed for loopback hosts) |
| `TURSO_AUTH_TOKEN` | Your Turso access token |
| `BMARK_TUI_SYNC_KEY` | Optional passphrase for encrypting synced bookmarks |

The old Elixir variables `BMARK_DB_PATH` and `BMARK_SYNC_KEY` are not read by
`bmark-tui`; use the `BMARK_TUI_*` names above.

You can also pass `--db <path>` to any command, and `--version` prints the
version of the binary you are running.

## Command reference

Every command exits with status `0` when it succeeds and `1` when it fails.
Output is written to standard output, except for the clipboard message from
`bmark-tui get --json --copy`, which goes to standard error so the JSON output
stays clean.

Run `bmark-tui help` to see the built-in summary.

### Common examples

```bash
bmark-tui add gh https://github.com --tags work,dev
bmark-tui get gh
bmark-tui get gh --json
bmark-tui list
bmark-tui list --tag work --sort visits --top 10
bmark-tui list --search github --json
bmark-tui open gh
bmark-tui open --incognito gh
bmark-tui open --search github
bmark-tui edit gh --url https://github.com/fazaimron27/bmark-tui --tags dev --rename gh-bmark-tui
bmark-tui rm gh
bmark-tui rm --force gh
bmark-tui tags
bmark-tui backup --dir backups
bmark-tui export bookmarks.json
bmark-tui import bookmarks.json --mode upsert --dry-run
bmark-tui sync --dry-run
bmark-tui purge --dry-run
bmark-tui upgrade --check
bmark-tui upgrade
bmark-tui completion fish
```

### Commands

Short aliases are shown in parentheses.

| Command | What it does |
|---|---|
| `add` (`a`) | `bmark-tui add <short_alias> <original_url> [--tags <tags>]` — save a new bookmark. Tags are comma-separated; they are trimmed, lowercased, and deduplicated. Use `-T` as the short flag for `--tags`. |
| `edit` (`e`) | `bmark-tui edit <short_alias> [--url <url>] [--tags <tags>] [--rename <new_alias>]` — change a bookmark. At least one flag is required. Short flags: `-u`, `-T`, `-r`. |
| `get` (`g`) | `bmark-tui get <short_alias> [--json] [--copy]` — print the URL, print the bookmark as JSON, or copy the URL to the clipboard. Short flags: `-j`, `-c`. |
| `open` (`o`) | `bmark-tui open [--incognito] <short_alias>` or `bmark-tui open [--incognito] --search <text>` — open a bookmark in your browser. With `--search`, if several bookmarks match, you choose one from a numbered list. Short flags: `-i`, `-s`. |
| `rm` (`r`, `del`, `delete`) | `bmark-tui rm [--force] <short_alias>` — remove a bookmark. By default it is a soft delete, which syncs to your other devices. `--force` hard-deletes the local row without a tombstone, so if sync is configured, a copy on the remote can reappear on the next sync; use soft delete to remove across devices. Short flag: `-f`. |
| `list` (`ls`) | `bmark-tui list [--prefix <text>] [--tag <tag>] [--search <text>] [--top <count>] [--sort <field>] [--json]` — list bookmarks. Filters can be combined. `--sort` accepts `alias`, `visits`, `recent`, or `created`. Short flags: `-p`, `-T`, `-s`, `-t`, `-S`, `-j`. |
| `tags` (`tg`) | `bmark-tui tags [--json]` — list tags and how many bookmarks use each one. Short flag: `-j`. |
| `export` (`ex`) | `bmark-tui export <file_path>` — save all bookmarks to a JSON file. An existing file is overwritten. |
| `import` (`im`) | `bmark-tui import <file_path> [--mode <skip\|upsert>] [--dry-run]` — import bookmarks from JSON. `skip` leaves existing aliases alone; `upsert` updates them. `--dry-run` shows what would happen without writing anything. Short flags: `-m`, `-n`. |
| `backup` (`bk`) | `bmark-tui backup [--dir <directory>]` — save a timestamped JSON backup in `<directory>` (default: `backups`). Short flag: `-d`. |
| `sync` (`sy`) | `bmark-tui sync [--dry-run]` — sync with Turso. `--dry-run` shows the result without changing local or remote data. Short flag: `-n`. |
| `purge` (`pu`) | `bmark-tui purge [--dry-run]` — permanently remove bookmarks that were soft-deleted. If Turso is configured, both the remote and local copies are cleaned up; otherwise only the local database is cleaned up. Short flag: `-n`. |
| `upgrade` | `bmark-tui upgrade [--check]` — check for a newer release and, unless `--check` is passed, download it, verify the release checksum, and replace the running binary. |
| `tui` | `bmark-tui tui` — open the terminal UI. |
| `help` | `bmark-tui help` — show help. |
| `completion` (`c`) | `bmark-tui completion fish` — print a fish shell completion script. |

### JSON output for scripts

`bmark-tui get <alias> --json` prints one bookmark:

```json
{
  "short_alias": "gh",
  "original_url": "https://github.com",
  "tags": [
    "dev",
    "git"
  ],
  "visit_count": 3,
  "inserted_at": "2026-01-01T00:00:00",
  "updated_at": "2026-01-01T00:00:00"
}
```

`bmark-tui list --json` prints an array of the same objects.
`bmark-tui tags --json` prints objects like:

```json
[
  {
    "tag": "elixir",
    "count": 2
  }
]
```

Timestamps in bookmark JSON use UTC without a timezone suffix
(`YYYY-MM-DDTHH:MM:SS`). Export and backup files use a timestamp with a `Z`
suffix for `exported_at`. In export/backup files, `tags` is a comma-separated
string rather than an array:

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

## Terminal UI

### Starting the UI

Run `bmark-tui` with no arguments in an interactive terminal, or run
`bmark-tui tui`. Both open the full-screen interface.

- In a script, pipe, or other non-interactive session, `bmark-tui` prints help
  and exits with status `1` instead of waiting for input. `bmark-tui tui` prints
  `bmark-tui tui requires an interactive terminal` and exits with status `1`.
- The terminal must be at least 50 columns wide and 10 rows tall. Below that,
  `bmark-tui` shows a size warning and waits for you to resize the window.
- Mouse support is disabled, so normal terminal text selection and copy still
  work.
- Set `NO_COLOR=1` if you prefer no colors or text styling.
- The UI restores your terminal when you quit, press `ctrl+c`, or hit an error.

### Keys

Press `?` in the UI to see the same key list.

| Where | Key | Action |
|---|---|---|
| Anywhere | `?` | Show or hide help |
| Anywhere | `ctrl+c` | Cancel work in progress and quit |
| Anywhere | `q` | Quit, close a modal, or cancel a confirmation (types normally in text fields) |
| Anywhere | `esc` | Go back, cancel, or clear filters on the list |
| Bookmark list | `j` / `down`, `k` / `up` | Move down or up |
| Bookmark list | `g` / `home`, `G` / `end` | Jump to the first or last bookmark |
| Bookmark list | `enter` | Open the bookmark details |
| Bookmark list | `a`, `e`, `d` / `delete` | Add, edit, or delete a bookmark |
| Bookmark list | `/` | Search bookmarks as you type |
| Bookmark list | `p` | Filter by alias prefix |
| Bookmark list | `f` | Focus the Views sidebar (wide terminals) or open the Views picker (narrow) |
| Bookmark list | `h` / `left` | Focus the Views sidebar on wide terminals |
| Views sidebar | `j` / `k`, `g` / `G`, `enter`, `esc`, `l` / `right` / `tab` | Move, select, or return focus to the bookmark list |
| Bookmark list | `s` | Cycle sorting: alias, visits, recently updated, newest |
| Bookmark list | `c` | Clear search, prefix, and active view filters |
| Bookmark list | `r` | Refresh the list |
| Bookmark list | `S`, `P` | Open sync or purge |
| Bookmark list | `b`, `x`, `i` | Open backup, export, or import |
| Bookmark list or details | `u` | Check for updates and upgrade `bmark-tui` |
| List or details | `o`, `O` | Open in your browser normally or in private mode |
| List or details | `y` | Copy the URL to your clipboard |
| Details | `j` / `k` / arrow keys | Move to the next or previous bookmark |
| Details | `esc` / `backspace` / `h` / `left` | Go back to the list |
| Forms | `tab` / `shift+tab` | Move between fields |
| Forms | `enter` or `ctrl+s` | Save |
| Forms | `esc` | Cancel and discard changes |
| Delete confirmation | `enter` or `y`, `f`, `n` / `esc` / `q` | Confirm, switch to permanent delete, or cancel |
| Views picker / help | `j` / `k`, `page up` / `page down`, `enter`, `esc` | Move, select, or close |
| Sync / purge | `d`, `enter` (or `y` for purge), `esc` | Toggle preview mode, run, or cancel |
| Upgrade | `enter` or `y`, `esc` | Confirm the update or close/cancel |
| Import wizard | `m`, `enter`, `esc` | Switch skip/upsert mode, preview/confirm, or cancel |

### What each screen does

- **Bookmark list:** browse all bookmarks, with filters and sorting. The
  selected bookmark stays selected while the list refreshes or changes. On
  terminals at least 100 columns wide, a **Views** sidebar shows `All`,
  `Untagged`, and one view per tag. Views are filters over tags, not separate
  folders: a bookmark with multiple tags appears in each matching tag view and
  once in `All`. Narrower terminals use the `f` Views picker overlay instead.
- **Details:** see the full URL, tags, visit count, and timestamps for one
  bookmark, and open or copy it.
- **Add and edit forms:** show validation errors next to the field that needs
  attention. Edit can rename a bookmark and clear its tags by leaving the tags
  field empty.
- **Delete confirmation:** soft delete is the default. Press `f` to switch to a
  permanent delete.
- **Sync:** shows only the remote host name (never your token or passphrase),
  lets you preview with dry-run, shows progress, and can be cancelled with
  `esc`. If sync is not configured, it tells you what is missing.
- **Purge:** shows how many deleted bookmarks are waiting to be cleaned up,
  lets you preview with dry-run, and asks for confirmation before running.
- **Backup and export:** let you edit the destination path and paste a path in.
  Export overwrites an existing file, just like the command line.
- **Import wizard:** choose a file, preview what would change, switch between
  skip and upsert, then confirm. Cancelling before confirmation writes nothing.
- **Upgrade:** checks the latest published release, shows the current and
  latest versions, and asks for confirmation before downloading, verifying the
  checksum, and replacing the binary. After an in-app upgrade, restart
  `bmark-tui` to run the new version.
- **Help:** press `?` for the full key list.

The UI search box uses the same matching rules as `bmark-tui list --search`,
not the ranked search used by `bmark-tui open --search`. The UI shows all
matching bookmarks; `--top` is available only on the command line.

## Sync with Turso

To sync, set these environment variables (or put them in `.env` or
`.env.local`):

```bash
TURSO_DATABASE_URL=libsql://your-database.turso.io
TURSO_AUTH_TOKEN=your-token
BMARK_TUI_SYNC_KEY=your-optional-passphrase
```

Then preview and run a sync:

```bash
bmark-tui sync --dry-run
bmark-tui sync
```

- `bmark-tui sync --dry-run` checks what would change without writing anything
  to your local database or the remote database.
- `bmark-tui sync` merges changes from both sides. If two devices changed the
  same bookmark, the most recently updated version wins, and the higher visit
  count is kept. Deletions are synced too.
- `bmark-tui rm` marks a bookmark as deleted so the deletion reaches your
  other devices. `bmark-tui purge` permanently removes those deleted entries.
  If Turso is configured, purge cleans the remote first, then the local
  database.
- Use `https://` or `libsql://` for remote Turso URLs. Plaintext `http://` is
  rejected for non-loopback hosts so credentials and bookmark data are never
  sent unencrypted over a network (loopback HTTP remains available for local
  testing).
- If you turn on encryption after some bookmarks were already stored remotely
  in plain text, the next sync encrypts them.

### Encryption and privacy

When `BMARK_TUI_SYNC_KEY` is set, `bmark-tui` encrypts bookmark URLs and tags
before sending them to Turso. Your passphrase is never sent to the server.

The encryption format matches the Elixir version of `bmark`, including the
original key derivation details. That means both tools can read the same
encrypted remote database when they use the same passphrase and remote URL.
Use `BMARK_TUI_SYNC_KEY` for `bmark-tui` and `BMARK_SYNC_KEY` for Elixir
`bmark`. Under the hood, it uses AES-256-GCM and an Argon2id-derived key.

What stays private and what does not:

- **Encrypted:** `original_url` and `tags`
- **Visible to Turso:** `short_alias`, `visit_count`, `inserted_at`,
  `updated_at`, `deleted_at` (deletion markers), plus database structure and
  row counts
- **Not encrypted locally:** your local database file and JSON backups/exports
  are stored in plain text. `bmark-tui` restricts the database, backup
  directory, and backup files to owner-only permissions, but you should still
  use disk encryption and protect copies.

Important:

- If you lose `BMARK_TUI_SYNC_KEY`, encrypted URLs and tags in the remote
  database cannot be recovered. There is no recovery key or backdoor.
- You cannot change the passphrase in place. Switching to a new passphrase
  requires a new remote database or a separate migration.
- A wrong passphrase or tampered remote data fails to decrypt and returns an
  error without showing partial data.

See [`SECURITY.md`](SECURITY.md) for more about security and how to report a
problem.

## Backup, export, and import

- `bmark-tui export <file>` writes all bookmarks to a JSON file and overwrites
  the file if it already exists.
- `bmark-tui backup --dir <folder>` writes the same kind of file with a
  timestamped name such as `bmark-tui-backup-20261224-100000.json` (UTC time).
  The default folder is `backups`. If that filename already exists, a suffix
  such as `-2` is added before `.json` so earlier backups are not overwritten.
- Backup and export files are written atomically with owner-only (`0600`)
  permissions, and newly created backup/export directories use `0700`.
- `bmark-tui import <file>` accepts either a JSON array of bookmarks or an
  object with a `links` array, including files created by `export` or `backup`.

Import modes:

- `--mode skip` (default) keeps existing bookmarks with the same alias.
- `--mode upsert` updates existing bookmarks with the new values.
- `--dry-run` shows a preview and counts without changing your database.

Malformed entries and invalid files produce clear error messages instead of
crashing. Import files are limited to 64 MiB. During a real import, the changes
are applied together, so a failure does not leave a half-finished import.

## Migrating from the Elixir version

`bmark-tui` can read data written by the Elixir version of `bmark`, and both
tools can share the same Turso remote database. Because `bmark-tui` uses its
own command name, database path, and environment variables, you need to point
it at your existing data and rename the passphrase variable once.

Basic steps:

1. **Back up first.** While the Elixir version is not running, run
   `mix bmark backup` and copy your database file.
2. **Choose where `bmark-tui` will keep its database.**
   - Recommended: copy the old database to the new default location
     `~/.config/bmark-tui/database.sqlite3` while the Elixir version is
     stopped. This keeps the original file untouched as a backup.
   - Or keep the old file where it is and pass
     `bmark-tui --db ~/.config/bmark/database.sqlite3` (or set
     `BMARK_TUI_DB_PATH`). Do not run both tools as writers on the same file at
     the same time.
3. **Update your environment for sync.** Set `TURSO_DATABASE_URL` and
   `TURSO_AUTH_TOKEN` as before, and copy the old `BMARK_SYNC_KEY` value into
   `BMARK_TUI_SYNC_KEY`. The old variable name is not read by `bmark-tui`.
4. **Install the new binary** and check that it can read your data:
   `bmark-tui list`, `bmark-tui get <alias>`, and
   `bmark-tui export check.json`.
5. **Check sync without changing anything:** `bmark-tui sync --dry-run`.
6. **Stop using `mix bmark`** and start using `bmark-tui`. Update shell aliases,
   wrappers, and fish completion. Do not run both versions as writers on the
   same database file at the same time.
7. **Run a real sync** when you are ready: `bmark-tui sync`. If you use
   encryption, confirm another device using the same passphrase can still read
   your bookmarks.

If you need to go back, stop using `bmark-tui` and run the Elixir version
again. It can read the database written by `bmark-tui`; use the same passphrase
in `BMARK_SYNC_KEY`. If you copied the old database to the new default path
and want Elixir to see changes made by `bmark-tui`, copy the new database back
to `~/.config/bmark/database.sqlite3` while both tools are stopped. Only restore
your pre-migration backup if you suspect the database is damaged, because
restoring it discards changes made after you switched.

For the full checklist, including rollback details, see
[`MIGRATION.md`](MIGRATION.md).

### Differences from the Elixir version

Most behavior is the same, but there are a few intentional changes:

- The binary is named `bmark-tui` instead of `mix bmark`. It uses
  `~/.config/bmark-tui/database.sqlite3`, `BMARK_TUI_DB_PATH`,
  `BMARK_TUI_SYNC_KEY`, and the `bmark-tui-backup-` filename prefix. Old
  Elixir defaults are not read automatically, so the two tools can coexist.
- Existing databases, exports, and encrypted remotes remain compatible when
  opened explicitly, copied, imported, or synced with the same passphrase.
- There is a new `tui` command, and running `bmark-tui` with no arguments
  opens the terminal UI when you are in an interactive terminal.
- `--db` and `--version` are available.
- `sync --dry-run` and `purge --dry-run` never create or change remote
  database structure.
- If you enable encryption while plain-text bookmarks already exist remotely,
  they are encrypted on the next sync.
- `bmark-tui get --json --copy` keeps JSON output clean by writing the
  clipboard message to standard error.
- Restore hints are properly quoted for your shell, and wildcard characters in
  filters are treated as literal text.
- Malformed import entries and unexpected sync data produce clean errors
  instead of crashes.
- Table and UI widths handle wide characters (such as CJK text and emoji)
  properly.
- The terminal UI lets you clear tags in the edit form, has mouse support
  disabled, uses list-style search matching, and allows export to overwrite
  files without an extra prompt.
- Fish completion emits only the `bmark-tui` command surface, with no legacy
  `mix bmark` entries.

See [`CHANGELOG.md`](CHANGELOG.md) for the full list.

## Troubleshooting

**`bmark-tui tui requires an interactive terminal`**  
Run `bmark-tui` from a normal terminal, not from a pipe, script, or CI job.

**`Terminal too small (need at least 50x10)`**  
Make your terminal window larger. The UI updates when you resize it.

**Sync says it is not configured**  
Set `TURSO_DATABASE_URL` and `TURSO_AUTH_TOKEN`, and make sure the values are
available to the process (check `.env`, `.env.local`, and your shell
environment).

**Sync reports an encrypted remote or wrong passphrase**  
Set `BMARK_TUI_SYNC_KEY` to the passphrase used when the remote database was
encrypted. If the key is wrong, decryption fails; check for typos or extra
spaces. If you migrated from Elixir `bmark`, copy the old `BMARK_SYNC_KEY` value
into `BMARK_TUI_SYNC_KEY`.

**Sync returns HTTP 401 or 403**  
Your Turso token is missing, expired, or does not have permission. Create a new
token and update `TURSO_AUTH_TOKEN`.

**Other sync errors**  
Check the remote URL, your network connection, and any details included in the
error message. `libsql://` URLs are converted to `https://` automatically.

**Opening a link or copying to the clipboard fails**  
`bmark-tui` uses your system's browser and clipboard tools (`xdg-open`, `open`,
Windows launchers, `wl-copy`/`xclip`, `pbcopy`, `clip`). On a headless machine
or over SSH, install the needed helper or expect an error message. The program
will not crash.

**The terminal looks strange after closing the UI**  
`bmark-tui` restores the terminal when it exits normally, on `ctrl+c`, and on
errors. If the process was killed from outside, run `reset` or open a new
terminal window.

**The database is busy or locked**  
Wait for any running sync, purge, or slow operation to finish. Never run the
Elixir and Go versions as writers on the same database file at the same time.

**Upgrade fails with permission denied**

`bmark-tui` will not use `sudo` to replace itself. If the binary is in a
system-owned or package-managed location, update it through your package
manager or reinstall the release manually somewhere writable.

**Upgrade check says the GitHub API rate limit was exceeded**

GitHub limits unauthenticated release API requests. Try again later, or
download the release archive manually from the GitHub Releases page.

**macOS says the app cannot be opened**  
Downloaded binaries are not signed. Try:

```bash
xattr -d com.apple.quarantine ./bmark-tui
```

## Shell completion

Generate fish completions with:

```fish
bmark-tui completion fish > ~/.config/fish/completions/bmark-tui.fish
```

The generated script completes only `bmark-tui` commands and flags. It does
not include the old `mix bmark` commands.

## More documentation

- [`CHANGELOG.md`](CHANGELOG.md) — release history and intentional changes
- [`MIGRATION.md`](MIGRATION.md) — switching from the Elixir version and rolling back
- [`SECURITY.md`](SECURITY.md) — security model and vulnerability reporting
- [`RELEASING.md`](RELEASING.md) — release checklist, tagging, and verification
- [`CONTRIBUTING.md`](CONTRIBUTING.md) — development setup, project layout, and testing

## Development

If you want to build or contribute:

```bash
make build             # build a static binary at ./bmark-tui
make test              # run the test suite
make test-race         # run tests with the race detector
make smoke             # run binary smoke tests
make lint              # check formatting, vet, and lint
make fmt               # format Go code
make compat-vectors    # regenerate compatibility fixtures from ../bmark
make compat-verify     # verify Go output against the Elixir version
make release-snapshot  # test a local release build
```

See [`CONTRIBUTING.md`](CONTRIBUTING.md) for package layout, compatibility
requirements, and test conventions.

## License

MIT — see [`LICENSE`](LICENSE).
