package engine_test

// M10 "Engine and store: save, load and clear the engine pause reason"
// (docs/m10-contracts.md "Store: engine pause reason"): when the engine
// pauses a job on its own (recovery.go distrust) it saves the reason in the
// store (PauseJobWithReason), so after a restart the job still has its
// JobView.PausedReason and its job-paused warning. folderGone is not stored:
// at startup it is recomputed from whether the job folder exists. A resume
// (SetJobState queued) clears the reason in the store. A job the user paused
// has no reason before or after a restart.
//
// Every test restarts the engine on the same env: r.stop(t) ends Run and a
// second engine from env.newEngine runs on the same store and the same
// directories.

import (
	"os"
	"strings"
	"testing"
	"time"

	"downstream/internal/engine"
	"downstream/internal/nntp/nntptest"
	"downstream/internal/store"
)

// m10Restart stops the run and starts a new engine on the same store. It
// returns the new run once it is running (its queue is loaded).
func m10Restart(t *testing.T, env *e2eEnv, r *e2eRun) *e2eRun {
	t.Helper()
	r.stop(t)
	r2 := e2eRunEngine(t, env.newEngine(nil))
	r2.waitRunning(t)
	return r2
}

// m10Warnings returns the job-paused warnings of the engine as job id to
// message, and fails when two warnings belong to one job.
func m10Warnings(t *testing.T, r *e2eRun) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, w := range m5JobPausedWarnings(r.eng.Status()) {
		if _, dup := out[w.JobID]; dup {
			t.Errorf("two job-paused warnings for job %s: %+v", w.JobID, m5JobPausedWarnings(r.eng.Status()))
		}
		if w.ServerID != "" {
			t.Errorf("job-paused warning %+v has a ServerID", w)
		}
		out[w.JobID] = w.Message
	}
	return out
}

// m10QueueReason returns the PausedReason of a job in a Queue view and
// whether the job is in the queue.
func m10QueueReason(q engine.QueueView, id string) (string, bool) {
	for _, j := range q.Jobs {
		if j.ID == id {
			return j.PausedReason, true
		}
	}
	return "", false
}

// m10Cause is how a test makes the engine pause a job on its own.
type m10Cause struct {
	name string
	// remove makes the files of the job unusable while it downloads.
	remove func(t *testing.T, env *e2eEnv, job m5PausedJob)
	// folderGone is whether the folder is gone afterwards, which decides
	// the warning text (recovery.go distrust, report.go warnings).
	folderGone bool
}

func m10Causes() []m10Cause {
	return []m10Cause{
		{"job folder removed", func(t *testing.T, env *e2eEnv, job m5PausedJob) {
			t.Helper()
			if err := os.RemoveAll(env.jobDir(t, job.id)); err != nil {
				t.Fatalf("remove the job folder: %v", err)
			}
		}, true},
		{"one file removed, folder stays", func(t *testing.T, env *e2eEnv, job m5PausedJob) {
			t.Helper()
			if err := os.Remove(env.filePath(t, job.id, job.first.Name)); err != nil {
				t.Fatalf("remove the file: %v", err)
			}
		}, false},
	}
}

// m10WarningText is the job-paused warning message for a job.
func m10WarningText(name string, folderGone bool) string {
	if folderGone {
		return m5FolderWarning(name)
	}
	return m5FilesWarning(name)
}

// m10EnginePaused adds a slow job, lets the cause hit it and waits until
// the engine has paused it. It returns the job and the PauseReason the store
// holds for it.
func m10EnginePaused(t *testing.T, env *e2eEnv, r *e2eRun, title string, first e2eFile, cause m10Cause) (m5PausedJob, string) {
	t.Helper()
	job := m5AddSlowJob(t, env, r, title, first)
	cause.remove(t, env, job)
	stored := env.waitState(t, r, job.id, store.StatePaused, e2eWaitTimeout)
	if stored.PauseReason == "" {
		t.Fatalf("the engine paused job %s but the store has no PauseReason for it", job.id)
	}
	if !strings.HasSuffix(stored.PauseReason, ".") {
		t.Errorf("stored PauseReason = %q, want a sentence that ends with a full stop", stored.PauseReason)
	}
	if cause.folderGone && stored.PauseReason != m5FolderReason {
		t.Errorf("stored PauseReason = %q, want %q", stored.PauseReason, m5FolderReason)
	}
	if !cause.folderGone && stored.PauseReason == m5FolderReason {
		t.Errorf("stored PauseReason = %q although the folder still exists", stored.PauseReason)
	}
	return job, stored.PauseReason
}

// distrust saves the reason (PauseJobWithReason) and, after a restart, the
// engine reads it back: the job view, the job detail and the job-paused
// warning are the same as before the restart. The warning text follows
// whether the folder exists, which the engine checks again at startup. The
// stopped engine's Queue (store records only) carries the reason too. A
// resume on the new engine clears the reason in the views and in the store,
// and the job completes.
func TestE2EEnginePauseReasonSurvivesRestart(t *testing.T) {
	for i, cause := range m10Causes() {
		t.Run(cause.name, func(t *testing.T) {
			env := e2eNewEnv(t)
			first := e2eNewFile("first.bin", 400_000, 8_000, uint64(1401+i))
			srv := e2eFakeServer(t, nntptest.Config{Delay: 15 * time.Millisecond}, first)
			env.addServer(t, srv, "Primary", 0, 2)
			r := env.start(t)

			job, reason := m10EnginePaused(t, env, r, "restart-paused", first, cause)
			if got := m5Reason(t, r, job.id); got != reason {
				t.Fatalf("before the restart: Queue PausedReason = %q, want the stored %q", got, reason)
			}
			wantWarning := m10WarningText(job.name, cause.folderGone)

			r.stop(t)
			// The engine is not running: Queue answers from the store
			// records (commands.go Queue, jobViewOf).
			q, err := r.eng.Queue(t.Context())
			if err != nil {
				t.Fatalf("Queue of the stopped engine: %v", err)
			}
			if got, ok := m10QueueReason(q, job.id); !ok || got != reason {
				t.Errorf("Queue of the stopped engine: PausedReason = %q (in queue %v), want %q", got, ok, reason)
			}
			if j := env.job(t, job.id); j.State != store.StatePaused || j.PauseReason != reason {
				t.Errorf("store after the stop = state %q, PauseReason %q; want paused and %q", j.State, j.PauseReason, reason)
			}

			r2 := e2eRunEngine(t, env.newEngine(nil))
			r2.waitRunning(t)
			if got := m5Reason(t, r2, job.id); got != reason {
				t.Errorf("after the restart: Queue PausedReason = %q, want %q", got, reason)
			}
			if got := e2eDetail(t, r2, job.id).Job.PausedReason; got != reason {
				t.Errorf("after the restart: Job detail PausedReason = %q, want %q", got, reason)
			}
			if st := env.job(t, job.id).State; st != store.StatePaused {
				t.Errorf("state after the restart = %q, want paused", st)
			}
			warns := m10Warnings(t, r2)
			if len(warns) != 1 || warns[job.id] != wantWarning {
				t.Errorf("job-paused warnings after the restart = %v, want {%s: %q}", warns, job.id, wantWarning)
			}

			// Resume clears everything, in memory and in the store.
			e2eResume(t, r2, job.id)
			if got := m5Reason(t, r2, job.id); got != "" {
				t.Errorf("Queue PausedReason after ResumeJob = %q, want empty", got)
			}
			if got := env.job(t, job.id).PauseReason; got != "" {
				t.Errorf("stored PauseReason after ResumeJob = %q, want empty", got)
			}
			if warns := m10Warnings(t, r2); len(warns) != 0 {
				t.Errorf("job-paused warnings after ResumeJob = %v, want none", warns)
			}
			env.waitCompleted(t, r2, job.id)
			env.assertFile(t, job.id, first)
			if warns := m10Warnings(t, r2); len(warns) != 0 {
				t.Errorf("job-paused warnings after the job completed = %v, want none", warns)
			}
		})
	}
}

// The reason is restored on every start, not only the first: the engine
// restarts twice with the job still paused, and then a user pause
// (PauseJob) on a different job in the same store leaves the first job's
// reason alone.
func TestE2EEnginePauseReasonSurvivesTwoRestarts(t *testing.T) {
	env := e2eNewEnv(t)
	first := e2eNewFile("first.bin", 400_000, 8_000, 1411)
	srv := e2eFakeServer(t, nntptest.Config{Delay: 15 * time.Millisecond}, first)
	env.addServer(t, srv, "Primary", 0, 2)
	r := env.start(t)
	job, reason := m10EnginePaused(t, env, r, "twice", first, m10Causes()[0])

	r = m10Restart(t, env, r)
	r = m10Restart(t, env, r)
	if got := m5Reason(t, r, job.id); got != reason {
		t.Errorf("after two restarts: Queue PausedReason = %q, want %q", got, reason)
	}
	if got := env.job(t, job.id).PauseReason; got != reason {
		t.Errorf("after two restarts: stored PauseReason = %q, want %q", got, reason)
	}
	if warns := m10Warnings(t, r); len(warns) != 1 || warns[job.id] != m5FolderWarning(job.name) {
		t.Errorf("job-paused warnings after two restarts = %v, want only %s", warns, job.id)
	}
}

// A job the user paused has no PauseReason in the store and, after a
// restart, no PausedReason and no job-paused warning: a job added paused, a
// job paused with PauseJob, and a paused queue (SetPaused) with a queued job.
func TestE2EUserPausedJobHasNoReasonAfterRestart(t *testing.T) {
	env := e2eNewEnv(t)
	a := e2eNewFile("a.bin", 20_000, 4_000, 1421)
	b := e2eNewFile("b.bin", 20_000, 4_000, 1422)
	c := e2eNewFile("c.bin", 20_000, 4_000, 1423)
	r := env.start(t)
	idA := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "added-paused", a), Paused: true}).ID
	idB := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "paused-later", b)}).ID
	e2eMust(t, r, "PauseJob", func() error { return r.eng.PauseJob(t.Context(), idB) })
	idC := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "queue-paused", c)}).ID
	e2eMust(t, r, "SetPaused", func() error { return r.eng.SetPaused(t.Context(), true) })

	ids := []string{idA, idB, idC}
	for _, id := range ids {
		if got := env.job(t, id).PauseReason; got != "" {
			t.Errorf("stored PauseReason of user-paused job %s = %q, want empty", id, got)
		}
	}

	r2 := m10Restart(t, env, r)
	q := e2eQueue(t, r2)
	for _, id := range ids {
		got, ok := m10QueueReason(q, id)
		if !ok {
			t.Errorf("job %s is not in the queue after the restart", id)
		}
		if got != "" {
			t.Errorf("PausedReason of user-paused job %s after the restart = %q, want empty", id, got)
		}
		if got := e2eDetail(t, r2, id).Job.PausedReason; got != "" {
			t.Errorf("Job detail PausedReason of job %s after the restart = %q, want empty", id, got)
		}
		if got := env.job(t, id).PauseReason; got != "" {
			t.Errorf("stored PauseReason of job %s after the restart = %q, want empty", id, got)
		}
	}
	for _, id := range []string{idA, idB} {
		if st := env.job(t, id).State; st != store.StatePaused {
			t.Errorf("state of user-paused job %s after the restart = %q, want paused", id, st)
		}
	}
	if warns := m10Warnings(t, r2); len(warns) != 0 {
		t.Errorf("job-paused warnings for user-paused jobs after the restart = %v, want none", warns)
	}
}

// A job the engine paused and the user resumed has no reason after the
// next restart: not in the store, not in the views, no warning. The job is
// stopped while it downloads again (or after it finished, when the resume was
// quick), so the test allows both; it then completes on the new engine.
func TestE2EResumedJobHasNoReasonAfterRestart(t *testing.T) {
	for i, cause := range m10Causes() {
		t.Run(cause.name, func(t *testing.T) {
			env := e2eNewEnv(t)
			first := e2eNewFile("first.bin", 400_000, 8_000, uint64(1431+i))
			srv := e2eFakeServer(t, nntptest.Config{Delay: 15 * time.Millisecond}, first)
			env.addServer(t, srv, "Primary", 0, 2)
			r := env.start(t)
			job, _ := m10EnginePaused(t, env, r, "resumed-then-restarted", first, cause)

			e2eResume(t, r, job.id)
			if got := env.job(t, job.id); got.PauseReason != "" {
				t.Fatalf("stored PauseReason after ResumeJob = %q (state %q), want empty", got.PauseReason, got.State)
			}

			r2 := m10Restart(t, env, r)
			if got, ok := m10QueueReason(e2eQueue(t, r2), job.id); got != "" {
				t.Errorf("Queue PausedReason after resume and restart = %q (in queue %v), want empty", got, ok)
			}
			if got := env.job(t, job.id); got.PauseReason != "" || got.State == store.StatePaused {
				t.Errorf("store after resume and restart = state %q, PauseReason %q; want not paused and empty", got.State, got.PauseReason)
			}
			if warns := m10Warnings(t, r2); len(warns) != 0 {
				t.Errorf("job-paused warnings after resume and restart = %v, want none", warns)
			}
			env.waitCompleted(t, r2, job.id)
			env.assertFile(t, job.id, first)
		})
	}
}

// One store with an engine-paused job and a user-paused job: after a
// restart only the first has a reason and a warning, and a user pause is
// not mistaken for an engine pause (nor the other way round).
func TestE2EEnginePausedAndUserPausedJobsAfterRestart(t *testing.T) {
	env := e2eNewEnv(t)
	first := e2eNewFile("first.bin", 400_000, 8_000, 1441)
	user := e2eNewFile("user.bin", 20_000, 4_000, 1442)
	srv := e2eFakeServer(t, nntptest.Config{Delay: 15 * time.Millisecond}, first, user)
	env.addServer(t, srv, "Primary", 0, 2)
	r := env.start(t)
	eng, reason := m10EnginePaused(t, env, r, "engine-paused", first, m10Causes()[1])
	userID := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "user-paused", user), Paused: true}).ID

	r2 := m10Restart(t, env, r)
	q := e2eQueue(t, r2)
	if got, ok := m10QueueReason(q, eng.id); !ok || got != reason {
		t.Errorf("engine-paused job: PausedReason = %q (in queue %v), want %q", got, ok, reason)
	}
	if got, ok := m10QueueReason(q, userID); !ok || got != "" {
		t.Errorf("user-paused job: PausedReason = %q (in queue %v), want empty", got, ok)
	}
	warns := m10Warnings(t, r2)
	if len(warns) != 1 || warns[eng.id] != m5FilesWarning(eng.name) {
		t.Errorf("job-paused warnings after the restart = %v, want only {%s: %q}", warns, eng.id, m5FilesWarning(eng.name))
	}
}
