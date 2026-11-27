package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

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
	// dsn needs an absolute path: in a file: URI, a relative path such as
	// "data/downstream.db" would be read as the authority "data".
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	if err := ensureFile(path); err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	migs, err := loadMigrations()
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	// Check the version before the first pragma: switching to WAL already
	// writes to the file.
	have, err := fileVersion(ctx, path)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	if have > len(migs) {
		return nil, fmt.Errorf("open database: schema version %d is newer than this build supports (%d)", have, len(migs))
	}

	db, err := sql.Open("sqlite", dsn(path, true))
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("open database: %w", err)
	}
	if err := migrate(ctx, db, migs, have); err != nil {
		_ = db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}

// Close closes the database.
func (s *Store) Close() error {
	if err := s.db.Close(); err != nil {
		return fmt.Errorf("close database: %w", err)
	}
	return nil
}

// ensureFile creates the database file with mode 0600 when it is missing.
func ensureFile(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600) //nolint:gosec // path is the operator-configured database location
	if err != nil {
		return fmt.Errorf("create file: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close file: %w", err)
	}
	return nil
}

// dsn builds the connection string. Write transactions start with BEGIN
// IMMEDIATE so that concurrent writers wait on busy_timeout instead of
// failing on a lock upgrade.
func dsn(path string, readWrite bool) string {
	q := url.Values{}
	q.Add("_pragma", "busy_timeout(5000)")
	if readWrite {
		q.Add("_pragma", "foreign_keys(1)")
		q.Add("_pragma", "journal_mode(WAL)")
		q.Add("_pragma", "synchronous(NORMAL)")
		q.Set("_txlock", "immediate")
	} else {
		q.Set("mode", "ro")
	}
	u := url.URL{Scheme: "file", Path: path, RawQuery: q.Encode()}
	return u.String()
}

// fileVersion reads PRAGMA user_version through a read-only connection, so
// that the file stays untouched.
func fileVersion(ctx context.Context, path string) (int, error) {
	db, err := sql.Open("sqlite", dsn(path, false))
	if err != nil {
		return 0, fmt.Errorf("open read-only: %w", err)
	}
	defer func() { _ = db.Close() }()
	var v int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil {
		return 0, fmt.Errorf("read schema version: %w", err)
	}
	return v, nil
}

// migrations/NNNN_name.sql, in name order; migration NNNN brings the
// schema to user_version NNNN.
//
//go:embed migrations/*.sql
var migrationFS embed.FS

type migration struct {
	version int
	sql     string
}

func loadMigrations() ([]migration, error) {
	entries, err := migrationFS.ReadDir("migrations")
	if err != nil {
		return nil, fmt.Errorf("read migrations: %w", err)
	}
	var migs []migration
	for i, e := range entries {
		prefix, _, _ := strings.Cut(e.Name(), "_")
		v, err := strconv.Atoi(prefix)
		if err != nil || v != i+1 {
			return nil, fmt.Errorf("migration %q: name must be NNNN_name.sql in sequence", e.Name())
		}
		body, err := migrationFS.ReadFile("migrations/" + e.Name())
		if err != nil {
			return nil, fmt.Errorf("read migration %q: %w", e.Name(), err)
		}
		migs = append(migs, migration{version: v, sql: string(body)})
	}
	return migs, nil
}

func migrate(ctx context.Context, db *sql.DB, migs []migration, have int) error {
	for _, m := range migs[have:] {
		err := inTx(ctx, db, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, m.sql); err != nil {
				return fmt.Errorf("run migration: %w", err)
			}
			_, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", m.version))
			if err != nil {
				return fmt.Errorf("set schema version: %w", err)
			}
			return nil
		})
		if err != nil {
			return fmt.Errorf("apply migration %04d: %w", m.version, err)
		}
	}
	return nil
}

// inTx runs fn in a transaction and commits it, or rolls back when fn
// fails.
func inTx(ctx context.Context, db *sql.DB, fn func(tx *sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}
	return nil
}

// newID returns a random 32 character hex id.
func newID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate id: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}

// timeLayout is RFC 3339 with fixed-width nanoseconds, so that the strings
// sort like the instants they stand for.
const timeLayout = "2006-01-02T15:04:05.000000000Z07:00"

func formatTime(t time.Time) string {
	return t.UTC().Format(timeLayout)
}

// nullTime is the column value for t: NULL for the zero time.
func nullTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return formatTime(t)
}

func parseTime(s sql.NullString) (time.Time, error) {
	if !s.Valid || s.String == "" {
		return time.Time{}, nil
	}
	t, err := time.Parse(time.RFC3339Nano, s.String)
	if err != nil {
		return time.Time{}, fmt.Errorf("parse time %q: %w", s.String, err)
	}
	return t.UTC(), nil
}

// notFound maps sql.ErrNoRows to ErrNotFound.
func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}
