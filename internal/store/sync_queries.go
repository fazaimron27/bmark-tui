package store

import (
	"context"
	"errors"
	"time"

	"github.com/fazaimron27/bmark-tui/internal/errs"
	"github.com/fazaimron27/bmark-tui/internal/model"
)

// SyncedLink carries a full remote row for UpsertSyncedLink, including forced
// timestamps and tombstone state.
type SyncedLink struct {
	ShortAlias  string
	OriginalURL string
	Tags        string
	VisitCount  int
	InsertedAt  time.Time
	UpdatedAt   time.Time
	DeletedAt   *time.Time
}

// ListAllForSync returns every row including tombstones, ordered by alias.
func (s *Store) ListAllForSync(ctx context.Context) ([]model.Link, error) {
	rows, err := s.conn().QueryContext(
		ctx,
		`SELECT `+linkColumns+` FROM "links" ORDER BY "short_alias" ASC, "id" ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	links := make([]model.Link, 0)
	for rows.Next() {
		link, err := scanLink(rows)
		if err != nil {
			return nil, err
		}
		links = append(links, link)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return links, nil
}

// UpsertSyncedLink validates and inserts or updates a row keyed by short_alias,
// preserving incoming timestamps and tombstone state exactly (truncated to
// seconds). A nil DeletedAt clears an existing local tombstone.
func (s *Store) UpsertSyncedLink(ctx context.Context, synced SyncedLink) (model.Link, error) {
	if err := model.ValidateLink(synced.ShortAlias, synced.OriginalURL, synced.Tags); err != nil {
		return model.Link{}, err
	}

	existing, err := s.findAnyByAlias(ctx, synced.ShortAlias)
	if err != nil && !errors.Is(err, errs.ErrNotFound) {
		return model.Link{}, err
	}

	insertedAt := FormatTime(synced.InsertedAt)
	updatedAt := FormatTime(synced.UpdatedAt)
	var deletedAt any
	if synced.DeletedAt != nil {
		deletedAt = FormatTime(*synced.DeletedAt)
	}

	if err == nil {
		if _, execErr := s.conn().ExecContext(
			ctx,
			`UPDATE "links" SET "original_url" = ?, "tags" = ?, "visit_count" = ?, "inserted_at" = ?, "updated_at" = ?, "deleted_at" = ? WHERE "id" = ?`,
			synced.OriginalURL,
			synced.Tags,
			synced.VisitCount,
			insertedAt,
			updatedAt,
			deletedAt,
			existing.ID,
		); execErr != nil {
			return model.Link{}, mapConstraintError(execErr)
		}
		return s.getByID(ctx, existing.ID)
	}

	result, insertErr := s.conn().ExecContext(
		ctx,
		`INSERT INTO "links" ("short_alias", "original_url", "tags", "visit_count", "inserted_at", "updated_at", "deleted_at") VALUES (?, ?, ?, ?, ?, ?, ?)`,
		synced.ShortAlias,
		synced.OriginalURL,
		synced.Tags,
		synced.VisitCount,
		insertedAt,
		updatedAt,
		deletedAt,
	)
	if insertErr != nil {
		return model.Link{}, mapConstraintError(insertErr)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return model.Link{}, err
	}
	return s.getByID(ctx, id)
}
