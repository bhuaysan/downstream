package api

// Tests for requireAuth with the login modes (docs/api.md "Conventions"
// Authentication, "Session"; docs/ui-integration.md "M8") and for GET
// /api/auth.

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// docs/api.md "Authentication": a present X-Api-Key decides alone in every
// mode; without it the login mode and then the cookie decide. Mode off lets
// requests without the header through; unset and password need a valid v2
// cookie.
func TestRequireAuthModes(t *testing.T) {
	now := time.Now()
	// Every scenario is tried on three routes behind auth. The status is
	// that of the route when auth lets the request through.
	routes := []struct {
		path string
		pass int
	}{
		{path: "/api/session", pass: http.StatusNoContent},
		{path: "/api/tools", pass: http.StatusOK},
		// Unknown routes need the same auth: 401 without it, 404 with it.
		{path: "/api/no-such-route", pass: http.StatusNotFound},
	}
	// cookie returns the cookie of a scenario once the rig is seeded.
	type scenario struct {
		name   string
		header *string // X-Api-Key; nil leaves it out
		cookie func(r *authRig) string
		// pass says whether the request gets through in the mode.
		pass map[string]bool
	}
	ptr := func(s string) *string { return &s }
	valid := func(r *authRig) string { return r.cookie(now) }
	scenarios := []scenario{
		{
			name: "no credentials",
			pass: map[string]bool{"unset": false, "password": false, "off": true},
		},
		{
			name:   "right header",
			header: ptr(testKey), pass: map[string]bool{"unset": true, "password": true, "off": true},
		},
		{
			// api.md: wrong header is 401 "even when ... the login is off".
			name: "wrong header", header: ptr("test.key.api.0002"),
			pass: map[string]bool{"unset": false, "password": false, "off": false},
		},
		{
			name: "empty header", header: ptr(""),
			pass: map[string]bool{"unset": false, "password": false, "off": false},
		},
		{
			name: "right header with trailing space", header: ptr(testKey + " "),
			pass: map[string]bool{"unset": false, "password": false, "off": false},
		},
		{
			name: "valid cookie", cookie: valid,
			pass: map[string]bool{"unset": true, "password": true, "off": true},
		},
		{
			name: "right header and valid cookie", header: ptr(testKey), cookie: valid,
			pass: map[string]bool{"unset": true, "password": true, "off": true},
		},
		{
			// A wrong header never falls back to the cookie, and not to
			// "login is off" either.
			name: "wrong header and valid cookie", header: ptr("test.key.api.0002"), cookie: valid,
			pass: map[string]bool{"unset": false, "password": false, "off": false},
		},
		{
			name: "empty header and valid cookie", header: ptr(""), cookie: valid,
			pass: map[string]bool{"unset": false, "password": false, "off": false},
		},
		{
			name: "right header and garbage cookie", header: ptr(testKey), cookie: func(*authRig) string { return "garbage" },
			pass: map[string]bool{"unset": true, "password": true, "off": true},
		},
		{
			name: "garbage cookie", cookie: func(*authRig) string { return "garbage" },
			pass: map[string]bool{"unset": false, "password": false, "off": true},
		},
		{
			name: "expired cookie", cookie: func(r *authRig) string { return r.cookie(now.Add(-31 * 24 * time.Hour)) },
			pass: map[string]bool{"unset": false, "password": false, "off": true},
		},
		{
			name: "cookie from the future", cookie: func(r *authRig) string { return r.cookie(now.Add(10 * time.Minute)) },
			pass: map[string]bool{"unset": false, "password": false, "off": true},
		},
		{
			name: "cookie of another API key", cookie: func(r *authRig) string { return mintCookie(r.secret(), "test.key.api.0002", now) },
			pass: map[string]bool{"unset": false, "password": false, "off": true},
		},
		{
			name: "cookie of another session secret", cookie: func(r *authRig) string {
				return mintCookie(strings.Repeat("0", 64), r.key, now)
			},
			pass: map[string]bool{"unset": false, "password": false, "off": true},
		},
		{
			// M8: v1 cookies are no longer valid.
			name: "v1 cookie", cookie: func(r *authRig) string { return mintCookieV1(r.key, now) },
			pass: map[string]bool{"unset": false, "password": false, "off": true},
		},
	}

	for _, mode := range []string{"unset", "password", "off"} {
		for _, sc := range scenarios {
			for _, rt := range routes {
				t.Run(mode+"/"+sc.name+"/"+rt.path, func(t *testing.T) {
					rig := newAuthRig(t, testKey, io.Discard)
					rig.seed(mode)
					req := sessionReq{method: http.MethodGet, path: rt.path}
					if sc.header != nil {
						req.header = map[string]string{"X-Api-Key": *sc.header}
					}
					if sc.cookie != nil {
						req.cookie = sc.cookie(rig)
					}
					rec := rig.do(req)
					if sc.pass[mode] {
						if rec.Code != rt.pass {
							t.Fatalf("status = %d, want %d (body %q)", rec.Code, rt.pass, rec.Body.String())
						}
						return
					}
					wantJSONError(t, rec, http.StatusUnauthorized, authErrorMessage)
				})
			}
		}
	}
}

// docs/api.md "Session": "GET /api/session answers 204 or 401 (always 204 in
// mode off)".
func TestGetSessionInModeOff(t *testing.T) {
	rig := newAuthRig(t, testKey, io.Discard)
	rig.seedOff()
	rec := rig.do(sessionReq{method: http.MethodGet, path: "/api/session"})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204 (body %q)", rec.Code, rec.Body.String())
	}
	if rec.Body.Len() != 0 {
		t.Errorf("body = %q, want empty", rec.Body.String())
	}
}

// api.md "Authentication": the open routes stay open in every mode, and
// logout needs no auth.
func TestOpenRoutesNeedNoAuthInAnyMode(t *testing.T) {
	for _, mode := range []string{"unset", "password", "off"} {
		t.Run(mode, func(t *testing.T) {
			rig := newAuthRig(t, testKey, io.Discard)
			rig.seed(mode)
			for _, tt := range []struct {
				method, path string
				want         int
			}{
				{http.MethodGet, "/api/health", http.StatusOK},
				{http.MethodGet, "/api/auth", http.StatusOK},
				{http.MethodDelete, "/api/session", http.StatusNoContent},
			} {
				rec := rig.do(sessionReq{method: tt.method, path: tt.path})
				if rec.Code != tt.want {
					t.Errorf("%s %s: status = %d, want %d", tt.method, tt.path, rec.Code, tt.want)
				}
			}
		})
	}
}

// api.md "Authentication": the login settings are behind auth like every
// other route; in mode off they pass without the header.
func TestLoginSettingsRouteIsBehindAuth(t *testing.T) {
	tests := []struct {
		mode string
		req  sessionReq
		want int
	}{
		{mode: "password", req: sessionReq{method: http.MethodGet, path: "/api/settings/login"}, want: http.StatusUnauthorized},
		{mode: "unset", req: sessionReq{method: http.MethodGet, path: "/api/settings/login"}, want: http.StatusUnauthorized},
		{mode: "password", req: sessionReq{method: http.MethodGet, path: "/api/settings/login", apiKey: "wrong"}, want: http.StatusUnauthorized},
		{mode: "off", req: sessionReq{method: http.MethodGet, path: "/api/settings/login"}, want: http.StatusOK},
		{mode: "off", req: sessionReq{method: http.MethodGet, path: "/api/settings/login", apiKey: "wrong"}, want: http.StatusUnauthorized},
		{mode: "password", req: sessionReq{method: http.MethodPut, path: "/api/settings/login", body: loginInput("off", "", "")}, want: http.StatusUnauthorized},
		{mode: "unset", req: sessionReq{method: http.MethodPut, path: "/api/settings/login", body: loginInput("off", "", "")}, want: http.StatusUnauthorized},
	}
	for _, tt := range tests {
		name := tt.mode + " " + tt.req.method
		if tt.req.apiKey != "" {
			name += " wrong header"
		}
		t.Run(name, func(t *testing.T) {
			rig := newAuthRig(t, testKey, io.Discard)
			rig.seed(tt.mode)
			before := rig.stored()
			rec := rig.do(tt.req)
			if rec.Code != tt.want {
				t.Fatalf("status = %d, want %d (body %q)", rec.Code, tt.want, rec.Body.String())
			}
			if tt.want == http.StatusUnauthorized {
				wantJSONError(t, rec, http.StatusUnauthorized, authErrorMessage)
				wantNoSessionCookie(t, rec)
				if after := rig.stored(); after != before {
					t.Errorf("an unauthorized request changed the stored login: %+v -> %+v", before, after)
				}
			}
		})
	}
}

// ---------------------------------------------------------------------------
// GET /api/auth.

// api.md "Login": AuthInfo is {"mode": ...} from GET /api/auth without auth.
// Mode: the stored one; with nothing stored "setup" when no server exists,
// else "apikey" (login.go).
func TestGetAuthMode(t *testing.T) {
	tests := []struct {
		name   string
		setup  func(r *authRig)
		header string
		want   string
	}{
		{name: "empty store is setup", setup: func(*authRig) {}, want: "setup"},
		{name: "server and nothing stored is apikey", setup: func(r *authRig) { r.addServer() }, want: "apikey"},
		{name: "password stored", setup: func(r *authRig) { r.seedPassword(loginUser, loginPass) }, want: "password"},
		{name: "off stored", setup: func(r *authRig) { r.seedOff() }, want: "off"},
		// A stored login wins over the server check.
		{name: "password stored and server exists", setup: func(r *authRig) { r.seedPassword(loginUser, loginPass); r.addServer() }, want: "password"},
		{name: "off stored and server exists", setup: func(r *authRig) { r.seedOff(); r.addServer() }, want: "off"},
		// Setup with a login stored is no longer setup, even without a server.
		{name: "password stored without server is not setup", setup: func(r *authRig) { r.seedPassword(loginUser, loginPass) }, want: "password"},
		// The route is open: a wrong key does not matter.
		{name: "wrong header is ignored", setup: func(*authRig) {}, header: "wrong", want: "setup"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rig := newAuthRig(t, testKey, io.Discard)
			tt.setup(rig)
			req := sessionReq{method: http.MethodGet, path: "/api/auth"}
			if tt.header != "" {
				req.apiKey = tt.header
			}
			rec := rig.do(req)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
			}
			if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
				t.Errorf("Content-Type = %q, want application/json", ct)
			}
			var raw map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
				t.Fatalf("body %q: %v", rec.Body.String(), err)
			}
			assertKeys(t, "AuthInfo", raw, "mode")
			if len(raw) != 1 {
				t.Errorf("AuthInfo has keys %v, want only mode", keysOf(raw))
			}
			if got, _ := raw["mode"].(string); got != tt.want {
				t.Errorf("mode = %q, want %q", got, tt.want)
			}
			wantNoSessionCookie(t, rec)
		})
	}
}

// The mode follows the store at every request: a server added later closes
// the setup, a login saved later wins.
func TestGetAuthFollowsTheStore(t *testing.T) {
	rig := newAuthRig(t, testKey, io.Discard)
	want := func(mode string) {
		t.Helper()
		rec := rig.do(sessionReq{method: http.MethodGet, path: "/api/auth"})
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"mode":"`+mode+`"`) {
			t.Fatalf("GET /api/auth = %d %q, want mode %q", rec.Code, rec.Body.String(), mode)
		}
	}
	want("setup")
	rig.addServer()
	want("apikey")
	rig.seedPassword(loginUser, loginPass)
	want("password")
	rig.seedOff()
	want("off")
}
