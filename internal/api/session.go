package api

import "net/http"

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
// over TLS. Phase B adds the constants, the value helpers and the
// middleware that accepts the cookie next to X-Api-Key.

// login serves POST /api/session without authentication: a JSON body
// {"apiKey": "..."} whose key matches Deps.APIKey (constant-time compare)
// gets 204 and a fresh session cookie; a wrong or missing key gets 401 "That API key is not
// right. ..." (logged at WARN like every 401, never with the key); bad
// JSON 400.
func (h *handlers) login(w http.ResponseWriter, _ *http.Request) {
	writeError(w, http.StatusNotImplemented, "not implemented")
}

// getSession serves GET /api/session behind the auth middleware: 204 when
// the request is authenticated (cookie or X-Api-Key), else the
// middleware's 401. The UI uses it to tell "logged out" from "daemon
// down" after the event stream closes.
func (h *handlers) getSession(w http.ResponseWriter, _ *http.Request) {
	writeError(w, http.StatusNotImplemented, "not implemented")
}

// logout serves DELETE /api/session without authentication: it always
// answers 204 and clears the cookie (same name and path, Max-Age=0), so an
// expired cookie can be removed too. The value itself stays valid until it
// expires or the API key changes; the cookie is HttpOnly, so only this
// browser held it.
func (h *handlers) logout(w http.ResponseWriter, _ *http.Request) {
	writeError(w, http.StatusNotImplemented, "not implemented")
}
