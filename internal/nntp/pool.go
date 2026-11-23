package nntp

import (
	"context"
	"log/slog"
)

// Pool manages the connections to one server.
//
// It dials lazily, up to Config.MaxConns connections, and sends each call
// to a connection with a free pipeline slot. Connections idle for longer
// than Config.IdleTimeout are closed. Failed dials are retried with
// exponential backoff.
//
// A call that fails with ErrConnectionLost is retried on another
// connection a bounded number of times, so commands in flight on a dropped
// connection are re-queued rather than lost (nntp.md "Pipelining").
//
// ErrAuthFailed and ErrServiceUnavailable put the pool into a failed state:
// every later call returns that error until the pool is replaced.
// ErrTooManyConnections lowers the live connection limit to the number of
// connections currently open (at least one) and backs off.
type Pool struct{}

// NewPool returns a pool for one server. It does not dial; the first call
// does. The logger must never receive the password.
func NewPool(cfg Config, logger *slog.Logger) *Pool {
	return &Pool{}
}

// Body fetches an article body like Conn.Body.
func (p *Pool) Body(ctx context.Context, messageID string, buf []byte) ([]byte, error) {
	return nil, errNotImplemented
}

// Stat checks that an article exists like Conn.Stat.
func (p *Pool) Stat(ctx context.Context, messageID string) error {
	return errNotImplemented
}

// Close closes every connection and stops the pool's goroutines. Calls
// after Close return ErrPoolClosed.
func (p *Pool) Close() error {
	return errNotImplemented
}

// TestConnection dials the server, authenticates, sends DATE and QUIT. It
// backs the "Test" button in the UI.
func TestConnection(ctx context.Context, cfg Config) error {
	return errNotImplemented
}
