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
// body is read only up to the apikey field. Any other text field (like a
// file) before the key answers "API Key Required", so an unauthenticated
// request cannot make Downstream buffer its fields.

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

func TestSabMultipartFieldBeforeKeyIsRefused(t *testing.T) {
	env := newEnv(t, envOpts{})
	key := env.sabKey(t)
	data, _ := smallNZB(t, "fieldfirst", 2)
	ct, body := sabMultipart(t, "name", "fieldfirst.nzb", data, [][2]string{{"cat", "tv"}, {"apikey", key}})
	req := httptest.NewRequest(http.MethodPost, "/api?mode=addfile&output=json", bytes.NewReader(body))
	req.Header.Set("Content-Type", ct)
	wantSabError(t, env.serve(t, req), sabMsgKeyRequired)
	if ids := env.queueIDs(t); len(ids) != 0 {
		t.Errorf("queue = %v, want empty", ids)
	}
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
