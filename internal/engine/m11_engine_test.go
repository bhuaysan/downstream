package engine_test

// End-to-end tests of the M11 fixes (exported Engine API, nntptest, a real
// store):
//
//  1. per-article replies other than 430/500/501 (423, 451, 503);
//  2. a whole-file crc32 mismatch counts as damage;
//  4. a job folder the file system refuses fails only that job.
//
// The checkpoint fix (3) is tested in m11_unit_test.go, which drives
// checkpoints directly.

import (
	"bufio"
	"bytes"
	"fmt"
	"hash/crc32"
	"net"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"downstream/internal/engine"
	"downstream/internal/nntp/nntptest"
	"downstream/internal/store"
)

// m11Wait bounds every wait of these tests: without the fixes the engine
// hangs (a segment waits for an "unreachable" server for ever), and a
// hang must fail the test, not block it.
const m11Wait = 20 * time.Second

// ---------------------------------------------------------------------------
// A news server that answers every BODY with a fixed status line.

// m11StatusServer speaks just enough NNTP for the engine: greeting,
// AUTHINFO, DATE and QUIT are answered as a healthy server would, and every
// BODY or STAT gets status instead of an article (the reply of a
// reply-rewriting proxy in front of a server). Commands are answered in
// order, so pipelined BODY commands work.
type m11StatusServer struct {
	ln     net.Listener
	status string
	bodies atomic.Int32

	wg    sync.WaitGroup
	mu    sync.Mutex
	conns map[net.Conn]struct{}
}

func m11StartStatusServer(t *testing.T, status string) *m11StatusServer {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("status server listen: %v", err)
	}
	s := &m11StatusServer{ln: ln, status: status, conns: map[net.Conn]struct{}{}}
	s.wg.Add(1)
	go s.accept()
	t.Cleanup(func() {
		_ = ln.Close()
		s.mu.Lock()
		for c := range s.conns {
			_ = c.Close()
		}
		s.mu.Unlock()
		s.wg.Wait()
	})
	return s
}

func (s *m11StatusServer) port() int {
	addr, ok := s.ln.Addr().(*net.TCPAddr)
	if !ok {
		return 0
	}
	return addr.Port
}

func (s *m11StatusServer) accept() {
	defer s.wg.Done()
	for {
		c, err := s.ln.Accept()
		if err != nil {
			return
		}
		s.mu.Lock()
		s.conns[c] = struct{}{}
		s.mu.Unlock()
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			defer func() {
				_ = c.Close()
				s.mu.Lock()
				delete(s.conns, c)
				s.mu.Unlock()
			}()
			s.serve(c)
		}()
	}
}

func (s *m11StatusServer) serve(c net.Conn) {
	w := bufio.NewWriter(c)
	reply := func(line string) bool {
		_, err := w.WriteString(line + "\r\n")
		return err == nil && w.Flush() == nil
	}
	if !reply("200 status server ready") {
		return
	}
	rd := bufio.NewReader(c)
	for {
		line, err := rd.ReadString('\n')
		if err != nil {
			return
		}
		verb, _, _ := strings.Cut(strings.TrimSpace(line), " ")
		var ok bool
		switch strings.ToUpper(verb) {
		case "AUTHINFO":
			ok = reply("281 authentication accepted")
		case "DATE":
			ok = reply("111 " + time.Now().UTC().Format("20060102150405"))
		case "QUIT":
			reply("205 bye")
			return
		case "BODY", "STAT":
			s.bodies.Add(1)
			ok = reply(s.status)
		default:
			ok = reply("500 unknown command")
		}
		if !ok {
			return
		}
	}
}

// m11AddStatusServer stores a server that reaches st.
func m11AddStatusServer(t *testing.T, env *e2eEnv, st *m11StatusServer, name string, priority, conns int) {
	t.Helper()
	env.addServerInput(t, store.ServerInput{
		Name: name, Host: "127.0.0.1", Port: st.port(), Connections: conns, Priority: priority, Enabled: true,
	})
}

// ---------------------------------------------------------------------------
// 1. Per-article replies.

// nntp.md "Error codes that matter" and errors.go: 423 and 451 are "not
// here" replies like 430 (411 as well); 503 is transient but capped
// (worker.go maxArticleRetries). The primary answers every BODY with the
// reply, the backup has all articles: the job completes from the backup and
// the output matches. Without the fix, the segments wait for the primary
// for ever (it is retried without a tried mark and ends up unreachable, but
// stays a candidate).
func TestM11PerArticleReplyFailsOverToBackup(t *testing.T) {
	tests := []struct {
		name   string
		status string
		// retried: the reply is transient, so the primary is asked up to
		// maxArticleRetries times per segment; otherwise once.
		retried bool
	}{
		{name: "411 no such group", status: "411 no such newsgroup"},
		{name: "423 no such article number", status: "423 no such article number"},
		{name: "451 article removed", status: "451 article removed"},
		{name: "503 program fault", status: "503 program fault, try later", retried: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := e2eNewEnv(t)
			f := e2eNewFile("data.bin", 40_000, 8_000, 1101)
			primary := m11StartStatusServer(t, tt.status)
			backup := e2eFakeServer(t, nntptest.Config{}, f)
			m11AddStatusServer(t, env, primary, "Primary", 0, 2)
			env.addServer(t, backup, "Backup", 1, 2)

			r := env.start(t)
			id := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "Per Article Reply", f)}).ID
			job := env.waitState(t, r, id, store.StateCompleted, m11Wait)

			env.assertFile(t, id, f)
			if job.MissingArticles != 0 {
				t.Errorf("MissingArticles = %d, want 0", job.MissingArticles)
			}
			segs := f.segments()
			got := int(primary.bodies.Load())
			if tt.retried {
				if got < segs || got > segs*3 {
					t.Errorf("primary answered %d BODY commands, want between %d and %d (at most 3 attempts per segment)", got, segs, segs*3)
				}
			} else if got != segs {
				t.Errorf("primary answered %d BODY commands, want %d (one miss per segment)", got, segs)
			}
			if got := e2eBodies(backup); got != segs {
				t.Errorf("backup answered %d BODY commands, want %d", got, segs)
			}
			// The account is fine: a per-article reply is not a server
			// failure, so the primary is not made unreachable.
			st := r.eng.Status()
			if st.Paused {
				t.Errorf("the queue is paused (warnings %+v), want it running", st.Warnings)
			}
			if e2eHasWarning(st, engine.WarnServerUnreachable, "") {
				t.Errorf("status carries %+v: per-article replies must not make the primary unreachable", st.Warnings)
			}
		})
	}
}

// doc.go "End of a download": a single server that answers 411, 423, 451 or
// 503 to every BODY ends the job as failed with its articles missing, in
// bounded time. A 503 is retried maxArticleRetries times per segment and
// then counts as a miss; it must not make the server unreachable (the
// segments would wait for it for ever).
func TestM11SingleServerPerArticleReplyEndsTheJob(t *testing.T) {
	tests := []struct {
		name   string
		status string
	}{
		{name: "411", status: "411 no such newsgroup"},
		{name: "423", status: "423 no such article number"},
		{name: "451", status: "451 article removed"},
		{name: "503", status: "503 program fault, try later"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := e2eNewEnv(t)
			f := e2eNewFile("data.bin", 40_000, 8_000, 1102)
			only := m11StartStatusServer(t, tt.status)
			m11AddStatusServer(t, env, only, "Only", 0, 2)

			r := env.start(t)
			id := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "Single Server Reply", f)}).ID
			// No par2 file, so the missing articles fail the job.
			job := env.waitState(t, r, id, store.StateFailed, m11Wait)

			if want := f.segments(); job.MissingArticles != want || job.TotalArticles != want {
				t.Errorf("MissingArticles = %d of %d, want all %d", job.MissingArticles, job.TotalArticles, want)
			}
			if got := int(only.bodies.Load()); got > f.segments()*3 {
				t.Errorf("server answered %d BODY commands, want at most %d (3 attempts per segment)", got, f.segments()*3)
			}
			st := r.eng.Status()
			if st.Paused {
				t.Errorf("the queue is paused, want it running")
			}
			if e2eHasWarning(st, engine.WarnServerUnreachable, "") {
				t.Errorf("status carries %+v: per-article replies must not make the server unreachable", st.Warnings)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// 2. Whole-file crc32.

// m11WithFileCRC returns the body of the last part of a multi-part post with
// crc32=<sum> added to its =yend line (yenc.md: the last part carries the
// whole-file crc32 next to pcrc32). nntptest.BuildPost does not write it.
func m11WithFileCRC(t *testing.T, body []byte, sum uint32) []byte {
	t.Helper()
	trimmed, ok := bytes.CutSuffix(body, []byte("\r\n"))
	if !ok || !bytes.Contains(trimmed, []byte("=yend ")) {
		t.Fatalf("body does not end with an =yend line: %q", body[max(0, len(body)-60):])
	}
	return fmt.Appendf(trimmed, " crc32=%08x\r\n", sum)
}

// m11CRCFile returns a 4-part file and a server that serves it: the last
// part carries a whole-file crc32 that is right or wrong, and the parts in
// damaged have a wrong pcrc32.
func m11CRCFile(t *testing.T, seed uint64, fileCRCRight bool, damaged ...int) (e2eFile, *nntptest.Server) {
	t.Helper()
	f := e2eNewFile("data.bin", 32_000, 8_000, seed)
	sum := crc32.ChecksumIEEE(f.Data)
	if !fileCRCRight {
		sum ^= 0xDEADBEEF
	}
	srv := nntptest.Start(t, nntptest.Config{})
	last := f.segments() - 1
	for i, a := range f.Post.Articles {
		body := a.Body
		for _, d := range damaged {
			if d == i {
				body = e2eBreakCRC(t, body)
			}
		}
		if i == last {
			body = m11WithFileCRC(t, body, sum)
		}
		srv.AddArticle(a.MessageID, body)
	}
	return f, srv
}

// finish.go fileDone: a checked mismatch of the whole-file crc32 (every
// part written this session, every part crc right) is damage on the file:
// its damaged count becomes 1 when it was 0, and stays as it is when
// segments were damaged already. yenc.md "Validation": the whole-file crc32
// is checked after the last part. The control cases show that a matching
// file crc32 adds nothing.
func TestM11WholeFileCRCMismatchIsDamage(t *testing.T) {
	tests := []struct {
		name         string
		fileCRCRight bool
		damaged      []int
		want         int
	}{
		{name: "wrong file crc, every part crc right", fileCRCRight: false, want: 1},
		{name: "right file crc, every part crc right", fileCRCRight: true, want: 0},
		{name: "wrong file crc and one damaged part: stays 1", fileCRCRight: false, damaged: []int{1}, want: 1},
		{name: "wrong file crc and two damaged parts: stays 2", fileCRCRight: false, damaged: []int{0, 2}, want: 2},
		{name: "right file crc and one damaged part", fileCRCRight: true, damaged: []int{2}, want: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name+"/no post-processing", func(t *testing.T) {
			env := e2eNewEnv(t)
			f, srv := m11CRCFile(t, 1111, tt.fileCRCRight, tt.damaged...)
			env.addServer(t, srv, "Primary", 0, 2)

			eng := env.newEngine(nil)
			evs := e2eSubscribe(t, eng, nil)
			r := e2eRunEngine(t, eng)
			id := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "File CRC", f)}).ID
			env.waitCompleted(t, r, id)
			env.assertFile(t, id, f) // the data itself is fine

			ev := evs.waitFor(t, r, "history.added of "+id, e2eHistoryAdded(id, store.StateCompleted))
			published, ok := ev.Data.(store.HistoryEntry)
			if !ok {
				t.Fatalf("history.added data is %T, want store.HistoryEntry", ev.Data)
			}
			stored, err := env.st.HistoryEntry(t.Context(), id)
			if err != nil {
				t.Fatalf("store.HistoryEntry: %v", err)
			}
			wantDamaged := tt.want > 0
			if published.Damaged != wantDamaged {
				t.Errorf("history.added Damaged = %v, want %v", published.Damaged, wantDamaged)
			}
			if stored.Damaged != wantDamaged {
				t.Errorf("stored HistoryEntry.Damaged = %v, want %v", stored.Damaged, wantDamaged)
			}
			if got := dmgStored(t, env, id); got != tt.want {
				t.Errorf("stored damaged segments = %d, want %d", got, tt.want)
			}
		})

		t.Run(tt.name+"/post-processing", func(t *testing.T) {
			env := e2eNewEnv(t)
			f, srv := m11CRCFile(t, 1112, tt.fileCRCRight, tt.damaged...)
			env.addServer(t, srv, "Primary", 0, 2)

			fk := newPPFake(t, env)
			r := ppStart(t, env, fk)
			id := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "File CRC PP", f)}).ID
			env.waitCompleted(t, r, id)

			if got := fk.count(); got != 1 {
				t.Fatalf("Process was called %d times, want 1", got)
			}
			pj := fk.call(0).Job
			if pj.DamagedArticles != tt.want {
				t.Errorf("Job.DamagedArticles = %d, want %d", pj.DamagedArticles, tt.want)
			}
			if len(pj.Files) != 1 {
				t.Fatalf("Job has %d files, want 1", len(pj.Files))
			}
			if got := pj.Files[0].BadArticles; got != tt.want {
				t.Errorf("Files[0].BadArticles = %d, want %d", got, tt.want)
			}
			if pj.MissingArticles != 0 {
				t.Errorf("Job.MissingArticles = %d, want 0", pj.MissingArticles)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// 4. A job folder the file system refuses.

// doc.go "End of a download" and jobs.go errJobDir: when the job's own
// folder cannot be created because of its name or type (here ENOTDIR: a
// regular file has the folder's name), only that job fails, with a reason
// that names the folder. The queue is not paused and shows no disk
// warning, and the next job completes. (ENAMETOOLONG is not reachable on
// Linux, names are capped at 255 bytes; ENOTDIR is in the same set.)
func TestM11JobFolderRefusedFailsOnlyThatJob(t *testing.T) {
	env := e2eNewEnv(t)
	broken := e2eNewFile("broken.bin", 24_000, 8_000, 1121)
	healthy := e2eNewFile("healthy.bin", 24_000, 8_000, 1122)
	srv := e2eFakeServer(t, nntptest.Config{}, broken, healthy)
	env.addServer(t, srv, "Primary", 0, 2)

	eng := env.newEngine(nil)
	evs := e2eSubscribe(t, eng, nil)
	// Added before Run: nothing is downloaded yet, so the test can put the
	// obstacle in place before the job's first segment is written.
	brokenID := e2eAdd(t, eng, engine.AddRequest{Data: e2eNZB(t, "Broken Folder", broken)}).ID
	healthyID := e2eAdd(t, eng, engine.AddRequest{Data: e2eNZB(t, "Healthy Folder", healthy)}).ID
	dir := env.job(t, brokenID).Dir
	if dir == "" || dir == env.job(t, healthyID).Dir {
		t.Fatalf("setup: job directories %q and %q must be set and differ", dir, env.job(t, healthyID).Dir)
	}
	if err := os.MkdirAll(env.paths.Incomplete, 0o750); err != nil {
		t.Fatalf("create the incomplete folder: %v", err)
	}
	if err := os.WriteFile(env.jobDir(t, brokenID), []byte("not a folder"), 0o600); err != nil {
		t.Fatalf("create the obstacle: %v", err)
	}

	r := e2eRunEngine(t, eng)
	job := env.waitState(t, r, brokenID, store.StateFailed, m11Wait)
	if !strings.Contains(job.FailureReason, dir) {
		t.Errorf("failure reason %q does not name the folder %q", job.FailureReason, dir)
	}
	env.waitState(t, r, healthyID, store.StateCompleted, m11Wait)
	env.assertFile(t, healthyID, healthy)

	st := r.eng.Status()
	if st.Paused {
		t.Errorf("the queue is paused, want it running")
	}
	if e2eHasWarning(st, engine.WarnDiskFull, "") {
		t.Errorf("status carries %+v, want no disk-full warning", st.Warnings)
	}
	if n := evs.count(e2eQueuePaused(true)); n != 0 {
		t.Errorf("queue.paused(true) was published %d times, want 0", n)
	}
	// The obstacle is still the regular file it was: nothing replaced it.
	if fi, err := os.Stat(env.jobDir(t, brokenID)); err != nil || !fi.Mode().IsRegular() {
		t.Errorf("the obstacle changed: %v, %v", fi, err)
	}
}
