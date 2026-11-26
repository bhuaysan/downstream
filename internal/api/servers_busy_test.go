package api

import (
	"bufio"
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"downstream/internal/nntp/nntptest"
	"downstream/internal/store"
)

const (
	// msgSavedServerBusy is the message of a saved-server test that hits the
	// connection limit (M5 T10): the engine itself may hold every connection,
	// so the user is not told to close other news readers.
	msgSavedServerBusy = "The server allows no more connections right now. Downstream or another news reader is using them, so this test could not open its own."
	// msgUnsavedServerBusy is the unchanged message of an unsaved-server test
	// that hits the connection limit.
	msgUnsavedServerBusy = "The server has no free connection for this account. Close other news readers and try again."

	// busyLimit is the connection limit of the fake and the connection
	// count of the server under test.
	busyLimit = 2
)

// occupySlots opens n raw TCP connections to the fake and keeps each one
// that got the 200 greeting, so the fake's connection limit is reached. This
// stands in for the engine holding every connection of the account. A
// connection that got 400 is retried: the fake frees the slot of a closed
// connection asynchronously, so a slot of an earlier test may still count
// for a moment. The connections are closed when the test ends.
func occupySlots(t *testing.T, host string, port, n int) {
	t.Helper()
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	deadline := time.Now().Add(10 * time.Second)
	for held := 0; held < n; {
		var d net.Dialer
		c, err := d.DialContext(t.Context(), "tcp", addr)
		if err != nil {
			t.Fatalf("dial fake %s: %v", addr, err)
		}
		if err := c.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
			_ = c.Close()
			t.Fatalf("set read deadline: %v", err)
		}
		line, err := bufio.NewReader(c).ReadString('\n')
		if err != nil {
			_ = c.Close()
			t.Fatalf("read greeting from fake %s: %v", addr, err)
		}
		if strings.HasPrefix(line, "200") {
			if err := c.SetReadDeadline(time.Time{}); err != nil {
				_ = c.Close()
				t.Fatalf("clear read deadline: %v", err)
			}
			t.Cleanup(func() { _ = c.Close() })
			held++
			continue
		}
		_ = c.Close()
		if time.Now().After(deadline) {
			t.Fatalf("could not occupy slot %d of %d within 10s; last greeting %q", held+1, n, strings.TrimSpace(line))
		}
		time.Sleep(pollEvery)
	}
}

// busyFake starts a plain fake that allows busyLimit connections.
func busyFake(t *testing.T) *nntptest.Server {
	t.Helper()
	return nntptest.Start(t, nntptest.Config{MaxConns: busyLimit})
}

// busyServerInput is a plain server without login on the fake with
// busyLimit connections.
func busyServerInput(srv *nntptest.Server) map[string]any {
	return validServer(func(m map[string]any) {
		m["name"] = "Busy"
		m["host"] = srv.Host()
		m["port"] = srv.Port()
		m["tls"] = false
		m["username"] = ""
		m["connections"] = busyLimit
		delete(m, "password")
	})
}

// checkBusyResult checks a ServerTestResult that hit the connection limit.
func checkBusyResult(t *testing.T, res response, wantMsg string) {
	t.Helper()
	r := res.want(t, http.StatusOK).object(t)
	assertKeys(t, "ServerTestResult", r, "ok", "connections", "error", "message")
	if boolean(t, "result", r, "ok") {
		t.Errorf("ok = true with every connection taken, want false (body %s)", res.Body)
	}
	assertNull(t, "result", r, "connections")
	if got := str(t, "result", r, "error"); got != errCodeTooManyConns {
		t.Errorf("error = %q, want %q", got, errCodeTooManyConns)
	}
	if got := str(t, "result", r, "message"); got != wantMsg {
		t.Errorf("message = %q,\nwant      %q", got, wantMsg)
	}
}

// M5 T10: a test of a saved server that fails with too-many-connections
// (nntp.ErrTooManyConnections, greeting 400) says nothing about the server:
// the engine may be the one holding every connection. The handler answers
// 200 with ok=false, error "too-many-connections", connections null and
// msgSavedServerBusy, and saves nothing: status and lastTestedAt stay as they
// were, whatever they were.
func TestTestSavedServerBusyKeepsStatus(t *testing.T) {
	presetAt := time.Date(2026, 11, 20, 8, 30, 0, 0, time.UTC)
	tests := []struct {
		name string
		// prepare brings the saved server into its state before the busy
		// test, with the slots still free.
		prepare    func(t *testing.T, env *testEnv, id string)
		wantStatus string
		// wantTested is whether lastTestedAt is set before (and after).
		wantTested bool
	}{
		{
			// The first test passes while the fake is free, then the engine
			// takes every connection.
			name: "ok from an earlier passing test",
			prepare: func(t *testing.T, env *testEnv, id string) {
				t.Helper()
				c := connCase{wantOK: true, wantConns: busyLimit, wantMsg: "Connected and logged in with 2 connections."}
				c.checkResult(t, env.send(t, http.MethodPost, "/api/servers/"+id+"/test", nil))
			},
			wantStatus: "ok",
			wantTested: true,
		},
		{
			// Never tested: status stays "untested" and lastTestedAt null.
			name:       "never tested",
			prepare:    func(*testing.T, *testEnv, string) {},
			wantStatus: "untested",
		},
		{
			// A status that is not ok is not overwritten either, neither
			// with unreachable nor with ok.
			name: "login-failed from an earlier test",
			prepare: func(t *testing.T, env *testEnv, id string) {
				t.Helper()
				if err := env.st.SetServerStatus(t.Context(), id, store.ServerLoginFailed, presetAt); err != nil {
					t.Fatalf("store.SetServerStatus: %v", err)
				}
			},
			wantStatus: "login-failed",
			wantTested: true,
		},
		{
			name: "unreachable from an earlier test",
			prepare: func(t *testing.T, env *testEnv, id string) {
				t.Helper()
				if err := env.st.SetServerStatus(t.Context(), id, store.ServerUnreachable, presetAt); err != nil {
					t.Fatalf("store.SetServerStatus: %v", err)
				}
			},
			wantStatus: "unreachable",
			wantTested: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := busyFake(t)
			env := newEnv(t, envOpts{notRunning: true})
			id := str(t, "created", env.createServer(t, busyServerInput(srv)), "id")

			tt.prepare(t, env, id)
			before := storedStatus(t, env)
			if got := before["status"]; got != tt.wantStatus {
				t.Fatalf("status before the busy test = %v, want %s", got, tt.wantStatus)
			}
			if tested := !isNull(before, "lastTestedAt"); tested != tt.wantTested {
				t.Fatalf("lastTestedAt before the busy test = %v, want set: %v", before["lastTestedAt"], tt.wantTested)
			}

			// The API shows lastTestedAt to the second; the store keeps the
			// full time, so a status saved again within the same second is
			// still seen there.
			storedBefore, err := env.st.Server(t.Context(), id)
			if err != nil {
				t.Fatalf("store.Server: %v", err)
			}

			occupySlots(t, srv.Host(), srv.Port(), busyLimit)

			checkBusyResult(t, env.send(t, http.MethodPost, "/api/servers/"+id+"/test", nil), msgSavedServerBusy)

			after := storedStatus(t, env)
			if got := after["status"]; got != before["status"] {
				t.Errorf("status after the busy test = %v, want it unchanged at %v", got, before["status"])
			}
			if got, want := after["lastTestedAt"], before["lastTestedAt"]; got != want {
				t.Errorf("lastTestedAt after the busy test = %v, want it unchanged at %v", got, want)
			}
			storedAfter, err := env.st.Server(t.Context(), id)
			if err != nil {
				t.Fatalf("store.Server: %v", err)
			}
			if storedAfter.Status != storedBefore.Status || !storedAfter.LastTestedAt.Equal(storedBefore.LastTestedAt) {
				t.Errorf("stored status after the busy test = %s at %v, want it unchanged at %s at %v",
					storedAfter.Status, storedAfter.LastTestedAt, storedBefore.Status, storedBefore.LastTestedAt)
			}
		})
	}
}

// The unsaved test POST /api/servers/test keeps its message for
// too-many-connections: there is no engine pool for an unsaved server, so
// another news reader holds the connections. It stores nothing.
func TestTestUnsavedServerBusyMessage(t *testing.T) {
	srv := busyFake(t)
	env := newEnv(t, envOpts{notRunning: true})
	occupySlots(t, srv.Host(), srv.Port(), busyLimit)

	checkBusyResult(t, env.send(t, http.MethodPost, "/api/servers/test", busyServerInput(srv)), msgUnsavedServerBusy)

	if got := env.listServers(t); len(got) != 0 {
		t.Errorf("an unsaved test stored servers: %v", got)
	}
}
