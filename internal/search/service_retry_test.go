package search

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"downstream/internal/indexer"
	"downstream/internal/store"
)

// Tests of Service.Retry, the rate-limit backoff and the caps cache
// (docs/search.md "Fan-out" step 6, "Retry", "Caps cache").

// docs/search.md "Retry": the indexer's hits are removed, it goes back to
// searching and the response cache is bypassed.
func TestServiceRetryBypassesResponseCache(t *testing.T) {
	r := newSvcRig(t, 0)
	f := newSvcNewznab(t, svcDuneItems("a")...)
	id := r.addIndexer("Alpha", f)
	w := r.watch()
	r.start()

	snap := r.mustSearch("dune", SortRelevance)
	done := w.waitDone(snap.ID)
	if len(done.Results) != 2 {
		t.Fatalf("first run has %d results, want 2", len(done.Results))
	}

	entered, release := make(chan struct{}, 4), make(chan struct{})
	f.setSearch(f.block(entered, release))
	got, err := r.svc.Retry(r.ctx(), snap.ID, id)
	if err != nil {
		t.Fatalf("Retry: %v", err)
	}
	if got.Revision <= done.Revision {
		t.Errorf("Retry revision = %d, want above %d", got.Revision, done.Revision)
	}
	if !got.Running {
		t.Error("Retry snapshot: Running = false")
	}
	if ix := svcIndexer(t, got, id); ix.State != IndexerSearching || ix.Duration != 0 || ix.Error != "" {
		t.Errorf("Retry snapshot indexer = %+v, want searching with no error and duration 0", ix)
	}
	if len(got.Results) != 0 {
		t.Errorf("Retry snapshot keeps %d results of the retried indexer, want 0", len(got.Results))
	}
	close(release)
	final := w.waitDoneAfter(snap.ID, got.Revision-1)
	if ix := svcIndexer(t, final, id); ix.State != IndexerDone || ix.ResultCount != 2 {
		t.Errorf("after the retry indexer = %+v, want done with 2 results", ix)
	}
	if n := f.count("search"); n != 2 {
		t.Errorf("search requests = %d, want 2 (the retry skipped the cache)", n)
	}
	svcAssertRevisions(t, w.of(snap.ID))
}

// docs/search.md "Fan-out" step 6: a retry asks anyway, whatever the
// rate-limit backoff says.
func TestServiceRetryBypassesBackoff(t *testing.T) {
	r := newSvcRig(t, 0)
	f := newSvcNewznab(t, svcDuneItems("a")...)
	f.setSearch(svcStatusHandler(http.StatusTooManyRequests, map[string]string{"Retry-After": "3600"}))
	id := r.addIndexer("Alpha", f)
	w := r.watch()
	r.start()

	snap := r.mustSearch("dune", SortRelevance)
	limited := w.waitDone(snap.ID)
	if ix := svcIndexer(t, limited, id); ix.State != IndexerFailed {
		t.Fatalf("first run indexer = %+v, want failed (rate limited)", ix)
	}
	r.clock.Advance(time.Minute)

	f.serveDefault()
	got, err := r.svc.Retry(r.ctx(), snap.ID, id)
	if err != nil {
		t.Fatalf("Retry: %v", err)
	}
	if got.Revision <= limited.Revision {
		t.Errorf("Retry revision = %d, want above %d", got.Revision, limited.Revision)
	}
	final := w.waitDoneAfter(snap.ID, limited.Revision)
	if ix := svcIndexer(t, final, id); ix.State != IndexerDone || ix.ResultCount != 2 {
		t.Errorf("after the retry indexer = %+v, want done with 2 results", ix)
	}
	if n := f.count("search"); n != 2 {
		t.Errorf("search requests = %d, want 2", n)
	}
}

// docs/search.md "Retry": an indexer that is still searching leaves the
// snapshot unchanged and starts no second request.
func TestServiceRetryWhileSearching(t *testing.T) {
	r := newSvcRig(t, 0)
	f := newSvcNewznab(t, svcDuneItems("a")...)
	entered, release := make(chan struct{}, 4), make(chan struct{})
	f.setSearch(f.block(entered, release))
	id := r.addIndexer("Alpha", f)
	w := r.watch()
	r.start()

	snap := r.mustSearch("dune", SortRelevance)
	select {
	case <-entered:
	case <-time.After(svcWait):
		t.Fatal("the indexer was not asked")
	}
	got, err := r.svc.Retry(r.ctx(), snap.ID, id)
	if err != nil {
		t.Fatalf("Retry: %v", err)
	}
	if got.Revision != snap.Revision || !got.Running {
		t.Errorf("Retry of a searching indexer: revision %d running %v; want unchanged revision %d, running true",
			got.Revision, got.Running, snap.Revision)
	}
	close(release)
	w.waitDone(snap.ID)
	if n := f.count("search"); n != 1 {
		t.Errorf("search requests = %d, want 1 (no second request while searching)", n)
	}
	svcAssertRevisions(t, w.of(snap.ID))
}

// docs/search.md "Retry": ErrNotFound for an unknown run or an indexer
// that was not part of it.
func TestServiceRetryNotFound(t *testing.T) {
	r := newSvcRig(t, 0)
	fa := newSvcNewznab(t, svcDuneItems("a")...)
	fb := newSvcNewznab(t, svcDuneItems("b")...)
	alpha := r.addIndexer("Alpha", fa)
	bravo := r.addIndexer("Bravo", fb)
	w := r.watch()
	r.start()

	// A run that asks Alpha only.
	snap := r.mustSearch("indexer:alpha dune", SortRelevance)
	w.waitDone(snap.ID)

	tests := []struct {
		name            string
		searchID, ixID  string
		wantErrNotFound bool
	}{
		{"unknown run", "no-such-run", alpha, true},
		{"indexer not in the run", snap.ID, bravo, true},
		{"unknown indexer", snap.ID, "no-such-indexer", true},
		{"indexer of the run", snap.ID, alpha, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := r.svc.Retry(r.ctx(), tc.searchID, tc.ixID)
			if got := errors.Is(err, ErrNotFound); got != tc.wantErrNotFound {
				t.Errorf("Retry error = %v, want ErrNotFound: %v", err, tc.wantErrNotFound)
			}
		})
	}
	if n := fb.count("search"); n != 0 {
		t.Errorf("Bravo got %d search requests, want 0", n)
	}
}

// docs/search.md "Plain messages" and "Fan-out" step 6: a rate-limited
// indexer is reported failed with the backoff end, is not asked again until
// then, and is asked again after it. Retry-After is seconds; without it the
// backoff is 1 h (RateLimitBackoff).
func TestServiceRateLimit(t *testing.T) {
	tests := []struct {
		name    string
		handler http.HandlerFunc
		backoff time.Duration
		message string
	}{
		{
			name:    "HTTP 429 with Retry-After",
			handler: svcStatusHandler(http.StatusTooManyRequests, map[string]string{"Retry-After": "120"}),
			backoff: 2 * time.Minute,
			// 13:57:30 + 2 min = 13:59:30, cut to HH:MM in UTC.
			message: "Alpha reached its API limit. Downstream asks again after 13:59.",
		},
		{
			name:    "newznab code 500 with Retry-After",
			handler: svcXMLErrorHandler(500, "Request limit reached", map[string]string{"Retry-After": "120"}),
			backoff: 2 * time.Minute,
			message: "Alpha reached its API limit. Downstream asks again after 13:59.",
		},
		{
			name:    "HTTP 429 without Retry-After",
			handler: svcStatusHandler(http.StatusTooManyRequests, nil),
			backoff: time.Hour,
			message: "Alpha reached its API limit. Downstream asks again after 14:57.",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if RateLimitBackoff != time.Hour {
				t.Fatalf("RateLimitBackoff = %v, want 1h", RateLimitBackoff)
			}
			r := newSvcRig(t, 0)
			f := newSvcNewznab(t, svcDuneItems("a")...)
			f.setSearch(tc.handler)
			id := r.addIndexer("Alpha", f)
			w := r.watch()
			r.start()

			first := w.waitDone(r.mustSearch("dune", SortRelevance).ID)
			ix := svcIndexer(t, first, id)
			if ix.State != IndexerFailed || ix.Error != tc.message {
				t.Fatalf("indexer = %+v, want failed with %q", ix, tc.message)
			}
			// Status unchanged, but the indexer answered.
			stored := r.st.get(t, id)
			if stored.Status != store.IndexerOK || !stored.LastSearchAt.Equal(svcStart) {
				t.Errorf("stored status %q, last search %v; want ok (unchanged), %v", stored.Status, stored.LastSearchAt, svcStart)
			}

			// Inside the backoff: another search (other text, so a new
			// run) does not ask the indexer.
			r.clock.Advance(time.Minute)
			calls := r.st.statusCallCount()
			second := r.mustSearch("dune 2021", SortRelevance)
			if second.Running {
				t.Errorf("Search inside the backoff returned Running = true: %+v", second.Indexers)
			}
			sx := svcIndexer(t, second, id)
			if sx.State != IndexerFailed || sx.Error != tc.message {
				t.Errorf("indexer inside the backoff = %+v, want failed with %q", sx, tc.message)
			}
			if n := f.count("search"); n != 1 {
				t.Errorf("search requests inside the backoff = %d, want 1", n)
			}
			if n := r.st.statusCallCount(); n != calls {
				t.Errorf("a backoff skip made %d store status calls, want 0", n-calls)
			}

			// After the backoff the indexer is asked again.
			f.serveDefault()
			r.clock.Advance(tc.backoff) // one minute past the end
			third := r.mustSearch("dune 2022", SortRelevance)
			final := w.waitDone(third.ID)
			if tx := svcIndexer(t, final, id); tx.State != IndexerDone || tx.Error != "" {
				t.Errorf("indexer after the backoff = %+v, want done", tx)
			}
			if n := f.count("search"); n != 2 {
				t.Errorf("search requests after the backoff = %d, want 2", n)
			}
		})
	}
}

// docs/search.md "Caps cache": stored caps younger than 24 h are used;
// older ones are fetched again and stored; a failed refresh falls back to
// stale caps, and with none stored the indexer fails with the caps error.
// A stored limit of 7 (the fake serves 100) tells which caps were used.
func TestServiceCapsCache(t *testing.T) {
	const noStored = time.Duration(-1)
	tests := []struct {
		name string
		// stored is the age of the stored caps, noStored for none.
		stored time.Duration
		caps   http.HandlerFunc // nil: serve the real caps
		// wantCapsReqs and wantSearches are the requests the fake sees.
		wantCapsReqs, wantSearches int
		wantLimit                  string
		wantState                  IndexerState
		wantError                  string
		wantStoredMax              int // Limits.Max of the caps stored afterwards, 0: none stored
		wantStatus                 store.IndexerStatus
	}{
		{
			name: "fresh stored caps", stored: 23 * time.Hour,
			wantCapsReqs: 0, wantSearches: 1, wantLimit: "7", wantState: IndexerDone,
			wantStoredMax: 7, wantStatus: store.IndexerOK,
		},
		{
			name: "stale caps are refreshed", stored: 25 * time.Hour,
			wantCapsReqs: 1, wantSearches: 1, wantLimit: "100", wantState: IndexerDone,
			wantStoredMax: 100, wantStatus: store.IndexerOK,
		},
		{
			name: "no caps are fetched", stored: noStored,
			wantCapsReqs: 1, wantSearches: 1, wantLimit: "100", wantState: IndexerDone,
			wantStoredMax: 100, wantStatus: store.IndexerOK,
		},
		{
			name: "stale caps survive a failed refresh", stored: 25 * time.Hour,
			caps:         svcStatusHandler(http.StatusInternalServerError, nil),
			wantCapsReqs: 1, wantSearches: 1, wantLimit: "7", wantState: IndexerDone,
			wantStoredMax: 7, wantStatus: store.IndexerOK,
		},
		{
			name: "no caps and the fetch fails", stored: noStored,
			caps:         svcStatusHandler(http.StatusInternalServerError, nil),
			wantCapsReqs: 1, wantSearches: 0, wantState: IndexerFailed,
			wantError: "Could not reach Alpha.", wantStatus: store.IndexerUnreachable,
		},
		{
			name: "no caps and the key is rejected", stored: noStored,
			caps:         svcXMLErrorHandler(100, "Incorrect user credentials", nil),
			wantCapsReqs: 1, wantSearches: 0, wantState: IndexerFailed,
			wantError: "Alpha rejected the API key.", wantStatus: store.IndexerKeyRejected,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := newSvcRig(t, 0)
			f := newSvcNewznab(t, svcDuneItems("a")...)
			if tc.caps != nil {
				f.setCaps(tc.caps)
			}
			opt := svcNoCaps()
			if tc.stored != noStored {
				opt = svcStoredCaps(svcCapsMax7(), tc.stored)
			}
			id := r.addIndexer("Alpha", f, opt, svcInitialStatus(store.IndexerOK))
			w := r.watch()
			r.start()

			final := w.waitDone(r.mustSearch("dune", SortRelevance).ID)
			ix := svcIndexer(t, final, id)
			if ix.State != tc.wantState || ix.Error != tc.wantError {
				t.Errorf("indexer = %+v, want state %q, error %q", ix, tc.wantState, tc.wantError)
			}
			if n := f.count("caps"); n != tc.wantCapsReqs {
				t.Errorf("caps requests = %d, want %d", n, tc.wantCapsReqs)
			}
			qs := f.searchQueries()
			if len(qs) != tc.wantSearches {
				t.Fatalf("search requests = %d, want %d", len(qs), tc.wantSearches)
			}
			if tc.wantSearches == 1 {
				if got := qs[0].Get("limit"); got != tc.wantLimit {
					t.Errorf("search limit = %q, want %q (caps used: stored Max 7 or fetched Max 100)", got, tc.wantLimit)
				}
			}
			if got := r.st.get(t, id).Status; got != tc.wantStatus {
				t.Errorf("stored status = %q, want %q", got, tc.wantStatus)
			}
			stored := r.st.get(t, id)
			if tc.wantStoredMax == 0 {
				if len(r.st.capsCallList()) != 0 || (tc.stored == noStored && stored.Caps != nil) {
					t.Errorf("caps were stored (%d calls), want none", len(r.st.capsCallList()))
				}
				return
			}
			caps := svcDecodeCaps(t, stored.Caps)
			if caps.Limits.Max != tc.wantStoredMax {
				t.Errorf("stored caps Limits.Max = %d, want %d", caps.Limits.Max, tc.wantStoredMax)
			}
			if tc.wantCapsReqs == 1 && tc.caps == nil {
				calls := r.st.capsCallList()
				if len(calls) != 1 || calls[0].ID != id || !calls[0].FetchedAt.Equal(svcStart) {
					t.Errorf("SetIndexerCaps calls = %+v, want one for %s fetched at %v", calls, id, svcStart)
				}
			} else if n := len(r.st.capsCallList()); n != 0 {
				t.Errorf("SetIndexerCaps called %d times, want 0", n)
			}
		})
	}
}

// svcDecodeCaps parses stored caps JSON.
func svcDecodeCaps(t *testing.T, b []byte) indexer.Caps {
	t.Helper()
	var c indexer.Caps
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatalf("stored caps are not indexer.Caps JSON: %v (%q)", err, b)
	}
	return c
}
