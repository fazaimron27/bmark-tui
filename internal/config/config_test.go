package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDefaultDBPath(t *testing.T) {
	t.Parallel()

	got := defaultDBPath("/home/example")
	want := filepath.Join("/home/example", ".config", "bmark-tui", "database.sqlite3")
	if got != want {
		t.Fatalf("defaultDBPath() = %q, want %q", got, want)
	}
}

func TestLoadUsesDefaultDBPathWhenOverrideBlank(t *testing.T) {
	t.Setenv("BMARK_TUI_DB_PATH", "   ")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatalf("UserHomeDir() error = %v", err)
	}
	want := filepath.Join(home, ".config", "bmark-tui", "database.sqlite3")
	if cfg.DBPath != want {
		t.Fatalf("Load().DBPath = %q, want %q", cfg.DBPath, want)
	}
}

func TestLoadAppliesDBPathOverride(t *testing.T) {
	t.Setenv("BMARK_TUI_DB_PATH", "  /tmp/bmark-tui-test.sqlite3  ")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if cfg.DBPath != "/tmp/bmark-tui-test.sqlite3" {
		t.Fatalf("Load().DBPath = %q, want trimmed override", cfg.DBPath)
	}
}

func TestLoadIgnoresLegacyDBPathEnv(t *testing.T) {
	t.Setenv("BMARK_TUI_DB_PATH", "")
	t.Setenv("BMARK_DB_PATH", "/tmp/legacy-bmark.sqlite3")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatalf("UserHomeDir() error = %v", err)
	}
	want := filepath.Join(home, ".config", "bmark-tui", "database.sqlite3")
	if cfg.DBPath != want {
		t.Fatalf("Load().DBPath = %q, want %q (legacy env must be ignored)", cfg.DBPath, want)
	}
}

func TestDefaultHasBackupDirAndClock(t *testing.T) {
	t.Parallel()

	cfg, err := Default()
	if err != nil {
		t.Fatalf("Default() error = %v", err)
	}
	if cfg.BackupDir != "backups" {
		t.Fatalf("Default().BackupDir = %q, want %q", cfg.BackupDir, "backups")
	}
	if cfg.HomeDir == "" {
		t.Fatal("Default().HomeDir is empty")
	}
	if cfg.Now == nil {
		t.Fatal("Default().Now is nil")
	}
}

func TestNowTimeUsesInjectedClock(t *testing.T) {
	t.Parallel()

	fixed := time.Date(2026, 12, 24, 10, 11, 12, 0, time.UTC)
	cfg := Config{Now: func() time.Time { return fixed }}
	if got := cfg.NowTime(); !got.Equal(fixed) {
		t.Fatalf("NowTime() = %v, want %v", got, fixed)
	}
}

func TestNowTimeFallsBackToTimeNow(t *testing.T) {
	t.Parallel()

	before := time.Now()
	got := (Config{}).NowTime()
	after := time.Now()
	if got.Before(before) || got.After(after) {
		t.Fatalf("NowTime() = %v, want between %v and %v", got, before, after)
	}
}
