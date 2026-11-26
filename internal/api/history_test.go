package api

// Tests for GET /api/history and DELETE /api/history/{id} (docs/api.md,
// "History" and "Conventions"). The history is seeded through the store; the
// engine is not needed.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"downstream/internal/store"
)

var historyItemKeys = []string{
	"id", "name", "category", "status", "sizeBytes", "finishedAt", "durationSeconds",
	"outputPath", "failureReason", "failedStage", "retryStages",
}

// histSpec describes a finished job that seedHistory creates.
type histSpec struct {
	// id "" lets the store generate one.
	id   string
	name string
	// category "" means the Default category.
	category string
	// status "" means StateCompleted.
	status store.JobState
	at     time.Time
	// output is HistoryEntry.OutputPath of a completed job.
	output string
	// dir is Job.Dir. "" means name + ".dir" unless noDir is set.
	dir string
	// noDir stores an empty Job.Dir.
	noDir bool
}

// histBase is the finish time the specs count from.
var histBase = time.Date(2025, 3, 1, 12, 0, 0, 0, time.UTC)

// seedHistory creates a job and finishes it through the store. A failed job
// gets the reason "Repair failed" and the failed stage "repairing", and no
// output path.
func (e *testEnv) seedHistory(t *testing.T, s histSpec) store.Job {
	t.Helper()
	dir := s.dir
	if dir == "" && !s.noDir {
		dir = s.name + ".dir"
	}
	j, err := e.st.CreateJob(t.Context(), store.NewJob{
		ID:       s.id,
		Name:     s.name,
		Dir:      dir,
		Category: s.category,
		Source:   store.SourceUpload,
		NZB:      []byte("<nzb>" + s.name + "</nzb>"),
		Files:    []store.NewJobFile{{Name: "a.rar", Kind: "rar", Segments: 4, SizeBytes: 4000}},
	})
	if err != nil {
		t.Fatalf("store.CreateJob(%q): %v", s.name, err)
	}
	status := s.status
	if status == "" {
		status = store.StateCompleted
	}
	at := s.at
	if at.IsZero() {
		at = histBase
	}
	h := store.HistoryEntry{
		JobID:      j.ID,
		Name:       j.Name,
		Category:   j.Category,
		Status:     status,
		SizeBytes:  123456,
		FinishedAt: at,
		Duration:   95 * time.Second,
		OutputPath: s.output,
	}
	if status == store.StateFailed {
		h.OutputPath = ""
		h.FailureReason = "Repair failed: " + s.name
		h.FailedStage = store.StateRepairing
		h.FailureOutput = "par2 output"
	}
	if err := e.st.FinishJob(t.Context(), h); err != nil {
		t.Fatalf("store.FinishJob(%q): %v", s.name, err)
	}
	return j
}

// historyPage is a decoded HistoryPage.
type historyPage struct {
	Items       []map[string]any
	NextCursor  string
	HasNext     bool
	FailedCount int
}

func (p historyPage) names() []string {
	out := make([]string, len(p.Items))
	for i, it := range p.Items {
		out[i], _ = it["name"].(string)
	}
	return out
}

func (p historyPage) ids() []string {
	out := make([]string, len(p.Items))
	for i, it := range p.Items {
		out[i], _ = it["id"].(string)
	}
	return out
}

// history requests GET /api/history?query and checks the page shape.
func (e *testEnv) history(t *testing.T, query string) historyPage {
	t.Helper()
	target := "/api/history"
	if query != "" {
		target += "?" + query
	}
	res := e.get(t, target).want(t, http.StatusOK)
	obj := res.object(t)
	assertKeys(t, "history page", obj, "items", "nextCursor", "failedCount")
	var p historyPage
	for i, r := range list(t, "history page", obj, "items") {
		it, ok := r.(map[string]any)
		if !ok {
			t.Fatalf("items[%d] = %#v, want an object", i, r)
		}
		checkHistoryItemShape(t, fmt.Sprintf("items[%d]", i), it)
		p.Items = append(p.Items, it)
	}
	if !isNull(obj, "nextCursor") {
		p.NextCursor = str(t, "history page", obj, "nextCursor")
		p.HasNext = true
		if p.NextCursor == "" {
			t.Errorf("nextCursor is an empty string, want null on the last page")
		}
	}
	p.FailedCount = int(num(t, "history page", obj, "failedCount"))
	return p
}

func checkHistoryItemShape(t *testing.T, what string, it map[string]any) {
	t.Helper()
	assertKeys(t, what, it, historyItemKeys...)
	if str(t, what, it, "id") == "" {
		t.Errorf("%s.id is empty", what)
	}
	str(t, what, it, "name")
	str(t, what, it, "category")
	switch s := str(t, what, it, "status"); s {
	case "completed", "failed":
	default:
		t.Errorf("%s.status = %q, want completed or failed", what, s)
	}
	num(t, what, it, "sizeBytes")
	num(t, what, it, "durationSeconds")
	assertTimestamp(t, what+".finishedAt", str(t, what, it, "finishedAt"))
}

// wantStringOrNull checks that key is a string or JSON null (web/src/api/
// types.ts declares outputPath and failureReason as string | null) and, when
// want is non-empty, that it equals want.
func wantStringOrNull(t *testing.T, what string, m map[string]any, key, want string) {
	t.Helper()
	v, ok := m[key]
	if !ok {
		t.Errorf("%s.%s is missing", what, key)
		return
	}
	if v == nil {
		if want != "" {
			t.Errorf("%s.%s = null, want %q", what, key, want)
		}
		return
	}
	s, ok := v.(string)
	if !ok {
		t.Errorf("%s.%s = %#v, want a string or null", what, key, v)
		return
	}
	if s != want {
		t.Errorf("%s.%s = %q, want %q", what, key, s, want)
	}
}

// docs/api.md "History": the item shape; "items" is an array, nextCursor is
// null on the last page.
func TestHistoryEmpty(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	res := env.get(t, "/api/history").want(t, http.StatusOK)
	obj := res.object(t)
	assertKeys(t, "history page", obj, "items", "nextCursor", "failedCount")
	if items := list(t, "history page", obj, "items"); len(items) != 0 {
		t.Errorf("items = %v, want []", items)
	}
	assertNull(t, "history page", obj, "nextCursor")
	if n := num(t, "history page", obj, "failedCount"); n != 0 {
		t.Errorf("failedCount = %v, want 0", n)
	}
	// An empty array, not null.
	if got := strings.ReplaceAll(string(res.Body), " ", ""); !strings.Contains(got, `"items":[]`) {
		t.Errorf("body = %s, want \"items\":[]", res.Body)
	}
}

// docs/api.md "History": HistoryItem fields; failedStage is null for a
// completed job.
func TestHistoryItemFields(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	out := filepath.Join(env.paths.Completed, "Movies", "Good.Movie")
	done := env.seedHistory(t, histSpec{name: "Good.Movie", category: "Movies", at: histBase.Add(time.Minute), output: out})
	failed := env.seedHistory(t, histSpec{name: "Bad.Movie", category: "TV", status: store.StateFailed, at: histBase})

	p := env.history(t, "")
	if got, want := p.ids(), []string{done.ID, failed.ID}; !slices.Equal(got, want) {
		t.Fatalf("ids = %v, want %v (newest first)", got, want)
	}

	c := p.Items[0]
	if c["name"] != "Good.Movie" || c["category"] != "Movies" || c["status"] != "completed" {
		t.Errorf("completed item = %v", c)
	}
	if c["sizeBytes"] != float64(123456) {
		t.Errorf("sizeBytes = %v, want 123456", c["sizeBytes"])
	}
	if c["durationSeconds"] != float64(95) {
		t.Errorf("durationSeconds = %v, want 95", c["durationSeconds"])
	}
	if c["finishedAt"] != "2025-03-01T12:01:00Z" {
		t.Errorf("finishedAt = %v, want 2025-03-01T12:01:00Z", c["finishedAt"])
	}
	wantStringOrNull(t, "completed item", c, "outputPath", out)
	wantStringOrNull(t, "completed item", c, "failureReason", "")
	assertNull(t, "completed item", c, "failedStage")

	f := p.Items[1]
	if f["name"] != "Bad.Movie" || f["category"] != "TV" || f["status"] != "failed" {
		t.Errorf("failed item = %v", f)
	}
	wantStringOrNull(t, "failed item", f, "failureReason", "Repair failed: Bad.Movie")
	wantStringOrNull(t, "failed item", f, "outputPath", "")
	if f["failedStage"] != "repairing" {
		t.Errorf("failedStage = %v, want repairing", f["failedStage"])
	}
}

// docs/api.md "History": newest first. Equal finish times are ordered
// stably, so paging has no gaps (store.ListHistory orders by finished_at and
// job id, descending).
func TestHistoryNewestFirst(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	// Inserted out of order.
	for i, d := range []time.Duration{2, 0, 4, 1, 3} {
		env.seedHistory(t, histSpec{name: fmt.Sprintf("job-%d", i), at: histBase.Add(d * time.Hour)})
	}
	got := env.history(t, "").names()
	want := []string{"job-2", "job-4", "job-0", "job-3", "job-1"}
	if !slices.Equal(got, want) {
		t.Errorf("names = %v, want %v", got, want)
	}
}

// docs/api.md "History": filters status, category, text; failedCount.
func TestHistoryFilters(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	// Newest first: m-ok, m-fail, tv-ok, tv-fail-ubuntu, d-ok.
	env.seedHistory(t, histSpec{name: "Movie.Alpha", category: "Movies", at: histBase.Add(5 * time.Minute)})
	env.seedHistory(t, histSpec{name: "Movie.Beta", category: "Movies", status: store.StateFailed, at: histBase.Add(4 * time.Minute)})
	env.seedHistory(t, histSpec{name: "Show.S01", category: "TV", at: histBase.Add(3 * time.Minute)})
	env.seedHistory(t, histSpec{name: "Ubuntu.22.04", category: "TV", status: store.StateFailed, at: histBase.Add(2 * time.Minute)})
	env.seedHistory(t, histSpec{name: "Other", at: histBase.Add(1 * time.Minute)})

	tests := []struct {
		name  string
		query string
		want  []string
		// failed is the expected failedCount.
		failed int
	}{
		{name: "no filter", query: "", want: []string{"Movie.Alpha", "Movie.Beta", "Show.S01", "Ubuntu.22.04", "Other"}, failed: 2},
		// docs/api.md: failedCount ignores status.
		{name: "status completed", query: "status=completed", want: []string{"Movie.Alpha", "Show.S01", "Other"}, failed: 2},
		{name: "status failed", query: "status=failed", want: []string{"Movie.Beta", "Ubuntu.22.04"}, failed: 2},
		{name: "category", query: "category=Movies", want: []string{"Movie.Alpha", "Movie.Beta"}, failed: 1},
		// Store: the category filter is case-insensitive.
		{name: "category lower case", query: "category=movies", want: []string{"Movie.Alpha", "Movie.Beta"}, failed: 1},
		{name: "category upper case", query: "category=TV", want: []string{"Show.S01", "Ubuntu.22.04"}, failed: 1},
		{name: "category default", query: "category=Default", want: []string{"Other"}, failed: 0},
		{name: "category without history", query: "category=Nonexistent", want: nil, failed: 0},
		{name: "text", query: "text=movie", want: []string{"Movie.Alpha", "Movie.Beta"}, failed: 1},
		{name: "text is a case-insensitive substring", query: "text=BUNTU", want: []string{"Ubuntu.22.04"}, failed: 1},
		{name: "text without match", query: "text=zzz", want: nil, failed: 0},
		{name: "status and category", query: "status=failed&category=movies", want: []string{"Movie.Beta"}, failed: 1},
		{name: "status and text", query: "status=completed&text=s0", want: []string{"Show.S01"}, failed: 0},
		{name: "category and text", query: "category=tv&text=show", want: []string{"Show.S01"}, failed: 0},
		{name: "all three", query: "status=failed&category=TV&text=ubuntu", want: []string{"Ubuntu.22.04"}, failed: 1},
		{name: "status failed, nothing matches the text", query: "status=failed&text=alpha", want: nil, failed: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := env.history(t, tt.query)
			got := p.names()
			if len(got) == 0 && len(tt.want) == 0 {
				got, tt.want = nil, nil
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("names = %v, want %v", got, tt.want)
			}
			if p.FailedCount != tt.failed {
				t.Errorf("failedCount = %d, want %d", p.FailedCount, tt.failed)
			}
			if p.HasNext {
				t.Errorf("nextCursor = %q, want null", p.NextCursor)
			}
		})
	}
}

// docs/api.md "Conventions": 400 invalid input, with a non-empty message.
func TestHistoryBadQuery(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	env.seedHistory(t, histSpec{name: "one"})

	tests := []struct {
		name  string
		query string
	}{
		// The brief: status must be "completed" or "failed".
		{name: "status queued", query: "status=queued"},
		{name: "status downloading", query: "status=downloading"},
		{name: "status garbage", query: "status=bogus"},
		{name: "limit zero", query: "limit=0"},
		{name: "limit negative", query: "limit=-1"},
		{name: "limit not a number", query: "limit=abc"},
		{name: "limit fraction", query: "limit=1.5"},
		{name: "cursor not base64", query: "cursor=" + url.QueryEscape("not a cursor!!")},
		// Valid base64 ("foo") without the finished_at|id structure.
		{name: "cursor wrong structure", query: "cursor=Zm9v"},
		{name: "cursor with bad time", query: "cursor=" + url.QueryEscape("bm90LWEtdGltZXxpZA")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env.get(t, "/api/history?"+tt.query).wantError(t, http.StatusBadRequest)
		})
	}
}

// store.MaxHistoryLimit: 200 is the largest limit (above it is a 400, see
// TestHistoryLimitOutOfRange); store.DefaultHistoryLimit: no limit means 50 (handler passes 0).
func TestHistoryLimitCapAndDefault(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	const total = 205
	for i := range total {
		env.seedHistory(t, histSpec{name: fmt.Sprintf("bulk-%03d", i), at: histBase.Add(time.Duration(i) * time.Second)})
	}

	t.Run("the maximum limit is 200", func(t *testing.T) {
		p := env.history(t, "limit=200")
		if len(p.Items) != 200 {
			t.Errorf("len(items) = %d, want 200", len(p.Items))
		}
		if !p.HasNext {
			t.Error("nextCursor = null, want a cursor for the remaining 5 items")
		}
	})
	t.Run("default limit is 50", func(t *testing.T) {
		p := env.history(t, "")
		if len(p.Items) != 50 {
			t.Errorf("len(items) = %d, want 50", len(p.Items))
		}
		if !p.HasNext {
			t.Error("nextCursor = null, want a cursor")
		}
	})
	t.Run("limit one", func(t *testing.T) {
		p := env.history(t, "limit=1")
		if got, want := p.names(), []string{"bulk-204"}; !slices.Equal(got, want) {
			t.Errorf("names = %v, want %v", got, want)
		}
		if !p.HasNext {
			t.Error("nextCursor = null, want a cursor")
		}
	})
	t.Run("limit equal to the number of items has no next page", func(t *testing.T) {
		p := env.history(t, "limit=200&category=Nonexistent")
		if p.HasNext || len(p.Items) != 0 {
			t.Errorf("page = %+v, want empty without cursor", p)
		}
	})
}

// store.HistoryPage.NextCursor: keyset paging; a page that ends exactly at
// the last item has no cursor.
func TestHistoryCursorPaging(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	// Seven items; the middle three finished at the same instant, so the
	// cursor has to break ties.
	var want []string
	for i := range 7 {
		at := histBase.Add(time.Duration(i) * time.Minute)
		if i >= 2 && i <= 4 {
			at = histBase.Add(2 * time.Minute)
		}
		j := env.seedHistory(t, histSpec{name: fmt.Sprintf("item-%d", i), at: at})
		want = append(want, j.ID)
	}
	all := env.history(t, "limit=200")
	if len(all.Items) != 7 || all.HasNext {
		t.Fatalf("unpaged: %d items, nextCursor %q; want 7 items, null", len(all.Items), all.NextCursor)
	}
	wantOrder := all.ids()
	if !slices.Equal(slices.Sorted(slices.Values(wantOrder)), slices.Sorted(slices.Values(want))) {
		t.Fatalf("unpaged ids %v do not match the seeded jobs %v", wantOrder, want)
	}

	for _, limit := range []int{1, 2, 3, 7} {
		t.Run(fmt.Sprintf("limit %d", limit), func(t *testing.T) {
			var got []string
			cursor := ""
			for page := 0; ; page++ {
				if page > 10 {
					t.Fatal("paging does not end")
				}
				q := fmt.Sprintf("limit=%d", limit)
				if cursor != "" {
					q += "&cursor=" + url.QueryEscape(cursor)
				}
				p := env.history(t, q)
				if len(p.Items) > limit {
					t.Errorf("page %d has %d items, limit %d", page, len(p.Items), limit)
				}
				if p.HasNext && len(p.Items) != limit {
					t.Errorf("page %d has a cursor but only %d of %d items", page, len(p.Items), limit)
				}
				got = append(got, p.ids()...)
				if !p.HasNext {
					break
				}
				cursor = p.NextCursor
			}
			if !slices.Equal(got, wantOrder) {
				t.Errorf("ids across pages = %v, want %v (no duplicates, no gaps)", got, wantOrder)
			}
		})
	}
}

// docs/api.md "History": a new entry does not shift later pages (keyset
// paging).
func TestHistoryCursorStableWhenNewEntriesArrive(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	for i := range 4 {
		env.seedHistory(t, histSpec{name: fmt.Sprintf("old-%d", i), at: histBase.Add(time.Duration(i) * time.Minute)})
	}
	first := env.history(t, "limit=2")
	if got, want := first.names(), []string{"old-3", "old-2"}; !slices.Equal(got, want) {
		t.Fatalf("first page = %v, want %v", got, want)
	}
	env.seedHistory(t, histSpec{name: "new", at: histBase.Add(time.Hour)})
	second := env.history(t, "limit=2&cursor="+url.QueryEscape(first.NextCursor))
	if got, want := second.names(), []string{"old-1", "old-0"}; !slices.Equal(got, want) {
		t.Errorf("second page = %v, want %v", got, want)
	}
}

// docs/api.md "History": filters apply to every page; failedCount is the
// total, not the page.
func TestHistoryPagingWithFilters(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	for i := range 6 {
		status := store.JobState("")
		if i%2 == 0 {
			status = store.StateFailed
		}
		cat := "Movies"
		if i >= 4 {
			cat = "TV"
		}
		env.seedHistory(t, histSpec{name: fmt.Sprintf("p-%d", i), category: cat, status: status, at: histBase.Add(time.Duration(i) * time.Minute)})
	}

	// Failed items, newest first: p-4 (TV), p-2 (Movies), p-0 (Movies).
	p1 := env.history(t, "status=failed&limit=2")
	if got, want := p1.names(), []string{"p-4", "p-2"}; !slices.Equal(got, want) {
		t.Fatalf("page 1 = %v, want %v", got, want)
	}
	if p1.FailedCount != 3 {
		t.Errorf("failedCount on page 1 = %d, want 3", p1.FailedCount)
	}
	p2 := env.history(t, "status=failed&limit=2&cursor="+url.QueryEscape(p1.NextCursor))
	if got, want := p2.names(), []string{"p-0"}; !slices.Equal(got, want) {
		t.Errorf("page 2 = %v, want %v", got, want)
	}
	if p2.HasNext {
		t.Errorf("page 2 nextCursor = %q, want null", p2.NextCursor)
	}
	if p2.FailedCount != 3 {
		t.Errorf("failedCount on page 2 = %d, want 3 (not reduced by the cursor)", p2.FailedCount)
	}

	m := env.history(t, "category=Movies&limit=1")
	if m.FailedCount != 2 {
		t.Errorf("failedCount for Movies = %d, want 2 (not reduced by the limit)", m.FailedCount)
	}
}

// docs/api.md "History": DELETE /api/history/{id}?deleteFiles=true|false.
func TestDeleteHistory(t *testing.T) {
	t.Run("removes the item and the job", func(t *testing.T) {
		env := newEnv(t, envOpts{notRunning: true})
		keep := env.seedHistory(t, histSpec{name: "keep", at: histBase.Add(time.Minute)})
		gone := env.seedHistory(t, histSpec{name: "gone", at: histBase})

		env.send(t, http.MethodDelete, "/api/history/"+gone.ID, nil).wantNoContent(t)

		if got, want := env.history(t, "").ids(), []string{keep.ID}; !slices.Equal(got, want) {
			t.Errorf("history ids = %v, want %v", got, want)
		}
		env.get(t, "/api/jobs/"+gone.ID).wantError(t, http.StatusNotFound)
		env.get(t, "/api/jobs/"+keep.ID).want(t, http.StatusOK)
		// A second delete finds nothing.
		wantMessage(t, env.send(t, http.MethodDelete, "/api/history/"+gone.ID, nil), http.StatusNotFound, msgHistoryGone)
	})

	t.Run("failed items are deleted too and failedCount drops", func(t *testing.T) {
		env := newEnv(t, envOpts{notRunning: true})
		f := env.seedHistory(t, histSpec{name: "bad", status: store.StateFailed})
		if n := env.history(t, "").FailedCount; n != 1 {
			t.Fatalf("failedCount before = %d, want 1", n)
		}
		env.send(t, http.MethodDelete, "/api/history/"+f.ID, nil).wantNoContent(t)
		p := env.history(t, "")
		if len(p.Items) != 0 || p.FailedCount != 0 {
			t.Errorf("after delete: %d items, failedCount %d; want 0, 0", len(p.Items), p.FailedCount)
		}
	})

	t.Run("unknown id", func(t *testing.T) {
		env := newEnv(t, envOpts{notRunning: true})
		// The handler names the missing thing; the router's generic "not found"
		// is not enough for the UI.
		wantMessage(t, env.send(t, http.MethodDelete, "/api/history/does-not-exist", nil), http.StatusNotFound, msgHistoryGone)
		wantMessage(t, env.send(t, http.MethodDelete, "/api/history/does-not-exist?deleteFiles=true", nil), http.StatusNotFound, msgHistoryGone)
	})

	t.Run("job still in the queue", func(t *testing.T) {
		env := newEnv(t, envOpts{notRunning: true})
		j, err := env.st.CreateJob(t.Context(), store.NewJob{
			Name:   "queued",
			Dir:    "queued.dir",
			Source: store.SourceUpload,
			NZB:    []byte("<nzb/>"),
			Files:  []store.NewJobFile{{Name: "a.rar", Kind: "rar", Segments: 1, SizeBytes: 1}},
		})
		if err != nil {
			t.Fatalf("store.CreateJob: %v", err)
		}
		env.send(t, http.MethodDelete, "/api/history/"+j.ID, nil).wantError(t, http.StatusConflict)
		// Nothing was deleted.
		if _, err := env.st.Job(t.Context(), j.ID); err != nil {
			t.Errorf("queued job after the rejected delete: %v", err)
		}
	})

	t.Run("invalid deleteFiles", func(t *testing.T) {
		env := newEnv(t, envOpts{notRunning: true})
		out := mkTree(t, filepath.Join(env.paths.Completed, "kept"))
		j := env.seedHistory(t, histSpec{name: "kept", output: out})
		for _, v := range []string{"yes", "1", "maybe", "no"} {
			env.send(t, http.MethodDelete, "/api/history/"+j.ID+"?deleteFiles="+v, nil).wantError(t, http.StatusBadRequest)
		}
		// A rejected request changes nothing.
		if got := env.history(t, "").ids(); !slices.Equal(got, []string{j.ID}) {
			t.Errorf("history ids = %v, want the item to be still there", got)
		}
		wantExists(t, out)
	})
}

// Route-specific 404 messages of the handlers.
const (
	msgHistoryGone  = "This item is no longer in the history."
	msgCategoryGone = "This category no longer exists."
)

// wantMessage checks the status and the exact {"error": msg} message.
func wantMessage(t *testing.T, r response, status int, msg string) {
	t.Helper()
	if got := r.wantError(t, status); got != msg {
		t.Errorf("error message = %q, want %q", got, msg)
	}
}

// mkTree creates dir with a file and a subdirectory in it and returns dir.
func mkTree(t *testing.T, dir string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	for _, f := range []string{"movie.mkv", filepath.Join("sub", "extra.nfo")} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("data"), 0o600); err != nil {
			t.Fatalf("write %s: %v", f, err)
		}
	}
	return dir
}

func wantExists(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); err != nil {
		t.Errorf("%s should still exist: %v", path, err)
	}
}

func wantGone(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("%s should be removed; stat error: %v", path, err)
	}
}

// docs/api.md "History": "DELETE with deleteFiles=true removes the output
// folder of a completed job, or the job folder in the incomplete path of a
// failed one."
func TestDeleteHistoryFiles(t *testing.T) {
	tests := []struct {
		name string
		// query is the query string of the DELETE request.
		query string
		// failed seeds a failed job (its folder is incomplete/<Dir>) instead of
		// a completed one (its folder is the OutputPath).
		failed bool
		// outside puts the OutputPath outside of the completed path.
		outside bool
		// atRoot sets the OutputPath to the completed path itself.
		atRoot bool
		// missing does not create the folder.
		missing bool
		// wantRemoved says whether the folder must be gone afterwards.
		wantRemoved bool
	}{
		{name: "completed, deleteFiles=true", query: "?deleteFiles=true", wantRemoved: true},
		{name: "completed, deleteFiles=false", query: "?deleteFiles=false"},
		// docs/api.md: deleteFiles defaults to false.
		{name: "completed, no parameter", query: ""},
		{name: "failed, deleteFiles=true", query: "?deleteFiles=true", failed: true, wantRemoved: true},
		{name: "failed, deleteFiles=false", query: "?deleteFiles=false", failed: true},
		{name: "failed, no parameter", query: "", failed: true},
		// The brief: an OutputPath outside the completed path is not removed,
		// the history row is deleted anyway.
		{name: "completed outside the completed path", query: "?deleteFiles=true", outside: true},
		// A folder that is gone already is not an error.
		{name: "completed, folder already gone", query: "?deleteFiles=true", missing: true, wantRemoved: true},
		{name: "failed, folder already gone", query: "?deleteFiles=true", failed: true, missing: true, wantRemoved: true},
		// Deleting the completed path itself would delete every download.
		{name: "output path is the completed path itself", query: "?deleteFiles=true", atRoot: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newEnv(t, envOpts{notRunning: true})
			if err := os.MkdirAll(env.paths.Completed, 0o755); err != nil {
				t.Fatalf("mkdir completed: %v", err)
			}
			// A neighbour that must survive in every case.
			neighbour := mkTree(t, filepath.Join(env.paths.Completed, "Neighbour"))

			spec := histSpec{name: "Release.One", category: "Movies"}
			var folder string
			switch {
			case tt.failed:
				spec.status = store.StateFailed
				// Dir is name + ".dir" (seedHistory).
				folder = filepath.Join(env.paths.Incomplete, spec.name+".dir")
			case tt.outside:
				folder = filepath.Join(t.TempDir(), "elsewhere", "Release.One")
				spec.output = folder
			case tt.atRoot:
				folder = env.paths.Completed
				spec.output = folder
			default:
				folder = filepath.Join(env.paths.Completed, "Movies", "Release.One")
				spec.output = folder
			}
			if !tt.missing && !tt.atRoot {
				mkTree(t, folder)
			}
			j := env.seedHistory(t, spec)

			env.send(t, http.MethodDelete, "/api/history/"+j.ID+tt.query, nil).wantNoContent(t)

			if n := len(env.history(t, "").Items); n != 0 {
				t.Errorf("history has %d items after the delete, want 0", n)
			}
			if tt.wantRemoved {
				wantGone(t, folder)
			} else {
				wantExists(t, folder)
				if !tt.atRoot {
					wantExists(t, filepath.Join(folder, "movie.mkv"))
				}
			}
			wantExists(t, neighbour)
			wantExists(t, filepath.Dir(env.paths.Completed))
		})
	}
}

// The failed job's folder is incomplete/<Dir>; the completed output of
// another job in the same category is not touched.
func TestDeleteHistoryFilesOnlyTouchesTheJobsFolder(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	outA := mkTree(t, filepath.Join(env.paths.Completed, "Movies", "A"))
	outB := mkTree(t, filepath.Join(env.paths.Completed, "Movies", "B"))
	a := env.seedHistory(t, histSpec{name: "A", category: "Movies", output: outA})
	env.seedHistory(t, histSpec{name: "B", category: "Movies", output: outB})

	env.send(t, http.MethodDelete, "/api/history/"+a.ID+"?deleteFiles=true", nil).wantNoContent(t)

	wantGone(t, outA)
	wantExists(t, outB)
	wantExists(t, filepath.Join(env.paths.Completed, "Movies"))
}

// historyCategoryRoutes are the routes of this file and categories_test.go,
// each with a made-up id and a valid-looking body.
var historyCategoryRoutes = []struct {
	method string
	path   string
	body   string
}{
	{http.MethodGet, "/api/history", ""},
	{http.MethodGet, "/api/history?status=failed", ""},
	{http.MethodDelete, "/api/history/some-id", ""},
	{http.MethodDelete, "/api/history/some-id?deleteFiles=true", ""},
	{http.MethodGet, "/api/categories", ""},
	{http.MethodPost, "/api/categories", `{"name":"X","folder":"","indexerCategories":[],"postProcess":true}`},
	{http.MethodPut, "/api/categories/some-id", `{"name":"X","folder":"","indexerCategories":[],"postProcess":true}`},
	{http.MethodDelete, "/api/categories/some-id", ""},
}

// docs/api.md "Conventions": every route except /api/health needs the key.
func TestHistoryAndCategoryRoutesRequireAPIKey(t *testing.T) {
	keys := []struct {
		name string
		key  string
	}{
		{name: "no key", key: ""},
		{name: "wrong key", key: "test.key.api.0002"},
	}
	env := newEnv(t, envOpts{notRunning: true})
	for _, rt := range historyCategoryRoutes {
		for _, k := range keys {
			t.Run(rt.method+" "+rt.path+" "+k.name, func(t *testing.T) {
				hdr := map[string]string{"X-Api-Key": k.key}
				var res response
				if rt.body != "" {
					hdr["Content-Type"] = "application/json"
					res = env.do(t, rt.method, rt.path, strings.NewReader(rt.body), hdr)
				} else {
					res = env.do(t, rt.method, rt.path, nil, hdr)
				}
				res.wantError(t, http.StatusUnauthorized)
			})
		}
	}
}

// With the valid key every route above exists: neither 405 (method not
// registered) nor the router's unknown-route text (path not registered). A
// handler may answer 404, but then with its own message, not the generic
// fallback of an unmapped store.ErrNotFound.
func TestHistoryAndCategoryRoutesAreRegistered(t *testing.T) {
	for _, rt := range historyCategoryRoutes {
		t.Run(rt.method+" "+rt.path, func(t *testing.T) {
			env := newEnv(t, envOpts{notRunning: true})
			var res response
			if rt.body != "" {
				res = env.do(t, rt.method, rt.path, strings.NewReader(rt.body), map[string]string{"Content-Type": "application/json"})
			} else {
				res = env.do(t, rt.method, rt.path, nil, nil)
			}
			if res.Status == http.StatusMethodNotAllowed {
				t.Fatalf("status = 405, the method is not registered; body: %s", res.Body)
			}
			if res.Status == http.StatusUnauthorized {
				t.Fatalf("status = 401 with the valid API key; body: %s", res.Body)
			}
			if len(res.Body) == 0 {
				return
			}
			var obj map[string]any
			if err := json.Unmarshal(res.Body, &obj); err != nil {
				return
			}
			msg, _ := obj["error"].(string)
			switch {
			case strings.EqualFold(msg, "not found"),
				msg == "There is no such API route.",
				msg == "This no longer exists. Reload and try again.":
				t.Errorf("status %d with the generic message %q: the route is missing or its handler does not name what is missing", res.Status, msg)
			}
		})
	}
}

// blockRemoval makes removing children of parent fail by dropping its write
// permission, and restores it when the test ends. It skips the test when the
// permission does not stop us (root, or a file system without modes).
func blockRemoval(t *testing.T, parent string) (unblock func()) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("running as root: directory permissions do not stop the removal")
	}
	probe := filepath.Join(parent, ".probe")
	if err := os.MkdirAll(probe, 0o755); err != nil {
		t.Fatalf("mkdir probe: %v", err)
	}
	unblock = func() {
		if err := os.Chmod(parent, 0o755); err != nil {
			t.Errorf("restore permissions of %s: %v", parent, err)
		}
	}
	if err := os.Chmod(parent, 0o500); err != nil {
		t.Fatalf("chmod %s: %v", parent, err)
	}
	t.Cleanup(unblock)
	if err := os.Remove(probe); err == nil {
		t.Skip("removing from a read-only directory succeeds on this file system")
	}
	return unblock
}

// The files go first: when they cannot be removed the answer is 500 and the
// history entry stays, so the user can retry; the retry removes both.
func TestDeleteHistoryFilesFirst(t *testing.T) {
	tests := []struct {
		name   string
		failed bool
		// parent returns the directory whose write permission is dropped.
		parent func(env *testEnv) string
		// folder returns the job's folder.
		folder func(env *testEnv) string
	}{
		{
			// OutputPath two levels deep: completed/<category folder>/<release>.
			name:   "completed job",
			parent: func(env *testEnv) string { return filepath.Join(env.paths.Completed, "Movies") },
			folder: func(env *testEnv) string { return filepath.Join(env.paths.Completed, "Movies", "Release.One") },
		},
		{
			// Dir is name + ".dir" (seedHistory).
			name:   "failed job",
			failed: true,
			parent: func(env *testEnv) string { return env.paths.Incomplete },
			folder: func(env *testEnv) string { return filepath.Join(env.paths.Incomplete, "Release.One.dir") },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newEnv(t, envOpts{notRunning: true})
			folder := mkTree(t, tt.folder(env))
			spec := histSpec{name: "Release.One", category: "Movies"}
			if tt.failed {
				spec.status = store.StateFailed
			} else {
				spec.output = folder
			}
			j := env.seedHistory(t, spec)
			other := env.seedHistory(t, histSpec{name: "Other", category: "Movies", at: histBase.Add(time.Minute)})
			unblock := blockRemoval(t, tt.parent(env))

			res := env.send(t, http.MethodDelete, "/api/history/"+j.ID+"?deleteFiles=true", nil)
			res.wantError(t, http.StatusInternalServerError)
			if got := env.history(t, "").ids(); !slices.Equal(got, []string{other.ID, j.ID}) {
				t.Fatalf("history ids after the failed delete = %v, want %v: the entry must stay so the call can be retried",
					got, []string{other.ID, j.ID})
			}
			if tt.failed {
				if n := env.history(t, "").FailedCount; n != 1 {
					t.Errorf("failedCount after the failed delete = %d, want 1", n)
				}
			}
			wantExists(t, folder)

			// After the cause is fixed the same call succeeds.
			unblock()
			env.send(t, http.MethodDelete, "/api/history/"+j.ID+"?deleteFiles=true", nil).wantNoContent(t)
			if got := env.history(t, "").ids(); !slices.Equal(got, []string{other.ID}) {
				t.Errorf("history ids after the retry = %v, want %v", got, []string{other.ID})
			}
			wantGone(t, folder)
			wantExists(t, filepath.Dir(folder))
		})
	}
}

// warnLines returns the log lines at level WARN that mention a history
// delete and the job.
func warnLines(logs *syncBuffer, jobID string) []string {
	var out []string
	for _, line := range strings.Split(logs.String(), "\n") {
		if !strings.Contains(line, "level=WARN") || !strings.Contains(line, "history delete") {
			continue
		}
		if strings.Contains(line, "job="+jobID) || strings.Contains(line, `job="`+jobID+`"`) {
			out = append(out, line)
		}
	}
	return out
}

// anyWarn returns every log line at level WARN.
func anyWarn(logs *syncBuffer) []string {
	var out []string
	for _, line := range strings.Split(logs.String(), "\n") {
		if strings.Contains(line, "level=WARN") {
			out = append(out, line)
		}
	}
	return out
}

// deleteFiles=true that has nothing it may delete still answers 204 and
// removes the entry, but logs a warning with the job id; the directories that
// must not be touched survive.
func TestDeleteHistoryFilesNothingToDeleteWarns(t *testing.T) {
	tests := []struct {
		name string
		// setup seeds the job and returns it with the paths that must survive.
		setup func(t *testing.T, env *testEnv) (j store.Job, survive []string)
	}{
		{
			name: "completed, output path outside the completed folder",
			setup: func(t *testing.T, env *testEnv) (store.Job, []string) {
				out := mkTree(t, filepath.Join(t.TempDir(), "elsewhere", "Release.One"))
				return env.seedHistory(t, histSpec{name: "Release.One", output: out}), []string{out, filepath.Join(out, "movie.mkv")}
			},
		},
		{
			// Deleting the completed folder itself would delete every download.
			name: "completed, output path is the completed folder itself",
			setup: func(t *testing.T, env *testEnv) (store.Job, []string) {
				mkTree(t, filepath.Join(env.paths.Completed, "Neighbour"))
				return env.seedHistory(t, histSpec{name: "Release.One", output: env.paths.Completed}),
					[]string{env.paths.Completed, filepath.Join(env.paths.Completed, "Neighbour", "movie.mkv")}
			},
		},
		{
			name: "completed, empty output path",
			setup: func(t *testing.T, env *testEnv) (store.Job, []string) {
				mkTree(t, filepath.Join(env.paths.Completed, "Neighbour"))
				return env.seedHistory(t, histSpec{name: "Release.One"}),
					[]string{env.paths.Completed, filepath.Join(env.paths.Completed, "Neighbour", "movie.mkv")}
			},
		},
		{
			name: "failed, Dir climbs out of the incomplete folder",
			setup: func(t *testing.T, env *testEnv) (store.Job, []string) {
				// incomplete/../x is <root>/x.
				out := mkTree(t, filepath.Join(env.root, "x"))
				if err := os.MkdirAll(env.paths.Incomplete, 0o755); err != nil {
					t.Fatalf("mkdir incomplete: %v", err)
				}
				return env.seedHistory(t, histSpec{name: "Release.One", status: store.StateFailed, dir: "../x"}),
					[]string{out, filepath.Join(out, "movie.mkv"), env.paths.Incomplete}
			},
		},
		{
			// "." passes filepath.IsLocal but the job folder would be the
			// incomplete folder itself, which holds every queued job.
			name: "failed, Dir is the incomplete folder itself (.)",
			setup: func(t *testing.T, env *testEnv) (store.Job, []string) {
				other := mkTree(t, filepath.Join(env.paths.Incomplete, "Other"))
				return env.seedHistory(t, histSpec{name: "Release.One", status: store.StateFailed, dir: "."}),
					[]string{env.paths.Incomplete, other, filepath.Join(other, "movie.mkv"), filepath.Join(other, "sub", "extra.nfo")}
			},
		},
		{
			// "a/.." is local too but cleans to the incomplete folder.
			name: "failed, Dir cleans to the incomplete folder (a/..)",
			setup: func(t *testing.T, env *testEnv) (store.Job, []string) {
				other := mkTree(t, filepath.Join(env.paths.Incomplete, "Other"))
				return env.seedHistory(t, histSpec{name: "Release.One", status: store.StateFailed, dir: "a/.."}),
					[]string{env.paths.Incomplete, other, filepath.Join(other, "movie.mkv"), filepath.Join(other, "sub", "extra.nfo")}
			},
		},
		{
			// "a/../Other" is local and cleans to incomplete/Other, a sibling
			// job folder. A job Dir must be a single path element.
			name: "failed, Dir cleans to a sibling folder (a/../Other)",
			setup: func(t *testing.T, env *testEnv) (store.Job, []string) {
				other := mkTree(t, filepath.Join(env.paths.Incomplete, "Other"))
				return env.seedHistory(t, histSpec{name: "Release.One", status: store.StateFailed, dir: "a/../Other"}),
					[]string{env.paths.Incomplete, other, filepath.Join(other, "movie.mkv"), filepath.Join(other, "sub", "extra.nfo")}
			},
		},
		{
			// incomplete/link points outside the incomplete folder; link/x
			// is local by name but resolves into the outside tree.
			name: "failed, Dir goes through a symlink out of the incomplete folder (link/x)",
			setup: func(t *testing.T, env *testEnv) (store.Job, []string) {
				outside := t.TempDir()
				x := mkTree(t, filepath.Join(outside, "x"))
				if err := os.MkdirAll(env.paths.Incomplete, 0o755); err != nil {
					t.Fatalf("mkdir incomplete: %v", err)
				}
				link := filepath.Join(env.paths.Incomplete, "link")
				if err := os.Symlink(outside, link); err != nil {
					t.Skipf("symlinks not supported: %v", err)
				}
				return env.seedHistory(t, histSpec{name: "Release.One", status: store.StateFailed, dir: "link/x"}),
					[]string{link, outside, x, filepath.Join(x, "movie.mkv"), filepath.Join(x, "sub", "extra.nfo")}
			},
		},
		{
			name: "failed, Dir is an absolute path",
			setup: func(t *testing.T, env *testEnv) (store.Job, []string) {
				out := mkTree(t, filepath.Join(t.TempDir(), "abs"))
				return env.seedHistory(t, histSpec{name: "Release.One", status: store.StateFailed, dir: out}),
					[]string{out, filepath.Join(out, "movie.mkv")}
			},
		},
		{
			// An empty Dir would make the job folder the incomplete folder.
			name: "failed, empty Dir",
			setup: func(t *testing.T, env *testEnv) (store.Job, []string) {
				mkTree(t, filepath.Join(env.paths.Incomplete, "Other.dir"))
				return env.seedHistory(t, histSpec{name: "Release.One", status: store.StateFailed, noDir: true}),
					[]string{env.paths.Incomplete, filepath.Join(env.paths.Incomplete, "Other.dir", "movie.mkv")}
			},
		},
		{
			name: "completed, paths not configured",
			setup: func(t *testing.T, env *testEnv) (store.Job, []string) {
				out := mkTree(t, filepath.Join(env.paths.Completed, "Movies", "Release.One"))
				if err := env.st.SetPaths(t.Context(), store.Paths{}); err != nil {
					t.Fatalf("store.SetPaths: %v", err)
				}
				return env.seedHistory(t, histSpec{name: "Release.One", output: out}), []string{out, filepath.Join(out, "movie.mkv")}
			},
		},
		{
			name: "failed, paths not configured",
			setup: func(t *testing.T, env *testEnv) (store.Job, []string) {
				out := mkTree(t, filepath.Join(env.paths.Incomplete, "Release.One.dir"))
				if err := env.st.SetPaths(t.Context(), store.Paths{}); err != nil {
					t.Fatalf("store.SetPaths: %v", err)
				}
				return env.seedHistory(t, histSpec{name: "Release.One", status: store.StateFailed}),
					[]string{out, filepath.Join(out, "movie.mkv")}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newEnv(t, envOpts{notRunning: true})
			j, survive := tt.setup(t, env)

			env.send(t, http.MethodDelete, "/api/history/"+j.ID+"?deleteFiles=true", nil).wantNoContent(t)

			if n := len(env.history(t, "").Items); n != 0 {
				t.Errorf("history has %d items after the delete, want 0", n)
			}
			for _, p := range survive {
				wantExists(t, p)
			}
			if got := warnLines(env.logs, j.ID); len(got) == 0 {
				t.Errorf("no WARN line with msg containing %q and job=%s; log:\n%s", "history delete", j.ID, env.logs.String())
			}
		})
	}

	// A delete that removes the files is not worth a warning.
	t.Run("successful delete does not warn", func(t *testing.T) {
		for _, failed := range []bool{false, true} {
			env := newEnv(t, envOpts{notRunning: true})
			spec := histSpec{name: "Release.One"}
			var folder string
			if failed {
				spec.status = store.StateFailed
				folder = mkTree(t, filepath.Join(env.paths.Incomplete, "Release.One.dir"))
			} else {
				folder = mkTree(t, filepath.Join(env.paths.Completed, "Movies", "Release.One"))
				spec.output = folder
			}
			j := env.seedHistory(t, spec)

			env.send(t, http.MethodDelete, "/api/history/"+j.ID+"?deleteFiles=true", nil).wantNoContent(t)

			wantGone(t, folder)
			if got := anyWarn(env.logs); len(got) != 0 {
				t.Errorf("failed=%v: a successful delete logged warnings: %v", failed, got)
			}
		}
	})
}
