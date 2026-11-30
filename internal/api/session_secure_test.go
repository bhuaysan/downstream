package api

// Tests for the Secure flag of the session cookie behind a reverse proxy
// (docs/m10-contracts.md "Cookie Secure rule", docs/api.md "Session",
// "Secure flag"). The cookie is Secure when the request came in over the
// daemon's own TLS, or when its TCP peer (RemoteAddr) is in
// Deps.TrustedProxies and X-Forwarded-Proto is exactly one header line with
// one value that equals "https" (ASCII case-insensitive, surrounding spaces
// ignored). No other forwarded header is read.

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"downstream/internal/config"
)

// newProxyRig is an authRig whose router has the given trusted proxies.
func newProxyRig(t *testing.T, proxies []string) *authRig {
	t.Helper()
	list, err := config.ParseTrustedProxies(proxies)
	if err != nil {
		t.Fatalf("ParseTrustedProxies(%q): %v", proxies, err)
	}
	rig := newAuthRig(t, testKey, io.Discard)
	rig.h = NewRouter(Deps{
		Logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
		APIKey:         testKey,
		Store:          rig.st,
		TrustedProxies: list,
		UI: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, "ui:"+r.URL.Path)
		}),
	})
	return rig
}

// proxyReq is a sessionReq with a chosen peer address and raw header lines.
type proxyReq struct {
	sessionReq
	remote string      // RemoteAddr; "" keeps the httptest default
	xfp    []string    // one X-Forwarded-Proto header line per element; nil = no header
	extra  http.Header // further header lines, added as they are
}

func (p proxyReq) serve(h http.Handler) *httptest.ResponseRecorder {
	req := p.build()
	if p.remote != "" {
		req.RemoteAddr = p.remote
	}
	for _, v := range p.xfp {
		req.Header.Add("X-Forwarded-Proto", v)
	}
	for k, vs := range p.extra {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// wantSecure fails unless rec carries exactly one session cookie whose
// Secure flag is want.
func wantSecure(t *testing.T, rec *httptest.ResponseRecorder, want bool) *http.Cookie {
	t.Helper()
	res := rec.Result()
	if n := len(res.Header.Values("Set-Cookie")); n != 1 {
		t.Fatalf("%d Set-Cookie headers, want 1", n)
	}
	c := sessionCookieOf(res)
	if c == nil {
		t.Fatalf("no %s cookie in the response", sessionCookieName)
	}
	if c.Secure != want {
		t.Fatalf("cookie Secure = %v, want %v", c.Secure, want)
	}
	return c
}

type secureCase struct {
	name    string
	proxies []string
	remote  string
	xfp     []string
	extra   http.Header
	tls     bool
	want    bool
	smoke   bool // also run on the routes that get the short table
}

func secureCases() []secureCase {
	ten := []string{"10.0.0.0/8"}
	return []secureCase{
		// --- Trusted peer, X-Forwarded-Proto value.
		{name: "trusted peer, https", proxies: ten, remote: "10.1.2.3:4000", xfp: []string{"https"}, want: true, smoke: true},
		{name: "trusted peer, http", proxies: ten, remote: "10.1.2.3:4000", xfp: []string{"http"}, want: false, smoke: true},
		{name: "trusted peer, upper case HTTPS", proxies: ten, remote: "10.1.2.3:4000", xfp: []string{"HTTPS"}, want: true},
		{name: "trusted peer, mixed case Https", proxies: ten, remote: "10.1.2.3:4000", xfp: []string{"Https"}, want: true},
		{name: "trusted peer, surrounding spaces", proxies: ten, remote: "10.1.2.3:4000", xfp: []string{" https "}, want: true},
		// api.md: "a comma list or any other value counts as not https".
		{name: "trusted peer, comma list https then http", proxies: ten, remote: "10.1.2.3:4000", xfp: []string{"https, http"}, want: false, smoke: true},
		{name: "trusted peer, comma list http then https", proxies: ten, remote: "10.1.2.3:4000", xfp: []string{"http, https"}, want: false},
		{name: "trusted peer, comma list of two https", proxies: ten, remote: "10.1.2.3:4000", xfp: []string{"https,https"}, want: false},
		// m10-contracts.md: "exactly one header line".
		{name: "trusted peer, two header lines https and https", proxies: ten, remote: "10.1.2.3:4000", xfp: []string{"https", "https"}, want: false, smoke: true},
		{name: "trusted peer, two header lines http and https", proxies: ten, remote: "10.1.2.3:4000", xfp: []string{"http", "https"}, want: false},
		{name: "trusted peer, empty value", proxies: ten, remote: "10.1.2.3:4000", xfp: []string{""}, want: false},
		{name: "trusted peer, blank value", proxies: ten, remote: "10.1.2.3:4000", xfp: []string{"  "}, want: false},
		{name: "trusted peer, no header", proxies: ten, remote: "10.1.2.3:4000", want: false},
		{name: "trusted peer, other scheme", proxies: ten, remote: "10.1.2.3:4000", xfp: []string{"wss"}, want: false},
		{name: "trusted peer, https with a suffix", proxies: ten, remote: "10.1.2.3:4000", xfp: []string{"https2"}, want: false},
		{name: "trusted peer, on", proxies: ten, remote: "10.1.2.3:4000", xfp: []string{"on"}, want: false},

		// --- Which peers are trusted.
		{name: "untrusted peer, https", proxies: ten, remote: "192.0.2.1:4000", xfp: []string{"https"}, want: false, smoke: true},
		{name: "peer just outside the CIDR, https", proxies: []string{"10.0.0.0/8"}, remote: "11.0.0.1:4000", xfp: []string{"https"}, want: false},
		{name: "single IPv4 entry, exact peer", proxies: []string{"192.168.1.5"}, remote: "192.168.1.5:4000", xfp: []string{"https"}, want: true},
		{name: "single IPv4 entry, neighbour peer", proxies: []string{"192.168.1.5"}, remote: "192.168.1.6:4000", xfp: []string{"https"}, want: false},
		{name: "second entry of the list", proxies: []string{"192.168.1.5", "172.16.0.0/12"}, remote: "172.20.1.1:4000", xfp: []string{"https"}, want: true},
		{name: "IPv6 peer inside a trusted /64", proxies: []string{"2001:db8:1::/64"}, remote: "[2001:db8:1::abcd]:443", xfp: []string{"https"}, want: true, smoke: true},
		{name: "IPv6 peer outside the trusted /64", proxies: []string{"2001:db8:1::/64"}, remote: "[2001:db8:1:1::1]:443", xfp: []string{"https"}, want: false},
		{name: "IPv6 loopback entry", proxies: []string{"::1"}, remote: "[::1]:5000", xfp: []string{"https"}, want: true},
		// config.md / m10-contracts.md: Contains matches an IPv4-mapped IPv6 address as its IPv4 address.
		{name: "IPv4-mapped IPv6 peer with an IPv4 entry", proxies: ten, remote: "[::ffff:10.1.2.3]:1234", xfp: []string{"https"}, want: true, smoke: true},
		{name: "IPv4-mapped IPv6 peer outside the IPv4 entry", proxies: ten, remote: "[::ffff:11.1.2.3]:1234", xfp: []string{"https"}, want: false},
		{name: "everything trusted, IPv4 peer", proxies: []string{"0.0.0.0/0", "::/0"}, remote: "203.0.113.9:1", xfp: []string{"https"}, want: true},

		// --- No list, no trust.
		{name: "empty list, https from a private peer", proxies: nil, remote: "10.1.2.3:4000", xfp: []string{"https"}, want: false, smoke: true},
		{name: "empty list, https from loopback", proxies: nil, remote: "127.0.0.1:4000", xfp: []string{"https"}, want: false},
		{name: "empty list, https from the default test peer", proxies: nil, xfp: []string{"https"}, want: false},

		// --- Unparsable RemoteAddr is not trusted, even with everything trusted.
		{name: "unparsable peer pipe", proxies: []string{"0.0.0.0/0", "::/0"}, remote: "pipe", xfp: []string{"https"}, want: false, smoke: true},
		{name: "peer without a port", proxies: []string{"0.0.0.0/0", "::/0"}, remote: "10.1.2.3", xfp: []string{"https"}, want: false},
		{name: "unparsable peer at sign", proxies: []string{"0.0.0.0/0", "::/0"}, remote: "@", xfp: []string{"https"}, want: false},

		// --- Direct TLS.
		{name: "direct TLS, no header, empty list", proxies: nil, tls: true, want: true, smoke: true},
		{name: "direct TLS, X-Forwarded-Proto http from untrusted peer", proxies: nil, tls: true, xfp: []string{"http"}, want: true},
		{name: "direct TLS, X-Forwarded-Proto http from trusted peer", proxies: ten, remote: "10.1.2.3:4000", tls: true, xfp: []string{"http"}, want: true},

		// --- No other forwarded header counts.
		{name: "trusted peer, Forwarded proto=https only", proxies: ten, remote: "10.1.2.3:4000", extra: http.Header{"Forwarded": {"for=192.0.2.60;proto=https"}}, want: false, smoke: true},
		{name: "trusted peer, X-Forwarded-Proto absent, other X headers", proxies: ten, remote: "10.1.2.3:4000", extra: http.Header{"X-Forwarded-For": {"203.0.113.7"}, "X-Real-Ip": {"203.0.113.7"}, "X-Forwarded-Ssl": {"on"}, "X-Forwarded-Scheme": {"https"}}, want: false},
		{name: "trusted peer, http plus Forwarded proto=https", proxies: ten, remote: "10.1.2.3:4000", xfp: []string{"http"}, extra: http.Header{"Forwarded": {"proto=https"}}, want: false},
		{name: "trusted peer, https plus X-Forwarded-For from a public address", proxies: ten, remote: "10.1.2.3:4000", xfp: []string{"https"}, extra: http.Header{"X-Forwarded-For": {"203.0.113.7"}}, want: true},
		// X-Forwarded-For naming a trusted address does not make an untrusted peer trusted.
		{name: "untrusted peer, https, X-Forwarded-For and X-Real-IP name a trusted address", proxies: ten, remote: "192.0.2.1:4000", xfp: []string{"https"}, extra: http.Header{"X-Forwarded-For": {"10.1.2.3"}, "X-Real-Ip": {"10.1.2.3"}, "Forwarded": {"for=10.1.2.3;proto=https"}}, want: false},
	}
}

// docs/api.md "Secure flag": the rule covers every response that sets the
// cookie: POST /api/session, POST /api/setup/login, PUT /api/settings/login
// and the clearing cookie of DELETE /api/session. The first and the last
// run the whole table, the other two the cases marked smoke.
func TestSessionCookieSecure(t *testing.T) {
	routes := []struct {
		name   string
		full   bool
		req    sessionReq
		status int
		clears bool // DELETE: the cookie is cleared, not minted
	}{
		{name: "POST /api/session with the API key", full: true, status: http.StatusNoContent,
			req: sessionReq{method: http.MethodPost, path: "/api/session", body: loginBody(testKey)}},
		{name: "POST /api/setup/login", status: http.StatusNoContent,
			req: sessionReq{method: http.MethodPost, path: "/api/setup/login", body: loginInput("password", loginUser, loginPass)}},
		{name: "PUT /api/settings/login", status: http.StatusOK,
			req: sessionReq{method: http.MethodPut, path: "/api/settings/login", apiKey: testKey, body: loginInput("off", "", "")}},
		{name: "DELETE /api/session", full: true, status: http.StatusNoContent, clears: true,
			req: sessionReq{method: http.MethodDelete, path: "/api/session"}},
	}
	for _, rt := range routes {
		t.Run(rt.name, func(t *testing.T) {
			for _, tc := range secureCases() {
				if !rt.full && !tc.smoke {
					continue
				}
				t.Run(tc.name, func(t *testing.T) {
					rig := newProxyRig(t, tc.proxies)
					req := proxyReq{sessionReq: rt.req, remote: tc.remote, xfp: tc.xfp, extra: tc.extra}
					req.tls = tc.tls
					rec := req.serve(rig.h)
					if rec.Code != rt.status {
						t.Fatalf("status = %d, want %d (body %q)", rec.Code, rt.status, rec.Body.String())
					}
					c := wantSecure(t, rec, tc.want)
					if rt.clears {
						// A negative MaxAge is sent as Max-Age=0.
						if c.MaxAge >= 0 || c.Value != "" || c.Path != "/api" || !c.HttpOnly {
							t.Errorf("clearing cookie = Max-Age %d, value-empty %v, Path %q, HttpOnly %v; want Max-Age <= 0, empty value, /api, HttpOnly",
								c.MaxAge, c.Value == "", c.Path, c.HttpOnly)
						}
						return
					}
					rig.wantFreshCookie(rec, tc.want)
				})
			}
		})
	}
}

// api.md "Secure flag": X-Forwarded-For never changes the client address or
// the login limiter. Failures from one trusted peer with a different
// X-Forwarded-For each still share the one limiter: the eleventh is 429, and
// then so is the right key, whatever X-Forwarded-For and X-Forwarded-Proto
// say.
func TestForwardedForDoesNotSplitTheLoginLimiter(t *testing.T) {
	rig := newProxyRig(t, []string{"10.0.0.0/8"})
	rig.seedPassword(loginUser, loginPass)
	send := func(body, forwardedFor string) *httptest.ResponseRecorder {
		return proxyReq{
			sessionReq: sessionReq{method: http.MethodPost, path: "/api/session", body: body},
			remote:     "10.1.2.3:4000",
			xfp:        []string{"https"},
			extra:      http.Header{"X-Forwarded-For": {forwardedFor}, "X-Real-Ip": {forwardedFor}, "Forwarded": {"for=" + forwardedFor}},
		}.serve(rig.h)
	}
	ips := []string{
		"203.0.113.1", "203.0.113.2", "203.0.113.3", "203.0.113.4", "203.0.113.5",
		"198.51.100.1", "198.51.100.2", "198.51.100.3", "2001:db8::1", "2001:db8::2",
	}
	for i, ip := range ips {
		rec := send(loginBody("wrong"), ip)
		wantJSONError(t, rec, http.StatusUnauthorized, loginRejectedMessage)
		if t.Failed() {
			t.Fatalf("failure %d from X-Forwarded-For %s was not a plain 401", i+1, ip)
		}
	}
	wantJSONError(t, send(loginBody("wrong"), "192.0.2.200"), http.StatusTooManyRequests, msgLoginTooMany)
	rec := send(loginBody(testKey), "192.0.2.201")
	wantJSONError(t, rec, http.StatusTooManyRequests, msgLoginTooMany)
	wantNoSessionCookie(t, rec)
	// The same limiter answers a request from another peer without the headers.
	rec = proxyReq{
		sessionReq: sessionReq{method: http.MethodPost, path: "/api/session", body: loginBody(testKey)},
		remote:     "192.0.2.77:5000",
	}.serve(rig.h)
	wantJSONError(t, rec, http.StatusTooManyRequests, msgLoginTooMany)
}

// api.md "Secure flag" and "Origin check": X-Forwarded-For, X-Forwarded-Proto
// and the other forwarded headers never change the origin check. A write from
// another website stays 403 and a same-origin write stays 204, with and
// without the headers, from a trusted peer.
func TestForwardedHeadersDoNotChangeTheOriginCheck(t *testing.T) {
	forwarded := http.Header{
		"X-Forwarded-For":   {"203.0.113.7"},
		"X-Real-Ip":         {"203.0.113.7"},
		"X-Forwarded-Host":  {"evil.example"},
		"X-Forwarded-Proto": {"https"},
		"Forwarded":         {"for=203.0.113.7;host=evil.example;proto=https"},
	}
	merge := func(a, b http.Header) http.Header {
		out := http.Header{}
		for _, h := range []http.Header{a, b} {
			for k, vs := range h {
				out[k] = append(out[k], vs...)
			}
		}
		return out
	}
	tests := []struct {
		name   string
		header http.Header
		want   int
	}{
		{name: "evil Origin", header: http.Header{"Origin": {"http://evil.example"}}, want: http.StatusForbidden},
		{name: "cross-site Sec-Fetch-Site", header: http.Header{"Sec-Fetch-Site": {"cross-site"}}, want: http.StatusForbidden},
		{name: "same-site Sec-Fetch-Site", header: http.Header{"Sec-Fetch-Site": {"same-site"}}, want: http.StatusForbidden},
		// Origin equal to Host passes; X-Forwarded-Host must not replace Host.
		{name: "Origin equal to Host", header: http.Header{"Origin": {"http://example.com"}}, want: http.StatusNoContent},
		{name: "same-origin Sec-Fetch-Site", header: http.Header{"Sec-Fetch-Site": {"same-origin"}}, want: http.StatusNoContent},
		{name: "no Origin", header: http.Header{}, want: http.StatusNoContent},
	}
	for _, tt := range tests {
		for _, withForwarded := range []bool{false, true} {
			name := tt.name + "/without forwarded headers"
			header := tt.header
			if withForwarded {
				name = tt.name + "/with forwarded headers"
				header = merge(tt.header, forwarded)
			}
			t.Run(name, func(t *testing.T) {
				rig := newProxyRig(t, []string{"10.0.0.0/8"})
				rec := proxyReq{
					sessionReq: sessionReq{method: http.MethodPost, path: "/api/session", body: loginBody(testKey)},
					remote:     "10.1.2.3:4000",
					extra:      header,
				}.serve(rig.h)
				if rec.Code != tt.want {
					t.Fatalf("status = %d, want %d (body %q)", rec.Code, tt.want, rec.Body.String())
				}
				if tt.want == http.StatusForbidden {
					wantJSONError(t, rec, http.StatusForbidden, "This request came from another website and was blocked.")
					wantNoSessionCookie(t, rec)
				}
			})
		}
	}
}
