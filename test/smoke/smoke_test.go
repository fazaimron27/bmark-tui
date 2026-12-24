//go:build smoke

// Package smoke builds the bmark-tui binary and exercises its public CLI surface
// against a temporary database. It is excluded from normal `go test ./...`
// runs and is invoked with `go test -tags=smoke ./test/smoke` (also in CI on
// each native OS).
package smoke

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestBinarySmoke(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}

	bin := filepath.Join(t.TempDir(), "bmark-tui")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}

	build := exec.Command("go", "build", "-trimpath", "-o", bin, "./cmd/bmark-tui")
	build.Dir = root
	build.Env = append(filteredEnv(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build binary: %v\n%s", err, out)
	}

	work := t.TempDir()
	dbPath := filepath.Join(work, "data", "bmark-tui.sqlite3")
	exportPath := filepath.Join(work, "export.json")
	backupDir := filepath.Join(work, "backups")

	run := func(args ...string) (string, string, int) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		cmd := exec.CommandContext(ctx, bin, args...)
		cmd.Dir = work
		cmd.Env = filteredEnv()
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		err := cmd.Run()
		if err == nil {
			return stdout.String(), stderr.String(), 0
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return stdout.String(), stderr.String(), exitErr.ExitCode()
		}
		t.Fatalf("run %v: %v", args, err)
		return "", "", -1
	}

	mustRun := func(wantCode int, args ...string) (string, string) {
		t.Helper()
		stdout, stderr, code := run(args...)
		if code != wantCode {
			t.Fatalf("bmark-tui %v exit = %d, want %d\nstdout:\n%s\nstderr:\n%s",
				args, code, wantCode, stdout, stderr)
		}
		return stdout, stderr
	}

	mustContain := func(label, haystack string, needles ...string) {
		t.Helper()
		for _, needle := range needles {
			if !strings.Contains(haystack, needle) {
				t.Errorf("%s missing %q:\n%s", label, needle, haystack)
			}
		}
	}

	t.Run("version, help, completion, and non-TTY guards", func(t *testing.T) {
		stdout, _ := mustRun(0, "--version")
		mustContain("version", stdout, "bmark-tui ", "(commit ")

		stdout, _ = mustRun(0, "help")
		mustContain("help", stdout, "bmark-tui - local bookmark manager", "bmark-tui tui")

		stdout, _ = mustRun(0, "completion", "fish")
		mustContain("completion", stdout, "complete -c bmark-tui", "__fish_bmark_tui_aliases")

		stdout, _ = mustRun(0, "--db", dbPath, "help")
		if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
			t.Fatalf("help created database at %s (err=%v)", dbPath, err)
		}

		stdout, _ = mustRun(1, "--db", dbPath)
		mustContain("no-arg non-TTY", stdout, "bmark-tui - local bookmark manager")
		if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
			t.Fatalf("bare non-TTY created database at %s (err=%v)", dbPath, err)
		}

		stdout, _ = mustRun(1, "--db", dbPath, "tui")
		mustContain("tui non-TTY", stdout, "bmark-tui tui requires an interactive terminal")
		if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
			t.Fatalf("non-TTY tui created database at %s (err=%v)", dbPath, err)
		}

		stdout, _ = mustRun(1, "bogus-command")
		mustContain("unknown command", stdout, "bmark-tui - local bookmark manager")
	})

	t.Run("crud, filters, JSON, export, backup, import, delete", func(t *testing.T) {
		stdout, _ := mustRun(0, "--db", dbPath, "add", "smoke", "https://example.com", "--tags", "dev,test")
		mustContain("add smoke", stdout, "Saved smoke -> https://example.com")

		stdout, _ = mustRun(0, "--db", dbPath, "add", "other", "https://other.example", "--tags", "dev")
		mustContain("add other", stdout, "Saved other -> https://other.example")

		stdout, _ = mustRun(0, "--db", dbPath, "get", "smoke")
		if stdout != "https://example.com\n" {
			t.Fatalf("get smoke = %q", stdout)
		}

		stdout, _ = mustRun(0, "--db", dbPath, "get", "smoke", "--json")
		var link struct {
			ShortAlias  string   `json:"short_alias"`
			OriginalURL string   `json:"original_url"`
			Tags        []string `json:"tags"`
			VisitCount  int      `json:"visit_count"`
			InsertedAt  string   `json:"inserted_at"`
			UpdatedAt   string   `json:"updated_at"`
		}
		if err := json.Unmarshal([]byte(stdout), &link); err != nil {
			t.Fatalf("parse get --json: %v\n%s", err, stdout)
		}
		if link.ShortAlias != "smoke" || link.OriginalURL != "https://example.com" ||
			len(link.Tags) != 2 || link.Tags[0] != "dev" || link.Tags[1] != "test" ||
			link.VisitCount != 0 || link.InsertedAt == "" || link.UpdatedAt == "" {
			t.Fatalf("unexpected get --json payload: %+v", link)
		}

		stdout, _ = mustRun(0, "--db", dbPath, "list", "--json")
		var links []map[string]any
		if err := json.Unmarshal([]byte(stdout), &links); err != nil {
			t.Fatalf("parse list --json: %v\n%s", err, stdout)
		}
		if len(links) != 2 {
			t.Fatalf("list --json length = %d, want 2", len(links))
		}

		stdout, _ = mustRun(0, "--db", dbPath, "list", "--prefix", "sm", "--json")
		links = nil
		if err := json.Unmarshal([]byte(stdout), &links); err != nil {
			t.Fatalf("parse filtered list --json: %v\n%s", err, stdout)
		}
		if len(links) != 1 || links[0]["short_alias"] != "smoke" {
			t.Fatalf("filtered list = %+v", links)
		}

		stdout, _ = mustRun(0, "--db", dbPath, "list", "--tag", "test", "--json")
		links = nil
		if err := json.Unmarshal([]byte(stdout), &links); err != nil {
			t.Fatalf("parse tag list --json: %v\n%s", err, stdout)
		}
		if len(links) != 1 || links[0]["short_alias"] != "smoke" {
			t.Fatalf("tag list = %+v", links)
		}

		stdout, _ = mustRun(0, "--db", dbPath, "tags", "--json")
		var tags []map[string]any
		if err := json.Unmarshal([]byte(stdout), &tags); err != nil {
			t.Fatalf("parse tags --json: %v\n%s", err, stdout)
		}
		if len(tags) != 2 {
			t.Fatalf("tags --json = %+v", tags)
		}

		stdout, _ = mustRun(0, "--db", dbPath, "edit", "smoke", "--url", "https://example.com/v2", "--tags", "dev,test,go")
		mustContain("edit", stdout, "Updated smoke -> smoke (https://example.com/v2)")

		stdout, _ = mustRun(0, "--db", dbPath, "export", exportPath)
		mustContain("export", stdout, "Exported 2 links to "+exportPath)
		exported, err := os.ReadFile(exportPath)
		if err != nil {
			t.Fatalf("read export: %v", err)
		}
		var payload struct {
			FormatVersion int `json:"format_version"`
			Links         []struct {
				ShortAlias  string `json:"short_alias"`
				OriginalURL string `json:"original_url"`
				Tags        string `json:"tags"`
			} `json:"links"`
		}
		if err := json.Unmarshal(exported, &payload); err != nil {
			t.Fatalf("parse export: %v\n%s", err, exported)
		}
		if payload.FormatVersion != 1 || len(payload.Links) != 2 {
			t.Fatalf("export payload = %+v", payload)
		}
		foundSmoke := false
		for _, row := range payload.Links {
			if row.ShortAlias == "smoke" {
				foundSmoke = true
				if row.Tags != "dev,test,go" {
					t.Errorf("exported smoke tags = %q, want dev,test,go", row.Tags)
				}
			}
		}
		if !foundSmoke {
			t.Fatalf("export missing smoke: %+v", payload.Links)
		}

		stdout, _ = mustRun(0, "--db", dbPath, "backup", "--dir", backupDir)
		mustContain("backup", stdout, "Backup saved (2 links): "+backupDir)
		backups, err := filepath.Glob(filepath.Join(backupDir, "bmark-tui-backup-*.json"))
		if err != nil || len(backups) != 1 {
			t.Fatalf("backup files = %v (err=%v), want 1", backups, err)
		}

		stdout, _ = mustRun(0, "--db", dbPath, "import", exportPath, "--dry-run")
		mustContain("import dry-run", stdout,
			"Dry run import completed: created=0, updated=0, skipped=2, failed=0")

		stdout, _ = mustRun(0, "--db", dbPath, "rm", "smoke")
		mustContain("soft delete", stdout, "Removed alias: smoke", "Restore with: bmark-tui add")

		stdout, _ = mustRun(1, "--db", dbPath, "get", "smoke")
		mustContain("deleted get", stdout, "No link found for alias: smoke")

		stdout, _ = mustRun(0, "--db", dbPath, "import", exportPath)
		mustContain("import resurrect", stdout,
			"Import completed: created=1, updated=0, skipped=1, failed=0")

		stdout, _ = mustRun(0, "--db", dbPath, "rm", "--force", "smoke")
		mustContain("force delete", stdout, "Force-removed alias: smoke")

		stdout, _ = mustRun(0, "--db", dbPath, "list", "--json")
		links = nil
		if err := json.Unmarshal([]byte(stdout), &links); err != nil {
			t.Fatalf("parse final list --json: %v\n%s", err, stdout)
		}
		if len(links) != 1 || links[0]["short_alias"] != "other" {
			t.Fatalf("final list = %+v", links)
		}
	})
}

func filteredEnv() []string {
	drop := map[string]bool{
		"BMARK_TUI_DB_PATH":  true,
		"TURSO_DATABASE_URL": true,
		"TURSO_AUTH_TOKEN":   true,
		"BMARK_TUI_SYNC_KEY": true,
		"NO_COLOR":           true,
		"FORCE_COLOR":        true,
		"CLICOLOR":           true,
		"CLICOLOR_FORCE":     true,
	}
	env := make([]string, 0, len(os.Environ()))
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if drop[key] {
			continue
		}
		env = append(env, entry)
	}
	return env
}
