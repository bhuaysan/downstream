package postproc

import (
	"context"
	"os"
)

// ArchiveFormat is the tool family of an archive set.
type ArchiveFormat int

// The archive formats.
const (
	// FormatRar is extracted with unrar.
	FormatRar ArchiveFormat = iota + 1
	// Format7z covers .7z and .zip, extracted with 7z.
	Format7z
)

// ArchiveSet is one archive, possibly in several volumes.
type ArchiveSet struct {
	Format ArchiveFormat
	// First is the volume passed to the tool, relative to the job
	// directory.
	First string
	// Volumes are all files of the set, First included, relative to the
	// job directory; cleanup deletes them after a successful extraction.
	Volumes []string
}

// FindArchives returns the archive sets among names (paths relative to
// root), detected by name (docs/postproc.md, "Finding archive sets") and
// confirmed by the magic bytes of the first volume. Files with an archive
// name but no magic are left out and returned in skipped. Sets are
// sorted by First.
func FindArchives(root *os.Root, names []string) (sets []ArchiveSet, skipped []string, err error) {
	_, _ = root, names
	return nil, nil, errNotImplemented
}

// ExtractResult is the result of one extraction run.
type ExtractResult struct {
	// Code is the tool's exit code; 1 is a warning (docs/postproc.md,
	// "Results").
	Code int
	// Output is the tail of stdout and stderr, at most MaxOutput bytes,
	// with the password masked.
	Output []byte
}

// Extract extracts set from dir into dest (an absolute folder inside
// dir) with unrar or 7z. password "" means "never prompt" (unrar -p-, 7z
// -p). limit caps the bytes written to dest: Extract checks the listed
// size first and watches dest while the tool runs, cancelling it beyond
// limit (ErrUnpackTooLarge). An encrypted archive without the right
// password returns ErrPasswordRequired; a missing tool ErrToolMissing.
// Any other non-zero exit except a warning is returned as an error that
// carries the result.
func (t *Tools) Extract(ctx context.Context, dir string, set ArchiveSet, dest, password string, limit int64) (ExtractResult, error) {
	_, _, _, _, _, _ = ctx, dir, set, dest, password, limit
	return ExtractResult{}, errNotImplemented
}

// Removed is an entry the tree check deleted.
type Removed struct {
	// Path is relative to the checked folder.
	Path string
	// Why is "symlink", "hard link", "device", "fifo" or "socket".
	Why string
}

// checkTree walks dir inside root without following links and removes
// every symlink, device, FIFO, socket and regular file with more than
// one hard link (docs/postproc.md, "Security"). It returns what it
// removed, the number of entries and the bytes of the regular files
// that are left; more than MaxEntries entries is ErrUnpackTooLarge.
func checkTree(ctx context.Context, root *os.Root, dir string) (removed []Removed, entries int, bytes int64, err error) {
	_, _, _ = ctx, root, dir
	return nil, 0, 0, errNotImplemented
}

// maskPassword returns args with every argument that starts with "-p"
// (other than "-p" and "-p-") replaced by "-p***", for log lines.
func maskPassword(args []string) []string {
	_ = args
	return nil
}
