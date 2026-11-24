package engine

// White-box tests for the recovery path of files whose data on disk can no
// longer be trusted (doc.go "End of a download"): the job is paused with
// a warning, and ResumeJob downloads the affected files again.

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"downstream/internal/store"
	"downstream/internal/yenc"
)

// unitTasks adds nzb to the running engine e and hands out every segment
// of the new job to the fake server "fake", in order.
func unitTasks(t *testing.T, e *Engine, nzb string, n int) (*job, []task) {
	t.Helper()
	jv, err := e.AddNZB(t.Context(), AddRequest{Data: []byte(nzb)})
	if err != nil {
		t.Fatalf("AddNZB: %v", err)
	}
	e.sched.setServers([]schedServer{{ID: "fake", Priority: 0}})
	tasks := make([]task, n)
	for i := range tasks {
		tasks[i] = mustNext(t, e.sched, "fake")
	}
	e.mu.Lock()
	j := e.jobs[jv.ID]
	e.mu.Unlock()
	if j == nil {
		t.Fatalf("job %s not in the engine", jv.ID)
	}
	return j, tasks
}

// unitWrite does what a worker does for task tk up to the write: it takes
// the lease and writes data as the decoded part of the task's segment,
// which covers the whole file.
func unitWrite(t *testing.T, e *Engine, tk task, data []byte) *lease {
	t.Helper()
	l, err := e.acquire(t.Context(), tk)
	if err != nil {
		t.Fatalf("acquire %+v: %v", tk, err)
	}
	n := int64(len(data))
	part := yenc.Part{Data: data, Begin: 0, End: n, FileSize: n, Size: n}
	if err := l.writer.write(part, tk.Seg); err != nil {
		t.Fatalf("write %+v: %v", tk, err)
	}
	return l
}

// unitDeliver does everything a worker does for a segment it fetched:
// write, book and follow up, release.
func unitDeliver(t *testing.T, e *Engine, tk task, data []byte) {
	t.Helper()
	l := unitWrite(t, e, tk, data)
	e.settle(t.Context(), tk, func() result { return e.sched.complete(tk) }, &delivery{server: "fake", bytes: len(data)})
	l.release()
}

// breakFile closes the os.File under w behind its back, so every later
// fsync and close of w fails as on a broken disk.
func breakFile(t *testing.T, w *fileWriter) {
	t.Helper()
	w.mu.Lock()
	f := w.f
	w.mu.Unlock()
	if f == nil {
		t.Fatal("the writer has no open file to break")
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close the file under the writer: %v", err)
	}
}

// repairFile gives w a working file again, opened from path. A later
// fsync on it succeeds, as an fsync retry on Linux does after the kernel
// dropped the pages of a failed one.
func repairFile(t *testing.T, w *fileWriter, path string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		t.Fatalf("reopen %s: %v", path, err)
	}
	w.mu.Lock()
	w.f = f
	w.mu.Unlock()
	t.Cleanup(func() { _ = f.Close() }) // a second close is harmless
}

// unitFilePath returns the path of file name of job j.
func unitFilePath(t *testing.T, e *Engine, j *job, name string) string {
	t.Helper()
	e.mu.Lock()
	incomplete, dir := e.paths.Incomplete, j.rec.Dir
	e.mu.Unlock()
	path, err := jobPath(incomplete, dir)
	if err != nil {
		t.Fatalf("jobPath: %v", err)
	}
	return filepath.Join(path, name)
}

// storedFile returns the stored file name of job id.
func storedFile(t *testing.T, st *store.Store, id, name string) store.JobFile {
	t.Helper()
	files, err := st.JobFiles(t.Context(), id)
	if err != nil {
		t.Fatalf("store.JobFiles: %v", err)
	}
	for _, f := range files {
		if f.Name == name {
			return f
		}
	}
	t.Fatalf("job %s has no stored file %s", id, name)
	return store.JobFile{}
}

// wantStoredFile checks the stored done bits and size of a file.
func wantStoredFile(t *testing.T, st *store.Store, id, name string, doneBits int, size int64) {
	t.Helper()
	f := storedFile(t, st, id, name)
	if got := f.Done.Count(); got != doneBits {
		t.Errorf("stored %s has %d done bits, want %d", name, got, doneBits)
	}
	if f.FileSize != size {
		t.Errorf("stored %s has FileSize %d, want %d", name, f.FileSize, size)
	}
}

// wantPausedWithWarning checks that job id is stored as paused, is still
// in the queue and has a warning in its log.
func wantPausedWithWarning(t *testing.T, st *store.Store, id string) {
	t.Helper()
	rec, err := st.Job(t.Context(), id)
	if err != nil {
		t.Fatalf("store.Job: %v", err)
	}
	if rec.State != store.StatePaused || rec.Position < 0 {
		t.Errorf("job is %q at position %d, want paused in the queue", rec.State, rec.Position)
	}
	log, err := st.JobLog(t.Context(), id)
	if err != nil {
		t.Fatalf("store.JobLog: %v", err)
	}
	for _, l := range log {
		if l.Level == "warn" && l.Message != "" {
			return
		}
	}
	t.Errorf("job log %+v has no warning that says why the job paused", log)
}

var (
	dataA = []byte("the decoded data of a.bin, written in one segment")
	dataB = []byte("the decoded data of b.bin, also in one segment, a little longer")
)

// doc.go "End of a download": a file whose close fails while its job
// finishes may not have its data on disk. The job must not end as
// "completed": it pauses with a warning, and ResumeJob downloads the file
// again (ROADMAP M3, carried over: lostOnDisk ignored unsynced).
func TestFinishWithFailedCloseResetsFile(t *testing.T) {
	e, st := unitEngineWith(t, time.Hour)
	j, tasks := unitTasks(t, e, twoFileNZB, 2)
	ctx := t.Context()

	unitDeliver(t, e, tasks[0], dataA)

	// b is written and booked; its bit is saved. Another worker finishes
	// the job before b's own fileDone runs, and closing b fails.
	lb := unitWrite(t, e, tasks[1], dataB)
	booked := e.account(tasks[1], func() result { return e.sched.complete(tasks[1]) }, &delivery{server: "fake", bytes: len(dataB)})
	if !booked.finish || !booked.fileDone {
		t.Fatalf("booking %+v, want the file and the job done", booked)
	}
	if err := e.checkpoint(ctx); err != nil {
		t.Fatalf("checkpoint: %v", err)
	}
	breakFile(t, lb.writer)
	e.finishDownload(ctx, j)
	booked.finish = false
	e.followUp(ctx, booked) // b's late fileDone
	lb.release()

	wantPausedWithWarning(t, st, j.rec.ID)

	if err := e.ResumeJob(ctx, j.rec.ID); err != nil {
		t.Fatalf("ResumeJob: %v", err)
	}
	wantStoredFile(t, st, j.rec.ID, "a.bin", 1, int64(len(dataA)))
	wantStoredFile(t, st, j.rec.ID, "b.bin", 0, 0)
	if rec, err := st.Job(ctx, j.rec.ID); err != nil || rec.State != store.StateQueued {
		t.Errorf("job after ResumeJob = %q, %v; want queued", rec.State, err)
	}
	// A file that cannot be closed also pauses the queue with the disk
	// warning (doc.go "End of a download"). Once the queue is resumed,
	// b's segment is handed out again.
	if s := e.Status(); !s.Paused || !hasWarning(s, WarnDiskFull) {
		t.Errorf("status = paused %v, warnings %+v; want the queue paused with %s", s.Paused, s.Warnings, WarnDiskFull)
	}
	if err := e.SetPaused(ctx, false); err != nil {
		t.Fatalf("SetPaused(false): %v", err)
	}
	if got := refOf(mustNext(t, e.sched, "fake")); got != refOf(tasks[1]) {
		t.Errorf("next task after the reset = %+v, want b's segment %+v", got, refOf(tasks[1]))
	}
}

// doc.go "Resume": after a failed fsync the kernel may have dropped the
// dirty pages, and a retry can report success for data that is not on
// disk. A failed checkpoint fsync is treated like a failed close: the bits
// of that file are never saved after it, the job pauses with a warning,
// and the queue pauses with the disk warning.
func TestFailedSyncIsNeverRetriedIntoSavedBits(t *testing.T) {
	e, st, stop := unitEngineStoppable(t, time.Hour)
	j, tasks := unitTasks(t, e, twoFileNZB, 2)
	ctx := t.Context()

	unitDeliver(t, e, tasks[0], dataA)
	lb := unitWrite(t, e, tasks[1], dataB)
	e.account(tasks[1], func() result { return e.sched.complete(tasks[1]) }, &delivery{server: "fake", bytes: len(dataB)})

	breakFile(t, lb.writer)
	if err := e.checkpoint(ctx); err == nil {
		t.Fatal("checkpoint with a failing fsync returned nil")
	}
	repairFile(t, lb.writer, unitFilePath(t, e, j, "b.bin"))
	if err := e.checkpoint(ctx); err != nil {
		t.Logf("second checkpoint: %v", err)
	}
	lb.release()

	wantStoredFile(t, st, j.rec.ID, "b.bin", 0, 0)
	wantStoredFile(t, st, j.rec.ID, "a.bin", 1, int64(len(dataA)))
	wantPausedWithWarning(t, st, j.rec.ID)
	if s := e.Status(); !s.Paused || !hasWarning(s, WarnDiskFull) {
		t.Errorf("status = paused %v, warnings %+v; want the queue paused with %s", s.Paused, s.Warnings, WarnDiskFull)
	}

	stop()
	wantStoredFile(t, st, j.rec.ID, "b.bin", 0, 0)
	if rec, err := st.Job(ctx, j.rec.ID); err != nil || rec.State != store.StatePaused {
		t.Errorf("job after the stop = %q, %v; want paused", rec.State, err)
	}
}

// ROADMAP M3, carried over: a file replaced by a same-size copy at the
// moment it completes, after fileDone closed it, is not trusted when the
// job finishes. The job pauses instead of completing, and stopping the
// engine saves the reset, so a restart cannot bring the old bits back.
func TestReplacedFileAtFinishIsReset(t *testing.T) {
	e, st, stop := unitEngineStoppable(t, time.Hour)
	j, tasks := unitTasks(t, e, twoFileNZB, 2)
	ctx := t.Context()

	unitDeliver(t, e, tasks[0], dataA)
	lb := unitWrite(t, e, tasks[1], dataB)
	booked := e.account(tasks[1], func() result { return e.sched.complete(tasks[1]) }, &delivery{server: "fake", bytes: len(dataB)})
	e.fileDone(ctx, booked.job, booked.file, booked.writer)
	wantStoredFile(t, st, j.rec.ID, "b.bin", 1, int64(len(dataB)))

	// Same size, other content, another inode.
	path := unitFilePath(t, e, j, "b.bin")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, make([]byte, len(dataB)), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, path); err != nil {
		t.Fatal(err)
	}
	e.finishDownload(ctx, j)
	lb.release()

	wantPausedWithWarning(t, st, j.rec.ID)
	stop()
	wantStoredFile(t, st, j.rec.ID, "b.bin", 0, 0)
	wantStoredFile(t, st, j.rec.ID, "a.bin", 1, int64(len(dataA)))
}

// A resume that resets nothing, for a job whose JobDone was reported while
// it was paused for a reset, finishes the job (unhold: "the scheduler
// reported JobDone during the hold"). ResumeJob saves the reset with the
// checkpoint mutex held; finishing must not take it again, or the engine
// and its shutdown hang.
func TestResumeThatResetsNothingFinishesJob(t *testing.T) {
	e, st := unitEngineWith(t, time.Hour)
	events, unsubscribe := e.Subscribe()
	defer unsubscribe()
	j, tasks := unitTasks(t, e, twoFileNZB, 2)
	ctx := t.Context()
	ra := e.sched.complete(tasks[0])
	rb := e.sched.complete(tasks[1])
	if !rb.JobDone {
		t.Fatalf("scheduler results %+v and %+v, want JobDone on the second", ra, rb)
	}

	// The job was paused for a reset (a checkpoint found a file replaced,
	// for example); its workers book their results afterwards.
	e.mu.Lock()
	e.distrust(ctx, j, nil, "A test distrusts the job.")
	e.mu.Unlock()
	d := &delivery{server: "fake", bytes: 1000}
	returnsWithin(t, "settle while paused for a reset", 5*time.Second, func() {
		e.settle(ctx, tasks[0], func() result { return ra }, d)
		e.settle(ctx, tasks[1], func() result { return rb }, d)
	})
	wantPausedWithWarning(t, st, j.rec.ID)

	// No file has data on disk, so the resume resets nothing.
	returnsWithin(t, "ResumeJob", 5*time.Second, func() {
		if err := e.ResumeJob(ctx, j.rec.ID); err != nil {
			t.Errorf("ResumeJob: %v", err)
		}
	})
	rec, err := st.Job(ctx, j.rec.ID)
	if err != nil {
		t.Fatalf("store.Job: %v", err)
	}
	if rec.State != store.StateCompleted {
		t.Fatalf("job state after the resume = %s, want %s", rec.State, store.StateCompleted)
	}
	timeout := time.After(5 * time.Second)
	for removed := false; !removed; {
		select {
		case ev, ok := <-events:
			if !ok {
				t.Fatal("event subscription closed")
			}
			if r, isRemoved := ev.Data.(JobRemoved); isRemoved && r.ID == j.rec.ID {
				removed = true
			}
		case <-timeout:
			t.Fatal("no job.removed for the resumed job within 5 s")
		}
	}

	// Shutdown takes the checkpoint mutex once more.
	cctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	returnsWithin(t, "a second checkpoint", 5*time.Second, func() {
		if err := e.checkpoint(cctx); err != nil {
			t.Errorf("checkpoint: %v", err)
		}
	})
}

// hasWarning reports whether s carries a warning of kind.
func hasWarning(s StatusView, kind WarningKind) bool {
	for _, w := range s.Warnings {
		if w.Kind == kind {
			return true
		}
	}
	return false
}

// oneFileTwoSegs is an NZB of one file with two segments.
const oneFileTwoSegs = `<?xml version="1.0" encoding="UTF-8"?>
<nzb xmlns="http://www.newzbin.com/DTD/2003/nzb">
  <file poster="p@example.com" date="1700000000" subject="&quot;c.bin&quot; yEnc (1/2)">
    <groups><group>alt.binaries.test</group></groups>
    <segments>
      <segment bytes="1000" number="1">c1@test.example</segment>
      <segment bytes="1000" number="2">c2@test.example</segment>
    </segments>
  </file>
</nzb>
`

// halfPart is half h (0 or 1) of a 2*n byte file.
func halfPart(h int, n int64) yenc.Part {
	data := make([]byte, n)
	for i := range data {
		data[i] = byte(h + 1)
	}
	return yenc.Part{Data: data, Begin: int64(h) * n, End: int64(h+1) * n, FileSize: 2 * n, Size: n}
}

// A file with done segments whose writer was closed (a reset of another
// file, a failed DeleteJob, a restart) can vanish or be replaced before the
// job writes to it again. The next write must not create a new,
// zero-filled file under the old done bits, nor write into a file that
// was replaced or overwritten meanwhile: it fails like a vanished job
// directory, which distrusts the job.
func TestReopenedFileMustBeTheOneWritten(t *testing.T) {
	const n = 100
	tests := []struct {
		name   string
		change func(t *testing.T, path string)
		// wantWriteErr: the write after the change fails as a lost file.
		wantWriteErr bool
	}{
		{"removed", func(t *testing.T, path string) {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
		}, true},
		{"folder removed", func(t *testing.T, path string) {
			if err := os.RemoveAll(filepath.Dir(path)); err != nil {
				t.Fatal(err)
			}
		}, true},
		{"resized", func(t *testing.T, path string) {
			if err := os.Truncate(path, 3*n); err != nil {
				t.Fatal(err)
			}
		}, true},
		{"overwritten in place, same size", func(t *testing.T, path string) {
			if err := os.WriteFile(path, make([]byte, 2*n), 0o640); err != nil {
				t.Fatal(err)
			}
			// Coarse timestamps must not hide the change.
			later := time.Now().Add(time.Hour)
			if err := os.Chtimes(path, later, later); err != nil {
				t.Fatal(err)
			}
		}, true},
		{"replaced, same size", func(t *testing.T, path string) {
			tmp := path + ".tmp"
			if err := os.WriteFile(tmp, make([]byte, 2*n), 0o640); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(tmp, path); err != nil {
				t.Fatal(err)
			}
		}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			e, _ := unitEngineWith(t, time.Hour)
			j, tasks := unitTasks(t, e, oneFileTwoSegs, 2)
			ctx := t.Context()

			l, err := e.acquire(ctx, tasks[0])
			if err != nil {
				t.Fatalf("acquire: %v", err)
			}
			if err := l.writer.write(halfPart(0, n), 0); err != nil {
				t.Fatalf("write: %v", err)
			}
			e.settle(ctx, tasks[0], func() result { return e.sched.complete(tasks[0]) }, &delivery{server: "fake", bytes: n})
			l.release()

			e.mu.Lock()
			f := j.files[0]
			if err := closeFile(f); err != nil {
				e.mu.Unlock()
				t.Fatalf("closeFile: %v", err)
			}
			if err := closeRoot(j); err != nil {
				e.mu.Unlock()
				t.Fatalf("closeRoot: %v", err)
			}
			e.mu.Unlock()
			path := unitFilePath(t, e, j, "c.bin")
			tc.change(t, path)
			_, statErr := os.Stat(path)
			gone := errors.Is(statErr, fs.ErrNotExist)

			l, err = e.acquire(ctx, tasks[1])
			if err != nil {
				t.Fatalf("acquire after the change: %v", err)
			}
			werr := l.writer.write(halfPart(1, n), 1)
			l.release()
			if tc.wantWriteErr {
				if werr == nil || !fileLost(werr) || classifyWrite(ctx, werr) != outcomeRetry {
					t.Fatalf("write after the change = %v; want an error that marks the file lost and retries", werr)
				}
				if _, err := os.Stat(path); gone && err == nil {
					t.Errorf("the write re-created %s under the old done bits", path)
				}
				return
			}
			if werr != nil {
				t.Fatalf("write after the change: %v", werr)
			}
			e.mu.Lock()
			ok := e.intact(j, f)
			e.mu.Unlock()
			if ok {
				t.Error("intact = true for a file replaced while it was closed")
			}
		})
	}
}

// A file that was open without done segments when its job was reset (its
// first segment was still in flight) is created again afterwards. That is
// not a change of a file this run wrote: once a segment of the new file is
// done, the file is intact.
func TestFileWithoutDoneSegmentsMayBeCreatedAgain(t *testing.T) {
	const n = 100
	e, _ := unitEngineWith(t, time.Hour)
	j, tasks := unitTasks(t, e, oneFileTwoSegs, 2)
	ctx := t.Context()

	l, err := e.acquire(ctx, tasks[0])
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	if err := l.writer.write(halfPart(0, n), 0); err != nil {
		t.Fatalf("write: %v", err)
	}
	l.release() // not booked: the fetch was cancelled by a hold
	e.mu.Lock()
	f := j.files[0]
	if err := closeFile(f); err != nil {
		e.mu.Unlock()
		t.Fatalf("closeFile: %v", err)
	}
	e.mu.Unlock()
	if err := os.Remove(unitFilePath(t, e, j, "c.bin")); err != nil {
		t.Fatal(err)
	}

	l, err = e.acquire(ctx, tasks[0])
	if err != nil {
		t.Fatalf("acquire again: %v", err)
	}
	if err := l.writer.write(halfPart(0, n), 0); err != nil {
		t.Fatalf("write again: %v", err)
	}
	e.settle(ctx, tasks[0], func() result { return e.sched.complete(tasks[0]) }, &delivery{server: "fake", bytes: n})
	l.release()
	e.mu.Lock()
	ok := e.intact(j, f)
	e.mu.Unlock()
	if !ok {
		t.Error("intact = false for a file created again before any of its segments was done")
	}
}
