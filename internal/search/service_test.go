package search

import (
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"downstream/internal/store"
)

// Tests of Service.Search and the fan-out (docs/search.md, "Fan-out").

// ROADMAP M4 "Done when": one fast, one slow and one failing indexer; the
// search still returns the fast indexer's results and reports each
// indexer's state.
func TestServiceFanOutFastSlowFailing(t *testing.T) {
	// The deadline is 1.5 s, not shorter, so that the fast and the failing
	// indexer answer well within it on a loaded machine under -race.
	r := newSvcRig(t, 1500*time.Millisecond)
	fast := newSvcNewznab(t, svcDuneItems("fast")...)
	slow := newSvcNewznab(t, svcDuneItems("slow")...)
	slow.setSearch(slow.hang(nil))
	bad := newSvcNewznab(t, svcDuneItems("bad")...)
	bad.setSearch(svcStatusHandler(http.StatusInternalServerError, nil))
	alpha := r.addIndexer("Alpha", fast)
	bravo := r.addIndexer("Bravo", slow)
	charlie := r.addIndexer("Charlie", bad)
	w := r.watch()
	r.start()

	snap := r.mustSearch("dune", SortRelevance)
	final := w.waitDone(snap.ID)

	// The first published snapshot: every indexer searching, nothing yet.
	first := w.of(snap.ID)[0]
	if first.Revision != 1 || !first.Running || len(first.Results) != 0 {
		t.Errorf("first snapshot: revision %d, running %v, %d results; want 1, true, 0",
			first.Revision, first.Running, len(first.Results))
	}
	for _, ix := range first.Indexers {
		if ix.State != IndexerSearching || ix.Duration != 0 || ix.Error != "" {
			t.Errorf("first snapshot, indexer %s: %+v, want searching with no error and duration 0", ix.IndexerName, ix)
		}
	}

	if final.Running {
		t.Error("final snapshot: Running = true")
	}
	// docs/search.md step 5: one revision for the start and one per outcome.
	if final.Revision != 4 {
		t.Errorf("final revision = %d, want 4 (start + 3 outcomes)", final.Revision)
	}
	if len(final.Indexers) != 3 {
		t.Fatalf("final snapshot lists %d indexers, want 3: %+v", len(final.Indexers), final.Indexers)
	}
	for i, id := range []string{alpha, bravo, charlie} {
		if final.Indexers[i].IndexerID != id {
			t.Errorf("Indexers[%d] = %q, want %q (ListIndexers order)", i, final.Indexers[i].IndexerID, id)
		}
	}
	a, b, c := svcIndexer(t, final, alpha), svcIndexer(t, final, bravo), svcIndexer(t, final, charlie)
	if a.State != IndexerDone || a.ResultCount != 2 || a.Error != "" || a.Duration <= 0 {
		t.Errorf("fast indexer = %+v, want done, 2 results, no error, duration > 0", a)
	}
	// docs/search.md "Plain messages": 1.5 s is rounded up to 2 s.
	if b.State != IndexerTimeout || b.ResultCount != 0 || b.Error != "Bravo timed out after 2 s." || b.Duration <= 0 {
		t.Errorf("slow indexer = %+v, want timeout with %q", b, "Bravo timed out after 2 s.")
	}
	if c.State != IndexerFailed || c.ResultCount != 0 || c.Error != "Could not reach Charlie." || c.Duration <= 0 {
		t.Errorf("failing indexer = %+v, want failed with %q", c, "Could not reach Charlie.")
	}
	if len(final.Results) != 2 {
		t.Fatalf("final snapshot has %d results, want the 2 of the fast indexer: %v", len(final.Results), svcTitles(final))
	}
	for _, res := range final.Results {
		if len(res.Sources) != 1 || res.Sources[0].IndexerID != alpha {
			t.Errorf("result %q sources = %+v, want one from the fast indexer", res.Title, res.Sources)
		}
	}
	svcAssertRevisions(t, w.of(snap.ID))

	// Store status (docs/search.md table): answered -> ok and last search;
	// timeout and unreachable -> unreachable, last search kept.
	if ix := r.st.get(t, alpha); ix.Status != store.IndexerOK || !ix.LastSearchAt.Equal(svcStart) {
		t.Errorf("fast indexer stored: status %q, last search %v; want ok, %v", ix.Status, ix.LastSearchAt, svcStart)
	}
	for _, id := range []string{bravo, charlie} {
		if ix := r.st.get(t, id); ix.Status != store.IndexerUnreachable || !ix.LastSearchAt.IsZero() {
			t.Errorf("indexer %s stored: status %q, last search %v; want unreachable and no last search", id, ix.Status, ix.LastSearchAt)
		}
	}
	if n := fast.count("search"); n != 1 {
		t.Errorf("fast indexer got %d search requests, want 1", n)
	}
	if n := fast.count("caps"); n != 0 {
		t.Errorf("fast indexer got %d caps requests, want 0 (fresh stored caps)", n)
	}
	if got := r.mustSnapshot(snap.ID); got.Revision != final.Revision {
		t.Errorf("Snapshot revision = %d, want %d", got.Revision, final.Revision)
	}
}

// docs/search.md "Fan-out" step 5 and "SSE": revision 1 for the first
// snapshot, +1 per change, every revision published once and in order.
func TestServiceRevisions(t *testing.T) {
	r := newSvcRig(t, 0)
	fa := newSvcNewznab(t, svcDuneItems("a")...)
	fb := newSvcNewznab(t, svcDuneItems("b")...)
	relA, relB := make(chan struct{}), make(chan struct{})
	fa.setSearch(fa.block(nil, relA))
	fb.setSearch(fb.block(nil, relB))
	alpha := r.addIndexer("Alpha", fa)
	bravo := r.addIndexer("Bravo", fb)
	w := r.watch()
	r.start()

	snap := r.mustSearch("dune", SortRelevance)
	if snap.Revision != 1 || !snap.Running {
		t.Fatalf("Search returned revision %d, running %v; want 1, true", snap.Revision, snap.Running)
	}
	for _, ix := range snap.Indexers {
		if ix.State != IndexerSearching {
			t.Errorf("indexer %s state = %q, want searching", ix.IndexerName, ix.State)
		}
	}

	close(relA)
	s2 := w.waitRevision(snap.ID, 2)
	if !s2.Running || svcIndexer(t, s2, alpha).State != IndexerDone || svcIndexer(t, s2, bravo).State != IndexerSearching {
		t.Errorf("revision 2 = %+v, want Alpha done, Bravo searching, running", s2.Indexers)
	}
	close(relB)
	s3 := w.waitRevision(snap.ID, 3)
	if s3.Running || svcIndexer(t, s3, bravo).State != IndexerDone {
		t.Errorf("revision 3 = %+v, want both done, not running", s3.Indexers)
	}
	if got := w.of(snap.ID); len(got) != 3 {
		t.Errorf("published %d snapshots, want 3", len(got))
	}
	svcAssertRevisions(t, w.of(snap.ID))
}

// docs/search.md "Fan-out" step 2: a run is keyed by (trimmed text, sort);
// a repeat returns the live run without a new revision.
func TestServiceRepeatSearch(t *testing.T) {
	r := newSvcRig(t, 0)
	f := newSvcNewznab(t, svcDuneItems("a")...)
	entered, release := make(chan struct{}, 4), make(chan struct{})
	f.setSearch(f.block(entered, release))
	r.addIndexer("Alpha", f)
	w := r.watch()
	r.start()

	s1 := r.mustSearch("  dune \t", SortRelevance)
	if s1.Query != "dune" {
		t.Errorf("Snapshot.Query = %q, want the trimmed text %q", s1.Query, "dune")
	}
	if s1.Sort != SortRelevance {
		t.Errorf("Snapshot.Sort = %q, want %q", s1.Sort, SortRelevance)
	}
	// A repeat while the run still searches.
	s2 := r.mustSearch("dune", SortRelevance)
	if s2.ID != s1.ID || s2.Revision != s1.Revision || !s2.Running {
		t.Errorf("repeat while running: id %q rev %d running %v; want id %q rev %d running true",
			s2.ID, s2.Revision, s2.Running, s1.ID, s1.Revision)
	}
	close(release)
	final := w.waitDone(s1.ID)

	// A repeat after the run finished.
	s3 := r.mustSearch("dune", SortRelevance)
	if s3.ID != s1.ID || s3.Running || s3.Revision != final.Revision {
		t.Errorf("repeat after finish: id %q rev %d running %v; want id %q rev %d running false",
			s3.ID, s3.Revision, s3.Running, s1.ID, final.Revision)
	}
	if n := f.count("search"); n != 1 {
		t.Errorf("indexer got %d search requests for three identical searches, want 1", n)
	}
	// Another sort is another run.
	s4 := r.mustSearch("dune", SortAge)
	if s4.ID == s1.ID {
		t.Errorf("sort age returned the run of sort relevance (id %q)", s4.ID)
	}
	if s4.Sort != SortAge {
		t.Errorf("Snapshot.Sort = %q, want %q", s4.Sort, SortAge)
	}
	svcAssertRevisions(t, w.of(s1.ID))
}

// docs/search.md "Fan-out" step 4 and "Lifetime": answers are cached per
// (indexer id, URL, encoded request) for 15 minutes, across runs.
func TestServiceResponseCache(t *testing.T) {
	r := newSvcRig(t, 0)
	f := newSvcNewznab(t, svcDuneItems("a")...)
	r.addIndexer("Alpha", f)
	w := r.watch()
	r.start()

	first := r.mustSearch("dune", SortRelevance)
	w.waitDone(first.ID)
	if n := f.count("search"); n != 1 {
		t.Fatalf("search requests after the first run = %d, want 1", n)
	}

	// Same request planned from another text: a new run, answered from the
	// cache, so it returns finished.
	second := r.mustSearch("DUNE", SortRelevance)
	if second.ID == first.ID {
		t.Fatalf("a different raw text returned the same run %q", second.ID)
	}
	if second.Running {
		t.Errorf("fully cached run returned Running = true: %+v", second.Indexers)
	}
	if ix := second.Indexers[0]; ix.State != IndexerDone || ix.ResultCount != 2 {
		t.Errorf("cached run indexer = %+v, want done with 2 results", ix)
	}
	if len(second.Results) != 2 {
		t.Errorf("cached run has %d results, want 2", len(second.Results))
	}
	// Same text, another sort: a new run again, same request.
	third := r.mustSearch("dune", SortAge)
	if third.ID == first.ID || third.ID == second.ID {
		t.Errorf("sort age run id %q equals an earlier run", third.ID)
	}
	if third.Running {
		t.Error("run answered from the cache returned Running = true")
	}
	if n := f.count("search"); n != 1 {
		t.Errorf("search requests = %d, want still 1 (response cache)", n)
	}

	// Inside the TTL (docs: 15 min from the response).
	r.clock.Advance(14 * time.Minute)
	fourth := r.mustSearch("dUNE", SortRelevance)
	w.waitDone(fourth.ID)
	if n := f.count("search"); n != 1 {
		t.Errorf("search requests after 14 min = %d, want still 1", n)
	}

	// Past the TTL.
	r.clock.Advance(2 * time.Minute)
	fifth := r.mustSearch("duNE", SortRelevance)
	w.waitDone(fifth.ID)
	if n := f.count("search"); n != 2 {
		t.Errorf("search requests after 16 min = %d, want 2 (cache expired)", n)
	}
}

// docs/search.md "Fan-out" step 4: only successful responses are cached.
func TestServiceResponseCacheSkipsFailures(t *testing.T) {
	r := newSvcRig(t, 0)
	f := newSvcNewznab(t, svcDuneItems("a")...)
	f.setSearch(svcStatusHandler(http.StatusInternalServerError, nil))
	r.addIndexer("Alpha", f)
	w := r.watch()
	r.start()

	w.waitDone(r.mustSearch("dune", SortRelevance).ID)
	f.serveDefault()
	s := r.mustSearch("DUNE", SortRelevance)
	final := w.waitDone(s.ID)
	if n := f.count("search"); n != 2 {
		t.Errorf("search requests = %d, want 2 (a failure is not cached)", n)
	}
	if ix := final.Indexers[0]; ix.State != IndexerDone {
		t.Errorf("second run indexer = %+v, want done", ix)
	}
}

// docs/search.md "Fan-out" step 3 and decisions: indexer: narrows the asked
// set; indexers[] lists only the asked ones in ListIndexers order.
func TestServiceIndexerOperator(t *testing.T) {
	tests := []struct {
		name  string
		query string
		// want are the asked indexers' names, in order.
		want []string
	}{
		// search-syntax.md "indexer:": positive = only the matching ones.
		{"include by name", "indexer:bravo dune", []string{"Bravo"}},
		{"include by id", "indexer:ix-charlie dune", []string{"Charlie"}},
		{"include two", "indexer:charlie,alpha dune", []string{"Alpha", "Charlie"}},
		// Negated = all enabled except the matching ones.
		{"exclude one", "-indexer:alpha dune", []string{"Bravo", "Charlie"}},
		// decisions: narrowing to nothing is not an error.
		{"exclude all", "-indexer:alpha -indexer:bravo -indexer:charlie dune", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := newSvcRig(t, 0)
			fakes := map[string]*svcNewznab{}
			for _, n := range []string{"Alpha", "Bravo", "Charlie"} {
				fakes[n] = newSvcNewznab(t, svcDuneItems(n)...)
				r.addIndexer(n, fakes[n])
			}
			w := r.watch()
			r.start()

			snap := r.mustSearch(tc.query, SortRelevance)
			final := w.waitDone(snap.ID)
			var got []string
			for _, ix := range final.Indexers {
				got = append(got, ix.IndexerName)
			}
			if fmt.Sprint(got) != fmt.Sprint(tc.want) {
				t.Errorf("asked indexers = %v, want %v", got, tc.want)
			}
			if final.Running {
				t.Error("final snapshot is still running")
			}
			for name, f := range fakes {
				want := 0
				for _, n := range tc.want {
					if n == name {
						want = 1
					}
				}
				if got := f.count("search"); got != want {
					t.Errorf("%s got %d search requests, want %d", name, got, want)
				}
			}
		})
	}
}

// api.md: no enabled indexer is ErrNoIndexers; disabled ones do not count.
func TestServiceNoIndexers(t *testing.T) {
	tests := []struct {
		name string
		add  func(r *svcRig, f *svcNewznab)
	}{
		{"empty store", func(*svcRig, *svcNewznab) {}},
		{"only disabled", func(r *svcRig, f *svcNewznab) { r.addIndexer("Alpha", f, svcDisabled()) }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := newSvcRig(t, 0)
			f := newSvcNewznab(t, svcDuneItems("a")...)
			tc.add(r, f)
			r.start()
			_, err := r.svc.Search(r.ctx(), "dune", SortRelevance)
			if !errors.Is(err, ErrNoIndexers) {
				t.Errorf("Search error = %v, want ErrNoIndexers", err)
			}
			if n := f.count("search") + f.count("caps"); n != 0 {
				t.Errorf("a disabled indexer got %d requests, want 0", n)
			}
		})
	}
}

// A disabled indexer next to an enabled one is not asked and not listed.
func TestServiceDisabledIndexerIgnored(t *testing.T) {
	r := newSvcRig(t, 0)
	on := newSvcNewznab(t, svcDuneItems("on")...)
	off := newSvcNewznab(t, svcDuneItems("off")...)
	r.addIndexer("Alpha", on)
	r.addIndexer("Bravo", off, svcDisabled())
	w := r.watch()
	r.start()

	final := w.waitDone(r.mustSearch("dune", SortRelevance).ID)
	if len(final.Indexers) != 1 || final.Indexers[0].IndexerName != "Alpha" {
		t.Errorf("indexers = %+v, want only Alpha", final.Indexers)
	}
	if n := off.count("search") + off.count("caps"); n != 0 {
		t.Errorf("disabled indexer got %d requests, want 0", n)
	}
}

// docs/search.md "Plain messages" and the errors table: how an indexer's
// answer becomes state, message and stored status.
func TestServiceIndexerOutcomes(t *testing.T) {
	tests := []struct {
		name    string
		handler http.HandlerFunc
		initial store.IndexerStatus
		state   IndexerState
		message string
		// wantStatus is the stored status afterwards.
		wantStatus store.IndexerStatus
		// searched is whether last_search_at is set to Now.
		searched bool
	}{
		{
			name: "success without items", handler: svcEmptyRSSHandler(), initial: store.IndexerUntested,
			state: IndexerDone, wantStatus: store.IndexerOK, searched: true,
		},
		{
			name: "newznab code 100", handler: svcXMLErrorHandler(100, "Incorrect user credentials", nil), initial: store.IndexerOK,
			state: IndexerFailed, message: "Alpha rejected the API key.", wantStatus: store.IndexerKeyRejected, searched: true,
		},
		{
			name: "HTTP 401", handler: svcStatusHandler(http.StatusUnauthorized, nil), initial: store.IndexerOK,
			state: IndexerFailed, message: "Alpha rejected the API key.", wantStatus: store.IndexerKeyRejected, searched: true,
		},
		{
			name: "HTTP 500", handler: svcStatusHandler(http.StatusInternalServerError, nil), initial: store.IndexerOK,
			state: IndexerFailed, message: "Could not reach Alpha.", wantStatus: store.IndexerUnreachable,
		},
		{
			name: "connection dropped", handler: svcAbortHandler(), initial: store.IndexerOK,
			state: IndexerFailed, message: "Could not reach Alpha.", wantStatus: store.IndexerUnreachable,
		},
		{
			name: "web page instead of Newznab", handler: svcHTMLHandler(), initial: store.IndexerOK,
			state:   IndexerFailed,
			message: "Alpha did not answer like a Newznab indexer. Check the URL.", wantStatus: store.IndexerUnreachable,
		},
		// "other codes (200-203, 900, ...)": status unchanged, but the
		// indexer answered, so last_search_at is set.
		{
			name: "other newznab code", handler: svcXMLErrorHandler(200, "Missing parameter", nil), initial: store.IndexerOK,
			state: IndexerFailed, message: "Alpha answered: Missing parameter", wantStatus: store.IndexerOK, searched: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := newSvcRig(t, 0)
			f := newSvcNewznab(t, svcDuneItems("a")...)
			f.setSearch(tc.handler)
			id := r.addIndexer("Alpha", f, svcInitialStatus(tc.initial))
			w := r.watch()
			r.start()

			final := w.waitDone(r.mustSearch("dune", SortRelevance).ID)
			ix := svcIndexer(t, final, id)
			if ix.State != tc.state || ix.Error != tc.message || ix.ResultCount != 0 {
				t.Errorf("indexer = %+v, want state %q, error %q, no results", ix, tc.state, tc.message)
			}
			if ix.Duration <= 0 {
				t.Errorf("Duration = %v, want > 0 for a finished indexer", ix.Duration)
			}
			stored := r.st.get(t, id)
			if stored.Status != tc.wantStatus {
				t.Errorf("stored status = %q, want %q", stored.Status, tc.wantStatus)
			}
			if tc.searched && !stored.LastSearchAt.Equal(svcStart) {
				t.Errorf("last search = %v, want %v (the indexer answered)", stored.LastSearchAt, svcStart)
			}
			if !tc.searched && !stored.LastSearchAt.IsZero() {
				t.Errorf("last search = %v, want unchanged (zero): the indexer did not answer", stored.LastSearchAt)
			}
		})
	}
}

// docs/search.md "Planning a request": an IMDb id without words and no
// imdbid support is ErrCannotSearch: failed with its message, no request,
// no store update. It needs no network, so Search returns it finished.
func TestServiceCannotSearch(t *testing.T) {
	r := newSvcRig(t, 0)
	f := newSvcNewznab(t, svcDuneItems("a")...)
	id := r.addIndexer("Alpha", f)
	w := r.watch()
	r.start()

	snap := r.mustSearch("imdb:tt3230854", SortRelevance)
	if snap.Running {
		t.Errorf("Search returned Running = true, want false (no request needed): %+v", snap.Indexers)
	}
	final := w.waitDone(snap.ID)
	ix := svcIndexer(t, final, id)
	if ix.State != IndexerFailed || ix.Error != "Alpha cannot search by IMDb id." {
		t.Errorf("indexer = %+v, want failed with %q", ix, "Alpha cannot search by IMDb id.")
	}
	if n := f.count("search"); n != 0 {
		t.Errorf("indexer got %d search requests, want 0", n)
	}
	if n := r.st.statusCallCount(); n != 0 {
		t.Errorf("SetIndexerStatus called %d times, want 0 (decisions: ErrCannotSearch is not stored)", n)
	}
}

// docs/search.md "Lifetime": a run lives 15 minutes after its last access.
func TestServiceRunExpiry(t *testing.T) {
	r := newSvcRig(t, 0)
	f := newSvcNewznab(t, svcDuneItems("a")...)
	id := r.addIndexer("Alpha", f)
	w := r.watch()
	r.start()

	snap := r.mustSearch("dune", SortRelevance)
	final := w.waitDone(snap.ID)
	resultID := final.Results[0].ID

	r.clock.Advance(15*time.Minute + time.Second)
	if _, err := r.svc.Snapshot(r.ctx(), snap.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("Snapshot after 15 min: error = %v, want ErrNotFound", err)
	}
	if _, err := r.svc.Retry(r.ctx(), snap.ID, id); !errors.Is(err, ErrNotFound) {
		t.Errorf("Retry after 15 min: error = %v, want ErrNotFound", err)
	}
	if _, err := r.svc.Grab(r.ctx(), resultID); !errors.Is(err, ErrNotFound) {
		t.Errorf("Grab after 15 min: error = %v, want ErrNotFound", err)
	}
	// The same search again is a new run.
	again := r.mustSearch("dune", SortRelevance)
	if again.ID == snap.ID {
		t.Errorf("an expired run was returned again (id %q)", again.ID)
	}
}

// docs/search.md "Lifetime": every access (POST that hits it, GET, retry,
// grab) renews the run.
func TestServiceRunRenewal(t *testing.T) {
	renewers := []struct {
		name  string
		renew func(r *svcRig, snap Snapshot) error
	}{
		{"snapshot", func(r *svcRig, snap Snapshot) error {
			_, err := r.svc.Snapshot(r.ctx(), snap.ID)
			return err
		}},
		{"repeat search", func(r *svcRig, snap Snapshot) error {
			s, err := r.svc.Search(r.ctx(), "dune", SortRelevance)
			if err == nil && s.ID != snap.ID {
				return fmt.Errorf("repeat search returned run %q, want %q", s.ID, snap.ID)
			}
			return err
		}},
		{"grab", func(r *svcRig, snap Snapshot) error {
			_, err := r.svc.Grab(r.ctx(), snap.Results[0].ID)
			return err
		}},
	}
	for _, tc := range renewers {
		t.Run(tc.name, func(t *testing.T) {
			r := newSvcRig(t, 0)
			f := newSvcNewznab(t, svcDuneItems("a")...)
			r.addIndexer("Alpha", f)
			svcValidNZB(t)
			w := r.watch()
			r.start()

			snap := w.waitDone(r.mustSearch("dune", SortRelevance).ID)
			r.clock.Advance(10 * time.Minute)
			if err := tc.renew(r, snap); err != nil {
				t.Fatalf("access after 10 min: %v", err)
			}
			// 20 min after the start, 10 after the last access.
			r.clock.Advance(10 * time.Minute)
			if _, err := r.svc.Snapshot(r.ctx(), snap.ID); err != nil {
				t.Errorf("Snapshot 10 min after the last access: %v, want the run to be alive", err)
			}
		})
	}
}

// docs/search.md "Lifetime": at most 50 runs; the least recently used goes
// first.
func TestServiceRunLimit(t *testing.T) {
	r := newSvcRig(t, 0)
	f := newSvcNewznab(t, svcDuneItems("a")...)
	r.addIndexer("Alpha", f)
	w := r.watch()
	r.start()

	if MaxRuns != 50 {
		t.Fatalf("MaxRuns = %d, want 50", MaxRuns)
	}
	ids := make([]string, 0, MaxRuns+1)
	run := func(i int) {
		t.Helper()
		snap := r.mustSearch(fmt.Sprintf("dune run%d", i), SortRelevance)
		w.waitDone(snap.ID)
		ids = append(ids, snap.ID)
		r.clock.Advance(time.Second)
	}
	for i := range MaxRuns {
		run(i)
	}
	// Touch the oldest run; the second oldest is now the least recently
	// used.
	if _, err := r.svc.Snapshot(r.ctx(), ids[0]); err != nil {
		t.Fatalf("Snapshot of run 0: %v", err)
	}
	r.clock.Advance(time.Second)
	run(MaxRuns)

	if _, err := r.svc.Snapshot(r.ctx(), ids[1]); !errors.Is(err, ErrNotFound) {
		t.Errorf("Snapshot of the least recently used run: error = %v, want ErrNotFound", err)
	}
	for _, i := range []int{0, 2, MaxRuns} {
		if _, err := r.svc.Snapshot(r.ctx(), ids[i]); err != nil {
			t.Errorf("Snapshot of run %d: %v, want it kept", i, err)
		}
	}
}

// docs/search.md "Library flags": alreadyDownloaded / inQueue from the
// normalized title against ReleaseNames, recomputed on every read.
func TestServiceLibraryFlags(t *testing.T) {
	items := []svcItem{
		{Title: "Dune.2021.1080p.WEB-DL.x264-GRP", GUID: "g1", Size: 4 << 30, Grabs: 1, Cat: 2000},
		{Title: "Dune.Part.Two.2024.2160p.WEB-DL.x265-GRP", GUID: "g2", Size: 20 << 30, Grabs: 1, Cat: 2000},
		{Title: "Dune.Messiah.2026.720p.HDTV.x264-OTHER", GUID: "g3", Size: 2 << 30, Grabs: 1, Cat: 2000},
	}
	// The names are normalized before comparing (dedupe.go NormalizeTitle):
	// case, separators and a trailing .nzb do not matter.
	flagged := store.ReleaseNames{
		Completed: []string{"dune 2021 1080p WEB-DL x264-grp"},
		Queued:    []string{"Dune.Part.Two.2024.2160p.WEB-DL.x265-GRP.nzb"},
	}
	wantFlags := func(t *testing.T, s Snapshot, flagged bool) {
		t.Helper()
		for _, c := range []struct {
			title      string
			done, quer bool
		}{
			{items[0].Title, flagged, false},
			{items[1].Title, false, flagged},
			{items[2].Title, false, false},
		} {
			res := svcFindResult(t, s, c.title)
			if res.AlreadyDownloaded != c.done || res.InQueue != c.quer {
				t.Errorf("rev %d, %s: AlreadyDownloaded %v InQueue %v; want %v, %v",
					s.Revision, c.title, res.AlreadyDownloaded, res.InQueue, c.done, c.quer)
			}
		}
	}

	t.Run("known when the snapshot is built", func(t *testing.T) {
		r := newSvcRig(t, 0)
		r.addIndexer("Alpha", newSvcNewznab(t, items...))
		r.st.setNames(flagged)
		w := r.watch()
		r.start()
		wantFlags(t, w.waitDone(r.mustSearch("dune", SortRelevance).ID), true)
	})

	t.Run("recomputed on Snapshot", func(t *testing.T) {
		r := newSvcRig(t, 0)
		r.addIndexer("Alpha", newSvcNewznab(t, items...))
		w := r.watch()
		r.start()

		snap := r.mustSearch("dune", SortRelevance)
		final := w.waitDone(snap.ID)
		wantFlags(t, final, false)
		// Nothing changed: a read returns the same revision.
		if got := r.mustSnapshot(snap.ID); got.Revision != final.Revision {
			t.Errorf("Snapshot with unchanged flags: revision %d, want %d", got.Revision, final.Revision)
		}

		r.st.setNames(flagged)
		got := r.mustSnapshot(snap.ID)
		if got.Revision != final.Revision+1 {
			t.Errorf("Snapshot after the flags changed: revision %d, want %d", got.Revision, final.Revision+1)
		}
		wantFlags(t, got, true)
		published := w.waitRevision(snap.ID, got.Revision)
		wantFlags(t, published, true)

		// Read again with the same names: same revision, nothing published.
		if again := r.mustSnapshot(snap.ID); again.Revision != got.Revision {
			t.Errorf("second Snapshot: revision %d, want %d", again.Revision, got.Revision)
		}
		// Clearing the names is a change too.
		r.st.setNames(store.ReleaseNames{})
		cleared := r.mustSnapshot(snap.ID)
		if cleared.Revision != got.Revision+1 {
			t.Errorf("Snapshot after clearing: revision %d, want %d", cleared.Revision, got.Revision+1)
		}
		wantFlags(t, cleared, false)
		w.waitRevision(snap.ID, cleared.Revision)
		// No duplicate or skipped revision was published.
		svcAssertRevisions(t, w.of(snap.ID))
	})
}

// engine broker rules (docs/search.md "SSE"): never blocks, a subscriber
// that falls 256 behind is dropped and its channel closed; cancel closes the
// channel.
func TestServiceSubscribers(t *testing.T) {
	t.Run("slow subscriber is dropped", func(t *testing.T) {
		r := newSvcRig(t, 0)
		r.addIndexer("Alpha", newSvcNewznab(t, svcDuneItems("a")...))
		slow, cancelSlow := r.svc.Subscribe()
		defer cancelSlow()
		w := r.watch()
		r.start()

		snap := r.mustSearch("dune", SortRelevance)
		w.waitDone(snap.ID)
		// Every flag change is a new revision: more than 256 of them.
		names := []store.ReleaseNames{
			{Completed: []string{"Dune.2021.1080p.WEB-DL.x264-GRP"}},
			{},
		}
		const changes = 300
		var last Snapshot
		for i := range changes {
			r.st.setNames(names[i%2])
			last = r.mustSnapshot(snap.ID)
			// Keep the reading subscriber caught up so that only the
			// slow one can fall behind.
			w.waitRevision(snap.ID, last.Revision)
		}
		if want := int64(2 + changes); last.Revision != want {
			t.Fatalf("revision after %d changes = %d, want %d", changes, last.Revision, want)
		}
		// The reading subscriber saw everything, in order.
		svcAssertRevisions(t, w.of(snap.ID))

		// The slow one got at most its buffer and then a closed channel.
		n := 0
		timeout := time.After(svcWait)
		for open := true; open; {
			select {
			case _, ok := <-slow:
				if ok {
					n++
				}
				open = ok
			case <-timeout:
				t.Fatalf("the slow subscriber's channel was not closed after %d snapshots", n)
			}
		}
		if n > 256 {
			t.Errorf("slow subscriber received %d snapshots, want at most its buffer of 256", n)
		}
		if n == 0 {
			t.Error("slow subscriber received nothing before it was dropped")
		}
	})

	t.Run("cancel closes the channel", func(t *testing.T) {
		r := newSvcRig(t, 0)
		ch, cancel := r.svc.Subscribe()
		cancel()
		cancel() // a second call is harmless
		select {
		case _, ok := <-ch:
			if ok {
				t.Error("received a snapshot after cancel")
			}
		case <-time.After(2 * time.Second):
			t.Error("channel not closed after cancel")
		}
	})
}

// docs/search.md "Snapshot build" and Facets "Disjunctive counting": the
// results and resultCount hold only what passes the local filter, while the
// resolution facet still counts the 1080p release that res:2160p hides.
func TestServiceFacetsCountHiddenSiblings(t *testing.T) {
	r := newSvcRig(t, 0)
	fa := newSvcNewznab(t, svcDuneItems("a")...)
	fb := newSvcNewznab(t, svcDuneItems("b")[0]) // only the 1080p release
	alpha := r.addIndexer("Alpha", fa)
	bravo := r.addIndexer("Bravo", fb)
	w := r.watch()
	r.start()

	snap := r.mustSearch("dune res:2160p", SortRelevance)
	final := w.waitDone(snap.ID)

	const uhd = "Dune.Part.Two.2024.2160p.WEB-DL.x265-GRP"
	if got := svcTitles(final); len(got) != 1 || got[0] != uhd {
		t.Fatalf("results = %v, want only %q", got, uhd)
	}
	// resultCount counts visible results only (search.md Facets "Details").
	if ix := svcIndexer(t, final, alpha); ix.ResultCount != 1 {
		t.Errorf("Alpha resultCount = %d, want 1 (the visible 2160p result)", ix.ResultCount)
	}
	if ix := svcIndexer(t, final, bravo); ix.ResultCount != 0 {
		t.Errorf("Bravo resultCount = %d, want 0 (its only result is hidden)", ix.ResultCount)
	}
	facetCheck(t, final.Facets, map[FacetKey]string{
		// Its own selection is left out: the deduped 1080p result counts.
		FacetResolution: "1080p=1, 2160p=1",
		// Every other facet counts the 2160p result only.
		FacetIndexer: "Alpha=1",
		FacetSize:    "Over 20 GB=1",
	})
}
