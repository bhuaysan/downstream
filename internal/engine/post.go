package engine

import (
	"context"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"time"

	"downstream/internal/nzb"
	"downstream/internal/postproc"
	"downstream/internal/store"
)

// errPostStopped is what Reporter.Stage returns once the job's
// post-processing was cancelled (pause, delete, shutdown) or the job left
// the queue: Process then returns without an outcome.
var errPostStopped = errors.New("engine: post-processing of the job was stopped")

// RetryStage is where a retried job starts again (docs/api.md, History).
type RetryStage string

// Retry stages.
const (
	// RetryDownload puts the job back to "queued": only the segments that
	// were missing and files that are gone are fetched again, then
	// post-processing runs from "verifying".
	RetryDownload RetryStage = "download"
	// RetryRepair starts post-processing at "verifying".
	RetryRepair RetryStage = "repair"
	// RetryExtract starts post-processing at "extracting".
	RetryExtract RetryStage = "extract"
)

// isPostState reports whether s is a post-processing state.
func isPostState(s store.JobState) bool {
	switch s {
	case store.StateVerifying, store.StateRepairing, store.StateExtracting, store.StateCleaning:
		return true
	}
	return false
}

// restartStage returns where post-processing starts again for a job that
// was interrupted in state s (docs/postproc.md, "Restart"): cleaning goes
// on with cleaning, every earlier stage starts again at verifying.
func restartStage(s store.JobState) store.JobState {
	if s == store.StateCleaning {
		return store.StateCleaning
	}
	return store.StateVerifying
}

// postStageOf returns where post-processing starts for a job loaded from
// the store, "" when its download is not finished (doc.go "Hand-off to
// post-processing"). A job saved in a post-processing state restarts
// there; a paused or queued job does when the last stage it entered was
// one: a pause and a resume record no stage, and RetryJob records the
// stage it puts the job in.
func (e *Engine) postStageOf(ctx context.Context, rec store.Job) (store.JobState, error) {
	if e.deps.PostProc == nil {
		return "", nil
	}
	if isPostState(rec.State) {
		return restartStage(rec.State), nil
	}
	if rec.State != store.StatePaused && rec.State != store.StateQueued {
		return "", nil
	}
	stages, err := e.deps.Store.JobStages(ctx, rec.ID)
	if err != nil {
		return "", fmt.Errorf("read stages: %w", err)
	}
	if n := len(stages); n > 0 && isPostState(stages[n-1].Stage) {
		return restartStage(stages[n-1].Stage), nil
	}
	return "", nil
}

// postRanOn reports whether post-processing ran on the files of a job
// loaded from the store in its current run: before its last downloading
// rows (needBlocks) comes a post-processing row, not the failed row of an
// earlier run that a retry ended (RequeueJob keeps the rows).
func (e *Engine) postRanOn(ctx context.Context, jobID string) (bool, error) {
	if e.deps.PostProc == nil {
		return false, nil
	}
	stages, err := e.deps.Store.JobStages(ctx, jobID)
	if err != nil {
		return false, fmt.Errorf("read stages: %w", err)
	}
	return postBeforeDownload(stages), nil
}

// postBeforeDownload reports whether the last stage row other than
// downloading is a post-processing one.
func postBeforeDownload(stages []store.StageTiming) bool {
	for _, s := range slices.Backward(stages) {
		if s.Stage != store.StateDownloading {
			return isPostState(s.Stage)
		}
	}
	return false
}

// wakePost tells the post-processing goroutine to look for work. It never
// blocks.
func (e *Engine) wakePost() {
	select {
	case e.postWake <- struct{}{}:
	default:
	}
}

// handOff starts post-processing for a job whose download is finished and
// whose files verifyFiles found intact (doc.go "Hand-off to
// post-processing"). The job keeps its state until Process enters the
// first stage. The caller holds e.mu.
func (e *Engine) handOff(j *job) {
	j.postStart, j.doneReported = store.StateVerifying, false
	e.wakePost()
	e.publishStatus()
}

// postRun is one Process call.
type postRun struct {
	job  *job
	pj   postproc.Job
	done chan struct{}
}

// postLoop is the post-processing goroutine, owned by Run: it runs
// Process for the waiting jobs in queue order, one at a time, until ctx
// ends. Cancelling ctx cancels the running Process.
func (e *Engine) postLoop(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-e.postWake:
		}
		for ctx.Err() == nil {
			pctx, cancel := context.WithCancel(ctx)
			run, ok := e.nextPost(ctx, cancel)
			if !ok {
				cancel()
				break
			}
			out := e.deps.PostProc.Process(pctx, run.pj, postReporter{e: e, j: run.job, ctx: pctx})
			stopped := pctx.Err() != nil
			cancel()
			e.postEnded(ctx, run, out, stopped)
		}
	}
}

// nextPost picks the first job in the queue that waits for
// post-processing and is not paused, held or stalled, and marks it as
// running; cancel cancels its Process. ctx is Run's context.
func (e *Engine) nextPost(ctx context.Context, cancel context.CancelFunc) (postRun, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.run == nil {
		return postRun{}, false
	}
	for _, j := range slices.Clone(e.queue) {
		if j.postStart == "" || j.postStalled || j.rec.State == store.StatePaused || j.holds > 0 || j.ending() {
			continue
		}
		pj, err := e.postJob(ctx, j)
		if err != nil {
			e.stall(ctx, j, "prepare post-processing, retrying", err)
			continue
		}
		run := postRun{job: j, pj: pj, done: make(chan struct{})}
		j.postCancel, j.postDone = cancel, run.done
		j.stageProgress.Store(0)
		return run, true
	}
	return postRun{}, false
}

// postJob returns the postproc.Job of a job. A job that goes on with
// cleaning gets the destination cleaning saved, read from the store. The
// caller holds e.mu.
func (e *Engine) postJob(ctx context.Context, j *job) (postproc.Job, error) {
	dir, err := jobPath(e.paths.Incomplete, j.rec.Dir)
	if err != nil {
		return postproc.Job{}, err
	}
	if dir, err = filepath.Abs(dir); err != nil {
		return postproc.Job{}, fmt.Errorf("job directory: %w", err)
	}
	completed, err := filepath.Abs(e.paths.Completed)
	if err != nil {
		return postproc.Job{}, fmt.Errorf("completed folder: %w", err)
	}
	pj := postproc.Job{
		ID:              j.rec.ID,
		Name:            j.rec.Name,
		Dir:             dir,
		CompletedDir:    completed,
		Category:        j.rec.Category,
		Password:        j.rec.Password,
		SizeBytes:       j.rec.SizeBytes,
		MissingArticles: j.rec.MissingArticles,
		DamagedArticles: j.damagedSegments(),
		TotalArticles:   j.rec.TotalArticles,
		Files:           make([]postproc.File, len(j.files)),
		Start:           j.postStart,
	}
	for i, f := range j.files {
		pj.Files[i] = postproc.File{Name: f.name, Kind: f.kind, HeldBack: f.heldBack, BadArticles: f.missing + f.damaged}
		if f.heldBack && f.kind == nzb.KindPar2Volume {
			n, _ := par2Blocks(f.name) // 0 for a name without a block count
			pj.HeldBackBlocks += n
		}
	}
	if pj.Start == store.StateCleaning {
		rec, err := e.deps.Store.Job(ctx, j.rec.ID)
		if err != nil {
			return postproc.Job{}, fmt.Errorf("read output path: %w", err)
		}
		pj.OutputPath = rec.OutputPath
	}
	return pj, nil
}

// postEnded handles the Outcome of a Process call (docs/postproc.md):
// completed and failed finish the job, a request for recovery blocks
// releases volumes and sends the job back to downloading, and no outcome
// leaves the state as it is. stopped reports whether the run's context was
// cancelled (pause, delete, shutdown) before Process returned.
func (e *Engine) postEnded(ctx context.Context, run postRun, out postproc.Outcome, stopped bool) {
	ctx, cancel := detached(ctx)
	defer cancel()
	e.mu.Lock()
	defer e.mu.Unlock()
	j := run.job
	close(run.done)
	j.postCancel, j.postDone = nil, nil
	if e.jobs[j.rec.ID] != j {
		return
	}
	stage := j.rec.State
	if !isPostState(stage) {
		stage = store.StateVerifying
	}
	if stopped && out.Status != store.StateCompleted {
		// A pause, delete or shutdown killed the tool: whatever Process
		// made of that, the job is not failed and needs nothing.
		out = postproc.Outcome{}
	}
	switch out.Status {
	case "":
		// A paused job starts again at verifying (set by the pause); an
		// interrupted one where restartStage says.
		if isPostState(j.rec.State) {
			j.postStart = restartStage(j.rec.State)
		}
		if !stopped {
			e.stall(ctx, j, "post-processing stopped without a result, retrying", nil)
		}
		return
	case store.StateDownloading:
		if j.holds > 0 {
			return // being deleted
		}
		e.needBlocks(ctx, j, stage, out.NeedBlocks)
		return
	case store.StateCompleted:
	case store.StateFailed:
		if out.FailedStage == "" {
			out.FailedStage = stage
		}
		if out.FailureReason == "" {
			out.FailureReason = "Post-processing failed."
		}
	default:
		e.log.ErrorContext(ctx, "post-processing returned an unknown status", "job", j.rec.ID, "status", out.Status)
		out = postproc.Outcome{
			Status:        store.StateFailed,
			FailedStage:   stage,
			FailureReason: "Post-processing ended in an unexpected state.",
		}
	}
	j.outcome, j.postStart, j.postStalls = &out, "", 0
	if j.holds > 0 {
		j.doneReported = true // the last unhold finishes it, unless it is deleted
		return
	}
	e.finishLocked(ctx, j)
}

// needBlocks releases held-back recovery volumes for n more blocks
// (docs/postproc.md, "Asking the engine for more recovery blocks") and
// sends the job back to downloading; a paused job stays paused. With no
// volume left to release the job fails in stage. The caller holds e.mu.
func (e *Engine) needBlocks(ctx context.Context, j *job, stage store.JobState, n int) {
	need := n
	if need <= 0 {
		need = math.MaxInt // all held-back volumes
	}
	// The files post-processing worked on belong to it from now on; the
	// volumes released below are downloaded and checked as usual.
	for _, f := range j.files {
		f.postOwned = f.postOwned || f.complete
	}
	_, files, err := e.releaseRecoveryLocked(ctx, j, need)
	if err != nil {
		if files == 0 {
			e.stall(ctx, j, "release recovery volumes, retrying", err)
			return
		}
		e.log.ErrorContext(ctx, "release recovery volumes", "job", j.rec.ID, "err", err)
	}
	if files == 0 {
		reason := fmt.Sprintf("Repair failed: needs %d more recovery blocks, none left on any server.", n)
		e.appendLog(ctx, j, stage, "error", reason)
		j.outcome = &postproc.Outcome{Status: store.StateFailed, FailedStage: stage, FailureReason: reason}
		j.postStart = ""
		e.finishLocked(ctx, j)
		return
	}
	e.appendLog(ctx, j, stage, "info", fmt.Sprintf("Fetching %d more recovery blocks (%d files).", n, files))
	j.postStart, j.postStalls = "", 0
	if j.rec.State != store.StatePaused {
		// Even when saving fails, the job downloads now: a restart finds
		// it in a post state with files left and downloads them first
		// (loadJob).
		if err := e.deps.Store.SetJobState(ctx, j.rec.ID, store.StateDownloading, ""); err != nil {
			e.log.ErrorContext(ctx, "save job state", "job", j.rec.ID, "err", err)
		}
		j.rec.State = store.StateDownloading
	}
	// Also for a paused job: the last stage row tells a restart that the
	// job is downloading again, not waiting for post-processing.
	if err := e.deps.Store.StartStage(ctx, j.rec.ID, store.StateDownloading, time.Now()); err != nil {
		e.log.ErrorContext(ctx, "save job stage", "job", j.rec.ID, "err", err)
	}
	e.publishJob(j)
	e.publishStatus()
}

// appendLog adds a line to a job's log; an error is logged, since the
// log line is not needed to go on. The caller holds e.mu.
func (e *Engine) appendLog(ctx context.Context, j *job, stage store.JobState, level, msg string) {
	err := e.deps.Store.AppendLog(ctx, j.rec.ID, store.LogEntry{At: time.Now(), Stage: stage, Level: level, Message: msg})
	if err != nil {
		e.log.ErrorContext(ctx, "save job log", "job", j.rec.ID, "err", err)
	}
}

// stall marks a job whose post-processing could not run or ended without
// a result; the flusher's next tick lets it try again. Only the first
// stall in a row is logged as an error, the repeats at debug level. The
// caller holds e.mu.
func (e *Engine) stall(ctx context.Context, j *job, msg string, err error) {
	j.postStalled = true
	j.postStalls++
	if j.postStalls == 1 {
		e.log.ErrorContext(ctx, msg, "job", j.rec.ID, "err", err)
		return
	}
	e.log.DebugContext(ctx, msg, "job", j.rec.ID, "err", err, "attempt", j.postStalls)
}

// retryStalledPost lets the post-processing goroutine try the stalled
// jobs again; the flusher calls it on every tick.
func (e *Engine) retryStalledPost() {
	e.mu.Lock()
	defer e.mu.Unlock()
	stalled := false
	for _, j := range e.queue {
		if j.postStalled {
			j.postStalled, stalled = false, true
		}
	}
	if stalled {
		e.wakePost()
	}
}

// postReporter is the postproc.Reporter of one Process call.
type postReporter struct {
	e   *Engine
	j   *job
	ctx context.Context // the run's context
}

// Stage saves and publishes the stage the job enters. It refuses once the
// run was cancelled or the job is held or left the queue, so a pause or a
// delete is never overwritten.
func (r postReporter) Stage(ctx context.Context, jobID string, stage store.JobState) error {
	e, j := r.e, r.j
	if jobID != j.rec.ID || !isPostState(stage) {
		return fmt.Errorf("stage %q of job %s: not a post-processing stage of this run", stage, jobID)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if r.ctx.Err() != nil || e.jobs[j.rec.ID] != j || j.holds > 0 {
		return fmt.Errorf("job %s: %w", jobID, errPostStopped)
	}
	sctx, cancel := detached(ctx)
	defer cancel()
	if err := e.deps.Store.SetJobState(sctx, jobID, stage, ""); err != nil {
		return fmt.Errorf("save stage %s of job %s: %w", stage, jobID, err)
	}
	now := time.Now()
	if j.rec.StartedAt.IsZero() { // a retry starts its run here, as SetJobState saved
		j.rec.StartedAt = now
	}
	again := j.rec.State == stage        // a retry or restart already recorded the stage
	j.rec.State, j.postStalls = stage, 0 // the run works: a later stall is news
	j.stageProgress.Store(0)
	if !again {
		if err := e.deps.Store.StartStage(sctx, jobID, stage, now); err != nil {
			// The state is saved; only the timing of the stage is missing.
			e.log.ErrorContext(sctx, "save job stage", "job", jobID, "err", err)
		}
	}
	e.publishJob(j)
	e.publishStatus()
	return nil
}

// Progress sets the stage progress; the reporter publishes it with the
// next job.updated. It never blocks.
func (r postReporter) Progress(_ string, fraction float64) {
	if math.IsNaN(fraction) {
		fraction = 0
	}
	r.j.stageProgress.Store(math.Float64bits(min(max(fraction, 0), 1)))
}

// ErrDownloadDamaged is what RetryJob returns, wrapped together with
// ErrInvalidState, for a download retry refused only because the job has
// damaged segments (RetryStages).
var ErrDownloadDamaged = errors.New("downloading again cannot help: damaged segments would fail again")

// RetryStages returns the retries that can help the job of a history
// entry, in the order download, repair, extract (docs/api.md, History):
// none for a completed job; download unless the job has damaged
// segments and failed before extracting (a download retry fetches only
// missing segments, so the damaged ones would fail it again); repair
// when it failed in verifying or later; extract when it failed in
// extracting or cleaning. RetryJob refuses every stage not listed.
func RetryStages(h store.HistoryEntry) []RetryStage {
	out := []RetryStage{}
	if h.Status != store.StateFailed {
		return out
	}
	inExtract := h.FailedStage == store.StateExtracting || h.FailedStage == store.StateCleaning
	if !h.Damaged || inExtract {
		out = append(out, RetryDownload)
	}
	if inExtract || h.FailedStage == store.StateVerifying || h.FailedStage == store.StateRepairing {
		out = append(out, RetryRepair)
	}
	if inExtract {
		out = append(out, RetryExtract)
	}
	return out
}

// RetryJob puts a failed job back at the end of the queue under its own
// id and removes its history entry (docs/postproc.md, "Retry"). It
// returns the job as it is queued and publishes job.updated and the
// status.
//
// Errors: ErrNotFound for an unknown id; ErrInvalidState when the job is
// not failed (still queued, or completed), when stage is unknown, or when
// stage is later than the stage the job failed in (repair needs a failure
// in verifying, repairing, extracting or cleaning; extract needs one in
// extracting or cleaning); ErrNotRunning without a running engine. The
// counters of a retried download (done bytes, missing articles) are
// recomputed from the kept bitmaps and saved.
func (e *Engine) RetryJob(ctx context.Context, id string, stage RetryStage) (JobView, error) {
	state, ok := retryState(stage)
	if !ok {
		return JobView{}, fmt.Errorf("retry job %s: unknown stage %q: %w", id, stage, ErrInvalidState)
	}
	e.cmdMu.Lock()
	defer e.cmdMu.Unlock()
	if !e.isRunning() {
		return JobView{}, ErrNotRunning
	}
	if stage != RetryDownload && e.deps.PostProc == nil {
		return JobView{}, fmt.Errorf("retry job %s: no post-processing: %w", id, ErrInvalidState)
	}
	// Under e.mu: finishLocked saves the history entry and then the last
	// stage row with e.mu held, so a retry never starts between the two
	// and gets that row after its own (endFailedRun, postStageOf).
	e.mu.Lock()
	failed, err := e.checkRetry(ctx, id, stage)
	e.mu.Unlock()
	if err != nil {
		return JobView{}, err
	}
	var bits []store.FileProgress // the missing bits RequeueJob clears, for undoRetry
	if state == store.StateQueued {
		if bits, err = fileBits(ctx, e.deps.Store, id); err != nil {
			return JobView{}, fmt.Errorf("retry job %s: %w", id, err)
		}
	}
	rec, err := e.deps.Store.RequeueJob(ctx, id, state)
	if errors.Is(err, store.ErrConflict) {
		return JobView{}, fmt.Errorf("retry job %s: %w", id, ErrInvalidState)
	}
	if err != nil {
		return JobView{}, jobErr(id, err)
	}
	// The job is queued in the store: the rest must not stop half-way.
	ctx, cancel := detached(ctx)
	defer cancel()
	now := time.Now()
	if state == store.StateQueued {
		if err := e.endFailedRun(ctx, id, failed.FinishedAt); err != nil {
			e.undoRetry(ctx, failed, bits)
			return JobView{}, fmt.Errorf("retry job %s: %w", id, err)
		}
	}
	j, sj, err := e.loadRetried(ctx, rec)
	if errors.Is(err, ErrJobDamaged) { // failed again by loadRetried
		return JobView{}, fmt.Errorf("retry job %s: %w: %w", id, ErrInvalidState, err)
	}
	if err != nil {
		e.undoRetry(ctx, failed, bits)
		return JobView{}, fmt.Errorf("retry job %s: %w", id, err)
	}
	if j.postStart != "" {
		// The stage row tells a restart that the job waits for
		// post-processing even when it is paused before Process starts.
		if err := e.deps.Store.StartStage(ctx, id, state, now); err != nil {
			e.log.ErrorContext(ctx, "save job stage", "job", id, "err", err)
		}
	}
	// The retry is a new run, and RequeueJob cleared its start. A download
	// with segments left starts it with its first segment
	// (startDownloading). Every other retry starts now in memory, so a
	// Process that fails before its first stage still counts from here;
	// the store saves the start with the first active state (SetJobState),
	// so after a restart the run counts from that.

	e.mu.Lock()
	if e.run == nil { // shutdown began: Run loads the job on the next start
		e.mu.Unlock()
		j.cancel()
		return jobViewOf(rec), nil
	}
	e.enqueue(j, sj)
	finish := false
	switch {
	case j.postStart != "":
		j.postStart = state // the stage asked for, not the restart stage
		j.rec.StartedAt = now
		e.wakePost()
	case j.downloaded():
		finish = true
		j.rec.StartedAt = now
	}
	e.publishJob(j)
	e.publishStatus()
	v := j.view()
	e.mu.Unlock()
	e.log.InfoContext(ctx, "job retried", "job", id, "stage", string(stage))
	if finish {
		e.finishDownload(ctx, j)
	}
	return v, nil
}

// endFailedRun saves the failed stage row of a failed job whose last stage
// row is another one, because saving it at the failure failed. A download
// retry then starts with downloading (postStageOf), and its files count
// as not yet post-processed (postRanOn).
func (e *Engine) endFailedRun(ctx context.Context, jobID string, at time.Time) error {
	stages, err := e.deps.Store.JobStages(ctx, jobID)
	if err != nil {
		return fmt.Errorf("read stages: %w", err)
	}
	if n := len(stages); n == 0 || stages[n-1].Stage == store.StateFailed {
		return nil
	}
	if at.Before(stages[len(stages)-1].StartedAt) {
		at = time.Now()
	}
	if err := e.deps.Store.StartStage(ctx, jobID, store.StateFailed, at); err != nil {
		return fmt.Errorf("save the failed stage: %w", err)
	}
	return nil
}

// retryState returns the state RequeueJob saves for a retry stage.
func retryState(stage RetryStage) (store.JobState, bool) {
	switch stage {
	case RetryDownload:
		return store.StateQueued, true
	case RetryRepair:
		return store.StateVerifying, true
	case RetryExtract:
		return store.StateExtracting, true
	}
	return "", false
}

// undoRetry puts a requeued job that could not be loaded back into the
// history as it was, so it does not vanish from both lists until the
// next restart, and then restores the file bits RequeueJob cleared, so a
// later retry from repair sees the download as it ended. When FinishJob
// fails, the job stays requeued in the store and the next start loads
// it: a download retry with cleared missing bits, a repair or extract
// retry with its bits untouched, run from verifying. When only the
// restore of a download retry fails, the failed job lacks its missing
// bits: a retry of the download fetches them again anyway, a retry from
// repair downloads them first.
func (e *Engine) undoRetry(ctx context.Context, h store.HistoryEntry, bits []store.FileProgress) {
	if err := e.deps.Store.FinishJob(ctx, h); err != nil {
		e.log.ErrorContext(ctx, "undo a retry that could not be loaded; the job runs after a restart", "job", h.JobID, "err", err)
		return
	}
	if len(bits) == 0 {
		return
	}
	if err := e.deps.Store.SaveProgress(ctx, store.Progress{Files: bits}); err != nil {
		e.log.ErrorContext(ctx, "restore the missing bits of a retry that could not be loaded", "job", h.JobID, "err", err)
	}
}

// fileBits returns the stored state of the files of a job, as SaveProgress
// takes it.
func fileBits(ctx context.Context, st *store.Store, jobID string) ([]store.FileProgress, error) {
	files, err := st.JobFiles(ctx, jobID)
	if err != nil {
		return nil, fmt.Errorf("read the files of job %s: %w", jobID, err)
	}
	out := make([]store.FileProgress, 0, len(files))
	for _, f := range files {
		out = append(out, store.FileProgress{
			FileID: f.ID, FileSize: f.FileSize, Done: f.Done, Missing: f.Missing,
			Damaged: f.Damaged, Complete: f.Complete,
		})
	}
	return out, nil
}

// checkRetry checks that a job is failed and that stage is one of its
// RetryStages, and returns its history entry. The caller holds
// e.mu.
func (e *Engine) checkRetry(ctx context.Context, id string, stage RetryStage) (store.HistoryEntry, error) {
	h, err := e.deps.Store.HistoryEntry(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		if _, err := e.deps.Store.Job(ctx, id); err != nil {
			return h, jobErr(id, err)
		}
		return h, fmt.Errorf("job %s is still in the queue: %w", id, ErrInvalidState)
	}
	if err != nil {
		return h, jobErr(id, err)
	}
	if h.Status != store.StateFailed {
		return h, fmt.Errorf("job %s is not failed: %w", id, ErrInvalidState)
	}
	if !slices.Contains(RetryStages(h), stage) {
		if stage == RetryDownload && h.Damaged {
			return h, fmt.Errorf("job %s: %w: %w", id, ErrDownloadDamaged, ErrInvalidState)
		}
		return h, fmt.Errorf("job %s failed in %q, it cannot be retried from %q: %w", id, h.FailedStage, stage, ErrInvalidState)
	}
	return h, nil
}

// loadRetried reads a job RequeueJob put back in the queue, as Run's
// start does, and saves its recomputed counters and the files whose done
// bits were cleared because they are gone on disk. A job that cannot be
// loaded is failed again (ErrJobDamaged); when saving that fails, the
// error does not wrap ErrJobDamaged, so RetryJob undoes the retry.
func (e *Engine) loadRetried(ctx context.Context, rec store.Job) (*job, schedJob, error) {
	e.mu.Lock()
	incomplete := e.paths.Incomplete
	e.mu.Unlock()
	l, err := e.loadJob(ctx, rec, incomplete)
	if errors.Is(err, ErrJobDamaged) {
		if ferr := e.failUnloadable(ctx, rec, incomplete, err); ferr != nil {
			// Not failed again: RetryJob puts the history entry back.
			return nil, schedJob{}, ferr
		}
		return nil, schedJob{}, err
	}
	if err != nil {
		return nil, schedJob{}, err
	}
	p := l.cleared
	p.Jobs = []store.JobProgress{{JobID: rec.ID, DoneBytes: l.job.rec.DoneBytes, MissingArticles: l.job.rec.MissingArticles}}
	if err := e.deps.Store.SaveProgress(ctx, p); err != nil {
		l.job.cancel()
		return nil, schedJob{}, fmt.Errorf("save the counters of the retried job: %w", err)
	}
	l.job.postStart = l.post
	return l.job, l.sched, nil
}

// CategoriesChanged reloads the category names of the jobs in the queue
// after a category was renamed or deleted, and publishes job.updated for
// every job whose category changed, or one queue.changed when more than
// bulkJobEvents did. Without a running engine it does
// nothing and returns nil: Run loads the names from the store.
func (e *Engine) CategoriesChanged(ctx context.Context) error {
	e.cmdMu.Lock()
	defer e.cmdMu.Unlock()
	if !e.isRunning() {
		return nil
	}
	recs, err := e.deps.Store.Queue(ctx)
	if err != nil {
		return fmt.Errorf("reload categories: %w", err)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	var changed []*job
	for _, rec := range recs {
		if j, ok := e.jobs[rec.ID]; ok && j.rec.Category != rec.Category {
			j.rec.Category = rec.Category
			changed = append(changed, j)
		}
	}
	e.publishChanged(changed)
	return nil
}
