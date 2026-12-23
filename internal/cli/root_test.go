package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/fazaimron27/bmark-tui/internal/version"
)

func TestExecuteVersion(t *testing.T) {
	var stdout, stderr bytes.Buffer
	deps := Deps{
		Stdin:  strings.NewReader(""),
		Stdout: &stdout,
		Stderr: &stderr,
	}

	code := Execute(context.Background(), []string{"--version"}, deps)
	if code != 0 {
		t.Fatalf("Execute() = %d, want 0 (stderr=%q)", code, stderr.String())
	}
	want := version.String() + "\n"
	if stdout.String() != want {
		t.Fatalf("stdout = %q, want %q", stdout.String(), want)
	}
	if stderr.Len() != 0 {
		t.Fatalf("stderr = %q, want empty", stderr.String())
	}
}

func TestExecuteNoArgsPrintsHelp(t *testing.T) {
	var stdout, stderr bytes.Buffer
	deps := Deps{
		Stdin:  strings.NewReader(""),
		Stdout: &stdout,
		Stderr: &stderr,
	}

	code := Execute(context.Background(), nil, deps)
	if code != 0 {
		t.Fatalf("Execute() = %d, want 0 (stderr=%q)", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "bmark - local bookmark manager") {
		t.Fatalf("stdout = %q, want bmark help", stdout.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("stderr = %q, want empty", stderr.String())
	}
}

func TestExecuteHelpCommand(t *testing.T) {
	var stdout, stderr bytes.Buffer
	deps := Deps{
		Stdin:  strings.NewReader(""),
		Stdout: &stdout,
		Stderr: &stderr,
	}

	code := Execute(context.Background(), []string{"help"}, deps)
	if code != 0 {
		t.Fatalf("Execute() = %d, want 0 (stderr=%q)", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "bmark - local bookmark manager") {
		t.Fatalf("stdout = %q, want bmark help", stdout.String())
	}
}

func TestExecuteUnknownCommandReturnsOne(t *testing.T) {
	var stdout, stderr bytes.Buffer
	deps := Deps{
		Stdin:  strings.NewReader(""),
		Stdout: &stdout,
		Stderr: &stderr,
	}

	code := Execute(context.Background(), []string{"definitely-not-a-command"}, deps)
	if code != 1 {
		t.Fatalf("Execute() = %d, want 1", code)
	}
	if stderr.Len() == 0 {
		t.Fatal("stderr is empty, want error message")
	}
}

func TestNewRootCommandConventions(t *testing.T) {
	var stdout, stderr bytes.Buffer
	root := NewRootCommand(Deps{
		Stdin:  strings.NewReader(""),
		Stdout: &stdout,
		Stderr: &stderr,
	})

	if !root.SilenceErrors {
		t.Fatal("SilenceErrors = false, want true")
	}
	if !root.SilenceUsage {
		t.Fatal("SilenceUsage = false, want true")
	}
	if !root.CompletionOptions.DisableDefaultCmd {
		t.Fatal("DisableDefaultCmd = false, want true")
	}
	if root.Use != "bmark" {
		t.Fatalf("Use = %q, want bmark", root.Use)
	}
}
