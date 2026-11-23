package nntp

import (
	"context"
	"time"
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
type Conn struct{}

// GroupInfo is the reply to GROUP (status 211).
type GroupInfo struct {
	Name  string
	Count int64
	Low   int64
	High  int64
}

// Dial connects to the server, reads the greeting (200 or 201) and runs
// AUTHINFO USER/PASS when credentials are configured. A greeting of 400
// returns ErrTooManyConnections, 502 returns ErrServiceUnavailable.
func Dial(ctx context.Context, cfg Config) (*Conn, error) {
	return nil, errNotImplemented
}

// Body fetches the body of an article (BODY, status 222). The dot-unstuffed
// body without the terminating line is appended to buf[:0] and returned, so
// callers can reuse buffers. Line endings are kept as CRLF.
func (c *Conn) Body(ctx context.Context, messageID string, buf []byte) ([]byte, error) {
	return nil, errNotImplemented
}

// Stat checks that an article exists without fetching it (STAT, status 223).
func (c *Conn) Stat(ctx context.Context, messageID string) error {
	return errNotImplemented
}

// Group selects a newsgroup (GROUP, status 211). Only used for diagnostics.
func (c *Conn) Group(ctx context.Context, name string) (GroupInfo, error) {
	return GroupInfo{}, errNotImplemented
}

// Date returns the server time (DATE, status 111). Used as a cheap
// keepalive and connection test.
func (c *Conn) Date(ctx context.Context) (time.Time, error) {
	return time.Time{}, errNotImplemented
}

// Close sends QUIT with a short deadline, closes the connection and waits
// for the reader goroutine to stop. Commands still in flight return
// ErrConnectionLost.
func (c *Conn) Close() error {
	return errNotImplemented
}
