package store

import (
	"context"
	"fmt"
)

type migration struct {
	version    int64
	name       string
	statements []string
}

var migrations = []migration{
	{
		version: 20260423000000,
		name:    "create_links",
		statements: []string{
			`CREATE TABLE "links" ("id" INTEGER PRIMARY KEY AUTOINCREMENT, "short_alias" TEXT NOT NULL, "original_url" TEXT NOT NULL, "tags" TEXT DEFAULT '' NOT NULL, "visit_count" INTEGER DEFAULT 0 NOT NULL, "inserted_at" TEXT NOT NULL, "updated_at" TEXT NOT NULL)`,
			`CREATE UNIQUE INDEX "links_short_alias_index" ON "links" ("short_alias")`,
		},
	},
	{
		version: 20260710000000,
		name:    "add_deleted_at_to_links",
		statements: []string{
			`ALTER TABLE "links" ADD COLUMN "deleted_at" TEXT`,
			`DROP INDEX "links_short_alias_index"`,
			`CREATE UNIQUE INDEX "links_short_alias_index" ON "links" ("short_alias") WHERE deleted_at IS NULL`,
		},
	},
}

// Migrate ensures the Ecto-compatible schema_migrations table exists and
// applies any missing migrations in ascending order. Each migration runs in its
// own transaction and is idempotent; existing data is never altered or removed.
func (s *Store) Migrate(ctx context.Context) error {
	if s.tx != nil {
		return fmt.Errorf("store: cannot migrate inside a transaction")
	}

	if _, err := s.db.ExecContext(
		ctx,
		`CREATE TABLE IF NOT EXISTS "schema_migrations" ("version" INTEGER PRIMARY KEY, "inserted_at" TEXT)`,
	); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	applied := make(map[int64]bool, len(migrations))
	rows, err := s.db.QueryContext(ctx, `SELECT version FROM "schema_migrations"`)
	if err != nil {
		return fmt.Errorf("read schema_migrations: %w", err)
	}
	for rows.Next() {
		var version int64
		if err := rows.Scan(&version); err != nil {
			_ = rows.Close()
			return fmt.Errorf("scan schema_migrations: %w", err)
		}
		applied[version] = true
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("iterate schema_migrations: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close schema_migrations rows: %w", err)
	}

	for _, m := range migrations {
		if applied[m.version] {
			continue
		}
		if err := s.applyMigration(ctx, m); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) applyMigration(ctx context.Context, m migration) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin migration %d (%s): %w", m.version, m.name, err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	var existing int
	if err := tx.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM "schema_migrations" WHERE version = ?`,
		m.version,
	).Scan(&existing); err != nil {
		return fmt.Errorf("check migration %d (%s): %w", m.version, m.name, err)
	}
	if existing > 0 {
		// Another process applied this migration after our initial read.
		// Roll back the empty transaction and treat the migration as done.
		return nil
	}

	for _, statement := range m.statements {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("migration %d (%s): %w", m.version, m.name, err)
		}
	}

	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO "schema_migrations" ("version", "inserted_at") VALUES (?, ?)`,
		m.version,
		FormatTime(s.Now()),
	); err != nil {
		return fmt.Errorf("record migration %d (%s): %w", m.version, m.name, err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit migration %d (%s): %w", m.version, m.name, err)
	}
	committed = true
	return nil
}
