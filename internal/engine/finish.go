package engine

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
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

// settle records a result of the scheduler: the counters, then the end of
// the file and of the job when the result finished them. d is set for a
// delivered segment.
func (e *Engine) settle(ctx context.Context, t task, r result, d *delivery) {
	j, f, finish := e.account(t, r, d)
	if j == nil {
		return
	}
	if r.FileDone {
		e.fileDone(ctx, j, f)
	}
	if r.JobDone || finish {
		e.finishDownload(ctx, j)
	}
}

// settleMissed records the segments a server change marked missing.
func (e *Engine) settleMissed(ctx context.Context, m []missed) {
	for _, x := range m {
		e.settle(ctx, x.Task, x.Result, nil)
	}
}

// account updates the counters of a result. It returns nil when the job
// left the queue, and finish when the scheduler already reported JobDone
// and this result recorded the last complete file (doc.go "End of a
// download": JobDone is authoritative).
func (e *Engine) account(t task, r result, d *delivery) (j *job, f *jobFile, finish bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	j, ok := e.jobs[t.Job]
	if !ok {
		return nil, nil, false
	}
	f = j.files[t.File]
	if d != nil {
		f.doneBytes += f.segments[t.Seg].Bytes
		j.rec.DoneBytes += f.segments[t.Seg].Bytes
		if d.damaged {
			f.damaged++
		}
		u := j.usageOf(d.server)
		u.Articles++
		u.Bytes += int64(d.bytes)
		j.received += int64(d.bytes)
		e.received += int64(d.bytes)
	}
	if r.Missing {
		j.rec.MissingArticles++
	}
	if r.FileDone {
		f.complete = true
		// The next checkpoint saves the flag even when the snapshot
		// that carried the last bit was taken before it was set.
		e.sched.markDirty([]fileProgress{{Job: t.Job, File: t.File}})
	}
	if j.doneReported && j.downloaded() {
		j.doneReported, finish = false, true
	}
	return j, f, finish
}

// fileDone saves a checkpoint for a finished file and closes it (doc.go
// "Resume"; ROADMAP M2: fsync and close).
func (e *Engine) fileDone(ctx context.Context, j *job, f *jobFile) {
	ctx, cancel := detached(ctx)
	defer cancel()
	if err := e.checkpoint(ctx); err != nil {
		e.log.WarnContext(ctx, "checkpoint", "err", err)
	}
	e.mu.Lock()
	w := f.writer
	e.mu.Unlock()
	if w == nil {
		return // every segment was missing: nothing on disk
	}
	if match, checked := w.checkCRC(); checked && !match {
		e.log.WarnContext(ctx, "file crc32 does not match, par2 must repair it", "job", j.rec.ID, "file", f.name)
	}
	if err := w.close(); err != nil {
		e.log.ErrorContext(ctx, "close file", "job", j.rec.ID, "file", f.name, "err", err)
	}
}

// finishDownload ends a job whose download is finished (doc.go "End of a
// download"): completed when no segment is missing or a par2 index can
// repair, failed otherwise. When a segment is missing or damaged and
// recovery volumes are still held back, it releases all of them instead
// and the job goes on. It saves a checkpoint first.
func (e *Engine) finishDownload(ctx context.Context, j *job) {
	ctx, cancel := detached(ctx)
	defer cancel()
	if err := e.checkpoint(ctx); err != nil {
		e.log.WarnContext(ctx, "checkpoint", "err", err)
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	if e.jobs[j.rec.ID] != j || j.ending() {
		return // deleted, failing or already finishing meanwhile
	}
	if j.deleting {
		j.doneReported = true // DeleteJob finishes it if the delete fails
		return
	}
	if !j.downloaded() {
		// A worker has not recorded its complete file yet, or volumes
		// were released; account finishes the job once it is.
		j.doneReported = true
		return
	}
	if e.releaseAllRecovery(ctx, j) {
		return
	}
	e.finishLocked(ctx, j)
}

// failJob fails a job, for example when one of its files cannot be
// created: no more segments are handed out, the fetches in flight are
// cancelled, and the job ends as failed with reason once no worker writes
// to its files.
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
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.jobs[j.rec.ID] == j {
		e.finishLocked(ctx, j)
	}
}

// finishLocked saves the end of a job with store.FinishJob, removes it
// from the queue and publishes job.removed and history.added. No worker
// may write to the job's files. When FinishJob fails the job stays in the
// queue and the scheduler with finishPending set until the flusher's
// retry succeeds: it has no segments left to hand out, and its unsaved
// bits still reach the next checkpoint. The caller holds e.mu.
func (e *Engine) finishLocked(ctx context.Context, j *job) {
	h := e.historyOf(j, time.Now())
	if err := e.deps.Store.FinishJob(ctx, h); err != nil {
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
	e.closeFiles(j)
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
		if j.finishPending && !j.deleting {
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

// historyOf returns the history entry of a job that ends at now: failed
// when the job is failing or segments are missing that no par2 index can
// repair, completed otherwise. The caller holds e.mu.
func (e *Engine) historyOf(j *job, now time.Time) store.HistoryEntry {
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
	// The files stay in the job directory until M3 moves them.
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

// createFailure is the failure reason of a job whose file cannot be
// created.
func createFailure(name string, err error) string {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		err = pe.Err
	}
	return fmt.Sprintf("The file %s cannot be created: %v.", name, err)
}
