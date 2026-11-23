package engine

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"downstream/internal/store"
)

// A job directory or file can be removed while the engine writes to it.
// Writes to a file that is still open then go to an unlinked inode and
// succeed. Three places notice it: a write that cannot create its file
// (ENOENT), a checkpoint that finds an open file no longer at its path,
// and the check before a job finishes (lostOnDisk). None touches the
// files: they flag and hold the job (markRecheck), and the flusher
// rechecks it once it is quiesced (doc.go "End of a download").

// hold stops a job from working: no new leases, its scheduler entry
// paused, its fetches cancelled. Pausing drops the job's pending failover
// segments with their tried sets; they are handed out fresh again. Holds
// nest (DeleteJob and a recheck can overlap); the caller waits for
// j.writers before it touches the files. A held job stays out of
// checkpoints. The caller holds e.mu.
func (e *Engine) hold(j *job) {
	j.holds++
	if j.holds > 1 {
		return
	}
	e.sched.setJobPaused(j.rec.ID, true)
	j.cancel()
}

// unhold ends a hold. The last one resumes the job with a new context and
// its own pause state, and reports whether the job must be finished: it
// failed, or the scheduler reported JobDone during the hold (see
// finishHeld). The caller holds e.mu.
func (e *Engine) unhold(ctx context.Context, j *job) (finish bool) {
	j.holds--
	if j.holds > 0 {
		return false
	}
	j.ctx, j.cancel = jobContext(ctx)
	e.sched.setJobPaused(j.rec.ID, j.rec.State == store.StatePaused)
	if j.failure != "" {
		return true
	}
	finish = j.doneReported && j.downloaded()
	j.doneReported = j.doneReported && !finish
	return finish
}

// finishHeld finishes a job after its last hold: a failing job through
// finishLocked (no worker writes to it), any other through finishDownload.
func (e *Engine) finishHeld(ctx context.Context, j *job) {
	e.mu.Lock()
	failing := j.failure != ""
	if failing && e.jobs[j.rec.ID] == j && j.holds == 0 {
		e.finishLocked(ctx, j)
	}
	e.mu.Unlock()
	if !failing {
		e.finishDownload(ctx, j)
	}
}

// markRecheck flags a job whose data may have vanished and holds it at
// once, so no worker fetches for it in vain, then wakes the flusher to
// recheck it. The caller holds e.mu.
func (e *Engine) markRecheck(j *job) {
	if j.ending() || j.rechecking {
		return
	}
	j.rechecking = true
	e.hold(j)
	select {
	case e.recheckWake <- struct{}{}:
	default: // a wake-up is already pending
	}
}

// recheckJobs rechecks every flagged job.
func (e *Engine) recheckJobs(ctx context.Context) {
	e.mu.Lock()
	var flagged []*job
	for _, j := range e.queue {
		if j.rechecking {
			flagged = append(flagged, j)
		}
	}
	e.mu.Unlock()
	for _, j := range flagged {
		e.recheck(ctx, j)
	}
}

// recheck rechecks a flagged job. Once no lease is left, every result of
// the job is booked; then resetAndSave clears and saves what the job lost
// and resumes it. The job is finished afterwards, without the checkpoint
// mutex, if its download ended meanwhile.
func (e *Engine) recheck(ctx context.Context, j *job) {
	ctx, cancel := detached(ctx)
	defer cancel()
	j.writers.Wait()
	if finish := e.resetAndSave(ctx, j); finish {
		e.finishHeld(ctx, j)
	}
}

// resetAndSave runs with the checkpoint mutex held, so no other
// checkpoint interleaves: it closes the job's files, clears the done bits
// of every file that lost its data, and saves the result before it
// resumes the job, so a crash cannot bring the cleared bits back. When
// saving fails the job stays held and flagged, and the next flusher run
// tries again. A file that cannot be closed pauses the queue. It reports
// whether the resumed job must be finished (see unhold).
func (e *Engine) resetAndSave(ctx context.Context, j *job) (finish bool) {
	e.ckMu.Lock()
	defer e.ckMu.Unlock()
	e.mu.Lock()
	if e.jobs[j.rec.ID] != j || !j.rechecking {
		e.mu.Unlock()
		return false // deleted meanwhile
	}
	closeErr := e.resetLost(j)
	e.mu.Unlock()
	if closeErr != nil {
		e.diskProblem(ctx, closeErr)
	}
	if err := e.checkpointLocked(ctx, j); err != nil {
		e.mu.Lock()
		first := !j.recheckSaveFailed
		j.recheckSaveFailed = true
		e.mu.Unlock()
		if first {
			e.log.WarnContext(ctx, "save a rechecked job, retrying", "job", j.rec.ID, "err", err)
		} else {
			e.log.DebugContext(ctx, "save a rechecked job, retrying", "job", j.rec.ID, "err", err)
		}
		return false
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	j.rechecking, j.recheckSaveFailed = false, false
	return e.unhold(ctx, j)
}

// resetLost closes the files of a quiesced job, so the next write opens
// them again (and creates the directory), and clears the done bits and
// counters of every file whose data cannot be trusted: it lost its data
// (lost), its open file was replaced on disk, or closing it failed now or
// earlier (unsynced). It returns the errors of closing. The caller holds
// e.ckMu and e.mu.
func (e *Engine) resetLost(j *job) error {
	var errs []error
	for i, f := range j.files {
		// Judged before the close: lost and linked look at the open file.
		reset := f.unsynced || e.lost(j, f) || (f.writer != nil && !e.linked(j, f))
		if err := closeFile(f); err != nil {
			errs = append(errs, err)
			reset = true
		}
		f.unsynced = false // a reset file has no saved bit that needs its data
		if !reset || f.doneSegs == 0 {
			continue
		}
		e.sched.resetFile(j.rec.ID, i)
		j.rec.DoneBytes -= f.doneBytes
		f.doneBytes, f.doneSegs, f.damaged, f.knownSize, f.complete = 0, 0, 0, 0, false
		e.log.Warn("file lost or not saved on disk, downloading it again", "job", j.rec.ID, "file", f.name)
	}
	errs = append(errs, closeRoot(j))
	return errors.Join(errs...)
}

// lostOnDisk reports whether a file of the job lost its data (lost):
// checked before a job finishes. The caller holds e.mu.
func (e *Engine) lostOnDisk(j *job) bool {
	return slices.ContainsFunc(j.files, func(f *jobFile) bool { return e.lost(j, f) })
}

// lost reports whether a file that has done segments and a known size is
// gone from disk or has the wrong size. Every write makes the size known
// (and a start clears the bits of a file without a saved size), so a file
// with done segments but no size has nothing on disk to lose. lostOnDisk
// and resetLost judge by it, so a recheck resets exactly the files that
// made a job not finish. The caller holds e.mu.
func (e *Engine) lost(j *job, f *jobFile) bool {
	size := f.knownSize
	if f.writer != nil {
		size = max(size, f.writer.size())
	}
	if f.doneSegs == 0 || size == 0 {
		return false
	}
	dir, err := jobPath(e.paths.Incomplete, j.rec.Dir)
	if err != nil {
		return false
	}
	return fileGone(filepath.Join(dir, f.name), size)
}

// flagUnlinked flags and holds the jobs of a snapshot whose open files
// are no longer at their path (markRecheck). The caller holds e.mu.
func (e *Engine) flagUnlinked(snap []fileProgress) {
	for _, fp := range snap {
		j, ok := e.jobs[fp.Job]
		if !ok || j.holds > 0 {
			continue
		}
		if f := j.files[fp.File]; f.writer != nil && !e.linked(j, f) {
			e.markRecheck(j)
		}
	}
}

// linked reports whether the open file of f is still the file at its
// path. Errors other than a missing file count as linked. The caller
// holds e.mu.
func (e *Engine) linked(j *job, f *jobFile) bool {
	open, ok := f.writer.stat()
	if !ok {
		return true
	}
	dir, err := jobPath(e.paths.Incomplete, j.rec.Dir)
	if err != nil {
		return true
	}
	onPath, err := os.Lstat(filepath.Join(dir, f.name))
	if err != nil {
		return !errors.Is(err, fs.ErrNotExist)
	}
	return os.SameFile(open, onPath)
}

// fileGone reports a file that is missing or no longer has its size.
// Other errors (a folder that cannot be read) do not count as gone.
func fileGone(path string, size int64) bool {
	fi, err := os.Lstat(path)
	if err != nil {
		return errors.Is(err, fs.ErrNotExist)
	}
	return !fi.Mode().IsRegular() || fi.Size() != size
}
