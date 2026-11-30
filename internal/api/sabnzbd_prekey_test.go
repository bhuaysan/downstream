package api

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// M11 (docs/api.md "SABnzbd API"): before the key is checked, a multipart
// body's text fields are kept up to maxPreKeyFieldBytes (64 KiB) in all; more
// answers "API Key Required", and so does a file part before the key. A
// request without the key cannot make Downstream buffer more than that.

// countingReader counts the bytes read from r.
type countingReader struct {
	r io.Reader
	n atomic.Int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n.Add(int64(n))
	return n, err
}

// Python requests with data= and files= writes the text fields first, the
// key among them, then the file. That order worked before M11 and still does.
func TestSabMultipartFieldsBeforeKey(t *testing.T) {
	env := newEnv(t, envOpts{})
	key := env.sabKey(t)
	data, _ := smallNZB(t, "fieldfirst", 2)
	ct, body := sabMultipart(t, "name", "fieldfirst.nzb", data, [][2]string{{"cat", "tv"}, {"priority", "0"}, {"apikey", key}})
	req := httptest.NewRequest(http.MethodPost, "/api?mode=addfile&output=json", bytes.NewReader(body))
	req.Header.Set("Content-Type", ct)
	id := wantSabAdded(t, env.serve(t, req))
	env.wantSabQueued(t, id, "fieldfirst", "TV", "tv", "queued", "upload")
}

func TestSabMultipartTooManyFieldsBeforeKey(t *testing.T) {
	env := newEnv(t, envOpts{})
	key := env.sabKey(t)
	data, _ := smallNZB(t, "toomany", 2)
	var fields [][2]string
	filler := strings.Repeat("x", maxFieldBytes)
	for n := 0; n <= maxPreKeyFieldBytes; n += len(filler) {
		fields = append(fields, [2]string{"pad", filler})
	}
	fields = append(fields, [2]string{"apikey", key})
	ct, body := sabMultipart(t, "name", "toomany.nzb", data, fields)
	req := httptest.NewRequest(http.MethodPost, "/api?mode=addfile&output=json", bytes.NewReader(body))
	req.Header.Set("Content-Type", ct)
	wantSabError(t, env.serve(t, req), sabMsgKeyRequired)
	if ids := env.queueIDs(t); len(ids) != 0 {
		t.Errorf("queue = %v, want empty", ids)
	}
}

func TestSabMultipartFileBeforeKeyIsRefused(t *testing.T) {
	env := newEnv(t, envOpts{})
	key := env.sabKey(t)
	data, _ := smallNZB(t, "filefirst", 2)
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, err := mw.CreateFormFile("name", "filefirst.nzb")
	if err != nil {
		t.Fatalf("create file part: %v", err)
	}
	if _, err := part.Write(data); err != nil {
		t.Fatalf("write file part: %v", err)
	}
	if err := mw.WriteField("apikey", key); err != nil {
		t.Fatalf("write apikey: %v", err)
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close multipart: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api?mode=addfile&output=json", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	wantSabError(t, env.serve(t, req), sabMsgKeyRequired)
}

func TestSabMultipartWithoutKeyIsNotBuffered(t *testing.T) {
	env := newEnv(t, envOpts{})
	_ = env.sabKey(t)

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	filler := strings.Repeat("x", maxFieldBytes)
	for i := 0; buf.Len() < 8<<20; i++ {
		if err := mw.WriteField("field", filler); err != nil {
			t.Fatalf("write field %d: %v", i, err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close multipart: %v", err)
	}
	total := buf.Len()
	cr := &countingReader{r: &buf}
	req := httptest.NewRequest(http.MethodPost, "/api?mode=addfile&output=json", cr)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	wantSabError(t, env.serve(t, req), sabMsgKeyRequired)
	if read := cr.n.Load(); read > 1<<20 {
		t.Errorf("read %d of %d body bytes before refusing a request without a key, want at most 1 MiB", read, total)
	}
}

// docs/api.md "SABnzbd API": a urlencoded form is read up to 1 MiB before
// its apikey is checked; a larger one is "The upload is too large.".
func TestSabURLEncodedFormCap(t *testing.T) {
	env := newEnv(t, envOpts{})
	key := env.sabKey(t)
	body := "apikey=" + key + "&pad=" + strings.Repeat("x", maxJSONBytes)
	req := httptest.NewRequest(http.MethodPost, "/api?mode=get_config&output=json", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	wantSabError(t, env.serve(t, req), "The upload is too large.")
}
