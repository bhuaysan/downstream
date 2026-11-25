package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const redirectSecret = "REDIR-k-31f0b7"

// refererLog records the Referer header of each request.
type refererLog struct {
	mu   sync.Mutex
	seen []string
}

func (l *refererLog) add(r *http.Request) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.seen = append(l.seen, r.Header.Get("Referer"))
}

func (l *refererLog) all() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.seen...)
}

// nzb.go fetch: the redirect target must not get a Referer, which would
// carry the previous URL with the indexer key; the job is still added. The
// handler works on a copy of Deps.HTTPClient and leaves the shared client
// unchanged.
func TestURLRedirectSendsNoReferer(t *testing.T) {
	tests := []struct {
		name string
		// otherHost redirects to a second server instead of another path.
		otherHost bool
		// hops is the number of redirects before the NZB.
		hops int
	}{
		{name: "same host", hops: 1},
		{name: "other host", otherHost: true, hops: 1},
		{name: "two hops", otherHost: true, hops: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := &http.Client{Timeout: 30 * time.Second}
			env := newEnv(t, envOpts{httpClient: client})
			data, _ := smallNZB(t, "redirect", 81)

			targets := &refererLog{}
			serve := serveNZB(data, nil)
			target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				targets.add(r)
				serve(w, r)
			}))
			t.Cleanup(target.Close)

			// Redirect targets: relative paths stay on the origin.
			fileURL := "/file/Redirected.Release.nzb"
			if tt.otherHost {
				fileURL = target.URL + fileURL
			}
			origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.URL.Path == "/get" && tt.hops == 1:
					http.Redirect(w, r, fileURL, http.StatusFound)
				case r.URL.Path == "/get":
					http.Redirect(w, r, "/hop/1?token=public", http.StatusFound)
				case r.URL.Path == "/hop/1":
					http.Redirect(w, r, fileURL, http.StatusFound)
				case strings.HasPrefix(r.URL.Path, "/file/"):
					targets.add(r)
					serve(w, r)
				default:
					http.NotFound(w, r)
				}
			}))
			t.Cleanup(origin.Close)

			items := addItems(t, env.postURL(t, map[string]any{"url": origin.URL + "/get?apikey=" + redirectSecret}))
			if len(items) != 1 {
				t.Fatalf("got %d items, want 1", len(items))
			}
			id := wantAdded(t, "items[0]", items[0])
			env.queueJob(t, id)

			seen := targets.all()
			if len(seen) != 1 {
				t.Fatalf("the NZB was requested %d times, want 1", len(seen))
			}
			if seen[0] != "" {
				t.Errorf("the redirect target got Referer %q, want none", seen[0])
			}
			if strings.Contains(seen[0], redirectSecret) {
				t.Errorf("the indexer key reached the redirect target in the Referer %q", seen[0])
			}
			if client.CheckRedirect != nil {
				t.Error("Deps.HTTPClient.CheckRedirect was changed; fetch must use a copy")
			}
			if logs := env.logs.String(); strings.Contains(logs, redirectSecret) {
				t.Errorf("the log contains the key from the query:\n%s", logs)
			}
		})
	}
}

// nzb.go fetch: stops after 10 redirects, as internal/indexer does; a
// redirect loop ends in an item error, not a hang.
func TestURLRedirectLoopEnds(t *testing.T) {
	for _, client := range []struct {
		name string
		c    *http.Client
	}{
		{name: "default client"},
		{name: "client with timeout", c: &http.Client{Timeout: 30 * time.Second}},
	} {
		t.Run(client.name, func(t *testing.T) {
			env := newEnv(t, envOpts{httpClient: client.c})
			var hits atomic.Int32
			loop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				http.Redirect(w, r, "/loop?apikey="+redirectSecret, http.StatusFound)
			}))
			t.Cleanup(loop.Close)

			// Served in a goroutine, so a handler that follows the loop
			// forever fails the test instead of hanging it.
			done := make(chan response, 1)
			go func() {
				req := httptest.NewRequest(http.MethodPost, "/api/nzb",
					strings.NewReader(`{"url":"`+loop.URL+`/loop?apikey=`+redirectSecret+`"}`))
				req.Header.Set("X-Api-Key", testKey)
				req.Header.Set("Content-Type", "application/json")
				rec := httptest.NewRecorder()
				env.router.ServeHTTP(rec, req)
				done <- response{Status: rec.Code, Header: rec.Header(), Body: rec.Body.Bytes()}
			}()
			var res response
			select {
			case res = <-done:
			case <-time.After(20 * time.Second):
				t.Fatalf("POST /api/nzb still running after 20s and %d redirects", hits.Load())
			}

			items := addItems(t, res)
			if len(items) != 1 {
				t.Fatalf("got %d items, want 1", len(items))
			}
			msg := wantItemError(t, "items[0]", items[0])
			if strings.Contains(msg, redirectSecret) {
				t.Errorf("item error %q contains the key", msg)
			}
			// The first request plus at most 10 redirects.
			if n := hits.Load(); n > 11 {
				t.Errorf("the loop was followed %d times, want at most 11 requests", n)
			}
			env.wantQueueEmpty(t)
		})
	}
}
