package search

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"downstream/internal/indexer"
	"downstream/internal/store"
)

// Tests of Service.Grab and Service.RefreshCaps (docs/search.md "Grab",
// "Caps cache").

// svcGrabRig is a finished run whose one result has two sources: Bravo
// (500 grabs, tried first by OrderSources) and Alpha (10 grabs).
type svcGrabRig struct {
	*svcRig
	alpha, bravo *svcNewznab
	snap         Snapshot
	result       Result
}

const svcGrabTitle = "Dune.2021.1080p.WEB-DL.x264-GRP"

func newSvcGrabRig(t *testing.T) *svcGrabRig {
	t.Helper()
	r := newSvcRig(t, 0)
	item := func(guid string, grabs int) svcItem {
		return svcItem{Title: svcGrabTitle, GUID: guid, Size: 4 << 30, Grabs: grabs, Cat: 2000}
	}
	g := &svcGrabRig{
		svcRig: r,
		alpha:  newSvcNewznab(t, item("alpha-1", 10)),
		bravo:  newSvcNewznab(t, item("bravo-1", 500)),
	}
	r.addIndexer("Alpha", g.alpha)
	r.addIndexer("Bravo", g.bravo)
	w := r.watch()
	r.start()
	g.snap = w.waitDone(r.mustSearch("dune", SortRelevance).ID)
	if len(g.snap.Results) != 1 {
		t.Fatalf("grab rig: %d results, want 1 merged result: %v", len(g.snap.Results), svcTitles(g.snap))
	}
	g.result = g.snap.Results[0]
	if len(g.result.Sources) != 2 {
		t.Fatalf("grab rig: result has %d sources, want 2 (Alpha and Bravo)", len(g.result.Sources))
	}
	return g
}

// docs/search.md "Grab": sources are tried in OrderSources order; a fetch
// error or an NZB that does not parse falls back to the next source; when
// all fail the error is ErrGrabFailed with the plain message of the last
// failure.
func TestServiceGrab(t *testing.T) {
	valid := svcValidNZB(t)
	var (
		ok      = svcNZBHandler(valid)
		http500 = svcStatusHandler(http.StatusInternalServerError, nil)
		html    = svcHTMLHandler()
		noFiles = svcNZBHandler([]byte(svcNoFilesNZB))
		gone    = svcXMLErrorHandler(300, "Item not found", nil)
	)
	tests := []struct {
		name string
		// bravo is tried first, alpha second.
		bravo, alpha http.HandlerFunc
		// wantFrom is the indexer that delivers the NZB, "" when all fail.
		wantFrom string
		// wantErr is the exact error text when all fail.
		wantErr string
		// wantAlpha and wantBravo are the NZB requests each indexer sees.
		wantAlpha, wantBravo int
	}{
		{name: "best source works", bravo: ok, alpha: ok, wantFrom: "Bravo", wantBravo: 1, wantAlpha: 0},
		// docs/search.md: "a fetch error ... falls back to the next source".
		{name: "fetch error falls back", bravo: http500, alpha: ok, wantFrom: "Alpha", wantBravo: 1, wantAlpha: 1},
		{name: "web page falls back", bravo: html, alpha: ok, wantFrom: "Alpha", wantBravo: 1, wantAlpha: 1},
		{name: "no longer there falls back", bravo: gone, alpha: ok, wantFrom: "Alpha", wantBravo: 1, wantAlpha: 1},
		// "an NZB that does not parse (nzb.ErrNoFiles ...) falls back".
		{name: "NZB that does not parse falls back", bravo: noFiles, alpha: ok, wantFrom: "Alpha", wantBravo: 1, wantAlpha: 1},
		// All fail: the text is the plain message of the last failure.
		{
			name: "all fail, last is an unparsable NZB", bravo: html, alpha: noFiles,
			wantErr: "Alpha did not return a valid NZB.", wantBravo: 1, wantAlpha: 1,
		},
		{
			name: "all fail, last is a fetch error", bravo: noFiles, alpha: http500,
			wantErr: "Could not reach Alpha.", wantBravo: 1, wantAlpha: 1,
		},
		{
			name: "all fail, last is gone", bravo: http500, alpha: gone,
			wantErr: "Alpha no longer has this release.", wantBravo: 1, wantAlpha: 1,
		},
		{
			name: "all fail, key rejected", bravo: gone, alpha: svcStatusHandler(http.StatusForbidden, nil),
			wantErr: "Alpha rejected the API key.", wantBravo: 1, wantAlpha: 1,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			g := newSvcGrabRig(t)
			g.bravo.setNZB(tc.bravo)
			g.alpha.setNZB(tc.alpha)
			statusCalls := g.st.statusCallCount()

			got, err := g.svc.Grab(g.ctx(), g.result.ID)
			if n := g.bravo.count("nzb"); n != tc.wantBravo {
				t.Errorf("Bravo NZB requests = %d, want %d", n, tc.wantBravo)
			}
			if n := g.alpha.count("nzb"); n != tc.wantAlpha {
				t.Errorf("Alpha NZB requests = %d, want %d", n, tc.wantAlpha)
			}
			// docs/search.md "Grab": no store status or backoff change.
			if n := g.st.statusCallCount(); n != statusCalls {
				t.Errorf("Grab made %d store status calls, want 0", n-statusCalls)
			}
			if tc.wantFrom == "" {
				if !errors.Is(err, ErrGrabFailed) {
					t.Fatalf("Grab error = %v, want ErrGrabFailed", err)
				}
				if errors.Is(err, ErrNotFound) {
					t.Error("Grab error matches ErrNotFound as well")
				}
				if err.Error() != tc.wantErr {
					t.Errorf("Grab error text = %q, want %q", err.Error(), tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Grab: %v", err)
			}
			want := Grabbed{Title: svcGrabTitle, SuggestedCategory: "Movies", IndexerName: tc.wantFrom, NZB: valid}
			if got.Title != want.Title || got.SuggestedCategory != want.SuggestedCategory ||
				got.IndexerName != want.IndexerName || !bytes.Equal(got.NZB, want.NZB) {
				t.Errorf("Grab = {Title %q, Category %q, Indexer %q, %d NZB bytes}, want {%q, %q, %q, %d bytes}",
					got.Title, got.SuggestedCategory, got.IndexerName, len(got.NZB),
					want.Title, want.SuggestedCategory, want.IndexerName, len(want.NZB))
			}
		})
	}
}

// docs/search.md "Grab": a result that no live run has is ErrNotFound.
func TestServiceGrabUnknownResult(t *testing.T) {
	g := newSvcGrabRig(t)
	for _, id := range []string{"r-0000000000000000", ""} {
		if _, err := g.svc.Grab(g.ctx(), id); !errors.Is(err, ErrNotFound) {
			t.Errorf("Grab(%q) error = %v, want ErrNotFound", id, err)
		}
	}
	if n := g.alpha.count("nzb") + g.bravo.count("nzb"); n != 0 {
		t.Errorf("an unknown result made %d NZB requests, want 0", n)
	}
}

// docs/search.md "Ranking" (OrderSources): a source that is passworded is tried
// after the others (OrderSources), even with more grabs.
func TestServiceGrabSourceOrder(t *testing.T) {
	r := newSvcRig(t, 0)
	pw := svcItem{Title: svcGrabTitle, GUID: "pw", Size: 4 << 30, Grabs: 900, Cat: 2000, Password: true}
	plain := svcItem{Title: svcGrabTitle, GUID: "plain", Size: 4 << 30, Grabs: 1, Cat: 2000}
	alpha := newSvcNewznab(t, pw)
	bravo := newSvcNewznab(t, plain)
	r.addIndexer("Alpha", alpha)
	r.addIndexer("Bravo", bravo)
	valid := svcValidNZB(t)
	w := r.watch()
	r.start()

	final := w.waitDone(r.mustSearch("dune", SortRelevance).ID)
	got, err := r.svc.Grab(r.ctx(), final.Results[0].ID)
	if err != nil {
		t.Fatalf("Grab: %v", err)
	}
	if got.IndexerName != "Bravo" || !bytes.Equal(got.NZB, valid) {
		t.Errorf("Grab used %q, want Bravo (not passworded) first", got.IndexerName)
	}
	if n := alpha.count("nzb"); n != 0 {
		t.Errorf("the passworded source got %d requests, want 0", n)
	}
}

// RefreshCaps (docs/search.md "Caps cache", decisions): always fetches,
// stores the caps with fetchedAt = Now and sets the status from the
// outcome.
func TestServiceRefreshCapsSuccess(t *testing.T) {
	r := newSvcRig(t, 0)
	f := newSvcNewznab(t, svcDuneItems("a")...)
	// Fresh stored caps do not stop a refresh; the status is untested.
	id := r.addIndexer("Alpha", f, svcStoredCaps(svcCapsMax7(), time.Hour), svcInitialStatus(store.IndexerUntested))
	r.start()
	r.clock.Advance(3 * time.Hour)
	now := r.clock.Now()

	got, err := r.svc.RefreshCaps(r.ctx(), id)
	if err != nil {
		t.Fatalf("RefreshCaps: %v", err)
	}
	if n := f.count("caps"); n != 1 {
		t.Errorf("caps requests = %d, want 1 (always fetches)", n)
	}
	// What the client makes of the fake's answer.
	c, err := indexer.New(indexer.Config{URL: f.URL(), APIKey: svcKey})
	if err != nil {
		t.Fatalf("indexer.New: %v", err)
	}
	direct, err := c.Caps(context.Background())
	if err != nil {
		t.Fatalf("direct Caps: %v", err)
	}
	svcSameJSON(t, "returned caps", got, direct)

	stored := r.st.get(t, id)
	var fromStore indexer.Caps
	if err := json.Unmarshal(stored.Caps, &fromStore); err != nil {
		t.Fatalf("stored caps are not JSON of indexer.Caps: %v (%q)", err, stored.Caps)
	}
	svcSameJSON(t, "stored caps", fromStore, direct)
	if !stored.CapsFetchedAt.Equal(now) {
		t.Errorf("CapsFetchedAt = %v, want Deps.Now %v", stored.CapsFetchedAt, now)
	}
	if stored.Status != store.IndexerOK {
		t.Errorf("stored status = %q, want ok", stored.Status)
	}
	if !stored.LastSearchAt.IsZero() {
		t.Errorf("LastSearchAt = %v, want zero (a test is not a search)", stored.LastSearchAt)
	}
}

func TestServiceRefreshCapsErrors(t *testing.T) {
	tests := []struct {
		name    string
		handler http.HandlerFunc
		timeout time.Duration
		wantErr error
		// wantStatus is the stored status afterwards (initial: ok).
		wantStatus store.IndexerStatus
	}{
		{"key rejected, newznab code", svcXMLErrorHandler(100, "Incorrect user credentials", nil), 0, indexer.ErrKeyRejected, store.IndexerKeyRejected},
		{"key rejected, HTTP 403", svcStatusHandler(http.StatusForbidden, nil), 0, indexer.ErrKeyRejected, store.IndexerKeyRejected},
		{"unreachable", svcStatusHandler(http.StatusInternalServerError, nil), 0, indexer.ErrUnreachable, store.IndexerUnreachable},
		{"not newznab", svcHTMLHandler(), 0, indexer.ErrNotNewznab, store.IndexerUnreachable},
		// docs/search.md errors table: rate limit leaves the status alone.
		{"rate limited", svcStatusHandler(http.StatusTooManyRequests, nil), 0, indexer.ErrRateLimited, store.IndexerOK},
		// "our own timeout" is unreachable; Deps.Timeout applies.
		{"timeout", nil, 300 * time.Millisecond, context.DeadlineExceeded, store.IndexerUnreachable},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := newSvcRig(t, tc.timeout)
			f := newSvcNewznab(t, svcDuneItems("a")...)
			if tc.handler != nil {
				f.setCaps(tc.handler)
			} else {
				f.setCaps(f.hang(nil))
			}
			id := r.addIndexer("Alpha", f, svcStoredCaps(svcCapsMax7(), time.Hour))
			r.start()

			_, err := r.svc.RefreshCaps(r.ctx(), id)
			if !errors.Is(err, tc.wantErr) {
				t.Errorf("RefreshCaps error = %v, want it to match %v", err, tc.wantErr)
			}
			stored := r.st.get(t, id)
			if stored.Status != tc.wantStatus {
				t.Errorf("stored status = %q, want %q", stored.Status, tc.wantStatus)
			}
			if n := len(r.st.capsCallList()); n != 0 {
				t.Errorf("SetIndexerCaps called %d times after a failed refresh, want 0", n)
			}
		})
	}
}

func TestServiceRefreshCapsUnknownIndexer(t *testing.T) {
	r := newSvcRig(t, 0)
	r.start()
	_, err := r.svc.RefreshCaps(r.ctx(), "no-such-indexer")
	if !errors.Is(err, store.ErrNotFound) {
		t.Errorf("RefreshCaps(unknown) error = %v, want it to wrap store.ErrNotFound", err)
	}
}

// svcSameJSON fails unless a and b have the same JSON encoding (nil and
// empty slices differ only in how the parser built them).
func svcSameJSON(t *testing.T, what string, a, b any) {
	t.Helper()
	ja, err := json.Marshal(a)
	if err != nil {
		t.Fatalf("%s: marshal: %v", what, err)
	}
	jb, err := json.Marshal(b)
	if err != nil {
		t.Fatalf("%s: marshal: %v", what, err)
	}
	if !bytes.Equal(ja, jb) {
		t.Errorf("%s = %s, want %s", what, ja, jb)
	}
}
