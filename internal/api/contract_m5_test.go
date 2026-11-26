package api

// M5 T3 contract fixes in the daemon (docs/ui-integration.md "Contract
// gaps"; docs/api.md "Conventions", "Health and status", "History",
// "Search"): G1-G3 status counts, G4 plain error texts, G5 stage durations,
// C2 nullable publishedAt and the history limit check.

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"downstream/internal/indexer"
	"downstream/internal/nntp/nntptest"
	"downstream/internal/search"
	"downstream/internal/store"
)

// ---------------------------------------------------------------------------
// G1-G3: GET /api/status.

// m5StalledServer stores a server that holds every article of files but
// stalls every answer: a job that asked for an article is "downloading" and
// stays so without finishing a segment.
func (e *testEnv) m5StalledServer(t *testing.T, files ...testFile) {
	t.Helper()
	srv := nntptest.Start(t, nntptest.Config{})
	for _, f := range files {
		srv.AddPost(f.Post)
	}
	srv.StallNext(1_000_000)
	e.storeServer(t, store.ServerInput{
		Name: "Stalled", Host: srv.Host(), Port: srv.Port(), Connections: 2, Enabled: true,
	})
}

// docs/api.md "Health and status": "jobsActive counts jobs in an active
// state (downloading through cleaning), not queued or paused ones.
// queueLeftBytes is what is still to download, including queued and paused
// jobs. currentStage is the state of the first job in queue order that is in
// an active state, null when none is."
func TestStatusCounts(t *testing.T) {
	tests := []struct {
		name string
		// jobs are added in order; stall serves them from a stalling
		// server so an unpaused job is downloading.
		jobs       []bool // true = added paused
		stall      bool
		wantActive float64
		// wantLeft lists the jobs whose whole size is left.
		wantLeft  []int
		wantStage string // "" = null
	}{
		{name: "empty queue"},
		{name: "one queued job", jobs: []bool{false}, wantLeft: []int{0}},
		{name: "one paused job", jobs: []bool{true}, wantLeft: []int{0}},
		{name: "queued job and paused job", jobs: []bool{false, true}, wantLeft: []int{0, 1}},
		{
			// The top job is paused, the second one downloads: the
			// status shows the second one.
			name: "paused top job and downloading second job", jobs: []bool{true, false}, stall: true,
			wantActive: 1, wantLeft: []int{0, 1}, wantStage: "downloading",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newEnv(t, envOpts{})
			files := make([]testFile, len(tt.jobs))
			ids := make([]string, len(tt.jobs))
			for i := range tt.jobs {
				files[i] = newTestFile(fmt.Sprintf("job-%d.bin", i), 4096, 2048, uint64(300+i))
			}
			if tt.stall {
				env.m5StalledServer(t, files...)
			}
			for i, paused := range tt.jobs {
				ids[i] = env.addJob(t, fmt.Sprintf("job-%d", i), buildNZB(t, "", files[i]), paused).ID
			}
			if tt.stall {
				for i, paused := range tt.jobs {
					if !paused {
						env.waitJob(t, ids[i], "the job to download", func(j store.Job) bool { return j.State == store.StateDownloading })
					}
				}
			}

			s := env.status(t)
			if got := num(t, "status", s, "jobsActive"); got != tt.wantActive {
				t.Errorf("jobsActive = %v, want %v", got, tt.wantActive)
			}
			var left int64
			for _, i := range tt.wantLeft {
				left += files[i].nzbBytes()
			}
			if got := int64(num(t, "status", s, "queueLeftBytes")); got != left {
				t.Errorf("queueLeftBytes = %d, want %d", got, left)
			}
			if tt.wantStage == "" {
				assertNull(t, "status", s, "currentStage")
			} else if got := str(t, "status", s, "currentStage"); got != tt.wantStage {
				t.Errorf("currentStage = %q, want %q", got, tt.wantStage)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// G4: plain error texts.

const (
	m5JobGone      = "This job is no longer in the queue."
	m5JobOrHistory = "This job is no longer in the queue or the history."
	m5ServerGone   = "This server no longer exists."
	m5IndexerGone  = "This indexer no longer exists."
	m5Internal     = "Something went wrong in Downstream. The log has the details."
)

// docs/api.md "Conventions": "A 404 for an unknown id says what is gone ...
// not a bare 'not found'." Each route answers with the text of its
// resource.
func TestNotFoundTextsNameTheResource(t *testing.T) {
	tests := []struct {
		name   string
		method string
		path   string
		body   any
		want   string
	}{
		{name: "pause a job", method: http.MethodPatch, path: "/api/queue/gone", body: `{"paused":true}`, want: m5JobGone},
		{name: "resume a job", method: http.MethodPatch, path: "/api/queue/gone", body: `{"paused":false}`, want: m5JobGone},
		{name: "move a job", method: http.MethodPatch, path: "/api/queue/gone", body: `{"position":0}`, want: m5JobGone},
		{name: "change the category of a job", method: http.MethodPatch, path: "/api/queue/gone", body: `{"category":"Movies"}`, want: m5JobGone},
		{name: "delete a job", method: http.MethodDelete, path: "/api/queue/gone", want: m5JobGone},
		{name: "delete a job with its files", method: http.MethodDelete, path: "/api/queue/gone?deleteFiles=true", want: m5JobGone},
		{name: "job detail", method: http.MethodGet, path: "/api/jobs/gone", want: m5JobOrHistory},

		{name: "update a server", method: http.MethodPut, path: "/api/servers/gone", body: validServer(nil), want: m5ServerGone},
		{name: "delete a server", method: http.MethodDelete, path: "/api/servers/gone", want: m5ServerGone},
		{name: "test a stored server", method: http.MethodPost, path: "/api/servers/gone/test", want: m5ServerGone},

		{name: "update an indexer", method: http.MethodPut, path: "/api/indexers/gone", body: validIndexer(nil), want: m5IndexerGone},
		{name: "delete an indexer", method: http.MethodDelete, path: "/api/indexers/gone", want: m5IndexerGone},
		// The caps are refreshed by the test of a stored indexer; there is
		// no separate caps route.
		{name: "test a stored indexer (refreshes its caps)", method: http.MethodPost, path: "/api/indexers/gone/test", want: m5IndexerGone},

		{name: "update a category", method: http.MethodPut, path: "/api/categories/gone", body: categoryBody(nil), want: msgCategoryGone},
		{name: "delete a category", method: http.MethodDelete, path: "/api/categories/gone", want: msgCategoryGone},

		{name: "delete a history item", method: http.MethodDelete, path: "/api/history/gone", want: msgHistoryGone},
		{name: "retry a history item", method: http.MethodPost, path: "/api/history/gone/retry", want: msgHistoryGone},
	}
	env := newEnv(t, envOpts{})
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := env.send(t, tt.method, tt.path, tt.body).wantError(t, http.StatusNotFound)
			if got != tt.want {
				t.Errorf("error = %q, want %q", got, tt.want)
			}
			if strings.EqualFold(got, "not found") {
				t.Errorf("the handler answers a bare %q", got)
			}
		})
	}
}

// docs/api.md "History": the job detail works for finished jobs; it is a 404
// only when the job is in neither the queue nor the history.
func TestJobDetailAfterHistoryDeleteIs404(t *testing.T) {
	env := newEnv(t, envOpts{})
	done := env.seedHistory(t, histSpec{name: "finished"})
	env.get(t, "/api/jobs/"+done.ID).want(t, http.StatusOK)
	env.send(t, http.MethodDelete, "/api/history/"+done.ID, nil).wantNoContent(t)
	if got := env.get(t, "/api/jobs/"+done.ID).wantError(t, http.StatusNotFound); got != m5JobOrHistory {
		t.Errorf("error = %q, want %q", got, m5JobOrHistory)
	}
}

// docs/api.md "Conventions": a 500 says "Something went wrong in Downstream.
// The log has the details." A closed store makes every read fail.
func TestInternalErrorText(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	if err := env.st.Close(); err != nil {
		t.Fatalf("close the store: %v", err)
	}
	for _, path := range []string{"/api/servers", "/api/categories", "/api/indexers", "/api/history"} {
		t.Run(path, func(t *testing.T) {
			got := env.get(t, path).wantError(t, http.StatusInternalServerError)
			if got != m5Internal {
				t.Errorf("error = %q, want %q", got, m5Internal)
			}
		})
	}
	// The details go to the log, not to the client.
	if env.logs.String() == "" {
		t.Error("the daemon log is empty after failed requests, want the error details there")
	}
}

// ---------------------------------------------------------------------------
// G5: stage durations.

// docs/api.md "Queue" / ui-integration.md G5: durationSeconds is null only
// while the stage runs. A finished stage of 0 s is 0, and the terminal row
// (completed, failed), which nothing closes, is 0 as well.
func TestStageDurationNullOnlyWhileRunning(t *testing.T) {
	type step struct {
		stage store.JobState
		at    time.Duration
	}
	tests := []struct {
		name   string
		status store.JobState // "" = a job still in the queue
		steps  []step
		// want is durationSeconds of each stage; nil is null.
		want []*float64
	}{
		{
			name: "same instant: a closed stage of 0 s is 0",
			steps: []step{
				{store.StateDownloading, 0}, {store.StateVerifying, 0},
			},
			// verifying runs.
			want: []*float64{m5f(0), nil},
		},
		{
			name: "running stage of a job in flight is null",
			steps: []step{
				{store.StateDownloading, 0},
			},
			want: []*float64{nil},
		},
		{
			name: "closed stages have their duration",
			steps: []step{
				{store.StateDownloading, 0}, {store.StateVerifying, 90 * time.Second}, {store.StateExtracting, 120 * time.Second},
			},
			want: []*float64{m5f(90), m5f(30), nil},
		},
		{
			name:   "terminal completed row is 0",
			status: store.StateCompleted,
			steps: []step{
				{store.StateDownloading, 0}, {store.StateVerifying, 0}, {store.StateCompleted, 5 * time.Second},
			},
			want: []*float64{m5f(0), m5f(5), m5f(0)},
		},
		{
			name:   "terminal failed row is 0",
			status: store.StateFailed,
			steps: []step{
				{store.StateDownloading, 0}, {store.StateFailed, 3 * time.Second},
			},
			want: []*float64{m5f(3), m5f(0)},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newEnv(t, envOpts{})
			var id string
			if tt.status == "" {
				// A paused job stays in the queue and nothing touches its stages.
				id = env.addJob(t, "in-flight", mustNZB(t, "in-flight", 71), true).ID
			} else {
				id = env.seedHistory(t, histSpec{name: "finished", status: tt.status}).ID
			}
			for _, s := range tt.steps {
				if err := env.st.StartStage(t.Context(), id, s.stage, histBase.Add(s.at)); err != nil {
					t.Fatalf("StartStage(%s): %v", s.stage, err)
				}
			}
			d := env.get(t, "/api/jobs/"+id).want(t, http.StatusOK).object(t)
			_, _ = checkDetailShape(t, d)
			stages := list(t, "detail", d, "stages")
			if len(stages) != len(tt.want) {
				t.Fatalf("stages = %v, want %d entries", stages, len(tt.want))
			}
			for i, w := range tt.want {
				s, _ := stages[i].(map[string]any)
				if w == nil {
					assertNull(t, fmt.Sprintf("stages[%d] (%v)", i, s["stage"]), s, "durationSeconds")
					continue
				}
				got, ok := s["durationSeconds"].(float64)
				if !ok {
					t.Errorf("stages[%d] (%v).durationSeconds = %#v, want %v", i, s["stage"], s["durationSeconds"], *w)
					continue
				}
				if got < *w-0.01 || got > *w+0.01 {
					t.Errorf("stages[%d] (%v).durationSeconds = %v, want %v", i, s["stage"], got, *w)
				}
			}
		})
	}
}

func m5f(v float64) *float64 { return &v }

// ---------------------------------------------------------------------------
// History limit.

// docs/api.md "History": `limit` 1-200, default 50; 400 for a limit outside
// that range or one that is not a whole number, with one fixed text.
func TestHistoryLimitOutOfRange(t *testing.T) {
	const want = "limit must be a whole number from 1 to 200."
	env := newEnv(t, envOpts{notRunning: true})
	env.seedHistory(t, histSpec{name: "one"})
	for _, limit := range []string{"0", "-1", "201", "1000", "abc", "1.5", "99999999999999999999", "1e2"} {
		t.Run("limit="+limit, func(t *testing.T) {
			if got := env.get(t, "/api/history?limit="+limit).wantError(t, http.StatusBadRequest); got != want {
				t.Errorf("error = %q, want %q", got, want)
			}
		})
	}
	for _, limit := range []string{"1", "200"} {
		t.Run("limit="+limit+" is valid", func(t *testing.T) {
			env.get(t, "/api/history?limit="+limit).want(t, http.StatusOK)
		})
	}
}

// ---------------------------------------------------------------------------
// C2: publishedAt is null when the indexer sent no date.

// docs/api.md "Search": "ReleaseSource.publishedAt and SearchResult.publishedAt
// are null when the indexer sent no date"; a dated source is an RFC 3339 UTC
// string; the result's date is the earliest date of its sources.
func TestSearchPublishedAtNullWithoutDate(t *testing.T) {
	zero := time.Time{}
	dated := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	later := time.Date(2026, 11, 21, 8, 30, 0, 0, time.UTC)
	src := func(id string, at time.Time) search.Source {
		return search.Source{
			IndexerID: id, IndexerName: id,
			Item: indexer.Item{Title: "Some.Movie.2024", GUID: id + "-guid", NZBURL: "https://" + id + ".example/get", PostedAt: at, Grabs: -1},
		}
	}
	snap := search.Snapshot{
		ID: "s-dates", Query: "some movie", Sort: search.SortAge, Revision: 1,
		Results: []search.Result{
			{ID: "undated", Title: "Undated.Release", PublishedAt: zero, Sources: []search.Source{src("a", zero)}, Info: search.ReleaseInfo{Season: -1, Episode: -1}},
			{ID: "dated", Title: "Dated.Release", PublishedAt: dated, Sources: []search.Source{src("a", dated), src("b", later)}, Info: search.ReleaseInfo{Season: -1, Episode: -1}},
			{ID: "mixed", Title: "Mixed.Release", PublishedAt: later, Sources: []search.Source{src("a", zero), src("b", later)}, Info: search.ReleaseInfo{Season: -1, Episode: -1}},
		},
	}
	fake := newFakeSearcher()
	fake.setSearch(snap, nil)
	fake.setSnapshot(snap, nil)
	env := newEnv(t, envOpts{notRunning: true, search: fake})

	check := func(t *testing.T, body response) {
		t.Helper()
		m := body.want(t, http.StatusOK).object(t)
		type want struct {
			result  *time.Time
			sources []*time.Time
		}
		wants := map[string]want{
			"undated": {nil, []*time.Time{nil}},
			"dated":   {&dated, []*time.Time{&dated, &later}},
			"mixed":   {&later, []*time.Time{nil, &later}},
		}
		for i, r := range list(t, "snapshot", m, "results") {
			res, _ := r.(map[string]any)
			id, _ := res["id"].(string)
			w, ok := wants[id]
			if !ok {
				t.Fatalf("results[%d] has the unexpected id %q", i, id)
			}
			m5CheckDate(t, "result "+id+".publishedAt", res["publishedAt"], w.result)
			srcs := list(t, id, res, "sources")
			if len(srcs) != len(w.sources) {
				t.Fatalf("result %s has %d sources, want %d", id, len(srcs), len(w.sources))
			}
			for j, s := range srcs {
				sm, _ := s.(map[string]any)
				m5CheckDate(t, fmt.Sprintf("result %s source %d publishedAt", id, j), sm["publishedAt"], w.sources[j])
			}
		}
		if strings.Contains(string(body.Body), "0001-01-01") {
			t.Errorf("the response contains the zero date: %s", body.Body)
		}
	}
	t.Run("POST /api/search", func(t *testing.T) {
		check(t, env.send(t, http.MethodPost, "/api/search", map[string]any{"query": "some movie", "sort": "age"}))
	})
	t.Run("GET /api/search/{id}", func(t *testing.T) {
		check(t, env.get(t, "/api/search/s-dates"))
	})
}

// m5CheckDate checks a publishedAt value: null for nil, else the instant in
// RFC 3339 UTC.
func m5CheckDate(t *testing.T, what string, got any, want *time.Time) {
	t.Helper()
	if want == nil {
		if got != nil {
			t.Errorf("%s = %#v, want null", what, got)
		}
		return
	}
	checkTime(t, what, got, *want)
}

// m5Newznab is a fake indexer with three releases: two dated, one without a
// pubDate (the most grabbed, so a ranking by anything but age would not put
// it last).
func m5Newznab(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("t") {
		case "caps":
			w.Header().Set("Content-Type", "application/xml")
			_, _ = fmt.Fprint(w, `<?xml version="1.0" encoding="UTF-8"?>
<caps>
  <searching>
    <search available="yes" supportedParams="q"/>
    <tv-search available="no"/>
    <movie-search available="no"/>
  </searching>
  <categories>
    <category id="2000" name="Movies"><subcat id="2040" name="HD"/></category>
  </categories>
</caps>`)
		case "search":
			w.Header().Set("Content-Type", "application/rss+xml")
			item := func(title, guid, pubDate string, grabs int) string {
				date := ""
				if pubDate != "" {
					date = "<pubDate>" + pubDate + "</pubDate>"
				}
				return fmt.Sprintf(`<item>
      <title>%s</title>
      <guid isPermaLink="false">%s</guid>
      <link>http://indexer.invalid/getnzb/%s</link>
      %s
      <enclosure url="http://indexer.invalid/getnzb/%s" length="1000" type="application/x-nzb"/>
      <newznab:attr name="category" value="2040"/>
      <newznab:attr name="size" value="%d"/>
      <newznab:attr name="grabs" value="%d"/>
    </item>`, title, guid, guid, date, guid, 4<<30, grabs)
			}
			_, _ = fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:newznab="http://www.newznab.com/DTD/2010/feeds/attributes/">
  <channel>
    <newznab:response offset="0" total="3"/>
    %s
    %s
    %s
  </channel>
</rss>`,
				item("Some.Movie.2024.1080p.WEB-DL.x264-NODATE", "n1", "", 500),
				item("Some.Movie.2024.1080p.WEB-DL.x264-OLDER", "n2", "Thu, 02 Jan 2025 03:04:05 +0000", 10),
				item("Some.Movie.2024.1080p.WEB-DL.x264-NEWER", "n3", "Fri, 20 Nov 2026 10:00:00 +0000", 20))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// docs/api.md "Search": "Sorting by age puts results without a date last";
// an indexer item without pubDate gives null in result and source, a dated
// one an RFC 3339 UTC string.
func TestSearchWithoutPubDateThroughNewznab(t *testing.T) {
	idx := m5Newznab(t)
	env := newEnv(t, envOpts{realSearch: true})
	env.send(t, http.MethodPost, "/api/indexers", map[string]any{
		"name": "Fake Indexer", "url": idx.URL + "/api?apikey=k", "enabled": true,
	}).want(t, http.StatusCreated)

	snap := env.send(t, http.MethodPost, "/api/search", map[string]any{"query": "some movie", "sort": "age"}).
		want(t, http.StatusOK).object(t)
	id := str(t, "snapshot", snap, "id")
	deadline := time.Now().Add(waitTimeout)
	for snap["running"] == true {
		if time.Now().After(deadline) {
			t.Fatalf("search still running after %v", waitTimeout)
		}
		time.Sleep(pollEvery)
		snap = env.get(t, "/api/search/"+id).want(t, http.StatusOK).object(t)
	}

	results := list(t, "snapshot", snap, "results")
	var titles []string
	for _, r := range results {
		res, _ := r.(map[string]any)
		titles = append(titles, str(t, "result", res, "title"))
	}
	wantTitles := []string{
		"Some.Movie.2024.1080p.WEB-DL.x264-NEWER",
		"Some.Movie.2024.1080p.WEB-DL.x264-OLDER",
		"Some.Movie.2024.1080p.WEB-DL.x264-NODATE",
	}
	if strings.Join(titles, "\n") != strings.Join(wantTitles, "\n") {
		t.Fatalf("results sorted by age = %v, want %v (newest first, the result without a date last)", titles, wantTitles)
	}
	wantDates := []*time.Time{
		m5Time(2026, 11, 20, 10, 0, 0), m5Time(2025, 1, 2, 3, 4, 5), nil,
	}
	for i, r := range results {
		res, _ := r.(map[string]any)
		m5CheckDate(t, titles[i]+" publishedAt", res["publishedAt"], wantDates[i])
		srcs := list(t, titles[i], res, "sources")
		if len(srcs) != 1 {
			t.Fatalf("%s has %d sources, want 1", titles[i], len(srcs))
		}
		src, _ := srcs[0].(map[string]any)
		m5CheckDate(t, titles[i]+" source publishedAt", src["publishedAt"], wantDates[i])
	}
	if raw := env.get(t, "/api/search/"+id).Body; strings.Contains(string(raw), "0001-01-01") {
		t.Errorf("the snapshot contains the zero date: %s", raw)
	}
}

func m5Time(y int, mo time.Month, d, h, mi, s int) *time.Time {
	t := time.Date(y, mo, d, h, mi, s, 0, time.UTC)
	return &t
}
