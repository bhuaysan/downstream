package store_test

import (
	"errors"
	"testing"
	"time"

	"downstream/internal/store"
)

// postproc.go: "RequeueJob puts a failed job back at the end of the queue
// for a retry (docs/postproc.md, "Retry"), in one transaction: it deletes
// the history row, sets state, the position, and clears FinishedAt,
// FailureReason, FailureOutput and OutputPath. With StateQueued (retry
// download) it also clears the missing bits ...; the done bits stay."
func TestRequeueJob(t *testing.T) {
	tests := []struct {
		name  string
		state store.JobState
		// clearsMissing is true for StateQueued (retry download).
		clearsMissing bool
	}{
		// postproc.md: download: state queued, missing bits cleared, done bits kept.
		{"retry download", store.StateQueued, true},
		// postproc.md: repair starts at verifying, extract at extracting; the
		// missing bits stay because nothing is downloaded again.
		{"retry repair", store.StateVerifying, false},
		{"retry extract", store.StateExtracting, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st, path := openTestStorePath(t)
			a := createJob(t, st, "A")
			failed := failedWithProgress(t, st, "B", baseTime)
			c := createJob(t, st, "C")
			wantNames(t, st, "A", "C")
			nzbBefore, err := st.JobNZB(t.Context(), failed.ID)
			if err != nil {
				t.Fatalf("JobNZB before requeue: %v", err)
			}
			filesBefore := jobFiles(t, st, failed.ID)

			got, err := st.RequeueJob(t.Context(), failed.ID, tt.state)
			if err != nil {
				t.Fatalf("RequeueJob: %v", err)
			}

			// The returned job.
			if got.ID != failed.ID || got.Name != "B" || got.Dir != failed.Dir || got.Category != "Default" {
				t.Errorf("RequeueJob returned %+v, want job B back", got)
			}
			if got.State != tt.state {
				t.Errorf("State = %q, want %q", got.State, tt.state)
			}
			if got.Position != 2 {
				t.Errorf("Position = %d, want 2 (end of the queue)", got.Position)
			}
			if !got.FinishedAt.IsZero() || got.FailureReason != "" || got.FailureOutput != "" || got.OutputPath != "" {
				t.Errorf("FinishedAt, FailureReason, FailureOutput, OutputPath not cleared: %+v", got)
			}
			stored := mustJob(t, st, failed.ID)
			if !sameJob(stored, got) {
				t.Errorf("Job() = %+v, want the returned %+v", stored, got)
			}

			// The queue: B is last, the others keep their places.
			wantNames(t, st, "A", "C", "B")
			if j := mustJob(t, st, a.ID); j.Position != 0 {
				t.Errorf("A.Position = %d, want 0", j.Position)
			}
			if j := mustJob(t, st, c.ID); j.Position != 1 {
				t.Errorf("C.Position = %d, want 1", j.Position)
			}
			if j := createJob(t, st, "D"); j.Position != 3 {
				t.Errorf("Position of a new job = %d, want 3", j.Position)
			}

			// The history row is gone.
			if _, n := readHistory(t, path, failed.ID); n != 0 {
				t.Errorf("history rows = %d, want 0", n)
			}
			if _, err := st.HistoryEntry(t.Context(), failed.ID); !errors.Is(err, store.ErrNotFound) {
				t.Errorf("HistoryEntry after requeue: error = %v, want ErrNotFound", err)
			}
			if p := mustListHistory(t, st, store.HistoryFilter{}); len(p.Items) != 0 || p.FailedCount != 0 {
				t.Errorf("history after requeue = %+v, want empty", p)
			}

			// The NZB is kept.
			nzb, err := st.JobNZB(t.Context(), failed.ID)
			if err != nil || string(nzb) != string(nzbBefore) {
				t.Errorf("JobNZB after requeue = %q, %v; want %q", nzb, err, nzbBefore)
			}

			// The files and bitmaps: done bits stay, missing bits go only for a download retry.
			files := jobFiles(t, st, failed.ID)
			if len(files) != 2 {
				t.Fatalf("JobFiles = %d files, want 2", len(files))
			}
			for i, f := range files {
				if f.ID != filesBefore[i].ID || f.Name != filesBefore[i].Name {
					t.Errorf("file %d = %s (id %d), want %s (id %d)", i, f.Name, f.ID, filesBefore[i].Name, filesBefore[i].ID)
				}
			}
			wantBits(t, "rar.Done", files[0].Done, 10, 0, 1, 2, 5)
			wantBits(t, "par2.Done", files[1].Done, 20, 0, 1)
			if tt.clearsMissing {
				wantBits(t, "rar.Missing", files[0].Missing, 10)
				wantBits(t, "par2.Missing", files[1].Missing, 20)
			} else {
				wantBits(t, "rar.Missing", files[0].Missing, 10, 3, 4)
				wantBits(t, "par2.Missing", files[1].Missing, 20, 7)
			}
		})
	}
}

func TestRequeueJobIntoEmptyQueue(t *testing.T) {
	st := openTestStore(t)
	failed := failedWithProgress(t, st, "only", baseTime)
	got, err := st.RequeueJob(t.Context(), failed.ID, store.StateQueued)
	if err != nil {
		t.Fatalf("RequeueJob: %v", err)
	}
	if got.Position != 0 {
		t.Errorf("Position = %d, want 0", got.Position)
	}
	wantNames(t, st, "only")
}

// Failed jobs requeued one after the other go to the end in call order.
func TestRequeueJobAppendsInCallOrder(t *testing.T) {
	st := openTestStore(t)
	createJob(t, st, "A")
	first := failedWithProgress(t, st, "first", baseTime)
	second := failedWithProgress(t, st, "second", baseTime.Add(time.Hour))
	createJob(t, st, "B")

	if _, err := st.RequeueJob(t.Context(), second.ID, store.StateQueued); err != nil {
		t.Fatalf("RequeueJob(second): %v", err)
	}
	wantNames(t, st, "A", "B", "second")
	if _, err := st.RequeueJob(t.Context(), first.ID, store.StateVerifying); err != nil {
		t.Fatalf("RequeueJob(first): %v", err)
	}
	wantNames(t, st, "A", "B", "second", "first")
}

// A job can fail and be retried again.
func TestRequeueJobCanFailAgain(t *testing.T) {
	st, path := openTestStorePath(t)
	failed := failedWithProgress(t, st, "again", baseTime)
	if _, err := st.RequeueJob(t.Context(), failed.ID, store.StateQueued); err != nil {
		t.Fatalf("RequeueJob: %v", err)
	}

	h := finishInput(failed, store.StateFailed, baseTime.Add(time.Hour))
	h.OutputPath = ""
	h.FailureReason = "Second failure."
	h.FailedStage = store.StateExtracting
	h.FailureOutput = "second output"
	if err := st.FinishJob(t.Context(), h); err != nil {
		t.Fatalf("FinishJob after requeue: %v", err)
	}
	row, n := readHistory(t, path, failed.ID)
	if n != 1 || row.failureReason != "Second failure." || row.failedStage != string(store.StateExtracting) {
		t.Errorf("history after the second failure: %d rows, %+v", n, row)
	}
	if e, err := st.HistoryEntry(t.Context(), failed.ID); err != nil || e.FailureOutput != "second output" {
		t.Errorf("HistoryEntry = %+v, %v; want FailureOutput \"second output\"", e, err)
	}
	if _, err := st.RequeueJob(t.Context(), failed.ID, store.StateExtracting); err != nil {
		t.Errorf("second RequeueJob: %v", err)
	}
}

// postproc.go: "A job that is not failed, or whose NZB was dropped:
// ErrConflict".
func TestRequeueJobConflicts(t *testing.T) {
	tests := []struct {
		name  string
		setup func(t *testing.T, st *store.Store, path string) store.Job
	}{
		{"queued job", func(t *testing.T, st *store.Store, _ string) store.Job {
			return createJob(t, st, "x")
		}},
		{"paused job", func(t *testing.T, st *store.Store, _ string) store.Job {
			in := newJobInput("x")
			in.Paused = true
			j, err := st.CreateJob(t.Context(), in)
			if err != nil {
				t.Fatalf("CreateJob: %v", err)
			}
			return j
		}},
		{"downloading job", func(t *testing.T, st *store.Store, _ string) store.Job {
			j := createJob(t, st, "x")
			if err := st.SetJobState(t.Context(), j.ID, store.StateDownloading, ""); err != nil {
				t.Fatalf("SetJobState: %v", err)
			}
			return j
		}},
		// docs/postproc.md: "Completed jobs cannot be retried (409)."
		{"completed job", func(t *testing.T, st *store.Store, _ string) store.Job {
			return createFinished(t, st, finishSpec{name: "x", at: baseTime})
		}},
		// postproc.go: the NZB of a failed job can be NULL (a job that failed
		// before M3 dropped it).
		{"failed job whose NZB was dropped", func(t *testing.T, st *store.Store, path string) store.Job {
			j := failedWithProgress(t, st, "x", baseTime)
			rawExec(t, openRaw(t, path), "UPDATE jobs SET nzb = NULL WHERE id = ?", j.ID)
			return j
		}},
	}
	for _, tt := range tests {
		for _, state := range []store.JobState{store.StateQueued, store.StateVerifying, store.StateExtracting} {
			t.Run(tt.name+" to "+string(state), func(t *testing.T) {
				st, path := openTestStorePath(t)
				j := tt.setup(t, st, path)
				filesBefore := jobFiles(t, st, j.ID)
				jobBefore := mustJob(t, st, j.ID)
				_, nBefore := readHistory(t, path, j.ID)

				_, err := st.RequeueJob(t.Context(), j.ID, state)
				if !errors.Is(err, store.ErrConflict) {
					t.Fatalf("RequeueJob: error = %v, want ErrConflict", err)
				}

				// Nothing changed.
				if got := mustJob(t, st, j.ID); !sameJob(got, jobBefore) {
					t.Errorf("job changed by the rejected requeue:\n got %+v\nwant %+v", got, jobBefore)
				}
				if _, n := readHistory(t, path, j.ID); n != nBefore {
					t.Errorf("history rows = %d, want %d", n, nBefore)
				}
				filesAfter := jobFiles(t, st, j.ID)
				for i := range filesBefore {
					if string(filesAfter[i].Done) != string(filesBefore[i].Done) || string(filesAfter[i].Missing) != string(filesBefore[i].Missing) {
						t.Errorf("bitmaps of file %d changed by the rejected requeue", i)
					}
				}
			})
		}
	}
}

func TestRequeueJobUnknown(t *testing.T) {
	st := openTestStore(t)
	createJob(t, st, "A")
	for _, state := range []store.JobState{store.StateQueued, store.StateVerifying, store.StateExtracting} {
		if _, err := st.RequeueJob(t.Context(), "nope", state); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("RequeueJob(unknown, %s): error = %v, want ErrNotFound", state, err)
		}
	}
	wantNames(t, st, "A")
}

// postproc.go: "state must be StateQueued, StateVerifying or
// StateExtracting." Any other state is an error, and the job is left as it
// was (a valid call afterwards still works).
func TestRequeueJobInvalidState(t *testing.T) {
	states := []store.JobState{
		store.StateDownloading, store.StateRepairing, store.StateCleaning,
		store.StateCompleted, store.StateFailed, store.StatePaused, "", "bogus",
	}
	for _, state := range states {
		t.Run("state "+string(state), func(t *testing.T) {
			st, path := openTestStorePath(t)
			j := failedWithProgress(t, st, "x", baseTime)

			if _, err := st.RequeueJob(t.Context(), j.ID, state); err == nil {
				t.Fatalf("RequeueJob(%q) succeeded, want an error", state)
			}
			if got := mustJob(t, st, j.ID); got.State != store.StateFailed || got.Position != -1 {
				t.Errorf("job after the rejected requeue = %+v, want it still failed and out of the queue", got)
			}
			if _, n := readHistory(t, path, j.ID); n != 1 {
				t.Errorf("history rows = %d, want 1", n)
			}
			files := jobFiles(t, st, j.ID)
			wantBits(t, "rar.Missing", files[0].Missing, 10, 3, 4)

			got, err := st.RequeueJob(t.Context(), j.ID, store.StateQueued)
			if err != nil {
				t.Fatalf("RequeueJob(queued) after the rejected call: %v", err)
			}
			if got.State != store.StateQueued {
				t.Errorf("State = %q, want queued", got.State)
			}
		})
	}
}

// postproc.go: "SetOutputPath saves the destination a job is being moved
// to, before cleaning moves anything, so a resumed cleaning reuses it."
func TestSetOutputPath(t *testing.T) {
	tests := []struct {
		name string
		path string
	}{
		{"absolute path", "/data/complete/Movies/The.Movie.2024"},
		{"path with spaces and unicode", "/data/complete/Hörbücher/Das Buch (2024)"},
		{"path with a counter suffix", "/data/complete/TV/Show.S01E01.2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := openTestStore(t)
			a := createJob(t, st, "A")
			b := createJob(t, st, "B")
			if err := st.SetJobState(t.Context(), a.ID, store.StateCleaning, ""); err != nil {
				t.Fatalf("SetJobState: %v", err)
			}

			if err := st.SetOutputPath(t.Context(), a.ID, tt.path); err != nil {
				t.Fatalf("SetOutputPath: %v", err)
			}
			got := mustJob(t, st, a.ID)
			if got.OutputPath != tt.path {
				t.Errorf("OutputPath = %q, want %q", got.OutputPath, tt.path)
			}
			// Nothing else changes: the job stays queued in the cleaning state.
			if got.State != store.StateCleaning || got.Position != 0 || got.Name != "A" {
				t.Errorf("job changed besides OutputPath: %+v", got)
			}
			if other := mustJob(t, st, b.ID); other.OutputPath != "" {
				t.Errorf("OutputPath of another job = %q, want empty", other.OutputPath)
			}
			wantNames(t, st, "A", "B")
		})
	}
}

func TestSetOutputPathOverwrites(t *testing.T) {
	st := openTestStore(t)
	j := createJob(t, st, "A")
	for _, p := range []string{"/data/complete/first", "/data/complete/second"} {
		if err := st.SetOutputPath(t.Context(), j.ID, p); err != nil {
			t.Fatalf("SetOutputPath(%q): %v", p, err)
		}
		if got := mustJob(t, st, j.ID); got.OutputPath != p {
			t.Errorf("OutputPath = %q, want %q", got.OutputPath, p)
		}
	}
}

func TestSetOutputPathUnknown(t *testing.T) {
	st := openTestStore(t)
	if err := st.SetOutputPath(t.Context(), "nope", "/data/complete/x"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("SetOutputPath(unknown): error = %v, want ErrNotFound", err)
	}
}
