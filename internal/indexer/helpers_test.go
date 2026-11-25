package indexer_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"downstream/internal/indexer"
)

// fakeKey is the test API key used everywhere (decisions file header). It is
// fake; the tests assert that it never leaks into an error text.
const fakeKey = "f00dfacef00dfacef00dfacef00dface"

// apiCap is the body cap for caps and search answers (decisions: "Body caps:
// caps and search 10 MiB (10<<20 bytes)").
const apiCap = 10 << 20

// allSentinels lists every sentinel of the package, for "matches none" checks.
var allSentinels = []struct {
	name string
	err  error
}{
	{"ErrInvalidURL", indexer.ErrInvalidURL},
	{"ErrKeyRejected", indexer.ErrKeyRejected},
	{"ErrRateLimited", indexer.ErrRateLimited},
	{"ErrNoSuchItem", indexer.ErrNoSuchItem},
	{"ErrUnreachable", indexer.ErrUnreachable},
	{"ErrNotNewznab", indexer.ErrNotNewznab},
	{"ErrNotNZB", indexer.ErrNotNZB},
}

// recorded is one request seen by a fake indexer.
type recorded struct {
	Path   string
	Query  url.Values
	Header http.Header
}

// fakeIndexer is an httptest server that records every request and then
// calls its handler.
type fakeIndexer struct {
	srv *httptest.Server

	mu   sync.Mutex
	reqs []recorded
}

// newFakeIndexer starts a recording server. It is closed when the test ends.
func newFakeIndexer(t *testing.T, h http.HandlerFunc) *fakeIndexer {
	t.Helper()
	f := &fakeIndexer{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.reqs = append(f.reqs, recorded{
			Path:   r.URL.Path,
			Query:  r.URL.Query(),
			Header: r.Header.Clone(),
		})
		f.mu.Unlock()
		h(w, r)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

// URL is the base URL of the server.
func (f *fakeIndexer) URL() string { return f.srv.URL }

// requests returns a copy of the recorded requests.
func (f *fakeIndexer) requests() []recorded {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]recorded(nil), f.reqs...)
}

// onlyRequest fails the test unless exactly one request was recorded.
func (f *fakeIndexer) onlyRequest(t *testing.T) recorded {
	t.Helper()
	reqs := f.requests()
	if len(reqs) != 1 {
		t.Fatalf("server saw %d requests, want 1", len(reqs))
	}
	return reqs[0]
}

// readFixture returns testdata/<name>.
func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return b
}

// respond answers with status, content type and body, plus extra headers.
func respond(status int, contentType string, body []byte, headers map[string]string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		for k, v := range headers {
			w.Header().Set(k, v)
		}
		if contentType != "" {
			w.Header().Set("Content-Type", contentType)
		}
		w.WriteHeader(status)
		_, _ = w.Write(body)
	}
}

// xmlOK answers 200 with an XML body.
func xmlOK(body []byte) http.HandlerFunc {
	return respond(http.StatusOK, "application/xml; charset=utf-8", body, nil)
}

// newClient builds a client for base with the fake key and fails the test
// on an error.
func newClient(t *testing.T, base string) *indexer.Client {
	t.Helper()
	return newClientWith(t, indexer.Config{URL: base, APIKey: fakeKey})
}

// newClientWith builds a client from cfg and fails the test on an error.
func newClientWith(t *testing.T, cfg indexer.Config) *indexer.Client {
	t.Helper()
	c, err := indexer.New(cfg)
	if err != nil {
		t.Fatalf("New(%q): %v", cfg.URL, err)
	}
	if c == nil {
		t.Fatalf("New(%q) returned a nil client without error", cfg.URL)
	}
	return c
}

// assertNoKey fails when the API key appears in err's text, in the text of
// any error it wraps, or in an *APIError description (docs/search.md "Key
// redaction": "Tests assert that the key appears in no returned error for
// every failure path").
func assertNoKey(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		return
	}
	if strings.Contains(err.Error(), fakeKey) {
		t.Errorf("error text contains the API key: %q", err.Error())
	}
	var ae *indexer.APIError
	if errors.As(err, &ae) && strings.Contains(ae.Description, fakeKey) {
		t.Errorf("APIError.Description contains the API key: %q", ae.Description)
	}
	walkErrors(err, func(e error) {
		if strings.Contains(e.Error(), fakeKey) {
			t.Errorf("wrapped error %T contains the API key: %q", e, e.Error())
		}
	})
}

// walkErrors calls fn for err and every error in its tree.
func walkErrors(err error, fn func(error)) {
	if err == nil {
		return
	}
	fn(err)
	switch u := err.(type) { //nolint:errorlint // walking the tree by hand on purpose
	case interface{ Unwrap() error }:
		walkErrors(u.Unwrap(), fn)
	case interface{ Unwrap() []error }:
		for _, e := range u.Unwrap() {
			walkErrors(e, fn)
		}
	}
}

// matchedSentinels returns the names of the sentinels err matches.
func matchedSentinels(err error) []string {
	var out []string
	for _, s := range allSentinels {
		if errors.Is(err, s.err) {
			out = append(out, s.name)
		}
	}
	return out
}

// apiMethod calls one client method against a server base URL. The
// FetchNZB variants use an NZB URL on the same server (carrying the key,
// like real indexer links) or the t=get fallback.
type apiMethod struct {
	name string
	// nzb is true for FetchNZB, whose non-NZB answers are ErrNotNZB
	// instead of ErrNotNewznab.
	nzb  bool
	call func(ctx context.Context, c *indexer.Client, base string) error
}

var apiMethods = []apiMethod{
	{
		name: "Caps",
		call: func(ctx context.Context, c *indexer.Client, _ string) error {
			_, err := c.Caps(ctx)
			return err
		},
	},
	{
		name: "Search",
		call: func(ctx context.Context, c *indexer.Client, _ string) error {
			_, err := c.Search(ctx, indexer.Request{Function: indexer.FuncSearch, Query: "some movie"})
			return err
		},
	},
	{
		name: "FetchNZB/NZBURL",
		nzb:  true,
		call: func(ctx context.Context, c *indexer.Client, base string) error {
			_, err := c.FetchNZB(ctx, indexer.Item{
				Title:  "Some.Movie",
				GUID:   "aaa111",
				NZBURL: base + "/getnzb/aaa111.nzb?i=1&r=" + fakeKey,
			})
			return err
		},
	},
	{
		name: "FetchNZB/get",
		nzb:  true,
		call: func(ctx context.Context, c *indexer.Client, _ string) error {
			_, err := c.FetchNZB(ctx, indexer.Item{Title: "Some.Movie", GUID: "aaa111"})
			return err
		},
	},
}

// rssWithItems wraps item XML in a UTF-8 Newznab RSS document.
func rssWithItems(items ...string) []byte {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:newznab="http://www.newznab.com/DTD/2010/feeds/attributes/">
<channel>
`)
	for _, it := range items {
		b.WriteString("<item>")
		b.WriteString(it)
		b.WriteString("</item>\n")
	}
	b.WriteString("</channel>\n</rss>\n")
	return []byte(b.String())
}

// searchBody runs a search against a server answering body and returns the
// items. The client uses apiKey.
func searchBody(t *testing.T, apiKey string, body []byte) ([]indexer.Item, error) {
	t.Helper()
	f := newFakeIndexer(t, xmlOK(body))
	c := newClientWith(t, indexer.Config{URL: f.URL(), APIKey: apiKey})
	return c.Search(context.Background(), indexer.Request{Function: indexer.FuncSearch, Query: "x"})
}

// searchOne runs a search that must return exactly one item.
func searchOne(t *testing.T, item string) indexer.Item {
	t.Helper()
	items, err := searchBody(t, fakeKey, rssWithItems(item))
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("Search returned %d items, want 1: %+v", len(items), items)
	}
	return items[0]
}
