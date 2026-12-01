package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// Progress is one resume checkpoint, written by SaveProgress in a single
// transaction. The caller must have fsynced the data behind every set bit
// before calling SaveProgress.
type Progress struct {
	Files   []FileProgress
	Jobs    []JobProgress
	Servers []ServerUsage
	// At is the time of the checkpoint. The usage in Servers is booked on
	// its local day (docs/block-accounts.md); the zero time means now.
	At time.Time
}

// FileProgress replaces the stored state of one file.
type FileProgress struct {
	FileID int64
	// FileSize is the decoded size of the file. 0 stores "unknown" (NULL),
	// for example after the engine reset a file whose data was lost.
	FileSize int64
	Done     Bitmap
	Missing  Bitmap
	Damaged  int
	Complete bool
}

// JobProgress replaces the progress counters of one job.
type JobProgress struct {
	JobID           string
	DoneBytes       int64
	MissingArticles int
}

// ServerUsage counts the articles and bytes one server delivered for one
// job. In Progress the values are deltas that SaveProgress adds to the
// stored totals: to job_servers while the job exists, and to the
// server's server_usage row of the day and its quota_used_bytes (while it
// has a block) while the server exists, even when the job was deleted in
// the meantime. JobServers returns the per-job totals.
type ServerUsage struct {
	JobID    string
	ServerID string
	Articles int
	Bytes    int64
	// Missing is the number of articles this server did not have (NNTP
	// 430) and that were then asked of the next server or marked missing.
	// SaveProgress adds it to server_usage.missing only; job_servers has
	// no such column, and JobServers returns 0.
	Missing int64
}

// SaveProgress writes a checkpoint in one transaction. Rows of jobs or
// files that were deleted in the meantime are skipped without error.
func (s *Store) SaveProgress(ctx context.Context, p Progress) error {
	at := p.At
	if at.IsZero() {
		at = time.Now()
	}
	day := at.In(time.Local).Format("2006-01-02")
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		for _, f := range p.Files {
			// A deleted file matches no row; both updates then do nothing.
			if _, err := tx.ExecContext(ctx,
				"UPDATE job_files SET file_size = NULLIF(?, 0), complete = ?, damaged_segments = ? WHERE id = ?",
				f.FileSize, f.Complete, f.Damaged, f.FileID); err != nil {
				return fmt.Errorf("save file %d: %w", f.FileID, err)
			}
			if _, err := tx.ExecContext(ctx, "UPDATE segments_done SET done = ?, missing = ? WHERE file_id = ?",
				blob(f.Done), blob(f.Missing), f.FileID); err != nil {
				return fmt.Errorf("save bitmaps of file %d: %w", f.FileID, err)
			}
		}
		for _, j := range p.Jobs {
			if _, err := tx.ExecContext(ctx, "UPDATE jobs SET done_bytes = ?, missing_articles = ? WHERE id = ?",
				j.DoneBytes, j.MissingArticles, j.JobID); err != nil {
				return fmt.Errorf("save job %s: %w", j.JobID, err)
			}
		}
		for _, u := range p.Servers {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO job_servers (job_id, server_id, articles, bytes)
				 SELECT ?, ?, ?, ? WHERE EXISTS (SELECT 1 FROM jobs WHERE id = ?)
				 ON CONFLICT (job_id, server_id) DO UPDATE SET
				   articles = articles + excluded.articles, bytes = bytes + excluded.bytes`,
				u.JobID, u.ServerID, u.Articles, u.Bytes, u.JobID); err != nil {
				return fmt.Errorf("save usage of job %s: %w", u.JobID, err)
			}
			// server_name is a snapshot for statistics, refreshed on every
			// booking so a renamed server shows its new name from that day.
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO server_usage (server_id, server_name, day, articles, bytes, missing)
				 SELECT id, name, ?, ?, ?, ? FROM servers WHERE id = ?
				 ON CONFLICT (server_id, day) DO UPDATE SET
				   server_name = excluded.server_name,
				   articles = articles + excluded.articles, bytes = bytes + excluded.bytes,
				   missing = missing + excluded.missing`,
				day, u.Articles, u.Bytes, u.Missing, u.ServerID); err != nil {
				return fmt.Errorf("save daily usage of server %s: %w", u.ServerID, err)
			}
			if _, err := tx.ExecContext(ctx,
				"UPDATE servers SET quota_used_bytes = quota_used_bytes + ? WHERE id = ? AND quota_bytes > 0",
				u.Bytes, u.ServerID); err != nil {
				return fmt.Errorf("save quota of server %s: %w", u.ServerID, err)
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("save progress: %w", err)
	}
	return nil
}

// JobServers returns the per-server totals of a job ordered by server id.
func (s *Store) JobServers(ctx context.Context, jobID string) ([]ServerUsage, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT job_id, server_id, articles, bytes FROM job_servers WHERE job_id = ? ORDER BY server_id", jobID)
	if err != nil {
		return nil, fmt.Errorf("job servers of %s: %w", jobID, err)
	}
	defer func() { _ = rows.Close() }()
	var out []ServerUsage
	for rows.Next() {
		var u ServerUsage
		if err := rows.Scan(&u.JobID, &u.ServerID, &u.Articles, &u.Bytes); err != nil {
			return nil, fmt.Errorf("job servers of %s: %w", jobID, err)
		}
		out = append(out, u)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("job servers of %s: %w", jobID, err)
	}
	return out, nil
}

// blob returns b as a non-nil slice, so that it is stored as an empty blob
// and not as NULL.
func blob(b Bitmap) []byte {
	if b == nil {
		return []byte{}
	}
	return b
}
