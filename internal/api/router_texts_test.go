package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"downstream/internal/store"
)

const (
	// docs/api.md "Conventions": a 500 says "Something went wrong in
	// Downstream. The log has the details." (M5).
	wantMsgInternal = "Something went wrong in Downstream. The log has the details."
	// M5 T10: the 404 of a path that is not an API route.
	wantMsgNoSuchRoute = "There is no such API route."
	// M5 T10: the 404 of an unknown id that no handler names more precisely.
	wantMsgGone = "This no longer exists. Reload and try again."
)

// recordedError returns the status and the "error" message of a recorded
// response.
func recordedError(t *testing.T, rec *httptest.ResponseRecorder) (int, string) {
	t.Helper()
	res := rec.Result()
	body, err := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if err != nil {
		t.Fatalf("read recorded body: %v", err)
	}
	if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type = %q, want application/json (body %q)", ct, body)
	}
	var obj map[string]any
	if err := json.Unmarshal(body, &obj); err != nil || obj == nil {
		t.Fatalf("body is not a JSON object: %v: %s", err, body)
	}
	assertKeys(t, "error body", obj, "error")
	msg, ok := obj["error"].(string)
	if !ok {
		t.Fatalf("error = %#v, want a string", obj["error"])
	}
	return res.StatusCode, msg
}

func discardLogger() *slog.Logger { return slog.New(slog.DiscardHandler) }

// docs/api.md "Conventions": errors carry a plain-language message the UI
// shows as is. An unknown /api path with a valid key is 404 with a sentence,
// not chi's bare "not found"; without a key it stays 401, so callers cannot
// probe which routes exist.
func TestUnknownAPIRouteText(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	tests := []struct {
		name   string
		method string
		path   string
	}{
		{name: "unknown top-level route", method: http.MethodGet, path: "/api/no-such-route"},
		{name: "unknown sub-route", method: http.MethodGet, path: "/api/queue/abc/def"},
		{name: "unknown route with POST", method: http.MethodPost, path: "/api/no-such-route"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			msg := env.send(t, tt.method, tt.path, nil).wantError(t, http.StatusNotFound)
			if msg != wantMsgNoSuchRoute {
				t.Errorf("message = %q, want %q", msg, wantMsgNoSuchRoute)
			}
		})
	}
	t.Run("without a key stays 401", func(t *testing.T) {
		env.do(t, http.MethodGet, "/api/no-such-route", nil, map[string]string{"X-Api-Key": ""}).
			wantError(t, http.StatusUnauthorized)
	})
}

// docs/api.md "Conventions": a 500 says "Something went wrong in Downstream.
// The log has the details." That includes a handler panic caught by
// recoverPanics.
func TestRecoverPanicsText(t *testing.T) {
	tests := []struct {
		name  string
		value any
	}{
		{name: "string panic", value: "boom"},
		{name: "error panic", value: errors.New("boom")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := recoverPanics(discardLogger())(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				panic(tt.value)
			}))
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/queue", nil))
			status, msg := recordedError(t, rec)
			if status != http.StatusInternalServerError {
				t.Errorf("status = %d, want 500", status)
			}
			if msg != wantMsgInternal {
				t.Errorf("message = %q, want %q", msg, wantMsgInternal)
			}
		})
	}
}

// docs/api.md "Conventions": a 404 for an unknown id says what is gone, not
// a bare "not found". (*handlers).fail is the fallback for routes that do
// not name the resource; its store.ErrNotFound text is generic but still a
// sentence with a next step. The 500 fallback keeps msgInternal.
func TestFailFallbackTexts(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantMsg    string
	}{
		{name: "bare store.ErrNotFound", err: store.ErrNotFound, wantStatus: http.StatusNotFound, wantMsg: wantMsgGone},
		{name: "wrapped store.ErrNotFound", err: fmt.Errorf("read job j1: %w", store.ErrNotFound), wantStatus: http.StatusNotFound, wantMsg: wantMsgGone},
		{name: "twice wrapped store.ErrNotFound", err: fmt.Errorf("outer: %w", fmt.Errorf("inner: %w", store.ErrNotFound)), wantStatus: http.StatusNotFound, wantMsg: wantMsgGone},
		{name: "unexpected error", err: errors.New("disk on fire"), wantStatus: http.StatusInternalServerError, wantMsg: wantMsgInternal},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := &handlers{log: discardLogger()}
			rec := httptest.NewRecorder()
			h.fail(rec, httptest.NewRequest(http.MethodGet, "/api/jobs/j1", nil), tt.err)
			status, msg := recordedError(t, rec)
			if status != tt.wantStatus {
				t.Errorf("status = %d, want %d", status, tt.wantStatus)
			}
			if msg != tt.wantMsg {
				t.Errorf("message = %q, want %q", msg, tt.wantMsg)
			}
		})
	}
}
