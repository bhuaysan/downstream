package api

// Tests for mode=addfile and mode=addurl (docs/specs/sabnzbd.md "mode=addfile
// and mode=addurl"). The jobs are checked through the REST queue, so the id
// in nzo_ids must be the job id the rest of Downstream uses.

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const sabMsgTooLarge = "The upload is too large."

// wantSabQueued checks the REST queue entry and the SABnzbd queue slot of a
// job that an add call created.
func (e *testEnv) wantSabQueued(t *testing.T, id, wantName, wantCategory, wantSabCat, wantState, wantSource string) {
	t.Helper()
	job := e.queueJob(t, id)
	if got := str(t, "job", job, "name"); got != wantName {
		t.Errorf("job name = %q, want %q", got, wantName)
	}
	if got := str(t, "job", job, "category"); got != wantCategory {
		t.Errorf("job category = %q, want %q", got, wantCategory)
	}
	if got := str(t, "job", job, "state"); got != wantState {
		t.Errorf("job state = %q, want %q", got, wantState)
	}
	if got := str(t, "job", job, "source"); got != wantSource {
		t.Errorf("job source = %q, want %q", got, wantSource)
	}
	slots, _ := e.sabQueueSlots(t)
	slot := slotByID(t, slots, id)
	if got := slot["filename"]; got != wantName {
		t.Errorf("queue slot filename = %v, want %q", got, wantName)
	}
	if got := slot["cat"]; got != wantSabCat {
		t.Errorf("queue slot cat = %v, want %q", got, wantSabCat)
	}
}

// sabnzbd.md "mode=addfile": the file field is "name" (Sonarr) or "nzbfile";
// without nzbname the job is named after the file, without .nzb / .nzb.gz,
// and that wins over <meta type="name"> (Sonarr parses the release title
// from it); the answer is {"status": true, "nzo_ids": [<job id>]}.
func TestSabnzbdAddFile(t *testing.T) {
	file := newTestFile("payload.bin", 4096, 2048, 31)
	plain := buildNZB(t, "", file)
	withMeta := buildNZBMeta(t, [][2]string{{"name", "Meta.Name"}, {"title", "Meta Title"}}, file)

	tests := []struct {
		name     string
		field    string
		filename string
		data     []byte
		kv       []string
		wantName string
	}{
		{name: "field name", field: "name", filename: "Show.S01E01.1080p.WEB-DL-GRP.nzb", data: plain, wantName: "Show.S01E01.1080p.WEB-DL-GRP"},
		{name: "field nzbfile", field: "nzbfile", filename: "Show.S01E02.nzb", data: plain, wantName: "Show.S01E02"},
		{name: "the file name beats the NZB meta name", field: "name", filename: "Release.Title.nzb", data: withMeta, wantName: "Release.Title"},
		{name: "nzb.gz", field: "name", filename: "Zipped.Release.nzb.gz", data: gzipped(t, plain), wantName: "Zipped.Release"},
		{name: "upper case extension", field: "name", filename: "Loud.Release.NZB", data: plain, wantName: "Loud.Release"},
		{name: "spaces and brackets are kept", field: "name", filename: "My Movie (2024) [1080p].nzb", data: plain, wantName: "My Movie (2024) [1080p]"},
		{name: "nzbname is the job name", field: "name", filename: "ignored.nzb", data: withMeta, kv: []string{"nzbname", "Custom.Job.Name"}, wantName: "Custom.Job.Name"},
		{name: "pp and script are ignored", field: "name", filename: "Ignored.Params.nzb", data: plain, kv: []string{"pp", "3", "script", "whatever.py"}, wantName: "Ignored.Params"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newEnv(t, envOpts{})
			id := wantSabAdded(t, env.sabPostFile(t, env.sabKey(t), tt.field, tt.filename, tt.data, tt.kv...))
			env.wantSabQueued(t, id, tt.wantName, "Default", "*", "queued", "upload")
		})
	}
}

// The id of the add answer is the id of GET /api/queue and of every later
// answer (Sonarr uses the first id for every match).
func TestSabnzbdAddFileIDIsTheJobID(t *testing.T) {
	env := newEnv(t, envOpts{})
	var ids []string
	for i := range 3 {
		data, _ := smallNZB(t, fmt.Sprintf("seq%d", i), uint64(40+i))
		ids = append(ids, wantSabAdded(t, env.sabPostFile(t, env.sabKey(t), "name", fmt.Sprintf("Seq.%d.nzb", i), data)))
	}
	if got := env.queueIDs(t); strings.Join(got, ",") != strings.Join(ids, ",") {
		t.Errorf("GET /api/queue ids = %v, want %v", got, ids)
	}
	slots, _ := env.sabQueueSlots(t)
	if got := slotIDs(slots); strings.Join(got, ",") != strings.Join(ids, ",") {
		t.Errorf("queue slot ids = %v, want %v", got, ids)
	}
}

// sabnzbd.md "mode=addfile", cat: compared case-insensitively; "", "*",
// "default" and "none" mean the Default category.
func TestSabnzbdAddFileCategory(t *testing.T) {
	tests := []struct {
		cat          string
		omit         bool
		wantCategory string
		wantSabCat   string
	}{
		{cat: "TV", wantCategory: "TV", wantSabCat: "tv"},
		{cat: "tv", wantCategory: "TV", wantSabCat: "tv"},
		{cat: "tV", wantCategory: "TV", wantSabCat: "tv"},
		{cat: "Movies", wantCategory: "Movies", wantSabCat: "movies"},
		{cat: "movies", wantCategory: "Movies", wantSabCat: "movies"},
		{omit: true, wantCategory: "Default", wantSabCat: "*"},
		{cat: "", wantCategory: "Default", wantSabCat: "*"},
		{cat: "*", wantCategory: "Default", wantSabCat: "*"},
		{cat: "default", wantCategory: "Default", wantSabCat: "*"},
		{cat: "Default", wantCategory: "Default", wantSabCat: "*"},
		{cat: "DEFAULT", wantCategory: "Default", wantSabCat: "*"},
		{cat: "none", wantCategory: "Default", wantSabCat: "*"},
		{cat: "None", wantCategory: "Default", wantSabCat: "*"},
	}
	for _, tt := range tests {
		name := "cat=" + tt.cat
		if tt.omit {
			name = "no cat"
		}
		t.Run(name, func(t *testing.T) {
			env := newEnv(t, envOpts{})
			data, _ := smallNZB(t, "cat", 50)
			var kv []string
			if !tt.omit {
				kv = []string{"cat", tt.cat}
			}
			id := wantSabAdded(t, env.sabPostFile(t, env.sabKey(t), "name", "Cat.Test.nzb", data, kv...))
			env.wantSabQueued(t, id, "Cat.Test", tt.wantCategory, tt.wantSabCat, "queued", "upload")
		})
	}
}

// sabnzbd.md "mode=addfile", cat Deviation: a job with an unknown category is
// refused with a plain error and nothing is queued. The text is in
// docs/api.md "SABnzbd API".
func TestSabnzbdAddFileUnknownCategory(t *testing.T) {
	// The category is the name as sent (it is lower case here; whether a
	// capitalised name is repeated as sent is not fixed by the spec).
	tests := []struct{ cat, want string }{
		{"anime", "Unknown category anime. Create it in Downstream under Settings, Categories."},
		{"tv shows", "Unknown category tv shows. Create it in Downstream under Settings, Categories."},
	}
	for _, tt := range tests {
		t.Run(tt.cat, func(t *testing.T) {
			env := newEnv(t, envOpts{})
			data, _ := smallNZB(t, "unknowncat", 51)
			wantSabError(t, env.sabPostFile(t, env.sabKey(t), "name", "Unknown.Cat.nzb", data, "cat", tt.cat), tt.want)
			env.wantQueueEmpty(t)
		})
	}
}

// sabnzbd.md "mode=addfile", priority: -2 (Paused) adds the job paused;
// -100, -1, 0, 1 and 2 are accepted and ignored; anything that is not an
// integer is {"status": false, "error": "..."}.
func TestSabnzbdAddFilePriority(t *testing.T) {
	tests := []struct {
		name      string
		priority  string
		omit      bool
		wantState string // "" = refused
	}{
		{name: "-2 Paused", priority: "-2", wantState: "paused"},
		{name: "-100 category default", priority: "-100", wantState: "queued"},
		{name: "-1 Low", priority: "-1", wantState: "queued"},
		{name: "0 Normal", priority: "0", wantState: "queued"},
		{name: "1 High", priority: "1", wantState: "queued"},
		{name: "2 Force", priority: "2", wantState: "queued"},
		{name: "no priority", omit: true, wantState: "queued"},
		{name: "text", priority: "high"},
		{name: "decimal", priority: "1.5"},
		{name: "number with text", priority: "2x"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newEnv(t, envOpts{})
			data, _ := smallNZB(t, "prio", 52)
			var kv []string
			if !tt.omit {
				kv = []string{"priority", tt.priority}
			}
			res := env.sabPostFile(t, env.sabKey(t), "name", "Priority.Test.nzb", data, kv...)
			if tt.wantState == "" {
				wantSabFailed(t, res)
				env.wantQueueEmpty(t)
				return
			}
			id := wantSabAdded(t, res)
			env.wantSabQueued(t, id, "Priority.Test", "Default", "*", tt.wantState, "upload")
			slots, _ := env.sabQueueSlots(t)
			wantStatus := map[string]string{"paused": "Paused", "queued": "Queued"}[tt.wantState]
			if got := slotByID(t, slots, id)["status"]; got != wantStatus {
				t.Errorf("queue slot status = %v, want %q", got, wantStatus)
			}
		})
	}
}

// sabnzbd.md "mode=addfile": a file that is not a valid NZB, a missing file
// and a body over 100 MiB are {"status": false} with the texts of
// AddNzbResult.items[].error, always HTTP 200 (docs/api.md "SABnzbd API").
func TestSabnzbdAddFileFailures(t *testing.T) {
	env := newEnv(t, envOpts{})
	key := env.sabKey(t)

	t.Run("not an NZB", func(t *testing.T) {
		wantSabError(t, env.sabPostFile(t, key, "name", "garbage.nzb", []byte("this is not an nzb"), "cat", "tv"), errNotNZB)
	})
	t.Run("empty file", func(t *testing.T) {
		wantSabError(t, env.sabPostFile(t, key, "name", "empty.nzb", nil), errNotNZB)
	})
	t.Run("XML that is not an NZB", func(t *testing.T) {
		wantSabError(t, env.sabPostFile(t, key, "name", "xml.nzb", []byte(`<?xml version="1.0"?><html></html>`)), errNotNZB)
	})
	t.Run("garbage with a gz name", func(t *testing.T) {
		wantSabError(t, env.sabPostFile(t, key, "name", "garbage.nzb.gz", []byte("not gzip")), errNotNZB)
	})
	t.Run("no file part", func(t *testing.T) {
		ct, body := sabMultipart(t, "", "", nil, [][2]string{{"note", "no file here"}})
		req := httptest.NewRequest(http.MethodPost, "/api?"+sabQuery(key, "addfile", "cat", "tv"), bytes.NewReader(body))
		req.Header.Set("Content-Type", ct)
		wantSabFailed(t, env.serve(t, req))
	})
	t.Run("POST without a body", func(t *testing.T) {
		wantSabFailed(t, env.serve(t, httptest.NewRequest(http.MethodPost, "/api?"+sabQuery(key, "addfile"), nil)))
	})
	t.Run("not multipart", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api?"+sabQuery(key, "addfile"), strings.NewReader("name=abc"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		wantSabFailed(t, env.serve(t, req))
	})
	t.Run("broken multipart", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api?"+sabQuery(key, "addfile"), strings.NewReader("--nope\r\ngarbage"))
		req.Header.Set("Content-Type", "multipart/form-data; boundary=BOUNDARY")
		wantSabFailed(t, env.serve(t, req))
	})
	t.Run("GET without a file", func(t *testing.T) {
		wantSabFailed(t, env.sabGet(t, key, "addfile"))
	})
	t.Run("over 100 MiB", func(t *testing.T) {
		const boundary = "BOUNDARY"
		head := "--" + boundary + "\r\nContent-Disposition: form-data; name=\"name\"; filename=\"big.nzb\"\r\n" +
			"Content-Type: application/octet-stream\r\n\r\n"
		tail := "\r\n--" + boundary + "--\r\n"
		size := int64(100<<20) + 1<<20
		body := io.MultiReader(strings.NewReader(head), io.LimitReader(zeroReader{}, size), strings.NewReader(tail))
		req := httptest.NewRequest(http.MethodPost, "/api?"+sabQuery(key, "addfile"), body)
		req.Header.Set("Content-Type", "multipart/form-data; boundary="+boundary)
		req.ContentLength = int64(len(head)) + size + int64(len(tail))
		wantSabError(t, env.serve(t, req), sabMsgTooLarge)
	})
	env.wantQueueEmpty(t)
}

// ---------------------------------------------------------------------------
// addurl.

// sabnzbd.md "mode=addurl": name is the NZB URL; it is fetched like POST
// /api/nzb with a URL, with the same naming rules (docs/api.md "Queue": the
// NZB's <meta type="name">, else the Content-Disposition file name, else the
// last path segment without the query) and the rule that the URL's query
// never reaches a name or a log line. nzbname, when given, is the job name.
func TestSabnzbdAddURL(t *testing.T) {
	tests := []struct {
		name        string
		meta        [][2]string
		disposition string
		path        string
		kv          []string
		wantName    string
	}{
		{name: "meta name", meta: [][2]string{{"name", "Meta.Name"}}, path: "/getnzb/abc123", wantName: "Meta.Name"},
		{name: "content disposition", disposition: `attachment; filename="Header.Name.nzb"`, path: "/getnzb/abc123", wantName: "Header.Name"},
		{name: "path segment", path: "/dl/Last.Segment.nzb", wantName: "Last.Segment"},
		{name: "path segment without extension", path: "/getnzb/abc123", wantName: "abc123"},
		{
			name: "nzbname beats everything", meta: [][2]string{{"name", "Meta.Name"}}, disposition: `attachment; filename="Header.Name.nzb"`,
			path: "/getnzb/abc123", kv: []string{"nzbname", "Custom.Job.Name"}, wantName: "Custom.Job.Name",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newEnv(t, envOpts{})
			f := newTestFile("payload.bin", 4096, 2048, 61)
			header := http.Header{}
			if tt.disposition != "" {
				header.Set("Content-Disposition", tt.disposition)
			}
			up := newUpstream(t, serveNZB(buildNZBMeta(t, tt.meta, f), header))

			// Prowlarr's call: POST, everything in the query, empty body.
			kv := append([]string{"name", up.srv.URL + tt.path + leakyQuery, "cat", "TV", "priority", "0"}, tt.kv...)
			res := env.sabPostURL(t, env.sabKey(t), kv...)
			id := wantSabAdded(t, res)
			env.wantSabQueued(t, id, tt.wantName, "TV", "tv", "queued", "url")

			if got := up.requests(); len(got) != 1 {
				t.Errorf("the NZB host saw %d requests, want 1", len(got))
			} else {
				if got[0].Query != strings.TrimPrefix(leakyQuery, "?") {
					t.Errorf("fetched with query %q, want the URL as sent", got[0].Query)
				}
				if got[0].APIKey != "" {
					t.Errorf("the NZB host received an X-Api-Key header %q: Downstream's keys must never leave", got[0].APIKey)
				}
			}
			for _, leak := range []string{secretQuery, "apikey", "?"} {
				if strings.Contains(string(res.Body), leak) {
					t.Errorf("answer contains %q: %s", leak, res.Body)
				}
			}
			if got := env.storedJob(t, id).Dir; strings.Contains(got, secretQuery) {
				t.Errorf("job directory %q contains the query", got)
			}
			time.Sleep(50 * time.Millisecond) // asynchronous job log lines
			if logs := env.logs.String(); strings.Contains(logs, secretQuery) || strings.Contains(logs, "apikey=") {
				t.Errorf("daemon log contains the URL's query:\n%s", logs)
			}
		})
	}
}

// sabnzbd.md "mode=addurl": cat and priority work as for addfile.
func TestSabnzbdAddURLCategoryAndPriority(t *testing.T) {
	env := newEnv(t, envOpts{})
	data, _ := smallNZB(t, "urlcat", 62)
	up := newUpstream(t, serveNZB(data, nil))
	key := env.sabKey(t)

	id := wantSabAdded(t, env.sabPostURL(t, key, "name", up.srv.URL+"/dl/Paused.Release.nzb", "cat", "movies", "priority", "-2"))
	env.wantSabQueued(t, id, "Paused.Release", "Movies", "movies", "paused", "url")

	wantSabError(t, env.sabPostURL(t, key, "name", up.srv.URL+"/dl/Other.nzb", "cat", "anime"),
		"Unknown category anime. Create it in Downstream under Settings, Categories.")
	wantSabFailed(t, env.sabPostURL(t, key, "name", up.srv.URL+"/dl/Other.nzb", "priority", "urgent"))
	if got := env.queueIDs(t); len(got) != 1 || got[0] != id {
		t.Errorf("queue = %v, want only %s", got, id)
	}
}

// sabnzbd.md "mode=addurl": "A file that is not a valid NZB, too large, or a
// URL that fails: status false with the same plain texts as
// AddNzbResult.items[].error in docs/api.md". The URL's query is in none of
// them and in no log line.
func TestSabnzbdAddURLFailures(t *testing.T) {
	data, _ := smallNZB(t, "urlfail", 63)
	tests := []struct {
		name    string
		handler http.HandlerFunc
		// url overrides the NZB host's URL.
		url  func(base string) string
		want string
	}{
		{
			name:    "404",
			handler: func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "gone", http.StatusNotFound) },
			want:    "The URL answered with HTTP 404 Not Found.",
		},
		{
			name:    "500",
			handler: func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "boom", http.StatusInternalServerError) },
			want:    "The URL answered with HTTP 500 Internal Server Error.",
		},
		{
			name: "web page",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/html")
				_, _ = io.WriteString(w, "<html>login</html>")
			},
			want: errWebPage,
		},
		{
			name:    "not an NZB",
			handler: func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "garbage") },
			want:    errNotNZB,
		},
		{
			name:    "unreachable host",
			handler: serveNZB(data, nil),
			url:     func(string) string { return fmt.Sprintf("http://127.0.0.1:%d/getnzb/x", closedPort(t)) },
			want:    "Could not reach the URL.",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newEnv(t, envOpts{})
			up := newUpstream(t, tt.handler)
			target := up.srv.URL + "/getnzb/x"
			if tt.url != nil {
				target = tt.url(up.srv.URL)
			}
			res := env.sabPostURL(t, env.sabKey(t), "name", target+leakyQuery, "cat", "tv")
			wantSabError(t, res, tt.want)
			env.wantQueueEmpty(t)
			time.Sleep(50 * time.Millisecond)
			for _, leak := range []string{secretQuery, "apikey="} {
				if strings.Contains(string(res.Body), leak) {
					t.Errorf("answer contains %q: %s", leak, res.Body)
				}
				if strings.Contains(env.logs.String(), leak) {
					t.Errorf("daemon log contains %q:\n%s", leak, env.logs.String())
				}
			}
		})
	}
}

// Not a usable URL: status false, and nothing is fetched or queued. The
// texts are not fixed by the spec ("The URL could not be used." is the
// closest in docs/api.md).
func TestSabnzbdAddURLInvalid(t *testing.T) {
	tests := []struct {
		name string
		kv   []string
	}{
		{"no name", nil},
		{"empty name", []string{"name", ""}},
		{"not a URL", []string{"name", "just some words"}},
		{"ftp scheme", []string{"name", "ftp://example.invalid/x.nzb"}},
		{"file scheme", []string{"name", "file:///etc/passwd"}},
		{"no host", []string{"name", "http:///x.nzb"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newEnv(t, envOpts{})
			wantSabFailed(t, env.sabPostURL(t, env.sabKey(t), tt.kv...))
			env.wantQueueEmpty(t)
		})
	}
}
