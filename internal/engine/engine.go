package engine

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"downstream/internal/store"
)

var (
	// ErrNotFound means there is no job with the given id. It wraps
	// store.ErrNotFound.
	ErrNotFound = fmt.Errorf("engine: %w", store.ErrNotFound)
	// ErrInvalidState means the command does not apply to the job's
	// current state, for example pausing a completed job.
	ErrInvalidState = errors.New("engine: not possible in the job's current state")
	// ErrNotRunning means a command that needs the running engine was
	// called before Run or after Run returned. AddNZB, Queue, Job, Status
	// and Subscribe work without a running engine; every other command
	// returns ErrNotRunning then.
	ErrNotRunning = errors.New("engine: not running")
)

// errNotImplemented is returned by the API stubs until the package is
// implemented.
var errNotImplemented = errors.New("engine: not implemented")

// Defaults used when the matching Deps field is zero.
const (
	DefaultFlushInterval = 2 * time.Second
	DefaultWatchInterval = 5 * time.Second
)

// Deps are the engine's dependencies and settings.
type Deps struct {
	Store  *store.Store
	Logger *slog.Logger
	// DataDir is the daemon's data directory. Unset store paths default
	// to DataDir/incomplete and DataDir/complete.
	DataDir string
	// FlushInterval is the time between resume checkpoints.
	FlushInterval time.Duration
	// WatchInterval is the time between two scans of the watch folder. A
	// file is added once its size and mtime were unchanged over two scans.
	WatchInterval time.Duration
	// TLSConfig is the base TLS client configuration for servers with TLS
	// enabled. It is cloned per server with ServerName set to the host.
	// Nil uses the system defaults. Tests use it to trust nntptest's
	// self-signed certificate.
	TLSConfig *tls.Config
}

// Engine is the download engine. Create it with New and start it with Run.
// Its methods are safe for concurrent use.
type Engine struct {
	deps Deps
}

// New returns an engine. It does not touch the store or the disk; Run
// does.
func New(d Deps) *Engine {
	return &Engine{deps: d}
}

// Run loads the queue from the store, resumes unfinished jobs from their
// bitmaps (jobs saved as "downloading" become "queued" until a segment is
// handed out again), starts the server runners, the flusher, the reporter
// and the watcher, and blocks until ctx is cancelled. A file whose done
// bits are set but which is missing on disk, or has a different size than
// the stored FileSize, gets its done bits cleared and is downloaded again.
// A job whose download is already finished when it is loaded (a crash
// between the last checkpoint and FinishJob) is finished at once.
//
// On cancellation it stops handing out segments, cancels the fetches in
// flight (their segments stay unfinished), waits for every goroutine,
// saves a final checkpoint with a fresh 10 s timeout, closes all files and
// pools, and returns nil. It returns an error only when startup fails or
// the final checkpoint cannot be saved. Run must be called once.
func (e *Engine) Run(ctx context.Context) error {
	return errNotImplemented
}
