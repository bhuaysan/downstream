package store

import (
	"context"
	"errors"
	"time"
)

// errNotImplemented marks the M7 repository stubs of the test-first phase
// (docs/claude-workflow.md). The implementation removes it.
var errNotImplemented = errors.New("store: not implemented")

// SabnzbdKey returns the key of the SABnzbd API (docs/specs/sabnzbd.md,
// docs/api.md "SabnzbdSettings"). The first call creates it: 32 lower-case
// hex characters from crypto/rand, stored in the settings table. Concurrent
// first calls return the same key.
func (s *Store) SabnzbdKey(ctx context.Context) (string, error) {
	_ = ctx
	return "", errNotImplemented
}

// RegenerateSabnzbdKey replaces the SABnzbd key with a new random one of
// the same form and returns it. The old key is gone once it returns.
func (s *Store) RegenerateSabnzbdKey(ctx context.Context) (string, error) {
	_ = ctx
	return "", errNotImplemented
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
// filtered and paged by f. FailureOutput is not read. A negative Offset or
// Limit is treated as 0.
func (s *Store) SabnzbdHistory(ctx context.Context, f SabnzbdHistoryFilter) ([]HistoryEntry, error) {
	_, _ = ctx, f
	return nil, errNotImplemented
}

// ArchiveHistory archives the history entry of a finished job at the
// given time: SabnzbdHistory no longer returns it, while ListHistory,
// HistoryEntry, retry and DeleteHistory treat it as before. Archiving an
// archived entry keeps the first time. A retry (RequeueJob) deletes the
// history row, so the job is listed again once it finishes again. A job
// still in the queue: ErrConflict; unknown or without history: ErrNotFound.
func (s *Store) ArchiveHistory(ctx context.Context, jobID string, at time.Time) error {
	_, _, _ = ctx, jobID, at
	return errNotImplemented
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
	_, _ = ctx, jobID
	return errNotImplemented
}
