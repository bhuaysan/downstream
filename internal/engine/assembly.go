package engine

import (
	"cmp"
	"errors"
	"fmt"
	"hash/crc32"
	"io/fs"
	"maps"
	"os"
	"slices"
	"sync"

	"downstream/internal/yenc"
)

// errBadPart means a decoded part does not fit its file: its FileSize
// differs from the size the file already has, exceeds the file's cap, or
// its range ends beyond FileSize. The worker treats it as a miss.
var errBadPart = errors.New("engine: part does not fit the file")

// errCreate marks the errors of creating, opening or pre-allocating a
// file; the OS error is wrapped next to it.
var errCreate = errors.New("engine: cannot create the file")

// errWriterClosed is returned by write after close.
var errWriterClosed = errors.New("engine: file writer closed")

// errFileChanged means a file with done segments no longer has its known
// size on disk when it is opened again; the file is lost (fileLost).
var errFileChanged = errors.New("engine: the file changed on disk")

// fileWriter assembles one file of a job. Its methods are safe for
// concurrent use; write calls for different segments run in parallel
// (os.File.WriteAt is safe for that). The engine closes a writer only when
// no lease of its job exists (doc.go "Locks"); as a defensive net, a write
// that still meets a closed file returns errWriterClosed.
//
// Locks: syncMu serialises sync and close, so a sync never returns while
// another one is still flushing; mu guards the fields below it. The order
// is syncMu → mu. WriteAt and Sync run without mu.
type fileWriter struct {
	root      *os.Root
	name      string
	segments  int
	maxSize   int64
	knownSize int64
	// mustExist: the file has done segments, so open never creates or
	// resizes it. It must exist with knownSize and, when ident is set, be
	// that file unchanged (same inode and modification time); otherwise
	// its data is lost, and open returns errCreate with ENOENT or
	// errFileChanged.
	mustExist bool
	ident     fs.FileInfo

	syncMu sync.Mutex

	mu       sync.Mutex
	f        *os.File
	fileSize int64 // decoded size, set when the file is opened
	dirty    bool  // written since the last sync
	closed   bool
	// failed is the first error of an fsync or of closing the file. sync
	// and close return it from then on: after a failed fsync the kernel
	// may have dropped the dirty pages, and a retry can report success
	// for data that is not on disk (doc.go "Resume").
	failed error
	// pieces are the parts written in this session, by segment index.
	pieces     map[int]piece
	fileCRC    uint32
	hasFileCRC bool
}

// piece is one written part, for checkCRC.
type piece struct {
	begin  int64
	length int64
	crc    uint32
}

// newFileWriter prepares a writer for the file name inside root (the job
// directory, opened with os.OpenRoot so the file cannot escape it). name
// must already be sanitized. segments is the NZB segment count; maxSize
// caps the decoded file size: the highest segment number × the largest
// segment bytes value × 1.1 + 1 MiB (numbers may have gaps, and decoded
// data is never larger than encoded), or segments × nntp.MaxBodySize when
// any segment of the file has no bytes value. knownSize is
// the size saved by an earlier run, 0 when unknown. It does not touch the
// disk.
func newFileWriter(root *os.Root, name string, segments int, maxSize, knownSize int64) *fileWriter {
	return &fileWriter{
		root:      root,
		name:      name,
		segments:  segments,
		maxSize:   maxSize,
		knownSize: knownSize,
		pieces:    map[int]piece{},
	}
}

// write stores one decoded part (Data may come from a damaged part) as
// segment seg. On the first write it creates the file (mode 0o640) and
// pre-allocates it with Truncate(p.FileSize), or opens it without
// truncating when it already exists from an earlier run and has that
// size. It writes p.Data clamped to p.End-p.Begin at offset p.Begin, so a
// damaged part never overwrites its neighbour, and remembers the part's
// CRC and length for checkCRC. It returns errBadPart for a part that does
// not fit, errCreate next to the OS error when the file cannot be created
// or opened, and the wrapped OS error otherwise (ENOSPC must stay
// matchable with errors.Is(err, syscall.ENOSPC)).
func (w *fileWriter) write(p yenc.Part, seg int) error {
	f, err := w.open(p)
	if err != nil {
		return err
	}
	data := p.Data[:min(int64(len(p.Data)), p.End-p.Begin)]
	if _, err := f.WriteAt(data, p.Begin); err != nil {
		if errors.Is(err, os.ErrClosed) {
			return errWriterClosed // defensive: closes wait for the leases
		}
		return fmt.Errorf("write %s at offset %d: %w", w.name, p.Begin, err)
	}
	crc := p.CRC
	if len(data) != len(p.Data) {
		crc = crc32.ChecksumIEEE(data)
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	w.dirty = true
	w.pieces[seg] = piece{begin: p.Begin, length: int64(len(data)), crc: crc}
	if p.HasFileCRC {
		w.fileCRC, w.hasFileCRC = p.FileCRC, true
	}
	return nil
}

// open checks that p fits the file and returns the open file, creating
// and pre-allocating it on the first write.
func (w *fileWriter) open(p yenc.Part) (*os.File, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return nil, errWriterClosed
	}
	if err := w.fits(p); err != nil {
		return nil, err
	}
	if w.f != nil {
		return w.f, nil
	}
	flags := os.O_WRONLY | os.O_CREATE
	if w.mustExist {
		flags = os.O_WRONLY
	}
	f, err := w.root.OpenFile(w.name, flags, 0o640)
	if err != nil {
		return nil, fmt.Errorf("%w %s: %w", errCreate, w.name, err)
	}
	if w.mustExist {
		if err := w.unchanged(f); err != nil {
			_ = f.Close()
			return nil, err
		}
	}
	if err := preallocate(f, p.FileSize); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("%w %s: pre-allocate: %w", errCreate, w.name, err)
	}
	w.f, w.fileSize = f, p.FileSize
	return f, nil
}

// unchanged checks that the opened file f of a writer with mustExist has
// the known size and, when ident is set, is that file unchanged. A stat
// error is returned with errCreate, so it counts as a disk problem.
func (w *fileWriter) unchanged(f *os.File) error {
	fi, err := f.Stat()
	if err != nil {
		return fmt.Errorf("%w %s: stat: %w", errCreate, w.name, err)
	}
	switch {
	case fi.Size() != w.knownSize:
		return fmt.Errorf("%w: %s no longer has its size of %d bytes", errFileChanged, w.name, w.knownSize)
	case w.ident != nil && (!os.SameFile(w.ident, fi) || !w.ident.ModTime().Equal(fi.ModTime())):
		return fmt.Errorf("%w: %s was replaced or overwritten", errFileChanged, w.name)
	}
	return nil
}

// fits returns errBadPart when p does not fit the file. The caller holds
// w.mu.
func (w *fileWriter) fits(p yenc.Part) error {
	size := w.fileSize
	if size == 0 {
		size = w.knownSize
	}
	switch {
	case p.FileSize > w.maxSize:
		return fmt.Errorf("%w: %s: size %d above the cap of %d", errBadPart, w.name, p.FileSize, w.maxSize)
	case p.Begin < 0 || p.End < p.Begin || p.End > p.FileSize:
		return fmt.Errorf("%w: %s: range [%d,%d) outside a %d byte file", errBadPart, w.name, p.Begin, p.End, p.FileSize)
	case size > 0 && p.FileSize != size:
		return fmt.Errorf("%w: %s: size %d, the file has %d", errBadPart, w.name, p.FileSize, size)
	}
	return nil
}

// preallocate sets the size of f to size unless it already has it, which
// keeps the data of an earlier run.
func preallocate(f *os.File, size int64) error {
	fi, err := f.Stat()
	if err != nil {
		return fmt.Errorf("stat: %w", err)
	}
	if fi.Size() == size {
		return nil
	}
	if err := f.Truncate(size); err != nil {
		return fmt.Errorf("truncate: %w", err)
	}
	return nil
}

// stat returns the FileInfo of the open file; ok is false before the
// first write and after close.
func (w *fileWriter) stat() (fi fs.FileInfo, ok bool) {
	w.mu.Lock()
	f := w.f
	w.mu.Unlock()
	if f == nil {
		return nil, false
	}
	fi, err := f.Stat()
	return fi, err == nil
}

// isClosed reports whether close was called. writerFor checks it
// defensively: every close also detaches the writer from its file.
func (w *fileWriter) isClosed() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.closed
}

// size returns the decoded file size once known, else 0.
func (w *fileWriter) size() int64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.fileSize > 0 {
		return w.fileSize
	}
	return w.knownSize
}

// sync fsyncs the file if anything was written since the last sync. It is
// a no-op before the first write. Once an fsync or a close failed, it
// returns that error (see failed), also after close.
func (w *fileWriter) sync() error {
	w.syncMu.Lock()
	defer w.syncMu.Unlock()
	w.mu.Lock()
	f, dirty, failed := w.f, w.dirty && !w.closed, w.failed
	w.dirty = false
	w.mu.Unlock()
	if failed != nil {
		return failed
	}
	if f == nil || !dirty {
		return nil
	}
	if err := f.Sync(); err != nil {
		return w.fail(fmt.Errorf("sync %s: %w", w.name, err))
	}
	return nil
}

// fail records err as the writer's failure, unless one is recorded
// already, and returns it.
func (w *fileWriter) fail(err error) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.failed == nil {
		w.failed = err
	}
	return err
}

// checkCRC compares the whole-file crc32 from =yend with the part CRCs
// combined by yenc.CombineCRC. checked is false when the check is not
// possible: no part carried a file CRC, or not every segment was written
// in this session (missing segments, resumed file).
func (w *fileWriter) checkCRC() (match, checked bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.hasFileCRC || len(w.pieces) != w.segments {
		return false, false
	}
	pieces := slices.SortedFunc(maps.Values(w.pieces), func(a, b piece) int { return cmp.Compare(a.begin, b.begin) })

	var crc uint32
	var offset int64
	for _, p := range pieces {
		if p.begin != offset {
			return false, true // a gap or an overlap
		}
		crc = yenc.CombineCRC(crc, p.crc, p.length)
		offset += p.length
	}
	return offset == w.fileSize && crc == w.fileCRC, true
}

// close syncs and closes the file. It is safe to call more than once and
// before the first write. It returns the writer's failure when an fsync
// or a close failed, now or earlier (see failed).
func (w *fileWriter) close() error {
	w.syncMu.Lock()
	defer w.syncMu.Unlock()
	w.mu.Lock()
	f, dirty, failed := w.f, w.dirty, w.failed
	w.f, w.dirty, w.closed = nil, false, true
	w.mu.Unlock()
	if f == nil {
		return failed
	}
	err := failed
	if dirty && err == nil {
		if serr := f.Sync(); serr != nil {
			err = fmt.Errorf("sync %s: %w", w.name, serr)
		}
	}
	if cerr := f.Close(); cerr != nil {
		err = errors.Join(err, fmt.Errorf("close %s: %w", w.name, cerr))
	}
	if err != nil {
		return w.fail(err)
	}
	return nil
}
