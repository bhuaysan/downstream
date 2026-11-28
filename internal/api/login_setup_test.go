package api

// Tests for POST /api/setup/login (docs/api.md "Login", login.go): the first
// run is open, works only while no login is stored and no server exists, and
// saves a LoginInput.

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"downstream/internal/store"
)

func postSetup(r *authRig, body string) *httptest.ResponseRecorder {
	r.t.Helper()
	return r.do(sessionReq{method: http.MethodPost, path: "/api/setup/login", body: body})
}

// ---------------------------------------------------------------------------
// Success.

// api.md "Login": POST /api/setup/login saves LoginInput and answers 204 with
// a session cookie, so the next setup steps run logged in. It needs no auth.
func TestSetupLoginPassword(t *testing.T) {
	for _, overTLS := range []bool{false, true} {
		name := "plain http"
		if overTLS {
			name = "tls"
		}
		t.Run(name, func(t *testing.T) {
			rig := newAuthRig(t, testKey, io.Discard)
			rec := rig.do(sessionReq{
				method: http.MethodPost, path: "/api/setup/login", tls: overTLS,
				body: loginInput("password", "  "+loginUser+" ", loginPass),
			})
			if rec.Code != http.StatusNoContent {
				t.Fatalf("status = %d, want 204 (body %q)", rec.Code, rec.Body.String())
			}
			if rec.Body.Len() != 0 {
				t.Errorf("body = %q, want empty", rec.Body.String())
			}
			cookie := rig.wantFreshCookie(rec, overTLS)

			// The store: mode password, trimmed user name, a hash of the password.
			got := rig.stored()
			if got.Mode != store.LoginPassword || got.Username != loginUser {
				t.Errorf("stored login = %+v, want mode password and user %q (trimmed)", got, loginUser)
			}
			if !strings.HasPrefix(got.PasswordHash, "pbkdf2-sha256$600000$") {
				t.Errorf("stored hash %q does not start with pbkdf2-sha256$600000$", got.PasswordHash)
			}
			if strings.Contains(got.PasswordHash, loginPass) || !checkPassword(got.PasswordHash, loginPass) {
				t.Errorf("stored hash does not hold exactly a hash of the password")
			}

			// The cookie authenticates GET /api/session; nothing else does.
			rig.wantSession(cookie, http.StatusNoContent)
			rig.wantSession("", http.StatusUnauthorized)
			// The mode is now password, and the user can log in with it.
			auth := rig.do(sessionReq{method: http.MethodGet, path: "/api/auth"})
			if !strings.Contains(auth.Body.String(), `"mode":"password"`) {
				t.Errorf("GET /api/auth = %q, want mode password", auth.Body.String())
			}
			if rec := postSession(rig, credsBody(loginUser, loginPass)); rec.Code != http.StatusNoContent {
				t.Errorf("login with the new password: status = %d, want 204", rec.Code)
			}
			// Settings show it.
			set := rig.do(sessionReq{method: http.MethodGet, path: "/api/settings/login", cookie: cookie})
			if set.Code != http.StatusOK {
				t.Fatalf("GET /api/settings/login: status = %d, want 200", set.Code)
			}
			if s := loginSettingsOf(t, set); s.Mode != "password" || s.Username != loginUser {
				t.Errorf("LoginSettings = %+v, want password and %q", s, loginUser)
			}
		})
	}
}

// api.md "Login": in mode off, username and password are ignored and the
// stored user and password are dropped.
func TestSetupLoginOff(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{name: "mode only", body: `{"mode":"off"}`},
		{name: "user and password ignored", body: loginInput("off", loginUser, loginPass)},
		{name: "invalid user name ignored", body: loginInput("off", "bad\x01name", "short")},
		{name: "empty user name and password", body: loginInput("off", "", "")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rig := newAuthRig(t, testKey, io.Discard)
			rec := postSetup(rig, tt.body)
			if rec.Code != http.StatusNoContent {
				t.Fatalf("status = %d, want 204 (body %q)", rec.Code, rec.Body.String())
			}
			rig.wantFreshCookie(rec, false)
			got := rig.stored()
			if got != (store.LoginSettings{Mode: store.LoginOff}) {
				t.Errorf("stored login = %+v, want mode off with no user and no hash", got)
			}
			auth := rig.do(sessionReq{method: http.MethodGet, path: "/api/auth"})
			if !strings.Contains(auth.Body.String(), `"mode":"off"`) {
				t.Errorf("GET /api/auth = %q, want mode off", auth.Body.String())
			}
			// Login off: requests pass without credentials.
			rig.wantSession("", http.StatusNoContent)
			// Plain passwords are never stored.
			if strings.Contains(got.PasswordHash, loginPass) {
				t.Errorf("hash %q contains the password", got.PasswordHash)
			}
		})
	}
}

// Setup does not need any credentials, and a present wrong or empty
// X-Api-Key does not block the open route.
func TestSetupLoginNeedsNoAuth(t *testing.T) {
	for _, header := range []map[string]string{nil, {"X-Api-Key": "wrong"}} {
		rig := newAuthRig(t, testKey, io.Discard)
		rec := rig.do(sessionReq{method: http.MethodPost, path: "/api/setup/login", header: header, body: loginInput("off", "", "")})
		if rec.Code != http.StatusNoContent {
			t.Errorf("header %v: status = %d, want 204", header, rec.Code)
		}
	}
}

// ---------------------------------------------------------------------------
// Validation.

// login.go: validation of LoginInput, each 400 with its own text. Setup
// always needs a password in mode password.
func TestSetupLoginValidation(t *testing.T) {
	long64 := strings.Repeat("a", 64)
	long65 := strings.Repeat("a", 65)
	runes64 := strings.Repeat("é", 64) // 128 bytes: the limit counts characters
	runes65 := strings.Repeat("é", 65)
	pass256 := strings.Repeat("p", 256)
	pass257 := strings.Repeat("p", 257)

	tests := []struct {
		name string
		body string
		want int    // 204 or 400
		msg  string // for 400
	}{
		// --- mode
		{name: "mode missing", body: `{"username":"alice","password":"correct horse battery"}`, want: 400, msg: msgLoginMode},
		{name: "mode empty", body: loginInput("", loginUser, loginPass), want: 400, msg: msgLoginMode},
		{name: "mode apikey", body: loginInput("apikey", loginUser, loginPass), want: 400, msg: msgLoginMode},
		{name: "mode setup", body: loginInput("setup", loginUser, loginPass), want: 400, msg: msgLoginMode},
		{name: "mode in upper case", body: loginInput("Password", loginUser, loginPass), want: 400, msg: msgLoginMode},
		{name: "mode with a space", body: loginInput("password ", loginUser, loginPass), want: 400, msg: msgLoginMode},
		{name: "mode null", body: `{"mode":null,"username":"alice","password":"correct horse battery"}`, want: 400, msg: msgLoginMode},

		// --- user name (trimmed), 1 to 64 characters, no control characters
		{name: "user name missing", body: `{"mode":"password","password":"correct horse battery"}`, want: 400, msg: msgLoginUsername},
		{name: "user name empty", body: loginInput("password", "", loginPass), want: 400, msg: msgLoginUsername},
		{name: "user name only spaces", body: loginInput("password", "   ", loginPass), want: 400, msg: msgLoginUsername},
		{name: "user name only tabs and newlines", body: loginInput("password", "\t\n ", loginPass), want: 400, msg: msgLoginUsername},
		{name: "user name of 1 character", body: loginInput("password", "a", loginPass), want: 204},
		{name: "user name of 64 characters", body: loginInput("password", long64, loginPass), want: 204},
		{name: "user name of 65 characters", body: loginInput("password", long65, loginPass), want: 400, msg: msgLoginUsername},
		{name: "user name of 64 characters plus spaces is trimmed first", body: loginInput("password", " "+long64+" ", loginPass), want: 204},
		{name: "user name of 64 multi-byte characters", body: loginInput("password", runes64, loginPass), want: 204},
		{name: "user name of 65 multi-byte characters", body: loginInput("password", runes65, loginPass), want: 400, msg: msgLoginUsername},
		{name: "user name with a space inside", body: loginInput("password", "alice smith", loginPass), want: 204},
		{name: "user name with a control character", body: `{"mode":"password","username":"al\u0001ce","password":"correct horse battery"}`, want: 400, msg: msgLoginUsername},
		{name: "user name with a NUL", body: `{"mode":"password","username":"al\u0000ce","password":"correct horse battery"}`, want: 400, msg: msgLoginUsername},
		{name: "user name with a tab inside", body: `{"mode":"password","username":"al\tice","password":"correct horse battery"}`, want: 400, msg: msgLoginUsername},
		{name: "user name with a newline inside", body: `{"mode":"password","username":"al\nice","password":"correct horse battery"}`, want: 400, msg: msgLoginUsername},
		{name: "user name with a carriage return inside", body: `{"mode":"password","username":"al\rice","password":"correct horse battery"}`, want: 400, msg: msgLoginUsername},

		// --- password: required for setup, 8 to 256 bytes
		{name: "password missing", body: `{"mode":"password","username":"alice"}`, want: 400, msg: msgLoginPasswordMissing},
		{name: "password empty", body: loginInput("password", loginUser, ""), want: 400, msg: msgLoginPasswordMissing},
		{name: "password null", body: `{"mode":"password","username":"alice","password":null}`, want: 400, msg: msgLoginPasswordMissing},
		{name: "password of 1 byte", body: loginInput("password", loginUser, "x"), want: 400, msg: msgLoginPasswordLength},
		{name: "password of 7 bytes", body: loginInput("password", loginUser, "1234567"), want: 400, msg: msgLoginPasswordLength},
		{name: "password of 8 bytes", body: loginInput("password", loginUser, "12345678"), want: 204},
		{name: "password of 256 bytes", body: loginInput("password", loginUser, pass256), want: 204},
		{name: "password of 257 bytes", body: loginInput("password", loginUser, pass257), want: 400, msg: msgLoginPasswordLength},
		// The limits are bytes (api.md "8 to 256 bytes"), not characters.
		{name: "password of 4 two-byte characters is 8 bytes", body: loginInput("password", loginUser, "éééé"), want: 204},
		{name: "password of 3 two-byte characters is 6 bytes", body: loginInput("password", loginUser, "ééé"), want: 400, msg: msgLoginPasswordLength},
		{name: "password of 128 two-byte characters is 256 bytes", body: loginInput("password", loginUser, strings.Repeat("é", 128)), want: 204},
		{name: "password of 129 two-byte characters is 258 bytes", body: loginInput("password", loginUser, strings.Repeat("é", 129)), want: 400, msg: msgLoginPasswordLength},
		// The password is not trimmed: 8 spaces are a legal password, " abcdef " is 8 bytes.
		{name: "password with surrounding spaces is not trimmed", body: loginInput("password", loginUser, " abcdef "), want: 204},

		// --- bad JSON
		{name: "not json", body: `mode=password`, want: 400},
		{name: "json array", body: `[]`, want: 400},
		{name: "wrong types", body: `{"mode":5}`, want: 400},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rig := newAuthRig(t, testKey, io.Discard)
			rec := postSetup(rig, tt.body)
			if tt.want == http.StatusNoContent {
				if rec.Code != http.StatusNoContent {
					t.Fatalf("status = %d, want 204 (body %q)", rec.Code, rec.Body.String())
				}
				rig.wantFreshCookie(rec, false)
				if rig.stored().Mode != store.LoginPassword {
					t.Errorf("stored mode = %q, want password", rig.stored().Mode)
				}
				return
			}
			wantJSONError(t, rec, tt.want, tt.msg)
			wantNoSessionCookie(t, rec)
			// A rejected input changes nothing and leaves the setup open.
			if got := rig.stored(); got != (store.LoginSettings{}) {
				t.Errorf("stored login = %+v after a 400, want nothing stored", got)
			}
			if rec := postSetup(rig, loginInput("off", "", "")); rec.Code != http.StatusNoContent {
				t.Errorf("setup after a rejected input: status = %d, want 204 (the window stays open)", rec.Code)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Setup is over.

// api.md "Login": 409 "Setup is already done. Log in instead." once a login
// exists or a server exists; nothing changes then.
func TestSetupLoginConflict(t *testing.T) {
	tests := []struct {
		name  string
		setup func(r *authRig)
		body  string
	}{
		{name: "password stored", setup: func(r *authRig) { r.seedPassword("bob", "another password") }, body: loginInput("password", loginUser, loginPass)},
		{name: "off stored", setup: func(r *authRig) { r.seedOff() }, body: loginInput("password", loginUser, loginPass)},
		{name: "off stored, off requested", setup: func(r *authRig) { r.seedOff() }, body: loginInput("off", "", "")},
		{name: "a server exists", setup: func(r *authRig) { r.addServer() }, body: loginInput("password", loginUser, loginPass)},
		{name: "a server exists, off requested", setup: func(r *authRig) { r.addServer() }, body: loginInput("off", "", "")},
		{name: "server and password", setup: func(r *authRig) { r.addServer(); r.seedPassword("bob", "another password") }, body: loginInput("off", "", "")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rig := newAuthRig(t, testKey, io.Discard)
			tt.setup(rig)
			before, secret := rig.stored(), rig.secret()
			rec := postSetup(rig, tt.body)
			wantJSONError(t, rec, http.StatusConflict, msgSetupDone)
			wantNoSessionCookie(t, rec)
			if after := rig.stored(); after != before {
				t.Errorf("stored login changed: %+v -> %+v", before, after)
			}
			if got := rig.secret(); got != secret {
				t.Error("session secret changed by a refused setup")
			}
		})
	}
}

// The window closes after the first successful call.
func TestSetupLoginOnlyOnce(t *testing.T) {
	rig := newAuthRig(t, testKey, io.Discard)
	if rec := postSetup(rig, loginInput("password", loginUser, loginPass)); rec.Code != http.StatusNoContent {
		t.Fatalf("first setup: status = %d, want 204 (body %q)", rec.Code, rec.Body.String())
	}
	stored := rig.stored()
	wantJSONError(t, postSetup(rig, loginInput("password", "mallory", "attacker password")), http.StatusConflict, msgSetupDone)
	wantJSONError(t, postSetup(rig, loginInput("off", "", "")), http.StatusConflict, msgSetupDone)
	if got := rig.stored(); got != stored {
		t.Errorf("the second setup changed the stored login: %+v -> %+v", stored, got)
	}
	if rec := postSession(rig, credsBody(loginUser, loginPass)); rec.Code != http.StatusNoContent {
		t.Errorf("login with the first password: status = %d, want 204", rec.Code)
	}
}

// ui-integration.md "M8": the window closes once a server exists, also after
// it was open: adding a server ends the setup.
func TestSetupLoginClosesWhenServerIsAdded(t *testing.T) {
	rig := newAuthRig(t, testKey, io.Discard)
	rig.addServer()
	wantJSONError(t, postSetup(rig, loginInput("off", "", "")), http.StatusConflict, msgSetupDone)
	if got := rig.stored(); got != (store.LoginSettings{}) {
		t.Errorf("stored login = %+v, want nothing stored", got)
	}
	auth := rig.do(sessionReq{method: http.MethodGet, path: "/api/auth"})
	if !strings.Contains(auth.Body.String(), `"mode":"apikey"`) {
		t.Errorf("GET /api/auth = %q, want mode apikey", auth.Body.String())
	}
}

// api.md "Login": "The 409 is checked before the body is validated or a
// password hashed, so a closed setup costs no hashing." On a closed setup
// an invalid body is 409 msgSetupDone, never 400, and nothing changes.
func TestSetupLoginClosedChecksWindowBeforeBody(t *testing.T) {
	bodies := []struct {
		name string
		body string
	}{
		{name: "unknown mode", body: loginInput("bogus", loginUser, loginPass)},
		{name: "mode missing", body: `{"username":"alice","password":"correct horse battery"}`},
		{name: "password too short", body: loginInput("password", loginUser, "x")},
		{name: "password missing", body: `{"mode":"password","username":"alice"}`},
		{name: "password too long", body: loginInput("password", loginUser, strings.Repeat("p", 257))},
		{name: "user name empty", body: loginInput("password", "", loginPass)},
		{name: "user name with a control character", body: `{"mode":"password","username":"al\u0001ce","password":"correct horse battery"}`},
		{name: "not json", body: `mode=password`},
		{name: "empty body", body: ``},
		{name: "wrong types", body: `{"mode":5}`},
		{name: "json array", body: `[]`},
	}
	states := []struct {
		name  string
		setup func(r *authRig)
	}{
		{name: "password stored", setup: func(r *authRig) { r.seedPassword("bob", "another password") }},
		{name: "off stored", setup: func(r *authRig) { r.seedOff() }},
		{name: "a server exists", setup: func(r *authRig) { r.addServer() }},
		// store.SetupOpen: any stored setting but the session secret closes it.
		{name: "a search was made", setup: func(r *authRig) {
			if err := r.st.AddRecentSearch(r.t.Context(), "ubuntu", time.Now()); err != nil {
				r.t.Fatalf("store.AddRecentSearch: %v", err)
			}
		}},
	}
	for _, s := range states {
		for _, b := range bodies {
			t.Run(s.name+", "+b.name, func(t *testing.T) {
				rig := newAuthRig(t, testKey, io.Discard)
				s.setup(rig)
				before, secret := rig.stored(), rig.secret()
				rec := postSetup(rig, b.body)
				wantJSONError(t, rec, http.StatusConflict, msgSetupDone)
				wantNoSessionCookie(t, rec)
				if after := rig.stored(); after != before {
					t.Errorf("stored login changed: %+v -> %+v", before, after)
				}
				if got := rig.secret(); got != secret {
					t.Error("session secret changed by a refused setup")
				}
			})
		}
	}
}

// The same bodies are still 400 while the window is open (the order is
// 409 first, then validation, not "no validation").
func TestSetupLoginOpenStillValidatesBody(t *testing.T) {
	rig := newAuthRig(t, testKey, io.Discard)
	wantJSONError(t, postSetup(rig, loginInput("bogus", loginUser, loginPass)), http.StatusBadRequest, msgLoginMode)
	wantJSONError(t, postSetup(rig, loginInput("password", loginUser, "x")), http.StatusBadRequest, msgLoginPasswordLength)
}
