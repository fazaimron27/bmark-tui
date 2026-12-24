package sync

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	runtimeconfig "github.com/fazaimron27/bmark-tui/internal/config"
	"github.com/fazaimron27/bmark-tui/internal/errs"
	"github.com/fazaimron27/bmark-tui/internal/model"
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
	upsertErr       error
	purgeErr        error

	schemaExists bool
	remote       []turso.RemoteLink
	meta         turso.FetchMeta

	cfgCalls          []turso.Config
	ensureCalls       int
	schemaExistsCalls int
	fetchCalls        int
	upsertCalls       int
	purgeCalls        int

	upserted []turso.RemoteLink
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
		links = append(links, cloneLink(link))
	}
	meta := turso.FetchMeta{
		CleartextFields:  make(map[string][]string, len(f.meta.CleartextFields)),
		CleartextAliases: append([]string(nil), f.meta.CleartextAliases...),
	}
	for alias, fields := range f.meta.CleartextFields {
		meta.CleartextFields[alias] = append([]string(nil), fields...)
	}
	return links, meta, nil
}

func (f *fakeClient) UpsertLinks(_ context.Context, cfg turso.Config, links []turso.RemoteLink) (int, error) {
	f.upsertCalls++
	f.cfgCalls = append(f.cfgCalls, cfg)
	if f.upsertErr != nil {
		return 0, f.upsertErr
	}
	for _, link := range links {
		f.upserted = append(f.upserted, cloneLink(link))
		replaced := false
		for i, remote := range f.remote {
			if linkAlias(remote) == linkAlias(link) {
				f.remote[i] = cloneLink(link)
				replaced = true
				break
			}
		}
		if !replaced {
			f.remote = append(f.remote, cloneLink(link))
		}
	}
	return len(links), nil
}

func (f *fakeClient) PurgeTombstones(_ context.Context, cfg turso.Config) (int64, error) {
	f.purgeCalls++
	f.cfgCalls = append(f.cfgCalls, cfg)
	if f.purgeErr != nil {
		return 0, f.purgeErr
	}
	kept := make([]turso.RemoteLink, 0, len(f.remote))
	var removed int64
	for _, link := range f.remote {
		if blank(link["deleted_at"]) == nil {
			kept = append(kept, link)
		} else {
			removed++
		}
	}
	f.remote = kept
	return removed, nil
}

func testConfig() runtimeconfig.Config {
	return runtimeconfig.Config{TursoURL: "https://test.turso.io", TursoAuthToken: "test-token"}
}

func newSyncStore(t *testing.T) (*store.Store, func() (*store.Store, error)) {
	t.Helper()
	now := time.Date(2026, 7, 11, 21, 27, 40, 0, time.UTC)
	path := filepath.Join(t.TempDir(), "bmark-tui.sqlite3")
	st, err := store.Open(path, store.WithNow(func() time.Time { return now }))
	if err != nil {
		t.Fatalf("store.Open() error = %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	open := func() (*store.Store, error) {
		return store.Open(path, store.WithNow(func() time.Time { return now }))
	}
	return st, open
}

type seedOpts struct {
	tags     string
	visits   int
	inserted string
	deleted  string
}

func seedLocal(t *testing.T, st *store.Store, alias, url, updated string, opts ...func(*seedOpts)) {
	t.Helper()
	o := seedOpts{inserted: updated}
	for _, opt := range opts {
		opt(&o)
	}
	updatedAt, err := store.ParseTime(updated)
	if err != nil {
		t.Fatalf("parse updated %q: %v", updated, err)
	}
	insertedAt, err := store.ParseTime(o.inserted)
	if err != nil {
		t.Fatalf("parse inserted %q: %v", o.inserted, err)
	}
	var deletedAt *time.Time
	if o.deleted != "" {
		parsed, err := store.ParseTime(o.deleted)
		if err != nil {
			t.Fatalf("parse deleted %q: %v", o.deleted, err)
		}
		deletedAt = &parsed
	}
	if _, err := st.UpsertSyncedLink(context.Background(), store.SyncedLink{
		ShortAlias:  alias,
		OriginalURL: url,
		Tags:        o.tags,
		VisitCount:  o.visits,
		InsertedAt:  insertedAt,
		UpdatedAt:   updatedAt,
		DeletedAt:   deletedAt,
	}); err != nil {
		t.Fatalf("seed local %s: %v", alias, err)
	}
}

func withSeedTags(tags string) func(*seedOpts) { return func(o *seedOpts) { o.tags = tags } }
func withSeedVisits(n int) func(*seedOpts)     { return func(o *seedOpts) { o.visits = n } }
func withSeedDeleted(v string) func(*seedOpts) { return func(o *seedOpts) { o.deleted = v } }

func localByAlias(t *testing.T, st *store.Store) map[string]model.Link {
	t.Helper()
	links, err := st.ListAllForSync(context.Background())
	if err != nil {
		t.Fatalf("ListAllForSync() error = %v", err)
	}
	out := make(map[string]model.Link, len(links))
	for _, link := range links {
		out[link.ShortAlias] = link
	}
	return out
}

func collector() (func(string), *[]string) {
	var lines []string
	return func(line string) { lines = append(lines, line) }, &lines
}

func TestDefaultRunnerNotConfigured(t *testing.T) {
	t.Parallel()

	openCalls := 0
	result, err := DefaultRunner{}.Run(context.Background(), Options{
		OpenStore: func() (*store.Store, error) {
			openCalls++
			return nil, errors.New("should not open")
		},
	})
	if !errors.Is(err, errs.ErrNotConfigured) {
		t.Fatalf("DefaultRunner.Run() error = %v, want ErrNotConfigured", err)
	}
	if result != (Result{}) {
		t.Fatalf("DefaultRunner.Run() result = %#v, want zero", result)
	}
	if openCalls != 0 {
		t.Fatalf("OpenStore called %d times on not-configured", openCalls)
	}

	result, err = Run(context.Background(), Options{})
	if !errors.Is(err, errs.ErrNotConfigured) {
		t.Fatalf("Run() error = %v, want ErrNotConfigured", err)
	}
	if result != (Result{}) {
		t.Fatalf("Run() result = %#v, want zero", result)
	}
}

func TestRunnerFunc(t *testing.T) {
	t.Parallel()

	var got Options
	want := Result{Pulled: 1, Pushed: 2, Unchanged: 3, DryRun: true}
	runner := RunnerFunc(func(_ context.Context, opts Options) (Result, error) {
		got = opts
		return want, nil
	})

	opts := Options{DryRun: true}
	gotResult, err := runner.Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("RunnerFunc.Run() error = %v", err)
	}
	if gotResult != want {
		t.Fatalf("RunnerFunc.Run() result = %#v, want %#v", gotResult, want)
	}
	if got.DryRun != true {
		t.Fatalf("options = %#v, want DryRun true", got)
	}
}

func TestRunDryRunReadOnly(t *testing.T) {
	t.Parallel()

	t.Run("existing remote table", func(t *testing.T) {
		st, openStore := newSyncStore(t)
		seedLocal(t, st, "gh", "https://github.com", "2026-01-01T00:00:00")
		before := localByAlias(t, st)

		client := &fakeClient{
			schemaExists: true,
			remote:       []turso.RemoteLink{row("hex", "https://hex.pm", "2026-02-01T00:00:00", withVisits(4))},
		}
		onProgress, progress := collector()
		result, err := Run(context.Background(), Options{
			DryRun:     true,
			OnProgress: onProgress,
			OpenStore:  openStore,
			Config:     testConfig(),
			Client:     client,
		})
		if err != nil {
			t.Fatalf("Run(dry) error = %v", err)
		}
		if result != (Result{Pulled: 1, Pushed: 1, Unchanged: 0, DryRun: true}) {
			t.Fatalf("result = %#v", result)
		}
		wantProgress := []string{
			"Connecting to remote...",
			"Fetching remote links...",
			"Merging 2 links...",
		}
		if !reflect.DeepEqual(*progress, wantProgress) {
			t.Fatalf("progress = %#v, want %#v", *progress, wantProgress)
		}
		if client.schemaExistsCalls != 1 || client.ensureCalls != 0 || client.fetchCalls != 1 || client.upsertCalls != 0 || client.purgeCalls != 0 {
			t.Fatalf("calls: schemaExists=%d ensure=%d fetch=%d upsert=%d purge=%d",
				client.schemaExistsCalls, client.ensureCalls, client.fetchCalls, client.upsertCalls, client.purgeCalls)
		}
		if len(client.cfgCalls) == 0 || client.cfgCalls[0].URL != "https://test.turso.io" || client.cfgCalls[0].AuthToken != "test-token" || client.cfgCalls[0].EncryptionKey != nil {
			t.Fatalf("cfg calls = %#v", client.cfgCalls)
		}
		if after := localByAlias(t, st); !reflect.DeepEqual(before, after) {
			t.Fatalf("dry-run modified local store: before=%#v after=%#v", before, after)
		}
	})

	t.Run("absent remote table treated as empty without fetch or writes", func(t *testing.T) {
		st, openStore := newSyncStore(t)
		seedLocal(t, st, "gh", "https://github.com", "2026-01-01T00:00:00")
		client := &fakeClient{schemaExists: false, fetchErr: errors.New("fetch must not run")}
		onProgress, progress := collector()
		result, err := Run(context.Background(), Options{
			DryRun:     true,
			OnProgress: onProgress,
			OpenStore:  openStore,
			Config:     testConfig(),
			Client:     client,
		})
		if err != nil {
			t.Fatalf("Run(dry) error = %v", err)
		}
		if result != (Result{Pulled: 0, Pushed: 1, Unchanged: 0, DryRun: true}) {
			t.Fatalf("result = %#v", result)
		}
		wantProgress := []string{
			"Connecting to remote...",
			"Fetching remote links...",
			"Merging 1 links...",
		}
		if !reflect.DeepEqual(*progress, wantProgress) {
			t.Fatalf("progress = %#v", *progress)
		}
		if client.ensureCalls != 0 || client.fetchCalls != 0 || client.upsertCalls != 0 || client.schemaExistsCalls != 1 {
			t.Fatalf("calls: schemaExists=%d ensure=%d fetch=%d upsert=%d",
				client.schemaExistsCalls, client.ensureCalls, client.fetchCalls, client.upsertCalls)
		}
	})
}

func TestRunRealSyncPushAndPull(t *testing.T) {
	t.Parallel()

	st, openStore := newSyncStore(t)
	seedLocal(t, st, "gh", "https://github.com", "2026-01-01T00:00:00", withSeedTags("dev,git"), withSeedVisits(3))
	client := &fakeClient{
		remote: []turso.RemoteLink{row("hex", "https://hex.pm", "2026-02-01T03:04:05", withVisits(4), withTags("elixir"))},
	}
	onProgress, progress := collector()
	result, err := Run(context.Background(), Options{
		OnProgress: onProgress,
		OpenStore:  openStore,
		Config:     testConfig(),
		Client:     client,
	})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result != (Result{Pulled: 1, Pushed: 1, Unchanged: 0}) {
		t.Fatalf("result = %#v", result)
	}
	wantProgress := []string{
		"Connecting to remote...",
		"Fetching remote links...",
		"Merging 2 links...",
		"Pushing 1 links to remote...",
		"Pulling 1 links from remote...",
	}
	if !reflect.DeepEqual(*progress, wantProgress) {
		t.Fatalf("progress = %#v, want %#v", *progress, wantProgress)
	}
	if client.ensureCalls != 1 || client.fetchCalls != 1 || client.upsertCalls != 1 || client.schemaExistsCalls != 0 {
		t.Fatalf("calls: ensure=%d fetch=%d upsert=%d schemaExists=%d",
			client.ensureCalls, client.fetchCalls, client.upsertCalls, client.schemaExistsCalls)
	}
	if len(client.upserted) != 1 {
		t.Fatalf("upserted = %#v", client.upserted)
	}
	pushed := client.upserted[0]
	if pushed["short_alias"] != "gh" || pushed["original_url"] != "https://github.com" || pushed["tags"] != "dev,git" ||
		pushed["visit_count"] != int64(3) || pushed["inserted_at"] != "2026-01-01T00:00:00" || pushed["updated_at"] != "2026-01-01T00:00:00" || pushed["deleted_at"] != nil {
		t.Fatalf("pushed row = %#v", pushed)
	}

	local := localByAlias(t, st)
	if len(local) != 2 {
		t.Fatalf("local rows = %d, want 2", len(local))
	}
	hex := local["hex"]
	if hex.OriginalURL != "https://hex.pm" || hex.Tags != "elixir" || hex.VisitCount != 4 {
		t.Fatalf("pulled link = %#v", hex)
	}
	if store.FormatTime(hex.InsertedAt) != "2026-02-01T03:04:05" || store.FormatTime(hex.UpdatedAt) != "2026-02-01T03:04:05" {
		t.Fatalf("pulled timestamps = inserted %s updated %s", store.FormatTime(hex.InsertedAt), store.FormatTime(hex.UpdatedAt))
	}
	if hex.DeletedAt != nil {
		t.Fatalf("pulled deleted_at = %v, want nil", hex.DeletedAt)
	}
}

func TestRunSkipsEmptyPushOrPull(t *testing.T) {
	t.Parallel()

	t.Run("no push", func(t *testing.T) {
		_, openStore := newSyncStore(t)
		client := &fakeClient{remote: []turso.RemoteLink{row("hex", "https://hex.pm", "2026-02-01T00:00:00")}}
		onProgress, progress := collector()
		result, err := Run(context.Background(), Options{
			OnProgress: onProgress,
			OpenStore:  openStore,
			Config:     testConfig(),
			Client:     client,
		})
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if result != (Result{Pulled: 1, Pushed: 0, Unchanged: 0}) {
			t.Fatalf("result = %#v", result)
		}
		for _, line := range *progress {
			if strings.HasPrefix(line, "Pushing") {
				t.Fatalf("unexpected push progress: %#v", *progress)
			}
		}
		if client.upsertCalls != 0 {
			t.Fatalf("upsert calls = %d, want 0", client.upsertCalls)
		}
	})

	t.Run("no pull", func(t *testing.T) {
		st, openStore := newSyncStore(t)
		seedLocal(t, st, "gh", "https://github.com", "2026-01-01T00:00:00")
		client := &fakeClient{}
		onProgress, progress := collector()
		result, err := Run(context.Background(), Options{
			OnProgress: onProgress,
			OpenStore:  openStore,
			Config:     testConfig(),
			Client:     client,
		})
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if result != (Result{Pulled: 0, Pushed: 1, Unchanged: 0}) {
			t.Fatalf("result = %#v", result)
		}
		for _, line := range *progress {
			if strings.HasPrefix(line, "Pulling") {
				t.Fatalf("unexpected pull progress: %#v", *progress)
			}
		}
	})
}

func TestRunSchemaAndFetchErrorsSkipStore(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		client *fakeClient
		dryRun bool
		want   []string
	}{
		{
			name:   "ensure error",
			client: &fakeClient{ensureErr: errors.New("ensure boom")},
			want:   []string{"Connecting to remote..."},
		},
		{
			name:   "schema exists error dry-run",
			client: &fakeClient{schemaExistsErr: errors.New("inspect boom")},
			dryRun: true,
			want:   []string{"Connecting to remote..."},
		},
		{
			name:   "fetch error",
			client: &fakeClient{fetchErr: errors.New("fetch boom")},
			want:   []string{"Connecting to remote...", "Fetching remote links..."},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			openCalls := 0
			onProgress, progress := collector()
			_, err := Run(context.Background(), Options{
				DryRun:     tt.dryRun,
				OnProgress: onProgress,
				OpenStore: func() (*store.Store, error) {
					openCalls++
					return nil, errors.New("should not open")
				},
				Config: testConfig(),
				Client: tt.client,
			})
			if err == nil {
				t.Fatal("Run() error = nil, want error")
			}
			if openCalls != 0 {
				t.Fatalf("OpenStore called %d times", openCalls)
			}
			if !reflect.DeepEqual(*progress, tt.want) {
				t.Fatalf("progress = %#v, want %#v", *progress, tt.want)
			}
		})
	}
}

func TestRunPushFailureDoesNotPull(t *testing.T) {
	t.Parallel()

	st, openStore := newSyncStore(t)
	seedLocal(t, st, "gh", "https://github.com", "2026-01-01T00:00:00")
	before := localByAlias(t, st)
	sentinel := errors.New("push boom")
	client := &fakeClient{
		remote:    []turso.RemoteLink{row("hex", "https://hex.pm", "2026-02-01T00:00:00")},
		upsertErr: sentinel,
	}
	onProgress, progress := collector()
	_, err := Run(context.Background(), Options{
		OnProgress: onProgress,
		OpenStore:  openStore,
		Config:     testConfig(),
		Client:     client,
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("Run() error = %v, want sentinel", err)
	}
	if after := localByAlias(t, st); !reflect.DeepEqual(before, after) {
		t.Fatalf("local store changed after push failure: %#v", after)
	}
	for _, line := range *progress {
		if strings.HasPrefix(line, "Pulling") {
			t.Fatalf("pull ran after push failure: %#v", *progress)
		}
	}
}

func TestRunPullFailureRollsBack(t *testing.T) {
	t.Parallel()

	st, openStore := newSyncStore(t)
	seedLocal(t, st, "a", "https://old.example", "2026-01-01T00:00:00")
	before := localByAlias(t, st)

	client := &fakeClient{
		remote: []turso.RemoteLink{
			row("a", "https://new.example", "2026-06-01T00:00:00"),
			row("b", "not-a-valid-url", "2026-06-01T00:00:00"),
		},
	}
	onProgress, progress := collector()
	_, err := Run(context.Background(), Options{
		OnProgress: onProgress,
		OpenStore:  openStore,
		Config:     testConfig(),
		Client:     client,
	})
	if err == nil {
		t.Fatal("Run() error = nil, want validation error")
	}
	if !strings.Contains(err.Error(), "original_url") {
		t.Fatalf("Run() error = %v, want original_url validation error", err)
	}
	after := localByAlias(t, st)
	if len(after) != 1 || after["a"].OriginalURL != "https://old.example" {
		t.Fatalf("local transaction was not rolled back: %#v", after)
	}
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("local store changed: before=%#v after=%#v", before, after)
	}
	if len(*progress) < 4 || (*progress)[3] != "Pulling 2 links from remote..." {
		t.Fatalf("progress = %#v", *progress)
	}
}

func TestRunIdempotentSecondRun(t *testing.T) {
	t.Parallel()

	st, openStore := newSyncStore(t)
	seedLocal(t, st, "gh", "https://github.com", "2026-01-01T00:00:00", withSeedVisits(3))
	client := &fakeClient{}

	first, err := Run(context.Background(), Options{
		OpenStore: openStore,
		Config:    testConfig(),
		Client:    client,
	})
	if err != nil {
		t.Fatalf("first Run() error = %v", err)
	}
	if first != (Result{Pulled: 0, Pushed: 1, Unchanged: 0}) {
		t.Fatalf("first result = %#v", first)
	}

	onProgress, progress := collector()
	second, err := Run(context.Background(), Options{
		OnProgress: onProgress,
		OpenStore:  openStore,
		Config:     testConfig(),
		Client:     client,
	})
	if err != nil {
		t.Fatalf("second Run() error = %v", err)
	}
	if second != (Result{Pulled: 0, Pushed: 0, Unchanged: 1}) {
		t.Fatalf("second result = %#v", second)
	}
	wantProgress := []string{
		"Connecting to remote...",
		"Fetching remote links...",
		"Merging 1 links...",
	}
	if !reflect.DeepEqual(*progress, wantProgress) {
		t.Fatalf("second progress = %#v", *progress)
	}
	if client.upsertCalls != 1 {
		t.Fatalf("upsert calls = %d, want 1 total", client.upsertCalls)
	}
}

func TestRunTombstonePropagationAndResurrection(t *testing.T) {
	t.Parallel()

	t.Run("local deletion pushes tombstone", func(t *testing.T) {
		st, openStore := newSyncStore(t)
		seedLocal(t, st, "gh", "https://github.com", "2026-06-01T00:00:00", withSeedDeleted("2026-06-01T00:00:00"))
		client := &fakeClient{remote: []turso.RemoteLink{row("gh", "https://github.com", "2026-01-01T00:00:00")}}
		result, err := Run(context.Background(), Options{
			OpenStore: openStore,
			Config:    testConfig(),
			Client:    client,
		})
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if result.Pushed != 1 || result.Pulled != 0 {
			t.Fatalf("result = %#v", result)
		}
		if len(client.upserted) != 1 || client.upserted[0]["deleted_at"] != "2026-06-01T00:00:00" {
			t.Fatalf("upserted = %#v", client.upserted)
		}
		local := localByAlias(t, st)
		if local["gh"].DeletedAt == nil {
			t.Fatal("local tombstone was unexpectedly resurrected")
		}
	})

	t.Run("remote deletion pulls tombstone", func(t *testing.T) {
		st, openStore := newSyncStore(t)
		seedLocal(t, st, "gh", "https://github.com", "2026-01-01T00:00:00")
		client := &fakeClient{remote: []turso.RemoteLink{
			row("gh", "https://github.com", "2026-06-01T00:00:00", withDeletedAt("2026-06-01T00:00:00")),
		}}
		result, err := Run(context.Background(), Options{
			OpenStore: openStore,
			Config:    testConfig(),
			Client:    client,
		})
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if result.Pulled != 1 || result.Pushed != 0 {
			t.Fatalf("result = %#v", result)
		}
		local := localByAlias(t, st)
		if local["gh"].DeletedAt == nil || store.FormatTime(*local["gh"].DeletedAt) != "2026-06-01T00:00:00" {
			t.Fatalf("local tombstone = %#v", local["gh"])
		}
	})

	t.Run("newer live row resurrects remote tombstone", func(t *testing.T) {
		st, openStore := newSyncStore(t)
		seedLocal(t, st, "gh", "https://new.example", "2026-06-01T00:00:00")
		client := &fakeClient{remote: []turso.RemoteLink{
			row("gh", "https://github.com", "2026-01-01T00:00:00", withDeletedAt("2026-01-01T00:00:00")),
		}}
		result, err := Run(context.Background(), Options{
			OpenStore: openStore,
			Config:    testConfig(),
			Client:    client,
		})
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if result.Pushed != 1 || result.Pulled != 0 {
			t.Fatalf("result = %#v", result)
		}
		if len(client.upserted) != 1 || client.upserted[0]["deleted_at"] != nil || client.upserted[0]["original_url"] != "https://new.example" {
			t.Fatalf("upserted = %#v", client.upserted)
		}
	})
}

func TestRunTimestampPreservation(t *testing.T) {
	t.Parallel()

	st, openStore := newSyncStore(t)
	client := &fakeClient{remote: []turso.RemoteLink{
		row("hex", "https://hex.pm", "2026-02-01T03:04:05", withInsertedAt("2026-01-15T01:02:03")),
	}}
	if _, err := Run(context.Background(), Options{
		OpenStore: openStore,
		Config:    testConfig(),
		Client:    client,
	}); err != nil {
		t.Fatalf("first Run() error = %v", err)
	}
	local := localByAlias(t, st)["hex"]
	if store.FormatTime(local.InsertedAt) != "2026-01-15T01:02:03" || store.FormatTime(local.UpdatedAt) != "2026-02-01T03:04:05" {
		t.Fatalf("timestamps = %s / %s", store.FormatTime(local.InsertedAt), store.FormatTime(local.UpdatedAt))
	}

	second, err := Run(context.Background(), Options{
		OpenStore: openStore,
		Config:    testConfig(),
		Client:    client,
	})
	if err != nil {
		t.Fatalf("second Run() error = %v", err)
	}
	if second != (Result{Unchanged: 1}) {
		t.Fatalf("second result = %#v", second)
	}
}

func TestRunEncryptionForcing(t *testing.T) {
	cfg := testConfig()
	cfg.SyncPassphrase = "test passphrase"

	t.Run("cleartext metadata forces re-encrypting push with plaintext merged row", func(t *testing.T) {
		st, openStore := newSyncStore(t)
		seedLocal(t, st, "gh", "https://github.com/a?b=1", "2026-01-01T00:00:00", withSeedTags("dev,go"))
		remoteRow := row("gh", "https://github.com/a?b=1", "2026-01-01T00:00:00", withTags("dev,go"))
		client := &fakeClient{
			remote: []turso.RemoteLink{remoteRow},
			meta: turso.FetchMeta{
				CleartextFields:  map[string][]string{"gh": {"original_url", "tags"}},
				CleartextAliases: []string{"gh"},
			},
		}

		dry, err := Run(context.Background(), Options{
			DryRun:    true,
			OpenStore: openStore,
			Config:    cfg,
			Client:    client,
		})
		if err != nil {
			t.Fatalf("dry Run() error = %v", err)
		}
		if dry != (Result{Pulled: 0, Pushed: 1, Unchanged: 0, DryRun: true}) {
			t.Fatalf("dry result = %#v", dry)
		}
		if client.upsertCalls != 0 {
			t.Fatalf("dry run upsert calls = %d", client.upsertCalls)
		}
		if len(client.cfgCalls) == 0 || len(client.cfgCalls[0].EncryptionKey) != 32 {
			t.Fatalf("resolved key = %#v", client.cfgCalls)
		}

		applied, err := Run(context.Background(), Options{
			OnProgress: func(string) {},
			OpenStore:  openStore,
			Config:     cfg,
			Client:     client,
		})
		if err != nil {
			t.Fatalf("real Run() error = %v", err)
		}
		if applied != (Result{Pulled: 0, Pushed: 1, Unchanged: 0}) {
			t.Fatalf("real result = %#v", applied)
		}
		if len(client.upserted) != 1 {
			t.Fatalf("upserted = %#v", client.upserted)
		}
		pushed := client.upserted[0]
		if pushed["original_url"] != "https://github.com/a?b=1" || pushed["tags"] != "dev,go" {
			t.Fatalf("forced push row = %#v, want plaintext merged row", pushed)
		}
		if strings.HasPrefix(pushed["original_url"].(string), "bm1:") || strings.HasPrefix(pushed["tags"].(string), "bm1:") {
			t.Fatalf("sync pre-encrypted the pushed row: %#v", pushed)
		}

		// Simulate the real client having encrypted the row; the next run is
		// unchanged and does not push again.
		client.meta = turso.FetchMeta{}
		client.upserted = nil
		second, err := Run(context.Background(), Options{
			OnProgress: func(string) {},
			OpenStore:  openStore,
			Config:     cfg,
			Client:     client,
		})
		if err != nil {
			t.Fatalf("second Run() error = %v", err)
		}
		if second != (Result{Unchanged: 1}) {
			t.Fatalf("second result = %#v", second)
		}
		if len(client.upserted) != 0 {
			t.Fatalf("second run pushed %#v", client.upserted)
		}
	})

	t.Run("disabled key ignores cleartext metadata", func(t *testing.T) {
		st, openStore := newSyncStore(t)
		seedLocal(t, st, "gh", "https://github.com", "2026-01-01T00:00:00")
		client := &fakeClient{
			remote: []turso.RemoteLink{row("gh", "https://github.com", "2026-01-01T00:00:00")},
			meta:   turso.FetchMeta{CleartextAliases: []string{"gh"}},
		}
		result, err := Run(context.Background(), Options{
			OpenStore: openStore,
			Config:    testConfig(),
			Client:    client,
		})
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if result != (Result{Unchanged: 1}) || client.upsertCalls != 0 {
			t.Fatalf("result = %#v upsertCalls=%d", result, client.upsertCalls)
		}
	})

	t.Run("mixed encrypted and cleartext remote fields force from decrypted row", func(t *testing.T) {
		st, openStore := newSyncStore(t)
		seedLocal(t, st, "gh", "https://github.com", "2026-01-01T00:00:00", withSeedTags("dev"))
		// FetchLinks has already decrypted original_url; tags was cleartext and is
		// flagged in metadata. Merged row is plaintext.
		client := &fakeClient{
			remote: []turso.RemoteLink{row("gh", "https://github.com", "2026-01-01T00:00:00", withTags("dev"))},
			meta:   turso.FetchMeta{CleartextFields: map[string][]string{"gh": {"tags"}}, CleartextAliases: []string{"gh"}},
		}
		result, err := Run(context.Background(), Options{
			OpenStore: openStore,
			Config:    cfg,
			Client:    client,
		})
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if result.Pushed != 1 || len(client.upserted) != 1 {
			t.Fatalf("result = %#v upserted=%#v", result, client.upserted)
		}
		if client.upserted[0]["original_url"] != "https://github.com" || client.upserted[0]["tags"] != "dev" {
			t.Fatalf("upserted = %#v", client.upserted[0])
		}
	})
}

func TestRunContextCancellation(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	client := &fakeClient{ensureErr: ctx.Err()}
	_, err := Run(ctx, Options{
		OpenStore: func() (*store.Store, error) { return nil, errors.New("should not open") },
		Config:    testConfig(),
		Client:    client,
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Run() error = %v, want context.Canceled", err)
	}
}

func TestRunPropagatesTypedErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		client *fakeClient
		check  func(error) bool
	}{
		{
			name:   "http error",
			client: &fakeClient{ensureErr: &turso.HTTPError{Status: 401, Body: []byte("no")}},
			check: func(err error) bool {
				var httpErr *turso.HTTPError
				return errors.As(err, &httpErr) && httpErr.Status == 401
			},
		},
		{
			name:   "transport error",
			client: &fakeClient{ensureErr: &turso.TransportError{Err: errors.New("dial")}},
			check: func(err error) bool {
				var transportErr *turso.TransportError
				return errors.As(err, &transportErr)
			},
		},
		{
			name:   "remote encrypted",
			client: &fakeClient{fetchErr: errs.ErrRemoteEncrypted},
			check:  func(err error) bool { return errors.Is(err, errs.ErrRemoteEncrypted) },
		},
		{
			name:   "decryption failed",
			client: &fakeClient{fetchErr: errs.ErrDecryptionFailed},
			check:  func(err error) bool { return errors.Is(err, errs.ErrDecryptionFailed) },
		},
		{
			name:   "remote error",
			client: &fakeClient{fetchErr: &turso.RemoteError{Message: "no such table: links"}},
			check: func(err error) bool {
				var remoteErr *turso.RemoteError
				return errors.As(err, &remoteErr) && remoteErr.Message == "no such table: links"
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Run(context.Background(), Options{
				OpenStore: func() (*store.Store, error) { return nil, errors.New("should not open") },
				Config:    testConfig(),
				Client:    tt.client,
			})
			if err == nil || !tt.check(err) {
				t.Fatalf("Run() error = %v", err)
			}
		})
	}
}
