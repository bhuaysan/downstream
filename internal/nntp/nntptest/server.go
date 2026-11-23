package nntptest

import (
	"crypto/tls"
	"testing"
	"time"
)

// Config configures a fake server.
type Config struct {
	// Username and Password, when set, make the server answer 480 to every
	// command except AUTHINFO and QUIT until the client has authenticated.
	// Wrong credentials get 481.
	Username string
	Password string
	// TLS serves implicit TLS with a self-signed certificate. Clients
	// trust it through ClientTLSConfig.
	TLS bool
	// Greeting overrides the greeting status code; 0 means 200. Use 400 or
	// 502 to simulate a refused connection; the server closes the
	// connection after a non-2xx greeting.
	Greeting int
	// MaxConns limits concurrent connections; 0 means unlimited.
	// Connections over the limit get greeting 400 and are closed.
	MaxConns int
	// Delay is added before every response.
	Delay time.Duration
}

// Server is a running fake NNTP server. Its methods are safe for
// concurrent use.
//
// Supported commands: AUTHINFO USER/PASS, BODY, STAT, GROUP, DATE, QUIT.
// Others get 500. Commands are read ahead of the responses, so a client may
// pipeline them.
type Server struct{}

// Stats are counters for assertions in tests.
type Stats struct {
	// Accepted is the number of accepted connections, including refused
	// ones.
	Accepted int
	// MaxConcurrent is the highest number of connections open at once.
	MaxConcurrent int
	// MaxPipelined is the highest number of commands received on one
	// connection but not yet answered.
	MaxPipelined int
	// Commands counts received commands by upper-case verb, for example
	// "BODY".
	Commands map[string]int
}

// Start starts a server on 127.0.0.1 with a random port. It is closed by
// t.Cleanup.
func Start(t testing.TB, cfg Config) *Server {
	t.Helper()
	t.Fatal("nntptest: not implemented")
	return nil
}

// Host returns the address the server listens on.
func (s *Server) Host() string { return "" }

// Port returns the port the server listens on.
func (s *Server) Port() int { return 0 }

// ClientTLSConfig returns a client TLS config that trusts the server's
// certificate. It is nil when Config.TLS is false.
func (s *Server) ClientTLSConfig() *tls.Config { return nil }

// AddArticle stores an article body under messageID (without angle
// brackets). The body is given unstuffed; the server dot-stuffs it and
// sends it with CRLF line endings. BODY and STAT for unknown ids get 430.
func (s *Server) AddArticle(messageID string, body []byte) {}

// AddPost stores every article of a post.
func (s *Server) AddPost(p Post) {}

// DropNext makes the next n BODY responses stop part-way through the body,
// after which the server closes that connection.
func (s *Server) DropNext(n int) {}

// CloseConnections closes every open connection at once.
func (s *Server) CloseConnections() {}

// Stats returns a snapshot of the counters.
func (s *Server) Stats() Stats { return Stats{} }
