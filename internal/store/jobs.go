package store

import (
	"context"
	"time"
)

// JobState is the state of a job, as in CLAUDE.md and docs/api.md.
type JobState string

// Job states. M2 uses queued, downloading, paused, completed and failed;
// the post-processing states arrive with M3.
const (
	StateQueued      JobState = "queued"
	StateDownloading JobState = "downloading"
	StateVerifying   JobState = "verifying"
	StateRepairing   JobState = "repairing"
	StateExtracting  JobState = "extracting"
	StateCleaning    JobState = "cleaning"
	StateCompleted   JobState = "completed"
	StateFailed      JobState = "failed"
	StatePaused      JobState = "paused"
)

// Source says where a job came from.
type Source string

// Job sources, as in docs/api.md.
const (
	SourceSearch Source = "search"
	SourceUpload Source = "upload"
	SourceURL    Source = "url"
	SourceWatch  Source = "watch"
)

// Job is one download. Fields that are not set yet hold their zero value.
type Job struct {
	ID   string
	Name string
	// Dir is the job directory name under the incomplete path.
	Dir string
	// Category is the category name.
	Category string
	State    JobState
	// Position is the place in the queue, 0 = next, or -1 once the job
	// has left the queue (completed, failed).
	Position        int
	Source          Source
	Password        string
	SizeBytes       int64
	DoneBytes       int64
	MissingArticles int
	TotalArticles   int
	AddedAt         time.Time
	StartedAt       time.Time
	FinishedAt      time.Time
	FailureReason   string
	FailureOutput   string
	OutputPath      string
}

// NewJob is what CreateJob stores.
type NewJob struct {
	Name string
	Dir  string
	// Category is a category name; "" means the Default category. An
	// unknown name returns ErrNotFound.
	Category string
	Source   Source
	// Paused creates the job in state "paused" instead of "queued".
	Paused   bool
	Password string
	// NZB is the raw document. The store keeps it gzip-compressed until
	// the job finishes; JobNZB returns it decompressed.
	NZB   []byte
	Files []NewJobFile
}

// NewJobFile is one file of a new job, in NZB order.
type NewJobFile struct {
	Name string
	// Kind is nzb.Kind.String().
	Kind string
	// Segments is len(nzb.File.Segments); the bitmaps get this many bits.
	Segments int
	// SizeBytes is nzb.File.Bytes(), the encoded size.
	SizeBytes int64
	HeldBack  bool
}

// JobFile is one stored file of a job with its resume bitmaps.
type JobFile struct {
	ID int64
	// Index is the file's position in the parsed NZB.
	Index     int
	Name      string
	Kind      string
	Segments  int
	SizeBytes int64
	// FileSize is the decoded size from =ybegin size, 0 until known.
	FileSize int64
	HeldBack bool
	Complete bool
	Damaged  int
	// Done and Missing have Segments bits each.
	Done    Bitmap
	Missing Bitmap
}

// CreateJob stores a job, its files and empty bitmaps in one transaction,
// at the end of the queue. SizeBytes and TotalArticles are the sums over
// all files, held-back files included. It returns the stored job.
func (s *Store) CreateJob(ctx context.Context, j NewJob) (Job, error) {
	return Job{}, errNotImplemented
}

// Queue returns the jobs still in the queue (any state, Position >= 0),
// ordered by position.
func (s *Store) Queue(ctx context.Context) ([]Job, error) {
	return nil, errNotImplemented
}

// Job returns one job, in the queue or finished, or ErrNotFound.
func (s *Store) Job(ctx context.Context, id string) (Job, error) {
	return Job{}, errNotImplemented
}

// JobFiles returns the files of a job ordered by Index, with their
// bitmaps, or ErrNotFound for an unknown job.
func (s *Store) JobFiles(ctx context.Context, jobID string) ([]JobFile, error) {
	return nil, errNotImplemented
}

// JobNZB returns the decompressed NZB of a job. It returns ErrNotFound for
// an unknown job and for a finished job, whose NZB was dropped.
func (s *Store) JobNZB(ctx context.Context, jobID string) ([]byte, error) {
	return nil, errNotImplemented
}

// SetJobState records a state change. reason is stored as FailureReason
// when it is not empty. The first change to "downloading" sets StartedAt.
// The store does not check transitions; the engine does.
func (s *Store) SetJobState(ctx context.Context, id string, state JobState, reason string) error {
	return errNotImplemented
}

// MoveJob moves a queued job to position pos (clamped to the queue) and
// renumbers the others to 0..n-1 in one transaction. It returns
// ErrNotFound for an unknown job and ErrConflict for a job that is no
// longer in the queue.
func (s *Store) MoveJob(ctx context.Context, id string, pos int) error {
	return errNotImplemented
}

// SetJobCategory changes the category of a job by name. Unknown job or
// category: ErrNotFound.
func (s *Store) SetJobCategory(ctx context.Context, id, category string) error {
	return errNotImplemented
}

// DeleteJob removes a job and everything that belongs to it, history
// included, and closes the gap in the queue positions in the same
// transaction. Unknown job: ErrNotFound.
func (s *Store) DeleteJob(ctx context.Context, id string) error {
	return errNotImplemented
}

// SetFileHeldBack marks a par2 recovery volume as held back or released.
func (s *Store) SetFileHeldBack(ctx context.Context, fileID int64, heldBack bool) error {
	return errNotImplemented
}
