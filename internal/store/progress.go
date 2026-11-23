package store

import "context"

// Progress is one resume checkpoint, written by SaveProgress in a single
// transaction. The caller must have fsynced the data behind every set bit
// before calling SaveProgress.
type Progress struct {
	Files   []FileProgress
	Jobs    []JobProgress
	Servers []ServerUsage
}

// FileProgress replaces the stored state of one file.
type FileProgress struct {
	FileID int64
	// FileSize 0 keeps the stored value.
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
// stored totals; JobServers returns the totals.
type ServerUsage struct {
	JobID    string
	ServerID string
	Articles int
	Bytes    int64
}

// SaveProgress writes a checkpoint in one transaction. Rows of jobs or
// files that were deleted in the meantime are skipped without error.
func (s *Store) SaveProgress(ctx context.Context, p Progress) error {
	return errNotImplemented
}

// JobServers returns the per-server totals of a job ordered by server id.
func (s *Store) JobServers(ctx context.Context, jobID string) ([]ServerUsage, error) {
	return nil, errNotImplemented
}
