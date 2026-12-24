// Command bmark-tui is the CLI and TUI entrypoint for the local bookmark manager.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/fazaimron27/bmark-tui/internal/cli"
	"github.com/fazaimron27/bmark-tui/internal/config"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run loads environment files and configuration, then delegates to the CLI.
// It contains no business logic; exit codes are owned by cli.Execute.
func run(args []string, stdout, stderr io.Writer) int {
	if err := config.LoadEnv(); err != nil {
		_, _ = fmt.Fprintf(stderr, "Failed to load environment: %v\n", err)
		return 1
	}

	cfg, err := config.Load()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "Failed to load configuration: %v\n", err)
		return 1
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	deps := cli.DefaultDeps(cfg)
	deps.Stdout = stdout
	deps.Stderr = stderr

	return cli.Execute(ctx, args, deps)
}
