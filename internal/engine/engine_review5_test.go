package engine_test

// Stress tests for a job directory that vanishes while workers write to
// it (doc.go "End of a download": ENOENT on create means the directory
// vanished; it is opened again and lost files are downloaded again).

import (
	"fmt"
	"math/rand/v2"
	"os"
	"sync"
	"testing"
	"time"

	"downstream/internal/engine"
	"downstream/internal/nntp/nntptest"
	"downstream/internal/store"
)

// TestE2EVanishingJobDirStress removes the directory of job A several
// times while 8 connections write many small segments of two 3-file jobs.
// Both jobs must complete with every file intact, without the queue ever
// pausing and without looping forever.
func TestE2EVanishingJobDirStress(t *testing.T) {
	if testing.Short() {
		t.Skip("takes about 3 s")
	}
	tests := []struct {
		name string
		// delay is the fake server's delay per response.
		delay time.Duration
		// aSize is the size of each of A's three files.
		aSize            int
		removals         int
		minGap, spanGaps int // ms: each gap is minGap + [0, spanGaps]
	}{
		{
			// 30 ms per response and 8 connections: job A alone (300
			// segments) takes over a second, longer than the removals
			// (at most 750 ms).
			name: "slow server, 5 removals 50-150 ms apart", delay: 30 * time.Millisecond,
			aSize: 200_000, removals: 5, minGap: 50, spanGaps: 100,
		},
		{
			// Many writes in flight at every removal.
			name: "fast server, 20 removals 5-25 ms apart", delay: time.Millisecond,
			aSize: 1_000_000, removals: 20, minGap: 5, spanGaps: 20,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			e2eVanishingDirStress(t, tc.delay, tc.aSize, tc.removals, tc.minGap, tc.spanGaps)
		})
	}
}

func e2eVanishingDirStress(t *testing.T, delay time.Duration, aSize, removals, minGap, spanGaps int) {
	const (
		partSize = 2_000
		deadline = 60 * time.Second
	)
	env := e2eNewEnv(t)
	var aFiles, bFiles []e2eFile
	for i := range 3 {
		aFiles = append(aFiles, e2eNewFile(fmt.Sprintf("a%d.bin", i), aSize, partSize, uint64(701+i)))
		bFiles = append(bFiles, e2eNewFile(fmt.Sprintf("b%d.bin", i), 40_000, partSize, uint64(711+i)))
	}
	srv := e2eFakeServer(t, nntptest.Config{Delay: delay}, append(aFiles, bFiles...)...)
	env.addServer(t, srv, "Primary", 0, 8)

	r := env.start(t)
	ja := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "A", aFiles...)})
	jb := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "B", bFiles...)})
	dirA := env.jobDir(t, ja.ID)

	// The remover owns its goroutine; the test waits for it before it
	// checks the result.
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		removed int
		skipped int
	)
	stop := make(chan struct{})
	wg.Go(func() {
		rng := rand.New(rand.NewPCG(7, 7)) // fixed seed: the same removal pattern every run
		for range removals {
			select {
			case <-stop:
				return
			case <-time.After(time.Duration(minGap+rng.IntN(spanGaps+1)) * time.Millisecond):
			}
			// Only while A is still in the queue: removing the folder of
			// a finished job would delete good files.
			if j, err := env.st.Job(t.Context(), ja.ID); err != nil || j.Position < 0 {
				mu.Lock()
				skipped++
				mu.Unlock()
				continue
			}
			if err := os.RemoveAll(dirA); err != nil {
				t.Errorf("remove job directory: %v", err)
				return
			}
			mu.Lock()
			removed++
			mu.Unlock()
		}
	})
	stopRemover := sync.OnceFunc(func() {
		close(stop)
		wg.Wait()
	})
	defer stopRemover()

	start := time.Now()
	e2eWait(t, r, deadline, "both jobs to complete while A's directory vanishes", func() (bool, string) {
		st := r.eng.Status()
		if st.Paused || e2eQueue(t, r).Paused || e2eHasWarning(st, engine.WarnDiskFull, "") {
			t.Fatalf("the queue paused because the job directory vanished: paused %v, warnings %+v (%d BODY commands)",
				st.Paused, st.Warnings, e2eBodies(srv))
		}
		done := true
		for _, id := range []string{ja.ID, jb.ID} {
			j := env.job(t, id)
			if e2eTerminal(j.State) && j.State != store.StateCompleted {
				t.Fatalf("job %s ended %q (reason %q)", id, j.State, j.FailureReason)
			}
			done = done && j.State == store.StateCompleted
		}
		return done, fmt.Sprintf("%d BODY commands after %v", e2eBodies(srv), time.Since(start).Round(time.Millisecond))
	})
	stopRemover()

	mu.Lock()
	t.Logf("removed A's directory %d times (%d skipped because A had finished), %d BODY commands for %d segments",
		removed, skipped, e2eBodies(srv), e2eSegments(append(aFiles, bFiles...)...))
	if removed == 0 {
		t.Errorf("A finished before its directory could be removed once; the test did not exercise anything")
	}
	mu.Unlock()

	for _, f := range aFiles {
		env.assertFile(t, ja.ID, f)
	}
	for _, f := range bFiles {
		env.assertFile(t, jb.ID, f)
	}
	for _, id := range []string{ja.ID, jb.ID} {
		if d := e2eDetail(t, r, id); d.Job.DoneBytes != d.Job.SizeBytes || d.Job.MissingArticles != 0 {
			t.Errorf("job %s: DoneBytes %d of %d, missing %d; want all done, none missing",
				id, d.Job.DoneBytes, d.Job.SizeBytes, d.Job.MissingArticles)
		}
	}
}

// TestE2EVanishingJobDirBeforeFinish removes the directory of a
// single-file job after its last segment was written and saved but before
// the job left the queue. Its FinishJob is held back by a trigger, which
// makes that window deterministic. The job must not end completed with a
// missing file: it downloads the file again.
func TestE2EVanishingJobDirBeforeFinish(t *testing.T) {
	env := e2eNewEnv(t)
	a := e2eNewFile("data.bin", 120_000, 4_000, 721)
	srv := e2eFakeServer(t, nntptest.Config{}, a)
	env.addServer(t, srv, "Primary", 0, 4)
	added := e2eAdd(t, env.newEngine(nil), engine.AddRequest{Data: e2eNZB(t, "late", a)})
	unblock := e2eBlockHistory(t, env, added.ID)

	r := env.start(t)
	e2eWait(t, r, e2eWaitTimeout, "every segment to be saved", func() (bool, string) {
		n := env.doneBits(t, added.ID)
		return n == a.segments(), fmt.Sprintf("%d of %d done bits", n, a.segments())
	})
	if j := env.job(t, added.ID); j.Position < 0 {
		t.Fatalf("job left the queue although its history insert is blocked")
	}
	if err := os.RemoveAll(env.jobDir(t, added.ID)); err != nil {
		t.Fatalf("remove job directory: %v", err)
	}
	run1 := e2eBodies(srv)
	unblock()

	env.waitCompleted(t, r, added.ID)
	env.assertFile(t, added.ID, a)
	if again := e2eBodies(srv) - run1; again != a.segments() {
		t.Errorf("fetched %d bodies after the removal, want %d (the whole lost file once)", again, a.segments())
	}
}
