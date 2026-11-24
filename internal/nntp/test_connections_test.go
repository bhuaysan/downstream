package nntp_test

import (
	"errors"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"downstream/internal/nntp"
	"downstream/internal/nntp/nntptest"
)

// pool.go TestConnections: "opens up to n connections to the server at the
// same time ... keeps every one that opened until all attempts are done,
// then closes them with QUIT. It returns how many opened. err is nil when at
// least one opened."
func TestTestConnections_CountsOpenedConnections(t *testing.T) {
	tests := []struct {
		name       string
		srvCfg     nntptest.Config
		n          int
		wantOpened int
	}{
		{name: "unlimited server opens all", srvCfg: nntptest.Config{}, n: 3, wantOpened: 3},
		{name: "one connection", srvCfg: nntptest.Config{}, n: 1, wantOpened: 1},
		{name: "login on every connection", srvCfg: nntptest.Config{TLS: true, Username: "u", Password: "p"}, n: 4, wantOpened: 4},
		// nntptest: connections over MaxConns get the greeting 400 and are
		// closed; the test still passes with the ones that opened.
		{name: "server limit 2 of 3", srvCfg: nntptest.Config{MaxConns: 2}, n: 3, wantOpened: 2},
		{name: "server limit 1 of 5", srvCfg: nntptest.Config{MaxConns: 1}, n: 5, wantOpened: 1},
		{name: "limit answered with 502", srvCfg: nntptest.Config{MaxConns: 2, LimitCode: 502}, n: 4, wantOpened: 2},
		{name: "tls server with limit", srvCfg: nntptest.Config{TLS: true, MaxConns: 2}, n: 3, wantOpened: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := nntptest.Start(t, tt.srvCfg)
			cfg := clientConfig(srv)
			cfg.Username, cfg.Password = tt.srvCfg.Username, tt.srvCfg.Password

			opened, err := nntp.TestConnections(testCtx(t), cfg, tt.n)
			if err != nil {
				t.Fatalf("TestConnections(n=%d) error = %v, want nil when at least one connection opened", tt.n, err)
			}
			if opened != tt.wantOpened {
				t.Errorf("opened = %d, want %d", opened, tt.wantOpened)
			}

			// All attempts are made at once: no more than n dials, and the
			// opened connections were open at the same time.
			st := srv.Stats()
			if st.Accepted != tt.n {
				t.Errorf("server accepted %d connections, want %d (one attempt each)", st.Accepted, tt.n)
			}
			if st.MaxConcurrent != tt.wantOpened {
				t.Errorf("max concurrent connections = %d, want %d (kept open until all attempts are done)", st.MaxConcurrent, tt.wantOpened)
			}
			// Every opened connection is closed with QUIT.
			waitFor(t, 3*time.Second, "a QUIT for every opened connection", func() bool {
				return srv.Stats().Commands["QUIT"] >= tt.wantOpened
			})
		})
	}
}

// pool.go TestConnections: "n < 1 counts as 1".
func TestTestConnections_NonPositiveCountIsOne(t *testing.T) {
	for _, n := range []int{0, -1, -100} {
		t.Run(itoa(n), func(t *testing.T) {
			srv := nntptest.Start(t, nntptest.Config{})
			opened, err := nntp.TestConnections(testCtx(t), clientConfig(srv), n)
			if err != nil || opened != 1 {
				t.Fatalf("TestConnections(n=%d) = %d, %v; want 1, nil", n, opened, err)
			}
			if got := srv.Stats().Accepted; got != 1 {
				t.Errorf("server accepted %d connections, want 1", got)
			}
		})
	}
}

// pool.go TestConnections: "err ... is the error of the first attempt (wrapped
// like TestConnection's), so callers can map it" when none opened.
func TestTestConnections_NoneOpenedReturnsTheError(t *testing.T) {
	tests := []struct {
		name    string
		srvCfg  nntptest.Config
		mod     func(c *nntp.Config)
		wantErr error
	}{
		{
			name:    "wrong password",
			srvCfg:  nntptest.Config{TLS: true, Username: "user", Password: "right"},
			mod:     func(c *nntp.Config) { c.Username, c.Password = "user", "wrong" },
			wantErr: nntp.ErrAuthFailed,
		},
		{
			name:    "greeting 400",
			srvCfg:  nntptest.Config{Greeting: 400},
			mod:     func(*nntp.Config) {},
			wantErr: nntp.ErrTooManyConnections,
		},
		{
			name:    "greeting 502",
			srvCfg:  nntptest.Config{Greeting: 502},
			mod:     func(*nntp.Config) {},
			wantErr: nntp.ErrServiceUnavailable,
		},
		{
			name:    "credentials on a plain connection",
			srvCfg:  nntptest.Config{Username: "user", Password: "right"},
			mod:     func(c *nntp.Config) { c.Username, c.Password = "user", "right" },
			wantErr: nntp.ErrInsecureAuth,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := nntptest.Start(t, tt.srvCfg)
			cfg := clientConfig(srv)
			tt.mod(&cfg)

			opened, err := nntp.TestConnections(testCtx(t), cfg, 3)
			if opened != 0 {
				t.Errorf("opened = %d, want 0", opened)
			}
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("err = %v, want it to match %v", err, tt.wantErr)
			}
		})
	}
}

// A closed port: nothing opens, the dial error comes back.
func TestTestConnections_UnreachableServer(t *testing.T) {
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	if err := ln.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	opened, err := nntp.TestConnections(testCtx(t), nntp.Config{Host: "127.0.0.1", Port: port}, 3)
	if opened != 0 || err == nil {
		t.Fatalf("TestConnections = %d, %v; want 0 and an error", opened, err)
	}
}

// pool.go TestConnections: "The whole call is bounded like TestConnection":
// a server that accepts and never answers is cut off by ReadTimeout, however
// many attempts there are (they run at the same time).
func TestTestConnections_SilentServerIsBoundedByReadTimeout(t *testing.T) {
	srv := startRaw(t, silentHandler)
	cfg := rawConfig(srv)
	cfg.ReadTimeout = 200 * time.Millisecond

	type result struct {
		opened  int
		err     error
		elapsed time.Duration
	}
	ch := make(chan result, 1)
	go func() {
		start := time.Now()
		opened, err := nntp.TestConnections(t.Context(), cfg, 4)
		ch <- result{opened, err, time.Since(start)}
	}()
	select {
	case r := <-ch:
		if r.opened != 0 || r.err == nil {
			t.Errorf("TestConnections = %d, %v; want 0 and an error", r.opened, r.err)
		}
		if r.elapsed < 100*time.Millisecond {
			t.Errorf("returned after %v, before ReadTimeout (200ms) could have passed", r.elapsed)
		}
		// The four attempts run at the same time, so the call does not take
		// 4 x ReadTimeout.
		if r.elapsed > 1500*time.Millisecond {
			t.Errorf("took %v with ReadTimeout 200ms and 4 simultaneous attempts, want about 200ms", r.elapsed)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("TestConnections still running 5s after start: a silent server must not hang it")
	}
}

// pool.go TestConnections: the connections are closed when the call returns.
// A raw server counts the connections that are open at the server.
func TestTestConnections_ClosesEveryConnection(t *testing.T) {
	var open, peak, quits atomic.Int32
	reply := func(line string) (string, bool) {
		verb, _, _ := strings.Cut(line, " ")
		switch strings.ToUpper(verb) {
		case "DATE":
			return "111 20240131235959\r\n", false
		case "QUIT":
			quits.Add(1)
			return "205 bye\r\n", true
		}
		return "500 what\r\n", false
	}
	srv := startRaw(t, func(c net.Conn) {
		n := open.Add(1)
		defer open.Add(-1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		scripted("200 ready", nil, reply)(c)
	})

	opened, err := nntp.TestConnections(testCtx(t), rawConfig(srv), 3)
	if err != nil || opened != 3 {
		t.Fatalf("TestConnections = %d, %v; want 3, nil", opened, err)
	}
	if got := peak.Load(); got != 3 {
		t.Errorf("peak open connections = %d, want 3 (all kept open until the last attempt is done)", got)
	}
	waitFor(t, 3*time.Second, "every connection closed at the server", func() bool { return open.Load() == 0 })
	if got := quits.Load(); got != 3 {
		t.Errorf("server received %d QUIT commands, want 3", got)
	}
}

// Closing is also complete on a server with a connection limit: afterwards
// the same number can be opened again.
func TestTestConnections_CanBeRepeated(t *testing.T) {
	srv := nntptest.Start(t, nntptest.Config{MaxConns: 2})
	cfg := clientConfig(srv)
	for round := 1; round <= 3; round++ {
		var opened int
		var err error
		// The server frees a slot when it has seen the client close; allow a
		// short moment for that.
		waitFor(t, 3*time.Second, "both connections to open again", func() bool {
			opened, err = nntp.TestConnections(testCtx(t), cfg, 2)
			return err == nil && opened == 2
		})
		if err != nil || opened != 2 {
			t.Fatalf("round %d: TestConnections = %d, %v; want 2, nil", round, opened, err)
		}
	}
}
