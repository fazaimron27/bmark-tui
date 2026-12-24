package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	// Register the pure-Go SQLite database/sql driver.
	sqlite "modernc.org/sqlite"

	"github.com/fazaimron27/bmark-tui/internal/errs"
)

// Store wraps the local SQLite database. Methods operate on either the base
// connection or an active transaction wrapper created by WithTx.
type Store struct {
	db  *sql.DB
	tx  *sql.Tx
	now func() time.Time
}

// Option configures Open.
type Option func(*Store)

// WithNow injects a clock for deterministic timestamps. Nil is ignored.
func WithNow(now func() time.Time) Option {
	return func(s *Store) {
		if now != nil {
			s.now = now
		}
	}
}

// Open opens (creating if needed) the SQLite database at path and applies any
// pending migrations. Parent directories are created automatically.
func Open(path string, opts ...Option) (*Store, error) {
	if path == "" {
		return nil, fmt.Errorf("store: empty database path")
	}

	if dir := filepath.Dir(path); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("create database directory: %w", err)
		}
	}

	s := &Store{now: time.Now}
	for _, opt := range opts {
		opt(s)
	}

	db, err := sql.Open("sqlite", dsnForPath(path))
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	s.db = db

	// Serialize writes on a single connection so connection-scoped PRAGMAs and
	// transactions stay predictable (SQLITE_BUSY avoidance).
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	ctx := context.Background()
	if err := retryBusy(ctx, func() error {
		return db.PingContext(ctx)
	}); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping sqlite: %w", err)
	}
	// Restrict the database before migrations create WAL/SHM sidecars so
	// SQLite inherits the 0600 mode for files it creates later.
	if err := restrictDatabasePermissions(path); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := retryBusy(ctx, func() error {
		return ensureWAL(ctx, db)
	}); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := s.Migrate(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := restrictDatabasePermissions(path); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// ensureWAL switches a newly created or legacy rollback-journal database to
// WAL mode. WAL is persistent, so this only executes a mode change when needed;
// concurrent openers can still race while switching, which retryBusy handles.
func ensureWAL(ctx context.Context, db *sql.DB) error {
	var mode string
	if err := db.QueryRowContext(ctx, `PRAGMA journal_mode`).Scan(&mode); err != nil {
		return fmt.Errorf("read journal mode: %w", err)
	}
	if strings.EqualFold(mode, "wal") {
		return nil
	}
	if _, err := db.ExecContext(ctx, `PRAGMA journal_mode=WAL`); err != nil {
		return fmt.Errorf("enable WAL: %w", err)
	}
	return nil
}

// retryBusy retries SQLITE_BUSY failures with bounded exponential backoff.
// SQLite does not always invoke the busy handler for journal_mode transitions,
// so concurrent Open calls can briefly see SQLITE_BUSY even with busy_timeout.
func retryBusy(ctx context.Context, fn func() error) error {
	const (
		maxAttempts = 40
		maxDelay    = 200 * time.Millisecond
	)
	delay := 10 * time.Millisecond
	for attempt := 0; ; attempt++ {
		err := fn()
		if err == nil || !isSQLiteBusy(err) || attempt == maxAttempts-1 {
			return err
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
		if delay < maxDelay {
			delay *= 2
			if delay > maxDelay {
				delay = maxDelay
			}
		}
	}
}

func isSQLiteBusy(err error) bool {
	var sqliteErr *sqlite.Error
	return errors.As(err, &sqliteErr) && sqliteErr.Code() == 5 // SQLITE_BUSY
}

func restrictDatabasePermissions(path string) error {
	if err := os.Chmod(path, 0o600); err != nil {
		return fmt.Errorf("restrict database permissions: %w", err)
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		sidecar := path + suffix
		if err := os.Chmod(sidecar, 0o600); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("restrict database permissions: %w", err)
		}
	}
	return nil
}

func dsnForPath(path string) string {
	escaped := strings.NewReplacer(
		"%", "%25",
		"?", "%3F",
		"#", "%23",
		" ", "%20",
	).Replace(filepath.ToSlash(path))
	// _txlock=immediate makes BeginTx acquire the write lock up front. This
	// serializes concurrent migrators so the re-check inside each migration
	// transaction observes committed work instead of racing on DDL.
	return "file:" + escaped + "?_txlock=immediate&_pragma=busy_timeout(5000)"
}

// Close closes the underlying database connection.
func (s *Store) Close() error {
	if s == nil || s.db == nil || s.tx != nil {
		return nil
	}
	return s.db.Close()
}

// Now returns the store's current clock value in UTC truncated to seconds.
func (s *Store) Now() time.Time {
	return s.now().UTC().Truncate(time.Second)
}

type dbtx interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func (s *Store) conn() dbtx {
	if s.tx != nil {
		return s.tx
	}
	return s.db
}

// WithTx runs fn inside a database transaction. Any error from fn rolls back
// the transaction and is returned; a nil error commits.
func (s *Store) WithTx(ctx context.Context, fn func(tx *Store) error) error {
	if s.tx != nil {
		return fmt.Errorf("store: nested transactions are not supported")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	txStore := &Store{db: s.db, tx: tx, now: s.now}
	if err := fn(txStore); err != nil {
		if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			return errors.Join(err, fmt.Errorf("rollback transaction: %w", rollbackErr))
		}
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}
	committed = true
	return nil
}

// IsNotFound reports whether err represents a missing row.
func IsNotFound(err error) bool {
	return errors.Is(err, errs.ErrNotFound)
}
