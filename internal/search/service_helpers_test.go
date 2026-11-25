package search

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"downstream/internal/indexer"
	"downstream/internal/nzb"
	"downstream/internal/store"
)

// Shared helpers of the Service tests (docs/search.md, "Fan-out" and the
// decisions file of M4 T7). Every name starts with svc so that it cannot
// clash with the helpers of the other search test files.

const (
	// svcKey is the fake API key of every stored indexer.
	svcKey = "k3y-0123456789abcdef"
	// svcWait bounds every wait of the Service tests.
	svcWait = 10 * time.Second
	// svcStopWait bounds how long Run may take to return after its context
	// ended.
	svcStopWait = 5 * time.Second
)

// svcStart is the fake clock's first reading. Seconds are not zero so that
// a "HH:MM" that is rounded instead of cut is noticed: +2 min is 13:59:30,
// +1 h is 14:57:30.
var svcStart = time.Date(2026, 11, 25, 13, 57, 30, 0, time.UTC)

// svcClock is the fake Deps.Now.
type svcClock struct {
	mu  sync.Mutex
	now time.Time
}

func newSvcClock() *svcClock { return &svcClock{now: svcStart} }

func (c *svcClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *svcClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// svcStatusCall is one recorded SetIndexerStatus call.
type svcStatusCall struct {
	ID         string
	Status     store.IndexerStatus
	SearchedAt time.Time
}

// svcCapsCall is one recorded SetIndexerCaps call.
type svcCapsCall struct {
	ID        string
	Caps      []byte
	FetchedAt time.Time
}

// svcStore is an in-memory search.Store. It applies SetIndexerStatus and
// SetIndexerCaps like the real store does (a zero searchedAt keeps
// LastSearchAt) and records the calls.
type svcStore struct {
	mu          sync.Mutex
	indexers    map[string]store.Indexer
	cats        []store.Category
	names       store.ReleaseNames
	statusCalls []svcStatusCall
	capsCalls   []svcCapsCall
}

func newSvcStore() *svcStore {
	return &svcStore{
		indexers: map[string]store.Indexer{},
		cats: []store.Category{
			{ID: "cat-default", Name: "Default", IsDefault: true},
			{ID: "cat-movies", Name: "Movies", IndexerCategories: []int{2000}},
		},
	}
}

func (s *svcStore) ListIndexers(context.Context) ([]store.Indexer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]store.Indexer, 0, len(s.indexers))
	for _, ix := range s.indexers {
		out = append(out, ix)
	}
	slices.SortFunc(out, func(a, b store.Indexer) int {
		if c := strings.Compare(a.Name, b.Name); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

func (s *svcStore) Indexer(_ context.Context, id string) (store.Indexer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ix, ok := s.indexers[id]
	if !ok {
		return store.Indexer{}, fmt.Errorf("get indexer %s: %w", id, store.ErrNotFound)
	}
	return ix, nil
}

func (s *svcStore) SetIndexerStatus(_ context.Context, id string, status store.IndexerStatus, searchedAt time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ix, ok := s.indexers[id]
	if !ok {
		return fmt.Errorf("set status of indexer %s: %w", id, store.ErrNotFound)
	}
	ix.Status = status
	if !searchedAt.IsZero() {
		ix.LastSearchAt = searchedAt
	}
	s.indexers[id] = ix
	s.statusCalls = append(s.statusCalls, svcStatusCall{ID: id, Status: status, SearchedAt: searchedAt})
	return nil
}

func (s *svcStore) SetIndexerCaps(_ context.Context, id string, caps []byte, fetchedAt time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ix, ok := s.indexers[id]
	if !ok {
		return fmt.Errorf("set caps of indexer %s: %w", id, store.ErrNotFound)
	}
	ix.Caps = slices.Clone(caps)
	ix.CapsFetchedAt = fetchedAt
	s.indexers[id] = ix
	s.capsCalls = append(s.capsCalls, svcCapsCall{ID: id, Caps: slices.Clone(caps), FetchedAt: fetchedAt})
	return nil
}

func (s *svcStore) ListCategories(context.Context) ([]store.Category, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.cats), nil
}

func (s *svcStore) ReleaseNames(context.Context) (store.ReleaseNames, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return store.ReleaseNames{
		Queued:    slices.Clone(s.names.Queued),
		Completed: slices.Clone(s.names.Completed),
	}, nil
}

// setNames replaces the release names the service sees.
func (s *svcStore) setNames(n store.ReleaseNames) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.names = n
}

// get returns the stored indexer id.
func (s *svcStore) get(t *testing.T, id string) store.Indexer {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	ix, ok := s.indexers[id]
	if !ok {
		t.Fatalf("fake store has no indexer %q", id)
	}
	return ix
}

func (s *svcStore) statusCallCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.statusCalls)
}

func (s *svcStore) capsCallList() []svcCapsCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.capsCalls)
}

// svcItem is one item of a fake search answer.
type svcItem struct {
	Title string
	GUID  string
	Size  int64
	// Grabs below 0 leaves the attribute out.
	Grabs    int
	Cat      int
	Password bool
}

// svcDuneItems are two releases that match the query "dune".
func svcDuneItems(guidPrefix string) []svcItem {
	return []svcItem{
		{Title: "Dune.2021.1080p.WEB-DL.x264-GRP", GUID: guidPrefix + "-1", Size: 4 << 30, Grabs: 152, Cat: 2000},
		{Title: "Dune.Part.Two.2024.2160p.WEB-DL.x265-GRP", GUID: guidPrefix + "-2", Size: 20 << 30, Grabs: -1, Cat: 2000},
	}
}

// svcCapsXML is the t=caps answer of the fake indexers. svcDefaultCaps is
// what the client makes of it.
const svcCapsXML = `<?xml version="1.0" encoding="UTF-8"?>
<caps>
  <limits max="100" default="50"/>
  <searching>
    <search available="yes" supportedParams="q"/>
    <tv-search available="yes" supportedParams="q,season,ep"/>
    <movie-search available="no" supportedParams="q"/>
  </searching>
  <categories>
    <category id="2000" name="Movies"><subcat id="2040" name="HD"/></category>
    <category id="5000" name="TV"><subcat id="5040" name="HD"/></category>
  </categories>
</caps>
`

func svcDefaultCaps() indexer.Caps {
	return indexer.Caps{
		Limits:   indexer.Limits{Max: 100, Default: 50},
		Search:   indexer.SearchCaps{Available: true, Params: []string{"q"}},
		TVSearch: indexer.SearchCaps{Available: true, Params: []string{"q", "season", "ep"}},
		Movie:    indexer.SearchCaps{Available: false, Params: []string{"q"}},
		Categories: []indexer.Category{
			{ID: 2000, Name: "Movies", Subcategories: []indexer.Category{{ID: 2040, Name: "HD"}}},
			{ID: 5000, Name: "TV", Subcategories: []indexer.Category{{ID: 5040, Name: "HD"}}},
		},
	}
}

// svcCapsMax7 are stored caps that differ from what the fake serves: the
// planned request carries limit=7 only when these were used.
func svcCapsMax7() indexer.Caps {
	c := svcDefaultCaps()
	c.Limits = indexer.Limits{Max: 7, Default: 7}
	return c
}

// svcNewznab is a fake Newznab indexer: it serves t=caps, t=search and the
// NZB downloads under /nzb/, counts the requests per kind and lets a test
// replace each handler.
type svcNewznab struct {
	srv *httptest.Server
	// stop is closed when the test ends, before the server is closed, so
	// that a blocked handler cannot hold up Close.
	stop chan struct{}

	mu       sync.Mutex
	counts   map[string]int
	searches []url.Values
	capsH    http.HandlerFunc
	searchH  http.HandlerFunc
	nzbH     http.HandlerFunc
	items    []svcItem
}

// newSvcNewznab starts a fake indexer that answers searches with items.
func newSvcNewznab(t *testing.T, items ...svcItem) *svcNewznab {
	t.Helper()
	f := &svcNewznab{stop: make(chan struct{}), counts: map[string]int{}, items: items}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	t.Cleanup(func() { close(f.stop) })
	return f
}

func (f *svcNewznab) URL() string { return f.srv.URL }

func (f *svcNewznab) serve(w http.ResponseWriter, r *http.Request) {
	kind := r.URL.Query().Get("t")
	if strings.HasPrefix(r.URL.Path, "/nzb/") {
		kind = "nzb"
	}
	f.mu.Lock()
	f.counts[kind]++
	if kind == "search" || kind == "tvsearch" || kind == "movie" {
		f.searches = append(f.searches, r.URL.Query())
	}
	var h http.HandlerFunc
	switch kind {
	case "caps":
		h = f.capsH
		if h == nil {
			h = f.serveCaps
		}
	case "search", "tvsearch", "movie":
		h = f.searchH
		if h == nil {
			h = f.serveItems
		}
	case "nzb":
		h = f.nzbH
		if h == nil {
			h = svcNZBHandler(svcReadNZB())
		}
	default:
		h = svcStatusHandler(http.StatusNotFound, nil)
	}
	f.mu.Unlock()
	h(w, r)
}

func (f *svcNewznab) serveCaps(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	_, _ = io.WriteString(w, svcCapsXML)
}

func (f *svcNewznab) serveItems(w http.ResponseWriter, _ *http.Request) {
	f.mu.Lock()
	items := slices.Clone(f.items)
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	_, _ = w.Write(svcRSS(f.srv.URL, items))
}

// svcRSS renders items as a Newznab search answer.
func svcRSS(base string, items []svcItem) []byte {
	esc := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:newznab="http://www.newznab.com/DTD/2010/feeds/attributes/">
<channel>
`)
	for _, it := range items {
		fmt.Fprintf(&b, "<item><title>%s</title><guid isPermaLink=\"false\">%s</guid>", esc.Replace(it.Title), it.GUID)
		fmt.Fprintf(&b, "<link>%s/nzb/%s.nzb</link>", base, it.GUID)
		b.WriteString("<pubDate>Mon, 23 Nov 2026 10:00:00 +0000</pubDate>")
		if it.Cat != 0 {
			fmt.Fprintf(&b, `<newznab:attr name="category" value="%d"/>`, it.Cat)
		}
		fmt.Fprintf(&b, `<newznab:attr name="size" value="%d"/>`, it.Size)
		if it.Grabs >= 0 {
			fmt.Fprintf(&b, `<newznab:attr name="grabs" value="%d"/>`, it.Grabs)
		}
		if it.Password {
			b.WriteString(`<newznab:attr name="password" value="1"/>`)
		}
		b.WriteString("</item>\n")
	}
	b.WriteString("</channel>\n</rss>\n")
	return []byte(b.String())
}

// setSearch replaces the t=search handler.
func (f *svcNewznab) setSearch(h http.HandlerFunc) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.searchH = h
}

// setCaps replaces the t=caps handler.
func (f *svcNewznab) setCaps(h http.HandlerFunc) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.capsH = h
}

// setNZB replaces the NZB download handler.
func (f *svcNewznab) setNZB(h http.HandlerFunc) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nzbH = h
}

// serveDefault restores the default search answer.
func (f *svcNewznab) serveDefault() { f.setSearch(nil) }

// count is the number of requests of kind "caps", "search" or "nzb".
func (f *svcNewznab) count(kind string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.counts[kind]
}

// searchQueries returns the query parameters of every search request.
func (f *svcNewznab) searchQueries() []url.Values {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.searches)
}

// block returns a search handler that signals entered (when not nil),
// waits for release, the request context or the end of the test, and then
// answers like the default handler.
func (f *svcNewznab) block(entered chan<- struct{}, release <-chan struct{}) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if entered != nil {
			select {
			case entered <- struct{}{}:
			default:
			}
		}
		select {
		case <-release:
		case <-r.Context().Done():
			return
		case <-f.stop:
			return
		}
		f.serveItems(w, r)
	}
}

// hang returns a handler that never answers: it ends with the request
// context or the end of the test.
func (f *svcNewznab) hang(entered chan<- struct{}) http.HandlerFunc {
	return func(_ http.ResponseWriter, r *http.Request) {
		if entered != nil {
			select {
			case entered <- struct{}{}:
			default:
			}
		}
		select {
		case <-r.Context().Done():
		case <-f.stop:
		}
	}
}

// svcStatusHandler answers with an HTTP status and an empty body.
func svcStatusHandler(code int, headers map[string]string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		for k, v := range headers {
			w.Header().Set(k, v)
		}
		w.WriteHeader(code)
	}
}

// svcXMLErrorHandler answers HTTP 200 with a Newznab <error> body.
func svcXMLErrorHandler(code int, desc string, headers map[string]string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		for k, v := range headers {
			w.Header().Set(k, v)
		}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?>`+"\n"+`<error code="%d" description="%s"/>`+"\n", code, desc)
	}
}

// svcHTMLHandler answers HTTP 200 with a web page (a login page).
func svcHTMLHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, "<!DOCTYPE html><html><body>Please log in</body></html>")
	}
}

// svcAbortHandler drops the connection without an answer.
func svcAbortHandler() http.HandlerFunc {
	return func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }
}

// svcEmptyRSSHandler answers a valid search answer without items.
func svcEmptyRSSHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		_, _ = w.Write(svcRSS("", nil))
	}
}

// svcNZBHandler answers an NZB download with body.
func svcNZBHandler(body []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/x-nzb")
		_, _ = w.Write(body)
	}
}

// svcNoFilesNZB is well-formed XML with an nzb root that nzb.Parse refuses
// (nzb.ErrNoFiles).
const svcNoFilesNZB = `<?xml version="1.0" encoding="utf-8"?>
<nzb xmlns="http://www.newzbin.com/DTD/2003/nzb"></nzb>
`

// svcReadNZB returns testdata/service/valid.nzb. It panics on a missing
// file; svcValidNZB checks the fixture in the test body.
func svcReadNZB() []byte {
	b, err := os.ReadFile(filepath.Join("testdata", "service", "valid.nzb"))
	if err != nil {
		panic(err)
	}
	return b
}

// svcValidNZB returns the fixture NZB after checking that nzb.Parse
// accepts it and refuses svcNoFilesNZB, so a test about "an NZB that does
// not parse" cannot pass by accident.
func svcValidNZB(t *testing.T) []byte {
	t.Helper()
	b := svcReadNZB()
	if _, err := nzb.Parse(strings.NewReader(string(b))); err != nil {
		t.Fatalf("fixture testdata/service/valid.nzb does not parse: %v", err)
	}
	if _, err := nzb.Parse(strings.NewReader(svcNoFilesNZB)); err == nil {
		t.Fatal("svcNoFilesNZB parses, want an error")
	}
	return b
}

// svcRig is a Service with a fake store and clock.
type svcRig struct {
	t     *testing.T
	clock *svcClock
	st    *svcStore
	svc   *Service

	cancel  context.CancelFunc
	exited  chan struct{}
	runErr  error
	started bool
}

// newSvcRig builds a service. timeout is Deps.Timeout (0 = the default).
func newSvcRig(t *testing.T, timeout time.Duration) *svcRig {
	t.Helper()
	r := &svcRig{t: t, clock: newSvcClock(), st: newSvcStore(), exited: make(chan struct{})}
	r.svc = New(Deps{
		Store:   r.st,
		Logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		Timeout: timeout,
		Now:     r.clock.Now,
	})
	return r
}

// svcIxOpt changes the stored indexer before it is added.
type svcIxOpt func(*store.Indexer)

// svcNoCaps stores no caps.
func svcNoCaps() svcIxOpt {
	return func(ix *store.Indexer) { ix.Caps, ix.CapsFetchedAt = nil, time.Time{} }
}

// svcStoredCaps stores caps fetched age ago.
func svcStoredCaps(c indexer.Caps, age time.Duration) svcIxOpt {
	return func(ix *store.Indexer) {
		b, err := json.Marshal(c)
		if err != nil {
			panic(err)
		}
		ix.Caps = b
		ix.CapsFetchedAt = svcStart.Add(-age)
	}
}

// svcDisabled stores the indexer as disabled.
func svcDisabled() svcIxOpt { return func(ix *store.Indexer) { ix.Enabled = false } }

// svcInitialStatus sets the stored status.
func svcInitialStatus(s store.IndexerStatus) svcIxOpt {
	return func(ix *store.Indexer) { ix.Status = s }
}

// addIndexer stores an enabled indexer named name that talks to f, with
// fresh default caps unless an option says otherwise, status ok and no last
// search. It returns the id, "ix-" + lowercase name.
func (r *svcRig) addIndexer(name string, f *svcNewznab, opts ...svcIxOpt) string {
	r.t.Helper()
	ix := store.Indexer{
		ID:      "ix-" + strings.ToLower(name),
		Name:    name,
		URL:     f.URL(),
		APIKey:  svcKey,
		Enabled: true,
		Status:  store.IndexerOK,
	}
	svcStoredCaps(svcDefaultCaps(), 0)(&ix)
	for _, o := range opts {
		o(&ix)
	}
	r.st.mu.Lock()
	r.st.indexers[ix.ID] = ix
	r.st.mu.Unlock()
	return ix.ID
}

// start runs the service and waits until it serves. The cleanup stops it.
func (r *svcRig) start() {
	r.t.Helper()
	if r.started {
		r.t.Fatal("rig started twice")
	}
	r.started = true
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel = cancel
	go func() {
		defer close(r.exited)
		r.runErr = r.svc.Run(ctx)
	}()
	r.t.Cleanup(func() {
		if msg := r.halt(); msg != "" {
			r.t.Error(msg)
		}
	})
	// A cheap call that is ErrNotFound while running and ErrNotRunning
	// before (like the engine's waitRunning).
	deadline := time.Now().Add(svcWait)
	for {
		select {
		case <-r.exited:
			r.t.Fatalf("Run returned before the test started: %v", r.runErr)
		default:
		}
		_, err := r.svc.Snapshot(r.t.Context(), "no-such-id")
		if err == nil || !errors.Is(err, ErrNotRunning) {
			return
		}
		if time.Now().After(deadline) {
			r.t.Fatal("service not running after 10 s")
		}
		time.Sleep(time.Millisecond)
	}
}

// halt cancels Run and waits for it; it returns a failure message or "".
func (r *svcRig) halt() string {
	if r.cancel == nil {
		return ""
	}
	r.cancel()
	select {
	case <-r.exited:
	case <-time.After(svcStopWait):
		return fmt.Sprintf("Run did not return within %v after its context was cancelled", svcStopWait)
	}
	if r.runErr != nil {
		return fmt.Sprintf("Run returned %v after cancellation, want nil", r.runErr)
	}
	return ""
}

// ctx is the context of calls in the test body.
func (r *svcRig) ctx() context.Context { return r.t.Context() }

// mustSearch runs Search and fails the test on an error.
func (r *svcRig) mustSearch(raw string, sort Sort) Snapshot {
	r.t.Helper()
	s, err := r.svc.Search(r.ctx(), raw, sort)
	if err != nil {
		r.t.Fatalf("Search(%q, %q): %v", raw, sort, err)
	}
	return s
}

// mustSnapshot runs Snapshot and fails the test on an error.
func (r *svcRig) mustSnapshot(id string) Snapshot {
	r.t.Helper()
	s, err := r.svc.Snapshot(r.ctx(), id)
	if err != nil {
		r.t.Fatalf("Snapshot(%q): %v", id, err)
	}
	return s
}

// watch subscribes to the service (works before start).
func (r *svcRig) watch() *svcWatcher { return svcWatch(r.t, r.svc) }

// svcWatcher collects the snapshots of one subscription and lets a test wait
// for a condition without sleeping.
type svcWatcher struct {
	t      *testing.T
	notify chan struct{}

	mu     sync.Mutex
	snaps  []Snapshot
	closed bool
}

func svcWatch(t *testing.T, svc *Service) *svcWatcher {
	t.Helper()
	ch, cancel := svc.Subscribe()
	w := &svcWatcher{t: t, notify: make(chan struct{}, 1)}
	t.Cleanup(cancel)
	go func() {
		for s := range ch {
			w.mu.Lock()
			w.snaps = append(w.snaps, s)
			w.mu.Unlock()
			w.poke()
		}
		w.mu.Lock()
		w.closed = true
		w.mu.Unlock()
		w.poke()
	}()
	return w
}

func (w *svcWatcher) poke() {
	select {
	case w.notify <- struct{}{}:
	default:
	}
}

// waitFor waits until ok(all snapshots so far) is true.
func (w *svcWatcher) waitFor(desc string, ok func(all []Snapshot) bool) []Snapshot {
	w.t.Helper()
	timer := time.NewTimer(svcWait)
	defer timer.Stop()
	for {
		w.mu.Lock()
		all := slices.Clone(w.snaps)
		closed := w.closed
		w.mu.Unlock()
		if ok(all) {
			return all
		}
		if closed {
			w.t.Fatalf("subscription closed while waiting for %s (%d snapshots seen)", desc, len(all))
		}
		select {
		case <-w.notify:
		case <-timer.C:
			w.t.Fatalf("timed out after %v waiting for %s (%d snapshots seen)", svcWait, desc, len(all))
		}
	}
}

// waitSnap waits for the first snapshot of run id that satisfies ok.
func (w *svcWatcher) waitSnap(id, desc string, ok func(Snapshot) bool) Snapshot {
	w.t.Helper()
	var found Snapshot
	w.waitFor(desc, func(all []Snapshot) bool {
		for _, s := range all {
			if s.ID == id && ok(s) {
				found = s
				return true
			}
		}
		return false
	})
	return found
}

// waitDone waits for the first snapshot of run id with Running false.
func (w *svcWatcher) waitDone(id string) Snapshot {
	w.t.Helper()
	return w.waitSnap(id, "run "+id+" to finish", func(s Snapshot) bool { return !s.Running })
}

// waitDoneAfter waits for the first snapshot of run id with Running false
// and a revision above rev.
func (w *svcWatcher) waitDoneAfter(id string, rev int64) Snapshot {
	w.t.Helper()
	return w.waitSnap(id, fmt.Sprintf("run %s to finish after revision %d", id, rev), func(s Snapshot) bool {
		return !s.Running && s.Revision > rev
	})
}

// waitRevision waits for revision rev of run id.
func (w *svcWatcher) waitRevision(id string, rev int64) Snapshot {
	w.t.Helper()
	return w.waitSnap(id, fmt.Sprintf("revision %d of run %s", rev, id), func(s Snapshot) bool { return s.Revision == rev })
}

// waitClosed waits until the subscription's channel is closed.
func (w *svcWatcher) waitClosed() {
	w.t.Helper()
	w.waitFor("the subscription to close", func([]Snapshot) bool {
		w.mu.Lock()
		defer w.mu.Unlock()
		return w.closed
	})
}

// of returns the snapshots of run id seen so far, in arrival order.
func (w *svcWatcher) of(id string) []Snapshot {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []Snapshot
	for _, s := range w.snaps {
		if s.ID == id {
			out = append(out, s)
		}
	}
	return out
}

// svcAssertRevisions fails unless snaps have the revisions 1, 2, 3, ...
// (every revision published exactly once, in order).
func svcAssertRevisions(t *testing.T, snaps []Snapshot) {
	t.Helper()
	for i, s := range snaps {
		if s.Revision != int64(i+1) {
			revs := make([]int64, len(snaps))
			for j, x := range snaps {
				revs[j] = x.Revision
			}
			t.Errorf("published revisions = %v, want 1..%d each once and in order", revs, len(snaps))
			return
		}
	}
}

// svcIndexer returns the status of indexer id in s.
func svcIndexer(t *testing.T, s Snapshot, id string) IndexerStatus {
	t.Helper()
	for _, ix := range s.Indexers {
		if ix.IndexerID == id {
			return ix
		}
	}
	t.Fatalf("snapshot %s (rev %d) has no indexer %q: %+v", s.ID, s.Revision, id, s.Indexers)
	return IndexerStatus{}
}

// svcTitles returns the titles of the results.
func svcTitles(s Snapshot) []string {
	out := make([]string, len(s.Results))
	for i, r := range s.Results {
		out[i] = r.Title
	}
	return out
}

// svcFindResult returns the result titled title.
func svcFindResult(t *testing.T, s Snapshot, title string) Result {
	t.Helper()
	for _, r := range s.Results {
		if r.Title == title {
			return r
		}
	}
	t.Fatalf("snapshot has no result %q; titles = %v", title, svcTitles(s))
	return Result{}
}
