package engine

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"time"

	"downstream/internal/nzb"
	"downstream/internal/store"
)

// delivery is a segment a server delivered and the worker wrote.
type delivery struct {
	server  string
	bytes   int
	damaged bool
}

// settle reports a task to the scheduler with report, books the result
// and does what it finished: the file (fileDone) and the job
// (finishDownload). d is set for a delivered segment. A worker calls it
// while it holds its lease, so a held job has no result that is not
// booked. It reports whether the delivery used up its server's block.
func (e *Engine) settle(ctx context.Context, t task, report func() result, d *delivery) bool {
	b := e.account(t, report, d)
	e.followUp(ctx, b)
	return b.usedUp
}

// settleMiss is settle for a segment the worker's server could not
// deliver. server, when set, is the server that did not have the article:
// the miss is booked as its usage (store.ServerUsage.Missing) under the
// same hold of e.mu as the result, so the checkpoint that finishDownload
// saves, or the pending usage of a job that leaves the queue, carries it.
// A result of a job that left the queue books nothing.
func (e *Engine) settleMiss(ctx context.Context, t task, report func() result, server string) {
	e.mu.Lock()
	b := e.accountLocked(t, report(), nil)
	if server != "" && b.job != nil {
		b.job.usageOf(server).Missing++
	}
	e.mu.Unlock()
	e.followUp(ctx, b)
}

// booking is a booked result with what it finished.
type booking struct {
	job  *job
	file *jobFile
	// writer is the file's writer when the result was booked.
	writer   *fileWriter
	fileDone bool
	// finish: the result carried JobDone, or recorded the last complete
	// file after an earlier JobDone.
	finish bool
	// usedUp: the delivery used up its server's block.
	usedUp bool
}

// account reports a task to the scheduler with report and books the
// result under one hold of e.mu, as changeServers does. Otherwise a
// result that finishes the job could be booked, and the job handed to
// post-processing or checkpointed, before an earlier result of the same
// job (a damaged or missing segment) is counted. It returns a zero
// booking when the job left the queue.
func (e *Engine) account(t task, report func() result, d *delivery) booking {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.accountLocked(t, report(), d)
}

// accountLocked updates the counters of a result (doc.go "End of a
// download": JobDone is authoritative). The caller holds e.mu.
func (e *Engine) accountLocked(t task, r result, d *delivery) booking {
	j, ok := e.jobs[t.Job]
	if !ok {
		return booking{}
	}
	f := j.files[t.File]
	usedUp := false
	if d != nil {
		f.doneBytes += f.segments[t.Seg].Bytes
		f.doneSegs++
		j.rec.DoneBytes += f.segments[t.Seg].Bytes
		if d.damaged {
			f.damaged++
		}
		u := j.usageOf(d.server)
		u.Articles++
		u.Bytes += int64(d.bytes)
		j.received += int64(d.bytes)
		e.received += int64(d.bytes)
		usedUp = e.bookBlockLocked(d.server, int64(d.bytes))
	}
	if r.Missing {
		j.rec.MissingArticles++
		f.missing++
	}
	if r.FileDone {
		f.complete = true
		// The next checkpoint saves the flag even when the snapshot
		// that carried the last bit was taken before it was set.
		e.sched.markDirty([]fileProgress{{Job: t.Job, File: t.File}})
	}
	b := booking{job: j, file: f, writer: f.writer, fileDone: r.FileDone, finish: r.JobDone, usedUp: usedUp}
	if j.doneReported && j.downloaded() {
		j.doneReported, b.finish = false, true
	}
	return b
}

// followUp does what a booked result finished.
func (e *Engine) followUp(ctx context.Context, b booking) {
	if b.job == nil {
		return
	}
	if b.fileDone {
		e.fileDone(ctx, b.job, b.file, b.writer)
	}
	if b.finish {
		e.finishDownload(ctx, b.job)
	}
}

// changeServers applies a server change to the scheduler and books the
// segments it marked missing under one hold of e.mu, so no reset of a file
// comes in between, then does what they finished.
func (e *Engine) changeServers(ctx context.Context, change func() []missed) {
	e.mu.Lock()
	var booked []booking
	for _, m := range change() {
		booked = append(booked, e.accountLocked(m.Task, m.Result, nil))
	}
	e.mu.Unlock()
	for _, b := range booked {
		e.followUp(ctx, b)
	}
}

// fileDone saves a checkpoint for a finished file and closes it (doc.go
// "Resume"; ROADMAP M2: fsync and close). It detaches the writer w only
// while it is still the file's writer and the file still complete; a
// reset or the end of the job may have closed it meanwhile. Detaching
// keeps the file's identity, so a later replacement is found before the
// job finishes (intact).
func (e *Engine) fileDone(ctx context.Context, j *job, f *jobFile, w *fileWriter) {
	ctx, cancel := detached(ctx)
	defer cancel()
	if err := e.checkpoint(ctx); err != nil {
		e.log.WarnContext(ctx, "checkpoint", "err", err)
	}
	// Closed with e.mu held, so verifyFiles never finds the file detached
	// but not yet closed. The checkpoint above synced it, so the close
	// is quick.
	e.mu.Lock()
	defer e.mu.Unlock()
	if w == nil || f.writer != w || !f.complete {
		return // nothing on disk (every segment missing), or closed
	}
	if match, checked := w.checkCRC(); checked && !match {
		// Damage that no segment reported: the history and par2 must know.
		// Marked dirty so the next checkpoint saves it.
		if f.damaged == 0 {
			f.damaged = 1
			if i := slices.Index(j.files, f); i >= 0 {
				e.sched.markDirty([]fileProgress{{Job: j.rec.ID, File: i}})
			}
		}
		e.log.WarnContext(ctx, "file crc32 does not match, par2 must repair it", "job", j.rec.ID, "file", f.name)
	}
	if err := closeFile(f); err != nil {
		// Its data may not be on disk: ResumeJob downloads it again.
		e.distrust(ctx, j, f, "Closing a file of this job failed.")
		e.diskProblemLocked(ctx, err)
	}
}

// finishDownload ends the download of a job (doc.go "End of a
// download"): with Deps.PostProc it hands the job to post-processing;
// without, the job is completed when no segment is missing or a par2
// index can repair, and failed otherwise, but when a segment is missing
// or damaged and recovery volumes are still held back, it releases all
// of them instead and the job goes on. It saves a checkpoint first.
func (e *Engine) finishDownload(ctx context.Context, j *job) {
	ctx, cancel := detached(ctx)
	defer cancel()
	if err := e.checkpoint(ctx); err != nil {
		e.log.WarnContext(ctx, "checkpoint", "err", err)
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	if e.jobs[j.rec.ID] != j || j.ending() || j.postStart != "" {
		return // deleted, failing, already finishing or handed off meanwhile
	}
	if j.holds > 0 || j.untrusted {
		j.doneReported = true // the last unhold (after ResumeJob's reset) finishes it
		return
	}
	if !j.downloaded() {
		// Volumes were released (account books each FileDone with its
		// scheduler result, so a JobDone never comes before one; this
		// also guards that); account finishes the job once it is.
		j.doneReported = true
		return
	}
	if e.deps.PostProc == nil && e.releaseAllRecovery(ctx, j) {
		return
	}
	e.finishLocked(ctx, j)
}

// failJob fails a job, for example when one of its files cannot be
// created: no more segments are handed out, the fetches in flight are
// cancelled, and the job ends as failed with reason once no worker writes
// to its files. Like finishDownload it saves a checkpoint first
// (saveFailing).
func (e *Engine) failJob(ctx context.Context, j *job, reason string) {
	ctx, cancel := detached(ctx)
	defer cancel()
	e.mu.Lock()
	if e.jobs[j.rec.ID] != j || j.failure != "" {
		e.mu.Unlock()
		return
	}
	j.failure = reason
	e.sched.removeJob(j.rec.ID)
	j.cancel()
	e.mu.Unlock()
	e.log.ErrorContext(ctx, "job failed", "job", j.rec.ID, "reason", reason)

	j.writers.Wait()
	e.saveFailing(ctx)
	e.mu.Lock()
	defer e.mu.Unlock()
	// A held job is finished by its last unhold (DeleteJob may delete it).
	if e.jobs[j.rec.ID] == j && j.holds == 0 {
		e.finishLocked(ctx, j)
	}
}

// saveFailing saves a checkpoint before a failing job finishes, so its
// usage since the last checkpoint is in job_servers when
// FinishJobWithDamage sums it into job_stats.downloaded_bytes; otherwise
// unlink would move it to the pending usage, which reaches job_servers
// only after the job_stats row is written. The checkpoint takes the
// usage from the job, so nothing is booked twice. Call it once no worker
// books for the job (no lease left), without e.ckMu or e.mu held. A held
// or untrusted job stays out of the checkpoint (collect); when saving
// fails the usage goes back to the job (restoreUsage) and from there to
// the pending usage, so only job_stats is short of it.
func (e *Engine) saveFailing(ctx context.Context) {
	if err := e.checkpoint(ctx); err != nil {
		e.log.WarnContext(ctx, "checkpoint", "err", err)
	}
}

// finishLocked saves the end of a job with store.FinishJobWithDamage
// (FinishJob plus the damaged counts of its files), removes it
// from the queue and publishes job.removed and history.added. No worker
// may write to the job's files. A job whose download ends (not failing,
// no post-processing outcome yet) closes its files first and goes on
// only when they are intact (verifyFiles); otherwise it is paused for
// ResumeJob, whose unhold finishes it when nothing had to be downloaded
// again. With Deps.PostProc such a job is handed to post-processing
// (handOff) and comes back here with its outcome. When FinishJob fails the job stays
// in the queue and the scheduler with finishPending set until the
// flusher's retry succeeds: it has no segments left to hand out, and its
// unsaved bits still reach the next checkpoint. The caller holds e.mu.
func (e *Engine) finishLocked(ctx context.Context, j *job) {
	if j.failure == "" && j.outcome == nil {
		if !e.verifyFiles(ctx, j) {
			j.finishPending, j.doneReported = false, true
			return
		}
		if e.deps.PostProc != nil {
			e.handOff(j)
			return
		}
	}
	h := e.historyOf(j, time.Now())
	// The damaged counts are saved with the history entry, so the store
	// (HistoryEntry, RetryJob) says what this event says, also when no
	// checkpoint saved them before the job ended (failJob).
	h.Damaged = j.damaged()
	damage := make([]store.FileDamage, 0, len(j.files))
	for _, f := range j.files {
		damage = append(damage, store.FileDamage{FileID: f.id, Damaged: f.damaged})
	}
	if err := e.deps.Store.FinishJobWithDamage(ctx, h, damage); err != nil {
		if j.finishPending {
			e.log.DebugContext(ctx, "finish job, retrying", "job", j.rec.ID, "err", err)
			return
		}
		j.finishPending = true
		e.log.ErrorContext(ctx, "finish job, retrying", "job", j.rec.ID, "err", err)
		return
	}
	if err := e.deps.Store.StartStage(ctx, j.rec.ID, h.Status, h.FinishedAt); err != nil {
		e.log.ErrorContext(ctx, "save job stage", "job", j.rec.ID, "err", err)
	}
	e.unlink(j)
	e.logClose(j, e.closeFiles(j))
	e.events.publish(EventJobRemoved, JobRemoved{ID: j.rec.ID})
	e.events.publish(EventHistoryAdded, h)
	e.publishStatus()
	e.log.InfoContext(ctx, "job finished", "job", j.rec.ID, "name", j.rec.Name, "status", h.Status,
		"missing", j.rec.MissingArticles, "articles", j.rec.TotalArticles)
}

// retryFinishes retries the jobs whose FinishJob failed. A success
// removes the job from e.queue, so it works on a copy of the pending ones.
func (e *Engine) retryFinishes(ctx context.Context) {
	ctx, cancel := detached(ctx)
	defer cancel()
	e.mu.Lock()
	defer e.mu.Unlock()
	var pending []*job
	for _, j := range e.queue {
		if j.finishPending && j.holds == 0 {
			pending = append(pending, j)
		}
	}
	for _, j := range pending {
		e.finishLocked(ctx, j)
	}
}

// releaseAllRecovery releases every held-back recovery volume of a job
// with a missing or damaged segment (doc.go "End of a download"). It
// reports whether it released any. The caller holds e.mu.
func (e *Engine) releaseAllRecovery(ctx context.Context, j *job) bool {
	if j.rec.MissingArticles == 0 && !j.damaged() {
		return false
	}
	released := false
	for i, f := range j.files {
		if !f.heldBack || f.kind != nzb.KindPar2Volume {
			continue
		}
		if err := e.deps.Store.SetFileHeldBack(ctx, f.id, false); err != nil {
			e.log.ErrorContext(ctx, "release recovery volume", "job", j.rec.ID, "file", f.name, "err", err)
			continue
		}
		f.heldBack = false
		e.sched.release(j.rec.ID, i)
		released = true
	}
	if released {
		e.log.InfoContext(ctx, "segments missing or damaged, downloading every recovery volume", "job", j.rec.ID)
		e.publishStatus()
	}
	return released
}

// historyOf returns the history entry of a job that ends at now: from
// the post-processing outcome when there is one; otherwise failed when
// the job is failing or segments are missing that no par2 index can
// repair, completed otherwise. Its Status is always completed or failed.
// The caller holds e.mu.
func (e *Engine) historyOf(j *job, now time.Time) store.HistoryEntry {
	if o := j.outcome; o != nil && j.failure == "" {
		h := historyEntry(j.rec, e.paths.Incomplete, now, "")
		if o.Status == store.StateCompleted {
			h.OutputPath = o.OutputPath
			return h
		}
		// postEnded made every other outcome a failure with a reason.
		h.Status, h.FailedStage = store.StateFailed, o.FailedStage
		h.FailureReason, h.FailureOutput = o.FailureReason, o.FailureOutput
		return h
	}
	failure := j.failure
	if failure == "" && j.rec.MissingArticles > 0 && !j.hasIndex {
		failure = fmt.Sprintf("%d of %d articles are missing on every server, and there is no par2 file to repair them.",
			j.rec.MissingArticles, j.rec.TotalArticles)
	}
	return historyEntry(j.rec, e.paths.Incomplete, now, failure)
}

// historyEntry returns the history entry of a stored job that ends at
// now, failed with the reason when failure is set.
func historyEntry(rec store.Job, incomplete string, now time.Time, failure string) store.HistoryEntry {
	start := rec.StartedAt
	if start.IsZero() {
		start = rec.AddedAt
	}
	h := store.HistoryEntry{
		JobID:      rec.ID,
		Name:       rec.Name,
		Category:   rec.Category,
		Status:     store.StateCompleted,
		SizeBytes:  rec.SizeBytes,
		FinishedAt: now,
		Duration:   now.Sub(start),
	}
	// Without post-processing the files stay in the job directory; an
	// Outcome sets the output path instead (historyOf).
	if path, err := jobPath(incomplete, rec.Dir); err == nil {
		h.OutputPath = path
	}
	if failure != "" {
		h.Status = store.StateFailed
		h.FailedStage = store.StateDownloading
		h.FailureReason = failure
	}
	return h
}

// folderFailure is the failure reason of a job whose directory cannot be
// created.
func folderFailure(dir string, err error) string {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		err = pe.Err
	}
	return fmt.Sprintf("The folder %s cannot be created: %v.", dir, err)
}

// createFailure is the failure reason of a job whose file cannot be
// created.
func createFailure(name string, err error) string {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		err = pe.Err
	}
	return fmt.Sprintf("The file %s cannot be created: %v.", name, err)
}
