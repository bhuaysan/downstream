package api

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
)

// Password hashing for the web UI login (docs/api.md "Login",
// docs/ui-integration.md "M8"). PBKDF2-SHA256 from the standard library
// (crypto/pbkdf2), encoded as
//
//	pbkdf2-sha256$<iterations>$<base64 raw std salt>$<base64 raw std key>
//
// with a 16-byte salt from crypto/rand and a 32-byte key.
const (
	passwordIterations = 600_000
	passwordSaltLen    = 16
	passwordKeyLen     = 32
	passwordScheme     = "pbkdf2-sha256" //nolint:gosec // G101: a scheme name, not a credential

	// minPasswordLen and maxPasswordLen bound the password in bytes. The
	// upper bound caps the hashing work per login attempt.
	minPasswordLen = 8
	maxPasswordLen = 256
	// maxUsernameLen bounds the trimmed user name in characters (runes).
	maxUsernameLen = 64
)

// maxPasswordIterations caps the iteration count read from a stored value.
const maxPasswordIterations = 10_000_000

// hashPassword returns the encoded hash of password with a fresh salt and
// passwordIterations.
func hashPassword(password string) (string, error) {
	return hashPasswordWith(password, passwordIterations)
}

// hashPasswordWith is hashPassword with the given iteration count. Tests
// use a low count to seed stored hashes quickly; checkPassword reads the
// count from the value.
func hashPasswordWith(password string, iterations int) (string, error) {
	salt := make([]byte, passwordSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate salt: %w", err)
	}
	key, err := pbkdf2.Key(sha256.New, password, salt, iterations, passwordKeyLen)
	if err != nil {
		return "", fmt.Errorf("derive key: %w", err)
	}
	return passwordScheme + "$" + strconv.Itoa(iterations) + "$" +
		base64.RawStdEncoding.EncodeToString(salt) + "$" +
		base64.RawStdEncoding.EncodeToString(key), nil
}

// checkPassword reports whether password matches encoded, a value from
// hashPassword. The iteration count is read from encoded. A malformed
// value, another scheme, or an iteration count outside 1..10 000 000
// never matches. The key comparison is constant-time.
func checkPassword(encoded, password string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 || parts[0] != passwordScheme {
		return false
	}
	iterations, err := strconv.Atoi(parts[1])
	if err != nil || iterations < 1 || iterations > maxPasswordIterations {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[2])
	if err != nil {
		return false
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[3])
	if err != nil || len(want) == 0 {
		return false
	}
	got, err := pbkdf2.Key(sha256.New, password, salt, iterations, len(want))
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(got, want) == 1
}
