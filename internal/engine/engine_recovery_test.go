package engine_test

// End-to-end tests for files whose data on disk can no longer be trusted
// while their job runs (doc.go "End of a download"): the job pauses with a
// warning in its log, the rest of the queue goes on, and ResumeJob
// downloads the affected files again.

import (
	"fmt"
	"os"
	"testing"
	"time"

	"downstream/internal/engine"
	"downstream/internal/nntp/nntptest"
	"downstream/internal/store"
)

// e2eWaitPausedForReset waits until job id is paused and its log carries
// the warning that says why.
func e2eWaitPausedForReset(t *testing.T, env *e2eEnv, r *e2eRun, id string) {
	t.Helper()
	env.waitState(t, r, id, store.StatePaused, e2eWaitTimeout)
	for _, l := range e2eDetail(t, r, id).Log {
		if l.Level == "warn" && l.Message != "" {
			return
		}
	}
	t.Errorf("job %s paused without a warning in its log", id)
}

// e2eResume resumes job id.
func e2eResume(t *testing.T, r *e2eRun, id string) {
	t.Helper()
	e2eMust(t, r, "ResumeJob("+id+")", func() error { return r.eng.ResumeJob(t.Context(), id) })
}

// e2eReplace replaces the file at path with a file of the same size and
// other content, through a rename, so it gets another inode.
func e2eReplace(t *testing.T, path string, content []byte) {
	t.Helper()
	tmp := path + ".replacement"
	if err := os.WriteFile(tmp, content, 0o640); err != nil {
		t.Fatalf("write replacement: %v", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		t.Fatalf("rename replacement: %v", err)
	}
}

// ROADMAP M3, carried over: a file replaced by a same-size copy after it
// completed, while its job waits to finish, must not end in a "completed"
// job. The job pauses with a warning; ResumeJob downloads the file again.
func TestE2EReplacedFileAtFinishIsDownloadedAgain(t *testing.T) {
	env := e2eNewEnv(t)
	a := e2eNewFile("data.bin", 120_000, 4_000, 741)
	srv := e2eFakeServer(t, nntptest.Config{}, a)
	env.addServer(t, srv, "Primary", 0, 4)
	added := e2eAdd(t, env.newEngine(nil), engine.AddRequest{Data: e2eNZB(t, "replaced", a)})
	unblock := e2eBlockHistory(t, env, added.ID)

	r := env.start(t)
	e2eWaitFinishPending(t, env, r, srv, added.ID, a.segments())
	e2eReplace(t, env.filePath(t, added.ID, a.Name), make([]byte, len(a.Data)))
	before := e2eBodies(srv)
	unblock()

	e2eWaitPausedForReset(t, env, r, added.ID)
	e2eResume(t, r, added.ID)
	env.waitCompleted(t, r, added.ID)
	env.assertFile(t, added.ID, a)
	if again := e2eBodies(srv) - before; again != a.segments() {
		t.Errorf("fetched %d bodies after the replacement, want %d (the whole file once)", again, a.segments())
	}
}

// doc.go "End of a download": a checkpoint that finds an open file
// replaced on disk pauses only its job; the queue goes on. ResumeJob
// downloads the file again.
func TestE2EReplacedOpenFileDuringDownload(t *testing.T) {
	env := e2eNewEnv(t)
	slow := e2eNewFile("slow.bin", 400_000, 8_000, 742)
	other := e2eNewFile("other.bin", 40_000, 8_000, 743)
	srv := e2eFakeServer(t, nntptest.Config{Delay: 20 * time.Millisecond}, slow, other)
	env.addServer(t, srv, "Primary", 0, 2)

	r := env.start(t)
	ja := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "A", slow)})
	path := env.filePath(t, ja.ID, slow.Name)
	e2eWait(t, r, e2eWaitTimeout, "some segments of A to be saved", func() (bool, string) {
		n := env.doneBits(t, ja.ID)
		return n > 0, fmt.Sprintf("%d done bits", n)
	})
	if env.doneBits(t, ja.ID) >= slow.segments() {
		t.Fatal("A was finished before its file could be replaced; the test needs it in progress")
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	e2eReplace(t, path, content) // the same bytes, but another file
	jb := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "B", other)})

	e2eWaitPausedForReset(t, env, r, ja.ID)
	env.waitCompleted(t, r, jb.ID)
	if r.eng.Status().Paused {
		t.Error("the whole queue paused, want only the job with the replaced file")
	}

	e2eResume(t, r, ja.ID)
	env.waitCompleted(t, r, ja.ID)
	env.assertFile(t, ja.ID, slow)
	env.assertFile(t, jb.ID, other)
}
