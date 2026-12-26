// Package errs defines sentinel errors shared by bmark-tui packages and mapped to
// exit codes and user-facing messages by the CLI.
package errs

import "errors"

var (
	// ErrNotFound indicates a requested record does not exist.
	ErrNotFound = errors.New("not_found")
	// ErrNotConfigured indicates no Turso sync configuration is present.
	ErrNotConfigured = errors.New("not_configured")
	// ErrIncompleteConfig indicates only part of the Turso sync configuration
	// is present (for example a URL without an auth token).
	ErrIncompleteConfig = errors.New("incomplete_config")
	// ErrRemoteEncrypted indicates encrypted data was found without a key.
	ErrRemoteEncrypted = errors.New("remote_encrypted")
	// ErrDecryptionFailed indicates an envelope could not be authenticated or decoded.
	ErrDecryptionFailed = errors.New("decryption_failed")
	// ErrInvalidInput indicates user-provided input failed validation.
	ErrInvalidInput = errors.New("invalid_input")
	// ErrInvalidCommand indicates an unknown command or invalid CLI usage.
	ErrInvalidCommand = errors.New("invalid_command")
	// ErrExportFailed indicates export output could not be written.
	ErrExportFailed = errors.New("export_failed")
	// ErrImportFailed indicates import input could not be read or applied.
	ErrImportFailed = errors.New("import_failed")
	// ErrSyncFailed indicates a sync operation failed.
	ErrSyncFailed = errors.New("sync_failed")
	// ErrPurgeFailed indicates a purge operation failed.
	ErrPurgeFailed = errors.New("purge_failed")
	// ErrCopyFailed indicates copying to the clipboard failed.
	ErrCopyFailed = errors.New("copy_failed")
	// ErrOpenFailed indicates opening a URL failed.
	ErrOpenFailed = errors.New("open_failed")
	// ErrFileNotFound indicates a requested file does not exist.
	ErrFileNotFound = errors.New("file_not_found")
	// ErrInvalidJSON indicates JSON input could not be parsed.
	ErrInvalidJSON = errors.New("invalid_json")
	// ErrInvalidFormat indicates input did not match the expected format.
	ErrInvalidFormat = errors.New("invalid_format")
	// ErrInvalidFile indicates a path pointed at an unusable file (e.g. a directory).
	ErrInvalidFile = errors.New("invalid_file")
)
