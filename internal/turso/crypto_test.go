package turso

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/fazaimron27/bmark-tui/internal/errs"
)

type cryptoFixture struct {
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
		Pass     string `json:"passphrase"`
		KeyHex   string `json:"key_hex"`
		Expected string `json:"expected"`
	} `json:"failure_cases"`
}

func loadCryptoFixture(t *testing.T) cryptoFixture {
	t.Helper()
	path := filepath.Join("..", "..", "testdata", "compat", "crypto_vectors.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var fixture cryptoFixture
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	return fixture
}

func fixtureKey(t *testing.T, fixture cryptoFixture) []byte {
	t.Helper()
	key, err := hex.DecodeString(fixture.DerivedKeyHex)
	if err != nil {
		t.Fatalf("decode derived key: %v", err)
	}
	if len(key) != 32 {
		t.Fatalf("fixture key length = %d, want 32", len(key))
	}
	return key
}

func TestDeriveKeyMatchesElixirVector(t *testing.T) {
	if testing.Short() {
		t.Skip("Argon2id vector skipped in -short")
	}
	fixture := loadCryptoFixture(t)
	if fixture.Salt != cryptoSalt {
		t.Fatalf("fixture salt = %q, want %q", fixture.Salt, cryptoSalt)
	}

	key := DeriveKey(fixture.Passphrase)
	if got := hex.EncodeToString(key); got != fixture.DerivedKeyHex {
		t.Fatalf("DeriveKey() = %s, want %s", got, fixture.DerivedKeyHex)
	}

	wrong := DeriveKey("wrong passphrase")
	if bytes.Equal(key, wrong) {
		t.Fatal("wrong passphrase produced the same key")
	}
	if got := hex.EncodeToString(wrong); got != fixture.FailureCases[0].KeyHex {
		t.Fatalf("wrong key = %s, want fixture %s", got, fixture.FailureCases[0].KeyHex)
	}
}

func TestIsEncrypted(t *testing.T) {
	t.Parallel()
	if !IsEncrypted("bm1:AAAA") {
		t.Fatal("IsEncrypted(bm1:AAAA) = false")
	}
	if IsEncrypted("https://example.com") {
		t.Fatal("IsEncrypted(cleartext) = true")
	}
	if IsEncrypted("") {
		t.Fatal("IsEncrypted(empty) = true")
	}
}

func TestEncryptDecryptFieldRoundTrip(t *testing.T) {
	fixture := loadCryptoFixture(t)
	key := fixtureKey(t, fixture)

	values := []string{
		"https://example.com/a?b=1",
		"dev,go",
		"https://example.com/日本語?q=✓",
		"café,東京",
		"a",
	}
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		aad := "gh:original_url"
		encrypted, err := EncryptField(value, key, aad)
		if err != nil {
			t.Fatalf("EncryptField(%q) error = %v", value, err)
		}
		if !IsEncrypted(encrypted) {
			t.Fatalf("envelope %q missing bm1: prefix", encrypted)
		}
		if seen[encrypted] {
			t.Fatalf("duplicate envelope %q (IV must be fresh)", encrypted)
		}
		seen[encrypted] = true

		payload, err := base64.StdEncoding.Strict().DecodeString(encrypted[len(cryptoPrefix):])
		if err != nil {
			t.Fatalf("envelope is not strict base64: %v", err)
		}
		if len(payload) < cryptoIVSize+cryptoTagSize {
			t.Fatalf("payload length = %d, want >= 28", len(payload))
		}

		decrypted, err := DecryptField(encrypted, key, aad)
		if err != nil {
			t.Fatalf("DecryptField() error = %v", err)
		}
		if decrypted != value {
			t.Fatalf("decrypted = %q, want %q", decrypted, value)
		}
	}

	if got, err := EncryptField("", key, "gh:tags"); err != nil || got != "" {
		t.Fatalf("EncryptField(empty) = (%q, %v), want (\"\", nil)", got, err)
	}
	if got, err := DecryptField("", key, "gh:tags"); err != nil || got != "" {
		t.Fatalf("DecryptField(empty) = (%q, %v), want (\"\", nil)", got, err)
	}
	if got, err := DecryptField("cleartext", key, "gh:tags"); err != nil || got != "cleartext" {
		t.Fatalf("DecryptField(cleartext) = (%q, %v)", got, err)
	}
	if _, err := EncryptField("secret", key[:16], "gh:tags"); err == nil {
		t.Fatal("EncryptField with short key error = nil")
	}
}

func TestDecryptFieldPinnedElixirVectors(t *testing.T) {
	fixture := loadCryptoFixture(t)
	key := fixtureKey(t, fixture)

	for _, field := range fixture.Fields {
		t.Run(field.Name, func(t *testing.T) {
			if field.AAD != field.Alias+":"+field.Field {
				t.Fatalf("fixture AAD = %q", field.AAD)
			}
			got, err := DecryptField(field.Envelope, key, field.AAD)
			if err != nil {
				t.Fatalf("DecryptField() error = %v", err)
			}
			if got != field.Plaintext {
				t.Fatalf("plaintext = %q, want %q", got, field.Plaintext)
			}
		})
	}

	for _, failure := range fixture.FailureCases {
		t.Run(failure.Name, func(t *testing.T) {
			failureKey, err := hex.DecodeString(failure.KeyHex)
			if err != nil {
				t.Fatalf("decode failure key: %v", err)
			}
			got, err := DecryptField(failure.Envelope, failureKey, failure.AAD)
			if !errors.Is(err, errs.ErrDecryptionFailed) {
				t.Fatalf("DecryptField() = (%q, %v), want ErrDecryptionFailed", got, err)
			}
		})
	}
}

func TestDecryptFieldCraftedEmptyCiphertext(t *testing.T) {
	fixture := loadCryptoFixture(t)
	key := fixtureKey(t, fixture)

	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatalf("aes.NewCipher: %v", err)
	}
	gcm, err := cipher.NewGCMWithNonceSize(block, cryptoIVSize)
	if err != nil {
		t.Fatalf("NewGCMWithNonceSize: %v", err)
	}
	iv := make([]byte, cryptoIVSize)
	if _, err := io.ReadFull(rand.Reader, iv); err != nil {
		t.Fatalf("rand: %v", err)
	}
	sealed := gcm.Seal(nil, iv, []byte(""), []byte("gh:tags"))
	tag := sealed[:cryptoTagSize]
	payload := append(append([]byte{}, iv...), tag...)
	envelope := cryptoPrefix + base64.StdEncoding.EncodeToString(payload)

	got, err := DecryptField(envelope, key, "gh:tags")
	if err != nil || got != "" {
		t.Fatalf("DecryptField(empty ciphertext) = (%q, %v), want (\"\", nil)", got, err)
	}
}

func TestEncryptLinkAndDecryptLink(t *testing.T) {
	fixture := loadCryptoFixture(t)
	key := fixtureKey(t, fixture)

	link := map[string]any{
		"short_alias":  "gh",
		"original_url": "https://github.com/a?b=1&c=2",
		"tags":         "dev,go",
		"visit_count":  int64(5),
		"unrelated":    "keep-me",
	}

	t.Run("nil key returns unchanged copy", func(t *testing.T) {
		encrypted, err := EncryptLink(link, nil)
		if err != nil {
			t.Fatalf("EncryptLink(nil key) error = %v", err)
		}
		if encrypted["original_url"] != link["original_url"] || encrypted["tags"] != link["tags"] {
			t.Fatalf("nil-key link changed: %#v", encrypted)
		}
		if encrypted["unrelated"] != "keep-me" {
			t.Fatalf("unrelated key lost: %#v", encrypted)
		}
	})

	t.Run("encrypts sensitive fields only and round trips", func(t *testing.T) {
		encrypted, err := EncryptLink(link, key)
		if err != nil {
			t.Fatalf("EncryptLink() error = %v", err)
		}
		if !IsEncrypted(encrypted["original_url"].(string)) || !IsEncrypted(encrypted["tags"].(string)) {
			t.Fatalf("fields not encrypted: %#v", encrypted)
		}
		if encrypted["short_alias"] != "gh" || encrypted["visit_count"] != int64(5) || encrypted["unrelated"] != "keep-me" {
			t.Fatalf("non-sensitive fields changed: %#v", encrypted)
		}
		if link["original_url"] == encrypted["original_url"] || IsEncrypted(link["original_url"].(string)) {
			t.Fatal("EncryptLink mutated its input")
		}

		decrypted, err := DecryptLink(encrypted, key)
		if err != nil {
			t.Fatalf("DecryptLink() error = %v", err)
		}
		if decrypted["original_url"] != link["original_url"] || decrypted["tags"] != link["tags"] {
			t.Fatalf("decrypted = %#v, want original values", decrypted)
		}
	})

	t.Run("absent nil and empty fields", func(t *testing.T) {
		partial := map[string]any{
			"short_alias": "x",
			"tags":        "",
			"other":       1,
		}
		encrypted, err := EncryptLink(partial, key)
		if err != nil {
			t.Fatalf("EncryptLink() error = %v", err)
		}
		if _, ok := encrypted["original_url"]; ok {
			t.Fatal("absent original_url was added")
		}
		if encrypted["tags"] != "" || encrypted["other"] != 1 {
			t.Fatalf("partial link = %#v", encrypted)
		}
		decrypted, err := DecryptLink(encrypted, key)
		if err != nil {
			t.Fatalf("DecryptLink() error = %v", err)
		}
		if _, ok := decrypted["original_url"]; ok {
			t.Fatal("absent original_url was added during decrypt")
		}

		withNil := map[string]any{"short_alias": "x", "original_url": nil, "tags": nil}
		encrypted, err = EncryptLink(withNil, key)
		if err != nil {
			t.Fatalf("EncryptLink(nil fields) error = %v", err)
		}
		if encrypted["original_url"] != nil || encrypted["tags"] != nil {
			t.Fatalf("nil fields changed: %#v", encrypted)
		}
		decrypted, err = DecryptLink(encrypted, key)
		if err != nil {
			t.Fatalf("DecryptLink(nil fields) error = %v", err)
		}
		if decrypted["original_url"] != nil || decrypted["tags"] != nil {
			t.Fatalf("nil fields changed on decrypt: %#v", decrypted)
		}
	})

	t.Run("mixed state table", func(t *testing.T) {
		encURL, err := EncryptField("https://secret.example", key, "gh:original_url")
		if err != nil {
			t.Fatalf("EncryptField: %v", err)
		}
		encTags, err := EncryptField("secret", key, "gh:tags")
		if err != nil {
			t.Fatalf("EncryptField: %v", err)
		}

		tests := []struct {
			name    string
			key     []byte
			field   string
			value   any
			want    any
			wantErr error
		}{
			{name: "key present ciphertext url", key: key, field: "original_url", value: encURL, want: "https://secret.example"},
			{name: "key present ciphertext tags", key: key, field: "tags", value: encTags, want: "secret"},
			{name: "key present cleartext url", key: key, field: "original_url", value: "https://plain.example", want: "https://plain.example"},
			{name: "key present cleartext tags", key: key, field: "tags", value: "plain", want: "plain"},
			{name: "key absent ciphertext url", key: nil, field: "original_url", value: encURL, wantErr: errs.ErrRemoteEncrypted},
			{name: "key absent ciphertext tags", key: nil, field: "tags", value: encTags, wantErr: errs.ErrRemoteEncrypted},
			{name: "key absent cleartext url", key: nil, field: "original_url", value: "https://plain.example", want: "https://plain.example"},
			{name: "key absent cleartext tags", key: nil, field: "tags", value: "plain", want: "plain"},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				row := map[string]any{"short_alias": "gh", tt.field: tt.value}
				got, err := DecryptLink(row, tt.key)
				if tt.wantErr != nil {
					if !errors.Is(err, tt.wantErr) {
						t.Fatalf("DecryptLink() error = %v, want %v", err, tt.wantErr)
					}
					return
				}
				if err != nil {
					t.Fatalf("DecryptLink() error = %v", err)
				}
				if got[tt.field] != tt.want {
					t.Fatalf("field = %#v, want %#v", got[tt.field], tt.want)
				}
			})
		}
	})

	t.Run("mixed row one encrypted one cleartext with key", func(t *testing.T) {
		encURL, err := EncryptField("https://secret.example", key, "gh:original_url")
		if err != nil {
			t.Fatalf("EncryptField: %v", err)
		}
		row := map[string]any{"short_alias": "gh", "original_url": encURL, "tags": "legacy"}
		got, err := DecryptLink(row, key)
		if err != nil {
			t.Fatalf("DecryptLink() error = %v", err)
		}
		if got["original_url"] != "https://secret.example" || got["tags"] != "legacy" {
			t.Fatalf("mixed row = %#v", got)
		}
	})

	t.Run("wrong alias AAD fails", func(t *testing.T) {
		encrypted, err := EncryptLink(link, key)
		if err != nil {
			t.Fatalf("EncryptLink: %v", err)
		}
		encrypted["short_alias"] = "other"
		if _, err := DecryptLink(encrypted, key); !errors.Is(err, errs.ErrDecryptionFailed) {
			t.Fatalf("DecryptLink(swapped alias) error = %v, want ErrDecryptionFailed", err)
		}
	})

	t.Run("field order aborts on original_url first", func(t *testing.T) {
		encTags, err := EncryptField("secret", key, "gh:tags")
		if err != nil {
			t.Fatalf("EncryptField: %v", err)
		}
		row := map[string]any{
			"short_alias":  "gh",
			"original_url": "bm1:bad-base64!!!",
			"tags":         encTags,
		}
		if _, err := DecryptLink(row, key); !errors.Is(err, errs.ErrDecryptionFailed) {
			t.Fatalf("DecryptLink() error = %v, want ErrDecryptionFailed from original_url", err)
		}
	})

	t.Run("non-string field errors", func(t *testing.T) {
		if _, err := EncryptLink(map[string]any{"short_alias": "gh", "tags": 1}, key); err == nil {
			t.Fatal("EncryptLink(non-string) error = nil")
		}
		if _, err := DecryptLink(map[string]any{"short_alias": "gh", "tags": 1}, key); !errors.Is(err, errs.ErrDecryptionFailed) {
			t.Fatalf("DecryptLink(non-string) error = %v", err)
		}
	})
}
