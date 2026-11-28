package store_test

import (
	"errors"
	"regexp"
	"slices"
	"sync"
	"testing"
	"time"

	"downstream/internal/store"
)

// sabnzbdKeyForm is the form of the SABnzbd key: "32 lower-case hex
// characters" (sabnzbd.go SabnzbdKey, docs/api.md "SabnzbdSettings").
var sabnzbdKeyForm = regexp.MustCompile(`^[0-9a-f]{32}$`)

func mustSabnzbdKey(t *testing.T, st *store.Store) string {
	t.Helper()
	key, err := st.SabnzbdKey(t.Context())
	if err != nil {
		t.Fatalf("SabnzbdKey: %v", err)
	}
	return key
}

func mustRegenerateSabnzbdKey(t *testing.T, st *store.Store) string {
	t.Helper()
	key, err := st.RegenerateSabnzbdKey(t.Context())
	if err != nil {
		t.Fatalf("RegenerateSabnzbdKey: %v", err)
	}
	return key
}

func checkKeyForm(t *testing.T, what, key string) {
	t.Helper()
	if !sabnzbdKeyForm.MatchString(key) {
		t.Errorf("%s = %q, want 32 lower-case hex characters", what, key)
	}
}

// sabnzbd.go SabnzbdKey: "The first call creates it: 32 lower-case hex
// characters ... Concurrent first calls return the same key."
func TestSabnzbdKey(t *testing.T) {
	t.Run("first call creates a key of the documented form", func(t *testing.T) {
		st := openTestStore(t)
		checkKeyForm(t, "SabnzbdKey", mustSabnzbdKey(t, st))
	})

	t.Run("repeated calls return the same key", func(t *testing.T) {
		st := openTestStore(t)
		first := mustSabnzbdKey(t, st)
		for i := range 3 {
			if got := mustSabnzbdKey(t, st); got != first {
				t.Fatalf("call %d: SabnzbdKey = %q, want %q", i+2, got, first)
			}
		}
	})

	t.Run("two fresh stores get different keys", func(t *testing.T) {
		// crypto/rand: a constant or time-seeded key would collide.
		a, b := mustSabnzbdKey(t, openTestStore(t)), mustSabnzbdKey(t, openTestStore(t))
		if a == b {
			t.Errorf("two fresh stores both returned %q", a)
		}
	})

	// sabnzbd.go: "stored in the settings table" and docs/api.md: "stored in SQLite".
	t.Run("survives closing and reopening the store", func(t *testing.T) {
		path := t.TempDir() + "/key.db"
		st := openUnmanaged(t, path)
		first := mustSabnzbdKey(t, st)
		if err := st.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
		st = openUnmanaged(t, path)
		defer func() { _ = st.Close() }()
		if got := mustSabnzbdKey(t, st); got != first {
			t.Errorf("SabnzbdKey after reopen = %q, want %q", got, first)
		}
	})

	// sabnzbd.go: "Concurrent first calls return the same key."
	t.Run("concurrent first calls all get the same key", func(t *testing.T) {
		const callers = 12
		st := openTestStore(t)
		keys := make([]string, callers)
		errs := make([]error, callers)
		start := make(chan struct{})
		var wg sync.WaitGroup
		for i := range callers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				keys[i], errs[i] = st.SabnzbdKey(t.Context())
			}()
		}
		close(start)
		wg.Wait()
		for i := range callers {
			if errs[i] != nil {
				t.Fatalf("caller %d: SabnzbdKey: %v", i, errs[i])
			}
			if keys[i] != keys[0] {
				t.Errorf("caller %d got %q, caller 0 got %q", i, keys[i], keys[0])
			}
		}
		checkKeyForm(t, "key", keys[0])
		if got := mustSabnzbdKey(t, st); got != keys[0] {
			t.Errorf("SabnzbdKey afterwards = %q, want %q", got, keys[0])
		}
	})
}

// sabnzbd.go RegenerateSabnzbdKey: "replaces the SABnzbd key with a new
// random one of the same form and returns it. The old key is gone once it
// returns."
func TestRegenerateSabnzbdKey(t *testing.T) {
	t.Run("returns a new key of the same form and SabnzbdKey returns it", func(t *testing.T) {
		st := openTestStore(t)
		old := mustSabnzbdKey(t, st)
		fresh := mustRegenerateSabnzbdKey(t, st)
		checkKeyForm(t, "RegenerateSabnzbdKey", fresh)
		if fresh == old {
			t.Errorf("RegenerateSabnzbdKey returned the old key %q", old)
		}
		if got := mustSabnzbdKey(t, st); got != fresh {
			t.Errorf("SabnzbdKey after regenerate = %q, want %q", got, fresh)
		}
	})

	t.Run("regenerating twice gives a third key", func(t *testing.T) {
		st := openTestStore(t)
		a := mustSabnzbdKey(t, st)
		b := mustRegenerateSabnzbdKey(t, st)
		c := mustRegenerateSabnzbdKey(t, st)
		if a == b || b == c || a == c {
			t.Errorf("keys %q, %q, %q are not all different", a, b, c)
		}
		if got := mustSabnzbdKey(t, st); got != c {
			t.Errorf("SabnzbdKey = %q, want the latest %q", got, c)
		}
	})

	// docs/api.md "SabnzbdSettings": "The key ... is created on first use";
	// regenerating on a store that never asked for a key must still work.
	t.Run("without a previous key", func(t *testing.T) {
		st := openTestStore(t)
		fresh := mustRegenerateSabnzbdKey(t, st)
		checkKeyForm(t, "RegenerateSabnzbdKey", fresh)
		if got := mustSabnzbdKey(t, st); got != fresh {
			t.Errorf("SabnzbdKey = %q, want %q", got, fresh)
		}
	})

	t.Run("the new key survives closing and reopening the store", func(t *testing.T) {
		path := t.TempDir() + "/key.db"
		st := openUnmanaged(t, path)
		old := mustSabnzbdKey(t, st)
		fresh := mustRegenerateSabnzbdKey(t, st)
		if err := st.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
		st = openUnmanaged(t, path)
		defer func() { _ = st.Close() }()
		got := mustSabnzbdKey(t, st)
		if got != fresh {
			t.Errorf("SabnzbdKey after reopen = %q, want the regenerated %q (old was %q)", got, fresh, old)
		}
	})
}

// sabnzbdSeed is one finished job of the SabnzbdHistory dataset.
type sabnzbdSeed struct {
	id       string
	name     string
	category string
	status   store.JobState
	hours    int // finished_at = baseTime + hours
}

// seedSabnzbd creates the categories Movies and TV and finishes the seeds
// in the order given.
func seedSabnzbd(t *testing.T, st *store.Store, seeds []sabnzbdSeed) {
	t.Helper()
	mustCategory(t, st, store.CategoryInput{Name: "Movies", Folder: "films", PostProcess: true})
	mustCategory(t, st, store.CategoryInput{Name: "TV", Folder: "tv", PostProcess: true})
	for _, s := range seeds {
		createFinished(t, st, finishSpec{
			id: s.id, name: s.name, category: s.category, status: s.status,
			at: baseTime.Add(time.Duration(s.hours) * time.Hour),
		})
	}
}

func mustSabnzbdHistory(t *testing.T, st *store.Store, f store.SabnzbdHistoryFilter) []store.HistoryEntry {
	t.Helper()
	items, err := st.SabnzbdHistory(t.Context(), f)
	if err != nil {
		t.Fatalf("SabnzbdHistory(%+v): %v", f, err)
	}
	return items
}

func mustArchive(t *testing.T, st *store.Store, jobID string, at time.Time) {
	t.Helper()
	if err := st.ArchiveHistory(t.Context(), jobID, at); err != nil {
		t.Fatalf("ArchiveHistory(%q): %v", jobID, err)
	}
}

// sabnzbdDataset has six finished jobs, listed oldest first. Two of them
// are in Movies, two in TV, one in the Default category, one failed TV.
var sabnzbdDataset = []sabnzbdSeed{
	{"j1", "movie-one", "Movies", store.StateCompleted, 1},
	{"j2", "show-one", "TV", store.StateCompleted, 2},
	{"j3", "show-two", "TV", store.StateFailed, 3},
	{"j4", "movie-two", "Movies", store.StateFailed, 4},
	{"j5", "plain", "", store.StateCompleted, 5},
	{"j6", "show-three", "TV", store.StateCompleted, 6},
}

// sabnzbd.go SabnzbdHistory: "newest first (finished_at, then job id, both
// descending, as ListHistory)".
func TestSabnzbdHistoryOrder(t *testing.T) {
	t.Run("newest first", func(t *testing.T) {
		st := openTestStore(t)
		// Finished in an order that differs from the order of finished_at.
		for _, s := range []struct {
			name  string
			hours int
		}{{"c", 3}, {"a", 1}, {"d", 4}, {"b", 2}} {
			createFinished(t, st, finishSpec{name: s.name, at: baseTime.Add(time.Duration(s.hours) * time.Hour)})
		}
		got := entryNames(mustSabnzbdHistory(t, st, store.SabnzbdHistoryFilter{}))
		if want := []string{"d", "c", "b", "a"}; !slices.Equal(got, want) {
			t.Errorf("order = %v, want %v", got, want)
		}
	})

	t.Run("sub-second finished_at is ordered", func(t *testing.T) {
		st := openTestStore(t)
		for i, name := range []string{"first", "second", "third"} {
			createFinished(t, st, finishSpec{name: name, at: baseTime.Add(time.Duration(i) * 250 * time.Millisecond)})
		}
		got := entryNames(mustSabnzbdHistory(t, st, store.SabnzbdHistoryFilter{}))
		if want := []string{"third", "second", "first"}; !slices.Equal(got, want) {
			t.Errorf("order = %v, want %v", got, want)
		}
	})

	t.Run("equal finished_at is told apart by job id, descending", func(t *testing.T) {
		st := openTestStore(t)
		same := baseTime.Add(5 * time.Hour)
		createFinished(t, st, finishSpec{id: "id-old", name: "old", at: baseTime})
		for _, id := range []string{"id-c", "id-a", "id-e", "id-b", "id-d"} {
			createFinished(t, st, finishSpec{id: id, name: "same-" + id, at: same})
		}
		createFinished(t, st, finishSpec{id: "id-new", name: "new", at: baseTime.Add(9 * time.Hour)})

		want := []string{"id-new", "id-e", "id-d", "id-c", "id-b", "id-a", "id-old"}
		got := entryIDs(mustSabnzbdHistory(t, st, store.SabnzbdHistoryFilter{}))
		if !slices.Equal(got, want) {
			t.Errorf("order = %v, want %v", got, want)
		}
		// The same tie-break as ListHistory, so both lists agree.
		ref := entryIDs(mustListHistory(t, st, store.HistoryFilter{Limit: 100}).Items)
		if !slices.Equal(got, ref) {
			t.Errorf("SabnzbdHistory order %v differs from ListHistory order %v", got, ref)
		}
	})

	t.Run("empty store returns no entries", func(t *testing.T) {
		st := openTestStore(t)
		if got := mustSabnzbdHistory(t, st, store.SabnzbdHistoryFilter{}); len(got) != 0 {
			t.Errorf("entries = %v, want none", entryNames(got))
		}
	})

	t.Run("queued jobs are not listed", func(t *testing.T) {
		st := openTestStore(t)
		createJob(t, st, "still-queued")
		createFinished(t, st, finishSpec{name: "done", at: baseTime})
		got := entryNames(mustSabnzbdHistory(t, st, store.SabnzbdHistoryFilter{}))
		if want := []string{"done"}; !slices.Equal(got, want) {
			t.Errorf("entries = %v, want %v", got, want)
		}
	})
}

// sabnzbd.go SabnzbdHistoryFilter.Categories: "category names, matched
// case-insensitively; empty means every category."
func TestSabnzbdHistoryCategories(t *testing.T) {
	tests := []struct {
		name       string
		categories []string
		want       []string // names, newest first
	}{
		{"nil means every category", nil,
			[]string{"show-three", "plain", "movie-two", "show-two", "show-one", "movie-one"}},
		{"empty slice means every category", []string{},
			[]string{"show-three", "plain", "movie-two", "show-two", "show-one", "movie-one"}},
		{"one name", []string{"TV"},
			[]string{"show-three", "show-two", "show-one"}},
		{"lower-case name matches", []string{"tv"},
			[]string{"show-three", "show-two", "show-one"}},
		{"upper-case name matches", []string{"MOVIES"},
			[]string{"movie-two", "movie-one"}},
		{"mixed-case name matches", []string{"mOvIeS"},
			[]string{"movie-two", "movie-one"}},
		{"several names", []string{"movies", "tv"},
			[]string{"show-three", "movie-two", "show-two", "show-one", "movie-one"}},
		{"several names keep the newest-first order whatever their order", []string{"tv", "movies"},
			[]string{"show-three", "movie-two", "show-two", "show-one", "movie-one"}},
		{"duplicate names list an entry once", []string{"tv", "TV"},
			[]string{"show-three", "show-two", "show-one"}},
		{"unknown name matches nothing", []string{"music"}, nil},
		{"one known and one unknown name", []string{"music", "movies"},
			[]string{"movie-two", "movie-one"}},
		{"a name that is only a prefix does not match", []string{"mov"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := openTestStore(t)
			seedSabnzbd(t, st, sabnzbdDataset)
			got := entryNames(mustSabnzbdHistory(t, st, store.SabnzbdHistoryFilter{Categories: tt.categories}))
			if !slices.Equal(got, tt.want) && (len(got) != 0 || len(tt.want) != 0) {
				t.Errorf("Categories %v: entries = %v, want %v", tt.categories, got, tt.want)
			}
		})
	}

	t.Run("the Default category by its stored name", func(t *testing.T) {
		st := openTestStore(t)
		seedSabnzbd(t, st, sabnzbdDataset)
		def, err := st.DefaultCategory(t.Context())
		if err != nil {
			t.Fatalf("DefaultCategory: %v", err)
		}
		got := entryNames(mustSabnzbdHistory(t, st, store.SabnzbdHistoryFilter{Categories: []string{def.Name}}))
		if want := []string{"plain"}; !slices.Equal(got, want) {
			t.Errorf("Categories [%q]: entries = %v, want %v", def.Name, got, want)
		}
	})
}

// sabnzbd.go SabnzbdHistoryFilter: "Offset skips that many entries of the
// filtered list. Limit is the most entries returned; 0 means all of them."
// SabnzbdHistory: "A negative Offset or Limit is treated as 0."
func TestSabnzbdHistoryPaging(t *testing.T) {
	// The unfiltered list is j6 j5 j4 j3 j2 j1 (names show-three ... movie-one).
	all := []string{"show-three", "plain", "movie-two", "show-two", "show-one", "movie-one"}
	tv := []string{"show-three", "show-two", "show-one"}
	tests := []struct {
		name string
		f    store.SabnzbdHistoryFilter
		want []string
	}{
		{"limit 0 returns all", store.SabnzbdHistoryFilter{Limit: 0}, all},
		{"limit 1", store.SabnzbdHistoryFilter{Limit: 1}, all[:1]},
		{"limit 3", store.SabnzbdHistoryFilter{Limit: 3}, all[:3]},
		{"limit equal to the count", store.SabnzbdHistoryFilter{Limit: 6}, all},
		{"limit above the count", store.SabnzbdHistoryFilter{Limit: 60}, all},
		{"offset 2", store.SabnzbdHistoryFilter{Offset: 2}, all[2:]},
		{"offset 2 limit 2", store.SabnzbdHistoryFilter{Offset: 2, Limit: 2}, all[2:4]},
		{"offset 4 limit 5 stops at the end", store.SabnzbdHistoryFilter{Offset: 4, Limit: 5}, all[4:]},
		{"offset = count is empty", store.SabnzbdHistoryFilter{Offset: 6}, nil},
		{"offset past the end is empty", store.SabnzbdHistoryFilter{Offset: 100}, nil},
		{"offset past the end with limit is empty", store.SabnzbdHistoryFilter{Offset: 100, Limit: 5}, nil},
		{"negative offset is 0", store.SabnzbdHistoryFilter{Offset: -3, Limit: 2}, all[:2]},
		{"negative limit is 0, so all", store.SabnzbdHistoryFilter{Limit: -1}, all},
		{"negative offset and limit return all", store.SabnzbdHistoryFilter{Offset: -5, Limit: -5}, all},
		{"negative limit with offset", store.SabnzbdHistoryFilter{Offset: 4, Limit: -2}, all[4:]},
		// Offset and limit page the filtered list, not the whole history.
		{"category with offset and limit", store.SabnzbdHistoryFilter{Categories: []string{"tv"}, Offset: 1, Limit: 1}, tv[1:2]},
		{"category with offset past its end", store.SabnzbdHistoryFilter{Categories: []string{"tv"}, Offset: 3}, nil},
		{"category with limit above its count", store.SabnzbdHistoryFilter{Categories: []string{"TV"}, Limit: 10}, tv},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := openTestStore(t)
			seedSabnzbd(t, st, sabnzbdDataset)
			got := entryNames(mustSabnzbdHistory(t, st, tt.f))
			if !slices.Equal(got, tt.want) && (len(got) != 0 || len(tt.want) != 0) {
				t.Errorf("%+v: entries = %v, want %v", tt.f, got, tt.want)
			}
		})
	}

	t.Run("walking in pages visits every entry once", func(t *testing.T) {
		st := openTestStore(t)
		seedSabnzbd(t, st, sabnzbdDataset)
		var got []string
		for off := 0; ; off += 4 {
			page := entryNames(mustSabnzbdHistory(t, st, store.SabnzbdHistoryFilter{Offset: off, Limit: 4}))
			if len(page) == 0 {
				break
			}
			got = append(got, page...)
		}
		if !slices.Equal(got, all) {
			t.Errorf("walk = %v, want %v", got, all)
		}
	})
}

// sabnzbd.go SabnzbdHistory: "history entries that are not archived";
// paging counts only those (docs/specs/sabnzbd.md "mode=history": "Finished
// jobs that are not archived").
func TestSabnzbdHistorySkipsArchived(t *testing.T) {
	st := openTestStore(t)
	seedSabnzbd(t, st, sabnzbdDataset)
	mustArchive(t, st, "j5", baseTime.Add(10*time.Hour)) // plain
	mustArchive(t, st, "j2", baseTime.Add(10*time.Hour)) // show-one

	t.Run("archived entries are not listed", func(t *testing.T) {
		got := entryNames(mustSabnzbdHistory(t, st, store.SabnzbdHistoryFilter{}))
		if want := []string{"show-three", "movie-two", "show-two", "movie-one"}; !slices.Equal(got, want) {
			t.Errorf("entries = %v, want %v", got, want)
		}
	})
	t.Run("offset and limit count only entries that are not archived", func(t *testing.T) {
		got := entryNames(mustSabnzbdHistory(t, st, store.SabnzbdHistoryFilter{Offset: 1, Limit: 2}))
		if want := []string{"movie-two", "show-two"}; !slices.Equal(got, want) {
			t.Errorf("entries = %v, want %v", got, want)
		}
	})
	t.Run("a category filter skips archived entries too", func(t *testing.T) {
		got := entryNames(mustSabnzbdHistory(t, st, store.SabnzbdHistoryFilter{Categories: []string{"tv"}}))
		if want := []string{"show-three", "show-two"}; !slices.Equal(got, want) {
			t.Errorf("entries = %v, want %v", got, want)
		}
	})
	t.Run("archiving everything leaves the list empty", func(t *testing.T) {
		for _, id := range []string{"j1", "j3", "j4", "j6"} {
			mustArchive(t, st, id, baseTime.Add(11*time.Hour))
		}
		if got := mustSabnzbdHistory(t, st, store.SabnzbdHistoryFilter{}); len(got) != 0 {
			t.Errorf("entries = %v, want none", entryNames(got))
		}
	})
}

// sabnzbd.go SabnzbdHistory: entries carry the fields of ListHistory;
// "FailureOutput is not read."
func TestSabnzbdHistoryFields(t *testing.T) {
	st := openTestStore(t)
	mustCategory(t, st, store.CategoryInput{Name: "TV", Folder: "tv", PostProcess: true})
	createFinished(t, st, finishSpec{
		id: "ok", name: "Show.S01E01.1080p", category: "TV", at: baseTime,
		mutate: func(h *store.HistoryEntry) {
			h.Duration = 64 * time.Second
			h.OutputPath = "/downloads/completed/tv/Show.S01E01.1080p"
		},
	})
	createFinished(t, st, finishSpec{
		id: "bad", name: "Show.S01E02.1080p", category: "TV", status: store.StateFailed, at: baseTime.Add(time.Hour),
		mutate: func(h *store.HistoryEntry) { h.Duration = 12 * time.Second },
	})

	listed := mustListHistory(t, st, store.HistoryFilter{Limit: 10}).Items
	got := mustSabnzbdHistory(t, st, store.SabnzbdHistoryFilter{})
	if len(got) != 2 || len(listed) != 2 {
		t.Fatalf("SabnzbdHistory returned %d entries, ListHistory %d, want 2 each", len(got), len(listed))
	}
	for i, want := range listed {
		g := got[i]
		t.Run(want.Name, func(t *testing.T) {
			checks := []struct {
				field     string
				got, want any
			}{
				{"JobID", g.JobID, want.JobID},
				{"Name", g.Name, want.Name},
				{"Category", g.Category, want.Category},
				{"Status", g.Status, want.Status},
				{"SizeBytes", g.SizeBytes, want.SizeBytes},
				{"FinishedAt", g.FinishedAt, want.FinishedAt},
				{"Duration", g.Duration, want.Duration},
				{"OutputPath", g.OutputPath, want.OutputPath},
				{"FailureReason", g.FailureReason, want.FailureReason},
			}
			for _, c := range checks {
				if c.got != c.want {
					t.Errorf("%s = %v, want %v", c.field, c.got, c.want)
				}
			}
			if g.FailureOutput != "" {
				t.Errorf("FailureOutput = %q, want empty (not read)", g.FailureOutput)
			}
		})
	}

	// Pin concrete values too, so the test does not only compare two lists
	// that could both be wrong.
	if got[0].JobID != "bad" || got[0].Status != store.StateFailed || got[0].OutputPath != "" ||
		got[0].FailureReason != "Repair failed: Show.S01E02.1080p" || got[0].Duration != 12*time.Second {
		t.Errorf("failed entry = %+v", got[0])
	}
	if got[1].JobID != "ok" || got[1].Status != store.StateCompleted || got[1].Category != "TV" ||
		got[1].Duration != 64*time.Second || got[1].OutputPath != "/downloads/completed/tv/Show.S01E01.1080p" ||
		got[1].FailureReason != "" || got[1].SizeBytes != 21000 {
		t.Errorf("completed entry = %+v", got[1])
	}
}

// sabnzbd.go ArchiveHistory: "SabnzbdHistory no longer returns it, while
// ListHistory, HistoryEntry, retry and DeleteHistory treat it as before."
func TestArchiveHistory(t *testing.T) {
	t.Run("archived entry leaves SabnzbdHistory but stays in Downstream's history", func(t *testing.T) {
		st := openTestStore(t)
		seedSabnzbd(t, st, sabnzbdDataset)
		before := mustListHistory(t, st, store.HistoryFilter{Limit: 100})

		mustArchive(t, st, "j3", baseTime.Add(20*time.Hour))

		got := entryIDs(mustSabnzbdHistory(t, st, store.SabnzbdHistoryFilter{}))
		if want := []string{"j6", "j5", "j4", "j2", "j1"}; !slices.Equal(got, want) {
			t.Errorf("SabnzbdHistory = %v, want %v", got, want)
		}
		after := mustListHistory(t, st, store.HistoryFilter{Limit: 100})
		if !slices.Equal(entryIDs(after.Items), entryIDs(before.Items)) {
			t.Errorf("ListHistory = %v, want unchanged %v", entryIDs(after.Items), entryIDs(before.Items))
		}
		if after.FailedCount != before.FailedCount {
			t.Errorf("ListHistory FailedCount = %d, want unchanged %d", after.FailedCount, before.FailedCount)
		}
		if len(after.Items) != 6 || after.Items[3].JobID != "j3" {
			t.Errorf("ListHistory items = %v, want j3 still listed at index 3", entryIDs(after.Items))
		}
	})

	t.Run("HistoryEntry still returns the archived entry unchanged", func(t *testing.T) {
		st := openTestStore(t)
		seedSabnzbd(t, st, sabnzbdDataset)
		before, err := st.HistoryEntry(t.Context(), "j3")
		if err != nil {
			t.Fatalf("HistoryEntry before: %v", err)
		}
		mustArchive(t, st, "j3", baseTime.Add(20*time.Hour))
		after, err := st.HistoryEntry(t.Context(), "j3")
		if err != nil {
			t.Fatalf("HistoryEntry after archive: %v", err)
		}
		if after != before {
			t.Errorf("HistoryEntry after archive = %+v, want %+v", after, before)
		}
	})

	t.Run("DeleteHistory still deletes the archived entry", func(t *testing.T) {
		st := openTestStore(t)
		seedSabnzbd(t, st, sabnzbdDataset)
		mustArchive(t, st, "j3", baseTime.Add(20*time.Hour))
		entry, job, err := st.DeleteHistory(t.Context(), "j3")
		if err != nil {
			t.Fatalf("DeleteHistory: %v", err)
		}
		if entry.JobID != "j3" || job.ID != "j3" || entry.Status != store.StateFailed {
			t.Errorf("DeleteHistory = %+v, %+v", entry, job)
		}
		if _, err := st.HistoryEntry(t.Context(), "j3"); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("HistoryEntry after delete: error = %v, want ErrNotFound", err)
		}
		if got := entryIDs(mustSabnzbdHistory(t, st, store.SabnzbdHistoryFilter{})); slices.Contains(got, "j3") {
			t.Errorf("SabnzbdHistory = %v, still lists the deleted j3", got)
		}
	})

	t.Run("an archived completed entry works the same", func(t *testing.T) {
		st := openTestStore(t)
		seedSabnzbd(t, st, sabnzbdDataset)
		mustArchive(t, st, "j1", baseTime.Add(20*time.Hour))
		if _, err := st.HistoryEntry(t.Context(), "j1"); err != nil {
			t.Errorf("HistoryEntry: %v", err)
		}
		if got := entryIDs(mustSabnzbdHistory(t, st, store.SabnzbdHistoryFilter{})); slices.Contains(got, "j1") {
			t.Errorf("SabnzbdHistory = %v, still lists the archived j1", got)
		}
	})

	t.Run("archiving does not change the order or content of other entries", func(t *testing.T) {
		st := openTestStore(t)
		seedSabnzbd(t, st, sabnzbdDataset)
		before := mustSabnzbdHistory(t, st, store.SabnzbdHistoryFilter{})
		mustArchive(t, st, "j6", baseTime.Add(20*time.Hour))
		after := mustSabnzbdHistory(t, st, store.SabnzbdHistoryFilter{})
		if !slices.Equal(after, before[1:]) {
			t.Errorf("after = %v, want %v", after, before[1:])
		}
	})

	// sabnzbd.go: "Archiving an archived entry keeps the first time."
	t.Run("archiving twice is fine", func(t *testing.T) {
		st := openTestStore(t)
		seedSabnzbd(t, st, sabnzbdDataset)
		mustArchive(t, st, "j3", baseTime.Add(20*time.Hour))
		mustArchive(t, st, "j3", baseTime.Add(30*time.Hour))
		if got := entryIDs(mustSabnzbdHistory(t, st, store.SabnzbdHistoryFilter{})); slices.Contains(got, "j3") {
			t.Errorf("SabnzbdHistory = %v, still lists the archived j3", got)
		}
		if _, err := st.HistoryEntry(t.Context(), "j3"); err != nil {
			t.Errorf("HistoryEntry: %v", err)
		}
	})

	t.Run("the archive survives closing and reopening the store", func(t *testing.T) {
		path := t.TempDir() + "/archive.db"
		st := openUnmanaged(t, path)
		seedSabnzbd(t, st, sabnzbdDataset)
		mustArchive(t, st, "j3", baseTime.Add(20*time.Hour))
		if err := st.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
		st = openUnmanaged(t, path)
		defer func() { _ = st.Close() }()
		if got := entryIDs(mustSabnzbdHistory(t, st, store.SabnzbdHistoryFilter{})); slices.Contains(got, "j3") {
			t.Errorf("SabnzbdHistory after reopen = %v, lists the archived j3", got)
		}
	})

	// sabnzbd.go: "A job still in the queue: ErrConflict; unknown or without
	// history: ErrNotFound."
	t.Run("errors", func(t *testing.T) {
		st := openTestStore(t)
		seedSabnzbd(t, st, sabnzbdDataset)
		queued := createJob(t, st, "waiting")
		paused, err := st.CreateJob(t.Context(), store.NewJob{
			Name: "paused", Dir: "paused.dir", Source: store.SourceUpload, Paused: true,
			NZB: []byte("<nzb/>"), Files: twoFiles(),
		})
		if err != nil {
			t.Fatalf("CreateJob paused: %v", err)
		}
		errTests := []struct {
			name string
			id   string
			want error
		}{
			{"queued job", queued.ID, store.ErrConflict},
			{"paused job", paused.ID, store.ErrConflict},
			{"unknown id", "no-such-job", store.ErrNotFound},
			{"empty id", "", store.ErrNotFound},
		}
		for _, tt := range errTests {
			t.Run(tt.name, func(t *testing.T) {
				err := st.ArchiveHistory(t.Context(), tt.id, baseTime)
				if !errors.Is(err, tt.want) {
					t.Errorf("ArchiveHistory(%q): error = %v, want %v", tt.id, err, tt.want)
				}
			})
		}
		if got := mustSabnzbdHistory(t, st, store.SabnzbdHistoryFilter{}); len(got) != len(sabnzbdDataset) {
			t.Errorf("SabnzbdHistory has %d entries after the failed archives, want %d", len(got), len(sabnzbdDataset))
		}
	})

	// sabnzbd.go: "A retry (RequeueJob) deletes the history row, so the job
	// is listed again once it finishes again."
	t.Run("a retried job is listed again after it finishes again", func(t *testing.T) {
		st := openTestStore(t)
		failed := failedWithProgress(t, st, "retry-me", baseTime)
		mustArchive(t, st, failed.ID, baseTime.Add(time.Hour))
		if got := mustSabnzbdHistory(t, st, store.SabnzbdHistoryFilter{}); len(got) != 0 {
			t.Fatalf("SabnzbdHistory after archive = %v, want none", entryNames(got))
		}

		if _, err := st.RequeueJob(t.Context(), failed.ID, store.StateQueued); err != nil {
			t.Fatalf("RequeueJob: %v", err)
		}
		if got := mustSabnzbdHistory(t, st, store.SabnzbdHistoryFilter{}); len(got) != 0 {
			t.Errorf("SabnzbdHistory while requeued = %v, want none", entryNames(got))
		}

		again := finishInput(failed, store.StateCompleted, baseTime.Add(2*time.Hour))
		if err := st.FinishJob(t.Context(), again); err != nil {
			t.Fatalf("FinishJob after retry: %v", err)
		}
		got := mustSabnzbdHistory(t, st, store.SabnzbdHistoryFilter{})
		if len(got) != 1 || got[0].JobID != failed.ID || got[0].Status != store.StateCompleted {
			t.Errorf("SabnzbdHistory after the retry finished = %+v, want the completed job", got)
		}
	})

	t.Run("a retried job that fails again is listed again", func(t *testing.T) {
		st := openTestStore(t)
		failed := failedWithProgress(t, st, "retry-me", baseTime)
		mustArchive(t, st, failed.ID, baseTime.Add(time.Hour))
		if _, err := st.RequeueJob(t.Context(), failed.ID, store.StateVerifying); err != nil {
			t.Fatalf("RequeueJob: %v", err)
		}
		again := finishInput(failed, store.StateFailed, baseTime.Add(2*time.Hour))
		again.FailureReason = "still broken"
		if err := st.FinishJob(t.Context(), again); err != nil {
			t.Fatalf("FinishJob after retry: %v", err)
		}
		got := mustSabnzbdHistory(t, st, store.SabnzbdHistoryFilter{})
		if len(got) != 1 || got[0].JobID != failed.ID || got[0].FailureReason != "still broken" {
			t.Errorf("SabnzbdHistory after the retry failed = %+v, want the failed job", got)
		}
	})
}

// forgetFixture is a failed job with progress and a second job whose data
// ForgetDownload must not touch.
type forgetFixture struct {
	st     *store.Store
	path   string
	failed store.Job
	other  store.Job
}

func newForgetFixture(t *testing.T) forgetFixture {
	t.Helper()
	st, path := openTestStorePath(t)
	failed := failedWithProgress(t, st, "failed-job", baseTime)
	// Damaged counts of both files, saved with the finish like FinishJobWithDamage.
	other := failedWithProgress(t, st, "other-job", baseTime.Add(time.Hour))
	for _, j := range []store.Job{failed, other} {
		files := jobFiles(t, st, j.ID)
		err := st.SaveProgress(t.Context(), store.Progress{Files: []store.FileProgress{
			{FileID: files[0].ID, FileSize: 650, Done: files[0].Done, Missing: files[0].Missing, Damaged: 2, Complete: true},
			{FileID: files[1].ID, FileSize: 1300, Done: files[1].Done, Missing: files[1].Missing, Damaged: 1, Complete: true},
		}})
		if err != nil {
			t.Fatalf("SaveProgress damaged counts of %s: %v", j.Name, err)
		}
	}
	return forgetFixture{st: st, path: path, failed: failed, other: other}
}

// checkProgressKept fails the test unless the files of job j still hold
// what failedWithProgress and newForgetFixture saved.
func checkProgressKept(t *testing.T, st *store.Store, j store.Job) {
	t.Helper()
	files := jobFiles(t, st, j.ID)
	if len(files) != 2 {
		t.Fatalf("job %s has %d files, want 2", j.Name, len(files))
	}
	wantDone := []store.Bitmap{bitmapOf(10, 0, 1, 2, 5), bitmapOf(20, 0, 1)}
	wantMissing := []store.Bitmap{bitmapOf(10, 3, 4), bitmapOf(20, 7)}
	wantDamaged := []int{2, 1}
	wantFileSize := []int64{650, 1300}
	wantHeldBack := []bool{false, true}
	for i, f := range files {
		if !slices.Equal(f.Done, wantDone[i]) {
			t.Errorf("job %s file %d Done = %v, want %v", j.Name, i, f.Done, wantDone[i])
		}
		if !slices.Equal(f.Missing, wantMissing[i]) {
			t.Errorf("job %s file %d Missing = %v, want %v", j.Name, i, f.Missing, wantMissing[i])
		}
		if f.Damaged != wantDamaged[i] {
			t.Errorf("job %s file %d Damaged = %d, want %d", j.Name, i, f.Damaged, wantDamaged[i])
		}
		if !f.Complete {
			t.Errorf("job %s file %d Complete = false, want true", j.Name, i)
		}
		if f.FileSize != wantFileSize[i] {
			t.Errorf("job %s file %d FileSize = %d, want %d", j.Name, i, f.FileSize, wantFileSize[i])
		}
		if f.HeldBack != wantHeldBack[i] {
			t.Errorf("job %s file %d HeldBack = %v, want %v", j.Name, i, f.HeldBack, wantHeldBack[i])
		}
	}
	got, err := st.Job(t.Context(), j.ID)
	if err != nil {
		t.Fatalf("Job(%s): %v", j.Name, err)
	}
	if got.MissingArticles != 3 {
		t.Errorf("job %s MissingArticles = %d, want 3", j.Name, got.MissingArticles)
	}
	if got.DoneBytes != 4000 {
		t.Errorf("job %s DoneBytes = %d, want 4000", j.Name, got.DoneBytes)
	}
}

// sabnzbd.go ForgetDownload: "clears ... the done and missing bitmaps
// (segments_done) and the damaged counts of every file, and the job's
// missing-article count ... The stored NZB stays".
func TestForgetDownload(t *testing.T) {
	fx := newForgetFixture(t)
	st := fx.st
	checkProgressKept(t, st, fx.failed) // the fixture itself is what the test thinks it is
	nzbBefore, err := st.JobNZB(t.Context(), fx.failed.ID)
	if err != nil {
		t.Fatalf("JobNZB before: %v", err)
	}
	entryBefore, err := st.HistoryEntry(t.Context(), fx.failed.ID)
	if err != nil {
		t.Fatalf("HistoryEntry before: %v", err)
	}
	filesBefore := jobFiles(t, st, fx.failed.ID)

	if err := st.ForgetDownload(t.Context(), fx.failed.ID); err != nil {
		t.Fatalf("ForgetDownload: %v", err)
	}

	t.Run("bitmaps and damaged counts of every file are cleared", func(t *testing.T) {
		files := jobFiles(t, st, fx.failed.ID)
		if len(files) != len(filesBefore) {
			t.Fatalf("job has %d files, want %d", len(files), len(filesBefore))
		}
		for i, f := range files {
			if n := f.Done.Count(); n != 0 {
				t.Errorf("file %d (%s): %d done bits left, want 0", i, f.Name, n)
			}
			if n := f.Missing.Count(); n != 0 {
				t.Errorf("file %d (%s): %d missing bits left, want 0", i, f.Name, n)
			}
			if f.Damaged != 0 {
				t.Errorf("file %d (%s): Damaged = %d, want 0", i, f.Name, f.Damaged)
			}
			// Coordinator decision: Complete false, FileSize unknown, HeldBack kept.
			if f.Complete {
				t.Errorf("file %d (%s): Complete = true, want false", i, f.Name)
			}
			if f.FileSize != 0 {
				t.Errorf("file %d (%s): FileSize = %d, want 0 (unknown)", i, f.Name, f.FileSize)
			}
			if f.HeldBack != filesBefore[i].HeldBack {
				t.Errorf("file %d (%s): HeldBack = %v, want unchanged %v", i, f.Name, f.HeldBack, filesBefore[i].HeldBack)
			}
			// jobs.go JobFile: "Done and Missing have Segments bits each"
			// still holds, so a reload does not read short bitmaps.
			if len(f.Done) != len(filesBefore[i].Done) || len(f.Missing) != len(filesBefore[i].Missing) {
				t.Errorf("file %d (%s): bitmap lengths done %d, missing %d, want %d and %d",
					i, f.Name, len(f.Done), len(f.Missing), len(filesBefore[i].Done), len(filesBefore[i].Missing))
			}
		}
	})

	t.Run("the missing-article count and done bytes of the job are cleared", func(t *testing.T) {
		j, err := st.Job(t.Context(), fx.failed.ID)
		if err != nil {
			t.Fatalf("Job: %v", err)
		}
		if j.MissingArticles != 0 {
			t.Errorf("MissingArticles = %d, want 0", j.MissingArticles)
		}
		if j.DoneBytes != 0 {
			t.Errorf("DoneBytes = %d, want 0", j.DoneBytes)
		}
	})

	t.Run("the stored NZB stays", func(t *testing.T) {
		got, err := st.JobNZB(t.Context(), fx.failed.ID)
		if err != nil {
			t.Fatalf("JobNZB after: %v", err)
		}
		if string(got) != string(nzbBefore) {
			t.Errorf("JobNZB = %q, want %q", got, nzbBefore)
		}
	})

	t.Run("the file list and the history entry are kept", func(t *testing.T) {
		files := jobFiles(t, st, fx.failed.ID)
		for i, f := range files {
			b := filesBefore[i]
			if f.ID != b.ID || f.Name != b.Name || f.Kind != b.Kind || f.Segments != b.Segments || f.SizeBytes != b.SizeBytes {
				t.Errorf("file %d = %+v, want identity of %+v", i, f, b)
			}
		}
		after, err := st.HistoryEntry(t.Context(), fx.failed.ID)
		if err != nil {
			t.Fatalf("HistoryEntry after: %v", err)
		}
		// HistoryEntry.Damaged is derived from the damaged counts that
		// ForgetDownload clears (TestForgetDownloadDamageFromFinish), so it
		// reads false now; everything else stays.
		want := entryBefore
		want.Damaged = false
		if after != want {
			t.Errorf("HistoryEntry after = %+v, want %+v", after, want)
		}
	})

	t.Run("another job's data is untouched", func(t *testing.T) {
		checkProgressKept(t, st, fx.other)
		if _, err := st.JobNZB(t.Context(), fx.other.ID); err != nil {
			t.Errorf("JobNZB of the other job: %v", err)
		}
	})

	// sabnzbd.go: "so a 'download' retry fetches every segment again".
	t.Run("a download retry afterwards starts from nothing", func(t *testing.T) {
		if _, err := st.RequeueJob(t.Context(), fx.failed.ID, store.StateQueued); err != nil {
			t.Fatalf("RequeueJob after ForgetDownload: %v", err)
		}
		for i, f := range jobFiles(t, st, fx.failed.ID) {
			if f.Done.Count() != 0 || f.Missing.Count() != 0 {
				t.Errorf("file %d after requeue: done %d, missing %d bits, want 0 and 0", i, f.Done.Count(), f.Missing.Count())
			}
		}
		nzb, err := st.JobNZB(t.Context(), fx.failed.ID)
		if err != nil || string(nzb) != string(nzbBefore) {
			t.Errorf("JobNZB after requeue = %q, %v; want %q", nzb, err, nzbBefore)
		}
	})
}

func TestForgetDownloadPersists(t *testing.T) {
	fx := newForgetFixture(t)
	if err := fx.st.ForgetDownload(t.Context(), fx.failed.ID); err != nil {
		t.Fatalf("ForgetDownload: %v", err)
	}
	if err := fx.st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	st := openUnmanaged(t, fx.path)
	defer func() { _ = st.Close() }()
	for i, f := range jobFiles(t, st, fx.failed.ID) {
		if f.Done.Count() != 0 || f.Missing.Count() != 0 || f.Damaged != 0 || f.Complete || f.FileSize != 0 {
			t.Errorf("file %d after reopen: done %d, missing %d, damaged %d, complete %v, file size %d, want all zero",
				i, f.Done.Count(), f.Missing.Count(), f.Damaged, f.Complete, f.FileSize)
		}
	}
	if _, err := st.JobNZB(t.Context(), fx.failed.ID); err != nil {
		t.Errorf("JobNZB after reopen: %v", err)
	}
	checkProgressKept(t, st, fx.other)
}

// sabnzbd.go ForgetDownload: a failed job whose damaged counts came from
// FinishJobWithDamage rather than from a checkpoint is cleared as well.
func TestForgetDownloadDamageFromFinish(t *testing.T) {
	st := openTestStore(t)
	j := createJob(t, st, "damaged")
	files := jobFiles(t, st, j.ID)
	h := finishInput(j, store.StateFailed, baseTime)
	h.FailureReason = "Repair failed."
	h.FailedStage = store.StateRepairing
	err := st.FinishJobWithDamage(t.Context(), h, []store.FileDamage{{FileID: files[0].ID, Damaged: 4}})
	if err != nil {
		t.Fatalf("FinishJobWithDamage: %v", err)
	}
	if e, err := st.HistoryEntry(t.Context(), j.ID); err != nil || !e.Damaged {
		t.Fatalf("HistoryEntry = %+v, %v; want Damaged", e, err)
	}
	if err := st.ForgetDownload(t.Context(), j.ID); err != nil {
		t.Fatalf("ForgetDownload: %v", err)
	}
	if e, err := st.HistoryEntry(t.Context(), j.ID); err != nil || e.Damaged {
		t.Errorf("HistoryEntry after = %+v, %v; want Damaged false", e, err)
	}
}

// sabnzbd.go ForgetDownload: "A completed job: ErrConflict (its NZB and
// bitmaps are already dropped); a job still in the queue: ErrConflict;
// unknown: ErrNotFound."
func TestForgetDownloadErrors(t *testing.T) {
	st := openTestStore(t)
	completed := createFinished(t, st, finishSpec{name: "completed", at: baseTime})
	queued := createJob(t, st, "queued")
	downloading := createJob(t, st, "downloading")
	if err := st.SetJobState(t.Context(), downloading.ID, store.StateDownloading, ""); err != nil {
		t.Fatalf("SetJobState: %v", err)
	}
	other := failedWithProgress(t, st, "bystander", baseTime.Add(time.Hour))

	tests := []struct {
		name string
		id   string
		want error
	}{
		{"completed job", completed.ID, store.ErrConflict},
		{"queued job", queued.ID, store.ErrConflict},
		{"downloading job", downloading.ID, store.ErrConflict},
		{"unknown id", "no-such-job", store.ErrNotFound},
		{"empty id", "", store.ErrNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := st.ForgetDownload(t.Context(), tt.id)
			if !errors.Is(err, tt.want) {
				t.Errorf("ForgetDownload(%q): error = %v, want %v", tt.id, err, tt.want)
			}
		})
	}

	t.Run("a refused call changes nothing", func(t *testing.T) {
		// Every call above was refused; the bystander and the queued job
		// still have what they had.
		for i, f := range jobFiles(t, st, other.ID) {
			want := []int{4, 2}[i]
			if f.Done.Count() != want {
				t.Errorf("bystander file %d: %d done bits, want %d", i, f.Done.Count(), want)
			}
		}
		if _, err := st.JobNZB(t.Context(), queued.ID); err != nil {
			t.Errorf("JobNZB of the queued job: %v", err)
		}
		if got := queueNames(t, st); !slices.Equal(got, []string{"queued", "downloading"}) {
			t.Errorf("queue = %v, want [queued downloading]", got)
		}
	})
}

// sabnzbd.go ForgetDownload and ArchiveHistory combine: the history delete
// with del_files=1 archives the entry and the incomplete folder is removed.
func TestForgetDownloadArchived(t *testing.T) {
	t.Run("an archived failed job", func(t *testing.T) {
		// docs/specs/sabnzbd.md: archiving must not stand in the way.
		st := openTestStore(t)
		j := failedWithProgress(t, st, "job", baseTime)
		mustArchive(t, st, j.ID, baseTime.Add(time.Hour))
		if err := st.ForgetDownload(t.Context(), j.ID); err != nil {
			t.Fatalf("ForgetDownload: %v", err)
		}
		if _, err := st.RequeueJob(t.Context(), j.ID, store.StateQueued); err != nil {
			t.Errorf("RequeueJob of an archived, forgotten job: %v", err)
		}
	})
}

func mustStoredSabnzbdKey(t *testing.T, st *store.Store) string {
	t.Helper()
	key, err := st.StoredSabnzbdKey(t.Context())
	if err != nil {
		t.Fatalf("StoredSabnzbdKey: %v", err)
	}
	return key
}

// sabnzbd.go StoredSabnzbdKey: "returns the SABnzbd key without creating it:
// "" while none exists".
func TestStoredSabnzbdKey(t *testing.T) {
	t.Run("a fresh store has none and no error", func(t *testing.T) {
		st := openTestStore(t)
		if got := mustStoredSabnzbdKey(t, st); got != "" {
			t.Errorf("StoredSabnzbdKey = %q, want empty", got)
		}
	})

	t.Run("asking creates nothing", func(t *testing.T) {
		st := openTestStore(t)
		for range 3 {
			if got := mustStoredSabnzbdKey(t, st); got != "" {
				t.Fatalf("StoredSabnzbdKey = %q, want empty", got)
			}
		}
		// No setting was stored: the first-run window is still open.
		if !mustSetupOpen(t, st) {
			t.Error("SetupOpen = false after StoredSabnzbdKey, want true (nothing may be stored)")
		}
		// And SabnzbdKey still creates the key afterwards.
		checkKeyForm(t, "SabnzbdKey", mustSabnzbdKey(t, st))
	})

	t.Run("returns the key SabnzbdKey created", func(t *testing.T) {
		st := openTestStore(t)
		created := mustSabnzbdKey(t, st)
		if got := mustStoredSabnzbdKey(t, st); got != created {
			t.Errorf("StoredSabnzbdKey = %q, want %q", got, created)
		}
	})

	t.Run("returns the regenerated key", func(t *testing.T) {
		st := openTestStore(t)
		mustSabnzbdKey(t, st)
		fresh := mustRegenerateSabnzbdKey(t, st)
		if got := mustStoredSabnzbdKey(t, st); got != fresh {
			t.Errorf("StoredSabnzbdKey = %q after regenerate, want %q", got, fresh)
		}
	})

	t.Run("regenerate on a fresh store stores a key", func(t *testing.T) {
		st := openTestStore(t)
		fresh := mustRegenerateSabnzbdKey(t, st)
		if got := mustStoredSabnzbdKey(t, st); got != fresh {
			t.Errorf("StoredSabnzbdKey = %q, want %q", got, fresh)
		}
	})

	t.Run("survives closing and reopening the store", func(t *testing.T) {
		path := t.TempDir() + "/stored-key.db"
		st := openUnmanaged(t, path)
		created := mustSabnzbdKey(t, st)
		if err := st.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
		st = openUnmanaged(t, path)
		defer func() { _ = st.Close() }()
		if got := mustStoredSabnzbdKey(t, st); got != created {
			t.Errorf("StoredSabnzbdKey after reopen = %q, want %q", got, created)
		}
	})
}
