package store_test

import (
	"testing"
	"time"

	"downstream/internal/store"
)

// postproc.go RequeueJob: "clears StartedAt, FinishedAt, FailureReason,
// FailureOutput and OutputPath: the retry is a new run, and SetJobState sets
// StartedAt again when it starts." The failed job had a start (it went
// through downloading), so a kept StartedAt would make the retry's history
// duration count from the first run.
func TestRequeueJobClearsStartedAt(t *testing.T) {
	tests := []struct {
		name  string
		state store.JobState
	}{
		// postproc.md "Retry": download -> queued, repair -> verifying, extract -> extracting.
		{"retry download", store.StateQueued},
		{"retry repair", store.StateVerifying},
		{"retry extract", store.StateExtracting},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := openTestStore(t)
			failed := failedWithProgress(t, st, "started", baseTime)
			if before := mustJob(t, st, failed.ID); before.StartedAt.IsZero() {
				t.Fatalf("precondition: the failed job has no StartedAt")
			}

			got, err := st.RequeueJob(t.Context(), failed.ID, tt.state)
			if err != nil {
				t.Fatalf("RequeueJob: %v", err)
			}
			if !got.StartedAt.IsZero() {
				t.Errorf("returned StartedAt = %v, want the zero time (the retry is a new run)", got.StartedAt)
			}
			if stored := mustJob(t, st, failed.ID); !stored.StartedAt.IsZero() {
				t.Errorf("stored StartedAt = %v, want the zero time", stored.StartedAt)
			}
		})
	}
}

// After RequeueJob cleared StartedAt, the first change to an active state
// of the retried run sets it to now (jobs.go SetJobState).
func TestRequeueJobThenSetJobStateStartsTheRunAgain(t *testing.T) {
	st := openTestStore(t)
	failed := failedWithProgress(t, st, "again", baseTime)
	first := mustJob(t, st, failed.ID).StartedAt
	if _, err := st.RequeueJob(t.Context(), failed.ID, store.StateVerifying); err != nil {
		t.Fatalf("RequeueJob: %v", err)
	}
	// The clock must have moved since the first run's start.
	time.Sleep(5 * time.Millisecond)
	if err := st.SetJobState(t.Context(), failed.ID, store.StateRepairing, ""); err != nil {
		t.Fatalf("SetJobState(repairing): %v", err)
	}
	got := mustJob(t, st, failed.ID).StartedAt
	if got.IsZero() || !got.After(first) {
		t.Errorf("StartedAt after the retried run started = %v, want a time after the first run's %v", got, first)
	}
}

// jobs.go SetJobState: "The first change to an active state (downloading,
// verifying, repairing, extracting, cleaning) sets StartedAt: a retried job
// may start its run in a post-processing state."
func TestSetJobStateFirstActiveStateSetsStartedAt(t *testing.T) {
	active := []store.JobState{
		store.StateDownloading, store.StateVerifying, store.StateRepairing,
		store.StateExtracting, store.StateCleaning,
	}
	for _, first := range active {
		t.Run("first change to "+string(first), func(t *testing.T) {
			st, path := openTestStorePath(t)
			raw := openRaw(t, path)
			j := createJob(t, st, "active")
			if !mustJob(t, st, j.ID).StartedAt.IsZero() {
				t.Fatalf("precondition: a new job has a StartedAt")
			}

			before := time.Now()
			if err := st.SetJobState(t.Context(), j.ID, first, ""); err != nil {
				t.Fatalf("SetJobState(%s): %v", first, err)
			}
			got := mustJob(t, st, j.ID)
			if got.State != first {
				t.Errorf("State = %q, want %q", got.State, first)
			}
			if got.StartedAt.Before(before.Add(-2*time.Second)) || got.StartedAt.After(time.Now().Add(2*time.Second)) {
				t.Errorf("StartedAt = %v, want about %v", got.StartedAt, before)
			}
			if got.StartedAt.Location() != time.UTC {
				t.Errorf("StartedAt location = %v, want UTC", got.StartedAt.Location())
			}

			// A later change to any other active state keeps it. Pin it far in
			// the past so that "kept" and "reset to now" cannot be confused.
			old := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
			rawExec(t, raw, "UPDATE jobs SET started_at = ? WHERE id = ?", old.Format(time.RFC3339), j.ID)
			for _, next := range active {
				if next == first {
					continue
				}
				if err := st.SetJobState(t.Context(), j.ID, next, ""); err != nil {
					t.Fatalf("SetJobState(%s): %v", next, err)
				}
				if got := mustJob(t, st, j.ID); !got.StartedAt.Equal(old) {
					t.Errorf("after %s then %s: StartedAt = %v, want it kept at %v", first, next, got.StartedAt, old)
				}
			}
		})
	}
}

// SetJobState: states that are not active (paused, queued) do not start the
// run; the first active state after them does.
func TestSetJobStateInactiveStatesDoNotSetStartedAt(t *testing.T) {
	for _, s := range []store.JobState{store.StatePaused, store.StateQueued} {
		t.Run(string(s), func(t *testing.T) {
			st := openTestStore(t)
			j := createJob(t, st, "inactive")
			if err := st.SetJobState(t.Context(), j.ID, s, ""); err != nil {
				t.Fatalf("SetJobState(%s): %v", s, err)
			}
			if got := mustJob(t, st, j.ID); got.State != s || !got.StartedAt.IsZero() {
				t.Errorf("after %s: State, StartedAt = %q, %v; want %q, zero", s, got.State, got.StartedAt, s)
			}
			if err := st.SetJobState(t.Context(), j.ID, store.StateExtracting, ""); err != nil {
				t.Fatalf("SetJobState(extracting): %v", err)
			}
			if got := mustJob(t, st, j.ID); got.StartedAt.IsZero() {
				t.Errorf("StartedAt after the first active state = zero, want it set")
			}
		})
	}
}
