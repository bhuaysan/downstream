package search

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sync"
	"testing"
	"time"
)

// Statistics the service records (M13 T3, ROADMAP M13 "Decisions"): one
// RecordIndexerSearch per indexer request that was answered or failed, with
// the real latency of the request, and one RecordIndexerGrab per NZB that
// was delivered. The service reaches the store through Deps.Stats, a small
// interface of its own (CLAUDE.md "Define interfaces in the package that
// uses them"); the fake below plugs in there, so these tests do not depend
// on the store implementation.

// svcSearchRec is one RecordIndexerSearch call.
type svcSearchRec struct {
	Name    string
	At      time.Time
	Latency time.Duration
	Failed  bool
}

// svcGrabRec is one RecordIndexerGrab call.
type svcGrabRec struct {
	Name string
	At   time.Time
}

// svcStatsFake is a StatsRecorder that keeps its calls. err, when set, is
// what both methods return after recording.
type svcStatsFake struct {
	mu       sync.Mutex
	searches []svcSearchRec
	grabs    []svcGrabRec
	err      error
}

var _ StatsRecorder = (*svcStatsFake)(nil)

func (f *svcStatsFake) RecordIndexerSearch(_ context.Context, name string, at time.Time, latency time.Duration, failed bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.searches = append(f.searches, svcSearchRec{Name: name, At: at, Latency: latency, Failed: failed})
	return f.err
}

func (f *svcStatsFake) RecordIndexerGrab(_ context.Context, name string, at time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.grabs = append(f.grabs, svcGrabRec{Name: name, At: at})
	return f.err
}

func (f *svcStatsFake) searchList() []svcSearchRec {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.searches)
}

func (f *svcStatsFake) grabList() []svcGrabRec {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.grabs)
}

// searchesOf returns the recorded searches of one indexer name.
func (f *svcStatsFake) searchesOf(name string) []svcSearchRec {
	return slices.DeleteFunc(f.searchList(), func(s svcSearchRec) bool { return s.Name != name })
}

// waitSearches waits until n searches were recorded and returns them. The
// service may record before or after it publishes the snapshot, so the test
// waits for the call instead of assuming an order.
func (f *svcStatsFake) waitSearches(t *testing.T, n int) []svcSearchRec {
	t.Helper()
	deadline := time.Now().Add(svcWait)
	for {
		if got := f.searchList(); len(got) >= n {
			return got
		}
		if time.Now().After(deadline) {
			t.Fatalf("recorded %d searches after %v, want %d", len(f.searchList()), svcWait, n)
		}
		time.Sleep(time.Millisecond)
	}
}

// svcStatsRig is a rig whose service records into a fake.
func svcStatsRig(t *testing.T, timeout time.Duration, fake *svcStatsFake) *svcRig {
	t.Helper()
	r := newSvcRig(t, timeout)
	r.svc.deps.Stats = fake
	return r
}

// ROADMAP M13 "Done when": indexer searches and errors are counted. Each
// asked indexer gets exactly one record per request; failed is true when
// the request failed or ran into the per-indexer deadline; the latency is
// the time the request took, never 0.
func TestServiceRecordsSearches(t *testing.T) {
	tests := []struct {
		name string
		// bravo changes how the second indexer answers; nil answers.
		bravo      func(f *svcNewznab) http.HandlerFunc
		timeout    time.Duration
		wantFailed bool
		// minLatency is the least latency Bravo's record must carry.
		minLatency time.Duration
	}{
		{name: "both answer", bravo: nil, wantFailed: false},
		{
			name:       "http 500",
			bravo:      func(*svcNewznab) http.HandlerFunc { return svcStatusHandler(http.StatusInternalServerError, nil) },
			wantFailed: true,
		},
		{
			// A refused key is an answer of the indexer, and still a failed
			// search.
			name:       "key rejected",
			bravo:      func(*svcNewznab) http.HandlerFunc { return svcXMLErrorHandler(100, "Incorrect user credentials", nil) },
			wantFailed: true,
		},
		{
			name:       "connection dropped",
			bravo:      func(*svcNewznab) http.HandlerFunc { return svcAbortHandler() },
			wantFailed: true,
		},
		{
			// Deps.Timeout is the per-indexer deadline: the record of a
			// timed-out indexer carries the time it waited.
			name:       "timeout",
			bravo:      func(f *svcNewznab) http.HandlerFunc { return f.hang(nil) },
			timeout:    300 * time.Millisecond,
			wantFailed: true,
			minLatency: 150 * time.Millisecond,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := &svcStatsFake{}
			r := svcStatsRig(t, tt.timeout, fake)
			alpha := newSvcNewznab(t, svcDuneItems("alpha")...)
			bravo := newSvcNewznab(t, svcDuneItems("bravo")...)
			if tt.bravo != nil {
				bravo.setSearch(tt.bravo(bravo))
			}
			r.addIndexer("Alpha", alpha)
			r.addIndexer("Bravo", bravo)
			w := r.watch()
			r.start()

			snap := r.mustSearch("dune", SortRelevance)
			w.waitDone(snap.ID)
			got := fake.waitSearches(t, 2)

			if len(got) != 2 {
				t.Fatalf("recorded %d searches %+v, want exactly one per indexer", len(got), got)
			}
			a, b := fake.searchesOf("Alpha"), fake.searchesOf("Bravo")
			if len(a) != 1 || len(b) != 1 {
				t.Fatalf("searches: Alpha %d, Bravo %d (all: %+v), want 1 each; the record carries the indexer name, not its id", len(a), len(b), got)
			}
			if a[0].Failed {
				t.Errorf("Alpha failed = true, want false (it answered)")
			}
			if b[0].Failed != tt.wantFailed {
				t.Errorf("Bravo failed = %v, want %v", b[0].Failed, tt.wantFailed)
			}
			for _, rec := range []svcSearchRec{a[0], b[0]} {
				if rec.Latency <= 0 {
					t.Errorf("%s latency = %v, want above 0", rec.Name, rec.Latency)
				}
				// The service clock (Deps.Now) decides the day.
				if !rec.At.Equal(svcStart) {
					t.Errorf("%s at = %v, want the service clock %v", rec.Name, rec.At, svcStart)
				}
			}
			if b[0].Latency < tt.minLatency {
				t.Errorf("Bravo latency = %v, want at least %v", b[0].Latency, tt.minLatency)
			}
		})
	}
}

// docs/search.md "Fan-out" step 2: a search with the text and sort of a
// live run reuses it and asks no indexer, so it records nothing.
func TestServiceReusedRunRecordsNothing(t *testing.T) {
	fake := &svcStatsFake{}
	r := svcStatsRig(t, 0, fake)
	r.addIndexer("Alpha", newSvcNewznab(t, svcDuneItems("alpha")...))
	w := r.watch()
	r.start()

	first := r.mustSearch("dune", SortRelevance)
	w.waitDone(first.ID)
	fake.waitSearches(t, 1)

	again := r.mustSearch("dune", SortRelevance)
	if again.ID != first.ID {
		t.Fatalf("second search started run %s, want the live run %s", again.ID, first.ID)
	}
	if got := fake.searchList(); len(got) != 1 {
		t.Errorf("recorded %d searches %+v after a reused run, want 1", len(got), got)
	}
}

// docs/search.md "Fan-out": Retry asks one indexer again, and that is a new
// request: it records a second search for that indexer only.
func TestServiceRetryRecordsASearch(t *testing.T) {
	fake := &svcStatsFake{}
	r := svcStatsRig(t, 0, fake)
	alpha := newSvcNewznab(t, svcDuneItems("alpha")...)
	bravo := newSvcNewznab(t, svcDuneItems("bravo")...)
	bravo.setSearch(svcStatusHandler(http.StatusInternalServerError, nil))
	r.addIndexer("Alpha", alpha)
	bravoID := r.addIndexer("Bravo", bravo)
	w := r.watch()
	r.start()

	snap := r.mustSearch("dune", SortRelevance)
	w.waitDone(snap.ID)
	fake.waitSearches(t, 2)

	bravo.serveDefault()
	if _, err := r.svc.Retry(r.ctx(), snap.ID, bravoID); err != nil {
		t.Fatalf("Retry: %v", err)
	}
	fake.waitSearches(t, 3)

	if a := fake.searchesOf("Alpha"); len(a) != 1 {
		t.Errorf("Alpha records = %+v, want 1 (it was not retried)", a)
	}
	b := fake.searchesOf("Bravo")
	if len(b) != 2 || !b[0].Failed || b[1].Failed {
		t.Errorf("Bravo records = %+v, want two: the failed search, then the retry that worked", b)
	}
}

// A store that cannot book the statistics must not fail the search or the
// grab (CLAUDE.md "Do not swallow errors": the service logs and goes on).
func TestServiceStatsErrorDoesNotFailSearchOrGrab(t *testing.T) {
	fake := &svcStatsFake{err: errors.New("disk full")}
	g := newStatsGrabRig(t, fake)

	if got := g.snap.Indexers; len(got) != 2 || got[0].State != IndexerDone || got[1].State != IndexerDone {
		t.Fatalf("indexer states = %+v, want both done although recording failed", got)
	}
	grabbed, err := g.svc.Grab(g.ctx(), g.result.ID)
	if err != nil {
		t.Fatalf("Grab: %v", err)
	}
	if grabbed.IndexerName != "Bravo" {
		t.Errorf("IndexerName = %q, want Bravo", grabbed.IndexerName)
	}
	if got := fake.grabList(); len(got) != 1 {
		t.Errorf("grab records = %+v, want 1 (the service tried to record)", got)
	}
}

// svcStatsGrabRig is a finished run whose one result has two sources: Bravo
// (500 grabs, tried first) and Alpha (10 grabs), like svcGrabRig, but with a
// recorder in place before the service starts.
type svcStatsGrabRig struct {
	*svcRig
	alpha, bravo *svcNewznab
	snap         Snapshot
	result       Result
}

func newStatsGrabRig(t *testing.T, fake *svcStatsFake) *svcStatsGrabRig {
	t.Helper()
	r := svcStatsRig(t, 0, fake)
	item := func(guid string, grabs int) svcItem {
		return svcItem{Title: svcGrabTitle, GUID: guid, Size: 4 << 30, Grabs: grabs, Cat: 2000}
	}
	g := &svcStatsGrabRig{
		svcRig: r,
		alpha:  newSvcNewznab(t, item("alpha-1", 10)),
		bravo:  newSvcNewznab(t, item("bravo-1", 500)),
	}
	r.addIndexer("Alpha", g.alpha)
	r.addIndexer("Bravo", g.bravo)
	w := r.watch()
	r.start()
	g.snap = w.waitDone(r.mustSearch("dune", SortRelevance).ID)
	if len(g.snap.Results) != 1 || len(g.snap.Results[0].Sources) != 2 {
		t.Fatalf("grab rig: results %v, want one merged result with 2 sources", svcTitles(g.snap))
	}
	g.result = g.snap.Results[0]
	return g
}

// ROADMAP M13 "Done when": grabs are counted, for the indexer that
// delivered the NZB (Grabbed.IndexerName), once per grab. A source that
// failed before the delivering one is not a grab.
func TestServiceGrabRecordsOneGrab(t *testing.T) {
	valid := svcValidNZB(t)
	ok := svcNZBHandler(valid)
	http500 := svcStatusHandler(http.StatusInternalServerError, nil)
	noFiles := svcNZBHandler([]byte(svcNoFilesNZB))
	tests := []struct {
		name         string
		bravo, alpha http.HandlerFunc
		// want is the indexer that gets the grab, "" when none does.
		want string
	}{
		{name: "best source delivers", bravo: ok, alpha: ok, want: "Bravo"},
		{name: "best source fails, next delivers", bravo: http500, alpha: ok, want: "Alpha"},
		{name: "best source sends an NZB that does not parse", bravo: noFiles, alpha: ok, want: "Alpha"},
		{name: "every source fails", bravo: http500, alpha: http500, want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := &svcStatsFake{}
			g := newStatsGrabRig(t, fake)
			g.bravo.setNZB(tt.bravo)
			g.alpha.setNZB(tt.alpha)

			_, err := g.svc.Grab(g.ctx(), g.result.ID)
			if (err == nil) != (tt.want != "") {
				t.Fatalf("Grab error = %v, want an error only when every source fails", err)
			}
			got := fake.grabList()
			if tt.want == "" {
				if len(got) != 0 {
					t.Errorf("grab records = %+v, want none (nothing was delivered)", got)
				}
				return
			}
			if len(got) != 1 || got[0].Name != tt.want {
				t.Fatalf("grab records = %+v, want exactly one for %s", got, tt.want)
			}
			if !got[0].At.Equal(svcStart) {
				t.Errorf("grab at = %v, want the service clock %v", got[0].At, svcStart)
			}
		})
	}
}

// A grab of an unknown result asks no indexer and records nothing.
func TestServiceGrabUnknownResultRecordsNothing(t *testing.T) {
	fake := &svcStatsFake{}
	g := newStatsGrabRig(t, fake)
	if _, err := g.svc.Grab(g.ctx(), "no-such-result"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Grab error = %v, want ErrNotFound", err)
	}
	if got := fake.grabList(); len(got) != 0 {
		t.Errorf("grab records = %+v, want none", got)
	}
}
