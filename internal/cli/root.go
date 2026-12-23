// Package cli implements the bmark command-line interface.
//
// Phase 1 provides the root command skeleton, dependency wiring, and error
// silence conventions. Full command parity is implemented in Phase 3.
package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/fazaimron27/bmark-tui/internal/config"
	"github.com/fazaimron27/bmark-tui/internal/platform"
	"github.com/fazaimron27/bmark-tui/internal/version"
)

// Deps holds the process-bound dependencies used by CLI commands.
// Tests inject buffers, fakes, and a fixed clock through this struct.
type Deps struct {
	Config    config.Config
	Stdin     io.Reader
	Stdout    io.Writer
	Stderr    io.Writer
	Opener    platform.Opener
	Clipboard platform.Clipboard
	IsTTY     func() bool
}

// DefaultDeps returns production dependencies for cfg.
func DefaultDeps(cfg config.Config) Deps {
	return Deps{
		Config:    cfg,
		Stdin:     os.Stdin,
		Stdout:    os.Stdout,
		Stderr:    os.Stderr,
		Opener:    platform.DefaultOpener{},
		Clipboard: platform.DefaultClipboard{},
		IsTTY:     platform.IsTTY,
	}
}

func (d Deps) withDefaults() Deps {
	if d.Stdin == nil {
		d.Stdin = os.Stdin
	}
	if d.Stdout == nil {
		d.Stdout = os.Stdout
	}
	if d.Stderr == nil {
		d.Stderr = os.Stderr
	}
	if d.Opener == nil {
		d.Opener = platform.DefaultOpener{}
	}
	if d.Clipboard == nil {
		d.Clipboard = platform.DefaultClipboard{}
	}
	if d.IsTTY == nil {
		d.IsTTY = platform.IsTTY
	}
	return d
}

// NewRootCommand builds the root Cobra command with bmark's silence and
// completion conventions already applied.
func NewRootCommand(deps Deps) *cobra.Command {
	deps = deps.withDefaults()

	root := &cobra.Command{
		Use:           "bmark",
		Short:         "Fast local shortlink and bookmark manager",
		Long:          "bmark - local bookmark manager",
		Version:       version.String(),
		Args:          cobra.NoArgs,
		SilenceErrors: true,
		SilenceUsage:  true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}

	root.CompletionOptions.DisableDefaultCmd = true
	root.SetVersionTemplate("{{.Version}}\n")
	root.SetIn(deps.Stdin)
	root.SetOut(deps.Stdout)
	root.SetErr(deps.Stderr)

	// Placeholder until Phase 3 replaces Cobra's help/completion surface with
	// bmark's spec-driven help and fish completion output. Registering the
	// command and setting it as Cobra's help command prevents a duplicate
	// default help command.
	helpCmd := &cobra.Command{
		Use:   "help",
		Short: "Show help",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			root := cmd.Root()
			root.InitDefaultHelpFlag()
			root.InitDefaultVersionFlag()
			return root.Help()
		},
	}
	root.SetHelpCommand(helpCmd)
	root.AddCommand(helpCmd)

	return root
}

// Execute runs args and returns the process exit code: 0 on success, 1 on any
// error. User-facing output is written through deps.
func Execute(ctx context.Context, args []string, deps Deps) int {
	deps = deps.withDefaults()

	cmd := NewRootCommand(deps)
	cmd.SetArgs(args)

	if err := cmd.ExecuteContext(ctx); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		if msg := err.Error(); msg != "" {
			_, _ = fmt.Fprintln(deps.Stderr, msg)
		}
		return 1
	}

	return 0
}
