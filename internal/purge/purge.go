package purge

import (
	"context"
	"errors"

	"github.com/fazaimron27/bmark-tui/internal/config"
	"github.com/fazaimron27/bmark-tui/internal/store"
)

// Options configures a purge run.
type Options struct {
	DryRun     bool
	OnProgress func(string)
	Store      *store.Store
	Config     config.Config
}

// Result summarizes a purge: rows removed locally and remotely, and whether
// the remote was reached.
type Result struct {
	Local        int
	Remote       int
	RemoteSynced bool
	DryRun       bool
}

// Runner is the injectable purge seam used by the CLI.
type Runner interface {
	Run(ctx context.Context, opts Options) (Result, error)
}

// RunnerFunc adapts a function to Runner.
type RunnerFunc func(ctx context.Context, opts Options) (Result, error)

// Run implements Runner.
func (f RunnerFunc) Run(ctx context.Context, opts Options) (Result, error) {
	return f(ctx, opts)
}

// DefaultRunner implements local-only purging now; Phase 4 extends it with
// remote Turso purge and config resolution.
type DefaultRunner struct{}

// Run implements Runner.
func (DefaultRunner) Run(ctx context.Context, opts Options) (Result, error) {
	if opts.Store == nil {
		return Result{}, errors.New("purge: store is required")
	}

	progress(opts.OnProgress, "Purging local tombstones...")

	if opts.DryRun {
		count, err := opts.Store.CountTombstones(ctx)
		if err != nil {
			return Result{}, err
		}
		return Result{Local: count, RemoteSynced: false, DryRun: true}, nil
	}

	count, err := opts.Store.PurgeTombstones(ctx)
	if err != nil {
		return Result{}, err
	}
	return Result{Local: int(count), RemoteSynced: false}, nil
}

func progress(fn func(string), line string) {
	if fn != nil {
		fn(line)
	}
}

// Run delegates to DefaultRunner.
func Run(ctx context.Context, opts Options) (Result, error) {
	return DefaultRunner{}.Run(ctx, opts)
}
