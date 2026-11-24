package engine

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
	"time"

	"downstream/internal/store"
)

// createErr wraps errno the way fileWriter.open does when the file cannot
// be created or opened (assembly.go: "%w %s: %w" with errCreate).
func createErr(errno syscall.Errno) error {
	return fmt.Errorf("%w %s: %w", errCreate, "file.bin", &fs.PathError{Op: "openat", Path: "file.bin", Err: errno})
}

// preallocErr wraps errno the way fileWriter.open does when the
// pre-allocation fails.
func preallocErr(errno syscall.Errno) error {
	return fmt.Errorf("%w %s: pre-allocate: %w", errCreate, "file.bin", &fs.PathError{Op: "truncate", Path: "file.bin", Err: errno})
}

// writeErr wraps errno the way fileWriter.write does when WriteAt fails.
func writeErr(errno syscall.Errno) error {
	return fmt.Errorf("write %s at offset %d: %w", "file.bin", 0, &fs.PathError{Op: "write", Path: "file.bin", Err: errno})
}

// worker.go classifyWrite; doc.go "End of a download": "A file that cannot
// be created because of its name (ENAMETOOLONG, EINVAL, EILSEQ, EISDIR,
// ENOTDIR, EFBIG) fails only its job ... Every other create, open or write
// error (ENOSPC, EDQUOT, EROFS, EACCES, EIO, ESTALE, ...) is a disk
// problem".
func TestClassifyWrite(t *testing.T) {
	live := context.Background()
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()

	type tc struct {
		name string
		ctx  context.Context
		err  error
		want outcome
	}
	var tests []tc

	nameErrnos := []syscall.Errno{syscall.ENAMETOOLONG, syscall.EINVAL, syscall.EILSEQ, syscall.EISDIR, syscall.ENOTDIR, syscall.EFBIG}
	for _, e := range nameErrnos {
		tests = append(tests,
			tc{"create " + e.Error(), live, createErr(e), outcomeFileFailed},
			// The name errnos only count when creating the file: on the
			// write path the file exists, so they are disk problems.
			tc{"write " + e.Error(), live, writeErr(e), outcomeDiskFull},
			tc{"bare " + e.Error(), live, e, outcomeDiskFull},
		)
	}
	tests = append(tests, tc{"pre-allocate EFBIG", live, preallocErr(syscall.EFBIG), outcomeFileFailed})

	diskErrnos := []syscall.Errno{syscall.EACCES, syscall.EIO, syscall.ESTALE, syscall.ENOSPC, syscall.EDQUOT, syscall.EROFS}
	for _, e := range diskErrnos {
		tests = append(tests,
			tc{"create " + e.Error(), live, createErr(e), outcomeDiskFull},
			tc{"pre-allocate " + e.Error(), live, preallocErr(e), outcomeDiskFull},
			tc{"write " + e.Error(), live, writeErr(e), outcomeDiskFull},
		)
	}

	tests = append(tests,
		// outcomeMiss: "a part that does not fit the file".
		tc{"bad part", live, fmt.Errorf("%w: size above the cap", errBadPart), outcomeMiss},
		// A cancelled fetch is retried, whatever the error says.
		tc{"cancelled with a name error", cancelled, createErr(syscall.ENAMETOOLONG), outcomeRetry},
		tc{"cancelled with a disk error", cancelled, writeErr(syscall.ENOSPC), outcomeRetry},
		tc{"cancelled with a bad part", cancelled, errBadPart, outcomeRetry},
		// Contract (round 4): the job directory vanished under the
		// writer; it is reopened and the segment retried.
		tc{"create ENOENT", live, createErr(syscall.ENOENT), outcomeRetry},
	)

	for _, c := range tests {
		t.Run(c.name, func(t *testing.T) {
			if got := classifyWrite(c.ctx, c.err); got != c.want {
				t.Errorf("classifyWrite(%v) = %s, want %s", c.err, outcomeName(got), outcomeName(c.want))
			}
		})
	}
}

// twoFileNZB is an NZB of two files with one segment each. No server
// holds the articles; the test drives the scheduler itself.
const twoFileNZB = `<?xml version="1.0" encoding="UTF-8"?>
<nzb xmlns="http://www.newzbin.com/DTD/2003/nzb">
  <file poster="p@example.com" date="1700000000" subject="&quot;a.bin&quot; yEnc (1/1)">
    <groups><group>alt.binaries.test</group></groups>
    <segments><segment bytes="1000" number="1">a1@test.example</segment></segments>
  </file>
  <file poster="p@example.com" date="1700000000" subject="&quot;b.bin&quot; yEnc (1/1)">
    <groups><group>alt.binaries.test</group></groups>
    <segments><segment bytes="2000" number="1">b1@test.example</segment></segments>
  </file>
</nzb>
`

// unitEngine runs an engine on a fresh store without news servers and
// stops it when the test ends.
func unitEngine(t *testing.T) (*Engine, *store.Store) {
	t.Helper()
	return unitEngineWith(t, 50*time.Millisecond)
}

// unitEngineWith is unitEngine with the given flush interval.
func unitEngineWith(t *testing.T, flush time.Duration) (*Engine, *store.Store) {
	t.Helper()
	e, st, _ := unitEngineStoppable(t, flush)
	return e, st
}

// unitEngineStoppable is unitEngineWith that also returns a function that
// stops the engine and waits for Run; it fails the test when Run returns
// an error. The store stays open until the test ends. Calling stop more
// than once is safe.
func unitEngineStoppable(t *testing.T, flush time.Duration) (*Engine, *store.Store, func()) {
	t.Helper()
	root := t.TempDir()
	st, err := store.Open(t.Context(), filepath.Join(root, "downstream.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	if err := st.SetPaths(t.Context(), store.Paths{
		Incomplete: filepath.Join(root, "incomplete"),
		Completed:  filepath.Join(root, "complete"),
	}); err != nil {
		t.Fatalf("store.SetPaths: %v", err)
	}
	dataDir := filepath.Join(root, "data")
	if err := os.MkdirAll(dataDir, 0o750); err != nil {
		t.Fatal(err)
	}
	e := New(Deps{
		Store:         st,
		Logger:        slog.New(slog.NewTextHandler(io.Discard, nil)),
		DataDir:       dataDir,
		FlushInterval: flush,
	})

	ctx, cancel := context.WithCancel(context.Background())
	exited := make(chan error, 1)
	go func() { exited <- e.Run(ctx) }()
	stop := sync.OnceFunc(func() {
		cancel()
		select {
		case err := <-exited:
			if err != nil {
				t.Errorf("Run: %v", err)
			}
		case <-time.After(20 * time.Second):
			t.Error("Run did not return after cancel")
		}
	})
	t.Cleanup(func() {
		stop()
		if err := st.Close(); err != nil {
			t.Errorf("store.Close: %v", err)
		}
	})

	deadline := time.Now().Add(testTimeout)
	for {
		e.mu.Lock()
		running := e.run != nil
		e.mu.Unlock()
		if running {
			return e, st, stop
		}
		if time.Now().After(deadline) {
			t.Fatal("engine did not start")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// doc.go "End of a download": "The scheduler's JobDone is authoritative:
// when it arrives while another worker has not yet recorded its file as
// complete, the job is finished as soon as that happens." The job must
// finish exactly once in either order of the two settle calls.
func TestSettleJobDoneOrdering(t *testing.T) {
	tests := []struct {
		name string
		// jobDoneFirst settles the result carrying JobDone before the
		// other worker's FileDone.
		jobDoneFirst bool
	}{
		{"JobDone settled before the other file is recorded", true},
		{"JobDone settled last", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			e, st := unitEngine(t)
			events, unsubscribe := e.Subscribe()
			defer unsubscribe()

			jv, err := e.AddNZB(t.Context(), AddRequest{Name: "ordering", Data: []byte(twoFileNZB)})
			if err != nil {
				t.Fatalf("AddNZB: %v", err)
			}

			// A server only this test takes segments for: the engine has
			// no runner for it.
			e.sched.setServers([]schedServer{{ID: "fake", Priority: 0}})
			ta := mustNext(t, e.sched, "fake")
			tb := mustNext(t, e.sched, "fake")
			if ta.Job != jv.ID || tb.Job != jv.ID || ta.File == tb.File {
				t.Fatalf("tasks %+v and %+v, want one segment of each file of job %s", refOf(ta), refOf(tb), jv.ID)
			}
			ra := e.sched.complete(ta)
			rb := e.sched.complete(tb)
			if ra != (result{FileDone: true}) || rb != (result{FileDone: true, JobDone: true}) {
				t.Fatalf("scheduler results %+v and %+v, want FileDone, then FileDone and JobDone", ra, rb)
			}

			first, second := struct {
				t task
				r result
			}{tb, rb}, struct {
				t task
				r result
			}{ta, ra}
			if !tc.jobDoneFirst {
				first, second = second, first
			}
			e.settle(t.Context(), first.t, func() result { return first.r }, &delivery{server: "fake", bytes: 1000})
			e.settle(t.Context(), second.t, func() result { return second.r }, &delivery{server: "fake", bytes: 1000})

			rec, err := st.Job(t.Context(), jv.ID)
			if err != nil {
				t.Fatalf("store.Job: %v", err)
			}
			if rec.State != store.StateCompleted {
				t.Fatalf("job state = %s, want %s once both results are settled", rec.State, store.StateCompleted)
			}

			// Settling again (a stray duplicate) must not finish it twice.
			e.settle(t.Context(), second.t, func() result { return second.r }, &delivery{server: "fake", bytes: 1000})

			removed, history := 0, 0
			timeout := time.After(500 * time.Millisecond)
			for done := false; !done; {
				select {
				case ev, ok := <-events:
					if !ok {
						t.Fatal("event subscription closed")
					}
					switch ev.Type {
					case EventJobRemoved:
						if ev.Data.(JobRemoved).ID == jv.ID {
							removed++
						}
					case EventHistoryAdded:
						if ev.Data.(store.HistoryEntry).JobID == jv.ID {
							history++
						}
					}
				case <-timeout:
					done = true
				}
			}
			if removed != 1 || history != 1 {
				t.Fatalf("job.removed published %d times and history.added %d times, want 1 each", removed, history)
			}
			q, err := e.Queue(t.Context())
			if err != nil {
				t.Fatalf("Queue: %v", err)
			}
			for _, j := range q.Jobs {
				if j.ID == jv.ID {
					t.Fatalf("job %s still in the queue: %+v", jv.ID, j)
				}
			}
		})
	}
}
