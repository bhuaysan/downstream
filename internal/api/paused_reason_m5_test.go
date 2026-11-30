package api

// M5 T3, C3 (docs/api.md "Health and status", "Queue"): a job the engine
// paused because its files changed on disk has Job.pausedReason, and
// GET /api/status has one warning {"kind":"job-paused","message":...,
// "subjectId":<job id>} for it. Resuming (PATCH /api/queue/{id}) or
// removing the job clears both.

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"downstream/internal/nntp/nntptest"
	"downstream/internal/store"
)

const m5FolderReason = "The folder of this job was removed from the disk."

// m5PausedByRemoval adds a job that downloads slowly, removes its folder
// while it is in flight and waits until the engine has paused it.
func m5PausedByRemoval(t *testing.T, env *testEnv, name string, seed uint64) string {
	t.Helper()
	f := newTestFile(name+".bin", 400_000, 8_000, seed)
	srv := nntptest.Start(t, nntptest.Config{Delay: 15 * time.Millisecond})
	srv.AddPost(f.Post)
	env.storeServer(t, store.ServerInput{
		Name: "Slow " + name, Host: srv.Host(), Port: srv.Port(), Connections: 2, Enabled: true,
	})
	id := env.addJob(t, name, buildNZB(t, "", f), false).ID
	deadline := time.Now().Add(waitTimeout)
	for {
		if _, err := os.Stat(filepath.Join(env.jobDir(t, id), f.Name)); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the file of %s was not created within %v", name, waitTimeout)
		}
		time.Sleep(pollEvery)
	}
	if err := os.RemoveAll(env.jobDir(t, id)); err != nil {
		t.Fatalf("remove the job folder: %v", err)
	}
	env.waitJob(t, id, "the job to be paused by the engine", func(j store.Job) bool { return j.State == store.StatePaused })
	return id
}

// m5JobWarnings returns the job-paused warnings of GET /api/status.
func m5JobWarnings(t *testing.T, env *testEnv) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, w := range list(t, "status", env.status(t), "warnings") {
		wm, _ := w.(map[string]any)
		assertKeys(t, "warning", wm, "kind", "message", "subjectId")
		if wm["kind"] == "job-paused" {
			out = append(out, wm)
		}
	}
	return out
}

// docs/api.md "Status": the warning is {"kind":"job-paused","message":
// "<name> was paused: its folder was removed from the disk.","subjectId":
// <job id>}; "Queue": pausedReason is null unless the engine paused the job
// itself; "Resuming clears it".
func TestPausedReasonAndWarningInJSON(t *testing.T) {
	env := newEnv(t, envOpts{})
	// A job the user paused: no reason, no warning.
	userPaused := env.addJob(t, "user-paused", mustNZB(t, "user-paused", 81), true).ID
	id := m5PausedByRemoval(t, env, "vanishing", 82)

	// GET /api/queue.
	jobs, _ := env.queue(t)
	var found int
	for _, j := range jobs {
		checkJobShape(t, "queue job", j)
		switch j["id"] {
		case id:
			found++
			if got := str(t, "queue job", j, "pausedReason"); got != m5FolderReason {
				t.Errorf("pausedReason = %q, want %q", got, m5FolderReason)
			}
			if got := j["state"]; got != "paused" {
				t.Errorf("state = %v, want paused", got)
			}
		case userPaused:
			found++
			assertNull(t, "user-paused job", j, "pausedReason")
		}
	}
	if found != 2 {
		t.Fatalf("queue = %v, want both jobs", jobs)
	}

	// GET /api/jobs/{id}.
	d := env.get(t, "/api/jobs/"+id).want(t, http.StatusOK).object(t)
	job, _ := checkDetailShape(t, d)
	if got := str(t, "job", job, "pausedReason"); got != m5FolderReason {
		t.Errorf("detail pausedReason = %q, want %q", got, m5FolderReason)
	}
	dUser := env.get(t, "/api/jobs/"+userPaused).want(t, http.StatusOK).object(t)
	jobUser, _ := checkDetailShape(t, dUser)
	assertNull(t, "user-paused detail job", jobUser, "pausedReason")

	// GET /api/status: one warning, for the engine-paused job only.
	warns := m5JobWarnings(t, env)
	if len(warns) != 1 {
		t.Fatalf("job-paused warnings = %v, want exactly one", warns)
	}
	w := warns[0]
	if got := str(t, "warning", w, "subjectId"); got != id {
		t.Errorf("subjectId = %q, want the job id %q", got, id)
	}
	if got, want := str(t, "warning", w, "message"), "vanishing was paused: its folder was removed from the disk."; got != want {
		t.Errorf("message = %q, want %q", got, want)
	}

	// PATCH /api/queue/{id} {"paused":false} clears both.
	res := env.send(t, http.MethodPatch, "/api/queue/"+id, `{"paused":false}`).want(t, http.StatusOK).object(t)
	checkJobShape(t, "patched job", res)
	assertNull(t, "patched job", res, "pausedReason")
	assertNull(t, "queue job after resume", env.queueJob(t, id), "pausedReason")
	if warns := m5JobWarnings(t, env); len(warns) != 0 {
		t.Errorf("job-paused warnings after the resume = %v, want none", warns)
	}
}

// docs/api.md "Status": the events carry both: job.updated has pausedReason,
// status has the warning with the job id as subjectId, and both are gone
// after the resume.
func TestPausedReasonAndWarningInEvents(t *testing.T) {
	env := newEnv(t, envOpts{})
	c := env.openSSE(t)
	id := m5PausedByRemoval(t, env, "vanishing", 83)

	ev := c.next(t, "job.updated with pausedReason", 10*time.Second, func(f sseFrame) bool {
		return f.Event == "job.updated" && f.object(t)["id"] == id && f.object(t)["pausedReason"] != nil
	}).object(t)
	checkEventJobShape(t, "job.updated data", ev)
	if got := str(t, "job.updated", ev, "pausedReason"); got != m5FolderReason {
		t.Errorf("pausedReason = %q, want %q", got, m5FolderReason)
	}
	c.next(t, "status with the job-paused warning", 10*time.Second, func(f sseFrame) bool {
		return f.Event == "status" && m5HasWarningFor(f.object(t), id)
	})

	env.send(t, http.MethodPatch, "/api/queue/"+id, `{"paused":false}`).want(t, http.StatusOK)
	c.next(t, "job.updated without pausedReason", 10*time.Second, func(f sseFrame) bool {
		return f.Event == "job.updated" && f.object(t)["id"] == id && f.object(t)["pausedReason"] == nil
	})
	c.next(t, "status without the warning", 10*time.Second, func(f sseFrame) bool {
		return f.Event == "status" && !m5HasWarningFor(f.object(t), id)
	})
	c.assertWellFormed(t)
}

func m5HasWarningFor(status map[string]any, id string) bool {
	ws, _ := status["warnings"].([]any)
	for _, w := range ws {
		wm, _ := w.(map[string]any)
		if wm["kind"] == "job-paused" && wm["subjectId"] == id {
			return true
		}
	}
	return false
}

// docs/api.md "Status": "`subjectId` is the server id for server warnings,
// the job id for `job-paused`, else null." Server warnings keep the server id.
func TestServerWarningKeepsServerIDAsSubject(t *testing.T) {
	env := newEnv(t, envOpts{})
	srv := nntptest.Start(t, nntptest.Config{Username: "user", Password: "right"})
	wrong := "wrong"
	s := env.storeServer(t, store.ServerInput{
		Name: "Rejecting", Host: srv.Host(), Port: srv.Port(), Username: "user", Password: &wrong,
		Connections: 2, Enabled: true,
	})
	f := newTestFile("queued.bin", 4096, 2048, 84)
	srv.AddPost(f.Post)
	env.addJob(t, "queued", buildNZB(t, "", f), false)

	deadline := time.Now().Add(waitTimeout)
	for {
		for _, w := range list(t, "status", env.status(t), "warnings") {
			wm, _ := w.(map[string]any)
			if wm["kind"] == "server-login-failed" {
				if got := str(t, "warning", wm, "subjectId"); got != s.ID {
					t.Errorf("subjectId = %q, want the server id %q", got, s.ID)
				}
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("no server-login-failed warning within %v", waitTimeout)
		}
		time.Sleep(pollEvery)
	}
}
