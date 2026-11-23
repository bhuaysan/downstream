package api

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const testKey = "test.key.api.0001"

func newTestRouter(t *testing.T, logOut io.Writer) http.Handler {
	t.Helper()
	ui := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "ui:"+r.URL.Path)
	})
	return NewRouter(Deps{
		Logger: slog.New(slog.NewTextHandler(logOut, &slog.HandlerOptions{Level: slog.LevelDebug})),
		APIKey: testKey,
		UI:     ui,
	})
}

func TestRouter(t *testing.T) {
	tests := []struct {
		name       string
		method     string
		path       string
		key        string
		wantStatus int
		wantBody   string
	}{
		{name: "health without key", method: http.MethodGet, path: "/api/health", wantStatus: http.StatusOK, wantBody: `{"status":"ok"}`},
		{name: "health with wrong key", method: http.MethodGet, path: "/api/health", key: "wrong", wantStatus: http.StatusOK},
		{name: "unknown api route without key", method: http.MethodGet, path: "/api/nope", wantStatus: http.StatusUnauthorized, wantBody: `"error"`},
		{name: "unknown api route with wrong key", method: http.MethodGet, path: "/api/nope", key: "test.key.api.0002", wantStatus: http.StatusUnauthorized},
		{name: "unknown api route with key", method: http.MethodGet, path: "/api/nope", key: testKey, wantStatus: http.StatusNotFound, wantBody: `"error"`},
		{name: "wrong method without key", method: http.MethodDelete, path: "/api/health", wantStatus: http.StatusUnauthorized},
		{name: "wrong method with key", method: http.MethodDelete, path: "/api/health", key: testKey, wantStatus: http.StatusMethodNotAllowed},
		{name: "api root is not the ui", method: http.MethodGet, path: "/api", key: testKey, wantStatus: http.StatusNotFound},
		{name: "ui root", method: http.MethodGet, path: "/", wantStatus: http.StatusOK, wantBody: "ui:/"},
		{name: "ui deep link", method: http.MethodGet, path: "/search", wantStatus: http.StatusOK, wantBody: "ui:/search"},
		{name: "apifoo is a ui path", method: http.MethodGet, path: "/apifoo", wantStatus: http.StatusOK, wantBody: "ui:/apifoo"},
	}

	h := newTestRouter(t, io.Discard)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, tt.path, nil)
			if tt.key != "" {
				req.Header.Set("X-Api-Key", tt.key)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d (body %q)", rec.Code, tt.wantStatus, rec.Body.String())
			}
			if tt.wantBody != "" && !strings.Contains(rec.Body.String(), tt.wantBody) {
				t.Errorf("body = %q, want containing %q", rec.Body.String(), tt.wantBody)
			}
		})
	}
}

func TestErrorResponsesAreJSON(t *testing.T) {
	h := newTestRouter(t, io.Discard)
	req := httptest.NewRequest(http.MethodGet, "/api/nope", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q", ct)
	}
	var body struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Error == "" {
		t.Errorf("body %q is not {\"error\": ...}: %v", rec.Body.String(), err)
	}
}

func TestRequestLogOmitsQueryString(t *testing.T) {
	var logs strings.Builder
	h := newTestRouter(t, &logs)
	req := httptest.NewRequest(http.MethodGet, "/api/health?apikey=test.key.leak.0001", nil)
	h.ServeHTTP(httptest.NewRecorder(), req)

	out := logs.String()
	if !strings.Contains(out, "path=/api/health") {
		t.Errorf("request was not logged: %q", out)
	}
	if strings.Contains(out, "leak") {
		t.Errorf("log contains the query string: %q", out)
	}
}

func TestAuthFailuresAreLoggedAsWarnings(t *testing.T) {
	var logs strings.Builder
	h := newTestRouter(t, &logs)
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/nope", nil))

	if !strings.Contains(logs.String(), "level=WARN") || !strings.Contains(logs.String(), "status=401") {
		t.Errorf("401 not logged as a warning: %q", logs.String())
	}
}

func TestRecoverer(t *testing.T) {
	var logs strings.Builder
	h := NewRouter(Deps{
		Logger: slog.New(slog.NewTextHandler(&logs, nil)),
		APIKey: testKey,
		UI: http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			panic("boom")
		}),
	})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", rec.Code)
	}
	if !strings.Contains(logs.String(), "boom") {
		t.Errorf("panic was not logged: %q", logs.String())
	}
}
