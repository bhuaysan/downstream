package nntptest

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"math/big"
	"net"
	"strings"
	"sync"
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
	// LimitCode is the greeting sent to connections over MaxConns; 0 means
	// 400. Providers also use 502 for this.
	LimitCode int
	// Delay is added before every response.
	Delay time.Duration
	// RefuseLoginFrom, when > 0, refuses the RefuseLoginFrom-th and every
	// later login: an AUTHINFO PASS with the right credentials is answered
	// with RefuseLoginCode instead of 281, counted in the order the server
	// handles them, starting at 1. The connection stays open and
	// unauthenticated. Some providers refuse logins over the account's
	// connection limit this way. It needs Username or Password set.
	RefuseLoginFrom int
	// RefuseLoginCode is the status sent to refused logins; 0 means 481.
	// Use 482 to simulate the other code.
	RefuseLoginCode int
}

// Server is a running fake NNTP server. Its methods are safe for
// concurrent use.
//
// Supported commands: AUTHINFO USER/PASS, BODY, STAT, GROUP, DATE, QUIT.
// Others get 500. Commands are read ahead of the responses, so a client may
// pipeline them.
type Server struct {
	cfg      Config
	ln       net.Listener
	tlsCfg   *tls.Config // server side
	clientTL *tls.Config
	done     chan struct{}
	wg       sync.WaitGroup

	mu        sync.Mutex
	closed    bool
	articles  map[string][]byte
	conns     map[net.Conn]struct{}
	open      int
	dropNext  int
	stallNext int
	maxConns  int
	authEpoch int
	logins    int // right AUTHINFO PASS so far, for RefuseLoginFrom
	stats     Stats
}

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
	s := &Server{
		cfg:      cfg,
		maxConns: cfg.MaxConns,
		done:     make(chan struct{}),
		articles: map[string][]byte{},
		conns:    map[net.Conn]struct{}{},
		stats:    Stats{Commands: map[string]int{}},
	}
	if cfg.TLS {
		cert, pool, err := selfSignedCert()
		if err != nil {
			t.Fatalf("nntptest: create certificate: %v", err)
		}
		s.tlsCfg = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
		s.clientTL = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	}
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("nntptest: listen: %v", err)
	}
	s.ln = ln
	s.wg.Add(1)
	go s.acceptLoop()
	t.Cleanup(s.close)
	return s
}

func selfSignedCert() (tls.Certificate, *x509.CertPool, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, nil, fmt.Errorf("generate key: %w", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "nntptest"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
		IPAddresses:           []net.IP{net.IPv4(127, 0, 0, 1)},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, nil, fmt.Errorf("create certificate: %w", err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return tls.Certificate{}, nil, fmt.Errorf("parse certificate: %w", err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}, pool, nil
}

// close stops the listener, closes every connection and waits for all
// goroutines the server started.
func (s *Server) close() {
	s.mu.Lock()
	s.closed = true
	close(s.done)
	for c := range s.conns {
		_ = c.Close()
	}
	s.mu.Unlock()
	_ = s.ln.Close()
	s.wg.Wait()
}

func (s *Server) acceptLoop() {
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
		s.stats.Accepted++
		refused := s.maxConns > 0 && s.open >= s.maxConns
		if !refused {
			s.open++
			s.stats.MaxConcurrent = max(s.stats.MaxConcurrent, s.open)
		}
		s.conns[c] = struct{}{}
		s.wg.Add(1)
		s.mu.Unlock()
		go s.serve(c, refused)
	}
}

// Host returns the address the server listens on.
func (s *Server) Host() string { return "127.0.0.1" }

// Port returns the port the server listens on.
func (s *Server) Port() int {
	addr, ok := s.ln.Addr().(*net.TCPAddr)
	if !ok {
		return 0
	}
	return addr.Port
}

// ClientTLSConfig returns a client TLS config that trusts the server's
// certificate. It is nil when Config.TLS is false.
func (s *Server) ClientTLSConfig() *tls.Config {
	if s.clientTL == nil {
		return nil
	}
	return s.clientTL.Clone()
}

// AddArticle stores an article body under messageID (without angle
// brackets). The body is given unstuffed; the server dot-stuffs it and
// sends it with CRLF line endings. BODY and STAT for unknown ids get 430.
func (s *Server) AddArticle(messageID string, body []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.articles[messageID] = bytes.Clone(body)
}

// AddPost stores every article of a post.
func (s *Server) AddPost(p Post) {
	for _, a := range p.Articles {
		s.AddArticle(a.MessageID, a.Body)
	}
}

// DropNext makes the next n BODY responses stop part-way through the body,
// after which the server closes that connection.
func (s *Server) DropNext(n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dropNext = n
}

// CloseConnections closes every open connection at once.
func (s *Server) CloseConnections() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := range s.conns {
		_ = c.Close()
	}
}

// Stats returns a snapshot of the counters.
func (s *Server) Stats() Stats {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.stats
	st.Commands = make(map[string]int, len(s.stats.Commands))
	for k, v := range s.stats.Commands {
		st.Commands[k] = v
	}
	return st
}

const handshakeTimeout = 5 * time.Second

// serve runs one connection: a reader goroutine queues commands, this
// goroutine answers them in order.
func (s *Server) serve(raw net.Conn, refused bool) {
	defer s.wg.Done()
	defer func() {
		s.mu.Lock()
		delete(s.conns, raw)
		if !refused {
			s.open--
		}
		s.mu.Unlock()
		_ = raw.Close()
	}()

	c := raw
	if s.tlsCfg != nil {
		tc := tls.Server(raw, s.tlsCfg)
		_ = tc.SetDeadline(time.Now().Add(handshakeTimeout))
		if err := tc.HandshakeContext(context.Background()); err != nil {
			return
		}
		_ = tc.SetDeadline(time.Time{})
		c = tc
	}

	if refused {
		code := s.cfg.LimitCode
		if code == 0 {
			code = 400
		}
		_, _ = fmt.Fprintf(c, "%d too many connections\r\n", code)
		return
	}
	greeting := s.cfg.Greeting
	if greeting == 0 {
		greeting = 200
	}
	if _, err := fmt.Fprintf(c, "%d nntptest ready\r\n", greeting); err != nil || greeting/100 != 2 {
		return
	}

	s.mu.Lock()
	st := &connState{authed: s.cfg.Username == "" && s.cfg.Password == "", epoch: s.authEpoch}
	s.mu.Unlock()
	queue := make(chan string, 4096)
	readerDone := make(chan struct{})
	st.gone = readerDone
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer close(readerDone)
		defer close(queue)
		br := bufio.NewReader(c)
		for {
			line, err := br.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.TrimRight(line, "\r\n")
			s.noteCommand(st, line)
			select {
			case queue <- line:
			case <-s.done:
				return
			}
		}
	}()
	// Closing the conn unblocks the reader if the responder ends first.
	defer func() {
		_ = c.Close()
		<-readerDone
	}()

	for line := range queue {
		if s.cfg.Delay > 0 {
			select {
			case <-time.After(s.cfg.Delay):
			case <-s.done:
				return
			}
		}
		s.mu.Lock()
		st.pending--
		s.mu.Unlock()
		keep := s.respond(c, st, line)
		if !keep {
			return
		}
	}
}

type connState struct {
	// pending counts commands read whose response has not been started; guarded by Server.mu.
	pending int
	authed  bool
	user    string
	// epoch is the server's authEpoch when the connection started or last
	// authenticated; guarded by Server.mu.
	epoch int
	// gone is closed when the connection's reader has ended.
	gone <-chan struct{}
}

// noteCommand records a received command for the stats.
func (s *Server) noteCommand(st *connState, line string) {
	verb := strings.ToUpper(firstField(line))
	s.mu.Lock()
	defer s.mu.Unlock()
	st.pending++
	s.stats.MaxPipelined = max(s.stats.MaxPipelined, st.pending)
	if verb != "" {
		s.stats.Commands[verb]++
	}
}

func firstField(line string) string {
	f := strings.Fields(line)
	if len(f) == 0 {
		return ""
	}
	return f[0]
}

// respond answers one command and reports whether the connection stays open.
func (s *Server) respond(c net.Conn, st *connState, line string) bool {
	fields := strings.Fields(line)
	verb := ""
	if len(fields) > 0 {
		verb = strings.ToUpper(fields[0])
	}
	reply := func(format string, args ...any) bool {
		_, err := fmt.Fprintf(c, format+"\r\n", args...)
		return err == nil
	}

	s.mu.Lock()
	if st.authed && st.epoch != s.authEpoch {
		st.authed = false
		st.user = ""
	}
	s.mu.Unlock()
	if !st.authed && verb != "AUTHINFO" && verb != "QUIT" {
		return reply("480 authentication required")
	}
	switch verb {
	case "AUTHINFO":
		return s.authinfo(reply, st, fields)
	case "QUIT":
		reply("205 bye")
		return false
	case "DATE":
		return reply("111 %s", time.Now().UTC().Format("20060102150405"))
	case "GROUP":
		group := "alt.test"
		if len(fields) > 1 {
			group = fields[1]
		}
		return reply("211 0 0 0 %s", group)
	case "STAT", "BODY":
		if len(fields) < 2 {
			return reply("501 message-id required")
		}
		id := strings.TrimSuffix(strings.TrimPrefix(fields[1], "<"), ">")
		s.mu.Lock()
		body, ok := s.articles[id]
		drop, stall := false, false
		if ok && verb == "BODY" && s.stallNext > 0 {
			s.stallNext--
			stall = true
		} else if ok && verb == "BODY" && s.dropNext > 0 {
			s.dropNext--
			drop = true
		}
		s.mu.Unlock()
		if !ok {
			return reply("430 no such article")
		}
		if verb == "STAT" {
			return reply("223 0 <%s>", id)
		}
		return s.sendBody(c, st, id, body, drop, stall)
	default:
		return reply("500 unknown command")
	}
}

func (s *Server) authinfo(reply func(string, ...any) bool, st *connState, fields []string) bool {
	if len(fields) < 3 {
		return reply("501 syntax error")
	}
	switch strings.ToUpper(fields[1]) {
	case "USER":
		st.user = fields[2]
		return reply("381 password required")
	case "PASS":
		if st.user == "" {
			return reply("482 send AUTHINFO USER first")
		}
		ok := st.user == s.cfg.Username && fields[2] == s.cfg.Password
		st.user = ""
		if !ok {
			return reply("481 authentication failed")
		}
		s.mu.Lock()
		s.logins++
		if s.cfg.RefuseLoginFrom > 0 && s.logins >= s.cfg.RefuseLoginFrom {
			st.authed = false
			s.mu.Unlock()
			code := s.cfg.RefuseLoginCode
			if code == 0 {
				code = 481
			}
			return reply("%d login refused", code)
		}
		st.authed = true
		st.epoch = s.authEpoch
		s.mu.Unlock()
		return reply("281 authentication accepted")
	default:
		return reply("501 syntax error")
	}
}

// sendBody writes a 222 response with the dot-stuffed body. When drop is
// set it stops after half of the data and reports the connection as done.
func (s *Server) sendBody(c net.Conn, st *connState, id string, body []byte, drop, stall bool) bool {
	var buf bytes.Buffer
	buf.WriteString("222 0 <" + id + ">\r\n")
	for rest := body; len(rest) > 0; {
		line := rest
		if i := bytes.IndexByte(rest, '\n'); i >= 0 {
			line, rest = rest[:i], rest[i+1:]
		} else {
			rest = nil
		}
		line = bytes.TrimSuffix(line, []byte("\r"))
		if len(line) > 0 && line[0] == '.' {
			buf.WriteByte('.')
		}
		buf.Write(line)
		buf.WriteString("\r\n")
	}
	if drop || stall {
		out := buf.Bytes()
		_, _ = c.Write(out[:len(out)/2])
		if stall {
			select {
			case <-s.done:
			case <-st.gone:
			}
		}
		return false
	}
	buf.WriteString(".\r\n")
	_, err := c.Write(buf.Bytes())
	return err == nil
}

// SetMaxConns changes the connection limit for new connections; 0 means
// unlimited. Open connections are not closed.
func (s *Server) SetMaxConns(n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.maxConns = n
}

// StallNext makes the next n BODY responses stop part-way through the body
// and then send nothing more, without closing the connection, until the
// server is closed or CloseConnections is called.
func (s *Server) StallNext(n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stallNext = n
}

// ExpireAuth makes every open authenticated connection answer 480 to its
// following commands until it authenticates again, as when a provider
// expires a session. New connections are not affected.
func (s *Server) ExpireAuth() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.authEpoch++
}
