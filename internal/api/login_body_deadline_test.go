package api

// Tests for the body handling of the unauthenticated login routes (ROADMAP
// M10 decision of 2026-11-29, docs/api.md "Session" and "Login"):
//   - POST /api/session reads and checks its body BEFORE it asks the limiter
//     for a slot, so a client that sends headers and then stalls holds no
//     slot (ten such clients used to lock every real login out with 429).
//   - POST /api/session and POST /api/setup/login put a read deadline on the
//     body (handlers.bodyTimeout, 0 = loginBodyTimeout). A body that is not
//     in by then is 408 msgLoginBodyTimeout, records no failure and, for the
//     setup, stores nothing.
//
// The stalling clients are raw TCP connections to a real httptest server;
// the handlers are built by hand so the tests can inject the timeout.

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"downstream/internal/store"
)

const (
	// stalledLength is the Content-Length the stalling clients announce; the
	// partial bodies they send are shorter, so the server waits for more.
	stalledLength = 200

	// bodyWait bounds every wait of these tests, so a missing deadline fails
	// a test instead of hanging it.
	bodyWait = 3 * time.Second
)

// bodyRig is a login handler behind a real HTTP server, with the middleware
// chain of the daemon (logRequests wraps the writer, so the deadline has to
// reach the connection through Unwrap).
type bodyRig struct {
	t       *testing.T
	auth    *authRig
	h       *handlers
	srv     *httptest.Server
	entered chan struct{} // one value per request that reached the handler
}

// newBodyRig serves handler (h.login or h.setupLogin, chosen by pick) with
// the given body timeout. It registers its own cleanup; connections opened
// with stall are closed before the server (cleanups run last-in first), so
// handlers blocked on a body cannot make Close hang.
func newBodyRig(t *testing.T, timeout time.Duration, pick func(*handlers) http.HandlerFunc) *bodyRig {
	t.Helper()
	auth := newAuthRig(t, testKey, io.Discard)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := &handlers{
		deps:        Deps{Logger: logger, APIKey: testKey, Store: auth.st},
		log:         logger,
		limiter:     newLoginLimiter(loginMaxFailures, loginFailureWindow, nil),
		bodyTimeout: timeout,
	}
	rig := &bodyRig{t: t, auth: auth, h: h, entered: make(chan struct{}, 64)}
	enter := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rig.entered <- struct{}{}
			next.ServeHTTP(w, r)
		})
	}
	rig.srv = httptest.NewServer(logRequests(logger)(enter(pick(h))))
	t.Cleanup(rig.srv.Close)
	return rig
}

func pickLogin(h *handlers) http.HandlerFunc      { return h.login }
func pickSetupLogin(h *handlers) http.HandlerFunc { return h.setupLogin }

// rawPost renders a POST request that announces contentLength body bytes
// and carries body (which may be shorter).
func rawPost(path string, contentLength int, body string) string {
	return fmt.Sprintf("POST %s HTTP/1.1\r\nHost: login.test\r\nContent-Type: application/json\r\n"+
		"Content-Length: %d\r\n\r\n%s", path, contentLength, body)
}

// dial opens a raw connection to the server and closes it on cleanup.
func (b *bodyRig) dial() net.Conn {
	b.t.Helper()
	conn, err := (&net.Dialer{}).DialContext(b.t.Context(), "tcp", b.srv.Listener.Addr().String())
	if err != nil {
		b.t.Fatalf("dial: %v", err)
	}
	b.t.Cleanup(func() { _ = conn.Close() })
	return conn
}

// stall opens a connection and sends headers and a partial body, then
// leaves it open.
func (b *bodyRig) stall(path, partial string) net.Conn {
	b.t.Helper()
	conn := b.dial()
	if _, err := io.WriteString(conn, rawPost(path, stalledLength, partial)); err != nil {
		b.t.Fatalf("write stalled request: %v", err)
	}
	return conn
}

// waitEntered waits until n requests have reached the handler.
func (b *bodyRig) waitEntered(n int) {
	b.t.Helper()
	timeout := time.After(bodyWait)
	for i := range n {
		select {
		case <-b.entered:
		case <-timeout:
			b.t.Fatalf("only %d of %d requests reached the handler", i, n)
		}
	}
}

// readResponse reads one HTTP response from conn; the read deadline is the
// safety net that turns a missing answer into a failure.
func readResponse(t *testing.T, conn net.Conn) (*http.Response, string) {
	t.Helper()
	if err := conn.SetReadDeadline(time.Now().Add(bodyWait)); err != nil {
		t.Fatalf("SetReadDeadline: %v", err)
	}
	res, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatalf("no response within %v: %v", bodyWait, err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	return res, string(raw)
}

// wantErrorResponse checks a raw response: status and {"error": msg}.
func wantErrorResponse(t *testing.T, res *http.Response, body string, status int, msg string) {
	t.Helper()
	if res.StatusCode != status {
		t.Fatalf("status = %d, want %d (body %q)", res.StatusCode, status, body)
	}
	if ct := res.Header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	var got struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatalf("body %q is not {\"error\": ...}: %v", body, err)
	}
	if got.Error != msg {
		t.Errorf("error = %q, want %q", got.Error, msg)
	}
}

// post sends one complete request with a client that fails instead of
// hanging, and returns the status.
func (b *bodyRig) post(path, body string) (int, string) {
	b.t.Helper()
	client := &http.Client{Timeout: bodyWait}
	req, err := http.NewRequestWithContext(b.t.Context(), http.MethodPost, b.srv.URL+path, strings.NewReader(body))
	if err != nil {
		b.t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := client.Do(req)
	if err != nil {
		b.t.Fatalf("POST %s: %v", path, err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		b.t.Fatalf("read body: %v", err)
	}
	return res.StatusCode, string(raw)
}

// The default body timeout is 5 seconds.
func TestLoginBodyTimeoutDefault(t *testing.T) {
	if loginBodyTimeout != 5*time.Second {
		t.Errorf("loginBodyTimeout = %v, want 5s", loginBodyTimeout)
	}
	if msgLoginBodyTimeout == "" {
		t.Error("msgLoginBodyTimeout is empty")
	}
}

// ROADMAP M10: ten clients that send headers and a partial body and then
// stall must not hold the ten limiter slots. While they stall, a real login
// is answered at once. The timeout is long here, so the deadline cannot be
// what saves the login: it is the order (body first, limiter after).
func TestSessionStalledBodiesDoNotBlockLogin(t *testing.T) {
	const stalled = 10 // loginMaxFailures: as many as the limiter has slots
	tests := []struct {
		name string
		body string
	}{
		{name: "right API key", body: loginBody(testKey)},
		{name: "right user name and password", body: credsBody(loginUser, loginPass)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rig := newBodyRig(t, 30*time.Second, pickLogin)
			rig.auth.seedPassword(loginUser, loginPass)
			for range stalled {
				rig.stall("/api/session", `{"apiKey":"`)
			}
			rig.waitEntered(stalled)
			// Entering the handler and taking a slot are two steps; give the
			// handlers that would take one a moment to do so. Nothing here
			// waits for a deadline.
			time.Sleep(50 * time.Millisecond)

			if got := inflightOf(rig.h.limiter); got != 0 {
				t.Errorf("%d limiter slots held by stalled bodies, want 0", got)
			}
			status, body := rig.post("/api/session", tt.body)
			if status != http.StatusNoContent {
				t.Fatalf("login while %d bodies stall: status = %d, want 204 (body %q)", stalled, status, body)
			}
		})
	}
}

// The deadline: a body that does not arrive in time is 408 with
// msgLoginBodyTimeout, whichever route. It holds no slot and records
// nothing.
func TestLoginBodyDeadline(t *testing.T) {
	const timeout = 100 * time.Millisecond
	tests := []struct {
		name    string
		path    string
		pick    func(*handlers) http.HandlerFunc
		partial string
		// after checks that the stalled request left no trace.
		after func(t *testing.T, rig *bodyRig)
	}{
		{
			name: "session, partial body", path: "/api/session", pick: pickLogin,
			partial: `{"apiKey":"`, after: wantNoLoginFailureRecorded,
		},
		{
			name: "session, headers only", path: "/api/session", pick: pickLogin,
			partial: ``, after: wantNoLoginFailureRecorded,
		},
		{
			name: "setup, partial body", path: "/api/setup/login", pick: pickSetupLogin,
			partial: `{"mode":"password","username":"ali`, after: wantSetupStillOpen,
		},
		{
			name: "setup, headers only", path: "/api/setup/login", pick: pickSetupLogin,
			partial: ``, after: wantSetupStillOpen,
		},
		// Complete JSON, but Content-Length announces more bytes that never
		// come. The rest of the body is read under the same deadline, so the
		// request is 408 and does not leave the connection waiting for the
		// rest without any deadline (review of M10, should-fix 1).
		{
			name: "session, right key but more bytes announced", path: "/api/session", pick: pickLogin,
			partial: loginBody(testKey), after: wantNoLoginFailureRecorded,
		},
		{
			name: "session, wrong key but more bytes announced", path: "/api/session", pick: pickLogin,
			partial: loginBody("wrong"), after: wantNoLoginFailureRecorded,
		},
		{
			name: "setup, valid input but more bytes announced", path: "/api/setup/login", pick: pickSetupLogin,
			partial: loginInput("password", loginUser, loginPass), after: wantSetupStillOpen,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rig := newBodyRig(t, timeout, tt.pick)
			conn := rig.stall(tt.path, tt.partial)
			res, body := readResponse(t, conn) //nolint:bodyclose // readResponse reads and closes the body
			wantErrorResponse(t, res, body, http.StatusRequestTimeout, msgLoginBodyTimeout)
			if got := res.Header.Values("Set-Cookie"); len(got) != 0 {
				t.Errorf("Set-Cookie = %q on a timed-out body, want none", got)
			}
			wantConnClosed(t, conn)
			tt.after(t, rig)
		})
	}
}

// wantConnClosed checks that the server closed conn after its answer: the
// next read ends with EOF (or a reset) well before the safety deadline,
// instead of the server keeping the connection open for the rest of a body.
func wantConnClosed(t *testing.T, conn net.Conn) {
	t.Helper()
	if err := conn.SetReadDeadline(time.Now().Add(bodyWait)); err != nil {
		t.Fatalf("SetReadDeadline: %v", err)
	}
	n, err := conn.Read(make([]byte, 1))
	if n != 0 || err == nil {
		t.Fatalf("read after the 408: %d bytes, err %v; want the connection closed", n, err)
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		t.Fatalf("connection still open %v after the 408, want it closed by the server", bodyWait)
	}
}

// After a timed-out session body nothing was counted and nothing is held:
// ten wrong keys are ten 401 and only the eleventh is 429.
func wantNoLoginFailureRecorded(t *testing.T, rig *bodyRig) {
	t.Helper()
	if got := inflightOf(rig.h.limiter); got != 0 {
		t.Errorf("%d limiter slots held after the timeout, want 0", got)
	}
	if got := failuresIn(rig.h.limiter); got != 0 {
		t.Errorf("%d failures recorded for a body that timed out, want 0", got)
	}
	// A normal login right after is let in (and records nothing).
	if status, body := rig.post("/api/session", loginBody(testKey)); status != http.StatusNoContent {
		t.Fatalf("normal login after the timeout: status = %d, want 204 (body %q)", status, body)
	}
	for i := 1; i <= loginMaxFailures; i++ {
		if status, body := rig.post("/api/session", loginBody("wrong")); status != http.StatusUnauthorized {
			t.Fatalf("wrong key %d: status = %d, want 401 (body %q)", i, status, body)
		}
	}
	if status, body := rig.post("/api/session", loginBody("wrong")); status != http.StatusTooManyRequests {
		t.Fatalf("eleventh wrong key: status = %d, want 429 (body %q)", status, body)
	}
}

// After a timed-out setup body nothing is stored and the setup stays open.
func wantSetupStillOpen(t *testing.T, rig *bodyRig) {
	t.Helper()
	open, err := rig.auth.st.SetupOpen(t.Context())
	if err != nil {
		t.Fatalf("store.SetupOpen: %v", err)
	}
	if !open {
		t.Error("setup closed by a request whose body timed out")
	}
	if got := rig.auth.stored(); got.Mode != store.LoginUnset {
		t.Errorf("stored login mode = %q after a timed-out setup, want unset", got.Mode)
	}
}

// A body that arrives in two chunks within the deadline still succeeds: the
// deadline covers the whole body, it does not end after the first read.
func TestLoginBodyInTwoChunksWithinDeadline(t *testing.T) {
	tests := []struct {
		name string
		path string
		pick func(*handlers) http.HandlerFunc
		body string
	}{
		{name: "session", path: "/api/session", pick: pickLogin, body: loginBody(testKey)},
		{name: "setup", path: "/api/setup/login", pick: pickSetupLogin, body: loginInput("password", loginUser, loginPass)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rig := newBodyRig(t, 2*time.Second, tt.pick)
			conn := rig.dial()
			half := len(tt.body) / 2
			req := rawPost(tt.path, len(tt.body), tt.body)
			head := req[:len(req)-len(tt.body)+half]
			if _, err := io.WriteString(conn, head); err != nil {
				t.Fatalf("write first chunk: %v", err)
			}
			time.Sleep(20 * time.Millisecond)
			if _, err := io.WriteString(conn, tt.body[half:]); err != nil {
				t.Fatalf("write second chunk: %v", err)
			}
			res, body := readResponse(t, conn) //nolint:bodyclose // readResponse reads and closes the body
			if res.StatusCode != http.StatusNoContent {
				t.Fatalf("status = %d, want 204 (body %q)", res.StatusCode, body)
			}
			if c := sessionCookieOf(res); c == nil {
				t.Error("no session cookie on a successful login")
			}
		})
	}
}

// ROADMAP M10: the body is read and shape-checked before the limiter is
// asked. While the limiter is full only a well-formed login is 429; a body
// that is malformed, ambiguous or too large keeps its own status.
func TestSessionFullLimiterChecksBodyFirst(t *testing.T) {
	huge := `{"apiKey":"` + strings.Repeat("a", maxJSONBytes) + `"}`
	tests := []struct {
		name string
		body string
		want int
		msg  string // "" accepts any message
	}{
		{name: "right key", body: loginBody(testKey), want: http.StatusTooManyRequests, msg: msgLoginTooMany},
		{name: "wrong key", body: loginBody("wrong"), want: http.StatusTooManyRequests, msg: msgLoginTooMany},
		{name: "right pair", body: credsBody(loginUser, loginPass), want: http.StatusTooManyRequests, msg: msgLoginTooMany},
		{name: "bad JSON", body: `not json`, want: http.StatusBadRequest},
		{name: "empty body", body: ``, want: http.StatusBadRequest},
		{name: "empty object", body: `{}`, want: http.StatusBadRequest, msg: msgLoginBadBody},
		{name: "empty key", body: `{"apiKey":""}`, want: http.StatusBadRequest, msg: msgLoginBadBody},
		{name: "key and pair", body: `{"apiKey":"k","username":"u","password":"p"}`, want: http.StatusBadRequest, msg: msgLoginBadBody},
		// api.md "Conventions": JSON bodies are limited to 1 MiB.
		{name: "body over 1 MiB", body: huge, want: http.StatusRequestEntityTooLarge},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rig := newAuthRig(t, testKey, io.Discard)
			rig.seedPassword(loginUser, loginPass)
			for i := 1; i <= loginMaxFailures; i++ {
				if rec := postSession(rig, loginBody("wrong")); rec.Code != http.StatusUnauthorized {
					t.Fatalf("failure %d: status = %d, want 401", i, rec.Code)
				}
			}
			rec := postSession(rig, tt.body)
			wantJSONError(t, rec, tt.want, tt.msg)
			wantNoSessionCookie(t, rec)
		})
	}
}
