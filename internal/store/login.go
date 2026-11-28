//nolint:unused // M8 stub: the tests call it; the implementation drops this directive
package store

import (
	"context"
	"errors"
)

// LoginMode says how the web UI logs in (docs/api.md "Login").
type LoginMode string

const (
	// LoginUnset means no login was ever saved. The API reports it as
	// "setup" (no server yet) or "apikey" (servers exist).
	LoginUnset LoginMode = ""
	// LoginPassword means a user name and password hash are stored.
	LoginPassword LoginMode = "password"
	// LoginOff means the web UI needs no login.
	LoginOff LoginMode = "off"
)

// LoginSettings is the stored login. PasswordHash is the encoded hash
// (internal/api/password.go); the store never sees a plain password.
// Username and PasswordHash are empty unless Mode is LoginPassword.
type LoginSettings struct {
	Mode         LoginMode
	Username     string
	PasswordHash string
}

// Settings keys of the login (docs/ui-integration.md "M8").
const (
	keyLogin         = "login"
	keySessionSecret = "session_secret"
)

var errNotImplemented = errors.New("not implemented")

// Login returns the stored login. Nothing stored: LoginSettings{} (Mode
// LoginUnset) and no error.
func (s *Store) Login(ctx context.Context) (LoginSettings, error) {
	return LoginSettings{}, errNotImplemented
}

// SetLogin stores l and replaces the session secret with a new random one
// in the same transaction, so every session minted under the old secret
// ends. Mode must be LoginPassword (with a non-empty Username and
// PasswordHash) or LoginOff (Username and PasswordHash are dropped);
// anything else is an error (the API validates before it calls this).
func (s *Store) SetLogin(ctx context.Context, l LoginSettings) error {
	return errNotImplemented
}

// SetupLogin stores l like SetLogin, but only while no login is stored
// and no server exists (the first-run setup); otherwise it changes nothing
// and returns ErrConflict. The check and the write are one transaction,
// so of two concurrent calls only one succeeds.
func (s *Store) SetupLogin(ctx context.Context, l LoginSettings) error {
	return errNotImplemented
}

// SessionSecret returns the secret that session cookies are keyed with:
// 64 lower-case hex characters (32 bytes from crypto/rand). The first call
// creates it; concurrent first calls return the same secret (as
// SabnzbdKey).
func (s *Store) SessionSecret(ctx context.Context) (string, error) {
	return "", errNotImplemented
}
