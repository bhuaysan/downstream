package api

import (
	"net/http"
	"testing"
)

const msgStartingOrStopping = "Downstream is starting or stopping. Try again in a moment."

// handlers.go "Error mapping": engine.ErrNotRunning is 503 with a fixed
// message. These commands need the running engine (engine.ErrNotRunning doc).
func TestEngineNotRunningIs503(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	// AddNZB works before Run, so the job exists for the commands below.
	id := env.addJobs(t, 1)[0]

	tests := []struct {
		name   string
		method string
		target string
		body   any
	}{
		{name: "pause the queue", method: http.MethodPatch, target: "/api/queue", body: `{"paused":true}`},
		{name: "resume the queue", method: http.MethodPatch, target: "/api/queue", body: `{"paused":false}`},
		{name: "pause a job", method: http.MethodPatch, target: "/api/queue/" + id, body: `{"paused":true}`},
		{name: "move a job", method: http.MethodPatch, target: "/api/queue/" + id, body: `{"position":0}`},
		{name: "change the category", method: http.MethodPatch, target: "/api/queue/" + id, body: `{"category":"Movies"}`},
		{name: "delete a job", method: http.MethodDelete, target: "/api/queue/" + id, body: nil},
		{name: "save the download settings", method: http.MethodPut, target: "/api/settings/downloads", body: `{"speedLimit":1000,"cleanupAfterSuccess":true}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			msg := env.send(t, tt.method, tt.target, tt.body).wantError(t, http.StatusServiceUnavailable)
			if msg != msgStartingOrStopping {
				t.Errorf("message = %q, want %q", msg, msgStartingOrStopping)
			}
		})
	}

	// Nothing changed.
	if got := env.queueJob(t, id)["state"]; got != "queued" {
		t.Errorf("job state = %v, want queued (unchanged)", got)
	}
	if limit, err := env.st.SpeedLimit(t.Context()); err != nil || limit != 0 {
		t.Errorf("stored speed limit = %d (%v), want 0: a refused command must not store anything", limit, err)
	}
}

// engine.go: AddNZB, Queue, Job and Status work without a running engine, and
// ReloadServers' ErrNotRunning is ignored by the server routes.
func TestReadRoutesWorkWithoutRunningEngine(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})

	data, _ := smallNZB(t, "early", 61)
	items := addItems(t, env.postUpload(t, nil, []upload{{Name: "Early.nzb", Data: data}}))
	id := wantAdded(t, "items[0]", items[0])

	if jobs, _ := env.queue(t); len(jobs) != 1 || jobs[0]["id"] != id {
		t.Errorf("queue = %v, want the uploaded job", jobs)
	}
	env.get(t, "/api/jobs/"+id).want(t, http.StatusOK)
	env.status(t)
	env.createServer(t, validServer(nil))
}

// "starting or stopping": after Run returned, the commands answer 503 too.
func TestEngineStoppedIs503(t *testing.T) {
	env := newEnv(t, envOpts{})
	env.send(t, http.MethodPatch, "/api/queue", `{"paused":true}`).wantNoContent(t)

	env.halt(t)
	msg := env.send(t, http.MethodPatch, "/api/queue", `{"paused":false}`).wantError(t, http.StatusServiceUnavailable)
	if msg != msgStartingOrStopping {
		t.Errorf("message = %q, want %q", msg, msgStartingOrStopping)
	}
}
