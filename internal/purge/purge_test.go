package purge

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/fazaimron27/bmark-tui/internal/store"
)

func newTestStore(t *testing.T) *store.Store {
	t.Helper()

	now := time.Date(2026, 7, 11, 21, 27, 40, 0, time.UTC)
	st, err := store.Open(filepath.Join(t.TempDir(), "bmark.sqlite3"), store.WithNow(func() time.Time { return now }))
	if err != nil {
		t.Fatalf("store.Open() error = %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestDefaultRunnerRequiresStore(t *testing.T) {
	t.Parallel()

	_, err := DefaultRunner{}.Run(context.Background(), Options{})
	if err == nil {
		t.Fatal("DefaultRunner.Run() error = nil, want store required")
	}
}

func TestDefaultRunnerDryRunAndPurge(t *testing.T) {
	t.Parallel()

	st := newTestStore(t)
	ctx := context.Background()
	for _, alias := range []string{"a", "b", "c"} {
		if _, err := st.CreateLink(ctx, store.CreateParams{
			ShortAlias:  alias,
			OriginalURL: "https://example.com/" + alias,
		}); err != nil {
			t.Fatalf("CreateLink(%s) error = %v", alias, err)
		}
	}
	for _, alias := range []string{"a", "b"} {
		if _, err := st.DeleteSoftByAlias(ctx, alias); err != nil {
			t.Fatalf("DeleteSoftByAlias(%s) error = %v", alias, err)
		}
	}

	var progress []string
	result, err := Run(ctx, Options{
		Store:      st,
		DryRun:     true,
		OnProgress: func(line string) { progress = append(progress, line) },
	})
	if err != nil {
		t.Fatalf("Run(dry) error = %v", err)
	}
	if len(progress) != 1 || progress[0] != "Purging local tombstones..." {
		t.Fatalf("progress = %#v", progress)
	}
	if result != (Result{Local: 2, RemoteSynced: false, DryRun: true}) {
		t.Fatalf("dry run result = %#v", result)
	}
	count, err := st.CountTombstones(ctx)
	if err != nil {
		t.Fatalf("CountTombstones() error = %v", err)
	}
	if count != 2 {
		t.Fatalf("tombstones after dry run = %d, want 2", count)
	}

	progress = nil
	result, err = Run(ctx, Options{
		Store:      st,
		OnProgress: func(line string) { progress = append(progress, line) },
	})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if len(progress) != 1 || progress[0] != "Purging local tombstones..." {
		t.Fatalf("progress = %#v", progress)
	}
	if result != (Result{Local: 2, RemoteSynced: false, DryRun: false}) {
		t.Fatalf("result = %#v", result)
	}
	count, err = st.CountTombstones(ctx)
	if err != nil {
		t.Fatalf("CountTombstones() error = %v", err)
	}
	if count != 0 {
		t.Fatalf("tombstones after purge = %d, want 0", count)
	}
}

func TestDefaultRunnerNilProgressAllowed(t *testing.T) {
	t.Parallel()

	st := newTestStore(t)
	result, err := DefaultRunner{}.Run(context.Background(), Options{Store: st, DryRun: true})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.Local != 0 || !result.DryRun || result.RemoteSynced {
		t.Fatalf("result = %#v", result)
	}
}

func TestRunnerFunc(t *testing.T) {
	t.Parallel()

	var got Options
	want := Result{Local: 1, Remote: 2, RemoteSynced: true, DryRun: true}
	runner := RunnerFunc(func(_ context.Context, opts Options) (Result, error) {
		got = opts
		return want, nil
	})
	gotResult, err := runner.Run(context.Background(), Options{DryRun: true})
	if err != nil {
		t.Fatalf("RunnerFunc.Run() error = %v", err)
	}
	if gotResult != want {
		t.Fatalf("RunnerFunc.Run() result = %#v, want %#v", gotResult, want)
	}
	if !got.DryRun {
		t.Fatal("options.DryRun = false, want true")
	}

	sentinel := errors.New("boom")
	_, err = RunnerFunc(func(context.Context, Options) (Result, error) {
		return Result{}, sentinel
	}).Run(context.Background(), Options{})
	if !errors.Is(err, sentinel) {
		t.Fatalf("RunnerFunc.Run() error = %v, want sentinel", err)
	}
}
