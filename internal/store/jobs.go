package store

import (
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"fmt"
	"io"
	"slices"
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
	// PauseReason is why the engine paused the job on its own, as a plain
	// sentence for the UI; "" for a job the engine did not pause. It is
	// only set while State is paused (see PauseJobWithReason).
	PauseReason string
	// Indexer is the name of the indexer a search grab came from; "" for
	// other sources. Statistics count grabs and their outcome by it.
	Indexer string
}

// NewJob is what CreateJob stores.
type NewJob struct {
	// ID is the job id. "" lets CreateJob generate one. The engine sets it
	// itself because the job directory name contains it.
	ID   string
	Name string
	Dir  string
	// Category is a category name; "" means the Default category. An
	// unknown name returns ErrNotFound.
	Category string
	Source   Source
	// Indexer is the indexer name of a search grab; "" otherwise.
	Indexer string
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
	id := j.ID
	if id == "" {
		var err error
		if id, err = newID(); err != nil {
			return Job{}, fmt.Errorf("create job: %w", err)
		}
	}
	var zipped bytes.Buffer
	zw := gzip.NewWriter(&zipped)
	if _, err := zw.Write(j.NZB); err != nil {
		return Job{}, fmt.Errorf("create job: compress nzb: %w", err)
	}
	if err := zw.Close(); err != nil {
		return Job{}, fmt.Errorf("create job: compress nzb: %w", err)
	}
	var size int64
	var articles int
	for _, f := range j.Files {
		size += f.SizeBytes
		articles += f.Segments
	}
	state := StateQueued
	if j.Paused {
		state = StatePaused
	}

	var created Job
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		var categoryID string
		var err error
		if j.Category == "" {
			err = tx.QueryRowContext(ctx, "SELECT id FROM categories WHERE is_default = 1").Scan(&categoryID)
		} else {
			err = tx.QueryRowContext(ctx, "SELECT id FROM categories WHERE name = ? COLLATE NOCASE", j.Category).Scan(&categoryID)
		}
		if err != nil {
			return fmt.Errorf("category %q: %w", j.Category, notFound(err))
		}
		_, err = tx.ExecContext(ctx,
			`INSERT INTO jobs (id, name, dir, category_id, state, position, source, indexer, nzb, password,
			 size_bytes, total_articles, added_at)
			 VALUES (?, ?, ?, ?, ?, (SELECT COALESCE(MAX(position) + 1, 0) FROM jobs), ?, ?, ?, ?, ?, ?, ?)`,
			id, j.Name, j.Dir, categoryID, state, j.Source, j.Indexer, zipped.Bytes(), j.Password,
			size, articles, formatTime(time.Now()))
		if err != nil {
			return fmt.Errorf("insert job: %w", err)
		}
		for i, f := range j.Files {
			res, err := tx.ExecContext(ctx,
				`INSERT INTO job_files (job_id, idx, name, kind, segment_count, size_bytes, held_back)
				 VALUES (?, ?, ?, ?, ?, ?, ?)`,
				id, i, f.Name, f.Kind, f.Segments, f.SizeBytes, f.HeldBack)
			if err != nil {
				return fmt.Errorf("insert file %q: %w", f.Name, err)
			}
			fileID, err := res.LastInsertId()
			if err != nil {
				return fmt.Errorf("insert file %q: %w", f.Name, err)
			}
			if _, err := tx.ExecContext(ctx,
				"INSERT INTO segments_done (file_id, done, missing) VALUES (?, ?, ?)",
				fileID, []byte(NewBitmap(f.Segments)), []byte(NewBitmap(f.Segments))); err != nil {
				return fmt.Errorf("insert bitmaps of file %q: %w", f.Name, err)
			}
		}
		created, err = scanJob(tx.QueryRowContext(ctx, jobSelect+" WHERE j.id = ?", id))
		return err
	})
	if err != nil {
		return Job{}, fmt.Errorf("create job: %w", err)
	}
	return created, nil
}

// Queue returns the jobs still in the queue (any state, Position >= 0),
// ordered by position.
func (s *Store) Queue(ctx context.Context) ([]Job, error) {
	rows, err := s.db.QueryContext(ctx, jobSelect+" WHERE j.position IS NOT NULL ORDER BY j.position")
	if err != nil {
		return nil, fmt.Errorf("list queue: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Job
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, fmt.Errorf("list queue: %w", err)
		}
		out = append(out, j)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list queue: %w", err)
	}
	return out, nil
}

// Job returns one job, in the queue or finished, or ErrNotFound.
func (s *Store) Job(ctx context.Context, id string) (Job, error) {
	j, err := scanJob(s.db.QueryRowContext(ctx, jobSelect+" WHERE j.id = ?", id))
	if err != nil {
		return Job{}, fmt.Errorf("get job %s: %w", id, notFound(err))
	}
	return j, nil
}

// JobFiles returns the files of a job ordered by Index, with their
// bitmaps, or ErrNotFound for an unknown job.
func (s *Store) JobFiles(ctx context.Context, jobID string) ([]JobFile, error) {
	var exists int
	if err := s.db.QueryRowContext(ctx, "SELECT 1 FROM jobs WHERE id = ?", jobID).Scan(&exists); err != nil {
		return nil, fmt.Errorf("files of job %s: %w", jobID, notFound(err))
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT f.id, f.idx, f.name, f.kind, f.segment_count, f.size_bytes, f.file_size, f.held_back,
		 f.complete, f.damaged_segments, d.done, d.missing
		 FROM job_files f LEFT JOIN segments_done d ON d.file_id = f.id
		 WHERE f.job_id = ? ORDER BY f.idx`, jobID)
	if err != nil {
		return nil, fmt.Errorf("files of job %s: %w", jobID, err)
	}
	defer func() { _ = rows.Close() }()
	var out []JobFile
	for rows.Next() {
		var f JobFile
		var fileSize sql.NullInt64
		var done, missing []byte
		if err := rows.Scan(&f.ID, &f.Index, &f.Name, &f.Kind, &f.Segments, &f.SizeBytes, &fileSize,
			&f.HeldBack, &f.Complete, &f.Damaged, &done, &missing); err != nil {
			return nil, fmt.Errorf("files of job %s: %w", jobID, err)
		}
		f.FileSize = fileSize.Int64
		f.Done, f.Missing = Bitmap(done), Bitmap(missing)
		out = append(out, f)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("files of job %s: %w", jobID, err)
	}
	return out, nil
}

// JobNZB returns the decompressed NZB of a job. It returns ErrNotFound for
// an unknown job and for a finished job, whose NZB was dropped.
func (s *Store) JobNZB(ctx context.Context, jobID string) ([]byte, error) {
	var zipped []byte
	if err := s.db.QueryRowContext(ctx, "SELECT nzb FROM jobs WHERE id = ?", jobID).Scan(&zipped); err != nil {
		return nil, fmt.Errorf("nzb of job %s: %w", jobID, notFound(err))
	}
	if zipped == nil {
		return nil, fmt.Errorf("nzb of job %s: %w", jobID, ErrNotFound)
	}
	zr, err := gzip.NewReader(bytes.NewReader(zipped))
	if err != nil {
		return nil, fmt.Errorf("nzb of job %s: %w", jobID, err)
	}
	data, err := io.ReadAll(zr)
	if err != nil {
		return nil, fmt.Errorf("nzb of job %s: decompress: %w", jobID, err)
	}
	return data, nil
}

// SetJobState records a state change. reason is stored as FailureReason
// when it is not empty. The first change to an active state (downloading,
// verifying, repairing, extracting, cleaning) sets StartedAt: a retried
// job may start its run in a post-processing state.
// Any state other than paused also clears PauseReason in the same
// statement; paused leaves it unchanged.
// The store does not check transitions; the engine does.
func (s *Store) SetJobState(ctx context.Context, id string, state JobState, reason string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE jobs SET state = ?,
		 failure_reason = CASE WHEN ? = '' THEN failure_reason ELSE ? END,
		 pause_reason = CASE WHEN ? = 'paused' THEN pause_reason ELSE '' END,
		 started_at = CASE WHEN ? IN ('downloading', 'verifying', 'repairing', 'extracting', 'cleaning')
		   AND started_at IS NULL THEN ? ELSE started_at END
		 WHERE id = ?`,
		state, reason, reason, state, state, formatTime(time.Now()), id)
	if err != nil {
		return fmt.Errorf("set state of job %s: %w", id, err)
	}
	return affected(res, "set state of job "+id)
}

// PauseJobWithReason saves that the engine paused job id on its own: it sets
// State to paused and PauseReason to reason in one statement, so a crash
// cannot leave the one without the other. Position, FailureReason and
// StartedAt stay as they are. It also works on a job that is already paused
// and then replaces its reason. reason must not be empty (an error); an
// unknown id returns ErrNotFound.
//
// The reason is cleared by the store, never by a separate call: every write
// that moves the job out of paused (SetJobState with any state other than
// paused, finishing the job into history, requeueing it from history) sets
// PauseReason to "" in the same statement. SetJobState(paused) for a user's
// pause leaves PauseReason unchanged. Queue and Job return PauseReason, so
// after a restart the engine reads it back from the job row.
func (s *Store) PauseJobWithReason(ctx context.Context, id, reason string) error {
	if reason == "" {
		return fmt.Errorf("pause job %s: empty pause reason", id)
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE jobs SET state = 'paused', pause_reason = ? WHERE id = ?`, reason, id)
	if err != nil {
		return fmt.Errorf("pause job %s: %w", id, err)
	}
	return affected(res, "pause job "+id)
}

// MoveJob moves a queued job to position pos (clamped to the queue) and
// renumbers the others to 0..n-1 in one transaction. It returns
// ErrNotFound for an unknown job and ErrConflict for a job that is no
// longer in the queue.
func (s *Store) MoveJob(ctx context.Context, id string, pos int) error {
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		var cur sql.NullInt64
		if err := tx.QueryRowContext(ctx, "SELECT position FROM jobs WHERE id = ?", id).Scan(&cur); err != nil {
			return notFound(err)
		}
		if !cur.Valid {
			return ErrConflict
		}
		ids, err := queueIDs(ctx, tx)
		if err != nil {
			return err
		}
		ids = slices.DeleteFunc(ids, func(x string) bool { return x == id })
		pos = min(max(pos, 0), len(ids))
		ids = slices.Insert(ids, pos, id)
		return setQueueOrder(ctx, tx, ids)
	})
	if err != nil {
		return fmt.Errorf("move job %s: %w", id, err)
	}
	return nil
}

// SetJobCategory changes the category of a job by name. Unknown job or
// category: ErrNotFound.
func (s *Store) SetJobCategory(ctx context.Context, id, category string) error {
	res, err := s.db.ExecContext(ctx,
		"UPDATE jobs SET category_id = (SELECT id FROM categories WHERE name = ? COLLATE NOCASE) WHERE id = ? AND EXISTS (SELECT 1 FROM categories WHERE name = ? COLLATE NOCASE)",
		category, id, category)
	if err != nil {
		return fmt.Errorf("set category of job %s: %w", id, err)
	}
	return affected(res, "set category of job "+id)
}

// DeleteJob removes a job and everything that belongs to it, history
// included, and closes the gap in the queue positions in the same
// transaction. Unknown job: ErrNotFound.
func (s *Store) DeleteJob(ctx context.Context, id string) error {
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "DELETE FROM jobs WHERE id = ?", id)
		if err != nil {
			return fmt.Errorf("read position: %w", err)
		}
		if err := affected(res, "delete"); err != nil {
			return err
		}
		return renumberQueue(ctx, tx)
	})
	if err != nil {
		return fmt.Errorf("delete job %s: %w", id, err)
	}
	return nil
}

// SetFileHeldBack marks a par2 recovery volume as held back or released.
func (s *Store) SetFileHeldBack(ctx context.Context, fileID int64, heldBack bool) error {
	res, err := s.db.ExecContext(ctx, "UPDATE job_files SET held_back = ? WHERE id = ?", heldBack, fileID)
	if err != nil {
		return fmt.Errorf("set held back of file %d: %w", fileID, err)
	}
	return affected(res, fmt.Sprintf("set held back of file %d", fileID))
}

const jobSelect = `SELECT j.id, j.name, j.dir, c.name, j.state, j.position, j.source, j.password,
	j.size_bytes, j.done_bytes, j.missing_articles, j.total_articles, j.added_at, j.started_at,
	j.finished_at, j.failure_reason, j.failure_output, j.output_path, j.pause_reason, j.indexer
	FROM jobs j JOIN categories c ON c.id = j.category_id`

func scanJob(r rowScanner) (Job, error) {
	var j Job
	var pos sql.NullInt64
	var added string
	var started, finished sql.NullString
	err := r.Scan(&j.ID, &j.Name, &j.Dir, &j.Category, &j.State, &pos, &j.Source, &j.Password,
		&j.SizeBytes, &j.DoneBytes, &j.MissingArticles, &j.TotalArticles, &added, &started, &finished,
		&j.FailureReason, &j.FailureOutput, &j.OutputPath, &j.PauseReason, &j.Indexer)
	if err != nil {
		return Job{}, fmt.Errorf("scan job: %w", err)
	}
	j.Position = -1
	if pos.Valid {
		j.Position = int(pos.Int64)
	}
	if j.AddedAt, err = parseTime(sql.NullString{String: added, Valid: true}); err != nil {
		return Job{}, err
	}
	if j.StartedAt, err = parseTime(started); err != nil {
		return Job{}, err
	}
	if j.FinishedAt, err = parseTime(finished); err != nil {
		return Job{}, err
	}
	return j, nil
}

// queueIDs returns the ids of the queued jobs in queue order.
func queueIDs(ctx context.Context, tx *sql.Tx) ([]string, error) {
	rows, err := tx.QueryContext(ctx, "SELECT id FROM jobs WHERE position IS NOT NULL ORDER BY position")
	if err != nil {
		return nil, fmt.Errorf("list queue ids: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan queue id: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list queue ids: %w", err)
	}
	return ids, nil
}

// renumberQueue closes gaps: the queued jobs keep their order and get the
// positions 0..n-1.
func renumberQueue(ctx context.Context, tx *sql.Tx) error {
	ids, err := queueIDs(ctx, tx)
	if err != nil {
		return err
	}
	return setQueueOrder(ctx, tx, ids)
}

// setQueueOrder gives the jobs the positions 0..n-1 in the order of ids.
// The unique index on position is checked per row, so the old positions
// first move out of the way to negative values.
func setQueueOrder(ctx context.Context, tx *sql.Tx, ids []string) error {
	if _, err := tx.ExecContext(ctx, "UPDATE jobs SET position = -position - 1 WHERE position IS NOT NULL"); err != nil {
		return fmt.Errorf("free positions: %w", err)
	}
	for i, id := range ids {
		if _, err := tx.ExecContext(ctx, "UPDATE jobs SET position = ? WHERE id = ?", i, id); err != nil {
			return fmt.Errorf("set position: %w", err)
		}
	}
	return nil
}
