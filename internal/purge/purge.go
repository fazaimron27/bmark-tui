package purge

import (
	"context"
	"errors"

	runtimeconfig "github.com/fazaimron27/bmark-tui/internal/config"
	"github.com/fazaimron27/bmark-tui/internal/errs"
	"github.com/fazaimron27/bmark-tui/internal/store"
	"github.com/fazaimron27/bmark-tui/internal/turso"
)

// Options configures a purge run. Config supplies test/advanced Turso overrides;
// empty fields fall back to the process environment. Client is injectable for
// tests; nil uses the production HTTP client.
type Options struct {
	DryRun     bool
	OnProgress func(string)
	Store      *store.Store
	Config     runtimeconfig.Config
	Client     Client
}

// Client is the subset of the Turso client purge needs.
type Client interface {
	EnsureSchema(ctx context.Context, cfg turso.Config) error
	SchemaExists(ctx context.Context, cfg turso.Config) (bool, error)
	FetchLinks(ctx context.Context, cfg turso.Config) ([]turso.RemoteLink, turso.FetchMeta, error)
	PurgeTombstones(ctx context.Context, cfg turso.Config) (int64, error)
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

// DefaultRunner is the production runner: local-only when no remote is
// configured, otherwise local purge/count followed by remote purge/count.
type DefaultRunner struct{}

// Run implements Runner.
func (DefaultRunner) Run(ctx context.Context, opts Options) (Result, error) {
	if opts.Store == nil {
		return Result{}, errors.New("purge: store is required")
	}

	cfg, err := turso.Resolve(opts.Config)
	if err != nil {
		if errors.Is(err, errs.ErrNotConfigured) {
			return runLocalOnly(ctx, opts)
		}
		return Result{}, err
	}

	return runWithRemote(ctx, opts, cfg)
}

func runWithRemote(ctx context.Context, opts Options, cfg turso.Config) (Result, error) {
	progress(opts.OnProgress, "Connecting to remote...")

	client := opts.Client
	if client == nil {
		client = turso.NewHTTPClient()
	}

	if opts.DryRun {
		// Dry runs only count; read remote first so a remote read failure
		// leaves local state untouched and matches the historical output order.
		remoteCount, err := countRemoteTombstones(ctx, client, cfg, opts.OnProgress)
		if err != nil {
			return Result{}, err
		}
		localCount, err := localPurge(ctx, opts.Store, true, opts.OnProgress)
		if err != nil {
			return Result{}, err
		}
		return Result{
			Local:        localCount,
			Remote:       remoteCount,
			RemoteSynced: true,
			DryRun:       true,
		}, nil
	}

	// Prepare the remote schema before mutating local tombstones so remote
	// connectivity/schema failures leave local data untouched. Tombstones are
	// then deleted locally before remotely: if the remote delete fails, no
	// local tombstones remain for a later sync to push back.
	if err := client.EnsureSchema(ctx, cfg); err != nil {
		return Result{}, err
	}
	localCount, err := localPurge(ctx, opts.Store, false, opts.OnProgress)
	if err != nil {
		return Result{}, err
	}
	progress(opts.OnProgress, "Purging remote tombstones...")
	remoteCount, err := client.PurgeTombstones(ctx, cfg)
	if err != nil {
		return Result{}, err
	}
	return Result{
		Local:        localCount,
		Remote:       int(remoteCount),
		RemoteSynced: true,
		DryRun:       false,
	}, nil
}

func runLocalOnly(ctx context.Context, opts Options) (Result, error) {
	localCount, err := localPurge(ctx, opts.Store, opts.DryRun, opts.OnProgress)
	if err != nil {
		return Result{}, err
	}
	return Result{
		Local:        localCount,
		Remote:       0,
		RemoteSynced: false,
		DryRun:       opts.DryRun,
	}, nil
}

func countRemoteTombstones(ctx context.Context, client Client, cfg turso.Config, onProgress func(string)) (int, error) {
	// ADR-009: read-only inspect; never create/alter the remote schema.
	exists, err := client.SchemaExists(ctx, cfg)
	if err != nil {
		return 0, err
	}
	progress(onProgress, "Counting remote tombstones...")
	if !exists {
		return 0, nil
	}
	links, _, err := client.FetchLinks(ctx, cfg)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, link := range links {
		if !blank(link["deleted_at"]) {
			count++
		}
	}
	return count, nil
}

func localPurge(ctx context.Context, st *store.Store, dryRun bool, onProgress func(string)) (int, error) {
	progress(onProgress, "Purging local tombstones...")
	if dryRun {
		count, err := st.CountTombstones(ctx)
		if err != nil {
			return 0, err
		}
		return count, nil
	}
	count, err := st.PurgeTombstones(ctx)
	if err != nil {
		return 0, err
	}
	return int(count), nil
}

func blank(value any) bool {
	if value == nil {
		return true
	}
	if text, ok := value.(string); ok && text == "" {
		return true
	}
	return false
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
