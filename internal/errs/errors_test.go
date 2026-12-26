package errs

import "testing"

func TestSentinelsAreDistinct(t *testing.T) {
	t.Parallel()

	all := []error{
		ErrNotFound,
		ErrNotConfigured,
		ErrIncompleteConfig,
		ErrRemoteEncrypted,
		ErrDecryptionFailed,
		ErrInvalidInput,
		ErrInvalidCommand,
		ErrExportFailed,
		ErrImportFailed,
		ErrSyncFailed,
		ErrPurgeFailed,
		ErrCopyFailed,
		ErrOpenFailed,
		ErrFileNotFound,
		ErrInvalidJSON,
		ErrInvalidFormat,
		ErrInvalidFile,
	}

	seen := make(map[string]bool, len(all))
	for _, err := range all {
		if err == nil {
			t.Fatal("sentinel error is nil")
		}
		if seen[err.Error()] {
			t.Fatalf("duplicate sentinel error text %q", err.Error())
		}
		seen[err.Error()] = true
	}
}
