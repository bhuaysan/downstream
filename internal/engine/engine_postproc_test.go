package engine_test

// Tests of the engine's post-processing integration (docs/postproc.md,
// "Who owns what", "State machine", "Asking the engine for more recovery
// blocks", "Changes outside postproc"). The post-processor is a scripted
// fake (engine_postproc_helpers_test.go); articles come from nntptest.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"downstream/internal/engine"
	"downstream/internal/nntp/nntptest"
	"downstream/internal/nzb"
	"downstream/internal/postproc"
	"downstream/internal/store"
)

// ---------------------------------------------------------------------------
// A. Clean pass.

// postproc.md "Changes outside postproc": finishDownload starts
// post-processing instead of finishing the job; Job/Outcome/Reporter in
// postproc.go. "Job log and history": each stage starts with Reporter.Stage,
// which the engine saves and publishes; Progress is published with the next
// job.updated; the engine writes the history entry.
func TestPostProcCleanPass(t *testing.T) {
	env := e2eNewEnv(t)
	rar := e2eNewFile("data.rar", 30_000, 8_000, 201)
	idx := e2eNewFile("data.par2", 4_000, 4_000, 202)
	v1 := e2eNewFile("data.vol00+01.par2", 8_000, 4_000, 203)
	v2 := e2eNewFile("data.vol01+02.par2", 12_000, 4_000, 204)
	all := []e2eFile{rar, idx, v1, v2}
	srv := e2eFakeServer(t, nntptest.Config{}, all...)
	env.addServer(t, srv, "Primary", 0, 4)

	fk := newPPFake(t, env)
	gVer, gExt, gClean := fk.gate(), fk.gate(), fk.gate()
	outDir := filepath.Join(env.paths.Completed, "Clean Pass")
	fk.scripts = []ppFunc{func(ctx context.Context, j postproc.Job, r postproc.Reporter) postproc.Outcome {
		if err := r.Stage(ctx, j.ID, store.StateVerifying); err != nil {
			return postproc.Outcome{}
		}
		r.Progress(j.ID, 0.5)
		if !gVer.wait(ctx) {
			return postproc.Outcome{}
		}
		if err := r.Stage(ctx, j.ID, store.StateExtracting); err != nil {
			return postproc.Outcome{}
		}
		if !gExt.wait(ctx) {
			return postproc.Outcome{}
		}
		if err := r.Stage(ctx, j.ID, store.StateCleaning); err != nil {
			return postproc.Outcome{}
		}
		if !gClean.wait(ctx) {
			return postproc.Outcome{}
		}
		return postproc.Outcome{Status: store.StateCompleted, OutputPath: outDir}
	}}

	// Only the collecting goroutine touches seen.
	seen := map[store.JobState]bool{}
	hook := func(ev engine.Event) {
		if ev.Type != engine.EventJobUpdated {
			return
		}
		v, ok := ev.Data.(engine.JobView)
		if !ok {
			return
		}
		switch v.State {
		case store.StateQueued, store.StateDownloading:
			// views.go StageProgress: nil during the download.
			if v.StageProgress != nil {
				t.Errorf("job.updated in state %s has StageProgress %v, want nil while downloading", v.State, *v.StageProgress)
			}
		case store.StateVerifying, store.StateExtracting, store.StateCleaning:
			if seen[v.State] {
				return
			}
			seen[v.State] = true
			// engine.go "Commands ... save every state change to the store
			// before they publish it"; the fake is held in the stage, so
			// the stored state is the event's state.
			j, err := env.st.Job(context.Background(), v.ID)
			if err != nil {
				t.Errorf("store.Job(%s) in the event hook: %v", v.ID, err)
				return
			}
			if j.State != v.State {
				t.Errorf("job.updated %s arrived while the stored state is %s: a state must be saved before it is published", v.State, j.State)
			}
		}
	}

	r := ppStart(t, env, fk)
	evs := e2eSubscribe(t, r.eng, hook)
	added := e2eAdd(t, r.eng, engine.AddRequest{Data: ppNZB(t, "Clean Pass", "s3cret", all...)})
	id := added.ID

	ppAwait(t, env, r, id, gVer, "verifying")
	call := fk.call(0).Job
	// postproc.go Job: one call, with everything the stages need.
	if call.ID != id || call.Name != added.Name {
		t.Errorf("Job ID/Name = %q/%q, want %q/%q", call.ID, call.Name, id, added.Name)
	}
	if want := env.jobDir(t, id); call.Dir != want || !filepath.IsAbs(call.Dir) {
		t.Errorf("Job.Dir = %q, want the absolute job directory %q", call.Dir, want)
	}
	if call.CompletedDir != env.paths.Completed {
		t.Errorf("Job.CompletedDir = %q, want %q", call.CompletedDir, env.paths.Completed)
	}
	if want := ppDefaultCategory(t, env); call.Category != want {
		t.Errorf("Job.Category = %q, want the default category %q", call.Category, want)
	}
	if call.Password != "s3cret" {
		t.Errorf("Job.Password = %q, want the NZB's password", call.Password)
	}
	// store.CreateJob: SizeBytes and TotalArticles count held-back files too.
	if call.SizeBytes != e2eNZBBytes(all...) || call.TotalArticles != e2eSegments(all...) {
		t.Errorf("Job size/articles = %d/%d, want %d/%d (all files, held back included)",
			call.SizeBytes, call.TotalArticles, e2eNZBBytes(all...), e2eSegments(all...))
	}
	if call.MissingArticles != 0 {
		t.Errorf("Job.MissingArticles = %d, want 0", call.MissingArticles)
	}
	wantFiles := []postproc.File{
		{Name: "data.rar", Kind: nzb.KindRar},
		{Name: "data.par2", Kind: nzb.KindPar2Index},
		{Name: "data.vol00+01.par2", Kind: nzb.KindPar2Volume, HeldBack: true},
		{Name: "data.vol01+02.par2", Kind: nzb.KindPar2Volume, HeldBack: true},
	}
	if !slices.Equal(call.Files, wantFiles) {
		t.Errorf("Job.Files = %+v, want %+v (NZB order)", call.Files, wantFiles)
	}
	// postproc.go Job.HeldBackBlocks: .vol00+01 has 1 block, .vol01+02 has 2.
	if call.HeldBackBlocks != 3 {
		t.Errorf("Job.HeldBackBlocks = %d, want 3", call.HeldBackBlocks)
	}
	if call.Start != store.StateVerifying || call.OutputPath != "" {
		t.Errorf("Job.Start/OutputPath = %q/%q, want verifying and empty", call.Start, call.OutputPath)
	}

	if got := env.job(t, id).State; got != store.StateVerifying {
		t.Errorf("stored state in verifying = %q", got)
	}
	// postproc.md: post-processing jobs count as active with 0 bytes left.
	assertPPStatus(t, r)
	evs.waitFor(t, r, "job.updated with StageProgress 0.5", func(ev engine.Event) bool {
		v, ok := ev.Data.(engine.JobView)
		return ev.Type == engine.EventJobUpdated && ok && v.ID == id && v.State == store.StateVerifying &&
			v.StageProgress != nil && *v.StageProgress == 0.5
	})
	gVer.open()

	ppAwait(t, env, r, id, gExt, "extracting")
	evs.waitFor(t, r, "job.updated extracting", e2eJobUpdated(id, store.StateExtracting))
	if got := env.job(t, id).State; got != store.StateExtracting {
		t.Errorf("stored state in extracting = %q", got)
	}
	assertPPStatus(t, r)
	gExt.open()

	ppAwait(t, env, r, id, gClean, "cleaning")
	evs.waitFor(t, r, "job.updated cleaning", e2eJobUpdated(id, store.StateCleaning))
	if got := env.job(t, id).State; got != store.StateCleaning {
		t.Errorf("stored state in cleaning = %q", got)
	}
	assertPPStatus(t, r)
	gClean.open()

	job := env.waitCompleted(t, r, id)
	evs.waitFor(t, r, "job.removed", e2eJobRemoved(id))
	evs.waitFor(t, r, "history.added (completed)", e2eHistoryAdded(id, store.StateCompleted))
	if got := fk.count(); got != 1 {
		t.Errorf("Process was called %d times, want exactly 1", got)
	}
	if job.Position != -1 {
		t.Errorf("finished job Position = %d, want -1", job.Position)
	}
	h, err := env.st.HistoryEntry(t.Context(), id)
	if err != nil {
		t.Fatalf("store.HistoryEntry: %v", err)
	}
	if h.Status != store.StateCompleted || h.OutputPath != outDir {
		t.Errorf("history entry = status %q output %q, want completed %q (the outcome's path)", h.Status, h.OutputPath, outDir)
	}
	if h.FailureReason != "" || h.FailedStage != "" {
		t.Errorf("completed history entry has failure %q at %q", h.FailureReason, h.FailedStage)
	}
	// Stage order in the job's timeline.
	stages, err := env.st.JobStages(t.Context(), id)
	if err != nil {
		t.Fatalf("store.JobStages: %v", err)
	}
	var names []store.JobState
	for _, s := range stages {
		names = append(names, s.Stage)
	}
	want := []store.JobState{store.StateDownloading, store.StateVerifying, store.StateExtracting, store.StateCleaning, store.StateCompleted}
	if !slices.Equal(names, want) {
		t.Errorf("job stages = %v, want %v", names, want)
	}
	if got := ppStatesOfEnded(t, r, evs, id, store.StateCompleted); !ppHasSubsequence(got, store.StateVerifying, store.StateExtracting, store.StateCleaning) {
		t.Errorf("job.updated states = %v, want verifying, extracting, cleaning in that order", got)
	}
	// Only the files that are not held back were fetched.
	if got, want := e2eBodies(srv), e2eSegments(rar, idx); got != want {
		t.Errorf("server received %d BODY commands, want %d (held-back volumes stay on the server)", got, want)
	}
}

// assertPPStatus checks the status while a job is in a post-processing
// stage.
func assertPPStatus(t *testing.T, r *e2eRun) {
	t.Helper()
	s := r.eng.Status()
	if s.JobsActive < 1 {
		t.Errorf("Status.JobsActive = %d while a job is post-processed, want >= 1", s.JobsActive)
	}
	if s.QueueLeftBytes != 0 {
		t.Errorf("Status.QueueLeftBytes = %d while a job is post-processed, want 0", s.QueueLeftBytes)
	}
}

// ---------------------------------------------------------------------------
// B. Asking for more recovery blocks.

// postproc.md "Asking the engine for more recovery blocks", steps 1-4: the
// download ends with volumes held back, Process returns NeedBlocks, the
// engine releases the volumes pickRecovery chooses, logs it, goes back to
// downloading and calls Process again from verifying.
func TestPostProcNeedBlocksReleasesVolumes(t *testing.T) {
	env := e2eNewEnv(t)
	data := e2eNewFile("data.bin", 40_000, 8_000, 211)
	idx := e2eNewFile("data.par2", 4_000, 4_000, 212)
	// 1, 2 and 4 blocks, with 2, 3 and 7 segments, so the BODY count tells
	// which volumes were fetched.
	v1 := e2eNewFile("data.vol00+01.par2", 8_000, 4_000, 213)
	v2 := e2eNewFile("data.vol01+02.par2", 12_000, 4_000, 214)
	v3 := e2eNewFile("data.vol03+04.par2", 28_000, 4_000, 215)
	all := []e2eFile{data, idx, v1, v2, v3}
	srv := e2eFakeServer(t, nntptest.Config{}, all...)
	env.addServer(t, srv, "Primary", 0, 4)

	fk := newPPFake(t, env)
	var base atomic.Int64
	fk.scripts = []ppFunc{func(ctx context.Context, j postproc.Job, r postproc.Reporter) postproc.Outcome {
		if !ppStages(ctx, r, j.ID, store.StateVerifying) {
			return postproc.Outcome{}
		}
		base.Store(int64(e2eBodies(srv)))
		return postproc.Outcome{Status: store.StateDownloading, NeedBlocks: 2}
	}}
	r := ppStart(t, env, fk)
	evs := e2eSubscribe(t, r.eng, nil)
	added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "Need Blocks", all...)})
	id := added.ID
	env.waitCompleted(t, r, id)

	calls := fk.snapshot()
	if len(calls) != 2 {
		t.Fatalf("Process was called %d times, want 2", len(calls))
	}
	first, second := calls[0].Job, calls[1].Job
	if first.HeldBackBlocks != 7 {
		t.Errorf("first call HeldBackBlocks = %d, want 7 (1+2+4)", first.HeldBackBlocks)
	}
	if want := []string{v1.Name, v2.Name, v3.Name}; !slices.Equal(ppHeld(first), want) {
		t.Errorf("first call held-back files = %v, want %v", ppHeld(first), want)
	}
	if first.Start != store.StateVerifying || second.Start != store.StateVerifying {
		t.Errorf("Start = %q then %q, want verifying both times", first.Start, second.Start)
	}
	// 2 blocks needed: the smallest total >= 2 is vol01+02 alone.
	if second.HeldBackBlocks != 5 {
		t.Errorf("second call HeldBackBlocks = %d, want 5 (1+4)", second.HeldBackBlocks)
	}
	if want := []string{v1.Name, v3.Name}; !slices.Equal(ppHeld(second), want) {
		t.Errorf("second call held-back files = %v, want %v", ppHeld(second), want)
	}
	if !slices.Equal(ppFileNames(first), ppFileNames(second)) {
		t.Errorf("file lists differ between the calls: %v and %v", ppFileNames(first), ppFileNames(second))
	}

	// Exactly the released volume was fetched, nothing else again.
	if got, want := e2eBodies(srv)-int(base.Load()), v2.segments(); got != want {
		t.Errorf("%d BODY commands after the first Process call, want %d (the articles of %s only)", got, want, v2.Name)
	}
	for _, f := range env.jobFiles(t, id) {
		if want := f.Name != v2.Name && f.Kind == nzb.KindPar2Volume.String(); f.HeldBack != want {
			t.Errorf("stored file %s HeldBack = %v, want %v", f.Name, f.HeldBack, want)
		}
	}
	env.assertFile(t, id, v2)
	env.assertAbsent(t, id, v1.Name)
	env.assertAbsent(t, id, v3.Name)

	if got := ppStatesOfEnded(t, r, evs, id, store.StateCompleted); !ppHasSubsequence(got, store.StateVerifying, store.StateDownloading, store.StateVerifying) {
		t.Errorf("job.updated states = %v, want verifying, then downloading, then verifying again", got)
	}
	d := e2eDetail(t, r, id)
	found := slices.ContainsFunc(d.Log, func(e store.LogEntry) bool {
		return e.Level == "info" && strings.Contains(e.Message, "Fetching 2 more recovery blocks")
	})
	if !found {
		t.Errorf("job log has no info line containing %q: %+v", "Fetching 2 more recovery blocks", d.Log)
	}
}

// postproc.md steps 3 and 5: when nothing is held back, NeedBlocks fails
// the job; every round releases what is there, and the set is finite.
func TestPostProcNeedBlocksNothingLeft(t *testing.T) {
	tests := []struct {
		name    string
		volumes bool
		// scripts, per call
		first, second *postproc.Outcome
		secondStage   store.JobState
		wantCalls     int
		wantReason    string
		wantStage     store.JobState
	}{
		{
			name:       "no volumes in the NZB",
			first:      &postproc.Outcome{Status: store.StateDownloading, NeedBlocks: 3},
			wantCalls:  1,
			wantReason: "Repair failed: needs 3 more recovery blocks, none left on any server.",
			wantStage:  store.StateVerifying,
		},
		{
			// docs/postproc.md: "If the released volumes themselves have
			// missing articles, the next verify asks again for what is still
			// short, or the job fails when nothing is left." The first
			// request is more than the volumes hold: all are released.
			name:        "every volume released, still short, in repairing",
			volumes:     true,
			first:       &postproc.Outcome{Status: store.StateDownloading, NeedBlocks: 100},
			second:      &postproc.Outcome{Status: store.StateDownloading, NeedBlocks: 5},
			secondStage: store.StateRepairing,
			wantCalls:   2,
			wantReason:  "Repair failed: needs 5 more recovery blocks, none left on any server.",
			wantStage:   store.StateRepairing,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := e2eNewEnv(t)
			data := e2eNewFile("data.bin", 24_000, 8_000, 221)
			idx := e2eNewFile("data.par2", 4_000, 4_000, 222)
			v1 := e2eNewFile("data.vol00+01.par2", 8_000, 4_000, 223)
			v2 := e2eNewFile("data.vol01+02.par2", 12_000, 4_000, 224)
			files := []e2eFile{data, idx}
			if tc.volumes {
				files = append(files, v1, v2)
			}
			srv := e2eFakeServer(t, nntptest.Config{}, files...)
			env.addServer(t, srv, "Primary", 0, 4)

			fk := newPPFake(t, env)
			var base atomic.Int64
			fk.scripts = []ppFunc{func(ctx context.Context, j postproc.Job, r postproc.Reporter) postproc.Outcome {
				if !ppStages(ctx, r, j.ID, store.StateVerifying) {
					return postproc.Outcome{}
				}
				base.Store(int64(e2eBodies(srv)))
				return *tc.first
			}}
			if tc.second != nil {
				fk.scripts = append(fk.scripts, func(ctx context.Context, j postproc.Job, r postproc.Reporter) postproc.Outcome {
					if !ppStages(ctx, r, j.ID, ppPath(tc.secondStage)...) {
						return postproc.Outcome{}
					}
					return *tc.second
				})
			}
			r := ppStart(t, env, fk)
			evs := e2eSubscribe(t, r.eng, nil)
			added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "No Blocks", files...)})
			ppWaitFailed(t, env, r, added.ID)
			evs.waitFor(t, r, "history.added (failed)", e2eHistoryAdded(added.ID, store.StateFailed))

			if got := fk.count(); got != tc.wantCalls {
				t.Errorf("Process was called %d times, want %d", got, tc.wantCalls)
			}
			h, err := env.st.HistoryEntry(t.Context(), added.ID)
			if err != nil {
				t.Fatalf("store.HistoryEntry: %v", err)
			}
			if h.Status != store.StateFailed || h.FailureReason != tc.wantReason || h.FailedStage != tc.wantStage {
				t.Errorf("history = status %q reason %q stage %q, want failed %q at %q", h.Status, h.FailureReason, h.FailedStage, tc.wantReason, tc.wantStage)
			}
			if tc.volumes {
				// The 100 blocks asked for are more than the volumes hold:
				// all of them were released and fetched.
				if got, want := e2eBodies(srv)-int(base.Load()), v1.segments()+v2.segments(); got != want {
					t.Errorf("%d BODY commands after the first call, want %d (both volumes)", got, want)
				}
			}
		})
	}
}

// ---------------------------------------------------------------------------
// C. Failure.

// postproc.md "Job log and history": the engine writes the history entry
// with the stage, plain reason and tool output; "Retry": a failed job keeps
// the NZB and the bitmaps; failed jobs are never moved.
func TestPostProcFailedJobKeepsLogOutputAndFiles(t *testing.T) {
	env := e2eNewEnv(t)
	data := e2eNewFile("data.bin", 40_000, 8_000, 231)
	srv := e2eFakeServer(t, nntptest.Config{}, data)
	env.addServer(t, srv, "Primary", 0, 4)

	const reason = "Repair failed: not enough recovery blocks."
	const output = "par2 output tail\nYou need 5 more recovery blocks"
	fk := newPPFake(t, env)
	fk.scripts = []ppFunc{func(ctx context.Context, j postproc.Job, r postproc.Reporter) postproc.Outcome {
		if !ppStages(ctx, r, j.ID, store.StateVerifying, store.StateRepairing) {
			return postproc.Outcome{}
		}
		// What postproc does: the failure reason goes to the job log.
		err := env.st.AppendLog(ctx, j.ID, store.LogEntry{At: time.Now(), Stage: store.StateRepairing, Level: "error", Message: reason})
		if err != nil {
			t.Errorf("AppendLog: %v", err)
		}
		return postproc.Outcome{Status: store.StateFailed, FailedStage: store.StateRepairing, FailureReason: reason, FailureOutput: output}
	}}
	r := ppStart(t, env, fk)
	evs := e2eSubscribe(t, r.eng, nil)
	added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "Failing Job", data)})
	id := added.ID
	job := ppWaitFailed(t, env, r, id)
	evs.waitFor(t, r, "history.added (failed)", e2eHistoryAdded(id, store.StateFailed))
	evs.waitFor(t, r, "job.removed", e2eJobRemoved(id))

	if job.FailureReason != reason || job.FailureOutput != output || job.Position != -1 {
		t.Errorf("stored job = reason %q output %q position %d, want %q, %q, -1", job.FailureReason, job.FailureOutput, job.Position, reason, output)
	}
	h, err := env.st.HistoryEntry(t.Context(), id)
	if err != nil {
		t.Fatalf("store.HistoryEntry: %v", err)
	}
	if h.Status != store.StateFailed || h.FailedStage != store.StateRepairing || h.FailureReason != reason || h.FailureOutput != output {
		t.Errorf("history = status %q stage %q reason %q output %q, want failed, repairing, %q, %q",
			h.Status, h.FailedStage, h.FailureReason, h.FailureOutput, reason, output)
	}
	d := e2eDetail(t, r, id)
	if d.FailureReason != reason || d.FailureOutput != output {
		t.Errorf("detail failure = %q / %q, want %q / %q", d.FailureReason, d.FailureOutput, reason, output)
	}
	if !slices.ContainsFunc(d.Log, func(e store.LogEntry) bool {
		return e.Stage == store.StateRepairing && e.Level == "error" && e.Message == reason
	}) {
		t.Errorf("detail log has no error line %q for repairing: %+v", reason, d.Log)
	}
	// The NZB and the done bits are kept for a retry; the files stay where
	// they were downloaded.
	if nzbData, err := env.st.JobNZB(t.Context(), id); err != nil || len(nzbData) == 0 {
		t.Errorf("store.JobNZB of the failed job = %d bytes, %v; want the NZB kept", len(nzbData), err)
	}
	if got := env.doneBits(t, id); got != data.segments() {
		t.Errorf("failed job has %d done bits, want %d kept", got, data.segments())
	}
	env.assertFile(t, id, data)
}

// postproc.go Outcome.Status: only StateCompleted, StateFailed,
// StateDownloading and "" are defined. Anything else must not complete the
// job.
func TestPostProcUnexpectedStatusFailsTheJob(t *testing.T) {
	env := e2eNewEnv(t)
	data := e2eNewFile("data.bin", 16_000, 8_000, 241)
	srv := e2eFakeServer(t, nntptest.Config{}, data)
	env.addServer(t, srv, "Primary", 0, 2)

	fk := newPPFake(t, env)
	fk.scripts = []ppFunc{func(ctx context.Context, j postproc.Job, r postproc.Reporter) postproc.Outcome {
		if !ppStages(ctx, r, j.ID, store.StateVerifying) {
			return postproc.Outcome{}
		}
		return postproc.Outcome{Status: store.StateVerifying}
	}}
	r := ppStart(t, env, fk)
	added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "Odd Status", data)})
	job := ppWaitFailed(t, env, r, added.ID)
	if job.FailureReason == "" {
		t.Error("a job finished because of an unexpected Outcome.Status has no FailureReason")
	}
	h, err := env.st.HistoryEntry(t.Context(), added.ID)
	if err != nil || h.Status != store.StateFailed {
		t.Errorf("history entry = %+v, %v; want failed", h, err)
	}
}

// ---------------------------------------------------------------------------
// D. Pause and resume.

// postproc.md "Pause": pausing a job in verifying, repairing or extracting
// cancels Process and saves paused; resume saves queued and the engine
// starts again at verifying without downloading.
func TestPostProcPauseCancelsProcessAndResumeRestartsAtVerifying(t *testing.T) {
	env := e2eNewEnv(t)
	data := e2eNewFile("data.bin", 40_000, 8_000, 251)
	srv := e2eFakeServer(t, nntptest.Config{}, data)
	env.addServer(t, srv, "Primary", 0, 4)

	fk := newPPFake(t, env)
	gRun, gStart := fk.gate(), fk.gate()
	fk.scripts = []ppFunc{
		func(ctx context.Context, j postproc.Job, r postproc.Reporter) postproc.Outcome {
			if !ppStages(ctx, r, j.ID, store.StateVerifying, store.StateExtracting) {
				return postproc.Outcome{}
			}
			gRun.signal()
			<-ctx.Done()
			return postproc.Outcome{}
		},
		func(ctx context.Context, j postproc.Job, r postproc.Reporter) postproc.Outcome {
			// Held before the first Stage: the stored state is what resume
			// saved.
			if !gStart.wait(ctx) {
				return postproc.Outcome{}
			}
			return fk.complete(ctx, j, r)
		},
	}
	r := ppStart(t, env, fk)
	evs := e2eSubscribe(t, r.eng, nil)
	added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "Pause Me", data)})
	id := added.ID
	ppAwait(t, env, r, id, gRun, "extracting")
	base := e2eBodies(srv)

	if err := e2eDo(t, r, func() error { return r.eng.PauseJob(t.Context(), id) }); err != nil {
		t.Fatalf("PauseJob in extracting: %v", err)
	}
	if got := env.job(t, id).State; got != store.StatePaused {
		t.Errorf("stored state after PauseJob = %q, want paused", got)
	}
	evs.waitFor(t, r, "job.updated paused", e2eJobUpdated(id, store.StatePaused))
	select {
	case <-fk.call(0).Ctx.Done():
	case <-time.After(2 * time.Second):
		t.Error("the Process context was not cancelled within 2 s of PauseJob")
	}
	ppNoMoreCalls(t, fk, 1, "a paused job is not post-processed")

	if err := e2eDo(t, r, func() error { return r.eng.ResumeJob(t.Context(), id) }); err != nil {
		t.Fatalf("ResumeJob: %v", err)
	}
	ppAwait(t, env, r, id, gStart, "the second Process call")
	if got := env.job(t, id).State; got != store.StateQueued {
		t.Errorf("stored state after ResumeJob = %q, want queued", got)
	}
	gStart.open()
	env.waitCompleted(t, r, id)
	if got := fk.call(1).Job.Start; got != store.StateVerifying {
		t.Errorf("second call Start = %q, want verifying", got)
	}
	if got := e2eBodies(srv); got != base {
		t.Errorf("%d BODY commands after the resume, want %d: nothing is downloaded again", got, base)
	}
}

// postproc.md "Pause": pausing a job in cleaning returns ErrInvalidState,
// because cleaning deletes par2 files and cannot restart at verify.
func TestPostProcPauseInCleaningIsRefused(t *testing.T) {
	env := e2eNewEnv(t)
	data := e2eNewFile("data.bin", 16_000, 8_000, 261)
	srv := e2eFakeServer(t, nntptest.Config{}, data)
	env.addServer(t, srv, "Primary", 0, 2)

	fk := newPPFake(t, env)
	gClean := fk.gate()
	fk.scripts = []ppFunc{func(ctx context.Context, j postproc.Job, r postproc.Reporter) postproc.Outcome {
		if !ppStages(ctx, r, j.ID, store.StateVerifying, store.StateExtracting, store.StateCleaning) {
			return postproc.Outcome{}
		}
		gClean.waitNoCtx()
		return fk.done(j)
	}}
	r := ppStart(t, env, fk)
	added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "Clean Pause", data)})
	id := added.ID
	ppAwait(t, env, r, id, gClean, "cleaning")

	err := e2eDo(t, r, func() error { return r.eng.PauseJob(t.Context(), id) })
	if !errors.Is(err, engine.ErrInvalidState) {
		t.Errorf("PauseJob in cleaning = %v, want ErrInvalidState", err)
	}
	if got := env.job(t, id).State; got != store.StateCleaning {
		t.Errorf("stored state after the refused pause = %q, want cleaning", got)
	}
	time.Sleep(ppQuiet / 3)
	if err := fk.call(0).Ctx.Err(); err != nil {
		t.Errorf("the Process context was cancelled (%v) by a refused pause", err)
	}
	gClean.open()
	env.waitCompleted(t, r, id)
}

// postproc.md "Pause": the global queue pause stops downloads, not
// post-processing.
func TestPostProcGlobalPauseDoesNotStopProcessing(t *testing.T) {
	env := e2eNewEnv(t)
	data := e2eNewFile("data.bin", 16_000, 8_000, 271)
	srv := e2eFakeServer(t, nntptest.Config{}, data)
	env.addServer(t, srv, "Primary", 0, 2)

	fk := newPPFake(t, env)
	gVer := fk.gate()
	fk.scripts = []ppFunc{func(ctx context.Context, j postproc.Job, r postproc.Reporter) postproc.Outcome {
		if !ppStages(ctx, r, j.ID, store.StateVerifying) {
			return postproc.Outcome{}
		}
		gVer.waitNoCtx()
		if !ppStages(ctx, r, j.ID, store.StateExtracting, store.StateCleaning) {
			return postproc.Outcome{}
		}
		return fk.done(j)
	}}
	r := ppStart(t, env, fk)
	added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "Global Pause", data)})
	id := added.ID
	ppAwait(t, env, r, id, gVer, "verifying")

	if err := e2eDo(t, r, func() error { return r.eng.SetPaused(t.Context(), true) }); err != nil {
		t.Fatalf("SetPaused(true): %v", err)
	}
	time.Sleep(ppQuiet / 3)
	if err := fk.call(0).Ctx.Err(); err != nil {
		t.Errorf("the Process context was cancelled (%v) by the global pause", err)
	}
	gVer.open()
	env.waitCompleted(t, r, id)
	if !r.eng.Status().Paused {
		t.Error("the queue is not paused any more at the end of the job")
	}
}

// ---------------------------------------------------------------------------
// E. Restart in a post-processing state.

// postproc.md "Restart after a crash or shutdown": a job saved in
// verifying, repairing or extracting starts again at verifying, and skips
// the M2 on-disk check, because par2 repair renames files.
func TestPostProcRestartInExtractingStartsAtVerifying(t *testing.T) {
	env := e2eNewEnv(t)
	data := e2eNewFile("data.bin", 40_000, 8_000, 281)
	srv := e2eFakeServer(t, nntptest.Config{}, data)
	env.addServer(t, srv, "Primary", 0, 4)

	fk1 := newPPFake(t, env)
	gRun := fk1.gate()
	fk1.scripts = []ppFunc{ppRenameAndBlock(t, gRun, "data.bin", "renamed.bin", store.StateVerifying, store.StateExtracting)}
	r1 := ppStart(t, env, fk1)
	added := e2eAdd(t, r1.eng, engine.AddRequest{Data: e2eNZB(t, "Restart Extract", data)})
	id := added.ID
	ppAwait(t, env, r1, id, gRun, "extracting")
	base := e2eBodies(srv)
	r1.stop(t) // Run returns nil; the Process context is cancelled

	if got := env.job(t, id).State; got != store.StateExtracting {
		t.Fatalf("stored state after the stop = %q, want extracting", got)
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
	if _, err := os.Stat(env.filePath(t, id, "renamed.bin")); err != nil {
		t.Errorf("the renamed file is gone after the restart: %v", err)
	}
}

// postproc.md "Restart ...": a job saved in cleaning resumes cleaning
// (Job.ResumeCleaning, here Start cleaning) with the stored output path.
func TestPostProcRestartInCleaningResumesCleaning(t *testing.T) {
	env := e2eNewEnv(t)
	data := e2eNewFile("data.bin", 24_000, 8_000, 291)
	srv := e2eFakeServer(t, nntptest.Config{}, data)
	env.addServer(t, srv, "Primary", 0, 4)
	dest := filepath.Join(env.paths.Completed, "Movies", "Restart Clean")

	fk1 := newPPFake(t, env)
	gRun := fk1.gate()
	fk1.scripts = []ppFunc{func(ctx context.Context, j postproc.Job, r postproc.Reporter) postproc.Outcome {
		if !ppStages(ctx, r, j.ID, store.StateVerifying, store.StateExtracting, store.StateCleaning) {
			return postproc.Outcome{}
		}
		// postproc.md "Cleanup and move": the destination is saved before
		// anything is moved.
		if err := env.st.SetOutputPath(ctx, j.ID, dest); err != nil {
			t.Errorf("SetOutputPath: %v", err)
		}
		gRun.signal()
		<-ctx.Done()
		return postproc.Outcome{}
	}}
	r1 := ppStart(t, env, fk1)
	added := e2eAdd(t, r1.eng, engine.AddRequest{Data: e2eNZB(t, "Restart Clean", data)})
	id := added.ID
	ppAwait(t, env, r1, id, gRun, "cleaning")
	base := e2eBodies(srv)
	r1.stop(t)
	if got := env.job(t, id).State; got != store.StateCleaning {
		t.Fatalf("stored state after the stop = %q, want cleaning", got)
	}

	fk2 := newPPFake(t, env)
	r2 := ppStart(t, env, fk2)
	ppWaitCalls(t, env, r2, fk2, id, 1)
	env.waitCompleted(t, r2, id)
	got := fk2.call(0).Job
	if got.Start != store.StateCleaning || got.OutputPath != dest {
		t.Errorf("after the restart Start/OutputPath = %q/%q, want cleaning and %q", got.Start, got.OutputPath, dest)
	}
	if n := e2eBodies(srv); n != base {
		t.Errorf("%d BODY commands after the restart, want %d", n, base)
	}
}

// postproc.md "Pause" and "Restart ...": a job paused in post-processing is
// still paused after a restart and is not processed; resuming it starts
// again at verifying, with no download and no on-disk check.
func TestPostProcRestartWhilePausedInExtracting(t *testing.T) {
	env := e2eNewEnv(t)
	data := e2eNewFile("data.bin", 40_000, 8_000, 301)
	srv := e2eFakeServer(t, nntptest.Config{}, data)
	env.addServer(t, srv, "Primary", 0, 4)

	fk1 := newPPFake(t, env)
	gRun := fk1.gate()
	fk1.scripts = []ppFunc{ppRenameAndBlock(t, gRun, "data.bin", "renamed.bin", store.StateVerifying, store.StateExtracting)}
	r1 := ppStart(t, env, fk1)
	added := e2eAdd(t, r1.eng, engine.AddRequest{Data: e2eNZB(t, "Paused Restart", data)})
	id := added.ID
	ppAwait(t, env, r1, id, gRun, "extracting")
	base := e2eBodies(srv)
	if err := e2eDo(t, r1, func() error { return r1.eng.PauseJob(t.Context(), id) }); err != nil {
		t.Fatalf("PauseJob: %v", err)
	}
	r1.stop(t)
	if got := env.job(t, id).State; got != store.StatePaused {
		t.Fatalf("stored state after pause and stop = %q, want paused", got)
	}

	fk2 := newPPFake(t, env)
	r2 := ppStart(t, env, fk2)
	// SetPaused needs the running engine: it tells when Run is up.
	if err := e2eDo(t, r2, func() error { return r2.eng.SetPaused(t.Context(), false) }); err != nil {
		t.Fatalf("SetPaused(false) after the restart: %v", err)
	}
	ppNoMoreCalls(t, fk2, 0, "a job paused in post-processing stays paused after a restart")
	if got := env.job(t, id).State; got != store.StatePaused {
		t.Errorf("stored state after the restart = %q, want paused", got)
	}
	if got := e2eBodies(srv); got != base {
		t.Errorf("%d BODY commands after the restart, want %d", got, base)
	}

	if err := e2eDo(t, r2, func() error { return r2.eng.ResumeJob(t.Context(), id) }); err != nil {
		t.Fatalf("ResumeJob: %v", err)
	}
	ppWaitCalls(t, env, r2, fk2, id, 1)
	env.waitCompleted(t, r2, id)
	if got := fk2.call(0).Job.Start; got != store.StateVerifying {
		t.Errorf("Start after resume = %q, want verifying", got)
	}
	if got := e2eBodies(srv); got != base {
		t.Errorf("%d BODY commands after the resume, want %d: the renamed file must not be fetched again", got, base)
	}
	env.assertAbsent(t, id, "data.bin")
}

// ppRenameAndBlock returns a script that enters the stages, renames a file
// in the job directory like a par2 repair does, signals g and blocks until
// its context is cancelled.
func ppRenameAndBlock(t *testing.T, g *ppGate, from, to string, stages ...store.JobState) ppFunc {
	return func(ctx context.Context, j postproc.Job, r postproc.Reporter) postproc.Outcome {
		if !ppStages(ctx, r, j.ID, stages...) {
			return postproc.Outcome{}
		}
		if err := os.Rename(filepath.Join(j.Dir, from), filepath.Join(j.Dir, to)); err != nil {
			t.Errorf("rename %s in the job directory: %v", from, err)
		}
		g.signal()
		<-ctx.Done()
		return postproc.Outcome{}
	}
}

// ---------------------------------------------------------------------------
// F. Delete.

// postproc.md "Delete": DeleteJob during post-processing cancels Process,
// waits for it to return, then deletes as in M2.
func TestPostProcDeleteWaitsForProcess(t *testing.T) {
	env := e2eNewEnv(t)
	data := e2eNewFile("data.bin", 24_000, 8_000, 311)
	srv := e2eFakeServer(t, nntptest.Config{}, data)
	env.addServer(t, srv, "Primary", 0, 4)

	fk := newPPFake(t, env)
	gVer := fk.gate()
	var returned atomic.Bool
	fk.scripts = []ppFunc{func(ctx context.Context, j postproc.Job, r postproc.Reporter) postproc.Outcome {
		if !ppStages(ctx, r, j.ID, store.StateVerifying) {
			return postproc.Outcome{}
		}
		gVer.signal()
		<-ctx.Done()
		time.Sleep(100 * time.Millisecond) // a tool that takes a moment to die
		returned.Store(true)
		return postproc.Outcome{}
	}}
	r := ppStart(t, env, fk)
	evs := e2eSubscribe(t, r.eng, nil)
	added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "Delete Me", data)})
	id := added.ID
	ppAwait(t, env, r, id, gVer, "verifying")
	dir := env.jobDir(t, id)

	if err := e2eDo(t, r, func() error { return r.eng.DeleteJob(t.Context(), id, true) }); err != nil {
		t.Fatalf("DeleteJob: %v", err)
	}
	if !returned.Load() {
		t.Error("DeleteJob returned before Process returned")
	}
	if _, err := env.st.Job(t.Context(), id); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("store.Job after DeleteJob = %v, want ErrNotFound", err)
	}
	evs.waitFor(t, r, "job.removed", e2eJobRemoved(id))
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("job directory after DeleteJob: stat error %v, want it removed", err)
	}
	if n := e2eQueue(t, r); len(n.Jobs) != 0 {
		t.Errorf("queue after DeleteJob has %d jobs, want 0", len(n.Jobs))
	}
}

// ---------------------------------------------------------------------------
// G. Retry.

// postproc.md "Retry", download: the done bits were kept and the missing
// bits are cleared, so only the missing segment is fetched again; then
// post-processing runs from verifying. The job keeps its id and goes to the
// end of the queue. "Asking the engine for more recovery blocks": a missing
// segment no longer releases the held-back volumes (the M2 stop-gap is
// dropped).
func TestPostProcRetryDownloadFetchesOnlyMissingSegments(t *testing.T) {
	env := e2eNewEnv(t)
	data := e2eNewFile("data.bin", 40_000, 8_000, 321)
	idx := e2eNewFile("data.par2", 4_000, 4_000, 322)
	vol := e2eNewFile("data.vol00+01.par2", 8_000, 4_000, 323)
	srv := nntptest.Start(t, nntptest.Config{})
	const gone = 2
	for i, a := range data.Post.Articles {
		if i != gone {
			srv.AddArticle(a.MessageID, a.Body)
		}
	}
	srv.AddPost(idx.Post)
	srv.AddPost(vol.Post)
	env.addServer(t, srv, "Primary", 0, 4)

	fk := newPPFake(t, env)
	snap := make(chan store.Job, 1)
	fk.scripts = []ppFunc{
		fk.failAt(store.StateVerifying, "Repair failed: not enough data."),
		func(ctx context.Context, j postproc.Job, r postproc.Reporter) postproc.Outcome {
			rec, err := env.st.Job(ctx, j.ID)
			if err != nil {
				t.Errorf("store.Job in the second call: %v", err)
			}
			snap <- rec
			return fk.complete(ctx, j, r)
		},
	}
	r := ppStart(t, env, fk)
	e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "Filler A", e2eNewFile("filler-a.bin", 4_000, 4_000, 324)), Paused: true})
	added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "Retry Download", data, idx, vol)})
	id := added.ID
	ppWaitFailed(t, env, r, id)
	first := fk.call(0).Job
	if first.MissingArticles != 1 {
		t.Errorf("first call MissingArticles = %d, want 1", first.MissingArticles)
	}
	if want := []string{vol.Name}; !slices.Equal(ppHeld(first), want) {
		t.Errorf("first call held-back files = %v, want %v: a missing segment must not release volumes", ppHeld(first), want)
	}
	before := e2eBodies(srv)
	if want := e2eSegments(data, idx); before != want {
		t.Errorf("first run fetched %d articles, want %d (the volume stays held back)", before, want)
	}
	e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "Filler B", e2eNewFile("filler-b.bin", 4_000, 4_000, 325)), Paused: true})

	// The article turns up on the server.
	missing := data.article(gone)
	srv.AddArticle(missing.MessageID, missing.Body)
	var v engine.JobView
	e2eMust(t, r, "RetryJob(download)", func() error {
		var err error
		v, err = r.eng.RetryJob(t.Context(), id, engine.RetryDownload)
		return err
	})
	if v.ID != id || v.State != store.StateQueued {
		t.Errorf("RetryJob returned job %q in state %q, want %q queued", v.ID, v.State, id)
	}
	// The job was at position 1 before it failed; it is put last.
	if v.Position != 2 {
		t.Errorf("RetryJob Position = %d, want 2 (behind both paused fillers)", v.Position)
	}
	if _, err := env.st.HistoryEntry(t.Context(), id); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("history entry after a retry = %v, want ErrNotFound", err)
	}

	env.waitCompleted(t, r, id)
	if got := e2eBodies(srv) - before; got != 1 {
		t.Errorf("the retry fetched %d articles, want 1 (the missing one only)", got)
	}
	second := fk.call(1).Job
	if second.Start != store.StateVerifying || second.MissingArticles != 0 {
		t.Errorf("second call Start/MissingArticles = %q/%d, want verifying/0", second.Start, second.MissingArticles)
	}
	rec := <-snap
	if rec.MissingArticles != 0 {
		t.Errorf("stored MissingArticles at the second call = %d, want 0", rec.MissingArticles)
	}
	if want := e2eNZBBytes(data, idx); rec.DoneBytes != want {
		t.Errorf("stored DoneBytes at the second call = %d, want %d (the files that are not held back)", rec.DoneBytes, want)
	}
	env.assertFile(t, id, data)
}

// postproc.md "Retry": repair starts at verifying, extract at extracting;
// neither downloads anything.
func TestPostProcRetryFromLaterStages(t *testing.T) {
	tests := []struct {
		name      string
		failStage store.JobState
		stage     engine.RetryStage
		wantView  store.JobState
		wantStart store.JobState
	}{
		{name: "repair after a failed repair", failStage: store.StateRepairing, stage: engine.RetryRepair, wantView: store.StateVerifying, wantStart: store.StateVerifying},
		{name: "extract after a failed extract", failStage: store.StateExtracting, stage: engine.RetryExtract, wantView: store.StateExtracting, wantStart: store.StateExtracting},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := e2eNewEnv(t)
			data := e2eNewFile("data.bin", 40_000, 8_000, 331)
			srv := e2eFakeServer(t, nntptest.Config{}, data)
			env.addServer(t, srv, "Primary", 0, 4)

			fk := newPPFake(t, env)
			fk.scripts = []ppFunc{fk.failAt(tc.failStage, "It failed.")}
			r := ppStart(t, env, fk)
			added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "Retry Later", data)})
			id := added.ID
			ppWaitFailed(t, env, r, id)
			base := e2eBodies(srv)

			var v engine.JobView
			e2eMust(t, r, "RetryJob", func() error {
				var err error
				v, err = r.eng.RetryJob(t.Context(), id, tc.stage)
				return err
			})
			if v.ID != id || v.State != tc.wantView || v.Position != 0 {
				t.Errorf("RetryJob returned %q in state %q at position %d, want %q in %q at 0", v.ID, v.State, v.Position, id, tc.wantView)
			}
			if _, err := env.st.HistoryEntry(t.Context(), id); !errors.Is(err, store.ErrNotFound) {
				t.Errorf("history entry after a retry = %v, want ErrNotFound", err)
			}
			env.waitCompleted(t, r, id)
			if got := fk.call(1).Job.Start; got != tc.wantStart {
				t.Errorf("second call Start = %q, want %q", got, tc.wantStart)
			}
			if got := e2eBodies(srv); got != base {
				t.Errorf("%d BODY commands after the retry, want %d: nothing is downloaded", got, base)
			}
		})
	}
}

// postproc.md "Retry": the stage must not be later than the stage the job
// failed in: repair needs verifying, repairing, extracting or cleaning;
// extract needs extracting or cleaning; download is always allowed. The
// failed stage is set in the history row, so every combination is covered
// with one kind of failing job.
func TestPostProcRetryStageRules(t *testing.T) {
	env := e2eNewEnv(t)
	srv := nntptest.Start(t, nntptest.Config{})
	env.addServer(t, srv, "Primary", 0, 4)
	fk := newPPFake(t, env)
	fk.def = fk.failFirstThenComplete(store.StateVerifying, "It failed.")
	r := ppStart(t, env, fk)

	allowed := map[store.JobState][]engine.RetryStage{
		store.StateDownloading: {engine.RetryDownload},
		store.StateVerifying:   {engine.RetryDownload, engine.RetryRepair},
		store.StateRepairing:   {engine.RetryDownload, engine.RetryRepair},
		store.StateExtracting:  {engine.RetryDownload, engine.RetryRepair, engine.RetryExtract},
		store.StateCleaning:    {engine.RetryDownload, engine.RetryRepair, engine.RetryExtract},
	}
	wantView := map[engine.RetryStage]store.JobState{
		engine.RetryDownload: store.StateQueued,
		engine.RetryRepair:   store.StateVerifying,
		engine.RetryExtract:  store.StateExtracting,
	}
	wantStart := map[engine.RetryStage]store.JobState{
		engine.RetryDownload: store.StateVerifying,
		engine.RetryRepair:   store.StateVerifying,
		engine.RetryExtract:  store.StateExtracting,
	}
	seed := uint64(340)
	for _, failed := range []store.JobState{store.StateDownloading, store.StateVerifying, store.StateRepairing, store.StateExtracting, store.StateCleaning} {
		for _, stage := range []engine.RetryStage{engine.RetryDownload, engine.RetryRepair, engine.RetryExtract} {
			ok := slices.Contains(allowed[failed], stage)
			t.Run(fmt.Sprintf("failed in %s, retry %s", failed, stage), func(t *testing.T) {
				seed++
				data := e2eNewFile("data.bin", 16_000, 8_000, seed)
				srv.AddPost(data.Post)
				added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, fmt.Sprintf("Rules %s %s", failed, stage), data)})
				id := added.ID
				ppWaitFailed(t, env, r, id)
				env.rawExec(t, "UPDATE history SET failed_stage = ? WHERE job_id = ?", string(failed), id)
				before, err := env.st.HistoryEntry(t.Context(), id)
				if err != nil {
					t.Fatalf("store.HistoryEntry: %v", err)
				}
				bodies := e2eBodies(srv)

				var v engine.JobView
				err = e2eDo(t, r, func() error {
					var err error
					v, err = r.eng.RetryJob(t.Context(), id, stage)
					return err
				})
				if !ok {
					if !errors.Is(err, engine.ErrInvalidState) {
						t.Fatalf("RetryJob(%s) after a failure in %s = %v, want ErrInvalidState", stage, failed, err)
					}
					after, herr := env.st.HistoryEntry(t.Context(), id)
					if herr != nil || !reflect.DeepEqual(before, after) {
						t.Errorf("history entry changed by a refused retry: %+v, %v; was %+v", after, herr, before)
					}
					return
				}
				if err != nil {
					t.Fatalf("RetryJob(%s) after a failure in %s: %v", stage, failed, err)
				}
				if v.ID != id || v.State != wantView[stage] {
					t.Errorf("RetryJob returned %q in state %q, want %q in %q", v.ID, v.State, id, wantView[stage])
				}
				env.waitCompleted(t, r, id)
				calls := fk.snapshot()
				var last postproc.Job
				for _, c := range calls {
					if c.Job.ID == id {
						last = c.Job
					}
				}
				if last.Start != wantStart[stage] {
					t.Errorf("Start after retry %s = %q, want %q", stage, last.Start, wantStart[stage])
				}
				if got := e2eBodies(srv); got != bodies {
					t.Errorf("%d BODY commands after the retry, want %d: all segments were done", got, bodies)
				}
			})
		}
	}
}

// engine/post.go RetryJob: ErrNotFound for an unknown id; ErrInvalidState
// when the job is not failed (still in the queue, or completed) or the
// stage is unknown; ErrNotRunning without a running engine.
func TestPostProcRetryRefusals(t *testing.T) {
	env := e2eNewEnv(t)
	good := e2eNewFile("good.bin", 16_000, 8_000, 361)
	bad := e2eNewFile("bad.bin", 16_000, 8_000, 362)
	srv := e2eFakeServer(t, nntptest.Config{}, good, bad)
	env.addServer(t, srv, "Primary", 0, 4)

	fk := newPPFake(t, env)
	fk.scripts = []ppFunc{nil, fk.failAt(store.StateVerifying, "It failed.")}
	r := ppStart(t, env, fk)
	done := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "Completed Job", good)})
	env.waitCompleted(t, r, done.ID)
	failed := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "Failed Job", bad)})
	ppWaitFailed(t, env, r, failed.ID)
	queued := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "Queued Job", e2eNewFile("q.bin", 4_000, 4_000, 363)), Paused: true})

	tests := []struct {
		name  string
		id    string
		stage engine.RetryStage
		want  error
		// history is the job whose history entry must stay as it is.
		history string
	}{
		{name: "completed job, download", id: done.ID, stage: engine.RetryDownload, want: engine.ErrInvalidState, history: done.ID},
		{name: "completed job, extract", id: done.ID, stage: engine.RetryExtract, want: engine.ErrInvalidState, history: done.ID},
		{name: "job still in the queue", id: queued.ID, stage: engine.RetryDownload, want: engine.ErrInvalidState},
		{name: "unknown id", id: "no-such-job", stage: engine.RetryDownload, want: engine.ErrNotFound},
		{name: "unknown stage", id: failed.ID, stage: engine.RetryStage("bogus"), want: engine.ErrInvalidState, history: failed.ID},
		{name: "empty stage", id: failed.ID, stage: engine.RetryStage(""), want: engine.ErrInvalidState, history: failed.ID},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var before store.HistoryEntry
			if tc.history != "" {
				var err error
				if before, err = env.st.HistoryEntry(t.Context(), tc.history); err != nil {
					t.Fatalf("store.HistoryEntry: %v", err)
				}
			}
			err := e2eDo(t, r, func() error {
				_, err := r.eng.RetryJob(t.Context(), tc.id, tc.stage)
				return err
			})
			if !errors.Is(err, tc.want) {
				t.Errorf("RetryJob(%q, %q) = %v, want %v", tc.id, tc.stage, err, tc.want)
			}
			if tc.history != "" {
				after, herr := env.st.HistoryEntry(t.Context(), tc.history)
				if herr != nil || !reflect.DeepEqual(before, after) {
					t.Errorf("history entry changed by a refused retry: %+v, %v; was %+v", after, herr, before)
				}
			}
		})
	}
	if q := e2eQueue(t, r); len(q.Jobs) != 1 || q.Jobs[0].ID != queued.ID {
		t.Errorf("queue after the refused retries = %+v, want only the paused job", q.Jobs)
	}

	t.Run("engine not running", func(t *testing.T) {
		eng := env.newEngine(nil)
		if _, err := eng.RetryJob(t.Context(), failed.ID, engine.RetryDownload); !errors.Is(err, engine.ErrNotRunning) {
			t.Errorf("RetryJob on an engine that is not running = %v, want ErrNotRunning", err)
		}
	})
}

// ---------------------------------------------------------------------------
// H. Categories.

// engine/post.go CategoriesChanged: reloads the category names of the jobs
// in the queue after a rename or delete and publishes job.updated for the
// jobs whose category changed; a delete moves the jobs to Default
// (store.DeleteCategory). Without a running engine it returns nil.
func TestPostProcCategoriesChanged(t *testing.T) {
	env := e2eNewEnv(t)
	r := env.start(t)
	r.waitRunning(t) // CategoriesChanged does nothing before Run started
	evs := e2eSubscribe(t, r.eng, nil)
	cat, err := env.st.CreateCategory(t.Context(), store.CategoryInput{Name: "Movies", PostProcess: true})
	if err != nil {
		t.Fatalf("CreateCategory: %v", err)
	}
	add := func(title, category string, seed uint64) engine.JobView {
		return e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, title, e2eNewFile(title+".bin", 4_000, 4_000, seed)), Category: category, Paused: true})
	}
	one, two, plain := add("one", "Movies", 371), add("two", "Movies", 372), add("plain", "", 373)
	evs.waitFor(t, r, "job.updated of the plain job", e2eJobUpdated(plain.ID, ""))

	categories := func() map[string]string {
		q := e2eQueue(t, r)
		out := map[string]string{}
		for _, j := range q.Jobs {
			out[j.ID] = j.Category
		}
		return out
	}
	updated := func(id, category string) func(engine.Event) bool {
		return func(ev engine.Event) bool {
			v, ok := ev.Data.(engine.JobView)
			return ev.Type == engine.EventJobUpdated && ok && v.ID == id && v.Category == category
		}
	}
	def := ppDefaultCategory(t, env)

	if _, err := env.st.UpdateCategory(t.Context(), cat.ID, store.CategoryInput{Name: "Films", PostProcess: true}); err != nil {
		t.Fatalf("UpdateCategory: %v", err)
	}
	e2eMust(t, r, "CategoriesChanged after a rename", func() error { return r.eng.CategoriesChanged(t.Context()) })
	got := categories()
	if got[one.ID] != "Films" || got[two.ID] != "Films" || got[plain.ID] != def {
		t.Errorf("queue categories after the rename = %v, want Films, Films and %q", got, def)
	}
	evs.waitFor(t, r, "job.updated with category Films (one)", updated(one.ID, "Films"))
	evs.waitFor(t, r, "job.updated with category Films (two)", updated(two.ID, "Films"))

	plainEvents := evs.count(e2eJobUpdated(plain.ID, ""))
	if err := env.st.DeleteCategory(t.Context(), cat.ID); err != nil {
		t.Fatalf("DeleteCategory: %v", err)
	}
	e2eMust(t, r, "CategoriesChanged after a delete", func() error { return r.eng.CategoriesChanged(t.Context()) })
	got = categories()
	if got[one.ID] != def || got[two.ID] != def || got[plain.ID] != def {
		t.Errorf("queue categories after the delete = %v, want %q for all", got, def)
	}
	evs.waitFor(t, r, "job.updated with the default category (one)", updated(one.ID, def))
	evs.waitFor(t, r, "job.updated with the default category (two)", updated(two.ID, def))
	// Only jobs whose category changed are published again.
	time.Sleep(ppQuiet)
	if n := evs.count(e2eJobUpdated(plain.ID, "")); n != plainEvents {
		t.Errorf("the job whose category did not change got %d more job.updated events", n-plainEvents)
	}

	t.Run("engine not running", func(t *testing.T) {
		if err := env.newEngine(nil).CategoriesChanged(t.Context()); err != nil {
			t.Errorf("CategoriesChanged on an engine that is not running = %v, want nil", err)
		}
	})
}

// ---------------------------------------------------------------------------
// I. Missing articles during post-processing.

// postproc.md "Changes outside postproc": post-processing jobs count as
// active with 0 bytes left, also when articles are missing. A missing
// article ends the download; it does not fail the job or release volumes
// (postproc.md "Skips": the failure comes from Process).
func TestPostProcMissingArticlesStillGoToPostProcessing(t *testing.T) {
	env := e2eNewEnv(t)
	data := e2eNewFile("data.bin", 40_000, 8_000, 381)
	vol := e2eNewFile("data.vol00+01.par2", 8_000, 4_000, 382)
	idx := e2eNewFile("data.par2", 4_000, 4_000, 383)
	srv := nntptest.Start(t, nntptest.Config{})
	for i, a := range data.Post.Articles {
		if i != 1 {
			srv.AddArticle(a.MessageID, a.Body)
		}
	}
	srv.AddPost(idx.Post)
	srv.AddPost(vol.Post)
	env.addServer(t, srv, "Primary", 0, 4)

	fk := newPPFake(t, env)
	gVer := fk.gate()
	fk.scripts = []ppFunc{func(ctx context.Context, j postproc.Job, r postproc.Reporter) postproc.Outcome {
		if !ppStages(ctx, r, j.ID, store.StateVerifying) {
			return postproc.Outcome{}
		}
		gVer.waitNoCtx()
		return postproc.Outcome{Status: store.StateFailed, FailedStage: store.StateVerifying, FailureReason: "Missing."}
	}}
	r := ppStart(t, env, fk)
	added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "Missing Article", data, idx, vol)})
	id := added.ID
	ppAwait(t, env, r, id, gVer, "verifying")

	call := fk.call(0).Job
	if call.MissingArticles != 1 {
		t.Errorf("Job.MissingArticles = %d, want 1", call.MissingArticles)
	}
	if want := []string{vol.Name}; !slices.Equal(ppHeld(call), want) {
		t.Errorf("held-back files = %v, want %v", ppHeld(call), want)
	}
	assertPPStatus(t, r)
	q := e2eQueue(t, r)
	if len(q.Jobs) != 1 || q.Jobs[0].State != store.StateVerifying || q.Jobs[0].MissingArticles != 1 {
		t.Errorf("queue during verifying = %+v, want the job in verifying with 1 missing article", q.Jobs)
	}
	if got, want := e2eBodies(srv), e2eSegments(data, idx); got != want {
		t.Errorf("server received %d BODY commands, want %d (no volume released for a missing segment)", got, want)
	}
	gVer.open()
	ppWaitFailed(t, env, r, id)
}
