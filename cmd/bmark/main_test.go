package main

import (
	"bytes"
	"os"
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
