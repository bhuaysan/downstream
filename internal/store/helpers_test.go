package store_test

import (
	"database/sql"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"downstream/internal/store"
)

// baseTime is a fixed, whole-second instant used wherever a test passes a
// time to the store. Whole seconds keep the tests independent of how many
// fractional digits the store writes.
var baseTime = time.Date(2025, 3, 1, 12, 0, 0, 0, time.UTC)

// openUnmanaged opens a store at path and leaves closing to the caller.
func openUnmanaged(t *testing.T, path string) *store.Store {
	t.Helper()
	st, err := store.Open(t.Context(), path)
	if err != nil {
		t.Fatalf("Open(%q): %v", path, err)
	}
	return st
}

// openTestStorePath opens a fresh database in a temp dir, closes it in
// t.Cleanup and returns the store with the database path.
func openTestStorePath(t *testing.T) (*store.Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	st := openUnmanaged(t, path)
	t.Cleanup(func() {
		if err := st.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	return st, path
}

// openTestStore opens a fresh database and closes it in t.Cleanup.
func openTestStore(t *testing.T) *store.Store {
	t.Helper()
	st, _ := openTestStorePath(t)
	return st
}

// openRaw opens a second, plain database/sql connection to the same file
// with the driver that store.go registers. Tests use it to look at tables
// no repository method exposes and to set up states that the repository
// cannot produce. Foreign keys are off on it; no test relies on them there.
func openRaw(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close raw db: %v", err)
		}
	})
	return db
}

// rawCount runs a "SELECT COUNT(*) ..." query and returns the number.
func rawCount(t *testing.T, db *sql.DB, query string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRowContext(t.Context(), query, args...).Scan(&n); err != nil {
		t.Fatalf("query %q: %v", query, err)
	}
	return n
}

// rawExec runs a statement on a raw connection.
func rawExec(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.ExecContext(t.Context(), query, args...); err != nil {
		t.Fatalf("exec %q: %v", query, err)
	}
}

// twoFiles is the default file list: a rar of 10 segments and a par2
// volume of 20 segments that is held back.
func twoFiles() []store.NewJobFile {
	return []store.NewJobFile{
		{Name: "movie.part1.rar", Kind: "rar", Segments: 10, SizeBytes: 7000},
		{Name: "movie.vol000+01.par2", Kind: "par2-volume", Segments: 20, SizeBytes: 14000, HeldBack: true},
	}
}

// newJobInput returns a NewJob with the default files and a small NZB.
func newJobInput(name string) store.NewJob {
	return store.NewJob{
		Name:   name,
		Dir:    name + ".dir",
		Source: store.SourceUpload,
		NZB:    []byte("<nzb>" + name + "</nzb>"),
		Files:  twoFiles(),
	}
}

// createJob stores a job built from newJobInput and fails the test on error.
func createJob(t *testing.T, st *store.Store, name string) store.Job {
	t.Helper()
	j, err := st.CreateJob(t.Context(), newJobInput(name))
	if err != nil {
		t.Fatalf("CreateJob(%q): %v", name, err)
	}
	return j
}

// jobFiles returns the files of a job and fails the test on error.
func jobFiles(t *testing.T, st *store.Store, jobID string) []store.JobFile {
	t.Helper()
	files, err := st.JobFiles(t.Context(), jobID)
	if err != nil {
		t.Fatalf("JobFiles(%q): %v", jobID, err)
	}
	return files
}

// queueNames returns the names of the queued jobs in queue order and
// reports an error for every job whose position is not its index.
func queueNames(t *testing.T, st *store.Store) []string {
	t.Helper()
	q, err := st.Queue(t.Context())
	if err != nil {
		t.Fatalf("Queue: %v", err)
	}
	names := make([]string, len(q))
	for i, j := range q {
		if j.Position != i {
			t.Errorf("Queue()[%d] (%s).Position = %d, want %d", i, j.Name, j.Position, i)
		}
		names[i] = j.Name
	}
	return names
}

// wantNames fails the test unless the queue holds exactly want, in order,
// with positions 0..n-1.
func wantNames(t *testing.T, st *store.Store, want ...string) {
	t.Helper()
	got := queueNames(t, st)
	if !slices.Equal(got, want) {
		t.Errorf("queue order = %v, want %v", got, want)
	}
}

// finishInput builds a HistoryEntry consistent with the stored job, so the
// test does not depend on whether the store takes name, category and size
// from the job or from the entry.
func finishInput(j store.Job, status store.JobState, finishedAt time.Time) store.HistoryEntry {
	return store.HistoryEntry{
		JobID:      j.ID,
		Name:       j.Name,
		Category:   j.Category,
		Status:     status,
		SizeBytes:  j.SizeBytes,
		FinishedAt: finishedAt,
		Duration:   95 * time.Second,
		OutputPath: "/data/complete/" + j.Name,
	}
}

// ptr returns a pointer to v.
func ptr[T any](v T) *T { return &v }
