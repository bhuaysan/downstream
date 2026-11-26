package engine

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"downstream/internal/store"
)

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
// running engine. It creates no folder; the writability check creates
// and removes a probe file.
func (e *Engine) Paths(ctx context.Context) (PathsInfo, error) {
	p, err := e.storedPaths(ctx)
	if err != nil {
		return PathsInfo{}, err
	}
	return pathsInfo(p), nil
}

// PathsInEffect returns the folders in effect as Paths does, without
// their free space and writability: the stored paths with the defaults
// under DataDir for unset incomplete and completed folders. It reads the
// store and touches no folder.
func (e *Engine) PathsInEffect(ctx context.Context) (store.Paths, error) {
	return e.storedPaths(ctx)
}

// pathsInfo describes the folders of p.
func pathsInfo(p store.Paths) PathsInfo {
	info := PathsInfo{Incomplete: pathInfo(p.Incomplete), Completed: pathInfo(p.Completed)}
	if p.Watch != "" {
		w := pathInfo(p.Watch)
		info.Watch = &w
	}
	return info
}

// pathInfo returns the free space and writability of dir; -1 and false when
// it does not exist.
func pathInfo(dir string) PathInfo {
	return PathInfo{Path: dir, FreeBytes: freeSpace(dir), Writable: writable(dir)}
}

// writable reports whether a file can be created in dir.
func writable(dir string) bool {
	f, err := os.CreateTemp(dir, ".downstream-write-check-*")
	if err != nil {
		return false
	}
	name := f.Name()
	_ = f.Close()
	return os.Remove(name) == nil
}

// SetPaths validates p, creates missing folders, stores the paths and
// applies them; it returns the new folders as Paths does. p.Watch ""
// turns the watch folder off.
//
// Every path must be absolute and must not contain a ".." element
// (*PathError otherwise); it is stored cleaned. Incomplete and completed
// must differ. A folder that exists but is not a directory, cannot be
// created or is not writable is a *PathError too, and so are incomplete
// and completed inside each other. Nothing is created or stored when any
// check fails; when storing fails after the folders were created, they
// stay and the paths in effect do not change.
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
	e.pathsMu.Lock()
	defer e.pathsMu.Unlock()

	p, err := validatePaths(p)
	if err != nil {
		return PathsInfo{}, err
	}
	if err := checkFolders(p); err != nil {
		return PathsInfo{}, err
	}

	old, err := e.applyPaths(ctx, p)
	if err != nil {
		return PathsInfo{}, err
	}
	// The old watcher may be inside AddNZB, which needs cmdMu, so it is
	// stopped only after applyPaths released it. It returns promptly once
	// cancelled.
	if old != nil {
		old.cancel()
		<-old.done
	}
	e.mu.Lock()
	if e.run != nil && e.watch == nil && p.Watch != "" {
		e.startWatcherLocked(e.run.ctx, e.run, p.Watch) //nolint:contextcheck // the watcher belongs to Run's context, not the request's
	}
	e.mu.Unlock()
	return pathsInfo(p), nil
}

// applyPaths creates the folders, stores p and makes it the paths in effect.
// It returns the watcher that has to be stopped, if the watch folder
// changed.
func (e *Engine) applyPaths(ctx context.Context, p store.Paths) (*watchRun, error) {
	e.cmdMu.Lock()
	defer e.cmdMu.Unlock()

	e.mu.Lock()
	if e.run == nil {
		e.mu.Unlock()
		return nil, ErrNotRunning
	}
	if p.Incomplete != filepath.Clean(e.paths.Incomplete) && len(e.queue) > 0 {
		e.mu.Unlock()
		return nil, ErrQueueNotEmpty
	}
	e.mu.Unlock()

	// No command can change the queue while cmdMu is held.
	for _, dir := range []string{p.Incomplete, p.Completed, p.Watch} {
		if dir == "" {
			continue
		}
		if err := os.MkdirAll(dir, dirMode); err != nil {
			return nil, fmt.Errorf("create %s: %w", dir, err)
		}
	}
	if err := e.deps.Store.SetPaths(ctx, p); err != nil {
		return nil, fmt.Errorf("store paths: %w", err)
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	moved := e.paths.Incomplete != p.Incomplete
	e.paths = p
	if moved {
		// The status shows the incomplete folder and its free space.
		e.freeBytes = freeSpace(p.Incomplete)
		e.publishStatus()
	}
	var old *watchRun
	if e.watch != nil && e.watch.dir != p.Watch {
		old, e.watch = e.watch, nil
	}
	return old, nil
}

// validatePaths checks p without touching the disk and returns it cleaned.
func validatePaths(p store.Paths) (store.Paths, error) {
	fields := []struct {
		field, label string
		dir          *string
		optional     bool
	}{
		{"incomplete", "incomplete", &p.Incomplete, false},
		{"completed", "completed", &p.Completed, false},
		{"watch", "watch", &p.Watch, true},
	}
	for _, f := range fields {
		if *f.dir == "" && f.optional {
			continue
		}
		if !filepath.IsAbs(*f.dir) {
			return store.Paths{}, &PathError{Field: f.field, Path: *f.dir,
				Message: fmt.Sprintf("The %s folder must be an absolute path, like /data/%s.", f.label, f.label)}
		}
		if hasDotDot(*f.dir) {
			return store.Paths{}, &PathError{Field: f.field, Path: *f.dir,
				Message: fmt.Sprintf("The %s folder must not contain \"..\".", f.label)}
		}
		*f.dir = filepath.Clean(*f.dir)
	}
	if p.Incomplete == p.Completed {
		return store.Paths{}, &PathError{Field: "completed", Path: p.Completed,
			Message: "The incomplete and completed folders must be different."}
	}
	// Post-processing moves job folders into completed, and job folders
	// live in incomplete: one inside the other could collide.
	if within(p.Incomplete, p.Completed) || within(p.Completed, p.Incomplete) {
		return store.Paths{}, &PathError{Field: "completed", Path: p.Completed,
			Message: "The incomplete and completed folders must not be inside each other."}
	}
	return p, nil
}

// within reports whether the cleaned path dir is inside the cleaned path
// parent.
func within(dir, parent string) bool {
	rel, err := filepath.Rel(parent, dir)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// hasDotDot reports whether a path has a ".." element.
func hasDotDot(path string) bool {
	for _, el := range strings.FieldsFunc(path, func(r rune) bool { return r == '/' || r == filepath.Separator }) {
		if el == ".." {
			return true
		}
	}
	return false
}

// checkFolders checks every folder before any is created: an existing one
// must be a writable directory, a missing one needs a writable directory as
// its nearest existing ancestor.
func checkFolders(p store.Paths) error {
	for _, f := range []struct{ field, dir string }{
		{"incomplete", p.Incomplete}, {"completed", p.Completed}, {"watch", p.Watch},
	} {
		if f.dir == "" {
			continue
		}
		if err := checkFolder(f.field, f.dir); err != nil {
			return err
		}
	}
	return nil
}

func checkFolder(field, dir string) error {
	fi, err := os.Stat(dir)
	switch {
	case err == nil:
		if !fi.IsDir() {
			return &PathError{Field: field, Path: dir, Message: fmt.Sprintf("%s exists but is not a folder.", dir)}
		}
		if !writable(dir) {
			return &PathError{Field: field, Path: dir, Message: fmt.Sprintf("Downstream can't write to the %s folder %s.", field, dir)}
		}
		return nil
	case !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR):
		return &PathError{Field: field, Path: dir, Message: fmt.Sprintf("Downstream can't use the %s folder %s.", field, dir)}
	}
	for parent := filepath.Dir(dir); ; parent = filepath.Dir(parent) {
		pi, err := os.Stat(parent)
		if errors.Is(err, fs.ErrNotExist) && parent != filepath.Dir(parent) {
			continue
		}
		if err != nil {
			break
		}
		if pi.IsDir() && writable(parent) {
			return nil
		}
		break
	}
	return &PathError{Field: field, Path: dir, Message: fmt.Sprintf("Downstream can't create the %s folder %s.", field, dir)}
}
