package engine_test

// RetryJob of a failed job whose stored NZB can no longer be loaded
// (engine.ErrJobDamaged; doc.go "End of a download": a job that cannot be
// loaded is saved as failed).

import (
	"errors"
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
