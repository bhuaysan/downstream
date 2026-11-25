package engine_test

// A job stored under an older file-name rule. nzb.SanitizeFileName now
// replaces "*" and "?" with "_", but a job added before that rule keeps
// "part*1?.bin" as its stored (and on-disk) file name. After a restart that
// file is still the job's own file: resume must keep its done bits instead
// of taking the name for "not sanitized, so not on disk" (doc.go "Resume").

import (
	"os"
	"path/filepath"
	"testing"

	"downstream/internal/engine"
	"downstream/internal/nntp/nntptest"
)

func TestE2EResumeKeepsFileStoredUnderAnOlderNameRule(t *testing.T) {
	if testing.Short() {
		t.Skip("takes about 2 s")
	}
	const (
		cleanName = "part_1_.bin"
		oldName   = "part*1?.bin"
	)
	env := e2eNewEnv(t)
	f := e2eNewFile(cleanName, 240_000, 8_000, 961)
	srv := e2eFakeServer(t, nntptest.Config{Delay: e2eResumeDelay}, f)
	proxy := frStartProxy(t, srv)
	frAddProxied(t, env, proxy, e2eResumeConns)
	total := f.segments()

	// First run: stopped part-way, gracefully, so nothing in flight is lost.
	eng := env.newEngine(nil)
	added := e2eAdd(t, eng, engine.AddRequest{Data: e2eNZB(t, "Old Name", f)})
	r := e2eRunEngine(t, eng)
	e2eWaitBodies(t, r, srv, 8)
	e2eMust(t, r, "SetPaused(true)", func() error { return r.eng.SetPaused(t.Context(), true) })
	e2eWaitStable(t, r, srv, e2eDrainWindow)
	r.stop(t)

	done := env.doneBits(t, added.ID)
	if done == 0 || done >= total {
		t.Fatalf("after the first run %d of %d segments are done; the test needs a partial download", done, total)
	}
	files := env.jobFiles(t, added.ID)
	if len(files) != 1 || files[0].Name != cleanName {
		t.Fatalf("stored files = %+v, want one called %q (the current sanitize rule leaves it alone)", files, cleanName)
	}

	// Make the job look like one stored by an older release: the name
	// contains "*" and "?", in the store and on disk.
	env.rawExec(t, `UPDATE job_files SET name = ? WHERE job_id = ? AND name = ?`, oldName, added.ID, cleanName)
	dir := env.jobDir(t, added.ID)
	if err := os.Rename(filepath.Join(dir, cleanName), filepath.Join(dir, oldName)); err != nil {
		t.Fatalf("rename the file on disk to its old name: %v", err)
	}

	r2 := env.start(t)
	job := env.waitCompleted(t, r2, added.ID)
	if job.MissingArticles != 0 {
		t.Errorf("MissingArticles = %d, want 0", job.MissingArticles)
	}

	// The segments that were done are not fetched again.
	frAssertFetchedOnce(t, proxy, f, 1, "its done bits must survive the restart although the stored name has \"*\" and \"?\"")

	// The file keeps its old name and has the right content.
	f.Name = oldName
	env.assertFile(t, added.ID, f)
	env.assertAbsent(t, added.ID, cleanName)
	if got := env.jobFiles(t, added.ID); len(got) != 1 || got[0].Name != oldName {
		t.Errorf("stored files after the second run = %+v, want one called %q", got, oldName)
	}
}
