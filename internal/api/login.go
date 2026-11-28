package api

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"downstream/internal/store"
)

// Web UI login (docs/api.md "Session" and "Login", docs/ui-integration.md
// "M8: user name and password").
//
// Behaviour the implementation must keep (the tests pin it):
//   - GET /api/auth (no auth) answers authInfoDTO. Mode: the stored login
//     mode; when nothing is stored, "setup" if store.SetupOpen, else
//     "apikey".
//   - POST /api/session (no auth) takes {"username","password"} or
//     {"apiKey"}. Neither or both: 400 msgLoginBadBody. The API key works
//     in every mode (wrong: 401 loginRejectedMessage). User and password
//     work only in mode password; a wrong pair or another mode: 401
//     msgLoginWrongPassword. The user name is trimmed before comparing.
//     Every 401 counts as a failure in the limiter; while the limiter is
//     full the answer is 429 msgLoginTooMany without checking anything.
//   - POST /api/setup/login (no auth) takes loginInputDTO; only while
//     store.SetupOpen holds (store.SetupLogin), else
//     409 msgSetupDone. Success: 204 and a fresh session cookie.
//   - GET /api/settings/login (auth) answers loginSettingsDTO.
//   - PUT /api/settings/login (auth) takes loginInputDTO, stores it
//     (store.SetLogin, which replaces the session secret), answers the
//     new loginSettingsDTO and sets a fresh session cookie.
//   - Validation of loginInputDTO, each 400: mode not "password"/"off":
//     msgLoginMode; user name (trimmed) empty, over maxUsernameLen runes
//     or with a control character: msgLoginUsername; password missing in
//     mode password when none is stored (always for setup):
//     msgLoginPasswordMissing; password outside
//     minPasswordLen..maxPasswordLen bytes: msgLoginPasswordLength. An
//     empty password on PUT keeps the stored hash (when the mode stays
//     password). In mode off user name and password are ignored.
//   - Never log a password, hash, session secret or cookie value.
const (
	msgLoginWrongPassword   = "That user name or password is not right."
	msgLoginBadBody         = "Send a user name and password, or the API key."
	msgLoginTooMany         = "Too many failed logins. Wait a minute and try again."
	msgSetupDone            = "Setup is already done. Log in instead."
	msgLoginMode            = `mode must be "password" or "off".`
	msgLoginUsername        = "The user name must be 1 to 64 characters."
	msgLoginPasswordMissing = "Choose a password."
	msgLoginPasswordLength  = "The password must be 8 to 256 characters long."
)

// Failed-login limit: loginMaxFailures failed POST /api/session within
// loginFailureWindow, counted for the whole daemon.
const (
	loginMaxFailures   = 10
	loginFailureWindow = time.Minute
)

// authInfoDTO is AuthInfo.
type authInfoDTO struct {
	Mode string `json:"mode"`
}

// loginInputDTO is LoginInput.
type loginInputDTO struct {
	Mode     string `json:"mode"`
	Username string `json:"username"`
	Password string `json:"password"`
}

// loginSettingsDTO is LoginSettings. Username is "" unless Mode is
// "password".
type loginSettingsDTO struct {
	Mode     string `json:"mode"`
	Username string `json:"username"`
}

// loginLimiter counts failed logins in a sliding window. It is owned by
// the router (one per NewRouter) and needs no goroutine. Safe for
// concurrent use.
type loginLimiter struct {
	mu       sync.Mutex
	now      func() time.Time
	max      int
	window   time.Duration
	failures []time.Time
	inflight int
}

// newLoginLimiter returns a limiter that is full while max failures lie
// within window before now(). A nil now uses time.Now.
func newLoginLimiter(maxFailures int, window time.Duration, now func() time.Time) *loginLimiter {
	if now == nil {
		now = time.Now
	}
	return &loginLimiter{now: now, max: maxFailures, window: window}
}

// full reports whether max failures lie within the window; it drops
// failures older than the window.
func (l *loginLimiter) full() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.prune(l.now())
	return len(l.failures) >= l.max
}

// fail records a failed login at now().
func (l *loginLimiter) fail() {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.prune(now)
	l.failures = append(l.failures, now)
}

// begin reserves a slot for one login check. It reports false, and
// reserves nothing, while the failures in the window plus the checks still
// in flight reach max. Every true must be followed by exactly one end.
func (l *loginLimiter) begin() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.prune(l.now())
	if len(l.failures)+l.inflight >= l.max {
		return false
	}
	l.inflight++
	return true
}

// end releases the slot taken by begin. failed records a failure at now()
// (as fail does); otherwise the slot is dropped.
func (l *loginLimiter) end(failed bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.inflight > 0 {
		l.inflight--
	}
	now := l.now()
	l.prune(now)
	if failed {
		l.failures = append(l.failures, now)
	}
}

// prune drops the failures that are a full window old or older. The caller
// holds mu.
func (l *loginLimiter) prune(now time.Time) {
	cutoff := now.Add(-l.window)
	i := 0
	for i < len(l.failures) && !l.failures[i].After(cutoff) {
		i++
	}
	l.failures = l.failures[i:]
}

// loginMode is the mode the API reports: the stored one, else "setup" on an
// empty install and "apikey" on a used one.
func (h *handlers) loginMode(ctx context.Context) (string, error) {
	l, err := h.deps.Store.Login(ctx)
	if err != nil {
		return "", err //nolint:wrapcheck // wrapped by the store
	}
	if l.Mode != store.LoginUnset {
		return string(l.Mode), nil
	}
	open, err := h.deps.Store.SetupOpen(ctx)
	if err != nil {
		return "", err //nolint:wrapcheck // wrapped by the store
	}
	if open {
		return "setup", nil
	}
	return "apikey", nil
}

// getAuth serves GET /api/auth.
func (h *handlers) getAuth(w http.ResponseWriter, r *http.Request) {
	mode, err := h.loginMode(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, authInfoDTO{Mode: mode})
}

// setSessionCookie sets a fresh session cookie, keyed with the current
// session secret.
func (h *handlers) setSessionCookie(w http.ResponseWriter, r *http.Request) error {
	secret, err := h.deps.Store.SessionSecret(r.Context())
	if err != nil {
		return err //nolint:wrapcheck // wrapped by the store
	}
	http.SetCookie(w, sessionCookie(r, newSessionValue(sessionKey(secret, h.deps.APIKey), time.Now()),
		int(sessionLifetime/time.Second)))
	return nil
}

// hasControl reports whether s has a control character.
func hasControl(s string) bool {
	return strings.IndexFunc(s, unicode.IsControl) >= 0
}

// validateLogin checks in and returns the settings to store. keep is the
// stored hash that an empty password keeps; "" when there is none. It
// answers a 400 text, or "" when in is valid.
func validateLogin(in loginInputDTO, keep string) (store.LoginSettings, string) {
	switch in.Mode {
	case string(store.LoginOff):
		return store.LoginSettings{Mode: store.LoginOff}, ""
	case string(store.LoginPassword):
	default:
		return store.LoginSettings{}, msgLoginMode
	}
	user := strings.TrimSpace(in.Username)
	if user == "" || utf8.RuneCountInString(user) > maxUsernameLen || hasControl(user) {
		return store.LoginSettings{}, msgLoginUsername
	}
	l := store.LoginSettings{Mode: store.LoginPassword, Username: user, PasswordHash: keep}
	if in.Password == "" {
		if keep == "" {
			return store.LoginSettings{}, msgLoginPasswordMissing
		}
		return l, ""
	}
	if len(in.Password) < minPasswordLen || len(in.Password) > maxPasswordLen {
		return store.LoginSettings{}, msgLoginPasswordLength
	}
	return l, "" // the caller hashes the password
}

// prepareLogin decodes and validates the body of a login write. It answers
// the error itself and returns false on failure. keepHash is the stored
// hash an empty password keeps ("" for the setup).
func (h *handlers) prepareLogin(w http.ResponseWriter, r *http.Request, keepHash string) (store.LoginSettings, bool) {
	var in loginInputDTO
	if !decodeJSON(w, r, &in) {
		return store.LoginSettings{}, false
	}
	l, msg := validateLogin(in, keepHash)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return store.LoginSettings{}, false
	}
	if l.Mode == store.LoginPassword && in.Password != "" {
		hash, err := hashPassword(in.Password)
		if err != nil {
			h.fail(w, r, err)
			return store.LoginSettings{}, false
		}
		l.PasswordHash = hash
	}
	return l, true
}

// setupLogin serves POST /api/setup/login.
func (h *handlers) setupLogin(w http.ResponseWriter, r *http.Request) {
	open, err := h.deps.Store.SetupOpen(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if !open {
		writeError(w, http.StatusConflict, msgSetupDone)
		return
	}
	l, ok := h.prepareLogin(w, r, "")
	if !ok {
		return
	}
	if err := h.deps.Store.SetupLogin(r.Context(), l); err != nil {
		h.failConflict(w, r, err, msgSetupDone, err)
		return
	}
	if err := h.setSessionCookie(w, r); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func toLoginSettingsDTO(l store.LoginSettings) loginSettingsDTO {
	switch l.Mode {
	case store.LoginPassword:
		return loginSettingsDTO{Mode: string(l.Mode), Username: l.Username}
	case store.LoginOff:
		return loginSettingsDTO{Mode: string(l.Mode)}
	default:
		return loginSettingsDTO{Mode: "apikey"}
	}
}

// getLoginSettings serves GET /api/settings/login.
func (h *handlers) getLoginSettings(w http.ResponseWriter, r *http.Request) {
	l, err := h.deps.Store.Login(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toLoginSettingsDTO(l))
}

// putLoginSettings serves PUT /api/settings/login.
func (h *handlers) putLoginSettings(w http.ResponseWriter, r *http.Request) {
	cur, err := h.deps.Store.Login(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	l, ok := h.prepareLogin(w, r, cur.PasswordHash)
	if !ok {
		return
	}
	if err := h.deps.Store.SetLogin(r.Context(), l); err != nil {
		h.fail(w, r, err)
		return
	}
	if err := h.setSessionCookie(w, r); err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toLoginSettingsDTO(l))
}
