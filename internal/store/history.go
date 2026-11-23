package store

import (
	"context"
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
}

// StageTiming is one stage a job went through.
type StageTiming struct {
	Stage     JobState
	StartedAt time.Time
	// Duration is 0 while the stage is running.
	Duration time.Duration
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
// job state to h.Status, FinishedAt, FailureReason and OutputPath from h,
// sets Position to -1 and renumbers the queue, inserts the history row,
// and drops the stored NZB and the bitmaps. Unknown job: ErrNotFound; a
// job that already left the queue: ErrConflict.
func (s *Store) FinishJob(ctx context.Context, h HistoryEntry) error {
	return errNotImplemented
}

// StartStage records that a job entered a stage at the given time and
// closes the previous open stage of that job with its duration.
func (s *Store) StartStage(ctx context.Context, jobID string, stage JobState, at time.Time) error {
	return errNotImplemented
}

// JobStages returns the stages of a job in the order they started.
func (s *Store) JobStages(ctx context.Context, jobID string) ([]StageTiming, error) {
	return nil, errNotImplemented
}

// AppendLog adds a line to a job's stage log.
func (s *Store) AppendLog(ctx context.Context, jobID string, e LogEntry) error {
	return errNotImplemented
}

// JobLog returns a job's stage log, oldest first.
func (s *Store) JobLog(ctx context.Context, jobID string) ([]LogEntry, error) {
	return nil, errNotImplemented
}
