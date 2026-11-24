package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// docs/api.md "Conventions": every route except GET /api/health needs the API
// key. This covers the routes of M2.
func TestNewRoutesRequireAPIKey(t *testing.T) {
	routes := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/api/status", ""},
		{http.MethodGet, "/api/events", ""},
		{http.MethodGet, "/api/queue", ""},
		{http.MethodPatch, "/api/queue", `{"paused":true}`},
		{http.MethodPatch, "/api/queue/some-id", `{"paused":true}`},
		{http.MethodDelete, "/api/queue/some-id", ""},
		{http.MethodGet, "/api/jobs/some-id", ""},
		{http.MethodPost, "/api/nzb", `{"url":"http://example.invalid/x.nzb"}`},
		{http.MethodGet, "/api/settings/downloads", ""},
		{http.MethodPut, "/api/settings/downloads", `{"speedLimit":null,"cleanupAfterSuccess":true}`},
		{http.MethodGet, "/api/servers", ""},
		{http.MethodPost, "/api/servers", `{}`},
		{http.MethodPost, "/api/servers/test", `{}`},
		{http.MethodPut, "/api/servers/some-id", `{}`},
		{http.MethodDelete, "/api/servers/some-id", ""},
		{http.MethodPost, "/api/servers/some-id/test", ""},
	}
	keys := []struct {
		name string
		key  string
	}{
		{name: "no key", key: ""},
		{name: "wrong key", key: "test.key.api.0002"},
	}

	// The engine is not running: a request without a valid key must be
	// rejected before any handler touches it.
	env := newEnv(t, envOpts{notRunning: true})
	for _, rt := range routes {
		for _, k := range keys {
			t.Run(rt.method+" "+rt.path+" "+k.name, func(t *testing.T) {
				req := httptest.NewRequest(rt.method, rt.path, strings.NewReader(rt.body))
				if k.key != "" {
					req.Header.Set("X-Api-Key", k.key)
				}
				rec := httptest.NewRecorder()
				env.router.ServeHTTP(rec, req)
				if rec.Code != http.StatusUnauthorized {
					t.Fatalf("status = %d, want 401 (body %q)", rec.Code, rec.Body.String())
				}
				if !strings.Contains(rec.Body.String(), `"error"`) {
					t.Errorf("body = %q, want a JSON error", rec.Body.String())
				}
			})
		}
	}
}
