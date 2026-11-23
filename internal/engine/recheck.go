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
// files: they only flag the job (markRecheck), and the flusher rechecks it
// quiesced (doc.go "End of a download").

// hold stops a job from working: no new leases, its scheduler entry
// paused, its fetches cancelled. Holds nest (DeleteJob and a recheck can
// overlap); the caller waits for j.writers before it touches the files.
// The caller holds e.mu.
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

// markRecheck flags a job whose directory or an open file vanished and
// wakes the flusher to recheck it. The caller holds e.mu.
func (e *Engine) markRecheck(j *job) {
	j.needsRecheck = true
	select {
	case e.recheckWake <- struct{}{}:
	default: // a wake-up is already pending
	}
}

// recheckJobs rechecks every flagged job that is not ending or held.
func (e *Engine) recheckJobs(ctx context.Context) {
	e.mu.Lock()
	var held []*job
	for _, j := range e.queue {
		if j.needsRecheck && !j.ending() && j.holds == 0 {
			j.needsRecheck = false
			e.hold(j)
			held = append(held, j)
		}
	}
	e.mu.Unlock()
	for _, j := range held {
		e.recheck(ctx, j)
	}
}

// recheck quiesces a held job: once no lease is left, every result of the
// job is booked. Then, with the checkpoint mutex held so no checkpoint
// interleaves, it closes the job's files and clears the done bits of every
// file that is gone or has the wrong size, and resumes the job. A file
// that cannot be closed keeps its bits and pauses the queue.
func (e *Engine) recheck(ctx context.Context, j *job) {
	ctx, cancel := detached(ctx)
	defer cancel()
	j.writers.Wait()

	e.ckMu.Lock()
	e.mu.Lock()
	var closeErr error
	if e.jobs[j.rec.ID] == j {
		closeErr = e.resetLost(j)
	}
	finish := e.unhold(ctx, j)
	e.mu.Unlock()
	e.ckMu.Unlock()

	if closeErr != nil {
		e.diskProblem(ctx, closeErr)
	}
	if finish {
		e.finishHeld(ctx, j)
	}
}

// resetLost closes the files of a quiesced job, so the next write opens
// them again (and creates the directory), and clears the done bits and
// counters of every file that lost its data (lost). It returns the
// errors of closing. The caller holds e.ckMu and e.mu.
func (e *Engine) resetLost(j *job) error {
	closeErr := e.closeFiles(j)
	for i, f := range j.files {
		if !e.lost(j, f) {
			continue
		}
		e.sched.resetFile(j.rec.ID, i)
		j.rec.DoneBytes -= f.doneBytes
		f.doneBytes, f.doneSegs, f.damaged, f.knownSize, f.complete = 0, 0, 0, 0, false
		e.log.Warn("file removed during the download, downloading it again", "job", j.rec.ID, "file", f.name)
	}
	return closeErr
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

// flagUnlinked flags the jobs of a snapshot whose open files are no longer
// at their path (markRecheck) and returns the files whose snapshot bits
// must not be saved: their data is gone. The caller holds e.mu.
func (e *Engine) flagUnlinked(snap []fileProgress) []fileProgress {
	var stale []fileProgress
	for _, fp := range snap {
		j, ok := e.jobs[fp.Job]
		if !ok || j.holds > 0 {
			continue
		}
		if f := j.files[fp.File]; f.writer != nil && !e.linked(j, f) {
			e.markRecheck(j)
			stale = append(stale, fp)
		}
	}
	return stale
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
