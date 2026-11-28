package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const keySabnzbdKey = "sabnzbd_key"

// SabnzbdKey returns the key of the SABnzbd API (docs/specs/sabnzbd.md,
// docs/api.md "SabnzbdSettings"). The first call creates it: 32 lower-case
// hex characters from crypto/rand, stored in the settings table. Concurrent
// first calls return the same key.
func (s *Store) SabnzbdKey(ctx context.Context) (string, error) {
	// A plain read first: every SABnzbd request asks for the key, and a
	// write transaction would take SQLite's write lock each time.
	var stored string
	if err := s.getSetting(ctx, keySabnzbdKey, &stored); err != nil {
		return "", fmt.Errorf("sabnzbd key: %w", err)
	}
	if stored != "" {
		return stored, nil
	}
	key, err := newID()
	if err != nil {
		return "", fmt.Errorf("sabnzbd key: %w", err)
	}
	raw, err := json.Marshal(key)
	if err != nil {
		return "", fmt.Errorf("encode sabnzbd key: %w", err)
	}
	var out string
	err = inTx(ctx, s.db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx,
			"INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT (key) DO NOTHING",
			keySabnzbdKey, string(raw)); err != nil {
			return fmt.Errorf("insert key: %w", err)
		}
		var stored string
		if err := tx.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = ?", keySabnzbdKey).Scan(&stored); err != nil {
			return fmt.Errorf("read key: %w", err)
		}
		if err := json.Unmarshal([]byte(stored), &out); err != nil {
			return fmt.Errorf("decode key: %w", err)
		}
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("sabnzbd key: %w", err)
	}
	return out, nil
}

// StoredSabnzbdKey returns the SABnzbd key without creating it: "" while
// none exists. The SABnzbd API's key check uses it, so a probe does not
// store a setting (docs/api.md "SABnzbd API").
func (s *Store) StoredSabnzbdKey(ctx context.Context) (string, error) {
	var stored string
	if err := s.getSetting(ctx, keySabnzbdKey, &stored); err != nil {
		return "", fmt.Errorf("stored sabnzbd key: %w", err)
	}
	return stored, nil
}

// RegenerateSabnzbdKey replaces the SABnzbd key with a new random one of
// the same form and returns it. The old key is gone once it returns.
func (s *Store) RegenerateSabnzbdKey(ctx context.Context) (string, error) {
	key, err := newID()
	if err != nil {
		return "", fmt.Errorf("regenerate sabnzbd key: %w", err)
	}
	if err := s.putSetting(ctx, keySabnzbdKey, key); err != nil {
		return "", fmt.Errorf("regenerate sabnzbd key: %w", err)
	}
	return key, nil
}

// SabnzbdHistoryFilter selects the history entries the SABnzbd API lists.
type SabnzbdHistoryFilter struct {
	// Categories are category names, matched case-insensitively; empty
	// means every category.
	Categories []string
	// Offset skips that many entries of the filtered list.
	Offset int
	// Limit is the most entries returned; 0 means all of them.
	Limit int
}

// SabnzbdHistory returns the history entries that are not archived,
// newest first (finished_at, then job id, both descending, as ListHistory),
// filtered and paged by f. FailureOutput is left empty. A negative Offset or
// Limit is treated as 0.
func (s *Store) SabnzbdHistory(ctx context.Context, f SabnzbdHistoryFilter) ([]HistoryEntry, error) {
	where := []string{"h.archived_at IS NULL"}
	var args []any
	if len(f.Categories) > 0 {
		marks := strings.TrimSuffix(strings.Repeat("?, ", len(f.Categories)), ", ")
		for _, c := range f.Categories {
			args = append(args, c)
		}
		where = append(where, "h.category COLLATE NOCASE IN ("+marks+")")
	}
	query := historySelect
	query += " WHERE " + strings.Join(where, " AND ")
	// SQLite needs a LIMIT to accept an OFFSET; -1 means no limit.
	limit := -1
	if f.Limit > 0 {
		limit = f.Limit
	}
	query += " ORDER BY h.finished_at DESC, h.job_id DESC LIMIT ? OFFSET ?"
	args = append(args, limit, max(f.Offset, 0))

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("sabnzbd history: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []HistoryEntry
	for rows.Next() {
		e, _, err := scanHistory(rows)
		if err != nil {
			return nil, fmt.Errorf("sabnzbd history: %w", err)
		}
		e.FailureOutput = ""
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("sabnzbd history: %w", err)
	}
	return out, nil
}

// ArchiveHistory archives the history entry of a finished job at the
// given time: SabnzbdHistory no longer returns it, while ListHistory,
// HistoryEntry, retry and DeleteHistory treat it as before. Archiving an
// archived entry keeps the first time. A retry (RequeueJob) deletes the
// history row, so the job is listed again once it finishes again. A job
// still in the queue: ErrConflict; unknown or without history: ErrNotFound.
func (s *Store) ArchiveHistory(ctx context.Context, jobID string, at time.Time) error {
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		var pos sql.NullInt64
		if err := tx.QueryRowContext(ctx, "SELECT position FROM jobs WHERE id = ?", jobID).Scan(&pos); err != nil {
			return notFound(err)
		}
		if pos.Valid {
			return ErrConflict
		}
		res, err := tx.ExecContext(ctx,
			"UPDATE history SET archived_at = ? WHERE job_id = ? AND archived_at IS NULL", formatTime(at), jobID)
		if err != nil {
			return fmt.Errorf("update history: %w", err)
		}
		if n, err := res.RowsAffected(); err != nil {
			return fmt.Errorf("update history: %w", err)
		} else if n > 0 {
			return nil
		}
		var one int
		if err := tx.QueryRowContext(ctx, "SELECT 1 FROM history WHERE job_id = ?", jobID).Scan(&one); err != nil {
			return notFound(err)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("archive history of job %s: %w", jobID, err)
	}
	return nil
}

// ForgetDownload clears what the store knows about the downloaded data of
// a failed job, after its folder in the incomplete path was deleted: the
// done and missing bitmaps (segments_done, zero-filled at their length,
// as RequeueJob clears missing bits), and per file Complete (false),
// FileSize (unknown again) and the damaged count, plus the job's done bytes
// and missing-article count, in one transaction. HeldBack stays as it is. The stored NZB stays, so a "download" retry fetches every
// segment again instead of trusting data that is gone. A completed job:
// ErrConflict (its NZB and bitmaps are already dropped); a job still in
// the queue: ErrConflict; unknown: ErrNotFound.
func (s *Store) ForgetDownload(ctx context.Context, jobID string) error {
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		var pos sql.NullInt64
		var state JobState
		if err := tx.QueryRowContext(ctx, "SELECT position, state FROM jobs WHERE id = ?", jobID).Scan(&pos, &state); err != nil {
			return notFound(err)
		}
		if pos.Valid || state == StateCompleted {
			return ErrConflict
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE segments_done SET done = zeroblob(length(done)), missing = zeroblob(length(missing))
			 WHERE file_id IN (SELECT id FROM job_files WHERE job_id = ?)`, jobID); err != nil {
			return fmt.Errorf("clear bitmaps: %w", err)
		}
		if _, err := tx.ExecContext(ctx,
			"UPDATE job_files SET complete = 0, file_size = NULL, damaged_segments = 0 WHERE job_id = ?", jobID); err != nil {
			return fmt.Errorf("reset files: %w", err)
		}
		if _, err := tx.ExecContext(ctx,
			"UPDATE jobs SET done_bytes = 0, missing_articles = 0 WHERE id = ?", jobID); err != nil {
			return fmt.Errorf("reset job: %w", err)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("forget download of job %s: %w", jobID, err)
	}
	return nil
}
