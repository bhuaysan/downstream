package nntp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

const (
	// maxAttempts bounds how often one call is tried when its connection
	// is lost: the first try plus up to three retries on other or new
	// connections.
	maxAttempts = 4
	// Failed dials back off exponentially from dialBackoffMin, doubling per
	// consecutive failure, up to dialBackoffMax. A successful dial resets it.
	dialBackoffMin = 50 * time.Millisecond
	dialBackoffMax = 2 * time.Second
	// minJanitorInterval keeps the idle check from spinning on tiny timeouts.
	minJanitorInterval = 10 * time.Millisecond
)

// Pool manages the connections to one server.
//
// It dials lazily, up to Config.MaxConns connections, and sends each call
// to a connection with a free pipeline slot. Connections idle for longer
// than Config.IdleTimeout are closed by one janitor goroutine that Close
// stops. Failed dials are retried with exponential backoff (50 ms doubling
// to at most 2 s); a dial error is returned to the caller that made the
// attempt and does not make the pool unusable.
//
// A call that fails with ErrConnectionLost is retried on another
// connection, at most 4 attempts in total, so commands in flight on a
// dropped connection are re-queued rather than lost (nntp.md "Pipelining").
// Other errors, such as ErrNoSuchArticle, and context errors are returned
// unchanged and are not retried.
//
// ErrAuthRequired on an established connection (status 480, for example
// after the provider expired the session) closes that connection, and the
// call is retried once on a fresh connection, which authenticates again
// (nntp.md "Error codes that matter").
//
// ErrAuthFailed and ErrInsecureAuth put the pool into a failed state:
// every later call returns that error until the pool is replaced. So does
// ErrServiceUnavailable (502) when no connection is open; with connections
// open, a 502 greeting is treated like a 400, because providers send
// either when the connection limit is exceeded (nntp.md "Real-world
// quirks").
//
// ErrTooManyConnections lowers the live connection limit to the number of
// connections currently open (at least one) and starts the dial backoff.
// Once the backoff has passed, the pool may open one more connection than
// it has, up to MaxConns; another 400 lowers the limit again. While other
// connections are open, a failed dial of any kind does not fail the call:
// it waits for one of the open connections instead. Only when no
// connection is open does the caller get the dial error.
type Pool struct {
	cfg      Config
	log      *slog.Logger
	maxConns int
	depth    int
	idle     time.Duration

	ctx    context.Context // cancelled by Close
	cancel context.CancelFunc
	wg     sync.WaitGroup // calls and the janitor

	mu       sync.Mutex
	conns    []*poolConn
	limit    int // live connection limit, at most maxConns
	dialing  int
	failures int       // consecutive failed dials
	nextDial time.Time // no dial before this time
	failed   error
	closed   bool
	notify   chan struct{} // closed and replaced when state changes
}

type poolConn struct {
	c        *Conn
	inflight int
	lastUsed time.Time
}

// NewPool returns a pool for one server. It does not dial; the first call
// does. The logger must never receive the password.
func NewPool(cfg Config, logger *slog.Logger) *Pool {
	p := &Pool{
		cfg:      cfg,
		log:      logger.With("host", cfg.Host, "port", cfg.Port),
		maxConns: cfg.MaxConns,
		depth:    cfg.PipelineDepth,
		idle:     cfg.IdleTimeout,
		notify:   make(chan struct{}),
	}
	if p.maxConns <= 0 {
		p.maxConns = DefaultMaxConns
	}
	if p.depth <= 0 {
		p.depth = DefaultPipelineDepth
	}
	if p.idle <= 0 {
		p.idle = DefaultIdleTimeout
	}
	p.limit = p.maxConns
	p.ctx, p.cancel = context.WithCancel(context.Background())
	p.wg.Add(1)
	go p.janitor()
	return p
}

// Body fetches an article body like Conn.Body.
func (p *Pool) Body(ctx context.Context, messageID string, buf []byte) ([]byte, error) {
	var out []byte
	err := p.do(ctx, func(c *Conn) error {
		var err error
		out, err = c.Body(ctx, messageID, buf)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Stat checks that an article exists like Conn.Stat.
func (p *Pool) Stat(ctx context.Context, messageID string) error {
	return p.do(ctx, func(c *Conn) error { return c.Stat(ctx, messageID) })
}

// Close closes every connection and stops the pool's goroutines. Calls
// after Close return ErrPoolClosed. It is safe to call more than once.
func (p *Pool) Close() error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.closed = true
	conns := p.conns
	p.conns = nil
	p.broadcastLocked()
	p.mu.Unlock()

	p.cancel()
	closeConns(conns)
	p.wg.Wait()
	return nil
}

// TestConnection dials the server, authenticates, sends DATE and QUIT. It
// backs the "Test" button in the UI.
func TestConnection(ctx context.Context, cfg Config) error {
	c, err := Dial(ctx, cfg)
	if err != nil {
		return fmt.Errorf("test connection: %w", err)
	}
	defer func() { _ = c.Close() }()
	if _, err := c.Date(ctx); err != nil {
		return fmt.Errorf("test connection: %w", err)
	}
	return nil
}

// do runs op on a pooled connection and retries it on ErrConnectionLost.
func (p *Pool) do(ctx context.Context, op func(*Conn) error) error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return ErrPoolClosed
	}
	p.wg.Add(1)
	p.mu.Unlock()
	defer p.wg.Done()

	var err error
	for range maxAttempts {
		var pc *poolConn
		pc, err = p.acquire(ctx)
		if err != nil {
			return err
		}
		err = op(pc.c)
		p.release(pc)
		if !errors.Is(err, ErrConnectionLost) || ctx.Err() != nil {
			return err
		}
		p.log.DebugContext(ctx, "connection lost, retrying", "err", err)
	}
	return err
}

// acquire returns a connection with one pipeline slot reserved for the
// caller, dialing when there is room for another connection.
func (p *Pool) acquire(ctx context.Context) (*poolConn, error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		p.mu.Lock()
		if p.closed {
			p.mu.Unlock()
			return nil, ErrPoolClosed
		}
		if p.failed != nil {
			err := p.failed
			p.mu.Unlock()
			return nil, err
		}
		dead := p.pruneLocked()

		var best *poolConn
		for _, pc := range p.conns {
			if pc.inflight < p.depth && (best == nil || pc.inflight < best.inflight) {
				best = pc
			}
		}
		if best != nil {
			best.inflight++
			best.lastUsed = time.Now()
			p.mu.Unlock()
			closeConns(dead)
			return best, nil
		}

		var wait time.Duration
		dial := false
		if len(p.conns)+p.dialing < p.limit {
			if wait = time.Until(p.nextDial); wait <= 0 {
				dial = true
				p.dialing++
			}
		}
		changed := p.notify
		p.mu.Unlock()
		closeConns(dead)

		if dial {
			pc, retry, err := p.dial(ctx)
			if pc != nil {
				return pc, nil
			}
			if retry {
				continue
			}
			return nil, err
		}

		if err := waitChange(ctx, changed, wait); err != nil {
			return nil, err
		}
	}
}

// waitChange blocks until changed is closed, d has passed (when d > 0) or
// ctx is done.
func waitChange(ctx context.Context, changed <-chan struct{}, d time.Duration) error {
	var timer <-chan time.Time
	if d > 0 {
		t := time.NewTimer(d)
		defer t.Stop()
		timer = t.C
	}
	select {
	case <-changed:
		return nil
	case <-timer:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// dial opens one connection; the caller has already counted it in
// p.dialing. It returns the new connection with its slot reserved, or an
// error. retry reports that the caller should look for another connection
// instead of failing.
func (p *Pool) dial(ctx context.Context) (pc *poolConn, retry bool, err error) {
	dctx, cancel := p.dialContext(ctx)
	defer cancel()

	c, err := Dial(dctx, p.cfg)

	p.mu.Lock()
	defer p.mu.Unlock()
	defer p.broadcastLocked()
	p.dialing--

	if err == nil {
		if p.closed {
			go func() { _ = c.Close() }()
			return nil, false, ErrPoolClosed
		}
		pc = &poolConn{c: c, inflight: 1, lastUsed: time.Now()}
		p.conns = append(p.conns, pc)
		p.failures = 0
		p.nextDial = time.Time{}
		return pc, false, nil
	}
	if p.closed {
		return nil, false, ErrPoolClosed
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, false, ctxErr
	}

	switch {
	case errors.Is(err, ErrAuthFailed), errors.Is(err, ErrServiceUnavailable), errors.Is(err, ErrInsecureAuth):
		p.failed = err
		p.log.WarnContext(ctx, "server unusable, pool failed", "err", err)
	case errors.Is(err, ErrTooManyConnections):
		p.limit = max(1, len(p.conns))
		p.backoffLocked()
		p.log.WarnContext(ctx, "server has too many connections", "limit", p.limit, "err", err)
		// Other connections exist or are being opened: use those.
		return nil, len(p.conns) > 0 || p.dialing > 0, err
	default:
		p.backoffLocked()
		p.log.DebugContext(ctx, "dial failed", "err", err)
	}
	return nil, false, err
}

// dialContext returns a context that ends when ctx ends or the pool closes.
func (p *Pool) dialContext(ctx context.Context) (context.Context, context.CancelFunc) {
	dctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(p.ctx, cancel)
	return dctx, func() {
		stop()
		cancel()
	}
}

// backoffLocked schedules the earliest time of the next dial.
func (p *Pool) backoffLocked() {
	d := dialBackoffMin
	for range p.failures {
		if d >= dialBackoffMax {
			break
		}
		d *= 2
	}
	d = min(d, dialBackoffMax)
	p.failures++
	p.nextDial = time.Now().Add(d)
}

// release returns the pipeline slot taken by acquire.
func (p *Pool) release(pc *poolConn) {
	p.mu.Lock()
	pc.inflight--
	pc.lastUsed = time.Now()
	dead := p.pruneLocked()
	p.broadcastLocked()
	p.mu.Unlock()
	closeConns(dead)
}

// pruneLocked removes broken connections and returns them for closing.
func (p *Pool) pruneLocked() []*poolConn {
	var dead []*poolConn
	live := p.conns[:0]
	for _, pc := range p.conns {
		select {
		case <-pc.c.dead:
			dead = append(dead, pc)
		default:
			live = append(live, pc)
		}
	}
	clear(p.conns[len(live):])
	p.conns = live
	return dead
}

func (p *Pool) broadcastLocked() {
	close(p.notify)
	p.notify = make(chan struct{})
}

// closeConns closes connections outside the pool lock.
func closeConns(conns []*poolConn) {
	for _, pc := range conns {
		_ = pc.c.Close()
	}
}

// janitor closes connections that were idle for longer than the idle
// timeout. It runs until Close.
func (p *Pool) janitor() {
	defer p.wg.Done()
	ticker := time.NewTicker(max(p.idle/2, minJanitorInterval))
	defer ticker.Stop()
	for {
		select {
		case <-p.ctx.Done():
			return
		case <-ticker.C:
		}
		var stale []*poolConn
		p.mu.Lock()
		live := p.conns[:0]
		for _, pc := range p.conns {
			if pc.inflight == 0 && time.Since(pc.lastUsed) >= p.idle {
				stale = append(stale, pc)
			} else {
				live = append(live, pc)
			}
		}
		clear(p.conns[len(live):])
		p.conns = live
		if len(stale) > 0 {
			p.broadcastLocked()
		}
		p.mu.Unlock()
		if len(stale) > 0 {
			p.log.DebugContext(p.ctx, "closing idle connections", "count", len(stale))
		}
		closeConns(stale)
	}
}
