package nntp_test

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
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

// ---------------------------------------------------------------------------
// Helpers for the code-review findings
// ---------------------------------------------------------------------------

// bodyLine is one CRLF-terminated line of 80 bytes.
var bodyLine = strings.Repeat("a", 78) + "\r\n"

// writeLines writes total bytes of bodyLine lines to w. After the first
// signalAfter bytes it calls signal once. It stops at the first write error
// and reports whether everything was written.
func writeLines(w io.Writer, total, signalAfter int, signal func()) bool {
	bw := bufio.NewWriterSize(w, 64<<10)
	for written := 0; written < total; written += len(bodyLine) {
		if _, err := bw.WriteString(bodyLine); err != nil {
			return false
		}
		if signal != nil && written >= signalAfter {
			if err := bw.Flush(); err != nil {
				return false
			}
			signal()
			signal = nil
		}
	}
	return bw.Flush() == nil
}

const bufSentinel = 0xEE // never part of the ASCII test bodies

// sentinelBuf returns an empty slice whose whole capacity is filled with a
// sentinel, so that checkNoLateWrites can tell how far the Conn has written.
func sentinelBuf(capacity int) []byte {
	b := make([]byte, capacity)
	b[0] = bufSentinel
	for n := 1; n < len(b); n *= 2 {
		copy(b[n:], b[:n])
	}
	return b[:0]
}

// checkNoLateWrites fails when the Conn writes to buf (made by sentinelBuf)
// after Body has returned. Everything the Conn writes is contiguous from the
// start, so the number of leading non-sentinel bytes may not grow within d.
// conn.go: "The buffer passed to Body is handed over to the Conn until Body
// returns"; the caller reuses it from then on.
func checkNoLateWrites(t testing.TB, buf []byte, d time.Duration) {
	t.Helper()
	b := buf[:cap(buf)]
	written := func() int {
		if i := bytes.IndexByte(b, bufSentinel); i >= 0 {
			return i
		}
		return len(b)
	}
	first := written()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
		if got := written(); got != first {
			t.Fatalf("the Conn wrote %d more bytes to the buffer after Body returned", got-first)
		}
	}
}

type bodyResult struct {
	got []byte
	err error
}

// asyncBody runs c.Body in a goroutine.
func asyncBody(ctx context.Context, c interface {
	Body(context.Context, string, []byte) ([]byte, error)
}, id string, buf []byte) <-chan bodyResult {
	ch := make(chan bodyResult, 1)
	go func() {
		got, err := c.Body(ctx, id, buf)
		ch <- bodyResult{got, err}
	}()
	return ch
}

func recvBody(t testing.TB, ch <-chan bodyResult, d time.Duration) bodyResult {
	t.Helper()
	select {
	case r := <-ch:
		return r
	case <-time.After(d):
		t.Fatalf("Body did not return within %v", d)
		return bodyResult{}
	}
}

// runLoad starts workers goroutines that call p.Body(id) in a loop until the
// returned stop function is called. Errors other than a refused connection
// fail the test.
func runLoad(t testing.TB, p *nntp.Pool, workers int, id string) (stop func()) {
	t.Helper()
	quit := make(chan struct{})
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for {
				select {
				case <-quit:
					return
				default:
				}
				ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
				_, err := p.Body(ctx, id, nil)
				cancel()
				if err != nil && !errors.Is(err, nntp.ErrTooManyConnections) {
					t.Errorf("Body under load: %v", err)
					return
				}
			}
		})
	}
	var once sync.Once
	stop = func() {
		once.Do(func() {
			close(quit)
			wg.Wait()
		})
	}
	t.Cleanup(stop)
	return stop
}

// nntpGoroutines returns the stacks of goroutines other than the caller's
// that run code from package nntp and match one of the substrings in only
// (all of them when only is empty).
func nntpGoroutines(only ...string) []string {
	buf := make([]byte, 1<<20)
	buf = buf[:runtime.Stack(buf, true)]
	var found []string
	for i, g := range strings.Split(string(buf), "\n\n") {
		if i == 0 || !strings.Contains(g, "downstream/internal/nntp.") {
			continue
		}
		if len(only) == 0 {
			found = append(found, g)
			continue
		}
		for _, o := range only {
			if strings.Contains(g, o) {
				found = append(found, g)
				break
			}
		}
	}
	return found
}

// requireNoNNTPGoroutines fails when goroutines of package nntp are still
// running grace after the call. A short grace lets goroutines that already
// finished their work leave the scheduler; it is far below the time a
// connection close needs.
func requireNoNNTPGoroutines(t testing.TB, grace time.Duration, only ...string) {
	t.Helper()
	deadline := time.Now().Add(grace)
	for {
		found := nntpGoroutines(only...)
		if len(found) == 0 {
			return
		}
		if !time.Now().After(deadline) {
			time.Sleep(200 * time.Microsecond)
			continue
		}
		t.Fatalf("%d goroutine(s) of package nntp still running after Close:\n%s", len(found), strings.Join(found, "\n\n"))
	}
}

// refusingServer starts a raw server whose first connection is a healthy
// fake with one free slot and whose later connections are handled by refuse.
// The returned counter holds the number of accepted connections.
func refusingServer(t testing.TB, delay time.Duration, refuse func(net.Conn)) (*rawServer, *atomic.Int32) {
	t.Helper()
	var accepted atomic.Int32
	healthy := scripted("200 ready", nil, func(line string) (string, bool) {
		verb, arg, _ := strings.Cut(line, " ")
		switch strings.ToUpper(verb) {
		case "BODY":
			time.Sleep(delay)
			return "222 0 " + arg + "\r\nhello " + arg + "\r\n.\r\n", false
		case "STAT":
			return "223 0 " + arg + "\r\n", false
		case "QUIT":
			return "205 bye\r\n", true
		}
		return "500 what\r\n", false
	})
	srv := startRaw(t, func(c net.Conn) {
		if accepted.Add(1) == 1 {
			healthy(c)
			return
		}
		refuse(c)
	})
	return srv, &accepted
}

// ---------------------------------------------------------------------------
// 1. The buffer belongs to the caller once Body has returned
// ---------------------------------------------------------------------------

func TestConn_Body_BufferNotWrittenAfterFailure(t *testing.T) {
	t.Run("Close from another goroutine while the reader is mid-body", func(t *testing.T) {
		// A large body keeps data in the bufio reader when Close fails the
		// Conn, so a reader that is not stopped first would keep appending
		// to the caller's buffer after Body has returned.
		const total = 4 << 20
		started := make(chan struct{}, 64)
		srv := startRaw(t, func(c net.Conn) {
			r := bufio.NewReader(c)
			if _, err := io.WriteString(c, "200 ready\r\n"); err != nil {
				return
			}
			if _, err := r.ReadString('\n'); err != nil {
				return
			}
			if _, err := io.WriteString(c, "222 0 <big@x>\r\n"); err != nil {
				return
			}
			signal := func() {
				select {
				case started <- struct{}{}:
				default:
				}
			}
			if writeLines(c, total, 1<<20, signal) {
				_, _ = io.WriteString(c, ".\r\n")
			}
			_, _ = io.Copy(io.Discard, c)
		})

		failures := 0
		const rounds = 20
		for range rounds {
			for len(started) > 0 {
				<-started
			}
			conn, err := nntp.Dial(testCtx(t), rawConfig(srv))
			if err != nil {
				t.Fatalf("Dial: %v", err)
			}
			buf := sentinelBuf(total + (1 << 20))
			res := asyncBody(testCtx(t), conn, "big@x", buf)
			select {
			case <-started:
			case <-time.After(5 * time.Second):
				t.Fatal("server never started streaming the body")
			}
			closed := make(chan struct{})
			go func() {
				defer close(closed)
				_ = conn.Close()
			}()
			r := recvBody(t, res, 5*time.Second)
			if r.err != nil {
				if !errors.Is(r.err, nntp.ErrConnectionLost) {
					t.Fatalf("Body error = %v, want ErrConnectionLost", r.err)
				}
				failures++
				checkNoLateWrites(t, buf, 5*time.Millisecond)
			}
			<-closed
		}
		if failures == 0 {
			t.Fatalf("Close never interrupted a Body call in %d rounds; the test does not exercise the failure", rounds)
		}
	})

	t.Run("Close from another goroutine while the server stalls", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{})
		srv.AddArticle("big@x", crlfBody("stall", 20000))
		srv.StallNext(1)
		conn := dial(t, clientConfig(srv))

		buf := sentinelBuf(2 << 20)
		res := asyncBody(testCtx(t), conn, "big@x", buf)
		waitCommands(t, srv, "BODY", 1)
		time.Sleep(100 * time.Millisecond) // let the partial body arrive
		go func() { _ = conn.Close() }()

		r := recvBody(t, res, 5*time.Second)
		if !errors.Is(r.err, nntp.ErrConnectionLost) {
			t.Fatalf("Body error = %v, want ErrConnectionLost", r.err)
		}
		if r.got != nil {
			t.Errorf("Body returned %d bytes together with an error", len(r.got))
		}
		checkNoLateWrites(t, buf, 100*time.Millisecond)
	})

	t.Run("server resets the connection mid-body", func(t *testing.T) {
		srv := startRaw(t, func(c net.Conn) {
			r := bufio.NewReader(c)
			if _, err := io.WriteString(c, "200 ready\r\n"); err != nil {
				return
			}
			if _, err := r.ReadString('\n'); err != nil {
				return
			}
			if _, err := io.WriteString(c, "222 0 <big@x>\r\n"); err != nil {
				return
			}
			if !writeLines(c, 600<<10, 0, nil) {
				return
			}
			if tc, ok := c.(*net.TCPConn); ok {
				_ = tc.SetLinger(0) // close sends RST
			}
		})
		conn := dial(t, rawConfig(srv))
		buf := sentinelBuf(1 << 20)
		_, err := conn.Body(testCtx(t), "big@x", buf)
		if !errors.Is(err, nntp.ErrConnectionLost) {
			t.Fatalf("Body error = %v, want ErrConnectionLost", err)
		}
		checkNoLateWrites(t, buf, 100*time.Millisecond)
	})

	t.Run("a buffer from a failed call can serve the next call", func(t *testing.T) {
		// What the engine does: reuse the buffer at once. The second result
		// must be exactly the second article.
		srv := nntptest.Start(t, nntptest.Config{})
		first := crlfBody("first", 20000)
		second := crlfBody("second", 20000)
		srv.AddArticle("first@x", first)
		srv.AddArticle("second@x", second)
		srv.StallNext(1)
		cfg := clientConfig(srv)
		cfg.ReadTimeout = 100 * time.Millisecond
		buf := make([]byte, 0, 2<<20)

		c1 := dial(t, cfg)
		if _, err := c1.Body(testCtx(t), "first@x", buf); err == nil {
			t.Fatal("Body on a stalled connection succeeded")
		}
		c2 := dial(t, cfg)
		got, err := c2.Body(testCtx(t), "second@x", buf)
		if err != nil {
			t.Fatalf("second Body: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
		if string(got) != string(second) {
			t.Errorf("second Body result is corrupted: len %d, want %d", len(got), len(second))
		}
	})
}

// ---------------------------------------------------------------------------
// 2. Config.ReadTimeout
// ---------------------------------------------------------------------------

func TestConn_ReadTimeout(t *testing.T) {
	const readTimeout = 100 * time.Millisecond
	cfgWithTimeout := func(cfg nntp.Config) nntp.Config {
		cfg.ReadTimeout = readTimeout
		return cfg
	}

	t.Run("stalled body fails the call", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{})
		srv.AddArticle("big@x", crlfBody("stall", 20000))
		srv.StallNext(1)
		conn := dial(t, cfgWithTimeout(clientConfig(srv)))

		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()
		buf := sentinelBuf(2 << 20)
		start := time.Now()
		got, err := conn.Body(ctx, "big@x", buf)
		if !errors.Is(err, nntp.ErrConnectionLost) {
			t.Fatalf("Body error = %v after %v, want ErrConnectionLost", err, time.Since(start))
		}
		if elapsed := time.Since(start); elapsed > time.Second {
			t.Errorf("Body took %v, want it to fail soon after ReadTimeout (%v)", elapsed, readTimeout)
		}
		if got != nil {
			t.Errorf("Body returned %d bytes together with an error", len(got))
		}
		checkNoLateWrites(t, buf, 50*time.Millisecond)
		// The Conn is unusable afterwards.
		if _, err := conn.Date(testCtx(t)); err == nil {
			t.Error("Date succeeded on a connection that timed out")
		}
	})

	t.Run("server silent after the command", func(t *testing.T) {
		srv := startRaw(t, scripted("200 ready", nil, func(string) (string, bool) { return "", false }))
		conn := dial(t, cfgWithTimeout(rawConfig(srv)))
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()
		start := time.Now()
		_, err := conn.Date(ctx)
		if !errors.Is(err, nntp.ErrConnectionLost) {
			t.Fatalf("Date error = %v after %v, want ErrConnectionLost", err, time.Since(start))
		}
		if elapsed := time.Since(start); elapsed > time.Second {
			t.Errorf("Date took %v, want it to fail soon after ReadTimeout (%v)", elapsed, readTimeout)
		}
	})

	t.Run("every call in flight fails", func(t *testing.T) {
		srv := startRaw(t, scripted("200 ready", nil, func(string) (string, bool) { return "", false }))
		conn := dial(t, cfgWithTimeout(rawConfig(srv)))
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()
		errs := make([]error, 3)
		var wg sync.WaitGroup
		for i := range errs {
			wg.Go(func() { _, errs[i] = conn.Date(ctx) })
		}
		wg.Wait()
		for i, err := range errs {
			if !errors.Is(err, nntp.ErrConnectionLost) {
				t.Errorf("call %d error = %v, want ErrConnectionLost", i, err)
			}
		}
	})

	t.Run("idle connection is not failed", func(t *testing.T) {
		// config.go: the timeout applies "when at least one command is in
		// flight". An idle pooled connection must survive longer than it.
		srv := nntptest.Start(t, nntptest.Config{})
		srv.AddArticle("a@x", []byte("a\r\n"))
		conn := dial(t, cfgWithTimeout(clientConfig(srv)))
		for range 2 {
			time.Sleep(3 * readTimeout)
			got, err := conn.Body(testCtx(t), "a@x", nil)
			if err != nil || string(got) != "a\r\n" {
				t.Fatalf("Body after idling = %q, %v", got, err)
			}
		}
	})

	t.Run("a slow but steady body is not failed", func(t *testing.T) {
		// config.go: fails when "no bytes arrive for this long". Gaps
		// shorter than ReadTimeout must not add up to a failure.
		srv := startRaw(t, func(c net.Conn) {
			r := bufio.NewReader(c)
			if _, err := io.WriteString(c, "200 ready\r\n"); err != nil {
				return
			}
			if _, err := r.ReadString('\n'); err != nil {
				return
			}
			time.Sleep(40 * time.Millisecond)
			if _, err := io.WriteString(c, "222 0 <slow@x>\r\n"); err != nil {
				return
			}
			for i := range 8 {
				time.Sleep(40 * time.Millisecond)
				if _, err := io.WriteString(c, "line "+itoa(i)+"\r\n"); err != nil {
					return
				}
			}
			time.Sleep(40 * time.Millisecond)
			_, _ = io.WriteString(c, ".\r\n")
			_, _ = io.Copy(io.Discard, c)
		})
		conn := dial(t, cfgWithTimeout(rawConfig(srv)))
		got, err := conn.Body(testCtx(t), "slow@x", nil)
		if err != nil {
			t.Fatalf("Body: %v", err)
		}
		if want := 8; strings.Count(string(got), "\r\n") != want {
			t.Errorf("Body = %q, want %d lines", got, want)
		}
	})
}

func TestPool_ReadTimeout(t *testing.T) {
	srv := nntptest.Start(t, nntptest.Config{})
	article := crlfBody("pool", 20000)
	srv.AddArticle("big@x", article)
	srv.StallNext(1)
	cfg := clientConfig(srv)
	cfg.ReadTimeout = 100 * time.Millisecond
	cfg.MaxConns = 2
	p := newPool(t, cfg)

	// pool.go: ErrConnectionLost "is retried on another connection".
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	start := time.Now()
	got, err := p.Body(ctx, "big@x", nil)
	if err != nil {
		t.Fatalf("Body: %v (after %v), want the stalled call to be retried", err, time.Since(start))
	}
	if string(got) != string(article) {
		t.Errorf("Body = %d bytes, want %d", len(got), len(article))
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("Body took %v, want about ReadTimeout", elapsed)
	}
	accepted := srv.Stats().Accepted
	if accepted != 2 {
		t.Errorf("Accepted = %d, want 2 (the stalled connection and one new one)", accepted)
	}

	// The stalled connection is gone: later calls neither hang nor dial more.
	for i := range 3 {
		s := time.Now()
		got, err := p.Body(testCtx(t), "big@x", nil)
		if err != nil || string(got) != string(article) {
			t.Fatalf("later Body %d = %d bytes, %v", i, len(got), err)
		}
		if elapsed := time.Since(s); elapsed > time.Second {
			t.Errorf("later Body %d took %v: the stalled connection was reused", i, elapsed)
		}
	}
	if got := srv.Stats().Accepted; got != accepted {
		t.Errorf("Accepted went from %d to %d: a stalled connection must not be reused or replaced again", accepted, got)
	}
}

// ---------------------------------------------------------------------------
// 3. ErrBodyTooLarge belongs to one call only
// ---------------------------------------------------------------------------

func TestConn_Body_TooLargeDoesNotLeakIntoPipelinedCalls(t *testing.T) {
	log := &lineLog{}
	srv := startRaw(t, func(c net.Conn) {
		r := bufio.NewReader(c)
		if _, err := io.WriteString(c, "200 ready\r\n"); err != nil {
			return
		}
		// Collect all three pipelined commands before answering, so that
		// they are certainly in flight together.
		var cmds []string
		for len(cmds) < 3 {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.TrimRight(line, "\r\n")
			log.add(line)
			cmds = append(cmds, line)
		}
		for _, cmd := range cmds {
			if strings.Contains(cmd, "big@x") {
				if _, err := io.WriteString(c, "222 0 <big@x>\r\n"); err != nil {
					return
				}
				if !writeLines(c, nntp.MaxBodySize+len(bodyLine), 0, nil) {
					return
				}
				_, _ = io.WriteString(c, ".\r\n")
				continue
			}
			if _, err := io.WriteString(c, "222 0 <ok>\r\nfine\r\n.\r\n"); err != nil {
				return
			}
		}
		_, _ = io.Copy(io.Discard, c)
	})
	conn := dial(t, rawConfig(srv))

	// The oversized article is first on the wire; the others follow it.
	ids := []string{"big@x", "ok1@x", "ok2@x"}
	results := make([]<-chan bodyResult, len(ids))
	for i, id := range ids {
		results[i] = asyncBody(testCtx(t), conn, id, nil)
		waitFor(t, 3*time.Second, "the command at the server", func() bool { return len(log.all()) > i })
	}

	big := recvBody(t, results[0], 20*time.Second)
	if !errors.Is(big.err, nntp.ErrBodyTooLarge) {
		t.Errorf("oversized call error = %v, want ErrBodyTooLarge", big.err)
	}
	for i := 1; i < len(ids); i++ {
		r := recvBody(t, results[i], 5*time.Second)
		// errors.go: ErrBodyTooLarge closes the connection; the calls behind
		// the oversized one only lost their connection.
		if !errors.Is(r.err, nntp.ErrConnectionLost) {
			t.Errorf("call %q error = %v, want ErrConnectionLost", ids[i], r.err)
		}
		if errors.Is(r.err, nntp.ErrBodyTooLarge) {
			t.Errorf("call %q error = %v: it was not oversized, errors.Is must not match ErrBodyTooLarge", ids[i], r.err)
		}
	}
}

// ---------------------------------------------------------------------------
// 4. 480 on an established connection
// ---------------------------------------------------------------------------

func TestPool_AuthRequiredAfterLogin(t *testing.T) {
	t.Run("expired session is retried on a fresh connection", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{Username: "alice", Password: "hunter2"})
		srv.AddArticle("a@x", []byte("hello\r\n"))
		cfg := clientConfig(srv)
		cfg.Username, cfg.Password, cfg.AllowInsecureAuth = "alice", "hunter2", true
		p := newPool(t, cfg)

		if got, err := p.Body(testCtx(t), "a@x", nil); err != nil || string(got) != "hello\r\n" {
			t.Fatalf("first Body = %q, %v", got, err)
		}
		if got := srv.Stats().Commands["AUTHINFO"]; got != 2 {
			t.Fatalf("Commands[AUTHINFO] = %d after the first call, want 2", got)
		}

		srv.ExpireAuth()

		// nntp.md "Error codes that matter": 480 "Authenticate, then retry
		// the command once".
		got, err := p.Body(testCtx(t), "a@x", nil)
		if err != nil || string(got) != "hello\r\n" {
			t.Fatalf("Body after the session expired = %q, %v", got, err)
		}
		if got := srv.Stats().Commands["AUTHINFO"]; got != 4 {
			t.Errorf("Commands[AUTHINFO] = %d, want 4 (a second login on a new connection)", got)
		}
		if got := srv.Stats().Accepted; got != 2 {
			t.Errorf("Accepted = %d, want 2", got)
		}

		// The new connection keeps working without further logins.
		if err := p.Stat(testCtx(t), "a@x"); err != nil {
			t.Errorf("Stat on the new connection: %v", err)
		}
		if got := srv.Stats().Commands["AUTHINFO"]; got != 4 {
			t.Errorf("Commands[AUTHINFO] = %d after Stat, want 4", got)
		}

		// Same for Stat when the session expires again.
		srv.ExpireAuth()
		if err := p.Stat(testCtx(t), "a@x"); err != nil {
			t.Errorf("Stat after the second expiry: %v", err)
		}
		if got := srv.Stats().Commands["AUTHINFO"]; got != 6 {
			t.Errorf("Commands[AUTHINFO] = %d, want 6", got)
		}
	})

	t.Run("fresh connection also gets 480 so the call fails after one retry", func(t *testing.T) {
		log := &lineLog{}
		srv := startRaw(t, scripted("200 ready", log, func(line string) (string, bool) {
			verb, _, _ := strings.Cut(line, " ")
			switch strings.ToUpper(verb) {
			case "AUTHINFO":
				if strings.HasPrefix(strings.ToUpper(line), "AUTHINFO USER") {
					return "381 password required\r\n", false
				}
				return "281 accepted\r\n", false
			case "QUIT":
				return "205 bye\r\n", true
			}
			return "480 authentication required\r\n", false
		}))
		cfg := rawConfig(srv)
		cfg.Username, cfg.Password, cfg.AllowInsecureAuth = "alice", "hunter2", true
		p := newPool(t, cfg)

		_, err := p.Body(testCtx(t), "a@x", nil)
		if !errors.Is(err, nntp.ErrAuthRequired) {
			t.Fatalf("Body error = %v, want ErrAuthRequired", err)
		}
		// pool.go: "the call is retried once on a fresh connection".
		time.Sleep(100 * time.Millisecond)
		bodies := 0
		for _, l := range log.all() {
			if strings.HasPrefix(strings.ToUpper(l), "BODY") {
				bodies++
			}
		}
		if bodies != 2 {
			t.Errorf("server received %d BODY commands, want 2 (the call and one retry)", bodies)
		}
	})
}

// ---------------------------------------------------------------------------
// 5. The connection limit can recover after a 400
// ---------------------------------------------------------------------------

func TestPool_LimitRaisedAfterTooManyConnections(t *testing.T) {
	srv := nntptest.Start(t, nntptest.Config{MaxConns: 1, Delay: 5 * time.Millisecond})
	srv.AddArticle("a@x", []byte("a\r\n"))
	cfg := clientConfig(srv)
	cfg.MaxConns = 4
	p := newPool(t, cfg)

	stop := runLoad(t, p, 12, "a@x")
	waitFor(t, 3*time.Second, "a refused connection", func() bool { return srv.Stats().Accepted >= 2 })
	time.Sleep(300 * time.Millisecond) // let the pool take the 400 into account
	if got := srv.Stats().MaxConcurrent; got != 1 {
		t.Fatalf("MaxConcurrent = %d before the limit is raised, want 1", got)
	}

	// The provider lets us have more connections again (for example
	// another client of the account went away). pool.go: "Once the backoff
	// has passed, the pool may open one more connection than it has".
	srv.SetMaxConns(10)
	baseline := srv.Stats().MaxConcurrent
	waitFor(t, 6*time.Second, "the pool to open more than one connection", func() bool {
		return srv.Stats().MaxConcurrent > baseline
	})

	// Never more than the configured MaxConns, however long the load runs.
	time.Sleep(500 * time.Millisecond)
	stop()
	if got := srv.Stats().MaxConcurrent; got > 4 {
		t.Errorf("MaxConcurrent = %d, want <= 4 (Config.MaxConns)", got)
	}
}

// ---------------------------------------------------------------------------
// 6 and 7. Failed dials while connections are open
// ---------------------------------------------------------------------------

func TestPool_RefusedDialWithOpenConnection(t *testing.T) {
	tests := []struct {
		name   string
		refuse func(c net.Conn)
	}{
		// pool.go: "with connections open, a 502 greeting is treated like a
		// 400". nntp.md "Real-world quirks": exceeding the limit gives 400
		// or 502 at greeting time, or a dropped connection.
		{name: "502 greeting", refuse: func(c net.Conn) { _, _ = io.WriteString(c, "502 too many connections\r\n") }},
		{name: "400 greeting", refuse: func(c net.Conn) { _, _ = io.WriteString(c, "400 too many connections\r\n") }},
		// pool.go: "While other connections are open, a failed dial of any
		// kind does not fail the call".
		{name: "closed without a greeting", refuse: func(net.Conn) {}},
		{name: "reset without a greeting", refuse: func(c net.Conn) {
			if tc, ok := c.(*net.TCPConn); ok {
				_ = tc.SetLinger(0)
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, accepted := refusingServer(t, 5*time.Millisecond, tt.refuse)
			cfg := rawConfig(srv)
			cfg.MaxConns = 3
			p := newPool(t, cfg)

			// One healthy connection is open.
			if got, err := p.Body(testCtx(t), "a@x", nil); err != nil || string(got) != "hello <a@x>\r\n" {
				t.Fatalf("first Body = %q, %v", got, err)
			}

			// Under load the pool wants more connections; those dials fail
			// but the calls must be served by the open one.
			var wg sync.WaitGroup
			for i := range 24 {
				wg.Go(func() {
					got, err := p.Body(testCtx(t), "a@x", nil)
					if err != nil || string(got) != "hello <a@x>\r\n" {
						t.Errorf("call %d = %q, %v", i, got, err)
					}
				})
			}
			wg.Wait()
			if got := accepted.Load(); got < 2 {
				t.Errorf("the server accepted %d connections, want the pool to have tried another dial", got)
			}

			// Neither failed nor wedged: later calls still work.
			for i := range 5 {
				if got, err := p.Body(testCtx(t), "a@x", nil); err != nil || string(got) != "hello <a@x>\r\n" {
					t.Errorf("later call %d = %q, %v", i, got, err)
				}
			}
			if err := p.Stat(testCtx(t), "a@x"); err != nil {
				t.Errorf("Stat: %v", err)
			}
		})
	}
}

func TestPool_LimitCode502(t *testing.T) {
	t.Run("with open connections the pool is not failed", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{MaxConns: 1, LimitCode: 502, Delay: 5 * time.Millisecond})
		srv.AddArticle("a@x", []byte("a\r\n"))
		cfg := clientConfig(srv)
		cfg.MaxConns = 3
		p := newPool(t, cfg)

		var wg sync.WaitGroup
		for i := range 24 {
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
		for i := range 5 {
			if got, err := p.Body(testCtx(t), "a@x", nil); err != nil || string(got) != "a\r\n" {
				t.Errorf("later call %d = %q, %v", i, got, err)
			}
		}
	})

	t.Run("without open connections the pool fails", func(t *testing.T) {
		// Another client holds the only slot; our first dial gets 502 and
		// nothing is open on our side, so this is permanent (pool.go).
		srv := nntptest.Start(t, nntptest.Config{MaxConns: 1, LimitCode: 502})
		srv.AddArticle("a@x", []byte("a\r\n"))
		holder, hc := greetingCode(serverAddr(srv))
		if hc == nil {
			t.Fatalf("holder greeting = %q, want 200", holder)
		}
		t.Cleanup(func() { _ = hc.Close() })

		p := newPool(t, clientConfig(srv))
		for i := range 2 {
			if _, err := p.Body(testCtx(t), "a@x", nil); !errors.Is(err, nntp.ErrServiceUnavailable) {
				t.Errorf("Body %d error = %v, want ErrServiceUnavailable", i, err)
			}
		}
	})
}

// ---------------------------------------------------------------------------
// 8. Close leaves nothing running
// ---------------------------------------------------------------------------

func TestPool_Close_LeavesNoGoroutines(t *testing.T) {
	// A server that ignores QUIT: Conn.Close must not depend on an answer.
	ignoreQuit := scripted("200 ready", nil, func(line string) (string, bool) {
		verb, arg, _ := strings.Cut(line, " ")
		switch strings.ToUpper(verb) {
		case "BODY":
			time.Sleep(5 * time.Millisecond)
			return "222 0 " + arg + "\r\nhello\r\n.\r\n", false
		case "QUIT":
			return "", false
		}
		return "500 what\r\n", false
	})

	t.Run("after concurrent use on several connections", func(t *testing.T) {
		srv := startRaw(t, ignoreQuit)
		cfg := rawConfig(srv)
		cfg.MaxConns = 4
		p := nntp.NewPool(cfg, discardLogger)
		var wg sync.WaitGroup
		for range 32 {
			wg.Go(func() { _, _ = p.Body(testCtx(t), "a@x", nil) })
		}
		wg.Wait()
		if err := p.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
		requireNoNNTPGoroutines(t, 20*time.Millisecond)
	})

	t.Run("calls still in flight", func(t *testing.T) {
		srv := startRaw(t, scripted("200 ready", nil, func(string) (string, bool) { return "", false }))
		cfg := rawConfig(srv)
		cfg.MaxConns = 3
		p := nntp.NewPool(cfg, discardLogger)
		var wg sync.WaitGroup
		for range 9 {
			wg.Go(func() { _, _ = p.Body(testCtx(t), "a@x", nil) })
		}
		waitFor(t, 3*time.Second, "calls in flight", func() bool { return len(nntpGoroutines("(*Pool).do")) >= 9 })
		if err := p.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
		wg.Wait()
		requireNoNNTPGoroutines(t, 20*time.Millisecond)
	})

	t.Run("after a connection was dropped for 480", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{Username: "alice", Password: "hunter2"})
		srv.AddArticle("a@x", []byte("a\r\n"))
		cfg := clientConfig(srv)
		cfg.Username, cfg.Password, cfg.AllowInsecureAuth = "alice", "hunter2", true
		p := nntp.NewPool(cfg, discardLogger)
		if _, err := p.Body(testCtx(t), "a@x", nil); err != nil {
			t.Fatalf("Body: %v", err)
		}
		srv.ExpireAuth()
		_, _ = p.Body(testCtx(t), "a@x", nil)
		if err := p.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
		requireNoNNTPGoroutines(t, 20*time.Millisecond)
	})

	t.Run("while a dial completes", func(t *testing.T) {
		// A connection that finishes dialing as the pool closes is closed
		// by the pool, and not by a goroutine that outlives Close. The
		// window is narrow, so sweep Close over the time the greeting
		// takes. Only a goroutine inside Conn.Close or the dial path counts
		// here; goroutines that merely finish are ignored.
		const greetingDelay = 2 * time.Millisecond
		srv := startRaw(t, func(c net.Conn) {
			time.Sleep(greetingDelay)
			miniNNTP(c)
		})
		for i := range 150 {
			p := nntp.NewPool(rawConfig(srv), discardLogger)
			done := make(chan struct{})
			go func() {
				defer close(done)
				_, _ = p.Body(testCtx(t), "a@x", nil)
			}()
			time.Sleep(greetingDelay/2 + time.Duration(i)*20*time.Microsecond)
			if err := p.Close(); err != nil {
				t.Fatalf("Close: %v", err)
			}
			requireNoNNTPGoroutines(t, 0, "(*Conn).Close", "(*Pool).dial")
			<-done
		}
	})
}
