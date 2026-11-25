package store_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"downstream/internal/store"
)

// historyRow is a row of the history table. The store has no list method
// yet, so these tests read the table with SQL (0001_init.sql).
type historyRow struct {
	name, category, status string
	sizeBytes              int64
	finishedAt             time.Time
	durationSeconds        float64
	outputPath             string
	failureReason          string
	failedStage            string
}

func readHistory(t *testing.T, path, jobID string) (historyRow, int) {
	t.Helper()
	raw := openRaw(t, path)
	n := rawCount(t, raw, "SELECT COUNT(*) FROM history WHERE job_id = ?", jobID)
	if n == 0 {
		return historyRow{}, 0
	}
	var r historyRow
	var finished string
	err := raw.QueryRowContext(t.Context(),
		`SELECT name, category, status, size_bytes, finished_at, duration, output_path, failure_reason, failed_stage
		 FROM history WHERE job_id = ?`, jobID).
		Scan(&r.name, &r.category, &r.status, &r.sizeBytes, &finished, &r.durationSeconds, &r.outputPath, &r.failureReason, &r.failedStage)
	if err != nil {
		t.Fatalf("read history row: %v", err)
	}
	r.finishedAt, err = time.Parse(time.RFC3339Nano, finished)
	if err != nil {
		t.Fatalf("history.finished_at %q is not RFC 3339: %v", finished, err)
	}
	return r, n
}

// jobs.go / history.go: "FinishJob moves a job out of the queue in one
// transaction: it sets the job state to h.Status, FinishedAt,
// FailureReason and OutputPath from h, sets Position to -1 and renumbers
// the queue, inserts the history row, and drops the stored NZB and the
// bitmaps."
//
// M3 (docs/postproc.md, "Changes outside postproc"; HistoryEntry.FailureOutput):
// a failed job keeps its NZB and its bitmaps for a retry, and its
// FailureOutput is saved on the job. A completed job drops them as before.
func TestFinishJob(t *testing.T) {
	tests := []struct {
		name   string
		status store.JobState
		mutate func(*store.HistoryEntry)
	}{
		{"completed", store.StateCompleted, func(h *store.HistoryEntry) {
			h.OutputPath = "/data/complete/Movies/The.Movie.2024"
		}},
		{"failed", store.StateFailed, func(h *store.HistoryEntry) {
			h.OutputPath = ""
			h.FailureReason = "Not enough recovery data to repair 12 missing articles."
			h.FailedStage = store.StateRepairing
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st, path := openTestStorePath(t)
			raw := openRaw(t, path)

			a := createJob(t, st, "A")
			b := createJob(t, st, "B")
			c := createJob(t, st, "C")
			bFiles := jobFiles(t, st, b.ID)
			if err := st.SetJobState(t.Context(), b.ID, store.StateDownloading, ""); err != nil {
				t.Fatalf("SetJobState: %v", err)
			}
			if err := st.SaveProgress(t.Context(), store.Progress{
				Files:   []store.FileProgress{{FileID: bFiles[0].ID, FileSize: 650, Done: bitmapOf(10, 1, 2), Missing: bitmapOf(10, 3)}},
				Jobs:    []store.JobProgress{{JobID: b.ID, DoneBytes: 4000, MissingArticles: 1}},
				Servers: []store.ServerUsage{{JobID: b.ID, ServerID: "srv", Articles: 2, Bytes: 4000}},
			}); err != nil {
				t.Fatalf("SaveProgress: %v", err)
			}

			// Finish the job in the middle of the queue.
			finishedAt := time.Date(2025, 3, 1, 15, 30, 0, 0, time.FixedZone("CEST", 2*3600))
			h := finishInput(b, tt.status, finishedAt)
			tt.mutate(&h)
			if err := st.FinishJob(t.Context(), h); err != nil {
				t.Fatalf("FinishJob: %v", err)
			}

			got := mustJob(t, st, b.ID)
			if got.State != tt.status {
				t.Errorf("State = %q, want %q", got.State, tt.status)
			}
			if got.Position != -1 {
				t.Errorf("Position = %d, want -1", got.Position)
			}
			if !got.FinishedAt.Equal(finishedAt) || got.FinishedAt.Location() != time.UTC {
				t.Errorf("FinishedAt = %v, want %v in UTC", got.FinishedAt, finishedAt.UTC())
			}
			if got.FailureReason != h.FailureReason || got.OutputPath != h.OutputPath {
				t.Errorf("FailureReason, OutputPath = %q, %q; want %q, %q", got.FailureReason, got.OutputPath, h.FailureReason, h.OutputPath)
			}
			if got.SizeBytes != b.SizeBytes || got.DoneBytes != 4000 || got.MissingArticles != 1 || got.Name != "B" {
				t.Errorf("job fields changed by FinishJob: %+v", got)
			}

			// The queue closes the gap.
			wantNames(t, st, "A", "C")
			if got := mustJob(t, st, a.ID); got.Position != 0 {
				t.Errorf("A.Position = %d, want 0", got.Position)
			}
			if got := mustJob(t, st, c.ID); got.Position != 1 {
				t.Errorf("C.Position = %d, want 1", got.Position)
			}

			// The history row (read with SQL, see historyRow).
			row, n := readHistory(t, path, b.ID)
			if n != 1 {
				t.Fatalf("history rows = %d, want 1", n)
			}
			if row.name != "B" || row.category != "Default" || row.status != string(tt.status) ||
				row.sizeBytes != b.SizeBytes || row.outputPath != h.OutputPath ||
				row.failureReason != h.FailureReason || row.failedStage != string(h.FailedStage) {
				t.Errorf("history row = %+v", row)
			}
			if !row.finishedAt.Equal(finishedAt) {
				t.Errorf("history finished_at = %v, want %v", row.finishedAt, finishedAt)
			}
			if row.durationSeconds != 95 {
				t.Errorf("history duration = %v seconds, want 95", row.durationSeconds)
			}

			// jobs.failure_output holds the tool output of a failed stage.
			if got.FailureOutput != h.FailureOutput {
				t.Errorf("Job.FailureOutput = %q, want %q", got.FailureOutput, h.FailureOutput)
			}
			entry, err := st.HistoryEntry(t.Context(), b.ID)
			if err != nil {
				t.Fatalf("HistoryEntry: %v", err)
			}
			if entry.FailureOutput != h.FailureOutput || entry.Status != tt.status || entry.FailedStage != h.FailedStage {
				t.Errorf("HistoryEntry = %+v, want FailureOutput %q, Status %q, FailedStage %q",
					entry, h.FailureOutput, tt.status, h.FailedStage)
			}

			if tt.status == store.StateFailed {
				// A failed job keeps its NZB and bitmaps for a retry.
				nzb, err := st.JobNZB(t.Context(), b.ID)
				if err != nil || string(nzb) != "<nzb>B</nzb>" {
					t.Errorf("JobNZB after FinishJob(failed) = %q, %v; want the stored NZB", nzb, err)
				}
				if n := rawCount(t, raw, "SELECT COUNT(*) FROM jobs WHERE id = ? AND nzb IS NOT NULL", b.ID); n != 1 {
					t.Errorf("nzb column is not kept after FinishJob(failed)")
				}
				for _, f := range bFiles {
					if n := rawCount(t, raw, "SELECT COUNT(*) FROM segments_done WHERE file_id = ?", f.ID); n != 1 {
						t.Errorf("segments_done row of file %s was dropped by FinishJob(failed)", f.Name)
					}
				}
				kept := jobFiles(t, st, b.ID)
				wantBits(t, "rar.Done", kept[0].Done, 10, 1, 2)
				wantBits(t, "rar.Missing", kept[0].Missing, 10, 3)
				wantBits(t, "par2.Done", kept[1].Done, 20)
			} else {
				// A completed job drops the NZB and the bitmaps.
				if _, err := st.JobNZB(t.Context(), b.ID); !errors.Is(err, store.ErrNotFound) {
					t.Errorf("JobNZB after FinishJob: error = %v, want ErrNotFound", err)
				}
				if n := rawCount(t, raw, "SELECT COUNT(*) FROM jobs WHERE id = ? AND nzb IS NOT NULL", b.ID); n != 0 {
					t.Errorf("nzb column is still set after FinishJob")
				}
				for _, f := range bFiles {
					if n := rawCount(t, raw, "SELECT COUNT(*) FROM segments_done WHERE file_id = ?", f.ID); n != 0 {
						t.Errorf("segments_done row of file %s remains after FinishJob", f.Name)
					}
				}
			}

			// The job and its files stay readable: docs/api.md says
			// GET /api/jobs/{id} "works for queued and finished jobs".
			files, err := st.JobFiles(t.Context(), b.ID)
			if err != nil {
				t.Fatalf("JobFiles after FinishJob: %v", err)
			}
			if len(files) != 2 || files[0].Name != bFiles[0].Name || files[1].Name != bFiles[1].Name {
				t.Errorf("JobFiles after FinishJob = %+v, want the 2 original files", files)
			}
			usage, err := st.JobServers(t.Context(), b.ID)
			if err != nil || len(usage) != 1 {
				t.Errorf("JobServers after FinishJob = %+v, %v; want the 1 usage row kept", usage, err)
			}

			// Other jobs keep their NZB.
			if _, err := st.JobNZB(t.Context(), a.ID); err != nil {
				t.Errorf("JobNZB of the unfinished job A: %v", err)
			}
		})
	}
}

func TestFinishJobTwiceConflicts(t *testing.T) {
	st, path := openTestStorePath(t)
	j := createJob(t, st, "A")
	createJob(t, st, "B")

	first := finishInput(j, store.StateCompleted, baseTime)
	if err := st.FinishJob(t.Context(), first); err != nil {
		t.Fatalf("first FinishJob: %v", err)
	}

	second := finishInput(j, store.StateFailed, baseTime.Add(time.Hour))
	second.FailureReason = "should not be stored"
	if err := st.FinishJob(t.Context(), second); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("second FinishJob: error = %v, want ErrConflict", err)
	}

	// The second call changed nothing.
	got := mustJob(t, st, j.ID)
	if got.State != store.StateCompleted || got.FailureReason != "" || !got.FinishedAt.Equal(baseTime) {
		t.Errorf("job after the rejected FinishJob = %+v", got)
	}
	row, n := readHistory(t, path, j.ID)
	if n != 1 || row.status != string(store.StateCompleted) {
		t.Errorf("history after the rejected FinishJob: %d rows, status %q; want 1, completed", n, row.status)
	}
	wantNames(t, st, "B")
}

func TestFinishJobUnknown(t *testing.T) {
	st := openTestStore(t)
	h := store.HistoryEntry{JobID: "nope", Name: "x", Category: "Default", Status: store.StateCompleted, FinishedAt: baseTime}
	if err := st.FinishJob(t.Context(), h); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("FinishJob(unknown): error = %v, want ErrNotFound", err)
	}
}

func TestFinishJobEveryPositionRenumbers(t *testing.T) {
	names := []string{"A", "B", "C", "D"}
	for i, finish := range names {
		t.Run("finish "+finish, func(t *testing.T) {
			st := openTestStore(t)
			var jobs []store.Job
			for _, n := range names {
				jobs = append(jobs, createJob(t, st, n))
			}
			if err := st.FinishJob(t.Context(), finishInput(jobs[i], store.StateCompleted, baseTime)); err != nil {
				t.Fatalf("FinishJob: %v", err)
			}
			want := slices.Delete(slices.Clone(names), i, i+1)
			wantNames(t, st, want...)

			// A new job goes to the end of the renumbered queue.
			if j := createJob(t, st, "E"); j.Position != 3 {
				t.Errorf("Position of a new job = %d, want 3", j.Position)
			}
		})
	}
}

// history.go: "StartStage records that a job entered a stage at the given
// time and closes the previous open stage of that job with its duration."
func TestStages(t *testing.T) {
	st := openTestStore(t)
	j := createJob(t, st, "stages")
	other := createJob(t, st, "other")

	empty, err := st.JobStages(t.Context(), j.ID)
	if err != nil {
		t.Fatalf("JobStages before any stage: %v", err)
	}
	if len(empty) != 0 {
		t.Errorf("JobStages before any stage = %+v, want none", empty)
	}

	zone := time.FixedZone("CEST", 2*3600)
	t0 := baseTime
	t1 := t0.Add(90 * time.Second)
	t2 := t1.Add(30 * time.Second)
	t3 := t2.Add(3 * time.Hour) // a long stage

	steps := []struct {
		stage store.JobState
		at    time.Time
		want  []store.StageTiming // expected JobStages after this step
	}{
		{store.StateDownloading, t0.In(zone), []store.StageTiming{
			{Stage: store.StateDownloading, StartedAt: t0, Duration: 0},
		}},
		{store.StateVerifying, t1, []store.StageTiming{
			{Stage: store.StateDownloading, StartedAt: t0, Duration: 90 * time.Second},
			{Stage: store.StateVerifying, StartedAt: t1, Duration: 0},
		}},
		{store.StateRepairing, t2, []store.StageTiming{
			{Stage: store.StateDownloading, StartedAt: t0, Duration: 90 * time.Second},
			{Stage: store.StateVerifying, StartedAt: t1, Duration: 30 * time.Second},
			{Stage: store.StateRepairing, StartedAt: t2, Duration: 0},
		}},
		{store.StateExtracting, t3, []store.StageTiming{
			{Stage: store.StateDownloading, StartedAt: t0, Duration: 90 * time.Second},
			{Stage: store.StateVerifying, StartedAt: t1, Duration: 30 * time.Second},
			{Stage: store.StateRepairing, StartedAt: t2, Duration: 3 * time.Hour},
			{Stage: store.StateExtracting, StartedAt: t3, Duration: 0},
		}},
	}
	for _, s := range steps {
		if err := st.StartStage(t.Context(), j.ID, s.stage, s.at); err != nil {
			t.Fatalf("StartStage(%s): %v", s.stage, err)
		}
		got, err := st.JobStages(t.Context(), j.ID)
		if err != nil {
			t.Fatalf("JobStages after %s: %v", s.stage, err)
		}
		if len(got) != len(s.want) {
			t.Fatalf("after %s: JobStages = %+v, want %d stages", s.stage, got, len(s.want))
		}
		for i, w := range s.want {
			g := got[i]
			if g.Stage != w.Stage || !g.StartedAt.Equal(w.StartedAt) || g.StartedAt.Location() != time.UTC {
				t.Errorf("after %s: stage %d = %+v, want %s starting %v (UTC)", s.stage, i, g, w.Stage, w.StartedAt)
			}
			if d := g.Duration - w.Duration; d < -time.Millisecond || d > time.Millisecond {
				t.Errorf("after %s: stage %d (%s) Duration = %v, want %v", s.stage, i, g.Stage, g.Duration, w.Duration)
			}
		}
	}

	// Stages are per job.
	if got, err := st.JobStages(t.Context(), other.ID); err != nil || len(got) != 0 {
		t.Errorf("JobStages of another job = %+v, %v; want none", got, err)
	}
}

// A stage can be entered again (retry, or paused and resumed); each entry is
// its own row in order of start.
func TestStagesRepeatedStage(t *testing.T) {
	st := openTestStore(t)
	j := createJob(t, st, "repeat")

	seq := []struct {
		stage store.JobState
		at    time.Time
	}{
		{store.StateDownloading, baseTime},
		{store.StatePaused, baseTime.Add(10 * time.Second)},
		{store.StateDownloading, baseTime.Add(70 * time.Second)},
	}
	for _, s := range seq {
		if err := st.StartStage(t.Context(), j.ID, s.stage, s.at); err != nil {
			t.Fatalf("StartStage(%s): %v", s.stage, err)
		}
	}
	got, err := st.JobStages(t.Context(), j.ID)
	if err != nil {
		t.Fatalf("JobStages: %v", err)
	}
	wantStages := []store.JobState{store.StateDownloading, store.StatePaused, store.StateDownloading}
	wantDur := []time.Duration{10 * time.Second, 60 * time.Second, 0}
	if len(got) != 3 {
		t.Fatalf("JobStages = %+v, want 3 entries", got)
	}
	for i := range got {
		if got[i].Stage != wantStages[i] || got[i].Duration != wantDur[i] {
			t.Errorf("stage %d = %+v, want %s with duration %v", i, got[i], wantStages[i], wantDur[i])
		}
	}
}

func TestLog(t *testing.T) {
	st := openTestStore(t)
	j := createJob(t, st, "log")
	other := createJob(t, st, "other")

	empty, err := st.JobLog(t.Context(), j.ID)
	if err != nil {
		t.Fatalf("JobLog before any entry: %v", err)
	}
	if len(empty) != 0 {
		t.Errorf("JobLog before any entry = %+v, want none", empty)
	}

	zone := time.FixedZone("CEST", 2*3600)
	entries := []store.LogEntry{
		{At: baseTime, Stage: store.StateDownloading, Level: "info", Message: "Started downloading 2 files."},
		{At: baseTime.Add(time.Second).In(zone), Stage: store.StateDownloading, Level: "warn", Message: "Article <abc@example> missing on server 1;\nfalling back to server 2."},
		{At: baseTime.Add(2 * time.Second), Stage: store.StateRepairing, Level: "error", Message: `Ünïcödé "quotes" and 'apostrophes'; DROP TABLE job_log;--`},
		{At: baseTime.Add(2 * time.Second), Stage: store.StateRepairing, Level: "info", Message: ""},
	}
	for _, e := range entries {
		if err := st.AppendLog(t.Context(), j.ID, e); err != nil {
			t.Fatalf("AppendLog: %v", err)
		}
	}
	if err := st.AppendLog(t.Context(), other.ID, store.LogEntry{At: baseTime, Stage: store.StateQueued, Level: "info", Message: "not mine"}); err != nil {
		t.Fatalf("AppendLog(other): %v", err)
	}

	// jobs: "JobLog returns a job's stage log, oldest first."
	got, err := st.JobLog(t.Context(), j.ID)
	if err != nil {
		t.Fatalf("JobLog: %v", err)
	}
	if len(got) != len(entries) {
		t.Fatalf("JobLog returned %d entries, want %d: %+v", len(got), len(entries), got)
	}
	for i, want := range entries {
		g := got[i]
		if !g.At.Equal(want.At) || g.At.Location() != time.UTC || g.Stage != want.Stage || g.Level != want.Level || g.Message != want.Message {
			t.Errorf("entry %d = %+v, want %+v", i, g, want)
		}
	}

	gotOther, err := st.JobLog(t.Context(), other.ID)
	if err != nil {
		t.Fatalf("JobLog(other): %v", err)
	}
	if len(gotOther) != 1 || gotOther[0].Message != "not mine" {
		t.Errorf("JobLog(other) = %+v, want its single entry", gotOther)
	}
}

func TestLogKeepsAppendOrderForEqualTimes(t *testing.T) {
	st := openTestStore(t)
	j := createJob(t, st, "same-second")
	const n = 25
	for i := range n {
		e := store.LogEntry{At: baseTime, Stage: store.StateDownloading, Level: "info", Message: string(rune('a' + i))}
		if err := st.AppendLog(t.Context(), j.ID, e); err != nil {
			t.Fatalf("AppendLog: %v", err)
		}
	}
	got, err := st.JobLog(t.Context(), j.ID)
	if err != nil {
		t.Fatalf("JobLog: %v", err)
	}
	if len(got) != n {
		t.Fatalf("JobLog returned %d entries, want %d", len(got), n)
	}
	for i, e := range got {
		if want := string(rune('a' + i)); e.Message != want {
			t.Errorf("entry %d = %q, want %q (entries with the same time stay in append order)", i, e.Message, want)
		}
	}
}

// FinishJob takes the history category from the job's category row, not
// from the caller's in-memory name, so a rename that the caller has not
// seen yet cannot leave a stale name in the history.
func TestFinishJobUsesCurrentCategoryName(t *testing.T) {
	st, path := openTestStorePath(t)
	cat := mustCategory(t, st, store.CategoryInput{Name: "Movies", PostProcess: true})
	in := newJobInput("renamed")
	in.Category = "Movies"
	j, err := st.CreateJob(t.Context(), in)
	if err != nil {
		t.Fatalf("CreateJob: %v", err)
	}
	if _, err := st.UpdateCategory(t.Context(), cat.ID, store.CategoryInput{Name: "Films", PostProcess: true}); err != nil {
		t.Fatalf("UpdateCategory: %v", err)
	}
	h := finishInput(j, store.StateCompleted, baseTime)
	h.Category = "Movies" // the engine's stale in-memory name
	if err := st.FinishJob(t.Context(), h); err != nil {
		t.Fatalf("FinishJob: %v", err)
	}
	row, n := readHistory(t, path, j.ID)
	if n != 1 || row.category != "Films" {
		t.Errorf("history category = %q (rows %d), want %q", row.category, n, "Films")
	}
	page, err := st.ListHistory(t.Context(), store.HistoryFilter{Category: "Films"})
	if err != nil || len(page.Items) != 1 {
		t.Errorf("ListHistory(Category=Films) = %d items, err %v; want 1", len(page.Items), err)
	}
}
