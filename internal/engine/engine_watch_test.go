package engine_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"downstream/internal/engine"
	"downstream/internal/store"
)

// e2eStartWatch stores a watch folder and runs an engine that scans it
// every interval. No server is configured, so added jobs stay queued.
func e2eStartWatch(t *testing.T, env *e2eEnv, interval time.Duration) (*e2eRun, string) {
	t.Helper()
	dir := env.enableWatch(t)
	eng := env.newEngine(func(d *engine.Deps) { d.WatchInterval = interval })
	return e2eRunEngine(t, eng), dir
}

func e2eWriteFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatalf("create %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func e2eExists(path string) bool {
	_, err := os.Stat(path)
	return !errors.Is(err, os.ErrNotExist)
}

// e2eWaitPath waits until path exists (want true) or is gone (want false).
func e2eWaitPath(t *testing.T, r *e2eRun, path string, want bool) {
	t.Helper()
	e2eWait(t, r, 10*time.Second, fmt.Sprintf("%s to exist=%v", filepath.Base(path), want), func() (bool, string) {
		got := e2eExists(path)
		return got == want, fmt.Sprintf("exists=%v", got)
	})
}

// e2eWaitJobs waits until the queue holds n jobs and returns them.
func e2eWaitJobs(t *testing.T, r *e2eRun, n int) []engine.JobView {
	t.Helper()
	var jobs []engine.JobView
	e2eWait(t, r, 10*time.Second, fmt.Sprintf("%d jobs in the queue", n), func() (bool, string) {
		jobs = e2eQueue(t, r).Jobs
		return len(jobs) == n, fmt.Sprintf("%d jobs", len(jobs))
	})
	return jobs
}

// engine.go Deps.WatchInterval: a file is added once its size and mtime
// were unchanged over two scans. ROADMAP M2: watch folder for .nzb files.
func TestE2EWatchFolder(t *testing.T) {
	const interval = 50 * time.Millisecond
	tiny := e2eNewFile("tiny.bin", 1_000, 10_000, 301)

	t.Run("valid nzb becomes a job and is renamed to .queued", func(t *testing.T) {
		env := e2eNewEnv(t)
		r, dir := e2eStartWatch(t, env, interval)
		path := filepath.Join(dir, "My.Show.nzb")
		e2eWriteFile(t, path, e2eNZB(t, "", tiny))

		jobs := e2eWaitJobs(t, r, 1)
		if jobs[0].Source != store.SourceWatch {
			t.Errorf("Source = %q, want %q", jobs[0].Source, store.SourceWatch)
		}
		// AddRequest.Name: without a title the file name without .nzb.
		if jobs[0].Name != "My.Show" {
			t.Errorf("Name = %q, want My.Show", jobs[0].Name)
		}
		e2eWaitPath(t, r, path+".queued", true)
		e2eWaitPath(t, r, path, false)

		// A .queued file is not added again.
		time.Sleep(6 * interval)
		if n := len(e2eQueue(t, r).Jobs); n != 1 {
			t.Errorf("%d jobs after more scans, want 1", n)
		}
	})

	t.Run("gzip nzb becomes a job", func(t *testing.T) {
		env := e2eNewEnv(t)
		r, dir := e2eStartWatch(t, env, interval)
		path := filepath.Join(dir, "Packed.nzb.gz")
		e2eWriteFile(t, path, e2eGzip(t, e2eNZB(t, "", tiny)))

		jobs := e2eWaitJobs(t, r, 1)
		if jobs[0].Source != store.SourceWatch || jobs[0].Name != "Packed" {
			t.Errorf("job = name %q source %q, want Packed from watch", jobs[0].Name, jobs[0].Source)
		}
		e2eWaitPath(t, r, path, false)
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("read watch dir: %v", err)
		}
		if len(entries) != 1 || !strings.HasPrefix(entries[0].Name(), "Packed.nzb") || !strings.HasSuffix(entries[0].Name(), ".queued") {
			t.Errorf("watch dir holds %v, want the one file renamed to Packed.nzb….queued", entries)
		}
	})

	t.Run("invalid nzb is renamed to .failed", func(t *testing.T) {
		env := e2eNewEnv(t)
		r, dir := e2eStartWatch(t, env, interval)
		path := filepath.Join(dir, "broken.nzb")
		e2eWriteFile(t, path, []byte("<html><body>not an nzb</body></html>"))

		e2eWaitPath(t, r, path+".failed", true)
		e2eWaitPath(t, r, path, false)
		if n := len(e2eQueue(t, r).Jobs); n != 0 {
			t.Errorf("%d jobs for an invalid NZB, want 0", n)
		}
	})

	t.Run("subdirectories and other files are ignored", func(t *testing.T) {
		env := e2eNewEnv(t)
		r, dir := e2eStartWatch(t, env, interval)
		inner := filepath.Join(dir, "sub", "inner.nzb")
		notes := filepath.Join(dir, "notes.txt")
		e2eWriteFile(t, inner, e2eNZB(t, "", tiny))
		e2eWriteFile(t, notes, e2eNZB(t, "", tiny))
		marker := filepath.Join(dir, "marker.nzb")
		e2eWriteFile(t, marker, e2eNZB(t, "", tiny))

		e2eWaitJobs(t, r, 1)
		e2eWaitPath(t, r, marker+".queued", true)
		time.Sleep(6 * interval)
		jobs := e2eQueue(t, r).Jobs
		if len(jobs) != 1 || jobs[0].Name != "marker" {
			t.Errorf("queue = %+v, want only the marker job", jobs)
		}
		if !e2eExists(inner) {
			t.Error("file in a subdirectory was touched")
		}
		if !e2eExists(notes) {
			t.Error("non-NZB file was touched")
		}
	})

	t.Run("growing file is taken only once stable", func(t *testing.T) {
		env := e2eNewEnv(t)
		const slow = 100 * time.Millisecond
		r, dir := e2eStartWatch(t, env, slow)
		path := filepath.Join(dir, "grow.nzb")
		doc := e2eNZB(t, "", tiny)

		f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			t.Fatalf("create %s: %v", path, err)
		}
		defer f.Close()
		// Append a chunk every 20 ms for about 700 ms: every scan sees a
		// new size, so the half-written (invalid) file must not be taken.
		const chunks = 35
		step := (len(doc) + chunks - 1) / chunks
		for off := 0; off < len(doc); off += step {
			if _, err := f.Write(doc[off:min(off+step, len(doc))]); err != nil {
				t.Fatalf("append: %v", err)
			}
			if !e2eExists(path) || e2eExists(path+".failed") || e2eExists(path+".queued") {
				t.Fatalf("watch folder took grow.nzb after %d of %d bytes, while it was still growing", off+step, len(doc))
			}
			time.Sleep(20 * time.Millisecond)
		}
		if err := f.Close(); err != nil {
			t.Fatalf("close: %v", err)
		}

		jobs := e2eWaitJobs(t, r, 1)
		if jobs[0].Name != "grow" {
			t.Errorf("Name = %q, want grow", jobs[0].Name)
		}
		e2eWaitPath(t, r, path+".queued", true)
		if e2eExists(path + ".failed") {
			t.Error("grow.nzb.failed exists: the file was read before it was complete")
		}
	})
}
