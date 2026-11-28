package api

// Tests for the password hash (docs/api.md "Login", docs/ui-integration.md
// "M8: user name and password", password.go): PBKDF2-SHA256 encoded as
//
//	pbkdf2-sha256$<iterations>$<base64 raw std salt>$<base64 raw std key>
//
// with a 16-byte salt and a 32-byte key. Expected keys are derived here with
// crypto/pbkdf2, not with production helpers.

import (
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/base64"
	"strconv"
	"strings"
	"testing"
)

// encodePassword builds an encoded value the way the format is specified.
func encodePassword(t *testing.T, scheme string, iterations int, salt []byte, password string, keyLen int) string {
	t.Helper()
	// pbkdf2.Key does not reject iterations below 1; it behaves as 1.
	key, err := pbkdf2.Key(sha256.New, password, salt, max(iterations, 1), keyLen)
	if err != nil {
		t.Fatalf("pbkdf2.Key: %v", err)
	}
	return scheme + "$" + strconv.Itoa(iterations) + "$" +
		base64.RawStdEncoding.EncodeToString(salt) + "$" +
		base64.RawStdEncoding.EncodeToString(key)
}

func testSalt() []byte {
	salt := make([]byte, 16)
	for i := range salt {
		salt[i] = byte(i + 1)
	}
	return salt
}

// parseEncoded splits a stored hash and fails unless it has the documented
// four fields.
func parseEncoded(t *testing.T, encoded string) (scheme string, iterations int, salt, key []byte) {
	t.Helper()
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 {
		t.Fatalf("hash %q has %d fields separated by $, want 4", encoded, len(parts))
	}
	iterations, err := strconv.Atoi(parts[1])
	if err != nil {
		t.Fatalf("iterations %q: %v", parts[1], err)
	}
	salt, err = base64.RawStdEncoding.DecodeString(parts[2])
	if err != nil {
		t.Fatalf("salt %q is not raw std base64: %v", parts[2], err)
	}
	key, err = base64.RawStdEncoding.DecodeString(parts[3])
	if err != nil {
		t.Fatalf("key %q is not raw std base64: %v", parts[3], err)
	}
	return parts[0], iterations, salt, key
}

func TestHashPasswordWithFormat(t *testing.T) {
	tests := []struct {
		name       string
		password   string
		iterations int
	}{
		{name: "ascii", password: "correct horse battery", iterations: 1000},
		{name: "one iteration", password: "password", iterations: 1},
		{name: "unicode", password: "pässwörd-日本語-🔑", iterations: 1000},
		{name: "256 bytes", password: strings.Repeat("x", 256), iterations: 1000},
		{name: "with dollar signs", password: "a$b$c$d$e$f$g$h", iterations: 1000},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			encoded, err := hashPasswordWith(tt.password, tt.iterations)
			if err != nil {
				t.Fatalf("hashPasswordWith: %v", err)
			}
			scheme, iterations, salt, key := parseEncoded(t, encoded)
			if scheme != "pbkdf2-sha256" {
				t.Errorf("scheme = %q, want pbkdf2-sha256", scheme)
			}
			if iterations != tt.iterations {
				t.Errorf("iterations = %d, want %d", iterations, tt.iterations)
			}
			if len(salt) != 16 {
				t.Errorf("salt is %d bytes, want 16", len(salt))
			}
			if len(key) != 32 {
				t.Errorf("key is %d bytes, want 32", len(key))
			}
			if strings.Contains(encoded, "=") {
				t.Errorf("hash %q has base64 padding, want raw std base64", encoded)
			}
			// The key is PBKDF2-HMAC-SHA256 of the password with that salt.
			want, err := pbkdf2.Key(sha256.New, tt.password, salt, tt.iterations, 32)
			if err != nil {
				t.Fatalf("pbkdf2.Key: %v", err)
			}
			if string(key) != string(want) {
				t.Errorf("key is not PBKDF2-HMAC-SHA256(password, salt, %d, 32)", tt.iterations)
			}
			if !checkPassword(encoded, tt.password) {
				t.Error("checkPassword rejects the password the hash was made from")
			}
		})
	}
}

// docs/api.md "Login": 600 000 iterations, 16-byte random salt.
func TestHashPasswordUsesDocumentedIterations(t *testing.T) {
	const password = "correct horse battery"
	encoded, err := hashPassword(password)
	if err != nil {
		t.Fatalf("hashPassword: %v", err)
	}
	if !strings.HasPrefix(encoded, "pbkdf2-sha256$600000$") {
		t.Errorf("hash %q does not start with pbkdf2-sha256$600000$", encoded)
	}
	_, _, salt, key := parseEncoded(t, encoded)
	if len(salt) != 16 || len(key) != 32 {
		t.Errorf("salt is %d bytes and key %d bytes, want 16 and 32", len(salt), len(key))
	}
	if !checkPassword(encoded, password) {
		t.Error("checkPassword rejects the password of a hashPassword value")
	}
	if checkPassword(encoded, password+"x") {
		t.Error("checkPassword accepts a wrong password")
	}
}

func TestCheckPassword(t *testing.T) {
	const password = "correct horse battery"
	encoded, err := hashPasswordWith(password, 1000)
	if err != nil {
		t.Fatalf("hashPasswordWith: %v", err)
	}
	tests := []struct {
		name     string
		password string
		want     bool
	}{
		{name: "right password", password: password, want: true},
		{name: "wrong password", password: "wrong horse battery", want: false},
		{name: "empty password", password: "", want: false},
		{name: "prefix of the password", password: password[:len(password)-1], want: false},
		{name: "password plus a character", password: password + "!", want: false},
		{name: "other case", password: strings.ToUpper(password), want: false},
		{name: "surrounding space", password: " " + password, want: false},
		{name: "the hash itself", password: encoded, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := checkPassword(encoded, tt.password); got != tt.want {
				t.Errorf("checkPassword(hash, %q) = %v, want %v", tt.password, got, tt.want)
			}
		})
	}

	t.Run("unicode password round trip", func(t *testing.T) {
		const uni = "pässwörd-日本語-🔑"
		h, err := hashPasswordWith(uni, 1000)
		if err != nil {
			t.Fatalf("hashPasswordWith: %v", err)
		}
		if !checkPassword(h, uni) {
			t.Error("unicode password does not match its hash")
		}
		if checkPassword(h, "passwörd-日本語-🔑") {
			t.Error("a different unicode password matches")
		}
	})
}

// A fresh 16-byte random salt per hash: two hashes of one password differ.
func TestHashPasswordSaltsDiffer(t *testing.T) {
	const password = "correct horse battery"
	seen := map[string]bool{}
	salts := map[string]bool{}
	for range 5 {
		encoded, err := hashPasswordWith(password, 1000)
		if err != nil {
			t.Fatalf("hashPasswordWith: %v", err)
		}
		if seen[encoded] {
			t.Fatalf("hash %q was produced twice", encoded)
		}
		seen[encoded] = true
		_, _, salt, _ := parseEncoded(t, encoded)
		salts[string(salt)] = true
		if !checkPassword(encoded, password) {
			t.Errorf("hash %q does not match its password", encoded)
		}
	}
	if len(salts) != 5 {
		t.Errorf("%d distinct salts in 5 hashes, want 5", len(salts))
	}
}

// password.go checkPassword: "The iteration count is read from encoded." A
// value made with another count than passwordIterations still matches.
func TestCheckPasswordReadsIterationsFromValue(t *testing.T) {
	const password = "correct horse battery"
	salt := testSalt()
	for _, iterations := range []int{1, 2, 1000, 4096} {
		t.Run(strconv.Itoa(iterations), func(t *testing.T) {
			encoded := encodePassword(t, "pbkdf2-sha256", iterations, salt, password, 32)
			if !checkPassword(encoded, password) {
				t.Errorf("checkPassword rejects a correct value with %d iterations", iterations)
			}
			if checkPassword(encoded, "wrong horse battery") {
				t.Errorf("checkPassword accepts a wrong password with %d iterations", iterations)
			}
		})
	}
	// The same key stored under another count does not match: the count is used.
	encoded := encodePassword(t, "pbkdf2-sha256", 1000, salt, password, 32)
	changed := strings.Replace(encoded, "$1000$", "$1001$", 1)
	if checkPassword(changed, password) {
		t.Error("checkPassword accepts a key stored with the wrong iteration count")
	}
}

// password.go: "A malformed value, another scheme, or an iteration count
// outside 1..10 000 000 never matches."
func TestCheckPasswordRejectsMalformedValues(t *testing.T) {
	const password = "correct horse battery"
	salt := testSalt()
	good := encodePassword(t, "pbkdf2-sha256", 1000, salt, password, 32)
	parts := strings.Split(good, "$")
	saltB64, keyB64 := parts[2], parts[3]

	tests := []struct {
		name    string
		encoded string
	}{
		{name: "empty", encoded: ""},
		{name: "garbage", encoded: "garbage"},
		{name: "plain password", encoded: password},
		{name: "scheme only", encoded: "pbkdf2-sha256"},
		{name: "two fields", encoded: "pbkdf2-sha256$1000"},
		{name: "three fields", encoded: "pbkdf2-sha256$1000$" + saltB64},
		{name: "five fields", encoded: good + "$extra"},
		{name: "empty fields", encoded: "$$$"},
		{name: "empty scheme", encoded: "$1000$" + saltB64 + "$" + keyB64},
		// Another scheme with otherwise valid fields, also one that really
		// matches the PBKDF2 key.
		{name: "other scheme name", encoded: "argon2id$1000$" + saltB64 + "$" + keyB64},
		{name: "pbkdf2-sha1 scheme name", encoded: "pbkdf2-sha1$1000$" + saltB64 + "$" + keyB64},
		{name: "scheme in upper case", encoded: "PBKDF2-SHA256$1000$" + saltB64 + "$" + keyB64},
		{name: "scheme with a suffix", encoded: "pbkdf2-sha256x$1000$" + saltB64 + "$" + keyB64},
		{name: "iterations zero", encoded: encodePassword(t, "pbkdf2-sha256", 0, salt, password, 32)},
		{name: "iterations negative", encoded: encodePassword(t, "pbkdf2-sha256", -1, salt, password, 32)},
		{name: "iterations not a number", encoded: "pbkdf2-sha256$many$" + saltB64 + "$" + keyB64},
		{name: "iterations empty", encoded: "pbkdf2-sha256$$" + saltB64 + "$" + keyB64},
		{name: "iterations with a suffix", encoded: "pbkdf2-sha256$1000x$" + saltB64 + "$" + keyB64},
		{name: "iterations with a fraction", encoded: "pbkdf2-sha256$1000.0$" + saltB64 + "$" + keyB64},
		{name: "iterations overflow int64", encoded: "pbkdf2-sha256$99999999999999999999$" + saltB64 + "$" + keyB64},
		{name: "salt is not base64", encoded: "pbkdf2-sha256$1000$!!!!$" + keyB64},
		{name: "key is not base64", encoded: "pbkdf2-sha256$1000$" + saltB64 + "$!!!!"},
		{name: "salt with padding", encoded: "pbkdf2-sha256$1000$" + base64.StdEncoding.EncodeToString(salt) + "$" + keyB64},
		{name: "key with padding", encoded: "pbkdf2-sha256$1000$" + saltB64 + "$" + base64.StdEncoding.EncodeToString(mustKey(t, salt, password))},
		{name: "empty key", encoded: "pbkdf2-sha256$1000$" + saltB64 + "$"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if checkPassword(tt.encoded, password) {
				t.Errorf("checkPassword(%q, password) = true, want false", tt.encoded)
			}
			if checkPassword(tt.encoded, "") {
				t.Errorf("checkPassword(%q, \"\") = true, want false", tt.encoded)
			}
		})
	}

	// Control: the unmodified value matches, so the cases above fail because
	// of their defect and not because of the helper.
	if !checkPassword(good, password) {
		t.Fatalf("control value %q does not match", good)
	}
}

func mustKey(t *testing.T, salt []byte, password string) []byte {
	t.Helper()
	key, err := pbkdf2.Key(sha256.New, password, salt, 1000, 32)
	if err != nil {
		t.Fatalf("pbkdf2.Key: %v", err)
	}
	return key
}

// An iteration count above 10 000 000 is refused before any work is done:
// the stored value cannot make a login burn CPU for minutes. The value is
// computed with the real count, so only the bound can make it fail. It takes
// a few seconds.
func TestCheckPasswordRejectsTooManyIterations(t *testing.T) {
	if testing.Short() {
		t.Skip("derives a 10 000 001 iteration key")
	}
	const password = "correct horse battery"
	encoded := encodePassword(t, "pbkdf2-sha256", 10_000_001, testSalt(), password, 32)
	if checkPassword(encoded, password) {
		t.Error("checkPassword accepts 10 000 001 iterations, want the upper bound of 10 000 000")
	}
}
