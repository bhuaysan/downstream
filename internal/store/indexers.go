package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// IndexerStatus is the last known health of an indexer, shown in the UI.
type IndexerStatus string

// Indexer statuses, as in docs/api.md. "disabled" is not stored; the API
// derives it from Enabled.
const (
	IndexerOK          IndexerStatus = "ok"
	IndexerKeyRejected IndexerStatus = "key-rejected"
	IndexerUnreachable IndexerStatus = "unreachable"
	IndexerUntested    IndexerStatus = "untested"
)

// Indexer is one Newznab indexer. APIKey is for the daemon only; API
// responses carry hasApiKey instead.
type Indexer struct {
	ID   string
	Name string
	// URL is the API endpoint without the key.
	URL     string
	APIKey  string
	Enabled bool
	Status  IndexerStatus
	// LastSearchAt is the zero time when the indexer never answered a
	// search.
	LastSearchAt time.Time
	// Caps is the cached t=caps answer as JSON (indexer.Caps), nil when
	// never fetched or cleared. The store does not look inside.
	Caps []byte
	// CapsFetchedAt is the zero time when Caps is nil.
	CapsFetchedAt time.Time
}

// IndexerInput is the editable part of an indexer. The store does not
// validate it; the API does.
type IndexerInput struct {
	Name string
	URL  string
	// APIKey nil keeps the stored key on update and means "" on create.
	APIKey  *string
	Enabled bool
}

const indexerSelect = `SELECT id, name, url, api_key, enabled, status, last_search_at, caps, caps_fetched_at FROM indexers`

func scanIndexer(r rowScanner) (Indexer, error) {
	var ix Indexer
	var searched, caps, capsAt sql.NullString
	err := r.Scan(&ix.ID, &ix.Name, &ix.URL, &ix.APIKey, &ix.Enabled, &ix.Status, &searched, &caps, &capsAt)
	if err != nil {
		return Indexer{}, fmt.Errorf("scan indexer: %w", err)
	}
	if ix.LastSearchAt, err = parseTime(searched); err != nil {
		return Indexer{}, err
	}
	if caps.Valid {
		ix.Caps = []byte(caps.String)
	}
	if ix.CapsFetchedAt, err = parseTime(capsAt); err != nil {
		return Indexer{}, err
	}
	return ix, nil
}

// nullCaps is the column value for caps: NULL for nil.
func nullCaps(caps []byte) any {
	if caps == nil {
		return nil
	}
	return string(caps)
}

// ListIndexers returns every indexer ordered by name, then id.
func (s *Store) ListIndexers(ctx context.Context) ([]Indexer, error) {
	rows, err := s.db.QueryContext(ctx, indexerSelect+" ORDER BY name, id")
	if err != nil {
		return nil, fmt.Errorf("list indexers: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Indexer
	for rows.Next() {
		ix, err := scanIndexer(rows)
		if err != nil {
			return nil, fmt.Errorf("list indexers: %w", err)
		}
		out = append(out, ix)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list indexers: %w", err)
	}
	return out, nil
}

// Indexer returns one indexer, or ErrNotFound.
func (s *Store) Indexer(ctx context.Context, id string) (Indexer, error) {
	ix, err := scanIndexer(s.db.QueryRowContext(ctx, indexerSelect+" WHERE id = ?", id))
	if err != nil {
		return Indexer{}, fmt.Errorf("get indexer %s: %w", id, notFound(err))
	}
	return ix, nil
}

// CreateIndexer stores a new indexer with a generated id, status
// "untested" and no caps.
func (s *Store) CreateIndexer(ctx context.Context, in IndexerInput) (Indexer, error) {
	id, err := newID()
	if err != nil {
		return Indexer{}, fmt.Errorf("create indexer: %w", err)
	}
	apiKey := ""
	if in.APIKey != nil {
		apiKey = *in.APIKey
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO indexers (id, name, url, api_key, enabled, status) VALUES (?, ?, ?, ?, ?, ?)`,
		id, in.Name, in.URL, apiKey, in.Enabled, IndexerUntested)
	if err != nil {
		return Indexer{}, fmt.Errorf("create indexer: %w", err)
	}
	return s.Indexer(ctx, id)
}

// UpdateIndexer replaces the editable fields of an indexer, keeping the
// stored key when in.APIKey is nil. A change to the URL or the key resets
// the status to "untested" and clears the caps. It returns ErrNotFound for
// an unknown id.
func (s *Store) UpdateIndexer(ctx context.Context, id string, in IndexerInput) (Indexer, error) {
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		cur, err := scanIndexer(tx.QueryRowContext(ctx, indexerSelect+" WHERE id = ?", id))
		if err != nil {
			return notFound(err)
		}
		apiKey := cur.APIKey
		if in.APIKey != nil {
			apiKey = *in.APIKey
		}
		status, caps, capsAt := cur.Status, cur.Caps, cur.CapsFetchedAt
		if in.URL != cur.URL || apiKey != cur.APIKey {
			status, caps, capsAt = IndexerUntested, nil, time.Time{}
		}
		_, err = tx.ExecContext(ctx,
			`UPDATE indexers SET name = ?, url = ?, api_key = ?, enabled = ?, status = ?,
			 caps = ?, caps_fetched_at = ? WHERE id = ?`,
			in.Name, in.URL, apiKey, in.Enabled, status, nullCaps(caps), nullTime(capsAt), id)
		if err != nil {
			return fmt.Errorf("update row: %w", err)
		}
		return nil
	})
	if err != nil {
		return Indexer{}, fmt.Errorf("update indexer %s: %w", id, err)
	}
	return s.Indexer(ctx, id)
}

// DeleteIndexer removes an indexer, or returns ErrNotFound.
func (s *Store) DeleteIndexer(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, "DELETE FROM indexers WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("delete indexer %s: %w", id, err)
	}
	return affected(res, "delete indexer "+id)
}

// SetIndexerStatus saves the status of an indexer. A non-zero searchedAt
// also sets LastSearchAt; the zero time keeps it. It returns ErrNotFound
// for an unknown id.
func (s *Store) SetIndexerStatus(ctx context.Context, id string, status IndexerStatus, searchedAt time.Time) error {
	res, err := s.db.ExecContext(ctx,
		"UPDATE indexers SET status = ?, last_search_at = COALESCE(?, last_search_at) WHERE id = ?",
		status, nullTime(searchedAt), id)
	if err != nil {
		return fmt.Errorf("set status of indexer %s: %w", id, err)
	}
	return affected(res, "set status of indexer "+id)
}

// SetIndexerCaps saves the caps JSON of an indexer and the time it was
// fetched. It returns ErrNotFound for an unknown id.
func (s *Store) SetIndexerCaps(ctx context.Context, id string, caps []byte, fetchedAt time.Time) error {
	res, err := s.db.ExecContext(ctx,
		"UPDATE indexers SET caps = ?, caps_fetched_at = ? WHERE id = ?",
		nullCaps(caps), nullTime(fetchedAt), id)
	if err != nil {
		return fmt.Errorf("set caps of indexer %s: %w", id, err)
	}
	return affected(res, "set caps of indexer "+id)
}
