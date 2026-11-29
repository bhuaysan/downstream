package store

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrBadCursor means a history cursor is malformed or does not belong to
// this history.
var ErrBadCursor = errors.New("store: bad cursor")

// History page sizes.
const (
	DefaultHistoryLimit = 50
	MaxHistoryLimit     = 200
)

// CategoryInput is what CreateCategory and UpdateCategory store.
type CategoryInput struct {
	Name string
	// Folder is relative to the completed path; "" is the completed path
	// itself. The caller has checked it with filepath.IsLocal.
	Folder            string
	IndexerCategories []int
	PostProcess       bool
}

// Category returns a category by id; unknown id: ErrNotFound.
func (s *Store) Category(ctx context.Context, id string) (Category, error) {
	c, err := scanCategory(s.db.QueryRowContext(ctx, categorySelect+" WHERE id = ?", id))
	if err != nil {
		return Category{}, fmt.Errorf("category %s: %w", id, notFound(err))
	}
	return c, nil
}

// CreateCategory stores a new category with a generated id. A name that
// is taken, regardless of case: ErrConflict.
func (s *Store) CreateCategory(ctx context.Context, in CategoryInput) (Category, error) {
	id, err := newID()
	if err != nil {
		return Category{}, fmt.Errorf("create category: %w", err)
	}
	ic, err := encodeIndexerCategories(in.IndexerCategories)
	if err != nil {
		return Category{}, fmt.Errorf("create category: %w", err)
	}
	err = inTx(ctx, s.db, func(tx *sql.Tx) error {
		if err := checkCategoryName(ctx, tx, in.Name, ""); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO categories (id, name, folder, indexer_categories, post_process)
			 VALUES (?, ?, ?, ?, ?)`, id, in.Name, in.Folder, ic, in.PostProcess); err != nil {
			return fmt.Errorf("insert category: %w", err)
		}
		return nil
	})
	if err != nil {
		return Category{}, fmt.Errorf("create category %q: %w", in.Name, err)
	}
	return s.Category(ctx, id)
}

// UpdateCategory changes a category. The Default category keeps its name
// (in.Name is ignored for it, as the UI mock does). A rename also renames
// the category in the history rows, in the same transaction. Unknown id:
// ErrNotFound; a name taken by another category: ErrConflict.
func (s *Store) UpdateCategory(ctx context.Context, id string, in CategoryInput) (Category, error) {
	ic, err := encodeIndexerCategories(in.IndexerCategories)
	if err != nil {
		return Category{}, fmt.Errorf("update category %s: %w", id, err)
	}
	err = inTx(ctx, s.db, func(tx *sql.Tx) error {
		var old string
		var isDefault bool
		if err := tx.QueryRowContext(ctx, "SELECT name, is_default FROM categories WHERE id = ?", id).Scan(&old, &isDefault); err != nil {
			return notFound(err)
		}
		name := in.Name
		if isDefault {
			name = old
		} else if err := checkCategoryName(ctx, tx, name, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			"UPDATE categories SET name = ?, folder = ?, indexer_categories = ?, post_process = ? WHERE id = ?",
			name, in.Folder, ic, in.PostProcess, id); err != nil {
			return fmt.Errorf("update category: %w", err)
		}
		if name != old {
			if _, err := tx.ExecContext(ctx, "UPDATE history SET category = ? WHERE category = ?", name, old); err != nil {
				return fmt.Errorf("rename category in history: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return Category{}, fmt.Errorf("update category %s: %w", id, err)
	}
	return s.Category(ctx, id)
}

// DeleteCategory deletes a category and, in the same transaction, moves
// its jobs (queued and finished) and history rows to the Default
// category. The Default category: ErrConflict; unknown id: ErrNotFound.
func (s *Store) DeleteCategory(ctx context.Context, id string) error {
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		var name string
		var isDefault bool
		if err := tx.QueryRowContext(ctx, "SELECT name, is_default FROM categories WHERE id = ?", id).Scan(&name, &isDefault); err != nil {
			return notFound(err)
		}
		if isDefault {
			return ErrConflict
		}
		var defID, defName string
		if err := tx.QueryRowContext(ctx, "SELECT id, name FROM categories WHERE is_default = 1").Scan(&defID, &defName); err != nil {
			return fmt.Errorf("default category: %w", notFound(err))
		}
		if _, err := tx.ExecContext(ctx, "UPDATE jobs SET category_id = ? WHERE category_id = ?", defID, id); err != nil {
			return fmt.Errorf("move jobs: %w", err)
		}
		if _, err := tx.ExecContext(ctx, "UPDATE history SET category = ? WHERE category = ?", defName, name); err != nil {
			return fmt.Errorf("move history: %w", err)
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM categories WHERE id = ?", id); err != nil {
			return fmt.Errorf("delete category: %w", err)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("delete category %s: %w", id, err)
	}
	return nil
}

func encodeIndexerCategories(ids []int) (string, error) {
	if ids == nil {
		ids = []int{}
	}
	b, err := json.Marshal(ids)
	if err != nil {
		return "", fmt.Errorf("encode indexer categories: %w", err)
	}
	return string(b), nil
}

// checkCategoryName returns ErrConflict when another category than
// exceptID already has the name, regardless of case.
func checkCategoryName(ctx context.Context, tx *sql.Tx, name, exceptID string) error {
	var n int
	if err := tx.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM categories WHERE name = ? COLLATE NOCASE AND id <> ?", name, exceptID).Scan(&n); err != nil {
		return fmt.Errorf("check category name: %w", err)
	}
	if n > 0 {
		return fmt.Errorf("category name %q is taken: %w", name, ErrConflict)
	}
	return nil
}

// HistoryFilter selects history entries. Zero fields do not filter.
type HistoryFilter struct {
	// Status is StateCompleted, StateFailed or "".
	Status JobState
	// Category is a category name (case-insensitive).
	Category string
	// Text matches the job name, case-insensitively, as a substring.
	Text string
	// Cursor is HistoryPage.NextCursor of the previous page.
	Cursor string
	// Limit is the page size: 0 means DefaultHistoryLimit; it is capped
	// at MaxHistoryLimit.
	Limit int
}

// HistoryPage is one page of the history, newest first.
type HistoryPage struct {
	Items []HistoryEntry
	// NextCursor is "" on the last page. It is opaque (finished_at and
	// job id, keyset paging), so new entries do not shift later pages.
	NextCursor string
	// FailedCount counts the failed entries matching Category and Text,
	// ignoring Status (docs/api.md, "History").
	FailedCount int
}

// ListHistory returns a page of the history. A malformed cursor:
// ErrBadCursor.
func (s *Store) ListHistory(ctx context.Context, f HistoryFilter) (HistoryPage, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = DefaultHistoryLimit
	}
	limit = min(limit, MaxHistoryLimit)

	var where []string
	var args []any
	if f.Category != "" {
		where = append(where, "h.category = ? COLLATE NOCASE")
		args = append(args, f.Category)
	}
	if f.Text != "" {
		where = append(where, "instr(lower(h.name), lower(?)) > 0")
		args = append(args, f.Text)
	}
	// The failed count ignores Status and the cursor.
	var page HistoryPage
	if err := s.db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM history h WHERE h.status = 'failed'"+andAll(where), args...).Scan(&page.FailedCount); err != nil {
		return HistoryPage{}, fmt.Errorf("count failed history: %w", err)
	}

	if f.Status != "" {
		where = append(where, "h.status = ?")
		args = append(args, f.Status)
	}
	if f.Cursor != "" {
		at, id, err := decodeCursor(f.Cursor)
		if err != nil {
			return HistoryPage{}, err
		}
		where = append(where, "(h.finished_at < ? OR (h.finished_at = ? AND h.job_id < ?))")
		args = append(args, at, at, id)
	}
	query := historySelect
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY h.finished_at DESC, h.job_id DESC LIMIT ?"
	args = append(args, limit+1)

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return HistoryPage{}, fmt.Errorf("list history: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var finished []string
	for rows.Next() {
		e, at, err := scanHistory(rows)
		if err != nil {
			return HistoryPage{}, fmt.Errorf("list history: %w", err)
		}
		page.Items = append(page.Items, e)
		finished = append(finished, at)
	}
	if err := rows.Err(); err != nil {
		return HistoryPage{}, fmt.Errorf("list history: %w", err)
	}
	if len(page.Items) > limit {
		page.Items = page.Items[:limit]
		page.NextCursor = encodeCursor(finished[limit-1], page.Items[limit-1].JobID)
	}
	return page, nil
}

// andAll joins conditions to a query that already has a WHERE clause.
func andAll(conds []string) string {
	if len(conds) == 0 {
		return ""
	}
	return " AND " + strings.Join(conds, " AND ")
}

const historySelect = `SELECT h.job_id, h.name, h.category, h.status, h.size_bytes, h.finished_at, h.duration,
	h.output_path, h.failure_reason, h.failed_stage, j.failure_output,
	EXISTS (SELECT 1 FROM job_files f WHERE f.job_id = h.job_id AND f.damaged_segments > 0)
	FROM history h JOIN jobs j ON j.id = h.job_id`

// scanHistory also returns the stored finished_at text, which the cursor
// uses so that it compares exactly like the index.
func scanHistory(r rowScanner) (HistoryEntry, string, error) {
	var e HistoryEntry
	var finished string
	var dur float64
	if err := r.Scan(&e.JobID, &e.Name, &e.Category, &e.Status, &e.SizeBytes, &finished, &dur,
		&e.OutputPath, &e.FailureReason, &e.FailedStage, &e.FailureOutput, &e.Damaged); err != nil {
		return HistoryEntry{}, "", fmt.Errorf("scan history: %w", err)
	}
	var err error
	if e.FinishedAt, err = parseTime(sql.NullString{String: finished, Valid: true}); err != nil {
		return HistoryEntry{}, "", err
	}
	e.Duration = time.Duration(dur * float64(time.Second))
	return e, finished, nil
}

func encodeCursor(finishedAt, jobID string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(finishedAt + "|" + jobID))
}

func decodeCursor(c string) (finishedAt, jobID string, err error) {
	raw, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil {
		return "", "", fmt.Errorf("%w: %w", ErrBadCursor, err)
	}
	finishedAt, jobID, ok := strings.Cut(string(raw), "|")
	if !ok || jobID == "" {
		return "", "", ErrBadCursor
	}
	if _, err := time.Parse(timeLayout, finishedAt); err != nil {
		return "", "", fmt.Errorf("%w: %w", ErrBadCursor, err)
	}
	return finishedAt, jobID, nil
}

// HistoryEntry returns the history entry of a finished job, with
// FailureOutput from the job. A job without history (still queued, or
// unknown): ErrNotFound.
func (s *Store) HistoryEntry(ctx context.Context, jobID string) (HistoryEntry, error) {
	e, _, err := scanHistory(s.db.QueryRowContext(ctx, historySelect+" WHERE h.job_id = ?", jobID))
	if err != nil {
		return HistoryEntry{}, fmt.Errorf("history of job %s: %w", jobID, notFound(err))
	}
	return e, nil
}

// DeleteHistory deletes a finished job with everything that belongs to
// it (history row, files, stages, log) and returns its entry, so the
// caller can delete its files: OutputPath for a completed job, the job
// directory (Job.Dir) for a failed one. A job still in the queue:
// ErrConflict; unknown: ErrNotFound.
func (s *Store) DeleteHistory(ctx context.Context, jobID string) (HistoryEntry, Job, error) {
	var entry HistoryEntry
	var job Job
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		var err error
		if job, err = scanJob(tx.QueryRowContext(ctx, jobSelect+" WHERE j.id = ?", jobID)); err != nil {
			return notFound(err)
		}
		if job.Position >= 0 {
			return ErrConflict
		}
		if entry, _, err = scanHistory(tx.QueryRowContext(ctx, historySelect+" WHERE h.job_id = ?", jobID)); err != nil {
			return notFound(err)
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM jobs WHERE id = ?", jobID); err != nil {
			return fmt.Errorf("delete job: %w", err)
		}
		return nil
	})
	if err != nil {
		return HistoryEntry{}, Job{}, fmt.Errorf("delete history of job %s: %w", jobID, err)
	}
	return entry, job, nil
}

// RequeueJob puts a failed job back at the end of the queue for a retry
// (docs/postproc.md, "Retry"), in one transaction: it deletes the history
// row, sets state, the position, and clears StartedAt, FinishedAt,
// FailureReason, FailureOutput and OutputPath: the retry is a new run,
// and SetJobState sets StartedAt again when it starts. With StateQueued (retry download) it
// also clears the missing bits, so those segments are tried again; the
// done bits stay. It returns the requeued job. A job that is not failed,
// or whose NZB was dropped: ErrConflict; unknown: ErrNotFound. state
// must be StateQueued, StateVerifying or StateExtracting.
func (s *Store) RequeueJob(ctx context.Context, jobID string, state JobState) (Job, error) {
	switch state {
	case StateQueued, StateVerifying, StateExtracting:
	default:
		return Job{}, fmt.Errorf("requeue job %s: invalid state %q", jobID, state)
	}
	var out Job
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		var cur JobState
		var hasNZB bool
		if err := tx.QueryRowContext(ctx, "SELECT state, nzb IS NOT NULL FROM jobs WHERE id = ?", jobID).Scan(&cur, &hasNZB); err != nil {
			return notFound(err)
		}
		if cur != StateFailed || !hasNZB {
			return ErrConflict
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM history WHERE job_id = ?", jobID); err != nil {
			return fmt.Errorf("delete history row: %w", err)
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE jobs SET state = ?, position = (SELECT COALESCE(MAX(position) + 1, 0) FROM jobs),
			 pause_reason = '', started_at = NULL, finished_at = NULL, failure_reason = '', failure_output = '', output_path = '' WHERE id = ?`,
			state, jobID); err != nil {
			return fmt.Errorf("update job: %w", err)
		}
		if state == StateQueued {
			if _, err := tx.ExecContext(ctx,
				`UPDATE segments_done SET missing = zeroblob(length(missing))
				 WHERE file_id IN (SELECT id FROM job_files WHERE job_id = ?)`, jobID); err != nil {
				return fmt.Errorf("clear missing bits: %w", err)
			}
		}
		var err error
		out, err = scanJob(tx.QueryRowContext(ctx, jobSelect+" WHERE j.id = ?", jobID))
		return err
	})
	if err != nil {
		return Job{}, fmt.Errorf("requeue job %s: %w", jobID, err)
	}
	return out, nil
}

// SetOutputPath saves the destination a job is being moved to, before
// cleaning moves anything, so a resumed cleaning reuses it. Unknown job:
// ErrNotFound.
func (s *Store) SetOutputPath(ctx context.Context, jobID, path string) error {
	res, err := s.db.ExecContext(ctx, "UPDATE jobs SET output_path = ? WHERE id = ?", path, jobID)
	if err != nil {
		return fmt.Errorf("set output path of job %s: %w", jobID, err)
	}
	return affected(res, "set output path of job "+jobID)
}
