# Security

## Reporting a vulnerability

Please report security issues privately through the repository's GitHub
Security Advisories ("Report a vulnerability") rather than opening a public
issue. Include reproduction steps, affected version/commit, and whether data
confidentiality or integrity is at risk. Do not include real credentials,
sync tokens, passphrases, or personal bookmarks in reports or fixtures.

## Sync and encryption model

- `TURSO_DATABASE_URL`, `TURSO_AUTH_TOKEN`, and `BMARK_TUI_SYNC_KEY` are read from
  the process environment (after `.env`/`.env.local`). Keep `.env` and
  `.env.local` out of version control and restrict their file permissions.
- When `BMARK_TUI_SYNC_KEY` is set, only `original_url` and `tags` are encrypted
  client-side using AES-256-GCM in a `bm1:` envelope, with a key derived from
  the passphrase using Argon2id (t=3, m=64 MiB, p=1, hashlen 32 → lowercase
  hex digest → SHA-256). The envelope and derivation (including the original
  `bmark.turso.sync/v1` salt) are compatible with the Elixir implementation, so
  an encrypted remote can be shared by setting the same passphrase in
  `BMARK_TUI_SYNC_KEY` (this tool) and `BMARK_SYNC_KEY` (Elixir `bmark`).
- The following remote metadata remains visible to the remote operator:
  `short_alias`, `visit_count`, `inserted_at`, `updated_at`, and
  `deleted_at` (tombstones). Remote schema operations and row counts are also
  observable.
- Losing `BMARK_TUI_SYNC_KEY` makes encrypted remote `original_url`/`tags` values
  unrecoverable. There is no backdoor or key escrow. Neither implementation
  supports changing the passphrase in place; re-encryption would require a new
  remote or a separate migration.
- Wrong keys, tampered envelopes, and mismatched AAD (alias/field) fail
  decryption without returning partial plaintext.
- The local SQLite database is not encrypted by `bmark-tui`. Protect it with
  operating-system file permissions and disk encryption.
- Backups/exports contain plaintext bookmarks (including tags) and should be
  protected accordingly.

## Supported versions

Security fixes are provided for the latest v1.x release.
