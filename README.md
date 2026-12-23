# bmark-tui

Go port of [bmark](https://github.com/fazaimron27/bmark) with an interactive
TUI, while preserving the existing CLI, SQLite database, Turso sync protocol,
and client-side encryption format.

This repository is currently in the Phase 1 foundation stage. The full
implementation plan lives in [`docs/go-port/`](docs/go-port/README.md).

## Build and test

Requires Go 1.26+.

```bash
go build ./...
go test ./...
go vet ./...
gofmt -l .
make build        # bin/bmark
./bin/bmark --version
./bin/bmark help
```

## License

MIT — see [`LICENSE`](LICENSE).

## Configuration

Environment files `.env` and `.env.local` are loaded at startup with precedence
`.env` < `.env.local` < real process environment. See `.env.example` for Turso
sync, encryption, and optional `BMARK_DB_PATH` variables.

The default SQLite path is `~/.config/bmark/database.sqlite3` on every OS for
drop-in compatibility with the Elixir implementation.

## Planning documents

- [`docs/go-port/00-decisions-and-research.md`](docs/go-port/00-decisions-and-research.md)
- [`docs/go-port/01-foundations.md`](docs/go-port/01-foundations.md)
- [`docs/go-port/02-data-layer.md`](docs/go-port/02-data-layer.md)
- [`docs/go-port/03-cli-parity.md`](docs/go-port/03-cli-parity.md)
- [`docs/go-port/04-sync-crypto.md`](docs/go-port/04-sync-crypto.md)
- [`docs/go-port/05-tui.md`](docs/go-port/05-tui.md)
- [`docs/go-port/06-testing-release.md`](docs/go-port/06-testing-release.md)
- [`docs/go-port/07-parity-checklist.md`](docs/go-port/07-parity-checklist.md)
