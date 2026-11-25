package engine_test

// End-to-end tests for files with missing articles that par2 does or does
// not protect: the real engine with the real postproc.Processor and the real
// par2 against nntptest. The engine tells post-processing how many articles
// of each file were bad (postproc.File.BadArticles); a data file with bad
// articles that no par2 set protects fails the job (internal/postproc/
// postproc.go reasonUnprotected, docs/postproc.md "verifying"). Each test
// skips when par2 is not on PATH.

import (
	"strings"
	"testing"

	"downstream/internal/store"
)

// pu holds the two data files and the par2 set that protects a.bin only.
type pu struct {
	a, b e2eFile
	pars []e2eFile
}

// puNew creates a.bin (12 segments) and b.bin (6 segments) and a par2 set
// over a.bin ONLY: 4 blocks of recovery in 2 volumes, enough for one lost
// segment (2 blocks) of a.bin.
func puNew(t *testing.T, par2 string) pu {
	t.Helper()
	work := t.TempDir()
	peWrite(t, work, "a.bin", e2eData(96_000, 931))
	peWrite(t, work, "b.bin", e2eData(48_000, 932))
	pars := peMakePar2(t, work, par2, 8, 2, pePartSize, "a.bin")
	return pu{
		a:    peFileFromDisk(t, work, "a.bin", pePartSize),
		b:    peFileFromDisk(t, work, "b.bin", pePartSize),
		pars: pars,
	}
}

func (p pu) files() []e2eFile {
	return append([]e2eFile{p.a, p.b}, p.pars...)
}

// postproc.go reasonUnprotected and Process "verifying": b.bin has a
// missing article, but the par2 set covers a.bin only, so nothing can
// repair b.bin. The job fails in verifying, right after the verify (the
// set is complete, so there is no repair), and names b.bin. Without
// BadArticles from the engine the job would complete with a broken b.bin.
func TestPar2UnprotectedFileWithMissingArticleFailsJob(t *testing.T) {
	par2 := peRequireTool(t, "par2")
	env := e2eNewEnv(t)
	p := puNew(t, par2)
	srv := peServer(t, map[string][]int{"b.bin": {3}}, p.files()...)
	env.addServer(t, srv, "Primary", 0, 4)

	r := peStart(t, env)
	added := peAdd(t, r, "Unprotected.File", "", p.files()...)
	job := peWait(t, env, r, added.ID, store.StateFailed)

	if !strings.Contains(job.FailureReason, "no par2 file protects it") {
		t.Errorf("FailureReason = %q, want it to contain %q", job.FailureReason, "no par2 file protects it")
	}
	if !strings.Contains(job.FailureReason, "b.bin") {
		t.Errorf("FailureReason = %q, want it to name b.bin", job.FailureReason)
	}
	if strings.Contains(job.FailureReason, "a.bin") {
		t.Errorf("FailureReason = %q names a.bin, which is protected and intact", job.FailureReason)
	}
	if job.MissingArticles != 1 {
		t.Errorf("MissingArticles = %d, want 1", job.MissingArticles)
	}
	h := peAssertHistory(t, env, added.ID, store.StateFailed)
	if h.FailedStage != store.StateVerifying {
		t.Errorf("history FailedStage = %q, want %q (every set is complete, so the check runs right after the verify)", h.FailedStage, store.StateVerifying)
	}
}

// The same set with the missing article in a.bin: par2 protects a.bin, so
// the held-back recovery is fetched, a.bin is repaired and the job
// completes. b.bin has no bad article and is not in any par2 set; that is
// fine and it is delivered unchanged.
func TestPar2ProtectedFileWithMissingArticleIsRepaired(t *testing.T) {
	par2 := peRequireTool(t, "par2")
	env := e2eNewEnv(t)
	p := puNew(t, par2)
	srv := peServer(t, map[string][]int{"a.bin": {5}}, p.files()...)
	env.addServer(t, srv, "Primary", 0, 4)

	r := peStart(t, env)
	added := peAdd(t, r, "Protected.File", "", p.files()...)
	job := peWait(t, env, r, added.ID, store.StateCompleted)

	peAssertOutput(t, job.OutputPath, map[string][]byte{"a.bin": p.a.Data, "b.bin": p.b.Data})
	peIncompleteEmpty(t, env)
	if job.MissingArticles != 1 {
		t.Errorf("MissingArticles = %d, want 1", job.MissingArticles)
	}
	peAssertHistory(t, env, added.ID, store.StateCompleted)
}
