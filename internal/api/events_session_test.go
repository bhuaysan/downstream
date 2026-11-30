package api

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"downstream/internal/store"
)

// M11 (docs/api.md "Events"): a stream opened with the session cookie
// checks the session again on every ping and ends when it is no longer
// valid: logout, a login change (new session secret), cookie expiry. A
// stream opened with X-Api-Key keeps running as before.

const testPing = 50 * time.Millisecond

// eventsRig serves /api/events and DELETE /api/session of one handlers
// value with a short ping, behind the auth middleware, on a real server.
type eventsRig struct {
	env *testEnv
	srv *httptest.Server
	// skew moves the handlers' clock ahead of wall time (a time.Duration).
	skew *atomic.Int64
}

func newEventsRig(t *testing.T) *eventsRig {
	t.Helper()
	env := newEnv(t, envOpts{})
	logger := slog.New(slog.NewTextHandler(env.logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	h := &handlers{
		deps:         Deps{Logger: logger, APIKey: testKey, Store: env.st, Engine: env.eng, Search: newFakeSearcher()},
		log:          logger,
		limiter:      newLoginLimiter(loginMaxFailures, loginFailureWindow, nil),
		pingInterval: testPing,
	}
	skew := new(atomic.Int64)
	h.now = func() time.Time { return time.Now().Add(time.Duration(skew.Load())) }
	mux := http.NewServeMux()
	mux.Handle("GET /api/events", requireAuth(testKey, env.st, logger)(http.HandlerFunc(h.events)))
	mux.HandleFunc("DELETE /api/session", h.logout)
	srv := httptest.NewServer(mux)
	t.Cleanup(func() {
		srv.CloseClientConnections()
		srv.Close()
	})
	return &eventsRig{env: env, srv: srv, skew: skew}
}

// open starts a stream with the given credentials and returns a channel
// that is closed when the stream ends.
func (r *eventsRig) open(t *testing.T, apiKey, cookie string) <-chan struct{} {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.srv.URL+"/api/events", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if apiKey != "" {
		req.Header.Set("X-Api-Key", apiKey)
	}
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: sessionCookieKey, Value: cookie})
	}
	resp, err := r.srv.Client().Do(req)
	if err != nil {
		t.Fatalf("GET /api/events: %v", err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/events: status %d, want 200", resp.StatusCode)
	}
	ended := make(chan struct{})
	pings := make(chan struct{}, 1024)
	go func() {
		defer close(ended)
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			if sc.Text() == ": ping" {
				pings <- struct{}{}
			}
		}
	}()
	// The stream is live once the first ping arrived.
	select {
	case <-pings:
	case <-ended:
		t.Fatal("stream ended before its first ping")
	case <-time.After(5 * time.Second):
		t.Fatal("no ping within 5s")
	}
	return ended
}

func (r *eventsRig) cookie(t *testing.T, issued time.Time) string {
	t.Helper()
	return mintCookie(sessionSecret(t, r.env.st), testKey, issued)
}

func wantEnded(t *testing.T, ended <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatalf("%s: the stream is still open after 5s", what)
	}
}

func wantOpen(t *testing.T, ended <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ended:
		t.Fatalf("%s: the stream ended", what)
	case <-time.After(10 * testPing):
	}
}

func setLogin(t *testing.T, st *store.Store, l store.LoginSettings) {
	t.Helper()
	if err := st.SetLogin(t.Context(), l); err != nil {
		t.Fatalf("store.SetLogin: %v", err)
	}
}

func TestEventsEndWhenLoginChanges(t *testing.T) {
	rig := newEventsRig(t)
	seedPasswordLogin(t, rig.env.st, loginUser, loginPass)
	ended := rig.open(t, "", rig.cookie(t, time.Now()))
	wantOpen(t, ended, "valid session")

	// A password change replaces the session secret.
	seedPasswordLogin(t, rig.env.st, loginUser, "another password")
	wantEnded(t, ended, "after a password change")
}

// The re-check reads the handlers' clock; moving it past the cookie's
// lifetime expires the session without depending on wall time.
func TestEventsEndWhenCookieExpires(t *testing.T) {
	rig := newEventsRig(t)
	seedPasswordLogin(t, rig.env.st, loginUser, loginPass)
	ended := rig.open(t, "", rig.cookie(t, time.Now()))
	wantOpen(t, ended, "fresh cookie")

	rig.skew.Store(int64(sessionLifetime + time.Hour))
	wantEnded(t, ended, "after the cookie expired")
}

func TestEventsEndOnLogout(t *testing.T) {
	rig := newEventsRig(t)
	seedPasswordLogin(t, rig.env.st, loginUser, loginPass)
	cookie := rig.cookie(t, time.Now())
	ended := rig.open(t, "", cookie)
	other := rig.open(t, "", rig.cookie(t, time.Now().Add(-time.Hour)))
	wantOpen(t, ended, "valid session")

	req, err := http.NewRequestWithContext(t.Context(), http.MethodDelete, rig.srv.URL+"/api/session", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.AddCookie(&http.Cookie{Name: sessionCookieKey, Value: cookie})
	resp, err := rig.srv.Client().Do(req)
	if err != nil {
		t.Fatalf("DELETE /api/session: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE /api/session: status %d, want 204", resp.StatusCode)
	}
	wantEnded(t, ended, "after logout")
	// Another session (another cookie value) is not logged out.
	wantOpen(t, other, "stream of another session")
}

func TestEventsEndWhenLoginTurnsOn(t *testing.T) {
	rig := newEventsRig(t)
	setLogin(t, rig.env.st, store.LoginSettings{Mode: store.LoginOff})
	ended := rig.open(t, "", "")
	wantOpen(t, ended, "login off")

	seedPasswordLogin(t, rig.env.st, loginUser, loginPass)
	wantEnded(t, ended, "after the login was turned on")
}

func TestEventsWithAPIKeyIgnoreSessionChanges(t *testing.T) {
	rig := newEventsRig(t)
	seedPasswordLogin(t, rig.env.st, loginUser, loginPass)
	ended := rig.open(t, testKey, "")
	seedPasswordLogin(t, rig.env.st, loginUser, "another password")
	wantOpen(t, ended, "X-Api-Key stream after a password change")
}
