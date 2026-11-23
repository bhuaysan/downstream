package nntp_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"downstream/internal/nntp"
	"downstream/internal/nntp/nntptest"
)

// Tests for the second review round. The contract is the doc comments on
// Pool, Dial and Config.ReadTimeout.

// poolBodyGuarded runs p.Body with ctx and fails the test if it has not
// returned after guard. The guard protects the test itself when ctx has no
// deadline; Pool.Close in the test cleanup aborts a stuck call afterwards.
func poolBodyGuarded(t *testing.T, p *nntp.Pool, ctx context.Context, id string, guard time.Duration) (time.Duration, error) {
	t.Helper()
	type result struct {
		err error
		d   time.Duration
	}
	ch := make(chan result, 1)
	start := time.Now()
	go func() {
		_, err := p.Body(ctx, id, nil)
		ch <- result{err, time.Since(start)}
	}()
	timer := time.NewTimer(guard)
	defer timer.Stop()
	select {
	case r := <-ch:
		return r.d, r.err
	case <-timer.C:
		t.Fatalf("Pool.Body still blocked after %v: a dial must be bounded by Config.ReadTimeout", guard)
		return 0, nil
	}
}

// 1. A dial is bounded by ReadTimeout even when the caller's context has no
// deadline.
func TestSecondReview_PoolDialBoundedByReadTimeout(t *testing.T) {
	// pool.go Pool doc: "Each dial (TCP connect, TLS handshake, greeting and
	// AUTHINFO) is limited to Config.ReadTimeout on top of the caller's
	// context".
	cases := []struct {
		name    string
		handler func(c net.Conn)
		auth    bool
	}{
		{
			name:    "server accepts TCP and never sends a greeting",
			handler: silentHandler,
		},
		{
			name: "server greets and never answers AUTHINFO",
			handler: func(c net.Conn) {
				if _, err := io.WriteString(c, "200 ready\r\n"); err != nil {
					return
				}
				_, _ = io.Copy(io.Discard, c)
			},
			auth: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := startRaw(t, tc.handler)
			cfg := rawConfig(srv)
			cfg.ReadTimeout = 100 * time.Millisecond
			if tc.auth {
				cfg.Username = "user"
				cfg.Password = "pass"
				cfg.AllowInsecureAuth = true
			}
			p := newPool(t, cfg)

			d, err := poolBodyGuarded(t, p, context.Background(), "a@b", 5*time.Second)
			if err == nil {
				t.Fatal("Body = nil error against a server that never answers, want an error")
			}
			if d > time.Second {
				t.Errorf("Body took %v to fail, want about ReadTimeout (100ms), at most 1s", d)
			}
			if errors.Is(err, nntp.ErrPoolClosed) {
				t.Errorf("err = %v, want a dial error, not ErrPoolClosed", err)
			}

			// A dial error does not make the pool unusable: the next call
			// tries again and is bounded the same way.
			d, err = poolBodyGuarded(t, p, context.Background(), "a@b", 5*time.Second)
			if err == nil {
				t.Fatal("second Body = nil error, want an error")
			}
			if d > time.Second {
				t.Errorf("second Body took %v to fail, want at most 1s", d)
			}
		})
	}
}

// countingCtx counts how often the pool looks at the context. A caller that
// is parked until it is woken looks at it a constant number of times; a
// caller that polls looks at it on every wakeup.
type countingCtx struct {
	context.Context
	calls atomic.Int64
}

func (c *countingCtx) Err() error {
	c.calls.Add(1)
	return c.Context.Err()
}

func (c *countingCtx) Done() <-chan struct{} {
	c.calls.Add(1)
	return c.Context.Done()
}

// acquireStacks returns the stack traces of goroutines that are inside
// Pool.acquire.
func acquireStacks() []string {
	buf := make([]byte, 1<<20)
	buf = buf[:runtime.Stack(buf, true)]
	var out []string
	for _, g := range strings.Split(string(buf), "\n\n") {
		if strings.Contains(g, "(*Pool).acquire") {
			out = append(out, g)
		}
	}
	return out
}

// 2. A caller blocked on slots held by an abandoned request is woken by an
// event, not by polling.
func TestSecondReview_AbandonedSlotWaiterDoesNotPoll(t *testing.T) {
	// pool.go Pool doc: "A caller waiting for a free slot is woken when one
	// frees up, including a slot held by a request whose caller gave up; it
	// never polls."
	//
	// How polling is detected: the goroutine stack of a polling waiter looks
	// the same as that of a parked one (a timer is not a frame), so the
	// primary check counts how often the waiter looks at its context
	// (Err or Done) while it waits. Every pass through the acquire loop does
	// both, so a 10 ms poll gives about 20 calls in 100 ms, and a parked
	// waiter gives none. The second check, as the brief asks, scans the
	// stacks of goroutines in Pool.acquire for time.Sleep frames; it only
	// catches a sleep-based loop.
	const delay = 300 * time.Millisecond
	srv := nntptest.Start(t, nntptest.Config{Delay: delay})
	srv.AddArticle("a@x", crlfBody("a", 3))
	srv.AddArticle("b@x", crlfBody("b", 3))
	cfg := clientConfig(srv)
	cfg.MaxConns = 1
	cfg.PipelineDepth = 1
	p := newPool(t, cfg)

	// Request A takes the only slot, then its caller gives up. The server
	// answers only after delay, so the slot stays held until then.
	actx, acancel := context.WithCancel(testCtx(t))
	aDone := make(chan error, 1)
	go func() {
		_, err := p.Body(actx, "a@x", nil)
		aDone <- err
	}()
	waitCommands(t, srv, "BODY", 1)
	sent := time.Now()
	acancel()
	select {
	case err := <-aDone:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("abandoned Body err = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancelled Body did not return")
	}

	// B must wait for the slot of A.
	bctx := &countingCtx{Context: testCtx(t)}
	bDone := make(chan error, 1)
	go func() {
		_, err := p.Body(bctx, "b@x", nil)
		bDone <- err
	}()
	time.Sleep(30 * time.Millisecond)
	before := bctx.calls.Load()
	time.Sleep(100 * time.Millisecond)
	after := bctx.calls.Load()
	if time.Since(sent) >= delay-50*time.Millisecond {
		t.Skipf("machine too slow: the abandoned reply is due after %v, the observation ended at %v", delay, time.Since(sent))
	}
	if n := after - before; n > 2 {
		t.Errorf("a blocked waiter looked at its context %d times in 100ms, want at most 2: it must park until woken, not poll", n)
	}
	stacks := acquireStacks()
	if len(stacks) == 0 {
		t.Error("no goroutine in Pool.acquire, want the blocked waiter")
	}
	for _, s := range stacks {
		if strings.Contains(s, "time.Sleep") {
			t.Errorf("waiter sleeps instead of parking:\n%s", s)
		}
	}

	// The abandoned reply arrives at sent+delay; B's command must follow at
	// once.
	waitFor(t, 2*time.Second, "B's BODY at the server", func() bool { return srv.Stats().Commands["BODY"] >= 2 })
	if got := time.Since(sent); got > delay+100*time.Millisecond {
		t.Errorf("B reached the server %v after A, want within %v + 100ms of the abandoned reply", got, delay)
	}
	select {
	case err := <-bDone:
		if err != nil {
			t.Errorf("waiter Body: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("waiter never got its reply")
	}
}

// recordedLog is one captured slog record.
type recordedLog struct {
	level slog.Level
	text  string // message and attributes
}

// logRecorder is a goroutine-safe slog.Handler that keeps every record.
type logRecorder struct {
	mu    *sync.Mutex
	recs  *[]recordedLog
	attrs []slog.Attr
}

func newLogRecorder() *logRecorder {
	return &logRecorder{mu: new(sync.Mutex), recs: new([]recordedLog)}
}

func (h *logRecorder) Enabled(context.Context, slog.Level) bool { return true }

func (h *logRecorder) Handle(_ context.Context, r slog.Record) error {
	var b strings.Builder
	b.WriteString(r.Message)
	add := func(a slog.Attr) bool {
		fmt.Fprintf(&b, " %s=%v", a.Key, a.Value)
		return true
	}
	for _, a := range h.attrs {
		add(a)
	}
	r.Attrs(add)
	h.mu.Lock()
	defer h.mu.Unlock()
	*h.recs = append(*h.recs, recordedLog{level: r.Level, text: b.String()})
	return nil
}

func (h *logRecorder) WithAttrs(attrs []slog.Attr) slog.Handler {
	c := *h
	c.attrs = append(append([]slog.Attr(nil), h.attrs...), attrs...)
	return &c
}

func (h *logRecorder) WithGroup(string) slog.Handler { return h }

func (h *logRecorder) records() []recordedLog {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]recordedLog(nil), *h.recs...)
}

// 3. After the server refuses with 400, the pool probes rarely and logs once.
func TestSecondReview_ProbeAfter400IsSlowAndQuiet(t *testing.T) {
	// pool.go Pool doc: "ErrTooManyConnections lowers the live connection
	// limit ... and logs one warning. While the limit is lowered, the pool
	// tries one more connection than it has, up to MaxConns, at most every
	// 30 s; a refused probe is logged at debug level".
	srv := nntptest.Start(t, nntptest.Config{MaxConns: 1, Delay: 2 * time.Millisecond})
	srv.AddArticle("a@x", crlfBody("a", 3))
	cfg := clientConfig(srv)
	cfg.MaxConns = 3
	cfg.PipelineDepth = 2
	rec := newLogRecorder()
	p := nntp.NewPool(cfg, slog.New(rec))
	t.Cleanup(func() { _ = p.Close() })

	// One connection is open before the load starts, so every other dial is
	// refused.
	if _, err := p.Body(testCtx(t), "a@x", nil); err != nil {
		t.Fatalf("first Body: %v", err)
	}

	const workers = 6
	ctx, cancel := context.WithTimeout(testCtx(t), 1500*time.Millisecond)
	defer cancel()
	var wg sync.WaitGroup
	var failures atomic.Int64
	var firstErr atomic.Value
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ctx.Err() == nil {
				if _, err := p.Body(ctx, "a@x", nil); err != nil && ctx.Err() == nil {
					failures.Add(1)
					firstErr.CompareAndSwap(nil, err.Error())
				}
			}
		}()
	}
	wg.Wait()

	if n := failures.Load(); n > 0 {
		t.Errorf("%d calls failed under load, first: %v; a refused dial must not fail a call while a connection is open", n, firstErr.Load())
	}
	// 1 established connection, at most 2 refused dials that were already in
	// flight when the first 400 arrived (MaxConns 3), and at most 1 probe.
	if got := srv.Stats().Accepted; got > 4 {
		t.Errorf("Accepted = %d in 1.5s, want at most 4 (1 open + 2 in flight at the first refusal + 1 probe): probes are 30s apart", got)
	}
	var warns int
	for _, r := range rec.records() {
		if r.level >= slog.LevelWarn {
			warns++
			if !strings.Contains(strings.ToLower(r.text), "too many connections") {
				t.Errorf("unexpected warning: %s", r.text)
			}
		}
	}
	if warns != 1 {
		t.Errorf("%d warnings logged, want exactly 1 about too many connections (later refusals at debug level)", warns)
	}
}

// 4. A server that wants authentication when none is configured does not
// make the pool reconnect on every call.
func TestSecondReview_Status480WithoutCredentials(t *testing.T) {
	// pool.go Pool doc: "Without configured credentials a fresh connection
	// cannot help: the call returns ErrAuthRequired and the connection is
	// kept."
	srv := nntptest.Start(t, nntptest.Config{Username: "user", Password: "pass"})
	srv.AddArticle("a@x", crlfBody("a", 3))
	p := newPool(t, clientConfig(srv)) // no Username

	for i := range 10 {
		_, err := p.Body(testCtx(t), "a@x", nil)
		if !errors.Is(err, nntp.ErrAuthRequired) {
			t.Fatalf("call %d: err = %v, want ErrAuthRequired", i, err)
		}
	}
	if got := srv.Stats().Accepted; got != 1 {
		t.Errorf("Accepted = %d after 10 calls, want 1: a fresh connection cannot help without credentials", got)
	}
}

// 5. Message-ids longer than 248 octets (bare) are rejected before anything is
// sent.
func TestSecondReview_MessageIDLength(t *testing.T) {
	// conn.go Dial doc: message-ids longer than 248 octets without brackets
	// (250 with them, RFC 3977 §3.6 and the msg-id grammar in §9.8) are
	// rejected by Body and Stat before anything is sent.
	const maxID = 248
	longID := strings.Repeat("a", maxID-len("@x")) + "@x"    // 248 bytes, sent
	tooLong := strings.Repeat("a", maxID-len("@x")+1) + "@x" // 249 bytes, rejected
	if len(longID) != maxID || len(tooLong) != maxID+1 {
		t.Fatalf("test ids have %d and %d bytes", len(longID), len(tooLong))
	}

	t.Run("Conn", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{})
		srv.AddArticle("ok@x", crlfBody("ok", 2))
		c := dial(t, clientConfig(srv))

		// Exactly 248 bytes is sent and answered 430.
		if _, err := c.Body(testCtx(t), longID, nil); !errors.Is(err, nntp.ErrNoSuchArticle) {
			t.Errorf("Body(248 bytes) err = %v, want ErrNoSuchArticle (sent to the server)", err)
		}
		if err := c.Stat(testCtx(t), longID); !errors.Is(err, nntp.ErrNoSuchArticle) {
			t.Errorf("Stat(248 bytes) err = %v, want ErrNoSuchArticle (sent to the server)", err)
		}
		bodies, stats := srv.Stats().Commands["BODY"], srv.Stats().Commands["STAT"]

		_, err := c.Body(testCtx(t), tooLong, nil)
		if err == nil || errors.Is(err, nntp.ErrNoSuchArticle) || errors.Is(err, nntp.ErrConnectionLost) {
			t.Errorf("Body(249 bytes) err = %v, want a local validation error", err)
		}
		err = c.Stat(testCtx(t), tooLong)
		if err == nil || errors.Is(err, nntp.ErrNoSuchArticle) || errors.Is(err, nntp.ErrConnectionLost) {
			t.Errorf("Stat(249 bytes) err = %v, want a local validation error", err)
		}

		// The connection still works. The reply orders the server's
		// counters: anything sent before it has been counted.
		if _, err := c.Body(testCtx(t), "ok@x", nil); err != nil {
			t.Errorf("Body after rejected ids: %v", err)
		}
		got := srv.Stats().Commands
		if got["BODY"] != bodies+1 {
			t.Errorf("server saw %d BODY commands, want %d: the 249-byte id must not be sent", got["BODY"], bodies+1)
		}
		if got["STAT"] != stats {
			t.Errorf("server saw %d STAT commands, want %d: the 249-byte id must not be sent", got["STAT"], stats)
		}
		if n := srv.Stats().Accepted; n != 1 {
			t.Errorf("Accepted = %d, want 1", n)
		}
	})

	t.Run("Pool", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{})
		srv.AddArticle("ok@x", crlfBody("ok", 2))
		p := newPool(t, clientConfig(srv))
		if _, err := p.Body(testCtx(t), "ok@x", nil); err != nil {
			t.Fatalf("first Body: %v", err)
		}

		if _, err := p.Body(testCtx(t), longID, nil); !errors.Is(err, nntp.ErrNoSuchArticle) {
			t.Errorf("Body(248 bytes) err = %v, want ErrNoSuchArticle (sent to the server)", err)
		}
		bodies := srv.Stats().Commands["BODY"]

		for name, call := range map[string]func() error{
			"Body": func() error { _, err := p.Body(testCtx(t), tooLong, nil); return err },
			"Stat": func() error { return p.Stat(testCtx(t), tooLong) },
		} {
			err := call()
			if err == nil || errors.Is(err, nntp.ErrNoSuchArticle) || errors.Is(err, nntp.ErrConnectionLost) {
				t.Errorf("Pool.%s(249 bytes) err = %v, want a local validation error", name, err)
			}
		}
		if _, err := p.Body(testCtx(t), "ok@x", nil); err != nil {
			t.Errorf("Body after rejected ids: %v", err)
		}
		got := srv.Stats()
		if got.Commands["BODY"] != bodies+1 {
			t.Errorf("server saw %d BODY commands, want %d: the 249-byte id must not be sent", got.Commands["BODY"], bodies+1)
		}
		if got.Commands["STAT"] != 0 {
			t.Errorf("server saw %d STAT commands, want 0", got.Commands["STAT"])
		}
		// A validation error is not a lost connection: no retry, no new
		// connection.
		if got.Accepted != 1 {
			t.Errorf("Accepted = %d, want 1: a rejected id must not cause reconnects", got.Accepted)
		}
	})
}

// 6. Credentials that could split the AUTHINFO line are refused locally.
func TestSecondReview_CredentialsWithControlCharacters(t *testing.T) {
	// conn.go Dial doc: "A username or password containing CR, LF or NUL
	// returns an error matching ErrAuthFailed before anything is sent, so it
	// cannot split the AUTHINFO line." "The password never appears in an
	// error."
	const (
		user = "uniqueUser"
		pass = "s3cretPW"
	)
	cases := []struct {
		name       string
		user, pass string
	}{
		{"CR in username", user + "\rX", pass},
		{"LF in username", user + "\nAUTHINFO PASS x", pass},
		{"NUL in username", user + "\x00X", pass},
		{"CR in password", user, pass + "\rX"},
		{"LF in password", user, pass + "\nQUIT"},
		{"NUL in password", user, pass + "\x00X"},
	}
	for _, tc := range cases {
		run := func(t *testing.T, call func(ctx context.Context, cfg nntp.Config) error) {
			lines := &lineLog{}
			srv := startRaw(t, scripted("200 ready", lines, func(line string) (string, bool) {
				switch {
				case strings.HasPrefix(line, "AUTHINFO USER"):
					return "381 password required\r\n", false
				case strings.HasPrefix(line, "AUTHINFO PASS"):
					return "281 ok\r\n", false
				case line == "DATE":
					return "111 20240131235959\r\n", false
				}
				return "500 what\r\n", false
			}))
			cfg := rawConfig(srv)
			cfg.Username = tc.user
			cfg.Password = tc.pass
			cfg.AllowInsecureAuth = true

			err := call(testCtx(t), cfg)
			if !errors.Is(err, nntp.ErrAuthFailed) {
				t.Errorf("err = %v, want ErrAuthFailed", errString(err))
			}
			if err != nil {
				msg := err.Error()
				if strings.Contains(msg, pass) {
					t.Errorf("error text contains the password: %q", msg)
				}
				if strings.Contains(msg, user) {
					t.Errorf("error text contains the username: %q", msg)
				}
			}
			// Give a late write a moment to reach the server before
			// asserting that nothing arrived.
			time.Sleep(50 * time.Millisecond)
			if got := lines.all(); len(got) != 0 {
				t.Errorf("server received %q, want nothing: the credentials must be refused before anything is sent", got)
			}
		}
		t.Run("Dial/"+tc.name, func(t *testing.T) {
			run(t, func(ctx context.Context, cfg nntp.Config) error {
				c, err := nntp.Dial(ctx, cfg)
				if c != nil {
					_ = c.Close()
				}
				return err
			})
		})
		t.Run("TestConnection/"+tc.name, func(t *testing.T) {
			run(t, nntp.TestConnection)
		})
	}
}
