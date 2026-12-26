package turso

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"

	runtimeconfig "github.com/fazaimron27/bmark-tui/internal/config"
	"github.com/fazaimron27/bmark-tui/internal/errs"
)

// Config is the resolved Turso target used by sync and purge.
type Config struct {
	URL           string
	AuthToken     string
	EncryptionKey []byte
}

// Resolve reads the Turso target from explicit overrides (highest precedence)
// and then the process environment. An empty override field falls back to the
// environment; a non-empty field wins even if it trims to blank.
//
// BMARK_TUI_SYNC_KEY is only derived after both URL and auth token are present
// so missing configuration fails fast without paying Argon2id's 64 MiB cost.
// The key derivation salt remains compatible with existing Elixir remotes.
func Resolve(overrides runtimeconfig.Config) (Config, error) {
	return resolve(overrides, DeriveKey)
}

func resolve(overrides runtimeconfig.Config, derive func(string) []byte) (Config, error) {
	rawURL := overrideOrEnv(overrides.TursoURL, "TURSO_DATABASE_URL")
	rawToken := overrideOrEnv(overrides.TursoAuthToken, "TURSO_AUTH_TOKEN")

	url := NormalizeURL(rawURL)
	token := strings.TrimSpace(rawToken)
	var missing []string
	if url == "" {
		missing = append(missing, "TURSO_DATABASE_URL")
	}
	if token == "" {
		missing = append(missing, "TURSO_AUTH_TOKEN")
	}
	if len(missing) == 2 {
		return Config{}, errs.ErrNotConfigured
	}
	if len(missing) == 1 {
		return Config{}, &IncompleteConfigError{Missing: missing[0]}
	}
	if err := validateURL(url); err != nil {
		return Config{}, err
	}

	passphrase := strings.TrimSpace(overrideOrEnv(overrides.SyncPassphrase, "BMARK_TUI_SYNC_KEY"))
	var key []byte
	if passphrase != "" {
		key = derive(passphrase)
	}

	return Config{URL: url, AuthToken: token, EncryptionKey: key}, nil
}

// IncompleteConfigError reports that exactly one of TURSO_DATABASE_URL and
// TURSO_AUTH_TOKEN is configured. It matches errs.ErrIncompleteConfig without
// being mistaken for the fully unconfigured state.
type IncompleteConfigError struct {
	Missing string
}

func (e *IncompleteConfigError) Error() string {
	return "missing " + e.Missing + "; set both TURSO_DATABASE_URL and TURSO_AUTH_TOKEN"
}

// Is reports ErrIncompleteConfig for errors.Is.
func (e *IncompleteConfigError) Is(target error) bool {
	return target == errs.ErrIncompleteConfig
}

// NormalizeURL trims surrounding whitespace and rewrites the exact libsql://
// scheme to https://. Other schemes are left untouched for local test servers
// and future file: endpoints.
func NormalizeURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "libsql://") {
		return "https://" + strings.TrimPrefix(trimmed, "libsql://")
	}
	return trimmed
}

// validateURL rejects plaintext HTTP to non-loopback hosts so credentials and
// bookmark data are not sent unencrypted over a network. Loopback HTTP stays
// available for local test servers.
func validateURL(raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("invalid TURSO_DATABASE_URL: %w", err)
	}
	if !strings.EqualFold(parsed.Scheme, "http") {
		return nil
	}
	host := parsed.Hostname()
	if isLoopbackHost(host) {
		return nil
	}
	return fmt.Errorf("insecure TURSO_DATABASE_URL: plaintext http:// is only allowed for loopback hosts; use https:// or libsql://")
}

func isLoopbackHost(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func overrideOrEnv(override, envVar string) string {
	if override != "" {
		return override
	}
	return os.Getenv(envVar)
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
