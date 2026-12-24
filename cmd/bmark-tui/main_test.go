package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fazaimron27/bmark-tui/internal/version"
)

func TestRunVersion(t *testing.T) {
	t.Chdir(t.TempDir())

	var stdout, stderr bytes.Buffer
	code := run([]string{"--version"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("run() = %d, want 0 (stderr=%q)", code, stderr.String())
	}
	want := version.String() + "\n"
	if stdout.String() != want {
		t.Fatalf("stdout = %q, want %q", stdout.String(), want)
	}
}

func TestRunMalformedEnvFileReturnsOne(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile(".env", []byte("BROKEN=\"unterminated\n"), 0o600); err != nil {
		t.Fatalf("write .env: %v", err)
	}

	var stdout, stderr bytes.Buffer
	code := run([]string{"--version"}, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("run() = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "Failed to load environment") {
		t.Fatalf("stderr = %q, want environment error", stderr.String())
	}
}

func TestRunRespectsBMARKTUIDBPathAndOpensLazily(t *testing.T) {
	t.Chdir(t.TempDir())
	dbPath := filepath.Join(t.TempDir(), "nested", "bmark-tui.sqlite3")
	t.Setenv("BMARK_TUI_DB_PATH", dbPath)

	var stdout, stderr bytes.Buffer
	if code := run([]string{"help"}, &stdout, &stderr); code != 0 {
		t.Fatalf("run(help) = %d, stderr=%q", code, stderr.String())
	}
	if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
		t.Fatalf("help created database file: stat error = %v", err)
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"add", "gh", "https://github.com"}, &stdout, &stderr); code != 0 {
		t.Fatalf("run(add) = %d, stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	if stdout.String() != "Saved gh -> https://github.com\n" {
		t.Fatalf("add stdout = %q", stdout.String())
	}
	if _, err := os.Stat(dbPath); err != nil {
		t.Fatalf("add did not create database: %v", err)
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"get", "gh"}, &stdout, &stderr); code != 0 {
		t.Fatalf("run(get) = %d, stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	if stdout.String() != "https://github.com\n" {
		t.Fatalf("get stdout = %q", stdout.String())
	}
}
