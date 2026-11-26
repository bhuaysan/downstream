package engine

import (
	"context"
	"errors"

	"downstream/internal/store"
)

// errNotImplemented marks the stubs below until T2 is implemented.
var errNotImplemented = errors.New("engine: paths not implemented")

// ErrQueueNotEmpty means SetPaths was asked to move the incomplete folder
// while jobs are in the queue. The API answers 409 with
// "Finish or remove the jobs in the queue before you move the incomplete
// folder." (docs/api.md, Settings).
var ErrQueueNotEmpty = errors.New("engine: the queue is not empty")

// PathError is an invalid folder given to SetPaths. Message is a plain
// sentence for users; the API answers 400 with it.
type PathError struct {
	// Field is "incomplete", "completed" or "watch".
	Field   string
	Path    string
	Message string
}

func (e *PathError) Error() string { return e.Message }

// PathInfo is one download folder with what is known about it.
type PathInfo struct {
	Path string
	// FreeBytes is the space available on its file system, -1 when
	// unknown (folder missing, or not supported on this system).
	FreeBytes int64
	// Writable reports whether a file can be created in the folder.
	Writable bool
}

// PathsInfo are the download folders in effect. Watch is nil when the
// watch folder is off.
type PathsInfo struct {
	Incomplete PathInfo
	Completed  PathInfo
	Watch      *PathInfo
}

// Paths returns the folders in effect: the stored paths with the defaults
// under DataDir for unset incomplete and completed folders, each with its
// free space and writability. It reads the store, so it works without a
// running engine, and it creates nothing.
func (e *Engine) Paths(ctx context.Context) (PathsInfo, error) {
	return PathsInfo{}, errNotImplemented
}

// SetPaths validates p, creates missing folders, stores the paths and
// applies them; it returns the new folders as Paths does. p.Watch ""
// turns the watch folder off.
//
// Every path must be absolute and must not contain a ".." element
// (*PathError otherwise); it is stored cleaned. Incomplete and completed
// must differ. A folder that exists but is not a directory, cannot be
// created or is not writable is a *PathError too. Nothing is created or
// stored when any check fails.
//
// Completed and watch take effect at once: jobs that start
// post-processing afterwards move to the new completed folder, and the
// watch folder is restarted on the new path (the old folder is no longer
// scanned when SetPaths returns). Incomplete can only change while the
// queue is empty: ErrQueueNotEmpty otherwise, with nothing changed. A
// path equal to the one in effect is no change.
//
// ErrNotRunning before Run or after it returned.
func (e *Engine) SetPaths(ctx context.Context, p store.Paths) (PathsInfo, error) {
	return PathsInfo{}, errNotImplemented
}
