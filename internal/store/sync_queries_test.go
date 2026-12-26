package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/fazaimron27/bmark-tui/internal/errs"
	"github.com/fazaimron27/bmark-tui/internal/model"
)

func TestListAllForSyncIncludesTombstonesOrderedByAlias(t *testing.T) {
	t.Parallel()

	st := openTestStore(t, nil)
	ctx := context.Background()
	seedSyncLink(t, st, "zeta", "https://zeta.example", "", 0, "2026-01-01T00:00:00", "2026-01-01T00:00:00", nil)
	seedSyncLink(t, st, "alpha", "https://alpha.example", "", 0, "2026-01-01T00:00:00", "2026-01-01T00:00:00", stringPtr("2026-01-02T00:00:00"))
	seedSyncLink(t, st, "mid", "https://mid.example", "", 0, "2026-01-01T00:00:00", "2026-01-01T00:00:00", nil)

	links, err := st.ListAllForSync(ctx)
	if err != nil {
		t.Fatalf("ListAllForSync() error = %v", err)
	}
	want := []string{"alpha", "mid", "zeta"}
	if got := linkAliases(links); !equalStrings(got, want) {
		t.Fatalf("ListAllForSync() aliases = %v, want %v", got, want)
	}
	if links[0].DeletedAt == nil || FormatTime(*links[0].DeletedAt) != "2026-01-02T00:00:00" {
		t.Errorf("alpha tombstone DeletedAt = %v", links[0].DeletedAt)
	}
	if links[1].DeletedAt != nil || links[2].DeletedAt != nil {
		t.Errorf("live rows have DeletedAt: %+v", links)
	}
}

func TestUpsertSyncedLinkInsertAndTimestampPreservation(t *testing.T) {
	t.Parallel()

	st := openTestStore(t, nil)
	ctx := context.Background()

	inserted := time.Date(2026, 2, 1, 0, 0, 0, 987_000_000, time.UTC)
	updated := time.Date(2026, 2, 2, 3, 4, 5, 123_000_000, time.UTC)
	deleted := time.Date(2026, 2, 3, 0, 0, 0, 500_000_000, time.UTC)

	insertedLink, err := st.UpsertSyncedLink(ctx, SyncedLink{
		ShortAlias:  "live",
		OriginalURL: "https://hex.pm",
		Tags:        "elixir,package",
		VisitCount:  4,
		InsertedAt:  inserted,
		UpdatedAt:   updated,
	})
	if err != nil {
		t.Fatalf("UpsertSyncedLink(insert) error = %v", err)
	}
	if insertedLink.ID <= 0 {
		t.Fatalf("ID = %d, want positive", insertedLink.ID)
	}
	if insertedLink.VisitCount != 4 || insertedLink.Tags != "elixir,package" {
		t.Errorf("inserted link = %+v", insertedLink)
	}

	var rawInserted, rawUpdated string
	if err := st.conn().QueryRowContext(
		ctx,
		`SELECT inserted_at, updated_at FROM links WHERE id = ?`,
		insertedLink.ID,
	).Scan(&rawInserted, &rawUpdated); err != nil {
		t.Fatalf("raw select: %v", err)
	}
	if rawInserted != "2026-02-01T00:00:00" || rawUpdated != "2026-02-02T03:04:05" {
		t.Errorf("raw timestamps = %q / %q, want truncated seconds", rawInserted, rawUpdated)
	}

	tombstone, err := st.UpsertSyncedLink(ctx, SyncedLink{
		ShortAlias:  "dead",
		OriginalURL: "https://dead.example",
		Tags:        "",
		VisitCount:  0,
		InsertedAt:  inserted,
		UpdatedAt:   updated,
		DeletedAt:   &deleted,
	})
	if err != nil {
		t.Fatalf("UpsertSyncedLink(tombstone) error = %v", err)
	}
	if tombstone.DeletedAt == nil || FormatTime(*tombstone.DeletedAt) != "2026-02-03T00:00:00" {
		t.Errorf("tombstone DeletedAt = %v, want truncated 2026-02-03T00:00:00", tombstone.DeletedAt)
	}
	if _, err := st.GetLiveByAlias(ctx, "dead"); !errors.Is(err, errs.ErrNotFound) {
		t.Errorf("GetLiveByAlias(tombstone) error = %v, want ErrNotFound", err)
	}
}

func TestUpsertSyncedLinkUpdatesInPlaceAndResurrects(t *testing.T) {
	t.Parallel()

	st := openTestStore(t, nil)
	ctx := context.Background()

	original := seedSyncLink(t, st, "gh", "https://github.com", "dev,git", 3, "2026-01-01T00:00:00", "2026-01-01T00:00:00", nil)

	updatedAt := mustParseTime(t, "2026-06-01T00:00:00")
	updated, err := st.UpsertSyncedLink(ctx, SyncedLink{
		ShortAlias:  "gh",
		OriginalURL: "https://new.example.com",
		Tags:        "new,tags",
		VisitCount:  9,
		InsertedAt:  mustParseTime(t, "2025-12-31T00:00:00"),
		UpdatedAt:   updatedAt,
	})
	if err != nil {
		t.Fatalf("UpsertSyncedLink(update) error = %v", err)
	}
	if updated.ID != original.ID {
		t.Errorf("update changed ID from %d to %d", original.ID, updated.ID)
	}
	if updated.OriginalURL != "https://new.example.com" || updated.Tags != "new,tags" || updated.VisitCount != 9 {
		t.Errorf("updated = %+v", updated)
	}
	if FormatTime(updated.InsertedAt) != "2025-12-31T00:00:00" || FormatTime(updated.UpdatedAt) != "2026-06-01T00:00:00" {
		t.Errorf("forced timestamps = %v / %v", updated.InsertedAt, updated.UpdatedAt)
	}

	// Tombstone an existing row, then resurrect it with a nil DeletedAt.
	deletedAt := mustParseTime(t, "2026-06-02T00:00:00")
	tombstoned, err := st.UpsertSyncedLink(ctx, SyncedLink{
		ShortAlias:  "gh",
		OriginalURL: "https://new.example.com",
		Tags:        "new,tags",
		VisitCount:  9,
		InsertedAt:  updated.InsertedAt,
		UpdatedAt:   mustParseTime(t, "2026-06-02T00:00:00"),
		DeletedAt:   &deletedAt,
	})
	if err != nil {
		t.Fatalf("UpsertSyncedLink(tombstone) error = %v", err)
	}
	if tombstoned.ID != original.ID || tombstoned.DeletedAt == nil {
		t.Fatalf("tombstoned = %+v", tombstoned)
	}

	resurrected, err := st.UpsertSyncedLink(ctx, SyncedLink{
		ShortAlias:  "gh",
		OriginalURL: "https://new.example.com",
		Tags:        "new,tags",
		VisitCount:  9,
		InsertedAt:  mustParseTime(t, "2026-06-01T00:00:00"),
		UpdatedAt:   mustParseTime(t, "2026-06-03T00:00:00"),
		DeletedAt:   nil,
	})
	if err != nil {
		t.Fatalf("UpsertSyncedLink(resurrect) error = %v", err)
	}
	if resurrected.ID != original.ID {
		t.Errorf("resurrected ID = %d, want %d", resurrected.ID, original.ID)
	}
	if resurrected.DeletedAt != nil {
		t.Errorf("resurrected DeletedAt = %v, want nil", resurrected.DeletedAt)
	}
	if FormatTime(resurrected.UpdatedAt) != "2026-06-03T00:00:00" {
		t.Errorf("resurrected UpdatedAt = %v", resurrected.UpdatedAt)
	}
	if got, err := st.GetLiveByAlias(ctx, "gh"); err != nil || got.ID != original.ID {
		t.Errorf("GetLiveByAlias after resurrect = (%+v, %v)", got, err)
	}
}

func TestUpsertSyncedLinkValidation(t *testing.T) {
	t.Parallel()

	st := openTestStore(t, nil)
	ctx := context.Background()

	tests := []struct {
		name string
		link SyncedLink
		want string
	}{
		{
			name: "invalid url",
			link: SyncedLink{ShortAlias: "bad", OriginalURL: "notaurl", InsertedAt: time.Now(), UpdatedAt: time.Now()},
			want: "original_url must be a valid http or https URL",
		},
		{
			name: "invalid alias",
			link: SyncedLink{ShortAlias: "bad alias", OriginalURL: "https://example.com", InsertedAt: time.Now(), UpdatedAt: time.Now()},
			want: "short_alias must not contain spaces",
		},
		{
			name: "invalid tags",
			link: SyncedLink{ShortAlias: "bad", OriginalURL: "https://example.com", Tags: "not ok", InsertedAt: time.Now(), UpdatedAt: time.Now()},
			want: "tags contains invalid tag 'not ok'",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := st.UpsertSyncedLink(ctx, tt.link)
			if err == nil || err.Error() != tt.want {
				t.Fatalf("UpsertSyncedLink() error = %v, want %q", err, tt.want)
			}
			var validationErr *model.ValidationError
			if !errors.As(err, &validationErr) {
				t.Fatalf("error type = %T, want *ValidationError", err)
			}
		})
	}

	if links, err := st.ListAllForSync(ctx); err != nil || len(links) != 0 {
		t.Fatalf("ListAllForSync() = (%v, %v), want empty", links, err)
	}
}

func TestUpsertSyncedLinkConsolidatesDuplicateRows(t *testing.T) {
	t.Parallel()

	st := openTestStore(t, nil)
	ctx := context.Background()
	insert := func(alias, url, deleted string) int64 {
		t.Helper()
		now := "2026-01-01T00:00:00"
		var deletedAt any
		if deleted != "" {
			deletedAt = deleted
		}
		res, err := st.conn().ExecContext(
			ctx,
			`INSERT INTO "links" ("short_alias", "original_url", "tags", "visit_count", "inserted_at", "updated_at", "deleted_at") VALUES (?, ?, '', 0, ?, ?, ?)`,
			alias, url, now, now, deletedAt,
		)
		if err != nil {
			t.Fatalf("insert %s: %v", alias, err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			t.Fatalf("last insert id: %v", err)
		}
		return id
	}

	// A live row plus stale tombstones for the same alias: the live row wins
	// and the tombstones are removed.
	liveID := insert("dup", "https://live.example", "")
	insert("dup", "https://old1.example", "2026-01-02T00:00:00")
	insert("dup", "https://old2.example", "2026-01-03T00:00:00")

	updated, err := st.UpsertSyncedLink(ctx, SyncedLink{
		ShortAlias:  "dup",
		OriginalURL: "https://new.example",
		Tags:        "",
		VisitCount:  7,
		InsertedAt:  mustParseTime(t, "2026-01-01T00:00:00"),
		UpdatedAt:   mustParseTime(t, "2026-02-01T00:00:00"),
	})
	if err != nil {
		t.Fatalf("UpsertSyncedLink(live duplicate) error = %v", err)
	}
	if updated.ID != liveID {
		t.Errorf("updated ID = %d, want live canonical %d", updated.ID, liveID)
	}
	var count int
	if err := st.conn().QueryRowContext(ctx, `SELECT COUNT(*) FROM "links" WHERE "short_alias" = 'dup'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Errorf("dup row count after live upsert = %d, want 1", count)
	}

	// Multiple tombstones without a live row: the oldest tombstone is canonical.
	oldestID := insert("dead", "https://dead1.example", "2026-01-02T00:00:00")
	insert("dead", "https://dead2.example", "2026-01-03T00:00:00")
	resurrected, err := st.UpsertSyncedLink(ctx, SyncedLink{
		ShortAlias:  "dead",
		OriginalURL: "https://dead.example",
		Tags:        "",
		VisitCount:  1,
		InsertedAt:  mustParseTime(t, "2026-01-01T00:00:00"),
		UpdatedAt:   mustParseTime(t, "2026-02-01T00:00:00"),
	})
	if err != nil {
		t.Fatalf("UpsertSyncedLink(tombstone duplicates) error = %v", err)
	}
	if resurrected.ID != oldestID || resurrected.DeletedAt != nil {
		t.Errorf("resurrected = %+v, want canonical live ID %d", resurrected, oldestID)
	}
	if err := st.conn().QueryRowContext(ctx, `SELECT COUNT(*) FROM "links" WHERE "short_alias" = 'dead'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Errorf("dead row count after resurrect = %d, want 1", count)
	}
}
