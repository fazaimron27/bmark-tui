package backup

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/fazaimron27/bmark-tui/internal/errs"
	"github.com/fazaimron27/bmark-tui/internal/store"
	"github.com/fazaimron27/bmark-tui/test/helpers"
)

var testNow = time.Date(2026, 12, 24, 10, 0, 0, 750_000_000, time.UTC)

func openTestStore(t *testing.T, clock *helpers.FakeClock) *store.Store {
	t.Helper()
	if clock == nil {
		clock = helpers.NewFakeClock(testNow)
	}
	path := filepath.Join(t.TempDir(), "bmark-tui.sqlite3")
	st, err := store.Open(path, store.WithNow(clock.Now))
	if err != nil {
		t.Fatalf("store.Open() error = %v", err)
	}
	t.Cleanup(func() {
		if err := st.Close(); err != nil {
			t.Errorf("store.Close() error = %v", err)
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

func writeTempFile(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write temp file: %v", err)
	}
	return path
}

func openRawDB(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

func TestExportToFileGolden(t *testing.T) {
	t.Parallel()

	dbPath := copyFixture(t, "elixir_db.sqlite3")
	st, err := store.Open(dbPath, store.WithNow(helpers.NewFakeClock(testNow).Now))
	if err != nil {
		t.Fatalf("store.Open() error = %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	exportPath := filepath.Join(t.TempDir(), "nested", "dir", "export.json")
	count, err := ExportToFile(context.Background(), st, exportPath)
	if err != nil {
		t.Fatalf("ExportToFile() error = %v", err)
	}
	if count != 3 {
		t.Fatalf("ExportToFile() count = %d, want 3", count)
	}

	got, err := os.ReadFile(exportPath)
	if err != nil {
		t.Fatalf("read export: %v", err)
	}
	goldenPath := filepath.Join("..", "..", "testdata", "compat", "backup_export.golden.json")
	want, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatalf("read golden: %v", err)
	}
	if string(got) != string(want) {
		t.Fatalf("export mismatch\n--- got ---\n%s--- want ---\n%s", got, want)
	}
	if len(got) == 0 || got[len(got)-1] != '\n' {
		t.Fatalf("export does not end with a trailing newline")
	}
}

func TestExportToFileDoesNotEscapeHTML(t *testing.T) {
	t.Parallel()

	st := openTestStore(t, nil)
	ctx := context.Background()
	if _, err := st.CreateLink(ctx, store.CreateParams{
		ShortAlias:  "search",
		OriginalURL: "https://example.com/search?a=1&b=2<tag>",
	}); err != nil {
		t.Fatalf("CreateLink() error = %v", err)
	}

	exportPath := filepath.Join(t.TempDir(), "export.json")
	if _, err := ExportToFile(ctx, st, exportPath); err != nil {
		t.Fatalf("ExportToFile() error = %v", err)
	}
	got, err := os.ReadFile(exportPath)
	if err != nil {
		t.Fatalf("read export: %v", err)
	}
	if !strings.Contains(string(got), `"original_url": "https://example.com/search?a=1&b=2<tag>"`) {
		t.Fatalf("export escaped HTML characters:\n%s", got)
	}
}

func TestExportToFileEmptyLinks(t *testing.T) {
	t.Parallel()

	st := openTestStore(t, nil)
	exportPath := filepath.Join(t.TempDir(), "export.json")
	count, err := ExportToFile(context.Background(), st, exportPath)
	if err != nil {
		t.Fatalf("ExportToFile() error = %v", err)
	}
	if count != 0 {
		t.Fatalf("ExportToFile() count = %d, want 0", count)
	}

	want := "{\n  \"format_version\": 1,\n  \"exported_at\": \"2026-12-24T10:00:00Z\",\n  \"links\": []\n}\n"
	got, err := os.ReadFile(exportPath)
	if err != nil {
		t.Fatalf("read export: %v", err)
	}
	if string(got) != want {
		t.Fatalf("export = %q, want %q", got, want)
	}
}

func TestExportToFileErrors(t *testing.T) {
	t.Parallel()

	st := openTestStore(t, nil)
	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, []byte("not a directory"), 0o644); err != nil {
		t.Fatalf("write blocker: %v", err)
	}
	if _, err := ExportToFile(context.Background(), st, filepath.Join(blocker, "export.json")); err == nil {
		t.Fatalf("ExportToFile(under file) = nil error, want error")
	}

	dir := filepath.Join(t.TempDir(), "export-dir")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if _, err := ExportToFile(context.Background(), st, dir); err == nil {
		t.Fatalf("ExportToFile(directory path) = nil error, want error")
	}
}

func TestBuildBackupFilePath(t *testing.T) {
	t.Parallel()

	location := time.FixedZone("UTC+2", 2*60*60)
	now := time.Date(2026, 12, 24, 23, 5, 6, 999_000_000, location)
	want := filepath.Join("backups", "bmark-tui-backup-20261224-210506.json")
	if got := BuildBackupFilePath("backups", now); got != want {
		t.Fatalf("BuildBackupFilePath() = %q, want %q", got, want)
	}

	got := BuildBackupFilePath("/tmp/example", testNow)
	want = filepath.Join("/tmp/example", "bmark-tui-backup-20261224-100000.json")
	if got != want {
		t.Fatalf("BuildBackupFilePath() = %q, want %q", got, want)
	}
	if DefaultBackupDir != "backups" {
		t.Fatalf("DefaultBackupDir = %q, want backups", DefaultBackupDir)
	}
}

func TestImportFromFileArrayCreatesAndNormalizes(t *testing.T) {
	t.Parallel()

	st := openTestStore(t, nil)
	path := writeTempFile(t, "import.json", `[
		{"short_alias":"hex","original_url":"https://hex.pm","tags":"Elixir, Package","visit_count":3},
		{"short_alias":"gh","original_url":"https://github.com"},
		{"short_alias":"  spaced  ","original_url":"  https://spaced.example  ","tags":" A,b,a "},
		{"short_alias":"bad","original_url":"notaurl","tags":"ok"}
	]`)

	result, err := ImportFromFile(context.Background(), st, path, ImportOptions{})
	if err != nil {
		t.Fatalf("ImportFromFile() error = %v", err)
	}
	if result.Created != 3 || result.Updated != 0 || result.Skipped != 0 || result.Failed != 1 {
		t.Fatalf("result = %+v, want created=3 failed=1", result)
	}
	if len(result.Preview) != 0 {
		t.Fatalf("real import preview = %+v, want empty", result.Preview)
	}

	hex, err := st.GetLiveByAlias(context.Background(), "hex")
	if err != nil {
		t.Fatalf("GetLiveByAlias(hex) error = %v", err)
	}
	if hex.OriginalURL != "https://hex.pm" || hex.Tags != "elixir,package" || hex.VisitCount != 3 {
		t.Errorf("hex = %+v", hex)
	}
	if store.FormatTime(hex.InsertedAt) != "2026-12-24T10:00:00" {
		t.Errorf("hex InsertedAt = %v", hex.InsertedAt)
	}

	gh, err := st.GetLiveByAlias(context.Background(), "gh")
	if err != nil {
		t.Fatalf("GetLiveByAlias(gh) error = %v", err)
	}
	if gh.Tags != "" || gh.VisitCount != 0 {
		t.Errorf("gh defaults = tags %q visits %d", gh.Tags, gh.VisitCount)
	}

	spaced, err := st.GetLiveByAlias(context.Background(), "spaced")
	if err != nil {
		t.Fatalf("GetLiveByAlias(spaced) error = %v", err)
	}
	if spaced.OriginalURL != "https://spaced.example" || spaced.Tags != "a,b" {
		t.Errorf("spaced = %+v", spaced)
	}

	if _, err := st.GetLiveByAlias(context.Background(), "bad"); !errors.Is(err, errs.ErrNotFound) {
		t.Errorf("invalid entry was created: %v", err)
	}
}

func TestImportFromFileObjectSkipAndUpsert(t *testing.T) {
	t.Parallel()

	st := openTestStore(t, nil)
	ctx := context.Background()
	if _, err := st.CreateLink(ctx, store.CreateParams{
		ShortAlias:  "hex",
		OriginalURL: "https://old.example",
		Tags:        "old",
		VisitCount:  1,
	}); err != nil {
		t.Fatalf("CreateLink() error = %v", err)
	}

	path := writeTempFile(t, "import.json", `{"links":[
		{"short_alias":"hex","original_url":"https://hex.pm","tags":"Elixir, Package","visit_count":9},
		{"short_alias":"new","original_url":"https://new.example","tags":"fresh"}
	]}`)

	skipResult, err := ImportFromFile(ctx, st, path, ImportOptions{Mode: "skip"})
	if err != nil {
		t.Fatalf("ImportFromFile(skip) error = %v", err)
	}
	if skipResult.Created != 1 || skipResult.Skipped != 1 || skipResult.Updated != 0 || skipResult.Failed != 0 {
		t.Fatalf("skip result = %+v", skipResult)
	}
	hex, err := st.GetLiveByAlias(ctx, "hex")
	if err != nil {
		t.Fatalf("GetLiveByAlias(hex) error = %v", err)
	}
	if hex.OriginalURL != "https://old.example" || hex.Tags != "old" || hex.VisitCount != 1 {
		t.Errorf("skip mode modified existing row: %+v", hex)
	}

	upsertResult, err := ImportFromFile(ctx, st, path, ImportOptions{Mode: "upsert"})
	if err != nil {
		t.Fatalf("ImportFromFile(upsert) error = %v", err)
	}
	if upsertResult.Created != 0 || upsertResult.Updated != 2 || upsertResult.Skipped != 0 || upsertResult.Failed != 0 {
		t.Fatalf("upsert result = %+v", upsertResult)
	}
	hex, err = st.GetLiveByAlias(ctx, "hex")
	if err != nil {
		t.Fatalf("GetLiveByAlias(hex) after upsert error = %v", err)
	}
	if hex.OriginalURL != "https://hex.pm" || hex.Tags != "elixir,package" || hex.VisitCount != 9 {
		t.Errorf("upserted hex = %+v", hex)
	}

	// Invalid upsert counts as failed and leaves the existing row untouched.
	badPath := writeTempFile(t, "bad-upsert.json", `[
		{"short_alias":"hex","original_url":"notaurl","tags":"bad tag","visit_count":42}
	]`)
	badResult, err := ImportFromFile(ctx, st, badPath, ImportOptions{Mode: "upsert"})
	if err != nil {
		t.Fatalf("ImportFromFile(bad upsert) error = %v", err)
	}
	if badResult.Failed != 1 || badResult.Updated != 0 {
		t.Fatalf("bad upsert result = %+v", badResult)
	}
	hex, _ = st.GetLiveByAlias(ctx, "hex")
	if hex.OriginalURL != "https://hex.pm" || hex.Tags != "elixir,package" || hex.VisitCount != 9 {
		t.Errorf("failed upsert modified row: %+v", hex)
	}
}

func TestExportToFileAtomicPermissionsAndCancellation(t *testing.T) {
	t.Parallel()

	st := openTestStore(t, nil)
	ctx := context.Background()
	if _, err := st.CreateLink(ctx, store.CreateParams{
		ShortAlias:  "gh",
		OriginalURL: "https://github.com",
	}); err != nil {
		t.Fatalf("CreateLink() error = %v", err)
	}

	root := t.TempDir()
	exportDir := filepath.Join(root, "nested", "dir")
	exportPath := filepath.Join(exportDir, "export.json")
	if _, err := ExportToFile(ctx, st, exportPath); err != nil {
		t.Fatalf("ExportToFile() error = %v", err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(exportPath)
		if err != nil {
			t.Fatal(err)
		}
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Errorf("export permissions = %o, want 600", perm)
		}
		dirInfo, err := os.Stat(exportDir)
		if err != nil {
			t.Fatal(err)
		}
		if perm := dirInfo.Mode().Perm(); perm != 0o700 {
			t.Errorf("export dir permissions = %o, want 700", perm)
		}
	}
	entries, err := os.ReadDir(exportDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "export.json" {
		t.Fatalf("export dir entries = %v, want only export.json", entries)
	}

	// A canceled export must not create or overwrite the destination.
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := ExportToFile(canceled, st, filepath.Join(root, "never.json")); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled export error = %v, want context.Canceled", err)
	}
	if _, err := os.Stat(filepath.Join(root, "never.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("canceled export created target: %v", err)
	}

	before, err := os.ReadFile(exportPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ExportToFile(canceled, st, exportPath); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled overwrite error = %v, want context.Canceled", err)
	}
	after, err := os.ReadFile(exportPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatal("canceled export modified existing file")
	}
}

func TestImportFileSizeCap(t *testing.T) {
	t.Parallel()

	st := openTestStore(t, nil)
	path := filepath.Join(t.TempDir(), "huge.json")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(MaxImportSize + 1); err != nil {
		_ = f.Close()
		t.Skipf("cannot create sparse large file: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	_, err = ImportFromFile(context.Background(), st, path, ImportOptions{})
	if err == nil || !strings.Contains(err.Error(), "exceeds 64 MiB limit") {
		t.Fatalf("ImportFromFile() error = %v, want size limit", err)
	}
}

func TestImportCanceledContext(t *testing.T) {
	t.Parallel()

	st := openTestStore(t, nil)
	path := writeTempFile(t, "valid.json", `[{"short_alias":"gh","original_url":"https://github.com"}]`)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ImportFromFile(ctx, st, path, ImportOptions{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("ImportFromFile(canceled) error = %v, want context.Canceled", err)
	}
	if links, err := st.ListLinks(context.Background(), store.Filter{}); err != nil || len(links) != 0 {
		t.Fatalf("canceled import wrote links = %v, err %v", links, err)
	}
}

func TestBuildBackupFilePathCollisions(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	first := BuildBackupFilePath(dir, testNow)
	wantFirst := filepath.Join(dir, "bmark-tui-backup-20261224-100000.json")
	if first != wantFirst {
		t.Fatalf("first path = %q, want %q", first, wantFirst)
	}
	if err := os.WriteFile(first, []byte("one"), 0o600); err != nil {
		t.Fatal(err)
	}
	second := BuildBackupFilePath(dir, testNow)
	wantSecond := filepath.Join(dir, "bmark-tui-backup-20261224-100000-2.json")
	if second != wantSecond {
		t.Fatalf("second path = %q, want %q", second, wantSecond)
	}
	if err := os.WriteFile(second, []byte("two"), 0o600); err != nil {
		t.Fatal(err)
	}
	third := BuildBackupFilePath(dir, testNow)
	wantThird := filepath.Join(dir, "bmark-tui-backup-20261224-100000-3.json")
	if third != wantThird {
		t.Fatalf("third path = %q, want %q", third, wantThird)
	}
}

func TestImportDryRunPreviewAndNoWrites(t *testing.T) {
	t.Parallel()

	st := openTestStore(t, nil)
	ctx := context.Background()
	path := writeTempFile(t, "dry-run.json", `[
		{"short_alias":"preview","original_url":"https://preview.example","tags":" Draft, Go, draft ","visit_count":2},
		{"short_alias":"dup","original_url":"https://one.example"},
		{"short_alias":"dup","original_url":"https://two.example"},
		{"original_url":"https://missing-alias.example"},
		"not-a-map",
		{"short_alias":"loose","original_url":"notaurl","tags":"Bad Tag"}
	]`)

	result, err := ImportFromFile(ctx, st, path, ImportOptions{DryRun: true})
	if err != nil {
		t.Fatalf("ImportFromFile(dry-run) error = %v", err)
	}
	if result.Created != 2 || result.Updated != 0 || result.Skipped != 1 || result.Failed != 3 {
		t.Fatalf("dry-run result = %+v, want created=2 skipped=1 failed=3", result)
	}

	wantPreview := []PreviewRow{
		{Action: "create", ShortAlias: "preview", OriginalURL: "https://preview.example", Tags: "draft,go", VisitCount: 2},
		{Action: "create", ShortAlias: "dup", OriginalURL: "https://one.example", Tags: "", VisitCount: 0},
		{Action: "skip", ShortAlias: "dup", OriginalURL: "https://two.example", Tags: "", VisitCount: 0},
		{Action: "failed", ShortAlias: "unknown", OriginalURL: "https://missing-alias.example", Tags: "", VisitCount: 0},
		{Action: "failed", ShortAlias: "unknown", OriginalURL: "", Tags: "", VisitCount: 0},
		{Action: "failed", ShortAlias: "loose", OriginalURL: "notaurl", Tags: "bad tag", VisitCount: 0},
	}
	if len(result.Preview) != len(wantPreview) {
		t.Fatalf("preview = %+v, want %+v", result.Preview, wantPreview)
	}
	for i := range wantPreview {
		if result.Preview[i] != wantPreview[i] {
			t.Errorf("preview[%d] = %+v, want %+v", i, result.Preview[i], wantPreview[i])
		}
	}

	links, err := st.ListLinks(ctx, store.Filter{})
	if err != nil {
		t.Fatalf("ListLinks() error = %v", err)
	}
	if len(links) != 0 {
		t.Fatalf("dry run wrote links: %+v", links)
	}

	upsertResult, err := ImportFromFile(ctx, st, path, ImportOptions{Mode: "upsert", DryRun: true})
	if err != nil {
		t.Fatalf("ImportFromFile(dry-run upsert) error = %v", err)
	}
	if upsertResult.Created != 2 || upsertResult.Updated != 1 || upsertResult.Skipped != 0 || upsertResult.Failed != 3 {
		t.Fatalf("dry-run upsert result = %+v, want created=2 updated=1 failed=3", upsertResult)
	}
	if upsertResult.Preview[2].Action != "update" {
		t.Errorf("preview[2].Action = %q, want update", upsertResult.Preview[2].Action)
	}
}

func TestImportRealDuplicateAliasesInFile(t *testing.T) {
	t.Parallel()

	st := openTestStore(t, nil)
	ctx := context.Background()
	path := writeTempFile(t, "dups.json", `[
		{"short_alias":"dup","original_url":"https://one.example"},
		{"short_alias":"dup","original_url":"https://two.example"}
	]`)

	skipResult, err := ImportFromFile(ctx, st, path, ImportOptions{})
	if err != nil {
		t.Fatalf("ImportFromFile(skip) error = %v", err)
	}
	if skipResult.Created != 1 || skipResult.Skipped != 1 || skipResult.Updated != 0 || skipResult.Failed != 0 {
		t.Fatalf("skip result = %+v", skipResult)
	}
	link, err := st.GetLiveByAlias(ctx, "dup")
	if err != nil {
		t.Fatalf("GetLiveByAlias(dup) error = %v", err)
	}
	if link.OriginalURL != "https://one.example" {
		t.Errorf("dup URL = %q, want first URL", link.OriginalURL)
	}

	upsertResult, err := ImportFromFile(ctx, st, path, ImportOptions{Mode: "upsert"})
	if err != nil {
		t.Fatalf("ImportFromFile(upsert) error = %v", err)
	}
	if upsertResult.Created != 0 || upsertResult.Updated != 2 || upsertResult.Skipped != 0 || upsertResult.Failed != 0 {
		t.Fatalf("upsert result = %+v", upsertResult)
	}
	link, _ = st.GetLiveByAlias(ctx, "dup")
	if link.OriginalURL != "https://two.example" {
		t.Errorf("dup URL after upsert = %q, want second URL", link.OriginalURL)
	}
}

func TestImportResurrectsTombstoneAndResetsVisits(t *testing.T) {
	t.Parallel()

	clock := helpers.NewFakeClock(testNow)
	st := openTestStore(t, clock)
	ctx := context.Background()

	created, err := st.CreateLink(ctx, store.CreateParams{
		ShortAlias:  "old",
		OriginalURL: "https://old.example",
		Tags:        "x",
		VisitCount:  5,
	})
	if err != nil {
		t.Fatalf("CreateLink() error = %v", err)
	}
	if _, err := st.DeleteSoftByAlias(ctx, "old"); err != nil {
		t.Fatalf("DeleteSoftByAlias() error = %v", err)
	}
	clock.Advance(time.Hour)

	path := writeTempFile(t, "resurrect.json", `[
		{"short_alias":"old","original_url":"https://new.example","tags":"New,Tag","visit_count":7}
	]`)
	result, err := ImportFromFile(ctx, st, path, ImportOptions{})
	if err != nil {
		t.Fatalf("ImportFromFile() error = %v", err)
	}
	if result.Created != 1 || result.Updated != 0 || result.Skipped != 0 || result.Failed != 0 {
		t.Fatalf("result = %+v, want created=1", result)
	}

	revived, err := st.GetLiveByAlias(ctx, "old")
	if err != nil {
		t.Fatalf("GetLiveByAlias(old) error = %v", err)
	}
	if revived.ID != created.ID {
		t.Errorf("ID = %d, want same %d", revived.ID, created.ID)
	}
	if revived.DeletedAt != nil {
		t.Errorf("DeletedAt = %v, want nil", revived.DeletedAt)
	}
	if revived.VisitCount != 0 {
		t.Errorf("VisitCount = %d, want reset to 0", revived.VisitCount)
	}
	if revived.OriginalURL != "https://new.example" || revived.Tags != "new,tag" {
		t.Errorf("revived fields = %+v", revived)
	}
	if store.FormatTime(revived.InsertedAt) != "2026-12-24T10:00:00" {
		t.Errorf("InsertedAt = %v, want preserved", revived.InsertedAt)
	}
	if store.FormatTime(revived.UpdatedAt) != "2026-12-24T11:00:00" {
		t.Errorf("UpdatedAt = %v, want bumped", revived.UpdatedAt)
	}

	// Upsert mode also treats a tombstone as absent (resurrects, counts created).
	if _, err := st.DeleteSoftByAlias(ctx, "old"); err != nil {
		t.Fatalf("DeleteSoftByAlias() error = %v", err)
	}
	upsertResult, err := ImportFromFile(ctx, st, path, ImportOptions{Mode: "upsert"})
	if err != nil {
		t.Fatalf("ImportFromFile(upsert) error = %v", err)
	}
	if upsertResult.Created != 1 || upsertResult.Updated != 0 {
		t.Fatalf("upsert tombstone result = %+v, want created=1", upsertResult)
	}
}

func TestImportMalformedEntriesAndValueNormalization(t *testing.T) {
	t.Parallel()

	st := openTestStore(t, nil)
	ctx := context.Background()
	path := writeTempFile(t, "malformed.json", `[
		{"short_alias":" v1 ","original_url":"https://v1.example","tags":123,"visit_count":-5},
		{"short_alias":"v2","original_url":"https://v2.example","tags":"x","visit_count":2.5},
		{"short_alias":"v3","original_url":"https://v3.example","visit_count":"3"},
		{"short_alias":"v4","original_url":"https://v4.example","visit_count":7},
		{"original_url":"https://missing-alias.example"},
		{"short_alias":"only-alias"},
		"a string",
		123,
		null,
		["array"]
	]`)

	result, err := ImportFromFile(ctx, st, path, ImportOptions{})
	if err != nil {
		t.Fatalf("ImportFromFile() error = %v", err)
	}
	if result.Created != 4 || result.Failed != 6 {
		t.Fatalf("result = %+v, want created=4 failed=6", result)
	}
	if len(result.Preview) != 6 {
		t.Fatalf("preview = %+v, want 6 failed rows", result.Preview)
	}

	for _, tt := range []struct {
		alias string
		url   string
		tags  string
		visit int
	}{
		{alias: "v1", url: "https://v1.example", tags: "", visit: 0},
		{alias: "v2", url: "https://v2.example", tags: "x", visit: 0},
		{alias: "v3", url: "https://v3.example", tags: "", visit: 0},
		{alias: "v4", url: "https://v4.example", tags: "", visit: 7},
	} {
		link, err := st.GetLiveByAlias(ctx, tt.alias)
		if err != nil {
			t.Fatalf("GetLiveByAlias(%s) error = %v", tt.alias, err)
		}
		if link.OriginalURL != tt.url || link.Tags != tt.tags || link.VisitCount != tt.visit {
			t.Errorf("%s = %+v, want url=%q tags=%q visits=%d", tt.alias, link, tt.url, tt.tags, tt.visit)
		}
	}

	wantFailed := []PreviewRow{
		{Action: "failed", ShortAlias: "unknown", OriginalURL: "https://missing-alias.example", Tags: "", VisitCount: 0},
		{Action: "failed", ShortAlias: "only-alias", OriginalURL: "", Tags: "", VisitCount: 0},
		{Action: "failed", ShortAlias: "unknown", OriginalURL: "", Tags: "", VisitCount: 0},
		{Action: "failed", ShortAlias: "unknown", OriginalURL: "", Tags: "", VisitCount: 0},
		{Action: "failed", ShortAlias: "unknown", OriginalURL: "", Tags: "", VisitCount: 0},
		{Action: "failed", ShortAlias: "unknown", OriginalURL: "", Tags: "", VisitCount: 0},
	}
	for i := range wantFailed {
		if result.Preview[i] != wantFailed[i] {
			t.Errorf("preview[%d] = %+v, want %+v", i, result.Preview[i], wantFailed[i])
		}
	}
}

func TestImportErrors(t *testing.T) {
	t.Parallel()

	st := openTestStore(t, nil)
	ctx := context.Background()

	missing := filepath.Join(t.TempDir(), "does-not-exist.json")
	if _, err := ImportFromFile(ctx, st, missing, ImportOptions{}); !errors.Is(err, errs.ErrFileNotFound) {
		t.Errorf("missing file error = %v, want ErrFileNotFound", err)
	}

	dir := filepath.Join(t.TempDir(), "dir")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if _, err := ImportFromFile(ctx, st, dir, ImportOptions{}); !errors.Is(err, errs.ErrInvalidFile) {
		t.Errorf("directory error = %v, want ErrInvalidFile", err)
	}

	invalidJSON := []string{"", "{", `[] extra`, "not json"}
	for i, content := range invalidJSON {
		path := writeTempFile(t, "invalid-"+string(rune('a'+i))+".json", content)
		if _, err := ImportFromFile(ctx, st, path, ImportOptions{}); !errors.Is(err, errs.ErrInvalidJSON) {
			t.Errorf("ImportFromFile(%q) error = %v, want ErrInvalidJSON", content, err)
		}
	}

	invalidFormat := []string{"{}", `{"links": "nope"}`, `{"links": {}}`, "123", `"str"`, "null", "true"}
	for i, content := range invalidFormat {
		path := writeTempFile(t, "format-"+string(rune('a'+i))+".json", content)
		if _, err := ImportFromFile(ctx, st, path, ImportOptions{}); !errors.Is(err, errs.ErrInvalidFormat) {
			t.Errorf("ImportFromFile(%q) error = %v, want ErrInvalidFormat", content, err)
		}
	}

	validPath := writeTempFile(t, "valid.json", `[]`)
	if _, err := ImportFromFile(ctx, st, validPath, ImportOptions{Mode: "replace"}); !errors.Is(err, errs.ErrInvalidInput) {
		t.Errorf("invalid mode error = %v, want ErrInvalidInput", err)
	}

	// Empty array is a valid no-op.
	result, err := ImportFromFile(ctx, st, validPath, ImportOptions{})
	if err != nil {
		t.Fatalf("ImportFromFile([]) error = %v", err)
	}
	if result.Created != 0 || result.Updated != 0 || result.Skipped != 0 || result.Failed != 0 {
		t.Errorf("empty import result = %+v", result)
	}
	if result.Preview == nil {
		t.Errorf("empty import preview is nil, want empty slice")
	}
}

func TestImportTransactionRollbackOnDatabaseError(t *testing.T) {
	t.Parallel()

	clock := helpers.NewFakeClock(testNow)
	dbPath := filepath.Join(t.TempDir(), "rollback.sqlite3")
	st, err := store.Open(dbPath, store.WithNow(clock.Now))
	if err != nil {
		t.Fatalf("store.Open() error = %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	raw, err := openRawDB(dbPath)
	if err != nil {
		t.Fatalf("openRawDB() error = %v", err)
	}
	if _, err := raw.Exec(
		`CREATE TRIGGER fail_import BEFORE INSERT ON "links" WHEN NEW.short_alias = 'boom' BEGIN SELECT RAISE(ABORT, 'injected failure'); END`,
	); err != nil {
		_ = raw.Close()
		t.Fatalf("create trigger: %v", err)
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("close raw db: %v", err)
	}

	path := writeTempFile(t, "rollback.json", `[
		{"short_alias":"first","original_url":"https://first.example"},
		{"short_alias":"boom","original_url":"https://boom.example"}
	]`)
	_, err = ImportFromFile(context.Background(), st, path, ImportOptions{})
	if err == nil {
		t.Fatalf("ImportFromFile() = nil error, want injected failure")
	}

	if _, lookupErr := st.GetLiveByAlias(context.Background(), "first"); !errors.Is(lookupErr, errs.ErrNotFound) {
		t.Errorf("first link lookup error = %v, want ErrNotFound (rollback)", lookupErr)
	}
	if links, listErr := st.ListLinks(context.Background(), store.Filter{}); listErr != nil || len(links) != 0 {
		t.Errorf("ListLinks() after rollback = (%v, %v), want empty", links, listErr)
	}
}

func TestImportValidationFailureDoesNotRollBackOtherRows(t *testing.T) {
	t.Parallel()

	st := openTestStore(t, nil)
	path := writeTempFile(t, "mixed.json", `[
		{"short_alias":"valid","original_url":"https://valid.example"},
		{"short_alias":"invalid","original_url":"ftp://example.com"}
	]`)
	result, err := ImportFromFile(context.Background(), st, path, ImportOptions{})
	if err != nil {
		t.Fatalf("ImportFromFile() error = %v", err)
	}
	if result.Created != 1 || result.Failed != 1 {
		t.Fatalf("result = %+v, want created=1 failed=1", result)
	}
	if _, err := st.GetLiveByAlias(context.Background(), "valid"); err != nil {
		t.Errorf("valid link missing: %v", err)
	}
	if _, err := st.GetLiveByAlias(context.Background(), "invalid"); !errors.Is(err, errs.ErrNotFound) {
		t.Errorf("invalid link created: %v", err)
	}
}

func TestImportFileNotFoundWrapsFSErr(t *testing.T) {
	t.Parallel()

	st := openTestStore(t, nil)
	_, err := ImportFromFile(context.Background(), st, filepath.Join(t.TempDir(), "missing.json"), ImportOptions{})
	if !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, errs.ErrFileNotFound) {
		t.Fatalf("error = %v, want ErrFileNotFound", err)
	}
}

func TestImportCommittedFixtures(t *testing.T) {
	t.Parallel()

	t.Run("array form normalizes and counts failures", func(t *testing.T) {
		st := openTestStore(t, nil)
		result, err := ImportFromFile(context.Background(), st, copyFixture(t, "backup_import_array.json"), ImportOptions{})
		if err != nil {
			t.Fatalf("ImportFromFile() error = %v", err)
		}
		if result.Created != 2 || result.Updated != 0 || result.Skipped != 0 || result.Failed != 1 {
			t.Fatalf("result = %+v, want created=2 failed=1", result)
		}
		link, err := st.GetLiveByAlias(context.Background(), "hex")
		if err != nil {
			t.Fatalf("GetLiveByAlias(hex) error = %v", err)
		}
		if link.Tags != "elixir,package" || link.VisitCount != 3 {
			t.Errorf("hex = %+v", link)
		}
	})

	t.Run("object form skip and upsert", func(t *testing.T) {
		st := openTestStore(t, nil)
		ctx := context.Background()
		if _, err := st.CreateLink(ctx, store.CreateParams{
			ShortAlias:  "hex",
			OriginalURL: "https://old.example",
			Tags:        "old",
			VisitCount:  1,
		}); err != nil {
			t.Fatalf("CreateLink() error = %v", err)
		}
		path := copyFixture(t, "backup_import_object.json")

		skipResult, err := ImportFromFile(ctx, st, path, ImportOptions{Mode: "skip"})
		if err != nil {
			t.Fatalf("ImportFromFile(skip) error = %v", err)
		}
		if skipResult.Created != 1 || skipResult.Skipped != 1 || skipResult.Updated != 0 || skipResult.Failed != 0 {
			t.Fatalf("skip result = %+v", skipResult)
		}

		upsertResult, err := ImportFromFile(ctx, st, path, ImportOptions{Mode: "upsert"})
		if err != nil {
			t.Fatalf("ImportFromFile(upsert) error = %v", err)
		}
		if upsertResult.Created != 0 || upsertResult.Updated != 2 || upsertResult.Skipped != 0 || upsertResult.Failed != 0 {
			t.Fatalf("upsert result = %+v", upsertResult)
		}
		hex, err := st.GetLiveByAlias(ctx, "hex")
		if err != nil {
			t.Fatalf("GetLiveByAlias(hex) error = %v", err)
		}
		if hex.OriginalURL != "https://hex.pm" || hex.Tags != "elixir,package" || hex.VisitCount != 9 {
			t.Errorf("upserted hex = %+v", hex)
		}
	})

	t.Run("duplicate aliases in file", func(t *testing.T) {
		st := openTestStore(t, nil)
		path := copyFixture(t, "backup_import_duplicates.json")
		result, err := ImportFromFile(context.Background(), st, path, ImportOptions{})
		if err != nil {
			t.Fatalf("ImportFromFile() error = %v", err)
		}
		if result.Created != 1 || result.Skipped != 1 {
			t.Fatalf("result = %+v, want created=1 skipped=1", result)
		}
	})

	t.Run("malformed and non-map entries", func(t *testing.T) {
		st := openTestStore(t, nil)
		result, err := ImportFromFile(context.Background(), st, copyFixture(t, "backup_import_malformed.json"), ImportOptions{})
		if err != nil {
			t.Fatalf("ImportFromFile() error = %v", err)
		}
		if result.Created != 4 || result.Failed != 6 {
			t.Fatalf("result = %+v, want created=4 failed=6", result)
		}
	})

	t.Run("invalid json and format", func(t *testing.T) {
		st := openTestStore(t, nil)
		if _, err := ImportFromFile(context.Background(), st, copyFixture(t, "backup_import_invalid_json.json"), ImportOptions{}); !errors.Is(err, errs.ErrInvalidJSON) {
			t.Errorf("invalid json error = %v, want ErrInvalidJSON", err)
		}
		if _, err := ImportFromFile(context.Background(), st, copyFixture(t, "backup_import_invalid_format.json"), ImportOptions{}); !errors.Is(err, errs.ErrInvalidFormat) {
			t.Errorf("invalid format error = %v, want ErrInvalidFormat", err)
		}
	})
}

func TestCreateBackupNeverOverwritesExistingFiles(t *testing.T) {
	t.Parallel()

	st := openTestStore(t, nil)
	ctx := context.Background()
	if _, err := st.CreateLink(ctx, store.CreateParams{
		ShortAlias:  "gh",
		OriginalURL: "https://github.com",
		Tags:        "dev",
	}); err != nil {
		t.Fatalf("CreateLink() error = %v", err)
	}

	dir := filepath.Join(t.TempDir(), "backups")
	count, firstPath, err := CreateBackup(ctx, st, dir, testNow)
	if err != nil {
		t.Fatalf("first CreateBackup() error = %v", err)
	}
	if count != 1 {
		t.Fatalf("first count = %d, want 1", count)
	}
	first := backupFilePathFor(dir, testNow, 1)
	if firstPath != first {
		t.Fatalf("first path = %q, want %q", firstPath, first)
	}
	firstContent, err := os.ReadFile(firstPath)
	if err != nil {
		t.Fatalf("read first backup: %v", err)
	}

	// A pre-existing file at the next candidate must not be overwritten either.
	third := backupFilePathFor(dir, testNow, 3)
	if err := os.WriteFile(third, []byte("sentinel"), 0o600); err != nil {
		t.Fatalf("write sentinel: %v", err)
	}

	_, secondPath, err := CreateBackup(ctx, st, dir, testNow)
	if err != nil {
		t.Fatalf("second CreateBackup() error = %v", err)
	}
	if secondPath != backupFilePathFor(dir, testNow, 2) {
		t.Fatalf("second path = %q, want -2 suffix", secondPath)
	}

	_, fourthPath, err := CreateBackup(ctx, st, dir, testNow)
	if err != nil {
		t.Fatalf("third CreateBackup() error = %v", err)
	}
	if fourthPath != backupFilePathFor(dir, testNow, 4) {
		t.Fatalf("third path = %q, want -4 suffix after existing -3", fourthPath)
	}

	gotFirst, err := os.ReadFile(firstPath)
	if err != nil {
		t.Fatalf("read first backup after later backups: %v", err)
	}
	if string(gotFirst) != string(firstContent) {
		t.Fatal("existing backup file was overwritten")
	}
	gotSentinel, err := os.ReadFile(third)
	if err != nil {
		t.Fatalf("read sentinel: %v", err)
	}
	if string(gotSentinel) != "sentinel" {
		t.Fatalf("pre-existing collision file changed: %q", gotSentinel)
	}
	if info, err := os.Stat(dir); err != nil {
		t.Fatalf("stat backup dir: %v", err)
	} else if runtime.GOOS != "windows" && info.Mode().Perm() != 0o700 {
		t.Fatalf("backup dir mode = %o, want 700", info.Mode().Perm())
	}
}

func TestImportObjectFormatVersionValidation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		content string
		wantErr bool
	}{
		{name: "version 1", content: `{"format_version":1,"links":[]}`},
		{name: "absent version", content: `{"links":[]}`},
		{name: "unsupported version", content: `{"format_version":999,"links":[]}`, wantErr: true},
		{name: "zero version", content: `{"format_version":0,"links":[]}`, wantErr: true},
		{name: "string version", content: `{"format_version":"1","links":[]}`, wantErr: true},
		{name: "fractional version", content: `{"format_version":1.5,"links":[]}`, wantErr: true},
		{name: "null version", content: `{"format_version":null,"links":[]}`, wantErr: true},
		{name: "boolean version", content: `{"format_version":true,"links":[]}`, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			st := openTestStore(t, nil)
			path := writeTempFile(t, "version.json", tt.content)
			_, err := ImportFromFile(context.Background(), st, path, ImportOptions{})
			if tt.wantErr {
				if !errors.Is(err, errs.ErrInvalidFormat) {
					t.Fatalf("error = %v, want ErrInvalidFormat", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("ImportFromFile() error = %v", err)
			}
		})
	}
}
