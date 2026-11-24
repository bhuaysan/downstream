package nntp

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// readBufferSize is the bufio size of the reader. Lines longer than
	// this are handled in chunks while reading a body.
	readBufferSize = 64 << 10
	// quitTimeout bounds how long Close spends sending QUIT.
	quitTimeout = time.Second
	// maxMessageIDLen is the longest message-id without angle brackets.
	maxMessageIDLen = 248
)

// Conn is one connection to a news server. Dial reads the greeting and
// authenticates.
//
// A Conn is safe for concurrent use. Up to Config.PipelineDepth commands
// are in flight at once (RFC 3977 §3.5); responses are matched to callers
// in order by one reader goroutine that the Conn owns and Close stops. A
// caller whose context is cancelled gets ctx.Err() at once; its response is
// still read and discarded so the stream stays in sync. When the connection
// fails, every command in flight returns an error matching
// ErrConnectionLost and the Conn is unusable.
//
// The buffer passed to Body is handed over to the Conn until Body returns.
// Whatever the reason Body returns (cancellation, a failed connection,
// Close), the Conn no longer touches the buffer afterwards, so the caller
// may reuse it at once.
//
// When a command is in flight and no bytes arrive for Config.ReadTimeout
// (DefaultReadTimeout if zero), the Conn fails with ErrConnectionLost. An
// idle Conn is never failed by the timeout.
//
// A reply that is not the expected success status (430, 480, 500, ...) is
// returned as a *ResponseError and leaves the connection usable. A malformed
// reply, a body larger than MaxBodySize (ErrBodyTooLarge) or an I/O error
// breaks the connection.
type Conn struct {
	nc net.Conn
	br *bufio.Reader

	// readTimeout fails the Conn when a command is in flight and no bytes
	// arrive for this long (Config.ReadTimeout).
	readTimeout time.Duration
	onFree      func() // see dialConn; may be nil

	// slots holds one token per command in flight. A token is taken before
	// a command is written and returned when its response has been read.
	slots chan struct{}

	// wmu serializes writing a command together with queueing its request,
	// so that the order of pending matches the order on the wire.
	wmu sync.Mutex

	mu      sync.Mutex // guards pending and err
	pending []*request
	live    bool          // the reader goroutine runs; read deadlines apply
	err     error         // set once, wraps ErrConnectionLost
	dead    chan struct{} // closed when err is set

	readerDone chan struct{}
}

// request is one command in flight.
type request struct {
	okCode    int  // status that means success
	multiline bool // success reply is followed by a data block

	// bmu guards buf and abandoned. The reader appends the body to buf
	// until the caller gives up; after abandon returns the reader never
	// touches buf again.
	bmu       sync.Mutex
	buf       []byte
	abandoned bool

	// Result, set under Conn.mu before done is closed.
	done chan struct{}
	msg  string
	err  error
}

func (r *request) appendBody(chunk []byte) {
	r.bmu.Lock()
	if !r.abandoned {
		r.buf = append(r.buf, chunk...)
	}
	r.bmu.Unlock()
}

func (r *request) isAbandoned() bool {
	r.bmu.Lock()
	defer r.bmu.Unlock()
	return r.abandoned
}

func (r *request) abandon() {
	r.bmu.Lock()
	r.abandoned = true
	r.bmu.Unlock()
}

// GroupInfo is the reply to GROUP (status 211).
type GroupInfo struct {
	Name  string
	Count int64
	Low   int64
	High  int64
}

// Dial connects to the server, reads the greeting (200 or 201) and runs
// AUTHINFO USER/PASS when credentials are configured. A greeting of 400
// returns ErrTooManyConnections, 502 returns ErrServiceUnavailable. Both
// are *ResponseError values.
//
// Credentials on a plain-text connection without Config.AllowInsecureAuth
// return ErrInsecureAuth before anything is sent (RFC 4643 §2.3 requires a
// confidentiality layer for AUTHINFO USER/PASS). The password never appears
// in an error. A username or password containing CR, LF or NUL returns an
// error matching ErrAuthFailed before anything is sent, so it cannot split
// the AUTHINFO line.
//
// Message-ids longer than 248 octets without brackets (250 with them,
// RFC 3977 §3.6 and the msg-id grammar in §9.8) or containing
// control characters, spaces or angle brackets are rejected by Body and
// Stat before anything is sent.
func Dial(ctx context.Context, cfg Config) (*Conn, error) {
	return dialConn(ctx, cfg, nil)
}

// dialConn is Dial with a hook. onFree, if not nil, is called without any
// Conn lock held after the Conn freed a pipeline slot whose caller had
// given up, and after the Conn failed or was closed. The Pool uses it to
// wake callers waiting for a slot.
func dialConn(ctx context.Context, cfg Config, onFree func()) (*Conn, error) {
	if strings.ContainsAny(cfg.Username, "\r\n\x00") || strings.ContainsAny(cfg.Password, "\r\n\x00") {
		// Neither value is part of the error.
		return nil, fmt.Errorf("%w: credentials contain CR, LF or NUL", ErrAuthFailed)
	}
	if cfg.Username != "" && !cfg.TLS && !cfg.AllowInsecureAuth {
		return nil, ErrInsecureAuth
	}
	depth := cfg.PipelineDepth
	if depth <= 0 {
		depth = DefaultPipelineDepth
	}
	addr := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))

	readTimeout := cfg.ReadTimeout
	if readTimeout <= 0 {
		readTimeout = DefaultReadTimeout
	}
	d := net.Dialer{Timeout: readTimeout}
	nc, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("dial %s: %w", addr, err)
	}

	// Cancelling ctx or reaching its deadline aborts the handshake, greeting
	// and login by expiring the socket deadline.
	// raw is never reassigned: the AfterFunc callback runs on another
	// goroutine and must not race with the TLS wrapping below.
	raw := nc
	if dl, ok := ctx.Deadline(); ok {
		_ = raw.SetDeadline(dl)
	}
	stop := context.AfterFunc(ctx, func() { _ = raw.SetDeadline(time.Now()) })

	fail := func(err error) (*Conn, error) {
		stop()
		_ = raw.Close()
		ctxErr := ctx.Err()
		if dl, ok := ctx.Deadline(); ctxErr == nil && ok && !time.Now().Before(dl) {
			// The socket deadline is the context deadline and can fire
			// before the context's own timer does.
			ctxErr = context.DeadlineExceeded
		}
		if ctxErr != nil {
			err = fmt.Errorf("%w: %w", ctxErr, err)
		}
		return nil, fmt.Errorf("dial %s: %w", addr, err)
	}

	if cfg.TLS {
		tc := cfg.TLSConfig.Clone()
		if tc == nil {
			tc = &tls.Config{}
		}
		if tc.ServerName == "" {
			tc.ServerName = cfg.Host
		}
		tconn := tls.Client(raw, tc)
		if err := tconn.HandshakeContext(ctx); err != nil {
			return fail(fmt.Errorf("tls handshake: %w", err))
		}
		nc = tconn
	}

	c := &Conn{
		onFree:      onFree,
		nc:          nc,
		readTimeout: readTimeout,
		slots:       make(chan struct{}, depth),
		dead:        make(chan struct{}),
		readerDone:  make(chan struct{}),
	}
	c.br = bufio.NewReaderSize(deadlineReader{c}, readBufferSize)

	code, msg, err := c.readStatus()
	if err != nil {
		return fail(fmt.Errorf("read greeting: %w", err))
	}
	if code != 200 && code != 201 {
		return fail(fmt.Errorf("greeting: %w", &ResponseError{Code: code, Msg: msg}))
	}
	if cfg.Username != "" {
		if err := c.login(cfg.Username, cfg.Password); err != nil {
			return fail(err)
		}
	}

	// A false result means the context fired while we were finishing; the
	// socket deadline may already be expired, so give up.
	if !stop() {
		return fail(context.Cause(ctx))
	}
	if err := nc.SetDeadline(time.Time{}); err != nil {
		return fail(fmt.Errorf("clear deadline: %w", err))
	}
	c.mu.Lock()
	c.live = true
	c.mu.Unlock()
	go c.readLoop()
	return c, nil
}

// deadlineReader reads from the connection and keeps the read deadline in
// step with the commands in flight: before every read it arms a deadline
// when something is pending and clears it when the Conn is idle. Every read
// that returns data therefore renews the deadline.
type deadlineReader struct{ c *Conn }

func (r deadlineReader) Read(p []byte) (int, error) {
	r.c.mu.Lock()
	r.c.updateReadDeadlineLocked()
	r.c.mu.Unlock()
	// bufio relies on io.EOF and timeout errors arriving unwrapped.
	return r.c.nc.Read(p) //nolint:wrapcheck
}

// updateReadDeadlineLocked arms or clears the read deadline. Before the
// reader goroutine runs, Dial manages deadlines itself. The error is
// ignored: it only occurs on a closed socket, which the reader reports.
func (c *Conn) updateReadDeadlineLocked() {
	if !c.live {
		return
	}
	var dl time.Time
	if len(c.pending) > 0 {
		dl = time.Now().Add(c.readTimeout)
	}
	_ = c.nc.SetReadDeadline(dl)
}

// login runs AUTHINFO USER/PASS (RFC 4643 §2.3) before the reader goroutine
// exists. Errors never contain the password.
func (c *Conn) login(user, pass string) error {
	code, msg, err := c.simple("AUTHINFO USER " + user)
	if err != nil {
		return fmt.Errorf("authinfo user: %w", err)
	}
	switch code {
	case 281: // accepted without a password
		return nil
	case 381: // password required
	default:
		return fmt.Errorf("authinfo user: %w", &ResponseError{Code: code, Msg: msg})
	}
	code, msg, err = c.simple("AUTHINFO PASS " + pass)
	if err != nil {
		return fmt.Errorf("authinfo pass: %w", err)
	}
	if code != 281 {
		return fmt.Errorf("authinfo pass: %w", &ResponseError{Code: code, Msg: msg})
	}
	return nil
}

// simple sends one command and reads its single-line reply. It is only used
// during Dial, while nothing else touches the connection.
func (c *Conn) simple(cmd string) (int, string, error) {
	if _, err := c.nc.Write([]byte(cmd + "\r\n")); err != nil {
		return 0, "", fmt.Errorf("write command: %w", err)
	}
	return c.readStatus()
}

// readStatus reads one status line and splits it into code and text.
func (c *Conn) readStatus() (int, string, error) {
	line, err := c.br.ReadSlice('\n')
	if err != nil {
		return 0, "", fmt.Errorf("read status line: %w", err)
	}
	return parseStatus(line)
}

// parseStatus parses "NNN text\r\n" (RFC 3977 §3.1).
func parseStatus(line []byte) (int, string, error) {
	line = bytes.TrimRight(line, "\r\n")
	if len(line) < 3 || (len(line) > 3 && line[3] != ' ') {
		return 0, "", fmt.Errorf("malformed status line %.40q", line)
	}
	code, err := strconv.Atoi(string(line[:3]))
	if err != nil || code < 100 {
		return 0, "", fmt.Errorf("malformed status line %.40q", line)
	}
	msg := ""
	if len(line) > 4 {
		msg = string(line[4:])
	}
	return code, msg, nil
}

// Body fetches the body of an article (BODY, status 222). The dot-unstuffed
// body without the terminating line is appended to buf[:0] and returned, so
// callers can reuse buffers. Line endings are kept as CRLF.
//
// A body larger than MaxBodySize returns ErrBodyTooLarge and breaks the
// Conn.
func (c *Conn) Body(ctx context.Context, messageID string, buf []byte) ([]byte, error) {
	cmd, err := messageIDCommand("BODY", messageID)
	if err != nil {
		return nil, err
	}
	req, err := c.do(ctx, cmd, 222, true, buf[:0])
	if err != nil {
		return nil, fmt.Errorf("body <%s>: %w", messageID, err)
	}
	return req.buf, nil
}

// Stat checks that an article exists without fetching it (STAT, status 223).
func (c *Conn) Stat(ctx context.Context, messageID string) error {
	cmd, err := messageIDCommand("STAT", messageID)
	if err != nil {
		return err
	}
	if _, err := c.do(ctx, cmd, 223, false, nil); err != nil {
		return fmt.Errorf("stat <%s>: %w", messageID, err)
	}
	return nil
}

// Group selects a newsgroup (GROUP, status 211). Only used for diagnostics.
func (c *Conn) Group(ctx context.Context, name string) (GroupInfo, error) {
	if name == "" || strings.ContainsFunc(name, isUnsafeCommandRune) {
		return GroupInfo{}, fmt.Errorf("nntp: invalid group name %q", name)
	}
	req, err := c.do(ctx, "GROUP "+name, 211, false, nil)
	if err != nil {
		return GroupInfo{}, fmt.Errorf("group %s: %w", name, err)
	}
	// RFC 3977 §6.1.1: "211 number low high group".
	f := strings.Fields(req.msg)
	if len(f) < 3 {
		return GroupInfo{}, fmt.Errorf("group %s: malformed reply %q", name, req.msg)
	}
	var nums [3]int64
	for i := range nums {
		nums[i], err = strconv.ParseInt(f[i], 10, 64)
		if err != nil {
			return GroupInfo{}, fmt.Errorf("group %s: malformed reply %q", name, req.msg)
		}
	}
	info := GroupInfo{Name: name, Count: nums[0], Low: nums[1], High: nums[2]}
	if len(f) > 3 {
		info.Name = f[3]
	}
	return info, nil
}

// Date returns the server time (DATE, status 111). Used as a cheap
// keepalive and connection test.
func (c *Conn) Date(ctx context.Context) (time.Time, error) {
	req, err := c.do(ctx, "DATE", 111, false, nil)
	if err != nil {
		return time.Time{}, fmt.Errorf("date: %w", err)
	}
	// RFC 3977 §7.1: yyyymmddhhmmss in UTC.
	t, err := time.ParseInLocation("20060102150405", strings.TrimSpace(req.msg), time.UTC)
	if err != nil {
		return time.Time{}, fmt.Errorf("date: parse %q: %w", req.msg, err)
	}
	return t, nil
}

// Close sends QUIT with a short deadline, closes the connection and waits
// for the reader goroutine to stop. Commands still in flight return
// ErrConnectionLost.
func (c *Conn) Close() error {
	// Expire pending writes first so that a stuck writer releases wmu.
	_ = c.nc.SetWriteDeadline(time.Now().Add(quitTimeout))
	c.wmu.Lock()
	c.mu.Lock()
	alive := c.err == nil
	c.mu.Unlock()
	if alive {
		_ = c.nc.SetWriteDeadline(time.Now().Add(quitTimeout))
		// Best effort: the socket is closed next either way.
		_, _ = c.nc.Write([]byte("QUIT\r\n"))
	}
	c.wmu.Unlock()
	c.fail(errors.New("connection closed"))
	<-c.readerDone
	return nil
}

// messageIDCommand builds "VERB <id>". NZB files carry ids without angle
// brackets (nntp.md "Commands we use"). The id comes from an untrusted NZB,
// so anything that could end or extend the command line is refused.
func messageIDCommand(verb, id string) (string, error) {
	// RFC 3977 §3.6 and §9.8: at most 250 octets including the brackets.
	if id == "" || len(id) > maxMessageIDLen || strings.ContainsFunc(id, func(r rune) bool {
		return isUnsafeCommandRune(r) || r == '<' || r == '>'
	}) {
		return "", fmt.Errorf("nntp: invalid message-id %.40q", id)
	}
	return verb + " <" + id + ">", nil
}

func isUnsafeCommandRune(r rune) bool {
	return r <= ' ' || r == 0x7f
}

// do sends one command and waits for its reply. For a multi-line reply the
// body is appended to buf.
func (c *Conn) do(ctx context.Context, cmd string, okCode int, multiline bool, buf []byte) (*request, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	select {
	case c.slots <- struct{}{}:
	case <-c.dead:
		return nil, c.lostErr()
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	req := &request{okCode: okCode, multiline: multiline, buf: buf, done: make(chan struct{})}

	c.wmu.Lock()
	c.mu.Lock()
	if c.err != nil {
		err := c.err
		c.mu.Unlock()
		c.wmu.Unlock()
		return nil, err
	}
	c.pending = append(c.pending, req)
	if len(c.pending) == 1 {
		// The reader may be blocked in a read that has no deadline.
		c.updateReadDeadlineLocked()
	}
	c.mu.Unlock()
	_, werr := c.nc.Write([]byte(cmd + "\r\n"))
	c.wmu.Unlock()
	if werr != nil {
		c.fail(fmt.Errorf("write command: %w", werr))
	}

	select {
	case <-req.done:
	case <-ctx.Done():
		// The reader still consumes and discards the reply.
		req.abandon()
		return nil, ctx.Err()
	}
	if req.err != nil {
		return nil, req.err
	}
	return req, nil
}

// slotsInUse returns the number of pipeline slots held, including those of
// callers that gave up but whose reply has not arrived yet.
func (c *Conn) slotsInUse() int { return len(c.slots) }

func (c *Conn) lostErr() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

// fail marks the Conn broken, closes the socket and fails every pending
// request. Only the first call has an effect.
func (c *Conn) fail(cause error) {
	c.mu.Lock()
	if c.err != nil {
		c.mu.Unlock()
		return
	}
	c.err = fmt.Errorf("%w: %w", ErrConnectionLost, cause)
	close(c.dead)
	for _, r := range c.pending {
		// The reader may still be inside this request's body. After
		// abandon returns it never writes to the caller's buffer again.
		r.abandon()
		r.err = c.err
		close(r.done)
	}
	c.pending = nil
	c.mu.Unlock()
	_ = c.nc.Close()

	// Callers that gave up are gone, so nobody else tells the pool that
	// this connection and its slots no longer exist.
	if c.onFree != nil {
		c.onFree()
	}
}

// head returns the oldest request in flight, or nil.
func (c *Conn) head() *request {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.pending) == 0 {
		return nil
	}
	return c.pending[0]
}

// finish completes req if it is still the head of the queue and returns its
// pipeline slot. After fail it does nothing.
func (c *Conn) finish(req *request, msg string, err error) {
	c.mu.Lock()
	if len(c.pending) == 0 || c.pending[0] != req {
		c.mu.Unlock()
		return
	}
	c.pending = c.pending[1:]
	req.msg, req.err = msg, err
	close(req.done)
	<-c.slots
	c.mu.Unlock()

	// A caller that is still waiting wakes up and releases its slot itself.
	// For one that gave up, nobody else announces that the slot is free.
	if c.onFree != nil && req.isAbandoned() {
		c.onFree()
	}
}

// readLoop is the only reader of the connection. It runs until the
// connection fails or is closed.
func (c *Conn) readLoop() {
	defer close(c.readerDone)
	for {
		// Blocks while no command is in flight; a dropped connection shows
		// up here as an error and breaks the Conn.
		code, msg, err := c.readStatus()
		if err != nil {
			c.fail(err)
			return
		}
		req := c.head()
		if req == nil {
			c.fail(fmt.Errorf("unsolicited reply %d", code))
			return
		}
		if code != req.okCode {
			// Single-line error reply such as 430 or 480; the stream
			// stays in sync.
			c.finish(req, "", &ResponseError{Code: code, Msg: msg})
			continue
		}
		if req.multiline {
			if err := c.readBody(req); err != nil {
				if errors.Is(err, ErrBodyTooLarge) {
					c.finish(req, "", err)
					// The calls behind it only lost their connection.
					err = errors.New("previous reply exceeded MaxBodySize")
				}
				c.fail(err)
				return
			}
		}
		c.finish(req, msg, nil)
	}
}

// readBody reads a multi-line data block (RFC 3977 §3.1.1) into req. It
// removes the dot-stuffing and stops at the line that holds a single ".".
// Lines of any length are handled: a line longer than the bufio buffer
// arrives in several chunks.
func (c *Conn) readBody(req *request) error {
	atLineStart := true
	total := 0
	for {
		chunk, err := c.br.ReadSlice('\n')
		if err != nil && !errors.Is(err, bufio.ErrBufferFull) {
			return fmt.Errorf("read body: %w", err)
		}
		if atLineStart {
			if string(chunk) == ".\r\n" || string(chunk) == ".\n" {
				return nil
			}
			if chunk[0] == '.' {
				chunk = chunk[1:]
			}
		}
		atLineStart = err == nil
		total += len(chunk)
		if total > MaxBodySize {
			return ErrBodyTooLarge
		}
		req.appendBody(chunk)
	}
}
