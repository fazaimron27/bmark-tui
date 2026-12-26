package errtext

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/fazaimron27/bmark-tui/internal/backup"
	"github.com/fazaimron27/bmark-tui/internal/errs"
	"github.com/fazaimron27/bmark-tui/internal/model"
	"github.com/fazaimron27/bmark-tui/internal/purge"
	"github.com/fazaimron27/bmark-tui/internal/sync"
	"github.com/fazaimron27/bmark-tui/internal/turso"
	"github.com/fazaimron27/bmark-tui/internal/update"
)

func TestOperationError(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		operation string
		err       error
		want      string
	}{
		{
			name:      "not configured",
			operation: "sync",
			err:       errs.ErrNotConfigured,
			want:      turso.SetupMessage(),
		},
		{
			name:      "incomplete config",
			operation: "sync",
			err:       fmt.Errorf("wrap: %w", &turso.IncompleteConfigError{Missing: "TURSO_AUTH_TOKEN"}),
			want:      "Failed to sync: wrap: missing TURSO_AUTH_TOKEN; set both TURSO_DATABASE_URL and TURSO_AUTH_TOKEN",
		},
		{
			name:      "remote encrypted",
			operation: "sync",
			err:       errs.ErrRemoteEncrypted,
			want:      "The remote database is encrypted. Set BMARK_TUI_SYNC_KEY to your passphrase.",
		},
		{
			name:      "decryption failed",
			operation: "purge",
			err:       errs.ErrDecryptionFailed,
			want:      "Decryption failed — wrong BMARK_TUI_SYNC_KEY for this remote database.",
		},
		{
			name:      "http 401",
			operation: "sync",
			err:       &turso.HTTPError{Status: 401, Body: []byte(`{"error":"nope"}`)},
			want:      turso.AuthErrorMessage(),
		},
		{
			name:      "http 403",
			operation: "purge",
			err:       &turso.HTTPError{Status: 403},
			want:      turso.AuthErrorMessage(),
		},
		{
			name:      "http 500 json",
			operation: "sync",
			err:       &turso.HTTPError{Status: 500, Body: []byte(`{"error":"db down"}`)},
			want:      "Failed to sync: remote returned HTTP 500. db down",
		},
		{
			name:      "http 503 raw body",
			operation: "purge",
			err:       &turso.HTTPError{Status: 503, Body: []byte("unavailable")},
			want:      "Failed to purge: remote returned HTTP 503. unavailable",
		},
		{
			name:      "http 502 empty body",
			operation: "sync",
			err:       &turso.HTTPError{Status: 502},
			want:      "Failed to sync: remote returned HTTP 502. See the remote's response for details.",
		},
		{
			name:      "transport",
			operation: "sync",
			err:       &turso.TransportError{Err: errors.New("dial failed")},
			want:      "Failed to sync: could not reach the remote. Check TURSO_DATABASE_URL and your connection.",
		},
		{
			name:      "remote error",
			operation: "sync",
			err:       &turso.RemoteError{Message: "response body too large"},
			want:      "Failed to sync: response body too large",
		},
		{
			name:      "remote error wrapped in transport",
			operation: "sync",
			err:       &turso.TransportError{Err: &turso.RemoteError{Message: "response body too large"}},
			want:      "Failed to sync: response body too large",
		},
		{
			name:      "generic",
			operation: "purge",
			err:       errors.New("boom"),
			want:      "Failed to purge: boom",
		},
	}

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := OperationError(tt.operation, tt.err); got != tt.want {
				t.Fatalf("OperationError() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestResultSummaries(t *testing.T) {
	t.Parallel()

	if got, want := SyncResult(sync.Result{Pulled: 2, Pushed: 1, Unchanged: 3}), "Sync completed: pulled=2, pushed=1, unchanged=3"; got != want {
		t.Fatalf("SyncResult() = %q, want %q", got, want)
	}
	if got, want := SyncResult(sync.Result{Pulled: 2, DryRun: true}), "Dry run sync completed: pulled=2, pushed=0, unchanged=0"; got != want {
		t.Fatalf("SyncResult(dry) = %q, want %q", got, want)
	}
	if got, want := PurgeResult(purge.Result{Local: 2, Remote: 3, RemoteSynced: true}), "Purge completed: local=2, remote=3"; got != want {
		t.Fatalf("PurgeResult() = %q, want %q", got, want)
	}
	if got, want := PurgeResult(purge.Result{Local: 1, DryRun: true}), "Dry run purge completed: local=1, remote=skipped (not configured)"; got != want {
		t.Fatalf("PurgeResult(local dry) = %q, want %q", got, want)
	}
	if got, want := ImportSummary(true, backup.ImportResult{Created: 1, Updated: 2, Skipped: 3, Failed: 4}), "Dry run import completed: created=1, updated=2, skipped=3, failed=4"; got != want {
		t.Fatalf("ImportSummary(dry) = %q, want %q", got, want)
	}
	if got, want := ImportSummary(false, backup.ImportResult{Created: 5}), "Import completed: created=5, updated=0, skipped=0, failed=0"; got != want {
		t.Fatalf("ImportSummary(real) = %q, want %q", got, want)
	}
}

func TestImportError(t *testing.T) {
	t.Parallel()

	cases := []struct {
		err  error
		want string
	}{
		{errs.ErrFileNotFound, "Import file not found"},
		{errs.ErrInvalidJSON, "Import file is not valid JSON"},
		{errs.ErrInvalidFormat, "Import JSON must be an array of links or an object with a 'links' array"},
		{fmt.Errorf("wrapped: %w", errs.ErrInvalidFile), "Failed to import links: wrapped: invalid_file"},
	}
	for _, tt := range cases {
		if got := ImportError(tt.err); got != tt.want {
			t.Errorf("ImportError(%v) = %q, want %q", tt.err, got, tt.want)
		}
	}
}

func TestActionMessages(t *testing.T) {
	t.Parallel()

	boom := errors.New("boom")
	cases := []struct {
		name string
		got  string
		want string
	}{
		{"database", DatabaseOpenError(boom), "Failed to open database: boom"},
		{"list", ListError(boom), "Failed to list links: boom"},
		{"tags", TagsError(boom), "Failed to list tags: boom"},
		{"save ok", SaveSuccess("gh", "https://github.com"), "Saved gh -> https://github.com"},
		{"save err", SaveError(boom), "Failed to save link: boom"},
		{"update ok", UpdateSuccess("gh", "github", "https://github.com"), "Updated gh -> github (https://github.com)"},
		{"update err", UpdateError(boom), "Failed to update link: boom"},
		{"not found", NotFound("gh"), "No link found for alias: gh"},
		{"remove soft", RemoveSuccess("gh", false), "Removed alias: gh"},
		{"remove force", RemoveSuccess("gh", true), "Force-removed alias: gh"},
		{"force delete warning", ForceDeleteWarning, "Warning: force delete only removes the local row; a remote copy can reappear on the next sync. Use soft delete (without --force) to delete across devices."},
		{"remove err", RemoveError(boom), "Failed to remove link: boom"},
		{"open ok", OpenSuccess("gh", "https://github.com"), "Opened gh -> https://github.com"},
		{"open err", OpenError(boom), "Failed to open link: boom"},
		{"visit warning", VisitIncrementWarning(boom), "Opened, but failed to update visit count: boom"},
		{"copy err", CopyError(boom), "Failed to copy to clipboard: boom"},
		{"copy ok", CopySuccess, "Copied to clipboard"},
		{"backup ok", BackupSuccess(3, "backups/x.json"), "Backup saved (3 links): backups/x.json"},
		{"backup err", BackupError(boom), "Failed to create backup: boom"},
		{"export ok", ExportSuccess(3, "out.json"), "Exported 3 links to out.json"},
		{"export err", ExportError(boom), "Failed to export links: boom"},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if tt.got != tt.want {
				t.Fatalf("got %q, want %q", tt.got, tt.want)
			}
		})
	}
}

func TestRestoreHint(t *testing.T) {
	t.Parallel()

	if got := RestoreHint(nil, "linux"); got != "Restore with: bmark-tui add <short_alias> <original_url>" {
		t.Fatalf("RestoreHint(nil) = %q", got)
	}

	link := &model.Link{
		ShortAlias:  "it's",
		OriginalURL: "https://example.com/a?b=1&c=2",
		Tags:        "dev,go",
	}
	posix := RestoreHint(link, "linux")
	wantPOSIX := "Restore with: bmark-tui add 'it'\\''s' 'https://example.com/a?b=1&c=2' --tags 'dev,go'"
	if posix != wantPOSIX {
		t.Fatalf("RestoreHint(posix) = %q, want %q", posix, wantPOSIX)
	}
	windows := RestoreHint(link, "windows")
	if !strings.Contains(windows, `"it's"`) || !strings.Contains(windows, `--tags "dev,go"`) {
		t.Fatalf("RestoreHint(windows) = %q", windows)
	}

	noTags := RestoreHint(&model.Link{ShortAlias: "gh", OriginalURL: "https://github.com"}, "linux")
	if strings.Contains(noTags, "--tags") {
		t.Fatalf("RestoreHint(no tags) = %q", noTags)
	}
}

func TestUpgradeMessages(t *testing.T) {
	t.Parallel()

	checkCases := []struct {
		name   string
		result update.CheckResult
		want   string
	}{
		{
			name:   "update available with url",
			result: update.CheckResult{Current: "v0.2.0", Latest: "v0.3.0", UpdateAvailable: true, ReleaseURL: "https://example.test/v0.3.0"},
			want:   "Update available: v0.2.0 -> v0.3.0\nRelease: https://example.test/v0.3.0",
		},
		{
			name:   "update available without url",
			result: update.CheckResult{Current: "v0.2.0", Latest: "v0.3.0", UpdateAvailable: true},
			want:   "Update available: v0.2.0 -> v0.3.0",
		},
		{
			name:   "up to date",
			result: update.CheckResult{Current: "v0.3.0", Latest: "v0.3.0", UpToDate: true},
			want:   "bmark-tui v0.3.0 is up to date",
		},
		{
			name:   "newer than latest",
			result: update.CheckResult{Current: "v0.4.0", Latest: "v0.3.0", UpToDate: true, NewerThanLatest: true},
			want:   "bmark-tui v0.4.0 is newer than the latest release (v0.3.0)",
		},
		{
			name:   "newer than latest without latest",
			result: update.CheckResult{Current: "v0.4.0", UpToDate: true, NewerThanLatest: true},
			want:   "bmark-tui v0.4.0 is newer than the latest release",
		},
		{
			name:   "development with url",
			result: update.CheckResult{Current: "dev", Latest: "v0.3.0", Development: true, ReleaseURL: "https://example.test/v0.3.0"},
			want:   "Current version dev is a development build; latest release is v0.3.0\nRelease: https://example.test/v0.3.0",
		},
		{
			name:   "development without url",
			result: update.CheckResult{Current: "dev", Latest: "v0.3.0", Development: true},
			want:   "Current version dev is a development build; latest release is v0.3.0",
		},
	}
	for _, tt := range checkCases {
		t.Run("check/"+tt.name, func(t *testing.T) {
			t.Parallel()
			if got := UpgradeCheckSummary(tt.result); got != tt.want {
				t.Fatalf("UpgradeCheckSummary() = %q, want %q", got, tt.want)
			}
		})
	}

	resultCases := []struct {
		name   string
		result update.Result
		want   string
	}{
		{
			name:   "updated with path",
			result: update.Result{Current: "v0.2.0", Latest: "v0.3.0", Updated: true, InstallPath: "/usr/local/bin/bmark-tui"},
			want:   "Updated bmark-tui v0.2.0 -> v0.3.0 (/usr/local/bin/bmark-tui)",
		},
		{
			name:   "updated without path",
			result: update.Result{Current: "v0.2.0", Latest: "v0.3.0", Updated: true},
			want:   "Updated bmark-tui v0.2.0 -> v0.3.0",
		},
		{
			name:   "up to date",
			result: update.Result{Current: "v0.3.0", Latest: "v0.3.0", UpToDate: true},
			want:   "bmark-tui v0.3.0 is up to date",
		},
		{
			name:   "newer than latest",
			result: update.Result{Current: "v0.4.0", Latest: "v0.3.0", UpToDate: true, NewerThanLatest: true},
			want:   "bmark-tui v0.4.0 is newer than the latest release (v0.3.0)",
		},
		{
			name:   "newer than latest without latest",
			result: update.Result{Current: "v0.4.0", UpToDate: true, NewerThanLatest: true},
			want:   "bmark-tui v0.4.0 is newer than the latest release",
		},
		{
			name:   "development",
			result: update.Result{Current: "dev", Latest: "v0.3.0", Development: true, ReleaseURL: "https://example.test/v0.3.0"},
			want:   "Current version dev is a development build; latest release is v0.3.0\nRelease: https://example.test/v0.3.0",
		},
	}
	for _, tt := range resultCases {
		t.Run("result/"+tt.name, func(t *testing.T) {
			t.Parallel()
			if got := UpgradeResultSummary(tt.result); got != tt.want {
				t.Fatalf("UpgradeResultSummary() = %q, want %q", got, tt.want)
			}
		})
	}

	if got, want := UpgradeCheckError(errors.New("boom")), "Failed to check for updates: boom"; got != want {
		t.Fatalf("UpgradeCheckError() = %q, want %q", got, want)
	}
	if got, want := UpgradeError(errors.New("boom")), "Failed to upgrade: boom"; got != want {
		t.Fatalf("UpgradeError() = %q, want %q", got, want)
	}
}

func TestLines(t *testing.T) {
	t.Parallel()

	if lines := Lines("one\n\ntwo\n\n"); len(lines) != 3 || lines[0] != "one" || lines[1] != "" || lines[2] != "two" {
		t.Fatalf("Lines() = %#v", lines)
	}
	if lines := Lines("\n\n"); lines != nil {
		t.Fatalf("Lines(blank) = %#v, want nil", lines)
	}
}
