// Package config holds runtime configuration and .env loading.
//
// The default database path is ~/.config/bmark-tui/database.sqlite3 on every
// OS, separate from the Elixir bmark installation. Existing databases can still
// be opened explicitly with --db or BMARK_TUI_DB_PATH.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// DefaultRelativeDBPath is relative to the user's home directory on all
// platforms.
const DefaultRelativeDBPath = ".config/bmark-tui/database.sqlite3"

// Config is the runtime configuration shared by CLI and TUI.
type Config struct {
	DBPath         string
	TursoURL       string
	TursoAuthToken string
	SyncPassphrase string
	BackupDir      string
	HomeDir        string
	Now            func() time.Time
}

// Default builds a Config using the current user's home directory and default
// paths. No environment variables are consulted here; use Load for that.
func Default() (Config, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Config{}, fmt.Errorf("resolve home directory: %w", err)
	}

	return Config{
		DBPath:    defaultDBPath(home),
		BackupDir: "backups",
		HomeDir:   home,
		Now:       time.Now,
	}, nil
}

// Load builds the default config and applies supported environment overrides.
// BMARK_TUI_DB_PATH overrides the database path when non-empty.
func Load() (Config, error) {
	cfg, err := Default()
	if err != nil {
		return Config{}, err
	}

	if override := strings.TrimSpace(os.Getenv("BMARK_TUI_DB_PATH")); override != "" {
		cfg.DBPath = override
	}

	return cfg, nil
}

// NowTime returns the current time from the injectable clock, falling back to
// time.Now when Now is nil.
func (c Config) NowTime() time.Time {
	if c.Now != nil {
		return c.Now()
	}

	return time.Now()
}

func defaultDBPath(home string) string {
	return filepath.Join(home, filepath.FromSlash(DefaultRelativeDBPath))
}
