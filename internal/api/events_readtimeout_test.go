package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// ROADMAP M10: the daemon's http.Server has a ReadTimeout backstop
// (cmd/downstream/main.go). It must bound reading the request only and never
// end an SSE stream: net/http clears the read deadline when it starts the
// background read after the request body (net/http server.go,
// connReader.startBackgroundRead), so the handler's context stays live. This
// test runs the real router behind a server with a short ReadTimeout and
// checks that a stream opened before the deadline still delivers events well
// after it.
func TestEventsStreamOutlivesReadTimeout(t *testing.T) {
	const readTimeout = 200 * time.Millisecond
	env := newEnv(t, envOpts{})

	// Install the server before openSSE asks for one, so the stream runs
	// behind a server with the short ReadTimeout.
	env.srvOnce.Do(func() {
		srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/events" {
				env.eventsInflight.Add(1)
				defer env.eventsInflight.Add(-1)
			}
			env.router.ServeHTTP(w, r)
		}))
		srv.Config.ReadTimeout = readTimeout
		srv.Start()
		env.srv = srv
		t.Cleanup(func() {
			srv.CloseClientConnections()
			srv.Close()
		})
	})
	c := env.openSSE(t)

	// Well past the deadline that ReadTimeout set when the request was read.
	time.Sleep(5 * readTimeout)
	if n := env.eventsInflight.Load(); n != 1 {
		t.Fatalf("%d /api/events handlers running after the ReadTimeout passed, want 1", n)
	}

	env.send(t, http.MethodPatch, "/api/queue", map[string]any{"paused": true}).wantNoContent(t)
	frame := c.next(t, "queue.paused after the ReadTimeout", 10*time.Second, event("queue.paused", ""))
	if got := boolean(t, "queue.paused data", frame.object(t), "paused"); !got {
		t.Errorf("paused = %v, want true", got)
	}
}
