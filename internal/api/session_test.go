package api

// Tests for the browser session (docs/ui-integration.md "Browser auth",
// docs/api.md "Session"): the cookie value, POST/GET/DELETE /api/session,
// the requireAuth middleware and the origin check around /api.
//
// The expected cookie values are computed here with crypto/hmac, not with
// production helpers: the test is the specification of the format. Since M8
// the cookie is v2 and keyed with session secret + API key (ui-integration.md
// "M8: user name and password"); the secret comes from the router's store.

import (
	"bufio"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	sessionCookieName = "downstream_session"
	sessionMaxAge     = 30 * 24 * 60 * 60 // 2592000 s, ui-integration.md "Cookie"
	authErrorMessage  = "missing or invalid API key"
	loginErrorMessage = "That API key is not right. It is in the file api_key in Downstream's data folder, or api_key in config.yaml."
)

// mintCookie builds the v2 cookie value for secret and key issued at the
// given time (ui-integration.md "M8", Cookie v2):
//
//	v2.<issued unix seconds>.<base64url(HMAC-SHA256(key = secret + key, "downstream session v2|" + issued))>
//
// Assumption (ui-integration.md only says "base64url"): the MAC is encoded
// with base64.RawURLEncoding, that is without "=" padding, so the value is a
// legal cookie value without quoting.
func mintCookie(secret, key string, issued time.Time) string {
	return mintCookieAt(secret, key, strconv.FormatInt(issued.Unix(), 10))
}

func mintCookieAt(secret, key, issued string) string {
	mac := hmac.New(sha256.New, []byte(secret+key))
	mac.Write([]byte("downstream session v2|" + issued))
	return "v2." + issued + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// mintCookieV1 builds the cookie value of M5 to M7, which M8 no longer
// accepts: v1.<issued>.<base64url(HMAC-SHA256(API key, "downstream session v1|" + issued))>.
func mintCookieV1(key string, issued time.Time) string {
	stamp := strconv.FormatInt(issued.Unix(), 10)
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte("downstream session v1|" + stamp))
	return "v1." + stamp + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// sessionReq describes a request; the zero value of a field leaves it out.
type sessionReq struct {
	method string
	path   string
	body   string
	apiKey string // X-Api-Key
	cookie string // value of downstream_session
	header map[string]string
	tls    bool
}

func (s sessionReq) build() *http.Request {
	var body io.Reader
	if s.body != "" {
		body = strings.NewReader(s.body)
	}
	req := httptest.NewRequest(s.method, s.path, body)
	if s.body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if s.apiKey != "" {
		req.Header.Set("X-Api-Key", s.apiKey)
	}
	if s.cookie != "" {
		req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: s.cookie})
	}
	for k, v := range s.header {
		req.Header.Set(k, v)
	}
	if s.tls {
		req.TLS = &tls.ConnectionState{}
	}
	return req
}

func sessionServe(h http.Handler, s sessionReq) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, s.build())
	return rec
}

func loginBody(key string) string {
	raw, err := json.Marshal(map[string]string{"apiKey": key})
	if err != nil {
		panic(err)
	}
	return string(raw)
}

func sessionCookieOf(res *http.Response) *http.Cookie {
	for _, c := range res.Cookies() {
		if c.Name == sessionCookieName {
			return c
		}
	}
	return nil
}

// wantJSONError fails unless rec is a JSON {"error": msg} with the status.
// An empty msg only requires a non-empty message.
func wantJSONError(t *testing.T, rec *httptest.ResponseRecorder, status int, msg string) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d (body %q)", rec.Code, status, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	var body struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Error == "" {
		t.Fatalf("body %q is not {\"error\": ...}: %v", rec.Body.String(), err)
	}
	if msg != "" && body.Error != msg {
		t.Errorf("error = %q, want %q", body.Error, msg)
	}
}

func wantNoSessionCookie(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	if got := rec.Result().Header.Values("Set-Cookie"); len(got) != 0 {
		t.Errorf("Set-Cookie = %q, want none", got)
	}
}

// ---------------------------------------------------------------------------
// requireAuth: header, cookie and their combinations.

// ui-integration.md "Middleware": a present X-Api-Key decides alone; without
// one a valid cookie is enough; else 401.
func TestAuthHeaderAndCookieCombinations(t *testing.T) {
	const otherKey = "test.key.api.0002"
	now := time.Now()
	rig := newAuthRig(t, testKey, io.Discard)
	valid := rig.cookie(now.Add(-time.Hour))

	tests := []struct {
		name   string
		apiKey string
		cookie string
		want   int
	}{
		{name: "nothing", want: http.StatusUnauthorized},
		{name: "right header", apiKey: testKey, want: http.StatusNoContent},
		{name: "wrong header", apiKey: otherKey, want: http.StatusUnauthorized},
		{name: "valid cookie", cookie: valid, want: http.StatusNoContent},
		{name: "right header and valid cookie", apiKey: testKey, cookie: valid, want: http.StatusNoContent},
		// api.md: "a wrong one is 401 even with a valid cookie".
		{name: "wrong header and valid cookie", apiKey: otherKey, cookie: valid, want: http.StatusUnauthorized},
		// The header decides alone, so a bad cookie does not hurt a right header.
		{name: "right header and garbage cookie", apiKey: testKey, cookie: "garbage", want: http.StatusNoContent},
		{name: "right header and cookie of another key", apiKey: testKey, cookie: mintCookie(rig.secret(), otherKey, now), want: http.StatusNoContent},
		{name: "wrong header and garbage cookie", apiKey: otherKey, cookie: "garbage", want: http.StatusUnauthorized},
		{name: "cookie of another key", cookie: mintCookie(rig.secret(), otherKey, now), want: http.StatusUnauthorized},
		// M8: the cookie of M5 to M7 is no longer accepted, even under the right key.
		{name: "v1 cookie of the right key", cookie: mintCookieV1(testKey, now), want: http.StatusUnauthorized},
		// The cookie holds a MAC, never the key: the key itself is no cookie value.
		{name: "api key as cookie value", cookie: testKey, want: http.StatusUnauthorized},
	}

	h := rig.h
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := sessionServe(h, sessionReq{method: http.MethodGet, path: "/api/session", apiKey: tt.apiKey, cookie: tt.cookie})
			if rec.Code != tt.want {
				t.Fatalf("status = %d, want %d (body %q)", rec.Code, tt.want, rec.Body.String())
			}
			if tt.want == http.StatusUnauthorized {
				wantJSONError(t, rec, http.StatusUnauthorized, authErrorMessage)
			}
		})
	}
}

// api.md "Authentication": GET /api/session answers 204 for the key header
// too, so existing API clients are unaffected.
func TestGetSessionWithHeader(t *testing.T) {
	h := newTestRouter(t, io.Discard)
	rec := sessionServe(h, sessionReq{method: http.MethodGet, path: "/api/session", apiKey: testKey})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204 (body %q)", rec.Code, rec.Body.String())
	}
	if rec.Body.Len() != 0 {
		t.Errorf("body = %q, want empty", rec.Body.String())
	}
}

// The cookie is valid on every authenticated route, including the "unknown
// route" and "wrong method" handlers (which also sit behind auth).
func TestCookieOnOtherRoutes(t *testing.T) {
	rig := newAuthRig(t, testKey, io.Discard)
	h := rig.h
	cookie := rig.cookie(time.Now())
	tests := []struct {
		name   string
		method string
		path   string
		cookie string
		want   int
	}{
		{name: "unknown route with cookie", method: http.MethodGet, path: "/api/nope", cookie: cookie, want: http.StatusNotFound},
		{name: "unknown route without cookie", method: http.MethodGet, path: "/api/nope", want: http.StatusUnauthorized},
		{name: "health needs nothing", method: http.MethodGet, path: "/api/health", want: http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := sessionServe(h, sessionReq{method: tt.method, path: tt.path, cookie: tt.cookie})
			if rec.Code != tt.want {
				t.Fatalf("status = %d, want %d", rec.Code, tt.want)
			}
		})
	}
}

// A cookie alone reaches a normal authenticated route that needs the engine.
func TestCookieReachesQueue(t *testing.T) {
	env := newEnv(t, envOpts{})
	cookie := mintCookie(sessionSecret(t, env.st), testKey, time.Now())

	rec := sessionServe(env.router, sessionReq{method: http.MethodGet, path: "/api/queue", cookie: cookie})
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/queue with cookie: status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	var snap struct {
		Jobs   []any `json:"jobs"`
		Paused bool  `json:"paused"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
		t.Fatalf("queue body %q: %v", rec.Body.String(), err)
	}

	rec = sessionServe(env.router, sessionReq{method: http.MethodGet, path: "/api/queue", cookie: cookie, apiKey: "test.key.api.0002"})
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("wrong header with valid cookie: status = %d, want 401", rec.Code)
	}
}

// ---------------------------------------------------------------------------
// Cookie value: validity window and malformed values.

// ui-integration.md "Cookie": valid when the MAC matches and issued is at
// most 30 days old and at most one minute in the future. The boundaries are
// tested with margins so the test does not depend on the clock tick.
func TestSessionCookieValidity(t *testing.T) {
	now := time.Now()
	day := 24 * time.Hour
	rig := newAuthRig(t, testKey, io.Discard)
	secret := rig.secret()
	validMAC := func(issued time.Time) string { return mintCookie(secret, testKey, issued) }
	// macOf signs msg with hmacKey and builds a v2 value for issued.
	macOf := func(hmacKey, msg, issued string) string {
		mac := hmac.New(sha256.New, []byte(hmacKey))
		mac.Write([]byte(msg))
		return "v2." + issued + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	}
	stamp := strconv.FormatInt(now.Unix(), 10)
	wrongMsg := func() string {
		// MAC over the issued time alone, without the "downstream session v2|" prefix.
		return macOf(secret+testKey, stamp, stamp)
	}
	// A real MAC of another issued time glued to a fresh issued time.
	replay := func() string {
		old := validMAC(now.Add(-40 * day))
		mac := old[strings.LastIndex(old, ".")+1:]
		return "v2." + stamp + "." + mac
	}
	tamperFirst := func(s string) string {
		i := strings.LastIndex(s, ".") + 1
		c := byte('A')
		if s[i] == 'A' {
			c = 'B'
		}
		return s[:i] + string(c) + s[i+1:]
	}

	tests := []struct {
		name   string
		cookie string
		want   int
	}{
		{name: "just issued", cookie: validMAC(now), want: http.StatusNoContent},
		{name: "an hour old", cookie: validMAC(now.Add(-time.Hour)), want: http.StatusNoContent},
		{name: "just under 30 days old", cookie: validMAC(now.Add(-30*day + time.Hour)), want: http.StatusNoContent},
		{name: "30 days and 5 minutes old", cookie: validMAC(now.Add(-30*day - 5*time.Minute)), want: http.StatusUnauthorized},
		{name: "a year old", cookie: validMAC(now.Add(-365 * day)), want: http.StatusUnauthorized},
		{name: "issued at the epoch", cookie: mintCookieAt(secret, testKey, "0"), want: http.StatusUnauthorized},
		{name: "30 seconds in the future", cookie: validMAC(now.Add(30 * time.Second)), want: http.StatusNoContent},
		{name: "2 minutes in the future", cookie: validMAC(now.Add(2 * time.Minute)), want: http.StatusUnauthorized},
		{name: "a day in the future", cookie: validMAC(now.Add(day)), want: http.StatusUnauthorized},

		{name: "wrong version prefix", cookie: "v3" + strings.TrimPrefix(validMAC(now), "v2"), want: http.StatusUnauthorized},
		// M8: a v1 value, with the v1 MAC (key = API key) or the v2 MAC under a v1 prefix.
		{name: "v1 cookie of the right key", cookie: mintCookieV1(testKey, now), want: http.StatusUnauthorized},
		{name: "v2 mac under a v1 prefix", cookie: "v1" + strings.TrimPrefix(validMAC(now), "v2"), want: http.StatusUnauthorized},
		{name: "no version prefix", cookie: strings.TrimPrefix(validMAC(now), "v2."), want: http.StatusUnauthorized},
		// ui-integration.md M8: key = session secret + API key, both parts and in this order.
		{name: "mac keyed with the API key only", cookie: macOf(testKey, "downstream session v2|"+stamp, stamp), want: http.StatusUnauthorized},
		{name: "mac keyed with the secret only", cookie: macOf(secret, "downstream session v2|"+stamp, stamp), want: http.StatusUnauthorized},
		{name: "mac keyed with API key + secret", cookie: macOf(testKey+secret, "downstream session v2|"+stamp, stamp), want: http.StatusUnauthorized},
		{name: "mac with the v1 message prefix", cookie: macOf(secret+testKey, "downstream session v1|"+stamp, stamp), want: http.StatusUnauthorized},
		{name: "non-numeric issued", cookie: mintCookieAt(secret, testKey, "yesterday"), want: http.StatusUnauthorized},
		{name: "empty issued", cookie: mintCookieAt(secret, testKey, ""), want: http.StatusUnauthorized},
		{name: "negative issued", cookie: mintCookieAt(secret, testKey, "-5"), want: http.StatusUnauthorized},
		{name: "issued with a fraction", cookie: mintCookieAt(secret, testKey, stamp+".5"), want: http.StatusUnauthorized},
		{name: "mac is not base64", cookie: "v2." + stamp + ".!!!not base64!!!", want: http.StatusUnauthorized},
		{name: "empty mac", cookie: "v2." + stamp + ".", want: http.StatusUnauthorized},
		{name: "missing mac part", cookie: "v2." + stamp, want: http.StatusUnauthorized},
		{name: "tampered mac", cookie: tamperFirst(validMAC(now)), want: http.StatusUnauthorized},
		{name: "truncated mac", cookie: validMAC(now)[:len(validMAC(now))-8], want: http.StatusUnauthorized},
		{name: "trailing part", cookie: validMAC(now) + ".extra", want: http.StatusUnauthorized},
		{name: "mac without the message prefix", cookie: wrongMsg(), want: http.StatusUnauthorized},
		{name: "mac of another issued time", cookie: replay(), want: http.StatusUnauthorized},
		{name: "only dots", cookie: "..", want: http.StatusUnauthorized},
		{name: "plain text", cookie: "hello", want: http.StatusUnauthorized},
	}

	h := rig.h
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := sessionServe(h, sessionReq{method: http.MethodGet, path: "/api/session", cookie: tt.cookie})
			if rec.Code != tt.want {
				t.Fatalf("cookie %q: status = %d, want %d", tt.cookie, rec.Code, tt.want)
			}
			if tt.want == http.StatusUnauthorized {
				wantJSONError(t, rec, http.StatusUnauthorized, authErrorMessage)
			}
		})
	}

	// An empty value: the header "Cookie: downstream_session=".
	t.Run("empty value", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/session", nil)
		req.Header.Set("Cookie", sessionCookieName+"=")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		wantJSONError(t, rec, http.StatusUnauthorized, authErrorMessage)
	})
}

// ui-integration.md: "Changing the API key ends every session at once."
func TestSessionCookieOfOldKeyIsRejected(t *testing.T) {
	const oldKey = "test.key.api.0001"
	const newKey = "test.key.api.0003"

	rig := newAuthRig(t, newKey, io.Discard)
	h := rig.h
	cookie := mintCookie(rig.secret(), oldKey, time.Now())
	rec := sessionServe(h, sessionReq{method: http.MethodGet, path: "/api/session", cookie: cookie})
	wantJSONError(t, rec, http.StatusUnauthorized, authErrorMessage)

	// Control: the same router takes a cookie minted under its own key.
	rec = sessionServe(h, sessionReq{method: http.MethodGet, path: "/api/session", cookie: rig.cookie(time.Now())})
	if rec.Code != http.StatusNoContent {
		t.Errorf("cookie of the current key: status = %d, want 204", rec.Code)
	}
}

// An empty API key must never authenticate (requireAPIKey already refuses an
// empty key for the header; the same has to hold for login and the cookie).
// Not spelled out in the spec; derived from the existing header behaviour.
func TestEmptyAPIKeyNeverAuthenticates(t *testing.T) {
	rig := newAuthRig(t, "", io.Discard)
	h := rig.h
	tests := []struct {
		name string
		req  sessionReq
		want int
	}{
		// M8: an empty apiKey counts as "no API key given", so with no user
		// name either the body is 400 (see TestLoginRejects).
		{name: "login with empty key", req: sessionReq{method: http.MethodPost, path: "/api/session", body: loginBody("")}, want: http.StatusBadRequest},
		{name: "cookie minted with empty key", req: sessionReq{method: http.MethodGet, path: "/api/session", cookie: mintCookie(rig.secret(), "", time.Now())}, want: http.StatusUnauthorized},
		{name: "empty header", req: sessionReq{method: http.MethodGet, path: "/api/session", header: map[string]string{"X-Api-Key": ""}}, want: http.StatusUnauthorized},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := sessionServe(h, tt.req)
			if rec.Code != tt.want {
				t.Fatalf("status = %d, want %d", rec.Code, tt.want)
			}
			wantNoSessionCookie(t, rec)
		})
	}
}

// ---------------------------------------------------------------------------
// GET /api/events with the cookie.

// ui-integration.md "SSE": EventSource sends the cookie on its own, so the
// stream must open with the cookie and without X-Api-Key.
func TestEventsAcceptSessionCookie(t *testing.T) {
	env := newEnv(t, envOpts{})
	srv := env.server(t)

	// withStream opens /api/events, runs fn with the response and then ends
	// the stream and waits until the server has let go of it.
	withStream := func(t *testing.T, cookie, apiKey string, fn func(resp *http.Response)) {
		t.Helper()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/events", nil)
		if err != nil {
			t.Fatalf("new request: %v", err)
		}
		if cookie != "" {
			req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: cookie})
		}
		if apiKey != "" {
			req.Header.Set("X-Api-Key", apiKey)
		}
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatalf("GET /api/events: %v", err)
		}
		func() {
			defer func() {
				cancel()
				_ = resp.Body.Close()
			}()
			fn(resp)
		}()
		deadline := time.Now().Add(5 * time.Second)
		for env.eventsInflight.Load() != 0 {
			if time.Now().After(deadline) {
				t.Fatal("the server still serves /api/events 5s after the client left")
			}
			time.Sleep(pollEvery)
		}
	}

	t.Run("valid cookie only", func(t *testing.T) {
		withStream(t, mintCookie(sessionSecret(t, env.st), testKey, time.Now()), "", func(resp *http.Response) {
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status = %d, want 200", resp.StatusCode)
			}
			if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
				t.Errorf("Content-Type = %q, want text/event-stream", ct)
			}
			// The stream really carries events: provoke one and read its first line.
			lines := make(chan string, 1)
			go func() {
				sc := bufio.NewScanner(resp.Body)
				for sc.Scan() {
					if strings.HasPrefix(sc.Text(), "event:") {
						lines <- sc.Text()
						return
					}
				}
			}()
			deadline := time.After(10 * time.Second)
			for {
				if err := env.eng.SetPaused(t.Context(), false); err != nil {
					t.Fatalf("Engine.SetPaused: %v", err)
				}
				select {
				case <-lines:
					return
				case <-time.After(150 * time.Millisecond):
				case <-deadline:
					t.Fatal("no event arrived on a cookie-authenticated stream within 10s")
				}
			}
		})
	})

	for _, tt := range []struct {
		name   string
		cookie string
		apiKey string
	}{
		{name: "no credentials"},
		{name: "expired cookie", cookie: mintCookie(sessionSecret(t, env.st), testKey, time.Now().Add(-31*24*time.Hour))},
		{name: "cookie of another key", cookie: mintCookie(sessionSecret(t, env.st), "test.key.api.0002", time.Now())},
		{name: "v1 cookie", cookie: mintCookieV1(testKey, time.Now())},
		{name: "wrong header with valid cookie", cookie: mintCookie(sessionSecret(t, env.st), testKey, time.Now()), apiKey: "test.key.api.0002"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			withStream(t, tt.cookie, tt.apiKey, func(resp *http.Response) {
				if resp.StatusCode != http.StatusUnauthorized {
					t.Fatalf("status = %d, want 401", resp.StatusCode)
				}
			})
		})
	}
}

// ---------------------------------------------------------------------------
// POST /api/session (login).

// ui-integration.md "Login" and "Cookie".
func TestLoginSetsCookie(t *testing.T) {
	rig := newAuthRig(t, testKey, io.Discard)
	h := rig.h

	for _, overTLS := range []bool{false, true} {
		name := "plain http"
		if overTLS {
			name = "tls"
		}
		t.Run(name, func(t *testing.T) {
			before := time.Now().Unix()
			rec := sessionServe(h, sessionReq{method: http.MethodPost, path: "/api/session", body: loginBody(testKey), tls: overTLS})
			after := time.Now().Unix()
			if rec.Code != http.StatusNoContent {
				t.Fatalf("status = %d, want 204 (body %q)", rec.Code, rec.Body.String())
			}
			if rec.Body.Len() != 0 {
				t.Errorf("body = %q, want empty", rec.Body.String())
			}
			res := rec.Result()
			if n := len(res.Header.Values("Set-Cookie")); n != 1 {
				t.Fatalf("%d Set-Cookie headers, want 1", n)
			}
			c := sessionCookieOf(res)
			if c == nil {
				t.Fatalf("no %s cookie in %q", sessionCookieName, res.Header.Values("Set-Cookie"))
			}
			if c.Path != "/api" {
				t.Errorf("Path = %q, want /api", c.Path)
			}
			if c.Domain != "" {
				t.Errorf("Domain = %q, want none (host-only)", c.Domain)
			}
			if !c.HttpOnly {
				t.Error("HttpOnly is not set")
			}
			if c.SameSite != http.SameSiteStrictMode {
				t.Errorf("SameSite = %v, want Strict", c.SameSite)
			}
			if c.MaxAge != sessionMaxAge {
				t.Errorf("Max-Age = %d, want %d", c.MaxAge, sessionMaxAge)
			}
			// Secure only when the request itself came over TLS.
			if c.Secure != overTLS {
				t.Errorf("Secure = %v, want %v", c.Secure, overTLS)
			}

			// The value: v2.<issued>.<mac>, a valid MAC under secret + key, no key or secret inside.
			if strings.Contains(c.Value, testKey) {
				t.Errorf("cookie value %q contains the API key", c.Value)
			}
			if strings.Contains(c.Value, rig.secret()) {
				t.Errorf("cookie value %q contains the session secret", c.Value)
			}
			if strings.ContainsAny(c.Value, "=\"; ") {
				t.Errorf("cookie value %q has padding or characters that need quoting", c.Value)
			}
			parts := strings.Split(c.Value, ".")
			if len(parts) != 3 || parts[0] != "v2" {
				t.Fatalf("cookie value %q is not v2.<issued>.<mac>", c.Value)
			}
			issued, err := strconv.ParseInt(parts[1], 10, 64)
			if err != nil {
				t.Fatalf("issued %q: %v", parts[1], err)
			}
			if issued < before-5 || issued > after+5 {
				t.Errorf("issued = %d, want within 5s of now (%d..%d)", issued, before, after)
			}
			if want := mintCookieAt(rig.secret(), testKey, parts[1]); c.Value != want {
				t.Errorf("cookie value = %q, want %q", c.Value, want)
			}

			// The cookie works, also without the TLS flag on the next request.
			rec = sessionServe(h, sessionReq{method: http.MethodGet, path: "/api/session", cookie: c.Value})
			if rec.Code != http.StatusNoContent {
				t.Errorf("GET /api/session with the returned cookie: status = %d, want 204", rec.Code)
			}
		})
	}
}

// api.md "Session": a wrong key is 401 with the fixed text, bad JSON is 400.
// M8: a body with neither kind of credentials is 400 "Send a user name and
// password, or the API key." (it was 401 with the key text before M8). No
// cookie in any of these. Interpretation: an empty or null apiKey and an
// empty user name and password count as "not given".
func TestLoginRejects(t *testing.T) {
	tests := []struct {
		name    string
		body    string
		status  int
		message string // empty: any non-empty message
	}{
		{name: "wrong key", body: loginBody("test.key.api.0002"), status: http.StatusUnauthorized, message: loginErrorMessage},
		{name: "empty key", body: `{"apiKey":""}`, status: http.StatusBadRequest, message: msgLoginBadBody},
		{name: "missing apiKey field", body: `{}`, status: http.StatusBadRequest, message: msgLoginBadBody},
		{name: "other field only", body: `{"key":"` + testKey + `"}`, status: http.StatusBadRequest, message: msgLoginBadBody},
		{name: "null key", body: `{"apiKey":null}`, status: http.StatusBadRequest, message: msgLoginBadBody},
		{name: "key is a prefix of the real one", body: loginBody(testKey[:len(testKey)-1]), status: http.StatusUnauthorized, message: loginErrorMessage},
		{name: "key with trailing space", body: loginBody(testKey + " "), status: http.StatusUnauthorized, message: loginErrorMessage},
		{name: "not json", body: `apiKey=` + testKey, status: http.StatusBadRequest},
		{name: "truncated json", body: `{"apiKey":"`, status: http.StatusBadRequest},
		{name: "json array", body: `[]`, status: http.StatusBadRequest},
	}

	// Fewer than 10 of these are 401, so the failed-login limiter (M8) stays quiet.
	h := newTestRouter(t, io.Discard)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := sessionServe(h, sessionReq{method: http.MethodPost, path: "/api/session", body: tt.body})
			wantJSONError(t, rec, tt.status, tt.message)
			wantNoSessionCookie(t, rec)
		})
	}

	// The key in the header does not log in through POST /api/session; the
	// body decides. (A header client does not need a cookie anyway.)
	t.Run("header key but wrong body", func(t *testing.T) {
		rec := sessionServe(h, sessionReq{method: http.MethodPost, path: "/api/session", body: loginBody("nope"), apiKey: testKey})
		wantJSONError(t, rec, http.StatusUnauthorized, loginErrorMessage)
		wantNoSessionCookie(t, rec)
	})
}

// ---------------------------------------------------------------------------
// DELETE /api/session (logout).

// api.md "Session": DELETE clears the cookie; it needs no authentication and
// always answers 204 so an expired cookie can be removed too.
func TestLogout(t *testing.T) {
	rig := newAuthRig(t, testKey, io.Discard)
	mint := rig.cookie
	tests := []struct {
		name string
		req  sessionReq
	}{
		{name: "no cookie, no key", req: sessionReq{}},
		{name: "valid cookie", req: sessionReq{cookie: mint(time.Now())}},
		{name: "expired cookie", req: sessionReq{cookie: mint(time.Now().Add(-40 * 24 * time.Hour))}},
		{name: "garbage cookie", req: sessionReq{cookie: "garbage"}},
		{name: "right header", req: sessionReq{apiKey: testKey}},
		{name: "wrong header", req: sessionReq{apiKey: "test.key.api.0002"}},
		{name: "wrong header with valid cookie", req: sessionReq{apiKey: "test.key.api.0002", cookie: mint(time.Now())}},
		{name: "over tls", req: sessionReq{cookie: mint(time.Now()), tls: true}},
	}

	h := rig.h
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := tt.req
			req.method, req.path = http.MethodDelete, "/api/session"
			rec := sessionServe(h, req)
			if rec.Code != http.StatusNoContent {
				t.Fatalf("status = %d, want 204 (body %q)", rec.Code, rec.Body.String())
			}
			res := rec.Result()
			c := sessionCookieOf(res)
			if c == nil {
				t.Fatalf("no %s cookie in %q", sessionCookieName, res.Header.Values("Set-Cookie"))
			}
			if c.Path != "/api" {
				t.Errorf("Path = %q, want /api (a cookie only clears when name and path match)", c.Path)
			}
			if c.MaxAge >= 0 {
				t.Errorf("MaxAge = %d, want < 0 (Max-Age=0 on the wire)", c.MaxAge)
			}
			if c.Domain != "" {
				t.Errorf("Domain = %q, want none", c.Domain)
			}
			if !c.Expires.IsZero() && c.Expires.After(time.Now()) {
				t.Errorf("Expires = %v is in the future", c.Expires)
			}
			if raw := strings.Join(res.Header.Values("Set-Cookie"), "\n"); !strings.Contains(raw, "Max-Age=0") {
				t.Errorf("Set-Cookie %q lacks Max-Age=0", raw)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Origin check around /api (http.CrossOriginProtection).

// ui-integration.md "CSRF": non-safe methods are rejected when Sec-Fetch-Site
// is not same-origin/none, or, without Sec-Fetch-Site, when the Origin host
// differs from Host. httptest requests have Host "example.com". A rejection
// is 403 with our JSON error.
func TestCrossOriginWritesAreRejected(t *testing.T) {
	rig := newAuthRig(t, testKey, io.Discard)
	cookie := rig.cookie(time.Now())
	login := loginBody(testKey)
	tests := []struct {
		name string
		req  sessionReq
	}{
		{name: "login, Sec-Fetch-Site cross-site", req: sessionReq{method: http.MethodPost, path: "/api/session", body: login, header: map[string]string{"Sec-Fetch-Site": "cross-site"}}},
		// Sonarr's UI on another port is same-site, not same-origin.
		{name: "login, Sec-Fetch-Site same-site", req: sessionReq{method: http.MethodPost, path: "/api/session", body: login, header: map[string]string{"Sec-Fetch-Site": "same-site"}}},
		{name: "login, Origin of another host", req: sessionReq{method: http.MethodPost, path: "/api/session", body: login, header: map[string]string{"Origin": "http://evil.example"}}},
		{name: "login, Origin with another port", req: sessionReq{method: http.MethodPost, path: "/api/session", body: login, header: map[string]string{"Origin": "http://example.com:8989"}}},
		{name: "cookie PATCH queue, cross-site", req: sessionReq{method: http.MethodPatch, path: "/api/queue", body: `{"paused":true}`, cookie: cookie, header: map[string]string{"Sec-Fetch-Site": "cross-site"}}},
		{name: "cookie PATCH queue, evil Origin", req: sessionReq{method: http.MethodPatch, path: "/api/queue", body: `{"paused":true}`, cookie: cookie, header: map[string]string{"Origin": "http://evil.example"}}},
		{name: "cookie DELETE queue job, cross-site", req: sessionReq{method: http.MethodDelete, path: "/api/queue/some-id", cookie: cookie, header: map[string]string{"Sec-Fetch-Site": "cross-site"}}},
		{name: "cookie POST nzb, cross-site", req: sessionReq{method: http.MethodPost, path: "/api/nzb", body: `{"url":"http://example.invalid/x.nzb"}`, cookie: cookie, header: map[string]string{"Sec-Fetch-Site": "cross-site"}}},
		{name: "cookie PUT settings, cross-site", req: sessionReq{method: http.MethodPut, path: "/api/settings/downloads", body: `{}`, cookie: cookie, header: map[string]string{"Sec-Fetch-Site": "cross-site"}}},
		{name: "logout, cross-site", req: sessionReq{method: http.MethodDelete, path: "/api/session", cookie: cookie, header: map[string]string{"Sec-Fetch-Site": "cross-site"}}},
		{name: "logout, evil Origin", req: sessionReq{method: http.MethodDelete, path: "/api/session", header: map[string]string{"Origin": "http://evil.example"}}},
		// The check runs before auth, so it also covers requests that would be 401.
		{name: "unauthenticated write, cross-site", req: sessionReq{method: http.MethodPost, path: "/api/servers", body: `{}`, header: map[string]string{"Sec-Fetch-Site": "cross-site"}}},
		{name: "unknown route, cross-site", req: sessionReq{method: http.MethodPost, path: "/api/nope", cookie: cookie, header: map[string]string{"Sec-Fetch-Site": "cross-site"}}},
	}

	h := rig.h
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := sessionServe(h, tt.req)
			wantJSONError(t, rec, http.StatusForbidden, "")
			wantNoSessionCookie(t, rec)
		})
	}
}

// Requests from the same origin, and requests that carry neither header,
// pass the origin check.
func TestSameOriginAndHeaderClientsPassOriginCheck(t *testing.T) {
	env := newEnv(t, envOpts{})
	cookie := mintCookie(sessionSecret(t, env.st), testKey, time.Now())
	login := loginBody(testKey)
	tests := []struct {
		name string
		req  sessionReq
		want int
	}{
		{name: "login, Sec-Fetch-Site same-origin", req: sessionReq{method: http.MethodPost, path: "/api/session", body: login, header: map[string]string{"Sec-Fetch-Site": "same-origin"}}, want: http.StatusNoContent},
		{name: "login, Sec-Fetch-Site none", req: sessionReq{method: http.MethodPost, path: "/api/session", body: login, header: map[string]string{"Sec-Fetch-Site": "none"}}, want: http.StatusNoContent},
		{name: "login, Origin equal to Host", req: sessionReq{method: http.MethodPost, path: "/api/session", body: login, header: map[string]string{"Origin": "http://example.com"}}, want: http.StatusNoContent},
		// Only the Origin host is compared with Host, not the scheme: behind a
		// TLS proxy the daemon sees plain HTTP while the browser sends an https
		// Origin (ui-integration.md "Behind a reverse proxy with TLS").
		{name: "login, https Origin over plain HTTP (TLS proxy)", req: sessionReq{method: http.MethodPost, path: "/api/session", body: login, header: map[string]string{"Origin": "https://example.com"}}, want: http.StatusNoContent},
		{name: "login, no Origin and no Sec-Fetch-Site", req: sessionReq{method: http.MethodPost, path: "/api/session", body: login}, want: http.StatusNoContent},
		{name: "cookie PATCH queue, same-origin", req: sessionReq{method: http.MethodPatch, path: "/api/queue", body: `{"paused":false}`, cookie: cookie, header: map[string]string{"Sec-Fetch-Site": "same-origin"}}, want: http.StatusNoContent},
		{name: "cookie PATCH queue, Origin equal to Host", req: sessionReq{method: http.MethodPatch, path: "/api/queue", body: `{"paused":false}`, cookie: cookie, header: map[string]string{"Origin": "http://example.com"}}, want: http.StatusNoContent},
		// Header clients (Sonarr, curl, Go) send no Origin and no Sec-Fetch-Site.
		{name: "header client PATCH queue", req: sessionReq{method: http.MethodPatch, path: "/api/queue", body: `{"paused":false}`, apiKey: testKey}, want: http.StatusNoContent},
		{name: "header client logout", req: sessionReq{method: http.MethodDelete, path: "/api/session", apiKey: testKey}, want: http.StatusNoContent},
		// Safe methods are never checked: another origin cannot read the answer (no CORS headers).
		{name: "GET session, cross-site", req: sessionReq{method: http.MethodGet, path: "/api/session", cookie: cookie, header: map[string]string{"Sec-Fetch-Site": "cross-site"}}, want: http.StatusNoContent},
		{name: "GET queue, evil Origin", req: sessionReq{method: http.MethodGet, path: "/api/queue", cookie: cookie, header: map[string]string{"Origin": "http://evil.example"}}, want: http.StatusOK},
		{name: "GET health, cross-site", req: sessionReq{method: http.MethodGet, path: "/api/health", header: map[string]string{"Sec-Fetch-Site": "cross-site"}}, want: http.StatusOK},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := sessionServe(env.router, tt.req)
			if rec.Code != tt.want {
				t.Fatalf("status = %d, want %d (body %q)", rec.Code, tt.want, rec.Body.String())
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Logging.

// ui-integration.md "Never logged": the key, the cookie value, the login
// body. A failed login is logged at WARN like every 401.
func TestSessionNeverLogsSecrets(t *testing.T) {
	const wrongKey = "wrong-key-secret-5a1f"
	const leakedBody = "leak-me-body-7c3d"
	var logs syncBuffer
	rig := newAuthRig(t, testKey, &logs)
	h := rig.h
	secret := rig.secret()

	cookie := rig.cookie(time.Now())
	badCookie := mintCookie(secret, "test.key.api.0002", time.Now())

	// The successful login yields a cookie of its own; it must not be logged either.
	rec := sessionServe(h, sessionReq{method: http.MethodPost, path: "/api/session", body: loginBody(testKey)})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("login: status = %d, want 204", rec.Code)
	}
	issuedCookie := ""
	if c := sessionCookieOf(rec.Result()); c != nil {
		issuedCookie = c.Value
	}
	if issuedCookie == "" {
		t.Fatal("login set no cookie")
	}

	steps := []struct {
		name string
		req  sessionReq
		want int
	}{
		{name: "wrong key login", req: sessionReq{method: http.MethodPost, path: "/api/session", body: loginBody(wrongKey)}, want: http.StatusUnauthorized},
		{name: "bad json login", req: sessionReq{method: http.MethodPost, path: "/api/session", body: `{"apiKey":"` + leakedBody}, want: http.StatusBadRequest},
		{name: "cookie request", req: sessionReq{method: http.MethodGet, path: "/api/session", cookie: cookie}, want: http.StatusNoContent},
		{name: "issued cookie request", req: sessionReq{method: http.MethodGet, path: "/api/session", cookie: issuedCookie}, want: http.StatusNoContent},
		{name: "rejected cookie request", req: sessionReq{method: http.MethodGet, path: "/api/session", cookie: badCookie}, want: http.StatusUnauthorized},
		{name: "wrong header request", req: sessionReq{method: http.MethodGet, path: "/api/session", apiKey: wrongKey}, want: http.StatusUnauthorized},
		{name: "logout", req: sessionReq{method: http.MethodDelete, path: "/api/session", cookie: cookie}, want: http.StatusNoContent},
	}
	for _, s := range steps {
		if rec := sessionServe(h, s.req); rec.Code != s.want {
			t.Fatalf("%s: status = %d, want %d", s.name, rec.Code, s.want)
		}
	}

	out := logs.String()
	for name, secret := range map[string]string{
		"the API key":                testKey,
		"the session secret":         secret,
		"a wrong key":                wrongKey,
		"the login body":             leakedBody,
		"a cookie value":             cookie,
		"the MAC of a cookie value":  cookie[strings.LastIndex(cookie, ".")+1:],
		"the cookie of a login":      issuedCookie,
		"the cookie of another key":  badCookie,
		"the MAC of an issued value": issuedCookie[strings.LastIndex(issuedCookie, ".")+1:],
	} {
		if strings.Contains(out, secret) {
			t.Errorf("the log contains %s (%q):\n%s", name, secret, out)
		}
	}

	// A failed login is visible at the default log level.
	warned := false
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "level=WARN") && strings.Contains(line, "status=401") && strings.Contains(line, "path=/api/session") {
			warned = true
		}
	}
	if !warned {
		t.Errorf("no WARN line with path=/api/session and status=401:\n%s", out)
	}
}
