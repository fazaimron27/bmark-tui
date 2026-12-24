package config

import (
	"os"
	"path/filepath"
	"testing"
)

func unsetEnv(t *testing.T, key string) {
	t.Helper()

	old, existed := os.LookupEnv(key)
	if err := os.Unsetenv(key); err != nil {
		t.Fatalf("os.Unsetenv(%q) error = %v", key, err)
	}
	t.Cleanup(func() {
		if existed {
			_ = os.Setenv(key, old)
			return
		}
		_ = os.Unsetenv(key)
	})
}

func writeEnvFile(t *testing.T, name, content string) {
	t.Helper()

	if err := os.WriteFile(filepath.Join(".", name), []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

func TestLoadEnvLoadsDotEnv(t *testing.T) {
	const key = "BMARK_TUI_TEST_LOAD_FROM_DOTENV"
	t.Chdir(t.TempDir())
	unsetEnv(t, key)
	writeEnvFile(t, ".env", key+"=from-dotenv\n")

	if err := LoadEnv(); err != nil {
		t.Fatalf("LoadEnv() error = %v", err)
	}
	if got := os.Getenv(key); got != "from-dotenv" {
		t.Fatalf("env %s = %q, want %q", key, got, "from-dotenv")
	}
}

func TestLoadEnvDoesNotOverrideProcessEnv(t *testing.T) {
	const key = "BMARK_TUI_TEST_DOES_NOT_OVERRIDE"
	t.Chdir(t.TempDir())
	unsetEnv(t, key)
	t.Setenv(key, "from-process")
	writeEnvFile(t, ".env", key+"=from-dotenv\n")

	if err := LoadEnv(); err != nil {
		t.Fatalf("LoadEnv() error = %v", err)
	}
	if got := os.Getenv(key); got != "from-process" {
		t.Fatalf("env %s = %q, want process value", key, got)
	}
}

func TestLoadEnvLocalOverridesDotEnv(t *testing.T) {
	const key = "BMARK_TUI_TEST_LOCAL_OVERRIDES"
	t.Chdir(t.TempDir())
	unsetEnv(t, key)
	writeEnvFile(t, ".env", key+"=from-dotenv\n")
	writeEnvFile(t, ".env.local", key+"=from-local\n")

	if err := LoadEnv(); err != nil {
		t.Fatalf("LoadEnv() error = %v", err)
	}
	if got := os.Getenv(key); got != "from-local" {
		t.Fatalf("env %s = %q, want %q", key, got, "from-local")
	}
}

func TestLoadEnvMissingFilesAreNoop(t *testing.T) {
	const key = "BMARK_TUI_TEST_MISSING_FILES"
	t.Chdir(t.TempDir())
	unsetEnv(t, key)

	if err := LoadEnv(); err != nil {
		t.Fatalf("LoadEnv() error = %v", err)
	}
	if _, ok := os.LookupEnv(key); ok {
		t.Fatalf("env %s unexpectedly set", key)
	}
}

func TestLoadEnvProcessEnvWinsOverBothFiles(t *testing.T) {
	const key = "BMARK_TUI_TEST_PROCESS_WINS"
	t.Chdir(t.TempDir())
	unsetEnv(t, key)
	t.Setenv(key, "from-process")
	writeEnvFile(t, ".env", key+"=from-dotenv\n")
	writeEnvFile(t, ".env.local", key+"=from-local\n")

	if err := LoadEnv(); err != nil {
		t.Fatalf("LoadEnv() error = %v", err)
	}
	if got := os.Getenv(key); got != "from-process" {
		t.Fatalf("env %s = %q, want process value", key, got)
	}
}

func TestLoadEnvMalformedFileReturnsError(t *testing.T) {
	t.Chdir(t.TempDir())
	writeEnvFile(t, ".env", "BROKEN=\"unterminated\n")

	if err := LoadEnv(); err == nil {
		t.Fatal("LoadEnv() error = nil, want parse error")
	}
}

func TestLoadEnvCustomFilesUseLaterPrecedence(t *testing.T) {
	const key = "BMARK_TUI_TEST_CUSTOM_ORDER"
	t.Chdir(t.TempDir())
	unsetEnv(t, key)
	writeEnvFile(t, "first.env", key+"=first\n")
	writeEnvFile(t, "second.env", key+"=second\n")

	if err := LoadEnv("first.env", "second.env"); err != nil {
		t.Fatalf("LoadEnv() error = %v", err)
	}
	if got := os.Getenv(key); got != "second" {
		t.Fatalf("env %s = %q, want %q", key, got, "second")
	}
}

func TestLoadEnvIgnoresMissingFileAndLoadsExistingOne(t *testing.T) {
	const key = "BMARK_TUI_TEST_PARTIAL_MISSING"
	t.Chdir(t.TempDir())
	unsetEnv(t, key)
	writeEnvFile(t, "present.env", key+"=present\n")

	if err := LoadEnv("missing.env", "present.env"); err != nil {
		t.Fatalf("LoadEnv() error = %v", err)
	}
	if got := os.Getenv(key); got != "present" {
		t.Fatalf("env %s = %q, want %q", key, got, "present")
	}
}
