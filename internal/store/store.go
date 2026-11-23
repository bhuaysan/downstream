//nolint:unused // Contract stub: the tests written next use it; the implementation removes this line.
package store

import (
	"context"
	"database/sql"
	"errors"

	_ "modernc.org/sqlite" // registers the pure-Go "sqlite" driver
)

var (
	// ErrNotFound means no row matched the given id or name.
	ErrNotFound = errors.New("store: not found")
	// ErrConflict means the change would break a rule of the data: a
	// duplicate category name, or moving or finishing a job that already
	// left the queue.
	ErrConflict = errors.New("store: conflict")
)

// errNotImplemented is returned by the API stubs until the package is
// implemented.
var errNotImplemented = errors.New("store: not implemented")

// Store is the SQLite database. Its methods are safe for concurrent use.
type Store struct {
	db *sql.DB
}

// Open opens or creates the database file at path and applies every
// pending migration, each in its own transaction. It sets
// journal_mode=WAL, synchronous=NORMAL, foreign_keys=ON and
// busy_timeout=5000 on every connection. A new file is created with mode
// 0600 because it holds server passwords.
//
// Open fails, without changing the file, when the database has a higher
// user_version than the newest embedded migration (a newer Downstream
// wrote it).
func Open(ctx context.Context, path string) (*Store, error) {
	return nil, errNotImplemented
}

// Close closes the database.
func (s *Store) Close() error {
	return errNotImplemented
}
