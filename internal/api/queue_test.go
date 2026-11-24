package api

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// docs/api.md "Queue": an empty queue is {"jobs": [], "paused": false}. An
// empty array and not null is a decision (the UI maps over it).
func TestGetQueueEmpty(t *testing.T) {
	env := newEnv(t, envOpts{})
	jobs, paused := env.queue(t)
	if len(jobs) != 0 || paused {
		t.Errorf("queue = %v paused %v, want no jobs and not paused", jobs, paused)
	}
}

// docs/api.md "Queue": jobs sorted by position, position 0..n-1, paused flag,
// Job fields.
func TestGetQueueJobs(t *testing.T) {
	files := []testFile{
		newTestFile("alpha.bin", 4096, 2048, 1),
		newTestFile("beta.bin", 9000, 3000, 2),
		newTestFile("gamma.bin", 6000, 2000, 3),
	}
	env := newEnv(t, envOpts{})
	var ids []string
	for i, f := range files {
		// The second job is added paused.
		v := env.addJob(t, strings.TrimSuffix(f.Name, ".bin"), buildNZB(t, "", f), i == 1)
		ids = append(ids, v.ID)
	}

	jobs, paused := env.queue(t)
	if paused {
		t.Error("queue.paused = true, want false")
	}
	if len(jobs) != len(files) {
		t.Fatalf("queue has %d jobs, want %d", len(jobs), len(files))
	}
	wantState := []string{"queued", "paused", "queued"}
	for i, j := range jobs {
		what := fmt.Sprintf("queue.jobs[%d]", i)
		checkJobShape(t, what, j)
		if got := str(t, what, j, "id"); got != ids[i] {
			t.Errorf("%s.id = %s, want %s (sorted by position)", what, got, ids[i])
		}
		if got := num(t, what, j, "position"); got != float64(i) {
			t.Errorf("%s.position = %v, want %d", what, got, i)
		}
		if got := str(t, what, j, "name"); got != strings.TrimSuffix(files[i].Name, ".bin") {
			t.Errorf("%s.name = %q", what, got)
		}
		if got := str(t, what, j, "state"); got != wantState[i] {
			t.Errorf("%s.state = %q, want %q", what, got, wantState[i])
		}
		if got := str(t, what, j, "category"); got != "Default" {
			t.Errorf("%s.category = %q, want Default", what, got)
		}
		if got := str(t, what, j, "source"); got != "upload" {
			t.Errorf("%s.source = %q, want upload", what, got)
		}
		if got := int64(num(t, what, j, "sizeBytes")); got != files[i].nzbBytes() {
			t.Errorf("%s.sizeBytes = %d, want %d (sum of the NZB segment bytes)", what, got, files[i].nzbBytes())
		}
		if got := int(num(t, what, j, "totalArticles")); got != files[i].segments() {
			t.Errorf("%s.totalArticles = %d, want %d", what, got, files[i].segments())
		}
		for _, k := range []string{"doneBytes", "speed", "missingArticles"} {
			if got := num(t, what, j, k); got != 0 {
				t.Errorf("%s.%s = %v, want 0", what, k, got)
			}
		}
		// dto.go: etaSeconds and stageProgress are null, not omitted.
		assertNull(t, what, j, "etaSeconds")
		assertNull(t, what, j, "stageProgress")
	}
}

// PATCH /api/queue sets the global pause flag that GET /api/queue returns.
func TestPatchQueuePausesAndResumes(t *testing.T) {
	env := newEnv(t, envOpts{})
	env.addJobs(t, 1)

	env.send(t, http.MethodPatch, "/api/queue", `{"paused":true}`).wantNoContent(t)
	if _, paused := env.queue(t); !paused {
		t.Error("queue.paused = false after PATCH {paused: true}")
	}
	// Pausing twice is not an error.
	env.send(t, http.MethodPatch, "/api/queue", map[string]any{"paused": true}).wantNoContent(t)

	env.send(t, http.MethodPatch, "/api/queue", `{"paused":false}`).wantNoContent(t)
	if _, paused := env.queue(t); paused {
		t.Error("queue.paused = true after PATCH {paused: false}")
	}
}

// handlers.go patchQueue: a missing paused field is 400; so is invalid JSON.
func TestPatchQueueRejectsInvalidBody(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{name: "empty object", body: `{}`},
		{name: "paused null", body: `{"paused":null}`},
		{name: "other field only", body: `{"position":1}`},
		{name: "paused is a string", body: `{"paused":"true"}`},
		{name: "bad JSON", body: `{"paused":`},
		{name: "empty body", body: ``},
	}
	env := newEnv(t, envOpts{})
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env.send(t, http.MethodPatch, "/api/queue", tt.body).wantError(t, http.StatusBadRequest)
			if _, paused := env.queue(t); paused {
				t.Error("a rejected request changed the pause flag")
			}
		})
	}
}

// handlers.go patchJob: paused true then false; the Job is returned.
func TestPatchJobPauseAndResume(t *testing.T) {
	env := newEnv(t, envOpts{})
	id := env.addJobs(t, 1)[0]
	path := "/api/queue/" + id

	job := env.send(t, http.MethodPatch, path, `{"paused":true}`).want(t, http.StatusOK).object(t)
	checkJobShape(t, "paused job", job)
	if got := str(t, "paused job", job, "state"); got != "paused" {
		t.Errorf("state after pausing = %q, want paused", got)
	}
	if got := env.queueJob(t, id)["state"]; got != "paused" {
		t.Errorf("queue shows state %v after pausing, want paused", got)
	}
	if got := env.storedJob(t, id).State; got != "paused" {
		t.Errorf("stored state = %q, want paused (state changes are saved)", got)
	}

	// Pausing a paused job is a no-op (engine.PauseJob).
	job = env.send(t, http.MethodPatch, path, `{"paused":true}`).want(t, http.StatusOK).object(t)
	if got := str(t, "paused job", job, "state"); got != "paused" {
		t.Errorf("state after pausing twice = %q, want paused", got)
	}

	job = env.send(t, http.MethodPatch, path, `{"paused":false}`).want(t, http.StatusOK).object(t)
	checkJobShape(t, "resumed job", job)
	// No news server is configured, so nothing is handed out: queued.
	if got := str(t, "resumed job", job, "state"); got != "queued" && got != "downloading" {
		t.Errorf("state after resuming = %q, want queued or downloading", got)
	}

	// Resuming a job that is not paused is a no-op (engine.ResumeJob).
	env.send(t, http.MethodPatch, path, `{"paused":false}`).want(t, http.StatusOK)
}

// handlers.go patchJob: position moves the job and renumbers the others
// (docs/api.md "Queue": position 0 is next).
func TestPatchJobPosition(t *testing.T) {
	tests := []struct {
		name     string
		job      int // index into the original order a, b, c
		position int
		want     []int // original indexes in the new order
	}{
		{name: "last to front", job: 2, position: 0, want: []int{2, 0, 1}},
		{name: "first to end", job: 0, position: 2, want: []int{1, 2, 0}},
		{name: "first to middle", job: 0, position: 1, want: []int{1, 0, 2}},
		{name: "middle to front", job: 1, position: 0, want: []int{1, 0, 2}},
		{name: "same position", job: 1, position: 1, want: []int{0, 1, 2}},
		// engine.MoveJob: the position is clamped. Decision: the API
		// passes it on and does not reject a position past the end.
		{name: "past the end is clamped", job: 0, position: 99, want: []int{1, 2, 0}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newEnv(t, envOpts{})
			ids := env.addJobs(t, 3)

			job := env.send(t, http.MethodPatch, "/api/queue/"+ids[tt.job], map[string]any{"position": tt.position}).
				want(t, http.StatusOK).object(t)
			checkJobShape(t, "moved job", job)
			wantPos := slices.Index(tt.want, tt.job)
			if got := num(t, "moved job", job, "position"); got != float64(wantPos) {
				t.Errorf("returned position = %v, want %d", got, wantPos)
			}

			wantIDs := make([]string, len(tt.want))
			for i, orig := range tt.want {
				wantIDs[i] = ids[orig]
			}
			jobs, _ := env.queue(t)
			for i, j := range jobs {
				if got := str(t, "queue job", j, "id"); got != wantIDs[i] {
					t.Errorf("queue[%d] = %s, want %s", i, got, wantIDs[i])
				}
				if got := num(t, "queue job", j, "position"); got != float64(i) {
					t.Errorf("queue[%d].position = %v, want %d (renumbered 0..n-1)", i, got, i)
				}
			}
		})
	}
}

// handlers.go patchJob: category by name; an unknown one is 400 with a
// message that names it.
func TestPatchJobCategory(t *testing.T) {
	env := newEnv(t, envOpts{})
	id := env.addJobs(t, 1)[0]
	path := "/api/queue/" + id

	job := env.send(t, http.MethodPatch, path, `{"category":"Movies"}`).want(t, http.StatusOK).object(t)
	checkJobShape(t, "job", job)
	if got := str(t, "job", job, "category"); got != "Movies" {
		t.Errorf("returned category = %q, want Movies", got)
	}
	if got := env.queueJob(t, id)["category"]; got != "Movies" {
		t.Errorf("queue shows category %v, want Movies", got)
	}
	if got := env.storedJob(t, id).Category; got != "Movies" {
		t.Errorf("stored category = %q, want Movies", got)
	}

	msg := env.send(t, http.MethodPatch, path, `{"category":"No Such Category"}`).wantError(t, http.StatusBadRequest)
	if !strings.Contains(msg, "No Such Category") {
		t.Errorf("message %q does not name the unknown category", msg)
	}
	if got := env.queueJob(t, id)["category"]; got != "Movies" {
		t.Errorf("category = %v after a rejected change, want Movies (unchanged)", got)
	}
}

// handlers.go patchJob applies paused, category and position from one body
// and returns the job as it is afterwards.
func TestPatchJobAppliesAllFields(t *testing.T) {
	env := newEnv(t, envOpts{})
	ids := env.addJobs(t, 3)

	body := `{"paused":true,"category":"TV","position":2}`
	job := env.send(t, http.MethodPatch, "/api/queue/"+ids[0], body).want(t, http.StatusOK).object(t)
	checkJobShape(t, "job", job)
	if got := str(t, "job", job, "state"); got != "paused" {
		t.Errorf("state = %q, want paused", got)
	}
	if got := str(t, "job", job, "category"); got != "TV" {
		t.Errorf("category = %q, want TV", got)
	}
	if got := num(t, "job", job, "position"); got != 2 {
		t.Errorf("position = %v, want 2", got)
	}
	if got := env.queueIDs(t); !slices.Equal(got, []string{ids[1], ids[2], ids[0]}) {
		t.Errorf("queue order = %v, want %v", got, []string{ids[1], ids[2], ids[0]})
	}
}

// handlers.go patchJob: an empty body is 400. Invalid values are 400
// (Conventions).
func TestPatchJobRejectsInvalidBody(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{name: "empty object", body: `{}`},
		{name: "all fields null", body: `{"paused":null,"position":null,"category":null}`},
		{name: "empty body", body: ``},
		{name: "bad JSON", body: `{"paused":`},
		{name: "paused is a string", body: `{"paused":"yes"}`},
		{name: "position is a string", body: `{"position":"first"}`},
		{name: "position is fractional", body: `{"position":0.5}`},
		{name: "category is a number", body: `{"category":7}`},
	}
	env := newEnv(t, envOpts{})
	id := env.addJobs(t, 1)[0]
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env.send(t, http.MethodPatch, "/api/queue/"+id, tt.body).wantError(t, http.StatusBadRequest)
		})
	}
	if got := env.queueJob(t, id)["state"]; got != "queued" {
		t.Errorf("state = %v after rejected requests, want queued (unchanged)", got)
	}
}

// Conventions: 404 for an unknown id, for every kind of change.
func TestPatchAndDeleteUnknownJobIs404(t *testing.T) {
	tests := []struct {
		name   string
		method string
		body   any
	}{
		{name: "pause", method: http.MethodPatch, body: `{"paused":true}`},
		{name: "resume", method: http.MethodPatch, body: `{"paused":false}`},
		{name: "position", method: http.MethodPatch, body: `{"position":0}`},
		{name: "category", method: http.MethodPatch, body: `{"category":"Default"}`},
		{name: "delete", method: http.MethodDelete, body: nil},
	}
	env := newEnv(t, envOpts{})
	env.addJobs(t, 1)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env.send(t, tt.method, "/api/queue/no-such-job", tt.body).wantError(t, http.StatusNotFound)
		})
	}
	env.get(t, "/api/jobs/no-such-job").wantError(t, http.StatusNotFound)
}

// handlers.go: engine.ErrInvalidState is 409. Pausing a job that has left
// the queue is the case the contract names. Moving, re-categorising and
// deleting a finished job also return ErrInvalidState in the engine
// (queuedJob); testing them is a decision.
func TestChangingFinishedJobIs409(t *testing.T) {
	tests := []struct {
		name   string
		method string
		target string
		body   any
	}{
		{name: "pause", method: http.MethodPatch, target: "/api/queue/%s", body: `{"paused":true}`},
		{name: "resume", method: http.MethodPatch, target: "/api/queue/%s", body: `{"paused":false}`},
		{name: "move", method: http.MethodPatch, target: "/api/queue/%s", body: `{"position":0}`},
		{name: "category", method: http.MethodPatch, target: "/api/queue/%s", body: `{"category":"Movies"}`},
		{name: "delete", method: http.MethodDelete, target: "/api/queue/%s", body: nil},
	}
	env := newEnv(t, envOpts{})
	f := newTestFile("done.bin", 4096, 2048, 5)
	env.fakeServer(t, "Primary", true, f)
	id := env.addJob(t, "done", buildNZB(t, "", f), false).ID
	if got := env.waitTerminal(t, id).State; got != "completed" {
		t.Fatalf("fixture job ended %q, want completed", got)
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env.send(t, tt.method, fmt.Sprintf(tt.target, id), tt.body).wantError(t, http.StatusConflict)
		})
	}
	// The finished job is still there.
	env.get(t, "/api/jobs/"+id).want(t, http.StatusOK)
}

// handlers.go deleteJob: deleteFiles=true|false, default false, any other
// value 400. Engine.DeleteJob removes the job dir only for true.
func TestDeleteJob(t *testing.T) {
	tests := []struct {
		name         string
		query        string
		wantDirKept  bool
		wantStatus   int
		wantJobAfter bool // still in the queue afterwards
	}{
		{name: "default keeps the files", query: "", wantDirKept: true, wantStatus: http.StatusNoContent},
		{name: "false keeps the files", query: "?deleteFiles=false", wantDirKept: true, wantStatus: http.StatusNoContent},
		{name: "true removes the files", query: "?deleteFiles=true", wantDirKept: false, wantStatus: http.StatusNoContent},
		{name: "maybe is invalid", query: "?deleteFiles=maybe", wantDirKept: true, wantStatus: http.StatusBadRequest, wantJobAfter: true},
		{name: "yes is invalid", query: "?deleteFiles=yes", wantDirKept: true, wantStatus: http.StatusBadRequest, wantJobAfter: true},
		{name: "2 is invalid", query: "?deleteFiles=2", wantDirKept: true, wantStatus: http.StatusBadRequest, wantJobAfter: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newEnv(t, envOpts{})
			ids := env.addJobs(t, 3)
			victim := ids[1]
			dir := env.jobDir(t, victim)
			if err := os.MkdirAll(dir, 0o750); err != nil {
				t.Fatalf("create job dir: %v", err)
			}
			marker := filepath.Join(dir, "partial.bin")
			if err := os.WriteFile(marker, []byte("partial"), 0o600); err != nil {
				t.Fatalf("write file: %v", err)
			}

			res := env.send(t, http.MethodDelete, "/api/queue/"+victim+tt.query, nil)
			if tt.wantStatus == http.StatusNoContent {
				res.wantNoContent(t)
			} else {
				msg := res.wantError(t, tt.wantStatus)
				if !strings.Contains(msg, "deleteFiles") {
					t.Logf("message %q does not name the parameter (not required)", msg)
				}
			}

			_, statErr := os.Stat(marker)
			if kept := statErr == nil; kept != tt.wantDirKept {
				t.Errorf("job file kept = %v, want %v (stat error %v)", kept, tt.wantDirKept, statErr)
			}

			got := env.queueIDs(t)
			if tt.wantJobAfter {
				if !slices.Equal(got, ids) {
					t.Errorf("queue = %v after a rejected delete, want %v", got, ids)
				}
				return
			}
			// docs/api.md "Queue": the others close the gap (0..n-1).
			if want := []string{ids[0], ids[2]}; !slices.Equal(got, want) {
				t.Errorf("queue = %v, want %v", got, want)
			}
			jobs, _ := env.queue(t)
			for i, j := range jobs {
				if got := num(t, "queue job", j, "position"); got != float64(i) {
					t.Errorf("queue[%d].position = %v, want %d", i, got, i)
				}
			}
			// engine.DeleteJob deletes the job from the store.
			env.get(t, "/api/jobs/"+victim).wantError(t, http.StatusNotFound)
		})
	}
}
