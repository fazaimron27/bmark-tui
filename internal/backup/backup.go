package backup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fazaimron27/bmark-tui/internal/store"
)

// DefaultBackupDir is the default directory for timestamped backups.
const DefaultBackupDir = "backups"

// BuildBackupFilePath returns dir/bmark-tui-backup-YYYYMMDD-HHMMSS.json using
// UTC time truncated to seconds. If that filename already exists, a numeric
// suffix (-2, -3, ...) is inserted before .json so backups taken within the
// same second never overwrite each other.
func BuildBackupFilePath(dir string, now time.Time) string {
	for n := 1; ; n++ {
		candidate := backupFilePathFor(dir, now, n)
		if _, err := os.Stat(candidate); err != nil {
			return candidate
		}
	}
}

func backupFilePathFor(dir string, now time.Time, n int) string {
	timestamp := now.UTC().Format("20060102-150405")
	base := filepath.Join(dir, "bmark-tui-backup-"+timestamp)
	if n <= 1 {
		return base + ".json"
	}
	return base + "-" + itoa(n) + ".json"
}

// CreateBackup exports all live links to a new timestamped backup file in dir.
// Unlike ExportToFile, it never overwrites an existing file: each candidate is
// created with O_EXCL and collisions advance to the next numeric suffix. It
// returns the exported link count and the path actually created.
func CreateBackup(ctx context.Context, st *store.Store, dir string, now time.Time) (int, string, error) {
	if err := ctx.Err(); err != nil {
		return 0, "", err
	}
	if strings.TrimSpace(dir) == "" {
		dir = DefaultBackupDir
	}

	payload, count, err := buildExportPayload(ctx, st)
	if err != nil {
		return 0, "", err
	}

	if err := os.MkdirAll(dir, 0o700); err != nil {
		return 0, "", err
	}
	if err := restrictBackupDirectory(dir); err != nil {
		return 0, "", err
	}

	for n := 1; ; n++ {
		if err := ctx.Err(); err != nil {
			return 0, "", err
		}
		candidate := backupFilePathFor(dir, now, n)
		file, err := os.OpenFile(candidate, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			if errors.Is(err, os.ErrExist) {
				continue
			}
			return 0, "", err
		}

		writeErr := writeExportJSON(file, payload)
		if writeErr == nil {
			writeErr = file.Sync()
		}
		if writeErr == nil {
			writeErr = file.Chmod(0o600)
		}
		if closeErr := file.Close(); writeErr == nil {
			writeErr = closeErr
		}
		if writeErr == nil {
			writeErr = ctx.Err()
		}
		if writeErr != nil {
			_ = os.Remove(candidate)
			return 0, "", writeErr
		}
		return count, candidate, nil
	}
}

func restrictBackupDirectory(dir string) error {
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
		return err
	}
	return nil
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var digits [20]byte
	i := len(digits)
	for n > 0 {
		i--
		digits[i] = byte('0' + n%10)
		n /= 10
	}
	return string(digits[i:])
}
