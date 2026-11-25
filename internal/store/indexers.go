package store

import (
	"context"
	"errors"
	"time"
)

// errNotImplemented marks the M4 repository stubs of the test-first phase
// (docs/claude-workflow.md). The implementation removes it.
var errNotImplemented = errors.New("store: not implemented")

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

// ListIndexers returns every indexer ordered by name, then id.
func (s *Store) ListIndexers(ctx context.Context) ([]Indexer, error) {
	_ = ctx
	return nil, errNotImplemented
}

// Indexer returns one indexer, or ErrNotFound.
func (s *Store) Indexer(ctx context.Context, id string) (Indexer, error) {
	_, _ = ctx, id
	return Indexer{}, errNotImplemented
}

// CreateIndexer stores a new indexer with a generated id, status
// "untested" and no caps.
func (s *Store) CreateIndexer(ctx context.Context, in IndexerInput) (Indexer, error) {
	_, _ = ctx, in
	return Indexer{}, errNotImplemented
}

// UpdateIndexer replaces the editable fields of an indexer, keeping the
// stored key when in.APIKey is nil. A change to the URL or the key resets
// the status to "untested" and clears the caps. It returns ErrNotFound for
// an unknown id.
func (s *Store) UpdateIndexer(ctx context.Context, id string, in IndexerInput) (Indexer, error) {
	_, _, _ = ctx, id, in
	return Indexer{}, errNotImplemented
}

// DeleteIndexer removes an indexer, or returns ErrNotFound.
func (s *Store) DeleteIndexer(ctx context.Context, id string) error {
	_, _ = ctx, id
	return errNotImplemented
}

// SetIndexerStatus saves the status of an indexer. A non-zero searchedAt
// also sets LastSearchAt; the zero time keeps it. It returns ErrNotFound
// for an unknown id.
func (s *Store) SetIndexerStatus(ctx context.Context, id string, status IndexerStatus, searchedAt time.Time) error {
	_, _, _, _ = ctx, id, status, searchedAt
	return errNotImplemented
}

// SetIndexerCaps saves the caps JSON of an indexer and the time it was
// fetched. It returns ErrNotFound for an unknown id.
func (s *Store) SetIndexerCaps(ctx context.Context, id string, caps []byte, fetchedAt time.Time) error {
	_, _, _, _ = ctx, id, caps, fetchedAt
	return errNotImplemented
}
