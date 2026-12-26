package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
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
		if err := restrictDirectoryPermissions(dir); err != nil {
			return nil, err
		}
	}
	if err := prepareDatabasePermissions(path); err != nil {
		return nil, err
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

func prepareDatabasePermissions(path string) error {
	// Create the database file with owner-only permissions before SQLite opens
	// it so a new database is never briefly readable by other users.
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return fmt.Errorf("prepare database file: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("prepare database file: %w", err)
	}
	return restrictDatabasePermissions(path)
}

func restrictDirectoryPermissions(dir string) error {
	cleaned := filepath.Clean(dir)
	if cleaned == "." || cleaned == string(filepath.Separator) {
		return nil
	}
	if home, err := os.UserHomeDir(); err == nil && cleaned == filepath.Clean(home) {
		return nil
	}
	if temp := os.TempDir(); temp != "" && cleaned == filepath.Clean(temp) {
		return nil
	}
	if info, err := os.Lstat(cleaned); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return nil
	}
	if err := os.Chmod(cleaned, 0o700); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("restrict database directory permissions: %w", err)
	}
	return nil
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

// ListAliasesReadOnly returns live short aliases from an existing database
// without creating, migrating, or modifying the database, its sidecars, or
// its directory. It is used by shell completion so completing aliases has no
// database side effects. A missing database or table yields no aliases.
func ListAliasesReadOnly(ctx context.Context, path string) ([]string, error) {
	if strings.TrimSpace(path) == "" {
		return nil, nil
	}
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	if info.IsDir() {
		return nil, nil
	}

	dsn := readOnlyImmutableDSNForPath(path)
	if completionNeedsSnapshot(path) {
		// Reading a WAL or hot-journal database requires SQLite to create or
		// update sidecars. Query a private copy in the temp directory instead
		// so the live database directory stays untouched.
		dir, err := os.MkdirTemp("", "bmark-tui-completion-*")
		if err != nil {
			return nil, err
		}
		defer func() { _ = os.RemoveAll(dir) }()

		copyPath := filepath.Join(dir, "database.sqlite3")
		if err := copyCompletionFile(path, copyPath); err != nil {
			return nil, err
		}
		for _, suffix := range []string{"-wal", "-journal"} {
			src := path + suffix
			sidecarInfo, statErr := os.Stat(src)
			if statErr != nil || !sidecarInfo.Mode().IsRegular() || sidecarInfo.Size() == 0 {
				continue
			}
			if err := copyCompletionFile(src, copyPath+suffix); err != nil {
				return nil, err
			}
		}
		dsn = writableSnapshotDSNForPath(copyPath)
	}

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	rows, err := db.QueryContext(ctx, `PRAGMA table_info(links)`)
	if err != nil {
		return nil, err
	}
	columns := make(map[string]bool)
	for rows.Next() {
		var (
			cid     int
			name    string
			typ     string
			notnull int
			dflt    any
			pk      int
		)
		if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
			_ = rows.Close()
			return nil, err
		}
		columns[name] = true
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if !columns["short_alias"] {
		return nil, nil
	}
	query := `SELECT DISTINCT short_alias FROM links`
	if columns["deleted_at"] {
		query += ` WHERE deleted_at IS NULL`
	}
	query += ` ORDER BY short_alias ASC`

	aliasRows, err := db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer func() { _ = aliasRows.Close() }()
	var aliases []string
	for aliasRows.Next() {
		var alias string
		if err := aliasRows.Scan(&alias); err != nil {
			return nil, err
		}
		aliases = append(aliases, alias)
	}
	if err := aliasRows.Err(); err != nil {
		return nil, err
	}
	return aliases, nil
}

func completionNeedsSnapshot(path string) bool {
	for _, suffix := range []string{"-wal", "-journal"} {
		info, err := os.Stat(path + suffix)
		if err == nil && info.Mode().IsRegular() && info.Size() > 0 {
			return true
		}
	}
	return false
}

func copyCompletionFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()

	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func sqliteURIPath(path string) string {
	escaped := strings.NewReplacer(
		"%", "%25",
		"?", "%3F",
		"#", "%23",
		" ", "%20",
	).Replace(filepath.ToSlash(path))
	return "file:" + escaped
}

func readOnlyImmutableDSNForPath(path string) string {
	// immutable=1 prevents SQLite from creating WAL/SHM sidecars or taking
	// locks. Only used when there is no uncheckpointed WAL/journal to read.
	return sqliteURIPath(path) + "?mode=ro&immutable=1"
}

func writableSnapshotDSNForPath(path string) string {
	// The snapshot lives in a private temp directory, so SQLite may replay
	// WAL/rollback-journal state there without touching the live database.
	return sqliteURIPath(path) + "?_pragma=busy_timeout(2000)"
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

// withinTx runs fn in the current transaction when s is already a transaction
// wrapper, or starts a new transaction otherwise.
func (s *Store) withinTx(ctx context.Context, fn func(tx *Store) error) error {
	if s.tx != nil {
		return fn(s)
	}
	return s.WithTx(ctx, fn)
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
