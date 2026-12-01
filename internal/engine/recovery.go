package engine

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"

	"downstream/internal/store"
)

// Data of a running job can stop matching its done bits: its directory
// or a file is removed or replaced while the engine writes (writes to a
// file that is still open then go to an unlinked inode and succeed), or
// an fsync or close fails. The engine never repairs that while the job
// runs. It distrusts the job: pauses it with a warning and keeps it out
// of checkpoints, and ResumeJob, once the job is quiesced, downloads the
// affected files again (doc.go "End of a download").

// hold stops a job from working: no new leases, its scheduler entry
// paused, its fetches and its post-processing cancelled. Pausing drops the job's pending failover
// segments with their tried sets; they are handed out fresh again. Holds
// nest (DeleteJob and ResumeJob can overlap); the caller waits for
// j.writers before it touches the files. A held job stays out of
// checkpoints. The caller holds e.mu.
func (e *Engine) hold(j *job) {
	j.holds++
	if j.holds > 1 {
		return
	}
	e.sched.setJobPaused(j.rec.ID, true)
	j.cancel()
	if j.postCancel != nil {
		j.postCancel() // the holder waits for j.postDone
	}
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
	if j.postStart != "" {
		e.wakePost()
	}
	if j.failure != "" {
		return true
	}
	finish = j.doneReported && j.downloaded()
	j.doneReported = j.doneReported && !finish
	return finish
}

// finishHeld finishes a job after its last hold: a failing job through
// finishLocked (no worker writes to it) after saveFailing, any other
// through finishDownload.
func (e *Engine) finishHeld(ctx context.Context, j *job) {
	e.mu.Lock()
	failing := j.failure != ""
	e.mu.Unlock()
	if !failing {
		e.finishDownload(ctx, j)
		return
	}
	e.saveFailing(ctx)
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.jobs[j.rec.ID] == j && j.holds == 0 {
		e.finishLocked(ctx, j)
	}
}

// distrust marks file f of job j as untrusted (f is nil when the file is
// not known, for example when the job directory vanished) and pauses the
// job with a warning in its log (and, when the engine pauses it itself,
// its pausedReason and a job-paused status warning), unless it left the queue or is failing.
// From then on the job stays out of checkpoints, so no bit is saved for
// data that may not be on disk, and it does not finish; ResumeJob resets
// its files. A job whose FinishJob was pending finishes after that reset
// when nothing had to be downloaded again. The caller holds e.mu.
func (e *Engine) distrust(ctx context.Context, j *job, f *jobFile, why string) {
	if f != nil {
		f.untrusted = true
	}
	if e.jobs[j.rec.ID] != j || j.failure != "" || j.untrusted {
		return
	}
	ctx, cancel := detached(ctx)
	defer cancel()
	j.untrusted = true
	if j.finishPending {
		j.finishPending, j.doneReported = false, true
	}
	e.log.WarnContext(ctx, "files of a job changed on disk, job paused", "job", j.rec.ID, "reason", why)
	msg := why + " The job is paused. Resume it to download the affected files again."
	if err := e.deps.Store.AppendLog(ctx, j.rec.ID, store.LogEntry{
		At: time.Now(), Stage: store.StateDownloading, Level: "warn", Message: msg,
	}); err != nil {
		e.log.ErrorContext(ctx, "save job log", "job", j.rec.ID, "err", err)
	}
	if j.rec.State == store.StatePaused {
		return
	}
	j.pausedReason, j.folderGone = why, false
	if dir, err := jobPath(e.paths.Incomplete, j.rec.Dir); err == nil {
		if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
			j.pausedReason, j.folderGone = "The folder of this job was removed from the disk.", true
		}
	}
	// The pause holds in memory even when saving it fails: the job keeps
	// out of checkpoints, and a restart checks its files on disk.
	if err := e.deps.Store.PauseJobWithReason(ctx, j.rec.ID, j.pausedReason); err != nil {
		e.log.ErrorContext(ctx, "save job state", "job", j.rec.ID, "err", err)
	}
	j.rec.State = store.StatePaused
	if j.holds == 0 { // a held job gets its pause state at the last unhold
		e.sched.setJobPaused(j.rec.ID, true)
	}
	e.publishJob(j)
	e.publishStatus()
}

// resetAndSave resets the files of a quiesced job (resetFiles) and saves
// the result with a checkpoint that includes the job, both with the
// checkpoint mutex held, so no older snapshot is saved over the reset.
// When saving fails the reset stays in memory, the job stays untrusted,
// and the next ResumeJob saves it.
func (e *Engine) resetAndSave(ctx context.Context, j *job) error {
	e.ckMu.Lock()
	defer e.ckMu.Unlock()
	e.mu.Lock()
	err := e.resetFiles(j)
	e.mu.Unlock()
	if err != nil {
		// The files that could not be closed were reset.
		e.log.WarnContext(ctx, "close files of a job being reset", "job", j.rec.ID, "err", err)
	}
	return e.checkpointLocked(ctx, j)
}

// resetFiles closes the files of a quiesced job, so the next write opens
// them again (and creates the directory), and clears the done bits, the
// counters and the size of every file whose data cannot be trusted: it is
// untrusted, it is not intact, or closing it fails now. It returns the
// errors of closing. The caller holds e.mu, and e.ckMu (see
// resetAndSave).
func (e *Engine) resetFiles(j *job) error {
	var errs []error
	for i, f := range j.files {
		reset := f.untrusted || !e.intact(j, f) // judged while the file is open
		if err := closeFile(f); err != nil {
			errs = append(errs, err)
			reset = true
		}
		f.untrusted = false
		if !reset {
			continue
		}
		f.knownSize, f.ident = 0, nil
		// The next checkpoint saves the file with its size cleared.
		e.sched.markDirty([]fileProgress{{Job: j.rec.ID, File: i}})
		if f.doneSegs == 0 {
			continue
		}
		e.sched.resetFile(j.rec.ID, i)
		j.rec.DoneBytes -= f.doneBytes
		f.doneBytes, f.doneSegs, f.damaged, f.complete = 0, 0, 0, false
		e.log.Warn("file lost or not saved on disk, downloading it again", "job", j.rec.ID, "file", f.name)
	}
	errs = append(errs, closeRoot(j))
	return errors.Join(errs...)
}

// verifyFiles closes the files of a job whose download is finished and
// reports whether the job may finish: no file is untrusted, every close
// succeeds and every file is intact. Otherwise it distrusts the job. A
// close that fails also pauses the queue (diskProblemLocked). The caller
// holds e.mu.
func (e *Engine) verifyFiles(ctx context.Context, j *job) bool {
	var closeErrs []error
	for _, f := range j.files {
		closeErrs = append(closeErrs, closeFile(f))
	}
	if err := errors.Join(closeErrs...); err != nil {
		e.diskProblemLocked(ctx, err)
	}
	if !j.untrusted && !slices.ContainsFunc(j.files, func(f *jobFile) bool { return f.untrusted || !e.intact(j, f) }) {
		return true
	}
	e.distrust(ctx, j, nil, "A file of this job was removed, replaced or not completely saved on disk.")
	return false
}

// intact reports whether a file with done segments still holds its data
// on disk: the file at its path is a regular file of the known size and
// is the file this run wrote, which is the open file, or the file as it
// was closed (same inode and modification time). A file with done
// segments but no known size has nothing on disk to lose: every write
// makes the size known, and a start clears the bits of a file without a
// saved size. Errors other than a missing file count as intact. A file
// post-processing owns (postOwned) is intact: repair may have rewritten
// or renamed it (docs/postproc.md, "Asking the engine for more recovery
// blocks"). The caller holds e.mu.
func (e *Engine) intact(j *job, f *jobFile) bool {
	if f.postOwned {
		return true
	}
	size := f.knownSize
	if f.writer != nil {
		size = max(size, f.writer.size())
	}
	if f.doneSegs == 0 || size == 0 {
		return true
	}
	dir, err := jobPath(e.paths.Incomplete, j.rec.Dir)
	if err != nil {
		return true
	}
	fi, err := os.Lstat(filepath.Join(dir, f.name))
	if err != nil {
		return !errors.Is(err, fs.ErrNotExist)
	}
	if !fi.Mode().IsRegular() || fi.Size() != size {
		return false
	}
	if f.writer != nil {
		// Writes may change the modification time between two stats; an
		// open file's inode cannot be reused. A file opened again must
		// also be the one this run closed.
		if open, ok := f.writer.stat(); ok {
			return os.SameFile(open, fi) && (f.ident == nil || os.SameFile(f.ident, open))
		}
	}
	return f.ident == nil || (os.SameFile(f.ident, fi) && f.ident.ModTime().Equal(fi.ModTime()))
}
