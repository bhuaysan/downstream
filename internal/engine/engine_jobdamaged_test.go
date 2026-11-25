package engine_test

// RetryJob of a failed job whose stored NZB can no longer be loaded
// (engine.ErrJobDamaged; doc.go "End of a download": a job that cannot be
// loaded is saved as failed).

import (
	"errors"
	"slices"
	"testing"

	"downstream/internal/engine"
	"downstream/internal/nntp/nntptest"
	"downstream/internal/store"
)

// RetryJob wraps ErrJobDamaged together with ErrInvalidState, so a caller
// that only knows ErrInvalidState still treats it as "cannot be retried",
// and one that knows ErrJobDamaged can tell the user why. loadRetried fails
// the job again: it is in the history as failed and not in the queue.
func TestE2ERetryOfDamagedJob(t *testing.T) {
	garbageGzip := []byte{0x1f, 0x8b, 0x08, 0x00, 'g', 'a', 'r', 'b', 'a', 'g', 'e'}
	tests := []struct {
		name    string
		stage   engine.RetryStage
		corrupt func(t *testing.T, env *e2eEnv, id string)
	}{
		{
			name:  "download retry, garbage gzip instead of the NZB",
			stage: engine.RetryDownload,
			corrupt: func(t *testing.T, env *e2eEnv, id string) {
				env.rawExec(t, `UPDATE jobs SET nzb = ? WHERE id = ?`, garbageGzip, id)
			},
		},
		{
			name:  "repair retry, garbage gzip instead of the NZB",
			stage: engine.RetryRepair,
			corrupt: func(t *testing.T, env *e2eEnv, id string) {
				env.rawExec(t, `UPDATE jobs SET nzb = ? WHERE id = ?`, garbageGzip, id)
			},
		},
		{
			name:  "download retry, gzip of something that is not an NZB",
			stage: engine.RetryDownload,
			corrupt: func(t *testing.T, env *e2eEnv, id string) {
				env.rawExec(t, `UPDATE jobs SET nzb = ? WHERE id = ?`, e2eGzip(t, []byte("this is not xml")), id)
			},
		},
		{
			name:  "download retry, stored segment count differs from the NZB",
			stage: engine.RetryDownload,
			corrupt: func(t *testing.T, env *e2eEnv, id string) {
				env.rawExec(t, `UPDATE job_files SET segment_count = segment_count + 1 WHERE job_id = ?`, id)
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := e2eNewEnv(t)
			data := e2eNewFile("data.bin", 40_000, 8_000, 951)
			srv := e2eFakeServer(t, nntptest.Config{}, data)
			env.addServer(t, srv, "Primary", 0, 2)

			fk := newPPFake(t, env)
			fk.scripts = []ppFunc{fk.failAt(store.StateVerifying, "Repair failed: not enough data.")}
			r := ppStart(t, env, fk)
			id := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "Damaged Retry", data)}).ID
			ppWaitFailed(t, env, r, id)
			if _, err := env.st.HistoryEntry(t.Context(), id); err != nil {
				t.Fatalf("store.HistoryEntry before the corruption: %v", err)
			}

			// The failure was saved with a healthy NZB; it breaks afterwards.
			tc.corrupt(t, env, id)

			_, err := r.eng.RetryJob(t.Context(), id, tc.stage)
			if err == nil {
				t.Fatal("RetryJob of a job with a damaged stored NZB returned nil")
			}
			if !errors.Is(err, engine.ErrJobDamaged) {
				t.Errorf("RetryJob error = %v, want errors.Is engine.ErrJobDamaged", err)
			}
			if !errors.Is(err, engine.ErrInvalidState) {
				t.Errorf("RetryJob error = %v, want errors.Is engine.ErrInvalidState as well", err)
			}

			// loadRetried failed the job again: failed in the history, not
			// in the queue, and post-processing ran only for the first run.
			entry, herr := env.st.HistoryEntry(t.Context(), id)
			if herr != nil {
				t.Fatalf("store.HistoryEntry after the refused retry: %v (the job must stay in the history)", herr)
			}
			if entry.Status != store.StateFailed {
				t.Errorf("history status = %q, want %q", entry.Status, store.StateFailed)
			}
			if entry.FailureReason == "" {
				t.Error("history entry has no FailureReason")
			}
			if j := env.job(t, id); j.State != store.StateFailed {
				t.Errorf("stored job state = %q, want %q", j.State, store.StateFailed)
			}
			for _, j := range e2eQueue(t, r).Jobs {
				if j.ID == id {
					t.Error("the damaged job is in Queue() after the refused retry")
				}
			}
			if got := fk.count(); got != 1 {
				t.Errorf("Process was called %d times, want 1 (the damaged job is not post-processed again)", got)
			}
			r.stop(t)
		})
	}
}

// When failing the damaged job again does not work (here: the history insert
// is refused), RetryJob must not claim the job was failed again. It returns
// an error that is neither ErrJobDamaged nor ErrInvalidState (the caller
// would tell the user the job is damaged, which was not saved), and it
// undoes the retry like any other load failure: the original history entry
// is back unchanged and the job is not in the queue.
func TestE2ERetryOfDamagedJobWhenFailingItAgainFails(t *testing.T) {
	tests := []struct {
		name  string
		stage engine.RetryStage
	}{
		{name: "download", stage: engine.RetryDownload},
		{name: "repair", stage: engine.RetryRepair},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := e2eNewEnv(t)
			data := e2eNewFile("data.bin", 40_000, 8_000, 952)
			srv := e2eFakeServer(t, nntptest.Config{}, data)
			env.addServer(t, srv, "Primary", 0, 2)

			fk := newPPFake(t, env)
			fk.scripts = []ppFunc{fk.failAt(store.StateVerifying, "Repair failed: not enough data.")}
			r := ppStart(t, env, fk)
			id := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "Damaged Undo", data)}).ID
			ppWaitFailed(t, env, r, id)
			before, err := env.st.HistoryEntry(t.Context(), id)
			if err != nil {
				t.Fatalf("store.HistoryEntry before the retry: %v", err)
			}
			if before.Status != store.StateFailed || before.FailureReason == "" {
				t.Fatalf("history entry before the retry = %+v, want failed with a reason", before)
			}
			jobBefore := env.job(t, id)

			env.rawExec(t, `UPDATE jobs SET nzb = ? WHERE id = ?`, []byte{0x1f, 0x8b, 0x08, 0x00, 'g', 'a', 'r', 'b', 'a', 'g', 'e'}, id)
			// Only the entry that fails the damaged job again is refused; the
			// undo writes the original reason back.
			env.rawExec(t, `CREATE TRIGGER e2e_block_damaged_entry BEFORE INSERT ON history
				WHEN NEW.failure_reason LIKE 'Downstream could not load%'
				BEGIN SELECT RAISE(ABORT, 'e2e: history insert blocked'); END`)

			err = e2eDo(t, r, func() error {
				_, err := r.eng.RetryJob(t.Context(), id, tc.stage)
				return err
			})
			if err == nil {
				t.Fatal("RetryJob returned nil although the damaged job could not be failed again")
			}
			if errors.Is(err, engine.ErrJobDamaged) {
				t.Errorf("RetryJob error = %v, must not be ErrJobDamaged: the job was not failed again", err)
			}
			if errors.Is(err, engine.ErrInvalidState) {
				t.Errorf("RetryJob error = %v, must not be ErrInvalidState: this is a store failure", err)
			}

			after, err := env.st.HistoryEntry(t.Context(), id)
			if err != nil {
				t.Fatalf("store.HistoryEntry after the failed retry: %v (the undo must put the entry back)", err)
			}
			if !ppSameEntry(before, after) {
				t.Errorf("history entry after the failed retry = %+v, want the one before: %+v", after, before)
			}
			if j := env.job(t, id); j.State != store.StateFailed || j.FailureReason != jobBefore.FailureReason {
				t.Errorf("stored job after the failed retry: state %q, reason %q; want failed, %q", j.State, j.FailureReason, jobBefore.FailureReason)
			}
			if slices.ContainsFunc(e2eQueue(t, r).Jobs, func(v engine.JobView) bool { return v.ID == id }) {
				t.Error("the job whose retry failed is in the engine's queue view")
			}
			stored, err := env.st.Queue(t.Context())
			if err != nil {
				t.Fatalf("store.Queue: %v", err)
			}
			if slices.ContainsFunc(stored, func(j store.Job) bool { return j.ID == id }) {
				t.Error("the job whose retry failed is in the stored queue")
			}
			r.stop(t)
		})
	}
}
