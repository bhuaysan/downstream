package indexer_test

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"testing"

	"downstream/internal/indexer"
)

// docs/search.md "URL": New "removes trailing slashes from the path and
// appends /api when the path does not then end in /api"; decisions: "Other
// existing query parameters are kept and sent with every API request".
func TestNewNormalizesURL(t *testing.T) {
	tests := []struct {
		name      string
		suffix    string // appended to the server URL
		upperHTTP bool   // write the scheme as "HTTP"
		wantPath  string
		wantExtra url.Values // extra query params the request must carry
	}{
		{name: "bare host", suffix: "", wantPath: "/api"},
		{name: "bare host trailing slash", suffix: "/", wantPath: "/api"},
		{name: "api", suffix: "/api", wantPath: "/api"},
		{name: "api trailing slash", suffix: "/api/", wantPath: "/api"},
		{name: "api several trailing slashes", suffix: "/api///", wantPath: "/api"},
		// docs/search.md: "https://host/api/v1/api stays as is".
		{name: "api v1 api unchanged", suffix: "/api/v1/api", wantPath: "/api/v1/api"},
		{name: "sub path gets api", suffix: "/sub", wantPath: "/sub/api"},
		{name: "sub path trailing slash", suffix: "/sub/", wantPath: "/sub/api"},
		// "ends in /api" means the path segment, not the letters "api".
		{name: "path ending in letters api", suffix: "/myapi", wantPath: "/myapi/api"},
		{name: "api v1", suffix: "/api/v1", wantPath: "/api/v1/api"},
		{
			name:      "extra query param kept",
			suffix:    "/api?foo=bar",
			wantPath:  "/api",
			wantExtra: url.Values{"foo": {"bar"}},
		},
		{
			name:      "extra query params kept on bare host",
			suffix:    "?foo=bar&x=1",
			wantPath:  "/api",
			wantExtra: url.Values{"foo": {"bar"}, "x": {"1"}},
		},
		// decisions: "Scheme http/https only (case-insensitive via url.Parse)".
		{name: "upper case scheme", suffix: "", upperHTTP: true, wantPath: "/api"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFakeIndexer(t, xmlOK(readFixture(t, "caps.xml")))
			base := f.URL()
			if tt.upperHTTP {
				base = "HTTP" + strings.TrimPrefix(base, "http")
			}
			c := newClient(t, base+tt.suffix)
			if _, err := c.Caps(context.Background()); err != nil {
				t.Fatalf("Caps: %v", err)
			}
			got := f.onlyRequest(t)
			if got.Path != tt.wantPath {
				t.Errorf("path = %q, want %q", got.Path, tt.wantPath)
			}
			if g := got.Query.Get("t"); g != "caps" {
				t.Errorf("t = %q, want caps", g)
			}
			for k, want := range tt.wantExtra {
				if g := got.Query[k]; strings.Join(g, ",") != strings.Join(want, ",") {
					t.Errorf("query %s = %q, want %q", k, g, want)
				}
			}
		})
	}
}

// The normalized URL and its extra params are used for t=get too
// (client.go FetchNZB: "t=get&id=<guid> on the API URL").
func TestNewNormalizedURLUsedForGet(t *testing.T) {
	f := newFakeIndexer(t, respond(http.StatusOK, "application/x-nzb", readFixture(t, "valid.nzb"), nil))
	c := newClient(t, f.URL()+"/sub/?foo=bar")
	if _, err := c.FetchNZB(context.Background(), indexer.Item{Title: "x", GUID: "g1"}); err != nil {
		t.Fatalf("FetchNZB: %v", err)
	}
	got := f.onlyRequest(t)
	if got.Path != "/sub/api" {
		t.Errorf("path = %q, want /sub/api", got.Path)
	}
	if got.Query.Get("foo") != "bar" || got.Query.Get("t") != "get" || got.Query.Get("id") != "g1" {
		t.Errorf("query = %v, want foo=bar, t=get, id=g1", got.Query)
	}
}

// errors.go ErrInvalidURL; decisions "URL / New": http/https only, host
// required, an apikey parameter (any case) is rejected, and "The error text
// never contains the URL or the key".
func TestNewRejectsInvalidURL(t *testing.T) {
	tests := []struct {
		name string
		url  string
	}{
		{name: "empty", url: ""},
		{name: "ftp scheme", url: "ftp://indexer.example/api"},
		{name: "no scheme", url: "indexer.example/api"},
		{name: "scheme relative", url: "//indexer.example/api"},
		{name: "no host", url: "http:///api"},
		{name: "scheme only", url: "https://"},
		{name: "opaque mailto", url: "mailto:admin@indexer.example"},
		{name: "javascript", url: "javascript:alert(1)"},
		{name: "unparsable", url: "http://[::1"},
		{name: "apikey param", url: "https://indexer.example/api?apikey=" + fakeKey},
		{name: "APIKEY param upper case", url: "https://indexer.example/api?APIKEY=" + fakeKey},
		{name: "ApiKey param mixed case", url: "https://indexer.example/api?ApiKey=" + fakeKey},
		{name: "apikey after other param", url: "https://indexer.example/api?foo=1&apikey=" + fakeKey},
		{name: "apikey empty value", url: "https://indexer.example/api?apikey="},
		{name: "ftp with apikey", url: "ftp://indexer.example/api?apikey=" + fakeKey},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := indexer.New(indexer.Config{URL: tt.url, APIKey: fakeKey})
			if !errors.Is(err, indexer.ErrInvalidURL) {
				t.Fatalf("New(%q) error = %v, want ErrInvalidURL", tt.url, err)
			}
			if c != nil {
				t.Errorf("New(%q) returned a client with the error", tt.url)
			}
			assertNoKey(t, err)
			if tt.url != "" && strings.Contains(err.Error(), tt.url) {
				t.Errorf("error text contains the URL: %q", err.Error())
			}
		})
	}
}

// countingTransport counts the requests it sends and passes them on.
type countingTransport struct {
	mu sync.Mutex
	n  int
}

func (c *countingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	c.mu.Lock()
	c.n++
	c.mu.Unlock()
	return http.DefaultTransport.RoundTrip(r)
}

func (c *countingTransport) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.n
}

// client.go Config.HTTPClient: "New uses a copy"; decisions: "the caller's
// client is never mutated (its CheckRedirect stays as it was)". The copy
// still uses the caller's transport.
func TestNewDoesNotMutateHTTPClient(t *testing.T) {
	// The caller's client redirects through to the caps fixture.
	f := newFakeIndexer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("hop") == "" {
			http.Redirect(w, r, r.URL.Path+"?"+r.URL.RawQuery+"&hop=1", http.StatusFound)
			return
		}
		xmlOK(readFixture(t, "caps.xml"))(w, r)
	})
	tr := &countingTransport{}
	hc := &http.Client{Transport: tr}
	c := newClientWith(t, indexer.Config{URL: f.URL(), APIKey: fakeKey, HTTPClient: hc})
	if _, err := c.Caps(context.Background()); err != nil {
		t.Fatalf("Caps: %v", err)
	}
	if hc.CheckRedirect != nil {
		t.Error("caller's http.Client.CheckRedirect was set")
	}
	if hc.Transport != tr {
		t.Error("caller's http.Client.Transport was replaced")
	}
	if hc.Timeout != 0 || hc.Jar != nil {
		t.Errorf("caller's http.Client was changed: Timeout %v, Jar %v", hc.Timeout, hc.Jar)
	}
	if tr.count() < 2 {
		t.Errorf("caller's transport saw %d requests, want the request and its redirect (2)", tr.count())
	}

	// A nil HTTPClient uses http.DefaultClient's settings without changing it.
	c = newClientWith(t, indexer.Config{URL: f.URL(), APIKey: fakeKey})
	if _, err := c.Caps(context.Background()); err != nil {
		t.Fatalf("Caps with nil HTTPClient: %v", err)
	}
	if http.DefaultClient.CheckRedirect != nil {
		t.Error("http.DefaultClient.CheckRedirect was set")
	}
}

// requestCall is one client call whose request is inspected.
type requestCall struct {
	name string
	// isAPI is true when the request goes to the API URL (apikey expected).
	isAPI bool
	call  func(ctx context.Context, c *indexer.Client, base string) error
}

func requestCalls() []requestCall {
	return []requestCall{
		{name: "Caps", isAPI: true, call: func(ctx context.Context, c *indexer.Client, _ string) error {
			_, err := c.Caps(ctx)
			return err
		}},
		{name: "Search", isAPI: true, call: func(ctx context.Context, c *indexer.Client, _ string) error {
			_, err := c.Search(ctx, indexer.Request{Function: indexer.FuncSearch, Query: "q"})
			return err
		}},
		{name: "FetchNZB/get", isAPI: true, call: func(ctx context.Context, c *indexer.Client, _ string) error {
			_, err := c.FetchNZB(ctx, indexer.Item{Title: "x", GUID: "aaa111"})
			return err
		}},
		{name: "FetchNZB/NZBURL", call: func(ctx context.Context, c *indexer.Client, base string) error {
			_, err := c.FetchNZB(ctx, indexer.Item{Title: "x", GUID: "aaa111", NZBURL: base + "/getnzb/aaa111.nzb"})
			return err
		}},
	}
}

// serveByRequest answers caps, search or an NZB depending on the request,
// so every method gets a valid answer from one server.
func serveByRequest(t *testing.T) http.HandlerFunc {
	caps := readFixture(t, "caps.xml")
	search := readFixture(t, "search.xml")
	nzbBody := readFixture(t, "valid.nzb")
	return func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Query().Get("t") == "caps":
			xmlOK(caps)(w, r)
		case r.URL.Query().Get("t") == "get" || strings.HasPrefix(r.URL.Path, "/getnzb/"):
			respond(http.StatusOK, "application/x-nzb", nzbBody, nil)(w, r)
		default:
			xmlOK(search)(w, r)
		}
	}
}

// docs/search.md "Requests": "User-Agent: Downstream, never with
// Downstream's own X-Api-Key"; decisions: "apikey is sent when
// Config.APIKey is non-empty, omitted when it is empty".
func TestRequestHeadersAndAPIKey(t *testing.T) {
	for _, rc := range requestCalls() {
		for _, key := range []string{fakeKey, ""} {
			name := rc.name + "/with key"
			if key == "" {
				name = rc.name + "/without key"
			}
			t.Run(name, func(t *testing.T) {
				f := newFakeIndexer(t, serveByRequest(t))
				c := newClientWith(t, indexer.Config{URL: f.URL(), APIKey: key})
				if err := rc.call(context.Background(), c, f.URL()); err != nil {
					t.Fatalf("call: %v", err)
				}
				got := f.onlyRequest(t)
				if ua := got.Header.Get("User-Agent"); ua != "Downstream" {
					t.Errorf("User-Agent = %q, want Downstream", ua)
				}
				if _, ok := got.Header["X-Api-Key"]; ok {
					t.Errorf("request carries X-Api-Key header %q", got.Header.Get("X-Api-Key"))
				}
				vals, has := got.Query["apikey"]
				switch {
				case !rc.isAPI:
					// client.go FetchNZB fetches it.NZBURL as is.
					if has {
						t.Errorf("apikey %q added to the NZB URL", vals)
					}
				case key == "":
					if has {
						t.Errorf("apikey %q sent although Config.APIKey is empty", vals)
					}
				default:
					if len(vals) != 1 || vals[0] != fakeKey {
						t.Errorf("apikey = %q, want the configured key once", vals)
					}
				}
			})
		}
	}
}

// docs/search.md "Requests": Search sends t, q, cat, season, ep, imdbid,
// maxage, limit and always extended=1; "Empty fields are not sent".
// decisions: cat is a comma list in document order; ep is sent whenever
// Episode != 0.
func TestSearchRequestParams(t *testing.T) {
	tests := []struct {
		name string
		req  indexer.Request
		want map[string]string // every query param except apikey
	}{
		{
			name: "zero values omitted",
			req:  indexer.Request{Function: indexer.FuncSearch},
			want: map[string]string{"t": "search", "extended": "1"},
		},
		{
			name: "query only",
			req:  indexer.Request{Function: indexer.FuncSearch, Query: "some movie"},
			want: map[string]string{"t": "search", "q": "some movie", "extended": "1"},
		},
		{
			name: "query with special characters round trips",
			req:  indexer.Request{Function: indexer.FuncSearch, Query: `a&b=c+d "e" ü/#%?;x`},
			want: map[string]string{"t": "search", "q": `a&b=c+d "e" ü/#%?;x`, "extended": "1"},
		},
		{
			name: "single category",
			req:  indexer.Request{Function: indexer.FuncSearch, Query: "x", Categories: []int{5000}},
			want: map[string]string{"t": "search", "q": "x", "cat": "5000", "extended": "1"},
		},
		{
			name: "category list in order",
			req:  indexer.Request{Function: indexer.FuncSearch, Query: "x", Categories: []int{2045, 2000, 2040}},
			want: map[string]string{"t": "search", "q": "x", "cat": "2045,2000,2040", "extended": "1"},
		},
		{
			name: "empty category slice omitted",
			req:  indexer.Request{Function: indexer.FuncSearch, Query: "x", Categories: []int{}},
			want: map[string]string{"t": "search", "q": "x", "extended": "1"},
		},
		{
			name: "tvsearch season and episode",
			req:  indexer.Request{Function: indexer.FuncTVSearch, Query: "some show", Season: 2, Episode: 5},
			want: map[string]string{"t": "tvsearch", "q": "some show", "season": "2", "ep": "5", "extended": "1"},
		},
		{
			name: "tvsearch season only",
			req:  indexer.Request{Function: indexer.FuncTVSearch, Query: "some show", Season: 3},
			want: map[string]string{"t": "tvsearch", "q": "some show", "season": "3", "extended": "1"},
		},
		{
			// decisions: "ep is sent whenever Episode != 0 (the client does
			// not second-guess; Plan does)".
			name: "episode without season still sent",
			req:  indexer.Request{Function: indexer.FuncTVSearch, Query: "some show", Episode: 7},
			want: map[string]string{"t": "tvsearch", "q": "some show", "ep": "7", "extended": "1"},
		},
		{
			name: "movie imdbid without query",
			req:  indexer.Request{Function: indexer.FuncMovie, IMDbID: "1234567"},
			want: map[string]string{"t": "movie", "imdbid": "1234567", "extended": "1"},
		},
		{
			name: "maxage and limit",
			req:  indexer.Request{Function: indexer.FuncSearch, Query: "x", MaxAgeDays: 7, Limit: 100},
			want: map[string]string{"t": "search", "q": "x", "maxage": "7", "limit": "100", "extended": "1"},
		},
		{
			name: "everything",
			req: indexer.Request{
				Function: indexer.FuncTVSearch, Query: "show", Categories: []int{5000, 5040},
				Season: 1, Episode: 2, IMDbID: "7654321", MaxAgeDays: 30, Limit: 50,
			},
			want: map[string]string{
				"t": "tvsearch", "q": "show", "cat": "5000,5040", "season": "1", "ep": "2",
				"imdbid": "7654321", "maxage": "30", "limit": "50", "extended": "1",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFakeIndexer(t, xmlOK(readFixture(t, "search_empty.xml")))
			c := newClient(t, f.URL())
			if _, err := c.Search(context.Background(), tt.req); err != nil {
				t.Fatalf("Search: %v", err)
			}
			got := f.onlyRequest(t)
			if got.Path != "/api" {
				t.Errorf("path = %q, want /api", got.Path)
			}
			if k := got.Query["apikey"]; len(k) != 1 || k[0] != fakeKey {
				t.Errorf("apikey = %q, want the key once", k)
			}
			var gotKeys []string
			for k, v := range got.Query {
				if k == "apikey" {
					continue
				}
				gotKeys = append(gotKeys, k)
				if len(v) != 1 {
					t.Errorf("param %s sent %d times: %q", k, len(v), v)
				}
				want, ok := tt.want[k]
				if !ok {
					t.Errorf("unexpected param %s=%q", k, v)
					continue
				}
				if v[0] != want {
					t.Errorf("param %s = %q, want %q", k, v[0], want)
				}
			}
			var wantKeys []string
			for k := range tt.want {
				wantKeys = append(wantKeys, k)
			}
			sort.Strings(gotKeys)
			sort.Strings(wantKeys)
			if strings.Join(gotKeys, ",") != strings.Join(wantKeys, ",") {
				t.Errorf("params = %v, want %v", gotKeys, wantKeys)
			}
		})
	}
}

// client.go Client: "safe for concurrent use". Run under -race.
func TestClientConcurrentUse(t *testing.T) {
	f := newFakeIndexer(t, serveByRequest(t))
	c := newClient(t, f.URL())
	var wg sync.WaitGroup
	errs := make(chan error, 30)
	for range 10 {
		wg.Add(3)
		go func() {
			defer wg.Done()
			_, err := c.Caps(context.Background())
			errs <- err
		}()
		go func() {
			defer wg.Done()
			_, err := c.Search(context.Background(), indexer.Request{Function: indexer.FuncSearch, Query: "x"})
			errs <- err
		}()
		go func() {
			defer wg.Done()
			_, err := c.FetchNZB(context.Background(), indexer.Item{Title: "x", GUID: "g"})
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("concurrent call: %v", err)
		}
	}
}
