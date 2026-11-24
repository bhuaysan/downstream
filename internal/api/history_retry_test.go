package api

// Tests for POST /api/history/{id}/retry (docs/api.md, "History";
// docs/postproc.md, "Retry"). A failed job gets into the history the way it
// does in the daemon: the engine downloads it from a fake NNTP server and a
// fake post-processor fails it in a chosen stage. The retry then goes through
// the real engine, and the fake is called again for the second run.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"downstream/internal/postproc"
	"downstream/internal/store"
)

// ---------------------------------------------------------------------------
// Fake post-processor.

// postCall is one call of fakePost.Process.
type postCall struct {
	ID    string
	Name  string
	Start store.JobState
}

// fakePost is an engine.PostProcessor. The first call for a job whose name is
// in failAt fails in that stage; every other call completes the job. It calls
// r.Stage for every stage it walks, from Job.Start to the end.
type fakePost struct {
	// failAt maps a job name to the stage its first call fails in.
	failAt map[string]store.JobState
	// holdFrom, when above 0, makes the calls from the holdFrom-th (per
	// job, counting from 1) wait for release after they entered their
	// first stage, so a test can look at the job in post-processing.
	holdFrom int

	release     chan struct{}
	releaseOnce sync.Once

	mu    sync.Mutex
	calls []postCall
	count map[string]int
}

// postStages are the stages Process walks, in order.
var postStages = []store.JobState{
	store.StateVerifying, store.StateRepairing, store.StateExtracting, store.StateCleaning,
}

func newFakePost(failAt map[string]store.JobState, holdFrom int) *fakePost {
	return &fakePost{
		failAt:   failAt,
		holdFrom: holdFrom,
		release:  make(chan struct{}),
		count:    map[string]int{},
	}
}

// open lets the held calls go on. It is safe to call twice.
func (f *fakePost) open() {
	f.releaseOnce.Do(func() { close(f.release) })
}

func (f *fakePost) Process(ctx context.Context, j postproc.Job, r postproc.Reporter) postproc.Outcome {
	f.mu.Lock()
	f.count[j.ID]++
	n := f.count[j.ID]
	f.calls = append(f.calls, postCall{ID: j.ID, Name: j.Name, Start: j.Start})
	f.mu.Unlock()

	out := postproc.Outcome{
		Status:     store.StateCompleted,
		OutputPath: filepath.Join(j.CompletedDir, j.Name),
	}
	last := len(postStages) - 1
	if stage, ok := f.failAt[j.Name]; ok && n == 1 {
		out = postproc.Outcome{
			Status:        store.StateFailed,
			FailedStage:   stage,
			FailureReason: fmt.Sprintf("Fake failure in %s.", stage),
			FailureOutput: "tool output of " + string(stage),
		}
		last = slices.Index(postStages, stage)
	}
	first := slices.Index(postStages, j.Start)
	if first < 0 {
		first = 0
	}
	for i := first; i <= last; i++ {
		if err := r.Stage(ctx, j.ID, postStages[i]); err != nil {
			return postproc.Outcome{}
		}
		if i == first && f.holdFrom > 0 && n >= f.holdFrom {
			select {
			case <-f.release:
			case <-ctx.Done():
				return postproc.Outcome{}
			}
		}
	}
	return out
}

func (f *fakePost) callsOf(id string) []postCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []postCall
	for _, c := range f.calls {
		if c.ID == id {
			out = append(out, c)
		}
	}
	return out
}

func (f *fakePost) totalCalls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

// waitCalls waits until the processor was called n times for the job.
func (f *fakePost) waitCalls(t *testing.T, id string, n int) []postCall {
	t.Helper()
	deadline := time.Now().Add(waitTimeout)
	for {
		if c := f.callsOf(id); len(c) >= n {
			return c
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for post-processing call %d of job %s; have %v", n, id, f.callsOf(id))
		}
		time.Sleep(pollEvery)
	}
}

// ---------------------------------------------------------------------------
// Harness.

// retryHarness is a running daemon with a fake post-processor and a fake
// NNTP server that holds the files of the jobs it can fail.
type retryHarness struct {
	env  *testEnv
	post *fakePost
	nzbs map[string][]byte
}

// newRetryHarness starts the daemon. names are the jobs that failedJob can
// make; a job called name downloads from the one fake server.
func newRetryHarness(t *testing.T, post *fakePost, names ...string) *retryHarness {
	t.Helper()
	t.Cleanup(post.open)
	env := newEnv(t, envOpts{postProc: post})
	h := &retryHarness{env: env, post: post, nzbs: map[string][]byte{}}
	var files []testFile
	for i, name := range names {
		f := newTestFile(name+".bin", 4096, 2048, uint64(100+i))
		files = append(files, f)
		h.nzbs[name] = buildNZB(t, "", f)
	}
	env.fakeServer(t, "news", true, files...)
	return h
}

// finish adds the job, waits until the engine has finished it and the history
// lists it, and returns its id. want is the state the job must end in.
func (h *retryHarness) finish(t *testing.T, name string, want store.JobState) string {
	t.Helper()
	id := h.env.addJob(t, name, h.nzbs[name], false).ID
	j := h.env.waitTerminal(t, id)
	if j.State != want {
		t.Fatalf("job %s ended %q, want %q: the engine did not run Deps.PostProc as docs/postproc.md describes", name, j.State, want)
	}
	h.env.waitInHistory(t, id)
	return id
}

// failedJob finishes the job as failed in the stage named by the fake's
// failAt and checks the history item.
func (h *retryHarness) failedJob(t *testing.T, name string) string {
	t.Helper()
	id := h.finish(t, name, store.StateFailed)
	it := h.env.historyItem(t, id)
	if it == nil {
		t.Fatalf("job %s is not in the history", name)
	}
	if got, want := it["status"], "failed"; got != want {
		t.Fatalf("history status = %v, want %v", got, want)
	}
	if want := string(h.post.failAt[name]); it["failedStage"] != want {
		t.Fatalf("history failedStage = %v, want %q", it["failedStage"], want)
	}
	return id
}

// waitInHistory waits until GET /api/history lists the job.
func (e *testEnv) waitInHistory(t *testing.T, id string) {
	t.Helper()
	deadline := time.Now().Add(waitTimeout)
	for e.historyItem(t, id) == nil {
		if time.Now().After(deadline) {
			t.Fatalf("job %s is not in the history after %v", id, waitTimeout)
		}
		time.Sleep(pollEvery)
	}
}

// historyItem returns the item of GET /api/history with the id, or nil.
func (e *testEnv) historyItem(t *testing.T, id string) map[string]any {
	t.Helper()
	for _, it := range e.history(t, "limit=200").Items {
		if it["id"] == id {
			return it
		}
	}
	return nil
}

// historySnapshot is the whole history as JSON, to compare before and after
// a refused request.
func (e *testEnv) historySnapshot(t *testing.T) string {
	t.Helper()
	raw, err := json.Marshal(e.history(t, "limit=200"))
	if err != nil {
		t.Fatalf("marshal history: %v", err)
	}
	return string(raw)
}

func (e *testEnv) retry(t *testing.T, id string, body any) response {
	t.Helper()
	return e.send(t, http.MethodPost, "/api/history/"+id+"/retry", body)
}

// wantRetried checks a 200 retry response: a Job with the same id and name
// in the given state.
func wantRetried(t *testing.T, res response, id, name, state string) map[string]any {
	t.Helper()
	job := res.want(t, http.StatusOK).object(t)
	checkJobShape(t, "retried job", job)
	if got := job["id"]; got != id {
		t.Errorf("retried job id = %v, want %s (a retry keeps the id)", got, id)
	}
	if got := job["name"]; got != name {
		t.Errorf("retried job name = %v, want %s", got, name)
	}
	if got := job["state"]; got != state {
		t.Errorf("retried job state = %v, want %s", got, state)
	}
	return job
}

// finishRetried waits for the second run to complete the job and checks the
// history and the queue.
func (h *retryHarness) finishRetried(t *testing.T, id string, wantStart store.JobState) {
	t.Helper()
	calls := h.post.waitCalls(t, id, 2)
	if len(calls) != 2 {
		t.Errorf("post-processing was called %d times for the job, want 2", len(calls))
	}
	if got := calls[1].Start; got != wantStart {
		t.Errorf("second run starts at %q, want %q", got, wantStart)
	}
	j := h.env.waitJob(t, id, "the retried job to complete", func(j store.Job) bool {
		return j.State == store.StateCompleted
	})
	if j.State != store.StateCompleted {
		t.Fatalf("state = %q", j.State)
	}
	h.env.waitInHistory(t, id)
	if it := h.env.historyItem(t, id); it == nil || it["status"] != "completed" {
		t.Errorf("history item after the second run = %v, want status completed", it)
	}
	if slices.Contains(h.env.queueIDs(t), id) {
		t.Errorf("the completed job is still in the queue")
	}
}

// ---------------------------------------------------------------------------
// Success.

// docs/api.md "History": "Retry puts the job back at the end of the queue
// under the same id and removes the history item"; "repair starts at
// verifying". docs/postproc.md "Retry": the job is processed again, from
// verifying.
func TestRetryRepairRequeuesAtTheEnd(t *testing.T) {
	post := newFakePost(map[string]store.JobState{"Repairable": store.StateRepairing}, 2)
	h := newRetryHarness(t, post, "Repairable")
	env := h.env
	id := h.failedJob(t, "Repairable")

	// Two jobs wait in the queue; the retried one must come after them.
	first := env.addJob(t, "Waiting-1", mustNZB(t, "Waiting-1", 31), true).ID
	second := env.addJob(t, "Waiting-2", mustNZB(t, "Waiting-2", 32), true).ID
	if got := env.queueIDs(t); !slices.Equal(got, []string{first, second}) {
		t.Fatalf("queue before the retry = %v, want [%s %s]", got, first, second)
	}

	res := env.retry(t, id, map[string]string{"stage": "repair"})
	job := wantRetried(t, res, id, "Repairable", "verifying")
	if got := num(t, "retried job", job, "position"); got != 2 {
		t.Errorf("retried job position = %v, want 2 (the last)", got)
	}

	// The history item is gone.
	if it := env.historyItem(t, id); it != nil {
		t.Errorf("the history still lists the retried job: %v", it)
	}
	if n := env.history(t, "").FailedCount; n != 0 {
		t.Errorf("failedCount = %d, want 0", n)
	}
	// The queue lists it, last.
	if got := env.queueIDs(t); !slices.Equal(got, []string{first, second, id}) {
		t.Errorf("queue after the retry = %v, want [%s %s %s]", got, first, second, id)
	}
	post.waitCalls(t, id, 2)
	if got := env.queueJob(t, id)["state"]; got != "verifying" {
		t.Errorf("queue state of the retried job = %v, want verifying", got)
	}
	detail := env.get(t, "/api/jobs/"+id).want(t, http.StatusOK).object(t)
	if got := detail["job"].(map[string]any)["state"]; got != "verifying" {
		t.Errorf("job detail state = %v, want verifying", got)
	}

	// The second run, scripted to succeed, completes it.
	post.open()
	h.finishRetried(t, id, store.StateVerifying)
	if got := env.queueIDs(t); !slices.Equal(got, []string{first, second}) {
		t.Errorf("queue after completion = %v, want [%s %s]", got, first, second)
	}
	for pos, other := range []string{first, second} {
		if got := num(t, "queue job", env.queueJob(t, other), "position"); got != float64(pos) {
			t.Errorf("position of %s = %v, want %d (the queue closes the gap)", other, got, pos)
		}
	}
}

// docs/postproc.md "Retry": "extract: state extracting".
func TestRetryExtract(t *testing.T) {
	post := newFakePost(map[string]store.JobState{"Packed": store.StateExtracting}, 0)
	h := newRetryHarness(t, post, "Packed")
	id := h.failedJob(t, "Packed")

	res := h.env.retry(t, id, map[string]string{"stage": "extract"})
	wantRetried(t, res, id, "Packed", "extracting")
	h.finishRetried(t, id, store.StateExtracting)
}

// docs/api.md "History": the stage is optional, "download starts at queued".
// docs/postproc.md "Retry": an empty body means download; the download
// resumes and post-processing starts again at verifying. The queue is paused
// so the job stays "queued" while the test looks at it.
func TestRetryDownloadIsTheDefault(t *testing.T) {
	tests := []struct {
		name   string
		body   any
		failed store.JobState
	}{
		{name: "stage download", body: map[string]string{"stage": "download"}, failed: store.StateVerifying},
		// docs/api.md: "Body {"stage"?: ...}": no body at all.
		{name: "no body", body: nil, failed: store.StateRepairing},
		{name: "empty body", body: "", failed: store.StateExtracting},
		{name: "empty object", body: `{}`, failed: store.StateCleaning},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// The second run waits in its first stage, so the job stays in
			// the queue. (The global pause does not stop post-processing,
			// docs/postproc.md "Pause", and nothing is left to download
			// here, so pausing the queue would not hold the job.)
			post := newFakePost(map[string]store.JobState{"Redo": tt.failed}, 2)
			h := newRetryHarness(t, post, "Redo")
			env := h.env
			id := h.failedJob(t, "Redo")

			res := env.retry(t, id, tt.body)
			wantRetried(t, res, id, "Redo", "queued")
			if it := env.historyItem(t, id); it != nil {
				t.Errorf("the history still lists the retried job: %v", it)
			}
			if got := env.queueJob(t, id)["state"]; got != "queued" && got != "verifying" {
				t.Errorf("queue state = %v, want queued or verifying", got)
			}

			post.open()
			h.finishRetried(t, id, store.StateVerifying)
		})
	}
}

// docs/postproc.md "Retry": "repair needs failedStage in {verifying,
// repairing, extracting, cleaning}, extract needs {extracting, cleaning}".
func TestRetryAllowedStages(t *testing.T) {
	tests := []struct {
		failed    store.JobState
		stage     string
		wantState string
		wantStart store.JobState
	}{
		{store.StateVerifying, "repair", "verifying", store.StateVerifying},
		{store.StateRepairing, "repair", "verifying", store.StateVerifying},
		{store.StateExtracting, "repair", "verifying", store.StateVerifying},
		{store.StateCleaning, "repair", "verifying", store.StateVerifying},
		{store.StateExtracting, "extract", "extracting", store.StateExtracting},
		{store.StateCleaning, "extract", "extracting", store.StateExtracting},
	}
	failAt := map[string]store.JobState{}
	var names []string
	for _, tt := range tests {
		name := fmt.Sprintf("%s-after-%s", tt.stage, tt.failed)
		failAt[name] = tt.failed
		names = append(names, name)
	}
	h := newRetryHarness(t, newFakePost(failAt, 0), names...)
	for i, tt := range tests {
		t.Run(names[i], func(t *testing.T) {
			id := h.failedJob(t, names[i])
			res := h.env.retry(t, id, map[string]string{"stage": tt.stage})
			wantRetried(t, res, id, names[i], tt.wantState)
			h.finishRetried(t, id, tt.wantStart)
		})
	}
}

// ---------------------------------------------------------------------------
// Refusals.

// mustNZB is a one-file NZB with a unique content for a job that never
// downloads (it is paused or only needs to exist).
func mustNZB(t *testing.T, name string, seed uint64) []byte {
	t.Helper()
	data, _ := smallNZB(t, name, seed)
	return data
}

// docs/api.md "Conventions" and "History": 400 for a body that is not valid
// JSON for the route or names an unknown stage, 404 for an unknown job, 409
// when the job is not failed or the stage is later than where it failed.
// Nothing changes in any of these cases.
func TestRetryRefused(t *testing.T) {
	post := newFakePost(map[string]store.JobState{
		"Failed-verifying": store.StateVerifying,
		"Failed-repairing": store.StateRepairing,
	}, 0)
	h := newRetryHarness(t, post, "Failed-verifying", "Failed-repairing", "Done")
	env := h.env
	verifying := h.failedJob(t, "Failed-verifying")
	repairing := h.failedJob(t, "Failed-repairing")
	done := h.finish(t, "Done", store.StateCompleted)
	queued := env.addJob(t, "Still-queued", mustNZB(t, "Still-queued", 41), true).ID

	tests := []struct {
		name   string
		id     string
		body   any
		status int
	}{
		// 400.
		{name: "unknown stage", id: repairing, body: `{"stage":"bogus"}`, status: http.StatusBadRequest},
		{name: "stage of the wrong type", id: repairing, body: `{"stage":5}`, status: http.StatusBadRequest},
		{name: "malformed JSON", id: repairing, body: `{"stage":`, status: http.StatusBadRequest},
		{name: "not JSON at all", id: repairing, body: `repair`, status: http.StatusBadRequest},
		{name: "JSON array", id: repairing, body: `[]`, status: http.StatusBadRequest},
		// 404.
		{name: "unknown id", id: "does-not-exist", body: map[string]string{"stage": "download"}, status: http.StatusNotFound},
		{name: "unknown id without body", id: "does-not-exist", body: nil, status: http.StatusNotFound},
		// 409: the job is not failed.
		{name: "completed job", id: done, body: nil, status: http.StatusConflict},
		{name: "completed job, repair", id: done, body: map[string]string{"stage": "repair"}, status: http.StatusConflict},
		{name: "completed job, extract", id: done, body: map[string]string{"stage": "extract"}, status: http.StatusConflict},
		{name: "job still in the queue", id: queued, body: nil, status: http.StatusConflict},
		{name: "job still in the queue, repair", id: queued, body: map[string]string{"stage": "repair"}, status: http.StatusConflict},
		// 409: the stage is later than the one the job failed in
		// (docs/postproc.md "Retry").
		{name: "extract after verifying failed", id: verifying, body: map[string]string{"stage": "extract"}, status: http.StatusConflict},
		{name: "extract after repairing failed", id: repairing, body: map[string]string{"stage": "extract"}, status: http.StatusConflict},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			historyBefore := env.historySnapshot(t)
			queueBefore := env.queueIDs(t)
			callsBefore := post.totalCalls()

			env.retry(t, tt.id, tt.body).wantError(t, tt.status)

			if got := env.historySnapshot(t); got != historyBefore {
				t.Errorf("the history changed after a refused retry:\nbefore %s\nafter  %s", historyBefore, got)
			}
			if got := env.queueIDs(t); !slices.Equal(got, queueBefore) {
				t.Errorf("the queue changed after a refused retry: %v, was %v", got, queueBefore)
			}
			if got := post.totalCalls(); got != callsBefore {
				t.Errorf("post-processing ran %d more time(s) after a refused retry", got-callsBefore)
			}
		})
	}
	if got := env.queueJob(t, queued)["state"]; got != "paused" {
		t.Errorf("the queued job state = %v, want paused (unchanged)", got)
	}
}

// The same refusals with a history that was seeded through the store, so the
// route is checked without the post-processing engine: 400 for a bad body, 404
// for an unknown id, 409 for a job that is not failed or a stage that is later
// than where the job failed (the seeded job failed in repairing).
func TestRetryRefusedForSeededHistory(t *testing.T) {
	env := newEnv(t, envOpts{})
	failed := env.seedHistory(t, histSpec{name: "seed-failed", status: store.StateFailed, at: histBase})
	done := env.seedHistory(t, histSpec{name: "seed-done", at: histBase.Add(time.Minute)})
	queued := env.addJob(t, "seed-queued", mustNZB(t, "seed-queued", 42), true).ID

	tests := []struct {
		name   string
		id     string
		body   any
		status int
	}{
		{name: "unknown stage", id: failed.ID, body: `{"stage":"bogus"}`, status: http.StatusBadRequest},
		{name: "malformed JSON", id: failed.ID, body: `{"stage":`, status: http.StatusBadRequest},
		{name: "unknown id", id: "does-not-exist", body: nil, status: http.StatusNotFound},
		{name: "completed job", id: done.ID, body: nil, status: http.StatusConflict},
		{name: "job still in the queue", id: queued, body: nil, status: http.StatusConflict},
		{name: "extract after repairing failed", id: failed.ID, body: `{"stage":"extract"}`, status: http.StatusConflict},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before := env.historySnapshot(t)
			env.retry(t, tt.id, tt.body).wantError(t, tt.status)
			if got := env.historySnapshot(t); got != before {
				t.Errorf("the history changed after a refused retry:\nbefore %s\nafter  %s", before, got)
			}
		})
	}
}

// handlers.go "Error mapping": engine.ErrNotRunning is 503 with a fixed
// message, and the history is left alone.
func TestRetryEngineNotRunningIs503(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	job := env.seedHistory(t, histSpec{name: "failed-job", status: store.StateFailed})
	before := env.historySnapshot(t)

	for _, body := range []any{nil, `{"stage":"download"}`, `{"stage":"repair"}`} {
		msg := env.retry(t, job.ID, body).wantError(t, http.StatusServiceUnavailable)
		if msg != msgStartingOrStopping {
			t.Errorf("message = %q, want %q", msg, msgStartingOrStopping)
		}
	}
	if got := env.historySnapshot(t); got != before {
		t.Errorf("the history changed after a refused retry:\nbefore %s\nafter  %s", before, got)
	}
	if jobs, _ := env.queue(t); len(jobs) != 0 {
		t.Errorf("the queue has %d job(s), want none", len(jobs))
	}
}

// docs/api.md "Conventions": every route except GET /api/health needs the
// API key.
func TestRetryRequiresAPIKey(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	for name, key := range map[string]string{"no key": "", "wrong key": "test.key.api.0002"} {
		t.Run(name, func(t *testing.T) {
			env.do(t, http.MethodPost, "/api/history/some-id/retry", bytes.NewReader([]byte(`{"stage":"repair"}`)),
				map[string]string{"X-Api-Key": key, "Content-Type": "application/json"}).
				wantError(t, http.StatusUnauthorized)
		})
	}
}
