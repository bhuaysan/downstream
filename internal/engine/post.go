package engine

import (
	"context"
	"errors"
)

// errPostNotImplemented marks the M3 engine stubs.
var errPostNotImplemented = errors.New("engine: post-processing not implemented")

// RetryStage is where a retried job starts again (docs/api.md, History).
type RetryStage string

// Retry stages.
const (
	// RetryDownload puts the job back to "queued": only the segments that
	// were missing and files that are gone are fetched again, then
	// post-processing runs from "verifying".
	RetryDownload RetryStage = "download"
	// RetryRepair starts post-processing at "verifying".
	RetryRepair RetryStage = "repair"
	// RetryExtract starts post-processing at "extracting".
	RetryExtract RetryStage = "extract"
)

// RetryJob puts a failed job back at the end of the queue under its own
// id and removes its history entry (docs/postproc.md, "Retry"). It
// returns the job as it is queued and publishes job.updated and the
// status.
//
// Errors: ErrNotFound for an unknown id; ErrInvalidState when the job is
// not failed (still queued, or completed), when stage is unknown, or when
// stage is later than the stage the job failed in (repair needs a failure
// in verifying, repairing, extracting or cleaning; extract needs one in
// extracting or cleaning); ErrNotRunning without a running engine. The
// counters of a retried download (done bytes, missing articles) are
// recomputed from the kept bitmaps and saved.
func (e *Engine) RetryJob(ctx context.Context, id string, stage RetryStage) (JobView, error) {
	_, _, _ = ctx, id, stage
	return JobView{}, errPostNotImplemented
}

// CategoriesChanged reloads the category names of the jobs in the queue
// after a category was renamed or deleted, and publishes job.updated for
// every job whose category changed. Without a running engine it does
// nothing and returns nil: Run loads the names from the store.
func (e *Engine) CategoriesChanged(ctx context.Context) error {
	_ = ctx
	return errPostNotImplemented
}
