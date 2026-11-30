package indexer_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"downstream/internal/indexer"
)

func errorBody(code, description string) []byte {
	return []byte(`<?xml version="1.0" encoding="UTF-8"?>` + "\n" +
		`<error code="` + code + `" description="` + description + `"/>` + "\n")
}

// errCase is one answer of a fake indexer and what every method must make
// of it.
type errCase struct {
	name    string
	status  int
	ctype   string
	body    []byte
	headers map[string]string
	// wantAPI, when set, is the *APIError the call must return (compared
	// field by field; RetryAfter exactly).
	wantAPI *indexer.APIError
	// wantErrText is the exact Error() of the *APIError.
	wantErrText string
	// want is the exact set of sentinels matched by Caps and Search;
	// wantNZB the set for FetchNZB (nil: same as want).
	want    []string
	wantNZB []string
	// apiOnly skips FetchNZB (behaviour not decided for NZB downloads).
	apiOnly bool
}

func errCases(t *testing.T) []errCase {
	t.Helper()
	const xmlType = "application/xml"
	login := readFixture(t, "login.html")
	cases := []errCase{
		// docs/specs/newznab.md "Errors": HTTP 200 with an <error> body.
		{
			name: "error 100 fixture", status: 200, ctype: xmlType, body: readFixture(t, "error_100.xml"),
			wantAPI:     &indexer.APIError{Code: 100, Description: "Incorrect user credentials"},
			wantErrText: "indexer: error 100: Incorrect user credentials",
			want:        []string{"ErrKeyRejected"},
		},
		{
			name: "error 101", status: 200, ctype: xmlType, body: errorBody("101", "Account suspended"),
			wantAPI:     &indexer.APIError{Code: 101, Description: "Account suspended"},
			wantErrText: "indexer: error 101: Account suspended",
			want:        []string{"ErrKeyRejected"},
		},
		{
			name: "error 102", status: 200, ctype: xmlType, body: errorBody("102", "Insufficient privileges"),
			wantAPI: &indexer.APIError{Code: 102, Description: "Insufficient privileges"},
			want:    []string{"ErrKeyRejected"},
		},
		{
			name: "error 910", status: 200, ctype: xmlType, body: errorBody("910", "API Disabled"),
			wantAPI: &indexer.APIError{Code: 910, Description: "API Disabled"},
			want:    []string{"ErrKeyRejected"},
		},
		{
			name: "error 500 fixture", status: 200, ctype: xmlType, body: readFixture(t, "error_500.xml"),
			wantAPI:     &indexer.APIError{Code: 500, Description: "Request limit reached"},
			wantErrText: "indexer: error 500: Request limit reached",
			want:        []string{"ErrRateLimited"},
		},
		{
			name: "error 501", status: 200, ctype: xmlType, body: errorBody("501", "Download limit reached"),
			wantAPI: &indexer.APIError{Code: 501, Description: "Download limit reached"},
			want:    []string{"ErrRateLimited"},
		},
		{
			name: "error 300 fixture", status: 200, ctype: xmlType, body: readFixture(t, "error_300.xml"),
			wantAPI:     &indexer.APIError{Code: 300, Description: "No such item"},
			wantErrText: "indexer: error 300: No such item",
			want:        []string{"ErrNoSuchItem"},
		},
		// docs/search.md table: "other codes (200–203, 900, …) | none (plain *APIError)".
		{
			name: "error 200 plain", status: 200, ctype: xmlType, body: errorBody("200", "Missing parameter"),
			wantAPI:     &indexer.APIError{Code: 200, Description: "Missing parameter"},
			wantErrText: "indexer: error 200: Missing parameter",
			want:        []string{},
		},
		{
			name: "error 203 plain", status: 200, ctype: xmlType, body: errorBody("203", "Function not available"),
			wantAPI: &indexer.APIError{Code: 203, Description: "Function not available"},
			want:    []string{},
		},
		{
			name: "error 900 plain", status: 200, ctype: xmlType, body: errorBody("900", "Unknown error"),
			wantAPI: &indexer.APIError{Code: 900, Description: "Unknown error"},
			want:    []string{},
		},
		// docs/search.md: "An <error> root is an *APIError, whatever the HTTP
		// status"; decisions: Code set, HTTPStatus 0.
		{
			name: "error 100 with HTTP 401", status: 401, ctype: xmlType, body: readFixture(t, "error_100.xml"),
			wantAPI: &indexer.APIError{Code: 100, Description: "Incorrect user credentials"},
			want:    []string{"ErrKeyRejected"},
		},
		{
			name: "error 500 with HTTP 429 and Retry-After", status: 429, ctype: xmlType, body: readFixture(t, "error_500.xml"),
			headers: map[string]string{"Retry-After": "60"},
			wantAPI: &indexer.APIError{Code: 500, HTTPStatus: 429, Description: "Request limit reached", RetryAfter: 60 * time.Second},
			want:    []string{"ErrRateLimited"},
		},
		// An HTTP 429 is a rate limit whatever the Newznab code in its body
		// says: the status is kept on the parsed error (search.md, "Errors").
		{
			name: "error 999 with HTTP 429 is rate limited", status: 429, ctype: xmlType, body: errorBody("999", "Too many requests"),
			headers: map[string]string{"Retry-After": "45"},
			wantAPI: &indexer.APIError{Code: 999, HTTPStatus: 429, Description: "Too many requests", RetryAfter: 45 * time.Second},
			want:    []string{"ErrRateLimited"},
		},
		{
			name: "error 999 with HTTP 429 and no Retry-After", status: 429, ctype: xmlType, body: errorBody("999", "Slow down"),
			wantAPI: &indexer.APIError{Code: 999, HTTPStatus: 429, Description: "Slow down"},
			want:    []string{"ErrRateLimited"},
		},
		{
			name: "error 999 with HTTP 200 is not rate limited", status: 200, ctype: xmlType, body: errorBody("999", "Something else"),
			wantAPI: &indexer.APIError{Code: 999, Description: "Something else"},
			want:    []string{},
		},
		{
			name: "error 999 with HTTP 503 is not rate limited", status: 503, ctype: xmlType, body: errorBody("999", "Busy"),
			wantAPI: &indexer.APIError{Code: 999, Description: "Busy"},
			want:    []string{},
		},
		{
			name: "error 300 with HTTP 404", status: 404, ctype: xmlType, body: readFixture(t, "error_300.xml"),
			wantAPI: &indexer.APIError{Code: 300, Description: "No such item"},
			want:    []string{"ErrNoSuchItem"},
		},
		{
			name: "error 900 with HTTP 503 is not unreachable", status: 503, ctype: xmlType, body: errorBody("900", "Unknown error"),
			wantAPI: &indexer.APIError{Code: 900, Description: "Unknown error"},
			want:    []string{},
		},
		// decisions: "Retry-After from the Retry-After header on every
		// APIError (also Newznab-body errors)".
		{
			name: "error 500 HTTP 200 with Retry-After", status: 200, ctype: xmlType, body: readFixture(t, "error_500.xml"),
			headers: map[string]string{"Retry-After": "30"},
			wantAPI: &indexer.APIError{Code: 500, Description: "Request limit reached", RetryAfter: 30 * time.Second},
			want:    []string{"ErrRateLimited"},
		},
		// docs/search.md: "HTTP 401/403/429 → *APIError with HTTPStatus set
		// (and Code 0)"; errors.go: Description is the status text.
		{
			name: "HTTP 401 empty", status: 401,
			wantAPI:     &indexer.APIError{HTTPStatus: 401, Description: http.StatusText(http.StatusUnauthorized)},
			wantErrText: "indexer: HTTP 401",
			want:        []string{"ErrKeyRejected"},
		},
		{
			name: "HTTP 403 HTML body", status: 403, ctype: "text/html", body: login,
			wantAPI:     &indexer.APIError{HTTPStatus: 403, Description: http.StatusText(http.StatusForbidden)},
			wantErrText: "indexer: HTTP 403",
			want:        []string{"ErrKeyRejected"},
		},
		{
			name: "HTTP 429 empty", status: 429,
			wantAPI:     &indexer.APIError{HTTPStatus: 429, Description: http.StatusText(http.StatusTooManyRequests)},
			wantErrText: "indexer: HTTP 429",
			want:        []string{"ErrRateLimited"},
		},
		{
			name: "HTTP 429 Retry-After seconds", status: 429, headers: map[string]string{"Retry-After": "120"},
			wantAPI: &indexer.APIError{HTTPStatus: 429, Description: http.StatusText(http.StatusTooManyRequests), RetryAfter: 120 * time.Second},
			want:    []string{"ErrRateLimited"},
		},
		{
			name: "HTTP 429 Retry-After zero", status: 429, headers: map[string]string{"Retry-After": "0"},
			wantAPI: &indexer.APIError{HTTPStatus: 429, Description: http.StatusText(http.StatusTooManyRequests)},
			want:    []string{"ErrRateLimited"},
		},
		{
			name: "HTTP 429 Retry-After invalid", status: 429, headers: map[string]string{"Retry-After": "soon"},
			wantAPI: &indexer.APIError{HTTPStatus: 429, Description: http.StatusText(http.StatusTooManyRequests)},
			want:    []string{"ErrRateLimited"},
		},
		{
			// decisions: "integer seconds ≥ 0".
			name: "HTTP 429 Retry-After negative", status: 429, headers: map[string]string{"Retry-After": "-5"},
			wantAPI: &indexer.APIError{HTTPStatus: 429, Description: http.StatusText(http.StatusTooManyRequests)},
			want:    []string{"ErrRateLimited"},
		},
		{
			// decisions: "a past date → 0".
			name: "HTTP 429 Retry-After past date", status: 429,
			headers: map[string]string{"Retry-After": "Wed, 21 Oct 2015 07:28:00 GMT"},
			wantAPI: &indexer.APIError{HTTPStatus: 429, Description: http.StatusText(http.StatusTooManyRequests)},
			want:    []string{"ErrRateLimited"},
		},
		// docs/search.md: "Any other non-2xx → ErrUnreachable".
		{name: "HTTP 404", status: 404, want: []string{"ErrUnreachable"}},
		{name: "HTTP 500", status: 500, want: []string{"ErrUnreachable"}},
		{name: "HTTP 502 HTML", status: 502, ctype: "text/html", body: login, want: []string{"ErrUnreachable"}},
		{name: "HTTP 503 with Retry-After", status: 503, headers: map[string]string{"Retry-After": "60"}, want: []string{"ErrUnreachable"}},
		{name: "HTTP 400 wrong root", status: 400, ctype: xmlType, body: []byte(`<foo/>`), want: []string{"ErrUnreachable"}},
		// docs/search.md: "A 2xx body that is neither the expected root nor
		// error (an HTML login page, JSON) is ErrNotNewznab"; FetchNZB:
		// HTML or another root is ErrNotNZB.
		{
			name: "login page text/html", status: 200, ctype: "text/html; charset=utf-8", body: login,
			want: []string{"ErrNotNewznab"}, wantNZB: []string{"ErrNotNZB"},
		},
		{
			name: "login page labelled XML", status: 200, ctype: xmlType, body: login,
			want: []string{"ErrNotNewznab"}, wantNZB: []string{"ErrNotNZB"},
		},
		{
			name: "JSON", status: 200, ctype: "application/json", body: []byte(`{"error":{"code":100,"description":"bad key"}}`),
			want: []string{"ErrNotNewznab"}, wantNZB: []string{"ErrNotNZB"},
		},
		{
			name: "empty 200", status: 200, ctype: xmlType,
			want: []string{"ErrNotNewznab"}, wantNZB: []string{"ErrNotNZB"},
		},
		{
			name: "empty 204", status: 204,
			want: []string{"ErrNotNewznab"}, wantNZB: []string{"ErrNotNZB"},
		},
		{
			name: "not XML at all", status: 200, ctype: xmlType, body: []byte("<<< this is not xml >>>"),
			want: []string{"ErrNotNewznab"}, wantNZB: []string{"ErrNotNZB"},
		},
		{
			name: "truncated rss", status: 200, ctype: xmlType, body: []byte(`<?xml version="1.0"?><rss version="2.0"><channel><item><title>x`),
			want: []string{"ErrNotNewznab"}, wantNZB: []string{"ErrNotNZB"},
		},
		{
			name: "wrong root", status: 200, ctype: xmlType, body: []byte(`<?xml version="1.0"?><foo><bar/></foo>`),
			want: []string{"ErrNotNewznab"}, wantNZB: []string{"ErrNotNZB"},
		},
		{
			// decisions: "<error code> not an integer → ErrNotNewznab".
			name: "error code not a number", status: 200, ctype: xmlType, body: errorBody("abc", "x"),
			want: []string{"ErrNotNewznab"}, apiOnly: true,
		},
	}
	return cases
}

// docs/search.md "Responses" and "Errors"; decisions "Responses": every
// answer is mapped the same way by Caps, Search and FetchNZB.
func TestErrorMapping(t *testing.T) {
	for _, m := range apiMethods {
		for _, tc := range errCases(t) {
			if tc.apiOnly && m.nzb {
				continue
			}
			t.Run(m.name+"/"+tc.name, func(t *testing.T) {
				f := newFakeIndexer(t, respond(tc.status, tc.ctype, tc.body, tc.headers))
				c := newClient(t, f.URL())
				err := m.call(context.Background(), c, f.URL())
				if err == nil {
					t.Fatal("call succeeded, want an error")
				}
				assertNoKey(t, err)

				want := tc.want
				if m.nzb && tc.wantNZB != nil {
					want = tc.wantNZB
				}
				got := matchedSentinels(err)
				if len(got) != 0 || len(want) != 0 {
					if !reflect.DeepEqual(got, want) {
						t.Errorf("error %q matches %v, want %v", err, got, want)
					}
				}
				if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
					t.Errorf("error %q matches a context error", err)
				}

				var ae *indexer.APIError
				isAPI := errors.As(err, &ae)
				if tc.wantAPI == nil {
					if isAPI {
						t.Errorf("error is an *APIError %+v, want none", ae)
					}
					return
				}
				if !isAPI {
					t.Fatalf("error %q (%T) is not an *APIError", err, err)
				}
				if *ae != *tc.wantAPI {
					t.Errorf("APIError = %+v, want %+v", *ae, *tc.wantAPI)
				}
				if tc.wantErrText != "" && ae.Error() != tc.wantErrText {
					t.Errorf("APIError.Error() = %q, want %q", ae.Error(), tc.wantErrText)
				}
			})
		}
	}
}

// docs/search.md: "Retry-After header (seconds or HTTP date)"; decisions:
// "an HTTP date (time until it)". Second resolution and test run time make
// the value approximate.
func TestRetryAfterHTTPDate(t *testing.T) {
	for _, m := range apiMethods {
		t.Run(m.name, func(t *testing.T) {
			f := newFakeIndexer(t, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Retry-After", time.Now().Add(2*time.Minute).UTC().Format(http.TimeFormat))
				w.WriteHeader(http.StatusTooManyRequests)
			})
			err := m.call(context.Background(), newClient(t, f.URL()), f.URL())
			var ae *indexer.APIError
			if !errors.As(err, &ae) {
				t.Fatalf("error %v is not an *APIError", err)
			}
			if ae.RetryAfter < 100*time.Second || ae.RetryAfter > 121*time.Second {
				t.Errorf("RetryAfter = %v, want about 2m", ae.RetryAfter)
			}
			if !errors.Is(err, indexer.ErrRateLimited) {
				t.Errorf("error %v does not match ErrRateLimited", err)
			}
		})
	}
}

// decisions "Responses": the wrong root of the other API call is ErrNotNewznab.
func TestWrongNewznabRoot(t *testing.T) {
	t.Run("Caps gets rss", func(t *testing.T) {
		f := newFakeIndexer(t, xmlOK(readFixture(t, "search.xml")))
		_, err := newClient(t, f.URL()).Caps(context.Background())
		if !errors.Is(err, indexer.ErrNotNewznab) {
			t.Errorf("Caps error = %v, want ErrNotNewznab", err)
		}
		assertNoKey(t, err)
	})
	t.Run("Search gets caps", func(t *testing.T) {
		f := newFakeIndexer(t, xmlOK(readFixture(t, "caps.xml")))
		_, err := newClient(t, f.URL()).Search(context.Background(), indexer.Request{Function: indexer.FuncSearch, Query: "x"})
		if !errors.Is(err, indexer.ErrNotNewznab) {
			t.Errorf("Search error = %v, want ErrNotNewznab", err)
		}
		assertNoKey(t, err)
	})
	t.Run("Search gets nzb", func(t *testing.T) {
		f := newFakeIndexer(t, xmlOK(readFixture(t, "valid.nzb")))
		_, err := newClient(t, f.URL()).Search(context.Background(), indexer.Request{Function: indexer.FuncSearch, Query: "x"})
		if !errors.Is(err, indexer.ErrNotNewznab) {
			t.Errorf("Search error = %v, want ErrNotNewznab", err)
		}
	})
}

// errors.go APIError.Error; decisions: "indexer: error <code>:
// <description>"; HTTP form "indexer: HTTP <status>".
func TestAPIErrorError(t *testing.T) {
	tests := []struct {
		err  indexer.APIError
		want string
	}{
		{indexer.APIError{Code: 100, Description: "Incorrect user credentials"}, "indexer: error 100: Incorrect user credentials"},
		{indexer.APIError{Code: 300, Description: "No such item"}, "indexer: error 300: No such item"},
		{indexer.APIError{Code: 500, Description: "Request limit reached", RetryAfter: time.Minute}, "indexer: error 500: Request limit reached"},
		{indexer.APIError{HTTPStatus: 401, Description: "Unauthorized"}, "indexer: HTTP 401"},
		{indexer.APIError{HTTPStatus: 403, Description: "Forbidden"}, "indexer: HTTP 403"},
		{indexer.APIError{HTTPStatus: 429, Description: "Too Many Requests", RetryAfter: time.Minute}, "indexer: HTTP 429"},
		{indexer.APIError{Code: 999, HTTPStatus: 429, Description: "Too many requests"}, "indexer: error 999: Too many requests"},
	}
	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			e := tt.err
			if got := e.Error(); got != tt.want {
				t.Errorf("Error() = %q, want %q", got, tt.want)
			}
		})
	}
}

// errors.go APIError.Is; docs/search.md "Errors" table.
func TestAPIErrorIs(t *testing.T) {
	tests := []struct {
		name string
		err  indexer.APIError
		want []string
	}{
		{"code 100", indexer.APIError{Code: 100}, []string{"ErrKeyRejected"}},
		{"code 101", indexer.APIError{Code: 101}, []string{"ErrKeyRejected"}},
		{"code 102", indexer.APIError{Code: 102}, []string{"ErrKeyRejected"}},
		{"code 910", indexer.APIError{Code: 910}, []string{"ErrKeyRejected"}},
		{"HTTP 401", indexer.APIError{HTTPStatus: 401}, []string{"ErrKeyRejected"}},
		{"HTTP 403", indexer.APIError{HTTPStatus: 403}, []string{"ErrKeyRejected"}},
		{"code 500", indexer.APIError{Code: 500}, []string{"ErrRateLimited"}},
		{"code 501", indexer.APIError{Code: 501}, []string{"ErrRateLimited"}},
		{"HTTP 429", indexer.APIError{HTTPStatus: 429}, []string{"ErrRateLimited"}},
		{"code 300", indexer.APIError{Code: 300}, []string{"ErrNoSuchItem"}},
		{"code 103", indexer.APIError{Code: 103}, nil},
		{"code 200", indexer.APIError{Code: 200}, nil},
		{"code 201", indexer.APIError{Code: 201}, nil},
		{"code 202", indexer.APIError{Code: 202}, nil},
		{"code 203", indexer.APIError{Code: 203}, nil},
		{"code 310", indexer.APIError{Code: 310}, nil},
		{"code 502", indexer.APIError{Code: 502}, nil},
		{"code 900", indexer.APIError{Code: 900}, nil},
		{"zero", indexer.APIError{}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := tt.err
			if got := matchedSentinels(&e); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("matches %v, want %v", got, tt.want)
			}
			// Through a wrapping error as well.
			wrapped := fmt.Errorf("search indexer 3: %w", &e)
			if got := matchedSentinels(wrapped); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("wrapped matches %v, want %v", got, tt.want)
			}
			var ae *indexer.APIError
			if !errors.As(wrapped, &ae) || ae != &e {
				t.Error("errors.As does not find the *APIError")
			}
		})
	}
}

// errors.go APIError.Description: control characters removed, key
// replaced by "[redacted]", cut to 200 bytes; decisions "Sanitizing": the
// same order as titles (redaction before the cut).
func TestErrorDescriptionSanitized(t *testing.T) {
	x := strings.Repeat("x", 195)
	tests := []struct {
		name string
		desc string // attribute value as written in XML
		want string
	}{
		{name: "plain", desc: "Incorrect user credentials", want: "Incorrect user credentials"},
		{name: "key redacted", desc: "API key " + fakeKey + " is invalid", want: "API key [redacted] is invalid"},
		{name: "controls removed", desc: "Bad&#10;key&#9;now&#x202E;&#x85;!", want: "Badkeynow!"},
		{name: "trimmed", desc: "  Bad key  ", want: "Bad key"},
		{name: "exactly 200 bytes", desc: strings.Repeat("d", 200), want: strings.Repeat("d", 200)},
		{name: "cut to 200 bytes", desc: strings.Repeat("d", 250), want: strings.Repeat("d", 200)},
		{name: "cut on UTF-8 boundary", desc: strings.Repeat("d", 199) + "ü!", want: strings.Repeat("d", 199)},
		{name: "key straddling the cut", desc: x + fakeKey, want: x + "[reda"},
		{name: "empty", desc: "", want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFakeIndexer(t, xmlOK(errorBody("100", tt.desc)))
			_, err := newClient(t, f.URL()).Caps(context.Background())
			var ae *indexer.APIError
			if !errors.As(err, &ae) {
				t.Fatalf("error %v is not an *APIError", err)
			}
			if ae.Description != tt.want {
				t.Errorf("Description = %q, want %q", ae.Description, tt.want)
			}
			if strings.Contains(err.Error(), fakeKey[:8]) {
				t.Errorf("error text %q contains a key prefix", err.Error())
			}
			assertNoKey(t, err)
		})
	}
}

// A client without a key does not redact (decisions "Sanitizing").
func TestErrorDescriptionEmptyKey(t *testing.T) {
	f := newFakeIndexer(t, xmlOK(errorBody("100", "Missing key")))
	c := newClientWith(t, indexer.Config{URL: f.URL()})
	_, err := c.Caps(context.Background())
	var ae *indexer.APIError
	if !errors.As(err, &ae) {
		t.Fatalf("error %v is not an *APIError", err)
	}
	if ae.Description != "Missing key" {
		t.Errorf("Description = %q, want %q", ae.Description, "Missing key")
	}
}

// docs/search.md: "A transport error is wrapped with ErrUnreachable";
// doc.go: "transport errors are unwrapped from *url.Error, which quotes the
// whole URL".
func TestTransportError(t *testing.T) {
	dead := httptest.NewServer(http.NotFoundHandler())
	base := dead.URL
	dead.Close()
	for _, m := range apiMethods {
		t.Run(m.name, func(t *testing.T) {
			err := m.call(context.Background(), newClient(t, base), base)
			if !errors.Is(err, indexer.ErrUnreachable) {
				t.Fatalf("error = %v, want ErrUnreachable", err)
			}
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("transport error %v matches a context error", err)
			}
			var ue *url.Error
			if errors.As(err, &ue) {
				t.Errorf("error still wraps a *url.Error: %v", err)
			}
			if strings.Contains(err.Error(), "apikey=") || strings.Contains(err.Error(), "/api?") || strings.Contains(err.Error(), "/getnzb/") {
				t.Errorf("error text contains the request URL: %q", err.Error())
			}
			assertNoKey(t, err)
		})
	}
}

// partialPrefix is the start of a valid answer for the request, so a
// streaming parser cannot fail on the root before the context ends.
func partialPrefix(r *http.Request) string {
	switch {
	case r.URL.Query().Get("t") == "caps":
		return `<?xml version="1.0"?><caps><limits max="100" default="50"/>`
	case r.URL.Query().Get("t") == "get" || strings.HasPrefix(r.URL.Path, "/getnzb/"):
		return `<?xml version="1.0"?><nzb xmlns="http://www.newzbin.com/DTD/2003/nzb">`
	default:
		return `<?xml version="1.0"?><rss version="2.0"><channel>`
	}
}

// blockUntil blocks the handler until the client goes away or the test
// ends; it never sleeps.
func blockUntil(r *http.Request, done <-chan struct{}) {
	select {
	case <-r.Context().Done():
	case <-done:
	}
}

// docs/search.md: "a cancelled or expired context is returned as the
// context error (wrapped)"; decisions: before or during the request or the
// body read, and it does NOT match ErrUnreachable.
func TestContextErrors(t *testing.T) {
	tests := []struct {
		name string
		// partial makes the handler send headers and part of the body before
		// it blocks, so the context ends during the body read.
		partial bool
		// run calls the method with a context that ends as the case wants.
		run     func(t *testing.T, m apiMethod, c *indexer.Client, base string, started <-chan struct{}) error
		wantErr error
	}{
		{
			name: "deadline while waiting for headers",
			run: func(t *testing.T, m apiMethod, c *indexer.Client, base string, _ <-chan struct{}) error {
				ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
				defer cancel()
				return m.call(ctx, c, base)
			},
			wantErr: context.DeadlineExceeded,
		},
		{
			name:    "deadline during body read",
			partial: true,
			run: func(t *testing.T, m apiMethod, c *indexer.Client, base string, _ <-chan struct{}) error {
				ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
				defer cancel()
				return m.call(ctx, c, base)
			},
			wantErr: context.DeadlineExceeded,
		},
		{
			name: "cancel during request",
			run: func(t *testing.T, m apiMethod, c *indexer.Client, base string, started <-chan struct{}) error {
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				go func() {
					<-started
					cancel()
				}()
				return m.call(ctx, c, base)
			},
			wantErr: context.Canceled,
		},
		{
			name:    "cancel during body read",
			partial: true,
			run: func(t *testing.T, m apiMethod, c *indexer.Client, base string, started <-chan struct{}) error {
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				go func() {
					<-started
					cancel()
				}()
				return m.call(ctx, c, base)
			},
			wantErr: context.Canceled,
		},
		{
			name: "cancelled before the call",
			run: func(t *testing.T, m apiMethod, c *indexer.Client, base string, _ <-chan struct{}) error {
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				return m.call(ctx, c, base)
			},
			wantErr: context.Canceled,
		},
	}
	for _, m := range apiMethods {
		for _, tt := range tests {
			t.Run(m.name+"/"+tt.name, func(t *testing.T) {
				done := make(chan struct{})
				started := make(chan struct{}, 1)
				f := newFakeIndexer(t, func(w http.ResponseWriter, r *http.Request) {
					if tt.partial {
						w.Header().Set("Content-Type", "application/xml")
						w.WriteHeader(http.StatusOK)
						_, _ = w.Write([]byte(partialPrefix(r)))
						if fl, ok := w.(http.Flusher); ok {
							fl.Flush()
						}
					}
					select {
					case started <- struct{}{}:
					default:
					}
					blockUntil(r, done)
				})
				// Registered after the server's Close, so it runs first and
				// releases any handler still blocked.
				t.Cleanup(func() { close(done) })

				err := tt.run(t, m, newClient(t, f.URL()), f.URL(), started)
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("error = %v, want %v", err, tt.wantErr)
				}
				if errors.Is(err, indexer.ErrUnreachable) {
					t.Errorf("context error %v matches ErrUnreachable", err)
				}
				assertNoKey(t, err)
			})
		}
	}
}

// docs/search.md "Key redaction": CheckRedirect "deletes the Referer
// header (Go would otherwise send the previous URL, query and key
// included, to the redirect target)". Server A redirects to server B,
// which records the Referer; with the default and with a caller's client.
func TestRedirectDropsReferer(t *testing.T) {
	clients := []struct {
		name string
		hc   func() *http.Client
	}{
		{name: "default client", hc: func() *http.Client { return nil }},
		{name: "caller client", hc: func() *http.Client { return &http.Client{} }},
	}
	for _, m := range apiMethods {
		for _, cl := range clients {
			t.Run(m.name+"/"+cl.name, func(t *testing.T) {
				b := newFakeIndexer(t, serveByRequest(t))
				a := newFakeIndexer(t, func(w http.ResponseWriter, r *http.Request) {
					http.Redirect(w, r, b.URL()+r.URL.Path+"?"+r.URL.RawQuery, http.StatusFound)
				})
				c := newClientWith(t, indexer.Config{URL: a.URL(), APIKey: fakeKey, HTTPClient: cl.hc()})
				if err := m.call(context.Background(), c, a.URL()); err != nil {
					t.Fatalf("call: %v", err)
				}
				got := b.onlyRequest(t)
				if ref := got.Header.Get("Referer"); ref != "" {
					t.Errorf("redirect target got Referer %q, want none", ref)
				}
				if ua := got.Header.Get("User-Agent"); ua != "Downstream" {
					t.Errorf("redirected request User-Agent = %q, want Downstream", ua)
				}
			})
		}
	}
}

// decisions "Requests": "more than 10 redirects is an error →
// ErrUnreachable", without the key (the Location carries it).
func TestTooManyRedirects(t *testing.T) {
	for _, m := range apiMethods {
		t.Run(m.name, func(t *testing.T) {
			f := newFakeIndexer(t, func(w http.ResponseWriter, r *http.Request) {
				hop, _ := strconv.Atoi(r.URL.Query().Get("hop"))
				http.Redirect(w, r, "/loop?hop="+strconv.Itoa(hop+1)+"&apikey="+fakeKey, http.StatusFound)
			})
			err := m.call(context.Background(), newClient(t, f.URL()), f.URL())
			if !errors.Is(err, indexer.ErrUnreachable) {
				t.Fatalf("error = %v, want ErrUnreachable", err)
			}
			assertNoKey(t, err)
			if n := len(f.requests()); n > 11 {
				t.Errorf("client followed %d requests, want at most 11", n)
			}
		})
	}
}

// A redirect to a dead server: the transport error carries the redirect
// target, key included; the returned error must not.
func TestRedirectToDeadServer(t *testing.T) {
	dead := httptest.NewServer(http.NotFoundHandler())
	deadURL := dead.URL
	dead.Close()
	for _, m := range apiMethods {
		t.Run(m.name, func(t *testing.T) {
			f := newFakeIndexer(t, func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, deadURL+"/api?t=caps&apikey="+fakeKey, http.StatusFound)
			})
			err := m.call(context.Background(), newClient(t, f.URL()), f.URL())
			if !errors.Is(err, indexer.ErrUnreachable) {
				t.Fatalf("error = %v, want ErrUnreachable", err)
			}
			assertNoKey(t, err)
		})
	}
}

// streamXML answers 200 with prefix, then spaces, then suffix, total bytes
// long, written in chunks from one buffer.
func streamXML(prefix, suffix string, total int) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(http.StatusOK)
		if _, err := w.Write([]byte(prefix)); err != nil {
			return
		}
		chunk := []byte(strings.Repeat(" ", 64<<10))
		left := total - len(prefix) - len(suffix)
		for left > 0 {
			n := min(left, len(chunk))
			if _, err := w.Write(chunk[:n]); err != nil {
				return // the client stopped reading
			}
			left -= n
		}
		_, _ = w.Write([]byte(suffix))
	}
}

// docs/search.md "Responses": "Bodies are capped (caps and search 10 MiB
// ...); a larger body is an error, not a truncated parse"; decisions: "a
// body of more bytes → ErrNotNewznab". Exactly the cap is accepted.
func TestAPIBodyCap(t *testing.T) {
	tests := []struct {
		name   string
		prefix string
		suffix string
		call   func(ctx context.Context, c *indexer.Client) error
	}{
		{
			name:   "Caps",
			prefix: `<?xml version="1.0"?><caps><limits max="100" default="50"/>`,
			suffix: `</caps>`,
			call: func(ctx context.Context, c *indexer.Client) error {
				caps, err := c.Caps(ctx)
				if err == nil && caps.Limits.Max != 100 {
					return fmt.Errorf("limits max = %d, want 100", caps.Limits.Max)
				}
				return err
			},
		},
		{
			name:   "Search",
			prefix: `<?xml version="1.0"?><rss version="2.0"><channel><item><title>T</title><guid isPermaLink="false">g</guid></item>`,
			suffix: `</channel></rss>`,
			call: func(ctx context.Context, c *indexer.Client) error {
				items, err := c.Search(ctx, indexer.Request{Function: indexer.FuncSearch, Query: "x"})
				if err == nil && len(items) != 1 {
					return fmt.Errorf("got %d items, want 1", len(items))
				}
				return err
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name+"/exactly the cap", func(t *testing.T) {
			f := newFakeIndexer(t, streamXML(tt.prefix, tt.suffix, apiCap))
			if err := tt.call(context.Background(), newClient(t, f.URL())); err != nil {
				t.Fatalf("body of exactly %d bytes: %v", apiCap, err)
			}
		})
		t.Run(tt.name+"/one byte over", func(t *testing.T) {
			f := newFakeIndexer(t, streamXML(tt.prefix, tt.suffix, apiCap+1))
			err := tt.call(context.Background(), newClient(t, f.URL()))
			if !errors.Is(err, indexer.ErrNotNewznab) {
				t.Fatalf("error = %v, want ErrNotNewznab", err)
			}
			assertNoKey(t, err)
		})
	}
}
