package engine

import (
	"context"

	"downstream/internal/store"
)

// AddRequest is one NZB to queue.
type AddRequest struct {
	// Name is the job name. "" uses the NZB title meta value, then the
	// first file name. Callers that know a file name (upload, watch
	// folder) pass it without .nzb / .nzb.gz. The result is passed through
	// nzb.SanitizeFileName for the job dir.
	Name string
	// Data is the raw NZB, gzip or plain, at most nzb.MaxSize after
	// decompression.
	Data []byte
	// Category is a category name; "" means Default.
	Category string
	Paused   bool
	Source   store.Source
}

// AddNZB parses and stores a new job at the end of the queue and publishes
// job.updated. Parse errors (nzb.ErrInvalid, nzb.ErrTooLarge,
// nzb.ErrNoFiles) are returned wrapped; an unknown category returns
// ErrNotFound. par2 recovery volumes are held back when the job has a par2
// index file. The engine generates the job id (store.NewJob.ID) so that
// the directory name can contain it. The job directory is <incomplete>/<sanitized name>.<first 8
// characters of the job id>; it is created when the first file is.
//
// AddNZB works before Run: the job is then picked up when Run starts.
func (e *Engine) AddNZB(ctx context.Context, req AddRequest) (JobView, error) {
	return JobView{}, errNotImplemented
}

// Queue returns every job in the queue with live speed and ETA, and the
// global pause flag.
func (e *Engine) Queue(ctx context.Context) (QueueView, error) {
	return QueueView{}, errNotImplemented
}

// Job returns the detail of a job in the queue or in the history.
func (e *Engine) Job(ctx context.Context, id string) (JobDetailView, error) {
	return JobDetailView{}, errNotImplemented
}

// PauseJob pauses a queued or downloading job: no new segments are handed
// out for it, fetches in flight finish and are written, its failover
// segments are dropped from the scheduler, and a checkpoint is saved.
// Pausing a paused job is a no-op. Other states: ErrInvalidState.
func (e *Engine) PauseJob(ctx context.Context, id string) error {
	return errNotImplemented
}

// ResumeJob puts a paused job back to "queued". Resuming a job that is not
// paused is a no-op for queued and downloading jobs and ErrInvalidState
// otherwise.
func (e *Engine) ResumeJob(ctx context.Context, id string) error {
	return errNotImplemented
}

// MoveJob moves a job to position pos in the queue (clamped) and publishes
// job.updated for every job whose position changed. Segments are handed
// out in the new order from then on; fetches in flight are not affected.
func (e *Engine) MoveJob(ctx context.Context, id string, pos int) error {
	return errNotImplemented
}

// SetJobCategory changes the category of a job in the queue.
func (e *Engine) SetJobCategory(ctx context.Context, id, category string) error {
	return errNotImplemented
}

// DeleteJob removes a job from the queue: it cancels the job's fetches in
// flight, waits until no worker writes to its files, closes them, deletes
// the job directory when deleteFiles is set, deletes the job from the
// store and publishes job.removed.
func (e *Engine) DeleteJob(ctx context.Context, id string, deleteFiles bool) error {
	return errNotImplemented
}

// SetPaused pauses or resumes all downloads. While paused no segments are
// handed out; fetches in flight finish and are written. It publishes
// queue.paused. The flag is not persisted: the daemon starts unpaused.
func (e *Engine) SetPaused(ctx context.Context, paused bool) error {
	return errNotImplemented
}

// SetSpeedLimit stores and applies a download limit in bytes per second;
// 0 removes it. Workers waiting for the limiter are woken at once.
func (e *Engine) SetSpeedLimit(ctx context.Context, bytesPerSecond int64) error {
	return errNotImplemented
}

// ReloadServers reads the servers from the store and applies them while
// running: runners of removed, disabled or changed servers are stopped
// (their fetches in flight are cancelled and the segments requeued without
// a tried mark), new and changed ones are started, and the down state of
// a changed server is cleared. Call it after every server change.
func (e *Engine) ReloadServers(ctx context.Context) error {
	return errNotImplemented
}

// ReleaseRecovery releases held-back par2 recovery volumes of a job so
// that at least blocks recovery blocks get downloaded. It picks the
// volumes whose block counts (from .volNN+MM.par2) add up to the smallest
// total >= blocks, preferring fewer files on a tie, or all of them when
// they are not enough. The job goes back to "downloading". It returns the
// number of blocks released; 0 when none are held back.
func (e *Engine) ReleaseRecovery(ctx context.Context, jobID string, blocks int) (int, error) {
	return 0, errNotImplemented
}

// Status returns the current global status.
func (e *Engine) Status() StatusView {
	return StatusView{}
}

// Subscribe returns a channel of events and a function that ends the
// subscription and closes the channel. A subscriber that falls more than
// 256 events behind is dropped: its channel is closed, so the SSE handler
// ends the stream and the browser reconnects and refetches. The engine
// never blocks on a subscriber. Subscribe works before Run starts;
// subscriptions end when Run returns. The returned function is safe to
// call more than once and after the channel was closed.
func (e *Engine) Subscribe() (<-chan Event, func()) {
	return nil, func() {}
}
