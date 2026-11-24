package engine_test

// Tests that the engine tells post-processing how many delivered articles
// were damaged (postproc.Job.DamagedArticles, internal/postproc/postproc.go): the sum of
// the damaged segments over all files of the job, as stored in
// job_files.damaged_segments. The post-processor is the scripted fake of
// engine_postproc_helpers_test.go; articles come from nntptest.

import (
	"context"
	"testing"

	"downstream/internal/engine"
	"downstream/internal/nntp/nntptest"
	"downstream/internal/postproc"
	"downstream/internal/store"
)

// dmgServer returns a fake server that serves every article of files. The
// articles in damage (file name -> segment indexes) are served with a wrong
// pcrc32, so the engine writes them and counts them as damaged; the
// articles in missing are left out (430 on every server).
func dmgServer(t *testing.T, files []e2eFile, damage, missing map[string][]int) *nntptest.Server {
	t.Helper()
	srv := nntptest.Start(t, nntptest.Config{})
	for _, f := range files {
		for i, art := range f.Post.Articles {
			switch {
			case dmgHas(missing[f.Name], i):
				continue
			case dmgHas(damage[f.Name], i):
				srv.AddArticle(art.MessageID, e2eBreakCRC(t, art.Body))
			default:
				srv.AddArticle(art.MessageID, art.Body)
			}
		}
	}
	return srv
}

func dmgHas(list []int, i int) bool {
	for _, v := range list {
		if v == i {
			return true
		}
	}
	return false
}

// dmgStored returns the sum of the stored damaged counters of the files of
// a job, read from the store.
func dmgStored(t *testing.T, env *e2eEnv, id string) int {
	t.Helper()
	n := 0
	for _, f := range env.jobFiles(t, id) {
		n += f.Damaged
	}
	return n
}

// dmgHold is a script that enters verifying, tells the test it arrived and
// waits until the context ends (a stop of the engine).
func dmgHold(g *ppGate) ppFunc {
	return func(ctx context.Context, j postproc.Job, r postproc.Reporter) postproc.Outcome {
		if !ppStages(ctx, r, j.ID, store.StateVerifying) {
			return postproc.Outcome{}
		}
		g.wait(ctx)
		return postproc.Outcome{}
	}
}

// postproc.go Job.DamagedArticles: "the delivered articles whose data was
// damaged (yEnc CRC mismatch)". yenc.md "Validation": a part with a wrong
// CRC is still written and counted as damaged; jobs.go: the counter is kept
// per file, so the job's number is the sum over all files.
func TestPostProcDamagedArticlesSumOverFiles(t *testing.T) {
	tests := []struct {
		name string
		// damage and missing: file name -> segment indexes.
		damage      map[string][]int
		missing     map[string][]int
		wantDamaged int
		wantMissing int
	}{
		{
			// Three files, damage spread over two of them, one file clean:
			// the sum is not just the first file's counter.
			name:        "damaged segments in two of three files",
			damage:      map[string][]int{"a.bin": {1, 3}, "b.bin": {0}},
			wantDamaged: 3,
		},
		{
			name:        "every file has one damaged segment",
			damage:      map[string][]int{"a.bin": {4}, "b.bin": {2}, "c.bin": {0}},
			wantDamaged: 3,
		},
		{
			name:        "only the last file is damaged",
			damage:      map[string][]int{"c.bin": {0, 1, 2}},
			wantDamaged: 3,
		},
		{
			// postproc.go Job: missing and damaged articles are separate
			// counters; a missing article is not a damaged one.
			name:        "damaged and missing articles are counted apart",
			damage:      map[string][]int{"a.bin": {1}, "c.bin": {2}},
			missing:     map[string][]int{"b.bin": {3}},
			wantDamaged: 2,
			wantMissing: 1,
		},
		{
			name:        "no damaged segment gives zero",
			wantDamaged: 0,
		},
		{
			// A missing article is not delivered, so nothing is damaged.
			name:        "only a missing article gives zero damaged",
			missing:     map[string][]int{"a.bin": {2}},
			wantDamaged: 0,
			wantMissing: 1,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := e2eNewEnv(t)
			files := []e2eFile{
				e2eNewFile("a.bin", 40_000, 8_000, 801), // 5 segments
				e2eNewFile("b.bin", 32_000, 8_000, 802), // 4 segments
				e2eNewFile("c.bin", 24_000, 8_000, 803), // 3 segments
			}
			srv := dmgServer(t, files, tc.damage, tc.missing)
			env.addServer(t, srv, "Primary", 0, 4)

			fk := newPPFake(t, env)
			r := ppStart(t, env, fk)
			added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "Damaged Sum", files...)})
			id := added.ID
			job := env.waitCompleted(t, r, id)

			if got := fk.count(); got != 1 {
				t.Fatalf("Process was called %d times, want 1", got)
			}
			pj := fk.call(0).Job
			if pj.DamagedArticles != tc.wantDamaged {
				t.Errorf("Job.DamagedArticles = %d, want %d", pj.DamagedArticles, tc.wantDamaged)
			}
			if stored := dmgStored(t, env, id); pj.DamagedArticles != stored {
				t.Errorf("Job.DamagedArticles = %d, but the stored files have %d damaged segments", pj.DamagedArticles, stored)
			}
			if stored := dmgStored(t, env, id); stored != tc.wantDamaged {
				t.Errorf("stored damaged segments = %d, want %d", stored, tc.wantDamaged)
			}
			if pj.MissingArticles != tc.wantMissing || job.MissingArticles != tc.wantMissing {
				t.Errorf("MissingArticles = %d (Job) and %d (stored), want %d", pj.MissingArticles, job.MissingArticles, tc.wantMissing)
			}
			if want := e2eSegments(files...); pj.TotalArticles != want {
				t.Errorf("Job.TotalArticles = %d, want %d", pj.TotalArticles, want)
			}
		})
	}
}

// postproc.md "Asking the engine for more recovery blocks": the job goes
// back to downloading, the released volumes are fetched and Process is
// called again. A damaged segment in a released volume counts like any
// other, so the second call sees the damage of the first pass and of the
// volume. With PostProc set the engine does not release volumes for damage
// by itself (doc.go "End of a download", finishDownload): only NeedBlocks
// does.
func TestPostProcDamagedArticlesIncludeReleasedVolume(t *testing.T) {
	env := e2eNewEnv(t)
	data := e2eNewFile("data.bin", 40_000, 8_000, 811)
	idx := e2eNewFile("data.par2", 4_000, 4_000, 812)
	// 1 and 2 blocks; NeedBlocks 1 releases v1 (2 segments) only.
	v1 := e2eNewFile("data.vol00+01.par2", 8_000, 4_000, 813)
	v2 := e2eNewFile("data.vol01+02.par2", 12_000, 4_000, 814)
	all := []e2eFile{data, idx, v1, v2}
	srv := dmgServer(t, all, map[string][]int{data.Name: {2}, v1.Name: {0, 1}}, nil)
	env.addServer(t, srv, "Primary", 0, 4)

	fk := newPPFake(t, env)
	fk.scripts = []ppFunc{func(ctx context.Context, j postproc.Job, r postproc.Reporter) postproc.Outcome {
		if !ppStages(ctx, r, j.ID, store.StateVerifying) {
			return postproc.Outcome{}
		}
		return postproc.Outcome{Status: store.StateDownloading, NeedBlocks: 1}
	}}
	r := ppStart(t, env, fk)
	added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "Damaged Volume", all...)})
	id := added.ID
	env.waitCompleted(t, r, id)

	if got := fk.count(); got != 2 {
		t.Fatalf("Process was called %d times, want 2", got)
	}
	first, second := fk.call(0).Job, fk.call(1).Job
	if first.DamagedArticles != 1 {
		t.Errorf("first call DamagedArticles = %d, want 1 (one damaged segment of %s)", first.DamagedArticles, data.Name)
	}
	if want := 1 + 2; second.DamagedArticles != want {
		t.Errorf("second call DamagedArticles = %d, want %d (the first pass plus the 2 damaged segments of the released %s)",
			second.DamagedArticles, want, v1.Name)
	}
	if stored := dmgStored(t, env, id); second.DamagedArticles != stored {
		t.Errorf("second call DamagedArticles = %d, but the stored files have %d damaged segments", second.DamagedArticles, stored)
	}
	if first.MissingArticles != 0 || second.MissingArticles != 0 {
		t.Errorf("MissingArticles = %d then %d, want 0 both times", first.MissingArticles, second.MissingArticles)
	}
	env.assertFile(t, id, v1)
	env.assertAbsent(t, id, v2.Name)
}

// jobs.go loadJob reads the damaged counter of every file from the store
// (job_files.damaged_segments): after a restart in a post-processing state
// the job is handed to Process again with the same DamagedArticles, and
// nothing is downloaded again (postproc.md "Restart after a crash or
// shutdown").
func TestPostProcDamagedArticlesSurviveRestart(t *testing.T) {
	env := e2eNewEnv(t)
	files := []e2eFile{
		e2eNewFile("a.bin", 40_000, 8_000, 821),
		e2eNewFile("b.bin", 32_000, 8_000, 822),
		e2eNewFile("c.bin", 24_000, 8_000, 823),
	}
	damage := map[string][]int{"a.bin": {0, 4}, "c.bin": {1}}
	const wantDamaged = 3
	srv := dmgServer(t, files, damage, nil)
	env.addServer(t, srv, "Primary", 0, 4)

	fk1 := newPPFake(t, env)
	g := fk1.gate()
	fk1.scripts = []ppFunc{dmgHold(g)}
	r1 := ppStart(t, env, fk1)
	added := e2eAdd(t, r1.eng, engine.AddRequest{Data: e2eNZB(t, "Damaged Restart", files...)})
	id := added.ID
	ppAwait(t, env, r1, id, g, "verifying")
	if got := fk1.call(0).Job.DamagedArticles; got != wantDamaged {
		t.Errorf("before the restart DamagedArticles = %d, want %d", got, wantDamaged)
	}
	base := e2eBodies(srv)
	r1.stop(t)
	if got := env.job(t, id).State; got != store.StateVerifying {
		t.Fatalf("stored state after the stop = %q, want verifying", got)
	}

	fk2 := newPPFake(t, env)
	r2 := ppStart(t, env, fk2)
	ppWaitCalls(t, env, r2, fk2, id, 1)
	env.waitCompleted(t, r2, id)
	pj := fk2.call(0).Job
	if pj.DamagedArticles != wantDamaged {
		t.Errorf("after the restart DamagedArticles = %d, want %d", pj.DamagedArticles, wantDamaged)
	}
	if pj.MissingArticles != 0 {
		t.Errorf("after the restart MissingArticles = %d, want 0", pj.MissingArticles)
	}
	if got := e2eBodies(srv); got != base {
		t.Errorf("%d BODY commands after the restart, want %d: nothing is fetched again", got, base)
	}
}
