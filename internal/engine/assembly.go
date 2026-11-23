//nolint:unused // Contract stub: the tests written next use it; the implementation removes this line.
package engine

import (
	"errors"
	"os"

	"downstream/internal/yenc"
)

// errBadPart means a decoded part does not fit its file: its FileSize
// differs from the size the file already has, exceeds the file's cap, or
// its range ends beyond FileSize. The worker treats it as a miss.
var errBadPart = errors.New("engine: part does not fit the file")

// fileWriter assembles one file of a job. Its methods are safe for
// concurrent use; write calls for different segments run in parallel
// (os.File.WriteAt is safe for that).
type fileWriter struct{}

// newFileWriter prepares a writer for the file name inside root (the job
// directory, opened with os.OpenRoot so the file cannot escape it). name
// must already be sanitized. segments is the NZB segment count; maxSize
// caps the decoded file size (segments × nntp.MaxBodySize). knownSize is
// the size saved by an earlier run, 0 when unknown. It does not touch the
// disk.
func newFileWriter(root *os.Root, name string, segments int, maxSize, knownSize int64) *fileWriter {
	return &fileWriter{}
}

// write stores one decoded part (Data may come from a damaged part) as
// segment seg. On the first write it creates the file (mode 0o640) and
// pre-allocates it with Truncate(p.FileSize), or opens it without
// truncating when it already exists from an earlier run and has that
// size. It writes p.Data clamped to p.End-p.Begin at offset p.Begin, so a
// damaged part never overwrites its neighbour, and remembers the part's
// CRC and length for checkCRC. It returns errBadPart for a part that does
// not fit, and the wrapped OS error otherwise (ENOSPC must stay matchable
// with errors.Is(err, syscall.ENOSPC)).
func (w *fileWriter) write(p yenc.Part, seg int) error {
	return errNotImplemented
}

// size returns the decoded file size once known, else 0.
func (w *fileWriter) size() int64 {
	return 0
}

// sync fsyncs the file if anything was written since the last sync. It is
// a no-op before the first write.
func (w *fileWriter) sync() error {
	return errNotImplemented
}

// checkCRC compares the whole-file crc32 from =yend with the part CRCs
// combined by yenc.CombineCRC. checked is false when the check is not
// possible: no part carried a file CRC, or not every segment was written
// in this session (missing segments, resumed file).
func (w *fileWriter) checkCRC() (match, checked bool) {
	return false, false
}

// close syncs and closes the file. It is safe to call more than once and
// before the first write.
func (w *fileWriter) close() error {
	return errNotImplemented
}
