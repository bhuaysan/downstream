package api

// Shared helpers of the M8 login tests (login_test.go, auth_mode_test.go,
// login_settings_test.go, ...): a router on a real store without an engine,
// the session secret, seeded logins with a cheap password hash.

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"downstream/internal/store"
)

const (
	// seedIterations keeps the hashes the tests store directly cheap;
	// checkPassword reads the count from the value (password.go).
	seedIterations = 1000

	loginUser = "alice"
	loginPass = "correct horse battery"
)

// authRig is a router on a fresh store. It has no engine: the session, auth
// and login routes need none.
type authRig struct {
	t   *testing.T
	h   http.Handler
	st  *store.Store
	key string
}

// newAuthRig opens an empty store and builds a router with the given API key
// that logs to logOut.
func newAuthRig(t *testing.T, key string, logOut io.Writer) *authRig {
	t.Helper()
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "downstream.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() {
		if err := st.Close(); err != nil {
			t.Errorf("store.Close: %v", err)
		}
	})
	return &authRig{t: t, h: newRouterOn(st, key, logOut), st: st, key: key}
}

// newRouterOn builds a router on an existing store, as a restarted daemon
// (or one with another API key) would.
func newRouterOn(st *store.Store, key string, logOut io.Writer) http.Handler {
	return NewRouter(Deps{
		Logger: slog.New(slog.NewTextHandler(logOut, &slog.HandlerOptions{Level: slog.LevelDebug})),
		APIKey: key,
		Store:  st,
		UI: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, "ui:"+r.URL.Path)
		}),
	})
}

// sessionSecret returns the current session secret of st.
func sessionSecret(t *testing.T, st *store.Store) string {
	t.Helper()
	secret, err := st.SessionSecret(t.Context())
	if err != nil {
		t.Fatalf("store.SessionSecret: %v", err)
	}
	return secret
}

// secret returns the current session secret. It changes with every login
// change, so tests read it again after one.
func (r *authRig) secret() string {
	r.t.Helper()
	return sessionSecret(r.t, r.st)
}

// cookie mints a valid v2 cookie value under the current secret, issued at
// the given time.
func (r *authRig) cookie(issued time.Time) string {
	r.t.Helper()
	return mintCookie(r.secret(), r.key, issued)
}

// do sends one request through the router.
func (r *authRig) do(s sessionReq) *httptest.ResponseRecorder {
	r.t.Helper()
	return sessionServe(r.h, s)
}

// seedPassword stores a password login with a cheap hash.
func (r *authRig) seedPassword(user, password string) {
	r.t.Helper()
	seedPasswordLogin(r.t, r.st, user, password)
}

func seedPasswordLogin(t *testing.T, st *store.Store, user, password string) {
	t.Helper()
	hash, err := hashPasswordWith(password, seedIterations)
	if err != nil {
		t.Fatalf("hashPasswordWith: %v", err)
	}
	err = st.SetLogin(t.Context(), store.LoginSettings{Mode: store.LoginPassword, Username: user, PasswordHash: hash})
	if err != nil {
		t.Fatalf("store.SetLogin password: %v", err)
	}
}

// seedOff stores the login mode "off".
func (r *authRig) seedOff() {
	r.t.Helper()
	if err := r.st.SetLogin(r.t.Context(), store.LoginSettings{Mode: store.LoginOff}); err != nil {
		r.t.Fatalf("store.SetLogin off: %v", err)
	}
}

// addServer stores one server, which closes the first-run setup.
func (r *authRig) addServer() {
	r.t.Helper()
	_, err := r.st.CreateServer(r.t.Context(), store.ServerInput{
		Name: "Primary", Host: "news.example.invalid", Port: 563, TLS: true,
		Connections: 1, Priority: 0, Enabled: true,
	})
	if err != nil {
		r.t.Fatalf("store.CreateServer: %v", err)
	}
}

// stored returns the login in the store.
func (r *authRig) stored() store.LoginSettings {
	r.t.Helper()
	l, err := r.st.Login(r.t.Context())
	if err != nil {
		r.t.Fatalf("store.Login: %v", err)
	}
	return l
}

// seed puts the rig into the named mode: "unset" (nothing stored),
// "password" (loginUser with loginPass) or "off".
func (r *authRig) seed(mode string) {
	r.t.Helper()
	switch mode {
	case "unset":
	case "password":
		r.seedPassword(loginUser, loginPass)
	case "off":
		r.seedOff()
	default:
		r.t.Fatalf("unknown mode %q", mode)
	}
}

func mustJSON(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(raw)
}

// credsBody is the body of POST /api/session with a user name and password.
func credsBody(user, password string) string {
	return mustJSON(map[string]string{"username": user, "password": password})
}

// loginInput is the body of PUT /api/settings/login and POST /api/setup/login.
func loginInput(mode, user, password string) string {
	return mustJSON(map[string]string{"mode": mode, "username": user, "password": password})
}

// wantFreshCookie checks that rec carries a session cookie with the
// documented flags and a v2 value that is valid under the rig's current
// secret, and returns its value.
func (r *authRig) wantFreshCookie(rec *httptest.ResponseRecorder, overTLS bool) string {
	r.t.Helper()
	res := rec.Result()
	if n := len(res.Header.Values("Set-Cookie")); n != 1 {
		r.t.Fatalf("%d Set-Cookie headers, want 1", n)
	}
	c := sessionCookieOf(res)
	if c == nil {
		r.t.Fatalf("no %s cookie in %q", sessionCookieName, res.Header.Values("Set-Cookie"))
	}
	if c.Path != "/api" || c.Domain != "" || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode ||
		c.MaxAge != sessionMaxAge || c.Secure != overTLS {
		r.t.Errorf("cookie flags = Path %q Domain %q HttpOnly %v SameSite %v Max-Age %d Secure %v, "+
			"want Path /api, no Domain, HttpOnly, Strict, Max-Age %d, Secure %v",
			c.Path, c.Domain, c.HttpOnly, c.SameSite, c.MaxAge, c.Secure, sessionMaxAge, overTLS)
	}
	parts := strings.Split(c.Value, ".")
	if len(parts) != 3 || parts[0] != "v2" {
		r.t.Fatalf("cookie value %q is not v2.<issued>.<mac>", c.Value)
	}
	if want := mintCookieAt(r.secret(), r.key, parts[1]); c.Value != want {
		r.t.Errorf("cookie value = %q, want %q", c.Value, want)
	}
	return c.Value
}

// wantSession fails unless GET /api/session without the header answers want
// for the given cookie.
func (r *authRig) wantSession(cookie string, want int) {
	r.t.Helper()
	rec := r.do(sessionReq{method: http.MethodGet, path: "/api/session", cookie: cookie})
	if rec.Code != want {
		r.t.Fatalf("GET /api/session with cookie %q: status = %d, want %d (body %q)", cookie, rec.Code, want, rec.Body.String())
	}
}

// loginSettings decodes a LoginSettings body and checks its keys.
func loginSettingsOf(t *testing.T, rec *httptest.ResponseRecorder) loginSettingsDTO {
	t.Helper()
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	var raw map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatalf("body %q is not a JSON object: %v", rec.Body.String(), err)
	}
	assertKeys(t, "LoginSettings", raw, "mode", "username")
	if len(raw) != 2 {
		t.Errorf("LoginSettings has keys %v, want only mode and username", keysOf(raw))
	}
	var out loginSettingsDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode LoginSettings: %v", err)
	}
	return out
}

func mustAtoi(t *testing.T, s string) int64 {
	t.Helper()
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		t.Fatalf("%q is not a number: %v", s, err)
	}
	return n
}

// repeat returns n copies of s.
func repeat(s string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = s
	}
	return out
}
