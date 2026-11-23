package nntp_test

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"downstream/internal/nntp"
	"downstream/internal/nntp/nntptest"
)

// callTimeout bounds every client call in the tests so that a bug in the
// implementation fails a test instead of hanging it.
const callTimeout = 10 * time.Second

func testCtx(t testing.TB) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), callTimeout)
	t.Cleanup(cancel)
	return ctx
}

// clientConfig returns a Config that reaches srv, over TLS when srv has TLS.
func clientConfig(srv *nntptest.Server) nntp.Config {
	cfg := nntp.Config{
		Host:          srv.Host(),
		Port:          srv.Port(),
		MaxConns:      4,
		PipelineDepth: 4,
		IdleTimeout:   time.Minute,
	}
	if tc := srv.ClientTLSConfig(); tc != nil {
		cfg.TLS = true
		cfg.TLSConfig = tc
	}
	return cfg
}

// rawConfig returns a plain-text Config for a raw fake server.
func rawConfig(s *rawServer) nntp.Config {
	return nntp.Config{
		Host:          s.Host(),
		Port:          s.Port(),
		MaxConns:      2,
		PipelineDepth: 4,
		IdleTimeout:   time.Minute,
	}
}

// dial connects to srv and closes the Conn when the test ends.
func dial(t testing.TB, cfg nntp.Config) *nntp.Conn {
	t.Helper()
	c, err := nntp.Dial(testCtx(t), cfg)
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

var discardLogger = slog.New(slog.DiscardHandler)

// newPool returns a pool that is closed when the test ends.
func newPool(t testing.TB, cfg nntp.Config) *nntp.Pool {
	t.Helper()
	p := nntp.NewPool(cfg, discardLogger)
	t.Cleanup(func() { _ = p.Close() })
	return p
}

// crlfBody builds a CRLF-terminated body of n lines that is unique per tag.
func crlfBody(tag string, n int) []byte {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "%s line %d of %d\r\n", tag, i, n)
	}
	return []byte(b.String())
}

// waitFor polls cond every few milliseconds until it holds or d elapses.
func waitFor(t testing.TB, d time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out after %v waiting for %s", d, what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// waitCommands waits until the server has received at least n commands with
// the given verb.
func waitCommands(t testing.TB, srv *nntptest.Server, verb string, n int) {
	t.Helper()
	waitFor(t, 3*time.Second, fmt.Sprintf("%d %s commands at the server", n, verb), func() bool {
		return srv.Stats().Commands[verb] >= n
	})
}

// waitNoGoroutineLeak fails the test when the number of goroutines does not
// fall back to baseline. The client owns its reader and pool goroutines, so
// Close must stop them.
func waitNoGoroutineLeak(t testing.TB, baseline int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for runtime.NumGoroutine() > baseline {
		if time.Now().After(deadline) {
			buf := make([]byte, 1<<16)
			buf = buf[:runtime.Stack(buf, true)]
			t.Fatalf("goroutines = %d, want <= %d (leak after Close)\n%s", runtime.NumGoroutine(), baseline, buf)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// syncBuffer is a goroutine-safe bytes.Buffer for capturing log output.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// rawServer is a scripted fake server for cases nntptest cannot express.
// handler runs once per accepted connection in its own goroutine.
type rawServer struct {
	ln      net.Listener
	handler func(c net.Conn)

	mu     sync.Mutex
	conns  []net.Conn
	closed bool
	wg     sync.WaitGroup
}

// startRaw listens on a random loopback port.
func startRaw(t testing.TB, handler func(c net.Conn)) *rawServer {
	t.Helper()
	return startRawOn(t, "127.0.0.1:0", handler)
}

func startRawOn(t testing.TB, address string, handler func(c net.Conn)) *rawServer {
	t.Helper()
	ln, err := net.Listen("tcp", address)
	if err != nil {
		t.Fatalf("listen %s: %v", address, err)
	}
	s := &rawServer{ln: ln, handler: handler}
	s.wg.Add(1)
	go s.acceptLoop()
	t.Cleanup(s.Close)
	return s
}

func (s *rawServer) acceptLoop() {
	defer s.wg.Done()
	for {
		c, err := s.ln.Accept()
		if err != nil {
			return
		}
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			_ = c.Close()
			return
		}
		s.conns = append(s.conns, c)
		s.wg.Add(1)
		s.mu.Unlock()
		go func() {
			defer s.wg.Done()
			defer func() { _ = c.Close() }()
			s.handler(c)
		}()
	}
}

// Close stops listening, closes every connection and waits for the handlers.
func (s *rawServer) Close() {
	s.mu.Lock()
	s.closed = true
	conns := s.conns
	s.conns = nil
	s.mu.Unlock()
	_ = s.ln.Close()
	for _, c := range conns {
		_ = c.Close()
	}
	s.wg.Wait()
}

func (s *rawServer) Host() string { return "127.0.0.1" }

func (s *rawServer) Port() int { return s.ln.Addr().(*net.TCPAddr).Port }

func (s *rawServer) Addr() string { return s.ln.Addr().String() }

// silentHandler never sends anything and swallows what it receives.
func silentHandler(c net.Conn) { _, _ = io.Copy(io.Discard, c) }

// lineLog records the command lines a raw server received.
type lineLog struct {
	mu    sync.Mutex
	lines []string
}

func (l *lineLog) add(s string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, s)
}

func (l *lineLog) all() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.lines...)
}

// scripted builds a handler that sends greeting and then answers each
// command line with reply(line). reply returns the exact bytes to write
// (including CRLF) and whether to end the connection afterwards. Every
// received line is appended to log when log is not nil.
func scripted(greeting string, log *lineLog, reply func(line string) (resp string, done bool)) func(net.Conn) {
	return func(c net.Conn) {
		if greeting != "" {
			if _, err := io.WriteString(c, greeting+"\r\n"); err != nil {
				return
			}
		}
		r := bufio.NewReader(c)
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.TrimRight(line, "\r\n")
			if log != nil {
				log.add(line)
			}
			resp, done := reply(line)
			if resp != "" {
				if _, err := io.WriteString(c, resp); err != nil {
					return
				}
			}
			if done {
				return
			}
		}
	}
}

// miniNNTP is a tiny well-behaved server: greeting 200, BODY returns a one
// line article, DATE, QUIT. It is used to test reconnects on a port that
// nntptest cannot be restarted on.
func miniNNTP(c net.Conn) {
	scripted("200 ready", nil, func(line string) (string, bool) {
		verb, arg, _ := strings.Cut(line, " ")
		switch strings.ToUpper(verb) {
		case "BODY":
			return "222 0 " + arg + "\r\nhello " + arg + "\r\n.\r\n", false
		case "STAT":
			return "223 0 " + arg + "\r\n", false
		case "DATE":
			return "111 20240131235959\r\n", false
		case "QUIT":
			return "205 bye\r\n", true
		}
		return "500 what\r\n", false
	})(c)
}

func itoa(i int) string { return strconv.Itoa(i) }
