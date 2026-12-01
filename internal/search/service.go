package search

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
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

// StatsRecorder books the indexer statistics of M13 (ROADMAP M13
// "Decisions"). *store.Store implements it. The methods have the names and
// meaning of the store's: RecordIndexerSearch counts one search request of
// the indexer called name on the local day of at (failed when it did not
// answer), RecordIndexerGrab one delivered NZB.
type StatsRecorder interface {
	RecordIndexerSearch(ctx context.Context, name string, at time.Time, latency time.Duration, failed bool) error
	RecordIndexerGrab(ctx context.Context, name string, at time.Time) error
}

// Deps are the dependencies of a Service.
type Deps struct {
	Store Store
	// Stats receives the indexer statistics; nil records nothing. It is a
	// separate dependency, so Store keeps its methods.
	Stats  StatsRecorder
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
//
// One mutex guards the runs, the caches and the rate-limit backoff. It is
// never held during I/O (HTTP or store calls). Snapshots of a run are
// built, numbered and published while it is held, so subscribers see them
// in revision order.
type Service struct {
	deps    Deps
	log     *slog.Logger
	now     func() time.Time
	timeout time.Duration
	broker  *broker

	mu      sync.Mutex
	started bool
	running bool
	// ctx is the service context, set by Run. Every run's context derives
	// from it.
	ctx context.Context
	// wg counts the indexer goroutines. Add happens under mu while
	// running is true, so none starts after Run began to stop.
	wg      sync.WaitGroup
	runs    map[string]*run
	seq     uint64
	cache   map[cacheKey]cacheEntry
	backoff map[string]time.Time
}

// New returns a service. It does nothing until Run.
func New(d Deps) *Service {
	s := &Service{
		deps:    d,
		log:     d.Logger,
		now:     d.Now,
		timeout: d.Timeout,
		broker:  newBroker(),
		runs:    map[string]*run{},
		cache:   map[cacheKey]cacheEntry{},
		backoff: map[string]time.Time{},
	}
	if s.log == nil {
		s.log = slog.Default()
	}
	if s.now == nil {
		s.now = time.Now
	}
	if s.timeout <= 0 {
		s.timeout = DefaultTimeout
	}
	return s
}

// expiryInterval is how often Run frees expired runs and cache entries.
const expiryInterval = time.Minute

// Run serves searches until ctx ends, then cancels every running indexer
// request, waits for them and returns nil. Calls before Run starts or
// after it returned get ErrNotRunning. Run may be called once.
func (s *Service) Run(ctx context.Context) error {
	svcCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	s.mu.Lock()
	if s.started {
		s.mu.Unlock()
		return errors.New("search: Run called more than once")
	}
	s.started, s.running, s.ctx = true, true, svcCtx
	s.mu.Unlock()

	ticker := time.NewTicker(expiryInterval)
	defer ticker.Stop()
loop:
	for {
		select {
		case <-svcCtx.Done():
			break loop
		case <-ticker.C:
			s.sweep()
		}
	}

	s.mu.Lock()
	s.running = false
	for _, r := range s.runs {
		r.cancel()
	}
	s.mu.Unlock()
	s.wg.Wait()
	s.broker.close()
	return nil
}

// sweep frees the runs, cache entries and backoffs that expired.
func (s *Service) sweep() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(s.now())
}

// pruneLocked drops expired runs (cancelling those that still search),
// cache entries and rate-limit backoffs.
func (s *Service) pruneLocked(now time.Time) {
	for _, r := range s.runs {
		if s.expired(r, now) {
			s.dropLocked(r)
		}
	}
	for k, e := range s.cache {
		if now.Sub(e.at) > RunLifetime {
			delete(s.cache, k)
		}
	}
	for id, end := range s.backoff {
		if !now.Before(end) {
			delete(s.backoff, id)
		}
	}
}

func (s *Service) expired(r *run, now time.Time) bool {
	return now.Sub(r.lastUsed) > RunLifetime
}

// dropLocked removes a run and cancels its indexer requests.
func (s *Service) dropLocked(r *run) {
	r.cancel()
	delete(s.runs, r.id)
}

// liveLocked returns run id, or nil when it is unknown or expired (an
// expired run is dropped).
func (s *Service) liveLocked(id string, now time.Time) *run {
	r := s.runs[id]
	if r == nil {
		return nil
	}
	if s.expired(r, now) {
		s.dropLocked(r)
		return nil
	}
	return r
}

// touchLocked renews a run's lifetime.
func (s *Service) touchLocked(r *run, now time.Time) {
	s.seq++
	r.seq = s.seq
	r.lastUsed = now
}

// evictLocked drops the least recently used runs above MaxRuns.
func (s *Service) evictLocked() {
	for len(s.runs) > MaxRuns {
		var oldest *run
		for _, r := range s.runs {
			if oldest == nil || r.seq < oldest.seq {
				oldest = r
			}
		}
		s.dropLocked(oldest)
	}
}

// publishLocked builds the next snapshot of r, numbers it and publishes it.
func (s *Service) publishLocked(r *run, now time.Time) {
	snap := r.build(now)
	r.revision++
	snap.Revision = r.revision
	r.snap = snap
	s.broker.publish(snap)
}

func (s *Service) checkRunning() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.running {
		return ErrNotRunning
	}
	return nil
}

// loadNames reads the library's release names; ok is false (and the error
// logged) when the store fails.
func (s *Service) loadNames(ctx context.Context) (releaseSets, bool) {
	n, err := s.deps.Store.ReleaseNames(ctx)
	if err != nil {
		s.log.WarnContext(ctx, "read release names failed, library flags are not updated", "error", err)
		return releaseSets{}, false
	}
	return newReleaseSets(n), true
}

// Search starts a search for raw in order sort, or returns the live run
// with the same trimmed text and sort (docs/search.md, "Fan-out" step 2).
// It returns the snapshot right after the start; a reused run's snapshot
// has its library flags recomputed, like Snapshot does. It returns ErrNoIndexers
// when no indexer is enabled. raw must not be empty; the API checks that.
func (s *Service) Search(ctx context.Context, raw string, sort Sort) (Snapshot, error) {
	if err := s.checkRunning(); err != nil {
		return Snapshot{}, err
	}
	raw = strings.TrimSpace(raw)
	if id, ok := s.reuse(raw, sort); ok {
		// Snapshot recomputes the library flags. A run that expired in the
		// meantime falls through to a fresh search.
		snap, err := s.Snapshot(ctx, id)
		if !errors.Is(err, ErrNotFound) {
			return snap, err
		}
	}

	stored, err := s.deps.Store.ListIndexers(ctx)
	if err != nil {
		return Snapshot{}, fmt.Errorf("list indexers: %w", err)
	}
	enabled := stored[:0:0]
	for _, ix := range stored {
		if ix.Enabled {
			enabled = append(enabled, ix)
		}
	}
	if len(enabled) == 0 {
		return Snapshot{}, ErrNoIndexers
	}
	storedCats, err := s.deps.Store.ListCategories(ctx)
	if err != nil {
		return Snapshot{}, fmt.Errorf("list categories: %w", err)
	}
	names, ok := s.loadNames(ctx)
	if !ok {
		names = newReleaseSets(store.ReleaseNames{})
	}

	env := Env{}
	for _, c := range storedCats {
		env.Categories = append(env.Categories, EnvCategory{Name: c.Name, IndexerCategories: c.IndexerCategories, IsDefault: c.IsDefault})
	}
	for _, ix := range enabled {
		env.Indexers = append(env.Indexers, EnvIndexer{ID: ix.ID, Name: ix.Name})
	}
	q := Parse(raw, env)
	var asked []target
	for _, ix := range enabled {
		if len(q.Indexers.Include) > 0 && !slices.Contains(q.Indexers.Include, ix.ID) {
			continue
		}
		if slices.Contains(q.Indexers.Exclude, ix.ID) {
			continue
		}
		asked = append(asked, target{ix: ix})
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.running {
		return Snapshot{}, ErrNotRunning
	}
	now := s.now()
	if r := s.findLocked(raw, sort, now); r != nil {
		s.touchLocked(r, now)
		return r.snap, nil
	}
	s.pruneLocked(now)
	runCtx, cancel := context.WithCancel(s.ctx) //nolint:gosec // cancel is kept in run and called by dropLocked and Run
	r := &run{
		id: rand.Text(), raw: raw, sort: sort, query: q, cats: env.Categories,
		ctx: runCtx, cancel: cancel, names: names,
	}
	var pending []target
	for _, t := range asked {
		st := &ixState{id: t.ix.ID, name: t.ix.Name, state: IndexerSearching}
		r.indexers = append(r.indexers, st)
		if s.resolveLocked(r, t, st, now) {
			pending = append(pending, t)
		}
	}
	s.runs[r.id] = r
	s.touchLocked(r, now)
	s.evictLocked()
	for _, t := range pending {
		s.wg.Add(1)
		go s.searchIndexer(r.ctx, r, t, false) //nolint:contextcheck // the run outlives the request; its context derives from the service context
	}
	s.publishLocked(r, now)
	return r.snap, nil
}

// reuse returns the id of the live run for (raw, sort) and renews the run.
func (s *Service) reuse(raw string, sort Sort) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	r := s.findLocked(raw, sort, now)
	if r == nil {
		return "", false
	}
	s.touchLocked(r, now)
	return r.id, true
}

// findLocked returns the live run with the key (raw, sort).
func (s *Service) findLocked(raw string, sort Sort, now time.Time) *run {
	for _, r := range s.runs {
		if r.raw == raw && r.sort == sort && s.liveLocked(r.id, now) != nil {
			return r
		}
	}
	return nil
}

// resolveLocked settles an indexer of a new run without network I/O: a
// query it cannot run, a rate-limit backoff, a cached response. It reports
// whether the indexer needs a request.
func (s *Service) resolveLocked(r *run, t target, st *ixState, now time.Time) bool {
	caps, hasCaps, fresh := t.storedCaps(now)
	var req indexer.Request
	if fresh {
		var err error
		if req, err = Plan(r.query, caps); err != nil {
			s.log.Info("indexer cannot run the query", "indexer_id", t.ix.ID, "indexer", t.ix.Name, "error", err)
			st.state, st.errMsg = IndexerFailed, Message(t.ix.Name, err, 0, time.Time{})
			return false
		}
	}
	// The cache comes before the backoff: an answer already held needs no
	// request, so the limit does not hide it.
	if fresh {
		if e, ok := s.cache[newCacheKey(t, req)]; ok && now.Sub(e.at) <= RunLifetime {
			st.state = IndexerDone
			r.hits = append(r.hits, makeHits(t, caps, hasCaps, e.items)...)
			return false
		}
	}
	if end, ok := s.backoff[t.ix.ID]; ok && now.Before(end) {
		st.state, st.errMsg = IndexerFailed, Message(t.ix.Name, indexer.ErrRateLimited, 0, end)
		return false
	}
	return true
}

// Snapshot returns the latest snapshot of run id, or ErrNotFound. It
// recomputes the library flags; when they changed, the revision grows and
// the new snapshot is published too.
func (s *Service) Snapshot(ctx context.Context, id string) (Snapshot, error) {
	s.mu.Lock()
	if !s.running {
		s.mu.Unlock()
		return Snapshot{}, ErrNotRunning
	}
	r := s.liveLocked(id, s.now())
	if r == nil {
		s.mu.Unlock()
		return Snapshot{}, ErrNotFound
	}
	s.touchLocked(r, s.now())
	s.mu.Unlock()

	names, ok := s.loadNames(ctx)

	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.running || s.runs[id] != r {
		return Snapshot{}, ErrNotFound
	}
	if !ok {
		return r.snap, nil
	}
	now := s.now()
	prev := r.names
	r.names = names
	if next := r.build(now); flagsDiffer(r.snap.Results, next.Results) {
		s.publishLocked(r, now)
	} else {
		r.names = prev
	}
	return r.snap, nil
}

// Retry asks one indexer of run searchID again, bypassing the response
// cache and any rate-limit backoff. It returns ErrNotFound for an expired
// run or an indexer that was not part of it, and the unchanged snapshot
// when the indexer is still searching.
func (s *Service) Retry(ctx context.Context, searchID, indexerID string) (Snapshot, error) {
	s.mu.Lock()
	if !s.running {
		s.mu.Unlock()
		return Snapshot{}, ErrNotRunning
	}
	now := s.now()
	r := s.liveLocked(searchID, now)
	if r == nil {
		s.mu.Unlock()
		return Snapshot{}, ErrNotFound
	}
	st := r.state(indexerID)
	if st == nil {
		s.mu.Unlock()
		return Snapshot{}, ErrNotFound
	}
	s.touchLocked(r, now)
	if st.state == IndexerSearching {
		defer s.mu.Unlock()
		return r.snap, nil
	}
	s.mu.Unlock()

	ix, err := s.deps.Store.Indexer(ctx, indexerID)
	if errors.Is(err, store.ErrNotFound) {
		// Deleted since the run started: nothing left to retry.
		return Snapshot{}, ErrNotFound
	}
	if err != nil {
		return Snapshot{}, fmt.Errorf("retry: get indexer: %w", err)
	}
	names, namesOK := s.loadNames(ctx)

	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.running {
		return Snapshot{}, ErrNotRunning
	}
	if s.runs[searchID] != r {
		return Snapshot{}, ErrNotFound
	}
	if st.state == IndexerSearching {
		return r.snap, nil
	}
	now = s.now()
	st.state, st.errMsg, st.duration = IndexerSearching, "", 0
	r.hits = slices.DeleteFunc(slices.Clone(r.hits), func(h Hit) bool { return h.IndexerID == indexerID })
	if namesOK {
		r.names = names
	}
	s.wg.Add(1)
	go s.searchIndexer(r.ctx, r, target{ix: ix}, true) //nolint:contextcheck // the run outlives the request; its context derives from the service context
	s.publishLocked(r, now)
	return r.snap, nil
}

// Subscribe returns a channel that receives every snapshot change of
// every run, and the function that ends the subscription. It works before
// Run starts. A subscriber that falls 256 snapshots behind is dropped and
// its channel closed. Every channel is closed when Run returns.
func (s *Service) Subscribe() (<-chan Snapshot, func()) {
	return s.broker.subscribe()
}
