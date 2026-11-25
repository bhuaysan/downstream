package indexer_test

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/url"
	"reflect"
	"testing"

	"downstream/internal/indexer"
	"downstream/internal/nzb"
)

// client.go FetchNZB: "downloads the NZB of it: it.NZBURL"; decisions:
// "Returns the exact body bytes"; the NZB URL is fetched as is (no apikey,
// no t= added).
func TestFetchNZBViaURL(t *testing.T) {
	want := readFixture(t, "valid.nzb")
	f := newFakeIndexer(t, respond(http.StatusOK, "application/x-nzb", want, nil))
	c := newClient(t, f.URL()+"/api")
	got, err := c.FetchNZB(context.Background(), indexer.Item{
		Title:  "Some.Movie",
		GUID:   "aaa111",
		NZBURL: f.URL() + "/getnzb/aaa111.nzb?i=1&r=" + fakeKey,
	})
	if err != nil {
		t.Fatalf("FetchNZB: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("FetchNZB returned %d bytes, want the %d bytes of valid.nzb", len(got), len(want))
	}
	req := f.onlyRequest(t)
	if req.Path != "/getnzb/aaa111.nzb" {
		t.Errorf("path = %q, want /getnzb/aaa111.nzb", req.Path)
	}
	wantQuery := url.Values{"i": {"1"}, "r": {fakeKey}}
	if !reflect.DeepEqual(req.Query, wantQuery) {
		t.Errorf("query = %v, want %v (nothing added)", req.Query, wantQuery)
	}
}

// client.go FetchNZB: "else t=get&id=<guid> on the API URL"; decisions:
// "(+ apikey)".
func TestFetchNZBViaGet(t *testing.T) {
	tests := []struct {
		name    string
		apiKey  string
		guid    string
		wantKey bool
	}{
		{name: "with key", apiKey: fakeKey, guid: "aaa111", wantKey: true},
		{name: "without key", apiKey: "", guid: "aaa111", wantKey: false},
		{name: "guid with special characters", apiKey: fakeKey, guid: "a b&c=d/e?f#g", wantKey: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			want := readFixture(t, "valid.nzb")
			f := newFakeIndexer(t, respond(http.StatusOK, "application/x-nzb", want, nil))
			c := newClientWith(t, indexer.Config{URL: f.URL(), APIKey: tt.apiKey})
			got, err := c.FetchNZB(context.Background(), indexer.Item{Title: "x", GUID: tt.guid})
			if err != nil {
				t.Fatalf("FetchNZB: %v", err)
			}
			if !bytes.Equal(got, want) {
				t.Errorf("FetchNZB returned %d bytes, want the %d bytes of valid.nzb", len(got), len(want))
			}
			req := f.onlyRequest(t)
			if req.Path != "/api" {
				t.Errorf("path = %q, want /api", req.Path)
			}
			wantQuery := url.Values{"t": {"get"}, "id": {tt.guid}}
			if tt.wantKey {
				wantQuery.Set("apikey", fakeKey)
			}
			if !reflect.DeepEqual(req.Query, wantQuery) {
				t.Errorf("query = %v, want %v", req.Query, wantQuery)
			}
		})
	}
}

// decisions "FetchNZB": "neither → a non-nil error, no request made". A
// working fetch comes first, so a stub that fails every call does not
// pass by accident.
func TestFetchNZBWithoutURLOrGUID(t *testing.T) {
	f := newFakeIndexer(t, respond(http.StatusOK, "application/x-nzb", readFixture(t, "valid.nzb"), nil))
	c := newClient(t, f.URL())
	if _, err := c.FetchNZB(context.Background(), indexer.Item{Title: "x", GUID: "g"}); err != nil {
		t.Fatalf("FetchNZB with a guid: %v", err)
	}
	got, err := c.FetchNZB(context.Background(), indexer.Item{Title: "No.Links"})
	if err == nil {
		t.Fatal("FetchNZB succeeded without NZB URL and guid")
	}
	if got != nil {
		t.Errorf("FetchNZB returned %d bytes with the error", len(got))
	}
	if n := len(f.requests()); n != 1 {
		t.Errorf("server saw %d requests, want only the first fetch", n)
	}
	assertNoKey(t, err)
}

// docs/search.md "Responses": "HTML (Content-Type: text/html or an
// <html/<!doctype html start ...) or a body whose root is not nzb is
// ErrNotNZB"; decisions: first 512 bytes, case-insensitive.
func TestFetchNZBRejectsNonNZB(t *testing.T) {
	nzbBody := readFixture(t, "valid.nzb")
	tests := []struct {
		name  string
		ctype string
		body  []byte
	}{
		{name: "valid NZB served as text/html", ctype: "text/html; charset=utf-8", body: nzbBody},
		{name: "valid NZB served as TEXT/HTML", ctype: "TEXT/HTML", body: nzbBody},
		{name: "login page as XML", ctype: "application/xml", body: readFixture(t, "login.html")},
		{name: "doctype upper case", ctype: "application/x-nzb", body: []byte("<!DOCTYPE HTML><p>log in</p>")},
		{name: "doctype lower case", ctype: "application/octet-stream", body: []byte("<!doctype html><p>log in</p>")},
		{name: "html after XML declaration", ctype: "application/xml", body: []byte(`<?xml version="1.0"?>` + "\n<HTML><body>no</body></HTML>")},
		{name: "rss root", ctype: "application/xml", body: readFixture(t, "search.xml")},
		{name: "caps root", ctype: "application/xml", body: readFixture(t, "caps.xml")},
		{name: "nzb as a child, not the root", ctype: "application/xml", body: []byte(`<?xml version="1.0"?><wrapper><nzb/></wrapper>`)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFakeIndexer(t, respond(http.StatusOK, tt.ctype, tt.body, nil))
			got, err := newClient(t, f.URL()).FetchNZB(context.Background(),
				indexer.Item{Title: "x", NZBURL: f.URL() + "/getnzb/x.nzb?r=" + fakeKey})
			if !errors.Is(err, indexer.ErrNotNZB) {
				t.Fatalf("error = %v, want ErrNotNZB", err)
			}
			if got != nil {
				t.Errorf("FetchNZB returned %d bytes with the error", len(got))
			}
			assertNoKey(t, err)
		})
	}
}

// decisions "FetchNZB": "For FetchNZB only the root element name matters,
// so any declared charset is accepted for the root check"; the bytes are
// returned unchanged.
func TestFetchNZBAcceptsCharsets(t *testing.T) {
	doc := func(decl string) []byte {
		return []byte(decl + "\n" + `<nzb xmlns="http://www.newzbin.com/DTD/2003/nzb"><head><meta type="name">Caf` +
			"\xe9" + `</meta></head><file poster="p" date="1" subject="s"><groups><group>a.b</group></groups>` +
			`<segments><segment bytes="1" number="1">x@y</segment></segments></file></nzb>`)
	}
	tests := []struct {
		name string
		body []byte
	}{
		{name: "ISO-8859-1", body: doc(`<?xml version="1.0" encoding="ISO-8859-1"?>`)},
		{name: "latin1", body: doc(`<?xml version="1.0" encoding="latin1"?>`)},
		{name: "windows-1252", body: doc(`<?xml version="1.0" encoding="windows-1252"?>`)},
		{name: "no declaration", body: []byte(`<nzb xmlns="http://www.newzbin.com/DTD/2003/nzb"></nzb>`)},
		{name: "nzb without namespace", body: []byte(`<?xml version="1.0"?><nzb></nzb>`)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFakeIndexer(t, respond(http.StatusOK, "application/x-nzb", tt.body, nil))
			got, err := newClient(t, f.URL()).FetchNZB(context.Background(),
				indexer.Item{Title: "x", NZBURL: f.URL() + "/getnzb/x.nzb"})
			if err != nil {
				t.Fatalf("FetchNZB: %v", err)
			}
			if !bytes.Equal(got, tt.body) {
				t.Errorf("FetchNZB returned %q, want the body unchanged", got)
			}
		})
	}
}

// docs/search.md "Responses": an <error> body is an *APIError, 300 →
// ErrNoSuchItem (also covered for every method by TestErrorMapping).
func TestFetchNZBNoSuchItem(t *testing.T) {
	f := newFakeIndexer(t, xmlOK(readFixture(t, "error_300.xml")))
	got, err := newClient(t, f.URL()).FetchNZB(context.Background(), indexer.Item{Title: "x", GUID: "gone"})
	if !errors.Is(err, indexer.ErrNoSuchItem) {
		t.Fatalf("error = %v, want ErrNoSuchItem", err)
	}
	var ae *indexer.APIError
	if !errors.As(err, &ae) || ae.Code != 300 {
		t.Errorf("error %v is not an *APIError with code 300", err)
	}
	if errors.Is(err, indexer.ErrNotNZB) {
		t.Errorf("error %v also matches ErrNotNZB", err)
	}
	if got != nil {
		t.Errorf("FetchNZB returned %d bytes with the error", len(got))
	}
}

// client.go FetchNZB: "The body is capped at nzb.MaxSize"; decisions:
// "over it → error that matches both ErrNotNZB and nzb.ErrTooLarge".
// Exactly nzb.MaxSize is accepted.
func TestFetchNZBBodyCap(t *testing.T) {
	const prefix = `<?xml version="1.0"?><nzb xmlns="http://www.newzbin.com/DTD/2003/nzb">`
	const suffix = `</nzb>`
	t.Run("exactly MaxSize", func(t *testing.T) {
		f := newFakeIndexer(t, streamXML(prefix, suffix, nzb.MaxSize))
		got, err := newClient(t, f.URL()).FetchNZB(context.Background(), indexer.Item{Title: "x", NZBURL: f.URL() + "/getnzb/big.nzb"})
		if err != nil {
			t.Fatalf("FetchNZB of exactly nzb.MaxSize bytes: %v", err)
		}
		if len(got) != nzb.MaxSize || !bytes.HasPrefix(got, []byte(prefix)) || !bytes.HasSuffix(got, []byte(suffix)) {
			t.Errorf("FetchNZB returned %d bytes, want the %d-byte body", len(got), nzb.MaxSize)
		}
	})
	t.Run("one byte over", func(t *testing.T) {
		f := newFakeIndexer(t, streamXML(prefix, suffix, nzb.MaxSize+1))
		got, err := newClient(t, f.URL()).FetchNZB(context.Background(), indexer.Item{Title: "x", NZBURL: f.URL() + "/getnzb/big.nzb?r=" + fakeKey})
		if !errors.Is(err, indexer.ErrNotNZB) {
			t.Errorf("error = %v, want ErrNotNZB", err)
		}
		if !errors.Is(err, nzb.ErrTooLarge) {
			t.Errorf("error = %v, want nzb.ErrTooLarge", err)
		}
		if got != nil {
			t.Errorf("FetchNZB returned %d bytes with the error", len(got))
		}
		assertNoKey(t, err)
	})
}
