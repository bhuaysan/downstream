package webui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

const indexHTML = `<!doctype html><title>Downstream</title><div id="root"></div>`

func builtFS() fstest.MapFS {
	return fstest.MapFS{
		"index.html":         {Data: []byte(indexHTML)},
		"assets/app-1a2b.js": {Data: []byte("console.log(1)")},
		"assets/app-1a2b.css": {
			Data: []byte("body{}"),
		},
		"favicon.svg": {Data: []byte("<svg/>")},
		".gitkeep":    {Data: nil},
	}
}

func TestHandler(t *testing.T) {
	tests := []struct {
		name        string
		method      string
		path        string
		wantStatus  int
		wantBody    string
		wantType    string
		wantCaching string
	}{
		{name: "root serves index", path: "/", wantStatus: 200, wantBody: indexHTML, wantType: "text/html", wantCaching: "no-cache"},
		{name: "deep link serves index", path: "/search", wantStatus: 200, wantBody: indexHTML, wantType: "text/html", wantCaching: "no-cache"},
		{name: "nested deep link serves index", path: "/settings/servers/3", wantStatus: 200, wantBody: indexHTML},
		{name: "head works", method: http.MethodHead, path: "/history", wantStatus: 200},
		{name: "asset", path: "/assets/app-1a2b.js", wantStatus: 200, wantBody: "console.log(1)", wantType: "text/javascript", wantCaching: "immutable"},
		{name: "css asset", path: "/assets/app-1a2b.css", wantStatus: 200, wantType: "text/css"},
		{name: "top-level file", path: "/favicon.svg", wantStatus: 200, wantType: "image/svg+xml", wantCaching: "no-cache"},
		{name: "missing asset is 404, not index", path: "/assets/gone.js", wantStatus: 404},
		{name: "assets dir is 404", path: "/assets/", wantStatus: 404},
		{name: "traversal stays inside", path: "/../../etc/passwd", wantStatus: 200, wantBody: indexHTML},
		{name: "post is rejected", method: http.MethodPost, path: "/", wantStatus: 405},
	}

	h, err := New(builtFS())
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			method := tt.method
			if method == "" {
				method = http.MethodGet
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(method, tt.path, nil))

			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d (body %q)", rec.Code, tt.wantStatus, rec.Body.String())
			}
			if tt.wantBody != "" && rec.Body.String() != tt.wantBody {
				t.Errorf("body = %q, want %q", rec.Body.String(), tt.wantBody)
			}
			if ct := rec.Header().Get("Content-Type"); tt.wantType != "" && !strings.HasPrefix(ct, tt.wantType) {
				t.Errorf("Content-Type = %q, want prefix %q", ct, tt.wantType)
			}
			if cc := rec.Header().Get("Cache-Control"); tt.wantCaching != "" && !strings.Contains(cc, tt.wantCaching) {
				t.Errorf("Cache-Control = %q, want containing %q", cc, tt.wantCaching)
			}
		})
	}
}

func TestHandlerWithoutBuild(t *testing.T) {
	h, err := New(fstest.MapFS{".gitkeep": {Data: nil}})
	if err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{"/", "/search"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusServiceUnavailable {
			t.Errorf("%s: status = %d, want 503", path, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "make web") {
			t.Errorf("%s: body %q does not explain how to build the UI", path, rec.Body.String())
		}
	}
}

func TestNewRejectsUnreadableIndex(t *testing.T) {
	// index.html as a directory is a broken build, not a missing one.
	_, err := New(fstest.MapFS{"index.html/x": {Data: nil}})
	if err == nil {
		t.Fatal("want error when index.html cannot be read")
	}
}
