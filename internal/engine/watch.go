package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"time"

	"downstream/internal/nzb"
	"downstream/internal/store"
)

// Suffixes of watch folder files after they were handled.
const (
	suffixQueued = ".queued"
	suffixFailed = ".failed"
)

// watcher adds the NZB files that appear in the watch folder. Only the
// folder itself is scanned, not subfolders. A file is taken once its size
// and mtime were the same in two scans in a row, so a file that is still
// being written is left alone.
type watcher struct {
	e        *Engine
	dir      string
	interval time.Duration
	// seen holds the stamps of the candidate files at the last scan.
	seen map[string]fileStamp
	// taken holds the files added in this run that are still there
	// because renaming them failed; they are added again only when their
	// size or mtime changes.
	taken map[string]fileStamp
}

// fileStamp is what tells a finished file from one still being written.
type fileStamp struct {
	size  int64
	mtime time.Time
}

// run scans the folder every interval until ctx ends.
func (w *watcher) run(ctx context.Context) {
	t := time.NewTicker(w.interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := w.scan(ctx); err != nil && ctx.Err() == nil {
				w.e.log.WarnContext(ctx, "scan watch folder", "err", err)
			}
		}
	}
}

// scan takes the stable NZB files and remembers the others.
func (w *watcher) scan(ctx context.Context) error {
	root, err := os.OpenRoot(w.dir)
	if err != nil {
		return fmt.Errorf("open watch folder: %w", err)
	}
	defer func() { _ = root.Close() }()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return fmt.Errorf("read watch folder: %w", err)
	}
	next, taken := map[string]fileStamp{}, map[string]fileStamp{}
	for _, de := range entries {
		name := de.Name()
		if !de.Type().IsRegular() || nzbStem(name) == "" {
			continue
		}
		info, err := de.Info()
		if err != nil {
			continue // removed since the listing
		}
		stamp := fileStamp{size: info.Size(), mtime: info.ModTime()}
		switch {
		case w.taken[name].same(stamp):
			taken[name] = stamp
		case w.seen[name].same(stamp):
			if stuck := w.take(ctx, root, name); stuck {
				taken[name] = stamp
			}
		default:
			next[name] = stamp
		}
	}
	w.seen, w.taken = next, taken
	return nil
}

// same reports whether two stamps describe the same file content.
func (s fileStamp) same(o fileStamp) bool {
	return s.size == o.size && s.mtime.Equal(o.mtime) && !s.mtime.IsZero()
}

// take adds one file as a job and renames it to <name>.queued, or to
// <name>.failed when it is not a usable NZB. Other errors leave it for a
// later scan. stuck reports a file that was handled but could not be
// renamed.
func (w *watcher) take(ctx context.Context, root *os.Root, name string) (stuck bool) {
	log := w.e.log.With("file", name)
	data, err := readCapped(root, name)
	if err == nil {
		_, err = w.e.AddNZB(ctx, AddRequest{FileName: nzbStem(name), Data: data, Source: store.SourceWatch})
	}
	suffix := suffixQueued
	switch {
	case err == nil:
		log.InfoContext(ctx, "watch folder file queued")
	case errors.Is(err, nzb.ErrInvalid), errors.Is(err, nzb.ErrTooLarge), errors.Is(err, nzb.ErrNoFiles):
		log.WarnContext(ctx, "watch folder file is not a usable NZB", "err", err)
		suffix = suffixFailed
	case ctx.Err() != nil:
		return false // the watcher is stopping; the file stays for the next one
	default:
		log.ErrorContext(ctx, "add watch folder file", "err", err)
		return false
	}
	if err := root.Rename(name, name+suffix); err != nil {
		log.ErrorContext(ctx, "rename watch folder file; it is added again only when it changes", "err", err)
		return true
	}
	return false
}

// readCapped reads a file of the watch folder, at most nzb.MaxSize bytes.
func readCapped(root *os.Root, name string) ([]byte, error) {
	f, err := root.Open(name)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", name, err)
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, nzb.MaxSize+1))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}
	if len(data) > nzb.MaxSize {
		return nil, fmt.Errorf("read %s: %w", name, nzb.ErrTooLarge)
	}
	return data, nil
}

// nzbStem returns the file name without .nzb or .nzb.gz (any case), or ""
// for other files.
func nzbStem(name string) string {
	lower := strings.ToLower(name)
	for _, ext := range []string{".nzb.gz", ".nzb"} {
		if strings.HasSuffix(lower, ext) && len(name) > len(ext) {
			return name[:len(name)-len(ext)]
		}
	}
	return ""
}
