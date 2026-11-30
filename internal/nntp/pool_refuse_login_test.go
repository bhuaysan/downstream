package nntp_test

import (
	"bufio"
	"context"
	"errors"
	"net"
	"sync"
	"testing"
	"time"

	"downstream/internal/nntp"
	"downstream/internal/nntp/nntptest"
)

const refuseUser, refusePass = "alice", "hunter2"

// refusingLoginServer starts a fake server that accepts the first from-1
// logins and answers every later one with code (0 means 481), and stores
// the articles "a0@x" to "a9@x".
func refusingLoginServer(t *testing.T, from, code int, delay time.Duration) *nntptest.Server {
	t.Helper()
	srv := nntptest.Start(t, nntptest.Config{
		Username:        refuseUser,
		Password:        refusePass,
		Delay:           delay,
		RefuseLoginFrom: from,
		RefuseLoginCode: code,
	})
	for i := range 10 {
		srv.AddArticle(articleID(i), []byte("body "+itoa(i)+"\r\n"))
	}
	return srv
}

func articleID(i int) string { return "a" + itoa(i) + "@x" }

// refusingLoginConfig is a client config for srv with the right credentials.
func refusingLoginConfig(srv *nntptest.Server, maxConns int) nntp.Config {
	cfg := clientConfig(srv)
	cfg.Username, cfg.Password, cfg.AllowInsecureAuth = refuseUser, refusePass, true
	cfg.MaxConns = maxConns
	cfg.PipelineDepth = 1
	return cfg
}

// burst runs n concurrent Body calls for articles a0@x..a9@x and reports
// every failure or wrong body through t.Errorf.
func burst(t *testing.T, p *nntp.Pool, n int, what string) {
	t.Helper()
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			id := articleID(i % 10)
			want := "body " + itoa(i%10) + "\r\n"
			got, err := p.Body(testCtx(t), id, nil)
			if err != nil || string(got) != want {
				t.Errorf("%s: call %d Body(%s) = %q, %v; want %q, nil", what, i, id, got, err, want)
			}
		})
	}
	wg.Wait()
}

// assertLoginRefused logs in on a raw connection and requires the server to
// refuse it. It checks that the fixture really refused logins during the
// test, so a passing pool test is not a false pass.
func assertLoginRefused(t *testing.T, srv *nntptest.Server, want string) {
	t.Helper()
	c, err := net.DialTimeout("tcp", serverAddr(srv), time.Second)
	if err != nil {
		t.Fatalf("raw dial: %v", err)
	}
	defer func() { _ = c.Close() }()
	if err := c.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatalf("set deadline: %v", err)
	}
	r := bufio.NewReader(c)
	read := func() string {
		line, err := r.ReadString('\n')
		if err != nil {
			t.Fatalf("raw read: %v", err)
		}
		return line
	}
	read() // greeting
	if _, err := c.Write([]byte("AUTHINFO USER " + refuseUser + "\r\n")); err != nil {
		t.Fatalf("raw write: %v", err)
	}
	read() // 381
	if _, err := c.Write([]byte("AUTHINFO PASS " + refusePass + "\r\n")); err != nil {
		t.Fatalf("raw write: %v", err)
	}
	if got := read(); len(got) < 3 || got[:3] != want {
		t.Fatalf("fixture check: a further login got %q, want status %s; the server did not refuse logins, so the test did not exercise the refusal", got, want)
	}
}

// Regression for M11: a refused login (481/482) on a new dial must not fail
// the pool while other connections of the same account are open or being
// dialed.
//
// nntp.md "Real-world quirks": providers limit connections per account;
// exceeding the limit gives 400 or 502 at greeting time. Some providers
// instead refuse the login of the extra connection with 481 or 482. With
// another connection of the same account logged in, the credentials are
// evidently right, so the refusal is the connection limit: the pool treats
// it like ErrTooManyConnections (pool.go: "lowers the live connection limit
// to the number of connections currently open"; "While other connections
// are open, a failed dial of any kind does not fail the call: it waits for
// one of the open connections instead").
func TestPool_RefusedLoginWithOtherConnections(t *testing.T) {
	tests := []struct {
		name     string
		code     int
		wantCode string
	}{
		{name: "481", code: 0, wantCode: "481"},
		{name: "482", code: 482, wantCode: "482"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Two logins succeed, the third and every later one is refused.
			// The delay keeps the first dials in progress while the others
			// start, so the pool dials several connections at once.
			srv := refusingLoginServer(t, 3, tt.code, 30*time.Millisecond)
			p := newPool(t, refusingLoginConfig(srv, 6))

			// Ten concurrent calls with pipeline depth 1 make the pool dial
			// up to MaxConns connections; at least one of them is the third
			// login. Every call must still succeed on the two open
			// connections.
			burst(t, p, 10, "first burst")

			st := srv.Stats()
			if st.Accepted < 3 {
				t.Fatalf("server accepted %d connections, want at least 3: the test did not reach the refused third login", st.Accepted)
			}
			if st.Commands["AUTHINFO"] < 6 {
				t.Fatalf("server received %d AUTHINFO commands, want at least 6 (three logins)", st.Commands["AUTHINFO"])
			}

			// The pool is not in the failed state: later calls work, one at
			// a time and concurrently.
			for i := range 3 {
				got, err := p.Body(testCtx(t), articleID(i), nil)
				if err != nil {
					t.Fatalf("later Body %d: %v (a refused login with other connections open must not fail the pool)", i, err)
				}
				if want := "body " + itoa(i) + "\r\n"; string(got) != want {
					t.Errorf("later Body %d = %q, want %q", i, got, want)
				}
			}
			if err := p.Stat(testCtx(t), articleID(0)); err != nil {
				t.Errorf("later Stat: %v", err)
			}
			burst(t, p, 10, "second burst")

			assertLoginRefused(t, srv, tt.wantCode)
		})
	}
}

// A probe for one more connection that is refused at login while
// connections are open keeps the pool usable, like a probe refused with a
// 400 greeting (pool.go: "A refused probe is logged at debug level and
// keeps the limit").
func TestPool_RefusedLoginProbeKeepsPool(t *testing.T) {
	srv := refusingLoginServer(t, 2, 0, 20*time.Millisecond)
	p := newPool(t, refusingLoginConfig(srv, 4))

	// One connection opens, the others are refused at login: the limit is
	// lowered to the open connection.
	burst(t, p, 8, "first burst")
	accepted := srv.Stats().Accepted
	if accepted < 2 {
		t.Fatalf("server accepted %d connections, want at least 2: the test did not reach a refused login", accepted)
	}

	// pool.go: "the first try comes after 2 s". Keep the pool busy until it
	// has probed with another connection, which the server refuses at login.
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	for srv.Stats().Accepted == accepted {
		if ctx.Err() != nil {
			t.Fatalf("the pool did not probe for another connection within 6 s (Accepted stayed %d)", accepted)
		}
		burst(t, p, 4, "while probing")
	}

	// The refused probe did not fail the pool.
	burst(t, p, 8, "after the probe")
	assertLoginRefused(t, srv, "481")
}

// pool.go: "ErrAuthFailed ... put the pool into a failed state: every later
// call returns that error until the pool is replaced". This stays true for a
// refused login when no other connection is open or being dialed: nothing
// shows the credentials are right, so the refusal is final (nntp.md
// "Authentication": 481 credentials rejected, "Do not retry in a loop; mark
// the server as failed and surface the error").
func TestPool_RefusedLoginWithoutOtherConnectionsFails(t *testing.T) {
	tests := []struct {
		name string
		code int
	}{
		{name: "481", code: 0},
		{name: "482", code: 482},
	}
	for _, tt := range tests {
		t.Run(tt.name+" single caller", func(t *testing.T) {
			srv := refusingLoginServer(t, 1, tt.code, 0)
			p := newPool(t, refusingLoginConfig(srv, 4))

			_, err := p.Body(testCtx(t), articleID(0), nil)
			if !errors.Is(err, nntp.ErrAuthFailed) {
				t.Fatalf("Body error = %v, want ErrAuthFailed", err)
			}

			// Failed state: later calls fail fast with the same error and
			// do not dial again.
			time.Sleep(50 * time.Millisecond)
			accepted := srv.Stats().Accepted
			for i := range 3 {
				start := time.Now()
				if _, err := p.Body(testCtx(t), articleID(i), nil); !errors.Is(err, nntp.ErrAuthFailed) {
					t.Errorf("later Body %d error = %v, want ErrAuthFailed", i, err)
				}
				if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
					t.Errorf("later Body %d took %v, want it to fail fast", i, elapsed)
				}
				if err := p.Stat(testCtx(t), articleID(i)); !errors.Is(err, nntp.ErrAuthFailed) {
					t.Errorf("later Stat %d error = %v, want ErrAuthFailed", i, err)
				}
			}
			time.Sleep(50 * time.Millisecond)
			if got := srv.Stats().Accepted; got != accepted {
				t.Errorf("Accepted went from %d to %d: a failed pool must not dial again", accepted, got)
			}
		})

		t.Run(tt.name+" concurrent callers", func(t *testing.T) {
			// Several dials run at once and every one is refused. While one
			// of them is still being dialed, an earlier refusal is not
			// final; once the last one is refused with nothing open, the
			// pool fails, and every caller gets ErrAuthFailed. None hangs
			// (testCtx bounds each call) and none succeeds.
			srv := refusingLoginServer(t, 1, tt.code, 10*time.Millisecond)
			p := newPool(t, refusingLoginConfig(srv, 4))

			var wg sync.WaitGroup
			for i := range 6 {
				wg.Go(func() {
					if _, err := p.Body(testCtx(t), articleID(i), nil); !errors.Is(err, nntp.ErrAuthFailed) {
						t.Errorf("call %d error = %v, want ErrAuthFailed", i, err)
					}
				})
			}
			wg.Wait()

			time.Sleep(100 * time.Millisecond)
			accepted := srv.Stats().Accepted
			start := time.Now()
			if _, err := p.Body(testCtx(t), articleID(0), nil); !errors.Is(err, nntp.ErrAuthFailed) {
				t.Errorf("later Body error = %v, want ErrAuthFailed", err)
			}
			if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
				t.Errorf("later Body took %v, want it to fail fast", elapsed)
			}
			time.Sleep(50 * time.Millisecond)
			if got := srv.Stats().Accepted; got != accepted {
				t.Errorf("Accepted went from %d to %d: a failed pool must not dial again", accepted, got)
			}
		})
	}
}
