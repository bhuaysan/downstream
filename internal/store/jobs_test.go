package store_test

import (
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"downstream/internal/store"
)

// sameJob reports whether two jobs hold the same data. Times are compared
// with Equal so the location and monotonic clock reading do not matter.
func sameJob(a, b store.Job) bool {
	if !a.AddedAt.Equal(b.AddedAt) || !a.StartedAt.Equal(b.StartedAt) || !a.FinishedAt.Equal(b.FinishedAt) {
		return false
	}
	a.AddedAt, b.AddedAt = time.Time{}, time.Time{}
	a.StartedAt, b.StartedAt = time.Time{}, time.Time{}
	a.FinishedAt, b.FinishedAt = time.Time{}, time.Time{}
	return a == b
}

func mustJob(t *testing.T, st *store.Store, id string) store.Job {
	t.Helper()
	j, err := st.Job(t.Context(), id)
	if err != nil {
		t.Fatalf("Job(%q): %v", id, err)
	}
	return j
}

func TestCreateJobAppendsToQueue(t *testing.T) {
	st := openTestStore(t)
	before := time.Now()

	ids := map[string]bool{}
	for i, name := range []string{"first", "second", "third"} {
		j := createJob(t, st, name)
		if j.ID == "" || ids[j.ID] {
			t.Fatalf("job id %q is empty or not unique", j.ID)
		}
		ids[j.ID] = true
		if j.Position != i {
			t.Errorf("%s: Position = %d, want %d", name, j.Position, i)
		}
	}
	wantNames(t, st, "first", "second", "third")

	j := mustJob(t, st, firstID(t, st))
	if j.AddedAt.Before(before.Add(-2*time.Second)) || j.AddedAt.After(time.Now().Add(2*time.Second)) {
		t.Errorf("AddedAt = %v, want about %v", j.AddedAt, before)
	}
	if j.AddedAt.Location() != time.UTC {
		t.Errorf("AddedAt location = %v, want UTC", j.AddedAt.Location())
	}
}

func firstID(t *testing.T, st *store.Store) string {
	t.Helper()
	q, err := st.Queue(t.Context())
	if err != nil || len(q) == 0 {
		t.Fatalf("Queue = %v, %v; want at least one job", q, err)
	}
	return q[0].ID
}

func TestCreateJobReturnsStoredJob(t *testing.T) {
	st := openTestStore(t)
	in := newJobInput("My.Show.S01E01")
	in.Source = store.SourceSearch
	in.Password = "rarpass"

	got, err := st.CreateJob(t.Context(), in)
	if err != nil {
		t.Fatalf("CreateJob: %v", err)
	}

	// jobs.go: "SizeBytes and TotalArticles are the sums over all files,
	// held-back files included."
	want := store.Job{
		ID: got.ID, Name: "My.Show.S01E01", Dir: "My.Show.S01E01.dir", Category: "Default",
		State: store.StateQueued, Position: 0, Source: store.SourceSearch, Password: "rarpass",
		SizeBytes: 7000 + 14000, TotalArticles: 10 + 20,
		AddedAt: got.AddedAt,
	}
	if !sameJob(got, want) {
		t.Errorf("CreateJob = %+v, want %+v", got, want)
	}
	if !got.StartedAt.IsZero() || !got.FinishedAt.IsZero() {
		t.Errorf("StartedAt = %v, FinishedAt = %v; want zero times", got.StartedAt, got.FinishedAt)
	}
	if got.AddedAt.IsZero() {
		t.Error("AddedAt is zero")
	}

	byID := mustJob(t, st, got.ID)
	if !sameJob(byID, got) {
		t.Errorf("Job() = %+v, want what CreateJob returned: %+v", byID, got)
	}
	q, err := st.Queue(t.Context())
	if err != nil {
		t.Fatalf("Queue: %v", err)
	}
	if len(q) != 1 || !sameJob(q[0], got) {
		t.Errorf("Queue() = %+v, want [%+v]", q, got)
	}
}

func TestCreateJobSums(t *testing.T) {
	tests := []struct {
		name         string
		files        []store.NewJobFile
		wantSize     int64
		wantArticles int
	}{
		{
			"one file",
			[]store.NewJobFile{{Name: "a.rar", Kind: "rar", Segments: 4, SizeBytes: 400}},
			400, 4,
		},
		{
			"held-back files count",
			[]store.NewJobFile{
				{Name: "a.rar", Kind: "rar", Segments: 4, SizeBytes: 400},
				{Name: "a.vol1.par2", Kind: "par2-volume", Segments: 6, SizeBytes: 600, HeldBack: true},
				{Name: "a.vol2.par2", Kind: "par2-volume", Segments: 8, SizeBytes: 800, HeldBack: true},
			},
			1800, 18,
		},
		{
			"large sizes do not overflow 32 bits",
			[]store.NewJobFile{
				{Name: "big1.rar", Kind: "rar", Segments: 1000, SizeBytes: 3_000_000_000},
				{Name: "big2.rar", Kind: "rar", Segments: 1000, SizeBytes: 3_000_000_000},
			},
			6_000_000_000, 2000,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := openTestStore(t)
			in := newJobInput("sums")
			in.Files = tt.files
			j, err := st.CreateJob(t.Context(), in)
			if err != nil {
				t.Fatalf("CreateJob: %v", err)
			}
			if j.SizeBytes != tt.wantSize || j.TotalArticles != tt.wantArticles {
				t.Errorf("SizeBytes, TotalArticles = %d, %d; want %d, %d", j.SizeBytes, j.TotalArticles, tt.wantSize, tt.wantArticles)
			}
			stored := mustJob(t, st, j.ID)
			if stored.SizeBytes != tt.wantSize || stored.TotalArticles != tt.wantArticles {
				t.Errorf("stored SizeBytes, TotalArticles = %d, %d; want %d, %d", stored.SizeBytes, stored.TotalArticles, tt.wantSize, tt.wantArticles)
			}
		})
	}
}

func TestCreateJobStateAndCategory(t *testing.T) {
	tests := []struct {
		name         string
		paused       bool
		category     string
		wantState    store.JobState
		wantCategory string
	}{
		{"queued by default", false, "", store.StateQueued, "Default"},
		// jobs.go: "Paused creates the job in state "paused" instead of "queued"."
		{"paused", true, "", store.StatePaused, "Default"},
		// jobs.go: "Category is a category name; "" means the Default category."
		{"empty category is Default", false, "", store.StateQueued, "Default"},
		{"explicit Default", false, "Default", store.StateQueued, "Default"},
		{"named category", false, "Movies", store.StateQueued, "Movies"},
		{"paused in named category", true, "Movies", store.StatePaused, "Movies"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st, path := openTestStorePath(t)
			rawExec(t, openRaw(t, path), "INSERT INTO categories (id, name) VALUES ('c-movies', 'Movies')")

			in := newJobInput("job")
			in.Paused = tt.paused
			in.Category = tt.category
			j, err := st.CreateJob(t.Context(), in)
			if err != nil {
				t.Fatalf("CreateJob: %v", err)
			}
			if j.State != tt.wantState || j.Category != tt.wantCategory {
				t.Errorf("State, Category = %q, %q; want %q, %q", j.State, j.Category, tt.wantState, tt.wantCategory)
			}
			// A paused job still has its place in the queue.
			if j.Position != 0 {
				t.Errorf("Position = %d, want 0", j.Position)
			}
			if got := mustJob(t, st, j.ID); got.State != tt.wantState || got.Category != tt.wantCategory {
				t.Errorf("stored State, Category = %q, %q; want %q, %q", got.State, got.Category, tt.wantState, tt.wantCategory)
			}
		})
	}
}

func TestCreateJobUnknownCategory(t *testing.T) {
	st, path := openTestStorePath(t)
	raw := openRaw(t, path)

	in := newJobInput("orphan")
	in.Category = "Nonexistent"
	_, err := st.CreateJob(t.Context(), in)
	if !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("CreateJob with unknown category: error = %v, want ErrNotFound", err)
	}

	// "nothing stored": no job, no files, no bitmaps.
	for _, table := range []string{"jobs", "job_files", "segments_done"} {
		if n := rawCount(t, raw, "SELECT COUNT(*) FROM "+table); n != 0 {
			t.Errorf("%s has %d rows after a failed CreateJob, want 0", table, n)
		}
	}
	if q, err := st.Queue(t.Context()); err != nil || len(q) != 0 {
		t.Errorf("Queue = %v, %v; want empty", q, err)
	}
	// The failed call must not have used up queue position 0.
	if j := createJob(t, st, "next"); j.Position != 0 {
		t.Errorf("Position of the next job = %d, want 0", j.Position)
	}
}

func TestQueueEmpty(t *testing.T) {
	st := openTestStore(t)
	q, err := st.Queue(t.Context())
	if err != nil {
		t.Fatalf("Queue: %v", err)
	}
	if len(q) != 0 {
		t.Errorf("Queue on a new database = %v, want empty", q)
	}
}

func TestJobUnknown(t *testing.T) {
	st := openTestStore(t)
	if _, err := st.Job(t.Context(), "nope"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("Job(unknown): error = %v, want ErrNotFound", err)
	}
}

func TestJobFiles(t *testing.T) {
	st := openTestStore(t)
	in := newJobInput("files")
	in.Files = []store.NewJobFile{
		{Name: "z-first.rar", Kind: "rar", Segments: 1, SizeBytes: 11},
		{Name: "a-second.rar", Kind: "rar", Segments: 8, SizeBytes: 22},
		{Name: "m-third.par2", Kind: "par2-index", Segments: 9, SizeBytes: 33},
		{Name: "b-fourth.vol0+1.par2", Kind: "par2-volume", Segments: 100, SizeBytes: 44, HeldBack: true},
		{Name: "empty.nfo", Kind: "other", Segments: 0, SizeBytes: 0},
	}
	j, err := st.CreateJob(t.Context(), in)
	if err != nil {
		t.Fatalf("CreateJob: %v", err)
	}

	got := jobFiles(t, st, j.ID)
	if len(got) != len(in.Files) {
		t.Fatalf("JobFiles returned %d files, want %d", len(got), len(in.Files))
	}
	seen := map[int64]bool{}
	for i, f := range got {
		want := in.Files[i]
		// jobs.go: "JobFiles returns the files of a job ordered by Index" (NZB
		// order, not name order).
		if f.Index != i {
			t.Errorf("file %d: Index = %d, want %d", i, f.Index, i)
		}
		if f.Name != want.Name || f.Kind != want.Kind || f.Segments != want.Segments ||
			f.SizeBytes != want.SizeBytes || f.HeldBack != want.HeldBack {
			t.Errorf("file %d = %+v, want fields of %+v", i, f, want)
		}
		if f.ID == 0 || seen[f.ID] {
			t.Errorf("file %d: ID %d is zero or reused", i, f.ID)
		}
		seen[f.ID] = true
		if f.FileSize != 0 || f.Complete || f.Damaged != 0 {
			t.Errorf("file %d: FileSize, Complete, Damaged = %d, %v, %d; want 0, false, 0", i, f.FileSize, f.Complete, f.Damaged)
		}
		// Both bitmaps have Segments bits, all clear.
		wantLen := len(store.NewBitmap(want.Segments))
		if len(f.Done) != wantLen || len(f.Missing) != wantLen {
			t.Errorf("file %d (%d segments): len(Done), len(Missing) = %d, %d; want %d", i, want.Segments, len(f.Done), len(f.Missing), wantLen)
		}
		if f.Done.Count() != 0 || f.Missing.Count() != 0 {
			t.Errorf("file %d: bitmaps are not zeroed: Done % x, Missing % x", i, []byte(f.Done), []byte(f.Missing))
		}
	}
}

func TestJobFilesUnknownJob(t *testing.T) {
	st := openTestStore(t)
	if _, err := st.JobFiles(t.Context(), "nope"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("JobFiles(unknown): error = %v, want ErrNotFound", err)
	}
}

func TestJobFilesAreSeparatePerJob(t *testing.T) {
	st := openTestStore(t)
	a := createJob(t, st, "a")
	b := createJob(t, st, "b")
	fa, fb := jobFiles(t, st, a.ID), jobFiles(t, st, b.ID)
	if len(fa) != 2 || len(fb) != 2 {
		t.Fatalf("file counts = %d, %d; want 2, 2", len(fa), len(fb))
	}
	if fa[0].ID == fb[0].ID || fa[1].ID == fb[1].ID {
		t.Error("two jobs share file ids")
	}
}

func gzipped(t *testing.T, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(data); err != nil {
		t.Fatalf("gzip write: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("gzip close: %v", err)
	}
	return buf.Bytes()
}

// jobs.go: "JobNZB returns the decompressed NZB" and, for a job added with
// an NZB that is itself gzip, still returns exactly what was given.
func TestJobNZB(t *testing.T) {
	big := []byte(strings.Repeat(`<segment bytes="750000" number="1">abc@example</segment>`+"\n", 5000))
	tests := []struct {
		name string
		nzb  []byte
	}{
		{"small document", []byte(`<?xml version="1.0"?><nzb></nzb>`)},
		{"large repetitive document", big},
		{"non-ASCII bytes and NUL", []byte("caf\xc3\xa9 \x00 \xff\xfe end")},
		{"input that is already gzip", nil}, // filled in below
	}
	tests[3].nzb = gzipped(t, []byte("<nzb>inner</nzb>"))

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := openTestStore(t)
			in := newJobInput("nzb")
			in.NZB = tt.nzb
			j, err := st.CreateJob(t.Context(), in)
			if err != nil {
				t.Fatalf("CreateJob: %v", err)
			}
			got, err := st.JobNZB(t.Context(), j.ID)
			if err != nil {
				t.Fatalf("JobNZB: %v", err)
			}
			if !bytes.Equal(got, tt.nzb) {
				t.Errorf("JobNZB returned %d bytes that differ from the %d bytes given", len(got), len(tt.nzb))
			}
		})
	}
}

func TestJobNZBStoredCompressed(t *testing.T) {
	st, path := openTestStorePath(t)
	big := []byte(strings.Repeat("<segment>0123456789</segment>\n", 20000))
	in := newJobInput("compressed")
	in.NZB = big
	j, err := st.CreateJob(t.Context(), in)
	if err != nil {
		t.Fatalf("CreateJob: %v", err)
	}
	var blob []byte
	if err := openRaw(t, path).QueryRowContext(t.Context(), "SELECT nzb FROM jobs WHERE id = ?", j.ID).Scan(&blob); err != nil {
		t.Fatalf("read nzb column: %v", err)
	}
	// 0001_init.sql: "gzip-compressed NZB".
	if len(blob) >= len(big)/10 {
		t.Errorf("stored NZB is %d bytes for %d bytes of repetitive input; it is not compressed", len(blob), len(big))
	}
	zr, err := gzip.NewReader(bytes.NewReader(blob))
	if err != nil {
		t.Fatalf("stored NZB is not gzip: %v", err)
	}
	if err := zr.Close(); err != nil {
		t.Errorf("close gzip reader: %v", err)
	}
}

func TestJobNZBUnknownJob(t *testing.T) {
	st := openTestStore(t)
	if _, err := st.JobNZB(t.Context(), "nope"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("JobNZB(unknown): error = %v, want ErrNotFound", err)
	}
}

func TestSetJobState(t *testing.T) {
	st, path := openTestStorePath(t)
	raw := openRaw(t, path)
	j := createJob(t, st, "states")

	// A change to anything but downloading does not set StartedAt.
	if err := st.SetJobState(t.Context(), j.ID, store.StatePaused, ""); err != nil {
		t.Fatalf("SetJobState(paused): %v", err)
	}
	got := mustJob(t, st, j.ID)
	if got.State != store.StatePaused || !got.StartedAt.IsZero() {
		t.Errorf("after paused: State, StartedAt = %q, %v; want paused, zero", got.State, got.StartedAt)
	}

	// jobs.go: "The first change to "downloading" sets StartedAt."
	before := time.Now()
	if err := st.SetJobState(t.Context(), j.ID, store.StateDownloading, ""); err != nil {
		t.Fatalf("SetJobState(downloading): %v", err)
	}
	got = mustJob(t, st, j.ID)
	if got.State != store.StateDownloading {
		t.Errorf("State = %q, want downloading", got.State)
	}
	if got.StartedAt.Before(before.Add(-2*time.Second)) || got.StartedAt.After(time.Now().Add(2*time.Second)) {
		t.Errorf("StartedAt = %v, want about %v", got.StartedAt, before)
	}
	if got.StartedAt.Location() != time.UTC {
		t.Errorf("StartedAt location = %v, want UTC", got.StartedAt.Location())
	}

	// Later changes keep it. Pin StartedAt to a time far in the past so that
	// "kept" and "reset to now" cannot be confused.
	old := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	rawExec(t, raw, "UPDATE jobs SET started_at = ? WHERE id = ?", old.Format(time.RFC3339), j.ID)
	for _, s := range []store.JobState{store.StatePaused, store.StateDownloading, store.StateVerifying} {
		if err := st.SetJobState(t.Context(), j.ID, s, ""); err != nil {
			t.Fatalf("SetJobState(%s): %v", s, err)
		}
		got = mustJob(t, st, j.ID)
		if got.State != s {
			t.Errorf("State = %q, want %q", got.State, s)
		}
		if !got.StartedAt.Equal(old) {
			t.Errorf("after %s: StartedAt = %v, want it kept at %v", s, got.StartedAt, old)
		}
	}
}

// jobs.go: "reason is stored as FailureReason when it is not empty."
func TestSetJobStateReason(t *testing.T) {
	st := openTestStore(t)
	j := createJob(t, st, "reason")

	if err := st.SetJobState(t.Context(), j.ID, store.StateDownloading, ""); err != nil {
		t.Fatalf("SetJobState: %v", err)
	}
	if got := mustJob(t, st, j.ID); got.FailureReason != "" {
		t.Errorf("FailureReason after an empty reason = %q, want empty", got.FailureReason)
	}

	if err := st.SetJobState(t.Context(), j.ID, store.StateFailed, "Not enough articles"); err != nil {
		t.Fatalf("SetJobState(failed): %v", err)
	}
	if got := mustJob(t, st, j.ID); got.State != store.StateFailed || got.FailureReason != "Not enough articles" {
		t.Errorf("State, FailureReason = %q, %q; want failed, %q", got.State, got.FailureReason, "Not enough articles")
	}

	// An empty reason does not overwrite the stored one.
	if err := st.SetJobState(t.Context(), j.ID, store.StateQueued, ""); err != nil {
		t.Fatalf("SetJobState(queued): %v", err)
	}
	if got := mustJob(t, st, j.ID); got.FailureReason != "Not enough articles" {
		t.Errorf("FailureReason after an empty reason = %q, want it kept", got.FailureReason)
	}
}

func TestSetJobStateUnknownJob(t *testing.T) {
	st := openTestStore(t)
	if err := st.SetJobState(t.Context(), "nope", store.StateDownloading, ""); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("SetJobState(unknown): error = %v, want ErrNotFound", err)
	}
}

// jobs.go: "MoveJob moves a queued job to position pos (clamped to the
// queue) and renumbers the others to 0..n-1." docs/api.md: "position 0 is
// next".
func TestMoveJob(t *testing.T) {
	tests := []struct {
		name string
		move string
		pos  int
		want []string
	}{
		{"to the front", "D", 0, []string{"D", "A", "B", "C"}},
		{"to the back", "A", 3, []string{"B", "C", "D", "A"}},
		{"to the middle, from the front", "A", 2, []string{"B", "C", "A", "D"}},
		{"to the middle, from the back", "D", 1, []string{"A", "D", "B", "C"}},
		{"one step down", "B", 2, []string{"A", "C", "B", "D"}},
		{"one step up", "C", 1, []string{"A", "C", "B", "D"}},
		{"same position in the middle", "B", 1, []string{"A", "B", "C", "D"}},
		{"same position at the front", "A", 0, []string{"A", "B", "C", "D"}},
		{"same position at the back", "D", 3, []string{"A", "B", "C", "D"}},
		{"beyond the end is clamped to the last place", "A", 99, []string{"B", "C", "D", "A"}},
		{"exactly one past the end is clamped", "B", 4, []string{"A", "C", "D", "B"}},
		{"negative is clamped to the front", "D", -5, []string{"D", "A", "B", "C"}},
		{"minus one is clamped to the front", "C", -1, []string{"C", "A", "B", "D"}},
		{"huge position is clamped", "B", int(^uint(0) >> 1), []string{"A", "C", "D", "B"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := openTestStore(t)
			byName := map[string]store.Job{}
			for _, n := range []string{"A", "B", "C", "D"} {
				byName[n] = createJob(t, st, n)
			}
			if err := st.MoveJob(t.Context(), byName[tt.move].ID, tt.pos); err != nil {
				t.Fatalf("MoveJob(%s, %d): %v", tt.move, tt.pos, err)
			}
			wantNames(t, st, tt.want...)

			// Job() agrees with Queue().
			for i, n := range tt.want {
				if got := mustJob(t, st, byName[n].ID); got.Position != i {
					t.Errorf("Job(%s).Position = %d, want %d", n, got.Position, i)
				}
			}
		})
	}
}

func TestMoveJobSequence(t *testing.T) {
	st := openTestStore(t)
	ids := map[string]string{}
	for _, n := range []string{"A", "B", "C", "D", "E"} {
		ids[n] = createJob(t, st, n).ID
	}
	steps := []struct {
		move string
		pos  int
		want []string
	}{
		{"E", 0, []string{"E", "A", "B", "C", "D"}},
		{"A", 4, []string{"E", "B", "C", "D", "A"}},
		{"C", 1, []string{"E", "C", "B", "D", "A"}},
		{"E", 4, []string{"C", "B", "D", "A", "E"}},
	}
	for _, s := range steps {
		if err := st.MoveJob(t.Context(), ids[s.move], s.pos); err != nil {
			t.Fatalf("MoveJob(%s, %d): %v", s.move, s.pos, err)
		}
		wantNames(t, st, s.want...)
	}
}

func TestMoveJobSingleJob(t *testing.T) {
	st := openTestStore(t)
	j := createJob(t, st, "only")
	for _, pos := range []int{-1, 0, 1, 10} {
		if err := st.MoveJob(t.Context(), j.ID, pos); err != nil {
			t.Fatalf("MoveJob(%d): %v", pos, err)
		}
		wantNames(t, st, "only")
	}
}

func TestMoveJobPausedJobKeepsState(t *testing.T) {
	st := openTestStore(t)
	createJob(t, st, "A")
	in := newJobInput("B")
	in.Paused = true
	b, err := st.CreateJob(t.Context(), in)
	if err != nil {
		t.Fatalf("CreateJob: %v", err)
	}
	if err := st.MoveJob(t.Context(), b.ID, 0); err != nil {
		t.Fatalf("MoveJob: %v", err)
	}
	wantNames(t, st, "B", "A")
	if got := mustJob(t, st, b.ID); got.State != store.StatePaused {
		t.Errorf("State after move = %q, want paused", got.State)
	}
}

func TestMoveJobErrors(t *testing.T) {
	st := openTestStore(t)
	a := createJob(t, st, "A")
	b := createJob(t, st, "B")
	createJob(t, st, "C")
	if err := st.FinishJob(t.Context(), finishInput(a, store.StateCompleted, baseTime)); err != nil {
		t.Fatalf("FinishJob: %v", err)
	}

	tests := []struct {
		name    string
		id      string
		wantErr error
	}{
		// jobs.go: "ErrConflict for a job that is no longer in the queue."
		{"finished job", a.ID, store.ErrConflict},
		{"unknown job", "nope", store.ErrNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := st.MoveJob(t.Context(), tt.id, 0); !errors.Is(err, tt.wantErr) {
				t.Errorf("MoveJob: error = %v, want %v", err, tt.wantErr)
			}
			// A failed move leaves the queue as it was.
			wantNames(t, st, "B", "C")
		})
	}
	if got := mustJob(t, st, b.ID); got.Position != 0 {
		t.Errorf("B.Position = %d, want 0", got.Position)
	}
}

func TestSetJobCategory(t *testing.T) {
	st, path := openTestStorePath(t)
	rawExec(t, openRaw(t, path), "INSERT INTO categories (id, name) VALUES ('c-movies', 'Movies')")
	j := createJob(t, st, "cat")

	tests := []struct {
		name     string
		id       string
		category string
		wantErr  error
		wantCat  string
	}{
		{"to another category", j.ID, "Movies", nil, "Movies"},
		{"unknown category leaves the job alone", j.ID, "Nope", store.ErrNotFound, "Movies"},
		{"unknown job", "nope", "Default", store.ErrNotFound, "Movies"},
		{"back to Default", j.ID, "Default", nil, "Default"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := st.SetJobCategory(t.Context(), tt.id, tt.category)
			if !errors.Is(err, tt.wantErr) || (tt.wantErr == nil && err != nil) {
				t.Fatalf("SetJobCategory: error = %v, want %v", err, tt.wantErr)
			}
			if got := mustJob(t, st, j.ID); got.Category != tt.wantCat {
				t.Errorf("Category = %q, want %q", got.Category, tt.wantCat)
			}
		})
	}
}

// jobs.go: "DeleteJob ... closes the gap in the queue positions."
func TestDeleteJobClosesGap(t *testing.T) {
	tests := []struct {
		name   string
		delete string
		want   []string
	}{
		{"first", "A", []string{"B", "C", "D"}},
		{"middle", "B", []string{"A", "C", "D"}},
		{"last", "D", []string{"A", "B", "C"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := openTestStore(t)
			ids := map[string]string{}
			for _, n := range []string{"A", "B", "C", "D"} {
				ids[n] = createJob(t, st, n).ID
			}
			if err := st.DeleteJob(t.Context(), ids[tt.delete]); err != nil {
				t.Fatalf("DeleteJob: %v", err)
			}
			wantNames(t, st, tt.want...)

			if _, err := st.Job(t.Context(), ids[tt.delete]); !errors.Is(err, store.ErrNotFound) {
				t.Errorf("Job after delete: error = %v, want ErrNotFound", err)
			}
			if _, err := st.JobFiles(t.Context(), ids[tt.delete]); !errors.Is(err, store.ErrNotFound) {
				t.Errorf("JobFiles after delete: error = %v, want ErrNotFound", err)
			}
			if _, err := st.JobNZB(t.Context(), ids[tt.delete]); !errors.Is(err, store.ErrNotFound) {
				t.Errorf("JobNZB after delete: error = %v, want ErrNotFound", err)
			}

			// The next job goes to the end of the renumbered queue.
			next := createJob(t, st, "E")
			if next.Position != 3 {
				t.Errorf("Position of a new job = %d, want 3", next.Position)
			}
		})
	}
}

func TestDeleteJobUnknown(t *testing.T) {
	st := openTestStore(t)
	createJob(t, st, "A")
	if err := st.DeleteJob(t.Context(), "nope"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("DeleteJob(unknown): error = %v, want ErrNotFound", err)
	}
	wantNames(t, st, "A")
}

func TestDeleteJobFinishedLeavesQueueAlone(t *testing.T) {
	st, path := openTestStorePath(t)
	a := createJob(t, st, "A")
	createJob(t, st, "B")
	if err := st.FinishJob(t.Context(), finishInput(a, store.StateCompleted, baseTime)); err != nil {
		t.Fatalf("FinishJob: %v", err)
	}
	wantNames(t, st, "B")

	if err := st.DeleteJob(t.Context(), a.ID); err != nil {
		t.Fatalf("DeleteJob(finished): %v", err)
	}
	wantNames(t, st, "B")
	if _, err := st.Job(t.Context(), a.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("Job after delete: error = %v, want ErrNotFound", err)
	}
	// jobs.go: "removes a job and everything that belongs to it, history included".
	if n := rawCount(t, openRaw(t, path), "SELECT COUNT(*) FROM history WHERE job_id = ?", a.ID); n != 0 {
		t.Errorf("history rows after delete = %d, want 0", n)
	}
}

func TestSetFileHeldBack(t *testing.T) {
	st := openTestStore(t)
	j := createJob(t, st, "held")
	files := jobFiles(t, st, j.ID)
	rar, par := files[0], files[1]
	if rar.HeldBack || !par.HeldBack {
		t.Fatalf("initial HeldBack = %v, %v; want false, true", rar.HeldBack, par.HeldBack)
	}

	steps := []struct {
		name     string
		fileID   int64
		heldBack bool
	}{
		{"release the held-back volume", par.ID, false},
		{"hold it back again", par.ID, true},
		{"hold back a data file", rar.ID, true},
		{"release it", rar.ID, false},
	}
	want := map[int64]bool{rar.ID: false, par.ID: true}
	for _, s := range steps {
		if err := st.SetFileHeldBack(t.Context(), s.fileID, s.heldBack); err != nil {
			t.Fatalf("%s: SetFileHeldBack: %v", s.name, err)
		}
		want[s.fileID] = s.heldBack
		for _, f := range jobFiles(t, st, j.ID) {
			if f.HeldBack != want[f.ID] {
				t.Errorf("%s: %s HeldBack = %v, want %v", s.name, f.Name, f.HeldBack, want[f.ID])
			}
		}
	}
}

func TestQueueIncludesEveryStateButFinished(t *testing.T) {
	st := openTestStore(t)
	var ids []string
	for i := range 4 {
		ids = append(ids, createJob(t, st, fmt.Sprintf("j%d", i)).ID)
	}
	for i, s := range []store.JobState{store.StateDownloading, store.StatePaused, store.StateVerifying} {
		if err := st.SetJobState(t.Context(), ids[i], s, ""); err != nil {
			t.Fatalf("SetJobState: %v", err)
		}
	}
	if err := st.FinishJob(t.Context(), finishInput(mustJob(t, st, ids[3]), store.StateFailed, baseTime)); err != nil {
		t.Fatalf("FinishJob: %v", err)
	}
	wantNames(t, st, "j0", "j1", "j2")
}
