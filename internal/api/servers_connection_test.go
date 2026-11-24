package api

import (
	"cmp"
	"net/http"
	"strings"
	"testing"

	"downstream/internal/nntp/nntptest"
)

const (
	testUser      = "news-user"
	testPassword  = "Correct-Zx9-pw"
	wrongPassword = "Wrong-Qk7-pw"
)

// connCase is one connection test against a fake NNTP server.
type connCase struct {
	name string
	cfg  nntptest.Config
	// trust makes Deps.TLSConfig trust the fake's certificate.
	trust bool
	// tls, user and pass are what the tested server input says.
	tls  bool
	user string
	pass string
	// closedPort tests a port nothing listens on instead of the fake.
	closedPort bool
	// connections is the connection count the server input asks for; 0
	// means 4.
	connections int

	wantOK bool
	// wantConns and wantMsg are the connections and the message of a
	// passing test (docs/api.md "Settings": the test opens the configured
	// number of connections and reports how many opened).
	wantConns int
	wantMsg   string
	wantErr   string
	// wantStored is the status the saved server shows afterwards; "" means
	// the contract does not say.
	wantStored string
}

// docs/api.md "Settings" and handlers.go testServer: error codes
// "unreachable", "tls", "login-rejected", "too-many-connections"; a test that
// runs and fails is still 200.
var connCases = []connCase{
	{
		name: "tls with correct login", cfg: nntptest.Config{TLS: true, Username: testUser, Password: testPassword},
		trust: true, tls: true, user: testUser, pass: testPassword, connections: 3,
		wantOK: true, wantConns: 3, wantMsg: "Connected and logged in with 3 connections.", wantStored: "ok",
	},
	{
		// The fake allows two connections; three are configured. The test
		// still passes, with the number that opened.
		name: "tls server limited to 2 of 3", cfg: nntptest.Config{TLS: true, Username: testUser, Password: testPassword, MaxConns: 2},
		trust: true, tls: true, user: testUser, pass: testPassword, connections: 3,
		wantOK: true, wantConns: 2, wantMsg: "Connected and logged in, but only 2 of 3 connections opened.", wantStored: "ok",
	},
	{
		name: "plain server limited to 3 of 5", cfg: nntptest.Config{MaxConns: 3},
		connections: 5,
		wantOK:      true, wantConns: 3, wantMsg: "Connected and logged in, but only 3 of 5 connections opened.", wantStored: "ok",
	},
	{
		name: "plain without login", cfg: nntptest.Config{},
		connections: 8,
		wantOK:      true, wantConns: 8, wantMsg: "Connected and logged in with 8 connections.", wantStored: "ok",
	},
	{
		name: "wrong password", cfg: nntptest.Config{TLS: true, Username: testUser, Password: testPassword},
		trust: true, tls: true, user: testUser, pass: wrongPassword,
		wantErr: "login-rejected", wantStored: "login-failed",
	},
	{
		name: "wrong username", cfg: nntptest.Config{TLS: true, Username: testUser, Password: testPassword},
		trust: true, tls: true, user: "somebody-else", pass: testPassword,
		wantErr: "login-rejected", wantStored: "login-failed",
	},
	{
		// nntp.ErrInsecureAuth: credentials on a connection without TLS are
		// never sent; handlers.go maps it to login-rejected.
		name: "login on a plain connection", cfg: nntptest.Config{Username: testUser, Password: testPassword},
		user: testUser, pass: testPassword,
		wantErr: "login-rejected",
	},
	{
		name: "closed port", closedPort: true,
		wantErr: "unreachable", wantStored: "unreachable",
	},
	{
		// nntp.ErrTooManyConnections: greeting 400.
		name: "greeting 400", cfg: nntptest.Config{Greeting: 400},
		wantErr: "too-many-connections",
	},
	{
		// "everything else" is unreachable: nntp.ErrServiceUnavailable
		// (greeting 502) is not one of the named errors. Decision.
		name: "greeting 502", cfg: nntptest.Config{Greeting: 502},
		wantErr: "unreachable",
	},
	{
		name: "certificate not trusted", cfg: nntptest.Config{TLS: true},
		tls:     true,
		wantErr: "tls",
	},
}

// setup prepares the fake and returns the server input for it and the env.
func (c connCase) setup(t *testing.T) (*testEnv, map[string]any) {
	t.Helper()
	host, port := "127.0.0.1", 0
	var opts envOpts
	opts.notRunning = true
	if c.closedPort {
		port = closedPort(t)
	} else {
		srv := nntptest.Start(t, c.cfg)
		host, port = srv.Host(), srv.Port()
		if c.trust {
			opts.tlsConfig = srv.ClientTLSConfig()
		}
	}
	env := newEnv(t, opts)
	input := map[string]any{
		"name":        "Fake",
		"host":        host,
		"port":        port,
		"tls":         c.tls,
		"username":    c.user,
		"connections": cmp.Or(c.connections, 4),
		"priority":    0,
		"enabled":     true,
	}
	if c.pass != "" {
		input["password"] = c.pass
	}
	return env, input
}

// checkResult checks a ServerTestResult body against the case.
func (c connCase) checkResult(t *testing.T, res response) {
	t.Helper()
	r := res.want(t, http.StatusOK).object(t)
	assertKeys(t, "ServerTestResult", r, "ok", "connections", "error", "message")
	assertNoSecret(t, "test result", res.Body, c.pass, testPassword, wrongPassword)

	if got := boolean(t, "result", r, "ok"); got != c.wantOK {
		t.Errorf("ok = %v, want %v (error %v, message %v)", got, c.wantOK, r["error"], r["message"])
	}
	msg := str(t, "result", r, "message")
	if c.wantOK {
		// docs/api.md: connections is the number of connections that
		// opened; the message says how many.
		if got := num(t, "result", r, "connections"); got != float64(c.wantConns) {
			t.Errorf("connections = %v, want %d", got, c.wantConns)
		}
		if msg != c.wantMsg {
			t.Errorf("message = %q, want %q", msg, c.wantMsg)
		}
		assertNull(t, "result", r, "error")
		return
	}
	assertNull(t, "result", r, "connections")
	if got := str(t, "result", r, "error"); got != c.wantErr {
		t.Errorf("error = %q, want %q (message %q)", got, c.wantErr, msg)
	}
	if msg == "" {
		t.Error("message is empty, want plain language for the UI")
	}
}

// storedStatus returns the status GET /api/servers shows for the only server.
func storedStatus(t *testing.T, env *testEnv) map[string]any {
	t.Helper()
	list := env.listServers(t)
	if len(list) != 1 {
		t.Fatalf("got %d servers, want 1", len(list))
	}
	return list[0]
}

// POST /api/servers/{id}/test runs against the stored server and saves the
// status with the test time.
func TestTestSavedServer(t *testing.T) {
	for _, c := range connCases {
		t.Run(c.name, func(t *testing.T) {
			env, input := c.setup(t)
			id := str(t, "created", env.createServer(t, input), "id")

			c.checkResult(t, env.send(t, http.MethodPost, "/api/servers/"+id+"/test", nil))

			s := storedStatus(t, env)
			if c.wantStored != "" {
				if got := s["status"]; got != c.wantStored {
					t.Errorf("stored status = %v, want %s", got, c.wantStored)
				}
				if isNull(s, "lastTestedAt") {
					t.Error("lastTestedAt is null after a test")
				}
			}
			assertNoSecret(t, "server list", env.get(t, "/api/servers").Body, c.pass)
		})
	}
}

// POST /api/servers/test tests an unsaved input the same way and stores
// nothing.
func TestTestUnsavedServer(t *testing.T) {
	for _, c := range connCases {
		t.Run(c.name, func(t *testing.T) {
			env, input := c.setup(t)

			c.checkResult(t, env.send(t, http.MethodPost, "/api/servers/test", input))

			if got := env.listServers(t); len(got) != 0 {
				t.Errorf("an unsaved test stored servers: %v", got)
			}
		})
	}
}

// handlers.go testServer: an unknown id is 404 (Conventions); the test itself
// could not run.
func TestTestUnknownServerIs404(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	env.send(t, http.MethodPost, "/api/servers/never-existed/test", nil).wantError(t, http.StatusNotFound)
}

// handlers.go testServerInput: "validates it like createServer"; an invalid
// input is 400 and no connection is made.
func TestTestUnsavedServerValidation(t *testing.T) {
	// A server that would answer, to see that it is never contacted.
	srv := nntptest.Start(t, nntptest.Config{})
	env := newEnv(t, envOpts{notRunning: true})
	for _, tt := range serverValidationCases {
		t.Run(tt.name, func(t *testing.T) {
			in := validServer(func(m map[string]any) {
				m["host"] = srv.Host()
				m["port"] = srv.Port()
				m["tls"] = false
				m["username"] = ""
				delete(m, "password")
				tt.mod(m)
			})
			msg := env.send(t, http.MethodPost, "/api/servers/test", in).wantError(t, http.StatusBadRequest)
			if !strings.Contains(strings.ToLower(msg), tt.field) {
				t.Errorf("message %q does not name the field %q", msg, tt.field)
			}
		})
	}
	for _, tt := range serverMalformedBodies {
		t.Run(tt.name, func(t *testing.T) {
			env.send(t, http.MethodPost, "/api/servers/test", tt.body).wantError(t, http.StatusBadRequest)
		})
	}
	if n := srv.Stats().Accepted; n != 0 {
		t.Errorf("the fake server accepted %d connections for invalid inputs, want 0", n)
	}
}

// handlers.go testServer: "calls ReloadServers when the status changed". With
// a running engine the call must succeed and not disturb it.
func TestTestSavedServerWithRunningEngine(t *testing.T) {
	srv := nntptest.Start(t, nntptest.Config{})
	env := newEnv(t, envOpts{})
	id := str(t, "created", env.createServer(t, validServer(func(m map[string]any) {
		m["host"] = srv.Host()
		m["port"] = srv.Port()
		m["tls"] = false
		m["username"] = ""
		delete(m, "password")
	})), "id")

	// validServer asks for 10 connections; the fake has no limit.
	c := connCase{wantOK: true, wantConns: 10, wantMsg: "Connected and logged in with 10 connections."}
	c.checkResult(t, env.send(t, http.MethodPost, "/api/servers/"+id+"/test", nil))
	if got := storedStatus(t, env)["status"]; got != "ok" {
		t.Errorf("stored status = %v, want ok", got)
	}
}
