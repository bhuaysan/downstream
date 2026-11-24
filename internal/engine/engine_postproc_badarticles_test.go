package engine_test

// Tests that the engine fills postproc.File.BadArticles
// (internal/postproc/postproc.go): per file, the articles that were missing
// on every server plus the articles that arrived damaged (yEnc CRC
// mismatch). Post-processing needs the number per file to tell whether a
// par2 set protects a file with bad articles. The post-processor is the
// scripted fake of engine_postproc_helpers_test.go; the missing and damaged
// articles are set up with dmgServer (engine_postproc_damaged_test.go).

import (
	"context"
	"fmt"
	"testing"
	"time"

	"downstream/internal/engine"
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
