package api

import (
	"net/http"
	"strings"
	"testing"
)

var jobDetailKeys = []string{"job", "files", "servers", "stages", "log", "outputPath", "failureReason", "failureOutput", "retryStages"}

// jobFixtureFiles are a data file, a par2 index and one par2 recovery volume,
// as an NZB with par2 has them.
func jobFixtureFiles() (data, index, recovery testFile) {
	return newTestFile("movie.mkv", 20000, 5000, 11),
		newTestFile("movie.par2", 3000, 1500, 12),
		newTestFile("movie.vol000+01.par2", 3000, 1500, 13)
}

// checkDetailShape checks the keys of a JobDetail and returns its parts.
func checkDetailShape(t *testing.T, d map[string]any) (job map[string]any, files []map[string]any) {
	t.Helper()
	assertKeys(t, "JobDetail", d, jobDetailKeys...)
	job, ok := d["job"].(map[string]any)
	if !ok {
		t.Fatalf("job = %#v, want an object", d["job"])
	}
	checkJobShape(t, "detail.job", job)

	// dto.go: lists are arrays, never null.
	for _, k := range []string{"files", "servers", "stages", "log"} {
		if _, ok := d[k].([]any); !ok {
			t.Errorf("%s = %#v, want an array (empty array, not null)", k, d[k])
		}
	}
	for i, r := range list(t, "detail", d, "files") {
		f, ok := r.(map[string]any)
		if !ok {
			t.Fatalf("files[%d] = %#v, want an object", i, r)
		}
		assertKeys(t, "file", f, "name", "sizeBytes", "doneBytes", "kind", "heldBack")
		str(t, "file", f, "name")
		num(t, "file", f, "sizeBytes")
		num(t, "file", f, "doneBytes")
		boolean(t, "file", f, "heldBack")
		files = append(files, f)
	}
	for i, r := range list(t, "detail", d, "stages") {
		s, ok := r.(map[string]any)
		if !ok {
			t.Fatalf("stages[%d] = %#v, want an object", i, r)
		}
		assertKeys(t, "stage", s, "stage", "startedAt", "durationSeconds")
		str(t, "stage", s, "stage")
		assertTimestamp(t, "stage.startedAt", str(t, "stage", s, "startedAt"))
		if !isNull(s, "durationSeconds") {
			num(t, "stage", s, "durationSeconds")
		}
	}
	for i, r := range list(t, "detail", d, "log") {
		l, ok := r.(map[string]any)
		if !ok {
			t.Fatalf("log[%d] = %#v, want an object", i, r)
		}
		assertKeys(t, "log entry", l, "at", "stage", "level", "message")
		assertTimestamp(t, "log.at", str(t, "log entry", l, "at"))
	}
	return job, files
}

// docs/api.md "Queue": JobDetail of a queued job: files with kind and
// heldBack for par2 recovery volumes, null output and failure fields.
func TestGetJobQueued(t *testing.T) {
	env := newEnv(t, envOpts{})
	data, index, recovery := jobFixtureFiles()
	id := env.addJob(t, "Movie.2024", buildNZB(t, "", data, index, recovery), false).ID

	d := env.get(t, "/api/jobs/"+id).want(t, http.StatusOK).object(t)
	job, files := checkDetailShape(t, d)

	if got := str(t, "job", job, "id"); got != id {
		t.Errorf("job.id = %s, want %s", got, id)
	}
	if got := str(t, "job", job, "name"); got != "Movie.2024" {
		t.Errorf("job.name = %q", got)
	}
	if got := str(t, "job", job, "state"); got != "queued" {
		t.Errorf("job.state = %q, want queued", got)
	}

	want := []struct {
		name     string
		file     testFile
		kind     string
		heldBack bool
	}{
		{"movie.mkv", data, "data", false},
		{"movie.par2", index, "par2", false},
		// engine.newJobFiles: recovery volumes are held back when the job
		// has a par2 index.
		{"movie.vol000+01.par2", recovery, "par2-recovery", true},
	}
	if len(files) != len(want) {
		t.Fatalf("got %d files, want %d: %v", len(files), len(want), files)
	}
	for i, w := range want {
		f := files[i]
		if got := f["name"]; got != w.name {
			t.Errorf("files[%d].name = %v, want %s (NZB order)", i, got, w.name)
		}
		if got := f["kind"]; got != w.kind {
			t.Errorf("files[%d].kind = %v, want %s", i, got, w.kind)
		}
		if got := f["heldBack"]; got != w.heldBack {
			t.Errorf("files[%d].heldBack = %v, want %v", i, got, w.heldBack)
		}
		if got := int64(num(t, "file", f, "sizeBytes")); got != w.file.nzbBytes() {
			t.Errorf("files[%d].sizeBytes = %d, want %d", i, got, w.file.nzbBytes())
		}
		if got := f["doneBytes"]; got != float64(0) {
			t.Errorf("files[%d].doneBytes = %v, want 0", i, got)
		}
	}

	if got := list(t, "detail", d, "servers"); len(got) != 0 {
		t.Errorf("servers = %v, want none for a job that downloaded nothing", got)
	}
	// dto.go: empty strings encode as null.
	assertNull(t, "detail", d, "outputPath")
	assertNull(t, "detail", d, "failureReason")
	assertNull(t, "detail", d, "failureOutput")
}

// docs/api.md "History": GET /api/jobs/{id} returns the detail of finished
// jobs too. The job is downloaded from an nntptest server first.
func TestGetJobCompleted(t *testing.T) {
	env := newEnv(t, envOpts{})
	data, index, recovery := jobFixtureFiles()
	srv := env.fakeServer(t, "Primary", true, data, index, recovery)
	id := env.addJob(t, "Movie.2024", buildNZB(t, "", data, index, recovery), false).ID
	if got := env.waitTerminal(t, id); got.State != "completed" {
		t.Fatalf("job ended %q (%s), want completed", got.State, got.FailureReason)
	}

	d := env.get(t, "/api/jobs/"+id).want(t, http.StatusOK).object(t)
	job, files := checkDetailShape(t, d)
	if got := str(t, "job", job, "state"); got != "completed" {
		t.Errorf("job.state = %q, want completed", got)
	}

	if len(files) != 3 {
		t.Fatalf("got %d files, want 3", len(files))
	}
	kinds := []string{"data", "par2", "par2-recovery"}
	for i, f := range files {
		if f["kind"] != kinds[i] {
			t.Errorf("files[%d].kind = %v, want %s", i, f["kind"], kinds[i])
		}
	}
	// The held-back volume was never needed, so it is still held back and
	// has nothing downloaded.
	if f := files[2]; f["heldBack"] != true || f["doneBytes"] != float64(0) {
		t.Errorf("recovery volume = %v, want heldBack true and doneBytes 0", f)
	}

	servers := list(t, "detail", d, "servers")
	if len(servers) != 1 {
		t.Fatalf("servers = %v, want one entry for the one server that delivered", servers)
	}
	u, ok := servers[0].(map[string]any)
	if !ok {
		t.Fatalf("servers[0] = %#v, want an object", servers[0])
	}
	assertKeys(t, "server usage", u, "serverId", "serverName", "articles", "bytes")
	if got := str(t, "usage", u, "serverId"); got != srv.ID {
		t.Errorf("serverId = %q, want %q", got, srv.ID)
	}
	if got := str(t, "usage", u, "serverName"); got != "Primary" {
		t.Errorf("serverName = %q, want Primary", got)
	}
	// engine_e2e_test.go: one article fetched per segment of the files
	// that were downloaded (not the held-back volume).
	if got, want := int(num(t, "usage", u, "articles")), totalSegments(data, index); got != want {
		t.Errorf("articles = %d, want %d", got, want)
	}
	if got := num(t, "usage", u, "bytes"); got <= 0 {
		t.Errorf("bytes = %v, want > 0", got)
	}

	out := str(t, "detail", d, "outputPath")
	if out == "" {
		t.Error("outputPath is empty for a completed job")
	}
	assertNull(t, "detail", d, "failureReason")
	assertNull(t, "detail", d, "failureOutput")

	// The job has left the queue.
	env.wantQueueEmpty(t)
}

// A job that failed: failureReason is a plain-language string
// (engine.historyOf). The raw tool output stays null in M2: nothing ran.
func TestGetJobFailed(t *testing.T) {
	env := newEnv(t, envOpts{})
	f := newTestFile("lost.bin", 8000, 2000, 21)
	// The server holds none of the articles, and there is no par2 file.
	env.fakeServer(t, "Primary", false, f)
	id := env.addJob(t, "Lost.Release", buildNZB(t, "", f), false).ID
	if got := env.waitTerminal(t, id); got.State != "failed" {
		t.Fatalf("job ended %q, want failed", got.State)
	}

	d := env.get(t, "/api/jobs/"+id).want(t, http.StatusOK).object(t)
	job, _ := checkDetailShape(t, d)
	if got := str(t, "job", job, "state"); got != "failed" {
		t.Errorf("job.state = %q, want failed", got)
	}
	reason := str(t, "detail", d, "failureReason")
	if !strings.Contains(reason, "missing") {
		t.Errorf("failureReason = %q, want a plain explanation that mentions the missing articles", reason)
	}
	assertNull(t, "detail", d, "failureOutput")
}

// Conventions: 404 for an unknown id, with a JSON error.
func TestGetJobUnknown(t *testing.T) {
	env := newEnv(t, envOpts{})
	env.get(t, "/api/jobs/does-not-exist").wantError(t, http.StatusNotFound)
}
