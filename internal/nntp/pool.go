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
	// While the limit is lowered by a 400, the pool probes for one more
	// connection. The delay before the first probe is probeDelayMin; each
	// refused probe doubles it up to probeDelayMax.
	probeDelayMin = 2 * time.Second
	probeDelayMax = 30 * time.Second
)

// Pool manages the connections to one server.
//
// It dials lazily, up to Config.MaxConns connections, and sends each call
// to a connection with a free pipeline slot. Connections idle for longer
// than Config.IdleTimeout are closed by one janitor goroutine that Close
// stops. A caller waiting for a free slot is woken when one frees up,
// including a slot held by a request whose caller gave up; it never polls.
//
// Each dial (TCP connect, TLS handshake, greeting and AUTHINFO) is limited
// to Config.ReadTimeout on top of the caller's context, so a server that
// accepts the connection and then stays silent cannot hold a call forever.
// Failed dials are retried with exponential backoff (50 ms doubling to at
// most 2 s); a dial error is returned to the caller that made the attempt
// and does not make the pool unusable.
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
// (nntp.md "Error codes that matter"). Without configured credentials a
// fresh connection cannot help: the call returns ErrAuthRequired and the
// connection is kept.
//
// ErrInsecureAuth puts the pool into a failed state: every later call
// returns that error until the pool is replaced. So do ErrAuthFailed
// (481/482) and ErrServiceUnavailable (502) when no other connection is
// open or being dialed. With other connections open or being dialed, both
// are treated like a 400: providers send a 502 greeting or refuse the login
// when the account's connection limit is exceeded (nntp.md "Real-world
// quirks"), and another connection of the same account shows that the
// credentials are not the problem.
//
// ErrTooManyConnections (and a 502 or refused login treated like it)
// lowers the live connection limit to the number of connections currently
// open (at least one) and logs one warning. While
// the limit is lowered, the pool tries one more connection than it has,
// up to MaxConns; the first try comes after 2 s and the delay doubles after
// each refusal up to 30 s. A refused probe is logged at debug
// level and keeps the limit, a successful one raises it. Only a dial that
// was started as such a probe counts: a dial that was already under way
// when the 400 arrived and then succeeds only adds its connection to the
// limit and leaves the probe schedule alone. While other
// connections are open, a failed dial of any kind does not fail the call:
// it waits for one of the open connections instead. Only when no
// connection is open does the caller get the dial error.
type Pool struct {
	cfg      Config
	log      *slog.Logger
	maxConns int
	depth    int
	idle     time.Duration
	dialTime time.Duration // bound for one dial, from Config.ReadTimeout

	ctx    context.Context // cancelled by Close
	cancel context.CancelFunc
	wg     sync.WaitGroup // calls and the janitor

	mu       sync.Mutex
	conns    []*poolConn
	limit    int // live connection limit, at most maxConns
	dialing  int
	failures int       // consecutive failed dials
	nextDial time.Time // no dial before this time
	// limited is set while the limit is lowered by a 400. The pool then
	// probes for one more connection, no sooner than nextProbe.
	limited    bool
	nextProbe  time.Time
	probeDelay time.Duration
	failed     error
	closed     bool
	notify     chan struct{} // closed and replaced when state changes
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
	p.dialTime = cfg.ReadTimeout
	if p.dialTime <= 0 {
		p.dialTime = DefaultReadTimeout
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

// TestConnections opens up to n connections to the server at the same
// time (each: dial, greeting, AUTHINFO, DATE), keeps every one that opened
// until all attempts are done, then closes them with QUIT. It returns how
// many opened. err is nil when at least one opened, else the error of the
// first attempt (wrapped like TestConnection's), so callers can map it.
// n < 1 counts as 1. The whole call is bounded like TestConnection. It
// backs the "Test" button in the UI, which reports the number.
func TestConnections(ctx context.Context, cfg Config, n int) (opened int, err error) {
	n = max(n, 1)
	timeout := cfg.ReadTimeout
	if timeout <= 0 {
		timeout = DefaultReadTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	conns := make([]*Conn, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, err := Dial(ctx, cfg)
			if err != nil {
				errs[i] = fmt.Errorf("test connection: %w", err)
				return
			}
			if _, err := c.Date(ctx); err != nil {
				_ = c.Close()
				errs[i] = fmt.Errorf("test connection: %w", err)
				return
			}
			conns[i] = c
		}()
	}
	wg.Wait()
	for _, c := range conns {
		if c != nil {
			opened++
			_ = c.Close()
		}
	}
	if opened > 0 {
		return opened, nil
	}
	return 0, errs[0]
}

// TestConnection dials the server, authenticates, sends DATE and QUIT. It
// backs the "Test" button in the UI. The whole call is bounded by
// cfg.ReadTimeout (DefaultReadTimeout when 0) on top of ctx, so a server
// that stays silent cannot hang it.
func TestConnection(ctx context.Context, cfg Config) error {
	timeout := cfg.ReadTimeout
	if timeout <= 0 {
		timeout = DefaultReadTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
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
	authRetried := false
	for range maxAttempts {
		var pc *poolConn
		pc, err = p.acquire(ctx)
		if err != nil {
			return err
		}
		err = op(pc.c)
		p.release(pc)
		switch {
		case errors.Is(err, ErrAuthRequired) && p.cfg.Username != "" && !authRetried:
			// The session expired. Drop the connection; the retry dials a
			// new one, which logs in again.
			authRetried = true
			p.drop(pc)
			p.log.DebugContext(ctx, "authentication required, reconnecting")
		case errors.Is(err, ErrConnectionLost) && ctx.Err() == nil:
			p.log.DebugContext(ctx, "connection lost, retrying", "err", err)
		default:
			return err
		}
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
			// Slots held by callers that gave up count as busy until the
			// server has answered (or the read timeout fails the Conn).
			if pc.inflight < p.depth && pc.c.slotsInUse() < p.depth && (best == nil || pc.inflight < best.inflight) {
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
		open := len(p.conns) + p.dialing
		// Below the limit the pool may dial once the backoff has passed. At
		// the limit it may probe with one more connection, in case the
		// server allows more again; while the limit is lowered by a 400
		// that happens no sooner than nextProbe.
		canDial, probe := false, false
		switch {
		case open < p.limit:
			canDial, wait = true, time.Until(p.nextDial)
		case open == p.limit && p.limit < p.maxConns:
			canDial, probe = true, true
			wait = max(time.Until(p.nextDial), time.Until(p.nextProbe))
		}
		if canDial && wait <= 0 {
			dial = true
			p.dialing++
		}
		changed := p.notify
		p.mu.Unlock()
		closeConns(dead)

		if dial {
			pc, retry, err := p.dial(ctx, probe)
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
// instead of failing. probe marks a dial started above the lowered limit.
func (p *Pool) dial(ctx context.Context, probe bool) (pc *poolConn, retry bool, err error) {
	dctx, cancel := p.dialContext(ctx)
	defer cancel()
	// A server that accepts the connection and then stays silent must not
	// hold the call forever.
	dctx, cancelTimeout := context.WithTimeout(dctx, p.dialTime)
	defer cancelTimeout()

	c, err := dialConn(dctx, p.cfg, p.wake)

	var orphan *Conn
	pc, orphan, retry, err = p.dialDone(ctx, c, err, probe)
	if orphan != nil {
		_ = orphan.Close()
	}
	return pc, retry, err
}

// wake tells waiting callers that pool capacity may have changed: a slot
// held by an abandoned request was freed, or a connection failed or was
// closed. It must broadcast unconditionally; waiters re-check (and prune
// dead connections) themselves.
func (p *Pool) wake() {
	p.mu.Lock()
	p.broadcastLocked()
	p.mu.Unlock()
}

// dialDone records the result of a dial. A connection that arrives after
// Close is returned as orphan for the caller to close outside the lock.
// Only a dial that was started as a probe may raise the lowered limit.
func (p *Pool) dialDone(ctx context.Context, c *Conn, dialErr error, probe bool) (pc *poolConn, orphan *Conn, retry bool, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	defer p.broadcastLocked()
	p.dialing--

	if dialErr == nil {
		if p.closed {
			return nil, c, false, ErrPoolClosed
		}
		pc = &poolConn{c: c, inflight: 1, lastUsed: time.Now()}
		p.conns = append(p.conns, pc)
		switch {
		case probe:
			// A probe succeeded: the server allows more again.
			p.limit = max(p.limit, len(p.conns))
			p.limited = false
			p.nextProbe = time.Time{}
		case len(p.conns) > p.limit:
			// The dial started before a 400 lowered the limit. The
			// connection exists, but it says nothing about the server's
			// limit: keep the probe schedule as it is.
			p.limit = len(p.conns)
		}
		p.failures = 0
		p.nextDial = time.Time{}
		return pc, nil, false, nil
	}
	if p.closed {
		return nil, nil, false, ErrPoolClosed
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, nil, false, ctxErr
	}

	// With no connection open (or being opened) a 502 greeting or a refused
	// login is final; otherwise it is the connection limit, because some
	// providers refuse the login of a connection over the account's limit
	// (nntp.md "Real-world quirks").
	others := len(p.conns) > 0 || p.dialing > 0
	switch {
	case errors.Is(dialErr, ErrInsecureAuth),
		errors.Is(dialErr, ErrAuthFailed) && !others,
		errors.Is(dialErr, ErrServiceUnavailable) && !others:
		p.failed = dialErr
		p.log.WarnContext(ctx, "server unusable, pool failed", "err", dialErr)
		return nil, nil, false, dialErr
	case errors.Is(dialErr, ErrTooManyConnections), errors.Is(dialErr, ErrServiceUnavailable),
		errors.Is(dialErr, ErrAuthFailed):
		p.limit = max(1, len(p.conns))
		p.backoffLocked()
		if p.limited {
			// Refusals of dials that were already under way when the limit
			// was lowered arrive before nextProbe and change nothing.
			if !time.Now().Before(p.nextProbe) {
				p.probeDelay = min(2*p.probeDelay, probeDelayMax)
				p.nextProbe = time.Now().Add(p.probeDelay)
			}
			p.log.DebugContext(ctx, "connection refused, limit kept", "limit", p.limit, "err", dialErr)
		} else {
			p.limited = true
			p.probeDelay = probeDelayMin
			p.nextProbe = time.Now().Add(p.probeDelay)
			p.log.WarnContext(ctx, "server refused a connection, limit lowered", "limit", p.limit, "err", dialErr)
		}
		// Other connections exist or are being opened: use those.
		return nil, nil, others, dialErr
	default:
		p.backoffLocked()
		p.log.DebugContext(ctx, "dial failed", "err", dialErr)
		return nil, nil, len(p.conns) > 0, dialErr
	}
}

// drop removes a connection from the pool and closes it.
func (p *Pool) drop(pc *poolConn) {
	p.mu.Lock()
	for i, x := range p.conns {
		if x == pc {
			p.conns = append(p.conns[:i], p.conns[i+1:]...)
			break
		}
	}
	p.broadcastLocked()
	p.mu.Unlock()
	_ = pc.c.Close()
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
