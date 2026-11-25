package engine_test

// Harness for the end-to-end tests of the exported Engine API: a real store
// on a temporary SQLite file, in-process nntptest servers and NZBs built
// from random files with a fixed seed.
//
// Tests poll the store and the engine with deadlines here; the product
// itself must not poll (CLAUDE.md "Frontend conventions" / doc.go).

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"downstream/internal/engine"
	"downstream/internal/nntp/nntptest"
	"downstream/internal/store"
)

const (
	// e2eWaitTimeout bounds every wait for a download to finish.
	e2eWaitTimeout = 30 * time.Second
	// e2eStopTimeout bounds how long Run may take to return after cancel.
	e2eStopTimeout = 20 * time.Second
	// e2eNotRunningGrace bounds how long a command may answer
	// ErrNotRunning right after Run was started in its goroutine.
	e2eNotRunningGrace = 5 * time.Second
	e2ePoll            = 10 * time.Millisecond
	// e2eFlushInterval keeps resume checkpoints frequent in tests.
	e2eFlushInterval = 100 * time.Millisecond
	e2eNamespace     = "http://www.newzbin.com/DTD/2003/nzb"
)

// ---------------------------------------------------------------------------
// Environment: store, paths, logger.

type e2eEnv struct {
	st      *store.Store
	root    string
	dataDir string
	paths   store.Paths
	log     *slog.Logger
	// tlsServers are the TLS fakes that engines of this env must trust.
	tlsServers []*nntptest.Server
}

// e2eNewEnv opens a store in a temp dir and stores incomplete and complete
// paths under it. The incomplete dir is not created: the engine must create
// it (a fresh install has none).
func e2eNewEnv(t *testing.T) *e2eEnv {
	t.Helper()
	root := t.TempDir()
	lw := &e2eLogWriter{t: t}
	// Registered first, so it runs last: no t.Log after the test ended.
	t.Cleanup(lw.close)

	st, err := store.Open(t.Context(), e2eDBPath(root))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() {
		if err := st.Close(); err != nil {
			t.Errorf("store.Close: %v", err)
		}
	})
	env := &e2eEnv{
		st:      st,
		root:    root,
		dataDir: filepath.Join(root, "data"),
		paths: store.Paths{
			Incomplete: filepath.Join(root, "incomplete"),
			Completed:  filepath.Join(root, "complete"),
		},
		log: slog.New(slog.NewTextHandler(lw, &slog.HandlerOptions{Level: slog.LevelInfo})),
	}
	if err := os.MkdirAll(env.dataDir, 0o750); err != nil {
		t.Fatalf("create data dir: %v", err)
	}
	env.savePaths(t)
	return env
}

// e2eDBPath is the store file of an env rooted at root.
func e2eDBPath(root string) string { return filepath.Join(root, "downstream.db") }

// rawExec runs SQL on the env's database file through a second
// connection, to set up states the store API cannot produce (corrupt rows,
// failing triggers). The "sqlite" driver is registered by package store.
func (env *e2eEnv) rawExec(t *testing.T, query string, args ...any) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+e2eDBPath(env.root)+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("open raw database: %v", err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.ExecContext(context.Background(), query, args...); err != nil {
		t.Fatalf("raw SQL %q: %v", query, err)
	}
}

func (env *e2eEnv) savePaths(t *testing.T) {
	t.Helper()
	if err := env.st.SetPaths(t.Context(), env.paths); err != nil {
		t.Fatalf("store.SetPaths: %v", err)
	}
}

// enableWatch creates a watch folder and stores it. Call before Run.
func (env *e2eEnv) enableWatch(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(env.root, "watch")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatalf("create watch dir: %v", err)
	}
	env.paths.Watch = dir
	env.savePaths(t)
	return dir
}

// e2eLogWriter sends engine logs to t.Log until the test ends.
type e2eLogWriter struct {
	mu   sync.Mutex
	t    *testing.T
	done bool
}

func (w *e2eLogWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.done {
		w.t.Log(strings.TrimRight(string(p), "\n"))
	}
	return len(p), nil
}

func (w *e2eLogWriter) close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.done = true
}

// ---------------------------------------------------------------------------
// Engine lifecycle.

// newEngine returns an engine on the env's store. mod may change the deps.
func (env *e2eEnv) newEngine(mod func(*engine.Deps)) *engine.Engine {
	d := engine.Deps{
		Store:         env.st,
		Logger:        env.log,
		DataDir:       env.dataDir,
		FlushInterval: e2eFlushInterval,
	}
	if len(env.tlsServers) > 0 {
		d.TLSConfig = e2eTrust(env.tlsServers...)
	}
	if mod != nil {
		mod(&d)
	}
	return engine.New(d)
}

// start creates an engine and runs it.
func (env *e2eEnv) start(t *testing.T) *e2eRun {
	t.Helper()
	return e2eRunEngine(t, env.newEngine(nil))
}

// e2eRun is an engine whose Run is executing in its own goroutine.
type e2eRun struct {
	eng     *engine.Engine
	cancel  context.CancelFunc
	exited  chan struct{}
	err     error // Run's result, valid once exited is closed
	stopped bool
}

// e2eRunEngine starts eng.Run in a goroutine. The run is stopped by
// t.Cleanup when the test did not stop it.
func e2eRunEngine(t *testing.T, eng *engine.Engine) *e2eRun {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	r := &e2eRun{eng: eng, cancel: cancel, exited: make(chan struct{})}
	go func() {
		defer close(r.exited)
		r.err = eng.Run(ctx)
	}()
	t.Cleanup(func() {
		if msg := r.halt(); msg != "" {
			t.Error(msg)
		}
	})
	return r
}

// waitRunning waits until Run has started: commands that need a running
// engine no longer return ErrNotRunning. e2eRunEngine does not wait, so a
// test that calls a command which does nothing without a running engine
// (CategoriesChanged) waits first.
func (r *e2eRun) waitRunning(t *testing.T) {
	t.Helper()
	e2eWait(t, r, 10*time.Second, "engine running", func() (bool, string) {
		err := r.eng.PauseJob(t.Context(), "no-such-job")
		if errors.Is(err, engine.ErrNotRunning) {
			return false, "not running yet"
		}
		return true, ""
	})
}

// halt cancels Run and waits for it; it returns a failure message or "".
func (r *e2eRun) halt() string {
	if r.stopped {
		return ""
	}
	r.stopped = true
	r.cancel()
	select {
	case <-r.exited:
	case <-time.After(e2eStopTimeout):
		return fmt.Sprintf("engine.Run did not return within %v after its context was cancelled", e2eStopTimeout)
	}
	if r.err != nil {
		// engine.go Run: "returns nil" on cancellation.
		return fmt.Sprintf("engine.Run returned %v after cancellation, want nil", r.err)
	}
	return ""
}

// stop cancels Run and fails the test unless Run returns nil in time.
func (r *e2eRun) stop(t *testing.T) {
	t.Helper()
	if msg := r.halt(); msg != "" {
		t.Fatal(msg)
	}
}

// check fails at once when Run returned although nobody stopped it, so a
// stub or a startup error fails fast instead of running into timeouts.
func (r *e2eRun) check(t *testing.T) {
	t.Helper()
	if r == nil || r.stopped {
		return
	}
	select {
	case <-r.exited:
		t.Fatalf("engine.Run returned before it was stopped: %v", r.err)
	default:
	}
}

// e2eDo runs a command and retries it while it returns ErrNotRunning, for
// at most e2eNotRunningGrace: Run is started in a goroutine and may not be
// ready yet when the test sends its first command.
func e2eDo(t *testing.T, r *e2eRun, f func() error) error {
	t.Helper()
	deadline := time.Now().Add(e2eNotRunningGrace)
	for {
		err := f()
		if !errors.Is(err, engine.ErrNotRunning) || time.Now().After(deadline) {
			return err
		}
		r.check(t)
		time.Sleep(e2ePoll)
	}
}

// e2eMust is e2eDo that fails the test on an error.
func e2eMust(t *testing.T, r *e2eRun, what string, f func() error) {
	t.Helper()
	if err := e2eDo(t, r, f); err != nil {
		t.Fatalf("%s: %v", what, err)
	}
}

// e2eAdd queues an NZB; it works before and during Run.
func e2eAdd(t *testing.T, eng *engine.Engine, req engine.AddRequest) engine.JobView {
	t.Helper()
	if req.Source == "" {
		req.Source = store.SourceUpload
	}
	v, err := eng.AddNZB(t.Context(), req)
	if err != nil {
		t.Fatalf("AddNZB(name %q): %v", req.Name, err)
	}
	if v.ID == "" {
		t.Fatalf("AddNZB(name %q) returned a job without an id", req.Name)
	}
	return v
}

// e2eDetail returns Engine.Job for id.
func e2eDetail(t *testing.T, r *e2eRun, id string) engine.JobDetailView {
	t.Helper()
	var d engine.JobDetailView
	e2eMust(t, r, "Engine.Job("+id+")", func() error {
		var err error
		d, err = r.eng.Job(t.Context(), id)
		return err
	})
	return d
}

// e2eQueue returns Engine.Queue.
func e2eQueue(t *testing.T, r *e2eRun) engine.QueueView {
	t.Helper()
	var q engine.QueueView
	e2eMust(t, r, "Engine.Queue", func() error {
		var err error
		q, err = r.eng.Queue(t.Context())
		return err
	})
	return q
}

// ---------------------------------------------------------------------------
// Waiting.

// e2eWait polls cond until it holds. It fails with what and the last state
// cond described on timeout, and at once when Run ended by itself.
func e2eWait(t *testing.T, r *e2eRun, timeout time.Duration, what string, cond func() (bool, string)) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		r.check(t)
		ok, last := cond()
		if ok {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out after %v waiting for %s; last seen: %s", timeout, what, last)
		}
		time.Sleep(e2ePoll)
	}
}

func e2eTerminal(s store.JobState) bool {
	return s == store.StateCompleted || s == store.StateFailed
}

// job returns the stored job.
func (env *e2eEnv) job(t *testing.T, id string) store.Job {
	t.Helper()
	j, err := env.st.Job(context.Background(), id)
	if err != nil {
		t.Fatalf("store.Job(%s): %v", id, err)
	}
	return j
}

// waitState waits until the stored job has state want. It fails at once
// when the job ends in another final state.
func (env *e2eEnv) waitState(t *testing.T, r *e2eRun, id string, want store.JobState, timeout time.Duration) store.Job {
	t.Helper()
	var job store.Job
	e2eWait(t, r, timeout, fmt.Sprintf("job %s to reach state %q", id, want), func() (bool, string) {
		job = env.job(t, id)
		if job.State == want {
			if !e2eTerminal(want) {
				return true, ""
			}
			// The store shows the end of a job (FinishJob) before the
			// engine has saved its last stage row and left the queue;
			// wait for that too, so a test reads the finished job.
			q, err := r.eng.Queue(t.Context())
			if err != nil {
				return false, fmt.Sprintf("engine queue: %v", err)
			}
			if slices.ContainsFunc(q.Jobs, func(v engine.JobView) bool { return v.ID == id }) {
				return false, "state " + string(job.State) + " in the store, still in the engine queue"
			}
			return true, ""
		}
		if e2eTerminal(job.State) {
			t.Fatalf("job %s ended %q (reason %q, missing %d of %d articles), want %q",
				id, job.State, job.FailureReason, job.MissingArticles, job.TotalArticles, want)
		}
		return false, fmt.Sprintf("state %q, done %d of %d bytes, missing %d", job.State, job.DoneBytes, job.SizeBytes, job.MissingArticles)
	})
	return job
}

// waitCompleted waits for the job to complete.
func (env *e2eEnv) waitCompleted(t *testing.T, r *e2eRun, id string) store.Job {
	t.Helper()
	return env.waitState(t, r, id, store.StateCompleted, e2eWaitTimeout)
}

// e2eBodies is the number of BODY commands a fake server received.
func e2eBodies(srv *nntptest.Server) int {
	return srv.Stats().Commands["BODY"]
}

// e2eWaitBodies waits until srv received at least n BODY commands.
func e2eWaitBodies(t *testing.T, r *e2eRun, srv *nntptest.Server, n int) int {
	t.Helper()
	got := 0
	e2eWait(t, r, e2eWaitTimeout, fmt.Sprintf("at least %d BODY commands", n), func() (bool, string) {
		got = e2eBodies(srv)
		return got >= n, fmt.Sprintf("%d BODY commands", got)
	})
	return got
}

// e2eWaitStable waits until the BODY count of srv has not changed for
// window and returns it. window must exceed pipeline depth × server Delay,
// so the responses to commands already sent have arrived.
func e2eWaitStable(t *testing.T, r *e2eRun, srv *nntptest.Server, window time.Duration) int {
	t.Helper()
	last, since := e2eBodies(srv), time.Now()
	e2eWait(t, r, e2eWaitTimeout, fmt.Sprintf("the BODY count to stay unchanged for %v", window), func() (bool, string) {
		n := e2eBodies(srv)
		if n != last {
			last, since = n, time.Now()
		}
		return time.Since(since) >= window, fmt.Sprintf("%d BODY commands", n)
	})
	return last
}

// ---------------------------------------------------------------------------
// Files, posts and NZBs.

// e2eFile is a random file posted as yEnc articles.
type e2eFile struct {
	Name string
	Data []byte
	Post nntptest.Post
}

// e2eNewFile builds a file of size random bytes (fixed seed) posted in
// parts of partSize bytes.
func e2eNewFile(name string, size, partSize int, seed uint64) e2eFile {
	data := e2eData(size, seed)
	return e2eFile{Name: name, Data: data, Post: nntptest.BuildPost(name, data, partSize)}
}

// e2eData returns n deterministic pseudo-random bytes.
func e2eData(n int, seed uint64) []byte {
	var s [32]byte
	binary.LittleEndian.PutUint64(s[:], seed)
	binary.LittleEndian.PutUint64(s[8:], ^seed)
	buf := make([]byte, n)
	_, _ = rand.NewChaCha8(s).Read(buf)
	return buf
}

func (f e2eFile) segments() int { return len(f.Post.Articles) }

// nzbBytes is nzb.File.Bytes() for the file: BuildPost uses the encoded
// article length as segment bytes.
func (f e2eFile) nzbBytes() int64 {
	var n int64
	for _, a := range f.Post.Articles {
		n += int64(len(a.Body))
	}
	return n
}

// article returns article i (0-based segment index).
func (f e2eFile) article(i int) nntptest.Article { return f.Post.Articles[i] }

func e2eSegments(files ...e2eFile) int {
	n := 0
	for _, f := range files {
		n += f.segments()
	}
	return n
}

func e2eNZBBytes(files ...e2eFile) int64 {
	var n int64
	for _, f := range files {
		n += f.nzbBytes()
	}
	return n
}

type e2eXMLNZB struct {
	XMLName xml.Name     `xml:"nzb"`
	Xmlns   string       `xml:"xmlns,attr,omitempty"`
	Head    *e2eXMLHead  `xml:"head"`
	Files   []e2eXMLFile `xml:"file"`
}

type e2eXMLHead struct {
	Meta []e2eXMLMeta `xml:"meta"`
}

type e2eXMLMeta struct {
	Type  string `xml:"type,attr"`
	Value string `xml:",chardata"`
}

type e2eXMLFile struct {
	Poster   string          `xml:"poster,attr"`
	Date     string          `xml:"date,attr"`
	Subject  string          `xml:"subject,attr"`
	Groups   []string        `xml:"groups>group"`
	Segments []e2eXMLSegment `xml:"segments>segment"`
}

type e2eXMLSegment struct {
	// Bytes 0 leaves the attribute out.
	Bytes  int64  `xml:"bytes,attr,omitempty"`
	Number int    `xml:"number,attr"`
	ID     string `xml:",chardata"`
}

// e2eNZB merges the single-file NZBs of the posts into one document, in
// the given order, with an optional title meta.
func e2eNZB(t *testing.T, title string, files ...e2eFile) []byte {
	t.Helper()
	return e2eNZBEdited(t, title, nil, files...)
}

// e2eNZBEdited is e2eNZB with edit applied to the segment list of each
// file (index i in files); edit may drop segments or clear Bytes. A nil
// edit keeps the lists.
func e2eNZBEdited(t *testing.T, title string, edit func(i int, segs []e2eXMLSegment) []e2eXMLSegment, files ...e2eFile) []byte {
	t.Helper()
	doc := e2eXMLNZB{Xmlns: e2eNamespace}
	if title != "" {
		doc.Head = &e2eXMLHead{Meta: []e2eXMLMeta{{Type: "title", Value: title}}}
	}
	for i, f := range files {
		var one e2eXMLNZB
		if err := xml.Unmarshal(f.Post.NZB, &one); err != nil {
			t.Fatalf("parse NZB of %s: %v", f.Name, err)
		}
		if len(one.Files) != 1 {
			t.Fatalf("NZB of %s has %d files, want 1", f.Name, len(one.Files))
		}
		if edit != nil {
			one.Files[0].Segments = edit(i, one.Files[0].Segments)
		}
		doc.Files = append(doc.Files, one.Files...)
	}
	out, err := xml.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatalf("marshal NZB: %v", err)
	}
	return append([]byte(xml.Header), out...)
}

func e2eGzip(t *testing.T, b []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(b); err != nil {
		t.Fatalf("gzip: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("gzip: %v", err)
	}
	return buf.Bytes()
}

// ---------------------------------------------------------------------------
// Servers.

// e2eFakeServer starts an nntptest server that holds every article of
// files.
func e2eFakeServer(t *testing.T, cfg nntptest.Config, files ...e2eFile) *nntptest.Server {
	t.Helper()
	srv := nntptest.Start(t, cfg)
	for _, f := range files {
		srv.AddPost(f.Post)
	}
	return srv
}

// addServer stores an enabled plain-text server pointing at srv.
func (env *e2eEnv) addServer(t *testing.T, srv *nntptest.Server, name string, priority, conns int) store.Server {
	t.Helper()
	return env.addServerInput(t, store.ServerInput{
		Name:        name,
		Host:        srv.Host(),
		Port:        srv.Port(),
		Connections: conns,
		Priority:    priority,
		Enabled:     true,
	})
}

func (env *e2eEnv) addServerInput(t *testing.T, in store.ServerInput) store.Server {
	t.Helper()
	s, err := env.st.CreateServer(t.Context(), in)
	if err != nil {
		t.Fatalf("store.CreateServer(%s): %v", in.Name, err)
	}
	return s
}

// addTLSServer stores an enabled TLS server pointing at srv with the given
// login and makes engines created afterwards trust srv's certificate. It
// also returns the input, for store.UpdateServer.
func (env *e2eEnv) addTLSServer(t *testing.T, srv *nntptest.Server, name string, priority, conns int, user, pass string) (store.Server, store.ServerInput) {
	t.Helper()
	if srv.ClientTLSConfig() == nil {
		t.Fatalf("server %s is not a TLS fake", name)
	}
	env.tlsServers = append(env.tlsServers, srv)
	in := store.ServerInput{
		Name:        name,
		Host:        srv.Host(),
		Port:        srv.Port(),
		TLS:         true,
		Username:    user,
		Password:    &pass,
		Connections: conns,
		Priority:    priority,
		Enabled:     true,
	}
	return env.addServerInput(t, in), in
}

// e2eTrust returns a base client TLS config (engine.Deps.TLSConfig) that
// trusts the self-signed certificates of the given nntptest servers. Each
// fake has its own certificate and an x509.CertPool cannot be listed or
// merged, so with several servers VerifyConnection checks the chain and the
// host name against each server's pool in turn.
func e2eTrust(servers ...*nntptest.Server) *tls.Config {
	if len(servers) == 1 {
		return servers[0].ClientTLSConfig()
	}
	var pools []*x509.CertPool
	for _, s := range servers {
		pools = append(pools, s.ClientTLSConfig().RootCAs)
	}
	return &tls.Config{
		MinVersion: tls.VersionTLS12,
		// The standard verification is replaced by VerifyConnection, which
		// does the same checks against every pool.
		InsecureSkipVerify: true,
		VerifyConnection: func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return errors.New("e2e: server sent no certificate")
			}
			inter := x509.NewCertPool()
			for _, c := range cs.PeerCertificates[1:] {
				inter.AddCert(c)
			}
			err := errors.New("e2e: no certificate pool")
			for _, p := range pools {
				opts := x509.VerifyOptions{Roots: p, Intermediates: inter, DNSName: cs.ServerName}
				if _, err = cs.PeerCertificates[0].Verify(opts); err == nil {
					return nil
				}
			}
			return fmt.Errorf("e2e: verify nntptest certificate: %w", err)
		},
	}
}

// e2eProxy forwards TCP connections to a switchable nntptest server, so a
// stored server definition can point at a fake that rejects the login and
// later at one that accepts it. TLS passes through untouched.
type e2eProxy struct {
	ln     net.Listener
	wg     sync.WaitGroup
	mu     sync.Mutex
	target *nntptest.Server
	conns  map[net.Conn]struct{}
}

// e2eStartProxy listens on 127.0.0.1 and forwards to target. It is closed
// by t.Cleanup, which also waits for its goroutines.
func e2eStartProxy(t *testing.T, target *nntptest.Server) *e2eProxy {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("proxy listen: %v", err)
	}
	p := &e2eProxy{ln: ln, target: target, conns: map[net.Conn]struct{}{}}
	p.wg.Add(1)
	go p.accept()
	t.Cleanup(func() {
		_ = ln.Close()
		p.mu.Lock()
		for c := range p.conns {
			_ = c.Close()
		}
		p.mu.Unlock()
		p.wg.Wait()
	})
	return p
}

func (p *e2eProxy) port() int {
	addr, ok := p.ln.Addr().(*net.TCPAddr)
	if !ok {
		return 0
	}
	return addr.Port
}

// setTarget makes new connections go to srv.
func (p *e2eProxy) setTarget(srv *nntptest.Server) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.target = srv
}

func (p *e2eProxy) track(c net.Conn, add bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if add {
		p.conns[c] = struct{}{}
	} else {
		delete(p.conns, c)
	}
}

func (p *e2eProxy) accept() {
	defer p.wg.Done()
	for {
		in, err := p.ln.Accept()
		if err != nil {
			return
		}
		p.mu.Lock()
		target := p.target
		p.mu.Unlock()
		out, err := (&net.Dialer{}).DialContext(context.Background(), "tcp", fmt.Sprintf("%s:%d", target.Host(), target.Port()))
		if err != nil {
			_ = in.Close()
			continue
		}
		p.track(in, true)
		p.track(out, true)
		var once sync.Once
		closeBoth := func() {
			once.Do(func() {
				_ = in.Close()
				_ = out.Close()
				p.track(in, false)
				p.track(out, false)
			})
		}
		p.wg.Add(2)
		go func() { defer p.wg.Done(); defer closeBoth(); _, _ = io.Copy(out, in) }()
		go func() { defer p.wg.Done(); defer closeBoth(); _, _ = io.Copy(in, out) }()
	}
}

// e2eClosedPort returns a local port nothing listens on.
func e2eClosedPort(t *testing.T) int {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("listener address %v is not TCP", ln.Addr())
	}
	if err := ln.Close(); err != nil {
		t.Fatalf("close listener: %v", err)
	}
	return addr.Port
}

// e2eHasWarning reports whether the status carries a warning of kind for
// serverID ("" matches any server).
func e2eHasWarning(s engine.StatusView, kind engine.WarningKind, serverID string) bool {
	return slices.ContainsFunc(s.Warnings, func(w engine.Warning) bool {
		return w.Kind == kind && (serverID == "" || w.ServerID == serverID)
	})
}

// ---------------------------------------------------------------------------
// Disk and resume state.

// jobDir is <incomplete>/<job.Dir>.
func (env *e2eEnv) jobDir(t *testing.T, id string) string {
	t.Helper()
	j := env.job(t, id)
	if j.Dir == "" {
		t.Fatalf("job %s has no Dir", id)
	}
	return filepath.Join(env.paths.Incomplete, j.Dir)
}

func (env *e2eEnv) filePath(t *testing.T, id, name string) string {
	t.Helper()
	return filepath.Join(env.jobDir(t, id), name)
}

// assertFile compares the SHA-256 of the downloaded file with the original.
func (env *e2eEnv) assertFile(t *testing.T, id string, f e2eFile) {
	t.Helper()
	path := env.filePath(t, id, f.Name)
	got, err := os.ReadFile(path)
	if err != nil {
		t.Errorf("read downloaded %s: %v", f.Name, err)
		return
	}
	if sha256.Sum256(got) == sha256.Sum256(f.Data) {
		return
	}
	diff := 0
	for diff < len(got) && diff < len(f.Data) && got[diff] == f.Data[diff] {
		diff++
	}
	t.Errorf("%s: SHA-256 differs from the original: %d bytes on disk, want %d; first difference at offset %d",
		f.Name, len(got), len(f.Data), diff)
}

// assertAbsent fails when the job directory holds a file called name.
func (env *e2eEnv) assertAbsent(t *testing.T, id, name string) {
	t.Helper()
	if _, err := os.Stat(env.filePath(t, id, name)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("%s: stat error %v, want the file to be absent (never downloaded)", name, err)
	}
}

func (env *e2eEnv) jobFiles(t *testing.T, id string) []store.JobFile {
	t.Helper()
	files, err := env.st.JobFiles(context.Background(), id)
	if err != nil {
		t.Fatalf("store.JobFiles(%s): %v", id, err)
	}
	return files
}

// doneBits counts the done bits of every file of a job.
func (env *e2eEnv) doneBits(t *testing.T, id string) int {
	t.Helper()
	n := 0
	for _, f := range env.jobFiles(t, id) {
		n += f.Done.Count()
	}
	return n
}

// ---------------------------------------------------------------------------
// Events.

// e2eEvents collects the events of one subscription in a goroutine that
// ends when the channel is closed.
type e2eEvents struct {
	mu     sync.Mutex
	list   []engine.Event
	closed bool
	done   chan struct{}
	unsub  func()
}

// e2eSubscribe subscribes and collects. hook, when set, runs in the
// collecting goroutine for every event before it is recorded; it may call
// t.Errorf but not t.Fatal.
func e2eSubscribe(t *testing.T, eng *engine.Engine, hook func(engine.Event)) *e2eEvents {
	t.Helper()
	ch, unsub := eng.Subscribe()
	if ch == nil {
		t.Fatal("Subscribe returned a nil channel")
	}
	e := &e2eEvents{done: make(chan struct{}), unsub: unsub}
	go func() {
		defer close(e.done)
		for ev := range ch {
			if hook != nil {
				hook(ev)
			}
			e.mu.Lock()
			e.list = append(e.list, ev)
			e.mu.Unlock()
		}
		e.mu.Lock()
		e.closed = true
		e.mu.Unlock()
	}()
	t.Cleanup(func() {
		// Subscribe: the returned function ends the subscription and
		// closes the channel; it must also be safe after Run returned.
		e.unsub()
		select {
		case <-e.done:
		case <-time.After(5 * time.Second):
			t.Error("event channel not closed within 5s after the unsubscribe function was called")
		}
	})
	return e
}

func (e *e2eEvents) snapshot() []engine.Event {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.list)
}

func (e *e2eEvents) isClosed() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.closed
}

// waitFor waits for an event that matches pred and returns it.
func (e *e2eEvents) waitFor(t *testing.T, r *e2eRun, what string, pred func(engine.Event) bool) engine.Event {
	t.Helper()
	var found engine.Event
	e2eWait(t, r, 10*time.Second, "event "+what, func() (bool, string) {
		list := e.snapshot()
		for _, ev := range list {
			if pred(ev) {
				found = ev
				return true, ""
			}
		}
		return false, fmt.Sprintf("%d events, channel closed %v", len(list), e.isClosed())
	})
	return found
}

// count returns how many recorded events match pred.
func (e *e2eEvents) count(pred func(engine.Event) bool) int {
	n := 0
	for _, ev := range e.snapshot() {
		if pred(ev) {
			n++
		}
	}
	return n
}

// e2eJobUpdated matches job.updated for id; state "" matches any state.
func e2eJobUpdated(id string, state store.JobState) func(engine.Event) bool {
	return func(ev engine.Event) bool {
		if ev.Type != engine.EventJobUpdated {
			return false
		}
		v, ok := ev.Data.(engine.JobView)
		return ok && v.ID == id && (state == "" || v.State == state)
	}
}

// e2eJobRemoved matches job.removed for id.
func e2eJobRemoved(id string) func(engine.Event) bool {
	return func(ev engine.Event) bool {
		if ev.Type != engine.EventJobRemoved {
			return false
		}
		v, ok := ev.Data.(engine.JobRemoved)
		return ok && v.ID == id
	}
}

// e2eHistoryAdded matches history.added for id with status.
func e2eHistoryAdded(id string, status store.JobState) func(engine.Event) bool {
	return func(ev engine.Event) bool {
		if ev.Type != engine.EventHistoryAdded {
			return false
		}
		v, ok := ev.Data.(store.HistoryEntry)
		return ok && v.JobID == id && v.Status == status
	}
}

// e2eQueuePaused matches queue.paused with the given flag.
func e2eQueuePaused(paused bool) func(engine.Event) bool {
	return func(ev engine.Event) bool {
		if ev.Type != engine.EventQueuePaused {
			return false
		}
		v, ok := ev.Data.(engine.QueuePaused)
		return ok && v.Paused == paused
	}
}

// ---------------------------------------------------------------------------
// Goroutines.

// e2eEngineGoroutines returns the stacks of goroutines that run code of
// package engine or package nntp (pools, connections). The test's own
// goroutines are in package engine_test and nntptest's in nntp/nntptest,
// so neither matches.
func e2eEngineGoroutines() []string {
	buf := make([]byte, 1<<20)
	for {
		n := runtime.Stack(buf, true)
		if n < len(buf) {
			buf = buf[:n]
			break
		}
		buf = make([]byte, 2*len(buf))
	}
	var out []string
	for _, g := range strings.Split(string(buf), "\n\n") {
		if strings.Contains(g, "downstream/internal/engine.") || strings.Contains(g, "downstream/internal/nntp.") {
			out = append(out, g)
		}
	}
	return out
}
