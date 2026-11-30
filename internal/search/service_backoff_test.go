package search

import (
	"net/http"
	"testing"
	"time"
)

// docs/search.md "Fan-out" step 3 and "Caps": a response the cache holds is
// used even while the indexer is in a rate-limit backoff. A re-sort or a
// facet click is a new run with the same query, so it must get the cached
// results instead of the backoff error.
func TestServiceCachedResponseBeforeBackoff(t *testing.T) {
	r := newSvcRig(t, 0)
	f := newSvcNewznab(t, svcDuneItems("a")...)
	id := r.addIndexer("Alpha", f)
	w := r.watch()
	r.start()

	first := w.waitDone(r.mustSearch("dune", SortRelevance).ID)
	if n := len(first.Results); n != 2 {
		t.Fatalf("first run has %d results, want 2", n)
	}

	// Another query gets a 429: the indexer is now in a backoff.
	f.setSearch(svcStatusHandler(http.StatusTooManyRequests, map[string]string{"Retry-After": "3600"}))
	limited := w.waitDone(r.mustSearch("dune 2021", SortRelevance).ID)
	if ix := svcIndexer(t, limited, id); ix.State != IndexerFailed {
		t.Fatalf("rate-limited run indexer = %+v, want failed", ix)
	}
	r.clock.Advance(time.Minute)

	// Re-sort: a new run for the cached query, inside the backoff.
	got := r.mustSearch("dune", SortAge)
	ix := svcIndexer(t, got, id)
	if ix.State != IndexerDone || ix.Error != "" {
		t.Errorf("re-sorted run indexer = %+v, want done from the cache", ix)
	}
	if n := len(got.Results); n != 2 {
		t.Errorf("re-sorted run has %d results, want the 2 cached ones", n)
	}
	if n := f.count("search"); n != 2 {
		t.Errorf("search requests = %d, want 2 (the cache answered the re-sort)", n)
	}
}

// docs/search.md "Caps": a successful caps refresh (POST
// /api/indexers/{id}/test) is proof the indexer answers again, so the
// rate-limit backoff ends with it. A key or URL change shows up the same way.
func TestServiceRefreshCapsClearsBackoff(t *testing.T) {
	r := newSvcRig(t, 0)
	f := newSvcNewznab(t, svcDuneItems("a")...)
	f.setSearch(svcStatusHandler(http.StatusTooManyRequests, map[string]string{"Retry-After": "3600"}))
	id := r.addIndexer("Alpha", f)
	w := r.watch()
	r.start()

	limited := w.waitDone(r.mustSearch("dune", SortRelevance).ID)
	if ix := svcIndexer(t, limited, id); ix.State != IndexerFailed {
		t.Fatalf("rate-limited run indexer = %+v, want failed", ix)
	}

	// The indexer works again and the user tests it: the backoff ends.
	f.serveDefault()
	if _, err := r.svc.RefreshCaps(r.ctx(), id); err != nil {
		t.Fatalf("RefreshCaps: %v", err)
	}
	r.clock.Advance(time.Minute)

	// A new query inside the old backoff is asked at once.
	next := w.waitDone(r.mustSearch("dune 2021", SortRelevance).ID)
	if ix := svcIndexer(t, next, id); ix.State != IndexerDone || ix.Error != "" {
		t.Errorf("indexer after RefreshCaps = %+v, want done (backoff cleared)", ix)
	}
	if n := f.count("search"); n != 2 {
		t.Errorf("search requests = %d, want 2 (the indexer was asked again)", n)
	}
}
