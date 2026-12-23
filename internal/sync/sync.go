package sync

import (
	"context"

	"github.com/fazaimron27/bmark-tui/internal/config"
	"github.com/fazaimron27/bmark-tui/internal/errs"
	"github.com/fazaimron27/bmark-tui/internal/store"
)

// Options configures a sync run. OnProgress is called synchronously with each
// progress line; the CLI prints them to stdout. OpenStore opens the local
// database lazily so config errors (not configured, auth, transport) are
// reported without creating a database file.
type Options struct {
	DryRun     bool
	OnProgress func(string)
	OpenStore  func() (*store.Store, error)
	Config     config.Config
}

// Result summarizes a sync run: how many rows moved in each direction.
type Result struct {
	Pulled    int
	Pushed    int
	Unchanged int
	DryRun    bool
}

// Runner is the injectable sync seam used by the CLI. Phase 4 provides the real
// implementation behind DefaultRunner.
type Runner interface {
	Run(ctx context.Context, opts Options) (Result, error)
}

// RunnerFunc adapts a function to Runner.
type RunnerFunc func(ctx context.Context, opts Options) (Result, error)

// Run implements Runner.
func (f RunnerFunc) Run(ctx context.Context, opts Options) (Result, error) {
	return f(ctx, opts)
}

// DefaultRunner is the production runner. Until Phase 4 lands, sync always
// reports not_configured so the CLI setup-message path is exercised.
type DefaultRunner struct{}

// Run implements Runner.
func (DefaultRunner) Run(context.Context, Options) (Result, error) {
	return Result{}, errs.ErrNotConfigured
}

// Run delegates to DefaultRunner.
func Run(ctx context.Context, opts Options) (Result, error) {
	return DefaultRunner{}.Run(ctx, opts)
}
