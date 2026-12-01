package engine

import (
	"context"
	"errors"
	"sync"
	"syscall"
	"time"

	"downstream/internal/nntp"
	"downstream/internal/store"
	"downstream/internal/yenc"
)

// fetcher fetches an article body. *nntp.Pool implements it; unit tests
// use fakes.
type fetcher interface {
	Body(ctx context.Context, messageID string, buf []byte) ([]byte, error)
}

// outcome is how a worker classifies the result of one fetch.
type outcome int

const (
	// outcomeDone: the body decoded (possibly damaged) and was written.
	outcomeDone outcome = iota
	// outcomeMiss: the server does not have a usable copy (430, 411, 423
	// or 451, body too large, 500/501 for this article, no or invalid
	// yEnc header, a part that does not fit the file).
	outcomeMiss
	// outcomeRetry: the fetch was cancelled or hit a transient error
	// (connection lost, dial error, timeout); the segment is requeued
	// without a tried mark. A *nntp.ResponseError that lands here (503, say)
	// while the fetch context is live is an article error: the server
	// answered for this one article, so the segment is retried through
	// sched.retry, at most maxArticleRetries times per server, and the reply
	// does not count as a server failure.
	outcomeRetry
	// outcomeServerDown: the server rejected the login or refused
	// (nntp.ErrAuthFailed, ErrInsecureAuth, and ErrAuthRequired that
	// survived the pool's own re-login); the segment is requeued and the
	// server becomes serverFailed. ErrServiceUnavailable (502) is
	// transient (outcomeRetry): providers send it at the connection limit.
	outcomeServerDown
	// outcomeDiskFull: writing the part failed (ENOSPC or any other write
	// error except errBadPart); the segment is requeued, the engine pauses
	// all downloads and shows WarnDiskFull with the error. It does not
	// count as a server error.
	outcomeDiskFull
	// outcomeFileFailed: the file cannot be created because of its name
	// (doc.go "End of a download"); the segment is requeued and the job
	// fails with the reason.
	outcomeFileFailed
)

// classifyFetch maps the error of a fetch to an outcome. ctx is the
// context the fetch ran with: when ctx.Err() is not nil the outcome is
// outcomeRetry whatever err says. Write errors pass through it too, so an
// error matching syscall.ENOSPC gives outcomeDiskFull. 411, 423 and 451
// match nntp.ErrNoSuchArticle like 430 (see nntp.ResponseError.Is). Unknown
// errors are transient.
func classifyFetch(ctx context.Context, err error) outcome {
	switch {
	case ctx.Err() != nil:
		return outcomeRetry
	case errors.Is(err, syscall.ENOSPC):
		return outcomeDiskFull
	case errors.Is(err, nntp.ErrNoSuchArticle), errors.Is(err, nntp.ErrBodyTooLarge),
		errors.Is(err, errBadPart), isRequestError(err):
		return outcomeMiss
	case errors.Is(err, nntp.ErrAuthFailed), errors.Is(err, nntp.ErrInsecureAuth), errors.Is(err, nntp.ErrAuthRequired):
		return outcomeServerDown
	default:
		return outcomeRetry
	}
}

// isRequestError reports a 500 or 501 reply: the request failed on this
// server (nntp.md "Error codes that matter": "log and fail the request"),
// for example for a malformed message-id from the NZB.
func isRequestError(err error) bool {
	var re *nntp.ResponseError
	return errors.As(err, &re) && (re.Code == 500 || re.Code == 501)
}

// classifyWrite maps an error of fileWriter.write: errBadPart is a miss, a
// cancelled fetch is retried, a file that cannot be created because of its
// name fails its job, and every other create, open or write error is a
// disk problem (outcomeDiskFull), never a server error.
func classifyWrite(ctx context.Context, err error) outcome {
	switch {
	case ctx.Err() != nil:
		return outcomeRetry
	case errors.Is(err, errBadPart):
		return outcomeMiss
	case fileLost(err), errors.Is(err, errWriterClosed):
		// The job directory or a file with done segments was removed or
		// changed (the job is distrusted), or the file was closed
		// meanwhile: the next attempt opens it again.
		return outcomeRetry
	case errors.Is(err, errCreate) && nameError(err):
		return outcomeFileFailed
	default:
		return outcomeDiskFull
	}
}

// fileLost reports a file that cannot be opened because it or its job
// directory is gone, or that changed size while it was closed (doc.go
// "End of a download").
func fileLost(err error) bool {
	return errors.Is(err, errCreate) && errors.Is(err, syscall.ENOENT) || errors.Is(err, errFileChanged)
}

// jobDirFailed reports an error of creating or opening the job directory
// itself that its name or type caused, so the job fails instead of the
// queue pausing.
func jobDirFailed(err error) bool {
	return errors.Is(err, errJobDir) && nameError(err)
}

// nameError reports an error caused by the file's name or type rather
// than by the disk (doc.go "End of a download").
func nameError(err error) bool {
	for _, errno := range []syscall.Errno{
		syscall.ENAMETOOLONG, syscall.EINVAL, syscall.EILSEQ, syscall.EISDIR, syscall.ENOTDIR, syscall.EFBIG,
	} {
		if errors.Is(err, errno) {
			return true
		}
	}
	return false
}

// maxTransient is the number of transient errors in a row, without a
// success in between, after which a server becomes serverUnreachable. It is
// tried again after a backoff from serverRetryMin doubling to
// serverRetryMax.
const maxTransient = 5

// maxArticleRetries is the number of article errors one server may report
// for one segment; the last one counts as a miss on that server
// (sched.retry).
const maxArticleRetries = 3

const (
	serverRetryMin = 30 * time.Second
	serverRetryMax = 5 * time.Minute
)

// classifyPart maps the error of yenc.Decode to an outcome. nil gives
// outcomeDone; yenc.ErrCRCMismatch, ErrSizeMismatch and ErrTruncated give
// outcomeDone with damaged set (yenc.md "Validation": write the bytes,
// par2 repairs); every other error gives outcomeMiss.
func classifyPart(err error) (o outcome, damaged bool) {
	switch {
	case err == nil:
		return outcomeDone, false
	case errors.Is(err, yenc.ErrCRCMismatch), errors.Is(err, yenc.ErrSizeMismatch), errors.Is(err, yenc.ErrTruncated):
		return outcomeDone, true
	default:
		return outcomeMiss, false
	}
}

// diskLowBytes is the free space below which the status carries
// WarnDiskLow.
const diskLowBytes = 1 << 30

// buffers are a worker's own body and decode buffers, reused for every
// segment.
type buffers struct {
	body    []byte
	decoded []byte
}

// decodeBuf returns a decode buffer for a body of n bytes; a decoded part
// is never longer than its body.
func (b *buffers) decodeBuf(n int) []byte {
	if cap(b.decoded) < n {
		b.decoded = make([]byte, n)
	}
	return b.decoded[:cap(b.decoded)]
}

// fetchResult is the outcome of one task.
type fetchResult struct {
	outcome outcome
	err     error
	// bytes is the body length of a delivered segment.
	bytes   int
	damaged bool
	// transient: a server error that counts toward maxTransient.
	transient bool
	// articleErr: the server answered for this one article with a reply
	// that is no miss (503, say). It is retried up to maxArticleRetries
	// times and counts neither toward maxTransient nor resets it.
	articleErr bool
	// lost: the job directory or a file with done segments vanished or
	// changed; the job is distrusted.
	lost bool
}

// downReport says why a server must stop working.
type downReport struct {
	state serverState // serverUnreachable or serverFailed
	cause error
}

// downSignal collects why the workers of a runner must stop. The first
// report cancels the workers; a failure wins over unreachable.
type downSignal struct {
	mu     sync.Mutex
	cancel context.CancelFunc
	set    bool
	report downReport
}

func (d *downSignal) down(state serverState, cause error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.set || (state == serverFailed && d.report.state != serverFailed) {
		d.set, d.report = true, downReport{state: state, cause: cause}
	}
	d.cancel()
}

// result returns the report; ok is false when nothing was reported.
func (d *downSignal) result() (r downReport, ok bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.report, d.set
}

// worker fetches segments for the runner's server until ctx ends or the
// scheduler closes.
func (r *runner) worker(ctx context.Context, pool fetcher, down *downSignal) {
	var bufs buffers
	for {
		t, err := r.e.sched.next(ctx, r.srv.ID)
		if err != nil {
			return
		}
		r.handle(ctx, pool, t, &bufs, down)
	}
}

// handle runs one task. The lease covers the task until its result is
// booked (report), so a held job has no result in flight or unbooked;
// what pauses the queue or fails the job comes after the release.
func (r *runner) handle(ctx context.Context, pool fetcher, t task, b *buffers, down *downSignal) {
	e := r.e
	l, err := e.acquire(ctx, t)
	if err != nil {
		e.sched.requeue(t)
		switch {
		case errors.Is(err, errJobGone):
		case jobDirFailed(err):
			e.mu.Lock()
			j := e.jobs[t.Job]
			e.mu.Unlock()
			if j != nil {
				e.failJob(ctx, j, folderFailure(j.rec.Dir, err))
			}
		default:
			e.diskProblem(ctx, err)
		}
		return
	}
	res := r.fetch(ctx, pool, l, t, b)
	r.report(ctx, t, l, res, down)
	l.release()

	switch res.outcome {
	case outcomeDiskFull:
		e.diskProblem(ctx, res.err)
	case outcomeFileFailed:
		e.failJob(ctx, l.job, createFailure(l.file.name, res.err))
	}
}

// report reports a task to the scheduler exactly once and books it.
func (r *runner) report(ctx context.Context, t task, l *lease, res fetchResult, down *downSignal) {
	e := r.e
	switch res.outcome {
	case outcomeDone:
		r.transient.Store(0)
		r.refused.reset()
		usedUp := e.settle(ctx, t, func() result { return e.sched.complete(t) }, &delivery{server: r.srv.ID, bytes: res.bytes, damaged: res.damaged})
		switch {
		case usedUp:
			// The block is used up: the runner stops its workers and reports
			// the server failed (docs/block-accounts.md).
			down.down(serverFailed, errQuotaUsedUp)
		case r.clearUsedUp.CompareAndSwap(true, false):
			// Started from status quota-used-up and delivering: the block
			// has room, so the stored status goes back to ok.
			if err := e.deps.Store.SetServerStatus(ctx, r.srv.ID, store.ServerOK, time.Now()); err != nil && ctx.Err() == nil {
				e.log.ErrorContext(ctx, "save server status", "server", r.srv.Name, "err", err)
			}
		}
	case outcomeMiss:
		r.transient.Store(0)
		r.refused.reset()
		e.log.DebugContext(ctx, "segment not on server", "server", r.srv.Name, "job", t.Job, "file", t.File, "segment", t.Seg, "err", res.err)
		// Only an article the server does not have counts as its miss
		// (store.ServerUsage.Missing); a damaged or oversized copy does not.
		missedBy := ""
		if errors.Is(res.err, nntp.ErrNoSuchArticle) {
			missedBy = r.srv.ID
		}
		e.settleMiss(ctx, t, func() result { return e.sched.miss(t, r.srv.ID) }, missedBy)
	case outcomeRetry:
		if res.articleErr {
			// Not a connection-level error: the cap of sched.retry moves
			// the segment on, so the transient counter stays as it is.
			e.settle(ctx, t, func() result { return e.sched.retry(t, r.srv.ID) }, nil)
			return
		}
		e.sched.requeue(t)
		if res.lost {
			e.mu.Lock()
			e.distrust(ctx, l.job, l.file, "A file or the folder of this job was removed or changed while it was downloading.")
			e.mu.Unlock()
		}
		if res.transient && r.transient.Add(1) >= maxTransient {
			down.down(serverUnreachable, res.err)
		}
	case outcomeServerDown:
		e.sched.requeue(t)
		down.down(serverFailed, res.err)
	case outcomeDiskFull, outcomeFileFailed:
		e.sched.requeue(t)
	}
}

// fetch fetches, decodes and writes one segment. The fetch runs under a
// context that ends with the worker (ctx) and with the job, and
// cancellation is told from server errors by that context's Err (doc.go
// "Failover").
func (r *runner) fetch(ctx context.Context, pool fetcher, l *lease, t task, b *buffers) fetchResult {
	fctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := l.job.onLeave(cancel)
	defer stop()

	seg := l.file.segments[t.Seg]
	if err := r.e.limiter.wait(fctx, seg.Bytes); err != nil {
		return fetchResult{outcome: outcomeRetry, err: err}
	}
	body, err := pool.Body(fctx, seg.MessageID, b.body)
	r.e.limiter.adjust(int64(len(body)) - reservation(seg.Bytes))
	if err != nil {
		o := classifyFetch(fctx, err)
		var re *nntp.ResponseError
		// 400 and 502 are about the account (connection limit), not the
		// article: they stay transient server errors.
		article := o == outcomeRetry && fctx.Err() == nil && errors.As(err, &re) &&
			!errors.Is(err, nntp.ErrTooManyConnections) && !errors.Is(err, nntp.ErrServiceUnavailable)
		return fetchResult{
			outcome: o, err: err, articleErr: article,
			transient: o == outcomeRetry && fctx.Err() == nil && !article,
		}
	}
	b.body = body

	part, err := yenc.Decode(b.decodeBuf(len(body)), body)
	o, damaged := classifyPart(err)
	if o != outcomeDone {
		return fetchResult{outcome: o, err: err}
	}
	if err := l.writer.write(part, t.Seg); err != nil {
		return fetchResult{outcome: classifyWrite(fctx, err), err: err, lost: fileLost(err)}
	}
	return fetchResult{outcome: outcomeDone, bytes: len(body), damaged: damaged}
}
