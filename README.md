# bmark

`bmark` is a bookmark manager for your terminal. Save links under short names,
tag and search them, open them in your browser, and optionally keep them in
sync across machines with Turso.

You can use it as a regular command-line tool or launch a full-screen terminal
interface by running `bmark` with no arguments.

If you already use the Elixir version of `bmark`, this version is a drop-in
replacement: it uses the same database file, backup files, sync service, and
encryption format.

## What you can do

- Save links with short aliases and tags
- Search, filter, and sort your bookmarks
- Open links in your normal or private browser window
- Copy URLs to the clipboard
- Manage everything from a keyboard-driven terminal UI
- Back up, export, and import your bookmarks as JSON
- Sync with Turso, with optional end-to-end encryption
- Remove bookmarks softly (so deletions sync to other devices) or permanently

## Install

### Download a release

Download the archive for your system from the GitHub Releases page:

- Linux: `bmark_<version>_Linux_x86_64.tar.gz` or `..._Linux_arm64.tar.gz`
- macOS: `bmark_<version>_Darwin_x86_64.tar.gz` or `..._Darwin_arm64.tar.gz`
- Windows: `bmark_<version>_Windows_x86_64.zip` or `..._Windows_arm64.zip`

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
Get-FileHash .\bmark_<version>_Windows_x86_64.zip -Algorithm SHA256
```

Extract the archive, then put `bmark` (or `bmark.exe` on Windows) somewhere on
your `PATH`.

The release binaries are not code-signed. On macOS, Gatekeeper may block the
first run. You can allow it with:

```bash
xattr -d com.apple.quarantine ./bmark
```

### Build from source

You need Go 1.26 or newer.

```bash
make build
./bin/bmark --version
```

This produces a single static binary at `bin/bmark`. You can also install it
with:

```bash
go install github.com/fazaimron27/bmark-tui/cmd/bmark@latest
```

Package manager installs (Homebrew, Scoop, etc.) are not provided at this
time.

## Quick start

```bash
# Add a bookmark
bmark add gh https://github.com --tags work,dev

# Print its URL
bmark get gh

# List bookmarks tagged "work", most visited first
bmark list --tag work --sort visits --top 10

# Open it in your browser
bmark open gh

# Open the terminal UI
bmark
```

## Where your bookmarks are stored

By default, `bmark` keeps your bookmarks in:

```
~/.config/bmark/database.sqlite3
```

The folder is created automatically the first time it is needed. You can use a
different database with the `--db` flag or the `BMARK_DB_PATH` environment
variable.

## Configuration

`bmark` reads `.env` and `.env.local` from the current directory when it
starts. If the same variable appears in more than one place, the later source
wins:

1. `.env`
2. `.env.local`
3. Variables already set in your shell

See `.env.example` for an example file.

| Variable | What it does |
|---|---|
| `BMARK_DB_PATH` | Use a different database file |
| `TURSO_DATABASE_URL` | Your Turso database URL (`libsql://` is accepted and converted to `https://`) |
| `TURSO_AUTH_TOKEN` | Your Turso access token |
| `BMARK_SYNC_KEY` | Optional passphrase for encrypting synced bookmarks |

You can also pass `--db <path>` to any command, and `--version` prints the
version of the binary you are running.

## Command reference

Every command exits with status `0` when it succeeds and `1` when it fails.
Output is written to standard output, except for the clipboard message from
`bmark get --json --copy`, which goes to standard error so the JSON output
stays clean.

Run `bmark help` to see the built-in summary.

### Common examples

```bash
bmark add gh https://github.com --tags work,dev
bmark get gh
bmark get gh --json
bmark list
bmark list --tag work --sort visits --top 10
bmark list --search github --json
bmark open gh
bmark open --incognito gh
bmark open --search github
bmark edit gh --url https://github.com/fazaimron27/bmark --tags dev --rename gh-bmark
bmark rm gh
bmark rm --force gh
bmark tags
bmark backup --dir backups
bmark export bookmarks.json
bmark import bookmarks.json --mode upsert --dry-run
bmark sync --dry-run
bmark purge --dry-run
bmark completion fish
```

### Commands

Short aliases are shown in parentheses.

| Command | What it does |
|---|---|
| `add` (`a`) | `bmark add <short_alias> <original_url> [--tags <tags>]` — save a new bookmark. Tags are comma-separated; they are trimmed, lowercased, and deduplicated. Use `-T` as the short flag for `--tags`. |
| `edit` (`e`) | `bmark edit <short_alias> [--url <url>] [--tags <tags>] [--rename <new_alias>]` — change a bookmark. At least one flag is required. Short flags: `-u`, `-T`, `-r`. |
| `get` (`g`) | `bmark get <short_alias> [--json] [--copy]` — print the URL, print the bookmark as JSON, or copy the URL to the clipboard. Short flags: `-j`, `-c`. |
| `open` (`o`) | `bmark open [--incognito] <short_alias>` or `bmark open [--incognito] --search <text>` — open a bookmark in your browser. With `--search`, if several bookmarks match, you choose one from a numbered list. Short flags: `-i`, `-s`. |
| `rm` (`r`, `del`, `delete`) | `bmark rm [--force] <short_alias>` — remove a bookmark. By default it is a soft delete, which syncs to your other devices. `--force` deletes it permanently right away. Short flag: `-f`. |
| `list` (`ls`) | `bmark list [--prefix <text>] [--tag <tag>] [--search <text>] [--top <count>] [--sort <field>] [--json]` — list bookmarks. Filters can be combined. `--sort` accepts `alias`, `visits`, `recent`, or `created`. Short flags: `-p`, `-T`, `-s`, `-t`, `-S`, `-j`. |
| `tags` (`tg`) | `bmark tags [--json]` — list tags and how many bookmarks use each one. Short flag: `-j`. |
| `export` (`ex`) | `bmark export <file_path>` — save all bookmarks to a JSON file. An existing file is overwritten. |
| `import` (`im`) | `bmark import <file_path> [--mode <skip\|upsert>] [--dry-run]` — import bookmarks from JSON. `skip` leaves existing aliases alone; `upsert` updates them. `--dry-run` shows what would happen without writing anything. Short flags: `-m`, `-n`. |
| `backup` (`bk`) | `bmark backup [--dir <directory>]` — save a timestamped JSON backup in `<directory>` (default: `backups`). Short flag: `-d`. |
| `sync` (`sy`) | `bmark sync [--dry-run]` — sync with Turso. `--dry-run` shows the result without changing local or remote data. Short flag: `-n`. |
| `purge` (`pu`) | `bmark purge [--dry-run]` — permanently remove bookmarks that were soft-deleted. If Turso is configured, both the remote and local copies are cleaned up; otherwise only the local database is cleaned up. Short flag: `-n`. |
| `tui` | `bmark tui` — open the terminal UI. |
| `help` | `bmark help` — show help. |
| `completion` (`c`) | `bmark completion fish` — print a fish shell completion script. |

### JSON output for scripts

`bmark get <alias> --json` prints one bookmark:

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

`bmark list --json` prints an array of the same objects. `bmark tags --json`
prints objects like:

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

Run `bmark` with no arguments in an interactive terminal, or run `bmark tui`.
Both open the full-screen interface.

- In a script, pipe, or other non-interactive session, `bmark` prints help and
  exits with status `1` instead of waiting for input. `bmark tui` prints
  `bmark tui requires an interactive terminal` and exits with status `1`.
- The terminal must be at least 50 columns wide and 10 rows tall. Below that,
  `bmark` shows a size warning and waits for you to resize the window.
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
| Bookmark list | `f` | Filter by tag |
| Bookmark list | `s` | Cycle sorting: alias, visits, recently updated, newest |
| Bookmark list | `c` | Clear search and filters |
| Bookmark list | `r` | Refresh the list |
| Bookmark list | `S`, `P` | Open sync or purge |
| Bookmark list | `b`, `x`, `i` | Open backup, export, or import |
| List or details | `o`, `O` | Open in your browser normally or in private mode |
| List or details | `y` | Copy the URL to your clipboard |
| Details | `j` / `k` / arrow keys | Move to the next or previous bookmark |
| Details | `esc` / `backspace` / `h` / `left` | Go back to the list |
| Forms | `tab` / `shift+tab` | Move between fields |
| Forms | `enter` or `ctrl+s` | Save |
| Forms | `esc` | Cancel and discard changes |
| Delete confirmation | `enter` or `y`, `f`, `n` / `esc` / `q` | Confirm, switch to permanent delete, or cancel |
| Tag picker / help | `j` / `k`, `page up` / `page down`, `enter`, `esc` | Move, select, or close |
| Sync / purge | `d`, `enter` (or `y` for purge), `esc` | Toggle preview mode, run, or cancel |
| Import wizard | `m`, `enter`, `esc` | Switch skip/upsert mode, preview/confirm, or cancel |

### What each screen does

- **Bookmark list:** browse all bookmarks, with filters and sorting. The
  selected bookmark stays selected while the list refreshes or changes.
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
- **Help:** press `?` for the full key list.

The UI search box uses the same matching rules as `bmark list --search`, not
the ranked search used by `bmark open --search`. The UI shows all matching
bookmarks; `--top` is available only on the command line.

## Sync with Turso

To sync, set these environment variables (or put them in `.env` or
`.env.local`):

```bash
TURSO_DATABASE_URL=libsql://your-database.turso.io
TURSO_AUTH_TOKEN=your-token
BMARK_SYNC_KEY=your-optional-passphrase
```

Then preview and run a sync:

```bash
bmark sync --dry-run
bmark sync
```

- `bmark sync --dry-run` checks what would change without writing anything to
  your local database or the remote database.
- `bmark sync` merges changes from both sides. If two devices changed the same
  bookmark, the most recently updated version wins, and the higher visit count
  is kept. Deletions are synced too.
- `bmark rm` marks a bookmark as deleted so the deletion reaches your other
  devices. `bmark purge` permanently removes those deleted entries. If Turso
  is configured, purge cleans the remote first, then the local database.
- If you turn on encryption after some bookmarks were already stored remotely
  in plain text, the next sync encrypts them.

### Encryption and privacy

When `BMARK_SYNC_KEY` is set, `bmark` encrypts bookmark URLs and tags before
sending them to Turso. Your passphrase is never sent to the server.

The encryption format matches the Elixir version of `bmark`, so both versions
can read the same encrypted remote database when given the same passphrase.
Under the hood, it uses AES-256-GCM and an Argon2id-derived key.

What stays private and what does not:

- **Encrypted:** `original_url` and `tags`
- **Visible to Turso:** `short_alias`, `visit_count`, `inserted_at`,
  `updated_at`, `deleted_at` (deletion markers), plus database structure and
  row counts
- **Not encrypted locally:** your local database file and JSON backups/exports
  are stored in plain text. Protect them with file permissions or disk
  encryption.

Important:

- If you lose `BMARK_SYNC_KEY`, encrypted URLs and tags in the remote database
  cannot be recovered. There is no recovery key or backdoor.
- You cannot change the passphrase in place. Switching to a new passphrase
  requires a new remote database or a separate migration.
- A wrong passphrase or tampered remote data fails to decrypt and returns an
  error without showing partial data.

See [`SECURITY.md`](SECURITY.md) for more about security and how to report a
problem.

## Backup, export, and import

- `bmark export <file>` writes all bookmarks to a JSON file and overwrites the
  file if it already exists.
- `bmark backup --dir <folder>` writes the same kind of file with a timestamped
  name such as `bmark-backup-20261224-100000.json` (UTC time). The default
  folder is `backups`.
- `bmark import <file>` accepts either a JSON array of bookmarks or an object
  with a `links` array, including files created by `export` or `backup`.

Import modes:

- `--mode skip` (default) keeps existing bookmarks with the same alias.
- `--mode upsert` updates existing bookmarks with the new values.
- `--dry-run` shows a preview and counts without changing your database.

Malformed entries and invalid files produce clear error messages instead of
crashing. During a real import, the changes are applied together, so a failure
does not leave a half-finished import.

## Migrating from the Elixir version

This version is designed so you can switch without re-exporting your data. It
uses the same default database location, database layout, backup/export format,
Turso sync format, and encryption format as the Elixir version.

Basic steps:

1. **Back up first.** While `bmark` is not running, run the Elixir version's
   `mix bmark backup` and copy your database file.
2. **Install the new binary** and check that it can read your data:
   `bmark list`, `bmark get <alias>`, and `bmark export check.json`.
3. **Check sync without changing anything:** `bmark sync --dry-run`.
4. **Stop using `mix bmark`** and start using `bmark`. Do not run the Elixir
   and Go versions against the same database file at the same time.
5. **Run a real sync** when you are ready: `bmark sync`. If you use
   encryption, confirm another device using the same passphrase can still read
   your bookmarks.

If you need to go back, stop using the Go binary and run the Elixir version
again. It can read the database written by the Go version. Only restore your
pre-migration copy if you suspect the database is damaged, because restoring
it discards changes made after you switched.

For the full checklist, including rollback details, see
[`MIGRATION.md`](MIGRATION.md).

### Differences from the Elixir version

Most behavior is the same, but there are a few intentional changes:

- The binary is called `bmark` instead of `mix bmark`. Help text and restore
  hints use `bmark`.
- There is a new `tui` command, and running `bmark` with no arguments opens
  the terminal UI when you are in an interactive terminal.
- `--db` and `--version` are available.
- `sync --dry-run` and `purge --dry-run` never create or change remote
  database structure.
- If you enable encryption while plain-text bookmarks already exist remotely,
  they are encrypted on the next sync.
- `bmark get --json --copy` keeps JSON output clean by writing the clipboard
  message to standard error.
- Restore hints are properly quoted for your shell, and wildcard characters in
  filters are treated as literal text.
- Malformed import entries and unexpected sync data produce clean errors
  instead of crashes.
- Table and UI widths handle wide characters (such as CJK text and emoji)
  properly.
- The terminal UI lets you clear tags in the edit form, has mouse support
  disabled, uses list-style search matching, and allows export to overwrite
  files without an extra prompt.
- Fish completion includes both the old `mix bmark` commands and the new
  `bmark` commands during the transition.

See [`CHANGELOG.md`](CHANGELOG.md) for the full list.

## Troubleshooting

**`bmark tui requires an interactive terminal`**  
Run `bmark` from a normal terminal, not from a pipe, script, or CI job.

**`Terminal too small (need at least 50x10)`**  
Make your terminal window larger. The UI updates when you resize it.

**Sync says it is not configured**  
Set `TURSO_DATABASE_URL` and `TURSO_AUTH_TOKEN`, and make sure the values are
available to the process (check `.env`, `.env.local`, and your shell
environment).

**Sync reports an encrypted remote or wrong passphrase**  
Set `BMARK_SYNC_KEY` to the passphrase used when the remote database was
encrypted. If the key is wrong, decryption fails; check for typos or extra
spaces.

**Sync returns HTTP 401 or 403**  
Your Turso token is missing, expired, or does not have permission. Create a new
token and update `TURSO_AUTH_TOKEN`.

**Other sync errors**  
Check the remote URL, your network connection, and any details included in the
error message. `libsql://` URLs are converted to `https://` automatically.

**Opening a link or copying to the clipboard fails**  
`bmark` uses your system's browser and clipboard tools (`xdg-open`, `open`,
Windows launchers, `wl-copy`/`xclip`, `pbcopy`, `clip`). On a headless machine
or over SSH, install the needed helper or expect an error message. The program
will not crash.

**The terminal looks strange after closing the UI**  
`bmark` restores the terminal when it exits normally, on `ctrl+c`, and on
errors. If the process was killed from outside, run `reset` or open a new
terminal window.

**The database is busy or locked**  
Wait for any running sync, purge, or slow operation to finish. Never run the
Elixir and Go versions as writers on the same database file at the same time.

**macOS says the app cannot be opened**  
Downloaded binaries are not signed. Try:

```bash
xattr -d com.apple.quarantine ./bmark
```

## Shell completion

Generate fish completions with:

```fish
bmark completion fish > ~/.config/fish/completions/bmark.fish
```

The generated script currently supports both `bmark` and the old `mix bmark`
commands so you can switch over gradually.

## More documentation

- [`CHANGELOG.md`](CHANGELOG.md) — release history and intentional changes
- [`MIGRATION.md`](MIGRATION.md) — switching from the Elixir version and rolling back
- [`SECURITY.md`](SECURITY.md) — security model and vulnerability reporting
- [`CONTRIBUTING.md`](CONTRIBUTING.md) — development setup, project layout, and testing

## Development

If you want to build or contribute:

```bash
make build             # build a static binary at bin/bmark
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
