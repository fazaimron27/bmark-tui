// Package cli implements the bmark-tui command-line interface.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"

	"github.com/spf13/cobra"

	"github.com/fazaimron27/bmark-tui/internal/config"
	"github.com/fazaimron27/bmark-tui/internal/platform"
	"github.com/fazaimron27/bmark-tui/internal/purge"
	"github.com/fazaimron27/bmark-tui/internal/sanitize"
	"github.com/fazaimron27/bmark-tui/internal/sync"
	"github.com/fazaimron27/bmark-tui/internal/tui"
	"github.com/fazaimron27/bmark-tui/internal/update"
	"github.com/fazaimron27/bmark-tui/internal/version"
)

// Deps holds the process-bound dependencies used by CLI commands.
// Tests inject buffers, fakes, and a fixed clock through this struct.
type Deps struct {
	Config      config.Config
	Stdin       io.Reader
	Stdout      io.Writer
	Stderr      io.Writer
	Opener      platform.Opener
	Clipboard   platform.Clipboard
	IsTTY       func() bool
	SyncRunner  sync.Runner
	PurgeRunner purge.Runner
	Updater     update.Service
	RunTUI      func(ctx context.Context, cfg config.Config) error
	GOOS        string
}

// DefaultDeps returns production dependencies for cfg.
func DefaultDeps(cfg config.Config) Deps {
	return Deps{
		Config:      cfg,
		Stdin:       os.Stdin,
		Stdout:      os.Stdout,
		Stderr:      os.Stderr,
		Opener:      platform.DefaultOpener{},
		Clipboard:   platform.DefaultClipboard{},
		IsTTY:       platform.IsTTY,
		SyncRunner:  sync.DefaultRunner{},
		PurgeRunner: purge.DefaultRunner{},
		Updater:     update.NewClient(),
		RunTUI: func(ctx context.Context, cfg config.Config) error {
			return tui.RunDefault(ctx, cfg, platform.DefaultOpener{}, platform.DefaultClipboard{})
		},
		GOOS: runtime.GOOS,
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
	if d.SyncRunner == nil {
		d.SyncRunner = sync.DefaultRunner{}
	}
	if d.PurgeRunner == nil {
		d.PurgeRunner = purge.DefaultRunner{}
	}
	if d.Updater == nil {
		d.Updater = update.NewClient()
	}
	if d.RunTUI == nil {
		opener, clipboard := d.Opener, d.Clipboard
		d.RunTUI = func(ctx context.Context, cfg config.Config) error {
			return tui.RunDefault(ctx, cfg, opener, clipboard)
		}
	}
	if d.GOOS == "" {
		d.GOOS = runtime.GOOS
	}
	return d
}

// NewRootCommand builds the root Cobra command with bmark-tui's silence and
// completion conventions applied. Execute uses the spec-driven dispatcher for
// exact OptionParser-compatible parsing; this constructor keeps Cobra's
// defaults disabled and exposes the root metadata for tests/tools.
func NewRootCommand(deps Deps) *cobra.Command {
	deps = deps.withDefaults()

	root := &cobra.Command{
		Use:           "bmark-tui",
		Short:         "Fast local shortlink and bookmark manager",
		Long:          "bmark-tui - local bookmark manager",
		Version:       version.String(),
		Args:          cobra.NoArgs,
		SilenceErrors: true,
		SilenceUsage:  true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			writeHelp(cmd.OutOrStdout())
			return nil
		},
	}

	root.CompletionOptions.DisableDefaultCmd = true
	root.SetVersionTemplate("{{.Version}}\n")
	root.SetIn(deps.Stdin)
	root.SetOut(deps.Stdout)
	root.SetErr(deps.Stderr)
	root.SetHelpFunc(func(cmd *cobra.Command, _ []string) {
		writeHelp(cmd.OutOrStdout())
	})

	helpCmd := &cobra.Command{
		Use:   "help",
		Short: "Show help",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			writeHelp(cmd.OutOrStdout())
			return nil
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
	app := &app{
		deps:   deps,
		stdin:  deps.Stdin,
		stdout: deps.Stdout,
		stderr: deps.Stderr,
	}

	if err := app.run(ctx, args); err != nil {
		return 1
	}
	return 0
}

func (a *app) run(ctx context.Context, args []string) error {
	rest, dbOverride, hasDB, showVersion, err := extractGlobalFlags(args)
	if err != nil {
		_, _ = fmt.Fprintln(a.stdout, sanitize.Line(err.Error()))
		writeHelp(a.stdout)
		return errInvalidCommand
	}
	if hasDB {
		a.deps.Config.DBPath = dbOverride
	}
	if showVersion {
		_, _ = fmt.Fprintln(a.stdout, version.String())
		return nil
	}

	if len(rest) == 0 {
		if a.deps.IsTTY() {
			if err := a.deps.RunTUI(ctx, a.deps.Config); err != nil {
				_, _ = fmt.Fprintf(a.stdout, "Failed to launch TUI: %s\n", sanitize.Line(err.Error()))
				return err
			}
			return nil
		}
		writeHelp(a.stdout)
		return errInvalidCommand
	}

	command := rest[0]
	if canonical, ok := AliasMap()[command]; ok {
		command = canonical
	}
	commandArgs := rest[1:]

	switch command {
	case "help":
		if len(commandArgs) != 0 {
			writeHelp(a.stdout)
			return errInvalidCommand
		}
		writeHelp(a.stdout)
		return nil
	case "--help", "-h":
		if len(commandArgs) != 0 {
			writeHelp(a.stdout)
			return errInvalidCommand
		}
		writeHelp(a.stdout)
		return nil
	case "add":
		opts, err := parseAdd(commandArgs, a.stdout)
		if err != nil {
			return err
		}
		return a.add(ctx, opts)
	case "edit":
		opts, err := parseEdit(commandArgs, a.stdout)
		if err != nil {
			return err
		}
		return a.edit(ctx, opts)
	case "get":
		opts, err := parseGet(commandArgs, a.stdout)
		if err != nil {
			return err
		}
		return a.get(ctx, opts)
	case "open":
		opts, err := parseOpen(commandArgs, a.stdout)
		if err != nil {
			return err
		}
		return a.open(ctx, opts)
	case "rm":
		opts, err := parseRm(commandArgs, a.stdout)
		if err != nil {
			return err
		}
		return a.rm(ctx, opts)
	case "list":
		opts, err := parseList(commandArgs, a.stdout)
		if err != nil {
			return err
		}
		return a.list(ctx, opts)
	case "tags":
		opts, err := parseTags(commandArgs, a.stdout)
		if err != nil {
			return err
		}
		return a.tags(ctx, opts)
	case "export":
		path, err := parseExport(commandArgs, a.stdout)
		if err != nil {
			return err
		}
		return a.export(ctx, path)
	case "import":
		opts, err := parseImport(commandArgs, a.stdout)
		if err != nil {
			return err
		}
		return a.importFile(ctx, opts)
	case "backup":
		opts, err := parseBackup(commandArgs, a.stdout)
		if err != nil {
			return err
		}
		return a.backup(ctx, opts)
	case "sync":
		opts, err := parseSync(commandArgs, a.stdout)
		if err != nil {
			return err
		}
		return a.sync(ctx, opts)
	case "purge":
		opts, err := parsePurge(commandArgs, a.stdout)
		if err != nil {
			return err
		}
		return a.purge(ctx, opts)
	case "upgrade":
		opts, err := parseUpgrade(commandArgs, a.stdout)
		if err != nil {
			return err
		}
		return a.upgrade(ctx, opts)
	case "completion":
		if err := parseCompletion(commandArgs, a.stdout); err != nil {
			return err
		}
		_, _ = io.WriteString(a.stdout, FishScript())
		return nil
	case "__complete-aliases":
		return writeCompletionAliases(ctx, a.deps.Config.DBPath, a.stdout)
	case "tui":
		if err := parseTui(commandArgs, a.stdout); err != nil {
			return err
		}
		if !a.deps.IsTTY() {
			_, _ = fmt.Fprintln(a.stdout, "bmark-tui tui requires an interactive terminal")
			return errInvalidCommand
		}
		if err := a.deps.RunTUI(ctx, a.deps.Config); err != nil {
			_, _ = fmt.Fprintf(a.stdout, "Failed to launch TUI: %s\n", sanitize.Line(err.Error()))
			return err
		}
		return nil
	default:
		writeHelp(a.stdout)
		return errInvalidCommand
	}
}

// extractGlobalFlags pulls the optional --db and --version global flags that
// precede the command. Once the first non-global token (the command or a
// command-specific flag/positional) is reached, every remaining argument is
// passed through untouched so values such as `add x url --tags --db` or
// `edit x --rename --version` are parsed by the command rather than stolen as
// global flags. Everything after "--" is left untouched as well.
func extractGlobalFlags(args []string) (rest []string, dbOverride string, hasDB, showVersion bool, err error) {
	rest = make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			rest = append(rest, args[i:]...)
			break
		}

		switch {
		case arg == "--version":
			showVersion = true
		case arg == "--db":
			if i+1 >= len(args) {
				return nil, "", false, false, errors.New("--db requires a path")
			}
			i++
			if strings.TrimSpace(args[i]) == "" {
				return nil, "", false, false, errors.New("--db cannot be empty")
			}
			dbOverride = args[i]
			hasDB = true
		case strings.HasPrefix(arg, "--db="):
			value := strings.TrimPrefix(arg, "--db=")
			if strings.TrimSpace(value) == "" {
				return nil, "", false, false, errors.New("--db cannot be empty")
			}
			dbOverride = value
			hasDB = true
		default:
			rest = append(rest, args[i:]...)
			return rest, dbOverride, hasDB, showVersion, nil
		}
	}
	return rest, dbOverride, hasDB, showVersion, nil
}
