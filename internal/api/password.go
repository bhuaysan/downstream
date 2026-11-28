//nolint:unused // M8 stub: the tests call it; the implementation drops this directive
package api

import "errors"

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

var errNotImplemented = errors.New("not implemented")

// hashPassword returns the encoded hash of password with a fresh salt and
// passwordIterations.
func hashPassword(password string) (string, error) {
	return hashPasswordWith(password, passwordIterations)
}

// hashPasswordWith is hashPassword with the given iteration count. Tests
// use a low count to seed stored hashes quickly; checkPassword reads the
// count from the value.
func hashPasswordWith(password string, iterations int) (string, error) {
	return "", errNotImplemented
}

// checkPassword reports whether password matches encoded, a value from
// hashPassword. The iteration count is read from encoded. A malformed
// value, another scheme, or an iteration count outside 1..10 000 000
// never matches. The key comparison is constant-time.
func checkPassword(encoded, password string) bool {
	return false
}
