package engine

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"downstream/internal/nntp"
	"downstream/internal/store"
)

// runner downloads from one server: it owns the server's nntp.Pool and its
// workers, and it is the only one that changes the server's state in the
// scheduler while it runs (doc.go "Failover"). It always stops its
// workers before it changes that state, so a worker's own server is
// usable whenever the worker requeues a segment.
type runner struct {
	e      *Engine
	srv    store.Server
	cancel context.CancelFunc
	done   chan struct{}
	// transient counts the transient errors in a row.
	transient atomic.Int32
	// refused counts the 502 replies in a row.
	refused refusals
	// failed is set while the server is failed; guarded by Engine.mu.
	failed bool
	// quotaUsedUp is set while the server is failed because its block is
	// used up; guarded by Engine.mu. ReloadServers restarts such a runner
	// only when the block has room again, never because of a passed
	// connection test.
	quotaUsedUp bool
	// clearUsedUp is set when the runner starts from stored status
	// quota-used-up: its first delivered segment saves status ok.
	clearUsedUp atomic.Bool
}

// startRunner starts the runner of a server under the run's errgroup; ctx
// is Run's context. The caller holds e.mu.
func (e *Engine) startRunner(ctx context.Context, rs *runState, srv store.Server) {
	ctx, cancel := context.WithCancel(ctx)
	r := &runner{e: e, srv: srv, cancel: cancel, done: make(chan struct{})}
	r.clearUsedUp.Store(srv.Status == store.ServerQuotaUsedUp)
	e.runners[srv.ID] = r
	rs.group.Go(func() error {
		defer close(r.done)
		r.run(ctx)
		return nil
	})
}

// stop cancels the runner and waits until it and its workers ended.
func (r *runner) stop() {
	r.cancel()
	<-r.done
}

// maxRefusedProbes is the number of 502 replies in a row, from recovery
// probes or ending work sessions, after which a server counts as refusing
// the account for good (doc.go "Failover"): 15 to 20 minutes with the
// probe pauses.
const maxRefusedProbes = 6

// refusals counts the 502 replies in a row that ended a work session or a
// recovery probe of one server, without a delivered segment in between.
// An account that answers the probe's DATE but sends 502 on every BODY
// would otherwise cycle between unreachable and usable for ever. It is
// safe for concurrent use: workers reset it.
type refusals struct{ n atomic.Int32 }

// note books the error that ended a work session or a probe and reports
// whether the server now refuses the account for good: maxRefusedProbes
// 502 replies in a row. Any other error starts the count again.
func (c *refusals) note(err error) bool {
	if !errors.Is(err, nntp.ErrServiceUnavailable) {
		c.n.Store(0)
		return false
	}
	return c.n.Add(1) >= maxRefusedProbes
}

// reset starts the count again after a delivered segment or a miss: the
// server serves the account.
func (c *refusals) reset() { c.n.Store(0) }

// run works until ctx ends. When the server becomes unreachable it probes
// it with growing pauses and starts working again once it answers; when
// the server fails it waits for ctx (ReloadServers replaces the runner of
// a changed server).
func (r *runner) run(ctx context.Context) {
	for {
		rep, down := r.work(ctx)
		if ctx.Err() != nil || !down {
			return
		}
		if rep.state == serverUnreachable && r.refused.note(rep.cause) {
			rep.state = serverFailed
		}
		if errors.Is(rep.cause, errQuotaUsedUp) && !r.e.blockUsedUp(r.srv.ID) {
			continue // ReloadServers gave the block room before this report came in
		}
		r.e.serverDown(ctx, r.srv, rep.state, rep.cause)
		if rep.state == serverUnreachable && r.recover(ctx) {
			r.e.serverUp(ctx, r.srv)
			continue
		}
		<-ctx.Done()
		return
	}
}

// work runs connections × pipeline depth workers until ctx ends or one of
// them reports the server down, and waits for all of them. Each work
// session has its own pool: a pool that saw a failed login or a 502
// without open connections keeps failing, so a server that recovered
// needs a new one.
func (r *runner) work(ctx context.Context) (downReport, bool) {
	pool := nntp.NewPool(r.e.poolConfig(r.srv), r.e.log.With("server", r.srv.Name))
	defer func() { _ = pool.Close() }()
	wctx, cancel := context.WithCancel(ctx)
	defer cancel()
	down := &downSignal{cancel: cancel}
	r.transient.Store(0)
	var wg sync.WaitGroup
	for range max(r.srv.Connections, 1) * nntp.DefaultPipelineDepth {
		wg.Go(func() { r.worker(wctx, pool, down) })
	}
	wg.Wait()
	return down.result()
}

// recover waits and probes an unreachable server with nntp.TestConnection
// (one connection, DATE, QUIT), with pauses from serverRetryMin doubling
// to serverRetryMax. It returns true once the server answers, and false
// when ctx ends, when the probe finds that the login fails, or after
// maxRefusedProbes 502 replies in a row (refusals); the server is then
// failed. A probe that answers does not reset the 502 count: DATE says
// nothing about BODY.
func (r *runner) recover(ctx context.Context) bool {
	for wait := serverRetryMin; ; wait = min(2*wait, serverRetryMax) {
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return false
		case <-timer.C:
		}
		err := nntp.TestConnection(ctx, r.e.poolConfig(r.srv))
		switch {
		case err == nil:
			return true
		case ctx.Err() != nil:
			return false
		case classifyFetch(ctx, err) == outcomeServerDown:
			r.e.serverDown(ctx, r.srv, serverFailed, err)
			return false
		case r.refused.note(err):
			r.e.serverDown(ctx, r.srv, serverFailed, err)
			return false
		}
		r.e.log.DebugContext(ctx, "server still unreachable", "server", r.srv.Name, "err", err)
	}
}

// poolConfig returns the nntp configuration of a server. The base TLS
// configuration is cloned with ServerName set to the host.
func (e *Engine) poolConfig(srv store.Server) nntp.Config {
	cfg := nntp.Config{
		Host:     srv.Host,
		Port:     srv.Port,
		TLS:      srv.TLS,
		Username: srv.Username,
		Password: srv.Password,
		MaxConns: max(srv.Connections, 1),
	}
	if srv.TLS && e.deps.TLSConfig != nil {
		cfg.TLSConfig = e.deps.TLSConfig.Clone()
		cfg.TLSConfig.ServerName = srv.Host
	}
	return cfg
}

// serverDown saves the server status and shows a warning, then applies
// the down state to the scheduler and records the segments it left
// without a candidate.
func (e *Engine) serverDown(ctx context.Context, srv store.Server, state serverState, cause error) {
	// The warning comes first: booking the missed segments can finish a
	// job, and its end must not be visible before the reason.
	// The block size may have changed since the runner started.
	e.mu.Lock()
	srv.QuotaBytes = 0 // a removed block gives no login hint
	if b, ok := e.blocks[srv.ID]; ok {
		srv.QuotaBytes = b.srv.QuotaBytes
	}
	e.mu.Unlock()
	status, w := downWarning(srv, state, cause)
	if err := e.deps.Store.SetServerStatus(ctx, srv.ID, status, time.Now()); err != nil && ctx.Err() == nil {
		e.log.ErrorContext(ctx, "save server status", "server", srv.Name, "err", err)
	}
	e.mu.Lock()
	if r, ok := e.runners[srv.ID]; ok {
		r.failed = state == serverFailed
		r.quotaUsedUp = errors.Is(cause, errQuotaUsedUp)
	}
	e.serverWarnings[srv.ID] = w
	e.publishStatus()
	e.mu.Unlock()
	e.log.WarnContext(ctx, "server down", "server", srv.Name, "status", status, "err", cause)
	e.changeServers(ctx, func() []missed { return e.sched.setServerState(srv.ID, state) })
}

// serverUp makes an unreachable server usable again after a successful
// probe.
func (e *Engine) serverUp(ctx context.Context, srv store.Server) {
	e.changeServers(ctx, func() []missed { return e.sched.setServerState(srv.ID, serverUsable) })
	if err := e.deps.Store.SetServerStatus(ctx, srv.ID, store.ServerOK, time.Now()); err != nil && ctx.Err() == nil {
		e.log.ErrorContext(ctx, "save server status", "server", srv.Name, "err", err)
	}
	e.mu.Lock()
	delete(e.serverWarnings, srv.ID)
	e.syncQuotaWarningLocked(srv.ID) // the low warning stays while the block is low
	e.publishStatus()
	e.mu.Unlock()
	e.log.InfoContext(ctx, "server reachable again", "server", srv.Name)
}

// downWarning returns the stored status and the status bar warning of a
// server that went down.
func downWarning(srv store.Server, state serverState, cause error) (store.ServerStatus, Warning) {
	if errors.Is(cause, errQuotaUsedUp) {
		return store.ServerQuotaUsedUp, usedUpWarning(srv)
	}
	if state == serverUnreachable {
		return store.ServerUnreachable, Warning{
			Kind:     WarnServerUnreachable,
			Message:  fmt.Sprintf("Downstream cannot reach %s and keeps trying.", srv.Name),
			ServerID: srv.ID,
		}
	}
	// The API has no separate warning kind for a refused account, and the
	// stored status stays "unreachable": the login itself never failed.
	if errors.Is(cause, nntp.ErrServiceUnavailable) {
		return store.ServerUnreachable, Warning{
			Kind:     WarnServerLoginFailed,
			Message:  fmt.Sprintf("%s refused the service. Check that the account is active.", srv.Name),
			ServerID: srv.ID,
		}
	}
	msg := fmt.Sprintf("%s rejected the login. Check the username and password.", srv.Name)
	if errors.Is(cause, nntp.ErrInsecureAuth) {
		msg = fmt.Sprintf("%s would get the password without encryption. Turn on TLS for this server.", srv.Name)
	} else if srv.QuotaBytes > 0 {
		// Some providers answer a used-up block with a failed login
		// (docs/block-accounts.md "Login hint"); there is no way to tell.
		msg += " If the block is used up, top it up and update the amount in Settings."
	}
	return store.ServerLoginFailed, Warning{Kind: WarnServerLoginFailed, Message: msg, ServerID: srv.ID}
}

// serverKey holds the server fields whose change restarts its runner.
type serverKey struct {
	Name, Host, Username, Password string
	Port, Connections, Priority    int
	TLS                            bool
}

func keyOf(s store.Server) serverKey {
	return serverKey{
		Name: s.Name, Host: s.Host, Username: s.Username, Password: s.Password,
		Port: s.Port, Connections: s.Connections, Priority: s.Priority, TLS: s.TLS,
	}
}
