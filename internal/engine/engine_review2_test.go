package engine_test

// End-to-end regression tests for the findings of the second M2 code
// review. The contract changes are in e5f5858: doc.go ("Failover", "End of
// a download"), assembly.go (newFileWriter's size cap) and commands.go
// (DeleteJob, ReloadServers).

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"downstream/internal/engine"
	"downstream/internal/nntp/nntptest"
	"downstream/internal/store"
)

// doc.go "End of a download": every create, open or write error that is
// not about the file's name (EACCES here) is a disk problem: the queue
// pauses with WarnDiskFull, so a broken mount never drains the queue into
// the history.
func TestE2EDiskProblemPausesQueue(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	tests := []struct {
		name string
		// block makes the download folders unwritable and returns the
		// function that undoes it.
		block func(t *testing.T, env *e2eEnv, ids []string) func()
	}{
		{
			// The file cannot be created inside an existing job directory.
			name: "job directories not writable",
			block: func(t *testing.T, env *e2eEnv, ids []string) func() {
				var dirs []string
				for _, id := range ids {
					dir := filepath.Join(env.paths.Incomplete, env.job(t, id).Dir)
					if err := os.MkdirAll(dir, 0o750); err != nil {
						t.Fatalf("create job dir: %v", err)
					}
					dirs = append(dirs, dir)
				}
				return e2eReadOnly(t, dirs...)
			},
		},
		{
			// The job directory cannot be created.
			name: "incomplete folder not writable",
			block: func(t *testing.T, env *e2eEnv, _ []string) func() {
				if err := os.MkdirAll(env.paths.Incomplete, 0o750); err != nil {
					t.Fatalf("create incomplete dir: %v", err)
				}
				return e2eReadOnly(t, env.paths.Incomplete)
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := e2eNewEnv(t)
			a := e2eNewFile("a.bin", 60_000, 10_000, 501)
			b := e2eNewFile("b.bin", 60_000, 10_000, 502)
			srv := e2eFakeServer(t, nntptest.Config{}, a, b)
			env.addServer(t, srv, "Primary", 0, 2)

			adder := env.newEngine(nil)
			ja := e2eAdd(t, adder, engine.AddRequest{Data: e2eNZB(t, "A", a)})
			jb := e2eAdd(t, adder, engine.AddRequest{Data: e2eNZB(t, "B", b)})
			ids := []string{ja.ID, jb.ID}
			restore := tc.block(t, env, ids)

			r := env.start(t)
			noJobEnded := func() {
				t.Helper()
				for _, id := range ids {
					if j := env.job(t, id); e2eTerminal(j.State) || j.Position < 0 {
						t.Fatalf("job %s ended %q (reason %q) on a disk problem, want the queue paused instead", id, j.State, j.FailureReason)
					}
				}
			}
			e2eWait(t, r, 10*time.Second, "the queue to pause with a disk warning", func() (bool, string) {
				noJobEnded()
				st := r.eng.Status()
				return st.Paused && e2eQueue(t, r).Paused && e2eHasWarning(st, engine.WarnDiskFull, ""),
					fmt.Sprintf("paused %v, warnings %+v", st.Paused, st.Warnings)
			})
			time.Sleep(300 * time.Millisecond)
			noJobEnded()

			restore()
			e2eMust(t, r, "SetPaused(false)", func() error { return r.eng.SetPaused(t.Context(), false) })
			env.waitCompleted(t, r, ja.ID)
			env.waitCompleted(t, r, jb.ID)
			env.assertFile(t, ja.ID, a)
			env.assertFile(t, jb.ID, b)
			if st := r.eng.Status(); e2eHasWarning(st, engine.WarnDiskFull, "") || st.Paused {
				t.Errorf("after resuming: paused %v, warnings %+v; want neither", st.Paused, st.Warnings)
			}
		})
	}
}

// e2eReadOnly makes dirs read-only (0555) and returns a function that
// makes them writable again; t.Cleanup also does, so the temp dir can be
// removed.
func e2eReadOnly(t *testing.T, dirs ...string) func() {
	t.Helper()
	for _, d := range dirs {
		if err := os.Chmod(d, 0o555); err != nil {
			t.Fatalf("chmod %s: %v", d, err)
		}
	}
	restore := func() {
		for _, d := range dirs {
			_ = os.Chmod(d, 0o750)
		}
	}
	t.Cleanup(restore)
	return restore
}

// doc.go "End of a download": a FinishJob that fails is retried on the
// next flusher tick; such a job has already left the scheduler. Another
// job keeps downloading and finishing meanwhile, and the engine stops
// cleanly.
func TestE2EFinishRetryWhileAnotherJobRuns(t *testing.T) {
	env := e2eNewEnv(t)
	a := e2eNewFile("a.bin", 30_000, 10_000, 511)
	b := e2eNewFile("b.bin", 400_000, 4_000, 512)
	srv := e2eFakeServer(t, nntptest.Config{Delay: 10 * time.Millisecond}, a, b)
	env.addServer(t, srv, "Primary", 0, 2)

	adder := env.newEngine(nil)
	ja := e2eAdd(t, adder, engine.AddRequest{Data: e2eNZB(t, "A", a)})
	jb := e2eAdd(t, adder, engine.AddRequest{Data: e2eNZB(t, "B", b)})
	env.rawExec(t, fmt.Sprintf(`CREATE TRIGGER e2e_block_a BEFORE INSERT ON history WHEN NEW.job_id = '%s'
		BEGIN SELECT RAISE(ABORT, 'e2e: history of A blocked'); END`, ja.ID))

	r := env.start(t)
	evs := e2eSubscribe(t, r.eng, nil)
	e2eWait(t, r, e2eWaitTimeout, "every segment of A to be saved", func() (bool, string) {
		n := env.doneBits(t, ja.ID)
		return n == a.segments(), fmt.Sprintf("%d of %d done bits", n, a.segments())
	})
	if j := env.job(t, jb.ID); e2eTerminal(j.State) {
		t.Fatalf("job B finished before A was done; the test needs B in the queue")
	}

	// B finishes while A's FinishJob keeps failing.
	env.waitCompleted(t, r, jb.ID)
	env.assertFile(t, jb.ID, b)
	if j := env.job(t, ja.ID); e2eTerminal(j.State) || j.Position < 0 {
		t.Fatalf("job A finished although its history insert is blocked: state %q position %d", j.State, j.Position)
	}

	env.rawExec(t, `DROP TRIGGER e2e_block_a`)
	job := env.waitState(t, r, ja.ID, store.StateCompleted, 5*time.Second)
	if job.Position != -1 {
		t.Errorf("A Position = %d, want -1", job.Position)
	}
	env.assertFile(t, ja.ID, a)
	evs.waitFor(t, r, "history.added for A", e2eHistoryAdded(ja.ID, store.StateCompleted))
	evs.waitFor(t, r, "history.added for B", e2eHistoryAdded(jb.ID, store.StateCompleted))
	if q := e2eQueue(t, r); len(q.Jobs) != 0 {
		t.Errorf("Queue() = %+v, want empty", q.Jobs)
	}
	r.stop(t) // no panic, Run returns nil
}

// doc.go "End of a download": a FinishJob that fails is retried on the
// next flusher tick. When the retry finishes job A, jobs queued behind A
// are still in the queue: removing A must not disturb the retry loop over
// them (no panic, no job skipped), and they keep their state with the
// positions renumbered.
func TestE2EFinishRetryWithJobsBehind(t *testing.T) {
	env := e2eNewEnv(t)
	a := e2eNewFile("a.bin", 30_000, 10_000, 515)
	tiny := e2eNewFile("tiny.bin", 1_000, 10_000, 516)
	srv := e2eFakeServer(t, nntptest.Config{}, a, tiny)
	env.addServer(t, srv, "Primary", 0, 2)

	adder := env.newEngine(nil)
	ja := e2eAdd(t, adder, engine.AddRequest{Data: e2eNZB(t, "A", a)})
	jb := e2eAdd(t, adder, engine.AddRequest{Name: "B", Data: e2eNZB(t, "", tiny), Paused: true})
	jc := e2eAdd(t, adder, engine.AddRequest{Name: "C", Data: e2eNZB(t, "", tiny), Paused: true})
	env.rawExec(t, fmt.Sprintf(`CREATE TRIGGER e2e_block_a BEFORE INSERT ON history WHEN NEW.job_id = '%s'
		BEGIN SELECT RAISE(ABORT, 'e2e: history of A blocked'); END`, ja.ID))

	r := env.start(t)
	evs := e2eSubscribe(t, r.eng, nil)
	e2eWait(t, r, e2eWaitTimeout, "every segment of A to be saved", func() (bool, string) {
		n := env.doneBits(t, ja.ID)
		return n == a.segments(), fmt.Sprintf("%d of %d done bits", n, a.segments())
	})
	// Several flusher ticks retry A and fail while B and C wait behind it.
	time.Sleep(5 * e2eFlushInterval)
	if j := env.job(t, ja.ID); e2eTerminal(j.State) || j.Position != 0 {
		t.Fatalf("job A = state %q position %d although its history insert is blocked, want it unfinished at 0", j.State, j.Position)
	}

	env.rawExec(t, `DROP TRIGGER e2e_block_a`)
	job := env.waitState(t, r, ja.ID, store.StateCompleted, 5*time.Second)
	if job.Position != -1 {
		t.Errorf("A Position = %d, want -1", job.Position)
	}
	env.assertFile(t, ja.ID, a)
	evs.waitFor(t, r, "history.added for A", e2eHistoryAdded(ja.ID, store.StateCompleted))

	// B and C stay queued and paused, renumbered to 0 and 1, and the engine
	// keeps working (the next retry ticks pass over them).
	time.Sleep(3 * e2eFlushInterval)
	e2eAssertQueue(t, env, r, jb.ID, jc.ID)
	for _, id := range []string{jb.ID, jc.ID} {
		if j := env.job(t, id); j.State != store.StatePaused {
			t.Errorf("job %s state = %q, want paused", id, j.State)
		}
	}
	if got := e2eBodies(srv); got != a.segments() {
		t.Errorf("server received %d BODY commands, want %d (the paused jobs fetch nothing)", got, a.segments())
	}
	r.stop(t) // Run returns nil
}

// assembly.go newFileWriter: the size cap is the highest segment number ×
// the largest segment bytes value × 1.1 + 1 MiB (numbers may have gaps),
// or segments × nntp.MaxBodySize when any segment has no bytes value. The
// real yEnc size of such a file is accepted. TestE2EFileSizeCap covers
// the hostile size that stays rejected.
func TestE2EFileSizeCapGaps(t *testing.T) {
	const partSize = 512 << 10
	const parts = 10
	tests := []struct {
		name string
		edit func(segs []e2eXMLSegment) []e2eXMLSegment
		// listed are the 0-based part indexes the NZB keeps.
		listed []int
	}{
		{
			// The NZB lists parts 1 and 10 only: their bytes add up to
			// about 1 MiB of a 5 MiB file.
			name: "segment numbers with gaps",
			edit: func(segs []e2eXMLSegment) []e2eXMLSegment {
				return []e2eXMLSegment{segs[0], segs[parts-1]}
			},
			listed: []int{0, parts - 1},
		},
		{
			// Most segments lack the bytes attribute, so their sum is
			// far below the file size.
			name: "segments without bytes",
			edit: func(segs []e2eXMLSegment) []e2eXMLSegment {
				for i := 1; i < parts-1; i++ {
					segs[i].Bytes = 0
				}
				return segs
			},
			listed: []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := e2eNewEnv(t)
			a := e2eNewFile("gaps.bin", parts*partSize, partSize, 521)
			srv := e2eFakeServer(t, nntptest.Config{}, a)
			env.addServer(t, srv, "Primary", 0, 2)

			r := env.start(t)
			doc := e2eNZBEdited(t, "gaps", func(_ int, segs []e2eXMLSegment) []e2eXMLSegment { return tc.edit(segs) }, a)
			added := e2eAdd(t, r.eng, engine.AddRequest{Data: doc})
			job := env.waitCompleted(t, r, added.ID)
			if job.MissingArticles != 0 {
				t.Errorf("MissingArticles = %d, want 0 (no listed part may be rejected as too large)", job.MissingArticles)
			}
			if got := e2eBodies(srv); got != len(tc.listed) {
				t.Errorf("server received %d BODY commands, want %d", got, len(tc.listed))
			}
			got, err := os.ReadFile(env.filePath(t, added.ID, a.Name))
			if err != nil {
				t.Fatalf("read %s: %v", a.Name, err)
			}
			if len(got) != len(a.Data) {
				t.Fatalf("%s has %d bytes, want the yEnc size %d", a.Name, len(got), len(a.Data))
			}
			for _, p := range tc.listed {
				lo, hi := p*partSize, min((p+1)*partSize, len(a.Data))
				if !bytes.Equal(got[lo:hi], a.Data[lo:hi]) {
					t.Errorf("part %d differs from the original", p+1)
				}
			}
		})
	}
}

// doc.go "End of a download": a store error while loading (busy, I/O)
// still fails the start, so a transient error never fails a healthy job.
// A trigger makes the reset of a "downloading" job to "queued" fail.
func TestE2EStartupStoreErrorKeepsJob(t *testing.T) {
	env := e2eNewEnv(t)
	a := e2eNewFile("data.bin", 60_000, 10_000, 531)
	srv := e2eFakeServer(t, nntptest.Config{}, a)
	env.addServer(t, srv, "Primary", 0, 2)
	added := e2eAdd(t, env.newEngine(nil), engine.AddRequest{Data: e2eNZB(t, "healthy", a)})
	env.rawExec(t, `UPDATE jobs SET state = 'downloading' WHERE id = ?`, added.ID)
	env.rawExec(t, `CREATE TRIGGER e2e_block_requeue BEFORE UPDATE OF state ON jobs
		WHEN OLD.state = 'downloading' AND NEW.state = 'queued'
		BEGIN SELECT RAISE(ABORT, 'e2e: store error'); END`)

	r := e2eRunEngine(t, env.newEngine(nil))
	deadline := time.After(10 * time.Second)
	for exited := false; !exited; {
		select {
		case <-r.exited:
			exited = true
		case <-deadline:
			t.Fatal("Run kept running although loading the queue hit a store error; want the start to fail")
		case <-time.After(e2ePoll):
			if j := env.job(t, added.ID); j.State != store.StateDownloading {
				t.Fatalf("healthy job is now %q (reason %q) after a store error at startup", j.State, j.FailureReason)
			}
		}
	}
	r.stopped = true // Run already returned
	if r.err == nil {
		t.Error("Run returned nil although loading the queue failed")
	}
	j := env.job(t, added.ID)
	if j.State != store.StateDownloading || j.Position != 0 || j.FailureReason != "" || !j.FinishedAt.IsZero() {
		t.Errorf("job after the failed start = state %q position %d reason %q finished %v; want it unchanged in the queue",
			j.State, j.Position, j.FailureReason, j.FinishedAt)
	}

	env.rawExec(t, `DROP TRIGGER e2e_block_requeue`)
	r2 := env.start(t)
	env.waitCompleted(t, r2, added.ID)
	env.assertFile(t, added.ID, a)
}

// commands.go ReloadServers and doc.go "Failover": a failed server is
// reset only when its definition changed or its stored status is "ok" (a
// passed connection test), not for any other status.
func TestE2EServerResetOnlyOnStatusOK(t *testing.T) {
	env := e2eNewEnv(t)
	a := e2eNewFile("data.bin", 60_000, 10_000, 541)
	rejecting := e2eFakeServer(t, nntptest.Config{TLS: true, Username: "user", Password: "other"})
	accepting := e2eFakeServer(t, nntptest.Config{TLS: true, Username: "user", Password: "pw"}, a)
	env.tlsServers = append(env.tlsServers, rejecting, accepting)
	proxy := e2eStartProxy(t, rejecting)
	pw := "pw"
	sv := env.addServerInput(t, store.ServerInput{
		Name: "Only", Host: "127.0.0.1", Port: proxy.port(), TLS: true,
		Username: "user", Password: &pw, Connections: 2, Priority: 0, Enabled: true,
	})

	r := env.start(t)
	added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "reset", a)})
	e2eWait(t, r, 10*time.Second, "a login-failed warning", func() (bool, string) {
		st := r.eng.Status()
		return e2eHasWarning(st, engine.WarnServerLoginFailed, sv.ID), fmt.Sprintf("warnings %+v", st.Warnings)
	})
	// From here a reset would succeed, so a wrong reset shows as logins
	// on the accepting fake.
	proxy.setTarget(accepting)

	for _, status := range []store.ServerStatus{store.ServerUnreachable, store.ServerUntested} {
		if err := env.st.SetServerStatus(t.Context(), sv.ID, status, time.Now()); err != nil {
			t.Fatalf("store.SetServerStatus(%s): %v", status, err)
		}
		e2eMust(t, r, "ReloadServers", func() error { return r.eng.ReloadServers(t.Context()) })
		time.Sleep(time.Second)
		if n := accepting.Stats().Commands["AUTHINFO"]; n != 0 {
			t.Errorf("stored status %q reset the failed server: %d AUTHINFO commands", status, n)
		}
		if st := r.eng.Status(); !e2eHasWarning(st, engine.WarnServerLoginFailed, sv.ID) {
			t.Errorf("stored status %q cleared the login-failed warning: %+v", status, st.Warnings)
		}
		if j := env.job(t, added.ID); e2eTerminal(j.State) {
			t.Fatalf("job ended %q with the server still failed", j.State)
		}
	}

	if err := env.st.SetServerStatus(t.Context(), sv.ID, store.ServerOK, time.Now()); err != nil {
		t.Fatalf("store.SetServerStatus(ok): %v", err)
	}
	e2eMust(t, r, "ReloadServers", func() error { return r.eng.ReloadServers(t.Context()) })
	env.waitState(t, r, added.ID, store.StateCompleted, 15*time.Second)
	env.assertFile(t, added.ID, a)
	if st := r.eng.Status(); e2eHasWarning(st, engine.WarnServerLoginFailed, sv.ID) {
		t.Errorf("Status().Warnings = %+v still reports the reset server as failed", st.Warnings)
	}
}

// commands.go DeleteJob: the job is deleted from the store and job.removed
// published before the directory is removed; an error there is returned,
// but the job stays deleted.
func TestE2EDeleteJobUnremovableDir(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	env := e2eNewEnv(t)
	a := e2eNewFile("data.bin", 480_000, 8_000, 551)
	srv := e2eFakeServer(t, nntptest.Config{Delay: 20 * time.Millisecond}, a)
	env.addServer(t, srv, "Primary", 0, 2)

	r := env.start(t)
	evs := e2eSubscribe(t, r.eng, nil)
	v := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "stuck", a)})
	e2eWait(t, r, e2eWaitTimeout, "the job to download", func() (bool, string) {
		n := env.doneBits(t, v.ID)
		return n >= 2, fmt.Sprintf("%d done bits", n)
	})
	// The job directory cannot be removed from a read-only parent.
	restore := e2eReadOnly(t, env.paths.Incomplete)

	err := e2eDo(t, r, func() error { return r.eng.DeleteJob(t.Context(), v.ID, true) })
	if err == nil {
		t.Error("DeleteJob returned nil although the job directory could not be removed")
	}
	if _, err := env.st.Job(context.Background(), v.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("store.Job after DeleteJob = %v, want store.ErrNotFound (the job stays deleted)", err)
	}
	if slices.ContainsFunc(e2eQueue(t, r).Jobs, func(j engine.JobView) bool { return j.ID == v.ID }) {
		t.Error("deleted job still in Queue()")
	}
	evs.waitFor(t, r, "job.removed", e2eJobRemoved(v.ID))

	restore()
	r.stop(t)
	r2 := env.start(t)
	if slices.ContainsFunc(e2eQueue(t, r2).Jobs, func(j engine.JobView) bool { return j.ID == v.ID }) {
		t.Error("deleted job is loaded again after a restart")
	}
}
