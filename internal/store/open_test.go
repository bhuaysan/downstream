package store_test

import (
	"bytes"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"downstream/internal/store"
)

func userVersion(t *testing.T, db *sql.DB) int {
	t.Helper()
	var v int
	if err := db.QueryRowContext(t.Context(), "PRAGMA user_version").Scan(&v); err != nil {
		t.Fatalf("PRAGMA user_version: %v", err)
	}
	return v
}

// store.go: "A new file is created with mode 0600 because it holds server
// passwords."
func TestOpenCreatesFileWithMode0600(t *testing.T) {
	_, path := openTestStorePath(t)
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat database file: %v", err)
	}
	if got := fi.Mode().Perm(); got != 0o600 {
		t.Errorf("database file mode = %o, want 600", got)
	}
}

// store.go: Open applies every pending migration; 0001_init.sql inserts the
// Default category and doc.go says the version is PRAGMA user_version, which
// equals the number of the newest migration.
func TestOpenAppliesMigrations(t *testing.T) {
	st, path := openTestStorePath(t)

	if v := userVersion(t, openRaw(t, path)); v != 6 {
		t.Errorf("user_version = %d, want 6 (0001_init, 0002_search, 0003_sabnzbd, 0004_pause_reason, 0005_server_usage, 0006_stats)", v)
	}

	c, err := st.DefaultCategory(t.Context())
	if err != nil {
		t.Fatalf("DefaultCategory: %v", err)
	}
	if c.Name != "Default" || !c.IsDefault {
		t.Errorf("default category = %+v, want Name Default and IsDefault", c)
	}
}

func TestOpenReopenKeepsData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")

	st := openUnmanaged(t, path)
	srv, err := st.CreateServer(t.Context(), store.ServerInput{
		Name: "Eweka", Host: "news.example.org", Port: 563, TLS: true,
		Password: ptr("secret"), Connections: 20, Enabled: true,
	})
	if err != nil {
		t.Fatalf("CreateServer: %v", err)
	}
	job := createJob(t, st, "keep.me")
	if err := st.SetSpeedLimit(t.Context(), 12345); err != nil {
		t.Fatalf("SetSpeedLimit: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	st2 := openUnmanaged(t, path)
	t.Cleanup(func() {
		if err := st2.Close(); err != nil {
			t.Errorf("Close (second open): %v", err)
		}
	})

	got, err := st2.Server(t.Context(), srv.ID)
	if err != nil {
		t.Fatalf("Server after reopen: %v", err)
	}
	if got.Name != "Eweka" || got.Password != "secret" {
		t.Errorf("server after reopen = %+v", got)
	}
	gotJob, err := st2.Job(t.Context(), job.ID)
	if err != nil {
		t.Fatalf("Job after reopen: %v", err)
	}
	if gotJob.Name != "keep.me" {
		t.Errorf("job after reopen = %+v", gotJob)
	}
	if lim, err := st2.SpeedLimit(t.Context()); err != nil || lim != 12345 {
		t.Errorf("SpeedLimit after reopen = %d, %v; want 12345, nil", lim, err)
	}
	cats, err := st2.ListCategories(t.Context())
	if err != nil {
		t.Fatalf("ListCategories: %v", err)
	}
	if len(cats) != 1 {
		t.Errorf("categories after reopen = %d, want 1 (migrations must not run twice)", len(cats))
	}
	if v := userVersion(t, openRaw(t, path)); v != 6 {
		t.Errorf("user_version after reopen = %d, want 6", v)
	}
}

// store.go: "Open fails, without changing the file, when the database has a
// higher user_version than the newest embedded migration."
func TestOpenRejectsNewerDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "newer.db")

	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open raw: %v", err)
	}
	if _, err := raw.ExecContext(t.Context(), "PRAGMA user_version = 99"); err != nil {
		t.Fatalf("set user_version: %v", err)
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("close raw: %v", err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read database: %v", err)
	}

	st, err := store.Open(t.Context(), path)
	if err == nil {
		_ = st.Close()
		t.Fatal("Open of a database with user_version 99 succeeded, want an error")
	}

	after, rerr := os.ReadFile(path)
	if rerr != nil {
		t.Fatalf("read database after Open: %v", rerr)
	}
	if !bytes.Equal(before, after) {
		t.Error("Open modified a database from a newer version")
	}
	check := openRaw(t, path)
	if v := userVersion(t, check); v != 99 {
		t.Errorf("user_version after failed Open = %d, want 99", v)
	}
	if n := rawCount(t, check, "SELECT COUNT(*) FROM sqlite_master"); n != 0 {
		t.Errorf("failed Open created %d schema objects, want 0", n)
	}
}

// The default data_dir is the relative "./data", so Open must accept paths
// relative to the working directory and paths with characters that are
// special in a URI, and must write the database exactly at the given path.
func TestOpenPaths(t *testing.T) {
	tests := []struct {
		name string
		dir  string // created below the working directory first
		path string
	}{
		{name: "relative file", path: "test.db"},
		{name: "relative dir", dir: "data", path: "data/downstream.db"},
		{name: "dot relative dir", dir: "data", path: "./data/downstream.db"},
		{name: "URI characters", dir: "a b#c?d%20", path: "a b#c?d%20/x?y#z.db"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			wd := t.TempDir()
			t.Chdir(wd)
			if tc.dir != "" {
				if err := os.MkdirAll(tc.dir, 0o750); err != nil {
					t.Fatalf("mkdir: %v", err)
				}
			}

			st, err := store.Open(t.Context(), tc.path)
			if err != nil {
				t.Fatalf("Open(%q): %v", tc.path, err)
			}
			if _, err := st.DefaultCategory(t.Context()); err != nil {
				t.Errorf("DefaultCategory: %v", err)
			}
			if err := st.Close(); err != nil {
				t.Fatalf("Close: %v", err)
			}

			// Checked through the file system: a plain path handed to the
			// driver (openRaw) would itself be cut at the "?".
			want := filepath.Join(wd, tc.path)
			fi, err := os.Stat(want)
			if err != nil {
				t.Fatalf("database not at %s: %v", want, err)
			}
			if fi.Size() == 0 {
				t.Errorf("database at %s is empty, want the migrated schema", want)
			}
			entries, err := os.ReadDir(filepath.Dir(want))
			if err != nil {
				t.Fatalf("read dir: %v", err)
			}
			for _, e := range entries {
				if !strings.HasPrefix(e.Name(), filepath.Base(want)) {
					t.Errorf("unexpected file %q next to the database", e.Name())
				}
			}
		})
	}
}

func TestOpenFailsWhenDirectoryMissing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "no-such-dir", "test.db")
	st, err := store.Open(t.Context(), path)
	if err == nil {
		_ = st.Close()
		t.Fatal("Open in a missing directory succeeded, want an error")
	}
}

// 0001_init.sql: every table that belongs to a job cascades on job delete.
// Foreign keys are on for the store's connections (store.go), so DeleteJob
// leaves nothing behind, in the queue or in history.
func TestDeleteJobCascadesToEverything(t *testing.T) {
	st, path := openTestStorePath(t)
	raw := openRaw(t, path)
	ctx := t.Context()

	queued := createJob(t, st, "queued.job")
	finished := createJob(t, st, "finished.job")

	for _, j := range []store.Job{queued, finished} {
		files := jobFiles(t, st, j.ID)
		err := st.SaveProgress(ctx, store.Progress{
			Files: []store.FileProgress{{
				FileID: files[0].ID, FileSize: 500, Done: bitmapOf(10, 1, 2), Missing: bitmapOf(10, 3), Damaged: 1,
			}},
			Jobs:    []store.JobProgress{{JobID: j.ID, DoneBytes: 100, MissingArticles: 1}},
			Servers: []store.ServerUsage{{JobID: j.ID, ServerID: "srv", Articles: 2, Bytes: 200}},
		})
		if err != nil {
			t.Fatalf("SaveProgress: %v", err)
		}
		if err := st.StartStage(ctx, j.ID, store.StateDownloading, baseTime); err != nil {
			t.Fatalf("StartStage: %v", err)
		}
		if err := st.AppendLog(ctx, j.ID, store.LogEntry{At: baseTime, Stage: store.StateDownloading, Level: "info", Message: "hello"}); err != nil {
			t.Fatalf("AppendLog: %v", err)
		}
	}
	finishedFiles := jobFiles(t, st, finished.ID)
	if err := st.FinishJob(ctx, finishInput(finished, store.StateCompleted, baseTime.Add(time.Minute))); err != nil {
		t.Fatalf("FinishJob: %v", err)
	}
	queuedFiles := jobFiles(t, st, queued.ID)

	// Sanity check that the rows exist before the delete, so the zero counts
	// below mean something.
	if n := rawCount(t, raw, "SELECT COUNT(*) FROM history WHERE job_id = ?", finished.ID); n != 1 {
		t.Fatalf("history rows before delete = %d, want 1", n)
	}
	if n := rawCount(t, raw, "SELECT COUNT(*) FROM segments_done WHERE file_id = ?", queuedFiles[0].ID); n != 1 {
		t.Fatalf("segments_done rows before delete = %d, want 1", n)
	}

	for _, tc := range []struct {
		job   store.Job
		files []store.JobFile
	}{{queued, queuedFiles}, {finished, finishedFiles}} {
		if err := st.DeleteJob(ctx, tc.job.ID); err != nil {
			t.Fatalf("DeleteJob(%s): %v", tc.job.Name, err)
		}
		for _, table := range []string{"jobs", "job_files", "job_servers", "job_stages", "job_log", "history"} {
			col := "job_id"
			if table == "jobs" {
				col = "id"
			}
			if n := rawCount(t, raw, "SELECT COUNT(*) FROM "+table+" WHERE "+col+" = ?", tc.job.ID); n != 0 {
				t.Errorf("%s: %d rows of deleted job %s remain", table, n, tc.job.Name)
			}
		}
		for _, f := range tc.files {
			if n := rawCount(t, raw, "SELECT COUNT(*) FROM segments_done WHERE file_id = ?", f.ID); n != 0 {
				t.Errorf("segments_done: %d rows of deleted job %s remain", n, tc.job.Name)
			}
		}
	}
}

// bitmapOf returns a bitmap of n bits with the given bits set.
func bitmapOf(n int, set ...int) store.Bitmap {
	b := store.NewBitmap(n)
	for _, i := range set {
		b.Set(i)
	}
	return b
}

func TestStoreErrorsAreSentinels(t *testing.T) {
	st := openTestStore(t)
	_, err := st.Job(t.Context(), "does-not-exist")
	if !errors.Is(err, store.ErrNotFound) {
		t.Errorf("Job(unknown) error = %v, want ErrNotFound", err)
	}
	if errors.Is(err, store.ErrConflict) {
		t.Errorf("ErrNotFound must not match ErrConflict")
	}
}
