package engine

// White-box tests of the final review: the bits of a file whose data may
// not be on disk never reach a checkpoint, also when its job is failing
// (doc.go "Resume": "File data is fsynced before its bits are saved").

import (
	"slices"
	"testing"
	"time"

	"downstream/internal/store"
)

// frFileID returns the store id of file name of job id.
func frFileID(t *testing.T, st *store.Store, id, name string) int64 {
	t.Helper()
	return storedFile(t, st, id, name).ID
}

// frBook writes data as the only segment of task tk and books it as done
// and complete without a follow-up: no checkpoint runs, so the bit stays
// unsaved. The caller releases the lease.
func frBook(t *testing.T, e *Engine, tk task, data []byte) (*lease, booking) {
	t.Helper()
	l := unitWrite(t, e, tk, data)
	b := e.account(tk, func() result { return e.sched.complete(tk) }, &delivery{server: "fake", bytes: len(data)})
	return l, b
}

// doc.go "Resume": a bit is saved only after the data behind it was
// fsynced. A file whose fsync and close failed is untrusted (distrust). When
// its job is failing, distrust leaves the job alone (it ends as failed
// anyway) but marks the file; a checkpoint that still runs for the job (one
// whose snapshot was taken before failJob removed the job from the
// scheduler, or a job whose FinishJob is pending) must leave the file's
// bits out. Without that, the file has no writer any more, so nothing is
// fsynced for it and its unsynced bits are saved, as the failed fsync that
// came first is forgotten.
func TestFailingJobsUnsyncedFileBitsAreNotCheckpointed(t *testing.T) {
	e, st := unitEngineWith(t, time.Hour)
	j, tasks := unitTasks(t, e, twoFileNZB, 2)
	ctx := t.Context()
	id := j.rec.ID

	// a is saved normally, so its bit is on disk and in the store.
	unitDeliver(t, e, tasks[0], dataA)
	wantStoredFile(t, st, id, "a.bin", 1, int64(len(dataA)))

	// b is written and booked after the last successful checkpoint.
	lb, booked := frBook(t, e, tasks[1], dataB)
	if !booked.fileDone {
		t.Fatalf("booking %+v, want the file done", booked)
	}
	breakFile(t, lb.writer)

	// The job is failing (failJob sets this; it also removes the job from
	// the scheduler, which a checkpoint with an older snapshot does not see).
	e.mu.Lock()
	j.failure = "A test fails the job."
	e.mu.Unlock()

	// fileDone checkpoints (the fsync of b fails, which distrusts b) and then
	// closes b (which fails again): b is detached from its writer.
	e.fileDone(ctx, booked.job, booked.file, booked.writer)
	e.mu.Lock()
	untrusted, detached := booked.file.untrusted, booked.file.writer == nil
	e.mu.Unlock()
	if !untrusted || !detached {
		t.Fatalf("b untrusted = %v, detached = %v after the failed fsync and close; the test needs both", untrusted, detached)
	}

	// Later checkpoints (the flusher's ticks) must not save b.
	for i := range 2 {
		if err := e.checkpoint(ctx); err != nil {
			t.Logf("checkpoint %d: %v", i, err)
		}
	}
	lb.release()

	wantStoredFile(t, st, id, "b.bin", 0, 0)
	wantStoredFile(t, st, id, "a.bin", 1, int64(len(dataA)))
}

// engine/resume.go collect: for a trusted job that is failing, an untrusted
// file stays out of the saved Progress and is marked dirty again, so it is
// tried at the next checkpoint (ResumeJob's reset, or the end of the job,
// settles it); the other files of the job are saved as before.
func TestCollectLeavesUntrustedFileOfFailingJobOut(t *testing.T) {
	tests := []struct {
		name string
		// failing: the job has j.failure set.
		failing bool
		// untrusted: file b is marked untrusted.
		untrusted bool
		// wantB: the progress of b is saved.
		wantB bool
	}{
		// resume.go collect: "An untrusted file of a trusted job is one distrust
		// left alone because the job is failing".
		{name: "failing job, untrusted file", failing: true, untrusted: true, wantB: false},
		// Controls: the file is saved when nothing is wrong with it.
		{name: "failing job, trusted file", failing: true, untrusted: false, wantB: true},
		{name: "running job, trusted file", failing: false, untrusted: false, wantB: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			e, st := unitEngineWith(t, time.Hour)
			j, tasks := unitTasks(t, e, twoFileNZB, 2)
			id := j.rec.ID
			la, _ := frBook(t, e, tasks[0], dataA)
			lb, _ := frBook(t, e, tasks[1], dataB)
			defer la.release()
			defer lb.release()
			aID, bID := frFileID(t, st, id, "a.bin"), frFileID(t, st, id, "b.bin")

			e.mu.Lock()
			if tc.failing {
				j.failure = "A test fails the job."
			}
			j.files[1].untrusted = tc.untrusted
			snap := e.sched.snapshot()
			p, _ := e.collect(t.Context(), snap, nil)
			e.mu.Unlock()

			if len(snap) != 2 {
				t.Fatalf("scheduler snapshot has %d dirty files, want 2 (a and b)", len(snap))
			}
			var saved []int64
			for _, f := range p.Files {
				saved = append(saved, f.FileID)
			}
			if !slices.Contains(saved, aID) {
				t.Errorf("progress files = %v, want a.bin (%d) in it: a trusted file of the job is saved", saved, aID)
			}
			if got := slices.Contains(saved, bID); got != tc.wantB {
				t.Errorf("progress files = %v: b.bin (%d) saved = %v, want %v", saved, bID, got, tc.wantB)
			}

			// A file left out is dirty again; a saved one is not.
			again := e.sched.snapshot()
			_, bDirty := findProgress(again, id, 1)
			if bDirty == tc.wantB {
				t.Errorf("b.bin dirty again after collect = %v, want %v", bDirty, !tc.wantB)
			}
			if _, aDirty := findProgress(again, id, 0); aDirty {
				t.Errorf("a.bin is dirty again after collect saved it")
			}
		})
	}
}
