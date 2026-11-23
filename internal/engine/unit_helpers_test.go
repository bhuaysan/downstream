package engine

import (
	"context"
	"errors"
	"hash/crc32"
	"testing"
	"time"

	"downstream/internal/store"
	"downstream/internal/yenc"
)

// Timing bounds of the unit tests. A worker that should block must stay
// blocked for blockCheck; a worker that should wake must do so within
// wakeLimit; nothing waits longer than testTimeout, so a broken
// implementation fails instead of hanging the test binary.
const (
	blockCheck  = 100 * time.Millisecond
	wakeLimit   = time.Second
	testTimeout = 5 * time.Second
)

// segRef names one segment independent of the task that carried it.
type segRef struct {
	Job  string
	File int
	Seg  int
}

func refOf(t task) segRef { return segRef{Job: t.Job, File: t.File, Seg: t.Seg} }

func srv(id string, priority int) schedServer {
	return schedServer{ID: id, Priority: priority}
}

// newTestSched returns a scheduler with the given servers that is closed
// when the test ends.
func newTestSched(t *testing.T, servers ...schedServer) *sched {
	t.Helper()
	s := newSched()
	s.setServers(servers)
	t.Cleanup(s.close)
	return s
}

// newFile returns a file of n segments with empty bitmaps.
func newFile(n int) schedFile {
	return schedFile{Segments: n, Done: store.NewBitmap(n), Missing: store.NewBitmap(n)}
}

// newJob returns an unpaused job with one file per segment count.
func newJob(id string, segs ...int) schedJob {
	j := schedJob{ID: id}
	for _, n := range segs {
		j.Files = append(j.Files, newFile(n))
	}
	return j
}

// mustNext calls next for server and fails the test unless it returns a
// task within testTimeout.
func mustNext(t *testing.T, s *sched, server string) task {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
	defer cancel()
	tk, err := s.next(ctx, server)
	if err != nil {
		t.Fatalf("next(%q): %v, want a task", server, err)
	}
	return tk
}

// wantNext calls next for server and checks the segment it returns.
func wantNext(t *testing.T, s *sched, server string, want segRef) task {
	t.Helper()
	tk := mustNext(t, s, server)
	if got := refOf(tk); got != want {
		t.Fatalf("next(%q) = %+v, want %+v", server, got, want)
	}
	return tk
}

// assertBlocked checks that next for server has nothing to hand out: it
// must still be waiting after blockCheck.
func assertBlocked(t *testing.T, s *sched, server string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), blockCheck)
	defer cancel()
	tk, err := s.next(ctx, server)
	switch {
	case err == nil:
		t.Fatalf("next(%q) = %+v, want it to block", server, refOf(tk))
	case !errors.Is(err, context.DeadlineExceeded):
		t.Fatalf("next(%q) returned %v, want it to block until the context ends", server, err)
	}
}

type nextResult struct {
	task task
	err  error
}

// goNext calls next for server in a goroutine. The goroutine ends when it
// gets a result or when the test ends (its context is cancelled then).
func goNext(t *testing.T, s *sched, server string) <-chan nextResult {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return goNextCtx(ctx, s, server)
}

func goNextCtx(ctx context.Context, s *sched, server string) <-chan nextResult {
	ch := make(chan nextResult, 1)
	go func() {
		tk, err := s.next(ctx, server)
		ch <- nextResult{task: tk, err: err}
	}()
	return ch
}

// assertWaiting checks that the next call behind ch has not returned
// within blockCheck.
func assertWaiting(t *testing.T, ch <-chan nextResult) {
	t.Helper()
	select {
	case r := <-ch:
		t.Fatalf("next returned (%+v, %v), want it to block", refOf(r.task), r.err)
	case <-time.After(blockCheck):
	}
}

// awaitNext waits up to d for the next call behind ch.
func awaitNext(t *testing.T, ch <-chan nextResult, d time.Duration) nextResult {
	t.Helper()
	select {
	case r := <-ch:
		return r
	case <-time.After(d):
		t.Fatalf("next did not return within %v", d)
		return nextResult{}
	}
}

// awaitTask waits up to wakeLimit for the next call behind ch and checks
// that it returned the segment want.
func awaitTask(t *testing.T, ch <-chan nextResult, want segRef) task {
	t.Helper()
	r := awaitNext(t, ch, wakeLimit)
	if r.err != nil {
		t.Fatalf("next: %v, want %+v", r.err, want)
	}
	if got := refOf(r.task); got != want {
		t.Fatalf("next = %+v, want %+v", got, want)
	}
	return r.task
}

// findProgress returns the snapshot entry of one file.
func findProgress(p []fileProgress, job string, file int) (fileProgress, bool) {
	for _, fp := range p {
		if fp.Job == job && fp.File == file {
			return fp, true
		}
	}
	return fileProgress{}, false
}

// splitParts cuts data into parts of partSize bytes as yenc.Decode would
// return them for a multi-part post. When fileCRC is set, the last part
// carries the whole-file crc32.
func splitParts(data []byte, partSize int, fileCRC bool) []yenc.Part {
	var parts []yenc.Part
	total := (len(data) + partSize - 1) / partSize
	for i := 0; i*partSize < len(data); i++ {
		begin := i * partSize
		end := min(begin+partSize, len(data))
		d := append([]byte(nil), data[begin:end]...)
		sum := crc32.ChecksumIEEE(d)
		parts = append(parts, yenc.Part{
			Name:       "file.bin",
			FileSize:   int64(len(data)),
			Number:     i + 1,
			Total:      total,
			Begin:      int64(begin),
			End:        int64(end),
			Size:       int64(len(d)),
			PartCRC:    sum,
			HasPartCRC: true,
			CRC:        sum,
			Data:       d,
		})
	}
	if fileCRC && len(parts) > 0 {
		last := &parts[len(parts)-1]
		last.FileCRC, last.HasFileCRC = crc32.ChecksumIEEE(data), true
	}
	return parts
}
