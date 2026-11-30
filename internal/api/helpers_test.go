package api

// Harness for the M2 route tests: a real store on a temporary SQLite file, a
// real engine running in a goroutine, in-process nntptest servers and NZBs
// built from random files with a fixed seed.
//
// Tests poll the store with deadlines here because the engine is
// asynchronous; the product itself must not poll (CLAUDE.md).

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/tls"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"downstream/internal/engine"
	"downstream/internal/nntp/nntptest"
	"downstream/internal/postproc"
	"downstream/internal/search"
	"downstream/internal/store"
)

const (
	// waitTimeout bounds every wait for an asynchronous engine result.
	waitTimeout = 30 * time.Second
	// stopTimeout bounds how long engine.Run may take to return.
	stopTimeout = 20 * time.Second
	pollEvery   = 10 * time.Millisecond

	nzbNamespace = "http://www.newzbin.com/DTD/2003/nzb"
)

// ---------------------------------------------------------------------------
// Environment.

// syncBuffer is an io.Writer that is safe for concurrent use; the daemon log
// of a test goes into it.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// envOpts configure newEnv.
type envOpts struct {
	// notRunning leaves the engine without Run, so every command that
	// needs the running engine returns engine.ErrNotRunning.
	notRunning bool
	// tlsConfig is engine.Deps.TLSConfig and Deps.TLSConfig of the router.
	tlsConfig *tls.Config
	// postProc is engine.Deps.PostProc. Nil keeps the M2 end of a job.
	postProc engine.PostProcessor
	// tools is Deps.Tools of the router.
	tools []postproc.ToolStatus
	// search is Deps.Search. Nil uses a fakeSearcher that the test does
	// not configure; its subscription never sends.
	search Searcher
	// httpClient is Deps.HTTPClient.
	httpClient *http.Client
	// realSearch uses a real search.Service on the env's store (with
	// httpClient) instead of opts.search, run until the test ends.
	realSearch bool
}

// testEnv is one daemon: store, engine and router.
type testEnv struct {
	st     *store.Store
	root   string
	paths  store.Paths
	logs   *syncBuffer
	eng    *engine.Engine
	router http.Handler

	runCancel context.CancelFunc
	runExited chan struct{}
	runErr    error // valid once runExited is closed
	haltOnce  sync.Once
	running   bool

	srvOnce sync.Once
	srv     *httptest.Server
	// eventsInflight counts the /api/events requests the real server is
	// serving right now.
	eventsInflight atomic.Int32
}

// newEnv opens a store with the categories "Movies" and "TV" besides
// Default, creates the engine and the router, and, unless opts.notRunning is
// set, runs the engine until the test ends. Run must return nil then.
func newEnv(t *testing.T, opts envOpts) *testEnv {
	t.Helper()
	root := t.TempDir()
	logs := &syncBuffer{}
	// Registered first, so it runs last: print the daemon log of a failed
	// test after everything stopped.
	t.Cleanup(func() {
		s := logs.String()
		// A run against the stubs fails everywhere with 501; the log adds
		// nothing then.
		if !t.Failed() || strings.Contains(s, "status=501") {
			return
		}
		if len(s) > 16<<10 {
			s = "...(truncated)\n" + s[len(s)-(16<<10):]
		}
		t.Logf("daemon log:\n%s", s)
	})

	paths := store.Paths{
		Incomplete: filepath.Join(root, "incomplete"),
		Completed:  filepath.Join(root, "complete"),
	}
	st := openStore(t, filepath.Join(root, "downstream.db"), paths)
	dataDir := filepath.Join(root, "data")

	log := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	eng := engine.New(engine.Deps{
		Store:         st,
		Logger:        log,
		DataDir:       dataDir,
		FlushInterval: 100 * time.Millisecond,
		TLSConfig:     opts.tlsConfig,
		PostProc:      opts.postProc,
	})
	ui := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "ui:"+r.URL.Path)
	})
	searcher := opts.search
	switch {
	case opts.realSearch:
		searcher = runSearch(t, search.New(search.Deps{Store: st, Logger: log, HTTPClient: opts.httpClient}))
	case searcher == nil:
		searcher = newFakeSearcher()
	}
	e := &testEnv{
		st:    st,
		root:  root,
		paths: paths,
		logs:  logs,
		eng:   eng,
		router: NewRouter(Deps{
			Logger:     log,
			APIKey:     testKey,
			UI:         ui,
			Engine:     eng,
			Store:      st,
			TLSConfig:  opts.tlsConfig,
			Tools:      opts.tools,
			Search:     searcher,
			HTTPClient: opts.httpClient,
		}),
		runExited: make(chan struct{}),
	}
	if opts.notRunning {
		return e
	}

	e.startEngine(t)
	return e
}

// startEngine runs the engine until the test ends.
func (e *testEnv) startEngine(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	e.runCancel = cancel
	e.running = true
	go func() {
		defer close(e.runExited)
		e.runErr = e.eng.Run(ctx)
	}()
	t.Cleanup(func() { e.halt(t) })
	e.waitRunning(t)
}

// runSearch runs svc until the test ends, waits until it serves calls and
// fails the test unless Run returns nil in time after cancellation.
func runSearch(t *testing.T, svc *search.Service) *search.Service {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	exited := make(chan error, 1)
	go func() { exited <- svc.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-exited:
			if err != nil {
				t.Errorf("search.Run returned %v after cancellation, want nil", err)
			}
		case <-time.After(stopTimeout):
			t.Errorf("search.Run did not return within %v after its context was cancelled", stopTimeout)
		}
	})
	// search.Service: a cheap call answers ErrNotFound instead of
	// ErrNotRunning once Run has started.
	deadline := time.Now().Add(10 * time.Second)
	for {
		_, err := svc.Snapshot(t.Context(), "no-such-search")
		if !errors.Is(err, search.ErrNotRunning) {
			return svc
		}
		if time.Now().After(deadline) {
			t.Fatal("search service did not start running within 10s")
		}
		time.Sleep(pollEvery)
	}
}

// openStore opens the database, adds the categories "Movies" and "TV" and
// stores the paths.
func openStore(t *testing.T, dbPath string, paths store.Paths) *store.Store {
	t.Helper()
	st, err := store.Open(t.Context(), dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() {
		if err := st.Close(); err != nil {
			t.Errorf("store.Close: %v", err)
		}
	})
	for _, n := range []string{"Movies", "TV"} {
		if _, err := st.CreateCategory(t.Context(), store.CategoryInput{Name: n, Folder: n}); err != nil {
			t.Fatalf("store.CreateCategory %s: %v", n, err)
		}
	}
	if err := st.SetPaths(t.Context(), paths); err != nil {
		t.Fatalf("store.SetPaths: %v", err)
	}
	return st
}

// waitRunning waits until Run has started: the engine commands stop
// returning ErrNotRunning.
func (e *testEnv) waitRunning(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		select {
		case <-e.runExited:
			t.Fatalf("engine.Run returned before the test stopped it: %v", e.runErr)
		default:
		}
		err := e.eng.ReloadServers(t.Context())
		if !errors.Is(err, engine.ErrNotRunning) {
			if err != nil {
				t.Fatalf("engine.ReloadServers while waiting for Run: %v", err)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("engine did not start running within 10s")
		}
		time.Sleep(pollEvery)
	}
}

// halt stops the engine and fails the test unless Run returns nil in time.
func (e *testEnv) halt(t *testing.T) {
	t.Helper()
	if !e.running {
		return
	}
	e.haltOnce.Do(func() {
		e.runCancel()
		select {
		case <-e.runExited:
			// engine.go Run: "returns nil" on cancellation.
			if e.runErr != nil {
				t.Errorf("engine.Run returned %v after cancellation, want nil", e.runErr)
			}
		case <-time.After(stopTimeout):
			t.Errorf("engine.Run did not return within %v after its context was cancelled", stopTimeout)
		}
	})
}

// server returns a real HTTP server for the router, for streaming
// responses. It is closed when the test ends.
func (e *testEnv) server(t *testing.T) *httptest.Server {
	t.Helper()
	e.srvOnce.Do(func() {
		e.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/events" {
				e.eventsInflight.Add(1)
				defer e.eventsInflight.Add(-1)
			}
			e.router.ServeHTTP(w, r)
		}))
		t.Cleanup(func() {
			e.srv.CloseClientConnections()
			e.srv.Close()
		})
	})
	return e.srv
}

// ---------------------------------------------------------------------------
// Requests.

// response is a recorded HTTP response.
type response struct {
	Status int
	Header http.Header
	Body   []byte
}

// serve sends req to the router. A 501 means the route is still a stub and
// fails the test at once, so a run against stubs stays quick.
func (e *testEnv) serve(t *testing.T, req *http.Request) response {
	t.Helper()
	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, req)
	res := rec.Result()
	body, err := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if err != nil {
		t.Fatalf("read response of %s %s: %v", req.Method, req.URL.Path, err)
	}
	if res.StatusCode == http.StatusNotImplemented {
		t.Fatalf("%s %s: 501 %s (the route is still a stub)", req.Method, req.URL.Path, strings.TrimSpace(string(body)))
	}
	return response{Status: res.StatusCode, Header: res.Header, Body: body}
}

// do sends a request with the API key. hdr overrides or adds headers; an
// empty value removes the header's content (X-Api-Key "" sends no key).
func (e *testEnv) do(t *testing.T, method, target string, body io.Reader, hdr map[string]string) response {
	t.Helper()
	req := httptest.NewRequest(method, target, body)
	req.Header.Set("X-Api-Key", testKey)
	for k, v := range hdr {
		if v == "" {
			req.Header.Del(k)
			continue
		}
		req.Header.Set(k, v)
	}
	return e.serve(t, req)
}

// send sends a JSON request. v is nil (no body), a string or []byte (sent
// as is, to test invalid JSON) or a value that is marshalled.
func (e *testEnv) send(t *testing.T, method, target string, v any) response {
	t.Helper()
	var body io.Reader
	switch b := v.(type) {
	case nil:
	case string:
		body = strings.NewReader(b)
	case []byte:
		body = bytes.NewReader(b)
	default:
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatalf("marshal request body: %v", err)
		}
		body = bytes.NewReader(raw)
	}
	var hdr map[string]string
	if body != nil {
		hdr = map[string]string{"Content-Type": "application/json"}
	}
	return e.do(t, method, target, body, hdr)
}

func (e *testEnv) get(t *testing.T, target string) response {
	t.Helper()
	return e.send(t, http.MethodGet, target, nil)
}

// want fails unless the response has the given status.
func (r response) want(t *testing.T, status int) response {
	t.Helper()
	if r.Status != status {
		t.Fatalf("status = %d, want %d; body: %s", r.Status, status, r.Body)
	}
	return r
}

// wantNoContent checks for 204 with an empty body.
func (r response) wantNoContent(t *testing.T) {
	t.Helper()
	r.want(t, http.StatusNoContent)
	if len(r.Body) != 0 {
		t.Errorf("204 response has a body: %q", r.Body)
	}
}

func (r response) requireJSON(t *testing.T) {
	t.Helper()
	if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type = %q, want application/json (body %q)", ct, r.Body)
	}
}

// object decodes a JSON object.
func (r response) object(t *testing.T) map[string]any {
	t.Helper()
	r.requireJSON(t)
	var m map[string]any
	if err := json.Unmarshal(r.Body, &m); err != nil || m == nil {
		t.Fatalf("body is not a JSON object: %v: %s", err, r.Body)
	}
	return m
}

// array decodes a JSON array; JSON null fails.
func (r response) array(t *testing.T) []any {
	t.Helper()
	r.requireJSON(t)
	var a []any
	if err := json.Unmarshal(r.Body, &a); err != nil || a == nil {
		t.Fatalf("body is not a JSON array (null is not an array): %v: %s", err, r.Body)
	}
	return a
}

// wantError checks the status and the {"error": "..."} body and returns the
// message.
func (r response) wantError(t *testing.T, status int) string {
	t.Helper()
	r.want(t, status)
	obj := r.object(t)
	msg, ok := obj["error"].(string)
	if !ok || msg == "" {
		t.Fatalf("body %s has no non-empty \"error\" message", r.Body)
	}
	return msg
}

// ---------------------------------------------------------------------------
// Shape checks on decoded JSON.

// assertKeys fails unless m has exactly the given keys.
func assertKeys(t *testing.T, what string, m map[string]any, keys ...string) {
	t.Helper()
	want := map[string]bool{}
	for _, k := range keys {
		want[k] = true
		if _, ok := m[k]; !ok {
			t.Errorf("%s: missing key %q (a nullable field must be null, not absent); have %v", what, k, keysOf(m))
		}
	}
	for k := range m {
		if !want[k] {
			t.Errorf("%s: unexpected key %q", what, k)
		}
	}
}

func keysOf(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func str(t *testing.T, what string, m map[string]any, key string) string {
	t.Helper()
	s, ok := m[key].(string)
	if !ok {
		t.Fatalf("%s.%s = %#v, want a string", what, key, m[key])
	}
	return s
}

func num(t *testing.T, what string, m map[string]any, key string) float64 {
	t.Helper()
	n, ok := m[key].(float64)
	if !ok {
		t.Fatalf("%s.%s = %#v, want a number", what, key, m[key])
	}
	return n
}

func list(t *testing.T, what string, m map[string]any, key string) []any {
	t.Helper()
	a, ok := m[key].([]any)
	if !ok {
		t.Fatalf("%s.%s = %#v, want an array (an empty array, not null)", what, key, m[key])
	}
	return a
}

func boolean(t *testing.T, what string, m map[string]any, key string) bool {
	t.Helper()
	b, ok := m[key].(bool)
	if !ok {
		t.Fatalf("%s.%s = %#v, want a boolean", what, key, m[key])
	}
	return b
}

// isNull reports whether key is present and JSON null.
func isNull(m map[string]any, key string) bool {
	v, ok := m[key]
	return ok && v == nil
}

func assertNull(t *testing.T, what string, m map[string]any, key string) {
	t.Helper()
	if !isNull(m, key) {
		t.Errorf("%s.%s = %#v, want null", what, key, m[key])
	}
}

// assertTimestamp checks an RFC 3339 timestamp in UTC.
func assertTimestamp(t *testing.T, what, s string) {
	t.Helper()
	if _, err := time.Parse(time.RFC3339, s); err != nil {
		t.Errorf("%s = %q, want RFC 3339: %v", what, s, err)
	}
	if !strings.HasSuffix(s, "Z") {
		t.Errorf("%s = %q, want UTC (docs/api.md: timestamps are RFC 3339 in UTC)", what, s)
	}
}

var jobKeys = []string{
	"id", "name", "category", "state", "position", "sizeBytes", "doneBytes", "speed", "etaSeconds",
	"stageProgress", "missingArticles", "totalArticles", "source", "addedAt", "pausedReason",
}

// checkJobShape checks the keys and basic types of a Job.
func checkJobShape(t *testing.T, what string, j map[string]any) {
	t.Helper()
	assertKeys(t, what, j, jobKeys...)
	if str(t, what, j, "id") == "" {
		t.Errorf("%s.id is empty", what)
	}
	str(t, what, j, "name")
	str(t, what, j, "category")
	str(t, what, j, "state")
	str(t, what, j, "source")
	for _, k := range []string{"position", "sizeBytes", "doneBytes", "speed", "missingArticles", "totalArticles"} {
		num(t, what, j, k)
	}
	assertTimestamp(t, what+".addedAt", str(t, what, j, "addedAt"))
}

// ---------------------------------------------------------------------------
// Queue helpers.

// queue returns GET /api/queue.
func (e *testEnv) queue(t *testing.T) (jobs []map[string]any, paused bool) {
	t.Helper()
	q := e.get(t, "/api/queue").want(t, http.StatusOK).object(t)
	assertKeys(t, "queue", q, "jobs", "paused", "seq")
	raw, ok := q["jobs"].([]any)
	if !ok {
		t.Fatalf("queue.jobs = %#v, want an array (empty array, not null, for an empty queue)", q["jobs"])
	}
	for i, r := range raw {
		j, ok := r.(map[string]any)
		if !ok {
			t.Fatalf("queue.jobs[%d] = %#v, want an object", i, r)
		}
		jobs = append(jobs, j)
	}
	return jobs, boolean(t, "queue", q, "paused")
}

// queueIDs returns the job ids in the order of GET /api/queue.
func (e *testEnv) queueIDs(t *testing.T) []string {
	t.Helper()
	jobs, _ := e.queue(t)
	ids := make([]string, len(jobs))
	for i, j := range jobs {
		ids[i] = str(t, "queue job", j, "id")
	}
	return ids
}

// queueJob returns the queue entry of id.
func (e *testEnv) queueJob(t *testing.T, id string) map[string]any {
	t.Helper()
	jobs, _ := e.queue(t)
	for _, j := range jobs {
		if j["id"] == id {
			return j
		}
	}
	t.Fatalf("job %s is not in the queue", id)
	return nil
}

// addJob queues an NZB through the engine, not through the API under test.
func (e *testEnv) addJob(t *testing.T, name string, data []byte, paused bool) engine.JobView {
	t.Helper()
	v, err := e.eng.AddNZB(t.Context(), engine.AddRequest{
		Name:   name,
		Data:   data,
		Paused: paused,
		Source: store.SourceUpload,
	})
	if err != nil {
		t.Fatalf("Engine.AddNZB(%s): %v", name, err)
	}
	return v
}

// addJobs queues n small NZBs called job-0.. through the engine and returns
// their ids in queue order.
func (e *testEnv) addJobs(t *testing.T, n int) []string {
	t.Helper()
	ids := make([]string, n)
	for i := range n {
		f := newTestFile(fmt.Sprintf("job-%d.bin", i), 4096, 1024, uint64(i+1))
		ids[i] = e.addJob(t, fmt.Sprintf("job-%d", i), buildNZB(t, "", f), false).ID
	}
	return ids
}

// storedJob returns the job record from the store.
func (e *testEnv) storedJob(t *testing.T, id string) store.Job {
	t.Helper()
	j, err := e.st.Job(t.Context(), id)
	if err != nil {
		t.Fatalf("store.Job(%s): %v", id, err)
	}
	return j
}

// waitJob polls the stored job until cond holds.
func (e *testEnv) waitJob(t *testing.T, id, what string, cond func(store.Job) bool) store.Job {
	t.Helper()
	deadline := time.Now().Add(waitTimeout)
	for {
		select {
		case <-e.runExited:
			t.Fatalf("engine.Run returned while waiting for %s: %v", what, e.runErr)
		default:
		}
		j := e.storedJob(t, id)
		if cond(j) {
			return j
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out after %v waiting for %s; job state %q, done %d of %d bytes, missing %d",
				waitTimeout, what, j.State, j.DoneBytes, j.SizeBytes, j.MissingArticles)
		}
		time.Sleep(pollEvery)
	}
}

// waitTerminal waits until the job completed or failed.
func (e *testEnv) waitTerminal(t *testing.T, id string) store.Job {
	t.Helper()
	return e.waitJob(t, id, "job "+id+" to complete or fail", func(j store.Job) bool {
		return j.State == store.StateCompleted || j.State == store.StateFailed
	})
}

// jobDir is <incomplete>/<job.Dir>.
func (e *testEnv) jobDir(t *testing.T, id string) string {
	t.Helper()
	j := e.storedJob(t, id)
	if j.Dir == "" {
		t.Fatalf("job %s has no Dir", id)
	}
	return filepath.Join(e.paths.Incomplete, j.Dir)
}

// ---------------------------------------------------------------------------
// Servers.

// fakeAddr is where a fake NNTP server listens.
type fakeAddr struct {
	Host string
	Port int
}

// startFake starts an nntptest server that holds every article of files when
// serve is set.
func startFake(t *testing.T, cfg nntptest.Config, serve bool, files ...testFile) fakeAddr {
	t.Helper()
	srv := nntptest.Start(t, cfg)
	if serve {
		for _, f := range files {
			srv.AddPost(f.Post)
		}
	}
	return fakeAddr{Host: srv.Host(), Port: srv.Port()}
}

// fakeServer starts a plain nntptest server that holds every article of
// files when serve is set, and stores it as an enabled server.
func (e *testEnv) fakeServer(t *testing.T, name string, serve bool, files ...testFile) store.Server {
	t.Helper()
	addr := startFake(t, nntptest.Config{}, serve, files...)
	return e.storeServer(t, store.ServerInput{
		Name:        name,
		Host:        addr.Host,
		Port:        addr.Port,
		Connections: 2,
		Enabled:     true,
	})
}

// storeServer writes a server to the store and, when the engine runs,
// tells the engine.
func (e *testEnv) storeServer(t *testing.T, in store.ServerInput) store.Server {
	t.Helper()
	s, err := e.st.CreateServer(t.Context(), in)
	if err != nil {
		t.Fatalf("store.CreateServer(%s): %v", in.Name, err)
	}
	if e.running {
		if err := e.eng.ReloadServers(t.Context()); err != nil {
			t.Fatalf("Engine.ReloadServers: %v", err)
		}
	}
	return s
}

// closedPort returns a local port nothing listens on.
func closedPort(t *testing.T) int {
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

// ---------------------------------------------------------------------------
// Files and NZBs.

// testFile is a random file posted as yEnc articles.
type testFile struct {
	Name string
	Data []byte
	Post nntptest.Post
}

// newTestFile builds a file of size pseudo-random bytes posted in parts of
// partSize bytes.
func newTestFile(name string, size, partSize int, seed uint64) testFile {
	data := testData(size, seed)
	return testFile{Name: name, Data: data, Post: nntptest.BuildPost(name, data, partSize)}
}

func testData(n int, seed uint64) []byte {
	r := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(r.Uint32())
	}
	return b
}

func (f testFile) segments() int { return len(f.Post.Articles) }

// nzbBytes is the size the NZB declares for the file: the sum of its
// segment byte counts, which BuildPost sets to the encoded article size.
func (f testFile) nzbBytes() int64 {
	var n int64
	for _, a := range f.Post.Articles {
		n += int64(len(a.Body))
	}
	return n
}

func totalSegments(files ...testFile) int {
	n := 0
	for _, f := range files {
		n += f.segments()
	}
	return n
}

func xmlEscape(s string) string {
	var b bytes.Buffer
	if err := xml.EscapeText(&b, []byte(s)); err != nil {
		panic("api tests: escape xml: " + err.Error())
	}
	return b.String()
}

// buildNZB merges the files into one NZB document, in the given order, with
// an optional <meta type="title"> value.
func buildNZB(t *testing.T, title string, files ...testFile) []byte {
	t.Helper()
	var meta [][2]string
	if title != "" {
		meta = [][2]string{{"title", title}}
	}
	return buildNZBMeta(t, meta, files...)
}

// buildNZBMeta is buildNZB with any <meta type="..."> values, in order.
func buildNZBMeta(t *testing.T, meta [][2]string, files ...testFile) []byte {
	t.Helper()
	var b bytes.Buffer
	b.WriteString(xml.Header)
	fmt.Fprintf(&b, "<nzb xmlns=%q>\n", nzbNamespace)
	if len(meta) > 0 {
		b.WriteString("<head>")
		for _, m := range meta {
			fmt.Fprintf(&b, "<meta type=%q>%s</meta>", m[0], xmlEscape(m[1]))
		}
		b.WriteString("</head>\n")
	}
	for _, f := range files {
		subject := fmt.Sprintf(`"%s" yEnc (1/%d)`, f.Name, f.segments())
		fmt.Fprintf(&b, "<file poster=\"tester@example.invalid\" date=\"1700000000\" subject=\"%s\">\n", xmlEscape(subject))
		b.WriteString("<groups><group>alt.binaries.test</group></groups>\n<segments>\n")
		for i, a := range f.Post.Articles {
			fmt.Fprintf(&b, "<segment bytes=\"%d\" number=\"%d\">%s</segment>\n", len(a.Body), i+1, xmlEscape(a.MessageID))
		}
		b.WriteString("</segments>\n</file>\n")
	}
	b.WriteString("</nzb>\n")
	return b.Bytes()
}

// smallNZB returns a one-file NZB with a unique content and the file.
func smallNZB(t *testing.T, name string, seed uint64) ([]byte, testFile) {
	t.Helper()
	f := newTestFile(name+".bin", 4096, 2048, seed)
	return buildNZB(t, "", f), f
}

func gzipped(t *testing.T, b []byte) []byte {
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
