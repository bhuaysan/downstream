package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"downstream/internal/config"
	"downstream/internal/store"
)

// Browser sessions (docs/ui-integration.md, "Browser auth"). The web UI
// trades the API key once for a session cookie, because EventSource cannot
// send X-Api-Key. Other API clients keep sending the header.
//
// The cookie value is stateless, so it survives a restart:
//
//	v2.<issued unix seconds>.<base64url(HMAC-SHA256(session secret + API key, "downstream session v2|" + issued))>
//
// The session secret (store.SessionSecret) changes with every login
// change, so those end every session; so does changing the API key.
//
// A value is valid when the MAC matches and issued lies at most 30 days
// before now (and at most one minute in the future).
//
// Cookie: name downstream_session, Path=/api, HttpOnly, SameSite=Strict,
// Max-Age 30 days (not extended by use), Secure when the request
// came in over TLS or via a trusted proxy that reports https (see
// secureRequest).
const (
	sessionCookieKey  = "downstream_session"
	sessionCookiePath = "/api"
	sessionLifetime   = 30 * 24 * time.Hour
	sessionMaxSkew    = time.Minute
	sessionMACPrefix  = "downstream session v2|"
	sessionVersion    = "v2"

	loginRejectedMessage = "That API key is not right. It is in the file api_key in Downstream's data folder, or api_key in config.yaml."
)

// sessionKey is the MAC key of the session cookies.
func sessionKey(secret, apiKey string) string {
	return secret + apiKey
}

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

// secureRequest reports whether the session cookie gets the Secure flag
// (docs/api.md, "Secure flag"): the request arrived over TLS, or its TCP
// peer is a trusted proxy and sent exactly one X-Forwarded-Proto header
// equal to https. No other forwarded header is read.
func secureRequest(r *http.Request, trusted config.TrustedProxies) bool {
	if r.TLS != nil {
		return true
	}
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil || !trusted.Contains(peer.Addr()) {
		return false
	}
	v := r.Header.Values("X-Forwarded-Proto")
	return len(v) == 1 && strings.EqualFold(strings.TrimSpace(v[0]), "https")
}

// sessionCookie builds the session cookie; secure comes from secureRequest.
func sessionCookie(secure bool, value string, maxAge int) *http.Cookie {
	// Secure is not always true on purpose: secureRequest sets it for TLS or a
	// trusted proxy's https, and plain-HTTP LAN setups must still log in.
	return &http.Cookie{ //nolint:gosec // G124: see the comment above.
		Name:     sessionCookieKey,
		Value:    value,
		Path:     sessionCookiePath,
		MaxAge:   maxAge,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   secure,
	}
}

// login serves POST /api/session without authentication. The body is
// {"username", "password"} or {"apiKey"}; the API key works in every login
// mode, the pair only in mode password. Success is 204 and a fresh session
// cookie. A wrong key is 401 loginRejectedMessage, a wrong pair (or a pair
// in another mode) 401 msgLoginWrongPassword; both count as a failure in
// the limiter, and while it is full every well-formed attempt is 429 without
// checking anything. The body is read and checked first: neither or both
// kinds is 400, bad JSON too (413 when too large), and a body not in within
// loginBodyTimeout is 408; none of these touch the limiter or hold a slot.
// Nothing of the body is logged.
func (h *handlers) login(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Username *string `json:"username"`
		Password *string `json:"password"`
		APIKey   *string `json:"apiKey"`
	}
	if !h.decodeLoginBody(w, r, &body) {
		return
	}
	hasKey := body.APIKey != nil && *body.APIKey != ""
	hasPair := (body.Username != nil && *body.Username != "") || (body.Password != nil && *body.Password != "")
	if hasKey == hasPair {
		writeError(w, http.StatusBadRequest, msgLoginBadBody)
		return
	}
	if !h.limiter.begin() {
		writeError(w, http.StatusTooManyRequests, msgLoginTooMany)
		return
	}
	failed := false
	defer func() { h.limiter.end(failed) }()
	var ok bool
	msg := loginRejectedMessage
	if hasKey {
		want := []byte(h.deps.APIKey)
		ok = len(want) > 0 && subtle.ConstantTimeCompare([]byte(*body.APIKey), want) == 1
	} else {
		msg = msgLoginWrongPassword
		var err error
		if ok, err = h.checkLogin(r.Context(), deref(body.Username), deref(body.Password)); err != nil {
			h.fail(w, r, err)
			return
		}
	}
	if !ok {
		failed = true
		writeError(w, http.StatusUnauthorized, msg)
		return
	}
	if err := h.setSessionCookie(w, r); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// checkLogin reports whether the pair matches the stored login. The user
// name is trimmed; it and the password are checked in constant time.
func (h *handlers) checkLogin(ctx context.Context, user, password string) (bool, error) {
	l, err := h.deps.Store.Login(ctx)
	if err != nil {
		return false, err //nolint:wrapcheck // wrapped by the store
	}
	if l.Mode != store.LoginPassword {
		return false, nil
	}
	userOK := subtle.ConstantTimeCompare([]byte(strings.TrimSpace(user)), []byte(l.Username)) == 1
	passOK := checkPassword(l.PasswordHash, password)
	return userOK && passOK, nil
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
// browser held it. Open event streams opened with that cookie value end.
func (h *handlers) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookieKey); err == nil {
		h.streams.end(c.Value)
	}
	http.SetCookie(w, sessionCookie(secureRequest(r, h.deps.TrustedProxies), "", -1))
	w.WriteHeader(http.StatusNoContent)
}
