package api

import (
	"net/http"
	"testing"
)

// docs/api.md "Settings": GET and PUT /api/settings/downloads carry
// DownloadSettings {speedLimit: number|null, cleanupAfterSuccess: bool}.
// They replace PUT /api/settings/speed-limit.

// downloads returns GET /api/settings/downloads after checking its shape.
func (e *testEnv) downloads(t *testing.T) map[string]any {
	t.Helper()
	d := e.get(t, "/api/settings/downloads").want(t, http.StatusOK).object(t)
	assertKeys(t, "DownloadSettings", d, "speedLimit", "cleanupAfterSuccess")
	if !isNull(d, "speedLimit") {
		num(t, "DownloadSettings", d, "speedLimit")
	}
	boolean(t, "DownloadSettings", d, "cleanupAfterSuccess")
	return d
}

// putDownloads sends PUT /api/settings/downloads.
func (e *testEnv) putDownloads(t *testing.T, body any) response {
	t.Helper()
	return e.send(t, http.MethodPut, "/api/settings/downloads", body)
}

// docs/api.md Settings and the store: cleanup defaults to true, no limit
// is null.
func TestGetDownloadSettingsDefaults(t *testing.T) {
	env := newEnv(t, envOpts{})
	d := env.downloads(t)
	assertNull(t, "DownloadSettings", d, "speedLimit")
	if !boolean(t, "DownloadSettings", d, "cleanupAfterSuccess") {
		t.Error("cleanupAfterSuccess = false on a new database, want true")
	}
}

// GET works without the engine: both values come from the store.
func TestGetDownloadSettingsWithoutRunningEngine(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	if err := env.st.SetSpeedLimit(t.Context(), 2048); err != nil {
		t.Fatalf("store.SetSpeedLimit: %v", err)
	}
	if err := env.st.SetCleanupAfterSuccess(t.Context(), false); err != nil {
		t.Fatalf("store.SetCleanupAfterSuccess: %v", err)
	}
	d := env.downloads(t)
	if got := num(t, "DownloadSettings", d, "speedLimit"); got != 2048 {
		t.Errorf("speedLimit = %v, want 2048", got)
	}
	if boolean(t, "DownloadSettings", d, "cleanupAfterSuccess") {
		t.Error("cleanupAfterSuccess = true, want false")
	}
}

// handlers: PUT with a full body answers 200 with the stored settings; Status
// shows the limit; null removes it.
func TestPutDownloadSettings(t *testing.T) {
	steps := []struct {
		name        string
		body        string
		wantLimit   any // nil or a number
		wantCleanup bool
	}{
		{name: "set limit and cleanup off", body: `{"speedLimit":1048576,"cleanupAfterSuccess":false}`, wantLimit: float64(1048576), wantCleanup: false},
		{name: "null removes the limit", body: `{"speedLimit":null,"cleanupAfterSuccess":false}`, wantLimit: nil, wantCleanup: false},
		{name: "cleanup on again", body: `{"speedLimit":5000,"cleanupAfterSuccess":true}`, wantLimit: float64(5000), wantCleanup: true},
		// engine.SetSpeedLimit: 0 means no limit, so the stored settings
		// show null. Decision (the contract does not name 0).
		{name: "zero means no limit", body: `{"speedLimit":0,"cleanupAfterSuccess":true}`, wantLimit: nil, wantCleanup: true},
		{name: "large limit", body: `{"speedLimit":1099511627776,"cleanupAfterSuccess":true}`, wantLimit: float64(1 << 40), wantCleanup: true},
	}

	env := newEnv(t, envOpts{})
	for _, step := range steps {
		t.Run(step.name, func(t *testing.T) {
			check := func(what string, d map[string]any) {
				t.Helper()
				if step.wantLimit == nil {
					assertNull(t, what, d, "speedLimit")
				} else if got := num(t, what, d, "speedLimit"); got != step.wantLimit {
					t.Errorf("%s.speedLimit = %v, want %v", what, got, step.wantLimit)
				}
				if got := boolean(t, what, d, "cleanupAfterSuccess"); got != step.wantCleanup {
					t.Errorf("%s.cleanupAfterSuccess = %v, want %v", what, got, step.wantCleanup)
				}
			}

			res := env.putDownloads(t, step.body).want(t, http.StatusOK).object(t)
			assertKeys(t, "PUT response", res, "speedLimit", "cleanupAfterSuccess")
			check("PUT response", res)
			check("GET after PUT", env.downloads(t))

			// The engine applies the limit.
			s := env.status(t)
			if step.wantLimit == nil {
				assertNull(t, "status", s, "speedLimit")
			} else if got := num(t, "status", s, "speedLimit"); got != step.wantLimit {
				t.Errorf("status.speedLimit = %v, want %v", got, step.wantLimit)
			}

			// Both values are stored.
			limit, err := env.st.SpeedLimit(t.Context())
			if err != nil {
				t.Fatalf("store.SpeedLimit: %v", err)
			}
			want, _ := step.wantLimit.(float64)
			if limit != int64(want) {
				t.Errorf("stored speed limit = %d, want %d", limit, int64(want))
			}
			cleanup, err := env.st.CleanupAfterSuccess(t.Context())
			if err != nil {
				t.Fatalf("store.CleanupAfterSuccess: %v", err)
			}
			if cleanup != step.wantCleanup {
				t.Errorf("stored cleanup = %v, want %v", cleanup, step.wantCleanup)
			}
		})
	}
}

// handlers: negative speedLimit, a missing field and invalid JSON are 400;
// a rejected request changes nothing.
func TestPutDownloadSettingsRejectsInvalidInput(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{name: "negative limit", body: `{"speedLimit":-1,"cleanupAfterSuccess":true}`},
		{name: "large negative limit", body: `{"speedLimit":-1048576,"cleanupAfterSuccess":false}`},
		{name: "cleanup field missing", body: `{"speedLimit":1000}`},
		{name: "cleanup is null", body: `{"speedLimit":1000,"cleanupAfterSuccess":null}`},
		{name: "empty object", body: `{}`},
		{name: "bad JSON", body: `{"speedLimit":`},
		{name: "not JSON", body: `fast please`},
		{name: "empty body", body: ``},
		{name: "limit is a string", body: `{"speedLimit":"fast","cleanupAfterSuccess":true}`},
		{name: "limit is fractional", body: `{"speedLimit":1.5,"cleanupAfterSuccess":true}`},
		{name: "cleanup is a string", body: `{"speedLimit":1000,"cleanupAfterSuccess":"yes"}`},
		{name: "array instead of object", body: `[1000, true]`},
	}

	env := newEnv(t, envOpts{})
	env.putDownloads(t, `{"speedLimit":777,"cleanupAfterSuccess":false}`).want(t, http.StatusOK)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env.putDownloads(t, tt.body).wantError(t, http.StatusBadRequest)

			d := env.downloads(t)
			if got := num(t, "settings", d, "speedLimit"); got != 777 {
				t.Errorf("speedLimit = %v after a rejected request, want 777 (unchanged)", got)
			}
			if boolean(t, "settings", d, "cleanupAfterSuccess") {
				t.Error("cleanupAfterSuccess = true after a rejected request, want false (unchanged)")
			}
			if got := num(t, "status", env.status(t), "speedLimit"); got != 777 {
				t.Errorf("status.speedLimit = %v after a rejected request, want 777", got)
			}
		})
	}
}

// handlers: the limit is applied with Engine.SetSpeedLimit, which needs the
// running engine: 503 as for the other commands, with the fixed message, and
// the stored limit does not change.
func TestPutDownloadSettingsWithoutRunningEngineIs503(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	msg := env.putDownloads(t, `{"speedLimit":1000,"cleanupAfterSuccess":true}`).wantError(t, http.StatusServiceUnavailable)
	if msg != msgStartingOrStopping {
		t.Errorf("message = %q, want %q", msg, msgStartingOrStopping)
	}
	if limit, err := env.st.SpeedLimit(t.Context()); err != nil || limit != 0 {
		t.Errorf("stored speed limit = %d (%v), want 0: a refused command must not store the limit", limit, err)
	}
}

// docs/api.md: PUT /api/settings/speed-limit is replaced by the downloads
// route. The old route is gone: 404, or 405 when the router answers for the
// path with another method.
func TestOldSpeedLimitRouteIsGone(t *testing.T) {
	env := newEnv(t, envOpts{})
	for _, method := range []string{http.MethodPut, http.MethodGet, http.MethodPost} {
		t.Run(method, func(t *testing.T) {
			res := env.send(t, method, "/api/settings/speed-limit", `{"bytesPerSecond":1000}`)
			if res.Status != http.StatusNotFound && res.Status != http.StatusMethodNotAllowed {
				t.Errorf("status = %d, want 404 or 405 (body %s)", res.Status, res.Body)
			}
		})
	}
	if got := env.status(t)["speedLimit"]; got != nil {
		t.Errorf("status.speedLimit = %v after calls to the old route, want null", got)
	}
}

// The new routes need the API key (also in TestNewRoutesRequireAPIKey).
func TestDownloadSettingsRequireAPIKey(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	for _, method := range []string{http.MethodGet, http.MethodPut} {
		t.Run(method, func(t *testing.T) {
			res := env.do(t, method, "/api/settings/downloads", nil, map[string]string{"X-Api-Key": ""})
			res.wantError(t, http.StatusUnauthorized)
		})
	}
}
