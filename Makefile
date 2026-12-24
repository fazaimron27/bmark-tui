ELIXIR_REPO ?= ../bmark
INTEROP_DIR ?= /tmp/bmark-tui-interop
GORELEASER ?= goreleaser

.PHONY: build test test-race smoke lint fmt compat-vectors compat-verify release-snapshot

build:
	CGO_ENABLED=0 go build -trimpath -o bin/bmark-tui ./cmd/bmark-tui

test:
	go test ./...

test-race:
	go test -race ./...

smoke:
	go test -tags=smoke -count=1 ./test/smoke

lint:
	test -z "$$(gofmt -l .)"
	go vet ./...
	golangci-lint run

fmt:
	gofmt -w .

compat-vectors:
	cd $(ELIXIR_REPO) && GO_COMPAT_DIR=$(abspath testdata/compat) MIX_ENV=test mix run --no-start $(abspath testdata/compat/scripts/gen_go_compat_vectors.exs)

compat-verify:
	rm -rf $(INTEROP_DIR)
	go run ./internal/compat/cmd/compatgen -out $(INTEROP_DIR)
	cd $(ELIXIR_REPO) && MIX_ENV=test mix run --no-start $(abspath testdata/compat/scripts/verify_go_interop.exs) $(INTEROP_DIR)

release-snapshot:
	$(GORELEASER) release --snapshot --clean
	@bin=$$(find dist -type f -path '*linux_amd64*/bmark-tui' | head -n 1); \
	if [ -z "$$bin" ]; then echo "release snapshot: linux amd64 binary not found" >&2; exit 1; fi; \
	"$$bin" --version; \
	if command -v file >/dev/null 2>&1; then \
		file "$$bin"; \
		file "$$bin" | grep -q "statically linked" || { echo "release snapshot: binary is not static" >&2; exit 1; }; \
	fi; \
	tmp=$$(mktemp -d); \
	trap 'rm -rf "$$tmp"' EXIT; \
	"$$bin" --db "$$tmp/db.sqlite3" add release https://example.com --tags smoke; \
	"$$bin" --db "$$tmp/db.sqlite3" get release --json >/dev/null; \
	echo "release snapshot smoke OK: $$bin"
