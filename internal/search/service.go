package search

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"downstream/internal/indexer"
	"downstream/internal/store"
)

// Defaults of the service (docs/search.md, "Fan-out" and "Lifetime").
const (
	// DefaultTimeout is the deadline of one indexer in one search,
	// including a caps refresh.
	DefaultTimeout = 15 * time.Second
	// GrabTimeout is the deadline of one NZB download.
	GrabTimeout = 60 * time.Second
	// RunLifetime is how long a run lives after its last use, and how
	// long an indexer answer stays in the response cache.
	RunLifetime = 15 * time.Minute
	// MaxRuns is how many runs are kept; the least recently used goes
	// first.
	MaxRuns = 50
	// CapsMaxAge is how long stored caps are used before a search
	// fetches them again.
	CapsMaxAge = 24 * time.Hour
	// RateLimitBackoff is how long a rate-limited indexer is not asked
	// when it sent no Retry-After.
	RateLimitBackoff = time.Hour
)

// Store is what the service needs from the database. *store.Store
// implements it.
type Store interface {
	ListIndexers(ctx context.Context) ([]store.Indexer, error)
	Indexer(ctx context.Context, id string) (store.Indexer, error)
	SetIndexerStatus(ctx context.Context, id string, status store.IndexerStatus, searchedAt time.Time) error
	SetIndexerCaps(ctx context.Context, id string, caps []byte, fetchedAt time.Time) error
	ListCategories(ctx context.Context) ([]store.Category, error)
	ReleaseNames(ctx context.Context) (store.ReleaseNames, error)
}

// Deps are the dependencies of a Service.
type Deps struct {
	Store  Store
	Logger *slog.Logger
	// HTTPClient is passed to every indexer.Client; nil uses
	// http.DefaultClient.
	HTTPClient *http.Client
	// Timeout is the per-indexer deadline; 0 means DefaultTimeout. Tests
	// set it short.
	Timeout time.Duration
	// Now returns the current time; nil means time.Now. Tests fix it.
	Now func() time.Time
}

// Grabbed is the NZB of a grabbed result.
type Grabbed struct {
	// Title is the result title; the caller names the job after it.
	Title string
	// SuggestedCategory is the result's suggested Downstream category.
	SuggestedCategory string
	// IndexerName is the indexer that delivered the NZB.
	IndexerName string
	NZB         []byte
}

// Service runs searches. Its methods are safe for concurrent use. Run
// owns every goroutine it starts (docs/search.md, "Fan-out").
type Service struct {
	deps Deps
}

// New returns a service. It does nothing until Run.
func New(d Deps) *Service {
	return &Service{deps: d}
}

// Run serves searches until ctx ends, then cancels every running indexer
// request, waits for them and returns nil. Calls before Run starts or
// after it returned get ErrNotRunning.
func (s *Service) Run(ctx context.Context) error {
	_, _ = ctx, s.deps
	return errNotImplemented
}

// Search starts a search for raw in order sort, or returns the live run
// with the same trimmed text and sort (docs/search.md, "Fan-out" step 2).
// It returns the snapshot right after the start. It returns ErrNoIndexers
// when no indexer is enabled. raw must not be empty; the API checks that.
func (s *Service) Search(ctx context.Context, raw string, sort Sort) (Snapshot, error) {
	_, _, _ = ctx, raw, sort
	return Snapshot{}, errNotImplemented
}

// Snapshot returns the latest snapshot of run id, or ErrNotFound. It
// recomputes the library flags; when they changed, the revision grows and
// the new snapshot is published too.
func (s *Service) Snapshot(ctx context.Context, id string) (Snapshot, error) {
	_, _ = ctx, id
	return Snapshot{}, errNotImplemented
}

// Retry asks one indexer of run searchID again, bypassing the response
// cache and any rate-limit backoff. It returns ErrNotFound for an expired
// run or an indexer that was not part of it, and the unchanged snapshot
// when the indexer is still searching.
func (s *Service) Retry(ctx context.Context, searchID, indexerID string) (Snapshot, error) {
	_, _, _ = ctx, searchID, indexerID
	return Snapshot{}, errNotImplemented
}

// Grab downloads the NZB of result resultID from its best source and
// checks it with nzb.Parse, falling back to the next source on a fetch
// error or an NZB that does not parse (docs/search.md, "Grab"). It
// returns ErrNotFound when no live run has the result and ErrNotRunning
// outside Run. When every source fails, the error matches ErrGrabFailed
// and its text is the plain message of the last failure (see Message).
func (s *Service) Grab(ctx context.Context, resultID string) (Grabbed, error) {
	_, _ = ctx, resultID
	return Grabbed{}, errNotImplemented
}

// RefreshCaps fetches the caps of a stored indexer, stores them and sets
// the indexer's status from the outcome (POST /api/indexers/{id}/test).
// It returns store.ErrNotFound (wrapped) for an unknown id and the
// indexer error on failure.
func (s *Service) RefreshCaps(ctx context.Context, indexerID string) (indexer.Caps, error) {
	_, _ = ctx, indexerID
	return indexer.Caps{}, errNotImplemented
}

// Subscribe returns a channel that receives every snapshot change of
// every run, and the function that ends the subscription. It works before
// Run starts. A subscriber that falls 256 snapshots behind is dropped and
// its channel closed. Every channel is closed when Run returns.
//
// Stub: returns a channel that never receives (errNotImplemented).
func (s *Service) Subscribe() (<-chan Snapshot, func()) {
	return make(chan Snapshot), func() {}
}
