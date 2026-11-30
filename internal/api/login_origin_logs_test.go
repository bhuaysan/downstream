package api

// Origin check and logging of the M8 login routes (docs/api.md "Login"
// "Origin check", docs/ui-integration.md "M8": "Never logged: password, hash,
// session secret, cookie value and the login body").

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"downstream/internal/store"
)

// api.md "Origin check": every route under /api runs CrossOriginProtection
// before auth; a write from another website is 403 whatever the auth is,
// also with login off ("so other websites still cannot write"), and changes
// nothing.
func TestLoginWritesFromAnotherWebsiteAreRefused(t *testing.T) {
	crossSite := map[string]string{"Sec-Fetch-Site": "cross-site"}
	sameSite := map[string]string{"Sec-Fetch-Site": "same-site"}
	evilOrigin := map[string]string{"Origin": "http://evil.example"}
	otherPort := map[string]string{"Origin": "http://example.com:8989"}

	tests := []struct {
		name   string
		mode   string
		method string
		path   string
		body   string
		auth   func(r *authRig) sessionReq
		header map[string]string
	}{
		// --- POST /api/setup/login on a fresh install: the open route is no exception.
		{name: "setup, cross-site", mode: "unset", method: http.MethodPost, path: "/api/setup/login", body: loginInput("password", loginUser, loginPass), header: crossSite},
		{name: "setup, same-site", mode: "unset", method: http.MethodPost, path: "/api/setup/login", body: loginInput("password", loginUser, loginPass), header: sameSite},
		{name: "setup, evil Origin", mode: "unset", method: http.MethodPost, path: "/api/setup/login", body: loginInput("password", loginUser, loginPass), header: evilOrigin},
		{name: "setup, Origin with another port", mode: "unset", method: http.MethodPost, path: "/api/setup/login", body: loginInput("password", loginUser, loginPass), header: otherPort},
		// 403 comes before the 409.
		{name: "setup after setup, cross-site", mode: "password", method: http.MethodPost, path: "/api/setup/login", body: loginInput("password", loginUser, loginPass), header: crossSite},

		// --- PUT /api/settings/login with every kind of auth
		{name: "put, header auth, cross-site", mode: "password", method: http.MethodPut, path: "/api/settings/login", body: loginInput("off", "", ""), auth: asKey, header: crossSite},
		{name: "put, header auth, evil Origin", mode: "password", method: http.MethodPut, path: "/api/settings/login", body: loginInput("off", "", ""), auth: asKey, header: evilOrigin},
		{name: "put, cookie auth, cross-site", mode: "password", method: http.MethodPut, path: "/api/settings/login", body: loginInput("off", "", ""), auth: asCookie, header: crossSite},
		{name: "put, cookie auth, same-site", mode: "password", method: http.MethodPut, path: "/api/settings/login", body: loginInput("off", "", ""), auth: asCookie, header: sameSite},
		{name: "put, no auth, cross-site", mode: "password", method: http.MethodPut, path: "/api/settings/login", body: loginInput("off", "", ""), header: crossSite},
		{name: "put, login off, cross-site", mode: "off", method: http.MethodPut, path: "/api/settings/login", body: loginInput("password", "mallory", "attacker password"), header: crossSite},
		{name: "put, login off, evil Origin", mode: "off", method: http.MethodPut, path: "/api/settings/login", body: loginInput("password", "mallory", "attacker password"), header: evilOrigin},
		{name: "put, login off, same-site", mode: "off", method: http.MethodPut, path: "/api/settings/login", body: loginInput("password", "mallory", "attacker password"), header: sameSite},
		{name: "put, unset, cross-site", mode: "unset", method: http.MethodPut, path: "/api/settings/login", body: loginInput("off", "", ""), auth: asKey, header: crossSite},

		// --- POST /api/session in mode off, too
		{name: "login, login off, cross-site", mode: "off", method: http.MethodPost, path: "/api/session", body: loginBody(testKey), header: crossSite},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rig := newAuthRig(t, testKey, io.Discard)
			rig.seed(tt.mode)
			before, secret := rig.stored(), rig.secret()
			req := sessionReq{}
			if tt.auth != nil {
				req = tt.auth(rig)
			}
			req.method, req.path, req.body, req.header = tt.method, tt.path, tt.body, tt.header
			rec := rig.do(req)
			wantJSONError(t, rec, http.StatusForbidden, "This request came from another website and was blocked.")
			wantNoSessionCookie(t, rec)
			if after := rig.stored(); after != before {
				t.Errorf("a refused write changed the stored login: %+v -> %+v", before, after)
			}
			if rig.secret() != secret {
				t.Error("a refused write replaced the session secret")
			}
		})
	}
}

func asKey(*authRig) sessionReq { return sessionReq{apiKey: testKey} }

func asCookie(r *authRig) sessionReq { return sessionReq{cookie: r.cookie(time.Now())} }

// The same writes pass from the same origin and from clients without Origin
// or Sec-Fetch-Site (curl, scripts), and with login off a same-origin write
// needs no credentials.
func TestLoginWritesFromTheSameOriginPass(t *testing.T) {
	sameOrigin := map[string]string{"Sec-Fetch-Site": "same-origin"}
	originOK := map[string]string{"Origin": "http://example.com"}

	tests := []struct {
		name   string
		mode   string
		method string
		path   string
		body   string
		auth   func(r *authRig) sessionReq
		header map[string]string
		want   int
	}{
		{name: "setup, same-origin", mode: "unset", method: http.MethodPost, path: "/api/setup/login", body: loginInput("password", loginUser, loginPass), header: sameOrigin, want: http.StatusNoContent},
		{name: "setup, Sec-Fetch-Site none", mode: "unset", method: http.MethodPost, path: "/api/setup/login", body: loginInput("password", loginUser, loginPass), header: map[string]string{"Sec-Fetch-Site": "none"}, want: http.StatusNoContent},
		{name: "setup, Origin equal to Host", mode: "unset", method: http.MethodPost, path: "/api/setup/login", body: loginInput("password", loginUser, loginPass), header: originOK, want: http.StatusNoContent},
		{name: "setup, no browser headers", mode: "unset", method: http.MethodPost, path: "/api/setup/login", body: loginInput("password", loginUser, loginPass), want: http.StatusNoContent},
		{name: "put, cookie, same-origin", mode: "password", method: http.MethodPut, path: "/api/settings/login", body: loginInput("off", "", ""), auth: asCookie, header: sameOrigin, want: http.StatusOK},
		{name: "put, header, no browser headers", mode: "password", method: http.MethodPut, path: "/api/settings/login", body: loginInput("off", "", ""), auth: asKey, want: http.StatusOK},
		{name: "put, login off, no credentials, same-origin", mode: "off", method: http.MethodPut, path: "/api/settings/login", body: loginInput("off", "", ""), header: sameOrigin, want: http.StatusOK},
		// Safe methods are never checked.
		{name: "get settings, cross-site", mode: "password", method: http.MethodGet, path: "/api/settings/login", auth: asKey, header: map[string]string{"Sec-Fetch-Site": "cross-site"}, want: http.StatusOK},
		{name: "get auth, cross-site", mode: "password", method: http.MethodGet, path: "/api/auth", header: map[string]string{"Sec-Fetch-Site": "cross-site"}, want: http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rig := newAuthRig(t, testKey, io.Discard)
			rig.seed(tt.mode)
			req := sessionReq{}
			if tt.auth != nil {
				req = tt.auth(rig)
			}
			req.method, req.path, req.body, req.header = tt.method, tt.path, tt.body, tt.header
			rec := rig.do(req)
			if rec.Code != tt.want {
				t.Fatalf("status = %d, want %d (body %q)", rec.Code, tt.want, rec.Body.String())
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Logging.

// docs/ui-integration.md "M8": never log the password, the hash, the session
// secret, the cookie value or the login body. A failed login is visible as
// WARN like every 401.
func TestLoginNeverLogsSecrets(t *testing.T) {
	const (
		wrongPass  = "wrong-pass-9f2e41"
		newPass    = "new-pass-leak-3b7d52"
		setupPass  = "setup-pass-leak-61c0aa"
		wrongKey   = "wrong-key-secret-5a1f"
		leakedBody = "leak-me-body-7c3d"
	)
	var logs syncBuffer
	rig := newAuthRig(t, testKey, &logs)
	rig.seedPassword(loginUser, loginPass)

	var secrets = map[string]string{
		"the password":           loginPass,
		"a wrong password":       wrongPass,
		"the new password":       newPass,
		"the setup password":     setupPass,
		"a wrong key":            wrongKey,
		"the body of a bad JSON": leakedBody,
		"the API key":            testKey,
	}
	secretsOf := func(label string, st store.LoginSettings, secret string, cookies ...string) {
		if st.PasswordHash != "" {
			secrets[label+" hash"] = st.PasswordHash
			// The salt and key parts of the hash are as secret as the whole.
			if parts := strings.Split(st.PasswordHash, "$"); len(parts) == 4 {
				secrets[label+" hash key"] = parts[3]
			}
		}
		secrets[label+" session secret"] = secret
		for i, c := range cookies {
			secrets[label+" cookie value"+string(rune('a'+i))] = c
			secrets[label+" cookie mac"+string(rune('a'+i))] = c[strings.LastIndex(c, ".")+1:]
		}
	}

	post := func(path, body string) {
		t.Helper()
		rig.do(sessionReq{method: http.MethodPost, path: path, body: body})
	}

	// Successful and failed logins.
	secretsOf("seeded", rig.stored(), rig.secret())
	post("/api/session", credsBody(loginUser, wrongPass))
	post("/api/session", credsBody("nobody", wrongPass))
	post("/api/session", loginBody(wrongKey))
	post("/api/session", `{"username":"`+loginUser+`","password":"`+leakedBody)
	rec := rig.do(sessionReq{method: http.MethodPost, path: "/api/session", body: credsBody(loginUser, loginPass)})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("login with the right password: status = %d, want 204", rec.Code)
	}
	loginCookie := rig.wantFreshCookie(rec, false)
	secretsOf("session", store.LoginSettings{}, rig.secret(), loginCookie)

	// A cookie request, a wrong header request, a settings change with a new
	// password (which replaces the secret and the hash).
	rig.do(sessionReq{method: http.MethodGet, path: "/api/session", cookie: loginCookie})
	rig.do(sessionReq{method: http.MethodGet, path: "/api/session", apiKey: wrongKey})
	rec = putLogin(rig, sessionReq{cookie: loginCookie}, loginInput("password", loginUser, newPass))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/settings/login: status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	putCookie := rig.wantFreshCookie(rec, false)
	secretsOf("changed", rig.stored(), rig.secret(), putCookie)
	rig.do(sessionReq{method: http.MethodGet, path: "/api/session", cookie: loginCookie}) // 401 now
	putLogin(rig, byKey, loginInput("password", loginUser, "short"))                      // 400

	// The setup on a fresh store, with its own password.
	fresh := newAuthRig(t, testKey, &logs)
	rec = postSetup(fresh, loginInput("password", loginUser, setupPass))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("setup: status = %d, want 204 (body %q)", rec.Code, rec.Body.String())
	}
	secretsOf("setup", fresh.stored(), fresh.secret(), fresh.wantFreshCookie(rec, false))
	postSetup(fresh, loginInput("password", loginUser, setupPass)) // 409

	out := logs.String()
	if out == "" {
		t.Fatal("nothing was logged at all")
	}
	for name, secret := range secrets {
		if secret != "" && strings.Contains(out, secret) {
			t.Errorf("the log contains %s (%q):\n%s", name, secret, out)
		}
	}

	// A failed login is visible at the default level, like every 401.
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
