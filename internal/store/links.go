package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/fazaimron27/bmark-tui/internal/errs"
	"github.com/fazaimron27/bmark-tui/internal/model"
)

const linkColumns = `"id", "short_alias", "original_url", "tags", "visit_count", "inserted_at", "updated_at", "deleted_at"`

// CreateParams describes a new link. Callers normalize tags; validation still
// runs inside CreateLink.
type CreateParams struct {
	ShortAlias  string
	OriginalURL string
	Tags        string
	VisitCount  int
}

// UpdateParams describes optional edits to a live link. Nil pointer fields are
// left unchanged.
type UpdateParams struct {
	URL        *string
	Tags       *string
	Rename     *string
	VisitCount *int
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanLink(scanner rowScanner) (model.Link, error) {
	var (
		link       model.Link
		insertedAt string
		updatedAt  string
		deletedAt  sql.NullString
	)

	if err := scanner.Scan(
		&link.ID,
		&link.ShortAlias,
		&link.OriginalURL,
		&link.Tags,
		&link.VisitCount,
		&insertedAt,
		&updatedAt,
		&deletedAt,
	); err != nil {
		return model.Link{}, err
	}

	parsedInserted, err := ParseTime(insertedAt)
	if err != nil {
		return model.Link{}, fmt.Errorf("parse inserted_at for %q: %w", link.ShortAlias, err)
	}
	parsedUpdated, err := ParseTime(updatedAt)
	if err != nil {
		return model.Link{}, fmt.Errorf("parse updated_at for %q: %w", link.ShortAlias, err)
	}
	parsedDeleted, err := parseNullableTime(deletedAt)
	if err != nil {
		return model.Link{}, fmt.Errorf("parse deleted_at for %q: %w", link.ShortAlias, err)
	}

	link.InsertedAt = parsedInserted
	link.UpdatedAt = parsedUpdated
	link.DeletedAt = parsedDeleted
	return link, nil
}

// CreateLink validates and inserts a new link. If the alias already exists as a
// tombstone, that row is resurrected in place: URL/tags are replaced,
// deleted_at is cleared, visit_count resets to 0, inserted_at is preserved, and
// updated_at is bumped. Duplicate tombstone rows for the same alias are removed
// so the alias resolves to a single row. A live duplicate returns a
// ValidationError.
func (s *Store) CreateLink(ctx context.Context, params CreateParams) (model.Link, error) {
	if err := model.ValidateLink(params.ShortAlias, params.OriginalURL, params.Tags); err != nil {
		return model.Link{}, err
	}

	var created model.Link
	err := s.withinTx(ctx, func(tx *Store) error {
		if _, err := tx.findLiveByAlias(ctx, params.ShortAlias); err == nil {
			return model.DuplicateAliasError()
		} else if !errors.Is(err, errs.ErrNotFound) {
			return err
		}

		now := FormatTime(tx.Now())

		tombstone, err := tx.findTombstoneByAlias(ctx, params.ShortAlias)
		if err == nil {
			result, execErr := tx.conn().ExecContext(
				ctx,
				`UPDATE "links" SET "original_url" = ?, "tags" = ?, "visit_count" = 0, "updated_at" = ?, "deleted_at" = NULL WHERE "id" = ?`,
				params.OriginalURL,
				params.Tags,
				now,
				tombstone.ID,
			)
			if execErr != nil {
				return mapConstraintError(execErr)
			}
			affected, rowsErr := result.RowsAffected()
			if rowsErr != nil {
				return rowsErr
			}
			if affected == 0 {
				return errs.ErrNotFound
			}
			if _, delErr := tx.conn().ExecContext(
				ctx,
				`DELETE FROM "links" WHERE "short_alias" = ? AND "deleted_at" IS NOT NULL AND "id" <> ?`,
				params.ShortAlias,
				tombstone.ID,
			); delErr != nil {
				return delErr
			}
			var getErr error
			created, getErr = tx.getByID(ctx, tombstone.ID)
			return getErr
		} else if !errors.Is(err, errs.ErrNotFound) {
			return err
		}

		result, err := tx.conn().ExecContext(
			ctx,
			`INSERT INTO "links" ("short_alias", "original_url", "tags", "visit_count", "inserted_at", "updated_at", "deleted_at") VALUES (?, ?, ?, ?, ?, ?, NULL)`,
			params.ShortAlias,
			params.OriginalURL,
			params.Tags,
			params.VisitCount,
			now,
			now,
		)
		if err != nil {
			return mapConstraintError(err)
		}
		id, err := result.LastInsertId()
		if err != nil {
			return err
		}
		created, err = tx.getByID(ctx, id)
		return err
	})
	if err != nil {
		return model.Link{}, err
	}
	return created, nil
}

// GetLiveByAlias returns the live (non-tombstoned) link for alias. Missing or
// tombstoned aliases return (nil, errs.ErrNotFound).
func (s *Store) GetLiveByAlias(ctx context.Context, alias string) (*model.Link, error) {
	link, err := s.findLiveByAlias(ctx, alias)
	if err != nil {
		if errors.Is(err, errs.ErrNotFound) {
			return nil, errs.ErrNotFound
		}
		return nil, err
	}
	return &link, nil
}

func (s *Store) findLiveByAlias(ctx context.Context, alias string) (model.Link, error) {
	row := s.conn().QueryRowContext(
		ctx,
		`SELECT `+linkColumns+` FROM "links" WHERE "short_alias" = ? AND "deleted_at" IS NULL ORDER BY "id" ASC LIMIT 1`,
		alias,
	)
	return s.scanOne(row)
}

func (s *Store) findTombstoneByAlias(ctx context.Context, alias string) (model.Link, error) {
	row := s.conn().QueryRowContext(
		ctx,
		`SELECT `+linkColumns+` FROM "links" WHERE "short_alias" = ? AND "deleted_at" IS NOT NULL ORDER BY "id" ASC LIMIT 1`,
		alias,
	)
	return s.scanOne(row)
}

func (s *Store) findAnyByAlias(ctx context.Context, alias string) (model.Link, error) {
	// Prefer a live row when legacy/sync data contains split live+tombstone
	// rows for the same alias, then fall back to the oldest tombstone.
	row := s.conn().QueryRowContext(
		ctx,
		`SELECT `+linkColumns+` FROM "links" WHERE "short_alias" = ? ORDER BY CASE WHEN "deleted_at" IS NULL THEN 0 ELSE 1 END, "id" ASC LIMIT 1`,
		alias,
	)
	return s.scanOne(row)
}

func (s *Store) getByID(ctx context.Context, id int64) (model.Link, error) {
	row := s.conn().QueryRowContext(
		ctx,
		`SELECT `+linkColumns+` FROM "links" WHERE "id" = ?`,
		id,
	)
	return s.scanOne(row)
}

func (s *Store) scanOne(row *sql.Row) (model.Link, error) {
	link, err := scanLink(row)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Link{}, errs.ErrNotFound
	}
	if err != nil {
		return model.Link{}, err
	}
	return link, nil
}

// UpdateLiveByAlias updates a live link, revalidating the resulting full row.
// Renaming onto another live alias returns a ValidationError. Missing or
// tombstoned aliases return errs.ErrNotFound. Renaming onto an alias that has
// only tombstone rows removes those stale tombstones so the alias stays
// canonical.
func (s *Store) UpdateLiveByAlias(ctx context.Context, alias string, params UpdateParams) (model.Link, error) {
	var updated model.Link
	err := s.withinTx(ctx, func(tx *Store) error {
		existing, err := tx.findLiveByAlias(ctx, alias)
		if err != nil {
			return err
		}

		newAlias := existing.ShortAlias
		if params.Rename != nil {
			newAlias = *params.Rename
		}
		newURL := existing.OriginalURL
		if params.URL != nil {
			newURL = *params.URL
		}
		newTags := existing.Tags
		if params.Tags != nil {
			newTags = *params.Tags
		}
		newVisitCount := existing.VisitCount
		if params.VisitCount != nil {
			newVisitCount = *params.VisitCount
		}

		if err := model.ValidateLink(newAlias, newURL, newTags); err != nil {
			return err
		}

		if newAlias != existing.ShortAlias {
			if _, err := tx.findLiveByAlias(ctx, newAlias); err == nil {
				return model.DuplicateAliasError()
			} else if !errors.Is(err, errs.ErrNotFound) {
				return err
			}
		}

		result, err := tx.conn().ExecContext(
			ctx,
			`UPDATE "links" SET "short_alias" = ?, "original_url" = ?, "tags" = ?, "visit_count" = ?, "updated_at" = ? WHERE "id" = ? AND "deleted_at" IS NULL`,
			newAlias,
			newURL,
			newTags,
			newVisitCount,
			FormatTime(tx.Now()),
			existing.ID,
		)
		if err != nil {
			return mapConstraintError(err)
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if affected == 0 {
			return errs.ErrNotFound
		}
		// Consolidate any legacy duplicate tombstones left on the updated
		// alias (and on the source alias after a rename).
		if _, err := tx.conn().ExecContext(
			ctx,
			`DELETE FROM "links" WHERE "short_alias" IN (?, ?) AND "deleted_at" IS NOT NULL`,
			existing.ShortAlias,
			newAlias,
		); err != nil {
			return err
		}
		updated, err = tx.getByID(ctx, existing.ID)
		return err
	})
	if err != nil {
		return model.Link{}, err
	}
	return updated, nil
}

// DeleteSoftByAlias tombstones a live link by stamping deleted_at and
// updated_at. Missing or already-tombstoned aliases return errs.ErrNotFound.
// Any stale duplicate tombstones for the alias are folded into the live row.
func (s *Store) DeleteSoftByAlias(ctx context.Context, alias string) (model.Link, error) {
	var deleted model.Link
	err := s.withinTx(ctx, func(tx *Store) error {
		existing, err := tx.findLiveByAlias(ctx, alias)
		if err != nil {
			return err
		}

		now := FormatTime(tx.Now())
		result, err := tx.conn().ExecContext(
			ctx,
			`UPDATE "links" SET "deleted_at" = ?, "updated_at" = ? WHERE "id" = ? AND "deleted_at" IS NULL`,
			now,
			now,
			existing.ID,
		)
		if err != nil {
			return err
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if affected == 0 {
			return errs.ErrNotFound
		}
		if _, err := tx.conn().ExecContext(
			ctx,
			`DELETE FROM "links" WHERE "short_alias" = ? AND "deleted_at" IS NOT NULL AND "id" <> ?`,
			alias,
			existing.ID,
		); err != nil {
			return err
		}
		deleted, err = tx.getByID(ctx, existing.ID)
		return err
	})
	if err != nil {
		return model.Link{}, err
	}
	return deleted, nil
}

// HardDeleteByAlias removes a live or tombstoned row entirely. If duplicate
// rows exist for the alias (for example from older sync data), all of them are
// removed and the canonical row is returned.
func (s *Store) HardDeleteByAlias(ctx context.Context, alias string) (model.Link, error) {
	var existing model.Link
	err := s.withinTx(ctx, func(tx *Store) error {
		var findErr error
		existing, findErr = tx.findAnyByAlias(ctx, alias)
		if findErr != nil {
			return findErr
		}

		result, err := tx.conn().ExecContext(ctx, `DELETE FROM "links" WHERE "short_alias" = ?`, alias)
		if err != nil {
			return err
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if affected == 0 {
			return errs.ErrNotFound
		}
		return nil
	})
	if err != nil {
		return model.Link{}, err
	}
	return existing, nil
}

// IncrementVisitCount atomically increments visit_count without touching
// updated_at (matching Ecto's update_all behavior used for sync parity).
func (s *Store) IncrementVisitCount(ctx context.Context, id int64) (model.Link, error) {
	result, err := s.conn().ExecContext(
		ctx,
		`UPDATE "links" SET "visit_count" = "visit_count" + 1 WHERE "id" = ?`,
		id,
	)
	if err != nil {
		return model.Link{}, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return model.Link{}, err
	}
	if affected == 0 {
		return model.Link{}, errs.ErrNotFound
	}
	return s.getByID(ctx, id)
}

// CountTombstones returns the number of soft-deleted rows.
func (s *Store) CountTombstones(ctx context.Context) (int, error) {
	var count int
	if err := s.conn().QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM "links" WHERE "deleted_at" IS NOT NULL`,
	).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

// PurgeTombstones permanently deletes all tombstoned rows and returns the count.
func (s *Store) PurgeTombstones(ctx context.Context) (int64, error) {
	result, err := s.conn().ExecContext(
		ctx,
		`DELETE FROM "links" WHERE "deleted_at" IS NOT NULL`,
	)
	if err != nil {
		return 0, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, err
	}
	return affected, nil
}
