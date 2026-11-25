package engine_test

// Tests of the final review of the post-processing integration:
//
//   - files that post-processing changed on disk (repair rewrites, replaces
//     and renames them) are not "replaced" files when the job goes back to
//     downloading for more recovery blocks, also across a restart
//     (docs/postproc.md "Asking the engine for more recovery blocks");
//   - a download retry of a job whose "failed" stage row was never saved
//     (docs/postproc.md "Retry").

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"downstream/internal/engine"
	"downstream/internal/nntp/nntptest"
	"downstream/internal/postproc"
	"downstream/internal/store"
)

// ---------------------------------------------------------------------------
// A counting proxy: nntptest counts BODY commands per server only, and these
// tests need the count per message id.

// frProxy forwards TCP connections to target and counts the BODY commands of
// the clients by message id.
type frProxy struct {
	ln     net.Listener
	target *nntptest.Server
	wg     sync.WaitGroup

	mu     sync.Mutex
	counts map[string]int
	conns  map[net.Conn]struct{}
}

// frStartProxy listens on 127.0.0.1 and forwards to target; t.Cleanup closes
// it and waits for its goroutines.
func frStartProxy(t *testing.T, target *nntptest.Server) *frProxy {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("proxy listen: %v", err)
	}
	p := &frProxy{ln: ln, target: target, counts: map[string]int{}, conns: map[net.Conn]struct{}{}}
	p.wg.Add(1)
	go p.accept()
	t.Cleanup(func() {
		_ = ln.Close()
		p.mu.Lock()
		for c := range p.conns {
			_ = c.Close()
		}
		p.mu.Unlock()
		p.wg.Wait()
	})
	return p
}

func (p *frProxy) port() int {
	addr, ok := p.ln.Addr().(*net.TCPAddr)
	if !ok {
		return 0
	}
	return addr.Port
}

func (p *frProxy) track(c net.Conn, add bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if add {
		p.conns[c] = struct{}{}
	} else {
		delete(p.conns, c)
	}
}

func (p *frProxy) accept() {
	defer p.wg.Done()
	for {
		in, err := p.ln.Accept()
		if err != nil {
			return
		}
		out, err := (&net.Dialer{}).DialContext(context.Background(), "tcp", fmt.Sprintf("%s:%d", p.target.Host(), p.target.Port()))
		if err != nil {
			_ = in.Close()
			continue
		}
		p.track(in, true)
		p.track(out, true)
		var once sync.Once
		closeBoth := func() {
			once.Do(func() {
				_ = in.Close()
				_ = out.Close()
				p.track(in, false)
				p.track(out, false)
			})
		}
		p.wg.Add(2)
		go func() { defer p.wg.Done(); defer closeBoth(); p.forwardCommands(out, in) }()
		go func() { defer p.wg.Done(); defer closeBoth(); _, _ = io.Copy(in, out) }()
	}
}

// forwardCommands copies the command lines of the client to the server and
// counts the BODY commands.
func (p *frProxy) forwardCommands(server io.Writer, client io.Reader) {
	rd := bufio.NewReader(client)
	for {
		line, err := rd.ReadString('\n')
		if line != "" {
			if f := strings.Fields(line); len(f) >= 2 && strings.EqualFold(f[0], "BODY") {
				p.mu.Lock()
				p.counts[strings.Trim(f[1], "<>")]++
				p.mu.Unlock()
			}
			if _, werr := io.WriteString(server, line); werr != nil {
				return
			}
		}
		if err != nil {
			return
		}
	}
}

// bodies returns how often message id was requested with BODY.
func (p *frProxy) bodies(id string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.counts[id]
}

// ofFile returns the BODY counts of the articles of f, in segment order.
func (p *frProxy) ofFile(f e2eFile) []int {
	out := make([]int, len(f.Post.Articles))
	for i, a := range f.Post.Articles {
		out[i] = p.bodies(a.MessageID)
	}
	return out
}

// frAddProxied stores a server that reaches the fake through the proxy.
func frAddProxied(t *testing.T, env *e2eEnv, p *frProxy, conns int) {
	t.Helper()
	env.addServerInput(t, store.ServerInput{
		Name: "Primary", Host: "127.0.0.1", Port: p.port(), Connections: conns, Priority: 0, Enabled: true,
	})
}

// frAssertFetchedOnce fails unless every article of f was requested exactly
// want times.
func frAssertFetchedOnce(t *testing.T, p *frProxy, f e2eFile, want int, why string) {
	t.Helper()
	for i, n := range p.ofFile(f) {
		if n != want {
			t.Errorf("%s: article %d was requested with BODY %d times, want %d (%s)", f.Name, i, n, want, why)
		}
	}
}

// ---------------------------------------------------------------------------
// What post-processing does to files.

// frMod is one change a repair makes to a file of the job directory.
type frMod struct {
	name  string
	apply func(dir string) error
}

// frRewriteInPlace overwrites file name with other content of the same size
// in the same inode, as a repair that fixes blocks in place does. The
// modification time is set far ahead, so coarse file system timestamps can
// not hide the change.
func frRewriteInPlace(name string) frMod {
	return frMod{name: "rewrite " + name + " in place", apply: func(dir string) error {
		path := filepath.Join(dir, name)
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for i := range data {
			data[i] ^= 0xFF
		}
		f, err := os.OpenFile(path, os.O_WRONLY, 0)
		if err != nil {
			return err
		}
		if _, err := f.WriteAt(data, 0); err != nil {
			_ = f.Close()
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
		later := time.Now().Add(time.Hour)
		return os.Chtimes(path, later, later)
	}}
}

// frReplaceInode writes the repaired copy of file name to a temporary file
// and renames it over the original, as par2 does: same name, same size, new
// inode.
func frReplaceInode(name string) frMod {
	return frMod{name: "replace " + name + " by a new inode", apply: func(dir string) error {
		path := filepath.Join(dir, name)
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for i := range data {
			data[i] ^= 0x5A
		}
		tmp := path + ".par2tmp"
		if err := os.WriteFile(tmp, data, 0o640); err != nil {
			return err
		}
		return os.Rename(tmp, path)
	}}
}

// frRename renames file name to to, as par2 does with a misnamed file.
func frRename(name, to string) frMod {
	return frMod{name: "rename " + name + " to " + to, apply: func(dir string) error {
		return os.Rename(filepath.Join(dir, name), filepath.Join(dir, to))
	}}
}

// frRepairThenNeedBlocks is a script that enters verifying and repairing,
// changes the files of the job as mods say, runs after (when set) and asks
// for blocks recovery blocks.
func frRepairThenNeedBlocks(t *testing.T, mods []frMod, blocks int, after func()) ppFunc {
	return func(ctx context.Context, j postproc.Job, r postproc.Reporter) postproc.Outcome {
		if !ppStages(ctx, r, j.ID, store.StateVerifying, store.StateRepairing) {
			return postproc.Outcome{}
		}
		for _, m := range mods {
			if err := m.apply(j.Dir); err != nil {
				t.Errorf("%s: %v", m.name, err)
			}
		}
		if after != nil {
			after()
		}
		return postproc.Outcome{Status: store.StateDownloading, NeedBlocks: blocks}
	}
}

// frWaitCompleted waits for the job to complete. Unlike waitCompleted it
// fails at once when the job is paused, with the job's log, which is how an
// engine that takes the repaired files for replaced ones ends.
func frWaitCompleted(t *testing.T, env *e2eEnv, r *e2eRun, id string) store.Job {
	t.Helper()
	var job store.Job
	e2eWait(t, r, e2eWaitTimeout, "job "+id+" to complete", func() (bool, string) {
		job = env.job(t, id)
		switch job.State {
		case store.StateCompleted:
			return true, ""
		case store.StateFailed:
			t.Fatalf("job %s failed: %q", id, job.FailureReason)
		case store.StatePaused:
			log, _ := env.st.JobLog(context.Background(), id)
			t.Fatalf("job %s is paused (the files post-processing changed were taken for replaced ones); log: %+v", id, log)
		}
		return false, fmt.Sprintf("state %q", job.State)
	})
	return job
}

// frAssertQuietLog fails when the log of job id has a warning or error, or
// a line about changed, replaced or removed files.
func frAssertQuietLog(t *testing.T, env *e2eEnv, id string) {
	t.Helper()
	log, err := env.st.JobLog(t.Context(), id)
	if err != nil {
		t.Fatalf("store.JobLog: %v", err)
	}
	for _, l := range log {
		msg := strings.ToLower(l.Message)
		if l.Level == "warn" || l.Level == "error" ||
			strings.Contains(msg, "replaced") || strings.Contains(msg, "changed on disk") || strings.Contains(msg, "removed") {
			t.Errorf("job log has a line that says files changed: %+v", l)
		}
	}
}

// frNeedBlocksFiles is the job of the NeedBlocks tests: three data files, a
// par2 index and two held-back volumes. NeedBlocks 1 releases the one-block
// volume (vol00+01) only.
type frNeedBlocksFiles struct {
	a, b, c, idx, v1, v2 e2eFile
}

func frNewNeedBlocksFiles() frNeedBlocksFiles {
	return frNeedBlocksFiles{
		a:   e2eNewFile("a.bin", 40_000, 8_000, 901),           // 5 segments
		b:   e2eNewFile("b.bin", 32_000, 8_000, 902),           // 4 segments
		c:   e2eNewFile("c.bin", 24_000, 8_000, 903),           // 3 segments
		idx: e2eNewFile("x.par2", 4_000, 4_000, 904),           // 1 segment
		v1:  e2eNewFile("x.vol00+01.par2", 8_000, 4_000, 905),  // 1 block, 2 segments
		v2:  e2eNewFile("x.vol01+02.par2", 12_000, 4_000, 906), // 2 blocks, 3 segments
	}
}

func (f frNeedBlocksFiles) all() []e2eFile { return []e2eFile{f.a, f.b, f.c, f.idx, f.v1, f.v2} }

// data returns the files the first pass downloads: they are never fetched
// again.
func (f frNeedBlocksFiles) data() []e2eFile { return []e2eFile{f.a, f.b, f.c, f.idx} }

// frModCases are the changes a repair makes, alone and together.
func frModCases() []struct {
	name string
	mods []frMod
	// renamed: the original name of a renamed file is gone for good.
	renamed []string
} {
	return []struct {
		name    string
		mods    []frMod
		renamed []string
	}{
		{name: "rewritten in place", mods: []frMod{frRewriteInPlace("a.bin")}},
		{name: "replaced by a new inode", mods: []frMod{frReplaceInode("b.bin")}},
		{name: "renamed", mods: []frMod{frRename("c.bin", "c.bin.1")}, renamed: []string{"c.bin"}},
		{
			name:    "rewritten, replaced and renamed",
			mods:    []frMod{frRewriteInPlace("a.bin"), frReplaceInode("b.bin"), frRename("c.bin", "c.bin.1")},
			renamed: []string{"c.bin"},
		},
	}
}

// postproc.md "Asking the engine for more recovery blocks": the files of the
// job belong to post-processing from its first pass on. Repair rewrites,
// replaces and renames them, so the job that goes back to downloading for
// more blocks must not take that for a file "removed or replaced on disk":
// it is not paused, nothing is logged, the data files are not fetched again,
// and the second Process call (Start verifying) happens.
func TestPostProcNeedBlocksAfterRepairChangedFiles(t *testing.T) {
	for _, tc := range frModCases() {
		t.Run(tc.name, func(t *testing.T) {
			env := e2eNewEnv(t)
			files := frNewNeedBlocksFiles()
			srv := e2eFakeServer(t, nntptest.Config{}, files.all()...)
			proxy := frStartProxy(t, srv)
			frAddProxied(t, env, proxy, 4)

			fk := newPPFake(t, env)
			fk.scripts = []ppFunc{frRepairThenNeedBlocks(t, tc.mods, 1, nil)}
			r := ppStart(t, env, fk)
			evs := e2eSubscribe(t, r.eng, nil)
			id := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "Repair Changed Files", files.all()...)}).ID
			frWaitCompleted(t, env, r, id)

			if n := fk.count(); n != 2 {
				t.Fatalf("Process was called %d times, want 2", n)
			}
			if got := fk.call(1).Job.Start; got != store.StateVerifying {
				t.Errorf("second Process call Start = %q, want verifying", got)
			}
			if states := ppStatesOfEnded(t, r, evs, id, store.StateCompleted); slices.Contains(states, store.StatePaused) {
				t.Errorf("job.updated states = %v, want the job never paused", states)
			}
			frAssertQuietLog(t, env, id)

			// Only the released volume was fetched; nothing else again.
			for _, f := range files.data() {
				frAssertFetchedOnce(t, proxy, f, 1, "post-processing changed the file, which does not make it a lost one")
			}
			frAssertFetchedOnce(t, proxy, files.v1, 1, "the released volume")
			frAssertFetchedOnce(t, proxy, files.v2, 0, "not needed for 1 block")
			env.assertFile(t, id, files.v1)
			env.assertAbsent(t, id, files.v2.Name)
			for _, name := range tc.renamed {
				env.assertAbsent(t, id, name)
			}
		})
	}
}

// Same as above, but the engine is stopped while the released volume is
// still downloading (the server stalls its articles) and a new engine takes
// over on the same store and directory: the job is loaded in the downloading
// stage with files that post-processing changed on disk. loadJob must not
// clear their bits (a renamed file has no file of its name and size any
// more), so no data file is fetched again, and the job completes.
func TestPostProcNeedBlocksAfterRepairChangedFilesSurvivesRestart(t *testing.T) {
	for _, tc := range frModCases() {
		t.Run(tc.name, func(t *testing.T) {
			env := e2eNewEnv(t)
			files := frNewNeedBlocksFiles()
			srv := e2eFakeServer(t, nntptest.Config{}, files.all()...)
			proxy := frStartProxy(t, srv)
			frAddProxied(t, env, proxy, 4)

			fk1 := newPPFake(t, env)
			// Every BODY after the first Process call stalls: the volume's
			// articles are requested but never answered.
			fk1.scripts = []ppFunc{frRepairThenNeedBlocks(t, tc.mods, 1, func() { srv.StallNext(1000) })}
			r1 := ppStart(t, env, fk1)
			id := e2eAdd(t, r1.eng, engine.AddRequest{Data: e2eNZB(t, "Repair Changed Files Restart", files.all()...)}).ID
			e2eWait(t, r1, e2eWaitTimeout, "a BODY command for the released volume", func() (bool, string) {
				n := 0
				for _, c := range proxy.ofFile(files.v1) {
					n += c
				}
				return n > 0, fmt.Sprintf("%d BODY commands for %s", n, files.v1.Name)
			})
			if got := fk1.count(); got != 1 {
				t.Fatalf("Process was called %d times before the stop, want 1", got)
			}
			r1.stop(t)
			if got := env.job(t, id).State; e2eTerminal(got) || got == store.StatePaused {
				t.Fatalf("stored state after the stop = %q, want the job downloading or queued", got)
			}
			srv.StallNext(0)

			fk2 := newPPFake(t, env)
			r2 := ppStart(t, env, fk2)
			frWaitCompleted(t, env, r2, id)

			if n := fk2.count(); n != 1 {
				t.Errorf("the second engine called Process %d times, want 1", n)
			} else if got := fk2.call(0).Job.Start; got != store.StateVerifying {
				t.Errorf("Start after the restart = %q, want verifying", got)
			}
			frAssertQuietLog(t, env, id)
			for _, f := range files.data() {
				frAssertFetchedOnce(t, proxy, f, 1, "after the restart the changed files are not fetched again")
			}
			for i, n := range proxy.ofFile(files.v1) {
				if n < 1 || n > 2 {
					t.Errorf("%s: article %d was requested %d times, want 1 or 2 (interrupted once)", files.v1.Name, i, n)
				}
			}
			frAssertFetchedOnce(t, proxy, files.v2, 0, "not needed for 1 block")
			env.assertFile(t, id, files.v1)
			env.assertAbsent(t, id, files.v2.Name)
			for _, name := range tc.renamed {
				env.assertAbsent(t, id, name)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Retry of a download whose "failed" stage row is missing.

// frBlockFailedRow makes saving the "failed" stage row fail, as when the
// store errors right at the end of a job.
const frBlockFailedRow = `CREATE TRIGGER fr_block_failed_stage BEFORE INSERT ON job_stages
	WHEN NEW.stage = 'failed' BEGIN SELECT RAISE(ABORT, 'x'); END`

// frLastStage returns the stage of the last row of the job's stage timings.
func frLastStage(t *testing.T, env *e2eEnv, id string) store.JobState {
	t.Helper()
	stages, err := env.st.JobStages(t.Context(), id)
	if err != nil {
		t.Fatalf("store.JobStages: %v", err)
	}
	if len(stages) == 0 {
		t.Fatal("the job has no stage rows")
	}
	return stages[len(stages)-1].Stage
}

// postproc.md "Retry": a download retry puts the job back to "queued" and,
// when nothing is left to fetch, runs post-processing from verifying. That
// holds when the last stage row is a post-processing one because the
// "failed" row could not be saved: the stage row of the failed run must not
// make the retry start Process at "queued" (a state, not a stage) or skip
// the download.
func TestPostProcRetryDownloadWhenFailedStageRowIsMissing(t *testing.T) {
	tests := []struct {
		name      string
		failStage store.JobState
		// blockRow: the failed stage row cannot be saved. false is the
		// control: the row is saved and the last row is "failed".
		blockRow bool
	}{
		{name: "failed in verifying", failStage: store.StateVerifying, blockRow: true},
		{name: "failed in repairing", failStage: store.StateRepairing, blockRow: true},
		{name: "failed in extracting", failStage: store.StateExtracting, blockRow: true},
		{name: "failed in cleaning", failStage: store.StateCleaning, blockRow: true},
		{name: "control: failed row saved", failStage: store.StateVerifying, blockRow: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := e2eNewEnv(t)
			data := e2eNewFile("data.bin", 40_000, 8_000, 911)
			srv := e2eFakeServer(t, nntptest.Config{}, data)
			env.addServer(t, srv, "Primary", 0, 4)
			if tc.blockRow {
				env.rawExec(t, frBlockFailedRow)
			}

			fk := newPPFake(t, env)
			fk.scripts = []ppFunc{fk.failAt(tc.failStage, "It failed.")}
			r := ppStart(t, env, fk)
			id := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "Retry Missing Row", data)}).ID
			ppWaitFailed(t, env, r, id)

			// The setup is what the test says it is.
			wantLast := store.StateFailed
			if tc.blockRow {
				wantLast = tc.failStage
			}
			if got := frLastStage(t, env, id); got != wantLast {
				t.Fatalf("last stage row after the failure = %q, want %q", got, wantLast)
			}
			if tc.blockRow {
				env.rawExec(t, `DROP TRIGGER fr_block_failed_stage`)
			}
			base := e2eBodies(srv)

			e2eMust(t, r, "RetryJob(download)", func() error {
				_, err := r.eng.RetryJob(t.Context(), id, engine.RetryDownload)
				return err
			})
			ppWaitCalls(t, env, r, fk, id, 2)
			if got := fk.call(1).Job.Start; got != store.StateVerifying {
				t.Errorf("Process after the download retry started at %q, want verifying", got)
			}
			env.waitCompleted(t, r, id)
			if n := fk.count(); n != 2 {
				t.Errorf("Process was called %d times, want 2", n)
			}
			if got := e2eBodies(srv); got != base {
				t.Errorf("%d BODY commands after the retry, want %d: nothing was missing", got-base, 0)
			}
			if h, err := env.st.HistoryEntry(t.Context(), id); err != nil || h.Status != store.StateCompleted {
				t.Errorf("history entry = %+v, %v; want a completed entry", h, err)
			}
		})
	}
}

// Same retry, but one article was missing in the first run: the download
// retry fetches it first, and Process runs from verifying only after that,
// not at once with the stage of the retry.
func TestPostProcRetryDownloadFetchesMissingBeforeProcessWhenFailedStageRowIsMissing(t *testing.T) {
	env := e2eNewEnv(t)
	data := e2eNewFile("data.bin", 40_000, 8_000, 921)
	srv := nntptest.Start(t, nntptest.Config{})
	const gone = 2
	for i, a := range data.Post.Articles {
		if i != gone {
			srv.AddArticle(a.MessageID, a.Body)
		}
	}
	env.addServer(t, srv, "Primary", 0, 4)
	env.rawExec(t, frBlockFailedRow)

	fk := newPPFake(t, env)
	var bodiesAtSecondCall, base int
	var mu sync.Mutex
	fk.scripts = []ppFunc{
		fk.failAt(store.StateVerifying, "Repair failed: not enough data."),
		func(ctx context.Context, j postproc.Job, r postproc.Reporter) postproc.Outcome {
			mu.Lock()
			bodiesAtSecondCall = e2eBodies(srv)
			mu.Unlock()
			return fk.complete(ctx, j, r)
		},
	}
	r := ppStart(t, env, fk)
	id := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "Retry Missing Row Download", data)}).ID
	job := ppWaitFailed(t, env, r, id)
	if job.MissingArticles != 1 {
		t.Fatalf("missing articles after the first run = %d, want 1", job.MissingArticles)
	}
	if got := frLastStage(t, env, id); got != store.StateVerifying {
		t.Fatalf("last stage row after the failure = %q, want verifying", got)
	}
	env.rawExec(t, `DROP TRIGGER fr_block_failed_stage`)
	missing := data.article(gone)
	srv.AddArticle(missing.MessageID, missing.Body)
	base = e2eBodies(srv)

	e2eMust(t, r, "RetryJob(download)", func() error {
		_, err := r.eng.RetryJob(t.Context(), id, engine.RetryDownload)
		return err
	})
	ppWaitCalls(t, env, r, fk, id, 2)
	env.waitCompleted(t, r, id)

	if got := fk.call(1).Job.Start; got != store.StateVerifying {
		t.Errorf("Process after the download retry started at %q, want verifying", got)
	}
	mu.Lock()
	got := bodiesAtSecondCall
	mu.Unlock()
	if got != base+1 {
		t.Errorf("%d BODY commands before the second Process call, want %d: the missing article is fetched first", got-base, 1)
	}
	if got := fk.call(1).Job.MissingArticles; got != 0 {
		t.Errorf("second Process call MissingArticles = %d, want 0 after the download", got)
	}
	if got := e2eBodies(srv) - base; got != 1 {
		t.Errorf("the retry fetched %d articles, want 1 (the missing one)", got)
	}
	env.assertFile(t, id, data)
}

// ---------------------------------------------------------------------------
// Retry of a download when a complete file is gone.

// frGoneFile is what the retry tests of a missing complete file leave for the
// assertions.
type frGoneFile struct {
	env   *e2eEnv
	id    string
	proxy *frProxy
	gone  e2eFile
	kept  e2eFile
	fk    *ppFake
	// onDiskAtStart is set by the retried Process call: the size of the
	// deleted file on disk when Process started, -1 when it was absent.
	mu            sync.Mutex
	onDiskAtStart int64
}

func (g *frGoneFile) sizeAtProcess() int64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.onDiskAtStart
}

// frRetryGoneFile fails a fully downloaded job in post-processing, deletes a
// complete data file from its directory and retries the download. With
// restart, the queue is paused before the retry, so nothing downloads, and
// the engine is stopped and replaced by a new one that unpauses the queue.
// It returns after the job completed.
func frRetryGoneFile(t *testing.T, failStage store.JobState, restart bool) *frGoneFile {
	t.Helper()
	env := e2eNewEnv(t)
	g := &frGoneFile{
		env:           env,
		gone:          e2eNewFile("data.bin", 40_000, 8_000, 931),
		kept:          e2eNewFile("other.bin", 24_000, 8_000, 932),
		onDiskAtStart: -1,
	}
	srv := e2eFakeServer(t, nntptest.Config{}, g.gone, g.kept)
	g.proxy = frStartProxy(t, srv)
	frAddProxied(t, env, g.proxy, 4)

	// The retried Process call records whether the file is back.
	record := func(fk *ppFake) ppFunc {
		return func(ctx context.Context, j postproc.Job, rep postproc.Reporter) postproc.Outcome {
			size := int64(-1)
			if st, err := os.Stat(filepath.Join(j.Dir, g.gone.Name)); err == nil {
				size = st.Size()
			}
			g.mu.Lock()
			g.onDiskAtStart = size
			g.mu.Unlock()
			return fk.complete(ctx, j, rep)
		}
	}
	fk1 := newPPFake(t, env)
	fk1.scripts = []ppFunc{fk1.failAt(failStage, "It failed."), record(fk1)}
	g.fk = fk1
	r := ppStart(t, env, fk1)
	g.id = e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "Retry Gone File", g.gone, g.kept)}).ID
	ppWaitFailed(t, env, r, g.id)
	frAssertFetchedOnce(t, g.proxy, g.gone, 1, "first run")

	// Post-processing ran: stage rows with post states exist.
	if err := os.Remove(env.filePath(t, g.id, g.gone.Name)); err != nil {
		t.Fatalf("delete the complete file: %v", err)
	}

	if restart {
		e2eMust(t, r, "SetPaused(true)", func() error { return r.eng.SetPaused(t.Context(), true) })
	}
	e2eMust(t, r, "RetryJob(download)", func() error {
		_, err := r.eng.RetryJob(t.Context(), g.id, engine.RetryDownload)
		return err
	})
	if restart {
		ppNoMoreCalls(t, fk1, 1, "nothing is downloaded or post-processed while the queue is paused")
		r.stop(t)
		fk2 := newPPFake(t, env)
		fk2.def = record(fk2)
		g.fk = fk2
		r = ppStart(t, env, fk2)
		e2eMust(t, r, "SetPaused(false) after the restart", func() error { return r.eng.SetPaused(t.Context(), false) })
	}
	wantCalls := 2
	if restart {
		wantCalls = 1
	}
	ppWaitCalls(t, env, r, g.fk, g.id, wantCalls)
	env.waitCompleted(t, r, g.id)
	return g
}

// postproc.md "Retry": a download retry fetches the segments that were
// missing and the files that are gone. A complete file that vanished from
// the job directory after post-processing ran is gone: its articles are
// fetched again, and Process runs from verifying only after that.
func TestPostProcRetryDownloadFetchesGoneCompleteFiles(t *testing.T) {
	tests := []struct {
		name      string
		failStage store.JobState
		restart   bool
	}{
		{name: "failed in verifying", failStage: store.StateVerifying},
		{name: "failed in cleaning", failStage: store.StateCleaning},
		// The engine stops right after the retry and a new one downloads.
		{name: "failed in verifying, restart after the retry", failStage: store.StateVerifying, restart: true},
		{name: "failed in cleaning, restart after the retry", failStage: store.StateCleaning, restart: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			g := frRetryGoneFile(t, tc.failStage, tc.restart)

			frAssertFetchedOnce(t, g.proxy, g.gone, 2, "the deleted file is fetched again")
			frAssertFetchedOnce(t, g.proxy, g.kept, 1, "the file that is still there is not")
			g.env.assertFile(t, g.id, g.gone)
			g.env.assertFile(t, g.id, g.kept)
			if got := g.sizeAtProcess(); got != int64(len(g.gone.Data)) {
				t.Errorf("size of %s when the retried Process call started = %d, want %d: the download comes first",
					g.gone.Name, got, len(g.gone.Data))
			}
			want := 2
			if tc.restart {
				want = 1 // the fake of the second engine
			}
			if n := g.fk.count(); n != want {
				t.Fatalf("Process was called %d times (by the last engine), want %d", n, want)
			}
			if got := g.fk.call(want - 1).Job.Start; got != store.StateVerifying {
				t.Errorf("the retried Process call started at %q, want verifying", got)
			}
		})
	}
}

// postproc.md "Retry" and "Restart": the stage row of the failed run says
// "cleaning" (or "verifying") when the "failed" row was not saved. A download
// retry that is interrupted before Process enters a stage must not make a
// restart go on with that stage: the retry is a new run and starts at
// verifying. Process is called with Start verifying, not cleaning, and the job
// completes.
func TestPostProcRetryDownloadWhenFailedStageRowIsMissingSurvivesRestart(t *testing.T) {
	tests := []struct {
		name      string
		failStage store.JobState
		// pause: the retried job is paused (PauseJob) while Process is held, and
		// resumed after the restart; otherwise the engine stops with the job
		// queued.
		pause bool
	}{
		{name: "failed in cleaning, paused", failStage: store.StateCleaning, pause: true},
		{name: "failed in cleaning, stopped while queued", failStage: store.StateCleaning},
		{name: "failed in verifying, paused", failStage: store.StateVerifying, pause: true},
		{name: "failed in verifying, stopped while queued", failStage: store.StateVerifying},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := e2eNewEnv(t)
			data := e2eNewFile("data.bin", 40_000, 8_000, 941)
			srv := e2eFakeServer(t, nntptest.Config{}, data)
			env.addServer(t, srv, "Primary", 0, 4)
			env.rawExec(t, frBlockFailedRow)

			fk1 := newPPFake(t, env)
			held := fk1.gate()
			fk1.scripts = []ppFunc{
				fk1.failAt(tc.failStage, "It failed."),
				// The retried run: held before its first Stage.
				func(ctx context.Context, j postproc.Job, r postproc.Reporter) postproc.Outcome {
					held.wait(ctx)
					return postproc.Outcome{}
				},
			}
			r1 := ppStart(t, env, fk1)
			id := e2eAdd(t, r1.eng, engine.AddRequest{Data: e2eNZB(t, "Retry Missing Row Restart", data)}).ID
			ppWaitFailed(t, env, r1, id)
			if got := frLastStage(t, env, id); got != tc.failStage {
				t.Fatalf("last stage row after the failure = %q, want %q", got, tc.failStage)
			}
			env.rawExec(t, `DROP TRIGGER fr_block_failed_stage`)
			base := e2eBodies(srv)

			e2eMust(t, r1, "RetryJob(download)", func() error {
				_, err := r1.eng.RetryJob(t.Context(), id, engine.RetryDownload)
				return err
			})
			ppAwait(t, env, r1, id, held, "the retried Process call")
			if got := fk1.call(1).Job.Start; got != store.StateVerifying {
				t.Errorf("the retried Process call started at %q, want verifying", got)
			}
			if tc.pause {
				e2eMust(t, r1, "PauseJob", func() error { return r1.eng.PauseJob(t.Context(), id) })
			}
			r1.stop(t)

			fk2 := newPPFake(t, env)
			r2 := ppStart(t, env, fk2)
			if tc.pause {
				e2eMust(t, r2, "SetPaused(false) after the restart", func() error { return r2.eng.SetPaused(t.Context(), false) })
				ppNoMoreCalls(t, fk2, 0, "a paused job stays paused after a restart")
				e2eMust(t, r2, "ResumeJob", func() error { return r2.eng.ResumeJob(t.Context(), id) })
			}
			ppWaitCalls(t, env, r2, fk2, id, 1)
			env.waitCompleted(t, r2, id)

			if n := fk2.count(); n != 1 {
				t.Errorf("the second engine called Process %d times, want 1", n)
			}
			if got := fk2.call(0).Job.Start; got != store.StateVerifying {
				t.Errorf("Process after the restart started at %q, want verifying (the retry is a new run; the stage row of the failed run is not where it goes on)", got)
			}
			if got := e2eBodies(srv); got != base {
				t.Errorf("%d BODY commands after the retry, want 0: nothing was missing", got-base)
			}
			env.assertFile(t, id, data)
		})
	}
}
