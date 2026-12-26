package sync

import (
	"context"
	"errors"
	"fmt"
	"time"

	runtimeconfig "github.com/fazaimron27/bmark-tui/internal/config"
	"github.com/fazaimron27/bmark-tui/internal/model"
	"github.com/fazaimron27/bmark-tui/internal/store"
	"github.com/fazaimron27/bmark-tui/internal/turso"
)

// Options configures a sync run. OnProgress is called synchronously with each
// progress line; the CLI prints them to stdout. OpenStore opens the local
// database lazily so config/network errors are reported without creating a
// database file. Config supplies test/advanced Turso overrides; empty fields
// fall back to the process environment.
type Options struct {
	DryRun     bool
	OnProgress func(string)
	OpenStore  func() (*store.Store, error)
	Config     runtimeconfig.Config
	Client     Client
}

// Client is the remote contract sync depends on. It mirrors
// turso.Client/Bmark.Turso.Client.Behaviour; tests inject an in-memory stub.
type Client interface {
	EnsureSchema(ctx context.Context, cfg turso.Config) error
	SchemaExists(ctx context.Context, cfg turso.Config) (bool, error)
	FetchLinks(ctx context.Context, cfg turso.Config) ([]turso.RemoteLink, turso.FetchMeta, error)
	UpsertLinks(ctx context.Context, cfg turso.Config, links []turso.RemoteLink) (int, error)
	PurgeTombstones(ctx context.Context, cfg turso.Config) (int64, error)
}

// Result summarizes a sync run: how many rows moved in each direction.
type Result struct {
	Pulled    int
	Pushed    int
	Unchanged int
	DryRun    bool
}

// Runner is the injectable sync seam used by the CLI.
type Runner interface {
	Run(ctx context.Context, opts Options) (Result, error)
}

// RunnerFunc adapts a function to Runner.
type RunnerFunc func(ctx context.Context, opts Options) (Result, error)

// Run implements Runner.
func (f RunnerFunc) Run(ctx context.Context, opts Options) (Result, error) {
	return f(ctx, opts)
}

// DefaultRunner is the production runner.
type DefaultRunner struct{}

// Run implements Runner.
func (DefaultRunner) Run(ctx context.Context, opts Options) (Result, error) {
	return run(ctx, opts)
}

// Run delegates to DefaultRunner.
func Run(ctx context.Context, opts Options) (Result, error) {
	return DefaultRunner{}.Run(ctx, opts)
}

func run(ctx context.Context, opts Options) (Result, error) {
	cfg, err := turso.Resolve(opts.Config)
	if err != nil {
		return Result{}, err
	}

	progress(opts.OnProgress, "Connecting to remote...")

	client := opts.Client
	if client == nil {
		client = turso.NewHTTPClient()
	}

	remoteExists := true
	if opts.DryRun {
		// ADR-009: dry-run only inspects schema; never create/alter remotely.
		remoteExists, err = client.SchemaExists(ctx, cfg)
		if err != nil {
			return Result{}, err
		}
	} else if err := client.EnsureSchema(ctx, cfg); err != nil {
		return Result{}, err
	}

	progress(opts.OnProgress, "Fetching remote links...")

	remoteLinks := make([]turso.RemoteLink, 0)
	meta := turso.FetchMeta{}
	if !opts.DryRun || remoteExists {
		remoteLinks, meta, err = client.FetchLinks(ctx, cfg)
		if err != nil {
			return Result{}, err
		}
	}

	if opts.OpenStore == nil {
		return Result{}, errors.New("sync: store opener is required")
	}
	st, err := opts.OpenStore()
	if err != nil {
		return Result{}, err
	}
	defer func() { _ = st.Close() }()

	localLinks, err := st.ListAllForSync(ctx)
	if err != nil {
		return Result{}, err
	}
	localRows := make([]turso.RemoteLink, 0, len(localLinks))
	for _, link := range localLinks {
		localRows = append(localRows, linkToMap(link))
	}

	plan, err := Plan(localRows, remoteLinks, PlanOptions{
		ForcePushAliases:  meta.CleartextAliases,
		EncryptionEnabled: cfg.EncryptionKey != nil,
	})
	if err != nil {
		return Result{}, err
	}

	total := len(plan.Pull) + len(plan.Push) + plan.Unchanged
	progress(opts.OnProgress, fmt.Sprintf("Merging %d links...", total))

	if opts.DryRun {
		return Result{
			Pulled:    len(plan.Pull),
			Pushed:    len(plan.Push),
			Unchanged: plan.Unchanged,
			DryRun:    true,
		}, nil
	}

	// Push before pull matches Elixir. If push succeeds and pull fails, remote
	// changes persist while the local transaction rolls back; rerunning sync is
	// idempotent and converges.
	if len(plan.Push) > 0 {
		progress(opts.OnProgress, fmt.Sprintf("Pushing %d links to remote...", len(plan.Push)))
		if _, err := client.UpsertLinks(ctx, cfg, plan.Push); err != nil {
			return Result{}, err
		}
	}

	if len(plan.Pull) > 0 {
		progress(opts.OnProgress, fmt.Sprintf("Pulling %d links from remote...", len(plan.Pull)))
		if err := pullLocal(ctx, st, plan.Pull); err != nil {
			return Result{}, err
		}
	}

	return Result{
		Pulled:    len(plan.Pull),
		Pushed:    len(plan.Push),
		Unchanged: plan.Unchanged,
		DryRun:    false,
	}, nil
}

func progress(fn func(string), line string) {
	if fn != nil {
		fn(line)
	}
}

func linkToMap(link model.Link) turso.RemoteLink {
	var deletedAt any
	if link.DeletedAt != nil {
		deletedAt = store.FormatTime(*link.DeletedAt)
	}
	return turso.RemoteLink{
		"short_alias":  link.ShortAlias,
		"original_url": link.OriginalURL,
		"tags":         link.Tags,
		"visit_count":  int64(link.VisitCount),
		"inserted_at":  store.FormatTime(link.InsertedAt),
		"updated_at":   store.FormatTime(link.UpdatedAt),
		"deleted_at":   deletedAt,
	}
}

func pullLocal(ctx context.Context, st *store.Store, rows []turso.RemoteLink) error {
	return st.WithTx(ctx, func(tx *store.Store) error {
		for _, row := range rows {
			synced, err := toSyncedLink(tx, row)
			if err != nil {
				return err
			}
			if _, err := tx.UpsertSyncedLink(ctx, synced); err != nil {
				return err
			}
		}
		return nil
	})
}

func toSyncedLink(tx *store.Store, row turso.RemoteLink) (store.SyncedLink, error) {
	alias, err := stringField(row, "short_alias")
	if err != nil {
		return store.SyncedLink{}, err
	}
	originalURL, err := stringField(row, "original_url")
	if err != nil {
		return store.SyncedLink{}, err
	}
	tags, err := stringField(row, "tags")
	if err != nil {
		return store.SyncedLink{}, err
	}
	tags = model.Normalize(tags)
	visits, err := toInt(row["visit_count"])
	if err != nil {
		return store.SyncedLink{}, fmt.Errorf("sync: alias %q: %w", alias, err)
	}

	fallback := tx.Now()
	insertedAt, err := requiredTimestamp(row, "inserted_at", fallback)
	if err != nil {
		return store.SyncedLink{}, fmt.Errorf("sync: alias %q: %w", alias, err)
	}
	updatedAt, err := requiredTimestamp(row, "updated_at", fallback)
	if err != nil {
		return store.SyncedLink{}, fmt.Errorf("sync: alias %q: %w", alias, err)
	}
	deletedAt, err := optionalTimestamp(row, "deleted_at")
	if err != nil {
		return store.SyncedLink{}, fmt.Errorf("sync: alias %q: %w", alias, err)
	}

	return store.SyncedLink{
		ShortAlias:  alias,
		OriginalURL: originalURL,
		Tags:        tags,
		VisitCount:  int(visits),
		InsertedAt:  insertedAt,
		UpdatedAt:   updatedAt,
		DeletedAt:   deletedAt,
	}, nil
}

func stringField(row turso.RemoteLink, key string) (string, error) {
	value, ok := row[key]
	if !ok || value == nil {
		return "", nil
	}
	text, ok := value.(string)
	if !ok {
		return "", fmt.Errorf("sync: field %s must be a string", key)
	}
	return text, nil
}

func requiredTimestamp(row turso.RemoteLink, key string, fallback time.Time) (time.Time, error) {
	value, ok := row[key]
	if !ok || value == nil {
		return fallback, nil
	}
	text, ok := value.(string)
	if !ok {
		return time.Time{}, fmt.Errorf("sync: field %s must be a timestamp string", key)
	}
	if text == "" {
		return fallback, nil
	}
	parsed, err := store.ParseTime(text)
	if err != nil {
		return time.Time{}, fmt.Errorf("sync: parse %s: %w", key, err)
	}
	return parsed, nil
}

func optionalTimestamp(row turso.RemoteLink, key string) (*time.Time, error) {
	value, ok := row[key]
	if !ok || value == nil {
		return nil, nil
	}
	text, ok := value.(string)
	if !ok {
		return nil, fmt.Errorf("sync: field %s must be a timestamp string", key)
	}
	if text == "" {
		return nil, nil
	}
	parsed, err := store.ParseTime(text)
	if err != nil {
		return nil, fmt.Errorf("sync: parse %s: %w", key, err)
	}
	return &parsed, nil
}
