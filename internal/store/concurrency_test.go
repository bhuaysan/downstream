package store_test

import (
	"fmt"
	"sync"
	"testing"

	"downstream/internal/store"
)

// store.go: "Its methods are safe for concurrent use." and Open sets
// busy_timeout=5000 on every connection. Writers from several goroutines
// must neither fail with "database is locked" nor lose writes. Run with
// -race.
func TestConcurrentUse(t *testing.T) {
	const (
		progressWorkers = 4
		logWorkers      = 3
		iterations      = 40
	)
	st, path := openTestStorePath(t)
	raw := openRaw(t, path)

	type target struct {
		job  store.Job
		file store.JobFile
	}
	targets := make([]target, progressWorkers)
	for i := range targets {
		j := createJob(t, st, fmt.Sprintf("seed-%d", i))
		targets[i] = target{job: j, file: jobFiles(t, st, j.ID)[0]}
	}

	var wg sync.WaitGroup
	run := func(name string, fn func(i int) error) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range iterations {
				if err := fn(i); err != nil {
					t.Errorf("%s, iteration %d: %v", name, i, err)
					return
				}
			}
		}()
	}

	// Each worker checkpoints progress of its own job, with deltas for the
	// server usage that must add up.
	for w, tg := range targets {
		run(fmt.Sprintf("SaveProgress %d", w), func(i int) error {
			return st.SaveProgress(t.Context(), store.Progress{
				Files: []store.FileProgress{{
					FileID: tg.file.ID, FileSize: 700,
					Done: bitmapOf(10, i%10), Missing: store.NewBitmap(10), Complete: i == iterations-1,
				}},
				Jobs:    []store.JobProgress{{JobID: tg.job.ID, DoneBytes: int64(i), MissingArticles: i % 3}},
				Servers: []store.ServerUsage{{JobID: tg.job.ID, ServerID: "srv", Articles: 1, Bytes: 10}},
			})
		})
	}
	for w := range logWorkers {
		tg := targets[w%len(targets)]
		run(fmt.Sprintf("AppendLog %d", w), func(i int) error {
			return st.AppendLog(t.Context(), tg.job.ID, store.LogEntry{
				At: baseTime, Stage: store.StateDownloading, Level: "info", Message: fmt.Sprintf("w%d line %d", w, i),
			})
		})
	}
	// Readers.
	run("Queue", func(int) error {
		_, err := st.Queue(t.Context())
		return err
	})
	run("JobFiles", func(i int) error {
		_, err := st.JobFiles(t.Context(), targets[i%len(targets)].job.ID)
		return err
	})
	// Queue writers: new jobs and moves at the same time.
	run("CreateJob", func(i int) error {
		_, err := st.CreateJob(t.Context(), newJobInput(fmt.Sprintf("extra-%d", i)))
		return err
	})
	run("MoveJob", func(i int) error {
		return st.MoveJob(t.Context(), targets[i%len(targets)].job.ID, i%5)
	})
	run("SetJobState", func(i int) error {
		state := store.StateDownloading
		if i%2 == 1 {
			state = store.StatePaused
		}
		return st.SetJobState(t.Context(), targets[0].job.ID, state, "")
	})
	wg.Wait()
	if t.Failed() {
		return
	}

	// Nothing was lost.
	if n := rawCount(t, raw, "SELECT COUNT(*) FROM job_log"); n != logWorkers*iterations {
		t.Errorf("job_log has %d rows, want %d", n, logWorkers*iterations)
	}
	for _, tg := range targets {
		usage, err := st.JobServers(t.Context(), tg.job.ID)
		if err != nil {
			t.Fatalf("JobServers: %v", err)
		}
		if len(usage) != 1 || usage[0].Articles != iterations || usage[0].Bytes != 10*iterations {
			t.Errorf("usage of %s = %+v, want %d articles and %d bytes", tg.job.Name, usage, iterations, 10*iterations)
		}
		f := jobFiles(t, st, tg.job.ID)[0]
		if !f.Complete || f.FileSize != 700 {
			t.Errorf("file of %s: Complete, FileSize = %v, %d; want true, 700", tg.job.Name, f.Complete, f.FileSize)
		}
	}

	// The queue is still numbered 0..n-1 without duplicates (queueNames
	// checks every position).
	names := queueNames(t, st)
	if want := progressWorkers + iterations; len(names) != want {
		t.Errorf("queue has %d jobs, want %d", len(names), want)
	}
}
