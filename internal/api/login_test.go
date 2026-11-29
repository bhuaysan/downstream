package api

// Tests for POST /api/session with a user name and password, the API key
// fallback and the failed-login limit (docs/api.md "Session", login.go,
// docs/ui-integration.md "M8").
//
// Every case builds its own router, so the limiter (one per NewRouter) never
// leaks between cases.

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func postSession(r *authRig, body string) *httptest.ResponseRecorder {
	r.t.Helper()
	return r.do(sessionReq{method: http.MethodPost, path: "/api/session", body: body})
}

// docs/api.md "Session": user name and password work in mode password only;
// the API key works in every mode; neither or both is 400.
func TestSessionLogin(t *testing.T) {
	tests := []struct {
		name string
		mode string // unset, password or off
		body string
		want int
		msg  string // expected error text; empty for 204
	}{
		// --- user name and password, mode password
		{name: "password: right pair", mode: "password", body: credsBody(loginUser, loginPass), want: http.StatusNoContent},
		// api.md: "The user name is compared exactly (after trimming)".
		{name: "password: user name is trimmed", mode: "password", body: credsBody("  "+loginUser+"\t ", loginPass), want: http.StatusNoContent},
		{name: "password: user name in other case", mode: "password", body: credsBody("Alice", loginPass), want: http.StatusUnauthorized, msg: msgLoginWrongPassword},
		{name: "password: prefix of the user name", mode: "password", body: credsBody("alic", loginPass), want: http.StatusUnauthorized, msg: msgLoginWrongPassword},
		{name: "password: wrong password", mode: "password", body: credsBody(loginUser, "wrong horse battery"), want: http.StatusUnauthorized, msg: msgLoginWrongPassword},
		{name: "password: unknown user", mode: "password", body: credsBody("mallory", loginPass), want: http.StatusUnauthorized, msg: msgLoginWrongPassword},
		// The password is not trimmed.
		{name: "password: password with a leading space", mode: "password", body: credsBody(loginUser, " "+loginPass), want: http.StatusUnauthorized, msg: msgLoginWrongPassword},
		{name: "password: password with a trailing space", mode: "password", body: credsBody(loginUser, loginPass+" "), want: http.StatusUnauthorized, msg: msgLoginWrongPassword},
		{name: "password: password in other case", mode: "password", body: credsBody(loginUser, strings.ToUpper(loginPass)), want: http.StatusUnauthorized, msg: msgLoginWrongPassword},
		{name: "password: right password for the wrong user and the wrong password for the right one", mode: "password", body: credsBody("bob", "wrong horse battery"), want: http.StatusUnauthorized, msg: msgLoginWrongPassword},
		// The user name is never a password and the API key is not a password.
		{name: "password: API key as password", mode: "password", body: credsBody(loginUser, testKey), want: http.StatusUnauthorized, msg: msgLoginWrongPassword},

		// --- the API key works in every mode
		{name: "password: API key", mode: "password", body: loginBody(testKey), want: http.StatusNoContent},
		{name: "unset: API key", mode: "unset", body: loginBody(testKey), want: http.StatusNoContent},
		{name: "off: API key", mode: "off", body: loginBody(testKey), want: http.StatusNoContent},
		{name: "password: wrong API key", mode: "password", body: loginBody("test.key.api.0002"), want: http.StatusUnauthorized, msg: loginRejectedMessage},
		{name: "unset: wrong API key", mode: "unset", body: loginBody("test.key.api.0002"), want: http.StatusUnauthorized, msg: loginRejectedMessage},
		{name: "off: wrong API key", mode: "off", body: loginBody("test.key.api.0002"), want: http.StatusUnauthorized, msg: loginRejectedMessage},
		{name: "password: API key with a trailing space", mode: "password", body: loginBody(testKey + " "), want: http.StatusUnauthorized, msg: loginRejectedMessage},
		{name: "password: the password as API key", mode: "password", body: loginBody(loginPass), want: http.StatusUnauthorized, msg: loginRejectedMessage},

		// --- user name and password only work in mode password
		{name: "unset: right-looking pair", mode: "unset", body: credsBody(loginUser, loginPass), want: http.StatusUnauthorized, msg: msgLoginWrongPassword},
		{name: "off: right-looking pair", mode: "off", body: credsBody(loginUser, loginPass), want: http.StatusUnauthorized, msg: msgLoginWrongPassword},
		{name: "unset: empty user name with a password", mode: "unset", body: credsBody("", loginPass), want: http.StatusUnauthorized, msg: msgLoginWrongPassword},

		// --- neither or both kinds: 400 "Send a user name and password, or the API key."
		{name: "password: empty object", mode: "password", body: `{}`, want: http.StatusBadRequest, msg: msgLoginBadBody},
		{name: "unset: empty object", mode: "unset", body: `{}`, want: http.StatusBadRequest, msg: msgLoginBadBody},
		{name: "off: empty object", mode: "off", body: `{}`, want: http.StatusBadRequest, msg: msgLoginBadBody},
		{name: "password: empty strings", mode: "password", body: `{"username":"","password":"","apiKey":""}`, want: http.StatusBadRequest, msg: msgLoginBadBody},
		{name: "password: nulls", mode: "password", body: `{"username":null,"password":null,"apiKey":null}`, want: http.StatusBadRequest, msg: msgLoginBadBody},
		{name: "password: unknown fields only", mode: "password", body: `{"user":"alice","pass":"x"}`, want: http.StatusBadRequest, msg: msgLoginBadBody},
		{name: "password: both, all right", mode: "password", body: `{"username":"` + loginUser + `","password":"` + loginPass + `","apiKey":"` + testKey + `"}`, want: http.StatusBadRequest, msg: msgLoginBadBody},
		{name: "password: both, pair wrong", mode: "password", body: `{"username":"x","password":"y","apiKey":"` + testKey + `"}`, want: http.StatusBadRequest, msg: msgLoginBadBody},
		{name: "off: both", mode: "off", body: `{"username":"x","password":"y","apiKey":"` + testKey + `"}`, want: http.StatusBadRequest, msg: msgLoginBadBody},

		// --- bad JSON
		{name: "not json", mode: "password", body: `username=alice`, want: http.StatusBadRequest},
		{name: "truncated json", mode: "password", body: `{"username":"al`, want: http.StatusBadRequest},
		{name: "json array", mode: "password", body: `[]`, want: http.StatusBadRequest},
		{name: "wrong type", mode: "password", body: `{"username":5,"password":true}`, want: http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rig := newAuthRig(t, testKey, io.Discard)
			rig.seed(tt.mode)
			rec := postSession(rig, tt.body)
			if tt.want != http.StatusNoContent {
				wantJSONError(t, rec, tt.want, tt.msg)
				wantNoSessionCookie(t, rec)
				return
			}
			if rec.Code != http.StatusNoContent {
				t.Fatalf("status = %d, want 204 (body %q)", rec.Code, rec.Body.String())
			}
			if rec.Body.Len() != 0 {
				t.Errorf("body = %q, want empty", rec.Body.String())
			}
			cookie := rig.wantFreshCookie(rec, false)
			// The cookie authenticates without the header, in modes that need auth.
			if tt.mode != "off" {
				rig.wantSession(cookie, http.StatusNoContent)
				rig.wantSession("", http.StatusUnauthorized)
			}
		})
	}
}

// The cookie flags and Secure over TLS, for a user name login.
func TestSessionLoginCookieFlags(t *testing.T) {
	for _, overTLS := range []bool{false, true} {
		name := "plain http"
		if overTLS {
			name = "tls"
		}
		t.Run(name, func(t *testing.T) {
			rig := newAuthRig(t, testKey, io.Discard)
			rig.seedPassword(loginUser, loginPass)
			before := time.Now().Unix()
			rec := rig.do(sessionReq{method: http.MethodPost, path: "/api/session", body: credsBody(loginUser, loginPass), tls: overTLS})
			after := time.Now().Unix()
			if rec.Code != http.StatusNoContent {
				t.Fatalf("status = %d, want 204 (body %q)", rec.Code, rec.Body.String())
			}
			value := rig.wantFreshCookie(rec, overTLS)
			parts := strings.Split(value, ".")
			issued := mustAtoi(t, parts[1])
			if issued < before-5 || issued > after+5 {
				t.Errorf("issued = %d, want within 5s of now (%d..%d)", issued, before, after)
			}
			for name, secret := range map[string]string{"the password": loginPass, "the API key": testKey, "the session secret": rig.secret(), "the user name": loginUser} {
				if strings.Contains(value, secret) {
					t.Errorf("cookie value %q contains %s", value, name)
				}
			}
		})
	}
}

// A successful password login does not touch the stored login or the secret.
func TestSessionLoginKeepsStoredLogin(t *testing.T) {
	rig := newAuthRig(t, testKey, io.Discard)
	rig.seedPassword(loginUser, loginPass)
	before, secret := rig.stored(), rig.secret()
	if rec := postSession(rig, credsBody(loginUser, loginPass)); rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", rec.Code)
	}
	if rec := postSession(rig, loginBody(testKey)); rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", rec.Code)
	}
	if after := rig.stored(); after != before {
		t.Errorf("stored login changed: %+v -> %+v", before, after)
	}
	if got := rig.secret(); got != secret {
		t.Errorf("session secret changed by a login")
	}
	// Two logins in the same second give a cookie that works either way.
	c1 := rig.wantFreshCookie(postSession(rig, credsBody(loginUser, loginPass)), false)
	rig.wantSession(c1, http.StatusNoContent)
}

// Cookies minted by an earlier login stay valid after a restart: the router
// is stateless, only the store counts.
func TestSessionCookieSurvivesRestart(t *testing.T) {
	rig := newAuthRig(t, testKey, io.Discard)
	rig.seedPassword(loginUser, loginPass)
	cookie := rig.wantFreshCookie(postSession(rig, credsBody(loginUser, loginPass)), false)

	restarted := newRouterOn(rig.st, testKey, io.Discard)
	rec := sessionServe(restarted, sessionReq{method: http.MethodGet, path: "/api/session", cookie: cookie})
	if rec.Code != http.StatusNoContent {
		t.Errorf("status = %d, want 204 for a cookie from before the restart", rec.Code)
	}
}

// ---------------------------------------------------------------------------
// Failed-login limit.

// docs/api.md "Session": after 10 failed logins within one minute, further
// POST /api/session requests are 429 until the oldest failure is a minute
// old. login.go: "Every 401 counts as a failure ... while the limiter is
// full the answer is 429 without checking anything."
func TestSessionLoginLimit(t *testing.T) {
	wrongPass := credsBody(loginUser, "wrong horse battery")
	wrongKey := loginBody("test.key.api.0002")
	right := credsBody(loginUser, loginPass)
	rightKey := loginBody(testKey)

	tests := []struct {
		name     string
		mode     string
		failures []string // bodies sent first; each must be 401
		then     string   // body sent after them
		want     int
	}{
		{name: "nine failures leave the right password working", mode: "password", failures: repeat(wrongPass, 9), then: right, want: http.StatusNoContent},
		{name: "ten failures block the right password", mode: "password", failures: repeat(wrongPass, 10), then: right, want: http.StatusTooManyRequests},
		{name: "ten failures block the right API key", mode: "password", failures: repeat(wrongPass, 10), then: rightKey, want: http.StatusTooManyRequests},
		{name: "ten failures block a wrong password too", mode: "password", failures: repeat(wrongPass, 10), then: wrongPass, want: http.StatusTooManyRequests},
		{name: "ten wrong keys block", mode: "password", failures: repeat(wrongKey, 10), then: right, want: http.StatusTooManyRequests},
		// Wrong passwords and wrong keys share one counter.
		{name: "five wrong passwords and five wrong keys block", mode: "password", failures: append(repeat(wrongPass, 5), repeat(wrongKey, 5)...), then: right, want: http.StatusTooManyRequests},
		{name: "ten failures in mode unset block", mode: "unset", failures: repeat(wrongKey, 10), then: rightKey, want: http.StatusTooManyRequests},
		{name: "ten password attempts in mode off block", mode: "off", failures: repeat(right, 10), then: rightKey, want: http.StatusTooManyRequests},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rig := newAuthRig(t, testKey, io.Discard)
			rig.seed(tt.mode)
			for i, body := range tt.failures {
				rec := postSession(rig, body)
				if rec.Code != http.StatusUnauthorized {
					t.Fatalf("failure %d: status = %d, want 401 (body %q)", i+1, rec.Code, rec.Body.String())
				}
			}
			rec := postSession(rig, tt.then)
			if rec.Code != tt.want {
				t.Fatalf("status = %d, want %d (body %q)", rec.Code, tt.want, rec.Body.String())
			}
			if tt.want == http.StatusTooManyRequests {
				wantJSONError(t, rec, http.StatusTooManyRequests, msgLoginTooMany)
				wantNoSessionCookie(t, rec)
			}
		})
	}
}

// The tenth failure itself is still a 401; only the request after it is 429.
// A 429 stays 429 (it is no new failure but does not free the limiter).
func TestSessionLoginLimitSequence(t *testing.T) {
	rig := newAuthRig(t, testKey, io.Discard)
	rig.seedPassword(loginUser, loginPass)
	wrong := credsBody(loginUser, "wrong horse battery")
	for i := 1; i <= 10; i++ {
		wantJSONError(t, postSession(rig, wrong), http.StatusUnauthorized, msgLoginWrongPassword)
	}
	for i := 11; i <= 14; i++ {
		wantJSONError(t, postSession(rig, wrong), http.StatusTooManyRequests, msgLoginTooMany)
	}
	wantJSONError(t, postSession(rig, credsBody(loginUser, loginPass)), http.StatusTooManyRequests, msgLoginTooMany)
	wantJSONError(t, postSession(rig, loginBody(testKey)), http.StatusTooManyRequests, msgLoginTooMany)
	// M10 decision (ROADMAP, 2026-11-29): the body is read and its shape is
	// checked BEFORE the limiter is asked, so a slow client cannot hold a
	// limiter slot while it stalls. A malformed body is therefore 400 even
	// while the limiter is full; only a well-formed login gets 429 (the cases
	// above). See login_body_deadline_test.go.
	wantJSONError(t, postSession(rig, `not json`), http.StatusBadRequest, "")
}

// Only failed logins count: successes, bad bodies and other requests do not
// add to the counter, and a success does not reset it.
func TestSessionLoginLimitCountsOnlyFailures(t *testing.T) {
	t.Run("successes and bad bodies do not count", func(t *testing.T) {
		rig := newAuthRig(t, testKey, io.Discard)
		rig.seedPassword(loginUser, loginPass)
		for range 15 {
			if rec := postSession(rig, credsBody(loginUser, loginPass)); rec.Code != http.StatusNoContent {
				t.Fatalf("successful login: status = %d, want 204", rec.Code)
			}
			if rec := postSession(rig, `{}`); rec.Code != http.StatusBadRequest {
				t.Fatalf("empty body: status = %d, want 400", rec.Code)
			}
			if rec := postSession(rig, `not json`); rec.Code != http.StatusBadRequest {
				t.Fatalf("bad json: status = %d, want 400", rec.Code)
			}
		}
		if rec := postSession(rig, credsBody(loginUser, loginPass)); rec.Code != http.StatusNoContent {
			t.Errorf("login after 45 non-failures: status = %d, want 204", rec.Code)
		}
	})

	t.Run("a success does not reset the failures", func(t *testing.T) {
		rig := newAuthRig(t, testKey, io.Discard)
		rig.seedPassword(loginUser, loginPass)
		wrong := credsBody(loginUser, "wrong horse battery")
		for range 9 {
			postSession(rig, wrong)
		}
		if rec := postSession(rig, credsBody(loginUser, loginPass)); rec.Code != http.StatusNoContent {
			t.Fatalf("login after 9 failures: status = %d, want 204", rec.Code)
		}
		wantJSONError(t, postSession(rig, wrong), http.StatusUnauthorized, msgLoginWrongPassword) // the 10th
		wantJSONError(t, postSession(rig, credsBody(loginUser, loginPass)), http.StatusTooManyRequests, msgLoginTooMany)
	})

	t.Run("failed header auth on other routes does not count", func(t *testing.T) {
		rig := newAuthRig(t, testKey, io.Discard)
		rig.seedPassword(loginUser, loginPass)
		for range 15 {
			if rec := rig.do(sessionReq{method: http.MethodGet, path: "/api/session", apiKey: "wrong"}); rec.Code != http.StatusUnauthorized {
				t.Fatalf("GET /api/session with a wrong key: status = %d, want 401", rec.Code)
			}
		}
		if rec := postSession(rig, credsBody(loginUser, loginPass)); rec.Code != http.StatusNoContent {
			t.Errorf("login after 15 wrong-header requests: status = %d, want 204", rec.Code)
		}
	})
}

// The limit is for POST /api/session only: a full limiter does not lock out
// header clients, cookies, logout or the other open routes.
func TestSessionLoginLimitOnlyBlocksLogin(t *testing.T) {
	rig := newAuthRig(t, testKey, io.Discard)
	rig.seedPassword(loginUser, loginPass)
	cookie := rig.cookie(time.Now())
	wrong := credsBody(loginUser, "wrong horse battery")
	for range 10 {
		postSession(rig, wrong)
	}
	wantJSONError(t, postSession(rig, credsBody(loginUser, loginPass)), http.StatusTooManyRequests, msgLoginTooMany)

	tests := []struct {
		name string
		req  sessionReq
		want int
	}{
		{name: "header client", req: sessionReq{method: http.MethodGet, path: "/api/tools", apiKey: testKey}, want: http.StatusOK},
		{name: "cookie", req: sessionReq{method: http.MethodGet, path: "/api/session", cookie: cookie}, want: http.StatusNoContent},
		{name: "logout", req: sessionReq{method: http.MethodDelete, path: "/api/session"}, want: http.StatusNoContent},
		{name: "auth info", req: sessionReq{method: http.MethodGet, path: "/api/auth"}, want: http.StatusOK},
		{name: "health", req: sessionReq{method: http.MethodGet, path: "/api/health"}, want: http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if rec := rig.do(tt.req); rec.Code != tt.want {
				t.Errorf("status = %d, want %d", rec.Code, tt.want)
			}
		})
	}
}

// The limit is per router (the daemon), not per client address or header.
func TestSessionLoginLimitIsGlobal(t *testing.T) {
	rig := newAuthRig(t, testKey, io.Discard)
	rig.seedPassword(loginUser, loginPass)
	wrong := credsBody(loginUser, "wrong horse battery")
	for i := range 10 {
		req := sessionReq{method: http.MethodPost, path: "/api/session", body: wrong}
		req.header = map[string]string{"X-Forwarded-For": "10.0.0." + strconv.Itoa(i+1)}
		if rec := rig.do(req); rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: status = %d, want 401", i+1, rec.Code)
		}
	}
	req := sessionReq{method: http.MethodPost, path: "/api/session", body: credsBody(loginUser, loginPass), header: map[string]string{"X-Forwarded-For": "192.0.2.77"}}
	wantJSONError(t, rig.do(req), http.StatusTooManyRequests, msgLoginTooMany)

	// A second router (as a separate NewRouter) has its own limiter.
	other := newRouterOn(rig.st, testKey, io.Discard)
	rec := sessionServe(other, sessionReq{method: http.MethodPost, path: "/api/session", body: credsBody(loginUser, loginPass)})
	if rec.Code != http.StatusNoContent {
		t.Errorf("a fresh router: status = %d, want 204 (the limiter belongs to the router)", rec.Code)
	}
}
