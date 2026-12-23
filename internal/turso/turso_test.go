package turso

import (
	"errors"
	"testing"

	"github.com/fazaimron27/bmark-tui/internal/errs"
)

func TestSetupMessage(t *testing.T) {
	t.Parallel()

	want := "Turso sync is not configured. Set these environment variables:\n" +
		"\n" +
		"  export TURSO_DATABASE_URL=\"libsql://<your-db>-<org>.turso.io\"\n" +
		"  export TURSO_AUTH_TOKEN=\"<token from: turso db tokens create <your-db>>\"\n" +
		"\n" +
		"The local database stays the source of truth; these are only used by `sync`.\n"
	if got := SetupMessage(); got != want {
		t.Fatalf("SetupMessage() = %q, want %q", got, want)
	}
}

func TestAuthErrorMessage(t *testing.T) {
	t.Parallel()

	want := "Remote rejected the credentials (invalid or expired token).\n" +
		"\n" +
		"Generate a fresh token and update TURSO_AUTH_TOKEN:\n" +
		"\n" +
		"  turso db tokens create <your-db>\n" +
		"\n" +
		"Also confirm TURSO_DATABASE_URL points at the database that token is scoped to.\n"
	if got := AuthErrorMessage(); got != want {
		t.Fatalf("AuthErrorMessage() = %q, want %q", got, want)
	}
}

func TestHTTPErrorDetail(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		body []byte
		want string
	}{
		{name: "json string error", body: []byte(`{"error":"boom"}`), want: "boom"},
		{name: "json non-string error returns raw", body: []byte(`{"error":123}`), want: `{"error":123}`},
		{name: "json without error returns raw", body: []byte(`{"message":"bad"}`), want: `{"message":"bad"}`},
		{name: "json array returns raw", body: []byte(`["bad"]`), want: `["bad"]`},
		{name: "raw text", body: []byte("bad gateway"), want: "bad gateway"},
		{name: "empty", body: nil, want: "See the remote's response for details."},
		{name: "zero length slice", body: []byte{}, want: "See the remote's response for details."},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := HTTPErrorDetail(tt.body); got != tt.want {
				t.Fatalf("HTTPErrorDetail(%q) = %q, want %q", tt.body, got, tt.want)
			}
		})
	}
}

func TestErrors(t *testing.T) {
	t.Parallel()

	if ErrNotConfigured != errs.ErrNotConfigured {
		t.Fatal("ErrNotConfigured is not errs.ErrNotConfigured")
	}
	if ErrRemoteEncrypted != errs.ErrRemoteEncrypted {
		t.Fatal("ErrRemoteEncrypted is not errs.ErrRemoteEncrypted")
	}
	if ErrDecryptionFailed != errs.ErrDecryptionFailed {
		t.Fatal("ErrDecryptionFailed is not errs.ErrDecryptionFailed")
	}

	httpErr := &HTTPError{Status: 500, Body: []byte("boom")}
	if got := httpErr.Error(); got != "remote returned HTTP 500" {
		t.Fatalf("HTTPError.Error() = %q", got)
	}

	cause := errors.New("dial failed")
	transport := &TransportError{Err: cause}
	if transport.Error() != "dial failed" {
		t.Fatalf("TransportError.Error() = %q", transport.Error())
	}
	if !errors.Is(transport, cause) {
		t.Fatal("TransportError does not unwrap cause")
	}
	if got := (&TransportError{}).Error(); got != "transport error" {
		t.Fatalf("empty TransportError.Error() = %q", got)
	}

	if got := (&RemoteError{Message: "remote said no"}).Error(); got != "remote said no" {
		t.Fatalf("RemoteError.Error() = %q", got)
	}
	if got := (&RemoteError{}).Error(); got != "remote error" {
		t.Fatalf("empty RemoteError.Error() = %q", got)
	}
}
