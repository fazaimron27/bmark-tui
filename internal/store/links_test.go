package store

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/fazaimron27/bmark-tui/internal/errs"
	"github.com/fazaimron27/bmark-tui/internal/model"
	"github.com/fazaimron27/bmark-tui/test/helpers"
)

func TestCreateLinkDefaultsAndValidation(t *testing.T) {
	t.Parallel()

	clock := helpers.NewFakeClock(testNow)
	st := openTestStore(t, clock)
	ctx := context.Background()

	link, err := st.CreateLink(ctx, CreateParams{
		ShortAlias:  "docs",
		OriginalURL: "https://elixir-lang.org",
	})
	if err != nil {
		t.Fatalf("CreateLink() error = %v", err)
	}
	if link.ID <= 0 {
		t.Errorf("ID = %d, want positive", link.ID)
	}
	if link.VisitCount != 0 || link.Tags != "" {
		t.Errorf("defaults = visit_count %d tags %q, want 0 and empty", link.VisitCount, link.Tags)
	}
	if FormatTime(link.InsertedAt) != "2026-12-24T10:00:00" || FormatTime(link.UpdatedAt) != "2026-12-24T10:00:00" {
		t.Errorf("timestamps = %v / %v", link.InsertedAt, link.UpdatedAt)
	}
	if link.DeletedAt != nil {
		t.Errorf("DeletedAt = %v, want nil", link.DeletedAt)
	}

	withVisits, err := st.CreateLink(ctx, CreateParams{
		ShortAlias:  "ecto",
		OriginalURL: "https://hexdocs.pm/ecto",
		Tags:        "db,elixir,orm",
		VisitCount:  4,
	})
	if err != nil {
		t.Fatalf("CreateLink(with visits) error = %v", err)
	}
	if withVisits.VisitCount != 4 || withVisits.Tags != "db,elixir,orm" {
		t.Errorf("withVisits = %+v", withVisits)
	}

	// Store validates raw data rules but does not normalize tags (callers do).
	rawTags, err := st.CreateLink(ctx, CreateParams{
		ShortAlias:  "raw",
		OriginalURL: "https://example.com",
		Tags:        "Elixir,DB",
	})
	if err != nil {
		t.Fatalf("CreateLink(raw tags) error = %v", err)
	}
	if rawTags.Tags != "Elixir,DB" {
		t.Errorf("raw tags = %q, want Elixir,DB", rawTags.Tags)
	}

	validationTests := []struct {
		name   string
		params CreateParams
		want   string
	}{
		{
			name:   "alias with spaces",
			params: CreateParams{ShortAlias: "my alias", OriginalURL: "https://example.com"},
			want:   "short_alias must not contain spaces",
		},
		{
			name:   "missing fields",
			params: CreateParams{},
			want:   "short_alias can't be blank; original_url can't be blank",
		},
		{
			name:   "invalid tags",
			params: CreateParams{ShortAlias: "bad-tags", OriginalURL: "https://example.com", Tags: "valid,not ok"},
			want:   "tags contains invalid tag 'not ok'",
		},
		{
			name:   "non-http url",
			params: CreateParams{ShortAlias: "bad", OriginalURL: "ftp://example.com/file"},
			want:   "original_url must be a valid http or https URL",
		},
		{
			name:   "missing host",
			params: CreateParams{ShortAlias: "bad2", OriginalURL: "https:///path-only"},
			want:   "original_url must be a valid http or https URL",
		},
		{
			name:   "url with spaces",
			params: CreateParams{ShortAlias: "bad3", OriginalURL: "https://exa mple.com"},
			want:   "original_url must be a valid http or https URL",
		},
		{
			name:   "all errors in order",
			params: CreateParams{ShortAlias: "a b", OriginalURL: "notaurl", Tags: "bad tag"},
			want:   "short_alias must not contain spaces; original_url must be a valid http or https URL; tags contains invalid tag 'bad tag'",
		},
	}
	for _, tt := range validationTests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := st.CreateLink(ctx, tt.params)
			if err == nil {
				t.Fatalf("CreateLink() = nil error, want %q", tt.want)
			}
			if got := err.Error(); got != tt.want {
				t.Fatalf("CreateLink() error = %q, want %q", got, tt.want)
			}
			var validationErr *model.ValidationError
			if !errors.As(err, &validationErr) {
				t.Fatalf("error type = %T, want *ValidationError", err)
			}
		})
	}

	// Duplicate live alias.
	_, err = st.CreateLink(ctx, CreateParams{ShortAlias: "docs", OriginalURL: "https://other.example"})
	if err == nil || err.Error() != "short_alias has already been taken" {
		t.Fatalf("duplicate CreateLink error = %v, want short_alias has already been taken", err)
	}
	var validationErr *model.ValidationError
	if !errors.As(err, &validationErr) {
		t.Fatalf("duplicate error type = %T, want *ValidationError", err)
	}

	// Validation runs before the duplicate check, matching Ecto's invalid changeset short-circuit.
	_, err = st.CreateLink(ctx, CreateParams{ShortAlias: "docs", OriginalURL: "notaurl"})
	if err == nil || err.Error() != "original_url must be a valid http or https URL" {
		t.Fatalf("duplicate+invalid CreateLink error = %v, want URL validation error", err)
	}
}

func TestUpdateLiveByAlias(t *testing.T) {
	t.Parallel()

	clock := helpers.NewFakeClock(testNow)
	st := openTestStore(t, clock)
	ctx := context.Background()

	created, err := st.CreateLink(ctx, CreateParams{
		ShortAlias:  "ecto",
		OriginalURL: "https://hexdocs.pm/ecto",
		Tags:        "db",
		VisitCount:  2,
	})
	if err != nil {
		t.Fatalf("CreateLink() error = %v", err)
	}
	if _, err := st.CreateLink(ctx, CreateParams{ShortAlias: "taken", OriginalURL: "https://taken.example"}); err != nil {
		t.Fatalf("CreateLink(taken) error = %v", err)
	}

	clock.Advance(90 * time.Second)
	newURL := "https://hexdocs.pm/ecto_sql"
	updated, err := st.UpdateLiveByAlias(ctx, "ecto", UpdateParams{URL: &newURL})
	if err != nil {
		t.Fatalf("UpdateLiveByAlias(url) error = %v", err)
	}
	if updated.ID != created.ID {
		t.Errorf("ID changed from %d to %d", created.ID, updated.ID)
	}
	if updated.OriginalURL != newURL || updated.Tags != "db" || updated.VisitCount != 2 {
		t.Errorf("partial update = %+v", updated)
	}
	if FormatTime(updated.InsertedAt) != "2026-12-24T10:00:00" {
		t.Errorf("InsertedAt = %v, want preserved", updated.InsertedAt)
	}
	if FormatTime(updated.UpdatedAt) != "2026-12-24T10:01:30" {
		t.Errorf("UpdatedAt = %v, want bumped", updated.UpdatedAt)
	}

	clock.Advance(30 * time.Second)
	newTags := "elixir,sql"
	newAlias := "ecto2"
	renamed, err := st.UpdateLiveByAlias(ctx, "ecto", UpdateParams{
		Rename: &newAlias,
		Tags:   &newTags,
	})
	if err != nil {
		t.Fatalf("UpdateLiveByAlias(rename) error = %v", err)
	}
	if renamed.ShortAlias != "ecto2" || renamed.Tags != "elixir,sql" || renamed.OriginalURL != newURL {
		t.Errorf("renamed = %+v", renamed)
	}
	if _, err := st.GetLiveByAlias(ctx, "ecto"); !errors.Is(err, errs.ErrNotFound) {
		t.Errorf("old alias lookup error = %v, want ErrNotFound", err)
	}
	if got, err := st.GetLiveByAlias(ctx, "ecto2"); err != nil || got.ID != created.ID {
		t.Errorf("new alias lookup = (%+v, %v), want same ID", got, err)
	}

	// Renaming to the same alias succeeds.
	same := "ecto2"
	if _, err := st.UpdateLiveByAlias(ctx, "ecto2", UpdateParams{Rename: &same}); err != nil {
		t.Fatalf("rename to same alias error = %v", err)
	}

	// Renaming to another live alias fails.
	taken := "taken"
	_, err = st.UpdateLiveByAlias(ctx, "ecto2", UpdateParams{Rename: &taken})
	if err == nil || err.Error() != "short_alias has already been taken" {
		t.Fatalf("rename to existing error = %v, want duplicate error", err)
	}

	// Invalid full-row updates are rejected and leave the row untouched.
	badURL := "notaurl"
	_, err = st.UpdateLiveByAlias(ctx, "ecto2", UpdateParams{URL: &badURL})
	if err == nil || err.Error() != "original_url must be a valid http or https URL" {
		t.Fatalf("invalid URL update error = %v", err)
	}
	if got, _ := st.GetLiveByAlias(ctx, "ecto2"); got.OriginalURL != newURL {
		t.Errorf("failed update changed URL to %q", got.OriginalURL)
	}

	// Update missing alias.
	if _, err := st.UpdateLiveByAlias(ctx, "missing", UpdateParams{URL: &newURL}); !errors.Is(err, errs.ErrNotFound) {
		t.Errorf("update missing error = %v, want ErrNotFound", err)
	}

	// Existing invalid row is revalidated even when the invalid field is unchanged.
	now := FormatTime(st.Now())
	if _, err := st.conn().ExecContext(
		ctx,
		`INSERT INTO "links" ("short_alias", "original_url", "tags", "visit_count", "inserted_at", "updated_at") VALUES (?, ?, ?, ?, ?, ?)`,
		"legacy-bad", "notaurl", "", 0, now, now,
	); err != nil {
		t.Fatalf("insert invalid legacy row: %v", err)
	}
	okTags := "valid"
	_, err = st.UpdateLiveByAlias(ctx, "legacy-bad", UpdateParams{Tags: &okTags})
	if err == nil || err.Error() != "original_url must be a valid http or https URL" {
		t.Fatalf("revalidation error = %v, want URL validation error", err)
	}
}

func TestSoftDeleteHardDeleteAndResurrection(t *testing.T) {
	t.Parallel()

	clock := helpers.NewFakeClock(testNow)
	st := openTestStore(t, clock)
	ctx := context.Background()

	created, err := st.CreateLink(ctx, CreateParams{
		ShortAlias:  "tmp",
		OriginalURL: "https://old.example",
		Tags:        "x",
	})
	if err != nil {
		t.Fatalf("CreateLink() error = %v", err)
	}
	if _, err := st.IncrementVisitCount(ctx, created.ID); err != nil {
		t.Fatalf("IncrementVisitCount() error = %v", err)
	}

	clock.Advance(60 * time.Second)
	deleted, err := st.DeleteSoftByAlias(ctx, "tmp")
	if err != nil {
		t.Fatalf("DeleteSoftByAlias() error = %v", err)
	}
	if deleted.DeletedAt == nil || FormatTime(*deleted.DeletedAt) != "2026-12-24T10:01:00" {
		t.Errorf("DeletedAt = %v, want 2026-12-24T10:01:00", deleted.DeletedAt)
	}
	if FormatTime(deleted.UpdatedAt) != "2026-12-24T10:01:00" {
		t.Errorf("UpdatedAt = %v, want 2026-12-24T10:01:00", deleted.UpdatedAt)
	}

	// Hidden from every read path.
	if _, err := st.GetLiveByAlias(ctx, "tmp"); !errors.Is(err, errs.ErrNotFound) {
		t.Errorf("GetLiveByAlias(tombstone) error = %v, want ErrNotFound", err)
	}
	if links, err := st.ListLinks(ctx, Filter{}); err != nil || len(links) != 0 {
		t.Errorf("ListLinks() = (%v, %v), want empty", links, err)
	}
	if links, err := st.ListLinks(ctx, Filter{Search: "tmp"}); err != nil || len(links) != 0 {
		t.Errorf("ListLinks(search) = (%v, %v), want empty", links, err)
	}
	if tags, err := st.ListTags(ctx); err != nil || len(tags) != 0 {
		t.Errorf("ListTags() = (%v, %v), want empty", tags, err)
	}
	if count, err := st.CountTombstones(ctx); err != nil || count != 1 {
		t.Errorf("CountTombstones() = (%d, %v), want 1", count, err)
	}

	// Deleting again or deleting an absent alias is not found.
	if _, err := st.DeleteSoftByAlias(ctx, "tmp"); !errors.Is(err, errs.ErrNotFound) {
		t.Errorf("second DeleteSoftByAlias() error = %v, want ErrNotFound", err)
	}
	if _, err := st.DeleteSoftByAlias(ctx, "never"); !errors.Is(err, errs.ErrNotFound) {
		t.Errorf("DeleteSoftByAlias(never) error = %v, want ErrNotFound", err)
	}
	if _, err := st.UpdateLiveByAlias(ctx, "tmp", UpdateParams{}); !errors.Is(err, errs.ErrNotFound) {
		t.Errorf("UpdateLiveByAlias(tombstone) error = %v, want ErrNotFound", err)
	}

	// Re-adding resurrects the same row in place.
	clock.Advance(60 * time.Second)
	revived, err := st.CreateLink(ctx, CreateParams{
		ShortAlias:  "tmp",
		OriginalURL: "https://new.example",
		VisitCount:  9,
	})
	if err != nil {
		t.Fatalf("CreateLink(resurrect) error = %v", err)
	}
	if revived.ID != created.ID {
		t.Errorf("resurrected ID = %d, want same %d", revived.ID, created.ID)
	}
	if revived.DeletedAt != nil {
		t.Errorf("resurrected DeletedAt = %v, want nil", revived.DeletedAt)
	}
	if revived.VisitCount != 0 {
		t.Errorf("resurrected VisitCount = %d, want 0", revived.VisitCount)
	}
	if revived.OriginalURL != "https://new.example" || revived.Tags != "" {
		t.Errorf("resurrected fields = %+v", revived)
	}
	if FormatTime(revived.InsertedAt) != "2026-12-24T10:00:00" {
		t.Errorf("resurrected InsertedAt = %v, want preserved", revived.InsertedAt)
	}
	if FormatTime(revived.UpdatedAt) != "2026-12-24T10:02:00" {
		t.Errorf("resurrected UpdatedAt = %v, want bumped", revived.UpdatedAt)
	}

	// Hard delete removes a tombstone too.
	if _, err := st.DeleteSoftByAlias(ctx, "tmp"); err != nil {
		t.Fatalf("DeleteSoftByAlias() error = %v", err)
	}
	if count, _ := st.CountTombstones(ctx); count != 1 {
		t.Fatalf("CountTombstones() = %d, want 1", count)
	}
	if _, err := st.HardDeleteByAlias(ctx, "tmp"); err != nil {
		t.Fatalf("HardDeleteByAlias(tombstone) error = %v", err)
	}
	if count, _ := st.CountTombstones(ctx); count != 0 {
		t.Fatalf("CountTombstones() after hard delete = %d, want 0", count)
	}
	if _, err := st.HardDeleteByAlias(ctx, "tmp"); !errors.Is(err, errs.ErrNotFound) {
		t.Errorf("HardDeleteByAlias(unknown) error = %v, want ErrNotFound", err)
	}

	// Hard delete of a live row leaves no tombstone; recreating gets a fresh row.
	live, err := st.CreateLink(ctx, CreateParams{ShortAlias: "fresh", OriginalURL: "https://a.example"})
	if err != nil {
		t.Fatalf("CreateLink(fresh) error = %v", err)
	}
	if _, err := st.HardDeleteByAlias(ctx, "fresh"); err != nil {
		t.Fatalf("HardDeleteByAlias(live) error = %v", err)
	}
	recreated, err := st.CreateLink(ctx, CreateParams{ShortAlias: "fresh", OriginalURL: "https://b.example"})
	if err != nil {
		t.Fatalf("CreateLink(recreated) error = %v", err)
	}
	if recreated.ID == live.ID {
		t.Errorf("recreated ID = %d, want different from %d", recreated.ID, live.ID)
	}
}

func TestPurgeTombstones(t *testing.T) {
	t.Parallel()

	st := openTestStore(t, nil)
	ctx := context.Background()

	for _, alias := range []string{"live", "dead1", "dead2"} {
		if _, err := st.CreateLink(ctx, CreateParams{ShortAlias: alias, OriginalURL: "https://" + alias + ".example"}); err != nil {
			t.Fatalf("CreateLink(%s) error = %v", alias, err)
		}
	}
	for _, alias := range []string{"dead1", "dead2"} {
		if _, err := st.DeleteSoftByAlias(ctx, alias); err != nil {
			t.Fatalf("DeleteSoftByAlias(%s) error = %v", alias, err)
		}
	}

	purged, err := st.PurgeTombstones(ctx)
	if err != nil {
		t.Fatalf("PurgeTombstones() error = %v", err)
	}
	if purged != 2 {
		t.Fatalf("PurgeTombstones() = %d, want 2", purged)
	}
	if count, _ := st.CountTombstones(ctx); count != 0 {
		t.Errorf("CountTombstones() = %d, want 0", count)
	}
	if _, err := st.GetLiveByAlias(ctx, "live"); err != nil {
		t.Errorf("live link missing after purge: %v", err)
	}
}

func TestIncrementVisitCountDoesNotBumpUpdatedAt(t *testing.T) {
	t.Parallel()

	clock := helpers.NewFakeClock(testNow)
	st := openTestStore(t, clock)
	ctx := context.Background()

	link, err := st.CreateLink(ctx, CreateParams{ShortAlias: "hex", OriginalURL: "https://hex.pm"})
	if err != nil {
		t.Fatalf("CreateLink() error = %v", err)
	}

	clock.Advance(5 * time.Minute)
	first, err := st.IncrementVisitCount(ctx, link.ID)
	if err != nil {
		t.Fatalf("IncrementVisitCount() error = %v", err)
	}
	if first.VisitCount != 1 {
		t.Errorf("VisitCount = %d, want 1", first.VisitCount)
	}
	if FormatTime(first.UpdatedAt) != "2026-12-24T10:00:00" {
		t.Errorf("UpdatedAt = %v, want unchanged", first.UpdatedAt)
	}

	second, err := st.IncrementVisitCount(ctx, link.ID)
	if err != nil {
		t.Fatalf("second IncrementVisitCount() error = %v", err)
	}
	if second.VisitCount != 2 {
		t.Errorf("VisitCount = %d, want 2", second.VisitCount)
	}
	if FormatTime(second.UpdatedAt) != "2026-12-24T10:00:00" {
		t.Errorf("UpdatedAt after second increment = %v, want unchanged", second.UpdatedAt)
	}

	if _, err := st.IncrementVisitCount(ctx, 999_999); !errors.Is(err, errs.ErrNotFound) {
		t.Errorf("IncrementVisitCount(missing) error = %v, want ErrNotFound", err)
	}
}

func TestConcurrentWriters(t *testing.T) {
	t.Parallel()

	st := openTestStore(t, nil)
	ctx := context.Background()
	link, err := st.CreateLink(ctx, CreateParams{ShortAlias: "counter", OriginalURL: "https://example.com"})
	if err != nil {
		t.Fatalf("CreateLink() error = %v", err)
	}

	const writers = 8
	var wg sync.WaitGroup
	errsCh := make(chan error, writers*2)
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			alias := "concurrent-" + string(rune('a'+index))
			if _, err := st.CreateLink(ctx, CreateParams{ShortAlias: alias, OriginalURL: "https://example.com"}); err != nil {
				errsCh <- err
			}
			if _, err := st.IncrementVisitCount(ctx, link.ID); err != nil {
				errsCh <- err
			}
		}(i)
	}
	wg.Wait()
	close(errsCh)
	for err := range errsCh {
		t.Errorf("concurrent write error = %v", err)
	}

	got, err := st.GetLiveByAlias(ctx, "counter")
	if err != nil {
		t.Fatalf("GetLiveByAlias() error = %v", err)
	}
	if got.VisitCount != writers {
		t.Errorf("VisitCount = %d, want %d", got.VisitCount, writers)
	}
}

func TestDuplicateTombstonesConsolidatedAcrossWritePaths(t *testing.T) {
	t.Parallel()

	st := openTestStore(t, nil)
	ctx := context.Background()
	now := "2026-01-01T00:00:00"
	rawInsert := func(alias, deleted string) int64 {
		t.Helper()
		var deletedAt any
		if deleted != "" {
			deletedAt = deleted
		}
		res, err := st.conn().ExecContext(
			ctx,
			`INSERT INTO "links" ("short_alias", "original_url", "tags", "visit_count", "inserted_at", "updated_at", "deleted_at") VALUES (?, 'https://example.com', '', 0, ?, ?, ?)`,
			alias, now, now, deletedAt,
		)
		if err != nil {
			t.Fatalf("insert %s: %v", alias, err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	countRows := func(alias string) int {
		t.Helper()
		var n int
		if err := st.conn().QueryRowContext(ctx, `SELECT COUNT(*) FROM "links" WHERE "short_alias" = ?`, alias).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	// CreateLink resurrects the oldest tombstone and removes the rest.
	first := rawInsert("create", "2026-01-02T00:00:00")
	rawInsert("create", "2026-01-03T00:00:00")
	created, err := st.CreateLink(ctx, CreateParams{ShortAlias: "create", OriginalURL: "https://new.example"})
	if err != nil {
		t.Fatalf("CreateLink() error = %v", err)
	}
	if created.ID != first || countRows("create") != 1 {
		t.Errorf("CreateLink result = %+v rows=%d, want ID %d and 1 row", created, countRows("create"), first)
	}

	// DeleteSoftByAlias folds duplicate tombstones into the live row.
	live := rawInsert("soft", "")
	rawInsert("soft", "2026-01-02T00:00:00")
	rawInsert("soft", "2026-01-03T00:00:00")
	deleted, err := st.DeleteSoftByAlias(ctx, "soft")
	if err != nil {
		t.Fatalf("DeleteSoftByAlias() error = %v", err)
	}
	if deleted.ID != live || deleted.DeletedAt == nil || countRows("soft") != 1 {
		t.Errorf("DeleteSoftByAlias result = %+v rows=%d, want ID %d and 1 row", deleted, countRows("soft"), live)
	}

	// Updating a live row removes legacy duplicate tombstones for that alias.
	updatedLive := rawInsert("updated", "")
	rawInsert("updated", "2026-01-02T00:00:00")
	newURL := "https://updated.example"
	updated, err := st.UpdateLiveByAlias(ctx, "updated", UpdateParams{URL: &newURL})
	if err != nil {
		t.Fatalf("UpdateLiveByAlias(update) error = %v", err)
	}
	if updated.ID != updatedLive || updated.OriginalURL != newURL || countRows("updated") != 1 {
		t.Errorf("updated = %+v rows=%d, want ID %d and 1 row", updated, countRows("updated"), updatedLive)
	}

	// Renaming onto an alias with stale tombstones removes them, including any
	// legacy tombstones left on the source alias.
	if _, err := st.CreateLink(ctx, CreateParams{ShortAlias: "source", OriginalURL: "https://source.example"}); err != nil {
		t.Fatal(err)
	}
	rawInsert("source", "2026-01-01T00:00:00")
	rawInsert("target", "2026-01-02T00:00:00")
	rawInsert("target", "2026-01-03T00:00:00")
	target := "target"
	renamed, err := st.UpdateLiveByAlias(ctx, "source", UpdateParams{Rename: &target})
	if err != nil {
		t.Fatalf("UpdateLiveByAlias(rename) error = %v", err)
	}
	if renamed.ShortAlias != "target" || countRows("target") != 1 || countRows("source") != 0 {
		t.Errorf("renamed = %+v target rows=%d source rows=%d, want 1 canonical target and 0 source",
			renamed, countRows("target"), countRows("source"))
	}

	// HardDeleteByAlias removes every row for the alias.
	rawInsert("hard", "")
	rawInsert("hard", "2026-01-02T00:00:00")
	if _, err := st.HardDeleteByAlias(ctx, "hard"); err != nil {
		t.Fatalf("HardDeleteByAlias() error = %v", err)
	}
	if got := countRows("hard"); got != 0 {
		t.Errorf("hard rows = %d, want 0", got)
	}
}
