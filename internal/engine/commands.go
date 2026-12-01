package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"syscall"

	"downstream/internal/nzb"
	"downstream/internal/store"
)

// AddRequest is one NZB to queue.
type AddRequest struct {
	// Name is an explicit job name and wins over everything else. Every
	// candidate is cleaned first: control, format and line or paragraph
	// separator characters are removed and the rest is cut to 255 bytes
	// (jobName). When Name is empty after that, the name is, in this
	// order: the NZB's <meta type="name">, FileName, the NZB's
	// <meta type="title">, the first file name (docs/api.md, Queue). The
	// result is passed through nzb.SanitizeFileName for the job dir.
	Name string
	// FileName is the name the caller knows the NZB by, without .nzb /
	// .nzb.gz and without any URL query: the upload or watch-folder file
	// name, or for a URL the Content-Disposition file name, else the last
	// path segment.
	FileName string
	// Data is the raw NZB, gzip or plain, at most nzb.MaxSize after
	// decompression.
	Data []byte
	// Category is a category name; "" means Default.
	Category string
	Paused   bool
	Source   store.Source
	// Indexer is the name of the indexer a search grab came from, stored as
	// jobs.indexer for statistics. "" for uploads, URLs and the watch folder.
	Indexer string
}

// AddNZB parses and stores a new job at the end of the queue and publishes
// job.updated. Parse errors (nzb.ErrInvalid, nzb.ErrTooLarge,
// nzb.ErrNoFiles) are returned wrapped; an unknown category returns
// ErrNotFound. par2 recovery volumes are held back when the job has a par2
// index file. The engine generates the job id (store.NewJob.ID) so that
// the directory name can contain it. The job directory is <incomplete>/<sanitized name>.<first 8
// characters of the job id>; it is created when the first file is.
//
// AddNZB works before Run: the job is then picked up when Run starts.
// Once the job is stored, the rest (reading its files back, enqueueing,
// publishing) runs with a context detached from ctx, so a cancelled
// request never leaves a stored job that is not in the queue.
func (e *Engine) AddNZB(ctx context.Context, req AddRequest) (JobView, error) {
	doc, err := nzb.Parse(bytes.NewReader(req.Data))
	if err != nil {
		return JobView{}, fmt.Errorf("add nzb: %w", err)
	}
	id, err := newJobID()
	if err != nil {
		return JobView{}, fmt.Errorf("add nzb: %w", err)
	}
	name := jobName(req, doc)
	nj := store.NewJob{
		ID:       id,
		Name:     name,
		Dir:      jobDirName(name, id),
		Category: req.Category,
		Source:   req.Source,
		Indexer:  req.Indexer,
		Paused:   req.Paused,
		Password: doc.Password(),
		NZB:      req.Data,
		Files:    newJobFiles(doc),
	}

	// cmdMu keeps Run's startup out until the job is enqueued; the store
	// writes run without e.mu, so workers are not held up.
	e.cmdMu.Lock()
	defer e.cmdMu.Unlock()
	rec, err := e.deps.Store.CreateJob(ctx, nj)
	if errors.Is(err, store.ErrNotFound) {
		return JobView{}, fmt.Errorf("add nzb: category %q: %w", req.Category, ErrNotFound)
	}
	if err != nil {
		return JobView{}, fmt.Errorf("add nzb: %w", err)
	}
	// The job is stored: the rest must not stop half-way.
	ctx, cancel := detached(ctx)
	defer cancel()
	var j *job
	var sj schedJob
	if e.isRunning() {
		// Without a running engine, Run loads the job from the store.
		if j, sj, err = e.readBack(ctx, rec, doc); err != nil {
			e.rollBack(ctx, rec.ID)
			return JobView{}, fmt.Errorf("add nzb: %w", err)
		}
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	v := jobViewOf(rec)
	switch {
	case j != nil && e.run != nil:
		e.enqueue(j, sj)
		v = j.view()
	case j != nil: // shutdown began meanwhile
		j.cancel()
	}
	e.events.publish(EventJobUpdated, v)
	e.publishStatus()
	e.log.InfoContext(ctx, "job added", "job", rec.ID, "name", rec.Name, "files", len(doc.Files), "nzb_warnings", len(doc.Warnings))
	return v, nil
}

// rollBack deletes a job that was stored but cannot be queued. When that
// fails too, the flusher retries it (retryRollbacks), so the job does not
// stay in the store outside the queue; a restart before it succeeds loads
// the job like any other.
func (e *Engine) rollBack(ctx context.Context, id string) {
	err := e.deps.Store.DeleteJob(ctx, id)
	if err == nil || errors.Is(err, store.ErrNotFound) {
		return
	}
	e.log.ErrorContext(ctx, "roll back a job that could not be queued, retrying", "job", id, "err", err)
	e.mu.Lock()
	defer e.mu.Unlock()
	e.rollbacks = append(e.rollbacks, id)
}

// retryRollbacks retries the rollbacks that failed (rollBack). Later
// failures are logged at debug level.
func (e *Engine) retryRollbacks(ctx context.Context) {
	e.mu.Lock()
	ids := e.rollbacks
	e.rollbacks = nil
	e.mu.Unlock()
	var left []string
	for _, id := range ids {
		err := e.deps.Store.DeleteJob(ctx, id)
		switch {
		case err == nil || errors.Is(err, store.ErrNotFound):
			e.log.InfoContext(ctx, "rolled back a job that could not be queued", "job", id)
		case ctx.Err() != nil:
			left = append(left, id)
		default:
			e.log.DebugContext(ctx, "roll back a job that could not be queued, retrying", "job", id, "err", err)
			left = append(left, id)
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.rollbacks = append(e.rollbacks, left...)
}

// readBack builds the in-memory job of a job that was just stored.
func (e *Engine) readBack(ctx context.Context, rec store.Job, doc *nzb.NZB) (*job, schedJob, error) {
	files, err := e.deps.Store.JobFiles(ctx, rec.ID)
	if err != nil {
		return nil, schedJob{}, fmt.Errorf("read back job %s: %w", rec.ID, err)
	}
	return buildJob(ctx, rec, doc, files)
}

// Queue returns every job in the queue with live speed and ETA, and the
// global pause flag.
func (e *Engine) Queue(ctx context.Context) (QueueView, error) {
	e.mu.Lock()
	if e.run != nil {
		defer e.mu.Unlock()
		q := QueueView{Paused: e.paused, Jobs: make([]JobView, len(e.queue)), Seq: e.events.lastSeq()}
		for i, j := range e.queue {
			q.Jobs[i] = j.view()
		}
		return q, nil
	}
	// The number is read before the store: the snapshot may then reflect
	// a later event too, which is safe for the client.
	seq := e.events.lastSeq()
	e.mu.Unlock()

	recs, err := e.deps.Store.Queue(ctx)
	if err != nil {
		return QueueView{}, fmt.Errorf("queue: %w", err)
	}
	q := QueueView{Jobs: make([]JobView, len(recs)), Seq: seq}
	for i, rec := range recs {
		q.Jobs[i] = jobViewOf(rec)
	}
	return q, nil
}

// Job returns the detail of a job in the queue or in the history.
func (e *Engine) Job(ctx context.Context, id string) (JobDetailView, error) {
	rec, err := e.deps.Store.Job(ctx, id)
	if err != nil {
		return JobDetailView{}, jobErr(id, err)
	}
	files, err := e.deps.Store.JobFiles(ctx, id)
	if err != nil {
		return JobDetailView{}, jobErr(id, err)
	}
	usage, err := e.deps.Store.JobServers(ctx, id)
	if err != nil {
		return JobDetailView{}, jobErr(id, err)
	}
	servers, err := e.deps.Store.ListServers(ctx)
	if err != nil {
		return JobDetailView{}, jobErr(id, err)
	}
	stages, err := e.deps.Store.JobStages(ctx, id)
	if err != nil {
		return JobDetailView{}, jobErr(id, err)
	}
	log, err := e.deps.Store.JobLog(ctx, id)
	if err != nil {
		return JobDetailView{}, jobErr(id, err)
	}
	d := JobDetailView{
		RetryStages:   []RetryStage{},
		Job:           jobViewOf(rec),
		Files:         fileViewsOf(files),
		Stages:        stages,
		Log:           log,
		OutputPath:    rec.OutputPath,
		FailureReason: rec.FailureReason,
		FailureOutput: rec.FailureOutput,
	}
	if rec.State == store.StateCompleted || rec.State == store.StateFailed {
		// A retry may have taken the job out of the history since rec was
		// read; it is queued again then and offers no retry.
		h, err := e.deps.Store.HistoryEntry(ctx, id)
		switch {
		case err == nil:
			d.RetryStages = RetryStages(h)
		case !errors.Is(err, store.ErrNotFound):
			return JobDetailView{}, jobErr(id, err)
		}
	}
	e.mu.Lock()
	if j, ok := e.jobs[id]; ok {
		d.Job, d.Files = j.view(), j.fileViews()
		usage = withDeltas(usage, j.usage)
	}
	e.mu.Unlock()
	d.Servers = usageViews(usage, servers)
	return d, nil
}

// PauseJob pauses a queued or downloading job, or one in post-processing
// up to extracting: its Process is cancelled, and it starts again at
// verifying when resumed. A job that is cleaning, failing or waiting for
// its finish to be saved gives ErrInvalidState, as does ResumeJob for the
// latter two. A failing checkpoint after
// the pause is logged, not returned: the pause itself is saved. No new segments are handed
// out for it, fetches in flight finish and are written, its failover
// segments are dropped from the scheduler, and a checkpoint is saved.
// Pausing a paused job is a no-op. Other states: ErrInvalidState.
func (e *Engine) PauseJob(ctx context.Context, id string) error {
	e.cmdMu.Lock()
	defer e.cmdMu.Unlock()
	if err := e.setJobPaused(ctx, id, true); err != nil {
		return err
	}
	if err := e.checkpoint(ctx); err != nil {
		e.log.WarnContext(ctx, "checkpoint after pausing a job", "job", id, "err", err)
	}
	return nil
}

// ResumeJob puts a paused job back to "queued". Resuming a job that is not
// paused is a no-op for queued and downloading jobs and ErrInvalidState
// otherwise.
//
// A job that was paused because its data on disk can no longer be
// trusted (doc.go "End of a download") is first held until no worker
// writes to it; then the files that lost their data are reset and that is
// saved. If saving fails, ResumeJob returns the error and the job stays
// paused. When nothing had to be downloaded again and the job's download
// was finished, the job finishes.
func (e *Engine) ResumeJob(ctx context.Context, id string) error {
	e.cmdMu.Lock()
	defer e.cmdMu.Unlock()
	e.mu.Lock()
	j, err := e.queuedJob(ctx, id)
	reset := err == nil && j.untrusted && !j.ending()
	if reset {
		e.hold(j)
	}
	e.mu.Unlock()
	if err != nil {
		return err
	}
	if !reset {
		return e.setJobPaused(ctx, id, false)
	}

	// The job is held: the rest must not stop half-way.
	ctx, cancel := detached(ctx)
	defer cancel()
	j.writers.Wait()
	err = e.resetAndSave(ctx, j)
	e.mu.Lock()
	if err == nil {
		j.untrusted = false
		err = e.setJobPausedLocked(ctx, j, false)
	}
	finish := e.unhold(ctx, j)
	e.mu.Unlock()
	if finish {
		e.finishHeld(ctx, j)
	}
	if err != nil {
		return fmt.Errorf("resume job %s: %w", id, err)
	}
	return nil
}

// MoveJob moves a job to position pos in the queue (clamped) and publishes
// job.updated for every job whose position changed, or one queue.changed
// when more than bulkJobEvents did. Segments are handed
// out in the new order from then on; fetches in flight are not affected.
func (e *Engine) MoveJob(ctx context.Context, id string, pos int) error {
	e.cmdMu.Lock()
	defer e.cmdMu.Unlock()
	e.mu.Lock()
	defer e.mu.Unlock()
	j, err := e.queuedJob(ctx, id)
	if err != nil {
		return err
	}
	if err := e.deps.Store.MoveJob(ctx, id, pos); err != nil {
		return jobErr(id, err)
	}
	before := make(map[*job]int, len(e.queue))
	for _, x := range e.queue {
		before[x] = x.rec.Position
	}
	e.queue = slices.DeleteFunc(e.queue, func(x *job) bool { return x == j })
	pos = min(max(pos, 0), len(e.queue))
	e.queue = slices.Insert(e.queue, pos, j)
	e.renumber()
	// Failing jobs left the scheduler and do not count for its position.
	schedPos := 0
	for _, x := range e.queue[:pos] {
		if x.failure == "" {
			schedPos++
		}
	}
	e.sched.moveJob(id, schedPos)
	var moved []*job
	for _, x := range e.queue {
		if x.rec.Position != before[x] {
			moved = append(moved, x)
		}
	}
	e.publishChanged(moved)
	e.publishStatus()
	return nil
}

// SetJobCategory changes the category of a job in the queue.
func (e *Engine) SetJobCategory(ctx context.Context, id, category string) error {
	e.cmdMu.Lock()
	defer e.cmdMu.Unlock()
	e.mu.Lock()
	defer e.mu.Unlock()
	j, err := e.queuedJob(ctx, id)
	if err != nil {
		return err
	}
	if err := e.deps.Store.SetJobCategory(ctx, id, category); err != nil {
		return fmt.Errorf("set category of job %s: %w", id, err)
	}
	rec, err := e.deps.Store.Job(ctx, id)
	if err != nil {
		return jobErr(id, err)
	}
	j.rec.Category = rec.Category
	e.publishJob(j)
	return nil
}

// DeleteJob removes a job from the queue. It cancels the job's fetches in
// flight and its post-processing, waits until no worker writes to its
// files and Process returned, closes the files, then
// deletes the job from the store and publishes job.removed, using a
// context detached from ctx so a client that goes away cannot leave a
// half-deleted job. Only after that, when deleteFiles is set, it removes
// the job directory; an error there is logged and returned, but the job
// stays deleted. If the store delete itself fails, the job is put back in
// the queue at its old position and the error is returned.
func (e *Engine) DeleteJob(ctx context.Context, id string, deleteFiles bool) error {
	e.cmdMu.Lock()
	defer e.cmdMu.Unlock()
	e.mu.Lock()
	j, err := e.queuedJob(ctx, id)
	if err != nil {
		e.mu.Unlock()
		return err
	}
	dir, dirErr := jobPath(e.paths.Incomplete, j.rec.Dir)
	e.hold(j)
	postDone := j.postDone
	e.mu.Unlock()
	// The job is being removed: the rest must not stop half-way.
	ctx, cancel := detached(ctx)
	defer cancel()

	if postDone != nil {
		<-postDone // hold cancelled it
	}
	j.writers.Wait()
	if err := e.forget(ctx, j); err != nil {
		return err
	}
	if !deleteFiles {
		return nil
	}
	if dirErr == nil {
		dirErr = os.RemoveAll(dir)
	}
	if dirErr != nil {
		e.log.ErrorContext(ctx, "delete files of a deleted job", "job", id, "err", dirErr)
		return fmt.Errorf("delete files of job %s: %w", id, dirErr)
	}
	return nil
}

// forget closes the files of a job that DeleteJob holds, deletes it from
// the store, removes it from the queue and publishes job.removed. When the
// store delete fails, the job goes back to work at its position; a file
// that could not be closed then pauses the queue and distrusts the job,
// since its data may not be on disk.
func (e *Engine) forget(ctx context.Context, j *job) error {
	e.mu.Lock()
	closeErr := e.closeFiles(j)
	if err := e.deps.Store.DeleteJob(ctx, j.rec.ID); err != nil {
		if closeErr != nil {
			e.distrust(ctx, j, nil, "Closing a file of this job failed.")
			e.diskProblemLocked(ctx, closeErr)
		}
		finish := e.unhold(ctx, j)
		e.mu.Unlock()
		if finish {
			e.finishHeld(ctx, j)
		}
		return jobErr(j.rec.ID, err)
	}
	defer e.mu.Unlock()
	e.logClose(j, closeErr)
	e.unlink(j)
	e.events.publish(EventJobRemoved, JobRemoved{ID: j.rec.ID})
	e.publishStatus()
	e.log.InfoContext(ctx, "job deleted", "job", j.rec.ID)
	return nil
}

// SetPaused pauses or resumes all downloads. While paused no segments are
// handed out; fetches in flight finish and are written. It publishes
// queue.paused. The flag is not persisted: the daemon starts unpaused.
func (e *Engine) SetPaused(ctx context.Context, paused bool) error {
	e.cmdMu.Lock()
	defer e.cmdMu.Unlock()
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, err := e.running(); err != nil {
		return err
	}
	e.setPausedLocked(paused)
	return nil
}

// SetSpeedLimit stores and applies a download limit in bytes per second;
// 0 removes it. Workers waiting for the limiter are woken at once.
func (e *Engine) SetSpeedLimit(ctx context.Context, bytesPerSecond int64) error {
	e.cmdMu.Lock()
	defer e.cmdMu.Unlock()
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, err := e.running(); err != nil {
		return err
	}
	bytesPerSecond = max(bytesPerSecond, 0)
	if err := e.deps.Store.SetSpeedLimit(ctx, bytesPerSecond); err != nil {
		return fmt.Errorf("set speed limit: %w", err)
	}
	e.speedLimit = bytesPerSecond
	e.limiter.setRate(bytesPerSecond)
	e.publishStatus()
	return nil
}

// ReloadServers reads the servers from the store and applies them while
// running: runners of removed, disabled or changed servers are stopped
// (their fetches in flight are cancelled and the segments requeued without
// a tried mark), new and changed ones are started, and the down state of
// a changed server is cleared. A failed server whose stored status is
// "ok" (a passed connection test) is reset the same way, except one whose
// block is used up: that one restarts only when the block has room again.
// A server whose block is used up is not started (docs/block-accounts.md
// "Back in use"); one that is started again with room is saved as "ok" at
// once. Call it after every server change.
func (e *Engine) ReloadServers(ctx context.Context) error {
	e.cmdMu.Lock()
	defer e.cmdMu.Unlock()
	// The checkpoint mutex is held with e.mu while the used amounts are
	// computed (stored amount plus unsaved usage), so no checkpoint is
	// between collecting the usage and saving it. It is released before the
	// runners are stopped: their workers take it to save a finished file.
	// The servers are read with e.mu held: a runner saves its failure
	// (serverDown) before it marks itself failed under e.mu, so a failed
	// runner is never compared with a status read before its failure.
	e.ckMu.Lock()
	e.mu.Lock()
	if _, err := e.running(); err != nil {
		e.mu.Unlock()
		e.ckMu.Unlock()
		return err
	}
	servers, err := e.enabledServers(ctx)
	if err != nil {
		e.mu.Unlock()
		e.ckMu.Unlock()
		return fmt.Errorf("reload servers: %w", err)
	}
	unsaved := e.unsavedUsageLocked()
	// A block that was used up in memory before this reload: its runner
	// may not have reported it yet (r.quotaUsedUp), so it is read here.
	wasUsedUp := map[string]bool{}
	for id, b := range e.blocks {
		wasUsedUp[id] = quotaUsedUp(b.srv.QuotaBytes, b.used)
	}
	e.setBlocksLocked(servers, unsaved)
	active, left := splitUsedUp(servers, unsaved)
	want := make(map[string]store.Server, len(active))
	for _, s := range active {
		want[s.ID] = s
	}
	var stale []*runner
	var changed, toppedUp []string
	for id, r := range e.runners {
		s, ok := want[id]
		switch {
		case !ok: // removed, disabled or used up
			stale = append(stale, r)
		case keyOf(s) != keyOf(r.srv),
			r.quotaUsedUp || wasUsedUp[id],         // the block has room again
			r.failed && s.Status == store.ServerOK: // a connection test passed since
			stale, changed = append(stale, r), append(changed, id)
			if r.quotaUsedUp || wasUsedUp[id] {
				toppedUp = append(toppedUp, id)
			}
		}
	}
	for _, s := range active { // not started at the limit, or stopped by it
		if s.Status == store.ServerQuotaUsedUp && !slices.Contains(toppedUp, s.ID) {
			toppedUp = append(toppedUp, s.ID)
		}
	}
	e.mu.Unlock()
	e.ckMu.Unlock()
	// Runners change the scheduler state of their own server; stop them
	// before the scheduler learns about the new list.
	for _, r := range stale {
		r.stop()
	}
	e.changeServers(ctx, func() []missed {
		m := e.sched.setServers(schedServers(active))
		for _, id := range changed {
			m = append(m, e.sched.setServerState(id, serverUsable)...)
		}
		return m
	})
	e.markUsedUp(ctx, left)
	// The old runners are stopped, so no quota-used-up save can land after
	// this one.
	e.markOK(ctx, active, toppedUp)

	e.mu.Lock()
	for _, r := range stale {
		delete(e.runners, r.srv.ID)
		delete(e.serverWarnings, r.srv.ID)
	}
	enabled := make(map[string]bool, len(servers))
	for _, s := range servers {
		enabled[s.ID] = true
	}
	for id := range e.serverWarnings { // a removed or disabled server has no warnings
		if !enabled[id] {
			delete(e.serverWarnings, id)
		}
	}
	e.servers = len(servers)
	rs, err := e.running()
	if err == nil {
		for _, s := range active {
			if _, ok := e.runners[s.ID]; !ok {
				e.startRunner(rs.ctx, rs, s) //nolint:contextcheck // a runner lives as long as Run, not as this call
			}
		}
	}
	for _, s := range servers {
		e.syncQuotaWarningLocked(s.ID)
	}
	e.publishStatus()
	e.mu.Unlock()
	return err
}

// ReleaseRecovery releases held-back par2 recovery volumes of a job so
// that at least blocks recovery blocks get downloaded. It picks the
// volumes whose block counts (from .volNN+MM.par2) add up to the smallest
// total >= blocks, preferring fewer files on a tie, or all of them when
// they are not enough. The job goes back to "downloading". It returns the
// number of blocks released; 0 when none are held back.
func (e *Engine) ReleaseRecovery(ctx context.Context, jobID string, blocks int) (int, error) {
	e.cmdMu.Lock()
	defer e.cmdMu.Unlock()
	e.mu.Lock()
	defer e.mu.Unlock()
	j, err := e.queuedJob(ctx, jobID)
	if err != nil {
		return 0, err
	}
	if j.ending() || j.postStart != "" {
		return 0, fmt.Errorf("job %s is ending or in post-processing: %w", jobID, ErrInvalidState)
	}
	// The job is queued, downloading or paused, so its state stays; the
	// scheduler hands out the released files at once.
	released, _, err := e.releaseRecoveryLocked(ctx, j, blocks)
	if err != nil {
		return released, err
	}
	e.publishStatus()
	return released, nil
}

// releaseRecoveryLocked releases the held-back recovery volumes that
// pickRecovery chooses for blocks recovery blocks. It returns the blocks
// and the number of files released, also when saving one fails. The
// caller holds e.mu.
func (e *Engine) releaseRecoveryLocked(ctx context.Context, j *job, blocks int) (released, files int, err error) {
	var held, counts []int
	for i, f := range j.files {
		if f.heldBack && f.kind == nzb.KindPar2Volume {
			n, _ := par2Blocks(f.name) // 0 for a name without a block count
			held, counts = append(held, i), append(counts, n)
		}
	}
	for _, k := range pickRecovery(counts, blocks) {
		f := j.files[held[k]]
		if err := e.deps.Store.SetFileHeldBack(ctx, f.id, false); err != nil {
			return released, files, fmt.Errorf("release recovery of job %s: %w", j.rec.ID, err)
		}
		f.heldBack = false
		e.sched.release(j.rec.ID, held[k])
		released += counts[k]
		files++
	}
	return released, files, nil
}

// Status returns the current global status.
func (e *Engine) Status() StatusView {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.statusLocked()
}

// Subscribe returns a channel of events and a function that ends the
// subscription and closes the channel. A subscriber that falls more than
// 256 events behind is dropped: its channel is closed, so the SSE handler
// ends the stream and the browser reconnects and refetches. The engine
// never blocks on a subscriber. Subscribe works before Run starts;
// subscriptions end when Run returns. The returned function is safe to
// call more than once and after the channel was closed.
func (e *Engine) Subscribe() (<-chan Event, func()) {
	return e.events.subscribe()
}

// queuedJob returns a job in the queue of the running engine. It returns
// ErrNotRunning, ErrNotFound for an unknown id and ErrInvalidState for a
// job that left the queue. The caller holds e.mu.
func (e *Engine) queuedJob(ctx context.Context, id string) (*job, error) {
	if _, err := e.running(); err != nil {
		return nil, err
	}
	if j, ok := e.jobs[id]; ok {
		return j, nil
	}
	if _, err := e.deps.Store.Job(ctx, id); err != nil {
		return nil, jobErr(id, err)
	}
	return nil, fmt.Errorf("job %s has left the queue: %w", id, ErrInvalidState)
}

// jobErr wraps an error about a job; store.ErrNotFound becomes
// ErrNotFound.
func jobErr(id string, err error) error {
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("job %s: %w", id, ErrNotFound)
	}
	return fmt.Errorf("job %s: %w", id, err)
}

// setJobPaused pauses or resumes a job in the queue; see PauseJob and
// ResumeJob.
func (e *Engine) setJobPaused(ctx context.Context, id string, paused bool) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	j, err := e.queuedJob(ctx, id)
	if err != nil {
		return err
	}
	return e.setJobPausedLocked(ctx, j, paused)
}

// setJobPausedLocked is setJobPaused for a job in the queue. The caller
// holds e.mu.
func (e *Engine) setJobPausedLocked(ctx context.Context, j *job, paused bool) error {
	id := j.rec.ID
	if j.ending() {
		return fmt.Errorf("job %s is ending: %w", id, ErrInvalidState)
	}
	if paused && j.rec.State == store.StateCleaning {
		// Cleaning deletes par2 files, so it cannot start again at verify.
		return fmt.Errorf("job %s is cleaning up: %w", id, ErrInvalidState)
	}
	if (j.rec.State == store.StatePaused) == paused {
		return nil
	}
	state := store.StateQueued
	if paused {
		state = store.StatePaused
	}
	if err := e.deps.Store.SetJobState(ctx, id, state, ""); err != nil {
		return jobErr(id, err)
	}
	j.rec.State = state
	if !paused {
		j.pausedReason, j.folderGone = "", false
	}
	if j.holds == 0 { // a held job gets its pause state at the last unhold
		e.sched.setJobPaused(id, paused)
	}
	if j.postStart != "" {
		if paused {
			// Every stage before cleaning is safe to start again
			// (docs/postproc.md, "Pause"); Process removes its partial
			// output.
			j.postStart = store.StateVerifying
			if j.postCancel != nil {
				j.postCancel()
			}
		} else {
			e.wakePost()
		}
	}
	e.publishJob(j)
	e.publishStatus()
	return nil
}

// setPausedLocked pauses or resumes all downloads. Resuming clears the
// disk warning. The caller holds e.mu.
func (e *Engine) setPausedLocked(paused bool) {
	if !paused {
		e.diskWarning = nil
	}
	if e.paused != paused {
		e.paused = paused
		e.sched.setPaused(paused)
		e.events.publish(EventQueuePaused, QueuePaused{Paused: paused})
	}
	e.publishStatus()
}

// diskProblem pauses all downloads after a write error and shows it as a
// disk warning until the user resumes.
func (e *Engine) diskProblem(ctx context.Context, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.diskProblemLocked(ctx, err)
}

// diskProblemLocked is diskProblem for a caller that holds e.mu.
func (e *Engine) diskProblemLocked(ctx context.Context, err error) {
	if e.diskWarning == nil {
		e.log.ErrorContext(ctx, "writing failed, downloads paused", "err", err)
	}
	msg := "Downloads are paused because writing to the download folder failed: " + err.Error() + ". Fix it, then resume."
	if errors.Is(err, syscall.ENOSPC) {
		msg = "Downloads are paused because the download disk is full. Free some space, then resume."
	}
	e.diskWarning = &Warning{Kind: WarnDiskFull, Message: msg}
	e.setPausedLocked(true)
}
