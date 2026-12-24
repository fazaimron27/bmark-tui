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
- Plaintext `http://` Turso URLs are rejected unless the host is loopback
  (`localhost`, `127.0.0.0/8`, or `::1`), so credentials and bookmark data are
  not sent unencrypted over a network. Use `https://` or `libsql://` for remote
  databases.
- The local SQLite database is not encrypted by `bmark-tui`, but the database
  file, WAL/SHM sidecars, and its directory are restricted to owner-only
  permissions (`0600`/`0700`). Protect the machine and disk with OS account
  controls and disk encryption.
- Backups/exports contain plaintext bookmarks (including tags). Backup files
  are written atomically with owner-only (`0600`) permissions in an owner-only
  directory, and imports are capped at 64 MiB. Protect copies accordingly.

## Update trust model

- `bmark-tui upgrade` and the TUI's `u` action fetch release metadata from the
  public GitHub Releases API over HTTPS. Requests are unauthenticated and
  therefore subject to GitHub's rate limits.
- The platform archive and `checksums.txt` are downloaded from the same GitHub
  release over HTTPS. The archive's SHA-256 digest must match the entry in
  `checksums.txt` before the running executable is replaced; a mismatch,
  missing asset, extraction error, or cancellation leaves the existing binary
  untouched. Download and decompressed archive sizes are capped.
- Release archives and `checksums.txt` are not code-signed. Trust is anchored in
  the GitHub repository account, TLS, and release provenance attestations
  published by the release workflow. You can verify an archive with
  `gh attestation verify <archive> --repo fazaimron27/bmark-tui`.
- Development builds and unparseable versions are reported but never
  self-updated, and the updater never downgrades to an older release.

## Supported versions

Security fixes are provided for the latest 0.x release.
