package api

import (
	"bytes"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"downstream/internal/nzb"
)

const (
	errNotNZB   = "This is not a valid NZB file."
	errWebPage  = "The link returned a web page, not an NZB. Check that it includes your indexer key."
	secretQuery = "secretvalue"
)

// ---------------------------------------------------------------------------
// Helpers for POST /api/nzb.

type upload struct {
	Name string
	Data []byte
}

// multipartBody builds a multipart/form-data body; the file field is
// "files" as in docs/api.md.
func multipartBody(t *testing.T, fields [][2]string, files []upload, fieldsLast bool) (contentType string, body []byte) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	writeFields := func() {
		for _, f := range fields {
			if err := mw.WriteField(f[0], f[1]); err != nil {
				t.Fatalf("write field %s: %v", f[0], err)
			}
		}
	}
	if !fieldsLast {
		writeFields()
	}
	for _, f := range files {
		part, err := mw.CreateFormFile("files", f.Name)
		if err != nil {
			t.Fatalf("create file part %s: %v", f.Name, err)
		}
		if _, err := part.Write(f.Data); err != nil {
			t.Fatalf("write file part %s: %v", f.Name, err)
		}
	}
	if fieldsLast {
		writeFields()
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close multipart: %v", err)
	}
	return mw.FormDataContentType(), buf.Bytes()
}

// postUpload sends a multipart POST /api/nzb.
func (e *testEnv) postUpload(t *testing.T, fields [][2]string, files []upload) response {
	t.Helper()
	ct, body := multipartBody(t, fields, files, false)
	return e.do(t, http.MethodPost, "/api/nzb", bytes.NewReader(body), map[string]string{"Content-Type": ct})
}

// postURL sends a JSON POST /api/nzb.
func (e *testEnv) postURL(t *testing.T, body any) response {
	t.Helper()
	return e.send(t, http.MethodPost, "/api/nzb", body)
}

// addItems checks a 200 AddNzbResult and returns its items.
func addItems(t *testing.T, res response) []map[string]any {
	t.Helper()
	obj := res.want(t, http.StatusOK).object(t)
	assertKeys(t, "AddNzbResult", obj, "items")
	raw, ok := obj["items"].([]any)
	if !ok {
		t.Fatalf("items = %#v, want an array", obj["items"])
	}
	items := make([]map[string]any, len(raw))
	for i, r := range raw {
		it, ok := r.(map[string]any)
		if !ok {
			t.Fatalf("items[%d] = %#v, want an object", i, r)
		}
		// dto.go addNZBItemDTO: either jobId or error is set, the other is null.
		assertKeys(t, fmt.Sprintf("items[%d]", i), it, "name", "jobId", "error")
		str(t, fmt.Sprintf("items[%d]", i), it, "name")
		if isNull(it, "jobId") == isNull(it, "error") {
			t.Errorf("items[%d] = %v, want exactly one of jobId and error set", i, it)
		}
		items[i] = it
	}
	return items
}

// wantAdded checks that the item has a job id and returns it.
func wantAdded(t *testing.T, what string, it map[string]any) string {
	t.Helper()
	assertNull(t, what, it, "error")
	id := str(t, what, it, "jobId")
	if id == "" {
		t.Fatalf("%s has an empty jobId", what)
	}
	return id
}

// wantItemError checks that the item has an error and no job and returns the
// message.
func wantItemError(t *testing.T, what string, it map[string]any) string {
	t.Helper()
	assertNull(t, what, it, "jobId")
	msg := str(t, what, it, "error")
	if msg == "" {
		t.Fatalf("%s has an empty error", what)
	}
	return msg
}

// wantQueueEmpty fails when anything was queued.
func (e *testEnv) wantQueueEmpty(t *testing.T) {
	t.Helper()
	if ids := e.queueIDs(t); len(ids) != 0 {
		t.Errorf("queue = %v, want empty (nothing may be queued)", ids)
	}
}

// ---------------------------------------------------------------------------
// Uploads.

// handlers.go addNZB: one bad file does not stop the others; items are in
// upload order; names are the file names without .nzb / .nzb.gz; source is
// "upload".
func TestUploadTwoValidOneGarbage(t *testing.T) {
	env := newEnv(t, envOpts{})
	first := newTestFile("first.bin", 5000, 2500, 1)
	second := newTestFile("second.bin", 7000, 3500, 2)

	res := env.postUpload(t, nil, []upload{
		// The NZB title must not win over the file name.
		{Name: "First.Release.nzb", Data: buildNZB(t, "Some Other Title", first)},
		{Name: "broken.nzb", Data: []byte("this is not an nzb")},
		{Name: "Second.Release.nzb.gz", Data: gzipped(t, buildNZB(t, "", second))},
	})
	items := addItems(t, res)
	if len(items) != 3 {
		t.Fatalf("got %d items, want 3: %v", len(items), items)
	}

	id0 := wantAdded(t, "items[0]", items[0])
	if got := items[0]["name"]; got != "First.Release" {
		t.Errorf("items[0].name = %v, want First.Release", got)
	}
	// docs/api.md: "This is not a valid NZB file.". The item name of a rejected file is
	// not specified; it must at least say which file it is.
	if msg := wantItemError(t, "items[1]", items[1]); msg != errNotNZB {
		t.Errorf("items[1].error = %q, want %q", msg, errNotNZB)
	}
	if got := str(t, "items[1]", items[1], "name"); !strings.Contains(got, "broken") {
		t.Errorf("items[1].name = %q, want it to identify broken.nzb", got)
	}
	id2 := wantAdded(t, "items[2]", items[2])
	if got := items[2]["name"]; got != "Second.Release" {
		t.Errorf("items[2].name = %v, want Second.Release (.nzb.gz removed)", got)
	}

	jobs, _ := env.queue(t)
	if len(jobs) != 2 {
		t.Fatalf("queue has %d jobs, want 2", len(jobs))
	}
	for i, want := range []struct {
		id, name string
		file     testFile
	}{{id0, "First.Release", first}, {id2, "Second.Release", second}} {
		what := fmt.Sprintf("queue.jobs[%d]", i)
		checkJobShape(t, what, jobs[i])
		if jobs[i]["id"] != want.id || jobs[i]["name"] != want.name {
			t.Errorf("%s = %v / %v, want %s / %s", what, jobs[i]["id"], jobs[i]["name"], want.id, want.name)
		}
		if got := str(t, what, jobs[i], "source"); got != "upload" {
			t.Errorf("%s.source = %q, want upload", what, got)
		}
		if got := int64(num(t, what, jobs[i], "sizeBytes")); got != want.file.nzbBytes() {
			t.Errorf("%s.sizeBytes = %d, want %d", what, got, want.file.nzbBytes())
		}
		if got := str(t, what, jobs[i], "category"); got != "Default" {
			t.Errorf("%s.category = %q, want Default", what, got)
		}
		if got := str(t, what, jobs[i], "state"); got != "queued" {
			t.Errorf("%s.state = %q, want queued", what, got)
		}
	}
}

// handlers.go addNZB: job name is the file name without .nzb / .nzb.gz.
func TestUploadJobNames(t *testing.T) {
	tests := []struct {
		name     string
		fileName string
		gzip     bool
		want     string
	}{
		{name: "nzb", fileName: "Show.S01E01.1080p.nzb", want: "Show.S01E01.1080p"},
		{name: "nzb.gz", fileName: "Movie.2024.nzb.gz", gzip: true, want: "Movie.2024"},
		{name: "spaces", fileName: "Name With Spaces.nzb", want: "Name With Spaces"},
		{name: "no extension", fileName: "plainname", want: "plainname"},
		{name: "only the last extension is removed", fileName: "archive.part1.nzb", want: "archive.part1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newEnv(t, envOpts{})
			data, _ := smallNZB(t, "x", 9)
			if tt.gzip {
				data = gzipped(t, data)
			}
			items := addItems(t, env.postUpload(t, nil, []upload{{Name: tt.fileName, Data: data}}))
			if len(items) != 1 {
				t.Fatalf("got %d items, want 1", len(items))
			}
			id := wantAdded(t, "items[0]", items[0])
			if got := items[0]["name"]; got != tt.want {
				t.Errorf("item name = %v, want %q", got, tt.want)
			}
			if got := env.queueJob(t, id)["name"]; got != tt.want {
				t.Errorf("job name = %v, want %q", got, tt.want)
			}
		})
	}
}

// handlers.go addNZB: the category and paused fields apply to every job of
// the request; unset means Default and not paused.
func TestUploadCategoryAndPaused(t *testing.T) {
	tests := []struct {
		name         string
		fields       [][2]string
		fieldsLast   bool
		wantCategory string
		wantState    string
	}{
		{name: "no fields", wantCategory: "Default", wantState: "queued"},
		{name: "category", fields: [][2]string{{"category", "Movies"}}, wantCategory: "Movies", wantState: "queued"},
		{name: "paused", fields: [][2]string{{"paused", "true"}}, wantCategory: "Default", wantState: "paused"},
		{name: "paused false", fields: [][2]string{{"paused", "false"}}, wantCategory: "Default", wantState: "queued"},
		{name: "category and paused", fields: [][2]string{{"category", "TV"}, {"paused", "true"}}, wantCategory: "TV", wantState: "paused"},
		// A browser appends the fields in the order the UI code does; the
		// handler must not depend on fields coming before the files.
		{name: "fields after the files", fields: [][2]string{{"category", "TV"}, {"paused", "true"}}, fieldsLast: true, wantCategory: "TV", wantState: "paused"},
		{name: "empty category is Default", fields: [][2]string{{"category", ""}}, wantCategory: "Default", wantState: "queued"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newEnv(t, envOpts{})
			a, _ := smallNZB(t, "a", 1)
			b, _ := smallNZB(t, "b", 2)
			ct, body := multipartBody(t, tt.fields, []upload{{Name: "a.nzb", Data: a}, {Name: "b.nzb", Data: b}}, tt.fieldsLast)
			res := env.do(t, http.MethodPost, "/api/nzb", bytes.NewReader(body), map[string]string{"Content-Type": ct})
			items := addItems(t, res)
			if len(items) != 2 {
				t.Fatalf("got %d items, want 2", len(items))
			}
			for i, it := range items {
				id := wantAdded(t, fmt.Sprintf("items[%d]", i), it)
				j := env.queueJob(t, id)
				if got := j["category"]; got != tt.wantCategory {
					t.Errorf("job %d category = %v, want %s", i, got, tt.wantCategory)
				}
				if got := j["state"]; got != tt.wantState {
					t.Errorf("job %d state = %v, want %s", i, got, tt.wantState)
				}
			}
		})
	}
}

// handlers.go addNZB: an unknown category is 400 for the whole request and
// nothing is queued, not even the valid files.
func TestUploadUnknownCategory(t *testing.T) {
	env := newEnv(t, envOpts{})
	a, _ := smallNZB(t, "a", 1)
	b, _ := smallNZB(t, "b", 2)
	res := env.postUpload(t, [][2]string{{"category", "No Such Category"}},
		[]upload{{Name: "a.nzb", Data: a}, {Name: "b.nzb", Data: b}})
	msg := res.wantError(t, http.StatusBadRequest)
	if !strings.Contains(msg, "No Such Category") {
		t.Errorf("message %q does not name the unknown category", msg)
	}
	env.wantQueueEmpty(t)
}

// handlers.go addNZB: a request without any file is 400.
func TestUploadWithoutFiles(t *testing.T) {
	env := newEnv(t, envOpts{})

	t.Run("multipart with fields only", func(t *testing.T) {
		env.postUpload(t, [][2]string{{"category", "Movies"}}, nil).wantError(t, http.StatusBadRequest)
	})
	t.Run("empty multipart", func(t *testing.T) {
		env.postUpload(t, nil, nil).wantError(t, http.StatusBadRequest)
	})
	// Decision: neither multipart nor JSON is 400 or 415.
	t.Run("unsupported content type", func(t *testing.T) {
		res := env.do(t, http.MethodPost, "/api/nzb", strings.NewReader("<nzb/>"), map[string]string{"Content-Type": "text/plain"})
		if res.Status != http.StatusBadRequest && res.Status != http.StatusUnsupportedMediaType {
			t.Errorf("status = %d, want 400 or 415 (body %s)", res.Status, res.Body)
		}
		res.requireJSON(t)
	})
	t.Run("no content type", func(t *testing.T) {
		res := env.do(t, http.MethodPost, "/api/nzb", strings.NewReader("<nzb/>"), nil)
		if res.Status != http.StatusBadRequest && res.Status != http.StatusUnsupportedMediaType {
			t.Errorf("status = %d, want 400 or 415 (body %s)", res.Status, res.Body)
		}
	})
	t.Run("broken multipart body", func(t *testing.T) {
		res := env.do(t, http.MethodPost, "/api/nzb", strings.NewReader("--nope\r\ngarbage"),
			map[string]string{"Content-Type": "multipart/form-data; boundary=BOUNDARY"})
		res.wantError(t, http.StatusBadRequest)
	})
	env.wantQueueEmpty(t)
}

// zeroReader yields zero bytes forever.
type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

// handlers.go: "Request bodies are limited with http.MaxBytesReader ...
// maxUploadBytes for NZB uploads" (100 MiB). Decision (spec silent on the
// status): 400 or 413, with a JSON error, and nothing queued.
func TestUploadOverLimitIsRejected(t *testing.T) {
	env := newEnv(t, envOpts{})
	const limit = 100 << 20
	const boundary = "BOUNDARY"
	head := "--" + boundary + "\r\nContent-Disposition: form-data; name=\"files\"; filename=\"big.nzb\"\r\n" +
		"Content-Type: application/octet-stream\r\n\r\n"
	tail := "\r\n--" + boundary + "--\r\n"
	size := int64(limit) + 1<<20
	body := io.MultiReader(strings.NewReader(head), io.LimitReader(zeroReader{}, size), strings.NewReader(tail))

	req := httptest.NewRequest(http.MethodPost, "/api/nzb", body)
	req.Header.Set("X-Api-Key", testKey)
	req.Header.Set("Content-Type", "multipart/form-data; boundary="+boundary)
	req.ContentLength = int64(len(head)) + size + int64(len(tail))

	res := env.serve(t, req)
	if res.Status != http.StatusBadRequest && res.Status != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 400 or 413; body %.200s", res.Status, res.Body)
	}
	if msg := res.object(t)["error"]; msg == nil || msg == "" {
		t.Errorf("body %.200s has no error message", res.Body)
	}
	env.wantQueueEmpty(t)
}

// handlers.go addNZB: parse errors are "This is not a valid NZB file.", per file.
func TestUploadRejectedFiles(t *testing.T) {
	validData, _ := smallNZB(t, "ok", 3)
	tests := []struct {
		name string
		data []byte
	}{
		{name: "empty file", data: nil},
		{name: "plain text", data: []byte("hello, I am not an NZB")},
		{name: "html page", data: []byte("<!DOCTYPE html><html><body>Login required</body></html>")},
		{name: "xml that is not an nzb", data: []byte(`<?xml version="1.0"?><rss><channel/></rss>`)},
		// nzb.ErrNoFiles
		{name: "nzb without files", data: []byte(`<?xml version="1.0"?><nzb xmlns="` + nzbNamespace + `"></nzb>`)},
		{name: "truncated nzb", data: validData[:len(validData)/2]},
		{name: "gzip of garbage", data: gzipped(t, []byte("not xml at all"))},
	}
	env := newEnv(t, envOpts{})
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			items := addItems(t, env.postUpload(t, nil, []upload{
				{Name: "bad.nzb", Data: tt.data},
				{Name: "good.nzb", Data: validData},
			}))
			if len(items) != 2 {
				t.Fatalf("got %d items, want 2", len(items))
			}
			if msg := wantItemError(t, "items[0]", items[0]); msg != errNotNZB {
				t.Errorf("items[0].error = %q, want %q", msg, errNotNZB)
			}
			// The bad file does not stop the next one.
			id := wantAdded(t, "items[1]", items[1])
			// Clean up so the cases stay independent.
			env.send(t, http.MethodDelete, "/api/queue/"+id, nil).wantNoContent(t)
		})
	}
	env.wantQueueEmpty(t)
}

// nzb.ErrTooLarge: a document over nzb.MaxSize after decompression is
// rejected per file. The message for this case is not specified.
func TestUploadDecompressedTooLarge(t *testing.T) {
	env := newEnv(t, envOpts{})
	var doc bytes.Buffer
	doc.WriteString(`<?xml version="1.0"?><nzb xmlns="` + nzbNamespace + `">`)
	doc.Write(bytes.Repeat([]byte(" "), nzb.MaxSize+1024))
	doc.WriteString(`</nzb>`)

	items := addItems(t, env.postUpload(t, nil, []upload{{Name: "huge.nzb.gz", Data: gzipped(t, doc.Bytes())}}))
	if len(items) != 1 {
		t.Fatalf("got %d items, want 1", len(items))
	}
	wantItemError(t, "items[0]", items[0])
	env.wantQueueEmpty(t)
}

// ---------------------------------------------------------------------------
// URLs.

// upstreamReq is what the fake indexer saw.
type upstreamReq struct {
	Path   string
	Query  string
	APIKey string // the X-Api-Key header
	Cookie string
}

// upstream is a fake indexer / NZB host.
type upstream struct {
	srv  *httptest.Server
	mu   sync.Mutex
	reqs []upstreamReq
}

func newUpstream(t *testing.T, h http.HandlerFunc) *upstream {
	t.Helper()
	u := &upstream{}
	u.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u.mu.Lock()
		u.reqs = append(u.reqs, upstreamReq{
			Path: r.URL.Path, Query: r.URL.RawQuery,
			APIKey: r.Header.Get("X-Api-Key"), Cookie: r.Header.Get("Cookie"),
		})
		u.mu.Unlock()
		h(w, r)
	}))
	t.Cleanup(u.srv.Close)
	return u
}

func (u *upstream) requests() []upstreamReq {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]upstreamReq(nil), u.reqs...)
}

// serveNZB answers every request with the document.
func serveNZB(data []byte, header http.Header) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		for k, vs := range header {
			for _, v := range vs {
				w.Header().Add(k, v)
			}
		}
		if w.Header().Get("Content-Type") == "" {
			w.Header().Set("Content-Type", "application/x-nzb")
		}
		_, _ = w.Write(data)
	}
}

// handlers.go addNZB: a URL is fetched; the job has source "url" and its
// name comes from Content-Disposition, else from the last path element.
func TestURLAddsJob(t *testing.T) {
	tests := []struct {
		name     string
		path     string
		header   http.Header
		gzip     bool
		wantName string
		// onlySafeName marks cases whose name is only checked to be a plain name.
		onlySafeName bool
	}{
		{
			name: "last path element", path: "/get/abc123",
			wantName: "abc123",
		},
		{
			// Decision (spec silent): .nzb is removed from the path element
			// as it is from an upload's file name.
			name: "last path element with extension", path: "/dl/Release.Name.nzb",
			wantName: "Release.Name",
		},
		{
			name: "content disposition wins over the path", path: "/get/abc123",
			header:   http.Header{"Content-Disposition": {`attachment; filename="From.Header.nzb"`}},
			wantName: "From.Header",
		},
		{
			name: "content disposition without quotes", path: "/get/abc123",
			header:   http.Header{"Content-Disposition": {`attachment; filename=Unquoted.Name.nzb`}},
			wantName: "Unquoted.Name",
		},
		{
			name: "gzip document", path: "/get/zipped", gzip: true,
			header:   http.Header{"Content-Disposition": {`attachment; filename="Zipped.Release.nzb.gz"`}},
			wantName: "Zipped.Release",
		},
		{
			// A file name from the server must not carry a path.
			name: "content disposition with a path", path: "/get/abc123",
			header:       http.Header{"Content-Disposition": {`attachment; filename="../../etc/evil.nzb"`}},
			onlySafeName: true,
		},
		{
			// The usual Newznab link: the last path element is "api".
			name: "newznab style link with a query", path: "/api?t=get&id=1&apikey=" + secretQuery,
			wantName: "api",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newEnv(t, envOpts{})
			data, _ := smallNZB(t, "url", 4)
			if tt.gzip {
				data = gzipped(t, data)
			}
			up := newUpstream(t, serveNZB(data, tt.header))

			items := addItems(t, env.postURL(t, map[string]any{"url": up.srv.URL + tt.path}))
			if len(items) != 1 {
				t.Fatalf("got %d items, want 1", len(items))
			}
			id := wantAdded(t, "items[0]", items[0])
			job := env.queueJob(t, id)
			name := str(t, "job", job, "name")
			if tt.onlySafeName {
				if name == "" || strings.ContainsAny(name, `/\`) || strings.Contains(name, "..") {
					t.Errorf("job name = %q, want a plain name without path parts", name)
				}
			} else if name != tt.wantName {
				t.Errorf("job name = %q, want %q", name, tt.wantName)
			}
			if got := items[0]["name"]; got != name {
				t.Errorf("item name = %v, want the job name %q", got, name)
			}
			if got := str(t, "job", job, "source"); got != "url" {
				t.Errorf("job source = %q, want url", got)
			}

			reqs := up.requests()
			if len(reqs) != 1 {
				t.Fatalf("upstream saw %d requests, want 1", len(reqs))
			}
			// The query (the indexer key) must reach the indexer.
			wantQuery := ""
			if _, q, ok := strings.Cut(tt.path, "?"); ok {
				wantQuery = q
			}
			if reqs[0].Query != wantQuery {
				t.Errorf("upstream query = %q, want %q", reqs[0].Query, wantQuery)
			}
			// Downstream's own API key must never be sent to a third party.
			if reqs[0].APIKey != "" {
				t.Errorf("upstream received the X-Api-Key header %q, want none", reqs[0].APIKey)
			}
		})
	}
}

// handlers.go addNZB: category and paused of the JSON form.
func TestURLCategoryAndPaused(t *testing.T) {
	tests := []struct {
		name         string
		body         map[string]any
		wantCategory string
		wantState    string
	}{
		{name: "defaults", body: map[string]any{}, wantCategory: "Default", wantState: "queued"},
		{name: "category and paused", body: map[string]any{"category": "TV", "paused": true}, wantCategory: "TV", wantState: "paused"},
		{name: "paused false", body: map[string]any{"category": "Movies", "paused": false}, wantCategory: "Movies", wantState: "queued"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newEnv(t, envOpts{})
			data, _ := smallNZB(t, "cat", 5)
			up := newUpstream(t, serveNZB(data, nil))
			tt.body["url"] = up.srv.URL + "/get/cat"

			items := addItems(t, env.postURL(t, tt.body))
			id := wantAdded(t, "items[0]", items[0])
			j := env.queueJob(t, id)
			if j["category"] != tt.wantCategory || j["state"] != tt.wantState {
				t.Errorf("job category/state = %v/%v, want %s/%s", j["category"], j["state"], tt.wantCategory, tt.wantState)
			}
		})
	}
}

// handlers.go addNZB: an unknown category is 400 for the JSON form too.
func TestURLUnknownCategory(t *testing.T) {
	env := newEnv(t, envOpts{})
	data, _ := smallNZB(t, "cat", 5)
	up := newUpstream(t, serveNZB(data, nil))
	msg := env.postURL(t, map[string]any{"url": up.srv.URL + "/get/x", "category": "No Such Category"}).
		wantError(t, http.StatusBadRequest)
	if !strings.Contains(msg, "No Such Category") {
		t.Errorf("message %q does not name the unknown category", msg)
	}
	env.wantQueueEmpty(t)
}

// handlers.go addNZB: an HTML response is a mistake the user can fix; the
// message is fixed text. Detection by content type and by content are both
// tested; the second is a decision (some hosts send HTML as octet-stream).
func TestURLWebPageResponse(t *testing.T) {
	const page = `<!DOCTYPE html><html><head><title>Sign in</title></head><body>Please log in.</body></html>`
	tests := []struct {
		name        string
		contentType string
		body        string
	}{
		{name: "html content type", contentType: "text/html; charset=utf-8", body: page},
		{name: "html content type with an xml-looking body", contentType: "text/html", body: `<?xml version="1.0"?><html><body>Login</body></html>`},
		{name: "html body without html content type", contentType: "application/octet-stream", body: page},
		{name: "html body served as nzb", contentType: "application/x-nzb", body: page},
		{name: "lower case html tag", contentType: "application/octet-stream", body: "<html><body>no</body></html>"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newEnv(t, envOpts{})
			up := newUpstream(t, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", tt.contentType)
				_, _ = io.WriteString(w, tt.body)
			})
			items := addItems(t, env.postURL(t, map[string]any{"url": up.srv.URL + "/login?apikey=" + secretQuery}))
			if len(items) != 1 {
				t.Fatalf("got %d items, want 1", len(items))
			}
			if msg := wantItemError(t, "items[0]", items[0]); msg != errWebPage {
				t.Errorf("error = %q, want %q", msg, errWebPage)
			}
			env.wantQueueEmpty(t)
		})
	}
}

// handlers.go addNZB: "the HTTP status for other failed fetches".
func TestURLHTTPErrorStatus(t *testing.T) {
	tests := []struct {
		status int
	}{
		{http.StatusNotFound},
		{http.StatusForbidden},
		{http.StatusUnauthorized},
		{http.StatusInternalServerError},
		{http.StatusServiceUnavailable},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprint(tt.status), func(t *testing.T) {
			env := newEnv(t, envOpts{})
			up := newUpstream(t, func(w http.ResponseWriter, _ *http.Request) {
				http.Error(w, "nope", tt.status)
			})
			items := addItems(t, env.postURL(t, map[string]any{"url": up.srv.URL + "/get/x"}))
			if len(items) != 1 {
				t.Fatalf("got %d items, want 1", len(items))
			}
			msg := wantItemError(t, "items[0]", items[0])
			if !strings.Contains(msg, fmt.Sprint(tt.status)) {
				t.Errorf("error = %q, want it to mention the status %d", msg, tt.status)
			}
			env.wantQueueEmpty(t)
		})
	}
}

// handlers.go addNZB: other bodies that are not NZB are "This is not a valid NZB file.".
func TestURLNotAnNZB(t *testing.T) {
	tests := []struct {
		name        string
		contentType string
		body        string
	}{
		{name: "plain text", contentType: "text/plain", body: "hello"},
		{name: "empty body", contentType: "application/x-nzb", body: ""},
		{name: "json error from an indexer", contentType: "application/json", body: `{"error":"bad key"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newEnv(t, envOpts{})
			up := newUpstream(t, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", tt.contentType)
				_, _ = io.WriteString(w, tt.body)
			})
			items := addItems(t, env.postURL(t, map[string]any{"url": up.srv.URL + "/get/x"}))
			if msg := wantItemError(t, "items[0]", items[0]); msg != errNotNZB {
				t.Errorf("error = %q, want %q", msg, errNotNZB)
			}
			env.wantQueueEmpty(t)
		})
	}
}

// handlers.go addNZB: the body is capped at nzb.MaxSize. The message is not
// specified.
func TestURLBodyOverLimit(t *testing.T) {
	env := newEnv(t, envOpts{})
	up := newUpstream(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/x-nzb")
		_, _ = io.WriteString(w, `<?xml version="1.0"?><nzb xmlns="`+nzbNamespace+`">`)
		chunk := bytes.Repeat([]byte(" "), 1<<20)
		for range nzb.MaxSize/len(chunk) + 2 {
			if _, err := w.Write(chunk); err != nil {
				return // the client gave up, as it should
			}
		}
	})
	items := addItems(t, env.postURL(t, map[string]any{"url": up.srv.URL + "/get/huge"}))
	wantItemError(t, "items[0]", items[0])
	env.wantQueueEmpty(t)
}

// handlers.go addNZB: http and https only; an invalid request is 400.
func TestURLRejectsInvalidRequests(t *testing.T) {
	tests := []struct {
		name string
		body any
	}{
		{name: "empty url", body: map[string]any{"url": ""}},
		{name: "missing url", body: map[string]any{"category": "TV"}},
		{name: "empty object", body: `{}`},
		{name: "ftp scheme", body: map[string]any{"url": "ftp://example.invalid/x.nzb"}},
		{name: "file scheme", body: map[string]any{"url": "file:///etc/passwd"}},
		{name: "javascript scheme", body: map[string]any{"url": "javascript:alert(1)"}},
		{name: "no scheme", body: map[string]any{"url": "example.invalid/x.nzb"}},
		{name: "not a url", body: map[string]any{"url": "not a url"}},
		{name: "scheme without host", body: map[string]any{"url": "http://"}},
		{name: "scheme relative", body: map[string]any{"url": "//example.invalid/x.nzb"}},
		{name: "url is a number", body: `{"url":42}`},
		{name: "bad JSON", body: `{"url":`},
		{name: "empty body", body: ``},
	}
	env := newEnv(t, envOpts{})
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env.postURL(t, tt.body).wantError(t, http.StatusBadRequest)
			env.wantQueueEmpty(t)
		})
	}
}

// CLAUDE.md "Never log ... full indexer URLs that include apikey=":
// handlers.go addNZB: "The URL is never logged with its query string."
// Every outcome is checked against the daemon log, which includes the
// request log, the engine log and the handler's own log lines.
func TestURLQueryStringIsNeverLogged(t *testing.T) {
	data, _ := smallNZB(t, "secret", 6)
	query := "?t=get&id=7&apikey=" + secretQuery

	tests := []struct {
		name    string
		handler http.HandlerFunc
		url     func(base string) string
		// wantStatus is the status of the request: 200 for outcomes that
		// are reported per item.
		wantStatus int
	}{
		{name: "success", handler: serveNZB(data, nil), url: func(b string) string { return b + "/api" + query }, wantStatus: http.StatusOK},
		{
			name: "http error", handler: func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "gone", http.StatusNotFound) },
			url: func(b string) string { return b + "/api" + query }, wantStatus: http.StatusOK,
		},
		{
			name: "web page", handler: func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/html")
				_, _ = io.WriteString(w, "<html></html>")
			},
			url: func(b string) string { return b + "/api" + query }, wantStatus: http.StatusOK,
		},
		{
			name: "garbage", handler: func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "garbage") },
			url: func(b string) string { return b + "/api" + query }, wantStatus: http.StatusOK,
		},
		{
			// The Go HTTP client puts the whole URL into its errors.
			name: "unreachable host", handler: serveNZB(data, nil),
			url:        func(string) string { return fmt.Sprintf("http://127.0.0.1:%d/api%s", closedPort(t), query) },
			wantStatus: http.StatusOK,
		},
		{
			name: "rejected scheme", handler: serveNZB(data, nil),
			url:        func(string) string { return "ftp://example.invalid/api" + query },
			wantStatus: http.StatusBadRequest,
		},
		{
			name: "unknown category", handler: serveNZB(data, nil),
			url:        func(b string) string { return b + "/api" + query },
			wantStatus: http.StatusBadRequest,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newEnv(t, envOpts{})
			up := newUpstream(t, tt.handler)
			body := map[string]any{"url": tt.url(up.srv.URL)}
			if tt.name == "unknown category" {
				body["category"] = "No Such Category"
			}
			res := env.postURL(t, body)
			res.want(t, tt.wantStatus)
			if tt.wantStatus == http.StatusOK {
				addItems(t, res)
			}
			// Give asynchronous log lines (job events) time to appear.
			time.Sleep(50 * time.Millisecond)
			logs := env.logs.String()
			for _, leak := range []string{secretQuery, "apikey="} {
				if strings.Contains(logs, leak) {
					t.Errorf("daemon log contains %q:\n%s", leak, logs)
				}
			}
		})
	}
}
