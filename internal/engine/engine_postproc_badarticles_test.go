package engine_test

// Tests that the engine fills postproc.File.BadArticles
// (internal/postproc/postproc.go): per file, the articles that were missing
// on every server plus the articles that arrived damaged (yEnc CRC
// mismatch). Post-processing needs the number per file to tell whether a
// par2 set protects a file with bad articles. The post-processor is the
// scripted fake of engine_postproc_helpers_test.go; the missing and damaged
// articles are set up with dmgServer (engine_postproc_damaged_test.go).

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"downstream/internal/engine"
	"downstream/internal/nntp/nntptest"
	"downstream/internal/postproc"
	"downstream/internal/store"
)

// baWant returns the expected BadArticles per file name: missing plus
// damaged segments (the lists of one file never overlap).
func baWant(files []e2eFile, damage, missing map[string][]int) map[string]int {
	want := map[string]int{}
	for _, f := range files {
		want[f.Name] = len(damage[f.Name]) + len(missing[f.Name])
	}
	return want
}

// baHold is a script that enters verifying, tells the test it arrived,
// waits until the test opens the gate (or the context ends), and then
// completes the job like the default script.
func baHold(f *ppFake, g *ppGate) ppFunc {
	return func(ctx context.Context, j postproc.Job, r postproc.Reporter) postproc.Outcome {
		if !ppStages(ctx, r, j.ID, store.StateVerifying) || !g.wait(ctx) {
			return postproc.Outcome{}
		}
		if !ppStages(ctx, r, j.ID, store.StateExtracting, store.StateCleaning) {
			return postproc.Outcome{}
		}
		return f.done(j)
	}
}

// baCheck compares the BadArticles of every file of pj with want and with
// the counters stored for the job, and the sums with the job's counters.
// The store is only read while the job is in post-processing: the bitmaps
// of a finished job are deleted (store.FinishJob), so the caller must hold
// the fake in a stage.
func baCheck(t *testing.T, env *e2eEnv, id string, pj postproc.Job, want map[string]int) {
	t.Helper()
	got := baCheckJob(t, pj, want)
	baCheckStore(t, env, id, got)
}

// baCheckJob checks pj alone and returns BadArticles per file name.
func baCheckJob(t *testing.T, pj postproc.Job, want map[string]int) map[string]int {
	t.Helper()
	if len(pj.Files) != len(want) {
		t.Errorf("Job.Files has %d files (%v), want %d", len(pj.Files), ppFileNames(pj), len(want))
	}
	sum := 0
	got := map[string]int{}
	for _, f := range pj.Files {
		got[f.Name] = f.BadArticles
		sum += f.BadArticles
		if w, ok := want[f.Name]; !ok {
			t.Errorf("Job.Files holds the unexpected file %q", f.Name)
		} else if f.BadArticles != w {
			t.Errorf("file %s: BadArticles = %d, want %d", f.Name, f.BadArticles, w)
		}
	}
	if total := pj.MissingArticles + pj.DamagedArticles; sum != total {
		t.Errorf("sum of File.BadArticles = %d, want MissingArticles + DamagedArticles = %d + %d = %d",
			sum, pj.MissingArticles, pj.DamagedArticles, total)
	}
	return got
}

// baCheckStore compares got (file name -> BadArticles) with the stored
// counters of the job.
func baCheckStore(t *testing.T, env *e2eEnv, id string, got map[string]int) {
	t.Helper()
	// The bitmaps are saved by the checkpoint (every e2eFlushInterval), not
	// at the moment of the hand-off, so the store may lag a little behind
	// the Job passed to Process. It must catch up.
	var last string
	deadline := time.Now().Add(5 * time.Second)
	for {
		last = baStoreDiff(t, env, id, got)
		if last == "" || time.Now().After(deadline) {
			break
		}
		time.Sleep(ppTick)
	}
	if last != "" {
		t.Error(last)
	}
}

// baStoreDiff compares got (file name -> BadArticles) with the stored
// counters (missing bits plus damaged) and describes the first difference,
// or returns "".
func baStoreDiff(t *testing.T, env *e2eEnv, id string, got map[string]int) string {
	t.Helper()
	for _, sf := range env.jobFiles(t, id) {
		stored := sf.Missing.Count() + sf.Damaged
		g, ok := got[sf.Name]
		if !ok {
			return fmt.Sprintf("stored file %s is not in Job.Files", sf.Name)
		}
		if g != stored {
			return fmt.Sprintf("file %s: BadArticles = %d, but the store has %d missing bits + %d damaged = %d",
				sf.Name, g, sf.Missing.Count(), sf.Damaged, stored)
		}
	}
	return ""
}

func baFiles() []e2eFile {
	return []e2eFile{
		e2eNewFile("a.bin", 40_000, 8_000, 901), // 5 segments
		e2eNewFile("b.bin", 32_000, 8_000, 902), // 4 segments
		e2eNewFile("c.bin", 24_000, 8_000, 903), // 3 segments
	}
}

// postproc.go File.BadArticles: "the file's articles that were missing on
// every server or arrived damaged". failover.go: an article is missing only
// when every server answered 430. yenc.md "Validation": a part with a wrong
// CRC is written and counted as damaged. So per file BadArticles is the
// number of missing bits plus the damaged counter, and the files of one job
// do not share a counter.
func TestPostProcBadArticlesPerFile(t *testing.T) {
	tests := []struct {
		name string
		// damage and missing: file name -> segment indexes.
		damage  map[string][]int
		missing map[string][]int
	}{
		{
			name: "no bad article gives zero for every file",
		},
		{
			name:    "only missing articles in one file",
			missing: map[string][]int{"b.bin": {0, 3}},
		},
		{
			name:   "only damaged articles in one file",
			damage: map[string][]int{"a.bin": {1, 2, 4}},
		},
		{
			// A file with a missing and a damaged article counts both.
			name:    "missing and damaged in the same file",
			damage:  map[string][]int{"a.bin": {0}},
			missing: map[string][]int{"a.bin": {3, 4}},
		},
		{
			name:    "spread over files, one file clean",
			damage:  map[string][]int{"a.bin": {2}, "c.bin": {0, 1}},
			missing: map[string][]int{"a.bin": {4}, "c.bin": {2}},
		},
		{
			name:    "every file has a different mix",
			damage:  map[string][]int{"a.bin": {0, 1}, "b.bin": {2}},
			missing: map[string][]int{"b.bin": {0}, "c.bin": {1}},
		},
		{
			// The first and the last segment of a file are boundaries of
			// the bitmap.
			name:    "first and last segment of a file",
			damage:  map[string][]int{"c.bin": {0}},
			missing: map[string][]int{"c.bin": {2}},
		},
		{
			name:    "every segment of a file missing",
			missing: map[string][]int{"c.bin": {0, 1, 2}},
		},
		{
			name:   "every segment of a file damaged",
			damage: map[string][]int{"b.bin": {0, 1, 2, 3}},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := e2eNewEnv(t)
			files := baFiles()
			srv := dmgServer(t, files, tc.damage, tc.missing)
			env.addServer(t, srv, "Primary", 0, 4)

			fk := newPPFake(t, env)
			g := fk.gate()
			fk.scripts = []ppFunc{baHold(fk, g)}
			r := ppStart(t, env, fk)
			added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "Bad Articles", files...)})
			ppAwait(t, env, r, added.ID, g, "verifying")

			baCheck(t, env, added.ID, fk.call(0).Job, baWant(files, tc.damage, tc.missing))
			g.open()
			env.waitCompleted(t, r, added.ID)
			if got := fk.count(); got != 1 {
				t.Errorf("Process was called %d times, want 1", got)
			}
		})
	}
}

// A missing article is one that no server has: a backup server that has it
// makes it a delivered one, so it does not count (CLAUDE.md "Server
// order": only mark a segment as failed after every server has missed it).
// A damaged article from the first server is not retried on the second, so
// it still counts.
func TestPostProcBadArticlesFailoverDoesNotCountRescued(t *testing.T) {
	env := e2eNewEnv(t)
	files := baFiles()
	damage := map[string][]int{"a.bin": {1}}
	missingOnPrimary := map[string][]int{"a.bin": {3}, "b.bin": {0, 1}}
	primary := dmgServer(t, files, damage, missingOnPrimary)
	backup := dmgServer(t, files, nil, map[string][]int{"b.bin": {1}})
	env.addServer(t, primary, "Primary", 0, 4)
	env.addServer(t, backup, "Backup", 1, 4)

	fk := newPPFake(t, env)
	g := fk.gate()
	fk.scripts = []ppFunc{baHold(fk, g)}
	r := ppStart(t, env, fk)
	added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "Bad Articles Failover", files...)})
	ppAwait(t, env, r, added.ID, g, "verifying")

	// b.bin segment 1 is missing on both servers; a.bin segment 3 and
	// b.bin segment 0 are rescued by the backup.
	want := map[string]int{"a.bin": 1, "b.bin": 1, "c.bin": 0}
	baCheck(t, env, added.ID, fk.call(0).Job, want)
	g.open()
	env.waitCompleted(t, r, added.ID)
}

// postproc.md "Restart after a crash or shutdown": a job stopped in a
// post-processing state is handed to Process again. BadArticles is read
// from the stored bitmaps and counters, so the call after the restart sees
// the same per-file numbers, and nothing is downloaded again.
func TestPostProcBadArticlesSurviveRestart(t *testing.T) {
	env := e2eNewEnv(t)
	files := baFiles()
	damage := map[string][]int{"a.bin": {0, 4}, "c.bin": {1}}
	missing := map[string][]int{"a.bin": {2}, "b.bin": {3}}
	want := baWant(files, damage, missing)
	srv := dmgServer(t, files, damage, missing)
	env.addServer(t, srv, "Primary", 0, 4)

	fk1 := newPPFake(t, env)
	g := fk1.gate()
	fk1.scripts = []ppFunc{dmgHold(g)}
	r1 := ppStart(t, env, fk1)
	added := e2eAdd(t, r1.eng, engine.AddRequest{Data: e2eNZB(t, "Bad Articles Restart", files...)})
	id := added.ID
	ppAwait(t, env, r1, id, g, "verifying")
	baCheck(t, env, id, fk1.call(0).Job, want)
	base := e2eBodies(srv)
	r1.stop(t)
	if got := env.job(t, id).State; got != store.StateVerifying {
		t.Fatalf("stored state after the stop = %q, want verifying", got)
	}

	fk2 := newPPFake(t, env)
	g2 := fk2.gate()
	fk2.scripts = []ppFunc{baHold(fk2, g2)}
	r2 := ppStart(t, env, fk2)
	ppAwait(t, env, r2, id, g2, "verifying after the restart")
	baCheck(t, env, id, fk2.call(0).Job, want)
	g2.open()
	env.waitCompleted(t, r2, id)
	if got := e2eBodies(srv); got != base {
		t.Errorf("%d BODY commands after the restart, want %d: nothing is fetched again", got, base)
	}
}

// postproc.md "Asking the engine for more recovery blocks": the first
// Process call returns NeedBlocks, the engine fetches the released volume
// and calls Process again. The volume has one missing and one damaged
// article, so the second call sees BadArticles == 2 for it; the data files
// were clean and stay as they were, and the volume that was not released
// stays held back with no bad article.
func TestPostProcBadArticlesReleasedVolume(t *testing.T) {
	env := e2eNewEnv(t)
	data := e2eNewFile("data.bin", 40_000, 8_000, 911)
	idx := e2eNewFile("data.par2", 4_000, 4_000, 912)
	// 1 and 2 blocks; NeedBlocks 1 releases v1 (2 segments) only.
	v1 := e2eNewFile("data.vol00+01.par2", 8_000, 4_000, 913)
	v2 := e2eNewFile("data.vol01+02.par2", 12_000, 4_000, 914)
	all := []e2eFile{data, idx, v1, v2}
	damage := map[string][]int{v1.Name: {1}}
	missing := map[string][]int{v1.Name: {0}}
	srv := dmgServer(t, all, damage, missing)
	env.addServer(t, srv, "Primary", 0, 4)

	fk := newPPFake(t, env)
	g := fk.gate()
	fk.scripts = []ppFunc{func(ctx context.Context, j postproc.Job, r postproc.Reporter) postproc.Outcome {
		if !ppStages(ctx, r, j.ID, store.StateVerifying) {
			return postproc.Outcome{}
		}
		return postproc.Outcome{Status: store.StateDownloading, NeedBlocks: 1}
	}, baHold(fk, g)}
	r := ppStart(t, env, fk)
	added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "Bad Articles Volume", all...)})
	id := added.ID
	ppAwait(t, env, r, id, g, "verifying after the volume was fetched")

	if got := fk.count(); got != 2 {
		t.Fatalf("Process was called %d times, want 2", got)
	}
	first, second := fk.call(0).Job, fk.call(1).Job
	baCheckJob(t, first, map[string]int{data.Name: 0, idx.Name: 0, v1.Name: 0, v2.Name: 0})
	baCheck(t, env, id, second, map[string]int{data.Name: 0, idx.Name: 0, v1.Name: 2, v2.Name: 0})
	if held := ppHeld(second); len(held) != 1 || held[0] != v2.Name {
		t.Errorf("second call holds back %v, want only %s", held, v2.Name)
	}
	env.assertFile(t, id, data)
	env.assertFile(t, id, idx)
	env.assertAbsent(t, id, v2.Name)
	g.open()
	env.waitCompleted(t, r, id)
}

// baHoldProxy forwards TCP connections to target and holds the BODY
// commands for chosen message ids: the command is not passed on, so the
// client gets no answer, until the test calls release. That makes "the
// download is still running" true by construction: an article that is held
// is never delivered, so the job cannot finish. A test lets all of them
// through with release; a hold that is released stays released.
//
// A held command also holds back the commands behind it on its connection
// (the engine pipelines BODY commands), so a test only relies on articles
// far below the first held one. At most connections ×
// nntp.DefaultPipelineDepth tasks are in flight and segments are handed out
// in order, so segment n is handed out only after at least n − that bound
// + 1 earlier tasks were booked. Only extreme starvation of one worker
// could put an early article behind a held one; the test then times out,
// it never passes wrongly.
//
// The proxy does not notice a client that closed while a command is held:
// after release it still passes that command, the ones pipelined behind
// it and the client's QUIT to the server, whose answers go nowhere. A test
// that counts BODY commands at the server must not count those.
type baHoldProxy struct {
	ln      net.Listener
	target  *nntptest.Server
	wg      sync.WaitGroup
	done    chan struct{}
	freed   chan struct{}
	freeOne sync.Once

	mu    sync.Mutex
	held  map[string]bool
	conns map[net.Conn]struct{}
}

// baStartHoldProxy listens on 127.0.0.1 and forwards to target; t.Cleanup
// releases every hold, closes the proxy and waits for its goroutines.
func baStartHoldProxy(t *testing.T, target *nntptest.Server) *baHoldProxy {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("proxy listen: %v", err)
	}
	p := &baHoldProxy{
		ln: ln, target: target, done: make(chan struct{}), freed: make(chan struct{}),
		held: map[string]bool{}, conns: map[net.Conn]struct{}{},
	}
	p.wg.Add(1)
	go p.accept()
	t.Cleanup(func() {
		p.release()
		close(p.done)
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

// hold makes BODY commands for the articles of f at the given segment
// indexes wait for release.
func (p *baHoldProxy) hold(f e2eFile, segs ...int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, i := range segs {
		p.held[f.Post.Articles[i].MessageID] = true
	}
}

// holdFrom holds every article of f from segment from on.
func (p *baHoldProxy) holdFrom(f e2eFile, from int) {
	for i := from; i < f.segments(); i++ {
		p.hold(f, i)
	}
}

// release ends every hold, now and for good.
func (p *baHoldProxy) release() { p.freeOne.Do(func() { close(p.freed) }) }

func (p *baHoldProxy) isHeld(id string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.held[id]
}

func (p *baHoldProxy) track(c net.Conn, add bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if add {
		p.conns[c] = struct{}{}
	} else {
		delete(p.conns, c)
	}
}

func (p *baHoldProxy) accept() {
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

// forwardCommands copies the command lines of the client to the server,
// and waits before a BODY command for a held message id. Commands behind a
// held one on the same connection wait with it.
func (p *baHoldProxy) forwardCommands(server io.Writer, client io.Reader) {
	rd := bufio.NewReader(client)
	for {
		line, err := rd.ReadString('\n')
		if line != "" {
			if f := strings.Fields(line); len(f) >= 2 && strings.EqualFold(f[0], "BODY") {
				if p.isHeld(strings.Trim(f[1], "<>")) {
					select {
					case <-p.freed:
					case <-p.done:
						return
					}
				}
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

// baAddProxied stores a server that reaches the fake through the proxy.
func baAddProxied(t *testing.T, env *e2eEnv, p *baHoldProxy, conns int) {
	t.Helper()
	env.addServerInput(t, store.ServerInput{
		Name: "Primary", Host: "127.0.0.1", Port: p.ln.Addr().(*net.TCPAddr).Port, Connections: conns, Priority: 0, Enabled: true,
	})
}

// baStoredFile returns the stored file of the job called name.
func baStoredFile(t *testing.T, env *e2eEnv, id, name string) store.JobFile {
	t.Helper()
	for _, f := range env.jobFiles(t, id) {
		if f.Name == name {
			return f
		}
	}
	t.Fatalf("job %s has no stored file %s", id, name)
	return store.JobFile{}
}

// doc.go "Resume": a graceful stop saves a checkpoint, and the missing
// bits and the damaged counters are part of it. The engine rebuilds the
// per-file counters from the stored bitmaps at the start (buildJob), then
// goes on counting. So a restart in the middle of a download, with some
// articles already missing and damaged before the stop and more of them in
// the same and another file after it, ends with BadArticles = all of them,
// matching the stored bitmaps.
//
// The server is behind a baHoldProxy that holds every article from segment
// 30 of a.bin on and all of b.bin, so the download cannot finish until the
// test releases them after the stop.
func TestPostProcBadArticlesRestartMidDownload(t *testing.T) {
	env := e2eNewEnv(t)
	a := e2eNewFile("a.bin", 400_000, 8_000, 921) // 50 segments
	b := e2eNewFile("b.bin", 160_000, 8_000, 922) // 20 segments
	files := []e2eFile{a, b}
	// 0, 1 and 3 are seen before the stop; 40, 45 and all of b.bin after.
	damage := map[string][]int{"a.bin": {3, 45}, "b.bin": {5}}
	missing := map[string][]int{"a.bin": {0, 1, 40}, "b.bin": {2}}
	want := baWant(files, damage, missing)
	srv := dmgServer(t, files, damage, missing)
	proxy := baStartHoldProxy(t, srv)
	proxy.holdFrom(a, 30)
	proxy.holdFrom(b, 0)
	baAddProxied(t, env, proxy, 2)

	fk1 := newPPFake(t, env)
	r1 := ppStart(t, env, fk1)
	id := e2eAdd(t, r1.eng, engine.AddRequest{Data: e2eNZB(t, "Bad Articles Mid Download", files...)}).ID
	e2eWait(t, r1, e2eWaitTimeout, "the early articles of a.bin to be saved", func() (bool, string) {
		f := baStoredFile(t, env, id, "a.bin")
		return f.Missing.Has(0) && f.Missing.Has(1) && f.Done.Has(3) && f.Damaged == 1,
			fmt.Sprintf("done %d, missing %d, damaged %d", f.Done.Count(), f.Missing.Count(), f.Damaged)
	})
	r1.stop(t)
	if got := fk1.count(); got != 0 {
		t.Fatalf("Process was called %d times before the restart, want 0 (the download was not finished)", got)
	}
	// Nothing from segment 30 on was served, so the stored bad articles are
	// exactly the early ones.
	if f := baStoredFile(t, env, id, "a.bin"); f.Missing.Count() != 2 || !f.Missing.Has(0) || !f.Missing.Has(1) || f.Damaged != 1 {
		t.Fatalf("stored a.bin after the stop: missing %d, damaged %d; want the 2 early missing and 1 damaged article, the rest still to come",
			f.Missing.Count(), f.Damaged)
	}
	if f := baStoredFile(t, env, id, "b.bin"); f.Done.Count() != 0 || f.Missing.Count() != 0 {
		t.Fatalf("stored b.bin after the stop: done %d, missing %d; want nothing downloaded", f.Done.Count(), f.Missing.Count())
	}
	proxy.release()

	fk2 := newPPFake(t, env)
	g := fk2.gate()
	fk2.scripts = []ppFunc{baHold(fk2, g)}
	r2 := ppStart(t, env, fk2)
	ppAwait(t, env, r2, id, g, "verifying after the restart")
	if got := fk2.count(); got != 1 {
		t.Fatalf("Process was called %d times after the restart, want 1", got)
	}
	baCheck(t, env, id, fk2.call(0).Job, want)
	g.open()
	env.waitCompleted(t, r2, id)
}

// recovery.go resetFiles: ResumeJob resets a file that is not intact: its
// done bits, damaged counter and byte count are cleared and every segment
// without a missing bit is fetched again. The missing bits stay (no server
// has those articles), so they still count; the old damage is gone and
// only damage seen in the second download counts. Here a.bin has segment 0
// missing and segment 1 damaged, is replaced on disk during the download
// and is resumed. The server now serves segment 1 intact and segment 2
// damaged: BadArticles = 1 missing + 1 damaged, not 3.
//
// The server is behind a baHoldProxy that holds every article from segment
// 30 on, so the download is certainly running while the file is replaced.
// The holds are released after the replacement. The job then pauses, either
// at a checkpoint or, when the download ends first, when it checks its
// files; ResumeJob waits for the segments in flight, so it needs the holds
// gone.
func TestPostProcBadArticlesResumeJobResetsDamageKeepsMissing(t *testing.T) {
	env := e2eNewEnv(t)
	a := e2eNewFile("a.bin", 400_000, 8_000, 931) // 50 segments
	files := []e2eFile{a}
	srv := dmgServer(t, files, map[string][]int{"a.bin": {1}}, map[string][]int{"a.bin": {0}})
	proxy := baStartHoldProxy(t, srv)
	proxy.holdFrom(a, 30)
	baAddProxied(t, env, proxy, 2)

	fk := newPPFake(t, env)
	g := fk.gate()
	fk.scripts = []ppFunc{baHold(fk, g)}
	r := ppStart(t, env, fk)
	id := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "Bad Articles Reset", files...)}).ID
	e2eWait(t, r, e2eWaitTimeout, "the early articles to be saved", func() (bool, string) {
		f := baStoredFile(t, env, id, a.Name)
		return f.Missing.Has(0) && f.Done.Has(1) && f.Done.Has(2) && f.Damaged == 1,
			fmt.Sprintf("done %d, missing %d, damaged %d", f.Done.Count(), f.Missing.Count(), f.Damaged)
	})
	path := env.filePath(t, id, a.Name)
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	e2eReplace(t, path, content) // the same bytes, but another file
	proxy.release()
	e2eWaitPausedForReset(t, env, r, id)

	// The second download sees other damage than the first.
	srv.AddArticle(a.article(1).MessageID, a.article(1).Body)
	srv.AddArticle(a.article(2).MessageID, e2eBreakCRC(t, a.article(2).Body))
	e2eResume(t, r, id)
	ppAwait(t, env, r, id, g, "verifying after the resume")

	pj := fk.call(0).Job
	baCheck(t, env, id, pj, map[string]int{a.Name: 2})
	if pj.DamagedArticles != 1 || pj.MissingArticles != 1 {
		t.Errorf("Job.DamagedArticles = %d, MissingArticles = %d, want 1 and 1", pj.DamagedArticles, pj.MissingArticles)
	}
	if f := baStoredFile(t, env, id, a.Name); !f.Missing.Has(0) || f.Missing.Count() != 1 || f.Damaged != 1 {
		t.Errorf("stored a.bin: missing %d (bit 0 %v), damaged %d; want only bit 0 missing and 1 damaged", f.Missing.Count(), f.Missing.Has(0), f.Damaged)
	}
	g.open()
	env.waitCompleted(t, r, id)
}
