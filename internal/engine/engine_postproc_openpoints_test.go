package engine_test

// Tests for the open points of the post-processing integration: a retried
// job that is paused before its first stage and restarted, the undo of a
// retry whose job cannot be loaded, and the start time of a retried run
// (docs/postproc.md "Pause", "Restart after a crash or shutdown", "Retry").

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"downstream/internal/engine"
	"downstream/internal/nntp/nntptest"
	"downstream/internal/postproc"
	"downstream/internal/store"
)

// ppRetryCase is one retry stage of a job that failed after its download.
type ppRetryCase struct {
	name string
	// failStage is the stage the first run fails in.
	failStage store.JobState
	stage     engine.RetryStage
	// wantState is the state RetryJob saves (postproc.md "Retry").
	wantState store.JobState
}

var ppRetryCases = []ppRetryCase{
	// postproc.md "Retry": repair starts at verifying.
	{name: "repair", failStage: store.StateRepairing, stage: engine.RetryRepair, wantState: store.StateVerifying},
	// postproc.md "Retry": extract starts at extracting.
	{name: "extract", failStage: store.StateExtracting, stage: engine.RetryExtract, wantState: store.StateExtracting},
}

// ppRetried is what ppRetryPauseRestart leaves for the assertions.
type ppRetried struct {
	env *e2eEnv
	id  string
	// retryAt is taken right before RetryJob.
	retryAt time.Time
	fk2     *ppFake
	data    e2eFile
	srv     *nntptest.Server
	// bodies is the BODY count of the first run; modTime the modification
	// time of the data file after it.
	bodies  int
	modTime time.Time
}

// ppRetryPauseRestart runs the scenario of the open points 2a and 2c: a job
// fails in a post stage and is retried; it is paused before the fake
// post-processor enters a stage, the engine is stopped and a new one
// started on the same store; the job is resumed and finishes. It returns
// after the job completed.
func ppRetryPauseRestart(t *testing.T, tc ppRetryCase) ppRetried {
	t.Helper()
	env := e2eNewEnv(t)
	data := e2eNewFile("data.bin", 40_000, 8_000, 811)
	srv := e2eFakeServer(t, nntptest.Config{}, data)
	env.addServer(t, srv, "Primary", 0, 4)

	fk1 := newPPFake(t, env)
	held := fk1.gate()
	fk1.scripts = []ppFunc{
		fk1.failAt(tc.failStage, "It failed."),
		// The retried run: held before the first Stage, so the stored state
		// is the one RetryJob saved, until PauseJob cancels the context.
		func(ctx context.Context, j postproc.Job, r postproc.Reporter) postproc.Outcome {
			held.wait(ctx)
			return postproc.Outcome{}
		},
	}
	r1 := ppStart(t, env, fk1)
	id := e2eAdd(t, r1.eng, engine.AddRequest{Data: e2eNZB(t, "Retry Pause Restart", data)}).ID
	ppWaitFailed(t, env, r1, id)
	out := ppRetried{env: env, id: id, data: data, srv: srv, bodies: e2eBodies(srv)}
	st, err := os.Stat(env.filePath(t, id, data.Name))
	if err != nil {
		t.Fatalf("stat the downloaded file: %v", err)
	}
	out.modTime = st.ModTime()

	// Make sure the clock moved since the first run, so that "not before the
	// retry" tells the first run's start from the retry's.
	time.Sleep(20 * time.Millisecond)
	out.retryAt = time.Now()
	e2eMust(t, r1, "RetryJob("+string(tc.stage)+")", func() error {
		_, err := r1.eng.RetryJob(t.Context(), id, tc.stage)
		return err
	})
	ppAwait(t, env, r1, id, held, "the retried Process call")
	if got := env.job(t, id).State; got != tc.wantState {
		t.Fatalf("stored state while the retried Process call is held = %q, want %q (Process has not entered a stage)", got, tc.wantState)
	}
	e2eMust(t, r1, "PauseJob", func() error { return r1.eng.PauseJob(t.Context(), id) })
	if got := env.job(t, id).State; got != store.StatePaused {
		t.Fatalf("stored state after PauseJob = %q, want paused", got)
	}
	// The last stage the job entered is the one RetryJob recorded: that is
	// what tells the restart that the job waits for post-processing.
	stages, err := env.st.JobStages(t.Context(), id)
	if err != nil {
		t.Fatalf("store.JobStages: %v", err)
	}
	if n := len(stages); n == 0 || stages[n-1].Stage != tc.wantState {
		t.Fatalf("stages after the retry = %+v, want the last one to be %q", stages, tc.wantState)
	}
	r1.stop(t)

	out.fk2 = newPPFake(t, env)
	r2 := ppStart(t, env, out.fk2)
	// SetPaused needs the running engine: it tells when Run is up.
	e2eMust(t, r2, "SetPaused(false) after the restart", func() error { return r2.eng.SetPaused(t.Context(), false) })
	ppNoMoreCalls(t, out.fk2, 0, "a job paused in post-processing stays paused after a restart")
	if got := env.job(t, id).State; got != store.StatePaused {
		t.Fatalf("stored state after the restart = %q, want paused", got)
	}
	e2eMust(t, r2, "ResumeJob", func() error { return r2.eng.ResumeJob(t.Context(), id) })
	ppWaitCalls(t, env, r2, out.fk2, id, 1)
	env.waitCompleted(t, r2, id)
	return out
}

// postproc.md "Pause" and "Restart": a retried job that is paused before
// Process entered a stage, then restarted with the engine, is resumed
// without a download and starts post-processing again at verifying (the
// restart stage of the stage the retry recorded; an extract retry starts at
// verifying too once it was paused, as for every pause). Files stay as they
// are.
func TestPostProcRetryPausedBeforeStageSurvivesRestart(t *testing.T) {
	for _, tc := range ppRetryCases {
		t.Run(tc.name, func(t *testing.T) {
			res := ppRetryPauseRestart(t, tc)
			if n := res.fk2.count(); n != 1 {
				t.Errorf("the second engine called Process %d times, want 1", n)
			}
			if got := res.fk2.call(0).Job.Start; got != store.StateVerifying {
				t.Errorf("Start after the restart and resume = %q, want verifying", got)
			}
			if got := e2eBodies(res.srv); got != res.bodies {
				t.Errorf("%d BODY commands after the restart, want %d: the retry must not download", got, res.bodies)
			}
			res.env.assertFile(t, res.id, res.data)
			st, err := os.Stat(res.env.filePath(t, res.id, res.data.Name))
			if err != nil {
				t.Fatalf("stat the data file: %v", err)
			}
			if !st.ModTime().Equal(res.modTime) {
				t.Errorf("data file modified at %v, was %v: the retry must leave the files alone", st.ModTime(), res.modTime)
			}
			if h, err := res.env.st.HistoryEntry(t.Context(), res.id); err != nil || h.Status != store.StateCompleted {
				t.Errorf("history entry = %+v, %v; want a completed entry", h, err)
			}
		})
	}
}

// ppAssertHistoryStart checks that the run in the history entry of id started
// no earlier than at: the entry has no start, so it is FinishedAt - Duration
// (finish.go historyEntry: Duration counts from StartedAt, from AddedAt when
// the job has none). A small slack covers the float round trip of Duration.
func ppAssertHistoryStart(t *testing.T, env *e2eEnv, id string, at time.Time) {
	t.Helper()
	h, err := env.st.HistoryEntry(t.Context(), id)
	if err != nil {
		t.Fatalf("store.HistoryEntry: %v", err)
	}
	if h.Duration < 0 {
		t.Errorf("history Duration = %v, want >= 0", h.Duration)
	}
	start := h.FinishedAt.Add(-h.Duration)
	if start.Before(at.Add(-time.Millisecond)) {
		t.Errorf("the history entry counts from %v, %v before the retry at %v: the retry is a new run and must not count the first run (or the time since AddedAt)",
			start, at.Sub(start), at)
	}
}

// docs/postproc.md "Retry": the retry is a new run, so its history duration
// counts from the retry, not from the first run's start or AddedAt.
func TestPostProcRetryHistoryDurationCountsFromTheRetry(t *testing.T) {
	for _, tc := range ppRetryCases {
		t.Run(tc.name, func(t *testing.T) {
			env := e2eNewEnv(t)
			data := e2eNewFile("data.bin", 40_000, 8_000, 821)
			srv := e2eFakeServer(t, nntptest.Config{}, data)
			env.addServer(t, srv, "Primary", 0, 4)
			fk := newPPFake(t, env)
			fk.scripts = []ppFunc{fk.failAt(tc.failStage, "It failed.")}
			r := ppStart(t, env, fk)
			id := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "Retry Duration", data)}).ID
			ppWaitFailed(t, env, r, id)

			time.Sleep(20 * time.Millisecond) // the clock must move past the first run
			retryAt := time.Now()
			e2eMust(t, r, "RetryJob", func() error {
				_, err := r.eng.RetryJob(t.Context(), id, tc.stage)
				return err
			})
			env.waitCompleted(t, r, id)
			ppAssertHistoryStart(t, env, id, retryAt)
		})
	}
}

// Same across a restart: the retried job is paused before its first stage,
// the engine restarts, and the resumed run completes. The first run's start
// must not come back from the store.
func TestPostProcRetryHistoryDurationCountsFromTheRetryAfterRestart(t *testing.T) {
	for _, tc := range ppRetryCases {
		t.Run(tc.name, func(t *testing.T) {
			res := ppRetryPauseRestart(t, tc)
			ppAssertHistoryStart(t, res.env, res.id, res.retryAt)
		})
	}
}

// docs/postproc.md "Retry": a retried run that fails before it entered a
// stage (Process returns a failed outcome without calling Reporter.Stage)
// still is a new run: its history entry counts from the retry, not from the
// first run or AddedAt.
func TestPostProcRetryFailingBeforeAStageCountsFromTheRetry(t *testing.T) {
	for _, tc := range ppRetryCases {
		t.Run(tc.name, func(t *testing.T) {
			env := e2eNewEnv(t)
			data := e2eNewFile("data.bin", 40_000, 8_000, 841)
			srv := e2eFakeServer(t, nntptest.Config{}, data)
			env.addServer(t, srv, "Primary", 0, 4)
			fk := newPPFake(t, env)
			fk.scripts = []ppFunc{
				fk.failAt(tc.failStage, "It failed."),
				func(_ context.Context, _ postproc.Job, _ postproc.Reporter) postproc.Outcome {
					return postproc.Outcome{Status: store.StateFailed, FailedStage: tc.failStage, FailureReason: "It failed again."}
				},
			}
			r := ppStart(t, env, fk)
			id := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "Retry Fail Early", data)}).ID
			ppWaitFailed(t, env, r, id)

			time.Sleep(20 * time.Millisecond) // the clock must move past the first run
			retryAt := time.Now()
			e2eMust(t, r, "RetryJob", func() error {
				_, err := r.eng.RetryJob(t.Context(), id, tc.stage)
				return err
			})
			ppWaitCalls(t, env, r, fk, id, 2)
			e2eWait(t, r, e2eWaitTimeout, "the second failure in the history", func() (bool, string) {
				h, err := env.st.HistoryEntry(t.Context(), id)
				return err == nil && h.FailureReason == "It failed again.", "history entry: " + fmt.Sprint(h, err)
			})
			ppAssertHistoryStart(t, env, id, retryAt)
		})
	}
}

// ppSameEntry compares two history entries; Duration may differ by the
// float round trip of the store.
func ppSameEntry(a, b store.HistoryEntry) bool {
	d := a.Duration - b.Duration
	if d < 0 {
		d = -d
	}
	return a.JobID == b.JobID && a.Name == b.Name && a.Category == b.Category && a.Status == b.Status &&
		a.SizeBytes == b.SizeBytes && a.FinishedAt.Equal(b.FinishedAt) && d < time.Microsecond &&
		a.OutputPath == b.OutputPath && a.FailureReason == b.FailureReason &&
		a.FailedStage == b.FailedStage && a.FailureOutput == b.FailureOutput
}

// engine/post.go undoRetry: when the requeued job cannot be loaded (here:
// saving its counters fails, which is not an "unloadable" job), the retry is
// undone: the history entry is back as it was, the job is not in the queue,
// and the missing bits that RequeueJob cleared for a download retry are
// restored. After the cause is gone, a retry works.
func TestPostProcRetryUndoneWhenTheJobCannotBeLoaded(t *testing.T) {
	tests := []struct {
		name  string
		stage engine.RetryStage
		// wantState is the state of the job a working retry returns.
		wantState store.JobState
	}{
		// RequeueJob clears the missing bits of a download retry only.
		{name: "download", stage: engine.RetryDownload, wantState: store.StateQueued},
		{name: "repair", stage: engine.RetryRepair, wantState: store.StateVerifying},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := e2eNewEnv(t)
			data := e2eNewFile("data.bin", 40_000, 8_000, 831)
			idx := e2eNewFile("data.par2", 4_000, 4_000, 832)
			srv := nntptest.Start(t, nntptest.Config{})
			const gone = 2
			for i, a := range data.Post.Articles {
				if i != gone {
					srv.AddArticle(a.MessageID, a.Body)
				}
			}
			srv.AddPost(idx.Post)
			env.addServer(t, srv, "Primary", 0, 4)

			fk := newPPFake(t, env)
			fk.scripts = []ppFunc{fk.failAt(store.StateVerifying, "Repair failed: not enough data.")}
			r := ppStart(t, env, fk)
			id := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "Retry Undo", data, idx)}).ID
			ppWaitFailed(t, env, r, id)

			entryBefore, err := env.st.HistoryEntry(t.Context(), id)
			if err != nil {
				t.Fatalf("store.HistoryEntry before the retry: %v", err)
			}
			if entryBefore.Status != store.StateFailed || entryBefore.FailedStage != store.StateVerifying || entryBefore.FailureReason == "" {
				t.Fatalf("history entry before the retry = %+v, want failed in verifying with a reason", entryBefore)
			}
			jobBefore := env.job(t, id)
			filesBefore := env.jobFiles(t, id)
			missingBefore := 0
			for _, f := range filesBefore {
				missingBefore += f.Missing.Count()
			}
			if missingBefore != 1 || jobBefore.MissingArticles != 1 {
				t.Fatalf("missing bits / articles before the retry = %d / %d, want 1 / 1", missingBefore, jobBefore.MissingArticles)
			}

			// RequeueJob does not set done_bytes; loadRetried's SaveProgress
			// does, so only the step after the requeue fails.
			env.rawExec(t, `CREATE TRIGGER e2e_block_counters BEFORE UPDATE OF done_bytes ON jobs
				BEGIN SELECT RAISE(ABORT, 'e2e: counters blocked'); END`)
			err = e2eDo(t, r, func() error {
				_, err := r.eng.RetryJob(t.Context(), id, tc.stage)
				return err
			})
			if err == nil {
				t.Fatal("RetryJob returned nil although the requeued job could not be loaded")
			}

			// The history entry is back.
			entryAfter, err := env.st.HistoryEntry(t.Context(), id)
			if err != nil {
				t.Fatalf("store.HistoryEntry after the failed retry: %v", err)
			}
			if !ppSameEntry(entryBefore, entryAfter) {
				t.Errorf("history entry after the failed retry = %+v, want the one before: %+v", entryAfter, entryBefore)
			}
			jobAfter := env.job(t, id)
			if jobAfter.State != store.StateFailed || jobAfter.FailureReason != jobBefore.FailureReason {
				t.Errorf("stored job after the failed retry: state %q, reason %q; want failed, %q",
					jobAfter.State, jobAfter.FailureReason, jobBefore.FailureReason)
			}
			if jobAfter.MissingArticles != jobBefore.MissingArticles || jobAfter.DoneBytes != jobBefore.DoneBytes {
				t.Errorf("stored counters after the failed retry: missing %d, done %d; want %d, %d",
					jobAfter.MissingArticles, jobAfter.DoneBytes, jobBefore.MissingArticles, jobBefore.DoneBytes)
			}

			// The job is not in the queue.
			if slices.ContainsFunc(e2eQueue(t, r).Jobs, func(v engine.JobView) bool { return v.ID == id }) {
				t.Errorf("the job whose retry failed is in the engine's queue view")
			}
			stored, err := env.st.Queue(t.Context())
			if err != nil {
				t.Fatalf("store.Queue: %v", err)
			}
			if slices.ContainsFunc(stored, func(j store.Job) bool { return j.ID == id }) {
				t.Errorf("the job whose retry failed is in the stored queue")
			}

			// Bitmaps: done and missing bits are as before the retry (the
			// requeue cleared the missing ones of a download retry).
			filesAfter := env.jobFiles(t, id)
			if len(filesAfter) != len(filesBefore) {
				t.Fatalf("JobFiles after the failed retry = %d files, want %d", len(filesAfter), len(filesBefore))
			}
			for i, f := range filesAfter {
				if !bytes.Equal(f.Missing, filesBefore[i].Missing) {
					t.Errorf("%s: missing bits after the failed retry = %x (%d set), want %x (%d set): the undo must restore them",
						f.Name, []byte(f.Missing), f.Missing.Count(), []byte(filesBefore[i].Missing), filesBefore[i].Missing.Count())
				}
				if !bytes.Equal(f.Done, filesBefore[i].Done) {
					t.Errorf("%s: done bits after the failed retry = %x, want %x", f.Name, []byte(f.Done), []byte(filesBefore[i].Done))
				}
			}

			// Without the cause, the retry works.
			env.rawExec(t, `DROP TRIGGER e2e_block_counters`)
			base := e2eBodies(srv)
			missing := data.article(gone)
			srv.AddArticle(missing.MessageID, missing.Body)
			var v engine.JobView
			e2eMust(t, r, "RetryJob after the cause is gone", func() error {
				var err error
				v, err = r.eng.RetryJob(t.Context(), id, tc.stage)
				return err
			})
			if v.ID != id || v.State != tc.wantState {
				t.Errorf("second RetryJob returned %q in state %q, want %q in %q", v.ID, v.State, id, tc.wantState)
			}
			env.waitCompleted(t, r, id)
			if tc.stage == engine.RetryDownload {
				if got := e2eBodies(srv) - base; got != 1 {
					t.Errorf("the second retry fetched %d articles, want 1 (the missing one)", got)
				}
			}
		})
	}
}
