package api

import (
	"io"
	"net/http"
	"testing"
)

// M11 (docs/api.md "Conventions"): every response of the router carries
// the security headers, the web UI's as well as the API's, errors included.
func TestSecurityHeaders(t *testing.T) {
	rig := newAuthRig(t, testKey, io.Discard)
	want := map[string]string{
		"Content-Security-Policy": contentSecurityPolicy,
		"X-Content-Type-Options":  "nosniff",
		"Referrer-Policy":         "same-origin",
	}
	reqs := []sessionReq{
		{method: http.MethodGet, path: "/"},
		{method: http.MethodGet, path: "/queue/deep/link"},
		{method: http.MethodGet, path: "/api/health"},
		{method: http.MethodGet, path: "/api/auth"},
		{method: http.MethodGet, path: "/api/queue"}, // 401
		{method: http.MethodGet, path: "/api/no-such-route", apiKey: testKey},
		{method: http.MethodGet, path: "/api?mode=version"},
		{method: http.MethodPost, path: "/api/session", body: "{", header: map[string]string{"Sec-Fetch-Site": "cross-site"}}, // 403
	}
	for _, s := range reqs {
		rec := rig.do(s)
		for name, value := range want {
			if got := rec.Header().Get(name); got != value {
				t.Errorf("%s %s (status %d): %s = %q, want %q", s.method, s.path, rec.Code, name, got, value)
			}
		}
	}
}

// The policy allows exactly what the built UI needs: its own scripts,
// styles, fonts, images and fetch/EventSource, no framing, no plugins.
func TestContentSecurityPolicy(t *testing.T) {
	const want = "default-src 'self'; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"
	if contentSecurityPolicy != want {
		t.Errorf("contentSecurityPolicy = %q, want %q", contentSecurityPolicy, want)
	}
}
