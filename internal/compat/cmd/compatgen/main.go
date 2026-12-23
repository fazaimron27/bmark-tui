// Command compatgen writes reverse-interop fixtures for the Elixir verifier.
//
// Usage (from the Go repository root):
//
//	go run ./internal/compat/cmd/compatgen -out /tmp/bmark-interop
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/fazaimron27/bmark-tui/internal/compat"
)

func main() {
	outDir := flag.String("out", "", "directory to write go_db.sqlite3, go_crypto.json, and go_hrana.json")
	flag.Parse()
	if *outDir == "" {
		fmt.Fprintln(os.Stderr, "usage: compatgen -out <dir>")
		os.Exit(2)
	}
	if err := compat.Generate(*outDir); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("wrote go_db.sqlite3, go_crypto.json, go_hrana.json to %s\n", *outDir)
}
