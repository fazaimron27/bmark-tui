package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fazaimron27/bmark-tui/internal/errs"
	"github.com/fazaimron27/bmark-tui/internal/model"
)

func TestOpenEmptyPathAndCloseNil(t *testing.T) {
	t.Parallel()

	if _, err := Open(""); err == nil || !strings.Contains(err.Error(), "empty database path") {
		t.Fatalf("Open(\"\") error = %v, want empty database path", err)
	}
	var nilStore *Store
	if err := nilStore.Close(); err != nil {
		t.Fatalf("nil Store.Close() error = %v", err)
	}
}

func TestIsNotFoundAndConstraintMapping(t *testing.T) {
	t.Parallel()

	if IsNotFound(nil) || !IsNotFound(errs.ErrNotFound) || IsNotFound(errors.New("other")) {
		t.Fatal("IsNotFound classification mismatch")
	}
	if mapConstraintError(nil) != nil {
		t.Fatal("mapConstraintError(nil) != nil")
	}
	plain := errors.New("plain")
	if got := mapConstraintError(plain); got != plain {
		t.Fatalf("mapConstraintError(plain) = %v, want same error", got)
	}

	st := openTestStore(t, nil)
	ctx := context.Background()
	if _, err := st.CreateLink(ctx, CreateParams{
		ShortAlias:  "dup",
		OriginalURL: "https://example.com",
	}); err != nil {
		t.Fatalf("CreateLink() error = %v", err)
	}
	_, err := st.conn().ExecContext(ctx,
		`INSERT INTO "links" ("short_alias", "original_url", "tags", "visit_count", "inserted_at", "updated_at") VALUES (?, ?, '', 0, ?, ?)`,
		"dup", "https://other.example", "2026-01-01T00:00:00", "2026-01-01T00:00:00",
	)
	if err == nil {
		t.Fatal("raw duplicate insert succeeded, want constraint error")
	}
	mapped := mapConstraintError(err)
	var validationErr *model.ValidationError
	if !errors.As(mapped, &validationErr) || mapped.Error() != "short_alias has already been taken" {
		t.Fatalf("mapped duplicate error = %v, want validation error", mapped)
	}
}

func TestTransactionAndMigrationGuards(t *testing.T) {
	t.Parallel()

	st := openTestStore(t, nil)
	ctx := context.Background()

	if err := st.WithTx(ctx, func(tx *Store) error {
		if err := tx.Migrate(ctx); err == nil || !strings.Contains(err.Error(), "inside a transaction") {
			t.Fatalf("Migrate inside transaction error = %v", err)
		}
		if err := tx.Close(); err != nil {
			t.Fatalf("Close inside transaction error = %v", err)
		}
		return tx.WithTx(ctx, func(*Store) error { return nil })
	}); err == nil || !strings.Contains(err.Error(), "nested transactions") {
		t.Fatalf("nested WithTx error = %v", err)
	}

	// Migrate failure path: a non-directory file blocks directory creation.
	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, []byte("not a directory"), 0o644); err != nil {
		t.Fatalf("write blocker: %v", err)
	}
	if _, err := Open(filepath.Join(blocker, "db.sqlite3")); err == nil || !strings.Contains(err.Error(), "create database directory") {
		t.Fatalf("Open under file error = %v", err)
	}
}
