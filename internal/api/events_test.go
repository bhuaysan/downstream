package api

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

// sseFrame is one server-sent event: "event: <type>\ndata: <json>\n\n".
type sseFrame struct {
	Event string
	Data  string
}

// object decodes the data line of a frame.
func (f sseFrame) object(t *testing.T) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(f.Data), &m); err != nil || m == nil {
		t.Fatalf("data of %q event is not a JSON object: %v: %s", f.Event, err, f.Data)
	}
	return m
}

// sseClient reads /api/events of a real HTTP server.
type sseClient struct {
	resp   *http.Response
	frames chan sseFrame
	cancel context.CancelFunc

	mu        sync.Mutex
	pings     int
	malformed []string
}

// openSSE connects to /api/events, waits until the engine's subscription is
// in place and returns the client. The stream is closed when the test ends.
func (e *testEnv) openSSE(t *testing.T) *sseClient {
	t.Helper()
	srv := e.server(t)
	ctx, cancel := context.WithCancel(t.Context())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/events", nil)
	if err != nil {
		cancel()
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("X-Api-Key", testKey)
	resp, err := srv.Client().Do(req)
	if err != nil {
		cancel()
		t.Fatalf("GET /api/events: %v", err)
	}
	if resp.StatusCode == http.StatusNotImplemented {
		_ = resp.Body.Close()
		cancel()
		t.Fatal("GET /api/events: 501 (the route is still a stub)")
	}
	c := &sseClient{resp: resp, frames: make(chan sseFrame, 4096), cancel: cancel}
	t.Cleanup(c.close)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/events: status %d, want 200", resp.StatusCode)
	}
	go c.read(ctx)

	// docs/api.md: the stream sends no initial dump, so readiness is
	// detected by provoking a status event until one arrives. This also
	// covers handlers that flush the headers before they subscribe.
	deadline := time.Now().Add(10 * time.Second)
	for {
		if err := e.eng.SetPaused(t.Context(), false); err != nil {
			t.Fatalf("Engine.SetPaused: %v", err)
		}
		if c.tryWait(150*time.Millisecond, func(f sseFrame) bool { return f.Event == "status" }) {
			return c
		}
		if time.Now().After(deadline) {
			t.Fatal("no status event arrived within 10s of connecting")
		}
	}
}

func (c *sseClient) close() {
	c.cancel()
	_ = c.resp.Body.Close()
}

// read parses the stream: "event:" and "data:" lines, a blank line ends a
// frame, lines starting with ":" are comments (the ": ping" heartbeat).
func (c *sseClient) read(ctx context.Context) {
	defer close(c.frames)
	sc := bufio.NewScanner(c.resp.Body)
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	var cur sseFrame
	for sc.Scan() {
		line := sc.Text()
		switch {
		case line == "":
			if cur.Event == "" && cur.Data == "" {
				continue
			}
			select {
			case c.frames <- cur:
			case <-ctx.Done():
				return
			}
			cur = sseFrame{}
		case strings.HasPrefix(line, ":"):
			c.mu.Lock()
			c.pings++
			c.mu.Unlock()
		case strings.HasPrefix(line, "event:"):
			cur.Event = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		case strings.HasPrefix(line, "data:"):
			if cur.Data != "" {
				c.mu.Lock()
				c.malformed = append(c.malformed, "second data line in one frame: "+line)
				c.mu.Unlock()
			}
			cur.Data = strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " ")
		default:
			c.mu.Lock()
			c.malformed = append(c.malformed, line)
			c.mu.Unlock()
		}
	}
}

// assertWellFormed fails when the stream carried lines that are not SSE.
func (c *sseClient) assertWellFormed(t *testing.T) {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.malformed) > 0 {
		t.Errorf("stream carried malformed lines: %q", c.malformed)
	}
}

// tryWait consumes frames until one matches or the time is up.
func (c *sseClient) tryWait(d time.Duration, match func(sseFrame) bool) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	for {
		select {
		case f, ok := <-c.frames:
			if !ok {
				return false
			}
			if match(f) {
				return true
			}
		case <-timer.C:
			return false
		}
	}
}

// next consumes frames until one matches and returns it; earlier frames are
// dropped, so a test waits for its events in the order the stream sends
// them.
func (c *sseClient) next(t *testing.T, what string, timeout time.Duration, match func(sseFrame) bool) sseFrame {
	t.Helper()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		select {
		case f, ok := <-c.frames:
			if !ok {
				t.Fatalf("stream ended while waiting for %s", what)
			}
			if match(f) {
				return f
			}
		case <-timer.C:
			t.Fatalf("timed out after %v waiting for %s", timeout, what)
		}
	}
}

// event matches frames of the given type whose data object has id == id (""
// matches any).
func event(typ, id string) func(sseFrame) bool {
	return func(f sseFrame) bool {
		if f.Event != typ {
			return false
		}
		if id == "" {
			return true
		}
		var m map[string]any
		return json.Unmarshal([]byte(f.Data), &m) == nil && m["id"] == id
	}
}

// waitClosed waits until the server ended the stream.
func (c *sseClient) waitClosed(t *testing.T, timeout time.Duration) {
	t.Helper()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		select {
		case _, ok := <-c.frames:
			if !ok {
				return
			}
		case <-timer.C:
			t.Fatalf("the stream was still open %v after it should have ended", timeout)
		}
	}
}

// waitInflight waits until n /api/events requests are being served.
func (e *testEnv) waitInflight(t *testing.T, n int32, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for e.eventsInflight.Load() != n {
		if time.Now().After(deadline) {
			t.Fatalf("%d /api/events handlers still running after %v, want %d", e.eventsInflight.Load(), timeout, n)
		}
		time.Sleep(pollEvery)
	}
}

// handlers.go events: Content-Type text/event-stream, Cache-Control
// no-cache, only well-formed SSE lines.
func TestEventsHeadersAndFormat(t *testing.T) {
	env := newEnv(t, envOpts{})
	c := env.openSSE(t)

	if got := c.resp.Header.Get("Content-Type"); !strings.HasPrefix(got, "text/event-stream") {
		t.Errorf("Content-Type = %q, want text/event-stream", got)
	}
	if got := c.resp.Header.Get("Cache-Control"); !strings.Contains(got, "no-cache") {
		t.Errorf("Cache-Control = %q, want no-cache", got)
	}

	env.send(t, http.MethodPatch, "/api/queue", `{"paused":true}`).wantNoContent(t)
	c.next(t, "queue.paused", 10*time.Second, event("queue.paused", ""))
	c.assertWellFormed(t)
}

// docs/api.md "Events": job.updated carries a Job for a new job.
func TestEventsJobUpdatedForNewJob(t *testing.T) {
	env := newEnv(t, envOpts{})
	c := env.openSSE(t)

	data, f := smallNZB(t, "streamed", 41)
	items := addItems(t, env.postUpload(t, nil, []upload{{Name: "Streamed.Release.nzb", Data: data}}))
	id := wantAdded(t, "items[0]", items[0])

	frame := c.next(t, "job.updated for the new job", 10*time.Second, event("job.updated", id))
	job := frame.object(t)
	checkEventJobShape(t, "job.updated data", job)
	if got := job["name"]; got != "Streamed.Release" {
		t.Errorf("name = %v, want Streamed.Release", got)
	}
	if got := job["state"]; got != "queued" {
		t.Errorf("state = %v, want queued", got)
	}
	if got := int64(num(t, "job", job, "sizeBytes")); got != f.nzbBytes() {
		t.Errorf("sizeBytes = %d, want %d", got, f.nzbBytes())
	}
	c.assertWellFormed(t)
}

// docs/api.md "Events": job.updated for state changes.
func TestEventsJobUpdatedForPause(t *testing.T) {
	env := newEnv(t, envOpts{})
	id := env.addJobs(t, 1)[0]
	c := env.openSSE(t)

	env.send(t, http.MethodPatch, "/api/queue/"+id, `{"paused":true}`).want(t, http.StatusOK)
	frame := c.next(t, "job.updated with state paused", 10*time.Second, func(f sseFrame) bool {
		if !event("job.updated", id)(f) {
			return false
		}
		return f.object(t)["state"] == "paused"
	})
	checkEventJobShape(t, "job.updated data", frame.object(t))
}

// docs/api.md "Events": queue.paused {"paused"} on global pause or resume.
func TestEventsQueuePaused(t *testing.T) {
	env := newEnv(t, envOpts{})
	c := env.openSSE(t)

	for _, paused := range []bool{true, false} {
		env.send(t, http.MethodPatch, "/api/queue", map[string]any{"paused": paused}).wantNoContent(t)
		frame := c.next(t, "queue.paused", 10*time.Second, event("queue.paused", ""))
		data := frame.object(t)
		assertKeys(t, "queue.paused data", data, "paused", "seq")
		if got := boolean(t, "queue.paused data", data, "paused"); got != paused {
			t.Errorf("paused = %v, want %v", got, paused)
		}
	}
}

// docs/api.md "Events": status events carry Status; every change publishes
// one.
func TestEventsStatus(t *testing.T) {
	env := newEnv(t, envOpts{})
	c := env.openSSE(t)

	env.putDownloads(t, `{"speedLimit":123456,"cleanupAfterSuccess":true}`).want(t, http.StatusOK)
	frame := c.next(t, "status with the new speed limit", 10*time.Second, func(f sseFrame) bool {
		return f.Event == "status" && f.object(t)["speedLimit"] == float64(123456)
	})
	s := frame.object(t)
	assertKeys(t, "status data", s, statusKeys...)
	if _, ok := s["warnings"].([]any); !ok {
		t.Errorf("warnings = %#v, want an array", s["warnings"])
	}
	if _, ok := s["speedHistory"].([]any); !ok {
		t.Errorf("speedHistory = %#v, want an array", s["speedHistory"])
	}
	c.assertWellFormed(t)
}

// docs/api.md "Events": job.removed {"id"} then history.added HistoryItem when
// a download finishes or fails (engine.finishDownload publishes them in this
// order).
func TestEventsJobFinished(t *testing.T) {
	tests := []struct {
		name       string
		serve      bool
		wantStatus string
	}{
		{name: "completed", serve: true, wantStatus: "completed"},
		// engine.historyOf: no article on any server and no par2 file.
		{name: "failed", serve: false, wantStatus: "failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newEnv(t, envOpts{})
			f := newTestFile("finish.bin", 10000, 2500, 51)
			env.fakeServer(t, "Primary", tt.serve, f)
			c := env.openSSE(t)

			items := addItems(t, env.postUpload(t, nil, []upload{{Name: "Finish.Release.nzb", Data: buildNZB(t, "", f)}}))
			id := wantAdded(t, "items[0]", items[0])

			c.next(t, "job.updated for the new job", 10*time.Second, event("job.updated", id))

			removed := c.next(t, "job.removed", waitTimeout, event("job.removed", id)).object(t)
			assertKeys(t, "job.removed data", removed, "id", "seq")

			frame := c.next(t, "history.added", 10*time.Second, event("history.added", id))
			h := frame.object(t)
			assertKeys(t, "history.added data", h,
				"id", "name", "category", "status", "sizeBytes", "finishedAt", "durationSeconds",
				"outputPath", "failureReason", "failedStage", "retryStages")
			if got := str(t, "history", h, "name"); got != "Finish.Release" {
				t.Errorf("name = %q, want Finish.Release", got)
			}
			if got := str(t, "history", h, "category"); got != "Default" {
				t.Errorf("category = %q, want Default", got)
			}
			if got := str(t, "history", h, "status"); got != tt.wantStatus {
				t.Errorf("status = %q, want %s", got, tt.wantStatus)
			}
			if got := int64(num(t, "history", h, "sizeBytes")); got != f.nzbBytes() {
				t.Errorf("sizeBytes = %d, want %d", got, f.nzbBytes())
			}
			assertTimestamp(t, "finishedAt", str(t, "history", h, "finishedAt"))
			if got := num(t, "history", h, "durationSeconds"); got < 0 {
				t.Errorf("durationSeconds = %v, want >= 0", got)
			}
			if tt.wantStatus == "completed" {
				if str(t, "history", h, "outputPath") == "" {
					t.Error("outputPath is empty for a completed job")
				}
				assertNull(t, "history", h, "failureReason")
				// dto.go: FailedStage is null when completed.
				assertNull(t, "history", h, "failedStage")
			} else {
				if str(t, "history", h, "failureReason") == "" {
					t.Error("failureReason is empty for a failed job")
				}
				if got := str(t, "history", h, "failedStage"); got != "downloading" {
					t.Errorf("failedStage = %q, want downloading", got)
				}
			}
			c.assertWellFormed(t)
		})
	}
}

// Every subscriber gets every event.
func TestEventsReachAllClients(t *testing.T) {
	env := newEnv(t, envOpts{})
	a := env.openSSE(t)
	b := env.openSSE(t)

	env.send(t, http.MethodPatch, "/api/queue", `{"paused":true}`).wantNoContent(t)
	for name, c := range map[string]*sseClient{"first": a, "second": b} {
		frame := c.next(t, name+" client: queue.paused", 10*time.Second, event("queue.paused", ""))
		if got := frame.object(t)["paused"]; got != true {
			t.Errorf("%s client: paused = %v, want true", name, got)
		}
	}
}

// handlers.go events: "The stream ends when the request context ends". The
// handler must return, so no goroutine is left behind.
func TestEventsHandlerReturnsWhenClientDisconnects(t *testing.T) {
	env := newEnv(t, envOpts{})
	c := env.openSSE(t)
	env.waitInflight(t, 1, 2*time.Second)

	c.close()
	env.waitInflight(t, 0, 2*time.Second)

	// Events published after the disconnect must not block the engine.
	done := make(chan error, 1)
	go func() { done <- env.eng.SetPaused(t.Context(), true) }()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Engine.SetPaused after the client left: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Engine.SetPaused blocked after the client left")
	}
}

// handlers.go events: "or the engine closes the subscription (the browser
// then reconnects)". Stopping the engine ends every stream.
func TestEventsStreamEndsWhenEngineStops(t *testing.T) {
	env := newEnv(t, envOpts{})
	c := env.openSSE(t)
	env.waitInflight(t, 1, 2*time.Second)

	env.halt(t)
	c.waitClosed(t, 5*time.Second)
	env.waitInflight(t, 0, 2*time.Second)
}
