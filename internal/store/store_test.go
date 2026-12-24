package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/fazaimron27/bmark-tui/internal/errs"
	"github.com/fazaimron27/bmark-tui/test/helpers"
)

var testNow = time.Date(2026, 12, 24, 10, 0, 0, 750_000_000, time.UTC)

func openTestStore(t *testing.T, clock *helpers.FakeClock) *Store {
	t.Helper()
	if clock == nil {
		clock = helpers.NewFakeClock(testNow)
	}
	path := filepath.Join(t.TempDir(), "nested", "bmark-tui.sqlite3")
	st, err := Open(path, WithNow(clock.Now))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	t.Cleanup(func() {
		if err := st.Close(); err != nil {
			t.Errorf("Close() error = %v", err)
		}
	})
	return st
}

func copyFixture(t *testing.T, name string) string {
	t.Helper()
	source := filepath.Join("..", "..", "testdata", "compat", name)
	data, err := os.ReadFile(source)
	if err != nil {
		t.Fatalf("read fixture %s: %v", source, err)
	}
	destination := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(destination, data, 0o644); err != nil {
		t.Fatalf("write fixture copy: %v", err)
	}
	return destination
}

func TestFreshDatabaseSchemaMatchesElixir(t *testing.T) {
	t.Parallel()

	clock := helpers.NewFakeClock(testNow)
	path := filepath.Join(t.TempDir(), "nested", "dir", "fresh.sqlite3")
	st, err := Open(path, WithNow(clock.Now))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	wantSQL := map[string]string{
		"links":                   `CREATE TABLE "links" ("id" INTEGER PRIMARY KEY AUTOINCREMENT, "short_alias" TEXT NOT NULL, "original_url" TEXT NOT NULL, "tags" TEXT DEFAULT '' NOT NULL, "visit_count" INTEGER DEFAULT 0 NOT NULL, "inserted_at" TEXT NOT NULL, "updated_at" TEXT NOT NULL, "deleted_at" TEXT)`,
		"links_short_alias_index": `CREATE UNIQUE INDEX "links_short_alias_index" ON "links" ("short_alias") WHERE deleted_at IS NULL`,
		"schema_migrations":       `CREATE TABLE "schema_migrations" ("version" INTEGER PRIMARY KEY, "inserted_at" TEXT)`,
	}

	for name, want := range wantSQL {
		var got string
		err := st.conn().QueryRowContext(
			ctx,
			`SELECT sql FROM sqlite_master WHERE name = ?`,
			name,
		).Scan(&got)
		if err != nil {
			t.Fatalf("query sqlite_master for %s: %v", name, err)
		}
		if got != want {
			t.Errorf("%s DDL = %q, want %q", name, got, want)
		}
	}

	var count int
	if err := st.conn().QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&count); err != nil {
		t.Fatalf("count migrations: %v", err)
	}
	if count != 2 {
		t.Fatalf("schema_migrations count = %d, want 2", count)
	}

	rows, err := st.conn().QueryContext(ctx, `SELECT version, inserted_at FROM schema_migrations ORDER BY version`)
	if err != nil {
		t.Fatalf("query migrations: %v", err)
	}
	defer func() { _ = rows.Close() }()

	var versions []int64
	for rows.Next() {
		var version int64
		var insertedAt string
		if err := rows.Scan(&version, &insertedAt); err != nil {
			t.Fatalf("scan migration: %v", err)
		}
		versions = append(versions, version)
		if insertedAt != "2026-12-24T10:00:00" {
			t.Errorf("migration %d inserted_at = %q, want truncated fixed time", version, insertedAt)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate migrations: %v", err)
	}
	if len(versions) != 2 || versions[0] != 20260423000000 || versions[1] != 20260710000000 {
		t.Fatalf("versions = %v, want [20260423000000 20260710000000]", versions)
	}

	// Migrate is idempotent.
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("second Migrate() error = %v", err)
	}
	if err := st.conn().QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&count); err != nil {
		t.Fatalf("count migrations after re-run: %v", err)
	}
	if count != 2 {
		t.Fatalf("schema_migrations count after re-run = %d, want 2", count)
	}
}

func TestOpenRestrictsPermissions(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permissions are not enforced on Windows")
	}

	root := t.TempDir()
	dbPath := filepath.Join(root, "private", "bmark-tui.sqlite3")
	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	dirInfo, err := os.Stat(filepath.Dir(dbPath))
	if err != nil {
		t.Fatal(err)
	}
	if perm := dirInfo.Mode().Perm(); perm != 0o700 {
		t.Errorf("database dir permissions = %o, want 700", perm)
	}
	for _, path := range []string{dbPath, dbPath + "-wal", dbPath + "-shm"} {
		info, err := os.Stat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Errorf("%s permissions = %o, want 600", filepath.Base(path), perm)
		}
	}
}

func TestConcurrentOpenAndMigration(t *testing.T) {
	t.Parallel()

	dbPath := filepath.Join(t.TempDir(), "concurrent.sqlite3")
	const workers = 8
	start := make(chan struct{})
	errsCh := make(chan error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			st, err := Open(dbPath)
			if err != nil {
				errsCh <- err
				return
			}
			if _, err := st.CreateLink(context.Background(), CreateParams{
				ShortAlias:  fmt.Sprintf("alias-%d", i),
				OriginalURL: "https://example.com",
			}); err != nil {
				errsCh <- err
			}
			if err := st.Close(); err != nil {
				errsCh <- err
			}
		}()
	}
	close(start)
	wg.Wait()
	close(errsCh)
	for err := range errsCh {
		t.Errorf("concurrent Open() error = %v", err)
	}

	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open() after concurrent migration error = %v", err)
	}
	defer func() { _ = st.Close() }()
	var count int
	if err := st.conn().QueryRowContext(context.Background(), `SELECT COUNT(*) FROM schema_migrations`).Scan(&count); err != nil {
		t.Fatalf("count migrations: %v", err)
	}
	if count != 2 {
		t.Fatalf("schema_migrations count = %d, want 2", count)
	}
}

func TestOpenExistingElixirDatabaseNoOp(t *testing.T) {
	t.Parallel()

	path := copyFixture(t, "elixir_db.sqlite3")
	clock := helpers.NewFakeClock(testNow)
	st, err := Open(path, WithNow(clock.Now))
	if err != nil {
		t.Fatalf("Open(elixir fixture) error = %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	links, err := st.ListAllForSync(ctx)
	if err != nil {
		t.Fatalf("ListAllForSync() error = %v", err)
	}
	if len(links) != 4 {
		t.Fatalf("ListAllForSync() returned %d links, want 4", len(links))
	}

	wantAliases := []string{"ecto", "gh", "hex", "old"}
	for i, want := range wantAliases {
		if links[i].ShortAlias != want {
			t.Errorf("links[%d].ShortAlias = %q, want %q", i, links[i].ShortAlias, want)
		}
	}

	gh := links[1]
	if gh.OriginalURL != "https://github.com" || gh.Tags != "dev,git" || gh.VisitCount != 3 {
		t.Errorf("gh row = %+v", gh)
	}
	if FormatTime(gh.InsertedAt) != "2026-01-01T00:00:00" || FormatTime(gh.UpdatedAt) != "2026-01-01T00:00:00" {
		t.Errorf("gh timestamps = %v / %v", gh.InsertedAt, gh.UpdatedAt)
	}
	if gh.DeletedAt != nil {
		t.Errorf("gh DeletedAt = %v, want nil", gh.DeletedAt)
	}

	old := links[3]
	if old.DeletedAt == nil || FormatTime(*old.DeletedAt) != "2026-03-01T12:00:00" {
		t.Errorf("old DeletedAt = %v, want 2026-03-01T12:00:00", old.DeletedAt)
	}

	live, err := st.ListLinks(ctx, Filter{})
	if err != nil {
		t.Fatalf("ListLinks() error = %v", err)
	}
	if len(live) != 3 {
		t.Fatalf("ListLinks() returned %d live links, want 3", len(live))
	}

	// Migrations were already applied and must not be re-recorded.
	rows, err := st.conn().QueryContext(ctx, `SELECT version, inserted_at FROM schema_migrations ORDER BY version`)
	if err != nil {
		t.Fatalf("query migrations: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var migrationCount int
	for rows.Next() {
		var version int64
		var insertedAt string
		if err := rows.Scan(&version, &insertedAt); err != nil {
			t.Fatalf("scan migration: %v", err)
		}
		migrationCount++
		if insertedAt != "2026-01-01T00:00:00" {
			t.Errorf("migration %d inserted_at changed to %q", version, insertedAt)
		}
	}
	if migrationCount != 2 {
		t.Errorf("migration count = %d, want 2", migrationCount)
	}

	// Go writes are readable through raw SQL.
	created, err := st.CreateLink(ctx, CreateParams{
		ShortAlias:  "go-site",
		OriginalURL: "https://go.dev",
		Tags:        "go,dev",
		VisitCount:  2,
	})
	if err != nil {
		t.Fatalf("CreateLink() error = %v", err)
	}
	var rawAlias, rawURL, rawInserted string
	if err := st.conn().QueryRowContext(
		ctx,
		`SELECT short_alias, original_url, inserted_at FROM links WHERE id = ?`,
		created.ID,
	).Scan(&rawAlias, &rawURL, &rawInserted); err != nil {
		t.Fatalf("raw select: %v", err)
	}
	if rawAlias != "go-site" || rawURL != "https://go.dev" || rawInserted != "2026-12-24T10:00:00" {
		t.Errorf("raw row = %q %q %q", rawAlias, rawURL, rawInserted)
	}
}

func TestOpenMigratesV1ElixirDatabase(t *testing.T) {
	t.Parallel()

	path := copyFixture(t, "elixir_db_v1.sqlite3")
	st, err := Open(path)
	if err != nil {
		t.Fatalf("Open(v1 fixture) error = %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	var count int
	if err := st.conn().QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&count); err != nil {
		t.Fatalf("count migrations: %v", err)
	}
	if count != 2 {
		t.Fatalf("migration count = %d, want 2", count)
	}

	var tableSQL, indexSQL string
	if err := st.conn().QueryRowContext(ctx, `SELECT sql FROM sqlite_master WHERE name = 'links'`).Scan(&tableSQL); err != nil {
		t.Fatalf("read links DDL: %v", err)
	}
	if err := st.conn().QueryRowContext(ctx, `SELECT sql FROM sqlite_master WHERE name = 'links_short_alias_index'`).Scan(&indexSQL); err != nil {
		t.Fatalf("read index DDL: %v", err)
	}
	wantTable := `CREATE TABLE "links" ("id" INTEGER PRIMARY KEY AUTOINCREMENT, "short_alias" TEXT NOT NULL, "original_url" TEXT NOT NULL, "tags" TEXT DEFAULT '' NOT NULL, "visit_count" INTEGER DEFAULT 0 NOT NULL, "inserted_at" TEXT NOT NULL, "updated_at" TEXT NOT NULL, "deleted_at" TEXT)`
	wantIndex := `CREATE UNIQUE INDEX "links_short_alias_index" ON "links" ("short_alias") WHERE deleted_at IS NULL`
	if tableSQL != wantTable {
		t.Errorf("links DDL = %q, want %q", tableSQL, wantTable)
	}
	if indexSQL != wantIndex {
		t.Errorf("index DDL = %q, want %q", indexSQL, wantIndex)
	}

	links, err := st.ListLinks(ctx, Filter{})
	if err != nil {
		t.Fatalf("ListLinks() error = %v", err)
	}
	if len(links) != 2 || links[0].ShortAlias != "legacy" || links[1].ShortAlias != "second" {
		t.Fatalf("migrated links = %+v", links)
	}
	if links[0].VisitCount != 5 || links[0].Tags != "old,tag" {
		t.Errorf("legacy row = %+v", links[0])
	}
	if links[0].DeletedAt != nil {
		t.Errorf("legacy DeletedAt = %v, want nil", links[0].DeletedAt)
	}

	// The migrated database now supports tombstones and alias resurrection.
	if _, err := st.DeleteSoftByAlias(ctx, "legacy"); err != nil {
		t.Fatalf("DeleteSoftByAlias() error = %v", err)
	}
	live, err := st.ListLinks(ctx, Filter{})
	if err != nil {
		t.Fatalf("ListLinks() after delete error = %v", err)
	}
	if len(live) != 1 || live[0].ShortAlias != "second" {
		t.Fatalf("live links after delete = %+v", live)
	}
}

func TestFormatAndParseTime(t *testing.T) {
	t.Parallel()

	location := time.FixedZone("UTC+2", 2*60*60)
	input := time.Date(2026, 12, 24, 12, 34, 56, 987_654_321, location)
	if got, want := FormatTime(input), "2026-12-24T10:34:56"; got != want {
		t.Fatalf("FormatTime() = %q, want %q", got, want)
	}

	tests := []struct {
		name  string
		value string
		want  string
	}{
		{name: "seconds", value: "2026-01-02T03:04:05", want: "2026-01-02T03:04:05"},
		{name: "fractional", value: "2026-01-02T03:04:05.123456", want: "2026-01-02T03:04:05.123456"},
		{name: "space", value: "2026-01-02 03:04:05", want: "2026-01-02T03:04:05"},
		{name: "space fractional", value: "2026-01-02 03:04:05.5", want: "2026-01-02T03:04:05.5"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := ParseTime(tt.value)
			if err != nil {
				t.Fatalf("ParseTime(%q) error = %v", tt.value, err)
			}
			if got.Location() != time.UTC {
				t.Errorf("location = %v, want UTC", got.Location())
			}
			if formatted := got.Format("2006-01-02T15:04:05.999999999"); formatted != tt.want {
				t.Errorf("parsed = %q, want %q", formatted, tt.want)
			}
			if FormatTime(got) != tt.want[:19] {
				t.Errorf("FormatTime(parsed) = %q, want %q", FormatTime(got), tt.want[:19])
			}
		})
	}

	for _, invalid := range []string{"", "2026-01-02", "not-a-date", "2026-13-01T00:00:00"} {
		if _, err := ParseTime(invalid); err == nil {
			t.Errorf("ParseTime(%q) = nil error, want error", invalid)
		}
	}
}

func TestParseNullableTime(t *testing.T) {
	t.Parallel()

	for _, value := range []sql.NullString{{}, {String: "", Valid: true}} {
		got, err := parseNullableTime(value)
		if err != nil || got != nil {
			t.Fatalf("parseNullableTime(%+v) = (%v, %v), want (nil, nil)", value, got, err)
		}
	}

	got, err := parseNullableTime(sql.NullString{String: "2026-03-01T12:00:00", Valid: true})
	if err != nil {
		t.Fatalf("parseNullableTime() error = %v", err)
	}
	if got == nil || FormatTime(*got) != "2026-03-01T12:00:00" {
		t.Fatalf("parseNullableTime() = %v, want 2026-03-01T12:00:00", got)
	}

	if _, err := parseNullableTime(sql.NullString{String: "bad", Valid: true}); err == nil {
		t.Fatalf("parseNullableTime(invalid) = nil error, want error")
	}
}

func TestWithTxRollbackAndCommit(t *testing.T) {
	t.Parallel()

	st := openTestStore(t, nil)
	ctx := context.Background()
	sentinel := errors.New("boom")

	err := st.WithTx(ctx, func(tx *Store) error {
		if _, err := tx.CreateLink(ctx, CreateParams{ShortAlias: "rolled-back", OriginalURL: "https://example.com"}); err != nil {
			return err
		}
		if _, err := tx.GetLiveByAlias(ctx, "rolled-back"); err != nil {
			return err
		}
		return sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("WithTx() error = %v, want sentinel", err)
	}
	if _, err := st.GetLiveByAlias(ctx, "rolled-back"); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("rolled-back link lookup error = %v, want ErrNotFound", err)
	}

	if err := st.WithTx(ctx, func(tx *Store) error {
		_, err := tx.CreateLink(ctx, CreateParams{ShortAlias: "committed", OriginalURL: "https://example.com"})
		return err
	}); err != nil {
		t.Fatalf("WithTx(commit) error = %v", err)
	}
	if _, err := st.GetLiveByAlias(ctx, "committed"); err != nil {
		t.Fatalf("committed link lookup error = %v", err)
	}

	if err := st.WithTx(ctx, func(tx *Store) error {
		return tx.WithTx(ctx, func(*Store) error { return nil })
	}); err == nil {
		t.Fatalf("nested WithTx() = nil error, want error")
	}
}
