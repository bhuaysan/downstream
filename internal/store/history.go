package store

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"time"
)

// HistoryEntry is a finished job as the history lists it.
type HistoryEntry struct {
	JobID    string
	Name     string
	Category string
	// Status is StateCompleted or StateFailed.
	Status        JobState
	SizeBytes     int64
	FinishedAt    time.Time
	Duration      time.Duration
	OutputPath    string
	FailureReason string
	// FailedStage is the state the job failed in, "" when completed.
	FailedStage JobState
	// FailureOutput is the raw tool output of the failed stage. It is
	// saved in jobs.failure_output, not in the history table.
	FailureOutput string
	// Damaged reports whether a delivered segment of the job was damaged
	// (job_files.damaged_segments). Read by HistoryEntry and ListHistory;
	// FinishJob ignores it.
	Damaged bool
}

// StageTiming is one stage a job went through.
type StageTiming struct {
	Stage     JobState
	StartedAt time.Time
	// Duration is 0 while the stage is running.
	Duration time.Duration
	// Open reports that the stage has no saved duration yet: it is
	// running, or it is the terminal stage (completed or failed) that
	// nothing closes.
	Open bool
}

// LogEntry is one line of a job's stage log.
type LogEntry struct {
	At    time.Time
	Stage JobState
	// Level is "info", "warn" or "error".
	Level   string
	Message string
}

// FinishJob moves a job out of the queue in one transaction: it sets the
// job state to h.Status, FinishedAt, FailureReason, FailureOutput and
// OutputPath from h, sets Position to -1 and renumbers the queue, inserts
// the history row (its category name read from the job's category, so
// h.Category is ignored), and, for a completed job, drops the stored NZB and the
// bitmaps. A failed job keeps both, so a retry only fetches what is
// missing. Unknown job: ErrNotFound; a job that already left the queue:
// ErrConflict.
func (s *Store) FinishJob(ctx context.Context, h HistoryEntry) error {
	return s.FinishJobWithDamage(ctx, h, nil)
}

// FileDamage is the number of delivered segments of one job file whose
// data was damaged.
type FileDamage struct {
	FileID  int64
	Damaged int
}

// FinishJobWithDamage is FinishJob that also saves the damaged counts of
// the job's files (job_files.damaged_segments) in the same transaction, so
// HistoryEntry.Damaged reads what the job ended with even when no
// checkpoint saved the counts before. It writes only these counts, never
// the done or missing bitmaps. A file of another job is not touched.
//
// Statistics (M13): every finished job passes here (finishLocked,
// failUnloadable and undoRetry in the engine; FinishJob calls this), so
// the same transaction writes the job's job_stats row after the history
// row, as an upsert on job_id that replaces every column:
//   - finished_at, status and failed_stage from h; size_bytes from h;
//   - day: h.FinishedAt.In(time.Local) as YYYY-MM-DD, as SaveProgress
//     books server_usage;
//   - category: the job's category name, as the history row;
//   - source, indexer, missing_articles and total_articles from jobs;
//   - downloaded_bytes: SUM(job_servers.bytes) of the job;
//   - download_secs, verify_secs, repair_secs, extract_secs: the sums of
//     job_stages.duration for downloading, verifying, repairing and
//     extracting, NULL when the job has no row of that stage (it did not
//     run). The stage still open here (the engine starts the terminal
//     stage only after the finish) counts up to h.FinishedAt.
//
// One row per job: a retried job replaces its earlier failure with its
// final outcome, and finishing it again (undoRetry) is harmless.
// RequeueJob leaves job_stats alone, so a failure stays counted while its
// retry runs. downloaded_bytes and the stage seconds add up over every
// run of the job, because job_servers and job_stages accumulate over
// retries; missing_articles and total_articles are those of the last run.
func (s *Store) FinishJobWithDamage(ctx context.Context, h HistoryEntry, files []FileDamage) error {
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		var pos sql.NullInt64
		if err := tx.QueryRowContext(ctx, "SELECT position FROM jobs WHERE id = ?", h.JobID).Scan(&pos); err != nil {
			return notFound(err)
		}
		if !pos.Valid {
			return ErrConflict
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE jobs SET pause_reason = '', state = ?, finished_at = ?, failure_reason = ?, failure_output = ?, output_path = ?,
			 position = NULL, nzb = CASE WHEN ? = 'failed' THEN nzb ELSE NULL END WHERE id = ?`,
			h.Status, formatTime(h.FinishedAt), h.FailureReason, h.FailureOutput, h.OutputPath,
			h.Status, h.JobID); err != nil {
			return fmt.Errorf("update job: %w", err)
		}
		for _, f := range files {
			if _, err := tx.ExecContext(ctx,
				"UPDATE job_files SET damaged_segments = ? WHERE id = ? AND job_id = ?",
				f.Damaged, f.FileID, h.JobID); err != nil {
				return fmt.Errorf("save damaged count of file %d: %w", f.FileID, err)
			}
		}
		if err := renumberQueue(ctx, tx); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO history (job_id, name, category, status, size_bytes, finished_at, duration,
			 output_path, failure_reason, failed_stage)
			 SELECT ?, ?, c.name, ?, ?, ?, ?, ?, ?, ? FROM jobs j JOIN categories c ON c.id = j.category_id
			 WHERE j.id = ?`,
			h.JobID, h.Name, h.Status, h.SizeBytes, formatTime(h.FinishedAt), h.Duration.Seconds(),
			h.OutputPath, h.FailureReason, h.FailedStage, h.JobID); err != nil {
			return fmt.Errorf("insert history: %w", err)
		}
		if err := upsertJobStats(ctx, tx, h); err != nil {
			return err
		}
		if h.Status == StateFailed {
			return nil
		}
		_, err := tx.ExecContext(ctx,
			"DELETE FROM segments_done WHERE file_id IN (SELECT id FROM job_files WHERE job_id = ?)", h.JobID)
		if err != nil {
			return fmt.Errorf("delete bitmaps: %w", err)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("finish job %s: %w", h.JobID, err)
	}
	return nil
}

// upsertJobStats writes the job_stats row of a finishing job (see
// FinishJobWithDamage). A stage still open counts up to FinishedAt.
func upsertJobStats(ctx context.Context, tx *sql.Tx, h HistoryEntry) error {
	finished := formatTime(h.FinishedAt)
	_, err := tx.ExecContext(ctx,
		`INSERT INTO job_stats (job_id, finished_at, day, status, category, source, indexer, size_bytes,
		   downloaded_bytes, missing_articles, total_articles, download_secs, verify_secs, repair_secs,
		   extract_secs, failed_stage)
		 SELECT j.id, ?, ?, ?, c.name, j.source, j.indexer, ?,
		   COALESCE((SELECT SUM(bytes) FROM job_servers WHERE job_id = j.id), 0),
		   j.missing_articles, j.total_articles,
		   (SELECT SUM(COALESCE(st.duration, (julianday(?) - julianday(st.started_at)) * 86400.0))
		        FROM job_stages st WHERE st.job_id = j.id AND st.stage = 'downloading'),
		   (SELECT SUM(COALESCE(st.duration, (julianday(?) - julianday(st.started_at)) * 86400.0))
		        FROM job_stages st WHERE st.job_id = j.id AND st.stage = 'verifying'),
		   (SELECT SUM(COALESCE(st.duration, (julianday(?) - julianday(st.started_at)) * 86400.0))
		        FROM job_stages st WHERE st.job_id = j.id AND st.stage = 'repairing'),
		   (SELECT SUM(COALESCE(st.duration, (julianday(?) - julianday(st.started_at)) * 86400.0))
		        FROM job_stages st WHERE st.job_id = j.id AND st.stage = 'extracting'), ?
		 FROM jobs j JOIN categories c ON c.id = j.category_id WHERE j.id = ?
		 ON CONFLICT (job_id) DO UPDATE SET finished_at = excluded.finished_at, day = excluded.day,
		   status = excluded.status, category = excluded.category, source = excluded.source,
		   indexer = excluded.indexer, size_bytes = excluded.size_bytes,
		   downloaded_bytes = excluded.downloaded_bytes, missing_articles = excluded.missing_articles,
		   total_articles = excluded.total_articles, download_secs = excluded.download_secs,
		   verify_secs = excluded.verify_secs, repair_secs = excluded.repair_secs,
		   extract_secs = excluded.extract_secs, failed_stage = excluded.failed_stage`,
		finished, h.FinishedAt.In(time.Local).Format("2006-01-02"), h.Status, h.SizeBytes,
		finished, finished, finished, finished, h.FailedStage, h.JobID)
	if err != nil {
		return fmt.Errorf("write job stats: %w", err)
	}
	return nil
}

// StartStage records that a job entered a stage at the given time and
// closes the previous open stage of that job with its duration.
func (s *Store) StartStage(ctx context.Context, jobID string, stage JobState, at time.Time) error {
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx,
			"SELECT started_at FROM job_stages WHERE job_id = ? AND duration IS NULL", jobID)
		if err != nil {
			return fmt.Errorf("read open stages: %w", err)
		}
		var open []string
		for rows.Next() {
			var started string
			if err := rows.Scan(&started); err != nil {
				_ = rows.Close()
				return fmt.Errorf("scan open stage: %w", err)
			}
			open = append(open, started)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return fmt.Errorf("read open stages: %w", err)
		}
		if err := rows.Close(); err != nil {
			return fmt.Errorf("read open stages: %w", err)
		}
		for _, started := range open {
			t, err := parseTime(sql.NullString{String: started, Valid: true})
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx,
				"UPDATE job_stages SET duration = ? WHERE job_id = ? AND started_at = ? AND duration IS NULL",
				at.Sub(t).Seconds(), jobID, started); err != nil {
				return fmt.Errorf("close stage: %w", err)
			}
		}
		_, err = tx.ExecContext(ctx,
			"INSERT INTO job_stages (job_id, stage, started_at) VALUES (?, ?, ?)", jobID, stage, formatTime(at))
		if err != nil {
			return fmt.Errorf("insert stage: %w", err)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("start stage %s of job %s: %w", stage, jobID, err)
	}
	return nil
}

// JobStages returns the stages of a job in the order they started.
func (s *Store) JobStages(ctx context.Context, jobID string) ([]StageTiming, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT stage, started_at, duration FROM job_stages WHERE job_id = ? ORDER BY started_at, rowid", jobID)
	if err != nil {
		return nil, fmt.Errorf("stages of job %s: %w", jobID, err)
	}
	defer func() { _ = rows.Close() }()
	var out []StageTiming
	for rows.Next() {
		var st StageTiming
		var started string
		var dur sql.NullFloat64
		if err := rows.Scan(&st.Stage, &started, &dur); err != nil {
			return nil, fmt.Errorf("stages of job %s: %w", jobID, err)
		}
		if st.StartedAt, err = parseTime(sql.NullString{String: started, Valid: true}); err != nil {
			return nil, fmt.Errorf("stages of job %s: %w", jobID, err)
		}
		st.Duration = time.Duration(math.Round(dur.Float64 * float64(time.Second)))
		st.Open = !dur.Valid
		out = append(out, st)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("stages of job %s: %w", jobID, err)
	}
	return out, nil
}

// AppendLog adds a line to a job's stage log.
func (s *Store) AppendLog(ctx context.Context, jobID string, e LogEntry) error {
	_, err := s.db.ExecContext(ctx,
		"INSERT INTO job_log (job_id, at, stage, level, message) VALUES (?, ?, ?, ?, ?)",
		jobID, formatTime(e.At), e.Stage, e.Level, e.Message)
	if err != nil {
		return fmt.Errorf("append log of job %s: %w", jobID, err)
	}
	return nil
}

// JobLog returns a job's stage log, oldest first.
func (s *Store) JobLog(ctx context.Context, jobID string) ([]LogEntry, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT at, stage, level, message FROM job_log WHERE job_id = ? ORDER BY id", jobID)
	if err != nil {
		return nil, fmt.Errorf("log of job %s: %w", jobID, err)
	}
	defer func() { _ = rows.Close() }()
	var out []LogEntry
	for rows.Next() {
		var e LogEntry
		var at string
		if err := rows.Scan(&at, &e.Stage, &e.Level, &e.Message); err != nil {
			return nil, fmt.Errorf("log of job %s: %w", jobID, err)
		}
		if e.At, err = parseTime(sql.NullString{String: at, Valid: true}); err != nil {
			return nil, fmt.Errorf("log of job %s: %w", jobID, err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("log of job %s: %w", jobID, err)
	}
	return out, nil
}
