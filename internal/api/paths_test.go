package api

// Tests for GET and PUT /api/settings/paths (M5 T2). docs/api.md "Settings":
// Paths = {incomplete, completed, watch} with PathInfo = {path, freeBytes
// (number or null), writable}; watch is null when the watch folder is off.
// PathsInput = {incomplete, completed, watch (string or null)}.

import (
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"

	"downstream/internal/store"
)

// msgMoveIncomplete is the exact 409 message of docs/api.md "Settings".
const msgMoveIncomplete = "Finish or remove the jobs in the queue before you move the incomplete folder."

// checkPathInfo checks the shape of a PathInfo and its path. freeBytes must
// be a positive number when wantFree is set (on Linux), null when wantNull.
func checkPathInfo(t *testing.T, what string, m map[string]any, wantPath string, wantFree, wantNull bool) {
	t.Helper()
	assertKeys(t, what, m, "path", "freeBytes", "writable")
	if got := str(t, what, m, "path"); got != wantPath {
		t.Errorf("%s.path = %q, want %q", what, got, wantPath)
	}
	boolean(t, what, m, "writable")
	switch {
	case wantNull:
		assertNull(t, what, m, "freeBytes")
	case wantFree:
		if !isNull(m, "freeBytes") {
			if n := num(t, what, m, "freeBytes"); n <= 0 {
				t.Errorf("%s.freeBytes = %v, want > 0 for an existing folder", what, n)
			}
		} else if runtime.GOOS == "linux" {
			t.Errorf("%s.freeBytes is null, want a number for an existing folder on Linux", what)
		}
	}
}

// pathsOf returns the decoded Paths body of a response after checking its
// shape. watch is nil when the response says null.
func pathsOf(t *testing.T, res response) (incomplete, completed, watch map[string]any) {
	t.Helper()
	obj := res.object(t)
	assertKeys(t, "Paths", obj, "incomplete", "completed", "watch")
	var ok bool
	if incomplete, ok = obj["incomplete"].(map[string]any); !ok {
		t.Fatalf("Paths.incomplete = %#v, want an object", obj["incomplete"])
	}
	if completed, ok = obj["completed"].(map[string]any); !ok {
		t.Fatalf("Paths.completed = %#v, want an object", obj["completed"])
	}
	if !isNull(obj, "watch") {
		if watch, ok = obj["watch"].(map[string]any); !ok {
			t.Fatalf("Paths.watch = %#v, want an object or null", obj["watch"])
		}
	}
	return incomplete, completed, watch
}

func (e *testEnv) putPaths(t *testing.T, body any) response {
	t.Helper()
	return e.send(t, http.MethodPut, "/api/settings/paths", body)
}

func (e *testEnv) storedPaths(t *testing.T) store.Paths {
	t.Helper()
	p, err := e.st.Paths(t.Context())
	if err != nil {
		t.Fatalf("store.Paths: %v", err)
	}
	return p
}

func dirExists(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.IsDir()
}

func mkdirs(t *testing.T, dirs ...string) {
	t.Helper()
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o750); err != nil {
			t.Fatalf("create %s: %v", d, err)
		}
	}
}

// docs/api.md: GET returns each folder with freeBytes and writable.
func TestGetPaths(t *testing.T) {
	t.Run("existing folders have free space and are writable; watch is null", func(t *testing.T) {
		env := newEnv(t, envOpts{})
		mkdirs(t, env.paths.Incomplete, env.paths.Completed)
		inc, comp, watch := pathsOf(t, env.get(t, "/api/settings/paths").want(t, http.StatusOK))
		checkPathInfo(t, "incomplete", inc, env.paths.Incomplete, true, false)
		checkPathInfo(t, "completed", comp, env.paths.Completed, true, false)
		if !boolean(t, "incomplete", inc, "writable") || !boolean(t, "completed", comp, "writable") {
			t.Error("writable = false for existing folders in a temp dir")
		}
		if watch != nil {
			t.Errorf("watch = %v, want null while the watch folder is off", watch)
		}
	})

	t.Run("stored watch folder is reported", func(t *testing.T) {
		env := newEnv(t, envOpts{})
		watchDir := filepath.Join(env.root, "watch")
		mkdirs(t, env.paths.Completed, watchDir)
		if err := env.st.SetPaths(t.Context(), store.Paths{Incomplete: env.paths.Incomplete, Completed: env.paths.Completed, Watch: watchDir}); err != nil {
			t.Fatalf("store.SetPaths: %v", err)
		}
		_, _, watch := pathsOf(t, env.get(t, "/api/settings/paths").want(t, http.StatusOK))
		if watch == nil {
			t.Fatal("watch = null, want the stored watch folder")
		}
		checkPathInfo(t, "watch", watch, watchDir, true, false)
		if !boolean(t, "watch", watch, "writable") {
			t.Error("watch.writable = false for an existing folder in a temp dir")
		}
	})

	// PathInfo.FreeBytes: unknown (null) for a folder that is missing. The
	// engine is not running, so it created nothing.
	t.Run("without a running engine and missing folders: freeBytes is null", func(t *testing.T) {
		env := newEnv(t, envOpts{notRunning: true})
		inc, comp, watch := pathsOf(t, env.get(t, "/api/settings/paths").want(t, http.StatusOK))
		checkPathInfo(t, "incomplete", inc, env.paths.Incomplete, false, true)
		checkPathInfo(t, "completed", comp, env.paths.Completed, false, true)
		if watch != nil {
			t.Errorf("watch = %v, want null", watch)
		}
		if dirExists(env.paths.Incomplete) || dirExists(env.paths.Completed) {
			t.Error("GET created a folder")
		}
	})

	// engine.Paths: defaults under DataDir for unset folders (the harness
	// uses <root>/data).
	t.Run("nothing stored: defaults under the data dir", func(t *testing.T) {
		env := newEnv(t, envOpts{notRunning: true})
		if err := env.st.SetPaths(t.Context(), store.Paths{}); err != nil {
			t.Fatalf("store.SetPaths: %v", err)
		}
		inc, comp, watch := pathsOf(t, env.get(t, "/api/settings/paths").want(t, http.StatusOK))
		checkPathInfo(t, "incomplete", inc, filepath.Join(env.root, "data", "incomplete"), false, true)
		checkPathInfo(t, "completed", comp, filepath.Join(env.root, "data", "complete"), false, true)
		if watch != nil {
			t.Errorf("watch = %v, want null", watch)
		}
	})
}

// docs/api.md: PUT takes absolute paths, creates missing folders and answers
// with the new Paths.
func TestPutPathsValid(t *testing.T) {
	t.Run("creates the folders, stores them and answers like GET", func(t *testing.T) {
		env := newEnv(t, envOpts{})
		base := filepath.Join(env.root, "new")
		want := store.Paths{
			Incomplete: filepath.Join(base, "incomplete"),
			Completed:  filepath.Join(base, "complete"),
			Watch:      filepath.Join(base, "watch"),
		}
		res := env.putPaths(t, map[string]any{"incomplete": want.Incomplete, "completed": want.Completed, "watch": want.Watch}).want(t, http.StatusOK)
		inc, comp, watch := pathsOf(t, res)
		checkPathInfo(t, "incomplete", inc, want.Incomplete, true, false)
		checkPathInfo(t, "completed", comp, want.Completed, true, false)
		if watch == nil {
			t.Fatal("watch = null, want the new watch folder")
		}
		checkPathInfo(t, "watch", watch, want.Watch, true, false)

		for _, d := range []string{want.Incomplete, want.Completed, want.Watch} {
			if !dirExists(d) {
				t.Errorf("%s was not created", d)
			}
		}
		if got := env.storedPaths(t); got != want {
			t.Errorf("stored paths = %+v, want %+v", got, want)
		}
		// The response equals a following GET.
		got := env.get(t, "/api/settings/paths").want(t, http.StatusOK).object(t)
		if !reflect.DeepEqual(noFreeBytes(got), noFreeBytes(res.object(t))) {
			t.Errorf("GET after PUT = %v, want the PUT response %v", got, res.object(t))
		}
	})

	t.Run("paths are cleaned", func(t *testing.T) {
		env := newEnv(t, envOpts{})
		res := env.putPaths(t, map[string]any{
			"incomplete": env.root + "/a/./incomplete/",
			"completed":  env.root + "/a//complete",
			"watch":      nil,
		}).want(t, http.StatusOK)
		inc, comp, _ := pathsOf(t, res)
		checkPathInfo(t, "incomplete", inc, filepath.Join(env.root, "a", "incomplete"), true, false)
		checkPathInfo(t, "completed", comp, filepath.Join(env.root, "a", "complete"), true, false)
		want := store.Paths{Incomplete: filepath.Join(env.root, "a", "incomplete"), Completed: filepath.Join(env.root, "a", "complete")}
		if got := env.storedPaths(t); got != want {
			t.Errorf("stored paths = %+v, want %+v", got, want)
		}
	})

	// docs/api.md: "a watch of null or '' turns the watch folder off".
	for _, tt := range []struct {
		name  string
		watch any
	}{
		{name: "watch null turns the watch folder off", watch: nil},
		{name: "watch empty string turns the watch folder off", watch: ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			env := newEnv(t, envOpts{})
			watchDir := filepath.Join(env.root, "watch")
			on := store.Paths{Incomplete: env.paths.Incomplete, Completed: env.paths.Completed, Watch: watchDir}
			env.putPaths(t, map[string]any{"incomplete": on.Incomplete, "completed": on.Completed, "watch": on.Watch}).want(t, http.StatusOK)
			if got := env.storedPaths(t); got != on {
				t.Fatalf("stored paths after turning watch on = %+v, want %+v", got, on)
			}

			res := env.putPaths(t, map[string]any{"incomplete": on.Incomplete, "completed": on.Completed, "watch": tt.watch}).want(t, http.StatusOK)
			_, _, watch := pathsOf(t, res)
			if watch != nil {
				t.Errorf("watch = %v, want null", watch)
			}
			if got := env.storedPaths(t); got.Watch != "" {
				t.Errorf("stored Watch = %q, want empty", got.Watch)
			}
			got := env.get(t, "/api/settings/paths").want(t, http.StatusOK).object(t)
			if !reflect.DeepEqual(noFreeBytes(got), noFreeBytes(res.object(t))) {
				t.Errorf("GET after PUT = %v, want the PUT response %v", got, res.object(t))
			}
		})
	}

	// engine.SetPaths: only incomplete is bound to an empty queue.
	t.Run("completed and watch change while a job is queued", func(t *testing.T) {
		env := newEnv(t, envOpts{})
		env.addJobs(t, 1)
		want := store.Paths{
			Incomplete: env.paths.Incomplete,
			Completed:  filepath.Join(env.root, "moved-complete"),
			Watch:      filepath.Join(env.root, "moved-watch"),
		}
		env.putPaths(t, map[string]any{"incomplete": want.Incomplete, "completed": want.Completed, "watch": want.Watch}).want(t, http.StatusOK)
		if got := env.storedPaths(t); got != want {
			t.Errorf("stored paths = %+v, want %+v", got, want)
		}
		if !dirExists(want.Completed) || !dirExists(want.Watch) {
			t.Error("completed and watch folders were not created")
		}
	})
}

// docs/api.md: invalid input is 400 with a plain message; nothing is stored
// or created.
func TestPutPathsInvalid(t *testing.T) {
	// body builds the request; canary folders must stay missing.
	tests := []struct {
		name string
		body func(root string, cur store.Paths) any
		// skipRoot skips the case when running as root.
		skipRoot bool
	}{
		{
			name: "incomplete missing",
			body: func(root string, cur store.Paths) any {
				return map[string]any{"completed": filepath.Join(root, "canary-complete"), "watch": nil}
			},
		},
		{
			name: "completed missing",
			body: func(root string, cur store.Paths) any {
				return map[string]any{"incomplete": filepath.Join(root, "canary-incomplete"), "watch": nil}
			},
		},
		{
			name: "incomplete empty",
			body: func(root string, cur store.Paths) any {
				return map[string]any{"incomplete": "", "completed": filepath.Join(root, "canary-complete"), "watch": nil}
			},
		},
		{
			name: "completed empty",
			body: func(root string, cur store.Paths) any {
				return map[string]any{"incomplete": filepath.Join(root, "canary-incomplete"), "completed": "", "watch": nil}
			},
		},
		{
			name: "relative incomplete",
			body: func(root string, cur store.Paths) any {
				return map[string]any{"incomplete": "downloads/incomplete", "completed": filepath.Join(root, "canary-complete"), "watch": nil}
			},
		},
		{
			name: "relative completed",
			body: func(root string, cur store.Paths) any {
				return map[string]any{"incomplete": filepath.Join(root, "canary-incomplete"), "completed": "complete", "watch": nil}
			},
		},
		{
			name: "relative watch",
			body: func(root string, cur store.Paths) any {
				return map[string]any{"incomplete": filepath.Join(root, "canary-incomplete"), "completed": filepath.Join(root, "canary-complete"), "watch": "watch"}
			},
		},
		{
			name: "dot-dot element in incomplete",
			body: func(root string, cur store.Paths) any {
				return map[string]any{"incomplete": root + "/x/../canary-incomplete", "completed": filepath.Join(root, "canary-complete"), "watch": nil}
			},
		},
		{
			name: "dot-dot element in completed",
			body: func(root string, cur store.Paths) any {
				return map[string]any{"incomplete": filepath.Join(root, "canary-incomplete"), "completed": root + "/x/../canary-complete", "watch": nil}
			},
		},
		{
			name: "dot-dot element in watch",
			body: func(root string, cur store.Paths) any {
				return map[string]any{"incomplete": filepath.Join(root, "canary-incomplete"), "completed": filepath.Join(root, "canary-complete"), "watch": root + "/x/../canary-watch"}
			},
		},
		{
			name: "incomplete equals completed",
			body: func(root string, cur store.Paths) any {
				same := filepath.Join(root, "canary-same")
				return map[string]any{"incomplete": same, "completed": same, "watch": nil}
			},
		},
		{
			name: "regular file as completed",
			body: func(root string, cur store.Paths) any {
				f := filepath.Join(root, "a-file")
				if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
					panic("api tests: write " + f + ": " + err.Error())
				}
				return map[string]any{"incomplete": filepath.Join(root, "canary-incomplete"), "completed": f, "watch": nil}
			},
		},
		{
			name: "folder without write permission as completed",
			body: func(root string, cur store.Paths) any {
				ro := filepath.Join(root, "ro")
				if err := os.MkdirAll(ro, 0o500); err != nil { //nolint:gosec // the test needs a folder that is not writable
					panic("api tests: create " + ro + ": " + err.Error())
				}
				return map[string]any{"incomplete": filepath.Join(root, "canary-incomplete"), "completed": ro, "watch": nil}
			},
			skipRoot: true,
		},
		{
			name: "incomplete is a number",
			body: func(root string, cur store.Paths) any {
				return `{"incomplete": 5, "completed": "` + filepath.Join(root, "canary-complete") + `", "watch": null}`
			},
		},
		{
			name: "watch is a number",
			body: func(root string, cur store.Paths) any {
				return `{"incomplete": "` + filepath.Join(root, "canary-incomplete") + `", "completed": "` + filepath.Join(root, "canary-complete") + `", "watch": 7}`
			},
		},
		{name: "invalid JSON", body: func(string, store.Paths) any { return `{"incomplete": ` }},
		{name: "not an object", body: func(string, store.Paths) any { return `["/a","/b"]` }},
		{name: "empty body", body: func(string, store.Paths) any { return "" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.skipRoot && os.Geteuid() == 0 {
				t.Skip("running as root: permission bits do not stop it from writing")
			}
			env := newEnv(t, envOpts{})
			body := tt.body(env.root, env.paths)
			env.putPaths(t, body).wantError(t, http.StatusBadRequest)

			if got := env.storedPaths(t); got != env.paths {
				t.Errorf("stored paths = %+v, want %+v (unchanged)", got, env.paths)
			}
			for _, canary := range []string{"canary-incomplete", "canary-complete", "canary-watch", "canary-same", "x"} {
				if dirExists(filepath.Join(env.root, canary)) {
					t.Errorf("PUT created %s although it answered 400", canary)
				}
			}
			// GET still shows the old folders.
			inc, comp, watch := pathsOf(t, env.get(t, "/api/settings/paths").want(t, http.StatusOK))
			if got := str(t, "incomplete", inc, "path"); got != env.paths.Incomplete {
				t.Errorf("incomplete.path = %q, want %q", got, env.paths.Incomplete)
			}
			if got := str(t, "completed", comp, "path"); got != env.paths.Completed {
				t.Errorf("completed.path = %q, want %q", got, env.paths.Completed)
			}
			if watch != nil {
				t.Errorf("watch = %v, want null", watch)
			}
		})
	}
}

// docs/api.md: "incomplete can only change while the queue is empty: 409
// ..." with the exact message.
func TestPutPathsIncompleteWithQueuedJob(t *testing.T) {
	t.Run("moving incomplete is 409 and changes nothing", func(t *testing.T) {
		env := newEnv(t, envOpts{})
		env.addJobs(t, 1)
		moved := store.Paths{
			Incomplete: filepath.Join(env.root, "moved-incomplete"),
			Completed:  filepath.Join(env.root, "moved-complete"),
			Watch:      filepath.Join(env.root, "moved-watch"),
		}
		msg := env.putPaths(t, map[string]any{"incomplete": moved.Incomplete, "completed": moved.Completed, "watch": moved.Watch}).wantError(t, http.StatusConflict)
		if msg != msgMoveIncomplete {
			t.Errorf("message = %q, want %q", msg, msgMoveIncomplete)
		}
		if got := env.storedPaths(t); got != env.paths {
			t.Errorf("stored paths = %+v, want %+v (unchanged)", got, env.paths)
		}
		for _, d := range []string{moved.Incomplete, moved.Completed, moved.Watch} {
			if dirExists(d) {
				t.Errorf("PUT created %s although it answered 409", d)
			}
		}
		if ids := env.queueIDs(t); len(ids) != 1 {
			t.Errorf("queue = %v, want the one job to stay", ids)
		}
	})

	t.Run("the same incomplete folder is no move", func(t *testing.T) {
		env := newEnv(t, envOpts{})
		env.addJobs(t, 2)
		want := store.Paths{Incomplete: env.paths.Incomplete, Completed: filepath.Join(env.root, "moved-complete")}
		env.putPaths(t, map[string]any{"incomplete": want.Incomplete, "completed": want.Completed, "watch": nil}).want(t, http.StatusOK)
		if got := env.storedPaths(t); got != want {
			t.Errorf("stored paths = %+v, want %+v", got, want)
		}
	})

	t.Run("an empty queue allows moving incomplete", func(t *testing.T) {
		env := newEnv(t, envOpts{})
		want := store.Paths{Incomplete: filepath.Join(env.root, "moved-incomplete"), Completed: env.paths.Completed}
		env.putPaths(t, map[string]any{"incomplete": want.Incomplete, "completed": want.Completed, "watch": nil}).want(t, http.StatusOK)
		if got := env.storedPaths(t); got != want {
			t.Errorf("stored paths = %+v, want %+v", got, want)
		}
	})
}

// handlers.go "Error mapping": engine.ErrNotRunning is 503; docs/api.md
// "503 while the engine is starting or stopping" for the settings routes.
func TestPutPathsEngineNotRunning(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	dir := filepath.Join(env.root, "new-complete")
	env.putPaths(t, map[string]any{"incomplete": env.paths.Incomplete, "completed": dir, "watch": nil}).wantError(t, http.StatusServiceUnavailable)
	if got := env.storedPaths(t); got != env.paths {
		t.Errorf("stored paths = %+v, want %+v (a refused command must not store anything)", got, env.paths)
	}
	if dirExists(dir) {
		t.Error("PUT created a folder although the engine is not running")
	}
}

// noFreeBytes keeps only whether freeBytes is known in a Paths object: it is
// a live statfs value that changes between two calls.
func noFreeBytes(paths map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range paths {
		info, ok := v.(map[string]any)
		if !ok {
			out[k] = v
			continue
		}
		c := map[string]any{}
		for ik, iv := range info {
			c[ik] = iv
		}
		if c["freeBytes"] != nil {
			c["freeBytes"] = "known"
		}
		out[k] = c
	}
	return out
}
