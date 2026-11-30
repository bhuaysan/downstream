package api

import (
	"bytes"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"downstream/internal/nntp/nntptest"
	"downstream/internal/store"
)

const (
	firstPW  = "hunter2-Zx9-secret"
	secondPW = "replacement-Qk7-secret"
)

var serverKeys = []string{
	"id", "name", "host", "port", "tls", "username", "hasPassword", "connections", "priority",
	"enabled", "status", "lastTestedAt", "quotaBytes", "quotaUsedBytes", "usage",
}

// validServer is a valid ServerInput body.
func validServer(mod func(m map[string]any)) map[string]any {
	m := map[string]any{
		"name":        "Eweka",
		"host":        "news.example.invalid",
		"port":        563,
		"tls":         true,
		"username":    "user",
		"password":    firstPW,
		"connections": 10,
		"priority":    0,
		"enabled":     true,
	}
	if mod != nil {
		mod(m)
	}
	return m
}

func checkServerShape(t *testing.T, what string, s map[string]any) {
	t.Helper()
	assertKeys(t, what, s, serverKeys...)
	for _, k := range []string{"id", "name", "host", "username", "status"} {
		str(t, what, s, k)
	}
	for _, k := range []string{"port", "connections", "priority", "quotaBytes", "quotaUsedBytes"} {
		num(t, what, s, k)
	}
	// docs/api.md "Settings": usage is never null.
	u, ok := s["usage"].(map[string]any)
	if !ok {
		t.Fatalf("%s.usage = %#v, want an object", what, s["usage"])
	}
	assertKeys(t, what+".usage", u, "todayBytes", "monthBytes", "totalBytes")
	for _, k := range []string{"todayBytes", "monthBytes", "totalBytes"} {
		num(t, what+".usage", u, k)
	}
	for _, k := range []string{"tls", "hasPassword", "enabled"} {
		boolean(t, what, s, k)
	}
	if !isNull(s, "lastTestedAt") {
		assertTimestamp(t, what+".lastTestedAt", str(t, what, s, "lastTestedAt"))
	}
}

// createServer sends POST /api/servers and expects 201.
func (e *testEnv) createServer(t *testing.T, body any) map[string]any {
	t.Helper()
	res := e.send(t, http.MethodPost, "/api/servers", body).want(t, http.StatusCreated)
	s := res.object(t)
	checkServerShape(t, "created server", s)
	return s
}

// listServers returns GET /api/servers.
func (e *testEnv) listServers(t *testing.T) []map[string]any {
	t.Helper()
	res := e.get(t, "/api/servers").want(t, http.StatusOK)
	raw := res.array(t)
	out := make([]map[string]any, len(raw))
	for i, r := range raw {
		s, ok := r.(map[string]any)
		if !ok {
			t.Fatalf("servers[%d] = %#v, want an object", i, r)
		}
		checkServerShape(t, fmt.Sprintf("servers[%d]", i), s)
		out[i] = s
	}
	return out
}

func assertNoSecret(t *testing.T, what string, body []byte, secrets ...string) {
	t.Helper()
	for _, s := range secrets {
		if s != "" && bytes.Contains(body, []byte(s)) {
			t.Errorf("%s contains the password %q: %s", what, s, body)
		}
	}
}

// docs/api.md "Settings": POST /api/servers returns the Server; secrets are
// write-only (Conventions).
func TestCreateServer(t *testing.T) {
	tests := []struct {
		name            string
		mod             func(m map[string]any)
		wantHasPassword bool
		wantStatus      string
		wantStoredPass  string
	}{
		{name: "full input", wantHasPassword: true, wantStatus: "untested", wantStoredPass: firstPW},
		{name: "no password field", mod: func(m map[string]any) { delete(m, "password") }, wantStatus: "untested"},
		{name: "null password", mod: func(m map[string]any) { m["password"] = nil }, wantStatus: "untested"},
		{name: "empty password", mod: func(m map[string]any) { m["password"] = "" }, wantStatus: "untested"},
		{name: "disabled", mod: func(m map[string]any) { m["enabled"] = false }, wantHasPassword: true, wantStatus: "disabled", wantStoredPass: firstPW},
		{name: "plain text port 119", mod: func(m map[string]any) { m["tls"] = false; m["port"] = 119 }, wantHasPassword: true, wantStatus: "untested", wantStoredPass: firstPW},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// No running engine: ReloadServers returns ErrNotRunning, which
			// createServer ignores (handlers.go).
			env := newEnv(t, envOpts{notRunning: true})
			in := validServer(tt.mod)
			res := env.send(t, http.MethodPost, "/api/servers", in).want(t, http.StatusCreated)
			s := res.object(t)
			checkServerShape(t, "server", s)
			assertNoSecret(t, "response", res.Body, firstPW)

			if str(t, "server", s, "id") == "" {
				t.Error("server has no id")
			}
			for _, k := range []string{"name", "host", "username"} {
				if s[k] != in[k] {
					t.Errorf("%s = %v, want %v", k, s[k], in[k])
				}
			}
			for _, k := range []string{"port", "connections", "priority"} {
				if s[k] != float64(in[k].(int)) {
					t.Errorf("%s = %v, want %v", k, s[k], in[k])
				}
			}
			for _, k := range []string{"tls", "enabled"} {
				if s[k] != in[k] {
					t.Errorf("%s = %v, want %v", k, s[k], in[k])
				}
			}
			if got := s["hasPassword"]; got != tt.wantHasPassword {
				t.Errorf("hasPassword = %v, want %v", got, tt.wantHasPassword)
			}
			if got := s["status"]; got != tt.wantStatus {
				t.Errorf("status = %v, want %s", got, tt.wantStatus)
			}
			assertNull(t, "server", s, "lastTestedAt")

			stored, err := env.st.Server(t.Context(), str(t, "server", s, "id"))
			if err != nil {
				t.Fatalf("server was not stored: %v", err)
			}
			if stored.Password != tt.wantStoredPass {
				t.Errorf("stored password = %q, want %q", stored.Password, tt.wantStoredPass)
			}
			if stored.Name != "Eweka" || stored.Port != in["port"] {
				t.Errorf("stored server = %+v", stored)
			}
		})
	}
}

// handlers.go listServers: ordered by priority; password never returned.
func TestListServers(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})

	if got := env.listServers(t); len(got) != 0 {
		t.Errorf("list of an empty store = %v, want an empty array", got)
	}

	for _, s := range []struct {
		name     string
		priority int
	}{{"Fifth", 5}, {"First", 1}, {"Third", 3}} {
		env.createServer(t, validServer(func(m map[string]any) { m["name"] = s.name; m["priority"] = s.priority }))
	}
	res := env.get(t, "/api/servers").want(t, http.StatusOK)
	assertNoSecret(t, "list", res.Body, firstPW)

	got := env.listServers(t)
	var names []string
	for _, s := range got {
		names = append(names, str(t, "server", s, "name"))
	}
	if want := "First,Third,Fifth"; strings.Join(names, ",") != want {
		t.Errorf("servers by priority = %v, want %s", names, want)
	}
}

// handlers.go updateServer: like createServer, 200; docs/api.md
// Conventions: omitting the password keeps the stored one.
func TestUpdateServerPassword(t *testing.T) {
	tests := []struct {
		name            string
		mod             func(m map[string]any)
		wantStored      string
		wantHasPassword bool
	}{
		{name: "omitted keeps the password", mod: func(m map[string]any) { delete(m, "password") }, wantStored: firstPW, wantHasPassword: true},
		{name: "null keeps the password", mod: func(m map[string]any) { m["password"] = nil }, wantStored: firstPW, wantHasPassword: true},
		{name: "given replaces the password", mod: func(m map[string]any) { m["password"] = secondPW }, wantStored: secondPW, wantHasPassword: true},
		// Decision (spec silent): an explicit empty string clears it, as
		// store.ServerInput.Password (non-nil) does.
		{name: "empty string clears the password", mod: func(m map[string]any) { m["password"] = "" }, wantStored: "", wantHasPassword: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newEnv(t, envOpts{notRunning: true})
			id := str(t, "created", env.createServer(t, validServer(nil)), "id")

			in := validServer(func(m map[string]any) {
				m["name"] = "Renamed"
				m["connections"] = 20
				tt.mod(m)
			})
			res := env.send(t, http.MethodPut, "/api/servers/"+id, in).want(t, http.StatusOK)
			s := res.object(t)
			checkServerShape(t, "updated server", s)
			assertNoSecret(t, "response", res.Body, firstPW, secondPW)

			if got := str(t, "server", s, "id"); got != id {
				t.Errorf("id = %q, want %q", got, id)
			}
			if got := str(t, "server", s, "name"); got != "Renamed" {
				t.Errorf("name = %q, want Renamed", got)
			}
			if got := num(t, "server", s, "connections"); got != 20 {
				t.Errorf("connections = %v, want 20", got)
			}
			if got := boolean(t, "server", s, "hasPassword"); got != tt.wantHasPassword {
				t.Errorf("hasPassword = %v, want %v", got, tt.wantHasPassword)
			}
			stored, err := env.st.Server(t.Context(), id)
			if err != nil {
				t.Fatalf("store.Server: %v", err)
			}
			if stored.Password != tt.wantStored || stored.Name != "Renamed" {
				t.Errorf("stored = name %q password %q, want Renamed / %q", stored.Name, stored.Password, tt.wantStored)
			}
			// The list shows the update, still without secrets.
			list := env.get(t, "/api/servers").want(t, http.StatusOK)
			assertNoSecret(t, "list", list.Body, firstPW, secondPW)
		})
	}
}

// store.UpdateServer: a changed host resets the status to untested, a
// changed name keeps it. The Server shows the stored status.
func TestUpdateServerStatus(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	id := str(t, "created", env.createServer(t, validServer(nil)), "id")
	tested := time.Date(2026, 5, 1, 10, 30, 0, 0, time.UTC)
	if err := env.st.SetServerStatus(t.Context(), id, store.ServerOK, tested); err != nil {
		t.Fatalf("store.SetServerStatus: %v", err)
	}

	s := env.listServers(t)[0]
	if s["status"] != "ok" || s["lastTestedAt"] != "2026-05-01T10:30:00Z" {
		t.Errorf("status/lastTestedAt = %v / %v, want ok / 2026-05-01T10:30:00Z", s["status"], s["lastTestedAt"])
	}

	renamed := env.send(t, http.MethodPut, "/api/servers/"+id, validServer(func(m map[string]any) { m["name"] = "Other" })).
		want(t, http.StatusOK).object(t)
	if renamed["status"] != "ok" {
		t.Errorf("status after a rename = %v, want ok (kept)", renamed["status"])
	}

	moved := env.send(t, http.MethodPut, "/api/servers/"+id, validServer(func(m map[string]any) { m["host"] = "other.example.invalid" })).
		want(t, http.StatusOK).object(t)
	if moved["status"] != "untested" {
		t.Errorf("status after a host change = %v, want untested", moved["status"])
	}
}

// dto.go serverDTO: Status is "disabled" for a disabled server, otherwise
// the stored status.
func TestServerStatusDisabled(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	id := str(t, "created", env.createServer(t, validServer(nil)), "id")
	if err := env.st.SetServerStatus(t.Context(), id, store.ServerLoginFailed, time.Now()); err != nil {
		t.Fatalf("store.SetServerStatus: %v", err)
	}

	off := env.send(t, http.MethodPut, "/api/servers/"+id, validServer(func(m map[string]any) { m["enabled"] = false })).
		want(t, http.StatusOK).object(t)
	if off["status"] != "disabled" || off["enabled"] != false {
		t.Errorf("after disabling: status %v enabled %v, want disabled / false", off["status"], off["enabled"])
	}
	if got := env.listServers(t)[0]["status"]; got != "disabled" {
		t.Errorf("list shows status %v, want disabled", got)
	}

	on := env.send(t, http.MethodPut, "/api/servers/"+id, validServer(nil)).want(t, http.StatusOK).object(t)
	if on["status"] != "login-failed" {
		t.Errorf("after enabling: status %v, want the stored login-failed", on["status"])
	}
}

// handlers.go deleteServer: 204, then it is gone. Conventions: 404 for an
// unknown id.
func TestDeleteServer(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	keep := str(t, "created", env.createServer(t, validServer(func(m map[string]any) { m["name"] = "Keep" })), "id")
	gone := str(t, "created", env.createServer(t, validServer(func(m map[string]any) { m["name"] = "Gone"; m["priority"] = 1 })), "id")

	env.send(t, http.MethodDelete, "/api/servers/"+gone, nil).wantNoContent(t)
	list := env.listServers(t)
	if len(list) != 1 || list[0]["id"] != keep {
		t.Errorf("servers after delete = %v, want only %s", list, keep)
	}
	env.send(t, http.MethodDelete, "/api/servers/"+gone, nil).wantError(t, http.StatusNotFound)
	env.send(t, http.MethodDelete, "/api/servers/never-existed", nil).wantError(t, http.StatusNotFound)
}

func TestUpdateUnknownServerIs404(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	env.send(t, http.MethodPut, "/api/servers/never-existed", validServer(nil)).wantError(t, http.StatusNotFound)
}

// serverValidationCases follow handlers.go createServer: name and host not
// empty, port 1-65535, connections 1-100, priority >= 0; 400 with a message
// naming the field.
var serverValidationCases = []struct {
	name  string
	mod   func(m map[string]any)
	field string
}{
	{"empty name", func(m map[string]any) { m["name"] = "" }, "name"},
	{"missing name", func(m map[string]any) { delete(m, "name") }, "name"},
	{"empty host", func(m map[string]any) { m["host"] = "" }, "host"},
	{"missing host", func(m map[string]any) { delete(m, "host") }, "host"},
	{"port 0", func(m map[string]any) { m["port"] = 0 }, "port"},
	{"port missing", func(m map[string]any) { delete(m, "port") }, "port"},
	{"port 65536", func(m map[string]any) { m["port"] = 65536 }, "port"},
	{"port negative", func(m map[string]any) { m["port"] = -1 }, "port"},
	{"connections 0", func(m map[string]any) { m["connections"] = 0 }, "connections"},
	{"connections missing", func(m map[string]any) { delete(m, "connections") }, "connections"},
	{"connections 101", func(m map[string]any) { m["connections"] = 101 }, "connections"},
	{"connections negative", func(m map[string]any) { m["connections"] = -3 }, "connections"},
	{"priority negative", func(m map[string]any) { m["priority"] = -1 }, "priority"},
	{"quotaBytes negative", func(m map[string]any) { m["quotaBytes"] = -1 }, "quotabytes"},
	{"quotaUsedBytes negative", func(m map[string]any) { m["quotaUsedBytes"] = -1 }, "quotausedbytes"},
}

// serverBoundaryCases are valid inputs on the edge of the ranges.
var serverBoundaryCases = []struct {
	name string
	mod  func(m map[string]any)
}{
	{"port 1", func(m map[string]any) { m["port"] = 1 }},
	{"port 65535", func(m map[string]any) { m["port"] = 65535 }},
	{"connections 1", func(m map[string]any) { m["connections"] = 1 }},
	{"connections 100", func(m map[string]any) { m["connections"] = 100 }},
	{"priority 0", func(m map[string]any) { m["priority"] = 0 }},
	{"priority 99", func(m map[string]any) { m["priority"] = 99 }},
	{"no login", func(m map[string]any) { m["username"] = ""; delete(m, "password") }},
	{"quota 0", func(m map[string]any) { m["quotaBytes"] = 0; m["quotaUsedBytes"] = 0 }},
	{"quota null", func(m map[string]any) { m["quotaBytes"] = nil; m["quotaUsedBytes"] = nil }},
	{"quota 2 TB", func(m map[string]any) { m["quotaBytes"] = int64(2_000_000_000_000) }},
	{"used above quota", func(m map[string]any) { m["quotaBytes"] = 1000; m["quotaUsedBytes"] = 1500 }},
}

// serverMalformedBodies are bodies that are not valid ServerInput JSON.
var serverMalformedBodies = []struct {
	name string
	body string
}{
	{"bad JSON", `{"name":`},
	{"empty body", ``},
	{"not an object", `[1,2]`},
	{"port is a string", `{"name":"x","host":"h","port":"563","connections":1}`},
	{"connections is a float", `{"name":"x","host":"h","port":563,"connections":1.5}`},
	{"tls is a string", `{"name":"x","host":"h","port":563,"connections":1,"tls":"yes"}`},
	{"quotaBytes is a fraction", `{"name":"x","host":"h","port":563,"connections":1,"quotaBytes":1.5}`},
	{"quotaUsedBytes is a string", `{"name":"x","host":"h","port":563,"connections":1,"quotaUsedBytes":"5"}`},
}

func TestCreateServerValidation(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	for _, tt := range serverValidationCases {
		t.Run(tt.name, func(t *testing.T) {
			msg := env.send(t, http.MethodPost, "/api/servers", validServer(tt.mod)).wantError(t, http.StatusBadRequest)
			if !strings.Contains(strings.ToLower(msg), tt.field) {
				t.Errorf("message %q does not name the field %q", msg, tt.field)
			}
		})
	}
	for _, tt := range serverMalformedBodies {
		t.Run(tt.name, func(t *testing.T) {
			env.send(t, http.MethodPost, "/api/servers", tt.body).wantError(t, http.StatusBadRequest)
		})
	}
	// Decision: an oversized body is 400 or 413 (handlers.go: 1 MiB limit).
	t.Run("body over 1 MiB", func(t *testing.T) {
		huge := validServer(func(m map[string]any) { m["name"] = strings.Repeat("a", 2<<20) })
		res := env.send(t, http.MethodPost, "/api/servers", huge)
		if res.Status != http.StatusBadRequest && res.Status != http.StatusRequestEntityTooLarge {
			t.Errorf("status = %d, want 400 or 413", res.Status)
		}
	})
	if got := env.listServers(t); len(got) != 0 {
		t.Errorf("rejected requests stored servers: %v", got)
	}

	for _, tt := range serverBoundaryCases {
		t.Run("valid "+tt.name, func(t *testing.T) {
			env.createServer(t, validServer(tt.mod))
		})
	}
}

func TestUpdateServerValidation(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	id := str(t, "created", env.createServer(t, validServer(nil)), "id")
	for _, tt := range serverValidationCases {
		t.Run(tt.name, func(t *testing.T) {
			msg := env.send(t, http.MethodPut, "/api/servers/"+id, validServer(tt.mod)).wantError(t, http.StatusBadRequest)
			if !strings.Contains(strings.ToLower(msg), tt.field) {
				t.Errorf("message %q does not name the field %q", msg, tt.field)
			}
		})
	}
	for _, tt := range serverMalformedBodies {
		t.Run(tt.name, func(t *testing.T) {
			env.send(t, http.MethodPut, "/api/servers/"+id, tt.body).wantError(t, http.StatusBadRequest)
		})
	}
	for _, tt := range serverBoundaryCases {
		t.Run("valid "+tt.name, func(t *testing.T) {
			env.send(t, http.MethodPut, "/api/servers/"+id, validServer(tt.mod)).want(t, http.StatusOK)
		})
	}
}

// ---------------------------------------------------------------------------
// The engine learns about server changes (Engine.ReloadServers).

// handlers.go createServer: "stores it, calls Engine.ReloadServers". A job
// that was waiting for a server starts downloading and completes.
func TestCreateServerStartsDownloads(t *testing.T) {
	env := newEnv(t, envOpts{})
	f := newTestFile("wait.bin", 12000, 3000, 31)
	id := env.addJob(t, "Waiting", buildNZB(t, "", f), false).ID

	// The server record is created through the API under test.
	fake := startFake(t, nntptest.Config{}, true, f)
	s := env.createServer(t, validServer(func(m map[string]any) {
		m["name"] = "Via API"
		m["host"] = fake.Host
		m["port"] = fake.Port
		m["tls"] = false
		m["username"] = ""
		delete(m, "password")
	}))

	if got := env.waitTerminal(t, id); got.State != "completed" {
		t.Fatalf("job ended %q (%s), want completed", got.State, got.FailureReason)
	}
	// The status bar no longer warns about a missing server.
	for _, w := range list(t, "status", env.status(t), "warnings") {
		if wm, ok := w.(map[string]any); ok && wm["kind"] == "no-server" {
			t.Errorf("status still warns no-server after creating server %v", s["id"])
		}
	}
}

// handlers.go updateServer: ReloadServers after the change, so a corrected
// port takes effect without a restart.
func TestUpdateServerStartsDownloads(t *testing.T) {
	env := newEnv(t, envOpts{})
	f := newTestFile("wait.bin", 12000, 3000, 32)
	id := env.addJob(t, "Waiting", buildNZB(t, "", f), false).ID
	fake := startFake(t, nntptest.Config{}, true, f)

	// First the server points at a port nothing listens on.
	s := env.createServer(t, validServer(func(m map[string]any) {
		m["host"] = fake.Host
		m["port"] = closedPort(t)
		m["tls"] = false
		m["username"] = ""
		delete(m, "password")
	}))
	time.Sleep(200 * time.Millisecond)
	if got := env.storedJob(t, id).State; got == "completed" {
		t.Fatal("job completed through a server on a closed port")
	}

	env.send(t, http.MethodPut, "/api/servers/"+str(t, "server", s, "id"), validServer(func(m map[string]any) {
		m["host"] = fake.Host
		m["port"] = fake.Port
		m["tls"] = false
		m["username"] = ""
		delete(m, "password")
	})).want(t, http.StatusOK)

	if got := env.waitTerminal(t, id); got.State != "completed" {
		t.Fatalf("job ended %q (%s), want completed", got.State, got.FailureReason)
	}
}

// handlers.go deleteServer and updateServer (disable): the engine is told, so
// the status bar warns about a missing server again.
func TestDeleteAndDisableServerReachTheEngine(t *testing.T) {
	hasNoServer := func(t *testing.T, env *testEnv) bool {
		t.Helper()
		for _, w := range list(t, "status", env.status(t), "warnings") {
			if wm, ok := w.(map[string]any); ok && wm["kind"] == "no-server" {
				return true
			}
		}
		return false
	}
	env := newEnv(t, envOpts{})
	if !hasNoServer(t, env) {
		t.Fatal("fresh daemon without servers does not warn no-server")
	}

	body := validServer(func(m map[string]any) { m["host"] = "127.0.0.1"; m["port"] = closedPort(t); m["tls"] = false })
	id := str(t, "server", env.createServer(t, body), "id")
	if hasNoServer(t, env) {
		t.Error("still no-server after creating an enabled server")
	}

	body["enabled"] = false
	env.send(t, http.MethodPut, "/api/servers/"+id, body).want(t, http.StatusOK)
	if !hasNoServer(t, env) {
		t.Error("no no-server warning after disabling the only server")
	}

	body["enabled"] = true
	env.send(t, http.MethodPut, "/api/servers/"+id, body).want(t, http.StatusOK)
	if hasNoServer(t, env) {
		t.Error("still no-server after enabling the server again")
	}

	env.send(t, http.MethodDelete, "/api/servers/"+id, nil).wantNoContent(t)
	if !hasNoServer(t, env) {
		t.Error("no no-server warning after deleting the only server")
	}
}
