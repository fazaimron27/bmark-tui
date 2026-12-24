package backup

import (
	"path/filepath"
	"time"
)

// DefaultBackupDir is the default directory for timestamped backups.
const DefaultBackupDir = "backups"

// BuildBackupFilePath returns dir/bmark-tui-backup-YYYYMMDD-HHMMSS.json using UTC
// time truncated to seconds.
func BuildBackupFilePath(dir string, now time.Time) string {
	timestamp := now.UTC().Format("20060102-150405")
	return filepath.Join(dir, "bmark-tui-backup-"+timestamp+".json")
}
