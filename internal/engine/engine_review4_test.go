package engine_test

// End-to-end regression tests for the findings of the third M2 code
// review (round 4 of the test rounds).

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"downstream/internal/engine"
	"downstream/internal/nntp/nntptest"
	"downstream/internal/store"
)

// e2eBlockHistory makes store.FinishJob fail for job id (its history
// insert aborts) until the returned function drops the trigger.
func e2eBlockHistory(t *testing.T, env *e2eEnv, id string) func() {
	t.Helper()
	env.rawExec(t, fmt.Sprintf(`CREATE TRIGGER e2e_block_history BEFORE INSERT ON history WHEN NEW.job_id = '%s'
		BEGIN SELECT RAISE(ABORT, 'e2e: history blocked'); END`, id))
	return func() { env.rawExec(t, `DROP TRIGGER e2e_block_history`) }
}

// e2eWaitFinishPending waits until every segment of the job was fetched
// and a few flusher ticks passed, and checks that the job has not
// finished (its FinishJob is blocked).
func e2eWaitFinishPending(t *testing.T, env *e2eEnv, r *e2eRun, srv *nntptest.Server, id string, segments int) {
	t.Helper()
	e2eWaitBodies(t, r, srv, segments)
	time.Sleep(5 * e2eFlushInterval)
	if j := env.job(t, id); e2eTerminal(j.State) || j.Position < 0 {
		t.Fatalf("job finished although its history insert is blocked: state %q position %d", j.State, j.Position)
	}
}

// doc.go "Resume" and "End of a download": when FinishJob fails, the job
// leaves the scheduler but its bits that are not saved yet must still
// reach the store, so a restart downloads nothing again. Here every
// checkpoint during the download fails (a trigger on segments_done), and
// so does FinishJob (a trigger on history); then only the segments_done
// trigger is dropped and the engine stops gracefully.
func TestE2EFinishPendingKeepsDirtyBits(t *testing.T) {
	env := e2eNewEnv(t)
	a := e2eNewFile("data.bin", 120_000, 10_000, 601)
	srv := e2eFakeServer(t, nntptest.Config{}, a)
	env.addServer(t, srv, "Primary", 0, 2)
	added := e2eAdd(t, env.newEngine(nil), engine.AddRequest{Data: e2eNZB(t, "dirty", a)})
	unblockHistory := e2eBlockHistory(t, env, added.ID)
	env.rawExec(t, `CREATE TRIGGER e2e_block_bits BEFORE UPDATE ON segments_done
		BEGIN SELECT RAISE(ABORT, 'e2e: checkpoint blocked'); END`)

	r := env.start(t)
	e2eWaitFinishPending(t, env, r, srv, added.ID, a.segments())
	if n := env.doneBits(t, added.ID); n != 0 {
		t.Fatalf("%d done bits saved although every checkpoint is blocked; the test setup does not work", n)
	}

	env.rawExec(t, `DROP TRIGGER e2e_block_bits`)
	time.Sleep(5 * e2eFlushInterval)
	r.stop(t)
	if n := env.doneBits(t, added.ID); n != a.segments() {
		t.Errorf("after the stop %d of %d done bits are saved; the bits of a job whose FinishJob failed were lost", n, a.segments())
	}

	run1 := e2eBodies(srv)
	r2 := env.start(t)
	time.Sleep(5 * e2eFlushInterval)
	unblockHistory()
	env.waitCompleted(t, r2, added.ID)
	env.assertFile(t, added.ID, a)
	if run2 := e2eBodies(srv) - run1; run2 != 0 {
		t.Errorf("the restart fetched %d bodies again, want 0 (every segment was on disk)", run2)
	}
}

// commands.go DeleteJob: when deleting the job from the store fails, the
// job stays in the queue at its old position, and a later DeleteJob
// succeeds.
func TestE2EDeleteJobStoreFailureKeepsJob(t *testing.T) {
	env := e2eNewEnv(t)
	tiny := e2eNewFile("tiny.bin", 1_000, 10_000, 611)
	r := env.start(t)
	evs := e2eSubscribe(t, r.eng, nil)
	ja := e2eAdd(t, r.eng, engine.AddRequest{Name: "A", Data: e2eNZB(t, "", tiny), Paused: true})
	jb := e2eAdd(t, r.eng, engine.AddRequest{Name: "B", Data: e2eNZB(t, "", tiny), Paused: true})
	env.rawExec(t, `CREATE TRIGGER e2e_block_delete BEFORE DELETE ON jobs
		BEGIN SELECT RAISE(ABORT, 'e2e: delete blocked'); END`)

	err := e2eDo(t, r, func() error { return r.eng.DeleteJob(t.Context(), ja.ID, true) })
	if err == nil {
		t.Error("DeleteJob returned nil although the store delete failed")
	}
	e2eAssertQueue(t, env, r, ja.ID, jb.ID)
	if j := env.job(t, ja.ID); j.State != store.StatePaused || j.Position != 0 {
		t.Errorf("job after the failed delete = state %q position %d, want paused at 0", j.State, j.Position)
	}
	if n := evs.count(e2eJobRemoved(ja.ID)); n != 0 {
		t.Errorf("job.removed published %d times for a job that was not deleted", n)
	}

	env.rawExec(t, `DROP TRIGGER e2e_block_delete`)
	e2eMust(t, r, "DeleteJob (second try)", func() error { return r.eng.DeleteJob(t.Context(), ja.ID, true) })
	if _, err := env.st.Job(context.Background(), ja.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("store.Job after the second DeleteJob = %v, want store.ErrNotFound", err)
	}
	evs.waitFor(t, r, "job.removed", e2eJobRemoved(ja.ID))
	e2eAssertQueue(t, env, r, jb.ID)
}

// doc.go "End of a download": a job whose stored NZB cannot be parsed is
// saved as "failed" at startup; the others load normally. A NULL or empty
// nzb column is such a job, not a store error.
func TestE2EStartupFailsJobWithoutNZB(t *testing.T) {
	tests := []struct {
		name  string
		query string
	}{
		{name: "NULL nzb", query: `UPDATE jobs SET nzb = NULL WHERE id = ?`},
		{name: "empty nzb", query: `UPDATE jobs SET nzb = x'' WHERE id = ?`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := e2eNewEnv(t)
			bad := e2eNewFile("bad.bin", 30_000, 10_000, 621)
			good := e2eNewFile("good.bin", 60_000, 10_000, 622)
			srv := e2eFakeServer(t, nntptest.Config{}, bad, good)
			env.addServer(t, srv, "Primary", 0, 2)
			adder := env.newEngine(nil)
			broken := e2eAdd(t, adder, engine.AddRequest{Data: e2eNZB(t, "broken", bad)})
			ok := e2eAdd(t, adder, engine.AddRequest{Data: e2eNZB(t, "good", good)})
			env.rawExec(t, tc.query, broken.ID)

			r := env.start(t)
			job := env.waitState(t, r, broken.ID, store.StateFailed, 10*time.Second)
			if job.FailureReason == "" {
				t.Error("job without an NZB failed without a FailureReason")
			}
			if job.Position != -1 {
				t.Errorf("Position = %d, want -1", job.Position)
			}
			env.waitCompleted(t, r, ok.ID)
			env.assertFile(t, ok.ID, good)
			r.stop(t)
		})
	}
}

// doc.go "End of a download": only name errors fail a job and disk
// problems pause the queue, but a job directory that disappeared while the
// job downloads is neither: only that job pauses, with a warning in its
// log, and ResumeJob creates the directory again and downloads the files
// written before the removal again. The job then completes.
func TestE2EJobDirRemovedDuringDownload(t *testing.T) {
	env := e2eNewEnv(t)
	first := e2eNewFile("first.bin", 240_000, 8_000, 631)
	second := e2eNewFile("second.bin", 160_000, 8_000, 632)
	srv := e2eFakeServer(t, nntptest.Config{Delay: 10 * time.Millisecond}, first, second)
	env.addServer(t, srv, "Primary", 0, 2)

	r := env.start(t)
	added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "vanishing", first, second)})
	path := env.filePath(t, added.ID, first.Name)
	e2eWait(t, r, e2eWaitTimeout, "the first file to be created", func() (bool, string) {
		_, err := os.Stat(path)
		return err == nil, fmt.Sprintf("stat: %v", err)
	})
	if e2eBodies(srv) >= first.segments() {
		t.Fatal("the first file was finished before the directory could be removed; the test needs it in progress")
	}
	if err := os.RemoveAll(env.jobDir(t, added.ID)); err != nil {
		t.Fatalf("remove the job directory: %v", err)
	}

	e2eWaitPausedForReset(t, env, r, added.ID)
	if st := r.eng.Status(); st.Paused {
		t.Errorf("the whole queue paused after the job directory was removed: warnings %+v", st.Warnings)
	}
	e2eResume(t, r, added.ID)
	var pausedSince time.Time
	e2eWait(t, r, e2eWaitTimeout, "the job to complete after its directory was removed", func() (bool, string) {
		st := r.eng.Status()
		switch {
		case !st.Paused:
			pausedSince = time.Time{}
		case pausedSince.IsZero():
			pausedSince = time.Now()
		case time.Since(pausedSince) > 3*time.Second:
			t.Fatalf("the queue stays paused after the job was resumed: warnings %+v", st.Warnings)
		}
		j := env.job(t, added.ID)
		if e2eTerminal(j.State) && j.State != store.StateCompleted {
			t.Fatalf("job ended %q (reason %q), want completed", j.State, j.FailureReason)
		}
		return j.State == store.StateCompleted, fmt.Sprintf("state %q, paused %v", j.State, st.Paused)
	})
	env.assertFile(t, added.ID, first)
	env.assertFile(t, added.ID, second)
}

// commands.go PauseJob / ResumeJob: a job whose download is finished and
// whose FinishJob is pending is neither queued nor downloading for these
// commands: ErrInvalidState, and the stored state does not change.
func TestE2EPauseResumeFinishPendingJob(t *testing.T) {
	env := e2eNewEnv(t)
	a := e2eNewFile("data.bin", 60_000, 10_000, 641)
	srv := e2eFakeServer(t, nntptest.Config{}, a)
	env.addServer(t, srv, "Primary", 0, 2)
	added := e2eAdd(t, env.newEngine(nil), engine.AddRequest{Data: e2eNZB(t, "pending", a)})
	unblock := e2eBlockHistory(t, env, added.ID)

	r := env.start(t)
	e2eWaitFinishPending(t, env, r, srv, added.ID, a.segments())
	before := env.job(t, added.ID).State

	if err := e2eDo(t, r, func() error { return r.eng.PauseJob(t.Context(), added.ID) }); !errors.Is(err, engine.ErrInvalidState) {
		t.Errorf("PauseJob(finish pending) = %v, want ErrInvalidState", err)
	}
	if got := env.job(t, added.ID).State; got != before {
		t.Errorf("stored state after PauseJob = %q, want %q unchanged", got, before)
	}
	if err := e2eDo(t, r, func() error { return r.eng.ResumeJob(t.Context(), added.ID) }); !errors.Is(err, engine.ErrInvalidState) {
		t.Errorf("ResumeJob(finish pending) = %v, want ErrInvalidState", err)
	}
	if got := env.job(t, added.ID).State; got != before {
		t.Errorf("stored state after ResumeJob = %q, want %q unchanged", got, before)
	}

	unblock()
	env.waitCompleted(t, r, added.ID)
	env.assertFile(t, added.ID, a)
}
