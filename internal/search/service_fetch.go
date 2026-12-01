package search

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"downstream/internal/indexer"
	"downstream/internal/store"
)

// fetchResult is what one indexer goroutine found out.
type fetchResult struct {
	items   []indexer.Item
	caps    indexer.Caps
	hasCaps bool
	// newCaps is the JSON of caps fetched in this search, to be stored.
	newCaps []byte
	key     cacheKey
	// requested is true when a search request was answered; cached when
	// the answer came from the response cache.
	requested bool
	cached    bool
	// asked is true when the outcome came from a request to the indexer
	// that counts in its statistics: a search request, or a caps request
	// that failed with no stored caps to fall back on. A cached answer, a
	// query the indexer cannot run and a client that could not be built
	// are not asked.
	asked    bool
	err      error
	timedOut bool
	duration time.Duration
}

// searchIndexer asks one indexer for run r and records the outcome. It
// runs under runCtx, the context of r, and owns the per-indexer deadline:
// caps refresh and search share it. The caller did wg.Add(1).
func (s *Service) searchIndexer(runCtx context.Context, r *run, t target, bypass bool) {
	defer s.wg.Done()
	ctx, cancel := context.WithTimeout(runCtx, s.timeout)
	defer cancel()

	start := time.Now()
	res := s.query(ctx, r, t, bypass)
	res.duration = time.Since(start)
	// The run ended (shutdown, expiry, eviction): drop the outcome.
	if runCtx.Err() != nil {
		return
	}
	res.timedOut = ourTimeout(ctx, res.err)
	s.record(r, t, res)
}

// query gets the caps (stored or fetched), plans the request and answers
// it from the response cache or the indexer.
func (s *Service) query(ctx context.Context, r *run, t target, bypass bool) fetchResult {
	var res fetchResult
	client, err := t.client(s.deps.HTTPClient)
	if err != nil {
		res.err = err
		return res
	}
	caps, hasCaps, fresh := t.storedCaps(s.now())
	if !fresh {
		fetched, err := client.Caps(ctx)
		switch {
		case err == nil:
			b, merr := json.Marshal(fetched)
			if merr != nil {
				res.err = fmt.Errorf("encode caps: %w", merr)
				return res
			}
			caps, hasCaps, res.newCaps = fetched, true, b
		case !hasCaps:
			res.err, res.asked = err, true
			return res
		default:
			s.log.WarnContext(ctx, "caps refresh failed, using stored caps", "indexer_id", t.ix.ID, "indexer", t.ix.Name, "error", err)
		}
	}
	res.caps, res.hasCaps = caps, hasCaps

	req, err := Plan(r.query, caps)
	if err != nil {
		res.err = fmt.Errorf("plan: %w", err)
		return res
	}
	res.key = newCacheKey(t, req)
	if !bypass {
		if items, ok := s.cached(res.key); ok {
			res.items, res.cached = items, true
			return res
		}
	}
	res.items, res.err = client.Search(ctx, req)
	res.requested, res.asked = res.err == nil, true
	return res
}

// cached returns a fresh response-cache entry.
func (s *Service) cached(k cacheKey) ([]indexer.Item, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.cache[k]
	if !ok || s.now().Sub(e.at) > RunLifetime {
		return nil, false
	}
	return e.items, true
}

// record stores the outcome of an indexer in the store and the run and
// publishes the new snapshot. No lock is held during store calls.
func (s *Service) record(r *run, t target, res fetchResult) {
	ctx := r.ctx
	now := s.now()
	retryAt := time.Time{}
	if errors.Is(res.err, indexer.ErrRateLimited) {
		retryAt = now.Add(retryDelay(res.err))
	}

	if res.newCaps != nil {
		if err := s.deps.Store.SetIndexerCaps(ctx, t.ix.ID, res.newCaps, now); err != nil {
			s.log.WarnContext(ctx, "store caps failed", "indexer_id", t.ix.ID, "indexer", t.ix.Name, "error", err)
		}
	}
	s.storeOutcome(ctx, t, res, now)
	if res.asked {
		s.recordSearch(ctx, t.ix.Name, now, res.duration, res.err != nil)
	}
	if res.err != nil && !errors.Is(res.err, ErrCannotSearch) {
		s.log.WarnContext(ctx, "indexer search failed", "indexer_id", t.ix.ID, "indexer", t.ix.Name,
			"timeout", res.timedOut, "error", res.err)
	}
	names, namesOK := s.loadNames(ctx)

	s.mu.Lock()
	defer s.mu.Unlock()
	if r.ctx.Err() != nil || !s.running {
		return
	}
	st := r.state(t.ix.ID)
	if st == nil {
		return
	}
	st.duration = res.duration
	switch {
	case res.err == nil:
		st.state, st.errMsg = IndexerDone, ""
		r.hits = append(r.hits, makeHits(t, res.caps, res.hasCaps, res.items)...)
		if res.requested {
			s.cache[res.key] = cacheEntry{items: res.items, at: now}
			delete(s.backoff, t.ix.ID)
		}
	case res.timedOut:
		st.state, st.errMsg = IndexerTimeout, Message(t.ix.Name, res.err, s.timeout, time.Time{})
	default:
		st.state, st.errMsg = IndexerFailed, Message(t.ix.Name, res.err, 0, retryAt)
		if !retryAt.IsZero() {
			s.backoff[t.ix.ID] = retryAt
		}
	}
	if namesOK {
		r.names = names
	}
	s.publishLocked(r, now)
}

// recordSearch books one indexer request in the statistics (Deps.Stats).
// A failing recorder is logged and never fails the search.
func (s *Service) recordSearch(ctx context.Context, name string, at time.Time, latency time.Duration, failed bool) {
	if s.deps.Stats == nil {
		return
	}
	if err := s.deps.Stats.RecordIndexerSearch(ctx, name, at, latency, failed); err != nil {
		s.log.WarnContext(ctx, "record indexer search failed", "indexer", name, "error", err)
	}
}

// recordGrab books one delivered NZB in the statistics (Deps.Stats). A
// failing recorder is logged and never fails the grab.
func (s *Service) recordGrab(ctx context.Context, name string, at time.Time) {
	if s.deps.Stats == nil {
		return
	}
	if err := s.deps.Stats.RecordIndexerGrab(ctx, name, at); err != nil {
		s.log.WarnContext(ctx, "record indexer grab failed", "indexer", name, "error", err)
	}
}

// retryDelay is how long a rate-limited indexer is left alone: the
// Retry-After of the answer, else RateLimitBackoff.
func retryDelay(err error) time.Duration {
	var api *indexer.APIError
	if errors.As(err, &api) && api.RetryAfter > 0 {
		return api.RetryAfter
	}
	return RateLimitBackoff
}

// failureStatus maps a failed request to the stored indexer status
// (docs/search.md, errors table). change is false when the status stays as
// it is; answered is true when the indexer answered at all (an
// *indexer.APIError).
func failureStatus(err error, ours bool) (status store.IndexerStatus, change, answered bool) {
	var api *indexer.APIError
	switch {
	case ours:
		return store.IndexerUnreachable, true, false
	case errors.Is(err, indexer.ErrKeyRejected):
		return store.IndexerKeyRejected, true, true
	case errors.As(err, &api):
		return "", false, true
	case errors.Is(err, indexer.ErrUnreachable), errors.Is(err, indexer.ErrNotNewznab):
		return store.IndexerUnreachable, true, false
	}
	return "", false, false
}

// storeOutcome updates the indexer's status and last search time
// (docs/search.md, "Fan-out" step 6). A failing store is logged.
func (s *Service) storeOutcome(ctx context.Context, t target, res fetchResult, now time.Time) {
	switch {
	case res.err == nil && res.cached:
		return
	case res.err == nil:
		s.setStatus(ctx, t.ix, store.IndexerOK, now)
	default:
		status, change, answered := failureStatus(res.err, res.timedOut)
		searchedAt := time.Time{}
		if answered {
			searchedAt = now
		}
		switch {
		case change:
			s.setStatus(ctx, t.ix, status, searchedAt)
		case answered:
			// "Unchanged" means the status stored now, not the one read
			// when the run started: another run or a caps refresh may have
			// changed it since.
			cur, err := s.deps.Store.Indexer(ctx, t.ix.ID)
			if err != nil {
				s.log.WarnContext(ctx, "read indexer status failed", "indexer_id", t.ix.ID, "indexer", t.ix.Name, "error", err)
				return
			}
			s.setStatus(ctx, t.ix, cur.Status, searchedAt)
		}
	}
}

func (s *Service) setStatus(ctx context.Context, ix store.Indexer, status store.IndexerStatus, searchedAt time.Time) {
	if err := s.deps.Store.SetIndexerStatus(ctx, ix.ID, status, searchedAt); err != nil {
		s.log.WarnContext(ctx, "store indexer status failed", "indexer_id", ix.ID, "indexer", ix.Name, "error", err)
	}
}

// ourTimeout reports whether err was caused by ctx's own deadline, not by
// an answer that happened to arrive just before it.
func ourTimeout(ctx context.Context, err error) bool {
	return errors.Is(err, context.DeadlineExceeded) && errors.Is(ctx.Err(), context.DeadlineExceeded)
}
