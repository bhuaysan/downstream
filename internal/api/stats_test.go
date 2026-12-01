package api

// Tests for GET and DELETE /api/stats (docs/api.md "Statistics"). The
// engine is not needed. Data is booked at time.Now(), so "today" is the
// real local day; expectations are computed from it.

import (
	"fmt"
	"math"
	"net/http"
	"slices"
	"testing"
	"time"

	"downstream/internal/store"
)

const statsBadQueryText = "range must be 7d, 30d, 90d, 1y or all, and bucket day, week or month."

var (
	statsKeys = []string{"range", "bucket", "from", "to", "since", "totals", "series", "servers", "indexers",
		"categories", "failures", "postproc"}
	statsTotalsKeys = []string{"lifetimeBytes", "rangeBytes", "jobsCompleted", "jobsFailed", "successRate",
		"avgSpeedBps", "articles", "missingArticles"}
	statsPointKeys    = []string{"bucket", "bytes", "byServer"}
	statsServerKeys   = []string{"name", "deleted", "bytes", "articles", "missing", "share"}
	statsIndexerKeys  = []string{"name", "deleted", "searches", "errors", "avgLatencyMs", "grabs", "completed", "failed"}
	statsCategoryKeys = []string{"name", "jobs", "bytes"}
	statsFailureKeys  = []string{"stage", "jobs"}
	statsPostProcKeys = []string{"jobs", "repaired", "repairRate", "avgVerifySecs", "avgRepairSecs", "avgExtractSecs"}
)

// getStats requests GET /api/stats with the query and checks the shape.
func (e *testEnv) getStats(t *testing.T, query string) map[string]any {
	t.Helper()
	target := "/api/stats"
	if query != "" {
		target += "?" + query
	}
	obj := e.get(t, target).want(t, http.StatusOK).object(t)
	checkStatsShape(t, obj)
	return obj
}

// checkStatsShape checks the keys, the types and the arrays of a Stats. A
// nullable field must be present as null or a value of its type.
func checkStatsShape(t *testing.T, s map[string]any) {
	t.Helper()
	assertKeys(t, "stats", s, statsKeys...)
	str(t, "stats", s, "range")
	str(t, "stats", s, "bucket")
	str(t, "stats", s, "to")
	for _, k := range []string{"from", "since"} {
		if !isNull(s, k) {
			str(t, "stats", s, k)
		}
	}
	totals := obj(t, "stats", s, "totals")
	assertKeys(t, "totals", totals, statsTotalsKeys...)
	for _, k := range []string{"lifetimeBytes", "rangeBytes", "jobsCompleted", "jobsFailed", "articles", "missingArticles"} {
		if n := num(t, "totals", totals, k); n != math.Trunc(n) {
			t.Errorf("totals.%s = %v, want an integer", k, n)
		}
	}
	for _, k := range []string{"successRate", "avgSpeedBps"} {
		if !isNull(totals, k) {
			num(t, "totals", totals, k)
		}
	}
	for i, p := range objects(t, "stats", s, "series") {
		what := fmt.Sprintf("series[%d]", i)
		assertKeys(t, what, p, statsPointKeys...)
		str(t, what, p, "bucket")
		num(t, what, p, "bytes")
		for j, sb := range objects(t, what, p, "byServer") {
			assertKeys(t, fmt.Sprintf("%s.byServer[%d]", what, j), sb, "server", "bytes")
		}
	}
	for i, p := range objects(t, "stats", s, "servers") {
		assertKeys(t, fmt.Sprintf("servers[%d]", i), p, statsServerKeys...)
	}
	for i, p := range objects(t, "stats", s, "indexers") {
		what := fmt.Sprintf("indexers[%d]", i)
		assertKeys(t, what, p, statsIndexerKeys...)
		if !isNull(p, "avgLatencyMs") {
			num(t, what, p, "avgLatencyMs")
		}
	}
	for i, p := range objects(t, "stats", s, "categories") {
		assertKeys(t, fmt.Sprintf("categories[%d]", i), p, statsCategoryKeys...)
	}
	for i, p := range objects(t, "stats", s, "failures") {
		assertKeys(t, fmt.Sprintf("failures[%d]", i), p, statsFailureKeys...)
	}
	pp := obj(t, "stats", s, "postproc")
	assertKeys(t, "postproc", pp, statsPostProcKeys...)
	for _, k := range []string{"repairRate", "avgVerifySecs", "avgRepairSecs", "avgExtractSecs"} {
		if !isNull(pp, k) {
			num(t, "postproc", pp, k)
		}
	}
}

func obj(t *testing.T, what string, m map[string]any, key string) map[string]any {
	t.Helper()
	o, ok := m[key].(map[string]any)
	if !ok {
		t.Fatalf("%s.%s = %#v, want an object", what, key, m[key])
	}
	return o
}

// objects returns the array under key as objects; an array that is null
// or missing fails the test.
func objects(t *testing.T, what string, m map[string]any, key string) []map[string]any {
	t.Helper()
	raw := list(t, what, m, key)
	out := make([]map[string]any, len(raw))
	for i, r := range raw {
		o, ok := r.(map[string]any)
		if !ok {
			t.Fatalf("%s.%s[%d] = %#v, want an object", what, key, i, r)
		}
		out[i] = o
	}
	return out
}

func today() string { return time.Now().In(time.Local).Format("2006-01-02") }

// docs/api.md "Statistics": with nothing recorded the answer is 200 with
// range 30d and bucket day, from 29 days back to today, a zero-filled
// series, empty arrays and null rates.
func TestGetStatsNothingRecorded(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	before := today()
	s := env.getStats(t, "")
	after := today()

	if s["range"] != "30d" || s["bucket"] != "day" {
		t.Errorf("range, bucket = %v, %v; want 30d, day", s["range"], s["bucket"])
	}
	if to := s["to"]; to != before && to != after {
		t.Errorf("to = %v, want today (%s)", to, before)
	}
	// The handler reads the clock itself, so a midnight during the request
	// makes "today" either day. Whichever day it chose, from must be 29 days
	// before that same day; "to" was checked against both days above.
	toDay, err := time.ParseInLocation("2006-01-02", fmt.Sprint(s["to"]), time.Local)
	if err != nil {
		t.Fatalf("to = %v, want a day: %v", s["to"], err)
	}
	wantFrom := toDay.AddDate(0, 0, -29).Format("2006-01-02")
	if s["from"] != wantFrom {
		t.Errorf("from = %v, want %s (29 days before to = %v)", s["from"], wantFrom, s["to"])
	}
	assertNull(t, "stats", s, "since")

	series := objects(t, "stats", s, "series")
	if len(series) != 30 {
		t.Fatalf("series has %d buckets, want 30", len(series))
	}
	for i, p := range series {
		if p["bytes"] != float64(0) {
			t.Errorf("series[%d].bytes = %v, want 0", i, p["bytes"])
		}
		// A bucket without bytes lists no servers, as [] and not null.
		if bs := list(t, "series point", p, "byServer"); len(bs) != 0 {
			t.Errorf("series[%d].byServer = %v, want []", i, bs)
		}
	}
	if series[29]["bucket"] != s["to"] || series[0]["bucket"] != s["from"] {
		t.Errorf("series runs from %v to %v, want from %v to %v", series[0]["bucket"], series[29]["bucket"], s["from"], s["to"])
	}

	totals := obj(t, "stats", s, "totals")
	for _, k := range []string{"lifetimeBytes", "rangeBytes", "jobsCompleted", "jobsFailed", "articles", "missingArticles"} {
		if totals[k] != float64(0) {
			t.Errorf("totals.%s = %v, want 0", k, totals[k])
		}
	}
	assertNull(t, "totals", totals, "successRate")
	assertNull(t, "totals", totals, "avgSpeedBps")
	for _, k := range []string{"servers", "indexers", "categories", "failures"} {
		if a := list(t, "stats", s, k); len(a) != 0 {
			t.Errorf("%s = %v, want []", k, a)
		}
	}
	pp := obj(t, "stats", s, "postproc")
	if pp["jobs"] != float64(0) || pp["repaired"] != float64(0) {
		t.Errorf("postproc jobs, repaired = %v, %v; want 0, 0", pp["jobs"], pp["repaired"])
	}
	for _, k := range []string{"repairRate", "avgVerifySecs", "avgRepairSecs", "avgExtractSecs"} {
		assertNull(t, "postproc", pp, k)
	}
}

// docs/api.md "Statistics": the range and bucket in effect are echoed, the
// bucket defaults by range, an empty parameter counts as absent, and
// range all has from null and an empty series while nothing is recorded.
func TestGetStatsRangeAndBucketParameters(t *testing.T) {
	tests := []struct {
		name       string
		query      string
		wantRange  string
		wantBucket string
		// wantBuckets is the series length, -1 for "not checked".
		wantBuckets int
		fromNull    bool
	}{
		{"7d", "range=7d", "7d", "day", 7, false},
		{"30d", "range=30d", "30d", "day", 30, false},
		{"90d defaults to weeks", "range=90d", "90d", "week", -1, false},
		{"1y defaults to months", "range=1y", "1y", "month", -1, false},
		{"all defaults to months", "range=all", "all", "month", 0, true},
		{"all by day", "range=all&bucket=day", "all", "day", 0, true},
		{"bucket alone", "bucket=week", "30d", "week", -1, false},
		{"7d by week", "range=7d&bucket=week", "7d", "week", -1, false},
		{"7d by month", "range=7d&bucket=month", "7d", "month", -1, false},
		{"90d by day", "range=90d&bucket=day", "90d", "day", 90, false},
		{"empty range counts as absent", "range=", "30d", "day", 30, false},
		{"empty bucket counts as absent", "range=90d&bucket=", "90d", "week", -1, false},
	}
	env := newEnv(t, envOpts{notRunning: true})
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := env.getStats(t, tt.query)
			if s["range"] != tt.wantRange || s["bucket"] != tt.wantBucket {
				t.Errorf("range, bucket = %v, %v; want %s, %s", s["range"], s["bucket"], tt.wantRange, tt.wantBucket)
			}
			if tt.fromNull {
				assertNull(t, "stats", s, "from")
			} else if isNull(s, "from") {
				t.Errorf("from = null, want a day")
			}
			if n := len(objects(t, "stats", s, "series")); tt.wantBuckets >= 0 && n != tt.wantBuckets {
				t.Errorf("series has %d buckets, want %d", n, tt.wantBuckets)
			}
		})
	}
}

// docs/api.md "Error texts": any other range or bucket is 400 with the
// documented text.
func TestGetStatsInvalidQuery(t *testing.T) {
	tests := []struct{ name, query string }{
		{"unknown range", "range=14d"},
		{"uppercase range", "range=7D"},
		{"range word", "range=year"},
		{"unknown bucket", "bucket=hour"},
		{"uppercase bucket", "bucket=Day"},
		{"valid range, bad bucket", "range=30d&bucket=weeks"},
		{"bad range, valid bucket", "range=2d&bucket=day"},
	}
	env := newEnv(t, envOpts{notRunning: true})
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			msg := env.get(t, "/api/stats?"+tt.query).wantError(t, http.StatusBadRequest)
			if msg != statsBadQueryText {
				t.Errorf("message = %q, want %q", msg, statsBadQueryText)
			}
		})
	}
}

// seededStats books one server with a block, a completed job from an
// indexer with usage, and a failed job, all today. It returns the server
// id.
func seededStats(t *testing.T, env *testEnv) (serverID string) {
	t.Helper()
	ctx := t.Context()
	now := time.Now()
	serverID = str(t, "created", env.createServer(t, validServer(func(m map[string]any) {
		m["name"] = "Eweka"
		m["quotaBytes"] = int64(5000)
		m["quotaUsedBytes"] = int64(0)
	})), "id")
	key := "k"
	if _, err := env.st.CreateIndexer(ctx, store.IndexerInput{Name: "NZBgeek", URL: "https://api.example.invalid/api", APIKey: &key, Enabled: true}); err != nil {
		t.Fatalf("CreateIndexer: %v", err)
	}

	job, err := env.st.CreateJob(ctx, store.NewJob{
		Name: "stats.done", Dir: "stats.done.dir", Category: "TV", Source: store.SourceSearch, Indexer: "NZBgeek",
		NZB:   []byte("<nzb>stats.done</nzb>"),
		Files: []store.NewJobFile{{Name: "a.rar", Kind: "rar", Segments: 4, SizeBytes: 4000}},
	})
	if err != nil {
		t.Fatalf("CreateJob: %v", err)
	}
	if err := env.st.SaveProgress(ctx, store.Progress{
		At:      now,
		Servers: []store.ServerUsage{{JobID: job.ID, ServerID: serverID, Articles: 10, Bytes: 1000, Missing: 2}},
	}); err != nil {
		t.Fatalf("SaveProgress: %v", err)
	}
	if err := env.st.StartStage(ctx, job.ID, store.StateDownloading, now.Add(-20*time.Second)); err != nil {
		t.Fatalf("StartStage: %v", err)
	}
	if err := env.st.StartStage(ctx, job.ID, store.StateVerifying, now.Add(-10*time.Second)); err != nil {
		t.Fatalf("StartStage: %v", err)
	}
	if err := env.st.FinishJob(ctx, store.HistoryEntry{
		JobID: job.ID, Name: job.Name, Status: store.StateCompleted, SizeBytes: 4000,
		FinishedAt: now, Duration: 20 * time.Second, OutputPath: "/data/complete/stats.done",
	}); err != nil {
		t.Fatalf("FinishJob: %v", err)
	}
	env.seedHistory(t, histSpec{name: "stats.failed", category: "Movies", status: store.StateFailed, at: now})

	for _, rec := range []func() error{
		func() error { return env.st.RecordIndexerSearch(ctx, "NZBgeek", now, 100*time.Millisecond, false) },
		func() error { return env.st.RecordIndexerSearch(ctx, "NZBgeek", now, 200*time.Millisecond, true) },
		func() error { return env.st.RecordIndexerGrab(ctx, "NZBgeek", now) },
	} {
		if err := rec(); err != nil {
			t.Fatalf("record indexer usage: %v", err)
		}
	}
	return serverID
}

// docs/api.md "Statistics": the JSON names and values of a populated
// answer.
func TestGetStatsPopulated(t *testing.T) {
	// The data is booked at time.Now() and the handler reads the clock again.
	// If midnight passes in between, the newest bucket is the new, empty day.
	// Then the run is discarded and repeated once with fresh data; a second
	// midnight cannot follow so soon.
	var env *testEnv
	var s map[string]any
	for attempt := 0; ; attempt++ {
		env = newEnv(t, envOpts{notRunning: true})
		day := today()
		seededStats(t, env)
		s = env.getStats(t, "range=7d")
		if today() == day {
			break
		}
		if attempt == 1 {
			t.Fatal("the day changed during both attempts")
		}
		t.Log("the day changed during the request, retrying with fresh data")
	}
	if isNull(s, "since") {
		t.Errorf("since = %v, want a day", s["since"])
	}
	totals := obj(t, "stats", s, "totals")
	want := map[string]float64{
		"lifetimeBytes": 1000, "rangeBytes": 1000, "jobsCompleted": 1, "jobsFailed": 1,
		"successRate": 0.5, "avgSpeedBps": 100, "articles": 10, "missingArticles": 2,
	}
	for k, w := range want {
		if got, _ := totals[k].(float64); got != w {
			t.Errorf("totals.%s = %v, want %v", k, totals[k], w)
		}
	}

	series := objects(t, "stats", s, "series")
	last := series[len(series)-1]
	if last["bucket"] != s["to"] || last["bytes"] != float64(1000) {
		t.Errorf("last bucket = %v, want today with 1000 bytes", last)
	}
	if by := objects(t, "series point", last, "byServer"); len(by) != 1 || by[0]["server"] != "Eweka" || by[0]["bytes"] != float64(1000) {
		t.Errorf("last bucket byServer = %v, want Eweka with 1000", by)
	}

	servers := objects(t, "stats", s, "servers")
	if len(servers) != 1 {
		t.Fatalf("servers = %v, want one", servers)
	}
	if sv := servers[0]; sv["name"] != "Eweka" || sv["deleted"] != false || sv["bytes"] != float64(1000) ||
		sv["articles"] != float64(10) || sv["missing"] != float64(2) || sv["share"] != float64(1) {
		t.Errorf("servers[0] = %v, want Eweka, not deleted, 1000 bytes, 10 articles, 2 missing, share 1", sv)
	}

	indexers := objects(t, "stats", s, "indexers")
	if len(indexers) != 1 {
		t.Fatalf("indexers = %v, want one", indexers)
	}
	if ix := indexers[0]; ix["name"] != "NZBgeek" || ix["deleted"] != false || ix["searches"] != float64(2) ||
		ix["errors"] != float64(1) || ix["avgLatencyMs"] != float64(150) || ix["grabs"] != float64(1) ||
		ix["completed"] != float64(1) || ix["failed"] != float64(0) {
		t.Errorf("indexers[0] = %v, want NZBgeek with 2 searches, 1 error, 150 ms, 1 grab, 1 completed, 0 failed", ix)
	}

	cats := objects(t, "stats", s, "categories")
	if len(cats) != 2 || cats[0]["name"] != "TV" || cats[0]["jobs"] != float64(1) || cats[0]["bytes"] != float64(1000) ||
		cats[1]["name"] != "Movies" || cats[1]["jobs"] != float64(1) || cats[1]["bytes"] != float64(0) {
		t.Errorf("categories = %v, want TV (1 job, 1000 bytes) then Movies (1 job, 0 bytes)", cats)
	}

	failures := objects(t, "stats", s, "failures")
	if len(failures) != 1 || failures[0]["stage"] != "repairing" || failures[0]["jobs"] != float64(1) {
		t.Errorf("failures = %v, want one repairing failure", failures)
	}

	pp := obj(t, "stats", s, "postproc")
	if pp["jobs"] != float64(2) || pp["repaired"] != float64(0) || pp["repairRate"] != float64(0) {
		t.Errorf("postproc = %v, want 2 jobs, 0 repaired, repairRate 0", pp)
	}
	if v, _ := pp["avgVerifySecs"].(float64); math.Abs(v-10) > 0.5 {
		t.Errorf("postproc.avgVerifySecs = %v, want about 10", pp["avgVerifySecs"])
	}
	assertNull(t, "postproc", pp, "avgRepairSecs")
	assertNull(t, "postproc", pp, "avgExtractSecs")
}

// docs/api.md "Statistics": statistics survive deleting a server, and the
// server then shows deleted: true.
func TestGetStatsAfterServerDelete(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	id := seededStats(t, env)
	env.send(t, http.MethodDelete, "/api/servers/"+id, nil).wantNoContent(t)

	s := env.getStats(t, "range=7d")
	servers := objects(t, "stats", s, "servers")
	if len(servers) != 1 || servers[0]["name"] != "Eweka" || servers[0]["deleted"] != true || servers[0]["bytes"] != float64(1000) {
		t.Errorf("servers = %v, want Eweka, deleted, 1000 bytes", servers)
	}
	if got := obj(t, "stats", s, "totals")["lifetimeBytes"]; got != float64(1000) {
		t.Errorf("lifetimeBytes = %v, want 1000", got)
	}
}

// docs/api.md "Statistics": DELETE /api/stats is 204 and clears the
// finished-job records, the per-server usage and the indexer counts;
// history, jobs, servers and indexers stay, Server.usage starts at zero and
// quotaUsedBytes is kept.
func TestDeleteStatsClears(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	id := seededStats(t, env)
	if got := env.getStats(t, "")["totals"].(map[string]any)["lifetimeBytes"]; got != float64(1000) {
		t.Fatalf("lifetimeBytes before the reset = %v, want 1000", got)
	}
	historyBefore := env.history(t, "").ids()
	quotaBefore := serverField(t, env, id, "quotaUsedBytes")

	env.send(t, http.MethodDelete, "/api/stats", nil).wantNoContent(t)

	s := env.getStats(t, "")
	totals := obj(t, "stats", s, "totals")
	for _, k := range []string{"lifetimeBytes", "rangeBytes", "jobsCompleted", "jobsFailed", "articles", "missingArticles"} {
		if totals[k] != float64(0) {
			t.Errorf("totals.%s after the reset = %v, want 0", k, totals[k])
		}
	}
	assertNull(t, "totals", totals, "successRate")
	assertNull(t, "totals", totals, "avgSpeedBps")
	assertNull(t, "stats", s, "since")
	for _, k := range []string{"servers", "indexers", "categories", "failures"} {
		if a := list(t, "stats", s, k); len(a) != 0 {
			t.Errorf("%s after the reset = %v, want []", k, a)
		}
	}

	if got := env.history(t, "").ids(); !slices.Equal(got, historyBefore) || len(got) != 2 {
		t.Errorf("history after the reset = %v, want the same two entries %v", got, historyBefore)
	}
	for _, sv := range env.listServers(t) {
		if sv["id"] != id {
			continue
		}
		usage, _ := sv["usage"].(map[string]any)
		if usage["todayBytes"] != float64(0) || usage["monthBytes"] != float64(0) || usage["totalBytes"] != float64(0) {
			t.Errorf("server usage after the reset = %v, want zeros", usage)
		}
		if sv["quotaUsedBytes"] != quotaBefore {
			t.Errorf("quotaUsedBytes after the reset = %v, want %v (not reset)", sv["quotaUsedBytes"], quotaBefore)
		}
	}
	if quotaBefore != float64(1000) {
		t.Errorf("quotaUsedBytes before the reset = %v, want 1000 (the block counted the booked bytes)", quotaBefore)
	}
	if n := len(env.listIndexerNames(t)); n != 1 {
		t.Errorf("indexers after the reset = %d, want 1", n)
	}

	// Resetting again, with nothing recorded, is 204 as well.
	env.send(t, http.MethodDelete, "/api/stats", nil).wantNoContent(t)
}

// serverField returns a field of a server in GET /api/servers.
func serverField(t *testing.T, env *testEnv, id, field string) any {
	t.Helper()
	for _, sv := range env.listServers(t) {
		if sv["id"] == id {
			return sv[field]
		}
	}
	t.Fatalf("server %s not in the list", id)
	return nil
}

// listIndexerNames returns the names in GET /api/indexers.
func (e *testEnv) listIndexerNames(t *testing.T) []string {
	t.Helper()
	var names []string
	for _, r := range e.get(t, "/api/indexers").want(t, http.StatusOK).array(t) {
		m, ok := r.(map[string]any)
		if !ok {
			t.Fatalf("indexer = %#v, want an object", r)
		}
		names = append(names, str(t, "indexer", m, "name"))
	}
	return names
}
