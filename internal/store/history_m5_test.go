package store_test

// M5 T3 contract fixes in the store (docs/ui-integration.md, "Contract
// gaps" C4 and G5): HistoryEntry.Damaged and StageTiming.Open.

import (
	"testing"
	"time"

	"downstream/internal/store"
)

// m5SetDamaged saves a checkpoint that sets the damaged counter of each file
// of the job (by index in the file list). The bitmaps are saved as stored.
func m5SetDamaged(t *testing.T, st *store.Store, jobID string, damaged []int) {
	t.Helper()
	files := jobFiles(t, st, jobID)
	if len(files) != len(damaged) {
		t.Fatalf("job %s has %d files, the test sets %d counters", jobID, len(files), len(damaged))
	}
	var p store.Progress
	for i, f := range files {
		p.Files = append(p.Files, store.FileProgress{
			FileID:   f.ID,
			FileSize: f.FileSize,
			Done:     f.Done,
			Missing:  f.Missing,
			Damaged:  damaged[i],
			Complete: f.Complete,
		})
	}
	if err := st.SaveProgress(t.Context(), p); err != nil {
		t.Fatalf("SaveProgress: %v", err)
	}
}

// store/history.go HistoryEntry.Damaged: "whether a delivered segment of the
// job was damaged (job_files.damaged_segments). Read by HistoryEntry and
// ListHistory." docs/ui-integration.md C4: any file of the job counts.
func TestHistoryEntryDamaged(t *testing.T) {
	tests := []struct {
		name string
		// damaged is the counter of each of the two default files.
		damaged []int
		status  store.JobState
		want    bool
	}{
		{name: "no damaged segment, failed", damaged: []int{0, 0}, status: store.StateFailed, want: false},
		{name: "damaged segment in the first file", damaged: []int{1, 0}, status: store.StateFailed, want: true},
		// The sum is not just the first file's counter.
		{name: "damaged segment in the last file only", damaged: []int{0, 3}, status: store.StateFailed, want: true},
		{name: "damaged segments in both files", damaged: []int{2, 5}, status: store.StateFailed, want: true},
		{name: "damaged segment, completed job", damaged: []int{0, 1}, status: store.StateCompleted, want: true},
		{name: "no damaged segment, completed job", damaged: []int{0, 0}, status: store.StateCompleted, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := openTestStore(t)
			// A second job with the opposite answer must not leak into
			// this one: Damaged is per job.
			other := createFinished(t, st, finishSpec{name: "other", status: store.StateFailed, at: baseTime})
			m5SetDamaged(t, st, other.ID, []int{4, 4})
			j := createJob(t, st, "subject")
			m5SetDamaged(t, st, j.ID, tt.damaged)
			h := finishInput(j, tt.status, baseTime.Add(time.Hour))
			if tt.status == store.StateFailed {
				h.OutputPath = ""
				h.FailureReason = "It failed."
				h.FailedStage = store.StateVerifying
			}
			if err := st.FinishJob(t.Context(), h); err != nil {
				t.Fatalf("FinishJob: %v", err)
			}

			got, err := st.HistoryEntry(t.Context(), j.ID)
			if err != nil {
				t.Fatalf("HistoryEntry: %v", err)
			}
			if got.Damaged != tt.want {
				t.Errorf("HistoryEntry.Damaged = %v, want %v", got.Damaged, tt.want)
			}

			page := mustListHistory(t, st, store.HistoryFilter{})
			var found bool
			for _, e := range page.Items {
				switch e.JobID {
				case j.ID:
					found = true
					if e.Damaged != tt.want {
						t.Errorf("ListHistory item Damaged = %v, want %v", e.Damaged, tt.want)
					}
				case other.ID:
					if !e.Damaged {
						t.Errorf("ListHistory item of the other job: Damaged = false, want true")
					}
				}
			}
			if !found {
				t.Fatalf("ListHistory has no item for job %s", j.ID)
			}
		})
	}
}

// store/history.go HistoryEntry.Damaged: "FinishJob ignores it". The value
// is read from job_files, so a value passed in must not be stored.
func TestFinishJobIgnoresDamagedInput(t *testing.T) {
	st := openTestStore(t)
	j := createJob(t, st, "ignored")
	h := finishInput(j, store.StateCompleted, baseTime)
	h.Damaged = true
	if err := st.FinishJob(t.Context(), h); err != nil {
		t.Fatalf("FinishJob: %v", err)
	}
	got, err := st.HistoryEntry(t.Context(), j.ID)
	if err != nil {
		t.Fatalf("HistoryEntry: %v", err)
	}
	if got.Damaged {
		t.Error("HistoryEntry.Damaged = true for a job without damaged segments; FinishJob must ignore the field")
	}
}

// history.go StageTiming.Open: "the stage has no saved duration yet: it is
// running, or it is the terminal stage (completed or failed) that nothing
// closes." docs/ui-integration.md G5: a closed stage of 0 s must be told
// apart from a running one.
func TestStageOpen(t *testing.T) {
	st := openTestStore(t)
	j := createJob(t, st, "open-stages")
	t0 := baseTime
	steps := []struct {
		stage store.JobState
		at    time.Time
		// wantOpen is Open of each stage after this step.
		wantOpen []bool
		// wantDur is Duration of each stage after this step.
		wantDur []time.Duration
	}{
		{store.StateDownloading, t0, []bool{true}, []time.Duration{0}},
		// Started at the same instant: downloading closes with 0 s.
		{store.StateVerifying, t0, []bool{false, true}, []time.Duration{0, 0}},
		{store.StateExtracting, t0.Add(4 * time.Second), []bool{false, false, true}, []time.Duration{0, 4 * time.Second, 0}},
		// The terminal stage closes the one before and stays open itself.
		{store.StateCompleted, t0.Add(10 * time.Second), []bool{false, false, false, true}, []time.Duration{0, 4 * time.Second, 6 * time.Second, 0}},
	}
	for _, s := range steps {
		if err := st.StartStage(t.Context(), j.ID, s.stage, s.at); err != nil {
			t.Fatalf("StartStage(%s): %v", s.stage, err)
		}
		got, err := st.JobStages(t.Context(), j.ID)
		if err != nil {
			t.Fatalf("JobStages after %s: %v", s.stage, err)
		}
		if len(got) != len(s.wantOpen) {
			t.Fatalf("after %s: JobStages = %+v, want %d stages", s.stage, got, len(s.wantOpen))
		}
		for i := range got {
			if got[i].Open != s.wantOpen[i] {
				t.Errorf("after %s: stage %d (%s) Open = %v, want %v", s.stage, i, got[i].Stage, got[i].Open, s.wantOpen[i])
			}
			if d := got[i].Duration - s.wantDur[i]; d < -time.Millisecond || d > time.Millisecond {
				t.Errorf("after %s: stage %d (%s) Duration = %v, want %v", s.stage, i, got[i].Stage, got[i].Duration, s.wantDur[i])
			}
		}
	}
}

// Open is decided by the saved duration, not by its value: a stage that was
// closed with 0 s and one that was never closed both have Duration 0.
func TestStageOpenSameInstantClosesWithZero(t *testing.T) {
	st := openTestStore(t)
	j := createJob(t, st, "same-instant")
	for _, stage := range []store.JobState{store.StateDownloading, store.StateVerifying} {
		if err := st.StartStage(t.Context(), j.ID, stage, baseTime); err != nil {
			t.Fatalf("StartStage(%s): %v", stage, err)
		}
	}
	got, err := st.JobStages(t.Context(), j.ID)
	if err != nil {
		t.Fatalf("JobStages: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("JobStages = %+v, want 2 stages", got)
	}
	if got[0].Open || got[0].Duration != 0 {
		t.Errorf("closed stage = %+v, want Duration 0 and Open false", got[0])
	}
	if !got[1].Open || got[1].Duration != 0 {
		t.Errorf("running stage = %+v, want Duration 0 and Open true", got[1])
	}
}
