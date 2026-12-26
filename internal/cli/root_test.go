package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fazaimron27/bmark-tui/internal/config"
	"github.com/fazaimron27/bmark-tui/internal/errs"
	"github.com/fazaimron27/bmark-tui/internal/model"
	"github.com/fazaimron27/bmark-tui/internal/purge"
	"github.com/fazaimron27/bmark-tui/internal/store"
	"github.com/fazaimron27/bmark-tui/internal/sync"
	"github.com/fazaimron27/bmark-tui/internal/update"
	"github.com/fazaimron27/bmark-tui/internal/version"
	testhelpers "github.com/fazaimron27/bmark-tui/test/helpers"
)

var harnessNow = time.Date(2026, 7, 11, 21, 27, 40, 0, time.UTC)

type runResult struct {
	Code   int
	Stdout string
	Stderr string
}

// cliHarness wires a temp SQLite database, a controllable clock, fake
// platform actions, and injectable sync/purge/TUI seams into Execute.
type cliHarness struct {
	t              *testing.T
	dbPath         string
	clock          *testhelpers.FakeClock
	opener         *testhelpers.FakeOpener
	clipboard      *testhelpers.FakeClipboard
	syncRunner     sync.Runner
	purgeRunner    purge.Runner
	updater        update.Service
	isTTY          bool
	tuiCalls       int
	runTUI         func(context.Context, config.Config) error
	runTUIErr      error
	goos           string
	stdin          string
	ctx            context.Context
	configOverride func(*config.Config)
}

func newCLIHarness(t *testing.T) *cliHarness {
	t.Helper()
	return &cliHarness{
		t:         t,
		dbPath:    filepath.Join(t.TempDir(), "nested", "bmark-tui.sqlite3"),
		clock:     testhelpers.NewFakeClock(harnessNow),
		opener:    &testhelpers.FakeOpener{},
		clipboard: &testhelpers.FakeClipboard{},
		goos:      "linux",
	}
}

func (h *cliHarness) run(args ...string) runResult {
	h.t.Helper()
	return h.runWithStdin(h.stdin, args...)
}

func (h *cliHarness) runWithStdin(stdin string, args ...string) runResult {
	h.t.Helper()

	out := testhelpers.NewOutput()
	cfg := config.Config{
		DBPath:  h.dbPath,
		HomeDir: filepath.Dir(h.dbPath),
		Now:     h.clock.Now,
	}
	if h.configOverride != nil {
		h.configOverride(&cfg)
	}

	updater := h.updater
	if updater == nil {
		updater = &fakeUpdateService{checkResult: update.CheckResult{Current: "v0.2.0", Latest: "v0.2.0", UpToDate: true}}
	}
	deps := Deps{
		Config:      cfg,
		Stdin:       strings.NewReader(stdin),
		Stdout:      &out.Stdout,
		Stderr:      &out.Stderr,
		Opener:      h.opener,
		Clipboard:   h.clipboard,
		IsTTY:       func() bool { return h.isTTY },
		SyncRunner:  h.syncRunner,
		PurgeRunner: h.purgeRunner,
		Updater:     updater,
		RunTUI: func(ctx context.Context, cfg config.Config) error {
			h.tuiCalls++
			if h.runTUI != nil {
				return h.runTUI(ctx, cfg)
			}
			return h.runTUIErr
		},
		GOOS: h.goos,
	}

	ctx := h.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	code := Execute(ctx, args, deps)
	return runResult{
		Code:   code,
		Stdout: out.Stdout.String(),
		Stderr: out.Stderr.String(),
	}
}

func (h *cliHarness) openStore() *store.Store {
	h.t.Helper()
	st, err := store.Open(h.dbPath, store.WithNow(h.clock.Now))
	if err != nil {
		h.t.Fatalf("open store: %v", err)
	}
	return st
}

func (h *cliHarness) createLink(alias, url, tags string, visits int) model.Link {
	h.t.Helper()
	st := h.openStore()
	defer func() { _ = st.Close() }()

	link, err := st.CreateLink(context.Background(), store.CreateParams{
		ShortAlias:  alias,
		OriginalURL: url,
		Tags:        tags,
		VisitCount:  visits,
	})
	if err != nil {
		h.t.Fatalf("create link %q: %v", alias, err)
	}
	return link
}

func (h *cliHarness) getLink(alias string) *model.Link {
	h.t.Helper()
	st := h.openStore()
	defer func() { _ = st.Close() }()

	link, err := st.GetLiveByAlias(context.Background(), alias)
	if err != nil {
		if err == errs.ErrNotFound {
			return nil
		}
		h.t.Fatalf("get link %q: %v", alias, err)
	}
	return link
}

func (h *cliHarness) countTombstones() int {
	h.t.Helper()
	st := h.openStore()
	defer func() { _ = st.Close() }()

	count, err := st.CountTombstones(context.Background())
	if err != nil {
		h.t.Fatalf("count tombstones: %v", err)
	}
	return count
}

func (h *cliHarness) advance(d time.Duration) {
	h.clock.Advance(d)
}

func (h *cliHarness) dbExists() bool {
	h.t.Helper()
	_, err := os.Stat(h.dbPath)
	if err == nil {
		return true
	}
	if os.IsNotExist(err) {
		return false
	}
	h.t.Fatalf("stat db: %v", err)
	return false
}

func TestExecutePropagatesContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	t.Run("sync runner", func(t *testing.T) {
		h := newCLIHarness(t)
		h.ctx = ctx
		var gotErr error
		h.syncRunner = sync.RunnerFunc(func(runCtx context.Context, _ sync.Options) (sync.Result, error) {
			gotErr = runCtx.Err()
			return sync.Result{}, runCtx.Err()
		})
		result := h.run("sync")
		if result.Code != 1 {
			t.Fatalf("Execute() = %d, want 1", result.Code)
		}
		if !errors.Is(gotErr, context.Canceled) {
			t.Fatalf("sync context error = %v, want context.Canceled", gotErr)
		}
	})

	t.Run("purge runner", func(t *testing.T) {
		h := newCLIHarness(t)
		h.ctx = ctx
		var gotErr error
		h.purgeRunner = purge.RunnerFunc(func(runCtx context.Context, _ purge.Options) (purge.Result, error) {
			gotErr = runCtx.Err()
			return purge.Result{}, runCtx.Err()
		})
		result := h.run("purge")
		if result.Code != 1 {
			t.Fatalf("Execute() = %d, want 1", result.Code)
		}
		if !errors.Is(gotErr, context.Canceled) {
			t.Fatalf("purge context error = %v, want context.Canceled", gotErr)
		}
	})

	t.Run("opener", func(t *testing.T) {
		openCtx, cancelOpen := context.WithCancel(context.Background())
		defer cancelOpen()

		h := newCLIHarness(t)
		h.ctx = openCtx
		h.createLink("gh", "https://github.com", "", 0)
		var gotCtx context.Context
		var gotErr error
		h.opener.OnOpen = func(openCtx context.Context, _ string, _ bool) error {
			gotCtx = openCtx
			cancelOpen()
			gotErr = openCtx.Err()
			return openCtx.Err()
		}
		result := h.run("open", "gh")
		if result.Code != 1 {
			t.Fatalf("Execute() = %d, want 1", result.Code)
		}
		if gotCtx != openCtx {
			t.Fatalf("opener context = %v, want caller context", gotCtx)
		}
		if !errors.Is(gotErr, context.Canceled) {
			t.Fatalf("open context error = %v, want context.Canceled", gotErr)
		}
	})
}

func TestExecuteVersion(t *testing.T) {
	h := newCLIHarness(t)
	result := h.run("--version")

	if result.Code != 0 {
		t.Fatalf("Execute() = %d, want 0 (stderr=%q)", result.Code, result.Stderr)
	}
	want := version.String() + "\n"
	if result.Stdout != want {
		t.Fatalf("stdout = %q, want %q", result.Stdout, want)
	}
	if result.Stderr != "" {
		t.Fatalf("stderr = %q, want empty", result.Stderr)
	}
	if h.dbExists() {
		t.Fatal("--version created a database file")
	}
}

func TestExecuteNoArgsNonTTYPrintsHelpAndExitsOne(t *testing.T) {
	h := newCLIHarness(t)
	result := h.run()

	if result.Code != 1 {
		t.Fatalf("Execute() = %d, want 1", result.Code)
	}
	if result.Stdout != HelpText() {
		t.Fatalf("stdout = %q, want help", result.Stdout)
	}
	if result.Stderr != "" {
		t.Fatalf("stderr = %q, want empty", result.Stderr)
	}
	if h.dbExists() {
		t.Fatal("no-arg help created a database file")
	}
}

func TestExecuteNoArgsTTYLaunchesTUI(t *testing.T) {
	h := newCLIHarness(t)
	h.isTTY = true

	result := h.run()
	if result.Code != 0 {
		t.Fatalf("Execute() = %d, want 0 (stdout=%q stderr=%q)", result.Code, result.Stdout, result.Stderr)
	}
	if h.tuiCalls != 1 {
		t.Fatalf("TUI calls = %d, want 1", h.tuiCalls)
	}
	if result.Stdout != "" || result.Stderr != "" {
		t.Fatalf("output = (%q, %q), want empty", result.Stdout, result.Stderr)
	}
	if h.dbExists() {
		t.Fatal("bare TUI launch created a database file")
	}
}

func TestExecuteNoArgsTTYReportsTUIError(t *testing.T) {
	h := newCLIHarness(t)
	h.isTTY = true
	h.runTUIErr = errs.ErrInvalidInput

	result := h.run()
	if result.Code != 1 {
		t.Fatalf("Execute() = %d, want 1", result.Code)
	}
	if !strings.Contains(result.Stdout, "Failed to launch TUI: invalid_input") {
		t.Fatalf("stdout = %q, want TUI launch error", result.Stdout)
	}
}

func TestExecuteHelpVariants(t *testing.T) {
	for _, args := range [][]string{{"help"}, {"--help"}, {"-h"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			h := newCLIHarness(t)
			result := h.run(args...)
			if result.Code != 0 {
				t.Fatalf("Execute(%v) = %d, want 0", args, result.Code)
			}
			if result.Stdout != HelpText() {
				t.Fatalf("stdout = %q, want help", result.Stdout)
			}
			if result.Stderr != "" {
				t.Fatalf("stderr = %q, want empty", result.Stderr)
			}
			if h.dbExists() {
				t.Fatal("help created a database file")
			}
		})
	}
}

func TestExecuteHelpWithExtraArgsPrintsHelpAndExitsOne(t *testing.T) {
	h := newCLIHarness(t)
	result := h.run("help", "extra")

	if result.Code != 1 {
		t.Fatalf("Execute() = %d, want 1", result.Code)
	}
	if result.Stdout != HelpText() {
		t.Fatalf("stdout = %q, want help", result.Stdout)
	}
	if result.Stderr != "" {
		t.Fatalf("stderr = %q, want empty", result.Stderr)
	}
}

func TestExecuteUnknownCommandPrintsHelpAndExitsOne(t *testing.T) {
	h := newCLIHarness(t)
	result := h.run("definitely-not-a-command")

	if result.Code != 1 {
		t.Fatalf("Execute() = %d, want 1", result.Code)
	}
	if result.Stdout != HelpText() {
		t.Fatalf("stdout = %q, want help", result.Stdout)
	}
	if result.Stderr != "" {
		t.Fatalf("stderr = %q, want empty", result.Stderr)
	}
	if h.dbExists() {
		t.Fatal("unknown command created a database file")
	}
}

func TestTUICommand(t *testing.T) {
	t.Run("tty launches", func(t *testing.T) {
		h := newCLIHarness(t)
		h.isTTY = true
		result := h.run("tui")
		if result.Code != 0 {
			t.Fatalf("Execute() = %d, want 0 (stdout=%q)", result.Code, result.Stdout)
		}
		if h.tuiCalls != 1 {
			t.Fatalf("TUI calls = %d, want 1", h.tuiCalls)
		}
		if result.Stdout != "" || result.Stderr != "" {
			t.Fatalf("output = (%q, %q), want empty", result.Stdout, result.Stderr)
		}
	})

	t.Run("db override passed to TUI", func(t *testing.T) {
		h := newCLIHarness(t)
		h.isTTY = true
		override := filepath.Join(t.TempDir(), "override.sqlite3")
		var gotPath string
		h.runTUI = func(_ context.Context, cfg config.Config) error {
			gotPath = cfg.DBPath
			return nil
		}
		result := h.run("--db", override, "tui")
		if result.Code != 0 {
			t.Fatalf("Execute() = %d, want 0 (stdout=%q)", result.Code, result.Stdout)
		}
		if gotPath != override {
			t.Fatalf("TUI DBPath = %q, want %q", gotPath, override)
		}
		if h.tuiCalls != 1 {
			t.Fatalf("TUI calls = %d, want 1", h.tuiCalls)
		}
	})

	t.Run("non-tty errors", func(t *testing.T) {
		h := newCLIHarness(t)
		result := h.run("tui")
		if result.Code != 1 {
			t.Fatalf("Execute() = %d, want 1", result.Code)
		}
		if !strings.Contains(result.Stdout, "requires an interactive terminal") {
			t.Fatalf("stdout = %q, want TTY error", result.Stdout)
		}
		if h.tuiCalls != 0 {
			t.Fatalf("TUI calls = %d, want 0", h.tuiCalls)
		}
		if h.dbExists() {
			t.Fatal("non-TTY tui created a database file")
		}
	})

	t.Run("launch error", func(t *testing.T) {
		h := newCLIHarness(t)
		h.isTTY = true
		h.runTUIErr = errs.ErrInvalidInput
		result := h.run("tui")
		if result.Code != 1 {
			t.Fatalf("Execute() = %d, want 1", result.Code)
		}
		if !strings.Contains(result.Stdout, "Failed to launch TUI: invalid_input") {
			t.Fatalf("stdout = %q, want launch error", result.Stdout)
		}
	})

	t.Run("invalid flags", func(t *testing.T) {
		h := newCLIHarness(t)
		result := h.run("tui", "--bogus")
		if result.Code != 1 {
			t.Fatalf("Execute() = %d, want 1", result.Code)
		}
		if !strings.HasPrefix(result.Stdout, "Invalid tui options\n") {
			t.Fatalf("stdout = %q, want invalid tui options", result.Stdout)
		}
	})

	t.Run("extra args", func(t *testing.T) {
		h := newCLIHarness(t)
		result := h.run("tui", "extra")
		if result.Code != 1 {
			t.Fatalf("Execute() = %d, want 1", result.Code)
		}
		if result.Stdout != "Usage: bmark-tui tui\n" {
			t.Fatalf("stdout = %q, want tui usage", result.Stdout)
		}
	})
}

func TestGlobalDBFlagOverridesConfig(t *testing.T) {
	h := newCLIHarness(t)
	overridePath := filepath.Join(t.TempDir(), "override", "db.sqlite3")

	result := h.run("--db", overridePath, "add", "gh", "https://github.com")
	if result.Code != 0 {
		t.Fatalf("add with --db = %d, stdout=%q", result.Code, result.Stdout)
	}
	if _, err := os.Stat(overridePath); err != nil {
		t.Fatalf("override DB not created: %v", err)
	}
	if h.dbExists() {
		t.Fatal("default DB was created despite --db override")
	}

	result = h.run("--db="+overridePath, "get", "gh")
	if result.Code != 0 {
		t.Fatalf("get with --db= = %d, stdout=%q", result.Code, result.Stdout)
	}
	if result.Stdout != "https://github.com\n" {
		t.Fatalf("stdout = %q, want URL", result.Stdout)
	}
}

func TestGlobalDBFlagValidation(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{name: "missing value", args: []string{"--db"}, want: "--db requires a path\n"},
		{name: "empty value", args: []string{"--db", "  "}, want: "--db cannot be empty\n"},
		{name: "empty equals", args: []string{"--db="}, want: "--db cannot be empty\n"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newCLIHarness(t)
			result := h.run(tt.args...)
			if result.Code != 1 {
				t.Fatalf("Execute() = %d, want 1", result.Code)
			}
			if !strings.HasPrefix(result.Stdout, tt.want) {
				t.Fatalf("stdout = %q, want prefix %q", result.Stdout, tt.want)
			}
			if !strings.HasSuffix(result.Stdout, HelpText()) {
				t.Fatalf("stdout = %q, want help suffix", result.Stdout)
			}
		})
	}
}

func TestGlobalFlagsOnlyBeforeCommand(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		args []string
		want string
	}{
		{
			name: "add tags followed by db",
			args: []string{"add", "foo", "https://example.com", "--tags", "--db"},
			want: "Invalid add options\n",
		},
		{
			name: "add tags followed by version",
			args: []string{"add", "bar", "https://example.com", "--tags", "--version"},
			want: "Invalid add options\n",
		},
		{
			name: "edit rename followed by version",
			args: []string{"edit", "test", "--rename", "--version"},
			want: "Invalid edit options\n",
		},
		{
			name: "get db after command",
			args: []string{"get", "gh", "--db", "other.sqlite3"},
			want: "Invalid get options\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newCLIHarness(t)
			result := h.run(tt.args...)
			if result.Code != 1 {
				t.Fatalf("Execute() = %d, want 1 (stdout=%q)", result.Code, result.Stdout)
			}
			if !strings.HasPrefix(result.Stdout, tt.want) {
				t.Fatalf("stdout = %q, want prefix %q", result.Stdout, tt.want)
			}
			if h.dbExists() {
				t.Fatal("command-side flag created a database")
			}
		})
	}
}

func TestNewRootCommandConventions(t *testing.T) {
	var stdout, stderr bytes.Buffer
	root := NewRootCommand(Deps{
		Stdin:  strings.NewReader(""),
		Stdout: &stdout,
		Stderr: &stderr,
	})

	if !root.SilenceErrors {
		t.Fatal("SilenceErrors = false, want true")
	}
	if !root.SilenceUsage {
		t.Fatal("SilenceUsage = false, want true")
	}
	if !root.CompletionOptions.DisableDefaultCmd {
		t.Fatal("DisableDefaultCmd = false, want true")
	}
	if root.Use != "bmark-tui" {
		t.Fatalf("Use = %q, want bmark-tui", root.Use)
	}
}
