package engine_test

import (
	"os"
	"testing"
	"time"

	"downstream/internal/engine"
	"downstream/internal/nntp"
	"downstream/internal/nntp/nntptest"
	"downstream/internal/store"
)

// e2eResumeDelay slows the fake server so a run can be stopped part-way.
// With 2 connections a 60-segment job takes about 1.5 s.
const (
	e2eResumeDelay = 50 * time.Millisecond
	e2eResumeConns = 2
	// e2eDrainWindow exceeds pipeline depth × delay, so every response to
	// a command already sent has arrived when the BODY count stayed
	// unchanged that long.
	e2eDrainWindow = 600 * time.Millisecond
)

// ROADMAP M2 "Done when": killing and restarting the engine part-way
// through. doc.go "Resume": a graceful stop downloads nothing twice.
func TestE2EResumeAfterGracefulStop(t *testing.T) {
	if testing.Short() {
		t.Skip("takes about 3 s")
	}
	env := e2eNewEnv(t)
	a := e2eNewFile("first.bin", 240_000, 8_000, 101)
	b := e2eNewFile("second.bin", 240_000, 8_000, 102)
	srv := e2eFakeServer(t, nntptest.Config{Delay: e2eResumeDelay}, a, b)
	env.addServer(t, srv, "Primary", 0, e2eResumeConns)
	total := e2eSegments(a, b)

	// Added before Run: picked up when Run starts.
	eng := env.newEngine(nil)
	added := e2eAdd(t, eng, engine.AddRequest{Data: e2eNZB(t, "resume", a, b)})
	r := e2eRunEngine(t, eng)
	e2eWaitBodies(t, r, srv, 12)
	e2eMust(t, r, "SetPaused(true)", func() error { return r.eng.SetPaused(t.Context(), true) })
	run1 := e2eWaitStable(t, r, srv, e2eDrainWindow)
	r.stop(t)

	done := env.doneBits(t, added.ID)
	if done == 0 || done >= total {
		t.Fatalf("after the first run %d of %d segments are done; the test needs a partial download", done, total)
	}
	// Every fetched body was written and its bit saved by the final
	// checkpoint.
	if done != run1 {
		t.Errorf("first run fetched %d bodies but saved %d done bits, want equal", run1, done)
	}
	if j := env.job(t, added.ID); e2eTerminal(j.State) || j.Position != 0 {
		t.Errorf("after the first run the job is %q at position %d, want unfinished at 0", j.State, j.Position)
	}

	// A new engine on the same store resumes from the bitmaps; the global
	// pause flag is not persisted.
	r2 := env.start(t)
	job := env.waitCompleted(t, r2, added.ID)
	run2 := e2eBodies(srv) - run1
	if run2 != total-done {
		t.Errorf("second run fetched %d bodies, want %d (total %d minus %d done): nothing may be downloaded twice", run2, total-done, total, done)
	}
	env.assertFile(t, added.ID, a)
	env.assertFile(t, added.ID, b)
	if job.MissingArticles != 0 {
		t.Errorf("MissingArticles = %d, want 0", job.MissingArticles)
	}
	if q := e2eQueue(t, r2); q.Paused {
		t.Error("Queue().Paused is true after a restart; the flag is not persisted")
	}
}

// engine.go Run: on cancellation it cancels the fetches in flight (their
// segments stay unfinished). doc.go "Resume". At most every worker's fetch
// in flight (connections × pipeline depth) is repeated.
func TestE2EResumeAfterHardCancel(t *testing.T) {
	if testing.Short() {
		t.Skip("takes about 3 s")
	}
	env := e2eNewEnv(t)
	a := e2eNewFile("first.bin", 240_000, 8_000, 111)
	b := e2eNewFile("second.bin", 240_000, 8_000, 112)
	srv := e2eFakeServer(t, nntptest.Config{Delay: e2eResumeDelay}, a, b)
	env.addServer(t, srv, "Primary", 0, e2eResumeConns)
	total := e2eSegments(a, b)

	r := env.start(t)
	added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "hard", a, b)})
	e2eWaitBodies(t, r, srv, 12)
	// Fetches are in flight: the server answers one command per 50 ms
	// and connection while the engine keeps the pipelines full.
	r.stop(t)

	done := env.doneBits(t, added.ID)
	if done >= total {
		t.Fatalf("all %d segments done before the cancel; the test needs a partial download", total)
	}
	if j := env.job(t, added.ID); e2eTerminal(j.State) {
		t.Fatalf("job is %q after the cancel, want unfinished", j.State)
	}

	r2 := env.start(t)
	job := env.waitCompleted(t, r2, added.ID)
	env.assertFile(t, added.ID, a)
	env.assertFile(t, added.ID, b)
	if job.MissingArticles != 0 {
		t.Errorf("MissingArticles = %d, want 0", job.MissingArticles)
	}
	limit := total + e2eResumeConns*nntp.DefaultPipelineDepth
	if got := e2eBodies(srv); got > limit {
		t.Errorf("both runs fetched %d bodies, want at most %d (%d segments + %d connections × pipeline depth %d)",
			got, limit, total, e2eResumeConns, nntp.DefaultPipelineDepth)
	}
}

// engine.go Run: a file whose done bits are set but which is missing on
// disk, or has a different size than the stored FileSize, gets its done
// bits cleared and is downloaded again.
func TestE2EResumeRedownloadsDamagedFile(t *testing.T) {
	if testing.Short() {
		t.Skip("takes about 3 s per case")
	}
	tests := []struct {
		name   string
		damage func(t *testing.T, path string)
	}{
		{
			name: "file deleted",
			damage: func(t *testing.T, path string) {
				if err := os.Remove(path); err != nil {
					t.Fatalf("remove %s: %v", path, err)
				}
			},
		},
		{
			name: "file truncated",
			damage: func(t *testing.T, path string) {
				fi, err := os.Stat(path)
				if err != nil {
					t.Fatalf("stat %s: %v", path, err)
				}
				if err := os.Truncate(path, fi.Size()/2); err != nil {
					t.Fatalf("truncate %s: %v", path, err)
				}
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := e2eNewEnv(t)
			a := e2eNewFile("first.bin", 240_000, 8_000, 121)
			b := e2eNewFile("second.bin", 240_000, 8_000, 122)
			srv := e2eFakeServer(t, nntptest.Config{Delay: e2eResumeDelay}, a, b)
			env.addServer(t, srv, "Primary", 0, e2eResumeConns)
			total := e2eSegments(a, b)

			eng := env.newEngine(nil)
			added := e2eAdd(t, eng, engine.AddRequest{Data: e2eNZB(t, "redownload", a, b)})
			// Stop while the first file is partly done (it has 30
			// segments; at most 8 more than 10 are in flight).
			r := e2eRunEngine(t, eng)
			e2eWaitBodies(t, r, srv, 10)
			e2eMust(t, r, "SetPaused(true)", func() error { return r.eng.SetPaused(t.Context(), true) })
			run1 := e2eWaitStable(t, r, srv, e2eDrainWindow)
			r.stop(t)

			var victim store.JobFile
			done := 0
			for _, f := range env.jobFiles(t, added.ID) {
				done += f.Done.Count()
				if victim.Name == "" && f.Done.Count() > 0 {
					victim = f
				}
			}
			if victim.Name == "" || done >= total {
				t.Fatalf("after the first run %d of %d segments are done; the test needs a partial download", done, total)
			}
			if done != run1 {
				t.Errorf("first run fetched %d bodies but saved %d done bits, want equal", run1, done)
			}
			tc.damage(t, env.filePath(t, added.ID, victim.Name))

			r2 := env.start(t)
			env.waitCompleted(t, r2, added.ID)
			env.assertFile(t, added.ID, a)
			env.assertFile(t, added.ID, b)
			run2 := e2eBodies(srv) - run1
			if want := total - done + victim.Done.Count(); run2 != want {
				t.Errorf("second run fetched %d bodies, want %d (the %d not done plus the %d of the damaged %s)",
					run2, want, total-done, victim.Done.Count(), victim.Name)
			}
		})
	}
}
