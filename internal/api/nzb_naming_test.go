package api

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
)

// docs/api.md "Queue": "A job added by URL is named from the NZB's <meta
// type="name">, else the Content-Disposition file name, else the last path
// segment without the query string." engine.AddRequest: the name is, in this
// order, <meta type="name">, the file name the caller knows, <meta
// type="title">, the first file name. Indexer links carry apikey= in the query,
// so "the query never ends up in a job name, an error item or a log line".

const leakyQuery = "?t=get&id=7&apikey=" + secretQuery

func TestURLJobNaming(t *testing.T) {
	tests := []struct {
		name string
		// meta are the <meta> values of the NZB.
		meta [][2]string
		// disposition is the Content-Disposition header ("" for none).
		disposition string
		path        string
		wantName    string
	}{
		{
			name: "meta name beats the content disposition file name",
			meta: [][2]string{{"name", "Meta.Name"}}, disposition: `attachment; filename="Header.Name.nzb"`,
			path: "/api", wantName: "Meta.Name",
		},
		{
			name: "meta name beats the path segment",
			meta: [][2]string{{"name", "Meta.Name"}},
			path: "/getnzb/abc123", wantName: "Meta.Name",
		},
		{
			name: "meta name beats title and file name",
			meta: [][2]string{{"title", "Some Title"}, {"name", "Meta.Name"}}, disposition: `attachment; filename="Header.Name.nzb"`,
			path: "/api", wantName: "Meta.Name",
		},
		{
			name:        "content disposition without a meta name",
			disposition: `attachment; filename="Header.Name.nzb"`,
			path:        "/api", wantName: "Header.Name",
		},
		{
			name: "content disposition beats the title",
			meta: [][2]string{{"title", "Some Title"}}, disposition: `attachment; filename="Header.Name.nzb"`,
			path: "/api", wantName: "Header.Name",
		},
		{
			name: "content disposition nzb.gz",
			meta: nil, disposition: `attachment; filename="Header.Name.nzb.gz"`,
			path: "/api", wantName: "Header.Name",
		},
		{
			name: "path segment without query and extension",
			path: "/dl/Last.Segment.nzb" + leakyQuery, wantName: "Last.Segment",
		},
		{
			name: "path segment without extension",
			path: "/getnzb/abc123" + leakyQuery, wantName: "abc123",
		},
		{
			// The file name the caller knows beats the NZB's title.
			name: "path segment beats the title",
			meta: [][2]string{{"title", "Some Title"}},
			path: "/getnzb/abc123" + leakyQuery, wantName: "abc123",
		},
		{
			name:        "content disposition with a leaky query on the link",
			disposition: `attachment; filename="Header.Name.nzb"`,
			path:        "/api" + leakyQuery, wantName: "Header.Name",
		},
		{
			name: "newznab link: the last segment is api",
			path: "/api" + leakyQuery, wantName: "api",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newEnv(t, envOpts{})
			f := newTestFile("payload.bin", 4096, 2048, 71)
			data := buildNZBMeta(t, tt.meta, f)
			header := http.Header{}
			if tt.disposition != "" {
				header.Set("Content-Disposition", tt.disposition)
			}
			up := newUpstream(t, serveNZB(data, header))

			res := env.postURL(t, map[string]any{"url": up.srv.URL + tt.path})
			items := addItems(t, res)
			if len(items) != 1 {
				t.Fatalf("got %d items, want 1", len(items))
			}
			id := wantAdded(t, "items[0]", items[0])
			job := env.queueJob(t, id)
			if got := str(t, "job", job, "name"); got != tt.wantName {
				t.Errorf("job name = %q, want %q", got, tt.wantName)
			}
			if got := items[0]["name"]; got != tt.wantName {
				t.Errorf("item name = %v, want %q", got, tt.wantName)
			}
			for _, leak := range []string{secretQuery, "apikey", "?"} {
				if strings.Contains(string(res.Body), leak) {
					t.Errorf("response contains %q: %s", leak, res.Body)
				}
			}
			if got := env.storedJob(t, id).Dir; strings.Contains(got, secretQuery) {
				t.Errorf("job directory %q contains the query", got)
			}
		})
	}
}

// docs/api.md "Queue": the query never ends up in an error item.
func TestURLErrorItemsNeverCarryTheQuery(t *testing.T) {
	tests := []struct {
		name    string
		handler http.HandlerFunc
	}{
		{name: "http 404", handler: func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "gone", http.StatusNotFound) }},
		{name: "http 500", handler: func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "boom", http.StatusInternalServerError) }},
		{name: "web page", handler: func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<html><body>log in</body></html>"))
		}},
		{name: "not an nzb", handler: func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("garbage")) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newEnv(t, envOpts{})
			up := newUpstream(t, tt.handler)
			res := env.postURL(t, map[string]any{"url": up.srv.URL + "/getnzb/abc123" + leakyQuery})
			items := addItems(t, res)
			wantItemError(t, "items[0]", items[0])
			for _, leak := range []string{secretQuery, "apikey"} {
				if strings.Contains(string(res.Body), leak) {
					t.Errorf("response contains %q: %s", leak, res.Body)
				}
			}
			env.wantQueueEmpty(t)
		})
	}

	t.Run("unreachable host", func(t *testing.T) {
		env := newEnv(t, envOpts{})
		url := "http://127.0.0.1:" + strconv.Itoa(closedPort(t)) + "/getnzb/abc123" + leakyQuery
		res := env.postURL(t, map[string]any{"url": url})
		items := addItems(t, res)
		wantItemError(t, "items[0]", items[0])
		for _, leak := range []string{secretQuery, "apikey"} {
			if strings.Contains(string(res.Body), leak) {
				t.Errorf("response contains %q: %s", leak, res.Body)
			}
		}
	})
}

// docs/api.md "Queue" and engine.AddRequest: an upload's file name is the
// name the caller knows. <meta type="name"> beats it, and it beats <meta
// type="title">.
func TestUploadJobNameSources(t *testing.T) {
	tests := []struct {
		name     string
		meta     [][2]string
		fileName string
		gzip     bool
		wantName string
	}{
		{name: "meta name beats the file name", meta: [][2]string{{"name", "Meta.Name"}}, fileName: "Upload.File.nzb", wantName: "Meta.Name"},
		{name: "meta name beats file name and title", meta: [][2]string{{"title", "Some Title"}, {"name", "Meta.Name"}}, fileName: "Upload.File.nzb", wantName: "Meta.Name"},
		{name: "meta name in a gzip upload", meta: [][2]string{{"name", "Meta.Name"}}, fileName: "Upload.File.nzb.gz", gzip: true, wantName: "Meta.Name"},
		{name: "file name without meta name", fileName: "Upload.File.nzb", wantName: "Upload.File"},
		{name: "file name beats the title", meta: [][2]string{{"title", "Some Title"}}, fileName: "Upload.File.nzb", wantName: "Upload.File"},
		{name: "gzip file name beats the title", meta: [][2]string{{"title", "Some Title"}}, fileName: "Upload.File.nzb.gz", gzip: true, wantName: "Upload.File"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newEnv(t, envOpts{})
			data := buildNZBMeta(t, tt.meta, newTestFile("payload.bin", 4096, 2048, 72))
			if tt.gzip {
				data = gzipped(t, data)
			}
			items := addItems(t, env.postUpload(t, nil, []upload{{Name: tt.fileName, Data: data}}))
			if len(items) != 1 {
				t.Fatalf("got %d items, want 1", len(items))
			}
			id := wantAdded(t, "items[0]", items[0])
			if got := str(t, "job", env.queueJob(t, id), "name"); got != tt.wantName {
				t.Errorf("job name = %q, want %q", got, tt.wantName)
			}
			if got := items[0]["name"]; got != tt.wantName {
				t.Errorf("item name = %v, want %q", got, tt.wantName)
			}
		})
	}
}
