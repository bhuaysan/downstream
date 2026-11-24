package store_test

import (
	"bytes"
	"context"
	"slices"
	"testing"

	"downstream/internal/store"
)

func wantBits(t *testing.T, what string, got store.Bitmap, segments int, set ...int) {
	t.Helper()
	want := bitmapOf(segments, set...)
	if !bytes.Equal(got, want) {
		t.Errorf("%s = % x, want % x (bits %v)", what, []byte(got), []byte(want), set)
	}
}

func TestSaveProgressFiles(t *testing.T) {
	st := openTestStore(t)
	j := createJob(t, st, "progress")
	files := jobFiles(t, st, j.ID)
	rar, par := files[0], files[1] // 10 and 20 segments

	// progress.go: "FileProgress replaces the stored state of one file."
	err := st.SaveProgress(t.Context(), store.Progress{Files: []store.FileProgress{{
		FileID: rar.ID, FileSize: 700, Done: bitmapOf(10, 0, 3, 9), Missing: bitmapOf(10, 1), Damaged: 2,
	}}})
	if err != nil {
		t.Fatalf("SaveProgress #1: %v", err)
	}
	got := jobFiles(t, st, j.ID)
	wantBits(t, "rar.Done", got[0].Done, 10, 0, 3, 9)
	wantBits(t, "rar.Missing", got[0].Missing, 10, 1)
	if got[0].FileSize != 700 || got[0].Damaged != 2 || got[0].Complete {
		t.Errorf("rar FileSize, Damaged, Complete = %d, %d, %v; want 700, 2, false", got[0].FileSize, got[0].Damaged, got[0].Complete)
	}
	// The other file is untouched.
	wantBits(t, "par.Done", got[1].Done, 20)
	if got[1].FileSize != 0 {
		t.Errorf("par.FileSize = %d, want 0", got[1].FileSize)
	}

	// A second checkpoint replaces the bitmaps, it does not merge them;
	// and FileSize 0 clears the stored size: the size is unknown again,
	// for example after the engine reset a file whose data was lost.
	err = st.SaveProgress(t.Context(), store.Progress{Files: []store.FileProgress{{
		FileID: rar.ID, FileSize: 0, Done: bitmapOf(10, 0, 1, 2, 4), Missing: bitmapOf(10), Damaged: 0, Complete: true,
	}}})
	if err != nil {
		t.Fatalf("SaveProgress #2: %v", err)
	}
	got = jobFiles(t, st, j.ID)
	wantBits(t, "rar.Done", got[0].Done, 10, 0, 1, 2, 4)
	wantBits(t, "rar.Missing", got[0].Missing, 10)
	if got[0].FileSize != 0 {
		t.Errorf("FileSize after FileSize 0 = %d, want 0 (cleared)", got[0].FileSize)
	}
	if got[0].Damaged != 0 || !got[0].Complete {
		t.Errorf("Damaged, Complete = %d, %v; want 0, true", got[0].Damaged, got[0].Complete)
	}

	// A non-zero FileSize sets the value.
	err = st.SaveProgress(t.Context(), store.Progress{Files: []store.FileProgress{
		{FileID: rar.ID, FileSize: 800, Done: bitmapOf(10, 0, 1, 2, 4), Missing: bitmapOf(10), Complete: true},
		{FileID: par.ID, FileSize: 5000, Done: bitmapOf(20, 19), Missing: bitmapOf(20, 0, 1)},
	}})
	if err != nil {
		t.Fatalf("SaveProgress #3: %v", err)
	}
	got = jobFiles(t, st, j.ID)
	if got[0].FileSize != 800 {
		t.Errorf("rar.FileSize = %d, want 800", got[0].FileSize)
	}
	if got[1].FileSize != 5000 {
		t.Errorf("par.FileSize = %d, want 5000", got[1].FileSize)
	}
	wantBits(t, "par.Done", got[1].Done, 20, 19)
	wantBits(t, "par.Missing", got[1].Missing, 20, 0, 1)
	if got[1].Complete {
		t.Error("par.Complete = true, want false")
	}
}

// A saved bitmap comes back in the byte layout the engine wrote, across
// the byte boundary, and does not alias the caller's slice.
func TestSaveProgressBitmapIsCopied(t *testing.T) {
	st := openTestStore(t)
	j := createJob(t, st, "copy")
	f := jobFiles(t, st, j.ID)[1] // 20 segments, 3 bytes

	done := bitmapOf(20, 7, 8, 15, 16)
	if err := st.SaveProgress(t.Context(), store.Progress{Files: []store.FileProgress{
		{FileID: f.ID, Done: done, Missing: store.NewBitmap(20)},
	}}); err != nil {
		t.Fatalf("SaveProgress: %v", err)
	}
	done.Set(0) // the caller keeps working on its bitmap
	got := jobFiles(t, st, j.ID)[1]
	wantBits(t, "Done", got.Done, 20, 7, 8, 15, 16)

	got.Done.Set(1) // and so does the caller of JobFiles
	again := jobFiles(t, st, j.ID)[1]
	wantBits(t, "Done on a second read", again.Done, 20, 7, 8, 15, 16)
}

func TestSaveProgressJobCounters(t *testing.T) {
	st := openTestStore(t)
	a := createJob(t, st, "a")
	b := createJob(t, st, "b")

	tests := []struct {
		name  string
		jobs  []store.JobProgress
		wantA store.JobProgress
		wantB store.JobProgress
	}{
		{
			"one job",
			[]store.JobProgress{{JobID: a.ID, DoneBytes: 1000, MissingArticles: 3}},
			store.JobProgress{DoneBytes: 1000, MissingArticles: 3}, store.JobProgress{},
		},
		{
			"both jobs, values are replaced not added",
			[]store.JobProgress{{JobID: a.ID, DoneBytes: 1500, MissingArticles: 4}, {JobID: b.ID, DoneBytes: 7, MissingArticles: 1}},
			store.JobProgress{DoneBytes: 1500, MissingArticles: 4}, store.JobProgress{DoneBytes: 7, MissingArticles: 1},
		},
		{
			"counters can go down again",
			[]store.JobProgress{{JobID: a.ID, DoneBytes: 0, MissingArticles: 0}},
			store.JobProgress{}, store.JobProgress{DoneBytes: 7, MissingArticles: 1},
		},
	}
	for _, tt := range tests {
		if err := st.SaveProgress(t.Context(), store.Progress{Jobs: tt.jobs}); err != nil {
			t.Fatalf("%s: SaveProgress: %v", tt.name, err)
		}
		for _, c := range []struct {
			job  store.Job
			want store.JobProgress
		}{{a, tt.wantA}, {b, tt.wantB}} {
			got := mustJob(t, st, c.job.ID)
			if got.DoneBytes != c.want.DoneBytes || got.MissingArticles != c.want.MissingArticles {
				t.Errorf("%s: job %s DoneBytes, MissingArticles = %d, %d; want %d, %d",
					tt.name, c.job.Name, got.DoneBytes, got.MissingArticles, c.want.DoneBytes, c.want.MissingArticles)
			}
		}
	}
}

// progress.go: "ServerUsage ... In Progress the values are deltas that
// SaveProgress adds to the stored totals; JobServers returns the totals."
func TestSaveProgressServerUsageAddsUp(t *testing.T) {
	st := openTestStore(t)
	a := createJob(t, st, "a")
	b := createJob(t, st, "b")

	// Server ids are inserted out of order to check the ordering of the result.
	checkpoints := [][]store.ServerUsage{
		{{JobID: a.ID, ServerID: "srv-b", Articles: 2, Bytes: 100}},
		{{JobID: a.ID, ServerID: "srv-b", Articles: 3, Bytes: 50}, {JobID: a.ID, ServerID: "srv-a", Articles: 1, Bytes: 10}},
		{{JobID: b.ID, ServerID: "srv-a", Articles: 9, Bytes: 900}},
		// The same row twice in one checkpoint adds up as well.
		{{JobID: a.ID, ServerID: "srv-a", Articles: 1, Bytes: 5}, {JobID: a.ID, ServerID: "srv-a", Articles: 1, Bytes: 5}},
		// Zero deltas change nothing.
		{{JobID: a.ID, ServerID: "srv-b"}},
	}
	for i, c := range checkpoints {
		if err := st.SaveProgress(t.Context(), store.Progress{Servers: c}); err != nil {
			t.Fatalf("checkpoint %d: SaveProgress: %v", i, err)
		}
	}

	gotA, err := st.JobServers(t.Context(), a.ID)
	if err != nil {
		t.Fatalf("JobServers(a): %v", err)
	}
	wantA := []store.ServerUsage{
		{JobID: a.ID, ServerID: "srv-a", Articles: 3, Bytes: 20},
		{JobID: a.ID, ServerID: "srv-b", Articles: 5, Bytes: 150},
	}
	if !slices.Equal(gotA, wantA) {
		t.Errorf("JobServers(a) = %+v, want %+v", gotA, wantA)
	}

	gotB, err := st.JobServers(t.Context(), b.ID)
	if err != nil {
		t.Fatalf("JobServers(b): %v", err)
	}
	wantB := []store.ServerUsage{{JobID: b.ID, ServerID: "srv-a", Articles: 9, Bytes: 900}}
	if !slices.Equal(gotB, wantB) {
		t.Errorf("JobServers(b) = %+v, want %+v", gotB, wantB)
	}
}

func TestJobServersEmpty(t *testing.T) {
	st := openTestStore(t)
	j := createJob(t, st, "none")
	got, err := st.JobServers(t.Context(), j.ID)
	if err != nil {
		t.Fatalf("JobServers: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("JobServers = %+v, want none", got)
	}
}

func TestSaveProgressEmpty(t *testing.T) {
	st := openTestStore(t)
	if err := st.SaveProgress(t.Context(), store.Progress{}); err != nil {
		t.Errorf("SaveProgress(empty): %v", err)
	}
}

// progress.go: "Rows of jobs or files that were deleted in the meantime are
// skipped without error."
func TestSaveProgressSkipsDeletedRows(t *testing.T) {
	st, path := openTestStorePath(t)
	raw := openRaw(t, path)

	gone := createJob(t, st, "gone")
	goneFiles := jobFiles(t, st, gone.ID)
	live := createJob(t, st, "live")
	liveFiles := jobFiles(t, st, live.ID)
	if err := st.DeleteJob(t.Context(), gone.ID); err != nil {
		t.Fatalf("DeleteJob: %v", err)
	}

	// One checkpoint that mixes rows of a deleted job (and of ids that never
	// existed) with rows of a live job: the live rows are written.
	err := st.SaveProgress(t.Context(), store.Progress{
		Files: []store.FileProgress{
			{FileID: goneFiles[0].ID, FileSize: 1, Done: bitmapOf(10, 1), Missing: bitmapOf(10)},
			{FileID: 987654, FileSize: 1, Done: bitmapOf(10, 1), Missing: bitmapOf(10)},
			{FileID: liveFiles[0].ID, FileSize: 42, Done: bitmapOf(10, 2), Missing: bitmapOf(10)},
		},
		Jobs: []store.JobProgress{
			{JobID: gone.ID, DoneBytes: 5, MissingArticles: 5},
			{JobID: "never-existed", DoneBytes: 5},
			{JobID: live.ID, DoneBytes: 77, MissingArticles: 2},
		},
		Servers: []store.ServerUsage{
			{JobID: gone.ID, ServerID: "srv", Articles: 1, Bytes: 1},
			{JobID: live.ID, ServerID: "srv", Articles: 4, Bytes: 40},
		},
	})
	if err != nil {
		t.Fatalf("SaveProgress with rows of deleted jobs: %v", err)
	}

	gotFiles := jobFiles(t, st, live.ID)
	wantBits(t, "live.Done", gotFiles[0].Done, 10, 2)
	if gotFiles[0].FileSize != 42 {
		t.Errorf("live FileSize = %d, want 42", gotFiles[0].FileSize)
	}
	if j := mustJob(t, st, live.ID); j.DoneBytes != 77 || j.MissingArticles != 2 {
		t.Errorf("live job DoneBytes, MissingArticles = %d, %d; want 77, 2", j.DoneBytes, j.MissingArticles)
	}
	usage, err := st.JobServers(t.Context(), live.ID)
	if err != nil {
		t.Fatalf("JobServers: %v", err)
	}
	if want := []store.ServerUsage{{JobID: live.ID, ServerID: "srv", Articles: 4, Bytes: 40}}; !slices.Equal(usage, want) {
		t.Errorf("JobServers(live) = %+v, want %+v", usage, want)
	}

	// Nothing was resurrected for the deleted job.
	for _, table := range []string{"job_servers", "jobs", "job_files"} {
		col := "job_id"
		if table == "jobs" {
			col = "id"
		}
		if n := rawCount(t, raw, "SELECT COUNT(*) FROM "+table+" WHERE "+col+" IN (?, ?)", gone.ID, "never-existed"); n != 0 {
			t.Errorf("%s has %d rows for deleted jobs, want 0", table, n)
		}
	}
	if n := rawCount(t, raw, "SELECT COUNT(*) FROM segments_done WHERE file_id IN (?, ?)", goneFiles[0].ID, 987654); n != 0 {
		t.Errorf("segments_done has %d rows for deleted files, want 0", n)
	}
}

// progress.go: "SaveProgress writes a checkpoint in one transaction." To
// make one part fail, a trigger on the raw connection raises an error for
// the write that the case names; the other parts must then not be visible.
func TestSaveProgressIsAllOrNothing(t *testing.T) {
	tests := []struct {
		name    string
		trigger string
	}{
		{
			"server usage fails",
			`CREATE TRIGGER fail_usage BEFORE INSERT ON job_servers BEGIN SELECT RAISE(ABORT, 'forced failure'); END`,
		},
		{
			"job counters fail",
			`CREATE TRIGGER fail_counters BEFORE UPDATE OF done_bytes ON jobs BEGIN SELECT RAISE(ABORT, 'forced failure'); END`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st, path := openTestStorePath(t)
			j := createJob(t, st, "atomic")
			f := jobFiles(t, st, j.ID)[0]

			// Baseline checkpoint, written before the trigger exists.
			if err := st.SaveProgress(t.Context(), store.Progress{
				Files:   []store.FileProgress{{FileID: f.ID, FileSize: 100, Done: bitmapOf(10, 0), Missing: bitmapOf(10)}},
				Jobs:    []store.JobProgress{{JobID: j.ID, DoneBytes: 10, MissingArticles: 1}},
				Servers: []store.ServerUsage{{JobID: j.ID, ServerID: "base", Articles: 1, Bytes: 10}},
			}); err != nil {
				t.Fatalf("baseline SaveProgress: %v", err)
			}

			rawExec(t, openRaw(t, path), tt.trigger)

			err := st.SaveProgress(t.Context(), store.Progress{
				Files:   []store.FileProgress{{FileID: f.ID, FileSize: 999, Done: bitmapOf(10, 0, 1, 2), Missing: bitmapOf(10, 5), Damaged: 3, Complete: true}},
				Jobs:    []store.JobProgress{{JobID: j.ID, DoneBytes: 9999, MissingArticles: 9}},
				Servers: []store.ServerUsage{{JobID: j.ID, ServerID: "new", Articles: 5, Bytes: 50}},
			})
			if err == nil {
				t.Fatal("SaveProgress succeeded although a write inside it failed")
			}

			gotFile := jobFiles(t, st, j.ID)[0]
			wantBits(t, "Done", gotFile.Done, 10, 0)
			wantBits(t, "Missing", gotFile.Missing, 10)
			if gotFile.FileSize != 100 || gotFile.Damaged != 0 || gotFile.Complete {
				t.Errorf("file FileSize, Damaged, Complete = %d, %d, %v; want the baseline 100, 0, false",
					gotFile.FileSize, gotFile.Damaged, gotFile.Complete)
			}
			if got := mustJob(t, st, j.ID); got.DoneBytes != 10 || got.MissingArticles != 1 {
				t.Errorf("job DoneBytes, MissingArticles = %d, %d; want the baseline 10, 1", got.DoneBytes, got.MissingArticles)
			}
			usage, err := st.JobServers(t.Context(), j.ID)
			if err != nil {
				t.Fatalf("JobServers: %v", err)
			}
			if want := []store.ServerUsage{{JobID: j.ID, ServerID: "base", Articles: 1, Bytes: 10}}; !slices.Equal(usage, want) {
				t.Errorf("JobServers = %+v, want only the baseline %+v", usage, want)
			}
		})
	}
}

func TestSaveProgressCancelledContext(t *testing.T) {
	st := openTestStore(t)
	j := createJob(t, st, "cancel")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err := st.SaveProgress(ctx, store.Progress{Jobs: []store.JobProgress{{JobID: j.ID, DoneBytes: 5}}})
	if err == nil {
		t.Fatal("SaveProgress with a cancelled context succeeded, want an error")
	}
	if got := mustJob(t, st, j.ID); got.DoneBytes != 0 {
		t.Errorf("DoneBytes = %d, want 0 (nothing written)", got.DoneBytes)
	}
}
