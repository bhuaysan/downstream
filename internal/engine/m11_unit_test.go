package engine

// White-box tests of the M11 fixes: per-article server replies other than
// 430 (classifyFetch, sched.retry, the worker), a checkpoint that keeps
// failing, and a job folder the file system refuses (errJobDir). The
// whole-file crc32 and the end-to-end cases are in m11_engine_test.go.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"downstream/internal/nntp"
	"downstream/internal/store"
)

// ---------------------------------------------------------------------------
// 1. Per-article replies.

// worker.go: maxArticleRetries is the number of attempts in a row on one
// server for a segment whose fetch got a transient per-article reply; the
// last one counts as a miss.
func TestM11Constants(t *testing.T) {
	if maxArticleRetries != 3 {
		t.Errorf("maxArticleRetries = %d, want 3", maxArticleRetries)
	}
	if maxCheckpointFailures != 3 {
		t.Errorf("maxCheckpointFailures = %d, want 3", maxCheckpointFailures)
	}
}

// nntp.md "Error codes that matter" (411, 423 and 451 are per-article "not
// here" replies of some servers, like 430); every other reply that is not
// handled elsewhere is transient.
func TestClassifyFetchPerArticleReplies(t *testing.T) {
	live := context.Background()
	tests := []struct {
		name string
		err  error
		want outcome
	}{
		{"411", &nntp.ResponseError{Code: 411, Msg: "no such group"}, outcomeMiss},
		{"411 wrapped", fmt.Errorf("fetch <a@b>: %w", &nntp.ResponseError{Code: 411}), outcomeMiss},
		{"423", &nntp.ResponseError{Code: 423, Msg: "no such article number"}, outcomeMiss},
		{"423 wrapped", fmt.Errorf("fetch <a@b>: %w", &nntp.ResponseError{Code: 423}), outcomeMiss},
		{"451", &nntp.ResponseError{Code: 451, Msg: "article removed"}, outcomeMiss},
		{"451 wrapped", fmt.Errorf("fetch <a@b>: %w", &nntp.ResponseError{Code: 451}), outcomeMiss},
		{"503", &nntp.ResponseError{Code: 503, Msg: "program fault"}, outcomeRetry},
		{"503 wrapped", fmt.Errorf("fetch <a@b>: %w", &nntp.ResponseError{Code: 503}), outcomeRetry},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := classifyFetch(live, tt.err); got != tt.want {
				t.Errorf("classifyFetch(%v) = %s, want %s", tt.err, outcomeName(got), outcomeName(tt.want))
			}
		})
	}
}

// sched.go retry: below maxArticleRetries a retry is a requeue (front of
// the tier's failover queue, no tried mark) with a counter per server.
func TestSchedRetryBelowCapIsRequeue(t *testing.T) {
	s := newTestSched(t, srv("a", 0), srv("b", 1))
	s.addJob(newJob("J", 1))
	ref := segRef{"J", 0, 0}

	tk := wantNext(t, s, "a", ref)
	if n := tk.retriesBy("a"); n != 0 {
		t.Fatalf("fresh task has %d article errors by a, want 0", n)
	}
	for i := 1; i < maxArticleRetries; i++ {
		if r := s.retry(tk, "a"); r != (result{}) {
			t.Fatalf("retry %d = %+v, want zero result", i, r)
		}
		assertBlocked(t, s, "b") // no failover: a has not missed it
		tk = wantNext(t, s, "a", ref)
		if len(tk.tried) != 0 {
			t.Fatalf("after retry %d tried = %v, want empty", i, tk.tried)
		}
		if n := tk.retriesBy("a"); n != i {
			t.Fatalf("after retry %d task has %d article errors by a, want %d", i, n, i)
		}
	}
	// The segment is still in flight and completes normally.
	want := result{FileDone: true, JobDone: true}
	if r := s.complete(tk); r != want {
		t.Fatalf("complete after retries = %+v, want %+v", r, want)
	}
}

// sched.go retry: the attempt that reaches maxArticleRetries is a miss on
// that server; with a backup tier the segment goes there with
// tried == [primary], and the counter is reset.
func TestSchedRetryAtCapFailsOverToBackup(t *testing.T) {
	s := newTestSched(t, srv("a", 0), srv("b", 1))
	s.addJob(newJob("J", 1))
	ref := segRef{"J", 0, 0}

	tk := wantNext(t, s, "a", ref)
	for i := 1; i < maxArticleRetries; i++ {
		s.retry(tk, "a")
		tk = wantNext(t, s, "a", ref)
	}
	if r := s.retry(tk, "a"); r != (result{}) {
		t.Fatalf("retry at the cap = %+v, want zero result (the backup is untried)", r)
	}
	assertBlocked(t, s, "a") // a has a tried mark now

	tk = wantNext(t, s, "b", ref)
	if len(tk.tried) != 1 || tk.tried[0] != "a" {
		t.Errorf("task for the backup has tried = %v, want [a]", tk.tried)
	}
	if n := tk.retriesBy("b"); n != 0 {
		t.Errorf("task for the backup has %d article errors by b, want 0", n)
	}
	want := result{FileDone: true, JobDone: true}
	if r := s.complete(tk); r != want {
		t.Fatalf("complete on the backup = %+v, want %+v", r, want)
	}
}

// sched.go retry: with no other candidate the capped retry returns what
// miss returns: the segment is missing.
func TestSchedRetryAtCapSingleServerIsMissing(t *testing.T) {
	s := newTestSched(t, srv("a", 0))
	s.addJob(newJob("J", 1))
	ref := segRef{"J", 0, 0}

	tk := wantNext(t, s, "a", ref)
	for i := 1; i < maxArticleRetries; i++ {
		if r := s.retry(tk, "a"); r != (result{}) {
			t.Fatalf("retry %d = %+v, want zero result", i, r)
		}
		tk = wantNext(t, s, "a", ref)
	}
	want := result{Missing: true, FileDone: true, JobDone: true}
	if r := s.retry(tk, "a"); r != want {
		t.Fatalf("retry at the cap = %+v, want %+v", r, want)
	}
	assertBlocked(t, s, "a")
	fp, ok := findProgress(s.snapshot(), "J", 0)
	if !ok || !fp.Missing.Has(0) || fp.Done.Has(0) {
		t.Fatalf("snapshot = %+v (found %v), want J/0 with missing bit 0 and no done bit", fp, ok)
	}
}

// sched.go retry: the count belongs to one segment and one server, and
// it is not reset by another server's retry. Changed in the M11 review:
// the first version counted only retries in a row by the same server, so
// two servers of one tier that both answer 503 and take the segment in
// turn reset each other's count and the segment never moved on.
func TestSchedRetryCountsPerServer(t *testing.T) {
	s := newTestSched(t, srv("a", 0), srv("b", 0), srv("c", 1))
	s.addJob(newJob("J", 1))
	ref := segRef{"J", 0, 0}

	tk := wantNext(t, s, "a", ref)
	s.retry(tk, "a")
	tk = wantNext(t, s, "b", ref)
	if a, b := tk.retriesBy("a"), tk.retriesBy("b"); a != 1 || b != 0 {
		t.Fatalf("after one retry by a: article errors a=%d b=%d, want 1, 0", a, b)
	}
	s.retry(tk, "b")
	tk = wantNext(t, s, "b", ref)
	if a, b := tk.retriesBy("a"), tk.retriesBy("b"); a != 1 || b != 1 {
		t.Fatalf("after a retry by b: article errors a=%d b=%d, want 1, 1 (b does not reset a)", a, b)
	}
	if len(tk.tried) != 0 {
		t.Fatalf("tried = %v, want empty: neither server reached the cap", tk.tried)
	}
	for i := 2; i < maxArticleRetries; i++ {
		s.retry(tk, "b")
		tk = wantNext(t, s, "b", ref)
	}
	// b's own cap: b missed it, a still has room and is in the same tier.
	if r := s.retry(tk, "b"); r != (result{}) {
		t.Fatalf("capped retry by b = %+v, want zero result (a is untried)", r)
	}
	assertBlocked(t, s, "b")
	assertBlocked(t, s, "c")
	tk = wantNext(t, s, "a", ref)
	if len(tk.tried) != 1 || tk.tried[0] != "b" {
		t.Errorf("task for a has tried = %v, want [b]", tk.tried)
	}
	if n := tk.retriesBy("a"); n != 1 {
		t.Errorf("task for a has %d article errors by a, want 1 (kept through b's miss)", n)
	}
}

// sched.go retry: two servers of one tier that answer every attempt with
// an article error and take the segment in turn (a, b, a, b, ...) each
// reach maxArticleRetries, so the segment moves on to the next tier after
// at most 2*maxArticleRetries attempts.
func TestSchedRetryAlternatingServersMovesOn(t *testing.T) {
	s := newTestSched(t, srv("a", 0), srv("b", 0), srv("c", 1))
	s.addJob(newJob("J", 1))
	ref := segRef{"J", 0, 0}

	// a, b, a, b, a, b: the fifth attempt is a's third (a misses it, b is
	// still a candidate in the tier), the sixth is b's third.
	tk := wantNext(t, s, "a", ref)
	for i := range 2 * maxArticleRetries {
		server := []string{"a", "b"}[i%2]
		if r := s.retry(tk, server); r != (result{}) {
			t.Fatalf("attempt %d by %s: retry = %+v, want zero result (c is untried)", i+1, server, r)
		}
		if i+1 < 2*maxArticleRetries {
			tk = wantNext(t, s, []string{"a", "b"}[(i+1)%2], ref)
		}
	}
	assertBlocked(t, s, "a")
	assertBlocked(t, s, "b")
	tk = wantNext(t, s, "c", ref)
	if !slices.Contains(tk.tried, "a") || !slices.Contains(tk.tried, "b") {
		t.Errorf("task for c has tried = %v, want a and b", tk.tried)
	}
}

// m11Fetcher answers every fetch with err.
type m11Fetcher struct {
	err   error
	calls atomic.Int32
}

func (f *m11Fetcher) Body(context.Context, string, []byte) ([]byte, error) {
	f.calls.Add(1)
	return nil, f.err
}

// m11Runner returns a runner for the server "fake" of unitTasks and a down
// signal that only records.
func m11Runner(e *Engine) (*runner, *downSignal) {
	r := &runner{e: e, srv: store.Server{ID: "fake", Name: "fake"}}
	return r, &downSignal{cancel: func() {}}
}

// worker.go handle: a 411, 423 or 451 reply is a miss at once, like 430:
// with one server the segment is missing after the first attempt.
func TestHandleNotHereRepliesAreMisses(t *testing.T) {
	for _, code := range []int{411, 423, 451} {
		t.Run(fmt.Sprint(code), func(t *testing.T) {
			e, _ := unitEngineWith(t, time.Hour)
			j, tasks := unitTasks(t, e, threeSegmentNZB, 1)
			r, down := m11Runner(e)
			f := &m11Fetcher{err: fmt.Errorf("fetch: %w", &nntp.ResponseError{Code: code, Msg: "gone"})}

			r.handle(t.Context(), f, tasks[0], &buffers{}, down)

			e.mu.Lock()
			missing := j.rec.MissingArticles
			e.mu.Unlock()
			if missing != 1 {
				t.Errorf("MissingArticles = %d after one %d reply, want 1", missing, code)
			}
			if _, set := down.result(); set {
				t.Error("the server was reported down after a per-article reply")
			}
			if got := f.calls.Load(); got != 1 {
				t.Errorf("fetched %d times, want 1", got)
			}
		})
	}
}

// worker.go handle: a 503 for a segment is retried maxArticleRetries times
// on the server, then counts as a miss. A server that answers 503 to every
// BODY is not made unreachable by it (that would park every segment for
// ever): the job ends with all segments missing.
func TestHandleTransientReplyRetriesThenMisses(t *testing.T) {
	e, st := unitEngineWith(t, time.Hour)
	j, tasks := unitTasks(t, e, threeSegmentNZB, 1)
	r, down := m11Runner(e)
	f := &m11Fetcher{err: fmt.Errorf("fetch: %w", &nntp.ResponseError{Code: 503, Msg: "program fault"})}
	ctx := t.Context()

	tk := tasks[0]
	for seg := range 3 {
		for attempt := 1; attempt <= maxArticleRetries; attempt++ {
			if refOf(tk) != (segRef{j.rec.ID, 0, seg}) {
				t.Fatalf("segment %d attempt %d: got task %+v", seg, attempt, refOf(tk))
			}
			if n := tk.retriesBy("fake"); n != attempt-1 {
				t.Fatalf("segment %d attempt %d: task has %d article errors, want %d", seg, attempt, n, attempt-1)
			}
			r.handle(ctx, f, tk, &buffers{}, down)
			if attempt < maxArticleRetries {
				e.mu.Lock()
				missing := j.rec.MissingArticles
				e.mu.Unlock()
				if missing != seg {
					t.Fatalf("segment %d attempt %d: MissingArticles = %d, want %d (not missing yet)", seg, attempt, missing, seg)
				}
				tk = mustNext(t, e.sched, "fake")
			}
		}
		if seg < 2 {
			tk = mustNext(t, e.sched, "fake")
		}
	}
	if got, want := int(f.calls.Load()), 3*maxArticleRetries; got != want {
		t.Errorf("fetched %d times, want %d (%d attempts for each of 3 segments)", got, want, maxArticleRetries)
	}
	if rep, set := down.result(); set {
		t.Errorf("the server was reported down (%+v) after 503 replies to every BODY", rep)
	}
	if n := r.transient.Load(); n >= maxTransient {
		t.Errorf("transient counter = %d, want below %d: a per-article reply is not a server failure", n, maxTransient)
	}
	// No par2 file: the job fails with its articles missing.
	rec, err := st.Job(ctx, j.rec.ID)
	if err != nil {
		t.Fatalf("store.Job: %v", err)
	}
	if rec.State != store.StateFailed || rec.MissingArticles != 3 {
		t.Errorf("job is %q with %d missing articles, want failed with 3", rec.State, rec.MissingArticles)
	}
}

// ---------------------------------------------------------------------------
// 3. A checkpoint that keeps failing.

// m11Engine is unitEngineWith(time.Hour) that also returns the path of the
// database, so the test can make SaveProgress fail with a trigger.
func m11Engine(t *testing.T) (*Engine, string) {
	t.Helper()
	root := t.TempDir()
	dbPath := filepath.Join(root, "downstream.db")
	st, err := store.Open(t.Context(), dbPath)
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
		FlushInterval: time.Hour, // checkpoints only when the test runs them
	})
	ctx, cancel := context.WithCancel(context.Background())
	exited := make(chan error, 1)
	go func() { exited <- e.Run(ctx) }()
	t.Cleanup(func() {
		// The final checkpoint of Run must work.
		m11Raw(t, dbPath, `DROP TRIGGER IF EXISTS m11_fail_save`)
		cancel()
		select {
		case err := <-exited:
			if err != nil {
				t.Errorf("Run: %v", err)
			}
		case <-time.After(20 * time.Second):
			t.Error("Run did not return after cancel")
		}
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
			return e, dbPath
		}
		if time.Now().After(deadline) {
			t.Fatal("engine did not start")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// m11Raw runs SQL on the database through a second connection.
func m11Raw(t *testing.T, dbPath, query string) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+dbPath+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("open raw database: %v", err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.ExecContext(context.Background(), query); err != nil {
		t.Fatalf("raw SQL %q: %v", query, err)
	}
}

// m11Saver drives checkpoints of a job with unsaved bits whose saving can
// be switched to failing.
type m11Saver struct {
	t      *testing.T
	e      *Engine
	dbPath string
	jobID  string
}

// newM11Saver adds a three-segment job and books two of its segments as
// delivered (no write, no file done, no job done), so the next checkpoint
// has bits to save.
func newM11Saver(t *testing.T) *m11Saver {
	t.Helper()
	e, dbPath := m11Engine(t)
	j, tasks := unitTasks(t, e, threeSegmentNZB, 3)
	for _, tk := range tasks[:2] {
		e.account(tk, func() result { return e.sched.complete(tk) }, &delivery{server: "fake", bytes: 1000})
	}
	s := &m11Saver{t: t, e: e, dbPath: dbPath, jobID: j.rec.ID}
	s.setFailing(true)
	return s
}

func (s *m11Saver) setFailing(failing bool) {
	s.t.Helper()
	if failing {
		m11Raw(s.t, s.dbPath, `CREATE TRIGGER IF NOT EXISTS m11_fail_save BEFORE UPDATE OF done_bytes ON jobs
			BEGIN SELECT RAISE(ABORT, 'm11: disk I/O error'); END`)
	} else {
		m11Raw(s.t, s.dbPath, `DROP TRIGGER IF EXISTS m11_fail_save`)
	}
}

// dirty makes sure the next checkpoint has bits to save.
func (s *m11Saver) dirty() {
	s.e.sched.markDirty([]fileProgress{{Job: s.jobID, File: 0}})
}

// fail runs a checkpoint that must fail in the store.
func (s *m11Saver) fail() {
	s.t.Helper()
	s.setFailing(true)
	s.dirty()
	if err := s.e.checkpoint(s.t.Context()); err == nil {
		s.t.Fatal("checkpoint succeeded, want a store error")
	}
}

// succeed runs a checkpoint that must work, and makes saving fail again.
func (s *m11Saver) succeed() {
	s.t.Helper()
	s.setFailing(false)
	s.dirty()
	if err := s.e.checkpoint(s.t.Context()); err != nil {
		s.t.Fatalf("checkpoint: %v", err)
	}
	s.setFailing(true)
}

// diskWarning returns the disk-full warning of the status.
func (s *m11Saver) diskWarning() (Warning, bool) {
	for _, w := range s.e.Status().Warnings {
		if w.Kind == WarnDiskFull {
			return w, true
		}
	}
	return Warning{}, false
}

// wantRunning fails the test unless the queue is not paused and shows no
// disk warning.
func (s *m11Saver) wantRunning(when string) {
	s.t.Helper()
	if st := s.e.Status(); st.Paused {
		s.t.Errorf("%s: the queue is paused, want it running", when)
	}
	if w, ok := s.diskWarning(); ok {
		s.t.Errorf("%s: status carries %+v, want no disk warning", when, w)
	}
}

// wantPausedForCheckpoint fails the test unless the queue is paused with a
// disk-full warning about the resume state.
func (s *m11Saver) wantPausedForCheckpoint(when string) {
	s.t.Helper()
	if !s.e.Status().Paused {
		s.t.Errorf("%s: the queue is not paused, want it paused", when)
	}
	w, ok := s.diskWarning()
	if !ok {
		s.t.Errorf("%s: no %q warning in %+v", when, WarnDiskFull, s.e.Status().Warnings)
		return
	}
	if !strings.Contains(w.Message, "resume state") {
		s.t.Errorf("%s: warning message %q does not mention the resume state", when, w.Message)
	}
}

// resume.go maxCheckpointFailures: that many failing checkpoints in a row
// pause all downloads with a disk-full warning that says the resume state
// cannot be saved.
func TestCheckpointFailuresPauseTheQueue(t *testing.T) {
	s := newM11Saver(t)
	for i := 1; i < maxCheckpointFailures; i++ {
		s.fail()
		s.wantRunning(fmt.Sprintf("after %d failing checkpoints", i))
	}
	s.fail()
	s.wantPausedForCheckpoint(fmt.Sprintf("after %d failing checkpoints", maxCheckpointFailures))

	// The failed snapshot is not lost: the bits are saved by the first
	// checkpoint that works.
	s.setFailing(false)
	if err := s.e.checkpoint(t.Context()); err != nil {
		t.Fatalf("checkpoint after the store works again: %v", err)
	}
	f, err := s.e.deps.Store.JobFiles(t.Context(), s.jobID)
	if err != nil || len(f) == 0 {
		t.Fatalf("store.JobFiles: %v (%d files)", err, len(f))
	}
	if got := f[0].Done.Count(); got != 2 {
		t.Errorf("stored done bits = %d, want 2", got)
	}
}

// resume.go: a successful checkpoint resets the count of failures in a row.
func TestCheckpointSuccessResetsFailureCount(t *testing.T) {
	s := newM11Saver(t)
	for range maxCheckpointFailures - 1 {
		s.fail()
	}
	s.succeed()
	for range maxCheckpointFailures - 1 {
		s.fail()
	}
	s.wantRunning("after failures, a success and failures again")

	s.fail() // the maxCheckpointFailures-th since the success
	s.wantPausedForCheckpoint("after maxCheckpointFailures failures since the last success")
}

// resume.go: a checkpoint that fails because ctx ended (a stop of the
// engine) is not a store failure and does not count.
func TestCheckpointCancelledContextDoesNotCount(t *testing.T) {
	s := newM11Saver(t)
	s.setFailing(false) // only the context makes these fail
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	for range 2 * maxCheckpointFailures {
		s.dirty()
		if err := s.e.checkpoint(cancelled); err == nil {
			t.Fatal("checkpoint with a cancelled context succeeded, want an error")
		}
	}
	s.wantRunning("after checkpoints with a cancelled context")

	for i := 1; i < maxCheckpointFailures; i++ {
		s.fail()
	}
	s.wantRunning("cancelled checkpoints must not add to the failures")
	s.fail()
	s.wantPausedForCheckpoint("after maxCheckpointFailures real failures")
}

// resume.go: an existing disk warning (here: a write error) is kept; the
// checkpoint failures do not overwrite its message. The queue stays paused.
func TestCheckpointFailuresKeepExistingDiskWarning(t *testing.T) {
	s := newM11Saver(t)
	s.e.diskProblem(t.Context(), errors.New("m11 write error"))
	before, ok := s.diskWarning()
	if !ok {
		t.Fatal("setup: diskProblem set no warning")
	}
	if strings.Contains(before.Message, "resume state") {
		t.Fatalf("setup: the write warning %q already mentions the resume state", before.Message)
	}

	for range maxCheckpointFailures + 1 {
		s.fail()
	}
	after, ok := s.diskWarning()
	if !ok || after != before {
		t.Errorf("warning after the checkpoint failures = %+v (present %v), want the unchanged %+v", after, ok, before)
	}
	if !s.e.Status().Paused {
		t.Error("the queue is not paused")
	}
	n := 0
	for _, w := range s.e.Status().Warnings {
		if w.Kind == WarnDiskFull {
			n++
		}
	}
	if n != 1 {
		t.Errorf("status carries %d disk-full warnings, want 1", n)
	}
}

// resume.go: after the pause the count starts at 0 again, and resuming
// clears the warning like any other disk problem.
func TestCheckpointFailuresCountRestartsAfterPause(t *testing.T) {
	s := newM11Saver(t)
	for range maxCheckpointFailures {
		s.fail()
	}
	s.wantPausedForCheckpoint("first pause")

	if err := s.e.SetPaused(t.Context(), false); err != nil {
		t.Fatalf("SetPaused(false): %v", err)
	}
	s.wantRunning("after resuming")

	for i := 1; i < maxCheckpointFailures; i++ {
		s.fail()
	}
	s.wantRunning("after the resume, fewer than maxCheckpointFailures failures: the count restarts at 0")
	s.fail()
	s.wantPausedForCheckpoint("second pause")
}

// ---------------------------------------------------------------------------
// 4. A job folder the file system refuses.

// jobs.go errJobDir: the error of creating or opening the job directory
// itself carries it; the error of the incomplete folder does not.
func TestOpenJobDirErrors(t *testing.T) {
	t.Run("a regular file where the job directory belongs", func(t *testing.T) {
		incomplete := t.TempDir()
		if err := os.WriteFile(filepath.Join(incomplete, "Release"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		e := &Engine{}
		e.paths.Incomplete = incomplete
		_, err := e.openJobDir("Release")
		if err == nil {
			t.Fatal("openJobDir succeeded, want an error")
		}
		if !errors.Is(err, errJobDir) {
			t.Errorf("error %v does not match errJobDir", err)
		}
		if !jobDirFailed(err) {
			t.Errorf("jobDirFailed(%v) = false, want true", err)
		}
	})

	t.Run("the incomplete folder is a regular file", func(t *testing.T) {
		parent := t.TempDir()
		incomplete := filepath.Join(parent, "incomplete")
		if err := os.WriteFile(incomplete, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		e := &Engine{}
		e.paths.Incomplete = incomplete
		_, err := e.openJobDir("Release")
		if err == nil {
			t.Fatal("openJobDir succeeded, want an error")
		}
		if errors.Is(err, errJobDir) {
			t.Errorf("error %v matches errJobDir, but the fault is in the incomplete folder", err)
		}
		if jobDirFailed(err) {
			t.Errorf("jobDirFailed(%v) = true, want false: this is a disk problem", err)
		}
	})

	t.Run("a healthy job directory", func(t *testing.T) {
		e := &Engine{}
		e.paths.Incomplete = filepath.Join(t.TempDir(), "incomplete")
		root, err := e.openJobDir("Release")
		if err != nil {
			t.Fatalf("openJobDir: %v", err)
		}
		_ = root.Close()
	})
}

// worker.go jobDirFailed: only an error of the job directory itself that
// is caused by its name or type fails the job; EACCES and the like are a
// disk problem and pause the queue.
func TestJobDirFailed(t *testing.T) {
	jobDirErr := func(errno syscall.Errno) error {
		return fmt.Errorf("create job directory %s: %w", "Release", fmt.Errorf("%w: %w", errJobDir, &os.PathError{Op: "mkdirat", Path: "Release", Err: errno}))
	}
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"errJobDir with EINVAL", fmt.Errorf("%w: %w", errJobDir, syscall.EINVAL), true},
		{"errJobDir with ENAMETOOLONG", fmt.Errorf("%w: %w", errJobDir, syscall.ENAMETOOLONG), true},
		{"errJobDir with ENOTDIR", fmt.Errorf("%w: %w", errJobDir, syscall.ENOTDIR), true},
		{"errJobDir with EILSEQ", fmt.Errorf("%w: %w", errJobDir, syscall.EILSEQ), true},
		{"errJobDir with EINVAL in a path error", jobDirErr(syscall.EINVAL), true},
		{"errJobDir with EACCES", fmt.Errorf("%w: %w", errJobDir, syscall.EACCES), false},
		{"errJobDir with EROFS", fmt.Errorf("%w: %w", errJobDir, syscall.EROFS), false},
		{"errJobDir with ENOSPC", fmt.Errorf("%w: %w", errJobDir, syscall.ENOSPC), false},
		{"errJobDir with EIO in a path error", jobDirErr(syscall.EIO), false},
		{"errJobDir with a plain error", fmt.Errorf("%w: boom", errJobDir), false},
		{"EINVAL without errJobDir", fmt.Errorf("create /x/incomplete: %w", syscall.EINVAL), false},
		{"ENOTDIR without errJobDir", fmt.Errorf("open /x/incomplete: %w", syscall.ENOTDIR), false},
		{"errJobGone", errJobGone, false},
		{"nil", nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := jobDirFailed(tt.err); got != tt.want {
				t.Errorf("jobDirFailed(%v) = %v, want %v", tt.err, got, tt.want)
			}
		})
	}
}
