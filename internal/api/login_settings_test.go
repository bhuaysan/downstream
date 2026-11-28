package api

// Tests for GET and PUT /api/settings/login (docs/api.md "Login" and the
// Settings table, login.go): the stored login, the fresh cookie, the end of
// every other session.

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"downstream/internal/store"
)

func putLogin(r *authRig, auth sessionReq, body string) *httptest.ResponseRecorder {
	r.t.Helper()
	auth.method, auth.path, auth.body = http.MethodPut, "/api/settings/login", body
	return r.do(auth)
}

func getLogin(r *authRig, auth sessionReq) *httptest.ResponseRecorder {
	r.t.Helper()
	auth.method, auth.path = http.MethodGet, "/api/settings/login"
	return r.do(auth)
}

var byKey = sessionReq{apiKey: testKey}

// ---------------------------------------------------------------------------
// GET.

// api.md "Login": GET returns LoginSettings {"mode": "password"|"off"|"apikey",
// "username"}; username is "" unless the mode is password. Nothing stored is
// reported as "apikey" (also on a fresh install, where AuthInfo says setup).
func TestGetLoginSettings(t *testing.T) {
	tests := []struct {
		name     string
		setup    func(r *authRig)
		wantMode string
		wantUser string
	}{
		{name: "nothing stored", setup: func(*authRig) {}, wantMode: "apikey"},
		{name: "nothing stored, server exists", setup: func(r *authRig) { r.addServer() }, wantMode: "apikey"},
		{name: "password", setup: func(r *authRig) { r.seedPassword(loginUser, loginPass) }, wantMode: "password", wantUser: loginUser},
		{name: "off", setup: func(r *authRig) { r.seedOff() }, wantMode: "off"},
	}
	for _, tt := range tests {
		for _, via := range []string{"header", "cookie"} {
			t.Run(tt.name+"/"+via, func(t *testing.T) {
				rig := newAuthRig(t, testKey, io.Discard)
				tt.setup(rig)
				auth := byKey
				if via == "cookie" {
					auth = sessionReq{cookie: rig.cookie(time.Now())}
				}
				rec := getLogin(rig, auth)
				if rec.Code != http.StatusOK {
					t.Fatalf("status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
				}
				got := loginSettingsOf(t, rec)
				if got.Mode != tt.wantMode || got.Username != tt.wantUser {
					t.Errorf("LoginSettings = %+v, want mode %q and user %q", got, tt.wantMode, tt.wantUser)
				}
				// Secrets are write-only: neither the hash nor the password nor the secret.
				body := rec.Body.String()
				for name, secret := range map[string]string{
					"the password": loginPass, "the hash": rig.stored().PasswordHash,
					"the session secret": rig.secret(), "the API key": testKey,
				} {
					if secret != "" && strings.Contains(body, secret) {
						t.Errorf("body %q contains %s", body, name)
					}
				}
				for _, word := range []string{"hash", "pbkdf2", "secret"} {
					if strings.Contains(strings.ToLower(body), word) {
						t.Errorf("body %q contains %q", body, word)
					}
				}
			})
		}
	}
}

// ---------------------------------------------------------------------------
// PUT: success.

// api.md "Login": PUT stores the LoginInput, answers the new LoginSettings and
// a fresh cookie for this browser; every other session ends. The browser may
// change it without the current password.
func TestPutLoginSettingsPassword(t *testing.T) {
	rig := newAuthRig(t, testKey, io.Discard)
	rig.seedPassword(loginUser, loginPass)
	oldCookie := rig.cookie(time.Now())
	oldSecret := rig.secret()
	oldHash := rig.stored().PasswordHash
	rig.wantSession(oldCookie, http.StatusNoContent)

	const newPass = "an entirely new password"
	// The request itself is authenticated by the old cookie, as the UI does.
	rec := putLogin(rig, sessionReq{cookie: oldCookie, header: map[string]string{"Sec-Fetch-Site": "same-origin"}},
		loginInput("password", "  bob  ", newPass))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	if got := loginSettingsOf(t, rec); got != (loginSettingsDTO{Mode: "password", Username: "bob"}) {
		t.Errorf("LoginSettings = %+v, want password and bob (trimmed)", got)
	}
	newCookie := rig.wantFreshCookie(rec, false)

	if rig.secret() == oldSecret {
		t.Error("the session secret was not replaced")
	}
	stored := rig.stored()
	if stored.Mode != store.LoginPassword || stored.Username != "bob" {
		t.Errorf("stored login = %+v, want password and bob", stored)
	}
	if stored.PasswordHash == oldHash || !checkPassword(stored.PasswordHash, newPass) || checkPassword(stored.PasswordHash, loginPass) {
		t.Errorf("the stored hash is not a hash of the new password only")
	}
	if !strings.HasPrefix(stored.PasswordHash, "pbkdf2-sha256$600000$") {
		t.Errorf("stored hash %q does not start with pbkdf2-sha256$600000$", stored.PasswordHash)
	}

	// The old session ended, the new one works, the header still works.
	rig.wantSession(oldCookie, http.StatusUnauthorized)
	rig.wantSession(newCookie, http.StatusNoContent)
	if rec := rig.do(sessionReq{method: http.MethodGet, path: "/api/session", apiKey: testKey}); rec.Code != http.StatusNoContent {
		t.Errorf("header client after the change: status = %d, want 204", rec.Code)
	}
	// Login with the new pair; the old pair is gone.
	if rec := postSession(rig, credsBody("bob", newPass)); rec.Code != http.StatusNoContent {
		t.Errorf("login with the new pair: status = %d, want 204", rec.Code)
	}
	wantJSONError(t, postSession(rig, credsBody(loginUser, loginPass)), http.StatusUnauthorized, msgLoginWrongPassword)
	wantJSONError(t, postSession(rig, credsBody("bob", loginPass)), http.StatusUnauthorized, msgLoginWrongPassword)
}

// The same change over TLS sets Secure on the fresh cookie.
func TestPutLoginSettingsCookieOverTLS(t *testing.T) {
	rig := newAuthRig(t, testKey, io.Discard)
	req := byKey
	req.tls = true
	rec := putLogin(rig, req, loginInput("password", loginUser, loginPass))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	rig.wantFreshCookie(rec, true)
}

// api.md "Login": "an omitted or empty password keeps the stored one".
func TestPutLoginSettingsKeepsPassword(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{name: "empty password", body: loginInput("password", "carol", "")},
		{name: "omitted password", body: `{"mode":"password","username":"carol"}`},
		{name: "null password", body: `{"mode":"password","username":"carol","password":null}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rig := newAuthRig(t, testKey, io.Discard)
			rig.seedPassword(loginUser, loginPass)
			before := rig.stored()
			oldSecret := rig.secret()
			rec := putLogin(rig, byKey, tt.body)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
			}
			if got := loginSettingsOf(t, rec); got != (loginSettingsDTO{Mode: "password", Username: "carol"}) {
				t.Errorf("LoginSettings = %+v, want password and carol", got)
			}
			rig.wantFreshCookie(rec, false)
			after := rig.stored()
			if after.Username != "carol" || after.PasswordHash != before.PasswordHash {
				t.Errorf("stored login = %+v, want user carol and the old hash %q", after, before.PasswordHash)
			}
			// A change of the user name alone also ends the other sessions.
			if rig.secret() == oldSecret {
				t.Error("the session secret was not replaced")
			}
			// The old password now belongs to the new user name.
			if rec := postSession(rig, credsBody("carol", loginPass)); rec.Code != http.StatusNoContent {
				t.Errorf("login with the new user and the old password: status = %d, want 204", rec.Code)
			}
			wantJSONError(t, postSession(rig, credsBody(loginUser, loginPass)), http.StatusUnauthorized, msgLoginWrongPassword)
		})
	}
}

// PUT of the same user with an empty password keeps hash and user.
func TestPutLoginSettingsSameUserKeepsHash(t *testing.T) {
	rig := newAuthRig(t, testKey, io.Discard)
	rig.seedPassword(loginUser, loginPass)
	before := rig.stored()
	oldCookie := rig.cookie(time.Now())
	rec := putLogin(rig, byKey, loginInput("password", loginUser, ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	if after := rig.stored(); after != before {
		t.Errorf("stored login = %+v, want unchanged %+v", after, before)
	}
	// Even a save without changes ends the other sessions (the secret is replaced).
	rig.wantSession(oldCookie, http.StatusUnauthorized)
}

// api.md "Login": the mode can be switched to off and back; in off the stored
// user and password are dropped, so going back needs a new password.
func TestPutLoginSettingsOff(t *testing.T) {
	rig := newAuthRig(t, testKey, io.Discard)
	rig.seedPassword(loginUser, loginPass)
	oldCookie := rig.cookie(time.Now())

	rec := putLogin(rig, byKey, loginInput("off", loginUser, loginPass))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT off: status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	if got := loginSettingsOf(t, rec); got != (loginSettingsDTO{Mode: "off"}) {
		t.Errorf("LoginSettings = %+v, want off with no user", got)
	}
	newCookie := rig.wantFreshCookie(rec, false)
	if got := rig.stored(); got != (store.LoginSettings{Mode: store.LoginOff}) {
		t.Errorf("stored login = %+v, want mode off with the user and hash dropped", got)
	}

	// GET shows off, and requests without credentials pass.
	if got := loginSettingsOf(t, getLogin(rig, sessionReq{})); got != (loginSettingsDTO{Mode: "off"}) {
		t.Errorf("GET without auth = %+v, want off", got)
	}
	rig.wantSession("", http.StatusNoContent)
	rig.wantSession(oldCookie, http.StatusNoContent) // passes because the mode is off, whatever the cookie
	rig.wantSession(newCookie, http.StatusNoContent)
	auth := rig.do(sessionReq{method: http.MethodGet, path: "/api/auth"})
	if !strings.Contains(auth.Body.String(), `"mode":"off"`) {
		t.Errorf("GET /api/auth = %q, want mode off", auth.Body.String())
	}
	// A wrong header still decides alone.
	rec = rig.do(sessionReq{method: http.MethodGet, path: "/api/session", apiKey: "wrong"})
	wantJSONError(t, rec, http.StatusUnauthorized, authErrorMessage)
	// The password login is gone.
	wantJSONError(t, postSession(rig, credsBody(loginUser, loginPass)), http.StatusUnauthorized, msgLoginWrongPassword)

	// Back to password: without a password the stored one is gone, so 400.
	rec = putLogin(rig, sessionReq{}, loginInput("password", loginUser, ""))
	wantJSONError(t, rec, http.StatusBadRequest, msgLoginPasswordMissing)
	// With a password it works, and without credentials login is needed again.
	rec = putLogin(rig, sessionReq{}, loginInput("password", loginUser, "a brand new password"))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT password after off: status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	back := rig.wantFreshCookie(rec, false)
	rig.wantSession("", http.StatusUnauthorized)
	rig.wantSession(back, http.StatusNoContent)
}

// PUT mode off needs neither user name nor password, also from an unset login.
func TestPutLoginSettingsOffFromUnset(t *testing.T) {
	rig := newAuthRig(t, testKey, io.Discard)
	rig.addServer()
	rec := putLogin(rig, byKey, `{"mode":"off"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	if got := loginSettingsOf(t, rec); got != (loginSettingsDTO{Mode: "off"}) {
		t.Errorf("LoginSettings = %+v, want off", got)
	}
	rig.wantFreshCookie(rec, false)
	rig.wantSession("", http.StatusNoContent)
}

// api.md "Login": "it is required unless a password is already stored (PUT
// only)": switching from unset or off to password without one is 400.
func TestPutLoginSettingsPasswordRequiredWhenNoneStored(t *testing.T) {
	for _, mode := range []string{"unset", "off"} {
		for _, body := range []string{
			loginInput("password", loginUser, ""),
			`{"mode":"password","username":"alice"}`,
		} {
			t.Run(mode+" "+body, func(t *testing.T) {
				rig := newAuthRig(t, testKey, io.Discard)
				rig.seed(mode)
				before, secret := rig.stored(), rig.secret()
				rec := putLogin(rig, byKey, body)
				wantJSONError(t, rec, http.StatusBadRequest, msgLoginPasswordMissing)
				wantNoSessionCookie(t, rec)
				if after := rig.stored(); after != before {
					t.Errorf("stored login changed: %+v -> %+v", before, after)
				}
				if rig.secret() != secret {
					t.Error("session secret changed by a rejected PUT")
				}
			})
		}
	}
}

// ---------------------------------------------------------------------------
// PUT: validation.

// login.go: the same validation as the setup, each 400 with its own text; a
// rejected PUT changes nothing (stored login, session secret) and sets no
// cookie.
func TestPutLoginSettingsValidation(t *testing.T) {
	tests := []struct {
		name string
		body string
		msg  string
	}{
		{name: "mode missing", body: `{"username":"alice","password":"correct horse battery"}`, msg: msgLoginMode},
		{name: "mode apikey", body: loginInput("apikey", loginUser, loginPass), msg: msgLoginMode},
		{name: "mode setup", body: loginInput("setup", loginUser, loginPass), msg: msgLoginMode},
		{name: "mode in upper case", body: loginInput("OFF", "", ""), msg: msgLoginMode},
		{name: "user name empty", body: loginInput("password", "", ""), msg: msgLoginUsername},
		{name: "user name only spaces", body: loginInput("password", "   ", loginPass), msg: msgLoginUsername},
		{name: "user name of 65 characters", body: loginInput("password", strings.Repeat("a", 65), loginPass), msg: msgLoginUsername},
		{name: "user name of 65 multi-byte characters", body: loginInput("password", strings.Repeat("é", 65), loginPass), msg: msgLoginUsername},
		{name: "user name with a control character", body: `{"mode":"password","username":"a\u0007b","password":"correct horse battery"}`, msg: msgLoginUsername},
		{name: "user name with a tab inside", body: `{"mode":"password","username":"a\tb","password":"correct horse battery"}`, msg: msgLoginUsername},
		{name: "password of 7 bytes", body: loginInput("password", "carol", "1234567"), msg: msgLoginPasswordLength},
		{name: "password of 257 bytes", body: loginInput("password", "carol", strings.Repeat("p", 257)), msg: msgLoginPasswordLength},
		{name: "password of 129 two-byte characters", body: loginInput("password", "carol", strings.Repeat("é", 129)), msg: msgLoginPasswordLength},
		{name: "not json", body: `mode=off`},
		{name: "json array", body: `[]`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rig := newAuthRig(t, testKey, io.Discard)
			rig.seedPassword(loginUser, loginPass)
			before, secret := rig.stored(), rig.secret()
			cookie := rig.cookie(time.Now())
			rec := putLogin(rig, byKey, tt.body)
			wantJSONError(t, rec, http.StatusBadRequest, tt.msg)
			wantNoSessionCookie(t, rec)
			if after := rig.stored(); after != before {
				t.Errorf("stored login changed: %+v -> %+v", before, after)
			}
			if rig.secret() != secret {
				t.Error("session secret changed by a rejected PUT")
			}
			rig.wantSession(cookie, http.StatusNoContent)
		})
	}
}

// A stored password of 8 or 256 bytes and a user name of 64 characters are
// accepted (the boundaries of the rules above, on the PUT route).
func TestPutLoginSettingsBoundaries(t *testing.T) {
	tests := []struct {
		name string
		user string
		pass string
	}{
		{name: "shortest", user: "a", pass: "12345678"},
		{name: "longest", user: strings.Repeat("u", 64), pass: strings.Repeat("p", 256)},
		{name: "multi-byte user name of 64 characters", user: strings.Repeat("é", 64), pass: "12345678"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rig := newAuthRig(t, testKey, io.Discard)
			rec := putLogin(rig, byKey, loginInput("password", tt.user, tt.pass))
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
			}
			if got := loginSettingsOf(t, rec); got.Mode != "password" || got.Username != tt.user {
				t.Errorf("LoginSettings = %+v, want password and the user name", got)
			}
			if rec := postSession(rig, credsBody(tt.user, tt.pass)); rec.Code != http.StatusNoContent {
				t.Errorf("login with the stored pair: status = %d, want 204", rec.Code)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Sessions end.

// ui-integration.md "M8": the session secret is replaced on every login
// change, which ends every other session; changing the API key also ends
// every session. Cookies survive a restart that changes nothing.
func TestSessionsEndWhenLoginOrKeyChanges(t *testing.T) {
	t.Run("login change ends the old cookie", func(t *testing.T) {
		rig := newAuthRig(t, testKey, io.Discard)
		rig.seedPassword(loginUser, loginPass)
		old := rig.cookie(time.Now())
		rig.wantSession(old, http.StatusNoContent)
		rec := putLogin(rig, byKey, loginInput("password", loginUser, "a second password"))
		if rec.Code != http.StatusOK {
			t.Fatalf("PUT: status = %d, want 200", rec.Code)
		}
		rig.wantSession(old, http.StatusUnauthorized)
		rig.wantSession(rig.wantFreshCookie(rec, false), http.StatusNoContent)
	})

	t.Run("a cookie minted under the new secret is not valid under the old one", func(t *testing.T) {
		rig := newAuthRig(t, testKey, io.Discard)
		rig.seedPassword(loginUser, loginPass)
		oldSecret := rig.secret()
		putLogin(rig, byKey, loginInput("password", loginUser, "a second password"))
		// The old secret still produces valid-looking values that must not pass.
		rig.wantSession(mintCookie(oldSecret, testKey, time.Now()), http.StatusUnauthorized)
	})

	t.Run("another API key ends the old cookie", func(t *testing.T) {
		rig := newAuthRig(t, testKey, io.Discard)
		rig.seedPassword(loginUser, loginPass)
		old := rig.cookie(time.Now())
		rig.wantSession(old, http.StatusNoContent)

		const newKey = "test.key.api.0003"
		restarted := newRouterOn(rig.st, newKey, io.Discard)
		rec := sessionServe(restarted, sessionReq{method: http.MethodGet, path: "/api/session", cookie: old})
		wantJSONError(t, rec, http.StatusUnauthorized, authErrorMessage)
		// A cookie under the same secret and the new key works.
		rec = sessionServe(restarted, sessionReq{method: http.MethodGet, path: "/api/session", cookie: mintCookie(rig.secret(), newKey, time.Now())})
		if rec.Code != http.StatusNoContent {
			t.Errorf("cookie of the new key: status = %d, want 204", rec.Code)
		}
	})

	t.Run("a failed login change keeps the sessions", func(t *testing.T) {
		rig := newAuthRig(t, testKey, io.Discard)
		rig.seedPassword(loginUser, loginPass)
		old := rig.cookie(time.Now())
		putLogin(rig, byKey, loginInput("password", loginUser, "short"))
		rig.wantSession(old, http.StatusNoContent)
	})
}
