package store_test

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"downstream/internal/store"
)

// 0004_pause_reason.sql adds jobs.pause_reason to an existing database
// (user_version 3) without touching its rows, and Queue and Job carry it.
// The version-3 file is made by dropping the column again, and what 0005
// and 0006 added, which leaves the schema exactly as 0001 to 0003 created
// it.
func TestMigration0004UpgradesExistingDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v3.db")
	st := openUnmanaged(t, path)
	job := createJob(t, st, "before.upgrade")
	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	raw := openRaw(t, path)
	for _, q := range []string{
		"DROP TABLE job_stats",
		"DROP TABLE indexer_usage",
		"ALTER TABLE jobs DROP COLUMN indexer",
		"DROP TABLE server_usage",
		"ALTER TABLE servers DROP COLUMN quota_bytes",
		"ALTER TABLE servers DROP COLUMN quota_used_bytes",
		"ALTER TABLE jobs DROP COLUMN pause_reason",
		"PRAGMA user_version = 3",
	} {
		if _, err := raw.ExecContext(t.Context(), q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("close raw: %v", err)
	}

	st2 := openUnmanaged(t, path)
	t.Cleanup(func() {
		if err := st2.Close(); err != nil {
			t.Errorf("Close (after upgrade): %v", err)
		}
	})
	if v := userVersion(t, openRaw(t, path)); v != 6 {
		t.Errorf("user_version after upgrade = %d, want 6 (0005_server_usage and 0006_stats run after 0004)", v)
	}
	got, err := st2.Job(t.Context(), job.ID)
	if err != nil {
		t.Fatalf("Job after upgrade: %v", err)
	}
	if got.Name != job.Name || got.PauseReason != "" {
		t.Errorf("job after upgrade = name %q, pause reason %q; want %q and empty", got.Name, got.PauseReason, job.Name)
	}

	const reason = "The folder of this job was removed from the disk."
	if _, err := openRaw(t, path).ExecContext(t.Context(),
		"UPDATE jobs SET state = 'paused', pause_reason = ? WHERE id = ?", reason, job.ID); err != nil {
		t.Fatalf("set pause_reason: %v", err)
	}
	if got, err := st2.Job(t.Context(), job.ID); err != nil || got.PauseReason != reason {
		t.Errorf("Job PauseReason = %q (err %v), want %q", got.PauseReason, err, reason)
	}
	queue, err := st2.Queue(t.Context())
	if err != nil {
		t.Fatalf("Queue: %v", err)
	}
	if len(queue) != 1 || queue[0].PauseReason != reason {
		t.Errorf("Queue = %+v, want one job with PauseReason %q", queue, reason)
	}
}

const (
	// pauseReasonText is a reason the engine would save.
	pauseReasonText = "The folder of this job was removed from the disk."
	// pauseReasonOther is a second reason, to tell a replaced reason from an old one.
	pauseReasonOther = "A file of this job was removed, replaced or not completely saved on disk."
)

// setPausedRaw puts a job into the paused state with a reason through a raw
// connection, so a test of the clearing rules does not depend on
// PauseJobWithReason.
func setPausedRaw(t *testing.T, db *sql.DB, id, reason string) {
	t.Helper()
	rawExec(t, db, "UPDATE jobs SET state = 'paused', pause_reason = ? WHERE id = ?", reason, id)
}

// pauseReasonOf returns the PauseReason that Job reports.
func pauseReasonOf(t *testing.T, st *store.Store, id string) string {
	t.Helper()
	j, err := st.Job(t.Context(), id)
	if err != nil {
		t.Fatalf("Job(%s): %v", id, err)
	}
	return j.PauseReason
}

// queueJob returns the job with id from Queue.
func queueJob(t *testing.T, st *store.Store, id string) store.Job {
	t.Helper()
	q, err := st.Queue(t.Context())
	if err != nil {
		t.Fatalf("Queue: %v", err)
	}
	for _, j := range q {
		if j.ID == id {
			return j
		}
	}
	t.Fatalf("job %s is not in the queue %+v", id, q)
	return store.Job{}
}

// jobs.go PauseJobWithReason: "sets State to paused and PauseReason to
// reason in one statement ... Position, FailureReason and StartedAt stay as
// they are." Queue and Job both report the result. The job is in the middle
// of a three-job queue and has started (StartedAt) and a failure reason, so
// a statement that resets any of them is seen.
func TestPauseJobWithReasonSetsStateAndReason(t *testing.T) {
	st := openTestStore(t)
	first := createJob(t, st, "pause.first")
	mid := createJob(t, st, "pause.mid")
	last := createJob(t, st, "pause.last")
	if err := st.SetJobState(t.Context(), mid.ID, store.StateDownloading, "earlier warning"); err != nil {
		t.Fatalf("SetJobState downloading: %v", err)
	}
	before, err := st.Job(t.Context(), mid.ID)
	if err != nil {
		t.Fatalf("Job: %v", err)
	}
	if before.StartedAt.IsZero() || before.FailureReason != "earlier warning" {
		t.Fatalf("setup: StartedAt %v, FailureReason %q; want a start time and the reason", before.StartedAt, before.FailureReason)
	}

	if err := st.PauseJobWithReason(t.Context(), mid.ID, pauseReasonText); err != nil {
		t.Fatalf("PauseJobWithReason: %v", err)
	}

	byJob, err := st.Job(t.Context(), mid.ID)
	if err != nil {
		t.Fatalf("Job after pause: %v", err)
	}
	byQueue := queueJob(t, st, mid.ID)
	for name, got := range map[string]store.Job{"Job": byJob, "Queue": byQueue} {
		if got.State != store.StatePaused {
			t.Errorf("%s: State = %q, want paused", name, got.State)
		}
		if got.PauseReason != pauseReasonText {
			t.Errorf("%s: PauseReason = %q, want %q", name, got.PauseReason, pauseReasonText)
		}
		if got.Position != before.Position {
			t.Errorf("%s: Position = %d, want %d (unchanged)", name, got.Position, before.Position)
		}
		if got.FailureReason != before.FailureReason {
			t.Errorf("%s: FailureReason = %q, want %q (unchanged)", name, got.FailureReason, before.FailureReason)
		}
		if !got.StartedAt.Equal(before.StartedAt) {
			t.Errorf("%s: StartedAt = %v, want %v (unchanged)", name, got.StartedAt, before.StartedAt)
		}
	}
	// The neighbours are not touched.
	for _, other := range []store.Job{first, last} {
		if got := queueJob(t, st, other.ID); got.State != store.StateQueued || got.PauseReason != "" || got.Position != other.Position {
			t.Errorf("job %s = state %q, reason %q, position %d; want queued, no reason, position %d",
				other.Name, got.State, got.PauseReason, got.Position, other.Position)
		}
	}
}

// jobs.go PauseJobWithReason: "It also works on a job that is already
// paused and then replaces its reason." This holds for a job the user paused
// (no reason yet) and for one the engine paused before.
func TestPauseJobWithReasonReplacesReasonOfPausedJob(t *testing.T) {
	tests := []struct {
		name  string
		setup func(t *testing.T, st *store.Store, id string)
	}{
		{"paused by the user", func(t *testing.T, st *store.Store, id string) {
			t.Helper()
			if err := st.SetJobState(t.Context(), id, store.StatePaused, ""); err != nil {
				t.Fatalf("SetJobState paused: %v", err)
			}
		}},
		{"paused by the engine before", func(t *testing.T, st *store.Store, id string) {
			t.Helper()
			if err := st.PauseJobWithReason(t.Context(), id, pauseReasonOther); err != nil {
				t.Fatalf("first PauseJobWithReason: %v", err)
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := openTestStore(t)
			j := createJob(t, st, "replace.reason")
			tt.setup(t, st, j.ID)
			if err := st.PauseJobWithReason(t.Context(), j.ID, pauseReasonText); err != nil {
				t.Fatalf("PauseJobWithReason on a paused job: %v", err)
			}
			got, err := st.Job(t.Context(), j.ID)
			if err != nil {
				t.Fatalf("Job: %v", err)
			}
			if got.State != store.StatePaused || got.PauseReason != pauseReasonText {
				t.Errorf("job = state %q, reason %q; want paused and %q", got.State, got.PauseReason, pauseReasonText)
			}
			if got.Position != j.Position {
				t.Errorf("Position = %d, want %d", got.Position, j.Position)
			}
		})
	}
}

// jobs.go PauseJobWithReason: "reason must not be empty (an error)". The
// error is not ErrNotFound (the job exists) and the row stays as it was: a
// queued job stays queued, a paused job keeps its reason.
func TestPauseJobWithReasonEmptyReasonIsAnError(t *testing.T) {
	tests := []struct {
		name       string
		prepare    func(t *testing.T, st *store.Store, id string)
		wantState  store.JobState
		wantReason string
	}{
		{"queued job stays queued", func(t *testing.T, st *store.Store, id string) {}, store.StateQueued, ""},
		{"paused job keeps its reason", func(t *testing.T, st *store.Store, id string) {
			t.Helper()
			if err := st.PauseJobWithReason(t.Context(), id, pauseReasonText); err != nil {
				t.Fatalf("setup PauseJobWithReason: %v", err)
			}
		}, store.StatePaused, pauseReasonText},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := openTestStore(t)
			j := createJob(t, st, "empty.reason")
			tt.prepare(t, st, j.ID)
			err := st.PauseJobWithReason(t.Context(), j.ID, "")
			if err == nil {
				t.Fatal("PauseJobWithReason with an empty reason succeeded, want an error")
			}
			if errors.Is(err, store.ErrNotFound) {
				t.Errorf("error %v is ErrNotFound, but the job exists", err)
			}
			if errors.Is(err, errors.ErrUnsupported) {
				t.Errorf("error %v is ErrUnsupported: the empty reason must be rejected by the implementation", err)
			}
			got, gerr := st.Job(t.Context(), j.ID)
			if gerr != nil {
				t.Fatalf("Job: %v", gerr)
			}
			if got.State != tt.wantState || got.PauseReason != tt.wantReason {
				t.Errorf("job after the error = state %q, reason %q; want %q and %q", got.State, got.PauseReason, tt.wantState, tt.wantReason)
			}
		})
	}
}

// jobs.go PauseJobWithReason: "an unknown id returns ErrNotFound".
func TestPauseJobWithReasonUnknownJob(t *testing.T) {
	st := openTestStore(t)
	createJob(t, st, "bystander")
	err := st.PauseJobWithReason(t.Context(), "no-such-job", pauseReasonText)
	if !errors.Is(err, store.ErrNotFound) {
		t.Errorf("PauseJobWithReason(unknown id) = %v, want ErrNotFound", err)
	}
}

// jobs.go PauseJobWithReason: "SetJobState(paused) for a user's pause leaves
// PauseReason unchanged." A reason that is there stays; a job without one
// gets none.
func TestSetJobStatePausedKeepsPauseReason(t *testing.T) {
	st, path := openTestStorePath(t)
	raw := openRaw(t, path)
	withReason := createJob(t, st, "keeps.reason")
	without := createJob(t, st, "no.reason")
	setPausedRaw(t, raw, withReason.ID, pauseReasonText)

	for _, id := range []string{withReason.ID, without.ID} {
		if err := st.SetJobState(t.Context(), id, store.StatePaused, ""); err != nil {
			t.Fatalf("SetJobState(paused, %s): %v", id, err)
		}
	}
	if got := pauseReasonOf(t, st, withReason.ID); got != pauseReasonText {
		t.Errorf("PauseReason after SetJobState(paused) = %q, want %q (unchanged)", got, pauseReasonText)
	}
	if got := queueJob(t, st, withReason.ID); got.State != store.StatePaused || got.PauseReason != pauseReasonText {
		t.Errorf("Queue job = state %q, reason %q; want paused and %q", got.State, got.PauseReason, pauseReasonText)
	}
	if got := pauseReasonOf(t, st, without.ID); got != "" {
		t.Errorf("PauseReason of a user-paused job = %q, want empty", got)
	}
}

// jobs.go PauseJobWithReason: "every write that moves the job out of paused
// (SetJobState with any state other than paused ...) sets PauseReason to the empty string
// in the same statement." The resume is SetJobState(queued); the other
// states are what a restarted or retried job moves to. A failure reason
// passed along does not keep the pause reason either.
func TestSetJobStateOtherThanPausedClearsPauseReason(t *testing.T) {
	tests := []struct {
		state  store.JobState
		reason string
	}{
		{store.StateQueued, ""},
		{store.StateDownloading, ""},
		{store.StateVerifying, ""},
		{store.StateRepairing, ""},
		{store.StateExtracting, ""},
		{store.StateCleaning, ""},
		{store.StateCompleted, ""},
		{store.StateFailed, "Repair failed."},
		{store.StateQueued, "with a failure reason"},
	}
	for _, tt := range tests {
		t.Run(string(tt.state)+"/reason="+tt.reason, func(t *testing.T) {
			st, path := openTestStorePath(t)
			j := createJob(t, st, "clears.reason")
			setPausedRaw(t, openRaw(t, path), j.ID, pauseReasonText)
			if got := pauseReasonOf(t, st, j.ID); got != pauseReasonText {
				t.Fatalf("setup: PauseReason = %q, want %q", got, pauseReasonText)
			}
			if err := st.SetJobState(t.Context(), j.ID, tt.state, tt.reason); err != nil {
				t.Fatalf("SetJobState(%s): %v", tt.state, err)
			}
			got, err := st.Job(t.Context(), j.ID)
			if err != nil {
				t.Fatalf("Job: %v", err)
			}
			if got.State != tt.state {
				t.Errorf("State = %q, want %q", got.State, tt.state)
			}
			if got.PauseReason != "" {
				t.Errorf("PauseReason after SetJobState(%s) = %q, want empty", tt.state, got.PauseReason)
			}
		})
	}
}

// A job the engine paused and the user resumed has no reason, and a second
// engine pause sets a new one: the full cycle through the public calls only.
func TestPauseReasonSetResumeSetCycle(t *testing.T) {
	st := openTestStore(t)
	j := createJob(t, st, "cycle")
	if err := st.PauseJobWithReason(t.Context(), j.ID, pauseReasonText); err != nil {
		t.Fatalf("PauseJobWithReason: %v", err)
	}
	if err := st.SetJobState(t.Context(), j.ID, store.StateQueued, ""); err != nil {
		t.Fatalf("SetJobState queued: %v", err)
	}
	if got := queueJob(t, st, j.ID); got.State != store.StateQueued || got.PauseReason != "" {
		t.Errorf("after the resume = state %q, reason %q; want queued and no reason", got.State, got.PauseReason)
	}
	if err := st.PauseJobWithReason(t.Context(), j.ID, pauseReasonOther); err != nil {
		t.Fatalf("second PauseJobWithReason: %v", err)
	}
	if got := queueJob(t, st, j.ID); got.State != store.StatePaused || got.PauseReason != pauseReasonOther {
		t.Errorf("after the second pause = state %q, reason %q; want paused and %q", got.State, got.PauseReason, pauseReasonOther)
	}
}

// jobs.go PauseJobWithReason: finishing the job into history clears the
// reason in the same transaction, for a completed and for a failed job.
func TestFinishJobClearsPauseReason(t *testing.T) {
	for _, status := range []store.JobState{store.StateCompleted, store.StateFailed} {
		t.Run(string(status), func(t *testing.T) {
			st, path := openTestStorePath(t)
			j := createJob(t, st, "finish.paused")
			setPausedRaw(t, openRaw(t, path), j.ID, pauseReasonText)
			h := finishInput(j, status, time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC))
			if status == store.StateFailed {
				h.FailureReason = "Repair failed."
				h.FailedStage = store.StateRepairing
			}
			if err := st.FinishJob(t.Context(), h); err != nil {
				t.Fatalf("FinishJob: %v", err)
			}
			got, err := st.Job(t.Context(), j.ID)
			if err != nil {
				t.Fatalf("Job: %v", err)
			}
			if got.State != status {
				t.Errorf("State = %q, want %q", got.State, status)
			}
			if got.PauseReason != "" {
				t.Errorf("PauseReason after FinishJob(%s) = %q, want empty", status, got.PauseReason)
			}
		})
	}
}

// jobs.go PauseJobWithReason: requeueing from history clears the reason. A
// failed job normally has none (FinishJob cleared it), so a stale reason is
// put back through a raw UPDATE to prove that the requeue statement itself
// clears it, for each state a retry can start in.
func TestRequeueJobClearsPauseReason(t *testing.T) {
	for _, state := range []store.JobState{store.StateQueued, store.StateVerifying, store.StateExtracting} {
		t.Run(string(state), func(t *testing.T) {
			st, path := openTestStorePath(t)
			j := createJob(t, st, "requeue.stale")
			h := finishInput(j, store.StateFailed, time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC))
			h.FailureReason = "Repair failed."
			h.FailedStage = store.StateRepairing
			if err := st.FinishJob(t.Context(), h); err != nil {
				t.Fatalf("FinishJob: %v", err)
			}
			rawExec(t, openRaw(t, path), "UPDATE jobs SET pause_reason = ? WHERE id = ?", pauseReasonText, j.ID)
			if got := pauseReasonOf(t, st, j.ID); got != pauseReasonText {
				t.Fatalf("setup: PauseReason = %q, want %q", got, pauseReasonText)
			}

			out, err := st.RequeueJob(t.Context(), j.ID, state)
			if err != nil {
				t.Fatalf("RequeueJob(%s): %v", state, err)
			}
			if out.PauseReason != "" {
				t.Errorf("returned job PauseReason = %q, want empty", out.PauseReason)
			}
			if got := pauseReasonOf(t, st, j.ID); got != "" {
				t.Errorf("stored PauseReason after RequeueJob = %q, want empty", got)
			}
			if got := queueJob(t, st, j.ID); got.PauseReason != "" || got.State != state {
				t.Errorf("Queue job = state %q, reason %q; want %q and no reason", got.State, got.PauseReason, state)
			}
		})
	}
}
