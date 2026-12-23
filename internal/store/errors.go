package store

import (
	"errors"
	"strings"

	"modernc.org/sqlite"

	"github.com/fazaimron27/bmark-tui/internal/model"
)

const sqliteConstraintCode = 19

// mapConstraintError converts SQLite unique-alias constraint failures into the
// same validation error Ecto's unique_constraint produces.
func mapConstraintError(err error) error {
	if err == nil {
		return nil
	}

	var sqliteErr *sqlite.Error
	if errors.As(err, &sqliteErr) && sqliteErr.Code()&0xff == sqliteConstraintCode {
		if strings.Contains(err.Error(), "UNIQUE constraint failed: links.short_alias") {
			return model.DuplicateAliasError()
		}
	}
	return err
}
