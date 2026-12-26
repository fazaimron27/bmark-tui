package turso

import (
	"fmt"

	"github.com/fazaimron27/bmark-tui/internal/errs"
)

// Sentinel errors are shared with the errs package so the CLI and TUI can map
// them consistently regardless of which layer produced them.
var (
	ErrNotConfigured    = errs.ErrNotConfigured
	ErrIncompleteConfig = errs.ErrIncompleteConfig
	ErrRemoteEncrypted  = errs.ErrRemoteEncrypted
	ErrDecryptionFailed = errs.ErrDecryptionFailed
)

// HTTPError reports a non-200 response from the remote Hrana endpoint.
type HTTPError struct {
	Status int
	Body   []byte
}

// Error implements error.
func (e *HTTPError) Error() string {
	return fmt.Sprintf("remote returned HTTP %d", e.Status)
}

// TransportError wraps a network-level failure talking to the remote.
type TransportError struct {
	Err error
}

// Error implements error.
func (e *TransportError) Error() string {
	if e.Err == nil {
		return "transport error"
	}
	return e.Err.Error()
}

// Unwrap exposes the underlying error for errors.Is/As.
func (e *TransportError) Unwrap() error { return e.Err }

// RemoteError reports an error statement returned by the remote pipeline.
type RemoteError struct {
	Message string
}

// Error implements error.
func (e *RemoteError) Error() string {
	if e.Message == "" {
		return "remote error"
	}
	return e.Message
}
