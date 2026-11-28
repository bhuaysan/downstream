package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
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

// Login returns the stored login. Nothing stored: LoginSettings{} (Mode
// LoginUnset) and no error.
func (s *Store) Login(ctx context.Context) (LoginSettings, error) {
	var j loginJSON
	if err := s.getSetting(ctx, keyLogin, &j); err != nil {
		return LoginSettings{}, fmt.Errorf("login: %w", err)
	}
	return LoginSettings(j), nil
}

// loginJSON is the stored form of LoginSettings.
type loginJSON struct {
	Mode         LoginMode `json:"mode"`
	Username     string    `json:"username,omitempty"`
	PasswordHash string    `json:"passwordHash,omitempty"`
}

// normalizeLogin validates l and drops the fields that its mode does not
// use.
func normalizeLogin(l LoginSettings) (LoginSettings, error) {
	switch l.Mode {
	case LoginPassword:
		if l.Username == "" || l.PasswordHash == "" {
			return LoginSettings{}, errors.New("login mode password needs a user name and a password hash")
		}
		return l, nil
	case LoginOff:
		return LoginSettings{Mode: LoginOff}, nil
	default:
		return LoginSettings{}, fmt.Errorf("login mode %q cannot be stored", l.Mode)
	}
}

// writeLogin stores l and a new session secret in tx.
func writeLogin(ctx context.Context, tx *sql.Tx, l LoginSettings) error {
	secret, err := newSessionSecret()
	if err != nil {
		return err
	}
	for key, v := range map[string]any{keyLogin: loginJSON(l), keySessionSecret: secret} {
		raw, err := json.Marshal(v)
		if err != nil {
			return fmt.Errorf("encode setting %s: %w", key, err)
		}
		if _, err := tx.ExecContext(ctx,
			"INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value",
			key, string(raw)); err != nil {
			return fmt.Errorf("write setting %s: %w", key, err)
		}
	}
	return nil
}

func newSessionSecret() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate session secret: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}

// SetLogin stores l and replaces the session secret with a new random one
// in the same transaction, so every session minted under the old secret
// ends. Mode must be LoginPassword (with a non-empty Username and
// PasswordHash) or LoginOff (Username and PasswordHash are dropped);
// anything else is an error (the API validates before it calls this).
func (s *Store) SetLogin(ctx context.Context, l LoginSettings) error {
	l, err := normalizeLogin(l)
	if err != nil {
		return fmt.Errorf("set login: %w", err)
	}
	err = inTx(ctx, s.db, func(tx *sql.Tx) error { return writeLogin(ctx, tx, l) })
	if err != nil {
		return fmt.Errorf("set login: %w", err)
	}
	return nil
}

// queryRower is what *sql.DB and *sql.Tx share.
type queryRower interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// setupOpen is SetupOpen on q (a transaction or the database).
func setupOpen(ctx context.Context, q queryRower) (bool, error) {
	var used bool
	err := q.QueryRowContext(ctx, `SELECT
		EXISTS (SELECT 1 FROM settings WHERE key <> ?)
		OR EXISTS (SELECT 1 FROM servers)
		OR EXISTS (SELECT 1 FROM indexers)
		OR EXISTS (SELECT 1 FROM jobs)
		OR EXISTS (SELECT 1 FROM search_history)
		OR EXISTS (SELECT 1 FROM categories WHERE is_default = 0)`, keySessionSecret).Scan(&used)
	if err != nil {
		return false, fmt.Errorf("check setup: %w", err)
	}
	return !used, nil
}

// SetupOpen reports whether the first-run setup may save a login without
// auth: the install is untouched, that is no login or other setting (the
// session secret aside), no server, indexer, job, search history entry or
// category besides the default one exists. Deleting every server of a used
// install does not reopen it. It is a plain read; SetupLogin checks again
// inside its transaction.
func (s *Store) SetupOpen(ctx context.Context) (bool, error) {
	open, err := setupOpen(ctx, s.db)
	if err != nil {
		return false, fmt.Errorf("setup open: %w", err)
	}
	return open, nil
}

// SetupLogin stores l like SetLogin, but only while SetupOpen holds;
// otherwise it changes nothing and returns ErrConflict. Invalid input is
// checked first: an error that is not ErrConflict. The check and the write
// are one transaction, so of two concurrent calls only one succeeds.
func (s *Store) SetupLogin(ctx context.Context, l LoginSettings) error {
	l, err := normalizeLogin(l)
	if err != nil {
		return fmt.Errorf("setup login: %w", err)
	}
	err = inTx(ctx, s.db, func(tx *sql.Tx) error {
		open, err := setupOpen(ctx, tx)
		if err != nil {
			return err
		}
		if !open {
			return ErrConflict
		}
		return writeLogin(ctx, tx, l)
	})
	if err != nil {
		return fmt.Errorf("setup login: %w", err)
	}
	return nil
}

// SessionSecret returns the secret that session cookies are keyed with:
// 64 lower-case hex characters (32 bytes from crypto/rand). The first call
// creates it; concurrent first calls return the same secret (as
// SabnzbdKey).
func (s *Store) SessionSecret(ctx context.Context) (string, error) {
	var stored string
	if err := s.getSetting(ctx, keySessionSecret, &stored); err != nil {
		return "", fmt.Errorf("session secret: %w", err)
	}
	if stored != "" {
		return stored, nil
	}
	secret, err := newSessionSecret()
	if err != nil {
		return "", fmt.Errorf("session secret: %w", err)
	}
	raw, err := json.Marshal(secret)
	if err != nil {
		return "", fmt.Errorf("encode session secret: %w", err)
	}
	var out string
	err = inTx(ctx, s.db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx,
			"INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT (key) DO NOTHING",
			keySessionSecret, string(raw)); err != nil {
			return fmt.Errorf("insert secret: %w", err)
		}
		var v string
		if err := tx.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = ?", keySessionSecret).Scan(&v); err != nil {
			return fmt.Errorf("read secret: %w", err)
		}
		if err := json.Unmarshal([]byte(v), &out); err != nil {
			return fmt.Errorf("decode secret: %w", err)
		}
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("session secret: %w", err)
	}
	return out, nil
}
