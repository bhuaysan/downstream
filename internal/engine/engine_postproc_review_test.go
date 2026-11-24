package engine_test

import (
	"context"
	"testing"

	"downstream/internal/engine"
	"downstream/internal/nntp/nntptest"
	"downstream/internal/postproc"
	"downstream/internal/store"
)

// postproc.md "Pause" and "Restart": a job resumed after a pause in
// post-processing is saved as queued but still waits for
// post-processing. A restart must not run the M2 on-disk check on it
// (repair renamed a file) and must not download anything again.
func TestPostProcRestartAfterResumeBeforeProcessStarts(t *testing.T) {
	env := e2eNewEnv(t)
	data := e2eNewFile("data.bin", 40_000, 8_000, 401)
	srv := e2eFakeServer(t, nntptest.Config{}, data)
	env.addServer(t, srv, "Primary", 0, 4)

	fk1 := newPPFake(t, env)
	gRun, gSecond := fk1.gate(), fk1.gate()
	fk1.scripts = []ppFunc{
		ppRenameAndBlock(t, gRun, "data.bin", "renamed.bin", store.StateVerifying, store.StateExtracting),
		// After the resume: wait before entering any stage, so the job
		// stays saved as queued, until the engine stops.
		func(ctx context.Context, _ postproc.Job, _ postproc.Reporter) postproc.Outcome {
			gSecond.signal()
			<-ctx.Done()
			return postproc.Outcome{}
		},
	}
	r1 := ppStart(t, env, fk1)
	id := e2eAdd(t, r1.eng, engine.AddRequest{Data: e2eNZB(t, "Resumed Restart", data)}).ID
	ppAwait(t, env, r1, id, gRun, "extracting")
	base := e2eBodies(srv)
	if err := e2eDo(t, r1, func() error { return r1.eng.PauseJob(t.Context(), id) }); err != nil {
		t.Fatalf("PauseJob: %v", err)
	}
	if err := e2eDo(t, r1, func() error { return r1.eng.ResumeJob(t.Context(), id) }); err != nil {
		t.Fatalf("ResumeJob: %v", err)
	}
	ppAwait(t, env, r1, id, gSecond, "the second call")
	r1.stop(t)
	if got := env.job(t, id).State; got != store.StateQueued {
		t.Fatalf("stored state after resume and stop = %q, want queued", got)
	}

	fk2 := newPPFake(t, env)
	r2 := ppStart(t, env, fk2)
	ppWaitCalls(t, env, r2, fk2, id, 1)
	env.waitCompleted(t, r2, id)
	if got := fk2.call(0).Job.Start; got != store.StateVerifying {
		t.Errorf("Start after the restart = %q, want verifying", got)
	}
	if got := e2eBodies(srv); got != base {
		t.Errorf("%d BODY commands after the restart, want %d: the renamed file must not be fetched again", got, base)
	}
	env.assertAbsent(t, id, "data.bin")
}

// postproc.md "Pause": a pause cancels the running tool. A Process that
// reports the killed tool as a failure must not move the paused job to
// the history; it starts again at verifying when resumed.
func TestPostProcPauseWinsOverAFailureOfTheCancelledRun(t *testing.T) {
	env := e2eNewEnv(t)
	data := e2eNewFile("data.bin", 24_000, 8_000, 402)
	srv := e2eFakeServer(t, nntptest.Config{}, data)
	env.addServer(t, srv, "Primary", 0, 4)

	fk := newPPFake(t, env)
	gExt := fk.gate()
	fk.scripts = []ppFunc{func(ctx context.Context, j postproc.Job, r postproc.Reporter) postproc.Outcome {
		if !ppStages(ctx, r, j.ID, store.StateVerifying, store.StateExtracting) {
			return postproc.Outcome{}
		}
		gExt.signal()
		<-ctx.Done()
		return postproc.Outcome{Status: store.StateFailed, FailedStage: store.StateExtracting, FailureReason: "unrar: signal: killed"}
	}}
	r := ppStart(t, env, fk)
	id := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "Killed", data)}).ID
	ppAwait(t, env, r, id, gExt, "extracting")
	if err := e2eDo(t, r, func() error { return r.eng.PauseJob(t.Context(), id) }); err != nil {
		t.Fatalf("PauseJob: %v", err)
	}
	ppNoMoreCalls(t, fk, 1, "the job is paused")
	if got := env.job(t, id).State; got != store.StatePaused {
		t.Fatalf("stored state = %q, want paused: the cancelled run's failure must be ignored", got)
	}
	if err := e2eDo(t, r, func() error { return r.eng.ResumeJob(t.Context(), id) }); err != nil {
		t.Fatalf("ResumeJob: %v", err)
	}
	ppWaitCalls(t, env, r, fk, id, 2)
	env.waitCompleted(t, r, id)
	if got := fk.call(1).Job.Start; got != store.StateVerifying {
		t.Errorf("Start after resume = %q, want verifying", got)
	}
}
