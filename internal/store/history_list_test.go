package store_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"downstream/internal/store"
)

// seedJob is one row of the history dataset the filter tests use.
type seedJob struct {
	name     string
	category string
	status   store.JobState
	hours    int // finished_at = baseTime + hours
}

// seedHistory creates the categories Movies and TV and finishes the given
// jobs. It returns the created jobs by name.
func seedHistory(t *testing.T, st *store.Store, jobs []seedJob) map[string]store.Job {
	t.Helper()
	mustCategory(t, st, store.CategoryInput{Name: "Movies", Folder: "films", PostProcess: true})
	mustCategory(t, st, store.CategoryInput{Name: "TV", Folder: "tv", PostProcess: true})
	out := map[string]store.Job{}
	for _, s := range jobs {
		out[s.name] = createFinished(t, st, finishSpec{
			name: s.name, category: s.category, status: s.status,
			at: baseTime.Add(time.Duration(s.hours) * time.Hour),
		})
	}
	return out
}

// filterDataset has five finished jobs, oldest first.
var filterDataset = []seedJob{
	{"The.Movie.2024.1080p", "Movies", store.StateCompleted, 1},
	{"Show.S01E01.720p", "TV", store.StateCompleted, 2},
	{"Show.S01E02.720p", "TV", store.StateFailed, 3},
	{"Another.MOVIE.Failed", "Movies", store.StateFailed, 4},
	{"Plain", "", store.StateFailed, 5},
}

// postproc.go: "ListHistory returns a page of the history ... newest first."
func TestListHistoryNewestFirst(t *testing.T) {
	st := openTestStore(t)

	// Finished in an order that differs from the order of finished_at.
	for _, s := range []struct {
		name  string
		hours int
	}{{"c", 3}, {"a", 1}, {"d", 4}, {"b", 2}} {
		createFinished(t, st, finishSpec{name: s.name, at: baseTime.Add(time.Duration(s.hours) * time.Hour)})
	}
	p := mustListHistory(t, st, store.HistoryFilter{})
	if got, want := entryNames(p.Items), []string{"d", "c", "b", "a"}; !slices.Equal(got, want) {
		t.Errorf("order = %v, want %v", got, want)
	}
	if p.NextCursor != "" {
		t.Errorf("NextCursor = %q on the only page, want empty", p.NextCursor)
	}
}

func TestListHistorySubSecondOrder(t *testing.T) {
	st := openTestStore(t)
	for i, name := range []string{"first", "second", "third"} {
		createFinished(t, st, finishSpec{name: name, at: baseTime.Add(time.Duration(i) * 250 * time.Millisecond)})
	}
	p := mustListHistory(t, st, store.HistoryFilter{Limit: 2})
	if got, want := entryNames(p.Items), []string{"third", "second"}; !slices.Equal(got, want) {
		t.Errorf("order = %v, want %v", got, want)
	}
	p = mustListHistory(t, st, store.HistoryFilter{Limit: 2, Cursor: p.NextCursor})
	if got, want := entryNames(p.Items), []string{"first"}; !slices.Equal(got, want) {
		t.Errorf("second page = %v, want %v", got, want)
	}
}

func TestListHistoryEmpty(t *testing.T) {
	st := openTestStore(t)
	p := mustListHistory(t, st, store.HistoryFilter{})
	if len(p.Items) != 0 || p.NextCursor != "" || p.FailedCount != 0 {
		t.Errorf("ListHistory on an empty history = %+v, want nothing", p)
	}
	// Queued jobs are not history.
	createJob(t, st, "still queued")
	p = mustListHistory(t, st, store.HistoryFilter{})
	if len(p.Items) != 0 {
		t.Errorf("ListHistory lists a queued job: %+v", p.Items)
	}
}

func TestListHistoryItemFields(t *testing.T) {
	st := openTestStore(t)
	mustCategory(t, st, store.CategoryInput{Name: "Movies", PostProcess: true})
	zone := time.FixedZone("CEST", 2*3600)
	doneAt := time.Date(2025, 3, 1, 15, 30, 0, 0, zone)
	failAt := doneAt.Add(time.Hour)

	done := createFinished(t, st, finishSpec{name: "done", category: "Movies", at: doneAt, mutate: func(h *store.HistoryEntry) {
		h.OutputPath = "/data/complete/Movies/done"
	}})
	failed := createFinished(t, st, finishSpec{name: "failed", status: store.StateFailed, at: failAt, mutate: func(h *store.HistoryEntry) {
		h.FailureReason = "Repair failed."
		h.FailedStage = store.StateRepairing
	}})

	p := mustListHistory(t, st, store.HistoryFilter{})
	if len(p.Items) != 2 {
		t.Fatalf("got %d items, want 2", len(p.Items))
	}
	wantFailed := store.HistoryEntry{
		JobID: failed.ID, Name: "failed", Category: "Default", Status: store.StateFailed,
		SizeBytes: failed.SizeBytes, FinishedAt: failAt, Duration: 95 * time.Second,
		FailureReason: "Repair failed.", FailedStage: store.StateRepairing,
	}
	wantDone := store.HistoryEntry{
		JobID: done.ID, Name: "done", Category: "Movies", Status: store.StateCompleted,
		SizeBytes: done.SizeBytes, FinishedAt: doneAt, Duration: 95 * time.Second,
		OutputPath: "/data/complete/Movies/done",
	}
	for i, want := range []store.HistoryEntry{wantFailed, wantDone} {
		got := p.Items[i]
		if !got.FinishedAt.Equal(want.FinishedAt) {
			t.Errorf("item %d FinishedAt = %v, want %v", i, got.FinishedAt, want.FinishedAt)
		}
		got.FinishedAt, want.FinishedAt = time.Time{}, time.Time{}
		// FailureOutput is only promised by HistoryEntry, not by the list.
		got.FailureOutput = ""
		if got != want {
			t.Errorf("item %d = %+v, want %+v", i, got, want)
		}
	}
}

// postproc.go: HistoryFilter: Status, Category (case-insensitive), Text
// (case-insensitive substring of the job name); FailedCount "counts the
// failed entries matching Category and Text, ignoring Status".
func TestListHistoryFilters(t *testing.T) {
	st := openTestStore(t)
	seedHistory(t, st, filterDataset)

	tests := []struct {
		name        string
		filter      store.HistoryFilter
		want        []string // newest first
		failedCount int
	}{
		{"no filter", store.HistoryFilter{},
			[]string{"Plain", "Another.MOVIE.Failed", "Show.S01E02.720p", "Show.S01E01.720p", "The.Movie.2024.1080p"}, 3},
		{"status failed", store.HistoryFilter{Status: store.StateFailed},
			[]string{"Plain", "Another.MOVIE.Failed", "Show.S01E02.720p"}, 3},
		// FailedCount ignores Status: it stays 3 while only completed entries are listed.
		{"status completed", store.HistoryFilter{Status: store.StateCompleted},
			[]string{"Show.S01E01.720p", "The.Movie.2024.1080p"}, 3},
		{"category exact", store.HistoryFilter{Category: "Movies"},
			[]string{"Another.MOVIE.Failed", "The.Movie.2024.1080p"}, 1},
		{"category lower case", store.HistoryFilter{Category: "movies"},
			[]string{"Another.MOVIE.Failed", "The.Movie.2024.1080p"}, 1},
		{"category upper case", store.HistoryFilter{Category: "TV"},
			[]string{"Show.S01E02.720p", "Show.S01E01.720p"}, 1},
		{"category Default", store.HistoryFilter{Category: "default"}, []string{"Plain"}, 1},
		{"unknown category", store.HistoryFilter{Category: "Nope"}, nil, 0},
		{"text lower case", store.HistoryFilter{Text: "movie"},
			[]string{"Another.MOVIE.Failed", "The.Movie.2024.1080p"}, 1},
		{"text upper case", store.HistoryFilter{Text: "SHOW"},
			[]string{"Show.S01E02.720p", "Show.S01E01.720p"}, 1},
		{"text in the middle of a name", store.HistoryFilter{Text: "s01e0"},
			[]string{"Show.S01E02.720p", "Show.S01E01.720p"}, 1},
		{"text is the whole name", store.HistoryFilter{Text: "plain"}, []string{"Plain"}, 1},
		{"text without match", store.HistoryFilter{Text: "zzz"}, nil, 0},
		// Text matches the job name only, not the category name.
		{"text does not match the category", store.HistoryFilter{Text: "tv"}, nil, 0},
		{"status and category", store.HistoryFilter{Status: store.StateFailed, Category: "Movies"},
			[]string{"Another.MOVIE.Failed"}, 1},
		{"status and text", store.HistoryFilter{Status: store.StateFailed, Text: "show"},
			[]string{"Show.S01E02.720p"}, 1},
		{"category and text", store.HistoryFilter{Category: "movies", Text: "another"},
			[]string{"Another.MOVIE.Failed"}, 1},
		{"all three, completed only", store.HistoryFilter{Status: store.StateCompleted, Category: "tv", Text: "e01"},
			[]string{"Show.S01E01.720p"}, 0},
		{"all three without match", store.HistoryFilter{Status: store.StateCompleted, Category: "Movies", Text: "show"}, nil, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := mustListHistory(t, st, tt.filter)
			if got := entryNames(p.Items); !slices.Equal(got, tt.want) {
				t.Errorf("items = %v, want %v", got, tt.want)
			}
			if p.FailedCount != tt.failedCount {
				t.Errorf("FailedCount = %d, want %d", p.FailedCount, tt.failedCount)
			}
			if p.NextCursor != "" {
				t.Errorf("NextCursor = %q, want empty (one page)", p.NextCursor)
			}
		})
	}
}

// postproc.go: "Text matches the job name, case-insensitively, as a
// substring": % and _ are ordinary characters, not wildcards.
func TestListHistoryTextIsLiteral(t *testing.T) {
	st := openTestStore(t)
	for i, name := range []string{"100%.Pure", "a_b", "plain", "back\\slash", "it's"} {
		createFinished(t, st, finishSpec{name: name, at: baseTime.Add(time.Duration(i) * time.Hour)})
	}
	tests := []struct {
		text string
		want []string
	}{
		{"%", []string{"100%.Pure"}},
		{"0%.", []string{"100%.Pure"}},
		{"_", []string{"a_b"}},
		{"a_b", []string{"a_b"}},
		{"\\", []string{"back\\slash"}},
		{"'", []string{"it's"}},
		{"%'; DROP TABLE history;--", nil},
	}
	for _, tt := range tests {
		t.Run(tt.text, func(t *testing.T) {
			p := mustListHistory(t, st, store.HistoryFilter{Text: tt.text})
			if got := entryNames(p.Items); !slices.Equal(got, tt.want) {
				t.Errorf("Text %q: items = %v, want %v", tt.text, got, tt.want)
			}
		})
	}
}

// docs/api.md "History": failedCount "drives the Failed (n) filter"; it is a
// total over all matching entries, not over the current page.
func TestListHistoryFailedCountIsNotPerPage(t *testing.T) {
	st := openTestStore(t)
	seedHistory(t, st, filterDataset)

	first := mustListHistory(t, st, store.HistoryFilter{Limit: 2})
	if first.FailedCount != 3 {
		t.Errorf("FailedCount on page 1 = %d, want 3", first.FailedCount)
	}
	second := mustListHistory(t, st, store.HistoryFilter{Limit: 2, Cursor: first.NextCursor})
	if second.FailedCount != 3 {
		t.Errorf("FailedCount on page 2 = %d, want 3", second.FailedCount)
	}
	last := mustListHistory(t, st, store.HistoryFilter{Limit: 2, Cursor: second.NextCursor, Status: store.StateCompleted})
	if last.FailedCount != 3 {
		t.Errorf("FailedCount on a completed-only page = %d, want 3", last.FailedCount)
	}
}

// postproc.go: "Limit is the page size: 0 means DefaultHistoryLimit; it is
// capped at MaxHistoryLimit."
func TestListHistoryLimit(t *testing.T) {
	if store.DefaultHistoryLimit != 50 || store.MaxHistoryLimit != 200 {
		t.Fatalf("limits = %d, %d; want 50, 200", store.DefaultHistoryLimit, store.MaxHistoryLimit)
	}
	st := openTestStore(t)
	const total = 205
	for i := range total {
		createFinished(t, st, finishSpec{name: fmt.Sprintf("n%03d", i), at: baseTime.Add(time.Duration(i) * time.Second)})
	}

	tests := []struct {
		name  string
		limit int
		want  int
	}{
		{"zero means the default", 0, 50},
		{"one", 1, 1},
		{"below the default", 7, 7},
		{"the default itself", 50, 50},
		{"between default and cap", 120, 120},
		{"the cap", 200, 200},
		{"above the cap", 201, 200},
		{"far above the cap", 100000, 200},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := mustListHistory(t, st, store.HistoryFilter{Limit: tt.limit})
			if len(p.Items) != tt.want {
				t.Errorf("got %d items, want %d", len(p.Items), tt.want)
			}
			if p.NextCursor == "" {
				t.Errorf("NextCursor is empty, want a cursor (%d more entries)", total-tt.want)
			}
			// The newest entries come first.
			if len(p.Items) > 0 && p.Items[0].Name != fmt.Sprintf("n%03d", total-1) {
				t.Errorf("first item = %q, want n%03d", p.Items[0].Name, total-1)
			}
		})
	}

	t.Run("pages of the default size cover everything", func(t *testing.T) {
		var sizes []int
		f := store.HistoryFilter{}
		for range 10 {
			p := mustListHistory(t, st, f)
			sizes = append(sizes, len(p.Items))
			if p.NextCursor == "" {
				break
			}
			f.Cursor = p.NextCursor
		}
		if want := []int{50, 50, 50, 50, 5}; !slices.Equal(sizes, want) {
			t.Errorf("page sizes = %v, want %v", sizes, want)
		}
	})
}

// postproc.go: "NextCursor is "" on the last page."
func TestListHistoryLastPageHasNoCursor(t *testing.T) {
	st := openTestStore(t)
	for i := range 3 {
		createFinished(t, st, finishSpec{name: fmt.Sprintf("e%d", i), at: baseTime.Add(time.Duration(i) * time.Hour)})
	}

	// The page that holds exactly the remaining entries is the last page.
	if p := mustListHistory(t, st, store.HistoryFilter{Limit: 3}); len(p.Items) != 3 || p.NextCursor != "" {
		t.Errorf("Limit 3 of 3: %d items, cursor %q; want 3 items and no cursor", len(p.Items), p.NextCursor)
	}
	if p := mustListHistory(t, st, store.HistoryFilter{Limit: 10}); len(p.Items) != 3 || p.NextCursor != "" {
		t.Errorf("Limit 10 of 3: %d items, cursor %q; want 3 items and no cursor", len(p.Items), p.NextCursor)
	}

	first := mustListHistory(t, st, store.HistoryFilter{Limit: 2})
	if len(first.Items) != 2 || first.NextCursor == "" {
		t.Fatalf("Limit 2 of 3: %d items, cursor %q; want 2 items and a cursor", len(first.Items), first.NextCursor)
	}
	second := mustListHistory(t, st, store.HistoryFilter{Limit: 2, Cursor: first.NextCursor})
	if got := entryNames(second.Items); !slices.Equal(got, []string{"e0"}) || second.NextCursor != "" {
		t.Errorf("second page = %v, cursor %q; want [e0] and no cursor", got, second.NextCursor)
	}
}

func TestListHistoryPagingWalksEveryEntryOnce(t *testing.T) {
	st := openTestStore(t)
	const total = 11
	var want []string
	for i := range total {
		name := fmt.Sprintf("n%02d", i)
		createFinished(t, st, finishSpec{name: name, at: baseTime.Add(time.Duration(i) * time.Minute)})
		want = append([]string{name}, want...)
	}
	for _, limit := range []int{1, 2, 3, 5, 10, 11, 12} {
		t.Run(fmt.Sprintf("limit %d", limit), func(t *testing.T) {
			got := entryNames(walkHistory(t, st, store.HistoryFilter{Limit: limit}))
			if !slices.Equal(got, want) {
				t.Errorf("walk = %v, want %v", got, want)
			}
		})
	}
}

func TestListHistoryPagingWithFilter(t *testing.T) {
	st := openTestStore(t)
	seedHistory(t, st, filterDataset)

	got := entryNames(walkHistory(t, st, store.HistoryFilter{Status: store.StateFailed, Limit: 1}))
	want := []string{"Plain", "Another.MOVIE.Failed", "Show.S01E02.720p"}
	if !slices.Equal(got, want) {
		t.Errorf("failed entries by page of 1 = %v, want %v", got, want)
	}
	got = entryNames(walkHistory(t, st, store.HistoryFilter{Category: "movies", Limit: 1}))
	want = []string{"Another.MOVIE.Failed", "The.Movie.2024.1080p"}
	if !slices.Equal(got, want) {
		t.Errorf("category Movies by page of 1 = %v, want %v", got, want)
	}
	got = entryNames(walkHistory(t, st, store.HistoryFilter{Text: "SHOW", Limit: 1}))
	want = []string{"Show.S01E02.720p", "Show.S01E01.720p"}
	if !slices.Equal(got, want) {
		t.Errorf("text show by page of 1 = %v, want %v", got, want)
	}
}

// postproc.go: NextCursor "is opaque (finished_at and job id, keyset
// paging), so new entries do not shift later pages."
func TestListHistoryCursorIsStableWhenHistoryChanges(t *testing.T) {
	setup := func(t *testing.T) *store.Store {
		t.Helper()
		st := openTestStore(t)
		for i := 1; i <= 6; i++ {
			createFinished(t, st, finishSpec{name: fmt.Sprintf("n%d", i), at: baseTime.Add(time.Duration(i) * time.Hour)})
		}
		return st
	}

	t.Run("newer entries added between pages", func(t *testing.T) {
		st := setup(t)
		first := mustListHistory(t, st, store.HistoryFilter{Limit: 2})
		if got := entryNames(first.Items); !slices.Equal(got, []string{"n6", "n5"}) {
			t.Fatalf("first page = %v, want [n6 n5]", got)
		}
		// Two newer entries arrive. With offset paging they would push n6
		// and n5 onto page 2 again.
		createFinished(t, st, finishSpec{name: "new1", at: baseTime.Add(10 * time.Hour)})
		createFinished(t, st, finishSpec{name: "new2", at: baseTime.Add(11 * time.Hour)})

		var rest []string
		f := store.HistoryFilter{Limit: 2, Cursor: first.NextCursor}
		for range 10 {
			p := mustListHistory(t, st, f)
			rest = append(rest, entryNames(p.Items)...)
			if p.NextCursor == "" {
				break
			}
			f.Cursor = p.NextCursor
		}
		if want := []string{"n4", "n3", "n2", "n1"}; !slices.Equal(rest, want) {
			t.Errorf("remaining pages = %v, want %v", rest, want)
		}
	})

	t.Run("older entry added between pages shows up later", func(t *testing.T) {
		st := setup(t)
		first := mustListHistory(t, st, store.HistoryFilter{Limit: 4})
		createFinished(t, st, finishSpec{name: "ancient", at: baseTime})
		got := entryNames(walkHistoryFrom(t, st, store.HistoryFilter{Limit: 4}, first.NextCursor))
		if want := []string{"n2", "n1", "ancient"}; !slices.Equal(got, want) {
			t.Errorf("remaining pages = %v, want %v", got, want)
		}
	})

	t.Run("entry of an earlier page deleted between pages", func(t *testing.T) {
		st := setup(t)
		first := mustListHistory(t, st, store.HistoryFilter{Limit: 2})
		if _, _, err := st.DeleteHistory(t.Context(), first.Items[0].JobID); err != nil {
			t.Fatalf("DeleteHistory: %v", err)
		}
		got := entryNames(walkHistoryFrom(t, st, store.HistoryFilter{Limit: 2}, first.NextCursor))
		if want := []string{"n4", "n3", "n2", "n1"}; !slices.Equal(got, want) {
			t.Errorf("remaining pages = %v, want %v", got, want)
		}
	})

	t.Run("the entry the cursor points at is deleted", func(t *testing.T) {
		st := setup(t)
		first := mustListHistory(t, st, store.HistoryFilter{Limit: 2})
		if _, _, err := st.DeleteHistory(t.Context(), first.Items[1].JobID); err != nil {
			t.Fatalf("DeleteHistory: %v", err)
		}
		got := entryNames(walkHistoryFrom(t, st, store.HistoryFilter{Limit: 2}, first.NextCursor))
		if want := []string{"n4", "n3", "n2", "n1"}; !slices.Equal(got, want) {
			t.Errorf("remaining pages = %v, want %v", got, want)
		}
	})
}

// postproc.go: "keyset paging (finished_at and job id)": entries with the
// same finished_at are told apart by job id, none is skipped or repeated at
// a page boundary.
func TestListHistoryEqualFinishedAt(t *testing.T) {
	st := openTestStore(t)
	same := baseTime.Add(5 * time.Hour)
	createFinished(t, st, finishSpec{id: "id-old", name: "old", at: baseTime})
	for _, id := range []string{"id-c", "id-a", "id-e", "id-b", "id-d"} {
		createFinished(t, st, finishSpec{id: id, name: "same-" + id, at: same})
	}
	createFinished(t, st, finishSpec{id: "id-new", name: "new", at: baseTime.Add(9 * time.Hour)})

	// One request returns the reference order. The order within the equal
	// timestamps is the store's choice but must be the same on every page size.
	ref := entryIDs(mustListHistory(t, st, store.HistoryFilter{Limit: 100}).Items)
	if len(ref) != 7 {
		t.Fatalf("reference list has %d entries, want 7: %v", len(ref), ref)
	}
	if ref[0] != "id-new" || ref[6] != "id-old" {
		t.Errorf("reference order = %v, want id-new first and id-old last", ref)
	}
	middle := slices.Clone(ref[1:6])
	slices.Sort(middle)
	if want := []string{"id-a", "id-b", "id-c", "id-d", "id-e"}; !slices.Equal(middle, want) {
		t.Errorf("entries with equal finished_at = %v, want %v", middle, want)
	}

	for _, limit := range []int{1, 2, 3, 4, 5, 6} {
		t.Run(fmt.Sprintf("limit %d", limit), func(t *testing.T) {
			got := entryIDs(walkHistory(t, st, store.HistoryFilter{Limit: limit}))
			if !slices.Equal(got, ref) {
				t.Errorf("walk = %v, want %v", got, ref)
			}
		})
	}
}

func TestListHistoryEqualFinishedAtWithNewEntryBetweenPages(t *testing.T) {
	st := openTestStore(t)
	same := baseTime.Add(time.Hour)
	for _, id := range []string{"id-1", "id-2", "id-3", "id-4"} {
		createFinished(t, st, finishSpec{id: id, name: id, at: same})
	}
	first := mustListHistory(t, st, store.HistoryFilter{Limit: 2})
	createFinished(t, st, finishSpec{id: "id-new", name: "new", at: same.Add(time.Hour)})

	rest := entryIDs(walkHistoryFrom(t, st, store.HistoryFilter{Limit: 2}, first.NextCursor))
	all := append(entryIDs(first.Items), rest...)
	slices.Sort(all)
	if want := []string{"id-1", "id-2", "id-3", "id-4"}; !slices.Equal(all, want) {
		t.Errorf("entries served = %v, want each of %v exactly once", all, want)
	}
}

// postproc.go: "A malformed cursor: ErrBadCursor."
func TestListHistoryBadCursor(t *testing.T) {
	st := openTestStore(t)
	for i := range 3 {
		createFinished(t, st, finishSpec{name: fmt.Sprintf("e%d", i), at: baseTime.Add(time.Duration(i) * time.Hour)})
	}
	tests := []struct {
		name   string
		cursor string
	}{
		{"plain word", "garbage"},
		{"punctuation", "!!!"},
		{"not base64", "not base64 at all %%%"},
		{"whitespace", "   "},
		{"digits", "1234"},
		{"json", `{"finishedAt":"x","id":"y"}`},
		{"timestamp only", "2025-03-01T12:00:00Z"},
		{"very long", strings.Repeat("A", 10000)},
		{"control characters", "\x00\x01\x02"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := st.ListHistory(t.Context(), store.HistoryFilter{Cursor: tt.cursor})
			if !errors.Is(err, store.ErrBadCursor) {
				t.Errorf("ListHistory(cursor %q): error = %v, want ErrBadCursor", tt.cursor, err)
			}
		})
	}

	t.Run("bad cursor with a filter", func(t *testing.T) {
		_, err := st.ListHistory(t.Context(), store.HistoryFilter{Status: store.StateFailed, Cursor: "garbage", Limit: 5})
		if !errors.Is(err, store.ErrBadCursor) {
			t.Errorf("error = %v, want ErrBadCursor", err)
		}
	})
}

// postproc.go: "HistoryEntry returns the history entry of a finished job,
// with FailureOutput from the job."
func TestHistoryEntry(t *testing.T) {
	zone := time.FixedZone("CEST", 2*3600)
	at := time.Date(2025, 3, 1, 15, 30, 0, 0, zone)

	t.Run("completed", func(t *testing.T) {
		st := openTestStore(t)
		j := createFinished(t, st, finishSpec{name: "done", at: at, mutate: func(h *store.HistoryEntry) {
			h.OutputPath = "/data/complete/done"
		}})
		got, err := st.HistoryEntry(t.Context(), j.ID)
		if err != nil {
			t.Fatalf("HistoryEntry: %v", err)
		}
		want := store.HistoryEntry{
			JobID: j.ID, Name: "done", Category: "Default", Status: store.StateCompleted,
			SizeBytes: j.SizeBytes, FinishedAt: at, Duration: 95 * time.Second,
			OutputPath: "/data/complete/done",
		}
		if !got.FinishedAt.Equal(at) || got.FinishedAt.Location() != time.UTC {
			t.Errorf("FinishedAt = %v, want %v in UTC", got.FinishedAt, at.UTC())
		}
		got.FinishedAt, want.FinishedAt = time.Time{}, time.Time{}
		if got != want {
			t.Errorf("HistoryEntry = %+v, want %+v", got, want)
		}
	})

	t.Run("failed", func(t *testing.T) {
		st := openTestStore(t)
		j := createFinished(t, st, finishSpec{name: "broken", status: store.StateFailed, at: at, mutate: func(h *store.HistoryEntry) {
			h.FailureReason = "Repair failed."
			h.FailedStage = store.StateRepairing
			h.FailureOutput = "Repair is not possible.\nYou need 2 more recovery blocks."
		}})
		got, err := st.HistoryEntry(t.Context(), j.ID)
		if err != nil {
			t.Fatalf("HistoryEntry: %v", err)
		}
		want := store.HistoryEntry{
			JobID: j.ID, Name: "broken", Category: "Default", Status: store.StateFailed,
			SizeBytes: j.SizeBytes, FinishedAt: at, Duration: 95 * time.Second,
			FailureReason: "Repair failed.", FailedStage: store.StateRepairing,
			FailureOutput: "Repair is not possible.\nYou need 2 more recovery blocks.",
		}
		got.FinishedAt, want.FinishedAt = time.Time{}, time.Time{}
		if got != want {
			t.Errorf("HistoryEntry = %+v, want %+v", got, want)
		}
		// FailureOutput lives on the job.
		if job := mustJob(t, st, j.ID); job.FailureOutput != want.FailureOutput {
			t.Errorf("Job.FailureOutput = %q, want %q", job.FailureOutput, want.FailureOutput)
		}
	})

	t.Run("failure output comes from the job row", func(t *testing.T) {
		st, path := openTestStorePath(t)
		raw := openRaw(t, path)
		j := createFinished(t, st, finishSpec{name: "broken", status: store.StateFailed, at: at, mutate: func(h *store.HistoryEntry) {
			h.FailureOutput = ""
		}})
		rawExec(t, raw, "UPDATE jobs SET failure_output = ? WHERE id = ?", "from the jobs table", j.ID)
		got, err := st.HistoryEntry(t.Context(), j.ID)
		if err != nil {
			t.Fatalf("HistoryEntry: %v", err)
		}
		if got.FailureOutput != "from the jobs table" {
			t.Errorf("FailureOutput = %q, want the value of jobs.failure_output", got.FailureOutput)
		}
	})

	// docs/postproc.md: the raw tool output is capped to the last 64 KiB.
	t.Run("64 KiB failure output round trips", func(t *testing.T) {
		st := openTestStore(t)
		output := strings.Repeat("line with 'quotes' and \"double\"\r\n\x1b[0m\t;--", 3000)[:64*1024]
		j := createFinished(t, st, finishSpec{name: "big", status: store.StateFailed, at: at, mutate: func(h *store.HistoryEntry) {
			h.FailureOutput = output
		}})
		got, err := st.HistoryEntry(t.Context(), j.ID)
		if err != nil {
			t.Fatalf("HistoryEntry: %v", err)
		}
		if got.FailureOutput != output {
			t.Errorf("FailureOutput differs: got %d bytes, want %d", len(got.FailureOutput), len(output))
		}
	})

	t.Run("queued job has no history", func(t *testing.T) {
		st := openTestStore(t)
		j := createJob(t, st, "queued")
		if _, err := st.HistoryEntry(t.Context(), j.ID); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("HistoryEntry(queued): error = %v, want ErrNotFound", err)
		}
	})

	t.Run("unknown job", func(t *testing.T) {
		st := openTestStore(t)
		if _, err := st.HistoryEntry(t.Context(), "nope"); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("HistoryEntry(unknown): error = %v, want ErrNotFound", err)
		}
	})
}

// postproc.go: "DeleteHistory deletes a finished job with everything that
// belongs to it (history row, files, stages, log) and returns its entry".
func TestDeleteHistory(t *testing.T) {
	tests := []struct {
		name       string
		status     store.JobState
		outputPath string
	}{
		{"completed", store.StateCompleted, "/data/complete/Movies/done"},
		{"failed", store.StateFailed, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st, path := openTestStorePath(t)
			raw := openRaw(t, path)

			keep := createFinished(t, st, finishSpec{name: "keep", at: baseTime})
			j := createFinished(t, st, finishSpec{name: "victim", status: tt.status, at: baseTime.Add(time.Hour), mutate: func(h *store.HistoryEntry) {
				h.OutputPath = tt.outputPath
			}})
			queued := createJob(t, st, "queued")
			files := jobFiles(t, st, j.ID)
			if err := st.StartStage(t.Context(), j.ID, store.StateDownloading, baseTime); err != nil {
				t.Fatalf("StartStage: %v", err)
			}
			if err := st.AppendLog(t.Context(), j.ID, store.LogEntry{At: baseTime, Stage: store.StateDownloading, Level: "info", Message: "hello"}); err != nil {
				t.Fatalf("AppendLog: %v", err)
			}
			err := st.SaveProgress(t.Context(), store.Progress{Servers: []store.ServerUsage{{JobID: j.ID, ServerID: "srv", Articles: 3, Bytes: 100}}})
			if err != nil {
				t.Fatalf("SaveProgress: %v", err)
			}
			keepFiles := rawCount(t, raw, "SELECT COUNT(*) FROM job_files WHERE job_id = ?", keep.ID)
			before, err := st.HistoryEntry(t.Context(), j.ID)
			if err != nil {
				t.Fatalf("HistoryEntry: %v", err)
			}

			entry, job, err := st.DeleteHistory(t.Context(), j.ID)
			if err != nil {
				t.Fatalf("DeleteHistory: %v", err)
			}

			// The returned entry and job are what the caller needs to delete files.
			entry.FailureOutput, before.FailureOutput = "", ""
			if entry != before {
				t.Errorf("returned entry = %+v, want %+v", entry, before)
			}
			if entry.Status != tt.status || entry.OutputPath != tt.outputPath {
				t.Errorf("entry Status, OutputPath = %q, %q; want %q, %q", entry.Status, entry.OutputPath, tt.status, tt.outputPath)
			}
			if job.ID != j.ID || job.Name != "victim" || job.Dir != "victim.dir" || job.State != tt.status || job.OutputPath != tt.outputPath {
				t.Errorf("returned job = %+v, want the finished job with Dir victim.dir", job)
			}

			// Everything that belongs to it is gone.
			if _, err := st.Job(t.Context(), j.ID); !errors.Is(err, store.ErrNotFound) {
				t.Errorf("Job after DeleteHistory: error = %v, want ErrNotFound", err)
			}
			if _, err := st.HistoryEntry(t.Context(), j.ID); !errors.Is(err, store.ErrNotFound) {
				t.Errorf("HistoryEntry after DeleteHistory: error = %v, want ErrNotFound", err)
			}
			for _, table := range []string{"jobs", "history", "job_files", "job_stages", "job_log", "job_servers"} {
				col := "job_id"
				if table == "jobs" {
					col = "id"
				}
				if n := rawCount(t, raw, "SELECT COUNT(*) FROM "+table+" WHERE "+col+" = ?", j.ID); n != 0 {
					t.Errorf("%s still has %d rows of the job", table, n)
				}
			}
			for _, f := range files {
				if n := rawCount(t, raw, "SELECT COUNT(*) FROM segments_done WHERE file_id = ?", f.ID); n != 0 {
					t.Errorf("segments_done row of file %s remains", f.Name)
				}
			}
			if _, err := st.JobNZB(t.Context(), j.ID); !errors.Is(err, store.ErrNotFound) {
				t.Errorf("JobNZB after DeleteHistory: error = %v, want ErrNotFound", err)
			}

			// The rest is untouched.
			if n := rawCount(t, raw, "SELECT COUNT(*) FROM job_files WHERE job_id = ?", keep.ID); n != keepFiles {
				t.Errorf("job_files of another job: %d rows, want %d", n, keepFiles)
			}
			if _, err := st.HistoryEntry(t.Context(), keep.ID); err != nil {
				t.Errorf("HistoryEntry of another job: %v", err)
			}
			wantNames(t, st, "queued")
			if got := mustJob(t, st, queued.ID); got.Position != 0 {
				t.Errorf("queued job Position = %d, want 0", got.Position)
			}
			if got := entryNames(mustListHistory(t, st, store.HistoryFilter{}).Items); !slices.Equal(got, []string{"keep"}) {
				t.Errorf("history after DeleteHistory = %v, want [keep]", got)
			}

			// A second delete finds nothing.
			if _, _, err := st.DeleteHistory(t.Context(), j.ID); !errors.Is(err, store.ErrNotFound) {
				t.Errorf("second DeleteHistory: error = %v, want ErrNotFound", err)
			}
		})
	}
}

// A failed job keeps its NZB and bitmaps (docs/postproc.md); deleting it
// removes them as well.
func TestDeleteHistoryFailedJobWithKeptData(t *testing.T) {
	st, path := openTestStorePath(t)
	raw := openRaw(t, path)
	j := failedWithProgress(t, st, "failed-with-data", baseTime)
	files := jobFiles(t, st, j.ID)

	if _, _, err := st.DeleteHistory(t.Context(), j.ID); err != nil {
		t.Fatalf("DeleteHistory: %v", err)
	}
	for _, f := range files {
		if n := rawCount(t, raw, "SELECT COUNT(*) FROM segments_done WHERE file_id = ?", f.ID); n != 0 {
			t.Errorf("segments_done row of file %s remains", f.Name)
		}
	}
	if n := rawCount(t, raw, "SELECT COUNT(*) FROM jobs WHERE id = ?", j.ID); n != 0 {
		t.Errorf("jobs row remains")
	}
}

// postproc.go: "A job still in the queue: ErrConflict; unknown: ErrNotFound."
func TestDeleteHistoryErrors(t *testing.T) {
	t.Run("queued job", func(t *testing.T) {
		st := openTestStore(t)
		j := createJob(t, st, "queued")
		if _, _, err := st.DeleteHistory(t.Context(), j.ID); !errors.Is(err, store.ErrConflict) {
			t.Fatalf("DeleteHistory(queued): error = %v, want ErrConflict", err)
		}
		if got := mustJob(t, st, j.ID); !sameJob(got, j) {
			t.Errorf("job changed by the rejected delete: %+v", got)
		}
		if _, err := st.JobNZB(t.Context(), j.ID); err != nil {
			t.Errorf("JobNZB after the rejected delete: %v", err)
		}
		if files := jobFiles(t, st, j.ID); len(files) != 2 {
			t.Errorf("JobFiles after the rejected delete = %d files, want 2", len(files))
		}
	})

	t.Run("paused job", func(t *testing.T) {
		st := openTestStore(t)
		in := newJobInput("paused")
		in.Paused = true
		j, err := st.CreateJob(t.Context(), in)
		if err != nil {
			t.Fatalf("CreateJob: %v", err)
		}
		if _, _, err := st.DeleteHistory(t.Context(), j.ID); !errors.Is(err, store.ErrConflict) {
			t.Errorf("DeleteHistory(paused): error = %v, want ErrConflict", err)
		}
	})

	t.Run("downloading job", func(t *testing.T) {
		st := openTestStore(t)
		j := createJob(t, st, "active")
		if err := st.SetJobState(t.Context(), j.ID, store.StateDownloading, ""); err != nil {
			t.Fatalf("SetJobState: %v", err)
		}
		if _, _, err := st.DeleteHistory(t.Context(), j.ID); !errors.Is(err, store.ErrConflict) {
			t.Errorf("DeleteHistory(downloading): error = %v, want ErrConflict", err)
		}
		wantNames(t, st, "active")
	})

	t.Run("unknown job", func(t *testing.T) {
		st := openTestStore(t)
		if _, _, err := st.DeleteHistory(t.Context(), "nope"); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("DeleteHistory(unknown): error = %v, want ErrNotFound", err)
		}
	})
}
