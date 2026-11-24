package store_test

import (
	"slices"
	"testing"
	"time"

	"downstream/internal/store"
)

// finishSpec describes a job that createFinished creates and finishes.
type finishSpec struct {
	// id "" lets the store generate one.
	id   string
	name string
	// category "" means the Default category.
	category string
	// status "" means StateCompleted.
	status store.JobState
	at     time.Time
	// mutate may change the HistoryEntry before FinishJob.
	mutate func(*store.HistoryEntry)
}

// createFinished creates a job and finishes it. A failed job gets a
// failure reason, the stage "repairing" and a failure output. It returns
// the job as CreateJob stored it.
func createFinished(t *testing.T, st *store.Store, s finishSpec) store.Job {
	t.Helper()
	in := newJobInput(s.name)
	in.ID = s.id
	in.Category = s.category
	j, err := st.CreateJob(t.Context(), in)
	if err != nil {
		t.Fatalf("CreateJob(%q): %v", s.name, err)
	}
	status := s.status
	if status == "" {
		status = store.StateCompleted
	}
	h := finishInput(j, status, s.at)
	if status == store.StateFailed {
		h.OutputPath = ""
		h.FailureReason = "Repair failed: " + s.name
		h.FailedStage = store.StateRepairing
		h.FailureOutput = "par2 output of " + s.name
	}
	if s.mutate != nil {
		s.mutate(&h)
	}
	if err := st.FinishJob(t.Context(), h); err != nil {
		t.Fatalf("FinishJob(%q): %v", s.name, err)
	}
	return j
}

// createJobIn creates a queued job in the named category.
func createJobIn(t *testing.T, st *store.Store, name, category string) store.Job {
	t.Helper()
	in := newJobInput(name)
	in.Category = category
	j, err := st.CreateJob(t.Context(), in)
	if err != nil {
		t.Fatalf("CreateJob(%q in %q): %v", name, category, err)
	}
	return j
}

// mustCategory creates a category and fails the test on error.
func mustCategory(t *testing.T, st *store.Store, in store.CategoryInput) store.Category {
	t.Helper()
	c, err := st.CreateCategory(t.Context(), in)
	if err != nil {
		t.Fatalf("CreateCategory(%+v): %v", in, err)
	}
	return c
}

// sameCategory compares two categories; nil and empty IndexerCategories
// are equal.
func sameCategory(a, b store.Category) bool {
	return a.ID == b.ID && a.Name == b.Name && a.Folder == b.Folder &&
		a.PostProcess == b.PostProcess && a.IsDefault == b.IsDefault &&
		slices.Equal(a.IndexerCategories, b.IndexerCategories)
}

// mustListHistory returns one page and fails the test on error.
func mustListHistory(t *testing.T, st *store.Store, f store.HistoryFilter) store.HistoryPage {
	t.Helper()
	p, err := st.ListHistory(t.Context(), f)
	if err != nil {
		t.Fatalf("ListHistory(%+v): %v", f, err)
	}
	return p
}

// walkHistory follows NextCursor from the first page to the last and
// returns every entry in the order served. f.Cursor is ignored.
func walkHistory(t *testing.T, st *store.Store, f store.HistoryFilter) []store.HistoryEntry {
	t.Helper()
	return walkHistoryFrom(t, st, f, "")
}

// walkHistoryFrom follows the pages starting at cursor.
func walkHistoryFrom(t *testing.T, st *store.Store, f store.HistoryFilter, cursor string) []store.HistoryEntry {
	t.Helper()
	var out []store.HistoryEntry
	f.Cursor = cursor
	for range 1000 {
		p := mustListHistory(t, st, f)
		out = append(out, p.Items...)
		if p.NextCursor == "" {
			return out
		}
		f.Cursor = p.NextCursor
	}
	t.Fatalf("ListHistory(%+v) did not end after 1000 pages", f)
	return nil
}

// entryNames returns the names of the entries in order.
func entryNames(items []store.HistoryEntry) []string {
	names := make([]string, len(items))
	for i, e := range items {
		names[i] = e.Name
	}
	return names
}

// entryIDs returns the job ids of the entries in order.
func entryIDs(items []store.HistoryEntry) []string {
	ids := make([]string, len(items))
	for i, e := range items {
		ids[i] = e.JobID
	}
	return ids
}

// failedWithProgress creates a job, saves a resume checkpoint with done and
// missing bits, and finishes it as failed in the repairing stage. The rar
// file (10 segments) has done bits 0,1,2,5 and missing bits 3,4; the par2
// file (20 segments) has done bits 0,1 and missing bit 7. The history entry
// carries OutputPath "/data/incomplete/partial" so a test can see it cleared.
func failedWithProgress(t *testing.T, st *store.Store, name string, at time.Time) store.Job {
	t.Helper()
	j := createJob(t, st, name)
	files := jobFiles(t, st, j.ID)
	if err := st.SetJobState(t.Context(), j.ID, store.StateDownloading, ""); err != nil {
		t.Fatalf("SetJobState: %v", err)
	}
	err := st.SaveProgress(t.Context(), store.Progress{
		Files: []store.FileProgress{
			{FileID: files[0].ID, FileSize: 650, Done: bitmapOf(10, 0, 1, 2, 5), Missing: bitmapOf(10, 3, 4)},
			{FileID: files[1].ID, FileSize: 1300, Done: bitmapOf(20, 0, 1), Missing: bitmapOf(20, 7)},
		},
		Jobs: []store.JobProgress{{JobID: j.ID, DoneBytes: 4000, MissingArticles: 3}},
	})
	if err != nil {
		t.Fatalf("SaveProgress: %v", err)
	}
	h := finishInput(j, store.StateFailed, at)
	h.OutputPath = "/data/incomplete/partial"
	h.FailureReason = "Not enough recovery data to repair 3 missing articles."
	h.FailedStage = store.StateRepairing
	h.FailureOutput = "Repair is not possible.\nYou need 2 more recovery blocks to be able to repair."
	if err := st.FinishJob(t.Context(), h); err != nil {
		t.Fatalf("FinishJob(%q): %v", name, err)
	}
	return j
}
