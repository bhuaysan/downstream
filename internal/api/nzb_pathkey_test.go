package api

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// M11: some indexers put their key into the URL path, after an "&" or ";"
// and without any "?" (…/getnzb/abc.nzb&i=1&r=KEY). The path is therefore
// not safe to log, and the job name taken from the last path element is cut
// at the first "&" or ";" (docs/api.md "Queue").
const pathSecret = "pathsecretkey"

var pathKeyCases = []struct {
	name string
	path string
}{
	{name: "ampersand", path: "/getnzb/Some.Release.nzb&i=1&r=" + pathSecret},
	{name: "semicolon", path: "/getnzb/Some.Release.nzb;r=" + pathSecret},
}

const pathKeyName = "Some.Release"

// wantNoPathSecret fails when the daemon log or the answer carries the key
// from the URL path.
func wantNoPathSecret(t *testing.T, env *testEnv, body []byte) {
	t.Helper()
	if strings.Contains(string(body), pathSecret) {
		t.Errorf("answer contains the key from the URL path: %s", body)
	}
	time.Sleep(50 * time.Millisecond) // asynchronous job log lines
	if logs := env.logs.String(); strings.Contains(logs, pathSecret) {
		t.Errorf("daemon log contains the key from the URL path:\n%s", logs)
	}
}

func TestURLWithKeyInPathRESTFailure(t *testing.T) {
	for _, tt := range pathKeyCases {
		t.Run(tt.name, func(t *testing.T) {
			env := newEnv(t, envOpts{})
			up := newUpstream(t, func(w http.ResponseWriter, _ *http.Request) {
				http.Error(w, "gone", http.StatusNotFound)
			})
			res := env.postURL(t, map[string]any{"url": up.srv.URL + tt.path})
			items := addItems(t, res)
			if len(items) != 1 {
				t.Fatalf("got %d items, want 1", len(items))
			}
			if got := items[0]["name"]; got != pathKeyName {
				t.Errorf("item name = %v, want %q", got, pathKeyName)
			}
			wantNoPathSecret(t, env, res.Body)
		})
	}
}

func TestURLWithKeyInPathRESTAdded(t *testing.T) {
	for _, tt := range pathKeyCases {
		t.Run(tt.name, func(t *testing.T) {
			env := newEnv(t, envOpts{})
			f := newTestFile("payload.bin", 4096, 2048, 72)
			up := newUpstream(t, serveNZB(buildNZBMeta(t, nil, f), http.Header{}))
			res := env.postURL(t, map[string]any{"url": up.srv.URL + tt.path})
			items := addItems(t, res)
			if len(items) != 1 {
				t.Fatalf("got %d items, want 1", len(items))
			}
			id := wantAdded(t, "items[0]", items[0])
			if got := str(t, "job", env.queueJob(t, id), "name"); got != pathKeyName {
				t.Errorf("job name = %q, want %q", got, pathKeyName)
			}
			if got := env.storedJob(t, id).Dir; strings.Contains(got, pathSecret) {
				t.Errorf("job directory %q contains the key", got)
			}
			wantNoPathSecret(t, env, res.Body)
		})
	}
}

func TestURLWithKeyInPathSabnzbd(t *testing.T) {
	for _, tt := range pathKeyCases {
		t.Run(tt.name+", failure", func(t *testing.T) {
			env := newEnv(t, envOpts{})
			up := newUpstream(t, func(w http.ResponseWriter, _ *http.Request) {
				http.Error(w, "gone", http.StatusNotFound)
			})
			res := env.sabPostURL(t, env.sabKey(t), "name", up.srv.URL+tt.path)
			wantSabError(t, res, "The URL answered with HTTP 404 Not Found.")
			wantNoPathSecret(t, env, res.Body)
		})
		t.Run(tt.name+", added", func(t *testing.T) {
			env := newEnv(t, envOpts{})
			f := newTestFile("payload.bin", 4096, 2048, 73)
			up := newUpstream(t, serveNZB(buildNZBMeta(t, nil, f), http.Header{}))
			res := env.sabPostURL(t, env.sabKey(t), "name", up.srv.URL+tt.path)
			id := wantSabAdded(t, res)
			if got := str(t, "job", env.queueJob(t, id), "name"); got != pathKeyName {
				t.Errorf("job name = %q, want %q", got, pathKeyName)
			}
			wantNoPathSecret(t, env, res.Body)
		})
	}
}

func TestURLName(t *testing.T) {
	tests := []struct {
		raw  string
		want string
	}{
		{raw: "https://idx.test/getnzb/abc.nzb&i=1&r=KEY", want: "abc"},
		{raw: "https://idx.test/getnzb/abc.nzb;r=KEY", want: "abc"},
		{raw: "https://idx.test/getnzb/abc;x&y", want: "abc"},
		{raw: "https://idx.test/getnzb/abc.nzb?r=KEY", want: "abc"},
		{raw: "https://idx.test/&r=KEY", want: "idx.test"},
		{raw: "https://idx.test/", want: "idx.test"},
		{raw: "https://idx.test", want: "idx.test"},
	}
	for _, tt := range tests {
		u := mustParseURL(t, tt.raw)
		if got := urlName(u); got != tt.want {
			t.Errorf("urlName(%q) = %q, want %q", tt.raw, got, tt.want)
		}
	}
}

func TestLogURL(t *testing.T) {
	u := mustParseURL(t, "https://user:pw@idx.test:8443/getnzb/abc.nzb&r=KEY?apikey=KEY")
	if got, want := logURL(u), "https://idx.test:8443"; got != want {
		t.Errorf("logURL = %q, want %q", got, want)
	}
}

func mustParseURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse %q: %v", raw, err)
	}
	return u
}
