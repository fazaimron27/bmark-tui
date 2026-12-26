package purge

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	runtimeconfig "github.com/fazaimron27/bmark-tui/internal/config"
	"github.com/fazaimron27/bmark-tui/internal/errs"
	"github.com/fazaimron27/bmark-tui/internal/store"
	"github.com/fazaimron27/bmark-tui/internal/turso"
)

func TestMain(m *testing.M) {
	_ = os.Unsetenv("TURSO_DATABASE_URL")
	_ = os.Unsetenv("TURSO_AUTH_TOKEN")
	_ = os.Unsetenv("BMARK_TUI_SYNC_KEY")
	os.Exit(m.Run())
}

type fakeClient struct {
	ensureErr       error
	schemaExistsErr error
	fetchErr        error
	purgeErr        error

	schemaExists bool
	remote       []turso.RemoteLink

	cfgCalls          []turso.Config
	ensureCalls       int
	schemaExistsCalls int
	fetchCalls        int
	purgeCalls        int
	purgeAffected     int64
}

func (f *fakeClient) EnsureSchema(_ context.Context, cfg turso.Config) error {
	f.ensureCalls++
	f.cfgCalls = append(f.cfgCalls, cfg)
	if f.ensureErr != nil {
		return f.ensureErr
	}
	f.schemaExists = true
	return nil
}

func (f *fakeClient) SchemaExists(_ context.Context, cfg turso.Config) (bool, error) {
	f.schemaExistsCalls++
	f.cfgCalls = append(f.cfgCalls, cfg)
	if f.schemaExistsErr != nil {
		return false, f.schemaExistsErr
	}
	return f.schemaExists, nil
}

func (f *fakeClient) FetchLinks(_ context.Context, cfg turso.Config) ([]turso.RemoteLink, turso.FetchMeta, error) {
	f.fetchCalls++
	f.cfgCalls = append(f.cfgCalls, cfg)
	if f.fetchErr != nil {
		return nil, turso.FetchMeta{}, f.fetchErr
	}
	links := make([]turso.RemoteLink, 0, len(f.remote))
	for _, link := range f.remote {
		copied := make(turso.RemoteLink, len(link))
		for k, v := range link {
			copied[k] = v
		}
		links = append(links, copied)
	}
	return links, turso.FetchMeta{}, nil
}

func (f *fakeClient) PurgeTombstones(_ context.Context, cfg turso.Config) (int64, error) {
	f.purgeCalls++
	f.cfgCalls = append(f.cfgCalls, cfg)
	if f.purgeErr != nil {
		return 0, f.purgeErr
	}
	return f.purgeAffected, nil
}

func newTestStore(t *testing.T) *store.Store {
	t.Helper()

	now := time.Date(2026, 7, 11, 21, 27, 40, 0, time.UTC)
	st, err := store.Open(filepath.Join(t.TempDir(), "bmark-tui.sqlite3"), store.WithNow(func() time.Time { return now }))
	if err != nil {
		t.Fatalf("store.Open() error = %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func seedTombstones(t *testing.T, st *store.Store, aliases ...string) {
	t.Helper()
	ctx := context.Background()
	for _, alias := range aliases {
		if _, err := st.CreateLink(ctx, store.CreateParams{
			ShortAlias:  alias,
			OriginalURL: "https://example.com/" + alias,
		}); err != nil {
			t.Fatalf("CreateLink(%s) error = %v", alias, err)
		}
		if _, err := st.DeleteSoftByAlias(ctx, alias); err != nil {
			t.Fatalf("DeleteSoftByAlias(%s) error = %v", alias, err)
		}
	}
}

func remoteRow(alias string, deleted any) turso.RemoteLink {
	return turso.RemoteLink{
		"short_alias":  alias,
		"original_url": "https://" + alias + ".example",
		"tags":         "",
		"visit_count":  int64(0),
		"inserted_at":  "2026-01-01T00:00:00",
		"updated_at":   "2026-01-01T00:00:00",
		"deleted_at":   deleted,
	}
}

func remoteConfig() runtimeconfig.Config {
	return runtimeconfig.Config{TursoURL: "https://test.turso.io", TursoAuthToken: "token"}
}

func collect() (func(string), *[]string) {
	var lines []string
	return func(line string) { lines = append(lines, line) }, &lines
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

func TestConfiguredDryRun(t *testing.T) {
	t.Parallel()

	t.Run("counts remote and local tombstones without writes", func(t *testing.T) {
		st := newTestStore(t)
		seedTombstones(t, st, "local-a", "local-b")
		client := &fakeClient{
			schemaExists: true,
			remote: []turso.RemoteLink{
				remoteRow("live", nil),
				remoteRow("dead", "2026-02-01T00:00:00"),
				remoteRow("blank", ""),
				remoteRow("empty", nil),
			},
		}
		onProgress, progress := collect()
		result, err := Run(context.Background(), Options{
			Store:      st,
			DryRun:     true,
			OnProgress: onProgress,
			Config:     remoteConfig(),
			Client:     client,
		})
		if err != nil {
			t.Fatalf("Run(dry) error = %v", err)
		}
		wantProgress := []string{
			"Connecting to remote...",
			"Counting remote tombstones...",
			"Purging local tombstones...",
		}
		if !reflect.DeepEqual(*progress, wantProgress) {
			t.Fatalf("progress = %#v, want %#v", *progress, wantProgress)
		}
		if result != (Result{Local: 2, Remote: 1, RemoteSynced: true, DryRun: true}) {
			t.Fatalf("result = %#v", result)
		}
		if client.schemaExistsCalls != 1 || client.ensureCalls != 0 || client.fetchCalls != 1 || client.purgeCalls != 0 {
			t.Fatalf("calls: schemaExists=%d ensure=%d fetch=%d purge=%d",
				client.schemaExistsCalls, client.ensureCalls, client.fetchCalls, client.purgeCalls)
		}
		count, err := st.CountTombstones(context.Background())
		if err != nil {
			t.Fatalf("CountTombstones() error = %v", err)
		}
		if count != 2 {
			t.Fatalf("local tombstones after dry run = %d, want 2", count)
		}
	})

	t.Run("absent remote schema counts zero and skips fetch", func(t *testing.T) {
		st := newTestStore(t)
		seedTombstones(t, st, "local-a")
		client := &fakeClient{schemaExists: false, fetchErr: errors.New("fetch must not run")}
		onProgress, progress := collect()
		result, err := Run(context.Background(), Options{
			Store:      st,
			DryRun:     true,
			OnProgress: onProgress,
			Config:     remoteConfig(),
			Client:     client,
		})
		if err != nil {
			t.Fatalf("Run(dry) error = %v", err)
		}
		wantProgress := []string{
			"Connecting to remote...",
			"Counting remote tombstones...",
			"Purging local tombstones...",
		}
		if !reflect.DeepEqual(*progress, wantProgress) {
			t.Fatalf("progress = %#v", *progress)
		}
		if result != (Result{Local: 1, Remote: 0, RemoteSynced: true, DryRun: true}) {
			t.Fatalf("result = %#v", result)
		}
		if client.ensureCalls != 0 || client.fetchCalls != 0 || client.purgeCalls != 0 {
			t.Fatalf("calls: ensure=%d fetch=%d purge=%d", client.ensureCalls, client.fetchCalls, client.purgeCalls)
		}
	})

	t.Run("fetch errors propagate without local purge", func(t *testing.T) {
		st := newTestStore(t)
		seedTombstones(t, st, "local-a")
		tests := []struct {
			name  string
			err   error
			check func(error) bool
		}{
			{name: "remote encrypted", err: errs.ErrRemoteEncrypted, check: func(err error) bool { return errors.Is(err, errs.ErrRemoteEncrypted) }},
			{name: "decryption failed", err: errs.ErrDecryptionFailed, check: func(err error) bool { return errors.Is(err, errs.ErrDecryptionFailed) }},
			{name: "http error", err: &turso.HTTPError{Status: 500, Body: []byte("boom")}, check: func(err error) bool {
				var httpErr *turso.HTTPError
				return errors.As(err, &httpErr) && httpErr.Status == 500
			}},
			{name: "transport error", err: &turso.TransportError{Err: errors.New("dial")}, check: func(err error) bool {
				var transportErr *turso.TransportError
				return errors.As(err, &transportErr)
			}},
			{name: "remote error", err: &turso.RemoteError{Message: "no such table"}, check: func(err error) bool {
				var remoteErr *turso.RemoteError
				return errors.As(err, &remoteErr) && remoteErr.Message == "no such table"
			}},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				client := &fakeClient{schemaExists: true, fetchErr: tt.err}
				onProgress, progress := collect()
				_, err := Run(context.Background(), Options{
					Store:      st,
					DryRun:     true,
					OnProgress: onProgress,
					Config:     remoteConfig(),
					Client:     client,
				})
				if err == nil || !tt.check(err) {
					t.Fatalf("Run() error = %v", err)
				}
				wantProgress := []string{
					"Connecting to remote...",
					"Counting remote tombstones...",
				}
				if !reflect.DeepEqual(*progress, wantProgress) {
					t.Fatalf("progress = %#v, want %#v", *progress, wantProgress)
				}
				count, countErr := st.CountTombstones(context.Background())
				if countErr != nil || count != 1 {
					t.Fatalf("local tombstones = %d, err = %v; want 1", count, countErr)
				}
			})
		}
	})
}

func TestConfiguredRealPurge(t *testing.T) {
	t.Parallel()

	t.Run("local then remote with affected counts", func(t *testing.T) {
		st := newTestStore(t)
		seedTombstones(t, st, "local-a", "local-b")
		client := &fakeClient{schemaExists: true, purgeAffected: 3}
		onProgress, progress := collect()
		result, err := Run(context.Background(), Options{
			Store:      st,
			OnProgress: onProgress,
			Config:     remoteConfig(),
			Client:     client,
		})
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		wantProgress := []string{
			"Connecting to remote...",
			"Purging local tombstones...",
			"Purging remote tombstones...",
		}
		if !reflect.DeepEqual(*progress, wantProgress) {
			t.Fatalf("progress = %#v, want %#v", *progress, wantProgress)
		}
		if result != (Result{Local: 2, Remote: 3, RemoteSynced: true}) {
			t.Fatalf("result = %#v", result)
		}
		if client.ensureCalls != 1 || client.purgeCalls != 1 || client.schemaExistsCalls != 0 || client.fetchCalls != 0 {
			t.Fatalf("calls: ensure=%d purge=%d schemaExists=%d fetch=%d",
				client.ensureCalls, client.purgeCalls, client.schemaExistsCalls, client.fetchCalls)
		}
		count, err := st.CountTombstones(context.Background())
		if err != nil {
			t.Fatalf("CountTombstones() error = %v", err)
		}
		if count != 0 {
			t.Fatalf("local tombstones after purge = %d, want 0", count)
		}
	})

	t.Run("ensure failure leaves local untouched", func(t *testing.T) {
		st := newTestStore(t)
		seedTombstones(t, st, "local-a")
		sentinel := errors.New("ensure failed")
		client := &fakeClient{ensureErr: sentinel}
		onProgress, progress := collect()
		_, err := Run(context.Background(), Options{
			Store:      st,
			OnProgress: onProgress,
			Config:     remoteConfig(),
			Client:     client,
		})
		if !errors.Is(err, sentinel) {
			t.Fatalf("Run() error = %v, want sentinel", err)
		}
		if !reflect.DeepEqual(*progress, []string{"Connecting to remote..."}) {
			t.Fatalf("progress = %#v", *progress)
		}
		if client.purgeCalls != 0 {
			t.Fatalf("purge calls = %d, want 0", client.purgeCalls)
		}
		count, countErr := st.CountTombstones(context.Background())
		if countErr != nil || count != 1 {
			t.Fatalf("local tombstones = %d, err = %v; want 1", count, countErr)
		}
	})

	t.Run("remote delete failure after local purge does not leave tombstones to resurrect", func(t *testing.T) {
		st := newTestStore(t)
		seedTombstones(t, st, "local-a")
		sentinel := &turso.HTTPError{Status: 500, Body: []byte("boom")}
		client := &fakeClient{purgeErr: sentinel}
		onProgress, progress := collect()
		_, err := Run(context.Background(), Options{
			Store:      st,
			OnProgress: onProgress,
			Config:     remoteConfig(),
			Client:     client,
		})
		var httpErr *turso.HTTPError
		if !errors.As(err, &httpErr) || httpErr.Status != 500 {
			t.Fatalf("Run() error = %v, want HTTPError 500", err)
		}
		wantProgress := []string{
			"Connecting to remote...",
			"Purging local tombstones...",
			"Purging remote tombstones...",
		}
		if !reflect.DeepEqual(*progress, wantProgress) {
			t.Fatalf("progress = %#v, want %#v", *progress, wantProgress)
		}
		if client.purgeCalls != 1 {
			t.Fatalf("remote purge calls = %d, want 1", client.purgeCalls)
		}
		count, countErr := st.CountTombstones(context.Background())
		if countErr != nil || count != 0 {
			t.Fatalf("local tombstones = %d, err = %v; want 0", count, countErr)
		}
	})

	t.Run("local failure returns before remote purge", func(t *testing.T) {
		st := newTestStore(t)
		seedTombstones(t, st, "local-a")
		client := &fakeClient{purgeAffected: 1}
		if err := st.Close(); err != nil {
			t.Fatalf("Close() error = %v", err)
		}
		_, err := Run(context.Background(), Options{
			Store:  st,
			Config: remoteConfig(),
			Client: client,
		})
		if err == nil {
			t.Fatal("Run() error = nil, want closed-store error")
		}
		if client.ensureCalls != 1 {
			t.Fatalf("ensure calls = %d, want 1", client.ensureCalls)
		}
		if client.purgeCalls != 0 {
			t.Fatalf("remote purge calls = %d, want 0", client.purgeCalls)
		}
	})
}

func TestConfiguredUsesResolvedConfig(t *testing.T) {
	t.Parallel()

	st := newTestStore(t)
	client := &fakeClient{schemaExists: false}
	_, err := Run(context.Background(), Options{
		Store:  st,
		DryRun: true,
		Config: runtimeconfig.Config{
			TursoURL:       " libsql://db-org.turso.io ",
			TursoAuthToken: " tok ",
		},
		Client: client,
	})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if len(client.cfgCalls) == 0 || client.cfgCalls[0].URL != "https://db-org.turso.io" || client.cfgCalls[0].AuthToken != "tok" || client.cfgCalls[0].EncryptionKey != nil {
		t.Fatalf("cfg calls = %#v", client.cfgCalls)
	}
}
