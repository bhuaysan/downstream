package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"downstream/internal/indexer"
	"downstream/internal/search"
	"downstream/internal/store"
)

// nzbURLSecret is the indexer key inside a source's NZB URL; it must never
// reach a response.
const nzbURLSecret = "NZBURL-k-9e1c44"

var (
	snapshotKeys  = []string{"id", "query", "sort", "running", "revision", "indexers", "results", "facets", "problems"}
	idxStatusKeys = []string{"indexerId", "indexerName", "state", "resultCount", "error", "durationMs"}
	resultKeys    = []string{"id", "title", "sizeBytes", "publishedAt", "sources", "info", "suggestedCategory", "alreadyDownloaded", "inQueue"}
	sourceKeys    = []string{"indexerId", "indexerName", "grabs", "publishedAt", "detailsUrl", "category"}
	infoKeys      = []string{"resolution", "source", "codec", "hdr", "audio", "group", "season", "episode", "year"}
)

// grabFailedError is an error that matches search.ErrGrabFailed and whose text
// is the plain message, as search.Service.Grab returns it.
type grabFailedError struct{ msg string }

func (e *grabFailedError) Error() string { return e.msg }

func (e *grabFailedError) Is(target error) bool { return target == search.ErrGrabFailed } //nolint:errorlint // sentinel comparison in Is

// fullSnapshot is a hand-built snapshot that exercises every DTO rule.
func fullSnapshot() search.Snapshot {
	cest := time.FixedZone("CEST", 2*3600)
	return search.Snapshot{
		ID:       "s-full",
		Query:    "foundation s02 size:big",
		Sort:     search.SortAge,
		Running:  true,
		Revision: 7,
		Indexers: []search.IndexerStatus{
			{IndexerID: "ix-a", IndexerName: "Alpha", State: search.IndexerDone, ResultCount: 2, Duration: 1500 * time.Millisecond},
			{IndexerID: "ix-b", IndexerName: "Beta", State: search.IndexerSearching},
			{IndexerID: "ix-c", IndexerName: "Gamma", State: search.IndexerFailed, Error: "Gamma rejected the API key.", Duration: 250 * time.Millisecond},
			{IndexerID: "ix-d", IndexerName: "Delta", State: search.IndexerTimeout, Error: "Delta timed out after 15 s.", Duration: 15 * time.Second},
		},
		Results: []search.Result{
			{
				ID:          "r-1",
				Title:       "Foundation.S02E01.1080p.WEB-DL.DDP5.1.Atmos.DV.HDR10.H.265-GRP",
				Size:        4_500_000_000,
				PublishedAt: time.Date(2026, 11, 20, 22, 30, 0, 0, cest),
				Sources: []search.Source{
					{
						IndexerID: "ix-a", IndexerName: "Alpha", CategoryName: "TV > HD",
						Item: indexer.Item{
							Title: "Foundation.S02E01.1080p.WEB-DL.DDP5.1.Atmos.DV.HDR10.H.265-GRP", GUID: "g-1",
							NZBURL:     "https://alpha.example/getnzb/1?apikey=" + nzbURLSecret,
							DetailsURL: "https://alpha.example/details/1",
							Size:       4_500_000_000, PostedAt: time.Date(2026, 11, 20, 20, 30, 0, 0, time.UTC),
							Categories: []int{5040}, Grabs: 120,
						},
					},
					{
						IndexerID: "ix-c", IndexerName: "Gamma", CategoryName: "5040",
						Item: indexer.Item{
							Title: "Foundation.S02E01.1080p.WEB-DL.DDP5.1.Atmos.DV.HDR10.H.265-GRP", GUID: "g-2",
							NZBURL:   "https://gamma.example/api?t=get&id=2&apikey=" + nzbURLSecret,
							Size:     4_500_000_000,
							PostedAt: time.Date(2026, 11, 21, 8, 0, 0, 0, cest),
							Grabs:    -1,
						},
					},
				},
				Info: search.ReleaseInfo{
					Resolution: "1080p", Source: "WEB-DL", Codec: "H.265",
					HDR: []string{"DV", "HDR10"}, Audio: []string{"EAC3", "Atmos"}, Group: "GRP",
					Season: 2, Episode: 1, Year: 0, TitleWords: []string{"foundation"},
				},
				SuggestedCategory: "TV",
				AlreadyDownloaded: true,
				Score:             0.9,
			},
			{
				ID:          "r-2",
				Title:       "Some.Movie.2021",
				Size:        700,
				PublishedAt: time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC),
				Sources: []search.Source{{
					IndexerID: "ix-a", IndexerName: "Alpha", CategoryName: "",
					Item: indexer.Item{Title: "Some.Movie.2021", NZBURL: "https://alpha.example/getnzb/2?apikey=" + nzbURLSecret, PostedAt: time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC), Grabs: 0},
				}},
				Info:              search.ReleaseInfo{Season: -1, Episode: -1, Year: 2021},
				SuggestedCategory: "Movies",
				InQueue:           true,
			},
			{
				// A season pack of specials: season 0 is a value, not unset.
				ID:          "r-3",
				Title:       "Show.S00.Specials",
				Size:        1,
				PublishedAt: time.Date(2024, 6, 1, 0, 0, 0, 0, time.UTC),
				Info:        search.ReleaseInfo{Season: 0, Episode: -1, HDR: []string{}, Audio: nil},
			},
		},
		Facets: []search.Facet{
			{Key: search.FacetResolution, Label: "Resolution", Values: []search.FacetValue{{Value: "1080p", Count: 1, Operator: "res:1080p"}}},
			{Key: search.FacetHDR, Label: "HDR"},
		},
		Problems: []search.Problem{{Start: 15, End: 23, Message: "size: needs a number with a unit, like 2GB"}},
	}
}

// emptySnapshot has every slice nil.
func emptySnapshot() search.Snapshot {
	return search.Snapshot{ID: "s-empty", Query: "nothing", Sort: search.SortRelevance, Revision: 1}
}

func ptr[T any](v T) *T { return &v }

// Expected JSON fragments, built with nil for null.
type wantSource struct {
	indexerID, indexerName string
	grabs                  *float64
	publishedAt            time.Time
	detailsURL             *string
	category               string
}

type wantInfo struct {
	resolution, source, codec, hdr, audio, group *string
	season, episode, year                        *float64
}

// checkSnapshot checks a SearchSnapshot object against fullSnapshot or
// emptySnapshot (dto.go searchSnapshotDTO and docs/search.md "API
// handlers").
func checkFullSnapshot(t *testing.T, body []byte) {
	t.Helper()
	if strings.Contains(string(body), nzbURLSecret) || strings.Contains(string(body), "getnzb") {
		t.Errorf("snapshot JSON contains a source NZB URL: %s", body)
	}
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatalf("snapshot is not a JSON object: %v: %s", err, body)
	}
	assertKeys(t, "snapshot", m, snapshotKeys...)
	if m["id"] != "s-full" || m["query"] != "foundation s02 size:big" || m["sort"] != "age" || m["running"] != true || m["revision"] != float64(7) {
		t.Errorf("snapshot head = id %v query %v sort %v running %v revision %v, want s-full, the query, age, true, 7",
			m["id"], m["query"], m["sort"], m["running"], m["revision"])
	}

	// Indexers: durationMs null while searching, ms otherwise; error null
	// when empty.
	ixs := list(t, "snapshot", m, "indexers")
	wantIx := []struct {
		id, name, state string
		count           float64
		err             *string
		dur             *float64
	}{
		{"ix-a", "Alpha", "done", 2, nil, ptr(1500.0)},
		{"ix-b", "Beta", "searching", 0, nil, nil},
		{"ix-c", "Gamma", "failed", 0, ptr("Gamma rejected the API key."), ptr(250.0)},
		{"ix-d", "Delta", "timeout", 0, ptr("Delta timed out after 15 s."), ptr(15000.0)},
	}
	if len(ixs) != len(wantIx) {
		t.Fatalf("got %d indexers, want %d", len(ixs), len(wantIx))
	}
	for i, w := range wantIx {
		what := fmt.Sprintf("indexers[%d]", i)
		ix, _ := ixs[i].(map[string]any)
		assertKeys(t, what, ix, idxStatusKeys...)
		if ix["indexerId"] != w.id || ix["indexerName"] != w.name || ix["state"] != w.state || ix["resultCount"] != w.count {
			t.Errorf("%s = %v, want id %s name %s state %s count %v", what, ix, w.id, w.name, w.state, w.count)
		}
		checkNullable(t, what+".error", ix["error"], w.err)
		checkNullable(t, what+".durationMs", ix["durationMs"], w.dur)
	}

	res := list(t, "snapshot", m, "results")
	if len(res) != 3 {
		t.Fatalf("got %d results, want 3", len(res))
	}
	type wantResult struct {
		id, title   string
		size        float64
		publishedAt time.Time
		suggested   string
		downloaded  bool
		inQueue     bool
		sources     []wantSource
		info        wantInfo
	}
	wantRes := []wantResult{
		{
			id: "r-1", title: "Foundation.S02E01.1080p.WEB-DL.DDP5.1.Atmos.DV.HDR10.H.265-GRP", size: 4_500_000_000,
			publishedAt: time.Date(2026, 11, 20, 20, 30, 0, 0, time.UTC), suggested: "TV", downloaded: true,
			sources: []wantSource{
				{"ix-a", "Alpha", ptr(120.0), time.Date(2026, 11, 20, 20, 30, 0, 0, time.UTC), ptr("https://alpha.example/details/1"), "TV > HD"},
				{"ix-c", "Gamma", nil, time.Date(2026, 11, 21, 6, 0, 0, 0, time.UTC), nil, "5040"},
			},
			info: wantInfo{
				resolution: ptr("1080p"), source: ptr("WEB-DL"), codec: ptr("H.265"),
				hdr: ptr("DV HDR10"), audio: ptr("EAC3 Atmos"), group: ptr("GRP"),
				season: ptr(2.0), episode: ptr(1.0), year: nil,
			},
		},
		{
			id: "r-2", title: "Some.Movie.2021", size: 700,
			publishedAt: time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC), suggested: "Movies", inQueue: true,
			sources: []wantSource{
				{"ix-a", "Alpha", ptr(0.0), time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC), nil, ""},
			},
			info: wantInfo{year: ptr(2021.0)},
		},
		{
			id: "r-3", title: "Show.S00.Specials", size: 1,
			publishedAt: time.Date(2024, 6, 1, 0, 0, 0, 0, time.UTC),
			sources:     []wantSource{},
			info:        wantInfo{season: ptr(0.0)},
		},
	}
	for i, w := range wantRes {
		what := fmt.Sprintf("results[%d]", i)
		r, _ := res[i].(map[string]any)
		assertKeys(t, what, r, resultKeys...)
		if r["id"] != w.id || r["title"] != w.title || r["sizeBytes"] != w.size || r["suggestedCategory"] != w.suggested ||
			r["alreadyDownloaded"] != w.downloaded || r["inQueue"] != w.inQueue {
			t.Errorf("%s = %v, want id %s title %s size %v suggested %q downloaded %v inQueue %v",
				what, r, w.id, w.title, w.size, w.suggested, w.downloaded, w.inQueue)
		}
		checkTime(t, what+".publishedAt", r["publishedAt"], w.publishedAt)

		srcs := list(t, what, r, "sources")
		if len(srcs) != len(w.sources) {
			t.Errorf("%s has %d sources, want %d", what, len(srcs), len(w.sources))
		} else {
			for j, ws := range w.sources {
				swhat := fmt.Sprintf("%s.sources[%d]", what, j)
				s, _ := srcs[j].(map[string]any)
				assertKeys(t, swhat, s, sourceKeys...)
				if s["indexerId"] != ws.indexerID || s["indexerName"] != ws.indexerName || s["category"] != ws.category {
					t.Errorf("%s = %v, want indexer %s/%s category %q", swhat, s, ws.indexerID, ws.indexerName, ws.category)
				}
				checkNullable(t, swhat+".grabs", s["grabs"], ws.grabs)
				checkNullable(t, swhat+".detailsUrl", s["detailsUrl"], ws.detailsURL)
				checkTime(t, swhat+".publishedAt", s["publishedAt"], ws.publishedAt)
			}
		}

		info, ok := r["info"].(map[string]any)
		if !ok {
			t.Fatalf("%s.info = %#v, want an object", what, r["info"])
		}
		assertKeys(t, what+".info", info, infoKeys...)
		checkNullable(t, what+".info.resolution", info["resolution"], w.info.resolution)
		checkNullable(t, what+".info.source", info["source"], w.info.source)
		checkNullable(t, what+".info.codec", info["codec"], w.info.codec)
		checkNullable(t, what+".info.hdr", info["hdr"], w.info.hdr)
		checkNullable(t, what+".info.audio", info["audio"], w.info.audio)
		checkNullable(t, what+".info.group", info["group"], w.info.group)
		checkNullable(t, what+".info.season", info["season"], w.info.season)
		checkNullable(t, what+".info.episode", info["episode"], w.info.episode)
		checkNullable(t, what+".info.year", info["year"], w.info.year)
	}

	wantFacets := []any{
		map[string]any{"key": "resolution", "label": "Resolution", "values": []any{
			map[string]any{"value": "1080p", "count": float64(1), "operator": "res:1080p"},
		}},
		map[string]any{"key": "hdr", "label": "HDR", "values": []any{}},
	}
	if got := list(t, "snapshot", m, "facets"); !reflect.DeepEqual(got, wantFacets) {
		t.Errorf("facets = %#v, want %#v", got, wantFacets)
	}
	wantProblems := []any{
		map[string]any{"start": float64(15), "end": float64(23), "message": "size: needs a number with a unit, like 2GB"},
	}
	if got := list(t, "snapshot", m, "problems"); !reflect.DeepEqual(got, wantProblems) {
		t.Errorf("problems = %#v, want %#v", got, wantProblems)
	}
}

// checkEmptySnapshot checks emptySnapshot: every slice is [].
func checkEmptySnapshot(t *testing.T, body []byte) {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatalf("snapshot is not a JSON object: %v: %s", err, body)
	}
	assertKeys(t, "snapshot", m, snapshotKeys...)
	if m["id"] != "s-empty" || m["sort"] != "relevance" || m["running"] != false || m["revision"] != float64(1) {
		t.Errorf("snapshot = %v, want id s-empty, sort relevance, running false, revision 1", m)
	}
	for _, k := range []string{"indexers", "results", "facets", "problems"} {
		if got := list(t, "snapshot", m, k); len(got) != 0 {
			t.Errorf("%s = %v, want []", k, got)
		}
	}
}

// checkNullable compares a decoded JSON value with want (nil means null).
func checkNullable[T comparable](t *testing.T, what string, got any, want *T) {
	t.Helper()
	if want == nil {
		if got != nil {
			t.Errorf("%s = %#v, want null", what, got)
		}
		return
	}
	if g, ok := got.(T); !ok || g != *want {
		t.Errorf("%s = %#v, want %v", what, got, *want)
	}
}

// checkTime checks an RFC 3339 UTC timestamp for the instant want.
func checkTime(t *testing.T, what string, got any, want time.Time) {
	t.Helper()
	s, ok := got.(string)
	if !ok {
		t.Errorf("%s = %#v, want a timestamp string", what, got)
		return
	}
	assertTimestamp(t, what, s)
	if at, err := time.Parse(time.RFC3339, s); err == nil && !at.Equal(want) {
		t.Errorf("%s = %q, want %s", what, s, want.UTC().Format(time.RFC3339))
	}
}

// recentQueries returns the stored recent searches, newest first.
func (e *testEnv) recentQueries(t *testing.T) []string {
	t.Helper()
	rs, err := e.st.RecentSearches(t.Context())
	if err != nil {
		t.Fatalf("store.RecentSearches: %v", err)
	}
	out := []string{}
	for _, r := range rs {
		out = append(out, r.Query)
	}
	return out
}

// ---------------------------------------------------------------------------
// POST /api/search.

// search.go startSearch: the query must not be empty after trimming
// (msgEmptyQuery); sort is "", relevance, age, size or grabs; invalid
// input is 400, is not recorded and does not reach the service.
func TestStartSearchValidation(t *testing.T) {
	tests := []struct {
		name    string
		body    any
		wantMsg string // "" when only the status is fixed
	}{
		{name: "empty query", body: map[string]any{"query": "", "sort": "relevance"}, wantMsg: "Type something to search for."},
		{name: "whitespace query", body: map[string]any{"query": " \t\n ", "sort": ""}, wantMsg: "Type something to search for."},
		{name: "missing query", body: map[string]any{"sort": "age"}, wantMsg: "Type something to search for."},
		{name: "unknown sort", body: map[string]any{"query": "foundation", "sort": "newest"}},
		{name: "sort in wrong case", body: map[string]any{"query": "foundation", "sort": "Relevance"}},
		{name: "invalid json", body: `{"query": "foundation"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := newFakeSearcher()
			fake.setSearch(fullSnapshot(), nil)
			env := newEnv(t, envOpts{notRunning: true, search: fake})
			msg := env.send(t, http.MethodPost, "/api/search", tt.body).wantError(t, http.StatusBadRequest)
			if tt.wantMsg != "" && msg != tt.wantMsg {
				t.Errorf("message = %q, want %q", msg, tt.wantMsg)
			}
			if calls := fake.callsOf("Search"); len(calls) != 0 {
				t.Errorf("Search called %d times for invalid input, want 0", len(calls))
			}
			if got := env.recentQueries(t); len(got) != 0 {
				t.Errorf("recent searches = %v, want none for invalid input", got)
			}
		})
	}
}

// search.go startSearch: "" means relevance; the valid sorts pass through.
func TestStartSearchSort(t *testing.T) {
	tests := []struct {
		sort string
		want search.Sort
	}{
		{sort: "", want: search.SortRelevance},
		{sort: "relevance", want: search.SortRelevance},
		{sort: "age", want: search.SortAge},
		{sort: "size", want: search.SortSize},
		{sort: "grabs", want: search.SortGrabs},
	}
	for _, tt := range tests {
		t.Run("sort "+cmpOr(tt.sort, "empty"), func(t *testing.T) {
			fake := newFakeSearcher()
			fake.setSearch(emptySnapshot(), nil)
			env := newEnv(t, envOpts{notRunning: true, search: fake})
			env.send(t, http.MethodPost, "/api/search", map[string]any{"query": "foundation", "sort": tt.sort}).want(t, http.StatusOK)
			calls := fake.callsOf("Search")
			if len(calls) != 1 {
				t.Fatalf("Search called %d times, want 1", len(calls))
			}
			if got := search.Sort(calls[0].Args[1]); got != tt.want {
				t.Errorf("sort passed to Search = %q, want %q", got, tt.want)
			}
		})
	}
	t.Run("sort absent", func(t *testing.T) {
		fake := newFakeSearcher()
		fake.setSearch(emptySnapshot(), nil)
		env := newEnv(t, envOpts{notRunning: true, search: fake})
		env.send(t, http.MethodPost, "/api/search", map[string]any{"query": "foundation"}).want(t, http.StatusOK)
		if calls := fake.callsOf("Search"); len(calls) != 1 || search.Sort(calls[0].Args[1]) != search.SortRelevance {
			t.Errorf("Search calls = %v, want one with sort relevance", calls)
		}
	})
}

func cmpOr(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

// search.go startSearch: 200 with the snapshot; search.ErrNoIndexers 409
// msgNoIndexer; search.ErrNotRunning 503. The trimmed query is recorded
// before the search runs, so also when it fails.
func TestStartSearchResult(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantMsg    string
	}{
		{name: "ok", wantStatus: http.StatusOK},
		{name: "no indexers", err: search.ErrNoIndexers, wantStatus: http.StatusConflict, wantMsg: "Add an indexer in Settings to search."},
		{name: "no indexers wrapped", err: fmt.Errorf("search: %w", search.ErrNoIndexers), wantStatus: http.StatusConflict, wantMsg: "Add an indexer in Settings to search."},
		{name: "not running", err: search.ErrNotRunning, wantStatus: http.StatusServiceUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := newFakeSearcher()
			if tt.err != nil {
				fake.setSearch(search.Snapshot{}, tt.err)
			} else {
				fake.setSearch(fullSnapshot(), nil)
			}
			env := newEnv(t, envOpts{notRunning: true, search: fake})
			res := env.send(t, http.MethodPost, "/api/search", map[string]any{"query": "  foundation s02  ", "sort": "age"})
			if tt.wantStatus == http.StatusOK {
				res.want(t, http.StatusOK).requireJSON(t)
				checkFullSnapshot(t, res.Body)
			} else {
				msg := res.wantError(t, tt.wantStatus)
				if tt.wantMsg != "" && msg != tt.wantMsg {
					t.Errorf("message = %q, want %q", msg, tt.wantMsg)
				}
			}

			calls := fake.callsOf("Search")
			if len(calls) != 1 {
				t.Fatalf("Search called %d times, want 1", len(calls))
			}
			// Decision (contract silent): the service gets the query with
			// or without the surrounding space; it trims itself
			// (service.go Search), so only the text is checked.
			if got := strings.TrimSpace(calls[0].Args[0]); got != "foundation s02" {
				t.Errorf("query passed to Search = %q, want foundation s02", calls[0].Args[0])
			}
			if got := env.recentQueries(t); !reflect.DeepEqual(got, []string{"foundation s02"}) {
				t.Errorf("recent searches = %q, want [foundation s02] (trimmed)", got)
			}
		})
	}
}

// dto.go searchSnapshotDTO: all slices encode as [].
func TestSearchSnapshotEmptySlices(t *testing.T) {
	fake := newFakeSearcher()
	fake.setSearch(emptySnapshot(), nil)
	fake.setSnapshot(emptySnapshot(), nil)
	fake.setRetry(emptySnapshot(), nil)
	env := newEnv(t, envOpts{notRunning: true, search: fake})

	checkEmptySnapshot(t, env.send(t, http.MethodPost, "/api/search", map[string]any{"query": "nothing"}).want(t, http.StatusOK).Body)
	checkEmptySnapshot(t, env.get(t, "/api/search/s-empty").want(t, http.StatusOK).Body)
	checkEmptySnapshot(t, env.send(t, http.MethodPost, "/api/search/s-empty/indexers/ix-a/retry", nil).want(t, http.StatusOK).Body)
}

// ---------------------------------------------------------------------------
// GET /api/search/{id} and retry.

// search.go getSearch and retrySearch: 200 with the snapshot; ErrNotFound
// 404 msgSearchExpired; ErrNotRunning 503. The service gets the ids.
func TestGetAndRetrySearch(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantMsg    string
	}{
		{name: "ok", wantStatus: http.StatusOK},
		{name: "expired", err: search.ErrNotFound, wantStatus: http.StatusNotFound, wantMsg: "This search has expired. Run it again."},
		{name: "expired wrapped", err: fmt.Errorf("snapshot: %w", search.ErrNotFound), wantStatus: http.StatusNotFound, wantMsg: "This search has expired. Run it again."},
		{name: "not running", err: search.ErrNotRunning, wantStatus: http.StatusServiceUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := newFakeSearcher()
			snap := fullSnapshot()
			if tt.err != nil {
				snap = search.Snapshot{}
			}
			fake.setSnapshot(snap, tt.err)
			fake.setRetry(snap, tt.err)
			env := newEnv(t, envOpts{notRunning: true, search: fake})

			for _, req := range []struct {
				what, method, target string
			}{
				{"get", http.MethodGet, "/api/search/s-full"},
				{"retry", http.MethodPost, "/api/search/s-full/indexers/ix-c/retry"},
			} {
				res := env.send(t, req.method, req.target, nil)
				if tt.wantStatus == http.StatusOK {
					res.want(t, http.StatusOK).requireJSON(t)
					checkFullSnapshot(t, res.Body)
					continue
				}
				msg := res.wantError(t, tt.wantStatus)
				if tt.wantMsg != "" && msg != tt.wantMsg {
					t.Errorf("%s: message = %q, want %q", req.what, msg, tt.wantMsg)
				}
			}

			if calls := fake.callsOf("Snapshot"); len(calls) != 1 || !reflect.DeepEqual(calls[0].Args, []string{"s-full"}) {
				t.Errorf("Snapshot calls = %v, want one with id s-full", calls)
			}
			if calls := fake.callsOf("Retry"); len(calls) != 1 || !reflect.DeepEqual(calls[0].Args, []string{"s-full", "ix-c"}) {
				t.Errorf("Retry calls = %v, want one with s-full, ix-c", calls)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Recent and saved searches.

// search.go recentSearches: [] when none; newest first with RFC 3339 at.
func TestRecentSearches(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	if got := env.get(t, "/api/search/recent").want(t, http.StatusOK).array(t); len(got) != 0 {
		t.Fatalf("recent = %v, want []", got)
	}

	base := time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC)
	for i, q := range []string{"oldest", "middle", "newest"} {
		if err := env.st.AddRecentSearch(t.Context(), q, base.Add(time.Duration(i)*time.Minute)); err != nil {
			t.Fatalf("AddRecentSearch: %v", err)
		}
	}
	got := env.get(t, "/api/search/recent").want(t, http.StatusOK).array(t)
	want := []struct {
		q  string
		at time.Time
	}{
		{"newest", base.Add(2 * time.Minute)},
		{"middle", base.Add(time.Minute)},
		{"oldest", base},
	}
	if len(got) != len(want) {
		t.Fatalf("recent = %v, want %d entries", got, len(want))
	}
	for i, w := range want {
		what := fmt.Sprintf("recent[%d]", i)
		r, ok := got[i].(map[string]any)
		if !ok {
			t.Fatalf("%s = %#v, want an object", what, got[i])
		}
		assertKeys(t, what, r, "query", "at")
		if r["query"] != w.q {
			t.Errorf("%s.query = %v, want %s", what, r["query"], w.q)
		}
		checkTime(t, what+".at", r["at"], w.at)
	}
}

// search.go savedSearches: always [].
func TestSavedSearches(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	res := env.get(t, "/api/search/saved").want(t, http.StatusOK)
	if got := res.array(t); len(got) != 0 {
		t.Errorf("saved = %v, want []", got)
	}
}

// ---------------------------------------------------------------------------
// Grab.

const grabTitle = "Foundation.S02E01.1080p.WEB-DL.DDP5.1.H.265-GRP"

// search.go grab and docs/search.md "Grab": the NZB from Search.Grab is
// queued under the result title with source search, in the request's
// category or else the suggested one, paused when asked.
func TestGrab(t *testing.T) {
	tests := []struct {
		name         string
		body         map[string]any
		wantCategory string
		wantState    string
	}{
		{name: "suggested category", body: map[string]any{"resultId": "r-1"}, wantCategory: "TV", wantState: "queued"},
		{name: "empty category means suggested", body: map[string]any{"resultId": "r-1", "category": ""}, wantCategory: "TV", wantState: "queued"},
		{name: "request category wins", body: map[string]any{"resultId": "r-1", "category": "Movies"}, wantCategory: "Movies", wantState: "queued"},
		{name: "paused", body: map[string]any{"resultId": "r-1", "paused": true}, wantCategory: "TV", wantState: "paused"},
		{name: "default category by name", body: map[string]any{"resultId": "r-1", "category": "Default", "paused": false}, wantCategory: "Default", wantState: "queued"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := newFakeSearcher()
			data, _ := smallNZB(t, "grab", 71)
			fake.setGrab(search.Grabbed{Title: grabTitle, SuggestedCategory: "TV", IndexerName: "Alpha", NZB: data}, nil)
			env := newEnv(t, envOpts{search: fake})

			res := env.send(t, http.MethodPost, "/api/search/grab", tt.body).want(t, http.StatusOK)
			job := res.object(t)
			checkJobShape(t, "grabbed job", job)
			if got := job["name"]; got != grabTitle {
				t.Errorf("name = %v, want the result title %q", got, grabTitle)
			}
			if got := job["category"]; got != tt.wantCategory {
				t.Errorf("category = %v, want %s", got, tt.wantCategory)
			}
			if got := job["source"]; got != "search" {
				t.Errorf("source = %v, want search", got)
			}
			if got := job["state"]; got != tt.wantState {
				t.Errorf("state = %v, want %s", got, tt.wantState)
			}

			id := str(t, "job", job, "id")
			q := env.queueJob(t, id)
			if q["name"] != grabTitle || q["category"] != tt.wantCategory || q["source"] != "search" || q["state"] != tt.wantState {
				t.Errorf("queue entry = %v, want the grabbed job", q)
			}
			if calls := fake.callsOf("Grab"); len(calls) != 1 || !reflect.DeepEqual(calls[0].Args, []string{"r-1"}) {
				t.Errorf("Grab calls = %v, want one with r-1", calls)
			}
			if stored := env.storedJob(t, id); stored.Source != store.SourceSearch {
				t.Errorf("stored source = %q, want %q", stored.Source, store.SourceSearch)
			}
		})
	}
}

// search.go grab: invalid requests are 400 and do not grab (an empty
// resultId, and a non-empty unknown category is checked before Grab).
func TestGrabRejectsBeforeGrabbing(t *testing.T) {
	tests := []struct {
		name string
		body any
		// wantInMsg must appear in the message; "" for no check.
		wantInMsg string
	}{
		{name: "empty result id", body: map[string]any{"resultId": ""}},
		{name: "missing result id", body: map[string]any{"category": "TV"}},
		{name: "unknown category", body: map[string]any{"resultId": "r-1", "category": "No Such Category"}, wantInMsg: "No Such Category"},
		{name: "invalid json", body: `{"resultId": `},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := newFakeSearcher()
			data, _ := smallNZB(t, "grab", 72)
			fake.setGrab(search.Grabbed{Title: grabTitle, SuggestedCategory: "TV", NZB: data}, nil)
			env := newEnv(t, envOpts{search: fake})

			msg := env.send(t, http.MethodPost, "/api/search/grab", tt.body).wantError(t, http.StatusBadRequest)
			if tt.wantInMsg != "" && !strings.Contains(msg, tt.wantInMsg) {
				t.Errorf("message %q does not contain %q", msg, tt.wantInMsg)
			}
			if calls := fake.callsOf("Grab"); len(calls) != 0 {
				t.Errorf("Grab called %d times, want 0", len(calls))
			}
			env.wantQueueEmpty(t)
		})
	}
}

// search.go grab: errors of Search.Grab and of the suggested category.
func TestGrabErrors(t *testing.T) {
	const failMsg = "Indexer A did not return a valid NZB."
	tests := []struct {
		name       string
		grabbed    func(data []byte) search.Grabbed
		err        error
		wantStatus int
		wantMsg    string // "" when only the status is fixed
		wantInMsg  string
	}{
		{
			// docs/search.md "Grab": ErrGrabFailed is 502 with its text.
			name: "every source failed", err: &grabFailedError{msg: failMsg},
			wantStatus: http.StatusBadGateway, wantMsg: failMsg,
		},
		{
			name: "every source failed wrapped", err: fmt.Errorf("grab: %w", &grabFailedError{msg: failMsg}),
			wantStatus: http.StatusBadGateway, wantInMsg: failMsg,
		},
		{
			name: "expired", err: fmt.Errorf("grab: %w", search.ErrNotFound),
			wantStatus: http.StatusNotFound, wantMsg: "This search has expired. Run it again.",
		},
		{
			name: "search not running", err: search.ErrNotRunning,
			wantStatus: http.StatusServiceUnavailable,
		},
		{
			// docs/api.md "Search": a suggested category that no longer
			// exists is 400.
			name: "unknown suggested category",
			grabbed: func(data []byte) search.Grabbed {
				return search.Grabbed{Title: grabTitle, SuggestedCategory: "Gone Category", NZB: data}
			},
			wantStatus: http.StatusBadRequest, wantInMsg: "Gone Category",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := newFakeSearcher()
			data, _ := smallNZB(t, "grab", 73)
			var g search.Grabbed
			if tt.grabbed != nil {
				g = tt.grabbed(data)
			}
			fake.setGrab(g, tt.err)
			env := newEnv(t, envOpts{search: fake})

			msg := env.send(t, http.MethodPost, "/api/search/grab", map[string]any{"resultId": "r-9"}).wantError(t, tt.wantStatus)
			if tt.wantMsg != "" && msg != tt.wantMsg {
				t.Errorf("message = %q, want %q", msg, tt.wantMsg)
			}
			if tt.wantInMsg != "" && !strings.Contains(msg, tt.wantInMsg) {
				t.Errorf("message %q does not contain %q", msg, tt.wantInMsg)
			}
			if calls := fake.callsOf("Grab"); len(calls) != 1 || calls[0].Args[0] != "r-9" {
				t.Errorf("Grab calls = %v, want one with r-9", calls)
			}
			env.wantQueueEmpty(t)
		})
	}
}

// engine commands.go AddNZB "works before Run": a grab while the engine is
// not running yet still queues the job, as POST /api/nzb does
// (TestReadRoutesWorkWithoutRunningEngine).
func TestGrabBeforeEngineRuns(t *testing.T) {
	fake := newFakeSearcher()
	data, _ := smallNZB(t, "grab", 74)
	fake.setGrab(search.Grabbed{Title: grabTitle, SuggestedCategory: "TV", NZB: data}, nil)
	env := newEnv(t, envOpts{notRunning: true, search: fake})

	job := env.send(t, http.MethodPost, "/api/search/grab", map[string]any{"resultId": "r-1"}).want(t, http.StatusOK).object(t)
	checkJobShape(t, "grabbed job", job)
	if ids := env.queueIDs(t); len(ids) != 1 || ids[0] != job["id"] {
		t.Errorf("queue = %v, want the grabbed job", ids)
	}
}

// search.go grab: "any other engine error 500" — an NZB the engine
// cannot parse after the service accepted it.
func TestGrabEngineErrorIs500(t *testing.T) {
	fake := newFakeSearcher()
	fake.setGrab(search.Grabbed{Title: grabTitle, SuggestedCategory: "TV", NZB: []byte("this is not an nzb")}, nil)
	env := newEnv(t, envOpts{search: fake})

	env.send(t, http.MethodPost, "/api/search/grab", map[string]any{"resultId": "r-1"}).wantError(t, http.StatusInternalServerError)
	env.wantQueueEmpty(t)
}

// grabFailedError must match search.ErrGrabFailed, also wrapped, or the 502
// cases above test nothing.
func TestGrabFailureMatchesSentinel(t *testing.T) {
	err := fmt.Errorf("x: %w", &grabFailedError{msg: "m"})
	if !errors.Is(err, search.ErrGrabFailed) {
		t.Fatal("grabFailedError does not match search.ErrGrabFailed")
	}
}
