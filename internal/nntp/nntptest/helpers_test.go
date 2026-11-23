package nntptest_test

import (
	"bufio"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"downstream/internal/nntp/nntptest"
)

// ioTimeout bounds every raw read and write so that a broken fake server
// fails a test instead of hanging it.
const ioTimeout = 5 * time.Second

// rawClient speaks NNTP by hand over a net.Conn.
type rawClient struct {
	t testing.TB
	c net.Conn
	r *bufio.Reader
}

func newRawClient(t testing.TB, c net.Conn) *rawClient {
	t.Helper()
	if err := c.SetDeadline(time.Now().Add(ioTimeout)); err != nil {
		t.Fatalf("set deadline: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return &rawClient{t: t, c: c, r: bufio.NewReader(c)}
}

func addr(srv *nntptest.Server) string {
	return net.JoinHostPort(srv.Host(), strconv.Itoa(srv.Port()))
}

// dialRaw opens a plain TCP connection to srv without reading the greeting.
func dialRaw(t testing.TB, srv *nntptest.Server) *rawClient {
	t.Helper()
	c, err := net.DialTimeout("tcp", addr(srv), ioTimeout)
	if err != nil {
		t.Fatalf("dial %s: %v", addr(srv), err)
	}
	return newRawClient(t, c)
}

// dialRawTLS opens a TLS connection to srv using its ClientTLSConfig.
func dialRawTLS(t testing.TB, srv *nntptest.Server) *rawClient {
	t.Helper()
	cfg := srv.ClientTLSConfig()
	if cfg == nil {
		t.Fatal("ClientTLSConfig is nil on a TLS server")
	}
	d := &net.Dialer{Timeout: ioTimeout}
	c, err := tls.DialWithDialer(d, "tcp", addr(srv), cfg)
	if err != nil {
		t.Fatalf("tls dial %s: %v", addr(srv), err)
	}
	return newRawClient(t, c)
}

// send writes one command line followed by CRLF.
func (c *rawClient) send(line string) {
	c.t.Helper()
	if _, err := io.WriteString(c.c, line+"\r\n"); err != nil {
		c.t.Fatalf("send %q: %v", line, err)
	}
}

// sendRaw writes bytes exactly as given.
func (c *rawClient) sendRaw(s string) {
	c.t.Helper()
	if _, err := io.WriteString(c.c, s); err != nil {
		c.t.Fatalf("send raw %q: %v", s, err)
	}
}

// readLine returns the next line without its CRLF. It reports an error when
// the line is not CRLF-terminated.
func (c *rawClient) readLine() (string, error) {
	s, err := c.r.ReadString('\n')
	if err != nil {
		return s, err
	}
	if !strings.HasSuffix(s, "\r\n") {
		return s, fmt.Errorf("line %q is not terminated by CRLF", s)
	}
	return strings.TrimSuffix(s, "\r\n"), nil
}

func (c *rawClient) mustLine() string {
	c.t.Helper()
	s, err := c.readLine()
	if err != nil {
		c.t.Fatalf("read line: %v", err)
	}
	return s
}

// hasCode reports whether a status line starts with the three-digit code
// followed by a space or the end of the line.
func hasCode(line, code string) bool {
	if !strings.HasPrefix(line, code) {
		return false
	}
	return len(line) == len(code) || line[len(code)] == ' '
}

// expect reads one status line and requires it to carry the given code.
func (c *rawClient) expect(code string) string {
	c.t.Helper()
	line := c.mustLine()
	if !hasCode(line, code) {
		c.t.Fatalf("status line = %q, want code %s", line, code)
	}
	return line
}

// request sends cmd and requires a single-line response with the given code.
func (c *rawClient) request(cmd, code string) string {
	c.t.Helper()
	c.send(cmd)
	return c.expect(code)
}

// readBlock reads the lines of a multi-line data block up to, but not
// including, the lone "." terminator. Lines are returned still dot-stuffed
// and without CRLF.
func (c *rawClient) readBlock() []string {
	c.t.Helper()
	var lines []string
	for {
		line := c.mustLine()
		if line == "." {
			return lines
		}
		lines = append(lines, line)
	}
}

// expectClosed requires the server to close the connection cleanly (EOF).
func (c *rawClient) expectClosed() {
	c.t.Helper()
	_, err := c.r.ReadByte()
	if !errors.Is(err, io.EOF) {
		c.t.Fatalf("expected EOF after close, got %v", err)
	}
}

// expectDropped requires the connection to end, by EOF or by a reset, but
// not by running into the read deadline.
func (c *rawClient) expectDropped() {
	c.t.Helper()
	_, err := c.r.ReadByte()
	if err == nil {
		c.t.Fatal("expected the connection to be closed, but read data")
	}
	if errors.Is(err, io.EOF) || errors.Is(err, syscall.ECONNRESET) {
		return
	}
	c.t.Fatalf("expected EOF or reset after drop, got %v", err)
}

// isTimeout reports whether err is a network timeout.
func isTimeout(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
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
