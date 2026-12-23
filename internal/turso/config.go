package turso

import (
	"encoding/json"
)

// Config is the resolved Turso target used by sync and purge. Resolution is
// implemented in Phase 4; the type lives here so CLI wiring can pass it along.
type Config struct {
	URL           string
	AuthToken     string
	EncryptionKey []byte
}

const setupMessage = `Turso sync is not configured. Set these environment variables:

  export TURSO_DATABASE_URL="libsql://<your-db>-<org>.turso.io"
  export TURSO_AUTH_TOKEN="<token from: turso db tokens create <your-db>>"

The local database stays the source of truth; these are only used by ` + "`sync`" + `.
`

const authErrorMessage = `Remote rejected the credentials (invalid or expired token).

Generate a fresh token and update TURSO_AUTH_TOKEN:

  turso db tokens create <your-db>

Also confirm TURSO_DATABASE_URL points at the database that token is scoped to.
`

// SetupMessage returns the human-readable setup instructions printed when
// sync is run without configuration. It matches Bmark.Turso.Config.setup_message
// verbatim, including the trailing newline; callers using fmt.Fprintln (like
// Elixir's IO.puts) therefore emit the same trailing blank line.
func SetupMessage() string { return setupMessage }

// AuthErrorMessage returns the message printed for HTTP 401/403 responses. It
// matches Bmark.Turso.Config.auth_error_message verbatim, including the
// trailing newline.
func AuthErrorMessage() string { return authErrorMessage }

// HTTPErrorDetail extracts a readable detail string from a Turso HTTP error
// body: a JSON object's string "error" field, otherwise the raw body, otherwise
// a generic fallback.
func HTTPErrorDetail(body []byte) string {
	if len(body) > 0 {
		var decoded map[string]any
		if err := json.Unmarshal(body, &decoded); err == nil {
			if detail, ok := decoded["error"].(string); ok {
				return detail
			}
		}
		return string(body)
	}
	return "See the remote's response for details."
}
