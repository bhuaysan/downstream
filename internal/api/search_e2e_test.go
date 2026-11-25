package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// e2eKey is the fake indexer's API key; it must never leave the daemon.
const e2eKey = "e2e-idx-k-7f3a"

// e2eTitle is the one release the fake indexer knows.
const e2eTitle = "Some.Movie.2024.1080p.WEB-DL.x264-GRP"

// fakeNewznab serves caps, a search with one item and that item's NZB. It
// answers 401 for a wrong key and counts NZB downloads.
func fakeNewznab(t *testing.T, nzbData []byte) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var grabs atomic.Int32
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("apikey") != e2eKey {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch {
		case r.URL.Path == "/getnzb/e2e.nzb":
			grabs.Add(1)
			w.Header().Set("Content-Type", "application/x-nzb")
			_, _ = w.Write(nzbData)
		case r.URL.Path == "/api" && r.URL.Query().Get("t") == "caps":
			w.Header().Set("Content-Type", "application/xml")
			_, _ = fmt.Fprint(w, `<?xml version="1.0" encoding="UTF-8"?>
<caps>
  <searching>
    <search available="yes" supportedParams="q"/>
    <tv-search available="no"/>
    <movie-search available="no"/>
  </searching>
  <categories>
    <category id="2000" name="Movies"><subcat id="2040" name="HD"/></category>
  </categories>
</caps>`)
		case r.URL.Path == "/api" && r.URL.Query().Get("t") == "search":
			w.Header().Set("Content-Type", "application/rss+xml")
			link := srv.URL + "/getnzb/e2e.nzb?apikey=" + e2eKey
			_, _ = fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:newznab="http://www.newznab.com/DTD/2010/feeds/attributes/">
  <channel>
    <newznab:response offset="0" total="1"/>
    <item>
      <title>%s</title>
      <guid isPermaLink="false">e2e1</guid>
      <link>%s</link>
      <pubDate>Mon, 20 Nov 2026 10:00:00 +0000</pubDate>
      <enclosure url="%s" length="%d" type="application/x-nzb"/>
      <newznab:attr name="category" value="2040"/>
      <newznab:attr name="size" value="%d"/>
      <newznab:attr name="grabs" value="3"/>
    </item>
  </channel>
</rss>`, e2eTitle, link, link, len(nzbData), 4<<30)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &grabs
}

// ROADMAP M4 "Done when": a grab from a fake indexer ends up in the queue.
// Everything is real except the indexer: store, engine, search.Service and
// the HTTP API. Flow: add the indexer, search, wait until the snapshot is
// done, grab the result, find the job in GET /api/queue.
func TestGrabFromFakeIndexerEndsUpInQueue(t *testing.T) {
	data, _ := smallNZB(t, "e2e", 91)
	idx, grabs := fakeNewznab(t, data)
	env := newEnv(t, envOpts{realSearch: true})

	// The key comes in the URL, as users paste it; the handler moves it out.
	env.send(t, http.MethodPost, "/api/indexers", map[string]any{
		"name": "Fake Indexer", "url": idx.URL + "/api?apikey=" + e2eKey, "enabled": true,
	}).want(t, http.StatusCreated)

	snap := env.send(t, http.MethodPost, "/api/search", map[string]any{"query": "some movie", "sort": "relevance"}).
		want(t, http.StatusOK).object(t)
	id := str(t, "snapshot", snap, "id")

	deadline := time.Now().Add(waitTimeout)
	for snap["running"] == true {
		if time.Now().After(deadline) {
			t.Fatalf("search still running after %v: %v", waitTimeout, snap)
		}
		time.Sleep(pollEvery)
		snap = env.get(t, "/api/search/"+id).want(t, http.StatusOK).object(t)
	}
	indexers, _ := snap["indexers"].([]any)
	if len(indexers) != 1 {
		t.Fatalf("indexers = %v, want one", snap["indexers"])
	}
	if st := indexers[0].(map[string]any)["state"]; st != "done" {
		t.Fatalf("indexer state = %v, want done: %v", st, indexers[0])
	}
	results, _ := snap["results"].([]any)
	if len(results) != 1 {
		t.Fatalf("results = %v, want one", snap["results"])
	}
	result := results[0].(map[string]any)
	if result["title"] != e2eTitle {
		t.Fatalf("result title = %v, want %s", result["title"], e2eTitle)
	}
	suggested := str(t, "result", result, "suggestedCategory")

	job := env.send(t, http.MethodPost, "/api/search/grab", map[string]any{"resultId": result["id"]}).
		want(t, http.StatusOK).object(t)
	if job["name"] != e2eTitle || job["source"] != "search" || job["category"] != suggested {
		t.Errorf("grabbed job = %v, want name %s, source search, category %s", job, e2eTitle, suggested)
	}
	if n := grabs.Load(); n != 1 {
		t.Errorf("NZB downloads = %d, want 1", n)
	}

	q := env.queueJob(t, str(t, "job", job, "id"))
	if q["name"] != e2eTitle || q["source"] != "search" {
		t.Errorf("queue entry = %v, want the grabbed job", q)
	}

	// The next snapshot marks the result as in the queue (docs/search.md,
	// "Library flags").
	snap = env.get(t, "/api/search/"+id).want(t, http.StatusOK).object(t)
	if r := snap["results"].([]any)[0].(map[string]any); r["inQueue"] != true {
		t.Errorf("inQueue after the grab = %v, want true", r["inQueue"])
	}

	if strings.Contains(env.logs.String(), e2eKey) {
		t.Error("the indexer key appears in the daemon log")
	}
	idxList := env.get(t, "/api/indexers").want(t, http.StatusOK)
	assertNoKey(t, "indexer list", idxList.Body, e2eKey)
}
