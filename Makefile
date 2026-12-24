.PHONY: build test test-race lint fmt compat-vectors release-snapshot

build:
	CGO_ENABLED=0 go build -trimpath -o bin/bmark ./cmd/bmark

test:
	go test ./...

test-race:
	go test -race ./...

lint:
	test -z "$$(gofmt -l .)"
	go vet ./...
	golangci-lint run

fmt:
	gofmt -w .

compat-vectors:
	@echo "Compatibility vectors are generated from the Elixir reference repo; see docs/go-port/06-testing-release.md."

release-snapshot:
	goreleaser release --snapshot --clean
