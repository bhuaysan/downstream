package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Browser sessions (docs/ui-integration.md, "Browser auth"). The web UI
// trades the API key once for a session cookie, because EventSource cannot
// send X-Api-Key. Other API clients keep sending the header.
//
// The cookie value is stateless, so it survives a restart:
//
//	v1.<issued unix seconds>.<base64url(HMAC-SHA256(API key, "downstream session v1|" + issued))>
//
// A value is valid when the MAC matches and issued lies at most 30 days
// before now (and at most one minute in the future).
// Changing the API key ends every session.
//
// Cookie: name downstream_session, Path=/api, HttpOnly, SameSite=Strict,
// Max-Age 30 days (not extended by use), Secure when the request came in
// over TLS.
const (
	sessionCookieKey  = "downstream_session"
	sessionCookiePath = "/api"
	sessionLifetime   = 30 * 24 * time.Hour
	sessionMaxSkew    = time.Minute
	sessionMACPrefix  = "downstream session v1|"
	sessionVersion    = "v1"

	loginRejectedMessage = "That API key is not right. It is in the file api_key in Downstream's data folder, or api_key in config.yaml."
)

func sessionMAC(key, issued string) []byte {
	m := hmac.New(sha256.New, []byte(key))
	m.Write([]byte(sessionMACPrefix + issued))
	return m.Sum(nil)
}

// newSessionValue returns the cookie value for key issued at now.
func newSessionValue(key string, now time.Time) string {
	issued := strconv.FormatInt(now.Unix(), 10)
	return sessionVersion + "." + issued + "." + base64.RawURLEncoding.EncodeToString(sessionMAC(key, issued))
}

// validSession reports whether value is a session cookie value minted under
// key and not older than sessionLifetime. An empty key never validates.
func validSession(key, value string, now time.Time) bool {
	if key == "" {
		return false
	}
	parts := strings.Split(value, ".")
	if len(parts) != 3 || parts[0] != sessionVersion {
		return false
	}
	issued := parts[1]
	if issued == "" || issued[0] < '0' || issued[0] > '9' {
		return false
	}
	secs, err := strconv.ParseInt(issued, 10, 64)
	if err != nil || secs < 0 || strconv.FormatInt(secs, 10) != issued {
		return false
	}
	got, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || !hmac.Equal(got, sessionMAC(key, issued)) {
		return false
	}
	age := now.Sub(time.Unix(secs, 0))
	return age >= -sessionMaxSkew && age <= sessionLifetime
}

func sessionCookie(r *http.Request, value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     sessionCookieKey,
		Value:    value,
		Path:     sessionCookiePath,
		MaxAge:   maxAge,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   r.TLS != nil,
	}
}

// login serves POST /api/session without authentication: a JSON body
// {"apiKey": "..."} whose key matches Deps.APIKey (constant-time compare)
// gets 204 and a fresh session cookie; a wrong or missing key gets 401 "That API key is not
// right. ..." (logged at WARN like every 401, never with the key); bad
// JSON 400.
func (h *handlers) login(w http.ResponseWriter, r *http.Request) {
	var body struct {
		APIKey string `json:"apiKey"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	want := []byte(h.deps.APIKey)
	if len(want) == 0 || subtle.ConstantTimeCompare([]byte(body.APIKey), want) != 1 {
		writeError(w, http.StatusUnauthorized, loginRejectedMessage)
		return
	}
	http.SetCookie(w, sessionCookie(r, newSessionValue(h.deps.APIKey, time.Now()), int(sessionLifetime/time.Second)))
	w.WriteHeader(http.StatusNoContent)
}

// getSession serves GET /api/session behind the auth middleware: 204 when
// the request is authenticated (cookie or X-Api-Key), else the
// middleware's 401. The UI uses it to tell "logged out" from "daemon
// down" after the event stream closes.
func (h *handlers) getSession(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

// logout serves DELETE /api/session without authentication: it always
// answers 204 and clears the cookie (same name and path, Max-Age=0), so an
// expired cookie can be removed too. The value itself stays valid until it
// expires or the API key changes; the cookie is HttpOnly, so only this
// browser held it.
func (h *handlers) logout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, sessionCookie(r, "", -1))
	w.WriteHeader(http.StatusNoContent)
}
