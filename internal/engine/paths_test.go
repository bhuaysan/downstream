package engine_test

// Tests for runtime download-folder settings (M5 T2): Engine.Paths and
// Engine.SetPaths, their doc comments in paths.go and the "/api/settings/paths"
// bullet of docs/api.md "Settings".

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sync"
	"testing"
	"time"

	"downstream/internal/engine"
	"downstream/internal/nntp/nntptest"
	"downstream/internal/store"
)

const (
	// ptInterval is the watch folder scan interval of these tests.
	ptInterval = 50 * time.Millisecond
	// ptQuiet is how long a test watches that a folder is NOT scanned: many
	// intervals, so a scan that still happened would have taken the file
	// (a file is taken after two scans in a row).
	ptQuiet = 12 * ptInterval
)

// ptSet calls SetPaths through e2eDo, so a call that races with the start of
// Run is retried while it answers ErrNotRunning.
func ptSet(t *testing.T, r *e2eRun, p store.Paths) (engine.PathsInfo, error) {
	t.Helper()
	var info engine.PathsInfo
	err := e2eDo(t, r, func() error {
		var err error
		info, err = r.eng.SetPaths(t.Context(), p)
		return err
	})
	return info, err
}

// ptMustSet is ptSet that fails the test on an error.
func ptMustSet(t *testing.T, r *e2eRun, p store.Paths) engine.PathsInfo {
	t.Helper()
	info, err := ptSet(t, r, p)
	if err != nil {
		t.Fatalf("SetPaths(%+v): %v", p, err)
	}
	return info
}

func ptStored(t *testing.T, env *e2eEnv) store.Paths {
	t.Helper()
	p, err := env.st.Paths(t.Context())
	if err != nil {
		t.Fatalf("store.Paths: %v", err)
	}
	return p
}

// ptEnginePaths returns Engine.Paths.
func ptEnginePaths(t *testing.T, eng *engine.Engine) engine.PathsInfo {
	t.Helper()
	info, err := eng.Paths(t.Context())
	if err != nil {
		t.Fatalf("Paths: %v", err)
	}
	return info
}

// ptCheckInfo fails unless info holds exactly the folders of want, with a
// nil Watch for an empty want.Watch.
func ptCheckInfo(t *testing.T, what string, info engine.PathsInfo, want store.Paths) {
	t.Helper()
	if info.Incomplete.Path != want.Incomplete {
		t.Errorf("%s: Incomplete.Path = %q, want %q", what, info.Incomplete.Path, want.Incomplete)
	}
	if info.Completed.Path != want.Completed {
		t.Errorf("%s: Completed.Path = %q, want %q", what, info.Completed.Path, want.Completed)
	}
	switch {
	case want.Watch == "" && info.Watch != nil:
		t.Errorf("%s: Watch = %+v, want nil (watch folder off)", what, *info.Watch)
	case want.Watch != "" && info.Watch == nil:
		t.Errorf("%s: Watch = nil, want %q", what, want.Watch)
	case want.Watch != "" && info.Watch.Path != want.Watch:
		t.Errorf("%s: Watch.Path = %q, want %q", what, info.Watch.Path, want.Watch)
	}
}

// ptCheckUsable fails unless the folder exists with free space and can be
// written. FreeBytes is only known on Linux (PathInfo doc).
func ptCheckUsable(t *testing.T, what string, pi engine.PathInfo) {
	t.Helper()
	if !pi.Writable {
		t.Errorf("%s: Writable = false for an existing folder in a temp dir", what)
	}
	if runtime.GOOS == "linux" && pi.FreeBytes <= 0 {
		t.Errorf("%s: FreeBytes = %d, want > 0 for an existing folder on Linux", what, pi.FreeBytes)
	}
}

func ptIsDir(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.IsDir()
}

// ptWantUnchanged fails unless the stored paths and Engine.Paths still show
// want.
func ptWantUnchanged(t *testing.T, env *e2eEnv, eng *engine.Engine, want store.Paths) {
	t.Helper()
	if got := ptStored(t, env); got != want {
		t.Errorf("stored paths = %+v, want %+v (unchanged)", got, want)
	}
	ptCheckInfo(t, "Paths after a refused SetPaths", ptEnginePaths(t, eng), want)
}

// ptNZB is a small NZB for jobs that are only queued (no server).
func ptNZB(t *testing.T, name string, seed uint64) []byte {
	t.Helper()
	return e2eNZB(t, "", e2eNewFile(name+".bin", 1_000, 10_000, seed))
}

// paths.go Paths: the stored paths with the defaults under DataDir for unset
// incomplete and completed folders; reads the store, so it works without a
// running engine; it creates nothing.
func TestPathsDefaults(t *testing.T) {
	t.Run("nothing stored: defaults under DataDir, nothing created", func(t *testing.T) {
		env := e2eNewEnv(t)
		if err := env.st.SetPaths(t.Context(), store.Paths{}); err != nil {
			t.Fatalf("clear paths: %v", err)
		}
		eng := env.newEngine(nil)

		info := ptEnginePaths(t, eng)
		ptCheckInfo(t, "defaults", info, store.Paths{
			Incomplete: filepath.Join(env.dataDir, "incomplete"),
			Completed:  filepath.Join(env.dataDir, "complete"),
		})
		// PathInfo.FreeBytes: -1 when the folder is missing.
		if info.Incomplete.FreeBytes != -1 || info.Completed.FreeBytes != -1 {
			t.Errorf("FreeBytes of missing folders = %d and %d, want -1 (unknown)", info.Incomplete.FreeBytes, info.Completed.FreeBytes)
		}
		for _, dir := range []string{info.Incomplete.Path, info.Completed.Path} {
			if e2eExists(dir) {
				t.Errorf("Paths created %s, want nothing created", dir)
			}
		}
		if got := ptStored(t, env); got != (store.Paths{}) {
			t.Errorf("Paths wrote %+v to the store, want nothing", got)
		}
	})

	t.Run("existing default folders have free space and are writable", func(t *testing.T) {
		env := e2eNewEnv(t)
		if err := env.st.SetPaths(t.Context(), store.Paths{}); err != nil {
			t.Fatalf("clear paths: %v", err)
		}
		inc, comp := filepath.Join(env.dataDir, "incomplete"), filepath.Join(env.dataDir, "complete")
		for _, d := range []string{inc, comp} {
			if err := os.MkdirAll(d, 0o750); err != nil {
				t.Fatalf("create %s: %v", d, err)
			}
		}
		info := ptEnginePaths(t, env.newEngine(nil))
		ptCheckInfo(t, "defaults", info, store.Paths{Incomplete: inc, Completed: comp})
		ptCheckUsable(t, "Incomplete", info.Incomplete)
		ptCheckUsable(t, "Completed", info.Completed)
	})

	t.Run("stored paths win over the defaults; watch off is nil", func(t *testing.T) {
		env := e2eNewEnv(t)
		for _, d := range []string{env.paths.Incomplete, env.paths.Completed} {
			if err := os.MkdirAll(d, 0o750); err != nil {
				t.Fatalf("create %s: %v", d, err)
			}
		}
		info := ptEnginePaths(t, env.newEngine(nil))
		ptCheckInfo(t, "stored", info, env.paths)
		ptCheckUsable(t, "Incomplete", info.Incomplete)
		ptCheckUsable(t, "Completed", info.Completed)
		if info.Watch != nil {
			t.Errorf("Watch = %+v, want nil", *info.Watch)
		}
	})

	t.Run("stored watch folder is reported with its free space", func(t *testing.T) {
		env := e2eNewEnv(t)
		dir := env.enableWatch(t)
		info := ptEnginePaths(t, env.newEngine(nil))
		ptCheckInfo(t, "stored", info, env.paths)
		if info.Watch == nil {
			t.Fatalf("Watch = nil, want %q", dir)
		}
		ptCheckUsable(t, "Watch", *info.Watch)
	})

	t.Run("works while the engine runs", func(t *testing.T) {
		env := e2eNewEnv(t)
		r := env.start(t)
		r.waitRunning(t)
		info := ptEnginePaths(t, r.eng)
		ptCheckInfo(t, "running", info, env.paths)
		// loadPaths creates the incomplete folder at Run.
		ptCheckUsable(t, "Incomplete", info.Incomplete)
	})
}

// paths.go SetPaths: "ErrNotRunning before Run or after it returned."
func TestSetPathsNotRunning(t *testing.T) {
	valid := func(env *e2eEnv) store.Paths {
		return store.Paths{Incomplete: env.paths.Incomplete, Completed: filepath.Join(env.root, "other-complete")}
	}

	t.Run("before Run", func(t *testing.T) {
		env := e2eNewEnv(t)
		eng := env.newEngine(nil)
		_, err := eng.SetPaths(t.Context(), valid(env))
		if !errors.Is(err, engine.ErrNotRunning) {
			t.Fatalf("SetPaths before Run = %v, want ErrNotRunning", err)
		}
		if got := ptStored(t, env); got != env.paths {
			t.Errorf("stored paths = %+v, want %+v (unchanged)", got, env.paths)
		}
		if e2eExists(filepath.Join(env.root, "other-complete")) {
			t.Error("SetPaths created a folder although the engine is not running")
		}
	})

	t.Run("after Run returned", func(t *testing.T) {
		env := e2eNewEnv(t)
		r := env.start(t)
		r.waitRunning(t)
		r.stop(t)
		_, err := r.eng.SetPaths(t.Context(), valid(env))
		if !errors.Is(err, engine.ErrNotRunning) {
			t.Fatalf("SetPaths after Run returned = %v, want ErrNotRunning", err)
		}
		if got := ptStored(t, env); got != env.paths {
			t.Errorf("stored paths = %+v, want %+v (unchanged)", got, env.paths)
		}
	})
}

// paths.go SetPaths: "Every path must be absolute and must not contain a
// '..' element (*PathError otherwise)... Incomplete and completed must
// differ. A folder that exists but is not a directory, cannot be created or
// is not writable is a *PathError too. Nothing is created or stored when any
// check fails."
func TestSetPathsInvalid(t *testing.T) {
	const either = "either" // incomplete or completed: the doc does not say which one is blamed

	tests := []struct {
		name string
		// setup prepares the file system under root.
		setup func(t *testing.T, root string)
		// paths returns the request. cur is the current store content; the
		// folders "canary-complete" and "canary-watch" under root are valid
		// and missing, so a SetPaths that creates before it validates leaves
		// a trace there.
		paths     func(root string, cur store.Paths) store.Paths
		wantField string
		skipRoot  bool
	}{
		{
			name: "relative incomplete",
			paths: func(root string, cur store.Paths) store.Paths {
				return ptWith(root, cur, "incomplete", "rel/incomplete")
			},
			wantField: "incomplete",
		},
		{
			name:      "relative completed",
			paths:     func(root string, cur store.Paths) store.Paths { return ptWith(root, cur, "completed", "rel/complete") },
			wantField: "completed",
		},
		{
			name:      "relative watch",
			paths:     func(root string, cur store.Paths) store.Paths { return ptWith(root, cur, "watch", "rel/watch") },
			wantField: "watch",
		},
		{
			// An empty folder is not absolute either.
			name:      "empty incomplete",
			paths:     func(root string, cur store.Paths) store.Paths { return ptWith(root, cur, "incomplete", "") },
			wantField: "incomplete",
		},
		{
			name:      "empty completed",
			paths:     func(root string, cur store.Paths) store.Paths { return ptWith(root, cur, "completed", "") },
			wantField: "completed",
		},
		{
			// filepath.Join would clean the element away; build the string by hand.
			name: "dot-dot element in incomplete",
			paths: func(root string, cur store.Paths) store.Paths {
				return ptWith(root, cur, "incomplete", root+"/x/../incomplete2")
			},
			wantField: "incomplete",
		},
		{
			name: "dot-dot element in completed",
			paths: func(root string, cur store.Paths) store.Paths {
				return ptWith(root, cur, "completed", root+"/x/../complete2")
			},
			wantField: "completed",
		},
		{
			name: "dot-dot element in watch",
			paths: func(root string, cur store.Paths) store.Paths {
				return ptWith(root, cur, "watch", root+"/x/../watch2")
			},
			wantField: "watch",
		},
		{
			name: "dot-dot as the last element",
			paths: func(root string, cur store.Paths) store.Paths {
				return ptWith(root, cur, "completed", root+"/complete2/..")
			},
			wantField: "completed",
		},
		{
			name: "incomplete equals completed",
			paths: func(root string, cur store.Paths) store.Paths {
				p := ptWith(root, cur, "incomplete", filepath.Join(root, "same"))
				p.Completed = filepath.Join(root, "same")
				return p
			},
			wantField: either,
		},
		{
			// Paths are compared after cleaning ("stored cleaned").
			name: "incomplete equals completed after cleaning",
			paths: func(root string, cur store.Paths) store.Paths {
				p := ptWith(root, cur, "incomplete", filepath.Join(root, "same"))
				p.Completed = filepath.Join(root, "same") + "/./"
				return p
			},
			wantField: either,
		},
		{
			name: "completed equals the current incomplete",
			paths: func(root string, cur store.Paths) store.Paths {
				p := ptWith(root, cur, "completed", cur.Incomplete)
				return p
			},
			wantField: either,
		},
		{
			name:  "existing regular file as incomplete",
			setup: ptRegularFile,
			paths: func(root string, cur store.Paths) store.Paths {
				return ptWith(root, cur, "incomplete", filepath.Join(root, "a-file"))
			},
			wantField: "incomplete",
		},
		{
			name:  "existing regular file as completed",
			setup: ptRegularFile,
			paths: func(root string, cur store.Paths) store.Paths {
				return ptWith(root, cur, "completed", filepath.Join(root, "a-file"))
			},
			wantField: "completed",
		},
		{
			name:  "existing regular file as watch",
			setup: ptRegularFile,
			paths: func(root string, cur store.Paths) store.Paths {
				return ptWith(root, cur, "watch", filepath.Join(root, "a-file"))
			},
			wantField: "watch",
		},
		{
			// MkdirAll cannot create a folder below a file.
			name:  "folder below a regular file cannot be created",
			setup: ptRegularFile,
			paths: func(root string, cur store.Paths) store.Paths {
				return ptWith(root, cur, "completed", filepath.Join(root, "a-file", "sub"))
			},
			wantField: "completed",
		},
		{
			name: "existing folder without write permission as completed",
			setup: func(t *testing.T, root string) {
				ptReadOnlyDir(t, filepath.Join(root, "ro"))
			},
			paths: func(root string, cur store.Paths) store.Paths {
				return ptWith(root, cur, "completed", filepath.Join(root, "ro"))
			},
			wantField: "completed",
			skipRoot:  true,
		},
		{
			name: "existing folder without write permission as watch",
			setup: func(t *testing.T, root string) {
				ptReadOnlyDir(t, filepath.Join(root, "ro"))
			},
			paths: func(root string, cur store.Paths) store.Paths {
				return ptWith(root, cur, "watch", filepath.Join(root, "ro"))
			},
			wantField: "watch",
			skipRoot:  true,
		},
		{
			name: "missing folder below a read-only parent cannot be created",
			setup: func(t *testing.T, root string) {
				ptReadOnlyDir(t, filepath.Join(root, "ro"))
			},
			paths: func(root string, cur store.Paths) store.Paths {
				return ptWith(root, cur, "completed", filepath.Join(root, "ro", "complete"))
			},
			wantField: "completed",
			skipRoot:  true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.skipRoot && os.Geteuid() == 0 {
				t.Skip("running as root: permission bits do not stop it from writing")
			}
			env := e2eNewEnv(t)
			if tt.setup != nil {
				tt.setup(t, env.root)
			}
			r := env.start(t)
			r.waitRunning(t)

			_, err := ptSet(t, r, tt.paths(env.root, env.paths))
			var pe *engine.PathError
			if !errors.As(err, &pe) {
				t.Fatalf("SetPaths error = %v (%T), want *engine.PathError", err, err)
			}
			if pe.Message == "" || pe.Error() == "" {
				t.Error("PathError has an empty message")
			}
			if tt.wantField == either {
				if pe.Field != "incomplete" && pe.Field != "completed" {
					t.Errorf("PathError.Field = %q, want incomplete or completed", pe.Field)
				}
			} else if pe.Field != tt.wantField {
				t.Errorf("PathError.Field = %q, want %q", pe.Field, tt.wantField)
			}
			if errors.Is(err, engine.ErrQueueNotEmpty) || errors.Is(err, engine.ErrNotRunning) {
				t.Errorf("SetPaths error %v is also a queue or running error", err)
			}

			ptWantUnchanged(t, env, r.eng, env.paths)
			for _, canary := range []string{"canary-complete", "canary-watch", "same", "x", "incomplete2", "complete2", "watch2"} {
				if e2eExists(filepath.Join(env.root, canary)) {
					t.Errorf("SetPaths created %s although a check failed", canary)
				}
			}
		})
	}
}

// ptWith returns a request that is valid except for field, which is set to
// value. The incomplete folder stays the current one; completed and watch
// are valid folders that do not exist yet (see canary above).
func ptWith(root string, cur store.Paths, field, value string) store.Paths {
	p := store.Paths{
		Incomplete: cur.Incomplete,
		Completed:  filepath.Join(root, "canary-complete"),
		Watch:      filepath.Join(root, "canary-watch"),
	}
	switch field {
	case "incomplete":
		p.Incomplete = value
	case "completed":
		p.Completed = value
	case "watch":
		p.Watch = value
	}
	return p
}

func ptRegularFile(t *testing.T, root string) {
	t.Helper()
	e2eWriteFile(t, filepath.Join(root, "a-file"), []byte("not a folder"))
}

// ptReadOnlyDir creates dir without write permission and restores it for the
// cleanup of the temp dir.
func ptReadOnlyDir(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatalf("create %s: %v", dir, err)
	}
	if err := os.Chmod(dir, 0o500); err != nil { //nolint:gosec // the test needs a folder that is not writable
		t.Fatalf("chmod %s: %v", dir, err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) }) //nolint:gosec // lets t.TempDir remove it
}

// paths.go SetPaths: valid paths are created when missing, stored cleaned and
// returned as Paths does.
func TestSetPathsValid(t *testing.T) {
	t.Run("missing folders are created, paths stored cleaned and returned", func(t *testing.T) {
		env := e2eNewEnv(t)
		r := env.start(t)
		r.waitRunning(t)

		// "." elements, a doubled and a trailing slash are cleaned, not rejected.
		req := store.Paths{
			Incomplete: env.root + "/new/./incomplete/",
			Completed:  env.root + "/new//complete",
			Watch:      env.root + "/new/watch/./",
		}
		want := store.Paths{
			Incomplete: filepath.Join(env.root, "new", "incomplete"),
			Completed:  filepath.Join(env.root, "new", "complete"),
			Watch:      filepath.Join(env.root, "new", "watch"),
		}
		info := ptMustSet(t, r, req)

		ptCheckInfo(t, "SetPaths result", info, want)
		ptCheckUsable(t, "Incomplete", info.Incomplete)
		ptCheckUsable(t, "Completed", info.Completed)
		if info.Watch == nil {
			t.Fatal("Watch = nil, want the new watch folder")
		}
		ptCheckUsable(t, "Watch", *info.Watch)
		for _, d := range []string{want.Incomplete, want.Completed, want.Watch} {
			if !ptIsDir(d) {
				t.Errorf("%s was not created as a folder", d)
			}
		}
		if got := ptStored(t, env); got != want {
			t.Errorf("stored paths = %+v, want %+v", got, want)
		}
		if got := ptEnginePaths(t, r.eng); !reflect.DeepEqual(ptNoFree(got), ptNoFree(info)) {
			t.Errorf("Paths = %+v, differs from the SetPaths result %+v", got, info)
		}
	})

	t.Run("watch folder off", func(t *testing.T) {
		env := e2eNewEnv(t)
		env.enableWatch(t)
		r := env.start(t)
		r.waitRunning(t)

		want := store.Paths{Incomplete: env.paths.Incomplete, Completed: env.paths.Completed}
		info := ptMustSet(t, r, want)
		ptCheckInfo(t, "SetPaths result", info, want)
		if got := ptStored(t, env); got != want {
			t.Errorf("stored paths = %+v, want %+v (watch folder off)", got, want)
		}
		if got := ptEnginePaths(t, r.eng); !reflect.DeepEqual(ptNoFree(got), ptNoFree(info)) {
			t.Errorf("Paths = %+v, differs from the SetPaths result %+v", got, info)
		}
	})

	t.Run("the same paths again are no change", func(t *testing.T) {
		env := e2eNewEnv(t)
		env.enableWatch(t)
		r := env.start(t)
		r.waitRunning(t)
		for i := range 2 {
			info := ptMustSet(t, r, env.paths)
			ptCheckInfo(t, fmt.Sprintf("SetPaths call %d", i+1), info, env.paths)
		}
		if got := ptStored(t, env); got != env.paths {
			t.Errorf("stored paths = %+v, want %+v", got, env.paths)
		}
	})

	t.Run("an existing writable folder is kept as is", func(t *testing.T) {
		env := e2eNewEnv(t)
		r := env.start(t)
		r.waitRunning(t)
		comp := filepath.Join(env.root, "existing")
		keep := filepath.Join(comp, "keep.txt")
		e2eWriteFile(t, keep, []byte("x"))
		ptMustSet(t, r, store.Paths{Incomplete: env.paths.Incomplete, Completed: comp})
		if !e2eExists(keep) {
			t.Error("SetPaths touched the content of an existing folder")
		}
	})
}

// paths.go SetPaths: "Incomplete can only change while the queue is empty:
// ErrQueueNotEmpty otherwise, with nothing changed. A path equal to the one
// in effect is no change."
func TestSetPathsIncompleteNeedsEmptyQueue(t *testing.T) {
	t.Run("a job in the queue refuses a new incomplete folder", func(t *testing.T) {
		env := e2eNewEnv(t)
		r := env.start(t)
		e2eAdd(t, r.eng, engine.AddRequest{Data: ptNZB(t, "queued", 701)})

		req := store.Paths{
			Incomplete: filepath.Join(env.root, "moved-incomplete"),
			// Valid changes in the same call must not apply either.
			Completed: filepath.Join(env.root, "moved-complete"),
			Watch:     filepath.Join(env.root, "moved-watch"),
		}
		_, err := ptSet(t, r, req)
		if !errors.Is(err, engine.ErrQueueNotEmpty) {
			t.Fatalf("SetPaths = %v, want ErrQueueNotEmpty", err)
		}
		var pe *engine.PathError
		if errors.As(err, &pe) {
			t.Errorf("a queue refusal is a *PathError (%v), want only ErrQueueNotEmpty", pe)
		}
		ptWantUnchanged(t, env, r.eng, env.paths)
		for _, d := range []string{"moved-incomplete", "moved-complete", "moved-watch"} {
			if e2eExists(filepath.Join(env.root, d)) {
				t.Errorf("SetPaths created %s although it refused the change", d)
			}
		}
		if n := len(e2eQueue(t, r).Jobs); n != 1 {
			t.Errorf("%d jobs in the queue, want 1 (unchanged)", n)
		}
	})

	t.Run("a paused job counts as in the queue", func(t *testing.T) {
		env := e2eNewEnv(t)
		r := env.start(t)
		e2eAdd(t, r.eng, engine.AddRequest{Data: ptNZB(t, "paused", 702), Paused: true})
		_, err := ptSet(t, r, store.Paths{Incomplete: filepath.Join(env.root, "moved"), Completed: env.paths.Completed})
		if !errors.Is(err, engine.ErrQueueNotEmpty) {
			t.Fatalf("SetPaths = %v, want ErrQueueNotEmpty", err)
		}
		ptWantUnchanged(t, env, r.eng, env.paths)
	})

	t.Run("the same incomplete folder with a job in the queue is fine", func(t *testing.T) {
		env := e2eNewEnv(t)
		r := env.start(t)
		e2eAdd(t, r.eng, engine.AddRequest{Data: ptNZB(t, "queued", 703)})

		want := store.Paths{
			Incomplete: env.paths.Incomplete,
			Completed:  filepath.Join(env.root, "moved-complete"),
			Watch:      filepath.Join(env.root, "moved-watch"),
		}
		info := ptMustSet(t, r, want)
		ptCheckInfo(t, "SetPaths result", info, want)
		if got := ptStored(t, env); got != want {
			t.Errorf("stored paths = %+v, want %+v", got, want)
		}
		if !ptIsDir(want.Completed) || !ptIsDir(want.Watch) {
			t.Error("completed and watch folders were not created")
		}
	})

	t.Run("the same incomplete folder in another spelling is no change", func(t *testing.T) {
		env := e2eNewEnv(t)
		r := env.start(t)
		e2eAdd(t, r.eng, engine.AddRequest{Data: ptNZB(t, "queued", 704)})

		want := store.Paths{Incomplete: env.paths.Incomplete, Completed: filepath.Join(env.root, "moved-complete")}
		req := want
		req.Incomplete += "/./"
		info := ptMustSet(t, r, req)
		ptCheckInfo(t, "SetPaths result", info, want)
		if got := ptStored(t, env); got != want {
			t.Errorf("stored paths = %+v, want %+v", got, want)
		}
	})

	t.Run("an empty queue allows a new incomplete folder", func(t *testing.T) {
		env := e2eNewEnv(t)
		r := env.start(t)
		want := store.Paths{
			Incomplete: filepath.Join(env.root, "moved-incomplete"),
			Completed:  env.paths.Completed,
		}
		info := ptMustSet(t, r, want)
		ptCheckInfo(t, "SetPaths result", info, want)
		if !ptIsDir(want.Incomplete) {
			t.Error("new incomplete folder was not created")
		}
		if got := ptStored(t, env); got != want {
			t.Errorf("stored paths = %+v, want %+v", got, want)
		}
	})

	t.Run("after the last job is deleted the incomplete folder can move", func(t *testing.T) {
		env := e2eNewEnv(t)
		r := env.start(t)
		job := e2eAdd(t, r.eng, engine.AddRequest{Data: ptNZB(t, "queued", 705)})
		req := store.Paths{Incomplete: filepath.Join(env.root, "moved-incomplete"), Completed: env.paths.Completed}
		if _, err := ptSet(t, r, req); !errors.Is(err, engine.ErrQueueNotEmpty) {
			t.Fatalf("SetPaths with a job = %v, want ErrQueueNotEmpty", err)
		}
		e2eMust(t, r, "DeleteJob", func() error { return r.eng.DeleteJob(t.Context(), job.ID, true) })
		info := ptMustSet(t, r, req)
		ptCheckInfo(t, "SetPaths result", info, req)
	})
}

// paths.go SetPaths: "Completed and watch take effect at once: jobs that
// start post-processing afterwards move to the new completed folder."
func TestSetPathsCompletedAppliesToLaterJobs(t *testing.T) {
	env := e2eNewEnv(t)
	f := e2eNewFile("movie.bin", 20_000, 5_000, 711)
	srv := e2eFakeServer(t, nntptest.Config{}, f)
	env.addServer(t, srv, "Primary", 0, 2)
	fk := newPPFake(t, env)
	r := ppStart(t, env, fk)

	// A paused job downloads only after SetPaths returned.
	job := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "Moved.Completed", f), Paused: true})
	newComplete := filepath.Join(env.root, "new", "complete")
	ptMustSet(t, r, store.Paths{Incomplete: env.paths.Incomplete, Completed: newComplete})
	e2eMust(t, r, "ResumeJob", func() error { return r.eng.ResumeJob(t.Context(), job.ID) })
	env.waitCompleted(t, r, job.ID)

	got := fk.call(0).Job.CompletedDir
	if got != newComplete {
		t.Errorf("postproc.Job.CompletedDir = %q, want %q", got, newComplete)
	}
}

// paths.go SetPaths: an incomplete folder changed while the queue is empty
// is where later jobs download to.
func TestSetPathsIncompleteAppliesToLaterJobs(t *testing.T) {
	env := e2eNewEnv(t)
	f := e2eNewFile("movie.bin", 20_000, 5_000, 712)
	srv := e2eFakeServer(t, nntptest.Config{}, f)
	env.addServer(t, srv, "Primary", 0, 2)
	r := env.start(t)

	moved := filepath.Join(env.root, "moved", "incomplete")
	ptMustSet(t, r, store.Paths{Incomplete: moved, Completed: env.paths.Completed})
	env.paths.Incomplete = moved // env.jobDir and assertFile read it

	job := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "Moved.Incomplete", f)})
	env.waitCompleted(t, r, job.ID)
	env.assertFile(t, job.ID, f)
	if entries, err := os.ReadDir(filepath.Join(env.root, "incomplete")); err == nil && len(entries) > 0 {
		t.Errorf("old incomplete folder holds %d entries, want the download in the new folder", len(entries))
	}
}

// paths.go SetPaths: "the watch folder is restarted on the new path (the old
// folder is no longer scanned when SetPaths returns)".
func TestSetPathsWatchFolder(t *testing.T) {
	tiny := e2eNewFile("tiny.bin", 1_000, 10_000, 721)

	t.Run("switching to another folder", func(t *testing.T) {
		env := e2eNewEnv(t)
		r, dirA := e2eStartWatch(t, env, ptInterval)
		dirB := filepath.Join(env.root, "watch-b") // created by SetPaths
		p := env.paths
		p.Watch = dirB
		ptMustSet(t, r, p)

		inB := filepath.Join(dirB, "In.B.nzb")
		e2eWriteFile(t, inB, e2eNZB(t, "", tiny))
		jobs := e2eWaitJobs(t, r, 1)
		if jobs[0].Name != "In.B" || jobs[0].Source != store.SourceWatch {
			t.Errorf("job = name %q source %q, want In.B from the watch folder", jobs[0].Name, jobs[0].Source)
		}
		e2eWaitPath(t, r, inB+".queued", true)

		// Written after SetPaths returned: the old folder is not scanned.
		inA := filepath.Join(dirA, "In.A.nzb")
		e2eWriteFile(t, inA, e2eNZB(t, "", tiny))
		time.Sleep(ptQuiet)
		if !e2eExists(inA) || e2eExists(inA+".queued") || e2eExists(inA+".failed") {
			t.Errorf("a file in the old watch folder was touched after SetPaths returned")
		}
		if n := len(e2eQueue(t, r).Jobs); n != 1 {
			t.Errorf("%d jobs in the queue, want 1 (only the file of the new folder)", n)
		}
	})

	t.Run("watch folder off stops scanning", func(t *testing.T) {
		env := e2eNewEnv(t)
		r, dirA := e2eStartWatch(t, env, ptInterval)
		r.waitRunning(t)
		off := env.paths // enableWatch put the watch folder into env.paths
		off.Watch = ""
		info := ptMustSet(t, r, off)
		if info.Watch != nil {
			t.Errorf("Watch = %+v, want nil after turning the watch folder off", *info.Watch)
		}

		inA := filepath.Join(dirA, "Ignored.nzb")
		e2eWriteFile(t, inA, e2eNZB(t, "", tiny))
		time.Sleep(ptQuiet)
		if !e2eExists(inA) || e2eExists(inA+".queued") || e2eExists(inA+".failed") {
			t.Error("a file was taken although the watch folder is off")
		}
		if n := len(e2eQueue(t, r).Jobs); n != 0 {
			t.Errorf("%d jobs in the queue, want 0", n)
		}
		if got := ptStored(t, env); got.Watch != "" {
			t.Errorf("stored Watch = %q, want empty", got.Watch)
		}
	})

	t.Run("watch folder switched on starts scanning", func(t *testing.T) {
		env := e2eNewEnv(t)
		eng := env.newEngine(func(d *engine.Deps) { d.WatchInterval = ptInterval })
		r := e2eRunEngine(t, eng)
		dir := filepath.Join(env.root, "watch-new")
		p := env.paths
		p.Watch = dir
		info := ptMustSet(t, r, p)
		if info.Watch == nil || info.Watch.Path != dir {
			t.Fatalf("Watch = %+v, want %q", info.Watch, dir)
		}

		in := filepath.Join(dir, "Late.nzb")
		e2eWriteFile(t, in, e2eNZB(t, "", tiny))
		jobs := e2eWaitJobs(t, r, 1)
		if jobs[0].Name != "Late" {
			t.Errorf("job name = %q, want Late", jobs[0].Name)
		}
		e2eWaitPath(t, r, in+".queued", true)
	})

	t.Run("off and on again", func(t *testing.T) {
		env := e2eNewEnv(t)
		r, dir := e2eStartWatch(t, env, ptInterval)
		r.waitRunning(t)
		off := env.paths
		off.Watch = ""
		ptMustSet(t, r, off)
		on := env.paths
		on.Watch = dir
		ptMustSet(t, r, on)

		in := filepath.Join(dir, "Again.nzb")
		e2eWriteFile(t, in, e2eNZB(t, "", tiny))
		e2eWaitJobs(t, r, 1)
		e2eWaitPath(t, r, in+".queued", true)
	})

	t.Run("same watch folder keeps scanning", func(t *testing.T) {
		env := e2eNewEnv(t)
		r, dir := e2eStartWatch(t, env, ptInterval)
		ptMustSet(t, r, env.paths)

		in := filepath.Join(dir, "Same.nzb")
		e2eWriteFile(t, in, e2eNZB(t, "", tiny))
		e2eWaitJobs(t, r, 1)
		e2eWaitPath(t, r, in+".queued", true)
	})
}

// engine.go doc "Its methods are safe for concurrent use": SetPaths while a
// download runs and while Queue, Status and Paths are read. Run under -race.
func TestSetPathsConcurrent(t *testing.T) {
	env := e2eNewEnv(t)
	f := e2eNewFile("big.bin", 400_000, 8_000, 731)
	srv := e2eFakeServer(t, nntptest.Config{Delay: 5 * time.Millisecond}, f)
	env.addServer(t, srv, "Primary", 0, 2)
	dirs := []string{
		filepath.Join(env.root, "c1"),
		filepath.Join(env.root, "c2"),
		filepath.Join(env.root, "c3"),
	}
	watches := []string{"", filepath.Join(env.root, "w1"), filepath.Join(env.root, "w2")}

	r := e2eRunEngine(t, env.newEngine(func(d *engine.Deps) { d.WatchInterval = 20 * time.Millisecond }))
	job := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "Concurrent.Paths", f)})

	const writers, rounds = 4, 15
	var wg sync.WaitGroup
	stop := make(chan struct{})
	for w := range writers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range rounds {
				p := store.Paths{
					Incomplete: env.paths.Incomplete, // a job is in the queue: it cannot move
					Completed:  dirs[(w+i)%len(dirs)],
					Watch:      watches[(w+2*i)%len(watches)],
				}
				// Another writer may have changed the folders again before
				// the result is read, so only the error is checked here.
				if _, err := r.eng.SetPaths(t.Context(), p); err != nil {
					t.Errorf("writer %d round %d: SetPaths(%+v) = %v", w, i, p, err)
					return
				}
			}
		}()
	}
	var readers sync.WaitGroup
	for range 2 {
		readers.Add(1)
		go func() {
			defer readers.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				if _, err := r.eng.Queue(t.Context()); err != nil {
					t.Errorf("Queue: %v", err)
					return
				}
				_ = r.eng.Status()
				if _, err := r.eng.Paths(t.Context()); err != nil {
					t.Errorf("Paths: %v", err)
					return
				}
			}
		}()
	}

	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(e2eWaitTimeout):
		t.Fatal("SetPaths calls did not finish within the timeout: deadlock?")
	}

	env.waitCompleted(t, r, job.ID)
	env.assertFile(t, job.ID, f)
	close(stop)
	readersDone := make(chan struct{})
	go func() { readers.Wait(); close(readersDone) }()
	select {
	case <-readersDone:
	case <-time.After(e2eWaitTimeout):
		t.Fatal("readers did not finish within the timeout: deadlock?")
	}

	// After the dust settles the store and Paths agree, and the last call
	// wins.
	final := store.Paths{Incomplete: env.paths.Incomplete, Completed: dirs[0], Watch: watches[1]}
	info := ptMustSet(t, r, final)
	ptCheckInfo(t, "final SetPaths", info, final)
	if got := ptStored(t, env); got != final {
		t.Errorf("stored paths = %+v, want %+v", got, final)
	}
	if got := ptEnginePaths(t, r.eng); !reflect.DeepEqual(ptNoFree(got), ptNoFree(info)) {
		t.Errorf("Paths = %+v, differs from the last SetPaths result %+v", got, info)
	}
}

// ptNoFree keeps only whether FreeBytes is known: it is a live statfs value
// that changes between two calls, so two reports cannot match exactly.
func ptNoFree(info engine.PathsInfo) engine.PathsInfo {
	norm := func(pi engine.PathInfo) engine.PathInfo {
		if pi.FreeBytes >= 0 {
			pi.FreeBytes = 0
		}
		return pi
	}
	info.Incomplete, info.Completed = norm(info.Incomplete), norm(info.Completed)
	if info.Watch != nil {
		w := norm(*info.Watch)
		info.Watch = &w
	}
	return info
}

// TestPathsRelativeDataDir: the config default data_dir is "./data", so
// the defaults must be reported absolute, and sending them back must not
// count as a move of the incomplete folder.
func TestPathsRelativeDataDir(t *testing.T) {
	env := e2eNewEnv(t)
	t.Chdir(env.root)
	env.dataDir = "data"
	env.paths = store.Paths{}
	env.savePaths(t)
	r := env.start(t)
	r.waitRunning(t)

	info := ptEnginePaths(t, r.eng)
	wantInc := filepath.Join(env.root, "data", "incomplete")
	wantComp := filepath.Join(env.root, "data", "complete")
	if info.Incomplete.Path != wantInc || info.Completed.Path != wantComp {
		t.Fatalf("Paths = %q, %q, want %q, %q", info.Incomplete.Path, info.Completed.Path, wantInc, wantComp)
	}

	e2eAdd(t, r.eng, engine.AddRequest{Data: ptNZB(t, "queued", 801), Paused: true})
	moved := filepath.Join(env.root, "media")
	got := ptMustSet(t, r, store.Paths{Incomplete: info.Incomplete.Path, Completed: moved})
	if got.Completed.Path != moved || got.Incomplete.Path != wantInc {
		t.Errorf("SetPaths = %q, %q, want %q, %q", got.Incomplete.Path, got.Completed.Path, wantInc, moved)
	}
}

// TestSetPathsNested: a job folder moved into the completed folder must
// not collide with the incomplete folder, and the incomplete folder must
// not hold the completed one.
func TestSetPathsNested(t *testing.T) {
	for _, tt := range []struct{ name, inc, comp string }{
		{"incomplete inside completed", "media/incomplete", "media"},
		{"completed inside incomplete", "work", "work/done"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			env := e2eNewEnv(t)
			r := env.start(t)
			r.waitRunning(t)
			_, err := ptSet(t, r, store.Paths{
				Incomplete: filepath.Join(env.root, tt.inc),
				Completed:  filepath.Join(env.root, tt.comp),
			})
			var pe *engine.PathError
			if !errors.As(err, &pe) || pe.Message == "" {
				t.Fatalf("SetPaths = %v, want a *PathError", err)
			}
			ptWantUnchanged(t, env, r.eng, env.paths)
		})
	}
	t.Run("siblings with a common prefix are fine", func(t *testing.T) {
		env := e2eNewEnv(t)
		r := env.start(t)
		r.waitRunning(t)
		ptMustSet(t, r, store.Paths{
			Incomplete: filepath.Join(env.root, "media-incomplete"),
			Completed:  filepath.Join(env.root, "media"),
		})
	})
}
