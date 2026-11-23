package nntp

import (
	"crypto/tls"
	"time"
)

// MaxBodySize caps the size of one article body after dot-unstuffing.
const MaxBodySize = 32 << 20

// Defaults used when the matching Config field is zero.
const (
	DefaultMaxConns      = 10
	DefaultPipelineDepth = 4
	DefaultIdleTimeout   = 30 * time.Second
	DefaultReadTimeout   = 60 * time.Second
)

// Config describes one news server.
type Config struct {
	Host string
	Port int
	// TLS enables implicit TLS: the handshake happens before the greeting
	// (RFC 8143), as on port 563.
	TLS bool
	// TLSConfig overrides the client TLS settings. Nil uses the defaults
	// with ServerName set to Host. Tests use it to trust nntptest's cert.
	TLSConfig *tls.Config
	// Username and Password enable AUTHINFO USER/PASS. Empty Username
	// means no authentication.
	Username string
	Password string
	// AllowInsecureAuth permits AUTHINFO on a connection without TLS.
	AllowInsecureAuth bool
	// MaxConns is the connection limit for this server.
	MaxConns int
	// PipelineDepth is the number of commands in flight per connection.
	PipelineDepth int
	// IdleTimeout closes pooled connections that were unused this long.
	// Providers drop idle connections after about 60 s without notice.
	IdleTimeout time.Duration
	// ReadTimeout fails a connection with ErrConnectionLost when at least
	// one command is in flight and no bytes arrive for this long, so a
	// server that stalls mid-response cannot hang a download.
	ReadTimeout time.Duration
}
