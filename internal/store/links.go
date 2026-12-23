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
// updated_at is bumped. A live duplicate returns a ValidationError.
func (s *Store) CreateLink(ctx context.Context, params CreateParams) (model.Link, error) {
	if err := model.ValidateLink(params.ShortAlias, params.OriginalURL, params.Tags); err != nil {
		return model.Link{}, err
	}

	if _, err := s.findLiveByAlias(ctx, params.ShortAlias); err == nil {
		return model.Link{}, model.DuplicateAliasError()
	} else if !errors.Is(err, errs.ErrNotFound) {
		return model.Link{}, err
	}

	now := FormatTime(s.Now())

	tombstone, err := s.findTombstoneByAlias(ctx, params.ShortAlias)
	if err == nil {
		result, execErr := s.conn().ExecContext(
			ctx,
			`UPDATE "links" SET "original_url" = ?, "tags" = ?, "visit_count" = 0, "updated_at" = ?, "deleted_at" = NULL WHERE "id" = ?`,
			params.OriginalURL,
			params.Tags,
			now,
			tombstone.ID,
		)
		if execErr != nil {
			return model.Link{}, mapConstraintError(execErr)
		}
		affected, rowsErr := result.RowsAffected()
		if rowsErr != nil {
			return model.Link{}, rowsErr
		}
		if affected == 0 {
			return model.Link{}, errs.ErrNotFound
		}
		return s.getByID(ctx, tombstone.ID)
	} else if !errors.Is(err, errs.ErrNotFound) {
		return model.Link{}, err
	}

	result, err := s.conn().ExecContext(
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
		return model.Link{}, mapConstraintError(err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return model.Link{}, err
	}
	return s.getByID(ctx, id)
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
	row := s.conn().QueryRowContext(
		ctx,
		`SELECT `+linkColumns+` FROM "links" WHERE "short_alias" = ? ORDER BY "id" ASC LIMIT 1`,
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
// tombstoned aliases return errs.ErrNotFound.
func (s *Store) UpdateLiveByAlias(ctx context.Context, alias string, params UpdateParams) (model.Link, error) {
	existing, err := s.findLiveByAlias(ctx, alias)
	if err != nil {
		return model.Link{}, err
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
		return model.Link{}, err
	}

	if newAlias != existing.ShortAlias {
		if _, err := s.findLiveByAlias(ctx, newAlias); err == nil {
			return model.Link{}, model.DuplicateAliasError()
		} else if !errors.Is(err, errs.ErrNotFound) {
			return model.Link{}, err
		}
	}

	result, err := s.conn().ExecContext(
		ctx,
		`UPDATE "links" SET "short_alias" = ?, "original_url" = ?, "tags" = ?, "visit_count" = ?, "updated_at" = ? WHERE "id" = ? AND "deleted_at" IS NULL`,
		newAlias,
		newURL,
		newTags,
		newVisitCount,
		FormatTime(s.Now()),
		existing.ID,
	)
	if err != nil {
		return model.Link{}, mapConstraintError(err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return model.Link{}, err
	}
	if affected == 0 {
		return model.Link{}, errs.ErrNotFound
	}
	return s.getByID(ctx, existing.ID)
}

// DeleteSoftByAlias tombstones a live link by stamping deleted_at and
// updated_at. Missing or already-tombstoned aliases return errs.ErrNotFound.
func (s *Store) DeleteSoftByAlias(ctx context.Context, alias string) (model.Link, error) {
	existing, err := s.findLiveByAlias(ctx, alias)
	if err != nil {
		return model.Link{}, err
	}

	now := FormatTime(s.Now())
	result, err := s.conn().ExecContext(
		ctx,
		`UPDATE "links" SET "deleted_at" = ?, "updated_at" = ? WHERE "id" = ? AND "deleted_at" IS NULL`,
		now,
		now,
		existing.ID,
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
	return s.getByID(ctx, existing.ID)
}

// HardDeleteByAlias removes a live or tombstoned row entirely.
func (s *Store) HardDeleteByAlias(ctx context.Context, alias string) (model.Link, error) {
	existing, err := s.findAnyByAlias(ctx, alias)
	if err != nil {
		return model.Link{}, err
	}

	result, err := s.conn().ExecContext(ctx, `DELETE FROM "links" WHERE "id" = ?`, existing.ID)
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
