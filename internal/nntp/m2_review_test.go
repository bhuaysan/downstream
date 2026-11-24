package nntp_test

import (
	"bufio"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"downstream/internal/nntp"
)

// Tests for the open M1 review items listed under M2 in ROADMAP.md.

// gateConn is one connection that reached the gated server. The test decides
// what the greeting is and when it is sent.
type gateConn struct {
	greet chan string
}

// gatedServer is a raw NNTP server whose greetings and BODY answers are
// released by the test, so the order of events in the pool is arranged by
// the test and not by sleeps or a server Delay (nntptest sends the greeting
// at once and cannot hold it back).
type gatedServer struct {
	*rawServer
	// arrivals receives every accepted connection, in accept order.
	arrivals chan *gateConn
	// bodies receives one value per BODY command that reached the server.
	bodies chan struct{}
	// releaseBodies is closed to answer all held BODY commands.
	releaseBodies chan struct{}
	done          chan struct{}
}

func startGated(t *testing.T) *gatedServer {
	t.Helper()
	g := &gatedServer{
		arrivals:      make(chan *gateConn, 16),
		bodies:        make(chan struct{}, 16),
		releaseBodies: make(chan struct{}),
		done:          make(chan struct{}),
	}
	g.rawServer = startRaw(t, g.handle)
	// Cleanups run last in, first out: this one runs before the server is
	// closed and unblocks every handler.
	var once sync.Once
	t.Cleanup(func() {
		once.Do(func() {
			close(g.releaseBodies)
			close(g.done)
		})
	})
	return g
}

func (g *gatedServer) handle(c net.Conn) {
	gc := &gateConn{greet: make(chan string, 1)}
	select {
	case g.arrivals <- gc:
	case <-g.done:
		return
	}
	var greeting string
	select {
	case greeting = <-gc.greet:
	case <-g.done:
		return
	}
	if _, err := io.WriteString(c, greeting+"\r\n"); err != nil || !strings.HasPrefix(greeting, "2") {
		return
	}
	r := bufio.NewReader(c)
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		verb, arg, _ := strings.Cut(strings.TrimRight(line, "\r\n"), " ")
		switch strings.ToUpper(verb) {
		case "BODY":
			g.bodies <- struct{}{}
			select {
			case <-g.releaseBodies:
			case <-g.done:
				return
			}
			if _, err := io.WriteString(c, "222 0 "+arg+"\r\nhello\r\n.\r\n"); err != nil {
				return
			}
		case "QUIT":
			_, _ = io.WriteString(c, "205 bye\r\n")
			return
		default:
			if _, err := io.WriteString(c, "500 what\r\n"); err != nil {
				return
			}
		}
	}
}

// nextArrival waits for the next connection to reach the server.
func (g *gatedServer) nextArrival(t *testing.T, what string) *gateConn {
	t.Helper()
	select {
	case gc := <-g.arrivals:
		return gc
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for %s to reach the server", what)
		return nil
	}
}

// nextBody waits for the next BODY command to reach the server.
func (g *gatedServer) nextBody(t *testing.T, what string) {
	t.Helper()
	select {
	case <-g.bodies:
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
}

// warnCount counts WARN records about the connection limit in a text log.
func warnCount(log *syncBuffer) int {
	n := 0
	for _, line := range strings.Split(log.String(), "\n") {
		if strings.Contains(line, "level=WARN") && strings.Contains(strings.ToLower(line), "too many connections") {
			n++
		}
	}
	return n
}

// ROADMAP.md M2: "a dial that was already in flight when a 400 arrived and
// then succeeds counts as a successful probe, so a second 'too many
// connections' warning can follow. Only clear the lowered-limit state for
// dials that started as probes." pool.go Pool doc: after a 400 the limit is
// lowered, one warning is logged, the first probe comes after 2 s.
//
// Arrangement, all driven by channels:
//  1. Connection A is open and its BODY is held, so every other call needs a
//     new connection (MaxConns 3, PipelineDepth 1).
//  2. Two more calls dial B and C. Both greetings are held back: both dials
//     are in flight and none of them is a probe.
//  3. C gets "400": the limit drops to the one open connection, one WARN.
//  4. B gets "200": a dial that started before the 400 succeeds.
//  5. The call whose dial was refused is still waiting for a connection. The
//     pool must not dial again before the 2 s probe delay has passed, so no
//     new connection reaches the server and no second WARN follows.
func TestPool_InFlightDialSucceedingAfter400IsNotAProbe(t *testing.T) {
	gs := startGated(t)
	cfg := rawConfig(gs.rawServer)
	cfg.MaxConns = 3
	cfg.PipelineDepth = 1
	cfg.ReadTimeout = 30 * time.Second

	var logBuf syncBuffer
	p := nntp.NewPool(cfg, slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { _ = p.Close() })

	ctx := testCtx(t)
	var calls sync.WaitGroup
	body := func(id string) {
		calls.Add(1)
		go func() {
			defer calls.Done()
			// The result does not matter: the test ends these calls by
			// releasing the held BODY commands or closing the pool.
			_, _ = p.Body(ctx, id, nil)
		}()
	}

	// 1. Connection A with a held BODY.
	body("a@x")
	a := gs.nextArrival(t, "connection A")
	a.greet <- "200 ready"
	gs.nextBody(t, "the BODY on connection A")

	// 2. Two dials in flight, greetings held back.
	body("b@x")
	body("c@x")
	first := gs.nextArrival(t, "the first in-flight dial")
	second := gs.nextArrival(t, "the second in-flight dial")

	// 3. One of them is refused. Wait until the pool has logged it, which
	// happens in the same critical section that lowers the limit.
	first.greet <- "400 too many connections"
	waitFor(t, 3*time.Second, "the first 'too many connections' warning", func() bool { return warnCount(&logBuf) >= 1 })

	// 4. The other one, which was already in flight, succeeds. Its caller
	// sends BODY, which proves the pool has recorded the connection.
	second.greet <- "200 ready"
	gs.nextBody(t, "the BODY on the connection that was dialed before the 400")

	// 5. The waiting call must not dial again. The window is far below the
	// 2 s probe delay; a pool that cleared the lowered-limit state dials at
	// once.
	select {
	case extra := <-gs.arrivals:
		t.Errorf("a new connection reached the server right after the in-flight dial succeeded; the limit was lowered by the 400 and the first probe is due only after 2 s")
		extra.greet <- "400 too many connections"
		waitFor(t, time.Second, "the second warning", func() bool { return warnCount(&logBuf) >= 2 })
	case <-time.After(700 * time.Millisecond):
	}

	if got := warnCount(&logBuf); got != 1 {
		t.Errorf("%d warnings about too many connections, want exactly 1 (a dial that started before the 400 is not a probe):\n%s", got, logBuf.String())
	}
}

// ROADMAP.md M2: "Give nntp.TestConnection a deadline (for example
// ReadTimeout): without one, a server that accepts and never greets hangs the
// request, because the dialer timeout only covers the TCP connect." pool.go
// Pool doc: a dial is limited by Config.ReadTimeout; config.go
// Config.ReadTimeout.
func TestTestConnection_SilentServerIsBounded(t *testing.T) {
	// guard protects the test itself when TestConnection hangs.
	const guard = 3 * time.Second

	run := func(t *testing.T, ctx context.Context, cfg nntp.Config) (time.Duration, error) {
		t.Helper()
		type result struct {
			err     error
			elapsed time.Duration
		}
		ch := make(chan result, 1)
		go func() {
			start := time.Now()
			err := nntp.TestConnection(ctx, cfg)
			ch <- result{err, time.Since(start)}
		}()
		select {
		case r := <-ch:
			return r.elapsed, r.err
		case <-time.After(guard):
			t.Fatalf("TestConnection still running after %v: a server that does not answer must not hang it (ctx has no deadline, ReadTimeout %v)", guard, cfg.ReadTimeout)
			return 0, nil
		}
	}

	tests := []struct {
		name string
		// handler is the fake server.
		handler func(c net.Conn)
		// cfg adjusts the client config.
		cfg func(c *nntp.Config)
	}{
		{
			name:    "accepts and never sends a greeting",
			handler: silentHandler,
			cfg:     func(c *nntp.Config) {},
		},
		{
			// The greeting arrives, DATE is never answered. A command is in
			// flight, so the per-command read timeout applies.
			name:    "greets and never answers DATE",
			handler: scripted("200 ready", nil, func(string) (string, bool) { return "", false }),
			cfg:     func(c *nntp.Config) {},
		},
		{
			name:    "greets and never answers AUTHINFO",
			handler: scripted("200 ready", nil, func(string) (string, bool) { return "", false }),
			cfg: func(c *nntp.Config) {
				c.Username, c.Password, c.AllowInsecureAuth = "user", "pass", true
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := startRaw(t, tt.handler)
			cfg := rawConfig(srv)
			cfg.ReadTimeout = 200 * time.Millisecond
			tt.cfg(&cfg)

			// t.Context has no deadline.
			if _, ok := t.Context().Deadline(); ok {
				t.Fatalf("test context unexpectedly has a deadline")
			}
			elapsed, err := run(t, t.Context(), cfg)
			if err == nil {
				t.Fatalf("TestConnection against a server that never answers returned nil")
			}
			// Generous bound: ReadTimeout is 200 ms.
			if elapsed > 2*time.Second {
				t.Errorf("TestConnection took %v with ReadTimeout 200ms, want about 200ms", elapsed)
			}
			if elapsed < 100*time.Millisecond {
				t.Errorf("TestConnection returned after %v, before ReadTimeout (200ms) could have passed; err = %v", elapsed, err)
			}
		})
	}

	// The caller's own deadline still wins when it is shorter.
	t.Run("context deadline shorter than ReadTimeout", func(t *testing.T) {
		srv := startRaw(t, silentHandler)
		cfg := rawConfig(srv)
		cfg.ReadTimeout = 30 * time.Second
		ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
		defer cancel()
		elapsed, err := run(t, ctx, cfg)
		if err == nil {
			t.Fatalf("TestConnection returned nil")
		}
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("err = %v, want it to match context.DeadlineExceeded", err)
		}
		if elapsed > 2*time.Second {
			t.Errorf("TestConnection took %v with a 200ms context deadline", elapsed)
		}
	})

	// config.go DefaultReadTimeout is 60 s: waiting for it would make the
	// suite slow, so this case only checks that a zero ReadTimeout does not
	// make TestConnection return at once, and that cancelling the context
	// still ends it. It passes against the current code.
	t.Run("zero ReadTimeout uses the default and does not return at once", func(t *testing.T) {
		srv := startRaw(t, silentHandler)
		cfg := rawConfig(srv)
		cfg.ReadTimeout = 0
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan error, 1)
		go func() { done <- nntp.TestConnection(ctx, cfg) }()
		select {
		case err := <-done:
			t.Fatalf("TestConnection returned %v within 400ms although the server never greets and the default ReadTimeout is %v", err, nntp.DefaultReadTimeout)
		case <-time.After(400 * time.Millisecond):
		}
		cancel()
		select {
		case err := <-done:
			if err == nil {
				t.Errorf("TestConnection returned nil after cancel")
			}
		case <-time.After(guard):
			t.Fatalf("TestConnection did not return after the context was cancelled")
		}
	})
}
