package api

import (
	"net/http"
	"testing"
)

var statusKeys = []string{
	"speed", "paused", "speedLimit", "jobsActive", "queueLeftBytes", "etaSeconds", "currentStage",
	"downloadPath", "freeBytes", "warnings", "speedHistory",
}

// status returns GET /api/status after checking the keys of the object.
func (e *testEnv) status(t *testing.T) map[string]any {
	t.Helper()
	s := e.get(t, "/api/status").want(t, http.StatusOK).object(t)
	assertKeys(t, "status", s, statusKeys...)
	return s
}

// docs/api.md "Health and status": Status of an idle daemon without a news
// server.
func TestStatusIdleWithoutServer(t *testing.T) {
	env := newEnv(t, envOpts{})
	s := env.status(t)

	if got := num(t, "status", s, "speed"); got != 0 {
		t.Errorf("speed = %v, want 0", got)
	}
	if boolean(t, "status", s, "paused") {
		t.Error("paused = true, want false")
	}
	// dto.go: SpeedLimit is null when there is no limit.
	assertNull(t, "status", s, "speedLimit")
	if got := num(t, "status", s, "jobsActive"); got != 0 {
		t.Errorf("jobsActive = %v, want 0", got)
	}
	if got := num(t, "status", s, "queueLeftBytes"); got != 0 {
		t.Errorf("queueLeftBytes = %v, want 0", got)
	}
	assertNull(t, "status", s, "etaSeconds")
	// dto.go: CurrentStage is null when the queue is empty.
	assertNull(t, "status", s, "currentStage")
	if got := str(t, "status", s, "downloadPath"); got != env.paths.Incomplete {
		t.Errorf("downloadPath = %q, want the incomplete path %q", got, env.paths.Incomplete)
	}
	// dto.go: FreeBytes is null when unknown, otherwise a number.
	if !isNull(s, "freeBytes") {
		if got := num(t, "status", s, "freeBytes"); got < 0 {
			t.Errorf("freeBytes = %v, want null or >= 0", got)
		}
	}

	// engine.WarnNoServer: a running engine without an enabled server warns.
	warnings, ok := s["warnings"].([]any)
	if !ok {
		t.Fatalf("warnings = %#v, want an array", s["warnings"])
	}
	var found bool
	for i, w := range warnings {
		wm, ok := w.(map[string]any)
		if !ok {
			t.Fatalf("warnings[%d] = %#v, want an object", i, w)
		}
		assertKeys(t, "warning", wm, "kind", "message", "subjectId")
		if str(t, "warning", wm, "message") == "" {
			t.Errorf("warnings[%d] has an empty message", i)
		}
		if wm["kind"] == "no-server" {
			found = true
			assertNull(t, "no-server warning", wm, "subjectId")
		}
	}
	if !found {
		t.Errorf("warnings = %v, want one of kind no-server (no server is configured)", warnings)
	}

	// dto.go / engine.StatusView: the last 60 one-second samples. A fresh
	// engine has none yet; that must be an empty array, not null.
	history, ok := s["speedHistory"].([]any)
	if !ok {
		t.Fatalf("speedHistory = %#v, want an array", s["speedHistory"])
	}
	if len(history) > 60 {
		t.Errorf("speedHistory has %d samples, want at most 60", len(history))
	}
	for i, v := range history {
		if _, ok := v.(float64); !ok {
			t.Errorf("speedHistory[%d] = %#v, want a number", i, v)
		}
	}
}

// With a server configured and nothing wrong, warnings is an empty array and
// not null. Decision (spec silent): the UI iterates it without a null check.
func TestStatusWarningsIsEmptyArrayNotNull(t *testing.T) {
	env := newEnv(t, envOpts{})
	env.fakeServer(t, "Primary", false)

	s := env.status(t)
	warnings, ok := s["warnings"].([]any)
	if !ok {
		t.Fatalf("warnings = %#v, want an array (empty array, not null, when there are none)", s["warnings"])
	}
	for _, w := range warnings {
		// A nearly full test disk legitimately adds a disk-low warning.
		if wm, ok := w.(map[string]any); ok && wm["kind"] == "disk-low" {
			continue
		}
		t.Errorf("unexpected warning with a server configured: %v", w)
	}
}

// engine.StatusView: jobsActive, queueLeftBytes and currentStage of the top
// job.
func TestStatusWithQueuedJob(t *testing.T) {
	env := newEnv(t, envOpts{})
	data, f := smallNZB(t, "queued", 1)
	env.addJob(t, "queued", data, false)

	s := env.status(t)
	if got := num(t, "status", s, "jobsActive"); got != 1 {
		t.Errorf("jobsActive = %v, want 1", got)
	}
	if got := int64(num(t, "status", s, "queueLeftBytes")); got != f.nzbBytes() {
		t.Errorf("queueLeftBytes = %d, want %d (everything is left)", got, f.nzbBytes())
	}
	if got := str(t, "status", s, "currentStage"); got != "queued" {
		t.Errorf("currentStage = %q, want queued (the job at the top of the queue)", got)
	}
}

// PATCH /api/queue changes the paused flag that Status reports.
func TestStatusShowsGlobalPause(t *testing.T) {
	env := newEnv(t, envOpts{})
	env.send(t, http.MethodPatch, "/api/queue", `{"paused":true}`).wantNoContent(t)
	if !boolean(t, "status", env.status(t), "paused") {
		t.Error("status.paused = false after pausing the queue")
	}
	env.send(t, http.MethodPatch, "/api/queue", `{"paused":false}`).wantNoContent(t)
	if boolean(t, "status", env.status(t), "paused") {
		t.Error("status.paused = true after resuming the queue")
	}
}
