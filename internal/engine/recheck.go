package engine

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// A job directory or file can be removed while the engine writes to it.
// Writes to a file that is still open then go to an unlinked inode and
// succeed, so the engine checks that every open file it saves bits for is
// still at its path (recheckLost, from the checkpoint), and treats ENOENT
// on create as a vanished directory (dirGone). Either way recheckFiles
// closes the job's files and clears the done bits of those whose data is
// gone (doc.go "End of a download").

// completeCurrent reports a written segment to the scheduler, unless the
// file it was written to was closed for a recheck meanwhile: then the data
// may be lost, and it reports false so the caller requeues the segment.
func (e *Engine) completeCurrent(t task, l *lease) (result, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if l.file.writer != l.writer {
		return result{}, false
	}
	return e.sched.complete(t), true
}

// dirGone rechecks the files of a job whose directory vanished, unless
// another worker already did (the file's writer was replaced).
func (e *Engine) dirGone(l *lease) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.jobs[l.job.rec.ID] == l.job && l.file.writer == l.writer {
		e.recheckFiles(l.job)
	}
}

// recheckLost checks that the open files of a snapshot are still at their
// path and rechecks the jobs where one is not. It returns the files whose
// done bits were cleared: the snapshot's copies of their bits are stale.
// The caller holds e.mu.
func (e *Engine) recheckLost(snap []fileProgress) map[*jobFile]bool {
	stale := map[*jobFile]bool{}
	checked := map[*job]bool{}
	for _, fp := range snap {
		j, ok := e.jobs[fp.Job]
		if !ok || checked[j] {
			continue
		}
		f := j.files[fp.File]
		if f.writer == nil || e.linked(j, f) {
			continue
		}
		checked[j] = true
		for _, i := range e.recheckFiles(j) {
			stale[j.files[i]] = true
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

// recheckFiles closes the job's files and its directory, so the next
// write opens them again (and creates the directory), and clears the done
// bits of every file whose data is no longer on disk, so those segments
// are downloaded again. It returns the indexes of those files. The caller
// holds e.mu.
func (e *Engine) recheckFiles(j *job) []int {
	e.closeFiles(j)
	dir, err := jobPath(e.paths.Incomplete, j.rec.Dir)
	if err != nil {
		return nil
	}
	var lost []int
	for i, f := range j.files {
		if !fileGone(filepath.Join(dir, f.name), f.knownSize) {
			continue
		}
		if e.sched.resetFile(j.rec.ID, i) == 0 {
			continue // nothing was written to it
		}
		j.rec.DoneBytes -= f.doneBytes
		f.doneBytes, f.damaged, f.complete = 0, 0, false
		lost = append(lost, i)
		e.log.Warn("file removed during the download, downloading it again", "job", j.rec.ID, "file", f.name)
	}
	return lost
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
