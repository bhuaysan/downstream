package engine

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"downstream/internal/nzb"
	"downstream/internal/store"
)

// checkpoint saves the resume state (doc.go "Resume"): it takes a snapshot
// of the changed bitmaps, fsyncs every file with new bits and saves the
// bitmaps, the file and job counters and the per-server usage with one
// store.SaveProgress call. When fsync or saving fails, the snapshot and the
// usage go back, so the next checkpoint retries them; a file whose fsync
// failed is distrusted, so its job stays out of every later checkpoint.
func (e *Engine) checkpoint(ctx context.Context) error {
	e.ckMu.Lock()
	defer e.ckMu.Unlock()
	return e.checkpointLocked(ctx, nil)
}

// maxCheckpointFailures is the number of failed checkpoints in a row after
// which the queue pauses with a disk warning.
const maxCheckpointFailures = 3

// checkpointLocked is checkpoint for a caller that holds e.ckMu. Held and
// untrusted jobs stay out of it, except include: the job ResumeJob saves
// after its reset. A failure that is not caused by ctx counts toward
// maxCheckpointFailures.
func (e *Engine) checkpointLocked(ctx context.Context, include *job) error {
	e.mu.Lock()
	snap := e.sched.snapshot()
	p, syncs := e.collect(ctx, snap, include)
	e.mu.Unlock()
	if len(p.Files) == 0 && len(p.Jobs) == 0 && len(p.Servers) == 0 {
		return nil
	}

	if err := e.save(ctx, p, syncs); err != nil {
		e.sched.markDirty(snap)
		e.restoreUsage(p.Servers)
		if ctx.Err() == nil {
			e.checkpointFailed(ctx, err)
		}
		return err
	}
	e.ckFailures = 0
	return nil
}

// checkpointFailed counts a failed checkpoint and, at maxCheckpointFailures
// in a row, pauses the queue: progress that cannot be saved is progress
// that a crash loses. An existing disk warning is kept. The caller holds
// e.ckMu.
func (e *Engine) checkpointFailed(ctx context.Context, err error) {
	e.ckFailures++
	if e.ckFailures < maxCheckpointFailures {
		return
	}
	e.ckFailures = 0
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.diskWarning == nil {
		e.log.ErrorContext(ctx, "saving the resume state keeps failing, downloads paused", "err", err)
		e.diskWarning = &Warning{
			Kind: WarnDiskFull,
			Message: "Downloads are paused because saving the resume state failed: " + err.Error() +
				". Check that the data folder is writable and has free space, then resume.",
		}
	}
	e.setPausedLocked(true)
}

// fileSync is an open file whose new bits a checkpoint saves.
type fileSync struct {
	job    *job
	file   *jobFile
	writer *fileWriter
}

// save fsyncs the files, then saves p, so a stored bit never points at
// data that is not on disk. A failed fsync distrusts its file and pauses
// the queue, like a failed close: the writer never reports success again
// (fileWriter.failed), and the job stays out of checkpoints.
func (e *Engine) save(ctx context.Context, p store.Progress, syncs []fileSync) error {
	for _, s := range syncs {
		if err := s.writer.sync(); err != nil {
			e.mu.Lock()
			e.distrust(ctx, s.job, s.file, "Saving a file of this job to disk failed.")
			e.diskProblemLocked(ctx, err)
			e.mu.Unlock()
			return fmt.Errorf("checkpoint: %w", err)
		}
	}
	if err := e.deps.Store.SaveProgress(ctx, p); err != nil {
		return fmt.Errorf("checkpoint: %w", err)
	}
	return nil
}

// collect builds the progress to save for a snapshot, takes the usage
// deltas and returns the open files to fsync first. It first distrusts
// the jobs whose open files are no longer intact (vanished or replaced
// on disk). Held and untrusted jobs other than include stay out (their
// data may be gone; ResumeJob saves them after its reset), and so do
// untrusted files; they are marked dirty again. The caller holds e.mu.
func (e *Engine) collect(ctx context.Context, snap []fileProgress, include *job) (store.Progress, []fileSync) {
	out := func(j *job) bool { return (j.holds > 0 || j.untrusted) && j != include }
	for _, fp := range snap {
		j, ok := e.jobs[fp.Job]
		// A job in post-processing is not rechecked: repair renames files.
		if !ok || out(j) || j.postStart != "" {
			continue
		}
		if f := j.files[fp.File]; f.writer != nil && !e.intact(j, f) {
			e.distrust(ctx, j, f, "A file of this job was removed or replaced on disk while it was downloading.")
		}
	}
	// At is the time of the snapshot: the store books the usage at its day.
	p := store.Progress{At: time.Now()}
	var syncs []fileSync
	var later []fileProgress
	changed := map[*job]bool{}
	for _, fp := range snap {
		j, ok := e.jobs[fp.Job]
		if !ok {
			continue
		}
		f := j.files[fp.File]
		// An untrusted file of a trusted job is one distrust left alone
		// because the job is failing: its data may not be on disk, so its
		// bits are not saved (FinishJob keeps the saved ones).
		if out(j) || (f.untrusted && j != include) {
			later = append(later, fp)
			continue
		}
		size := f.knownSize
		if f.writer != nil {
			size = f.writer.size()
			syncs = append(syncs, fileSync{job: j, file: f, writer: f.writer})
		}
		p.Files = append(p.Files, store.FileProgress{
			FileID: f.id, FileSize: size, Done: fp.Done, Missing: fp.Missing,
			Damaged: f.damaged, Complete: f.complete,
		})
		changed[j] = true
	}
	e.sched.markDirty(later)
	p.Servers = append(p.Servers, e.pendingUsage...)
	e.pendingUsage = nil
	for _, j := range e.queue {
		if out(j) {
			continue
		}
		for _, u := range j.usage {
			p.Servers = append(p.Servers, *u)
		}
		if len(j.usage) > 0 {
			clear(j.usage)
			changed[j] = true
		}
		if changed[j] {
			p.Jobs = append(p.Jobs, store.JobProgress{
				JobID: j.rec.ID, DoneBytes: j.rec.DoneBytes, MissingArticles: j.rec.MissingArticles,
			})
		}
	}
	return p, syncs
}

// restoreUsage adds usage deltas that could not be saved back to their
// jobs; those of jobs that left the queue go back to the pending usage.
func (e *Engine) restoreUsage(usage []store.ServerUsage) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, u := range usage {
		if j, ok := e.jobs[u.JobID]; ok {
			d := j.usageOf(u.ServerID)
			d.Articles += u.Articles
			d.Bytes += u.Bytes
			d.Missing += u.Missing
		} else {
			e.pendingUsage = append(e.pendingUsage, u)
		}
	}
}

// flusher saves a checkpoint every FlushInterval and retries failed
// finishes and rollbacks, until ctx ends.
func (e *Engine) flusher(ctx context.Context) {
	t := time.NewTicker(e.deps.FlushInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if err := e.checkpoint(ctx); err != nil && ctx.Err() == nil {
			e.log.ErrorContext(ctx, "checkpoint", "err", err)
		}
		e.retryFinishes(ctx)
		e.retryRollbacks(ctx)
		e.retryStalledPost()
	}
}

// loadedJob is a job read from the store at startup.
type loadedJob struct {
	job   *job
	sched schedJob
	// cleared holds the progress of the files whose done bits were
	// cleared because the file on disk is gone or has the wrong size;
	// start saves it before any download begins.
	cleared store.Progress
	// post is the stage post-processing starts at for a job whose
	// download is finished and that was in post-processing; "" otherwise.
	post store.JobState
}

// loadQueue reads every job in the queue with its NZB and bitmaps. A job
// that is damaged (ErrJobDamaged) is saved as failed; any other error, a
// store error, fails the start and leaves every job as it is (doc.go "End
// of a download").
func (e *Engine) loadQueue(ctx context.Context, incomplete string) ([]loadedJob, error) {
	recs, err := e.deps.Store.Queue(ctx)
	if err != nil {
		return nil, fmt.Errorf("load queue: %w", err)
	}
	out := make([]loadedJob, 0, len(recs))
	for _, rec := range recs {
		l, err := e.loadJob(ctx, rec, incomplete)
		switch {
		case err == nil:
			out = append(out, l)
		case errors.Is(err, ErrJobDamaged) && ctx.Err() == nil:
			// On error it was logged, and the next start tries again.
			_ = e.failUnloadable(ctx, rec, incomplete, err)
		default:
			for _, x := range out {
				x.job.cancel()
			}
			return nil, fmt.Errorf("load job %s: %w", rec.ID, err)
		}
	}
	return out, nil
}

// failUnloadable saves a job that cannot be loaded as failed and
// publishes it. When that fails too, it returns the error, and the job
// stays in the store for the next start to try again.
func (e *Engine) failUnloadable(ctx context.Context, rec store.Job, incomplete string, cause error) error {
	e.log.ErrorContext(ctx, "job cannot be loaded, failing it", "job", rec.ID, "err", cause)
	reason := fmt.Sprintf("Downstream could not load this job: %v.", cause)
	h := historyEntry(rec, incomplete, time.Now(), reason)
	if err := e.deps.Store.FinishJob(ctx, h); err != nil {
		e.log.ErrorContext(ctx, "fail unloadable job", "job", rec.ID, "err", err)
		return fmt.Errorf("fail the damaged job: %w", err)
	}
	e.events.publish(EventJobRemoved, JobRemoved{ID: rec.ID})
	e.events.publish(EventHistoryAdded, h)
	return nil
}

// loadJob reads one job. A file whose done bits are set but which is
// missing on disk or has another size than the stored FileSize gets its
// done bits cleared, unless post-processing owns it: every file of a job
// in post-processing, and the complete files of a job that downloads
// more recovery blocks (postRanOn). A job saved as "downloading" becomes
// "queued" until its first segment is handed out.
func (e *Engine) loadJob(ctx context.Context, rec store.Job, incomplete string) (loadedJob, error) {
	raw, err := e.deps.Store.JobNZB(ctx, rec.ID)
	if err != nil {
		// The job came from the queue, so ErrNotFound means its NZB is
		// missing, not the job.
		if errors.Is(err, store.ErrNotFound) || corruptGzip(err) {
			return loadedJob{}, fmt.Errorf("%w: read nzb: %w", ErrJobDamaged, err)
		}
		return loadedJob{}, fmt.Errorf("read nzb: %w", err)
	}
	doc, err := nzb.Parse(bytes.NewReader(raw))
	if err != nil {
		return loadedJob{}, fmt.Errorf("%w: parse nzb: %w", ErrJobDamaged, err)
	}
	files, err := e.deps.Store.JobFiles(ctx, rec.ID)
	if err != nil {
		return loadedJob{}, fmt.Errorf("read files: %w", err)
	}
	post, err := e.postStageOf(ctx, rec)
	if err != nil {
		return loadedJob{}, err
	}
	postRan, err := e.postRanOn(ctx, rec.ID)
	if err != nil {
		return loadedJob{}, err
	}
	var cleared []int
	for i, f := range files {
		// par2 repair renames and rewrites files, so a job in
		// post-processing no longer matches its NZB on disk, nor do the
		// complete files of a job that downloads more recovery blocks
		// (postOwned).
		if post != "" || (postRan && storedComplete(f)) || f.Done.Count() == 0 || onDisk(incomplete, rec.Dir, f.Name, f.FileSize) {
			continue
		}
		e.log.WarnContext(ctx, "file changed on disk, downloading it again", "job", rec.ID, "file", f.Name)
		files[i].Done = store.NewBitmap(f.Segments)
		files[i].Damaged, files[i].FileSize = 0, 0
		cleared = append(cleared, i)
	}
	if rec.State == store.StateDownloading {
		if err := e.deps.Store.SetJobState(ctx, rec.ID, store.StateQueued, ""); err != nil {
			return loadedJob{}, fmt.Errorf("reset state: %w", err)
		}
		rec.State = store.StateQueued
	}
	j, sj, err := buildJob(ctx, rec, doc, files)
	if err != nil {
		return loadedJob{}, fmt.Errorf("%w: %w", ErrJobDamaged, err)
	}
	if rec.State == store.StatePaused && rec.PauseReason != "" {
		// The engine paused this job before the restart. Files missing on
		// disk were reset above, so the job needs no untrusted mark.
		j.pausedReason = rec.PauseReason
		if dir, err := jobPath(incomplete, rec.Dir); err == nil {
			_, err := os.Stat(dir)
			j.folderGone = errors.Is(err, fs.ErrNotExist)
		}
	}
	if post != "" && !j.downloaded() {
		// Its bitmaps say the download is not finished: download first.
		e.log.WarnContext(ctx, "job in post-processing has files left to download", "job", rec.ID)
		post = ""
		if rec.State != store.StatePaused {
			if err := e.deps.Store.SetJobState(ctx, rec.ID, store.StateQueued, ""); err != nil {
				j.cancel()
				return loadedJob{}, fmt.Errorf("reset state: %w", err)
			}
			j.rec.State = store.StateQueued
		}
		// The last stage row must say downloading, or the next start
		// takes the job for one waiting for post-processing again.
		if err := e.deps.Store.StartStage(ctx, rec.ID, store.StateDownloading, time.Now()); err != nil {
			j.cancel()
			return loadedJob{}, fmt.Errorf("save stage: %w", err)
		}
	}
	if postRan {
		for _, f := range j.files {
			f.postOwned = f.complete
		}
	}
	l := loadedJob{job: j, sched: sj, post: post}
	for _, i := range cleared {
		l.cleared.Files = append(l.cleared.Files, store.FileProgress{
			FileID: files[i].ID, Done: files[i].Done, Missing: files[i].Missing, Complete: j.files[i].complete,
		})
	}
	if len(cleared) > 0 {
		l.cleared.Jobs = []store.JobProgress{{JobID: rec.ID, DoneBytes: j.rec.DoneBytes, MissingArticles: j.rec.MissingArticles}}
	}
	return l, nil
}

// saveCleared saves the files whose done bits loadJob cleared, before any
// download begins: a crash then cannot bring the cleared bits back for a
// file that was created again.
func (e *Engine) saveCleared(ctx context.Context, loaded []loadedJob) error {
	var p store.Progress
	for _, l := range loaded {
		p.Files = append(p.Files, l.cleared.Files...)
		p.Jobs = append(p.Jobs, l.cleared.Jobs...)
	}
	if len(p.Files) == 0 {
		return nil
	}
	if err := e.deps.Store.SaveProgress(ctx, p); err != nil {
		return fmt.Errorf("save cleared files: %w", err)
	}
	return nil
}

// corruptGzip reports an error of unpacking the stored, gzip-compressed
// NZB: the data is empty or damaged, which is not a store error.
func corruptGzip(err error) bool {
	var corrupt flate.CorruptInputError
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, gzip.ErrHeader) || errors.Is(err, gzip.ErrChecksum) || errors.As(err, &corrupt)
}

// onDisk reports whether the file of a job exists as a regular file of
// the given size.
func onDisk(incomplete, dir, name string, size int64) bool {
	path, err := jobPath(incomplete, dir)
	// The stored name is a single local path element, sanitized when the
	// job was added. A rule added to nzb.SanitizeFileName later (for
	// example "*" and "?") must not count the file of an older job as
	// gone, so this checks the shape, not the current rule.
	if err != nil || size <= 0 || !singleElement(name) {
		return false
	}
	fi, err := os.Lstat(filepath.Join(path, name))
	return err == nil && fi.Mode().IsRegular() && fi.Size() == size
}

// singleElement reports whether name is one local path element: not
// empty, ".", "..", and without a separator or NUL.
func singleElement(name string) bool {
	return name != "." && filepath.IsLocal(name) && !strings.ContainsAny(name, "/\\\x00")
}
