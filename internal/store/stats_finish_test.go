package store_test

// FinishJobWithDamage doc comment, "Statistics (M13)": every finished job
// gets one job_stats row, written in the finish transaction. These tests
// read the table through a raw connection.

import (
	"context"
	"errors"
	"testing"
	"time"

	"downstream/internal/store"
)

// stageAt is a stage the engine started sec seconds after baseTime.
type stageAt struct {
	stage store.JobState
	sec   int
}

// startStages records the stages like the engine does.
func startStages(t *testing.T, st *store.Store, jobID string, stages ...stageAt) {
	t.Helper()
	for _, s := range stages {
		if err := st.StartStage(t.Context(), jobID, s.stage, baseTime.Add(time.Duration(s.sec)*time.Second)); err != nil {
			t.Fatalf("StartStage(%s, %s): %v", jobID, s.stage, err)
		}
	}
}

// finishers are the entry points that reach the job_stats write.
var finishers = []struct {
	name   string
	finish func(context.Context, *store.Store, store.HistoryEntry) error
}{
	{"FinishJob", func(ctx context.Context, st *store.Store, h store.HistoryEntry) error {
		return st.FinishJob(ctx, h)
	}},
	{"FinishJobWithDamage", func(ctx context.Context, st *store.Store, h store.HistoryEntry) error {
		return st.FinishJobWithDamage(ctx, h, nil)
	}},
	{"FinishJobWithDamage with a file count", func(ctx context.Context, st *store.Store, h store.HistoryEntry) error {
		files, err := st.JobFiles(ctx, h.JobID)
		if err != nil {
			return err
		}
		return st.FinishJobWithDamage(ctx, h, []store.FileDamage{{FileID: files[0].ID, Damaged: 2}})
	}},
}

// finishable creates a queued search job of the category TV from the
// indexer NZBgeek with three missing articles, ready to finish.
func finishable(t *testing.T, st *store.Store, name string) store.Job {
	t.Helper()
	mustCategory(t, st, store.CategoryInput{Name: "TV", Folder: "TV"})
	in := newJobInput(name)
	in.Category = "TV"
	in.Source = store.SourceSearch
	in.Indexer = "NZBgeek"
	job, err := st.CreateJob(t.Context(), in)
	if err != nil {
		t.Fatalf("CreateJob(%q): %v", name, err)
	}
	if err := st.SaveProgress(t.Context(), store.Progress{
		Jobs: []store.JobProgress{{JobID: job.ID, MissingArticles: 3}},
	}); err != nil {
		t.Fatalf("SaveProgress (missing articles): %v", err)
	}
	return job
}

// docs/api.md "Statistics" and the FinishJobWithDamage doc comment: the
// row takes status, failed_stage, size, day and finished_at from the entry,
// category from the job, source, indexer and article counts from the job,
// and each stage column is the sum of that stage's durations, NULL when the
// job never ran it. The stage still open at the finish counts up to
// FinishedAt.
func TestFinishWritesJobStats(t *testing.T) {
	tests := []struct {
		name        string
		stages      []stageAt
		finishSec   int
		status      store.JobState
		failedStage store.JobState
		// Wanted stage seconds; nil is NULL.
		download, verify, repair, extract *float64
	}{
		{
			name: "completed with every stage",
			stages: []stageAt{
				{store.StateDownloading, 0}, {store.StateVerifying, 100}, {store.StateRepairing, 130},
				{store.StateExtracting, 140}, {store.StateCleaning, 200},
			},
			finishSec: 210, status: store.StateCompleted,
			download: secs(100), verify: secs(30), repair: secs(10), extract: secs(60),
		},
		{
			// Verifying always runs, repair and extract only when needed.
			name:      "completed without repair or extract",
			stages:    []stageAt{{store.StateDownloading, 0}, {store.StateVerifying, 100}, {store.StateCleaning, 110}},
			finishSec: 120, status: store.StateCompleted,
			download: secs(100), verify: secs(10),
		},
		{
			name:      "completed after the download only",
			stages:    []stageAt{{store.StateDownloading, 0}, {store.StateCleaning, 50}},
			finishSec: 60, status: store.StateCompleted,
			download: secs(50),
		},
		{
			// FinishJobWithDamage: "The stage still open here ... counts up
			// to h.FinishedAt."
			name:      "failed while verifying, stage still open",
			stages:    []stageAt{{store.StateDownloading, 0}, {store.StateVerifying, 100}},
			finishSec: 107, status: store.StateFailed, failedStage: store.StateVerifying,
			download: secs(100), verify: secs(7),
		},
		{
			name:      "failed while downloading, only stage still open",
			stages:    []stageAt{{store.StateDownloading, 0}},
			finishSec: 45, status: store.StateFailed, failedStage: store.StateDownloading,
			download: secs(45),
		},
		{
			name:      "failed while repairing",
			stages:    []stageAt{{store.StateDownloading, 0}, {store.StateVerifying, 100}, {store.StateRepairing, 120}},
			finishSec: 150, status: store.StateFailed, failedStage: store.StateRepairing,
			download: secs(100), verify: secs(20), repair: secs(30),
		},
		{
			name:      "failed with no stage rows at all",
			finishSec: 5, status: store.StateFailed, failedStage: store.StateDownloading,
		},
		{
			// A stage that ran for zero seconds is 0, not NULL ("NULL when
			// the job has no row of that stage").
			name:      "a stage of zero seconds is not NULL",
			stages:    []stageAt{{store.StateDownloading, 0}, {store.StateVerifying, 10}, {store.StateRepairing, 10}, {store.StateCleaning, 20}},
			finishSec: 25, status: store.StateCompleted,
			download: secs(10), verify: secs(0), repair: secs(10),
		},
	}
	for _, fin := range finishers {
		for _, tt := range tests {
			t.Run(fin.name+"/"+tt.name, func(t *testing.T) {
				st, path := openTestStorePath(t)
				raw := openRaw(t, path)
				job := finishable(t, st, "stats.job")
				startStages(t, st, job.ID, tt.stages...)
				finishedAt := baseTime.Add(time.Duration(tt.finishSec) * time.Second)
				h := finishInput(job, tt.status, finishedAt)
				// The row takes these from the entry, not from the job.
				h.SizeBytes = 12345
				h.Category = "ignored: the history row reads the job's category"
				if tt.status == store.StateFailed {
					h.OutputPath, h.FailureReason, h.FailedStage = "", "it failed", tt.failedStage
				}

				if err := fin.finish(t.Context(), st, h); err != nil {
					t.Fatalf("finish: %v", err)
				}

				row, ok := readJobStat(t, raw, job.ID)
				if !ok {
					t.Fatal("no job_stats row after the finish")
				}
				if row.Status != string(tt.status) {
					t.Errorf("status = %q, want %q", row.Status, tt.status)
				}
				if row.FailedStage != string(tt.failedStage) {
					t.Errorf("failed_stage = %q, want %q", row.FailedStage, tt.failedStage)
				}
				wantFinishedAt(t, row.FinishedAt, finishedAt)
				if want := localDay(finishedAt); row.Day != want {
					t.Errorf("day = %q, want the local day %q", row.Day, want)
				}
				if row.Category != "TV" {
					t.Errorf("category = %q, want the job's category name TV", row.Category)
				}
				if row.Source != "search" || row.Indexer != "NZBgeek" {
					t.Errorf("source, indexer = %q, %q, want search, NZBgeek", row.Source, row.Indexer)
				}
				if row.Size != 12345 {
					t.Errorf("size_bytes = %d, want 12345 (from the entry)", row.Size)
				}
				if row.Missing != 3 || row.Total != int64(job.TotalArticles) || row.Total == 0 {
					t.Errorf("missing, total articles = %d, %d; want 3, %d (from the job, not 0)", row.Missing, row.Total, job.TotalArticles)
				}
				if row.Downloaded != 0 {
					t.Errorf("downloaded_bytes = %d, want 0 (job_servers is empty)", row.Downloaded)
				}
				wantNullSecs(t, "download_secs", row.Download, tt.download)
				wantNullSecs(t, "verify_secs", row.Verify, tt.verify)
				wantNullSecs(t, "repair_secs", row.Repair, tt.repair)
				wantNullSecs(t, "extract_secs", row.Extract, tt.extract)
				if n := rawCount(t, raw, "SELECT COUNT(*) FROM job_stats"); n != 1 {
					t.Errorf("job_stats has %d rows, want 1", n)
				}
			})
		}
	}
}

// A job from an upload or URL has no indexer, and a job in the Default
// category is counted under its stored name.
func TestFinishJobStatsWithoutIndexerInDefaultCategory(t *testing.T) {
	st, path := openTestStorePath(t)
	raw := openRaw(t, path)
	job := createJob(t, st, "plain.upload")
	if err := st.FinishJob(t.Context(), finishInput(job, store.StateCompleted, baseTime)); err != nil {
		t.Fatalf("FinishJob: %v", err)
	}
	row, ok := readJobStat(t, raw, job.ID)
	if !ok {
		t.Fatal("no job_stats row after the finish")
	}
	if row.Source != "upload" || row.Indexer != "" || row.Category != "Default" {
		t.Errorf("source, indexer, category = %q, %q, %q; want upload, empty, Default", row.Source, row.Indexer, row.Category)
	}
	if row.Download.Valid || row.Verify.Valid || row.Repair.Valid || row.Extract.Valid {
		t.Errorf("stage seconds = %+v, want all NULL for a job without stage rows", row)
	}
}

// The day is the local day of FinishedAt, not the UTC day.
func TestFinishJobStatsDayIsLocal(t *testing.T) {
	tests := []struct {
		name string
		at   time.Time
		want string
	}{
		{"late evening local", at(1, 23, 30), "2025-03-01"},
		{"just after local midnight", at(2, 0, 30), "2025-03-02"},
		{"midday local", at(2, 12, 0), "2025-03-02"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st, path := openTestStorePath(t)
			job := createJob(t, st, "day")
			if err := st.FinishJob(t.Context(), finishInput(job, store.StateCompleted, tt.at)); err != nil {
				t.Fatalf("FinishJob: %v", err)
			}
			row, _ := readJobStat(t, openRaw(t, path), job.ID)
			if row.Day != tt.want {
				t.Errorf("day = %q, want %q", row.Day, tt.want)
			}
		})
	}
}

// FinishJobWithDamage: "downloaded_bytes: SUM(job_servers.bytes) of the
// job", over every server, also one that was deleted since.
func TestFinishJobStatsDownloadedBytesFromJobServers(t *testing.T) {
	st, path := openTestStorePath(t)
	raw := openRaw(t, path)
	a, b := namedServer(t, st, "A"), namedServer(t, st, "B")
	job := finishable(t, st, "bytes")
	other := createJob(t, st, "bytes.other")
	for _, p := range []store.Progress{
		{At: at(1, 12, 0), Servers: []store.ServerUsage{
			{JobID: job.ID, ServerID: a.ID, Articles: 10, Bytes: 1000},
			{JobID: job.ID, ServerID: b.ID, Articles: 5, Bytes: 500},
			{JobID: other.ID, ServerID: a.ID, Articles: 1, Bytes: 77777},
		}},
		{At: at(1, 12, 5), Servers: []store.ServerUsage{{JobID: job.ID, ServerID: a.ID, Articles: 1, Bytes: 40}}},
	} {
		if err := st.SaveProgress(t.Context(), p); err != nil {
			t.Fatalf("SaveProgress: %v", err)
		}
	}
	if err := st.DeleteServer(t.Context(), b.ID); err != nil {
		t.Fatalf("DeleteServer: %v", err)
	}

	if err := st.FinishJob(t.Context(), finishInput(job, store.StateCompleted, at(1, 13, 0))); err != nil {
		t.Fatalf("FinishJob: %v", err)
	}

	row, ok := readJobStat(t, raw, job.ID)
	if !ok {
		t.Fatal("no job_stats row after the finish")
	}
	if row.Downloaded != 1540 {
		t.Errorf("downloaded_bytes = %d, want 1540 (1000 + 500 + 40 of this job, not the other job's)", row.Downloaded)
	}
}

// FinishJobWithDamage doc comment: "One row per job: a retried job
// replaces its earlier failure with its final outcome", "RequeueJob leaves
// job_stats alone, so a failure stays counted while its retry runs", and
// byte and stage columns "add up over every run of the job", while
// missing_articles and total_articles are those of the last run.
func TestFinishJobStatsRetryKeepsOneRow(t *testing.T) {
	tests := []struct {
		name        string
		second      store.JobState
		secondStage store.JobState
		stages      []stageAt
		finishSec   int
		wantVerify  float64
		wantRepair  *float64
		wantExtract *float64
	}{
		{
			name: "the retry completes", second: store.StateCompleted,
			stages:     []stageAt{{store.StateVerifying, 1000}, {store.StateRepairing, 1020}},
			finishSec:  1030,
			wantVerify: 30, wantRepair: secs(10),
		},
		{
			// undoRetry: the engine finishes the job again as failed.
			name: "the retry fails again in another stage", second: store.StateFailed, secondStage: store.StateExtracting,
			stages:     []stageAt{{store.StateVerifying, 1000}, {store.StateExtracting, 1020}},
			finishSec:  1030,
			wantVerify: 30, wantExtract: secs(10),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st, path := openTestStorePath(t)
			raw := openRaw(t, path)
			ctx := t.Context()
			srv := namedServer(t, st, "A")
			job := finishable(t, st, "retried")

			// First run: 100 bytes, fails while verifying with 4 missing.
			if err := st.SaveProgress(ctx, store.Progress{
				At:      at(1, 12, 0),
				Jobs:    []store.JobProgress{{JobID: job.ID, MissingArticles: 4}},
				Servers: []store.ServerUsage{{JobID: job.ID, ServerID: srv.ID, Articles: 1, Bytes: 100}},
			}); err != nil {
				t.Fatalf("SaveProgress: %v", err)
			}
			startStages(t, st, job.ID, stageAt{store.StateDownloading, 0}, stageAt{store.StateVerifying, 100})
			firstAt := baseTime.Add(110 * time.Second)
			h := finishInput(job, store.StateFailed, firstAt)
			h.OutputPath, h.FailureReason, h.FailedStage = "", "verify failed", store.StateVerifying
			if err := st.FinishJob(ctx, h); err != nil {
				t.Fatalf("first FinishJob: %v", err)
			}
			// The engine starts the terminal stage after the finish.
			startStages(t, st, job.ID, stageAt{store.StateFailed, 110})
			first, ok := readJobStat(t, raw, job.ID)
			if !ok || first.Status != "failed" || first.FailedStage != "verifying" || first.Downloaded != 100 || first.Missing != 4 {
				t.Fatalf("row after the first finish = %+v (exists %v), want failed in verifying with 100 bytes and 4 missing", first, ok)
			}
			wantNullSecs(t, "first download_secs", first.Download, secs(100))
			wantNullSecs(t, "first verify_secs", first.Verify, secs(10))

			// Retry: requeue leaves the row alone.
			if _, err := st.RequeueJob(ctx, job.ID, store.StateVerifying); err != nil {
				t.Fatalf("RequeueJob: %v", err)
			}
			if got, _ := readJobStat(t, raw, job.ID); got != first {
				t.Errorf("row after RequeueJob = %+v, want it unchanged %+v (the failure stays counted while the retry runs)", got, first)
			}

			// Second run: 50 more bytes, 1 missing article.
			if err := st.SaveProgress(ctx, store.Progress{
				At:      at(2, 12, 0),
				Jobs:    []store.JobProgress{{JobID: job.ID, MissingArticles: 1}},
				Servers: []store.ServerUsage{{JobID: job.ID, ServerID: srv.ID, Articles: 1, Bytes: 50}},
			}); err != nil {
				t.Fatalf("SaveProgress (retry): %v", err)
			}
			startStages(t, st, job.ID, tt.stages...)
			secondAt := baseTime.Add(time.Duration(tt.finishSec) * time.Second)
			h2 := finishInput(job, tt.second, secondAt)
			h2.SizeBytes = 999
			if tt.second == store.StateFailed {
				h2.OutputPath, h2.FailureReason, h2.FailedStage = "", "extract failed", tt.secondStage
			}
			if err := st.FinishJob(ctx, h2); err != nil {
				t.Fatalf("second FinishJob: %v", err)
			}

			if n := rawCount(t, raw, "SELECT COUNT(*) FROM job_stats WHERE job_id = ?", job.ID); n != 1 {
				t.Fatalf("job_stats has %d rows of the job, want 1", n)
			}
			got, _ := readJobStat(t, raw, job.ID)
			if got.Status != string(tt.second) || got.FailedStage != string(tt.secondStage) {
				t.Errorf("status, failed_stage = %q, %q; want the final outcome %q, %q", got.Status, got.FailedStage, tt.second, tt.secondStage)
			}
			wantFinishedAt(t, got.FinishedAt, secondAt)
			if got.Day != localDay(secondAt) || got.Size != 999 {
				t.Errorf("day, size_bytes = %q, %d; want %q, 999 (the final run replaces every column)", got.Day, got.Size, localDay(secondAt))
			}
			if got.Downloaded != 150 {
				t.Errorf("downloaded_bytes = %d, want 150 (adds up over both runs)", got.Downloaded)
			}
			if got.Missing != 1 {
				t.Errorf("missing_articles = %d, want 1 (the last run)", got.Missing)
			}
			wantNullSecs(t, "download_secs", got.Download, secs(100))
			wantNullSecs(t, "verify_secs", got.Verify, secs(tt.wantVerify))
			wantNullSecs(t, "repair_secs", got.Repair, tt.wantRepair)
			wantNullSecs(t, "extract_secs", got.Extract, tt.wantExtract)
		})
	}
}

// A finish that fails writes no job_stats row, and one that succeeds does
// not disturb the row of another job.
func TestFinishJobStatsOnlyOnSuccessfulFinish(t *testing.T) {
	st, path := openTestStorePath(t)
	raw := openRaw(t, path)
	ctx := t.Context()
	job := createJob(t, st, "once")

	missing := finishInput(job, store.StateCompleted, baseTime)
	missing.JobID = "no-such-job"
	if err := st.FinishJob(ctx, missing); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("FinishJob of an unknown job = %v, want ErrNotFound", err)
	}
	if n := rawCount(t, raw, "SELECT COUNT(*) FROM job_stats"); n != 0 {
		t.Errorf("job_stats has %d rows after a failed finish, want 0", n)
	}

	if err := st.FinishJob(ctx, finishInput(job, store.StateCompleted, baseTime)); err != nil {
		t.Fatalf("FinishJob: %v", err)
	}
	first, _ := readJobStat(t, raw, job.ID)

	again := finishInput(job, store.StateFailed, baseTime.Add(time.Hour))
	again.FailedStage = store.StateRepairing
	if err := st.FinishJob(ctx, again); !errors.Is(err, store.ErrConflict) {
		t.Errorf("FinishJob of a finished job = %v, want ErrConflict", err)
	}
	if got, _ := readJobStat(t, raw, job.ID); got != first {
		t.Errorf("row after a conflicting finish = %+v, want it unchanged %+v", got, first)
	}
	if n := rawCount(t, raw, "SELECT COUNT(*) FROM job_stats"); n != 1 {
		t.Errorf("job_stats has %d rows, want 1", n)
	}
}
