package engine

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"downstream/internal/postproc"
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
	// ErrJobDamaged means the stored job cannot be loaded: its NZB cannot
	// be read or parsed, or its stored files no longer match it. RetryJob
	// wraps it together with ErrInvalidState. Its text has no "engine:"
	// prefix because it ends up in the failure reason users read.
	ErrJobDamaged = errors.New("the stored job is damaged")
)

// Defaults used when the matching Deps field is zero.
const (
	DefaultFlushInterval = 2 * time.Second
	DefaultWatchInterval = 5 * time.Second
)

const (
	// storeTimeout bounds store writes that must not be cancelled with
	// the caller's context: the final checkpoint and the end of a job.
	storeTimeout = 10 * time.Second
	// dirMode is the mode of the directories the engine creates.
	dirMode = 0o750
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
	// PostProc verifies, repairs, extracts and moves a job whose download
	// is finished (docs/postproc.md). Nil keeps the M2 end of a job: it is
	// saved as completed or failed in the job directory.
	PostProc PostProcessor
}

// PostProcessor runs post-processing for one job; *postproc.Processor
// implements it. The engine calls it from one goroutine, one job at a
// time, and cancels ctx to pause or delete the job or to stop.
type PostProcessor interface {
	Process(ctx context.Context, j postproc.Job, r postproc.Reporter) postproc.Outcome
}

// Engine is the download engine. Create it with New and start it with Run.
// Its methods are safe for concurrent use.
//
// Lock order (see the package doc, "Locks"): pathsMu → cmdMu → ckMu → mu →
// the scheduler's mutex → the broker's.
type Engine struct {
	deps    Deps
	log     *slog.Logger
	events  *broker
	sched   *sched
	limiter *limiter

	// pathsMu serialises SetPaths. It is taken before cmdMu because SetPaths
	// waits for the old watcher, which takes cmdMu in AddNZB, only after it
	// released cmdMu.
	pathsMu sync.Mutex
	// cmdMu serialises the commands, including the ones that wait for
	// goroutines (DeleteJob, ReloadServers), and Run's startup.
	cmdMu sync.Mutex
	// ckMu serialises checkpoints, so an older snapshot is never saved
	// over a newer one.
	ckMu sync.Mutex
	// ckFailures counts failed checkpoints in a row; guarded by ckMu.
	ckFailures int

	// mu guards the fields below.
	mu sync.Mutex
	// run is set while Run is running and cleared when shutdown begins.
	run   *runState
	paths store.Paths
	// watch is the running watcher, nil when the watch folder is off.
	watch *watchRun
	jobs  map[string]*job
	// queue holds the jobs in queue order; queue[i].rec.Position is i.
	queue      []*job
	runners    map[string]*runner
	servers    int // enabled servers
	paused     bool
	speedLimit int64
	// received counts the body bytes fetched since Run started.
	received       int64
	meter          *meter
	freeBytes      int64
	serverWarnings map[string]Warning
	// blocks holds the block of every enabled server that has one.
	blocks map[string]*block
	// pendingUsage holds the unsaved usage of jobs that left the queue
	// (unlink) until the next checkpoint saves it; its entries keep their
	// JobID.
	pendingUsage []store.ServerUsage
	diskWarning  *Warning
	// rollbacks holds the ids of jobs AddNZB stored but could not queue
	// and could not delete; the flusher retries deleting them.
	rollbacks []string

	// postWake wakes the post-processing goroutine (buffer 1, never
	// blocks the sender).
	postWake chan struct{}
}

// watchRun is one running watcher.
type watchRun struct {
	dir    string
	cancel context.CancelFunc
	// done is closed when the watcher's goroutine returned.
	done chan struct{}
}

// runState is what one Run call owns.
type runState struct {
	// ctx is Run's context; runners started later derive from it.
	ctx   context.Context
	group errgroup.Group
}

// New returns an engine. It does not touch the store or the disk; Run
// does.
func New(d Deps) *Engine {
	if d.Logger == nil {
		d.Logger = slog.New(slog.DiscardHandler)
	}
	if d.FlushInterval <= 0 {
		d.FlushInterval = DefaultFlushInterval
	}
	if d.WatchInterval <= 0 {
		d.WatchInterval = DefaultWatchInterval
	}
	return &Engine{
		deps:           d,
		log:            d.Logger,
		events:         newBroker(),
		sched:          newSched(),
		limiter:        newLimiter(0),
		jobs:           map[string]*job{},
		runners:        map[string]*runner{},
		meter:          newMeter(historyLen),
		freeBytes:      -1,
		serverWarnings: map[string]Warning{},
		blocks:         map[string]*block{},
		postWake:       make(chan struct{}, 1),
	}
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
// pools, and returns nil, also when ctx ends during startup. It returns
// an error only when startup fails or the final checkpoint cannot be
// saved. Run must be called once.
func (e *Engine) Run(ctx context.Context) error {
	defer e.events.close()
	rs, finished, err := e.start(ctx)
	if err != nil {
		e.closeJobs()
		if ctx.Err() != nil {
			return nil // cancelled while starting
		}
		return fmt.Errorf("start engine: %w", err)
	}
	for _, j := range finished {
		e.finishDownload(ctx, j)
	}
	<-ctx.Done()
	return e.stop(ctx, rs)
}

// start loads the settings and the queue and starts the goroutines. It
// returns the loaded jobs whose download is already finished.
func (e *Engine) start(ctx context.Context) (*runState, []*job, error) {
	// AddNZB waits for cmdMu, so no job is stored between loading the
	// queue and setting e.run.
	e.cmdMu.Lock()
	defer e.cmdMu.Unlock()

	paths, err := e.loadPaths(ctx)
	if err != nil {
		return nil, nil, err
	}
	limit, err := e.deps.Store.SpeedLimit(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("load speed limit: %w", err)
	}
	servers, err := e.enabledServers(ctx)
	if err != nil {
		return nil, nil, err
	}
	active, left := splitUsedUp(servers, nil)
	e.markUsedUp(ctx, left)
	loaded, err := e.loadQueue(ctx, paths.Incomplete)
	if err != nil {
		return nil, nil, err
	}
	if err := e.saveCleared(ctx, loaded); err != nil {
		for _, l := range loaded {
			l.job.cancel()
		}
		return nil, nil, err
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	e.paths, e.speedLimit, e.servers = paths, limit, len(servers)
	e.limiter.setRate(limit)
	e.sched.setServers(schedServers(active))
	e.setBlocksLocked(servers, nil)
	for _, srv := range servers {
		e.syncQuotaWarningLocked(srv.ID)
	}
	var finished []*job
	for _, l := range loaded {
		switch {
		case l.post != "":
			l.job.postStart = l.post
		case l.job.downloaded():
			finished = append(finished, l.job)
		}
		e.enqueue(l.job, l.sched)
	}

	rs := &runState{ctx: ctx}
	e.run = rs
	for _, srv := range active {
		e.startRunner(ctx, rs, srv)
	}
	rs.group.Go(func() error { e.flusher(ctx); return nil })
	rs.group.Go(func() error { e.reporter(ctx); return nil })
	if e.deps.PostProc != nil {
		rs.group.Go(func() error { e.postLoop(ctx); return nil })
		e.wakePost()
	}
	if paths.Watch != "" {
		e.startWatcherLocked(ctx, rs, paths.Watch)
	}
	e.log.InfoContext(ctx, "engine started", "jobs", len(loaded), "servers", len(servers))
	return rs, finished, nil
}

// stop shuts the engine down: no more hand-outs, every goroutine stopped,
// the files of untrusted jobs reset, a final checkpoint, all files closed.
func (e *Engine) stop(ctx context.Context, rs *runState) error {
	e.mu.Lock()
	e.run = nil
	e.mu.Unlock()
	e.sched.close()
	// The goroutines only return nil; they log their own errors.
	_ = rs.group.Wait()

	e.resetUntrusted(ctx)
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), storeTimeout)
	defer cancel()
	err := e.checkpoint(cctx)
	e.closeJobs()
	if err != nil {
		return fmt.Errorf("final checkpoint: %w", err)
	}
	e.log.InfoContext(cctx, "engine stopped")
	return nil
}

// resetUntrusted resets and saves the files of every untrusted job that
// is not held, once no worker runs, so a restart does not trust their old
// bits; the jobs stay paused. It has its own storeTimeout, apart from the
// final checkpoint's. A job whose reset cannot be saved keeps its stored
// bits; the restart's on-disk check then finds only files that are gone
// or have the wrong size, not a same-size replacement.
func (e *Engine) resetUntrusted(ctx context.Context) {
	ctx, cancel := detached(ctx)
	defer cancel()
	e.mu.Lock()
	var untrusted []*job
	for _, j := range e.queue {
		if j.untrusted && j.holds == 0 {
			untrusted = append(untrusted, j)
		}
	}
	e.mu.Unlock()
	for _, j := range untrusted {
		if err := e.resetAndSave(ctx, j); err != nil {
			e.log.ErrorContext(ctx, "save the reset of a paused job", "job", j.rec.ID, "err", err)
		}
	}
}

// storedPaths returns the stored paths with the absolute defaults under
// DataDir for unset incomplete and completed folders. It creates nothing.
func (e *Engine) storedPaths(ctx context.Context) (store.Paths, error) {
	p, err := e.deps.Store.Paths(ctx)
	if err != nil {
		return store.Paths{}, fmt.Errorf("load paths: %w", err)
	}
	// DataDir may be relative (the config default is ./data); the defaults
	// are made absolute so SetPaths accepts them back unchanged.
	for _, d := range []struct {
		dir  *string
		name string
	}{{&p.Incomplete, "incomplete"}, {&p.Completed, "complete"}} {
		if *d.dir != "" {
			continue
		}
		abs, err := filepath.Abs(filepath.Join(e.deps.DataDir, d.name))
		if err != nil {
			return store.Paths{}, fmt.Errorf("default %s folder: %w", d.name, err)
		}
		*d.dir = abs
	}
	return p, nil
}

// loadPaths returns the stored paths with the defaults under DataDir, and
// creates the incomplete and watch folders.
func (e *Engine) loadPaths(ctx context.Context) (store.Paths, error) {
	p, err := e.storedPaths(ctx)
	if err != nil {
		return store.Paths{}, err
	}
	for _, dir := range []string{p.Incomplete, p.Watch} {
		if dir == "" {
			continue
		}
		if err := os.MkdirAll(dir, dirMode); err != nil {
			return store.Paths{}, fmt.Errorf("create %s: %w", dir, err)
		}
	}
	return p, nil
}

// startWatcherLocked starts a watcher on dir in rs's group and records it in
// e.watch. ctx must be rs.ctx. It stops when ctx ends or when its cancel
// func, kept in e.watch, is called. The caller holds e.mu.
func (e *Engine) startWatcherLocked(ctx context.Context, rs *runState, dir string) {
	ctx, cancel := context.WithCancel(ctx) //nolint:gosec // cancel is kept in the watchRun and called by SetPaths; the parent ctx also stops it
	wr := &watchRun{dir: dir, cancel: cancel, done: make(chan struct{})}
	w := &watcher{e: e, dir: dir, interval: e.deps.WatchInterval}
	rs.group.Go(func() error {
		defer close(wr.done)
		w.run(ctx)
		return nil
	})
	e.watch = wr
}

// enabledServers returns the enabled servers from the store.
func (e *Engine) enabledServers(ctx context.Context) ([]store.Server, error) {
	all, err := e.deps.Store.ListServers(ctx)
	if err != nil {
		return nil, fmt.Errorf("load servers: %w", err)
	}
	var out []store.Server
	for _, s := range all {
		if s.Enabled {
			out = append(out, s)
		}
	}
	return out, nil
}

// schedServers converts servers for the scheduler.
func schedServers(servers []store.Server) []schedServer {
	out := make([]schedServer, len(servers))
	for i, s := range servers {
		out[i] = schedServer{ID: s.ID, Priority: s.Priority}
	}
	return out
}

// closeJobs closes the files of every job in memory, at the end of Run.
func (e *Engine) closeJobs() {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, j := range e.queue {
		j.cancel()
		e.logClose(j, e.closeFiles(j))
	}
}

// running returns the current run, or ErrNotRunning. The caller holds
// e.mu.
func (e *Engine) running() (*runState, error) {
	if e.run == nil {
		return nil, ErrNotRunning
	}
	return e.run, nil
}

// isRunning reports whether Run is running.
func (e *Engine) isRunning() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.run != nil
}

// detached returns a context for store writes that must happen even when
// ctx ends, bounded by storeTimeout.
func detached(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), storeTimeout)
}
