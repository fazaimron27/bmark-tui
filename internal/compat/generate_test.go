package compat

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fazaimron27/bmark-tui/internal/store"
	"github.com/fazaimron27/bmark-tui/internal/turso"
)

const pinnedKeyHex = "fedc04bbc65cc6f97549b25678e6149467fcd80636d215a55f37f0c1da7cc975"

func TestGenerate(t *testing.T) {
	t.Parallel()

	outDir := t.TempDir()
	if err := Generate(outDir); err != nil {
		t.Fatalf("Generate() error = %v", err)
	}

	t.Run("database is self-contained and has expected rows", func(t *testing.T) {
		for _, suffix := range []string{"-wal", "-shm"} {
			if _, err := os.Stat(filepath.Join(outDir, "go_db.sqlite3") + suffix); !os.IsNotExist(err) {
				t.Fatalf("unexpected sidecar go_db.sqlite3%s (err=%v)", suffix, err)
			}
		}

		st, err := store.Open(filepath.Join(outDir, "go_db.sqlite3"))
		if err != nil {
			t.Fatalf("store.Open() error = %v", err)
		}
		t.Cleanup(func() { _ = st.Close() })

		links, err := st.ListAllForSync(context.Background())
		if err != nil {
			t.Fatalf("ListAllForSync() error = %v", err)
		}
		if len(links) != len(DBRows) {
			t.Fatalf("rows = %d, want %d", len(links), len(DBRows))
		}
		for i, want := range DBRows {
			got := links[i]
			if got.ShortAlias != want.Alias || got.OriginalURL != want.OriginalURL || got.Tags != want.Tags || got.VisitCount != want.VisitCount {
				t.Errorf("row %d = %#v, want %#v", i, got, want)
			}
			if store.FormatTime(got.InsertedAt) != want.InsertedAt || store.FormatTime(got.UpdatedAt) != want.UpdatedAt {
				t.Errorf("row %d timestamps = %s/%s, want %s/%s", i,
					store.FormatTime(got.InsertedAt), store.FormatTime(got.UpdatedAt),
					want.InsertedAt, want.UpdatedAt)
			}
			if want.DeletedAt == "" {
				if got.DeletedAt != nil {
					t.Errorf("row %d deleted_at = %v, want nil", i, got.DeletedAt)
				}
			} else if got.DeletedAt == nil || store.FormatTime(*got.DeletedAt) != want.DeletedAt {
				t.Errorf("row %d deleted_at = %v, want %s", i, got.DeletedAt, want.DeletedAt)
			}
		}
	})

	t.Run("crypto envelopes use pinned key and decrypt", func(t *testing.T) {
		var output CryptoOutput
		readJSON(t, filepath.Join(outDir, "go_crypto.json"), &output)
		if output.Passphrase != Passphrase || output.Salt != Salt {
			t.Fatalf("passphrase/salt = %q/%q", output.Passphrase, output.Salt)
		}
		if output.DerivedKeyHex != pinnedKeyHex {
			t.Fatalf("derived key = %s, want %s", output.DerivedKeyHex, pinnedKeyHex)
		}
		key, err := hex.DecodeString(output.DerivedKeyHex)
		if err != nil {
			t.Fatalf("decode key: %v", err)
		}
		if len(output.Fields) != 5 {
			t.Fatalf("fields = %d, want 5", len(output.Fields))
		}
		seen := make(map[string]bool)
		for _, field := range output.Fields {
			if field.AAD != field.Alias+":"+field.Field {
				t.Errorf("%s AAD = %q", field.Name, field.AAD)
			}
			if field.Plaintext == "" {
				if field.Envelope != "" {
					t.Errorf("%s envelope = %q, want empty passthrough", field.Name, field.Envelope)
				}
				continue
			}
			if !turso.IsEncrypted(field.Envelope) {
				t.Errorf("%s envelope = %q, missing bm1: prefix", field.Name, field.Envelope)
			}
			if seen[field.Envelope] {
				t.Errorf("%s reused an envelope", field.Name)
			}
			seen[field.Envelope] = true
			plaintext, err := turso.DecryptField(field.Envelope, key, field.AAD)
			if err != nil || plaintext != field.Plaintext {
				t.Errorf("%s decrypt = (%q, %v), want %q", field.Name, plaintext, err, field.Plaintext)
			}
			if _, err := turso.DecryptField(field.Envelope, key, "other:"+field.Field); err == nil {
				t.Errorf("%s decrypted with wrong AAD", field.Name)
			}
		}
	})

	t.Run("hrana request matches statements", func(t *testing.T) {
		var output HranaOutput
		dec := json.NewDecoder(bytes.NewReader(mustReadFile(t, filepath.Join(outDir, "go_hrana.json"))))
		dec.UseNumber()
		if err := dec.Decode(&output); err != nil {
			t.Fatalf("parse go_hrana.json: %v", err)
		}
		if len(output.Statements) != 4 {
			t.Fatalf("statements = %d, want 4", len(output.Statements))
		}
		statements := make([]turso.Statement, 0, len(output.Statements))
		for _, stmt := range output.Statements {
			args := make([]any, 0, len(stmt.Args))
			for _, arg := range stmt.Args {
				if number, ok := arg.(json.Number); ok {
					if strings.ContainsAny(number.String(), ".eE") {
						value, err := number.Float64()
						if err != nil {
							t.Fatalf("parse float %q: %v", number, err)
						}
						args = append(args, value)
					} else {
						value, err := number.Int64()
						if err != nil {
							t.Fatalf("parse int %q: %v", number, err)
						}
						args = append(args, value)
					}
					continue
				}
				args = append(args, arg)
			}
			statements = append(statements, turso.Statement{SQL: stmt.SQL, Args: args})
		}
		want, err := turso.BuildRequests(statements)
		if err != nil {
			t.Fatalf("BuildRequests() error = %v", err)
		}
		encodedOutput, err := turso.EncodeRequestBody(output.Request)
		if err != nil {
			t.Fatalf("EncodeRequestBody(output) error = %v", err)
		}
		encodedWant, err := turso.EncodeRequestBody(want)
		if err != nil {
			t.Fatalf("EncodeRequestBody(want) error = %v", err)
		}
		if string(encodedOutput) != string(encodedWant) {
			t.Fatalf("request body mismatch\n got: %s\nwant: %s", encodedOutput, encodedWant)
		}
		if len(output.Request.Requests) != len(output.Statements)+1 {
			t.Fatalf("request ops = %d, want %d", len(output.Request.Requests), len(output.Statements)+1)
		}
		if last := output.Request.Requests[len(output.Request.Requests)-1]; last.Type != "close" {
			t.Fatalf("last op = %#v, want close", last)
		}
	})
}

func readJSON(t *testing.T, path string, target any) {
	t.Helper()
	if err := json.Unmarshal(mustReadFile(t, path), target); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
}

func mustReadFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return data
}
