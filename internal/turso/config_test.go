package turso

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	runtimeconfig "github.com/fazaimron27/bmark-tui/internal/config"
	"github.com/fazaimron27/bmark-tui/internal/errs"
)

func clearTursoEnv(t *testing.T) {
	t.Helper()
	t.Setenv("TURSO_DATABASE_URL", "")
	t.Setenv("TURSO_AUTH_TOKEN", "")
	t.Setenv("BMARK_TUI_SYNC_KEY", "")
}

func TestNormalizeURL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		in   string
		want string
	}{
		{in: "", want: ""},
		{in: "   ", want: ""},
		{in: " libsql://db-org.turso.io ", want: "https://db-org.turso.io"},
		{in: "libsql://db-org.turso.io", want: "https://db-org.turso.io"},
		{in: "https://db-org.turso.io/", want: "https://db-org.turso.io/"},
		{in: "http://127.0.0.1:8080", want: "http://127.0.0.1:8080"},
		{in: "file:/tmp/test.db", want: "file:/tmp/test.db"},
		{in: "LIBSQL://upper.example", want: "LIBSQL://upper.example"},
	}
	for _, tt := range tests {
		if got := NormalizeURL(tt.in); got != tt.want {
			t.Errorf("NormalizeURL(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestResolve(t *testing.T) {
	t.Run("not configured when both missing", func(t *testing.T) {
		clearTursoEnv(t)
		_, err := Resolve(runtimeconfig.Config{})
		if !errors.Is(err, errs.ErrNotConfigured) {
			t.Fatalf("Resolve() error = %v, want ErrNotConfigured", err)
		}
	})

	t.Run("incomplete when token missing", func(t *testing.T) {
		clearTursoEnv(t)
		t.Setenv("TURSO_DATABASE_URL", "https://db.turso.io")
		_, err := Resolve(runtimeconfig.Config{})
		if !errors.Is(err, errs.ErrIncompleteConfig) {
			t.Fatalf("Resolve() error = %v, want ErrIncompleteConfig", err)
		}
		if errors.Is(err, errs.ErrNotConfigured) {
			t.Fatalf("Resolve() error = %v, must not match ErrNotConfigured", err)
		}
		var incomplete *IncompleteConfigError
		if !errors.As(err, &incomplete) || incomplete.Missing != "TURSO_AUTH_TOKEN" {
			t.Fatalf("Resolve() error = %v, want missing TURSO_AUTH_TOKEN", err)
		}
	})

	t.Run("incomplete when url blank", func(t *testing.T) {
		clearTursoEnv(t)
		t.Setenv("TURSO_DATABASE_URL", "   ")
		t.Setenv("TURSO_AUTH_TOKEN", "tok")
		_, err := Resolve(runtimeconfig.Config{})
		if !errors.Is(err, errs.ErrIncompleteConfig) {
			t.Fatalf("Resolve() error = %v, want ErrIncompleteConfig", err)
		}
		var incomplete *IncompleteConfigError
		if !errors.As(err, &incomplete) || incomplete.Missing != "TURSO_DATABASE_URL" {
			t.Fatalf("Resolve() error = %v, want missing TURSO_DATABASE_URL", err)
		}
	})

	t.Run("reads env trims and normalizes", func(t *testing.T) {
		clearTursoEnv(t)
		t.Setenv("TURSO_DATABASE_URL", "  libsql://db-org.turso.io  ")
		t.Setenv("TURSO_AUTH_TOKEN", "  tok  ")
		cfg, err := Resolve(runtimeconfig.Config{})
		if err != nil {
			t.Fatalf("Resolve() error = %v", err)
		}
		if cfg.URL != "https://db-org.turso.io" || cfg.AuthToken != "tok" || cfg.EncryptionKey != nil {
			t.Fatalf("Resolve() = %#v", cfg)
		}
	})

	t.Run("leaves other schemes untouched", func(t *testing.T) {
		clearTursoEnv(t)
		t.Setenv("TURSO_DATABASE_URL", " http://127.0.0.1:9999/ ")
		t.Setenv("TURSO_AUTH_TOKEN", "tok")
		cfg, err := Resolve(runtimeconfig.Config{})
		if err != nil {
			t.Fatalf("Resolve() error = %v", err)
		}
		if cfg.URL != "http://127.0.0.1:9999/" {
			t.Fatalf("URL = %q", cfg.URL)
		}
	})

	t.Run("overrides win over env", func(t *testing.T) {
		clearTursoEnv(t)
		t.Setenv("TURSO_DATABASE_URL", "https://from-env.turso.io")
		t.Setenv("TURSO_AUTH_TOKEN", "env-token")
		t.Setenv("BMARK_TUI_SYNC_KEY", "env-pass")

		var derivedFor string
		cfg, err := resolve(runtimeconfig.Config{
			TursoURL:       " libsql://from-override.turso.io ",
			TursoAuthToken: " app-token ",
			SyncPassphrase: "  app-pass  ",
		}, func(pass string) []byte {
			derivedFor = pass
			return []byte("derived-key")
		})
		if err != nil {
			t.Fatalf("resolve() error = %v", err)
		}
		if cfg.URL != "https://from-override.turso.io" || cfg.AuthToken != "app-token" {
			t.Fatalf("cfg = %#v", cfg)
		}
		if derivedFor != "app-pass" || string(cfg.EncryptionKey) != "derived-key" {
			t.Fatalf("derivedFor = %q, key = %q", derivedFor, cfg.EncryptionKey)
		}
	})

	t.Run("empty override falls back to env", func(t *testing.T) {
		clearTursoEnv(t)
		t.Setenv("TURSO_DATABASE_URL", "https://env.turso.io")
		t.Setenv("TURSO_AUTH_TOKEN", "env-token")
		cfg, err := Resolve(runtimeconfig.Config{})
		if err != nil {
			t.Fatalf("Resolve() error = %v", err)
		}
		if cfg.URL != "https://env.turso.io" || cfg.AuthToken != "env-token" {
			t.Fatalf("cfg = %#v", cfg)
		}
	})

	t.Run("ignores legacy sync key env", func(t *testing.T) {
		clearTursoEnv(t)
		t.Setenv("TURSO_DATABASE_URL", "https://db.turso.io")
		t.Setenv("TURSO_AUTH_TOKEN", "tok")
		t.Setenv("BMARK_SYNC_KEY", "legacy-pass")
		cfg, err := Resolve(runtimeconfig.Config{})
		if err != nil {
			t.Fatalf("Resolve() error = %v", err)
		}
		if cfg.EncryptionKey != nil {
			t.Fatalf("EncryptionKey = %v, want nil (legacy env must be ignored)", cfg.EncryptionKey)
		}
	})

	t.Run("key derivation only on complete config", func(t *testing.T) {
		clearTursoEnv(t)
		t.Setenv("TURSO_DATABASE_URL", "https://db.turso.io")
		t.Setenv("BMARK_TUI_SYNC_KEY", "pass")

		calls := 0
		_, err := resolve(runtimeconfig.Config{}, func(string) []byte {
			calls++
			return []byte("key")
		})
		if !errors.Is(err, errs.ErrIncompleteConfig) {
			t.Fatalf("resolve() error = %v, want ErrIncompleteConfig", err)
		}
		if errors.Is(err, errs.ErrNotConfigured) {
			t.Fatalf("resolve() error = %v, must not match ErrNotConfigured", err)
		}
		if calls != 0 {
			t.Fatalf("derive called %d times on incomplete config", calls)
		}

		t.Setenv("TURSO_AUTH_TOKEN", "tok")
		cfg, err := resolve(runtimeconfig.Config{}, func(pass string) []byte {
			calls++
			if pass != "pass" {
				t.Fatalf("derive passphrase = %q", pass)
			}
			return []byte("key")
		})
		if err != nil {
			t.Fatalf("resolve() error = %v", err)
		}
		if calls != 1 || string(cfg.EncryptionKey) != "key" {
			t.Fatalf("calls = %d, key = %q", calls, cfg.EncryptionKey)
		}
	})

	t.Run("blank passphrase disables encryption", func(t *testing.T) {
		clearTursoEnv(t)
		t.Setenv("TURSO_DATABASE_URL", "https://db.turso.io")
		t.Setenv("TURSO_AUTH_TOKEN", "tok")
		t.Setenv("BMARK_TUI_SYNC_KEY", "   ")
		calls := 0
		cfg, err := resolve(runtimeconfig.Config{}, func(string) []byte {
			calls++
			return []byte("unexpected")
		})
		if err != nil {
			t.Fatalf("resolve() error = %v", err)
		}
		if calls != 0 || cfg.EncryptionKey != nil {
			t.Fatalf("calls = %d, key = %v", calls, cfg.EncryptionKey)
		}
	})

	t.Run("whitespace override wins over env and is blank", func(t *testing.T) {
		clearTursoEnv(t)
		t.Setenv("TURSO_DATABASE_URL", "https://env.turso.io")
		t.Setenv("TURSO_AUTH_TOKEN", "env-token")
		_, err := Resolve(runtimeconfig.Config{TursoURL: "   "})
		if !errors.Is(err, errs.ErrIncompleteConfig) {
			t.Fatalf("Resolve() error = %v, want ErrIncompleteConfig", err)
		}
	})
}

func TestResolveRejectsCleartextRemoteHTTP(t *testing.T) {
	clearTursoEnv(t)
	t.Setenv("TURSO_DATABASE_URL", "http://example.com")
	t.Setenv("TURSO_AUTH_TOKEN", "secret-token")
	_, err := Resolve(runtimeconfig.Config{})
	if err == nil {
		t.Fatal("Resolve() error = nil, want cleartext HTTP rejection")
	}
	if !strings.Contains(err.Error(), "insecure TURSO_DATABASE_URL") {
		t.Fatalf("Resolve() error = %v, want insecure URL message", err)
	}
	if strings.Contains(err.Error(), "secret-token") {
		t.Fatalf("Resolve() error leaked token: %v", err)
	}

	for _, raw := range []string{"http://example.com", "HTTP://db.turso.io:8080", "http://user:pass@example.com"} {
		t.Setenv("TURSO_DATABASE_URL", raw)
		if _, err := Resolve(runtimeconfig.Config{}); err == nil {
			t.Errorf("Resolve(%q) error = nil, want rejection", raw)
		}
	}
}

func TestResolveAllowsLoopbackAndEncryptedURLs(t *testing.T) {
	tests := []struct {
		raw  string
		want string
	}{
		{"http://127.0.0.1:8080", "http://127.0.0.1:8080"},
		{"http://localhost:8080", "http://localhost:8080"},
		{"http://[::1]:8080", "http://[::1]:8080"},
		{"https://db.turso.io", "https://db.turso.io"},
		{"libsql://db.turso.io", "https://db.turso.io"},
	}
	for _, tt := range tests {
		t.Run(tt.raw, func(t *testing.T) {
			clearTursoEnv(t)
			t.Setenv("TURSO_DATABASE_URL", tt.raw)
			t.Setenv("TURSO_AUTH_TOKEN", "tok")
			cfg, err := Resolve(runtimeconfig.Config{})
			if err != nil {
				t.Fatalf("Resolve(%q) error = %v", tt.raw, err)
			}
			if cfg.URL != tt.want {
				t.Fatalf("Resolve(%q) URL = %q, want %q", tt.raw, cfg.URL, tt.want)
			}
		})
	}
}

func TestCryptoFixture(t *testing.T) {
	path := filepath.Join("..", "..", "testdata", "compat", "crypto_vectors.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var fixture struct {
		Passphrase    string `json:"passphrase"`
		Salt          string `json:"salt"`
		DerivedKeyHex string `json:"derived_key_hex"`
		Fields        []struct {
			Name      string `json:"name"`
			Alias     string `json:"alias"`
			Field     string `json:"field"`
			AAD       string `json:"aad"`
			Plaintext string `json:"plaintext"`
			Envelope  string `json:"envelope"`
		} `json:"fields"`
		FailureCases []struct {
			Name     string `json:"name"`
			Envelope string `json:"envelope"`
			AAD      string `json:"aad"`
			KeyHex   string `json:"key_hex"`
			Expected string `json:"expected"`
		} `json:"failure_cases"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	if fixture.Salt != cryptoSalt {
		t.Fatalf("fixture salt = %q, want %q", fixture.Salt, cryptoSalt)
	}
	if len(fixture.Fields) == 0 || len(fixture.FailureCases) == 0 {
		t.Fatal("fixture has no vectors")
	}
}
