// Package errtext holds the user-facing operation messages shared by the CLI
// and the TUI. Keeping the mapping in one package guarantees both front-ends
// print identical summaries and error text without the TUI importing cli.
package errtext

import (
	"errors"
	"fmt"
	"strings"

	"github.com/fazaimron27/bmark-tui/internal/backup"
	"github.com/fazaimron27/bmark-tui/internal/errs"
	"github.com/fazaimron27/bmark-tui/internal/model"
	"github.com/fazaimron27/bmark-tui/internal/platform"
	"github.com/fazaimron27/bmark-tui/internal/purge"
	"github.com/fazaimron27/bmark-tui/internal/sync"
	"github.com/fazaimron27/bmark-tui/internal/turso"
	"github.com/fazaimron27/bmark-tui/internal/update"
)

// CopySuccess is the confirmation shown after a successful clipboard copy.
const CopySuccess = "Copied to clipboard"

// DatabaseOpenError formats a store-open failure.
func DatabaseOpenError(err error) string {
	return fmt.Sprintf("Failed to open database: %v", err)
}

// ListError formats a link-list query failure.
func ListError(err error) string {
	return fmt.Sprintf("Failed to list links: %v", err)
}

// TagsError formats a tag-list query failure.
func TagsError(err error) string {
	return fmt.Sprintf("Failed to list tags: %v", err)
}

// SaveSuccess formats a successful add result.
func SaveSuccess(alias, url string) string {
	return fmt.Sprintf("Saved %s -> %s", alias, url)
}

// SaveError formats a failed add result.
func SaveError(err error) string {
	return fmt.Sprintf("Failed to save link: %v", err)
}

// UpdateSuccess formats a successful edit result.
func UpdateSuccess(oldAlias, newAlias, url string) string {
	return fmt.Sprintf("Updated %s -> %s (%s)", oldAlias, newAlias, url)
}

// UpdateError formats a failed edit result.
func UpdateError(err error) string {
	return fmt.Sprintf("Failed to update link: %v", err)
}

// NotFound formats a missing-alias message.
func NotFound(alias string) string {
	return fmt.Sprintf("No link found for alias: %s", alias)
}

// RemoveSuccess formats a successful delete result.
func RemoveSuccess(alias string, force bool) string {
	if force {
		return fmt.Sprintf("Force-removed alias: %s", alias)
	}
	return fmt.Sprintf("Removed alias: %s", alias)
}

// ForceDeleteWarning explains that a force delete is local-only and can be
// undone by a later sync when the remote still has a live copy.
const ForceDeleteWarning = "Warning: force delete only removes the local row; a remote copy can reappear on the next sync. Use soft delete (without --force) to delete across devices."

// RemoveError formats a failed delete result.
func RemoveError(err error) string {
	return fmt.Sprintf("Failed to remove link: %v", err)
}

// RestoreHint builds the shell-quoted add command that recreates link.
func RestoreHint(link *model.Link, goos string) string {
	if link == nil {
		return "Restore with: bmark-tui add <short_alias> <original_url>"
	}

	hint := "Restore with: bmark-tui add " +
		platform.QuoteArg(link.ShortAlias, goos) + " " +
		platform.QuoteArg(link.OriginalURL, goos)
	if tags := strings.TrimSpace(link.Tags); tags != "" {
		hint += " --tags " + platform.QuoteArg(tags, goos)
	}
	return hint
}

// OpenSuccess formats a successful open result.
func OpenSuccess(alias, url string) string {
	return fmt.Sprintf("Opened %s -> %s", alias, url)
}

// OpenError formats a failed open result.
func OpenError(err error) string {
	return fmt.Sprintf("Failed to open link: %v", err)
}

// VisitIncrementWarning is shown when the browser opened but the visit count
// update failed.
func VisitIncrementWarning(err error) string {
	return fmt.Sprintf("Opened, but failed to update visit count: %v", err)
}

// CopyError formats a failed clipboard copy.
func CopyError(err error) string {
	return fmt.Sprintf("Failed to copy to clipboard: %v", err)
}

// BackupSuccess formats a successful backup.
func BackupSuccess(count int, path string) string {
	return fmt.Sprintf("Backup saved (%d links): %s", count, path)
}

// BackupError formats a failed backup.
func BackupError(err error) string {
	return fmt.Sprintf("Failed to create backup: %v", err)
}

// ExportSuccess formats a successful export.
func ExportSuccess(count int, path string) string {
	return fmt.Sprintf("Exported %d links to %s", count, path)
}

// ExportError formats a failed export.
func ExportError(err error) string {
	return fmt.Sprintf("Failed to export links: %v", err)
}

// ImportSummary formats import counts for dry-run previews and real imports.
func ImportSummary(dryRun bool, result backup.ImportResult) string {
	prefix := "Import completed"
	if dryRun {
		prefix = "Dry run import completed"
	}
	return fmt.Sprintf(
		"%s: created=%d, updated=%d, skipped=%d, failed=%d",
		prefix, result.Created, result.Updated, result.Skipped, result.Failed,
	)
}

// ImportError maps import errors to the exact CLI user-facing messages.
func ImportError(err error) string {
	switch {
	case errors.Is(err, errs.ErrFileNotFound):
		return "Import file not found"
	case errors.Is(err, errs.ErrInvalidJSON):
		return "Import file is not valid JSON"
	case errors.Is(err, errs.ErrInvalidFormat):
		return "Import JSON must be an array of links or an object with a 'links' array"
	default:
		return fmt.Sprintf("Failed to import links: %v", err)
	}
}

// SyncResult formats a completed sync summary.
func SyncResult(result sync.Result) string {
	prefix := "Sync completed"
	if result.DryRun {
		prefix = "Dry run sync completed"
	}
	return fmt.Sprintf("%s: pulled=%d, pushed=%d, unchanged=%d",
		prefix, result.Pulled, result.Pushed, result.Unchanged)
}

// PurgeResult formats a completed purge summary.
func PurgeResult(result purge.Result) string {
	prefix := "Purge completed"
	if result.DryRun {
		prefix = "Dry run purge completed"
	}
	remote := fmt.Sprintf("remote=%d", result.Remote)
	if !result.RemoteSynced {
		remote = "remote=skipped (not configured)"
	}
	return fmt.Sprintf("%s: local=%d, %s", prefix, result.Local, remote)
}

// OperationError maps a sync or purge error to the same text the CLI prints.
// The returned value is intended for fmt.Fprintln: setup/auth messages retain
// their trailing newline, matching the Elixir and CLI output.
func OperationError(operation string, err error) string {
	switch {
	case errors.Is(err, errs.ErrNotConfigured):
		return turso.SetupMessage()
	case errors.Is(err, errs.ErrRemoteEncrypted):
		return "The remote database is encrypted. Set BMARK_TUI_SYNC_KEY to your passphrase."
	case errors.Is(err, errs.ErrDecryptionFailed):
		return "Decryption failed — wrong BMARK_TUI_SYNC_KEY for this remote database."
	default:
		var httpErr *turso.HTTPError
		if errors.As(err, &httpErr) {
			if httpErr.Status == 401 || httpErr.Status == 403 {
				return turso.AuthErrorMessage()
			}
			return fmt.Sprintf("Failed to %s: remote returned HTTP %d. %s",
				operation, httpErr.Status, turso.HTTPErrorDetail(httpErr.Body))
		}

		var transportErr *turso.TransportError
		if errors.As(err, &transportErr) {
			return fmt.Sprintf(
				"Failed to %s: could not reach the remote. Check TURSO_DATABASE_URL and your connection.",
				operation,
			)
		}

		return fmt.Sprintf("Failed to %s: %v", operation, err)
	}
}

// UpgradeCheckSummary formats the result of checking for updates.
func UpgradeCheckSummary(result update.CheckResult) string {
	switch {
	case result.Development:
		message := fmt.Sprintf("Current version %s is a development build; latest release is %s", result.Current, result.Latest)
		if result.ReleaseURL != "" {
			message += "\nRelease: " + result.ReleaseURL
		}
		return message
	case result.UpdateAvailable:
		message := fmt.Sprintf("Update available: %s -> %s", result.Current, result.Latest)
		if result.ReleaseURL != "" {
			message += "\nRelease: " + result.ReleaseURL
		}
		return message
	case result.NewerThanLatest:
		if result.Latest != "" {
			return fmt.Sprintf("bmark-tui %s is newer than the latest release (%s)", result.Current, result.Latest)
		}
		return fmt.Sprintf("bmark-tui %s is newer than the latest release", result.Current)
	default:
		return fmt.Sprintf("bmark-tui %s is up to date", result.Current)
	}
}

// UpgradeResultSummary formats the result of an upgrade attempt.
func UpgradeResultSummary(result update.Result) string {
	switch {
	case result.Development:
		message := fmt.Sprintf("Current version %s is a development build; latest release is %s", result.Current, result.Latest)
		if result.ReleaseURL != "" {
			message += "\nRelease: " + result.ReleaseURL
		}
		return message
	case result.Updated:
		message := fmt.Sprintf("Updated bmark-tui %s -> %s", result.Current, result.Latest)
		if result.InstallPath != "" {
			message += " (" + result.InstallPath + ")"
		}
		return message
	case result.NewerThanLatest:
		if result.Latest != "" {
			return fmt.Sprintf("bmark-tui %s is newer than the latest release (%s)", result.Current, result.Latest)
		}
		return fmt.Sprintf("bmark-tui %s is newer than the latest release", result.Current)
	default:
		return fmt.Sprintf("bmark-tui %s is up to date", result.Current)
	}
}

// UpgradeCheckError formats a failed update check.
func UpgradeCheckError(err error) string {
	return fmt.Sprintf("Failed to check for updates: %v", err)
}

// UpgradeError formats a failed upgrade.
func UpgradeError(err error) string {
	return fmt.Sprintf("Failed to upgrade: %v", err)
}

// UpgradeRestartHint is shown after a successful install when the process
// must be restarted to run the new binary.
const UpgradeRestartHint = "Restart bmark-tui to use the new version."

// Lines trims trailing newlines from a message and splits it into display
// lines, preserving internal blank lines (used by TUI modal/status rendering).
func Lines(message string) []string {
	trimmed := strings.TrimRight(message, "\n")
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, "\n")
}
