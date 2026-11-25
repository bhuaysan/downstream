package api

// Tests for GET /api/tools (docs/api.md, "Health and status": ToolStatus;
// web/src/api/types.ts ToolStatus).

import (
	"net/http"
	"testing"

	"downstream/internal/postproc"
)

var toolKeys = []string{"name", "available", "path", "version", "message"}

// wantNullableString checks that key is null when want is "" and the string
// want otherwise (types.ts: path, version and message are string | null).
func wantNullableString(t *testing.T, what string, m map[string]any, key, want string) {
	t.Helper()
	if want == "" {
		assertNull(t, what, m, key)
		return
	}
	if got := str(t, what, m, key); got != want {
		t.Errorf("%s.%s = %q, want %q", what, key, got, want)
	}
}

// docs/api.md "Health and status": GET /api/tools returns the ToolStatus of
// par2, unrar and 7z, in that order, with path, version and message null
// when empty.
func TestGetTools(t *testing.T) {
	tools := []postproc.ToolStatus{
		{Name: postproc.ToolPar2, Available: true, Path: "/usr/bin/par2", Version: "par2cmdline version 0.8.1"},
		{
			Name:    postproc.ToolUnrar,
			Message: "unrar is not installed. Jobs with rar archives fail at the extract step.",
		},
		{Name: postproc.ToolSevenZip, Available: true, Path: "/usr/bin/7z", Version: "7-Zip 23.01"},
	}
	env := newEnv(t, envOpts{notRunning: true, tools: tools})

	arr := env.get(t, "/api/tools").want(t, http.StatusOK).array(t)
	if len(arr) != len(tools) {
		t.Fatalf("%d tools, want %d: %v", len(arr), len(tools), arr)
	}
	for i, want := range tools {
		what := "tools[" + string(want.Name) + "]"
		obj, ok := arr[i].(map[string]any)
		if !ok {
			t.Fatalf("tools[%d] = %#v, want an object", i, arr[i])
		}
		assertKeys(t, what, obj, toolKeys...)
		if got := str(t, what, obj, "name"); got != string(want.Name) {
			t.Errorf("tools[%d].name = %q, want %q (order: par2, unrar, 7z)", i, got, want.Name)
		}
		if got := boolean(t, what, obj, "available"); got != want.Available {
			t.Errorf("%s.available = %v, want %v", what, got, want.Available)
		}
		wantNullableString(t, what, obj, "path", want.Path)
		wantNullableString(t, what, obj, "version", want.Version)
		wantNullableString(t, what, obj, "message", want.Message)
	}
}

// The names on the wire are the postproc.ToolName values.
func TestGetToolsNames(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true, tools: []postproc.ToolStatus{
		{Name: postproc.ToolPar2}, {Name: postproc.ToolUnrar}, {Name: postproc.ToolSevenZip},
	}})
	arr := env.get(t, "/api/tools").want(t, http.StatusOK).array(t)
	want := []string{"par2", "unrar", "7z"}
	if len(arr) != len(want) {
		t.Fatalf("%d tools, want %d", len(arr), len(want))
	}
	for i, w := range want {
		obj, _ := arr[i].(map[string]any)
		if got, _ := obj["name"].(string); got != w {
			t.Errorf("tools[%d].name = %q, want %q", i, got, w)
		}
	}
}

// docs/api.md "Conventions": a list is an array, never null. Deps.Tools nil
// (nothing discovered) gives 200 and [].
func TestGetToolsNone(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	res := env.get(t, "/api/tools").want(t, http.StatusOK)
	if arr := res.array(t); len(arr) != 0 {
		t.Errorf("tools = %v, want []", arr)
	}
	if string(res.Body) != "[]" && string(res.Body) != "[]\n" {
		t.Errorf("body = %q, want []", res.Body)
	}
}

// The tools do not need the engine, and the answer does not depend on it.
func TestGetToolsWithRunningEngine(t *testing.T) {
	env := newEnv(t, envOpts{tools: []postproc.ToolStatus{
		{Name: postproc.ToolPar2, Available: true, Path: "/usr/bin/par2", Version: "v"},
	}})
	if arr := env.get(t, "/api/tools").want(t, http.StatusOK).array(t); len(arr) != 1 {
		t.Errorf("%d tools, want 1", len(arr))
	}
}

// docs/api.md "Conventions": every route except GET /api/health needs the
// API key.
func TestGetToolsRequiresAPIKey(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	for name, key := range map[string]string{"no key": "", "wrong key": "test.key.api.0002"} {
		t.Run(name, func(t *testing.T) {
			env.do(t, http.MethodGet, "/api/tools", nil, map[string]string{"X-Api-Key": key}).
				wantError(t, http.StatusUnauthorized)
		})
	}
}
