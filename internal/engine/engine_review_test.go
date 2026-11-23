package engine_test

// End-to-end regression tests for the findings of the first M2 code
// review. The contract changes are in doc.go ("Failover", "End of a
// download"), commands.go (DeleteJob, PauseJob) and assembly.go
// (newFileWriter's size cap).

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"downstream/internal/engine"
	"downstream/internal/nntp"
	"downstream/internal/nntp/nntptest"
	"downstream/internal/store"
	"downstream/internal/yenc"
)

// doc.go "End of a download": a job that cannot be loaded at startup
// (unreadable NZB, files that no longer match it) is saved as "failed"
// with the reason; the others load normally.
func TestE2EStartupFailsUnloadableJob(t *testing.T) {
	tests := []struct {
		name    string
		corrupt func(t *testing.T, env *e2eEnv, id string)
	}{
		{
			name: "garbage gzip instead of the NZB",
			corrupt: func(t *testing.T, env *e2eEnv, id string) {
				env.rawExec(t, `UPDATE jobs SET nzb = ? WHERE id = ?`, []byte{0x1f, 0x8b, 0x08, 0x00, 'g', 'a', 'r', 'b', 'a', 'g', 'e'}, id)
			},
		},
		{
			name: "stored segment count differs from the NZB",
			corrupt: func(t *testing.T, env *e2eEnv, id string) {
				env.rawExec(t, `UPDATE job_files SET segment_count = segment_count + 1 WHERE job_id = ?`, id)
			},
		},
		{
			name: "stored file missing",
			corrupt: func(t *testing.T, env *e2eEnv, id string) {
				env.rawExec(t, `DELETE FROM job_files WHERE job_id = ? AND idx = 1`, id)
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := e2eNewEnv(t)
			b1 := e2eNewFile("broken1.bin", 30_000, 10_000, 401)
			b2 := e2eNewFile("broken2.bin", 30_000, 10_000, 402)
			good := e2eNewFile("good.bin", 80_000, 10_000, 403)
			srv := e2eFakeServer(t, nntptest.Config{}, b1, b2, good)
			env.addServer(t, srv, "Primary", 0, 2)

			// Stored by an engine that never runs; the broken job is first.
			adder := env.newEngine(nil)
			broken := e2eAdd(t, adder, engine.AddRequest{Data: e2eNZB(t, "broken", b1, b2)})
			ok := e2eAdd(t, adder, engine.AddRequest{Data: e2eNZB(t, "good", good)})
			tc.corrupt(t, env, broken.ID)

			r := env.start(t)
			job := env.waitState(t, r, broken.ID, store.StateFailed, 10*time.Second)
			if job.FailureReason == "" {
				t.Error("unloadable job has no FailureReason")
			}
			if job.Position != -1 {
				t.Errorf("unloadable job Position = %d, want -1 (left the queue)", job.Position)
			}
			env.waitCompleted(t, r, ok.ID)
			env.assertFile(t, ok.ID, good)
			for _, j := range e2eQueue(t, r).Jobs {
				if j.ID == broken.ID {
					t.Error("unloadable job is still in Queue()")
				}
			}
			r.stop(t) // Run returns nil on cancel
		})
	}
}

// doc.go "Failover": ReloadServers resets a failed server whose stored
// status is no longer login-failed (a successful connection test saved
// "ok"), even when its definition did not change.
func TestE2EServerResetAfterConnectionTest(t *testing.T) {
	env := e2eNewEnv(t)
	a := e2eNewFile("data.bin", 60_000, 10_000, 411)
	// The stored password is "pw" throughout. The proxy first leads to a
	// fake that wants another password, later to one that accepts "pw"
	// (as when the provider fixed the account).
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
	if j := env.job(t, added.ID); e2eTerminal(j.State) || j.MissingArticles != 0 {
		t.Fatalf("job state %q with %d missing, want it waiting with 0 missing", j.State, j.MissingArticles)
	}

	proxy.setTarget(accepting)
	// What a successful POST /api/servers/{id}/test saves.
	if err := env.st.SetServerStatus(t.Context(), sv.ID, store.ServerOK, time.Now()); err != nil {
		t.Fatalf("store.SetServerStatus: %v", err)
	}
	e2eMust(t, r, "ReloadServers", func() error { return r.eng.ReloadServers(t.Context()) })
	env.waitState(t, r, added.ID, store.StateCompleted, 15*time.Second)
	env.assertFile(t, added.ID, a)
	if st := r.eng.Status(); e2eHasWarning(st, engine.WarnServerLoginFailed, sv.ID) {
		t.Errorf("Status().Warnings = %+v still reports the reset server as failed", st.Warnings)
	}
}

// doc.go "Failover" and worker.go outcomeServerDown: a 502 is not a
// failure but a transient error that leads to unreachable. The recovery
// probe of an unreachable server starts after serverRetryMin (30 s), which
// is not settable from outside, so this test stops at the unreachable
// state.
func TestE2EServer502IsTransient(t *testing.T) {
	env := e2eNewEnv(t)
	a := e2eNewFile("data.bin", 60_000, 10_000, 412)
	srv := e2eFakeServer(t, nntptest.Config{Greeting: 502}, a)
	sv := env.addServer(t, srv, "Busy", 0, 2)

	r := env.start(t)
	added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "busy", a)})
	e2eWait(t, r, 15*time.Second, "a server-unreachable warning for the 502 server", func() (bool, string) {
		st := r.eng.Status()
		if e2eHasWarning(st, engine.WarnServerLoginFailed, sv.ID) {
			t.Fatalf("a 502 greeting made the server failed: warnings %+v", st.Warnings)
		}
		return e2eHasWarning(st, engine.WarnServerUnreachable, sv.ID), fmt.Sprintf("warnings %+v", st.Warnings)
	})
	job := env.job(t, added.ID)
	if e2eTerminal(job.State) || job.MissingArticles != 0 {
		t.Errorf("job state %q with %d missing, want it waiting with 0 missing", job.State, job.MissingArticles)
	}
	stored, err := env.st.Server(t.Context(), sv.ID)
	if err != nil {
		t.Fatalf("store.Server: %v", err)
	}
	if stored.Status != store.ServerUnreachable {
		t.Errorf("stored server status = %q, want %q", stored.Status, store.ServerUnreachable)
	}
}

// watch.go: a file whose rename to .queued fails must not be added again on
// every later scan.
func TestE2EWatchRenameFailureAddsOnce(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	const interval = 50 * time.Millisecond
	env := e2eNewEnv(t)
	dir := env.enableWatch(t)
	r := e2eRunEngine(t, env.newEngine(func(d *engine.Deps) { d.WatchInterval = interval }))

	tiny := e2eNewFile("tiny.bin", 1_000, 10_000, 413)
	e2eWriteFile(t, filepath.Join(dir, "Stuck.nzb"), e2eNZB(t, "", tiny))
	// Reading still works, renaming fails.
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatalf("chmod watch dir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o750) })

	e2eWaitJobs(t, r, 1)
	time.Sleep(20 * interval)
	if jobs := e2eQueue(t, r).Jobs; len(jobs) != 1 {
		t.Errorf("%d jobs after 20 more scans, want exactly 1 (the file could not be renamed)", len(jobs))
	}
}

// commands.go DeleteJob: once it has started removing the job, the store
// write uses a context detached from ctx, so a client that goes away
// cannot leave a half-deleted job. Either the job is fully gone (store,
// queue, job.removed, not loaded after a restart) or fully kept.
func TestE2EDeleteJobCancelledContext(t *testing.T) {
	tests := []struct {
		name string
		// call runs DeleteJob with a context that ends around the call.
		call func(eng *engine.Engine, id string) error
	}{
		{
			name: "context cancelled before the call",
			call: func(eng *engine.Engine, id string) error {
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				return eng.DeleteJob(ctx, id, true)
			},
		},
		{
			name: "context cancelled during the call",
			call: func(eng *engine.Engine, id string) error {
				ctx, cancel := context.WithCancel(context.Background())
				var wg sync.WaitGroup
				wg.Go(cancel)
				err := eng.DeleteJob(ctx, id, true)
				wg.Wait()
				return err
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := e2eNewEnv(t)
			a := e2eNewFile("data.bin", 480_000, 8_000, 414)
			srv := e2eFakeServer(t, nntptest.Config{Delay: 20 * time.Millisecond}, a)
			env.addServer(t, srv, "Primary", 0, 2)

			r := env.start(t)
			evs := e2eSubscribe(t, r.eng, nil)
			v := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "victim", a)})
			e2eWait(t, r, e2eWaitTimeout, "the job to download", func() (bool, string) {
				n := env.doneBits(t, v.ID)
				return n >= 2, fmt.Sprintf("%d done bits", n)
			})

			err := tc.call(r.eng, v.ID)

			_, storeErr := env.st.Job(context.Background(), v.ID)
			if storeErr != nil && !errors.Is(storeErr, store.ErrNotFound) {
				t.Fatalf("store.Job: %v", storeErr)
			}
			inStore := storeErr == nil
			inQueue := slices.ContainsFunc(e2eQueue(t, r).Jobs, func(j engine.JobView) bool { return j.ID == v.ID })
			if inStore != inQueue {
				t.Fatalf("half-deleted job after DeleteJob returned %v: in the store %v, in Queue() %v", err, inStore, inQueue)
			}
			if inStore {
				// The delete did not start: the job goes on.
				env.waitCompleted(t, r, v.ID)
				return
			}
			evs.waitFor(t, r, "job.removed", e2eJobRemoved(v.ID))
			r.stop(t)
			r2 := env.start(t)
			if slices.ContainsFunc(e2eQueue(t, r2).Jobs, func(j engine.JobView) bool { return j.ID == v.ID }) {
				t.Error("deleted job is loaded again after a restart")
			}
		})
	}
}

// doc.go "End of a download": a file that cannot be created or opened for
// a reason other than a full or read-only disk fails its job with the
// reason instead of pausing the queue. Two files whose sanitized names are
// the same 255 bytes make the second name too long once it is made unique
// (or the engine keeps it within the limit and the job completes).
func TestE2EFileOpenFailureFailsOnlyTheJob(t *testing.T) {
	env := e2eNewEnv(t)
	long := strings.Repeat("a", 251) + ".bin" // 255 bytes, the most a name may have
	f1 := e2eNewFile(long, 30_000, 10_000, 415)
	f2 := e2eNewFile(long, 30_000, 10_000, 416)
	other := e2eNewFile("other.bin", 60_000, 10_000, 417)
	srv := e2eFakeServer(t, nntptest.Config{}, f1, f2, other)
	env.addServer(t, srv, "Primary", 0, 2)

	notPaused := func(t *testing.T, r *e2eRun) {
		t.Helper()
		st := r.eng.Status()
		if st.Paused || e2eQueue(t, r).Paused || e2eHasWarning(st, engine.WarnDiskFull, "") {
			t.Fatalf("the queue was paused by a per-file error: paused %v, warnings %+v", st.Paused, st.Warnings)
		}
	}

	r := env.start(t)
	bad := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "long names", f1, f2)})
	var job store.Job
	e2eWait(t, r, 15*time.Second, "the job with the long names to end", func() (bool, string) {
		notPaused(t, r)
		job = env.job(t, bad.ID)
		return e2eTerminal(job.State), fmt.Sprintf("state %q", job.State)
	})
	if job.State == store.StateFailed && job.FailureReason == "" {
		t.Error("failed job has no FailureReason")
	}

	// Other jobs keep downloading.
	next := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "other", other)})
	env.waitCompleted(t, r, next.ID)
	env.assertFile(t, next.ID, other)
	notPaused(t, r)
	r.stop(t)

	// A restart does not pause again.
	r2 := env.start(t)
	again := e2eAdd(t, r2.eng, engine.AddRequest{Data: e2eNZB(t, "again", other)})
	env.waitCompleted(t, r2, again.ID)
	notPaused(t, r2)
}

// doc.go "End of a download": a file that cannot be created for a reason
// other than a full or read-only disk fails its job with the reason
// instead of pausing the queue. A directory with the name of the second
// file, made in the job directory before Run, makes creating that file
// fail with EISDIR.
func TestE2EFileCreateFailureFailsOnlyTheJob(t *testing.T) {
	env := e2eNewEnv(t)
	first := e2eNewFile("first.bin", 40_000, 10_000, 461)
	blocked := e2eNewFile("blocked.bin", 40_000, 10_000, 462)
	other := e2eNewFile("other.bin", 60_000, 10_000, 463)
	srv := e2eFakeServer(t, nntptest.Config{}, first, blocked, other)
	env.addServer(t, srv, "Primary", 0, 2)

	eng := env.newEngine(nil)
	evs := e2eSubscribe(t, eng, nil)
	bad := e2eAdd(t, eng, engine.AddRequest{Data: e2eNZB(t, "blocked", first, blocked)})
	if err := os.MkdirAll(filepath.Join(env.jobDir(t, bad.ID), blocked.Name), 0o750); err != nil {
		t.Fatalf("create the blocking directory: %v", err)
	}

	notPaused := func(t *testing.T, r *e2eRun) {
		t.Helper()
		st := r.eng.Status()
		if st.Paused || e2eQueue(t, r).Paused || e2eHasWarning(st, engine.WarnDiskFull, "") {
			t.Fatalf("the queue was paused by a file that cannot be created: paused %v, warnings %+v", st.Paused, st.Warnings)
		}
	}

	r := e2eRunEngine(t, eng)
	var job store.Job
	e2eWait(t, r, 15*time.Second, "the job with the blocked file to fail", func() (bool, string) {
		notPaused(t, r)
		job = env.job(t, bad.ID)
		if job.State == store.StateCompleted {
			t.Fatalf("job completed although %s cannot be created", blocked.Name)
		}
		return job.State == store.StateFailed, fmt.Sprintf("state %q", job.State)
	})
	if !strings.Contains(job.FailureReason, blocked.Name) || !strings.Contains(job.FailureReason, syscall.EISDIR.Error()) {
		t.Errorf("FailureReason = %q, want it to name %s and the OS error %q", job.FailureReason, blocked.Name, syscall.EISDIR.Error())
	}
	if job.Position != -1 {
		t.Errorf("failed job Position = %d, want -1", job.Position)
	}
	evs.waitFor(t, r, "history.added (failed)", e2eHistoryAdded(bad.ID, store.StateFailed))
	evs.waitFor(t, r, "job.removed", e2eJobRemoved(bad.ID))

	// Another job on the same server still downloads.
	next := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "other", other)})
	env.waitCompleted(t, r, next.ID)
	env.assertFile(t, next.ID, other)
	notPaused(t, r)
	r.stop(t)

	// A restart does not pause either.
	r2 := env.start(t)
	again := e2eAdd(t, r2.eng, engine.AddRequest{Data: e2eNZB(t, "again", other)})
	env.waitCompleted(t, r2, again.ID)
	env.assertFile(t, again.ID, other)
	notPaused(t, r2)
}

// doc.go "End of a download": if a segment is missing or damaged and
// recovery volumes are still held back, all of them are released first
// and the job keeps downloading.
func TestE2EMissingSegmentReleasesRecovery(t *testing.T) {
	const partSize = 8_000
	const bad = 3
	tests := []struct {
		name string
		// primaryBody returns what the only server serves for data
		// segment bad; nil leaves the article out.
		primaryBody func(t *testing.T, body []byte) []byte
		wantRelease bool
		wantMissing int
	}{
		{name: "missing article releases every volume", primaryBody: func(*testing.T, []byte) []byte { return nil }, wantRelease: true, wantMissing: 1},
		{name: "damaged article releases every volume", primaryBody: e2eBreakCRC, wantRelease: true},
		{name: "nothing wrong keeps the volumes held back", primaryBody: func(_ *testing.T, b []byte) []byte { return b }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := e2eNewEnv(t)
			data := e2eNewFile("data.bin", 120_000, partSize, 421)
			index := e2eNewFile("data.par2", 3_000, partSize, 422)
			vols := []e2eFile{
				e2eNewFile("data.vol00+01.par2", 20_000, partSize, 423),
				e2eNewFile("data.vol01+02.par2", 20_000, partSize, 424),
			}
			all := append([]e2eFile{data, index}, vols...)
			srv := e2eFakeServer(t, nntptest.Config{}, index, vols[0], vols[1])
			for i, art := range data.Post.Articles {
				body := art.Body
				if i == bad {
					body = tc.primaryBody(t, body)
				}
				if body != nil {
					srv.AddArticle(art.MessageID, body)
				}
			}
			env.addServer(t, srv, "Only", 0, 2)

			r := env.start(t)
			added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "optionA", all...)})
			job := env.waitCompleted(t, r, added.ID)
			if job.MissingArticles != tc.wantMissing {
				t.Errorf("MissingArticles = %d, want %d", job.MissingArticles, tc.wantMissing)
			}
			env.assertFile(t, added.ID, index)
			want := e2eSegments(data, index)
			for _, v := range vols {
				if tc.wantRelease {
					env.assertFile(t, added.ID, v)
					want += v.segments()
				} else {
					env.assertAbsent(t, added.ID, v.Name)
				}
			}
			if got := e2eBodies(srv); got != want {
				t.Errorf("server received %d BODY commands, want %d", got, want)
			}
			d := e2eDetail(t, r, added.ID)
			for _, f := range d.Files {
				if f.Kind == "par2-volume" && f.HeldBack == tc.wantRelease {
					t.Errorf("%s HeldBack = %v, want %v", f.Name, f.HeldBack, !tc.wantRelease)
				}
			}
		})
	}
}

// e2eCrashChildEnv names the env var that makes TestE2ECrashChild run an
// engine on the store under the given directory until it is killed.
const (
	e2eCrashChildEnv = "DOWNSTREAM_E2E_CRASH_CHILD"
	e2eCrashFlush    = 200 * time.Millisecond
)

// TestE2ECrashChild is not a test of its own: TestE2EResumeAfterCrash
// starts the test binary again with only this test and the env var set,
// and kills that process with SIGKILL.
func TestE2ECrashChild(t *testing.T) {
	root := os.Getenv(e2eCrashChildEnv)
	if root == "" {
		return
	}
	st, err := store.Open(context.Background(), e2eDBPath(root))
	if err != nil {
		t.Fatalf("child: store.Open: %v", err)
	}
	eng := engine.New(engine.Deps{Store: st, DataDir: filepath.Join(root, "data"), FlushInterval: e2eCrashFlush})
	// Runs until the parent kills the process.
	if err := eng.Run(context.Background()); err != nil {
		t.Fatalf("child: Run: %v", err)
	}
}

// doc.go "Resume": a hard crash repeats at most the last checkpoint
// interval. The engine runs in a child process that is killed with
// SIGKILL; the parent then resumes on the same store and directory.
func TestE2EResumeAfterCrash(t *testing.T) {
	if testing.Short() {
		t.Skip("takes about 4 s")
	}
	const (
		delay = 20 * time.Millisecond
		conns = 2
	)
	env := e2eNewEnv(t)
	a := e2eNewFile("crash.bin", 240*4_000, 4_000, 431)
	srv := e2eFakeServer(t, nntptest.Config{Delay: delay}, a)
	env.addServer(t, srv, "Primary", 0, conns)
	added := e2eAdd(t, env.newEngine(nil), engine.AddRequest{Data: e2eNZB(t, "crash", a)})
	total := a.segments()

	var out bytes.Buffer
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestE2ECrashChild$", "-test.count=1")
	cmd.Env = append(os.Environ(), e2eCrashChildEnv+"="+env.root)
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatalf("start child: %v", err)
	}
	exited := make(chan struct{})
	go func() { _ = cmd.Wait(); close(exited) }()
	t.Cleanup(func() { _ = cmd.Process.Kill(); <-exited })

	e2eWait(t, nil, e2eWaitTimeout, "the child to download half of the segments", func() (bool, string) {
		select {
		case <-exited:
			t.Fatalf("child exited early:\n%s", out.String())
		default:
		}
		n, done := e2eBodies(srv), env.doneBits(t, added.ID)
		return n >= total/2 && done > 0, fmt.Sprintf("%d BODY commands, %d done bits", n, done)
	})
	if err := cmd.Process.Kill(); err != nil {
		t.Fatalf("kill child: %v", err)
	}
	<-exited
	time.Sleep(200 * time.Millisecond) // let the server read what was sent
	doneAtKill := env.doneBits(t, added.ID)
	run1 := e2eBodies(srv)
	if doneAtKill >= total {
		t.Fatalf("all %d segments done before the kill; the test needs a partial download", total)
	}

	r := env.start(t)
	env.waitCompleted(t, r, added.ID)
	env.assertFile(t, added.ID, a)
	run2 := e2eBodies(srv) - run1
	if run2 < total-doneAtKill {
		t.Errorf("second run fetched %d bodies, want at least the %d not done at the kill", run2, total-doneAtKill)
	}
	// One flush interval at conns/delay articles per second, doubled for
	// scheduling slack, plus every fetch in flight.
	perInterval := int(conns * e2eCrashFlush / delay)
	bound := 2*perInterval + conns*nntp.DefaultPipelineDepth
	t.Logf("total %d, BODY run 1 %d, done bits at the kill %d, BODY run 2 %d, bound for repeats %d", total, run1, doneAtKill, run2, bound)
	if again := run1 + run2 - total; again > bound {
		t.Errorf("%d segments were downloaded twice (run 1: %d, run 2: %d, total %d), want at most %d (two flush intervals plus in-flight)",
			again, run1, run2, total, bound)
	}
}

// doc.go "End of a download": a FinishJob that fails is retried on the
// next flusher tick, without a restart.
func TestE2EFinishJobRetried(t *testing.T) {
	env := e2eNewEnv(t)
	a := e2eNewFile("data.bin", 60_000, 10_000, 441)
	srv := e2eFakeServer(t, nntptest.Config{}, a)
	env.addServer(t, srv, "Primary", 0, 2)
	env.rawExec(t, `CREATE TRIGGER e2e_block_history BEFORE INSERT ON history
		BEGIN SELECT RAISE(ABORT, 'e2e: history blocked'); END`)

	r := env.start(t)
	evs := e2eSubscribe(t, r.eng, nil)
	added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "finish", a)})
	e2eWait(t, r, e2eWaitTimeout, "every segment to be saved", func() (bool, string) {
		n := env.doneBits(t, added.ID)
		return n == a.segments(), fmt.Sprintf("%d of %d done bits", n, a.segments())
	})
	time.Sleep(5 * e2eFlushInterval)
	if j := env.job(t, added.ID); e2eTerminal(j.State) || j.Position == -1 {
		t.Fatalf("job finished although the history insert is blocked: state %q position %d", j.State, j.Position)
	}

	env.rawExec(t, `DROP TRIGGER e2e_block_history`)
	job := env.waitState(t, r, added.ID, store.StateCompleted, 5*time.Second)
	if job.Position != -1 {
		t.Errorf("Position = %d, want -1", job.Position)
	}
	evs.waitFor(t, r, "job.removed", e2eJobRemoved(added.ID))
	evs.waitFor(t, r, "history.added", e2eHistoryAdded(added.ID, store.StateCompleted))
	env.assertFile(t, added.ID, a)
}

// e2eOversizedPart encodes segment seg of f claiming a whole-file size of
// fileSize in =ybegin.
func e2eOversizedPart(t *testing.T, f e2eFile, seg, partSize int, fileSize int64) []byte {
	t.Helper()
	begin := seg * partSize
	end := min(begin+partSize, len(f.Data))
	var buf bytes.Buffer
	if err := yenc.Encode(&buf, f.Name, fileSize, seg+1, f.segments(), int64(begin), f.Data[begin:end], 128); err != nil {
		t.Fatalf("encode: %v", err)
	}
	return buf.Bytes()
}

// assembly.go newFileWriter: the decoded file size is capped at the NZB
// byte total of the file × 1.1 + 1 MiB; a part claiming more is a miss
// (worker.go errBadPart), and no file of that size is created.
func TestE2EFileSizeCap(t *testing.T) {
	const partSize = 10_000
	// Far above the new cap (~1.2 MB here), below the old one of
	// segments × nntp.MaxBodySize (320 MiB).
	const claimed = 200 << 20
	tests := []struct {
		name        string
		backup      bool
		wantState   store.JobState
		wantMissing int
	}{
		{name: "backup serves the good copy", backup: true, wantState: store.StateCompleted},
		{name: "no backup: the segment is missing", wantState: store.StateFailed, wantMissing: 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := e2eNewEnv(t)
			a := e2eNewFile("data.bin", 100_000, partSize, 451)
			// One slow connection: the oversized first part is written
			// before any good one.
			primary := e2eFakeServer(t, nntptest.Config{Delay: 20 * time.Millisecond}, a)
			primary.AddArticle(a.article(0).MessageID, e2eOversizedPart(t, a, 0, partSize, claimed))
			env.addServer(t, primary, "Primary", 0, 1)
			var backup *nntptest.Server
			if tc.backup {
				backup = e2eFakeServer(t, nntptest.Config{}, a)
				env.addServer(t, backup, "Backup", 1, 2)
			}

			r := env.start(t)
			added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "cap", a)})
			job := env.waitState(t, r, added.ID, tc.wantState, e2eWaitTimeout)
			if job.MissingArticles != tc.wantMissing {
				t.Errorf("MissingArticles = %d, want %d", job.MissingArticles, tc.wantMissing)
			}
			limit := int64(float64(a.nzbBytes())*1.1) + 1<<20
			fi, err := os.Stat(env.filePath(t, added.ID, a.Name))
			if err != nil {
				t.Fatalf("stat data.bin: %v", err)
			}
			if fi.Size() > limit {
				t.Errorf("data.bin is %d bytes on disk, want at most the cap of %d", fi.Size(), limit)
			}
			if tc.backup {
				env.assertFile(t, added.ID, a)
				if got := e2eBodies(backup); got != 1 {
					t.Errorf("backup received %d BODY commands, want 1", got)
				}
			}
		})
	}
}
