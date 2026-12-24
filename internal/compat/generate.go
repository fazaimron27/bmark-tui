// Package compat generates reverse-interop fixtures for the Elixir oracle.
//
// The generator is a development/verification helper, not part of the shipped
// bmark-tui binary. It writes a Go-created SQLite database, Go-produced encryption
// envelopes, and Go-built Hrana request bodies so the Elixir verifier script
// (scripts/verify_go_interop.exs in the reference repository) can assert that
// Elixir can read and verify everything Go produces.
package compat

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/fazaimron27/bmark-tui/internal/store"
	"github.com/fazaimron27/bmark-tui/internal/turso"
)

const (
	// Passphrase is the fixed test passphrase shared with the Elixir verifier.
	// It is the same pinned vector used by the forward compatibility fixture.
	Passphrase = "correct horse battery staple"
	// Salt is the fixed Argon2id application salt.
	Salt = "bmark.turso.sync/v1"
)

// CryptoField is one encrypted field vector written to go_crypto.json.
type CryptoField struct {
	Name      string `json:"name"`
	Alias     string `json:"alias"`
	Field     string `json:"field"`
	AAD       string `json:"aad"`
	Plaintext string `json:"plaintext"`
	Envelope  string `json:"envelope"`
}

// CryptoOutput is the JSON shape of go_crypto.json.
type CryptoOutput struct {
	Passphrase    string        `json:"passphrase"`
	Salt          string        `json:"salt"`
	DerivedKeyHex string        `json:"derived_key_hex"`
	Fields        []CryptoField `json:"fields"`
}

// HranaStatement is one statement and its native JSON arguments in
// go_hrana.json. The Elixir verifier rebuilds requests from these and compares
// them with the Go-built request body.
type HranaStatement struct {
	SQL  string `json:"sql"`
	Args []any  `json:"args"`
}

// HranaOutput is the JSON shape of go_hrana.json.
type HranaOutput struct {
	Statements []HranaStatement  `json:"statements"`
	Request    turso.RequestBody `json:"request"`
}

// SeedRow is one deterministic link row written into go_db.sqlite3.
type SeedRow struct {
	Alias       string
	OriginalURL string
	Tags        string
	VisitCount  int
	InsertedAt  string
	UpdatedAt   string
	DeletedAt   string
}

// DBRows is the canonical set of rows in go_db.sqlite3, in alias order. The
// Elixir verifier asserts these exact rows and timestamps.
var DBRows = []SeedRow{
	{
		Alias:       "gh",
		OriginalURL: "https://github.com",
		Tags:        "dev,git",
		VisitCount:  3,
		InsertedAt:  "2026-01-01T00:00:00",
		UpdatedAt:   "2026-01-01T00:00:00",
	},
	{
		Alias:       "hex",
		OriginalURL: "https://hex.pm",
		Tags:        "elixir,package",
		VisitCount:  1,
		InsertedAt:  "2026-01-02T03:04:05",
		UpdatedAt:   "2026-01-02T03:04:05",
	},
	{
		Alias:       "old",
		OriginalURL: "https://old.example",
		Tags:        "gone",
		VisitCount:  0,
		InsertedAt:  "2026-01-01T00:00:00",
		UpdatedAt:   "2026-03-01T12:00:00",
		DeletedAt:   "2026-03-01T12:00:00",
	},
	{
		Alias:       "uni",
		OriginalURL: "https://example.com/日本語?q=✓",
		Tags:        "unicode",
		VisitCount:  7,
		InsertedAt:  "2026-02-01T00:00:00",
		UpdatedAt:   "2026-02-02T03:04:05",
	},
}

// Generate writes go_db.sqlite3, go_crypto.json, and go_hrana.json to outDir.
func Generate(outDir string) error {
	if outDir == "" {
		return fmt.Errorf("compat: output directory is required")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}

	if err := generateDB(filepath.Join(outDir, "go_db.sqlite3")); err != nil {
		return err
	}
	crypto, err := buildCrypto()
	if err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(outDir, "go_crypto.json"), crypto); err != nil {
		return err
	}
	hrana, err := buildHrana()
	if err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(outDir, "go_hrana.json"), hrana); err != nil {
		return err
	}
	return nil
}

func generateDB(path string) error {
	// Remove stale sidecar files so regenerating into an existing directory
	// always produces a self-contained database.
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := os.Remove(path + suffix); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove stale %s: %w", path+suffix, err)
		}
	}

	fixedNow := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	st, err := store.Open(path, store.WithNow(func() time.Time { return fixedNow }))
	if err != nil {
		return fmt.Errorf("open compat database: %w", err)
	}

	ctx := context.Background()
	for _, row := range DBRows {
		insertedAt, err := store.ParseTime(row.InsertedAt)
		if err != nil {
			_ = st.Close()
			return fmt.Errorf("parse inserted_at for %s: %w", row.Alias, err)
		}
		updatedAt, err := store.ParseTime(row.UpdatedAt)
		if err != nil {
			_ = st.Close()
			return fmt.Errorf("parse updated_at for %s: %w", row.Alias, err)
		}
		var deletedAt *time.Time
		if row.DeletedAt != "" {
			parsed, err := store.ParseTime(row.DeletedAt)
			if err != nil {
				_ = st.Close()
				return fmt.Errorf("parse deleted_at for %s: %w", row.Alias, err)
			}
			deletedAt = &parsed
		}
		if _, err := st.UpsertSyncedLink(ctx, store.SyncedLink{
			ShortAlias:  row.Alias,
			OriginalURL: row.OriginalURL,
			Tags:        row.Tags,
			VisitCount:  row.VisitCount,
			InsertedAt:  insertedAt,
			UpdatedAt:   updatedAt,
			DeletedAt:   deletedAt,
		}); err != nil {
			_ = st.Close()
			return fmt.Errorf("seed %s: %w", row.Alias, err)
		}
	}

	if err := st.Close(); err != nil {
		return fmt.Errorf("close compat database: %w", err)
	}
	return nil
}

func buildCrypto() (CryptoOutput, error) {
	key := turso.DeriveKey(Passphrase)

	specs := []struct {
		name      string
		alias     string
		field     string
		plaintext string
	}{
		{name: "url", alias: "gh", field: "original_url", plaintext: "https://example.com/a?b=1&c=2"},
		{name: "tags", alias: "gh", field: "tags", plaintext: "dev,go"},
		{name: "unicode_url", alias: "uni", field: "original_url", plaintext: "https://example.com/日本語?q=✓"},
		{name: "unicode_tags", alias: "uni", field: "tags", plaintext: "café,東京"},
		{name: "empty", alias: "gh", field: "original_url", plaintext: ""},
	}

	fields := make([]CryptoField, 0, len(specs))
	for _, spec := range specs {
		aad := spec.alias + ":" + spec.field
		envelope, err := turso.EncryptField(spec.plaintext, key, aad)
		if err != nil {
			return CryptoOutput{}, fmt.Errorf("encrypt %s: %w", spec.name, err)
		}
		fields = append(fields, CryptoField{
			Name:      spec.name,
			Alias:     spec.alias,
			Field:     spec.field,
			AAD:       aad,
			Plaintext: spec.plaintext,
			Envelope:  envelope,
		})
	}

	return CryptoOutput{
		Passphrase:    Passphrase,
		Salt:          Salt,
		DerivedKeyHex: hex.EncodeToString(key),
		Fields:        fields,
	}, nil
}

func buildHrana() (HranaOutput, error) {
	statements := []turso.Statement{
		{SQL: "SELECT 1"},
		{
			SQL: "INSERT INTO links (short_alias, original_url, tags, visit_count, inserted_at, updated_at, deleted_at) VALUES (?, ?, ?, ?, ?, ?, ?)",
			Args: []any{
				"gh", "https://example.com/a?b=1&c=2", "dev,go", 5,
				"2026-01-01T00:00:00", "2026-01-02T00:00:00", nil,
			},
		},
		{SQL: "UPDATE links SET visit_count = ? WHERE short_alias = ?", Args: []any{-7, "gh"}},
		{SQL: "SELECT ?, ?", Args: []any{1.5, "日本語"}},
	}

	request, err := turso.BuildRequests(statements)
	if err != nil {
		return HranaOutput{}, fmt.Errorf("build hrana request: %w", err)
	}

	encodedStatements := make([]HranaStatement, 0, len(statements))
	for _, stmt := range statements {
		args := make([]any, 0, len(stmt.Args))
		args = append(args, stmt.Args...)
		encodedStatements = append(encodedStatements, HranaStatement{SQL: stmt.SQL, Args: args})
	}
	return HranaOutput{Statements: encodedStatements, Request: request}, nil
}

func writeJSON(path string, value any) error {
	file, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("create %s: %w", path, err)
	}
	enc := json.NewEncoder(file)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(value); err != nil {
		_ = file.Close()
		return fmt.Errorf("encode %s: %w", path, err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close %s: %w", path, err)
	}
	return nil
}
