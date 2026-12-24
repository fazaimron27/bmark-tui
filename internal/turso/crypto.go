package turso

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"strings"

	"golang.org/x/crypto/argon2"

	"github.com/fazaimron27/bmark-tui/internal/errs"
)

const (
	cryptoPrefix  = "bm1:"
	cryptoIVSize  = 12
	cryptoTagSize = 16
	// cryptoSalt stays unchanged from the Elixir implementation so existing
	// encrypted remote databases remain readable by both tools.
	cryptoSalt = "bmark.turso.sync/v1"

	// Argon2id parameters pinned to match Bmark.Turso.Crypto.derive_key/1:
	// t=3, m=64 MiB (argon2_elixir m_cost=16 => 2^16 KiB), p=1, hashlen=32.
	argon2Time    = 3
	argon2Memory  = 64 * 1024
	argon2Threads = 1
	argon2KeyLen  = 32
)

// DeriveKey derives the 32-byte encryption key from passphrase exactly like
// Bmark.Turso.Crypto.derive_key/1.
//
// Compatibility quirk (do not "simplify" this): Argon2.Base.hash_password/3
// with format: :raw_hash returns a 64-character lowercase hex string, and the
// Elixir implementation SHA-256s that ASCII hex text rather than the raw
// Argon2 bytes. The final key is therefore
//
//	SHA256(lowercase_hex(argon2.IDKey(passphrase, salt, 3, 64 MiB, 1, 32)))
//
// Changing this breaks every existing encrypted remote. The format is versioned
// by the bm1: envelope prefix and may only change with a bm2: migration.
func DeriveKey(passphrase string) []byte {
	raw := argon2.IDKey([]byte(passphrase), []byte(cryptoSalt),
		argon2Time, argon2Memory, argon2Threads, argon2KeyLen)
	hexDigest := hex.EncodeToString(raw)
	sum := sha256.Sum256([]byte(hexDigest))
	return sum[:]
}

// IsEncrypted reports whether value carries the bm1: envelope prefix.
func IsEncrypted(value string) bool {
	return strings.HasPrefix(value, cryptoPrefix)
}

// EncryptField encrypts a non-empty cleartext field as
// "bm1:" + base64(iv12 || tag16 || ciphertext) using AES-256-GCM. Empty
// strings pass through unchanged. key must be a 32-byte key from DeriveKey.
func EncryptField(value string, key []byte, aad string) (string, error) {
	if value == "" {
		return value, nil
	}
	if len(key) != 32 {
		return "", fmt.Errorf("turso: encryption key must be 32 bytes")
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return "", fmt.Errorf("turso: create cipher: %w", err)
	}
	gcm, err := cipher.NewGCMWithNonceSize(block, cryptoIVSize)
	if err != nil {
		return "", fmt.Errorf("turso: create gcm: %w", err)
	}

	iv := make([]byte, cryptoIVSize)
	if _, err := io.ReadFull(rand.Reader, iv); err != nil {
		return "", fmt.Errorf("turso: generate iv: %w", err)
	}

	sealed := gcm.Seal(nil, iv, []byte(value), []byte(aad))
	if len(sealed) < cryptoTagSize {
		return "", fmt.Errorf("turso: unexpected gcm output")
	}
	ciphertext := sealed[:len(sealed)-cryptoTagSize]
	tag := sealed[len(sealed)-cryptoTagSize:]

	payload := make([]byte, 0, len(iv)+len(tag)+len(ciphertext))
	payload = append(payload, iv...)
	payload = append(payload, tag...)
	payload = append(payload, ciphertext...)
	return cryptoPrefix + base64.StdEncoding.EncodeToString(payload), nil
}

// DecryptField decrypts a bm1: envelope. Cleartext and empty values pass
// through unchanged. Malformed envelopes, bad base64, truncated payloads, wrong
// keys, wrong AADs, and tampered ciphertext/tags all return
// errs.ErrDecryptionFailed without exposing partial plaintext.
func DecryptField(value string, key []byte, aad string) (string, error) {
	if value == "" || !IsEncrypted(value) {
		return value, nil
	}
	if len(key) != 32 {
		return "", errs.ErrDecryptionFailed
	}

	encoded := strings.TrimPrefix(value, cryptoPrefix)
	payload, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil {
		return "", errs.ErrDecryptionFailed
	}
	if len(payload) < cryptoIVSize+cryptoTagSize {
		return "", errs.ErrDecryptionFailed
	}

	iv := payload[:cryptoIVSize]
	tag := payload[cryptoIVSize : cryptoIVSize+cryptoTagSize]
	ciphertext := payload[cryptoIVSize+cryptoTagSize:]

	block, err := aes.NewCipher(key)
	if err != nil {
		return "", errs.ErrDecryptionFailed
	}
	gcm, err := cipher.NewGCMWithNonceSize(block, cryptoIVSize)
	if err != nil {
		return "", errs.ErrDecryptionFailed
	}

	// Go's Open expects ciphertext||tag; the wire layout is iv||tag||ciphertext.
	sealed := make([]byte, 0, len(ciphertext)+len(tag))
	sealed = append(sealed, ciphertext...)
	sealed = append(sealed, tag...)
	plaintext, err := gcm.Open(nil, iv, sealed, []byte(aad))
	if err != nil {
		return "", errs.ErrDecryptionFailed
	}
	return string(plaintext), nil
}

var encryptedFields = []string{"original_url", "tags"}

// LinkAAD returns the GCM associated data binding a field to its alias.
func LinkAAD(shortAlias, field string) string {
	return shortAlias + ":" + field
}

// EncryptLink returns a copy of a string-keyed link map with original_url and
// tags encrypted. With a nil key the link is returned unchanged. Present nil
// or empty values pass through; absent keys stay absent; unrelated keys are
// preserved.
func EncryptLink(link map[string]any, key []byte) (map[string]any, error) {
	out := cloneMap(link)
	if key == nil {
		return out, nil
	}

	alias := mapString(link, "short_alias")
	for _, field := range encryptedFields {
		value, ok := out[field]
		if !ok || value == nil {
			continue
		}
		cleartext, ok := value.(string)
		if !ok {
			return nil, fmt.Errorf("turso: field %s must be a string", field)
		}
		encrypted, err := EncryptField(cleartext, key, LinkAAD(alias, field))
		if err != nil {
			return nil, err
		}
		out[field] = encrypted
	}
	return out, nil
}

// DecryptLink returns a copy of a link map with encrypted original_url/tags
// decrypted. Mixed-state rules:
//
//   - key present + bm1: field -> decrypt (ErrDecryptionFailed on failure);
//   - key present + cleartext -> pass through (legacy row; sync re-encrypts it);
//   - key absent + bm1: field -> ErrRemoteEncrypted;
//   - key absent + cleartext -> pass through;
//   - absent field key stays absent; nil values pass through.
//
// Fields are processed in order original_url, then tags, aborting on the first
// error.
func DecryptLink(link map[string]any, key []byte) (map[string]any, error) {
	out := cloneMap(link)
	alias := mapString(link, "short_alias")

	for _, field := range encryptedFields {
		value, ok := out[field]
		if !ok || value == nil {
			continue
		}
		text, ok := value.(string)
		if !ok {
			return nil, errs.ErrDecryptionFailed
		}
		if key == nil {
			if IsEncrypted(text) {
				return nil, errs.ErrRemoteEncrypted
			}
			continue
		}
		decrypted, err := DecryptField(text, key, LinkAAD(alias, field))
		if err != nil {
			return nil, err
		}
		out[field] = decrypted
	}
	return out, nil
}

func cloneMap(link map[string]any) map[string]any {
	out := make(map[string]any, len(link))
	for k, v := range link {
		out[k] = v
	}
	return out
}

func mapString(link map[string]any, key string) string {
	value, _ := link[key].(string)
	return value
}
