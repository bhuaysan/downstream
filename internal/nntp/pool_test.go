package nntp_test

import (
	"bufio"
	"context"
	"errors"
	"log/slog"
	"net"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"downstream/internal/nntp"
	"downstream/internal/nntp/nntptest"
)

// bodyEventually calls p.Body until it succeeds. Only ErrTooManyConnections
// is retried: the spec says the pool backs off and reconnects later, but it
// does not say whether a call waits for that or returns the error, so both
// are accepted. Any other error fails the test.
func bodyEventually(t testing.TB, p *nntp.Pool, id string, d time.Duration) []byte {
	t.Helper()
	deadline := time.Now().Add(d)
	for {
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		got, err := p.Body(ctx, id, nil)
		cancel()
		if err == nil {
			return got
		}
		if !errors.Is(err, nntp.ErrTooManyConnections) && !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Body(%s): %v", id, err)
		}
		if time.Now().After(deadline) {
			t.Fatalf("Body(%s) still failing after %v: %v", id, d, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// greetingCode dials address and returns the status code of the greeting,
// or "" when the connection fails. The connection is closed unless the
// greeting is 200, in which case it is returned for the caller to close.
func greetingCode(address string) (string, net.Conn) {
	c, err := net.DialTimeout("tcp", address, time.Second)
	if err != nil {
		return "", nil
	}
	_ = c.SetReadDeadline(time.Now().Add(time.Second))
	line, err := bufio.NewReader(c).ReadString('\n')
	if err != nil || len(line) < 3 {
		_ = c.Close()
		return "", nil
	}
	if line[:3] != "200" {
		_ = c.Close()
		return line[:3], nil
	}
	return "200", c
}

func serverAddr(srv *nntptest.Server) string {
	return net.JoinHostPort(srv.Host(), itoa(srv.Port()))
}

// ---------------------------------------------------------------------------
// Basics
// ---------------------------------------------------------------------------

func TestPool_BodyAndStat(t *testing.T) {
	srv := nntptest.Start(t, nntptest.Config{})
	body := crlfBody("pool", 20)
	srv.AddArticle("a@x", body)
	p := newPool(t, clientConfig(srv))
	ctx := testCtx(t)

	got, err := p.Body(ctx, "a@x", nil)
	if err != nil {
		t.Fatalf("Body: %v", err)
	}
	if string(got) != string(body) {
		t.Errorf("Body = %.40q, want %.40q", got, body)
	}
	if err := p.Stat(ctx, "a@x"); err != nil {
		t.Errorf("Stat existing: %v", err)
	}
	if err := p.Stat(ctx, "gone@x"); !errors.Is(err, nntp.ErrNoSuchArticle) {
		t.Errorf("Stat missing error = %v, want ErrNoSuchArticle", err)
	}

	// Like Conn.Body, the result is appended to buf[:0].
	buf := make([]byte, 3, 1<<16)
	got, err = p.Body(ctx, "a@x", buf)
	if err != nil || string(got) != string(body) {
		t.Fatalf("Body with buf = %.40q, %v", got, err)
	}
	if &got[0] != &buf[:1][0] {
		t.Error("Body did not reuse the caller's buffer")
	}
}

func TestPool_DialsLazily(t *testing.T) {
	srv := nntptest.Start(t, nntptest.Config{})
	srv.AddArticle("a@x", []byte("a\r\n"))
	p := newPool(t, clientConfig(srv))

	// pool.go: "NewPool ... does not dial; the first call does."
	time.Sleep(100 * time.Millisecond)
	if got := srv.Stats().Accepted; got != 0 {
		t.Fatalf("Accepted = %d after NewPool without a call, want 0", got)
	}
	if _, err := p.Body(testCtx(t), "a@x", nil); err != nil {
		t.Fatalf("Body: %v", err)
	}
	if got := srv.Stats().Accepted; got != 1 {
		t.Errorf("Accepted = %d after one call, want 1", got)
	}
}

func TestPool_ReusesConnection(t *testing.T) {
	srv := nntptest.Start(t, nntptest.Config{})
	srv.AddArticle("a@x", []byte("a\r\n"))
	p := newPool(t, clientConfig(srv))
	for i := range 10 {
		if _, err := p.Body(testCtx(t), "a@x", nil); err != nil {
			t.Fatalf("Body %d: %v", i, err)
		}
	}
	if got := srv.Stats().Accepted; got != 1 {
		t.Errorf("Accepted = %d after 10 sequential calls, want 1 (connection reuse)", got)
	}
}

func TestPool_TLSWithAuth(t *testing.T) {
	srv := nntptest.Start(t, nntptest.Config{TLS: true, Username: "alice", Password: "hunter2"})
	srv.AddArticle("a@x", []byte("secret\r\n"))
	cfg := clientConfig(srv)
	cfg.Username, cfg.Password = "alice", "hunter2"
	p := newPool(t, cfg)
	got, err := p.Body(testCtx(t), "a@x", nil)
	if err != nil || string(got) != "secret\r\n" {
		t.Errorf("Body = %q, %v", got, err)
	}
}

// ---------------------------------------------------------------------------
// Connection limit and pipelining
// ---------------------------------------------------------------------------

func TestPool_ConnectionLimit(t *testing.T) {
	tests := []struct {
		name      string
		maxConns  int
		depth     int
		wantConns int // effective MaxConns
		wantDepth int // effective PipelineDepth
	}{
		{name: "3 connections depth 2", maxConns: 3, depth: 2, wantConns: 3, wantDepth: 2},
		{name: "1 connection depth 4", maxConns: 1, depth: 4, wantConns: 1, wantDepth: 4},
		// config.go: zero values fall back to the Default* constants.
		{name: "defaults", maxConns: 0, depth: 0, wantConns: nntp.DefaultMaxConns, wantDepth: nntp.DefaultPipelineDepth},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := nntptest.Start(t, nntptest.Config{Delay: 10 * time.Millisecond})
			const articles = 5
			for i := range articles {
				srv.AddArticle("art"+itoa(i)+"@x", crlfBody("lim"+itoa(i), 3+i))
			}
			cfg := clientConfig(srv)
			cfg.MaxConns, cfg.PipelineDepth = tt.maxConns, tt.depth
			p := newPool(t, cfg)

			// Far more callers than slots, so the pool is saturated.
			calls := 4*tt.wantConns*tt.wantDepth + 10
			var wg sync.WaitGroup
			for i := range calls {
				wg.Go(func() {
					id := "art" + itoa(i%articles) + "@x"
					got, err := p.Body(testCtx(t), id, nil)
					if err != nil {
						t.Errorf("call %d: %v", i, err)
						return
					}
					if want := crlfBody("lim"+itoa(i%articles), 3+i%articles); string(got) != string(want) {
						t.Errorf("call %d got the wrong article: %.40q", i, got)
					}
				})
			}
			wg.Wait()

			st := srv.Stats()
			if st.MaxConcurrent > tt.wantConns {
				t.Errorf("MaxConcurrent = %d, want <= MaxConns %d", st.MaxConcurrent, tt.wantConns)
			}
			if tt.wantConns > 1 && st.MaxConcurrent < 2 {
				t.Errorf("MaxConcurrent = %d, want the pool to open several connections under load", st.MaxConcurrent)
			}
			if st.MaxPipelined > tt.wantDepth {
				t.Errorf("MaxPipelined = %d, want <= PipelineDepth %d", st.MaxPipelined, tt.wantDepth)
			}
			if st.Commands["BODY"] != calls {
				t.Errorf("BODY commands = %d, want %d", st.Commands["BODY"], calls)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Re-queue of commands on a lost connection (nntp.md "Pipelining")
// ---------------------------------------------------------------------------

func TestPool_RetriesDroppedConnection(t *testing.T) {
	t.Run("response cut part-way", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{})
		body := crlfBody("cut", 3000)
		srv.AddArticle("a@x", body)
		srv.DropNext(1)
		p := newPool(t, clientConfig(srv))

		got, err := p.Body(testCtx(t), "a@x", nil)
		if err != nil {
			t.Fatalf("Body: %v (a dropped connection must be retried transparently)", err)
		}
		if string(got) != string(body) {
			t.Error("Body returned a damaged article after a retry")
		}
		if got := srv.Stats().Commands["BODY"]; got != 2 {
			t.Errorf("BODY commands = %d, want 2 (the original and one retry)", got)
		}
	})

	t.Run("several calls in flight when the server closes every connection", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{Delay: 150 * time.Millisecond})
		const calls = 4
		for i := range calls {
			srv.AddArticle("art"+itoa(i)+"@x", crlfBody("rq"+itoa(i), 5))
		}
		cfg := clientConfig(srv)
		cfg.MaxConns = 2
		p := newPool(t, cfg)

		var wg sync.WaitGroup
		for i := range calls {
			wg.Go(func() {
				got, err := p.Body(testCtx(t), "art"+itoa(i)+"@x", nil)
				if err != nil {
					t.Errorf("call %d: %v", i, err)
					return
				}
				if string(got) != string(crlfBody("rq"+itoa(i), 5)) {
					t.Errorf("call %d got the wrong article: %.40q", i, got)
				}
			})
		}
		waitCommands(t, srv, "BODY", calls)
		srv.CloseConnections()
		wg.Wait()
	})

	t.Run("idle connection closed by the server between calls", func(t *testing.T) {
		// nntp.md "Real-world quirks": servers close idle connections
		// without notice. Detect it on the next use, reconnect and retry.
		srv := nntptest.Start(t, nntptest.Config{})
		srv.AddArticle("a@x", []byte("a\r\n"))
		p := newPool(t, clientConfig(srv))
		if _, err := p.Body(testCtx(t), "a@x", nil); err != nil {
			t.Fatalf("first Body: %v", err)
		}
		srv.CloseConnections()
		got, err := p.Body(testCtx(t), "a@x", nil)
		if err != nil || string(got) != "a\r\n" {
			t.Fatalf("Body after the server dropped the idle connection = %q, %v", got, err)
		}
		if got := srv.Stats().Accepted; got != 2 {
			t.Errorf("Accepted = %d, want 2 (one reconnect)", got)
		}
	})

	t.Run("retries are bounded", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{})
		srv.AddArticle("a@x", crlfBody("always", 3000))
		srv.DropNext(1000)
		p := newPool(t, clientConfig(srv))

		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		_, err := p.Body(ctx, "a@x", nil)
		if !errors.Is(err, nntp.ErrConnectionLost) {
			t.Errorf("Body error = %v, want ErrConnectionLost after the retries ran out", err)
		}
		if got := srv.Stats().Accepted; got > 50 {
			t.Errorf("Accepted = %d, want a small bounded number of attempts", got)
		}
	})
}

// ---------------------------------------------------------------------------
// Errors that pass through or poison the pool
// ---------------------------------------------------------------------------

func TestPool_NoSuchArticlePassesThrough(t *testing.T) {
	srv := nntptest.Start(t, nntptest.Config{})
	srv.AddArticle("have@x", []byte("data\r\n"))
	p := newPool(t, clientConfig(srv))
	ctx := testCtx(t)

	_, err := p.Body(ctx, "gone@x", nil)
	if !errors.Is(err, nntp.ErrNoSuchArticle) {
		t.Fatalf("Body error = %v, want ErrNoSuchArticle", err)
	}
	var re *nntp.ResponseError
	if !errors.As(err, &re) || re.Code != 430 {
		t.Errorf("Body error = %v, want a *ResponseError with code 430", err)
	}
	// nntp.md: 430 means "try the next server"; retrying it here would only
	// waste a round trip.
	if got := srv.Stats().Commands["BODY"]; got != 1 {
		t.Errorf("BODY commands = %d, want 1 (430 is not retried)", got)
	}
	if err := p.Stat(ctx, "gone@x"); !errors.Is(err, nntp.ErrNoSuchArticle) {
		t.Errorf("Stat error = %v, want ErrNoSuchArticle", err)
	}
	if got := srv.Stats().Commands["STAT"]; got != 1 {
		t.Errorf("STAT commands = %d, want 1", got)
	}

	// A 430 does not poison the pool.
	got, err := p.Body(ctx, "have@x", nil)
	if err != nil || string(got) != "data\r\n" {
		t.Errorf("Body after a 430 = %q, %v", got, err)
	}
}

func TestPool_FailedState(t *testing.T) {
	tests := []struct {
		name    string
		srvCfg  nntptest.Config
		cliUser string
		cliPass string
		wantErr error
	}{
		// pool.go: "ErrAuthFailed and ErrServiceUnavailable put the pool
		// into a failed state: every later call returns that error".
		{
			name:    "authentication failed",
			srvCfg:  nntptest.Config{Username: "alice", Password: "hunter2"},
			cliUser: "alice", cliPass: "wrong",
			wantErr: nntp.ErrAuthFailed,
		},
		{
			name:    "greeting 502",
			srvCfg:  nntptest.Config{Greeting: 502},
			wantErr: nntp.ErrServiceUnavailable,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := nntptest.Start(t, tt.srvCfg)
			srv.AddArticle("a@x", []byte("a\r\n"))
			cfg := clientConfig(srv)
			cfg.Username, cfg.Password, cfg.AllowInsecureAuth = tt.cliUser, tt.cliPass, true
			p := newPool(t, cfg)

			// Several callers at once: each of them gets the error, none hangs.
			var wg sync.WaitGroup
			for i := range 5 {
				wg.Go(func() {
					if _, err := p.Body(testCtx(t), "a@x", nil); !errors.Is(err, tt.wantErr) {
						t.Errorf("initial call %d error = %v, want %v", i, err, tt.wantErr)
					}
				})
			}
			wg.Wait()

			// Let connection attempts that were already under way finish, then
			// later calls must fail fast without dialing again.
			time.Sleep(100 * time.Millisecond)
			accepted := srv.Stats().Accepted
			for i := range 3 {
				start := time.Now()
				_, err := p.Body(testCtx(t), "a@x", nil)
				if !errors.Is(err, tt.wantErr) {
					t.Errorf("later Body %d error = %v, want %v", i, err, tt.wantErr)
				}
				if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
					t.Errorf("later Body %d took %v, want it to fail fast", i, elapsed)
				}
				if err := p.Stat(testCtx(t), "a@x"); !errors.Is(err, tt.wantErr) {
					t.Errorf("later Stat %d error = %v, want %v", i, err, tt.wantErr)
				}
			}
			time.Sleep(50 * time.Millisecond)
			if got := srv.Stats().Accepted; got != accepted {
				t.Errorf("Accepted went from %d to %d: a failed pool must not dial again", accepted, got)
			}
		})
	}
}

func TestPool_InsecureAuth(t *testing.T) {
	srv := nntptest.Start(t, nntptest.Config{Username: "alice", Password: "hunter2"})
	cfg := clientConfig(srv)
	cfg.Username, cfg.Password = "alice", "hunter2" // plain text, no AllowInsecureAuth
	p := newPool(t, cfg)
	_, err := p.Body(testCtx(t), "a@x", nil)
	if !errors.Is(err, nntp.ErrInsecureAuth) {
		t.Errorf("Body error = %v, want ErrInsecureAuth", err)
	}
	time.Sleep(100 * time.Millisecond)
	if got := srv.Stats().Commands["AUTHINFO"]; got != 0 {
		t.Errorf("server received %d AUTHINFO commands, want 0", got)
	}
}

func TestPool_TooManyConnections(t *testing.T) {
	t.Run("limit is lowered and calls still succeed", func(t *testing.T) {
		// The account allows one connection but the pool is configured for
		// five. pool.go: "ErrTooManyConnections lowers the live connection
		// limit to the number of connections currently open (at least one)".
		srv := nntptest.Start(t, nntptest.Config{MaxConns: 1, Delay: 5 * time.Millisecond})
		srv.AddArticle("a@x", []byte("a\r\n"))
		cfg := clientConfig(srv)
		cfg.MaxConns = 5
		p := newPool(t, cfg)

		var wg sync.WaitGroup
		for i := range 20 {
			wg.Go(func() {
				got, err := p.Body(testCtx(t), "a@x", nil)
				if err != nil || string(got) != "a\r\n" {
					t.Errorf("call %d = %q, %v", i, got, err)
				}
			})
		}
		wg.Wait()
		if got := srv.Stats().MaxConcurrent; got != 1 {
			t.Errorf("MaxConcurrent = %d, want 1", got)
		}
	})

	t.Run("recovers once the server has a free slot", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{MaxConns: 1})
		srv.AddArticle("a@x", []byte("a\r\n"))

		// Another client (for example a second instance) holds the only slot.
		holder, hc := greetingCode(serverAddr(srv))
		if hc == nil {
			t.Fatalf("holder greeting = %q, want 200", holder)
		}
		time.AfterFunc(300*time.Millisecond, func() { _ = hc.Close() })

		p := newPool(t, clientConfig(srv))
		got := bodyEventually(t, p, "a@x", 8*time.Second)
		if string(got) != "a\r\n" {
			t.Errorf("Body = %q, want %q", got, "a\r\n")
		}
		// 400 is temporary: unlike 502 it is not a failed state.
		if got := bodyEventually(t, p, "a@x", 2*time.Second); string(got) != "a\r\n" {
			t.Errorf("second Body = %q", got)
		}
	})
}

// ---------------------------------------------------------------------------
// Idle timeout
// ---------------------------------------------------------------------------

func TestPool_IdleTimeout(t *testing.T) {
	t.Run("idle connection is closed", func(t *testing.T) {
		// The server allows one connection. A raw client can only get in
		// once the pool has closed its idle connection.
		srv := nntptest.Start(t, nntptest.Config{MaxConns: 1})
		srv.AddArticle("a@x", []byte("a\r\n"))
		cfg := clientConfig(srv)
		cfg.IdleTimeout = 50 * time.Millisecond
		p := newPool(t, cfg)
		if _, err := p.Body(testCtx(t), "a@x", nil); err != nil {
			t.Fatalf("Body: %v", err)
		}

		var raw net.Conn
		waitFor(t, 3*time.Second, "the idle connection to be closed", func() bool {
			code, c := greetingCode(serverAddr(srv))
			if code == "200" {
				raw = c
				return true
			}
			return false
		})
		_ = raw.Close()

		// The pool dials again when it is needed.
		if got := bodyEventually(t, p, "a@x", 8*time.Second); string(got) != "a\r\n" {
			t.Errorf("Body after idle close = %q", got)
		}
	})

	t.Run("connection in regular use is kept", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{})
		srv.AddArticle("a@x", []byte("a\r\n"))
		cfg := clientConfig(srv)
		cfg.IdleTimeout = 300 * time.Millisecond
		p := newPool(t, cfg)
		for range 14 {
			if _, err := p.Body(testCtx(t), "a@x", nil); err != nil {
				t.Fatalf("Body: %v", err)
			}
			time.Sleep(50 * time.Millisecond)
		}
		if got := srv.Stats().Accepted; got != 1 {
			t.Errorf("Accepted = %d, want 1: a connection used every 50ms must not time out at 300ms", got)
		}
	})
}

// ---------------------------------------------------------------------------
// Reconnect with backoff
// ---------------------------------------------------------------------------

func TestPool_RecoversWhenServerComesBack(t *testing.T) {
	first := startRaw(t, miniNNTP)
	address := first.Addr()
	p := newPool(t, rawConfig(first))

	got, err := p.Body(testCtx(t), "a@x", nil)
	if err != nil || string(got) != "hello <a@x>\r\n" {
		t.Fatalf("Body while the server is up = %q, %v", got, err)
	}

	// The server goes away: connections are reset, the port refuses.
	first.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	_, err = p.Body(ctx, "a@x", nil)
	cancel()
	if err == nil {
		t.Fatal("Body succeeded while the server is down")
	}
	if errors.Is(err, nntp.ErrPoolClosed) || errors.Is(err, nntp.ErrAuthFailed) || errors.Is(err, nntp.ErrServiceUnavailable) {
		t.Fatalf("Body error = %v: an unreachable server must not put the pool into a terminal state", err)
	}

	// The server comes back on the same port. The pool must reconnect on its
	// own (with backoff) without being recreated.
	startRawOn(t, address, miniNNTP)
	deadline := time.Now().Add(8 * time.Second)
	for {
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		got, err = p.Body(ctx, "a@x", nil)
		cancel()
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("pool did not recover after the server came back: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if string(got) != "hello <a@x>\r\n" {
		t.Errorf("Body after recovery = %q", got)
	}
}

func TestPool_UnreachableServerReturnsError(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()

	p := newPool(t, nntp.Config{Host: "127.0.0.1", Port: port, MaxConns: 2})
	for i := range 3 {
		ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
		_, err := p.Body(ctx, "a@x", nil)
		cancel()
		if err == nil {
			t.Fatalf("call %d: Body succeeded against a closed port", i)
		}
	}
}

// ---------------------------------------------------------------------------
// Context cancellation
// ---------------------------------------------------------------------------

func TestPool_Body_ContextCancel(t *testing.T) {
	t.Run("while the response is pending", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{Delay: 300 * time.Millisecond})
		srv.AddArticle("a@x", []byte("a\r\n"))
		p := newPool(t, clientConfig(srv))

		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()
		start := time.Now()
		_, err := p.Body(ctx, "a@x", nil)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("Body error = %v, want context.DeadlineExceeded", err)
		}
		if elapsed := time.Since(start); elapsed > 300*time.Millisecond {
			t.Errorf("Body returned after %v, want about 100ms", elapsed)
		}
		// The pool is still usable and in sync.
		got, err := p.Body(testCtx(t), "a@x", nil)
		if err != nil || string(got) != "a\r\n" {
			t.Errorf("Body afterwards = %q, %v", got, err)
		}
	})

	t.Run("while waiting for a free slot", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{Delay: 400 * time.Millisecond})
		srv.AddArticle("a@x", []byte("a\r\n"))
		cfg := clientConfig(srv)
		cfg.MaxConns, cfg.PipelineDepth = 1, 1
		p := newPool(t, cfg)

		first := make(chan error, 1)
		go func() {
			_, err := p.Body(testCtx(t), "a@x", nil)
			first <- err
		}()
		waitCommands(t, srv, "BODY", 1)

		// The only slot is taken; this call has to wait and must give up on
		// its own deadline.
		ctx, cancel := context.WithTimeout(t.Context(), 80*time.Millisecond)
		defer cancel()
		start := time.Now()
		_, err := p.Body(ctx, "a@x", nil)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("waiting Body error = %v, want context.DeadlineExceeded", err)
		}
		if elapsed := time.Since(start); elapsed > 300*time.Millisecond {
			t.Errorf("waiting Body returned after %v, want about 80ms", elapsed)
		}
		if err := <-first; err != nil {
			t.Errorf("first Body: %v", err)
		}
	})

	t.Run("context already cancelled", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{})
		srv.AddArticle("a@x", []byte("a\r\n"))
		p := newPool(t, clientConfig(srv))
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := p.Body(ctx, "a@x", nil); !errors.Is(err, context.Canceled) {
			t.Errorf("Body error = %v, want context.Canceled", err)
		}
		if err := p.Stat(ctx, "a@x"); !errors.Is(err, context.Canceled) {
			t.Errorf("Stat error = %v, want context.Canceled", err)
		}
	})
}

// ---------------------------------------------------------------------------
// Close
// ---------------------------------------------------------------------------

func TestPool_Close(t *testing.T) {
	t.Run("later calls return ErrPoolClosed without dialing", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{})
		srv.AddArticle("a@x", []byte("a\r\n"))
		p := nntp.NewPool(clientConfig(srv), discardLogger)
		if _, err := p.Body(testCtx(t), "a@x", nil); err != nil {
			t.Fatalf("Body: %v", err)
		}
		if err := p.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
		accepted := srv.Stats().Accepted
		if _, err := p.Body(testCtx(t), "a@x", nil); !errors.Is(err, nntp.ErrPoolClosed) {
			t.Errorf("Body after Close error = %v, want ErrPoolClosed", err)
		}
		if err := p.Stat(testCtx(t), "a@x"); !errors.Is(err, nntp.ErrPoolClosed) {
			t.Errorf("Stat after Close error = %v, want ErrPoolClosed", err)
		}
		time.Sleep(50 * time.Millisecond)
		if got := srv.Stats().Accepted; got != accepted {
			t.Errorf("Accepted went from %d to %d after Close", accepted, got)
		}
	})

	t.Run("pool that never dialed", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{})
		p := nntp.NewPool(clientConfig(srv), discardLogger)
		if err := p.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
		if _, err := p.Body(testCtx(t), "a@x", nil); !errors.Is(err, nntp.ErrPoolClosed) {
			t.Errorf("Body after Close error = %v, want ErrPoolClosed", err)
		}
	})

	t.Run("closes every connection", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{MaxConns: 1})
		srv.AddArticle("a@x", []byte("a\r\n"))
		p := nntp.NewPool(clientConfig(srv), discardLogger)
		if _, err := p.Body(testCtx(t), "a@x", nil); err != nil {
			t.Fatalf("Body: %v", err)
		}
		if err := p.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
		var raw net.Conn
		waitFor(t, 3*time.Second, "the pool's connection to close", func() bool {
			code, c := greetingCode(serverAddr(srv))
			if code == "200" {
				raw = c
				return true
			}
			return false
		})
		_ = raw.Close()
	})

	t.Run("call in flight", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{Delay: 500 * time.Millisecond})
		srv.AddArticle("a@x", []byte("a\r\n"))
		p := nntp.NewPool(clientConfig(srv), discardLogger)
		res := make(chan error, 1)
		go func() {
			_, err := p.Body(testCtx(t), "a@x", nil)
			res <- err
		}()
		waitCommands(t, srv, "BODY", 1)
		start := time.Now()
		_ = p.Close()
		if elapsed := time.Since(start); elapsed > 3*time.Second {
			t.Errorf("Close took %v", elapsed)
		}
		select {
		case err := <-res:
			// The caller either saw the connection die or the pool close.
			if !errors.Is(err, nntp.ErrPoolClosed) && !errors.Is(err, nntp.ErrConnectionLost) {
				t.Errorf("in-flight Body error = %v, want ErrPoolClosed or ErrConnectionLost", err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("in-flight Body did not return after Close")
		}
	})
}

func TestPool_NoGoroutineLeak(t *testing.T) {
	t.Run("after concurrent use", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{Delay: 5 * time.Millisecond})
		srv.AddArticle("a@x", []byte("a\r\n"))
		baseline := runtime.NumGoroutine()

		p := nntp.NewPool(clientConfig(srv), discardLogger)
		var wg sync.WaitGroup
		for range 30 {
			wg.Go(func() { _, _ = p.Body(testCtx(t), "a@x", nil) })
		}
		wg.Wait()
		if err := p.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
		waitNoGoroutineLeak(t, baseline)
	})

	t.Run("idle timeout enabled", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{})
		srv.AddArticle("a@x", []byte("a\r\n"))
		baseline := runtime.NumGoroutine()

		cfg := clientConfig(srv)
		cfg.IdleTimeout = 30 * time.Millisecond
		p := nntp.NewPool(cfg, discardLogger)
		if _, err := p.Body(testCtx(t), "a@x", nil); err != nil {
			t.Fatalf("Body: %v", err)
		}
		time.Sleep(100 * time.Millisecond)
		_ = p.Close()
		waitNoGoroutineLeak(t, baseline)
	})

	t.Run("pool in a failed state", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{Greeting: 502})
		baseline := runtime.NumGoroutine()
		p := nntp.NewPool(clientConfig(srv), discardLogger)
		_, _ = p.Body(testCtx(t), "a@x", nil)
		_ = p.Close()
		waitNoGoroutineLeak(t, baseline)
	})

	t.Run("while backing off from an unreachable server", func(t *testing.T) {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		port := ln.Addr().(*net.TCPAddr).Port
		_ = ln.Close()
		baseline := runtime.NumGoroutine()

		p := nntp.NewPool(nntp.Config{Host: "127.0.0.1", Port: port, MaxConns: 2}, discardLogger)
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		_, _ = p.Body(ctx, "a@x", nil)
		cancel()
		start := time.Now()
		_ = p.Close()
		if elapsed := time.Since(start); elapsed > 2*time.Second {
			t.Errorf("Close took %v, want it to interrupt a backoff wait", elapsed)
		}
		waitNoGoroutineLeak(t, baseline)
	})
}

// ---------------------------------------------------------------------------
// Logging (CLAUDE.md: never log passwords)
// ---------------------------------------------------------------------------

func TestPool_DoesNotLogPassword(t *testing.T) {
	const pass = "s3cr3t-pw"
	tests := []struct {
		name       string
		srvCfg     nntptest.Config
		cliPass    string
		wantFailed bool
	}{
		{name: "successful login over TLS", srvCfg: nntptest.Config{TLS: true, Username: "alice", Password: pass}, cliPass: pass},
		{name: "rejected login", srvCfg: nntptest.Config{Username: "alice", Password: "other"}, cliPass: pass, wantFailed: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := nntptest.Start(t, tt.srvCfg)
			srv.AddArticle("a@x", []byte("a\r\n"))
			cfg := clientConfig(srv)
			cfg.Username, cfg.Password, cfg.AllowInsecureAuth = "alice", tt.cliPass, true

			var logs syncBuffer
			logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
			p := nntp.NewPool(cfg, logger)
			_, err := p.Body(testCtx(t), "a@x", nil)
			if tt.wantFailed != (err != nil) {
				t.Fatalf("Body error = %v, wantFailed = %v", err, tt.wantFailed)
			}
			if err != nil && strings.Contains(err.Error(), pass) {
				t.Errorf("returned error contains the password: %v", err)
			}
			_ = p.Close()
			if strings.Contains(logs.String(), pass) {
				t.Errorf("log output contains the password:\n%s", logs.String())
			}
		})
	}
}

func TestPool_DiscardLoggerOnErrorPaths(t *testing.T) {
	// A discard logger must work
	// without panics on the error paths.
	srv := nntptest.Start(t, nntptest.Config{Greeting: 400})
	p := nntp.NewPool(clientConfig(srv), slog.New(slog.DiscardHandler))
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	_, _ = p.Body(ctx, "a@x", nil)
	_ = p.Close()
}

// ---------------------------------------------------------------------------
// TestConnection
// ---------------------------------------------------------------------------

func TestTestConnection(t *testing.T) {
	const user, pass = "alice", "hunter2"
	tests := []struct {
		name    string
		srvCfg  nntptest.Config
		mutate  func(*nntp.Config)
		wantErr error
	}{
		{name: "plain without auth", srvCfg: nntptest.Config{}},
		{
			name:   "plain with auth and AllowInsecureAuth",
			srvCfg: nntptest.Config{Username: user, Password: pass},
			mutate: func(c *nntp.Config) { c.Username, c.Password, c.AllowInsecureAuth = user, pass, true },
		},
		{
			name:   "TLS with auth",
			srvCfg: nntptest.Config{TLS: true, Username: user, Password: pass},
			mutate: func(c *nntp.Config) { c.Username, c.Password = user, pass },
		},
		{
			name:    "wrong password",
			srvCfg:  nntptest.Config{Username: user, Password: pass},
			mutate:  func(c *nntp.Config) { c.Username, c.Password, c.AllowInsecureAuth = user, "nope", true },
			wantErr: nntp.ErrAuthFailed,
		},
		{
			name:    "credentials over plain text without opt-in",
			srvCfg:  nntptest.Config{Username: user, Password: pass},
			mutate:  func(c *nntp.Config) { c.Username, c.Password = user, pass },
			wantErr: nntp.ErrInsecureAuth,
		},
		{
			// The greeting is fine, but DATE is answered with 480.
			name:    "server needs credentials and none are configured",
			srvCfg:  nntptest.Config{Username: user, Password: pass},
			wantErr: nntp.ErrAuthRequired,
		},
		{name: "greeting 400", srvCfg: nntptest.Config{Greeting: 400}, wantErr: nntp.ErrTooManyConnections},
		{name: "greeting 502", srvCfg: nntptest.Config{Greeting: 502}, wantErr: nntp.ErrServiceUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := nntptest.Start(t, tt.srvCfg)
			cfg := clientConfig(srv)
			if tt.mutate != nil {
				tt.mutate(&cfg)
			}
			err := nntp.TestConnection(testCtx(t), cfg)
			if tt.wantErr == nil {
				if err != nil {
					t.Fatalf("TestConnection: %v", err)
				}
				// pool.go: "dials the server, authenticates, sends DATE and
				// QUIT".
				if got := srv.Stats().Commands["DATE"]; got != 1 {
					t.Errorf("DATE commands = %d, want 1", got)
				}
				waitFor(t, 2*time.Second, "QUIT at the server", func() bool { return srv.Stats().Commands["QUIT"] == 1 })
				return
			}
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("TestConnection error = %v, want errors.Is %v", err, tt.wantErr)
			}
			if strings.Contains(errString(err), pass) {
				t.Errorf("error text contains the password: %v", err)
			}
		})
	}
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func TestTestConnection_Unreachable(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	if err := nntp.TestConnection(testCtx(t), nntp.Config{Host: "127.0.0.1", Port: port}); err == nil {
		t.Fatal("TestConnection succeeded against a closed port")
	}
}

func TestTestConnection_Deadline(t *testing.T) {
	tests := []struct {
		name    string
		handler func(net.Conn)
	}{
		{name: "server never sends a greeting", handler: silentHandler},
		{
			name: "server greets but never answers DATE",
			handler: scripted("200 ready", nil, func(string) (string, bool) {
				return "", false
			}),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := startRaw(t, tt.handler)
			ctx, cancel := context.WithTimeout(t.Context(), 150*time.Millisecond)
			defer cancel()
			start := time.Now()
			err := nntp.TestConnection(ctx, rawConfig(srv))
			if err == nil {
				t.Fatal("TestConnection succeeded against a silent server")
			}
			if elapsed := time.Since(start); elapsed > 2*time.Second {
				t.Errorf("TestConnection returned after %v, want it to respect the 150ms deadline", elapsed)
			}
		})
	}
}

func TestTestConnection_CancelledContext(t *testing.T) {
	srv := nntptest.Start(t, nntptest.Config{})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := nntp.TestConnection(ctx, clientConfig(srv)); err == nil {
		t.Fatal("TestConnection succeeded with a cancelled context")
	}
}
