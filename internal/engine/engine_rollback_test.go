package engine_test

import (
	"errors"
	"fmt"
	"testing"

	"downstream/internal/engine"
	"downstream/internal/store"
)

// commands.go AddNZB: when the job cannot be read back after it was
// stored and the rollback DeleteJob fails too, the job must not stay in
// the store outside the queue: the rollback is retried until it succeeds.
func TestE2EAddNZBRollbackRetried(t *testing.T) {
	env := e2eNewEnv(t)
	a := e2eNewFile("data.bin", 1_000, 10_000, 751)
	r := env.start(t)
	e2eMust(t, r, "SetPaused", func() error { return r.eng.SetPaused(t.Context(), false) }) // Run is ready
	// The stored files no longer match the NZB, so reading the job back
	// fails; and deleting it fails too.
	env.rawExec(t, `CREATE TRIGGER e2e_bad_files AFTER INSERT ON job_files
		BEGIN UPDATE job_files SET segment_count = segment_count + 1 WHERE id = NEW.id; END`)
	env.rawExec(t, `CREATE TRIGGER e2e_block_delete BEFORE DELETE ON jobs
		BEGIN SELECT RAISE(ABORT, 'e2e: delete blocked'); END`)

	if _, err := r.eng.AddNZB(t.Context(), engine.AddRequest{Name: "rollback", Data: e2eNZB(t, "", a)}); err == nil {
		t.Fatal("AddNZB returned nil although the job could not be read back")
	}
	stored, err := env.st.Queue(t.Context())
	if err != nil {
		t.Fatalf("store.Queue: %v", err)
	}
	if len(stored) != 1 {
		t.Fatalf("store.Queue holds %d jobs, want the one whose rollback is blocked", len(stored))
	}
	id := stored[0].ID
	for _, j := range e2eQueue(t, r).Jobs {
		if j.ID == id {
			t.Errorf("the job that could not be read back is in the engine's queue")
		}
	}

	env.rawExec(t, `DROP TRIGGER e2e_block_delete`)
	env.rawExec(t, `DROP TRIGGER e2e_bad_files`)
	e2eWait(t, r, e2eWaitTimeout, "the stored job to be rolled back", func() (bool, string) {
		_, err := env.st.Job(t.Context(), id)
		return errors.Is(err, store.ErrNotFound), fmt.Sprintf("store.Job: %v", err)
	})
}
