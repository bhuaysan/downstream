package api

// DELETE /api/history/{id}?deleteFiles=true on a daemon whose paths were
// never saved (a fresh install: onboarding does not save them). The folders
// in effect are then the defaults under the data dir (engine Paths), and
// those are the ones the files are deleted from.

import (
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"downstream/internal/engine"
	"downstream/internal/store"
)

// envWith configures newEnvWith beyond envOpts.
type envWith struct {
	// unsavedPaths leaves the paths unsaved in the store (store.Paths{}),
	// as on a fresh install. Otherwise they are saved as newEnv does.
	unsavedPaths bool
	// flush is engine.Deps.FlushInterval; 0 means newEnv's 100ms.
	flush time.Duration
}

// newEnvWith is newEnv with the settings of w. openStore always saves the
// paths and newEnv fixes FlushInterval, so the env is built here. env.paths
// are the folders in effect: with unsaved paths, the engine's defaults
// <DataDir>/incomplete and <DataDir>/complete (engine.go storedPaths).
func newEnvWith(t *testing.T, opts envOpts, w envWith) *testEnv {
	t.Helper()
	root := t.TempDir()
	logs := &syncBuffer{}
	t.Cleanup(func() {
		if s := logs.String(); t.Failed() {
			if len(s) > 16<<10 {
				s = "...(truncated)\n" + s[len(s)-(16<<10):]
			}
			t.Logf("daemon log:\n%s", s)
		}
	})

	dataDir := filepath.Join(root, "data")
	paths := store.Paths{
		Incomplete: filepath.Join(root, "incomplete"),
		Completed:  filepath.Join(root, "complete"),
	}
	var st *store.Store
	if w.unsavedPaths {
		st = openStoreUnsaved(t, filepath.Join(root, "downstream.db"))
		paths = store.Paths{
			Incomplete: filepath.Join(dataDir, "incomplete"),
			Completed:  filepath.Join(dataDir, "complete"),
		}
	} else {
		st = openStore(t, filepath.Join(root, "downstream.db"), paths)
	}
	flush := w.flush
	if flush == 0 {
		flush = 100 * time.Millisecond
	}

	log := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	eng := engine.New(engine.Deps{
		Store:         st,
		Logger:        log,
		DataDir:       dataDir,
		FlushInterval: flush,
		TLSConfig:     opts.tlsConfig,
		PostProc:      opts.postProc,
	})
	searcher := opts.search
	if searcher == nil {
		searcher = newFakeSearcher()
	}
	e := &testEnv{
		st:    st,
		root:  root,
		paths: paths,
		logs:  logs,
		eng:   eng,
		router: NewRouter(Deps{
			Logger: log,
			APIKey: testKey,
			UI: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, "ui:"+r.URL.Path)
			}),
			Engine:     eng,
			Store:      st,
			TLSConfig:  opts.tlsConfig,
			Tools:      opts.tools,
			Search:     searcher,
			HTTPClient: opts.httpClient,
		}),
		runExited: make(chan struct{}),
	}
	if !opts.notRunning {
		e.startEngine(t)
	}
	return e
}

// openStoreUnsaved is openStore without SetPaths.
func openStoreUnsaved(t *testing.T, dbPath string) *store.Store {
	t.Helper()
	st, err := store.Open(t.Context(), dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() {
		if err := st.Close(); err != nil {
			t.Errorf("store.Close: %v", err)
		}
	})
	for _, n := range []string{"Movies", "TV"} {
		if _, err := st.CreateCategory(t.Context(), store.CategoryInput{Name: n, Folder: n}); err != nil {
			t.Fatalf("store.CreateCategory %s: %v", n, err)
		}
	}
	return st
}

// docs/api.md "History": "`DELETE` with `deleteFiles=true` removes the output
// folder of a completed job, or the job folder in the incomplete path of a
// failed one. The folders are the ones in effect, as `GET
// /api/settings/paths` shows them: when no paths were ever saved, that is the
// default folders under the data dir."
//
// The jobs run through the real engine with the fake post-processor of
// history_retry_test.go: it completes "Done" with the output folder
// <completed>/<name> (the test creates its files, the fake writes none) and
// fails "Broken" in repairing, which leaves the downloaded file in the job
// folder <incomplete>/<job.Dir>.
func TestDeleteHistoryFilesWithUnsavedPaths(t *testing.T) {
	tests := []struct {
		name        string
		job         string
		deleteFiles bool
	}{
		{name: "completed job, deleteFiles=true removes the output folder", job: "Done", deleteFiles: true},
		{name: "failed job, deleteFiles=true removes the job folder", job: "Broken", deleteFiles: true},
		// Controls: without deleteFiles the files stay.
		{name: "completed job, deleteFiles=false keeps the output folder", job: "Done"},
		{name: "failed job, deleteFiles=false keeps the job folder", job: "Broken"},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			post := newFakePost(map[string]store.JobState{"Broken": store.StateRepairing}, 0)
			t.Cleanup(post.open)
			env := newEnvWith(t, envOpts{postProc: post}, envWith{unsavedPaths: true})

			// Setup: the store has no paths, only the engine's defaults.
			if p, err := env.st.Paths(t.Context()); err != nil || p.Incomplete != "" || p.Completed != "" {
				t.Fatalf("setup: store.Paths() = %+v, %v; want empty incomplete and completed folders", p, err)
			}

			f := newTestFile(tt.job+".bin", 8192, 2048, uint64(700+i))
			env.fakeServer(t, "news", true, f)
			// A neighbour in each folder that must survive every case.
			neighbourDone := mkTree(t, filepath.Join(env.paths.Completed, "Neighbour"))
			neighbourJob := mkTree(t, filepath.Join(env.paths.Incomplete, "neighbour.dir"))

			id := env.addJob(t, tt.job, buildNZB(t, "", f), false).ID
			j := env.waitTerminal(t, id)
			env.waitInHistory(t, id)

			var folder string
			if tt.job == "Done" {
				if j.State != store.StateCompleted {
					t.Fatalf("setup: job ended %q (%s), want completed", j.State, j.FailureReason)
				}
				it := env.historyItem(t, id)
				out, _ := it["outputPath"].(string)
				if !inside(env.paths.Completed, out) {
					t.Fatalf("setup: outputPath = %q, want a folder inside the default completed folder %s", out, env.paths.Completed)
				}
				folder = mkTree(t, out)
			} else {
				if j.State != store.StateFailed {
					t.Fatalf("setup: job ended %q, want failed", j.State)
				}
				folder = filepath.Join(env.paths.Incomplete, j.Dir)
				if j.Dir == "" || !strings.HasPrefix(folder, env.paths.Incomplete+string(filepath.Separator)) {
					t.Fatalf("setup: job.Dir = %q, want a folder name inside %s", j.Dir, env.paths.Incomplete)
				}
				// The engine downloaded the file into the job folder.
				wantExists(t, filepath.Join(folder, f.Name))
				if t.Failed() {
					t.FailNow()
				}
			}

			query := "?deleteFiles=false"
			if tt.deleteFiles {
				query = "?deleteFiles=true"
			}
			env.send(t, http.MethodDelete, "/api/history/"+id+query, nil).wantNoContent(t)

			if tt.deleteFiles {
				wantGone(t, folder)
			} else {
				wantExists(t, folder)
			}
			// The entry is gone in every case.
			if it := env.historyItem(t, id); it != nil {
				t.Errorf("history still lists the job after the delete: %v", it)
			}
			wantMessage(t, env.send(t, http.MethodDelete, "/api/history/"+id, nil), http.StatusNotFound, msgHistoryGone)
			env.get(t, "/api/jobs/"+id).wantError(t, http.StatusNotFound)

			// Nothing else was touched.
			wantExists(t, neighbourDone)
			wantExists(t, neighbourJob)
			wantExists(t, env.paths.Completed)
			wantExists(t, env.paths.Incomplete)
		})
	}
}
