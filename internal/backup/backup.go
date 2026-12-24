package backup

import (
	"os"
	"path/filepath"
	"time"
)

// DefaultBackupDir is the default directory for timestamped backups.
const DefaultBackupDir = "backups"

// BuildBackupFilePath returns dir/bmark-tui-backup-YYYYMMDD-HHMMSS.json using
// UTC time truncated to seconds. If that filename already exists, a numeric
// suffix (-2, -3, ...) is inserted before .json so backups taken within the
// same second never overwrite each other.
func BuildBackupFilePath(dir string, now time.Time) string {
	timestamp := now.UTC().Format("20060102-150405")
	base := filepath.Join(dir, "bmark-tui-backup-"+timestamp)
	candidate := base + ".json"
	if _, err := os.Stat(candidate); err != nil {
		return candidate
	}
	for n := 2; ; n++ {
		candidate = base + "-" + itoa(n) + ".json"
		if _, err := os.Stat(candidate); err != nil {
			return candidate
		}
	}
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
