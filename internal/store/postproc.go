package store

import (
	"context"
	"errors"
)

// errM3Stub marks the M3 store methods that are not implemented yet. It
// is not named errNotImplemented on purpose: the pre-commit hook would
// then skip every store test, and the existing ones must keep running
// while M3 is built. Remove it with the implementation.
var errM3Stub = errors.New("store: not implemented (M3)")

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
	_, _ = ctx, id
	return Category{}, errM3Stub
}

// CreateCategory stores a new category with a generated id. A name that
// is taken, regardless of case: ErrConflict.
func (s *Store) CreateCategory(ctx context.Context, in CategoryInput) (Category, error) {
	_, _ = ctx, in
	return Category{}, errM3Stub
}

// UpdateCategory changes a category. The Default category keeps its name
// (in.Name is ignored for it, as the UI mock does). A rename also renames
// the category in the history rows, in the same transaction. Unknown id:
// ErrNotFound; a name taken by another category: ErrConflict.
func (s *Store) UpdateCategory(ctx context.Context, id string, in CategoryInput) (Category, error) {
	_, _, _ = ctx, id, in
	return Category{}, errM3Stub
}

// DeleteCategory deletes a category and, in the same transaction, moves
// its jobs (queued and finished) and history rows to the Default
// category. The Default category: ErrConflict; unknown id: ErrNotFound.
func (s *Store) DeleteCategory(ctx context.Context, id string) error {
	_, _ = ctx, id
	return errM3Stub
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
	_, _ = ctx, f
	return HistoryPage{}, errM3Stub
}

// HistoryEntry returns the history entry of a finished job, with
// FailureOutput from the job. A job without history (still queued, or
// unknown): ErrNotFound.
func (s *Store) HistoryEntry(ctx context.Context, jobID string) (HistoryEntry, error) {
	_, _ = ctx, jobID
	return HistoryEntry{}, errM3Stub
}

// DeleteHistory deletes a finished job with everything that belongs to
// it (history row, files, stages, log) and returns its entry, so the
// caller can delete its files: OutputPath for a completed job, the job
// directory (Job.Dir) for a failed one. A job still in the queue:
// ErrConflict; unknown: ErrNotFound.
func (s *Store) DeleteHistory(ctx context.Context, jobID string) (HistoryEntry, Job, error) {
	_, _ = ctx, jobID
	return HistoryEntry{}, Job{}, errM3Stub
}

// RequeueJob puts a failed job back at the end of the queue for a retry
// (docs/postproc.md, "Retry"), in one transaction: it deletes the history
// row, sets state, the position, and clears FinishedAt, FailureReason,
// FailureOutput and OutputPath. With StateQueued (retry download) it
// also clears the missing bits, so those segments are tried again; the
// done bits stay. It returns the requeued job. A job that is not failed,
// or whose NZB was dropped: ErrConflict; unknown: ErrNotFound. state
// must be StateQueued, StateVerifying or StateExtracting.
func (s *Store) RequeueJob(ctx context.Context, jobID string, state JobState) (Job, error) {
	_, _, _ = ctx, jobID, state
	return Job{}, errM3Stub
}

// SetOutputPath saves the destination a job is being moved to, before
// cleaning moves anything, so a resumed cleaning reuses it. Unknown job:
// ErrNotFound.
func (s *Store) SetOutputPath(ctx context.Context, jobID, path string) error {
	_, _, _ = ctx, jobID, path
	return errM3Stub
}
