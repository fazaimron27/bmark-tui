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
// seconds). A nil DeletedAt clears an existing local tombstone. Legacy rows can
// contain multiple tombstones (or a live row plus tombstones) for the same
// alias; the canonical row is updated and any duplicates are removed.
func (s *Store) UpsertSyncedLink(ctx context.Context, synced SyncedLink) (model.Link, error) {
	if err := model.ValidateLink(synced.ShortAlias, synced.OriginalURL, synced.Tags); err != nil {
		return model.Link{}, err
	}

	var upserted model.Link
	err := s.withinTx(ctx, func(tx *Store) error {
		existing, err := tx.findAnyByAlias(ctx, synced.ShortAlias)
		if err != nil && !errors.Is(err, errs.ErrNotFound) {
			return err
		}

		insertedAt := FormatTime(synced.InsertedAt)
		updatedAt := FormatTime(synced.UpdatedAt)
		var deletedAt any
		if synced.DeletedAt != nil {
			deletedAt = FormatTime(*synced.DeletedAt)
		}

		if err == nil {
			if _, execErr := tx.conn().ExecContext(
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
				return mapConstraintError(execErr)
			}
			if _, delErr := tx.conn().ExecContext(
				ctx,
				`DELETE FROM "links" WHERE "short_alias" = ? AND "id" <> ?`,
				synced.ShortAlias,
				existing.ID,
			); delErr != nil {
				return delErr
			}
			upserted, err = tx.getByID(ctx, existing.ID)
			return err
		}

		result, insertErr := tx.conn().ExecContext(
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
			return mapConstraintError(insertErr)
		}
		id, lastErr := result.LastInsertId()
		if lastErr != nil {
			return lastErr
		}
		upserted, err = tx.getByID(ctx, id)
		return err
	})
	if err != nil {
		return model.Link{}, err
	}
	return upserted, nil
}
