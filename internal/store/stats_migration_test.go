package store_test

import (
	"path/filepath"
	"testing"
	"time"

	"downstream/internal/store"
)

// 0006_stats.sql upgrades a version-5 database: job_stats is backfilled
// from history, jobs, job_stages and job_servers; server_usage keeps its
// rows, gains server_name (the server's name, ” for a server that is
// already gone) and missing = 0 and loses its cascade; indexer_usage is
// created empty; jobs.indexer is ” for existing jobs.
//
// The version-5 file is made by taking a current database and putting the
// schema of 0001 to 0005 back: dropping job_stats, indexer_usage and
// jobs.indexer, and rebuilding server_usage as 0005 created it.
func TestMigration0006BackfillsStatistics(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v5.db")
	st := openUnmanaged(t, path)
	ctx := t.Context()

	eweka := namedServer(t, st, "Eweka")
	backupIn := baseServerInput()
	backupIn.Name = "Backup"
	backup, err := st.CreateServer(ctx, backupIn)
	if err != nil {
		t.Fatalf("CreateServer: %v", err)
	}
	mustCategory(t, st, store.CategoryInput{Name: "TV", Folder: "TV"})

	stageAt := func(id string, stage store.JobState, ts time.Time) {
		t.Helper()
		if err := st.StartStage(ctx, id, stage, ts); err != nil {
			t.Fatalf("StartStage(%s, %s): %v", id, stage, err)
		}
	}
	finish := func(job store.Job, status store.JobState, ts time.Time, failedStage store.JobState) {
		t.Helper()
		h := finishInput(job, status, ts)
		if status == store.StateFailed {
			h.OutputPath, h.FailureReason, h.FailedStage = "", "failed", failedStage
		}
		if err := st.FinishJob(ctx, h); err != nil {
			t.Fatalf("FinishJob(%s): %v", job.Name, err)
		}
	}

	// J1: completed, every stage, two servers, a search grab.
	in := newJobInput("backfill.one")
	in.Category, in.Source, in.Indexer = "TV", store.SourceSearch, "NZBgeek"
	j1, err := st.CreateJob(ctx, in)
	if err != nil {
		t.Fatalf("CreateJob: %v", err)
	}
	if err := st.SaveProgress(ctx, store.Progress{
		At:   at(1, 10, 0),
		Jobs: []store.JobProgress{{JobID: j1.ID, MissingArticles: 2}},
		Servers: []store.ServerUsage{
			{JobID: j1.ID, ServerID: eweka.ID, Articles: 7, Bytes: 700},
			{JobID: j1.ID, ServerID: backup.ID, Articles: 3, Bytes: 300},
		},
	}); err != nil {
		t.Fatalf("SaveProgress: %v", err)
	}
	t0 := at(1, 10, 0)
	stageAt(j1.ID, store.StateDownloading, t0)
	stageAt(j1.ID, store.StateVerifying, t0.Add(100*time.Second))
	stageAt(j1.ID, store.StateRepairing, t0.Add(130*time.Second))
	stageAt(j1.ID, store.StateExtracting, t0.Add(140*time.Second))
	stageAt(j1.ID, store.StateCleaning, t0.Add(200*time.Second))
	finish(j1, store.StateCompleted, t0.Add(210*time.Second), "")
	stageAt(j1.ID, store.StateCompleted, t0.Add(210*time.Second))

	// J2: failed while downloading; the terminal stage row closes the
	// download after 45 seconds.
	j2 := createJob(t, st, "backfill.two")
	t1 := at(2, 10, 0)
	stageAt(j2.ID, store.StateDownloading, t1)
	finish(j2, store.StateFailed, t1.Add(45*time.Second), store.StateDownloading)
	stageAt(j2.ID, store.StateFailed, t1.Add(45*time.Second))

	// J3: failed while verifying; the stage is still open (no terminal
	// row), so the backfill counts it up to finished_at.
	j3 := createJob(t, st, "backfill.three")
	t2 := at(2, 15, 0)
	stageAt(j3.ID, store.StateDownloading, t2)
	stageAt(j3.ID, store.StateVerifying, t2.Add(100*time.Second))
	finish(j3, store.StateFailed, t2.Add(107*time.Second), store.StateVerifying)

	// J4: still queued, no history row: not in job_stats.
	j4 := createJob(t, st, "backfill.queued")

	// J5: completed late in the evening, without any stage row.
	j5 := createJob(t, st, "backfill.five")
	t5 := at(3, 23, 30)
	finish(j5, store.StateCompleted, t5, "")

	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	raw := openRaw(t, path)
	for _, q := range []string{
		"DROP TABLE job_stats",
		"DROP TABLE indexer_usage",
		"ALTER TABLE jobs DROP COLUMN indexer",
		"DROP TABLE server_usage",
		`CREATE TABLE server_usage (
			server_id TEXT    NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
			day       TEXT    NOT NULL,
			articles  INTEGER NOT NULL DEFAULT 0,
			bytes     INTEGER NOT NULL DEFAULT 0,
			PRIMARY KEY (server_id, day)
		)`,
		"PRAGMA user_version = 5",
	} {
		rawExec(t, raw, q)
	}
	for _, r := range []struct {
		id, day  string
		articles int
		bytes    int64
	}{
		{eweka.ID, "2025-03-01", 5, 500},
		{eweka.ID, "2025-03-02", 2, 200},
		{backup.ID, "2025-03-02", 1, 10},
		// A server that was deleted before the upgrade cascaded away in
		// 0005; the raw connection has foreign keys off, so a stray row
		// stands for any row whose server is gone.
		{"gone-id", "2025-03-01", 9, 90},
	} {
		rawExec(t, raw, "INSERT INTO server_usage (server_id, day, articles, bytes) VALUES (?, ?, ?, ?)",
			r.id, r.day, r.articles, r.bytes)
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("close raw: %v", err)
	}

	st2 := openUnmanaged(t, path)
	t.Cleanup(func() {
		if err := st2.Close(); err != nil {
			t.Errorf("Close (after upgrade): %v", err)
		}
	})
	after := openRaw(t, path)
	if v := userVersion(t, after); v != 6 {
		t.Errorf("user_version after upgrade = %d, want 6", v)
	}

	// job_stats: one row per history entry, none for the queued job.
	if n := rawCount(t, after, "SELECT COUNT(*) FROM job_stats"); n != 4 {
		t.Errorf("job_stats has %d rows, want 4 (J1, J2, J3, J5; the queued J4 has no history)", n)
	}
	if _, ok := readJobStat(t, after, j4.ID); ok {
		t.Errorf("job_stats has a row for the queued job")
	}
	checks := []struct {
		name                              string
		job                               store.Job
		finished                          time.Time
		status, failedStage, category     string
		source                            string
		downloaded, missing               int64
		download, verify, repair, extract *float64
	}{
		{"J1 completed with every stage", j1, t0.Add(210 * time.Second), "completed", "", "TV", "search", 1000, 2,
			secs(100), secs(30), secs(10), secs(60)},
		{"J2 failed while downloading", j2, t1.Add(45 * time.Second), "failed", "downloading", "Default", "upload", 0, 0,
			secs(45), nil, nil, nil},
		{"J3 failed while verifying", j3, t2.Add(107 * time.Second), "failed", "verifying", "Default", "upload", 0, 0,
			secs(100), secs(7), nil, nil},
		{"J5 completed without stage rows", j5, t5, "completed", "", "Default", "upload", 0, 0,
			nil, nil, nil, nil},
	}
	for _, c := range checks {
		t.Run(c.name, func(t *testing.T) {
			row, ok := readJobStat(t, after, c.job.ID)
			if !ok {
				t.Fatal("no job_stats row")
			}
			wantFinishedAt(t, row.FinishedAt, c.finished)
			if row.Day != localDay(c.finished) {
				t.Errorf("day = %q, want the local day %q", row.Day, localDay(c.finished))
			}
			if row.Status != c.status || row.FailedStage != c.failedStage || row.Category != c.category || row.Source != c.source {
				t.Errorf("status, failed_stage, category, source = %q, %q, %q, %q; want %q, %q, %q, %q",
					row.Status, row.FailedStage, row.Category, row.Source, c.status, c.failedStage, c.category, c.source)
			}
			if row.Indexer != "" {
				t.Errorf("indexer = %q, want '' (jobs before 0006 have none)", row.Indexer)
			}
			if row.Size != c.job.SizeBytes || row.Total != int64(c.job.TotalArticles) {
				t.Errorf("size_bytes, total_articles = %d, %d; want %d, %d", row.Size, row.Total, c.job.SizeBytes, c.job.TotalArticles)
			}
			if row.Downloaded != c.downloaded || row.Missing != c.missing {
				t.Errorf("downloaded_bytes, missing_articles = %d, %d; want %d, %d", row.Downloaded, row.Missing, c.downloaded, c.missing)
			}
			wantNullSecs(t, "download_secs", row.Download, c.download)
			wantNullSecs(t, "verify_secs", row.Verify, c.verify)
			wantNullSecs(t, "repair_secs", row.Repair, c.repair)
			wantNullSecs(t, "extract_secs", row.Extract, c.extract)
		})
	}

	// jobs.indexer exists and is empty for old jobs.
	if j, err := st2.Job(ctx, j1.ID); err != nil || j.Indexer != "" {
		t.Errorf("Job(J1).Indexer = %q (err %v), want ''", j.Indexer, err)
	}

	// server_usage keeps its rows, with the server's name and missing 0.
	type usageNow struct {
		ServerID, Name, Day string
		Articles            int
		Bytes, Missing      int64
	}
	rows, err := after.QueryContext(ctx,
		"SELECT server_id, server_name, day, articles, bytes, missing FROM server_usage ORDER BY server_id, day")
	if err != nil {
		t.Fatalf("read server_usage: %v", err)
	}
	defer func() { _ = rows.Close() }()
	got := map[usageNow]bool{}
	for rows.Next() {
		var u usageNow
		if err := rows.Scan(&u.ServerID, &u.Name, &u.Day, &u.Articles, &u.Bytes, &u.Missing); err != nil {
			t.Fatalf("scan server_usage: %v", err)
		}
		got[u] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("server_usage rows: %v", err)
	}
	for _, want := range []usageNow{
		{eweka.ID, "Eweka", "2025-03-01", 5, 500, 0},
		{eweka.ID, "Eweka", "2025-03-02", 2, 200, 0},
		{backup.ID, "Backup", "2025-03-02", 1, 10, 0},
		{"gone-id", "", "2025-03-01", 9, 90, 0},
	} {
		if !got[want] {
			t.Errorf("server_usage lacks %+v; has %+v", want, got)
		}
	}
	if len(got) != 4 {
		t.Errorf("server_usage has %d rows, want 4", len(got))
	}

	// indexer_usage exists and is empty; the usage no longer cascades.
	if n := rawCount(t, after, "SELECT COUNT(*) FROM indexer_usage"); n != 0 {
		t.Errorf("indexer_usage has %d rows, want 0", n)
	}
	if err := st2.DeleteServer(ctx, backup.ID); err != nil {
		t.Fatalf("DeleteServer: %v", err)
	}
	if n := rawCount(t, after, "SELECT COUNT(*) FROM server_usage WHERE server_id = ?", backup.ID); n != 1 {
		t.Errorf("server_usage rows of the deleted server = %d, want 1 (no cascade any more)", n)
	}

	// The upgraded database answers Stats.
	stats, err := st2.Stats(ctx, store.StatsQuery{Range: store.StatsRangeAll, Bucket: store.StatsBucketMonth, Now: statsNow})
	if err != nil {
		t.Fatalf("Stats after upgrade: %v", err)
	}
	if stats.Totals.JobsCompleted != 2 || stats.Totals.JobsFailed != 2 || stats.Totals.LifetimeBytes != 800 {
		t.Errorf("Totals after upgrade = %+v, want 2 completed, 2 failed, 800 lifetime bytes", stats.Totals)
	}
}
