package nntptest_test

import (
	"net"
	"testing"
	"time"

	"downstream/internal/nntp/nntptest"
)

// waitForGreeting dials srv until a connection gets a greeting with the given
// code and returns that connection. The server notices closed connections
// asynchronously, so a free slot can take a moment to show up.
func waitForGreeting(t testing.TB, srv *nntptest.Server, code string) *rawClient {
	t.Helper()
	var got *rawClient
	waitFor(t, 3*time.Second, "a connection with greeting "+code, func() bool {
		c, err := net.DialTimeout("tcp", addr(srv), time.Second)
		if err != nil {
			return false
		}
		rc := newRawClient(t, c)
		line, err := rc.readLine()
		if err == nil && hasCode(line, code) {
			got = rc
			return true
		}
		_ = c.Close()
		return false
	})
	return got
}

// readUntilStall reads body lines of an in-flight BODY response (after the
// 222 line) until the server goes quiet. It requires that the read ends by
// the short deadline, not by EOF or by the terminator, and returns the number
// of body lines received.
func readUntilStall(t testing.TB, c *rawClient) int {
	t.Helper()
	if err := c.c.SetReadDeadline(time.Now().Add(300 * time.Millisecond)); err != nil {
		t.Fatalf("set read deadline: %v", err)
	}
	lines := 0
	for {
		line, err := c.readLine()
		if err != nil {
			if !isTimeout(err) {
				t.Fatalf("stalled response ended with %v after %d lines, want the connection to stay open and silent", err, lines)
			}
			return lines
		}
		if line == "." {
			t.Fatalf("received the terminator after %d lines of a response that should have stalled", lines)
		}
		lines++
	}
}

func TestLimitCode(t *testing.T) {
	tests := []struct {
		name      string
		limitCode int
		want      string
	}{
		// server.go: "LimitCode ... 0 means 400".
		{name: "zero keeps 400", limitCode: 0, want: "400"},
		{name: "explicit 400", limitCode: 400, want: "400"},
		// server.go: "Providers also use 502 for this."
		{name: "502", limitCode: 502, want: "502"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := nntptest.Start(t, nntptest.Config{MaxConns: 1, LimitCode: tt.limitCode})
			c1 := dialRaw(t, srv)
			c1.expect("200")

			// "Connections over the limit get greeting <LimitCode> and are closed."
			c2 := dialRaw(t, srv)
			c2.expect(tt.want)
			c2.expectClosed()

			// The accepted connection is unaffected.
			c1.request("DATE", "111")
		})
	}

	t.Run("does not change the Greeting option", func(t *testing.T) {
		// Greeting applies to connections within the limit; LimitCode only
		// to those over it.
		srv := nntptest.Start(t, nntptest.Config{MaxConns: 1, Greeting: 201, LimitCode: 502})
		c1 := dialRaw(t, srv)
		c1.expect("201")
		c2 := dialRaw(t, srv)
		c2.expect("502")
		c2.expectClosed()
	})
}

func TestSetMaxConns(t *testing.T) {
	t.Run("lowering refuses new connections and keeps open ones", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{MaxConns: 3})
		c1 := dialRaw(t, srv)
		c1.expect("200")
		c2 := dialRaw(t, srv)
		c2.expect("200")

		srv.SetMaxConns(1)

		// server.go: "Open connections are not closed." Two are open, one
		// is allowed, so a new one is refused.
		c3 := dialRaw(t, srv)
		c3.expect("400")
		c3.expectClosed()
		c1.request("DATE", "111")
		c2.request("DATE", "111")

		// Once both are gone the single slot is free again, and only one.
		_ = c1.c.Close()
		_ = c2.c.Close()
		c4 := waitForGreeting(t, srv, "200")
		c5 := dialRaw(t, srv)
		c5.expect("400")
		c5.expectClosed()
		c4.request("DATE", "111")
	})

	t.Run("raising accepts new connections", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{MaxConns: 1})
		c1 := dialRaw(t, srv)
		c1.expect("200")
		c2 := dialRaw(t, srv)
		c2.expect("400")
		c2.expectClosed()

		srv.SetMaxConns(3)

		c3 := dialRaw(t, srv)
		c3.expect("200")
		c4 := dialRaw(t, srv)
		c4.expect("200")
		c5 := dialRaw(t, srv)
		c5.expect("400")
		c5.expectClosed()
		for _, c := range []*rawClient{c1, c3, c4} {
			c.request("DATE", "111")
		}
		if got := srv.Stats().MaxConcurrent; got != 3 {
			t.Errorf("MaxConcurrent = %d, want 3", got)
		}
	})

	t.Run("zero means unlimited", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{MaxConns: 1})
		c1 := dialRaw(t, srv)
		c1.expect("200")
		srv.SetMaxConns(0)
		for range 5 {
			dialRaw(t, srv).expect("200")
		}
	})

	t.Run("refusal uses LimitCode", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{MaxConns: 2, LimitCode: 502})
		dialRaw(t, srv).expect("200")
		dialRaw(t, srv).expect("200")
		srv.SetMaxConns(1)
		c := dialRaw(t, srv)
		c.expect("502")
		c.expectClosed()
	})
}

func TestStallNext(t *testing.T) {
	const lines = 3000
	big := crlfBody("stall", lines)

	t.Run("status line and part of the body, then silence", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{})
		srv.AddArticle("big@x", big)
		srv.StallNext(1)

		c := dialRaw(t, srv)
		c.expect("200")
		c.send("BODY <big@x>")
		// server.go: "stop part-way through the body and then send nothing
		// more": the 222 line and some data arrive.
		c.expect("222")
		got := readUntilStall(t, c)
		if got == 0 || got >= lines {
			t.Errorf("received %d of %d body lines before the stall, want some but not all", got, lines)
		}

		// "without closing the connection": still no EOF a while later.
		if err := c.c.SetReadDeadline(time.Now().Add(200 * time.Millisecond)); err != nil {
			t.Fatal(err)
		}
		if _, err := c.r.ReadByte(); !isTimeout(err) {
			t.Fatalf("read on stalled connection = %v, want a timeout (connection open and silent)", err)
		}

		// Another connection is served normally; only the next BODY stalls.
		c2 := dialRaw(t, srv)
		c2.expect("200")
		c2.send("BODY <big@x>")
		c2.expect("222")
		if lines2 := len(c2.readBlock()); lines2 != lines {
			t.Errorf("second response has %d lines, want %d", lines2, lines)
		}
		c2.request("DATE", "111")

		// "until the server is closed or CloseConnections is called".
		srv.CloseConnections()
		if err := c.c.SetReadDeadline(time.Now().Add(ioTimeout)); err != nil {
			t.Fatal(err)
		}
		for {
			if _, err := c.readLine(); err != nil {
				if isTimeout(err) {
					t.Fatalf("stalled connection still open after CloseConnections: %v", err)
				}
				break
			}
		}
	})

	t.Run("only the next n responses stall", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{})
		srv.AddArticle("big@x", big)
		srv.StallNext(2)
		for i := range 2 {
			c := dialRaw(t, srv)
			c.expect("200")
			c.send("BODY <big@x>")
			c.expect("222")
			if got := readUntilStall(t, c); got >= lines {
				t.Fatalf("response %d was not cut (%d lines)", i, got)
			}
		}
		c := dialRaw(t, srv)
		c.expect("200")
		c.send("BODY <big@x>")
		c.expect("222")
		if got := len(c.readBlock()); got != lines {
			t.Errorf("third response has %d lines, want %d", got, lines)
		}
	})

	t.Run("STAT is not affected", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{})
		srv.AddArticle("big@x", big)
		srv.StallNext(1)
		c := dialRaw(t, srv)
		c.expect("200")
		// Like DropNext, StallNext counts BODY responses only.
		c.request("STAT <big@x>", "223")
		c.request("DATE", "111")
	})
}

func TestExpireAuth(t *testing.T) {
	const user, pass = "alice", "hunter2"
	newServer := func(t *testing.T) *nntptest.Server {
		srv := nntptest.Start(t, nntptest.Config{Username: user, Password: pass})
		srv.AddArticle("a@x", []byte("hello\r\n"))
		return srv
	}
	login := func(c *rawClient) {
		c.t.Helper()
		c.request("AUTHINFO USER "+user, "381")
		c.request("AUTHINFO PASS "+pass, "281")
	}
	body := func(c *rawClient) {
		c.t.Helper()
		c.send("BODY <a@x>")
		c.expect("222")
		if got := c.readBlock(); len(got) != 1 || got[0] != "hello" {
			c.t.Errorf("body = %q, want [hello]", got)
		}
	}

	t.Run("authenticated connection gets 480 until it logs in again", func(t *testing.T) {
		srv := newServer(t)
		c := dialRaw(t, srv)
		c.expect("200")
		login(c)
		body(c)

		srv.ExpireAuth()

		// server.go: "answer 480 to its following commands until it
		// authenticates again, as when a provider expires a session".
		c.request("BODY <a@x>", "480")
		c.request("STAT <a@x>", "480")
		c.request("DATE", "480")

		// AUTHINFO itself is never answered with 480 (RFC 4643 §2.2).
		login(c)
		body(c)
		c.request("DATE", "111")
		if got := srv.Stats().Commands["AUTHINFO"]; got != 4 {
			t.Errorf("Commands[AUTHINFO] = %d, want 4 (two logins)", got)
		}
	})

	t.Run("idle authenticated connections expire too", func(t *testing.T) {
		srv := newServer(t)
		c1 := dialRaw(t, srv)
		c1.expect("200")
		login(c1)
		c2 := dialRaw(t, srv)
		c2.expect("200")
		login(c2)

		srv.ExpireAuth()

		// "every open authenticated connection".
		c1.request("DATE", "480")
		c2.request("DATE", "480")
	})

	t.Run("new connections need the normal login only", func(t *testing.T) {
		srv := newServer(t)
		old := dialRaw(t, srv)
		old.expect("200")
		login(old)

		srv.ExpireAuth()

		// "New connections are not affected": the usual 480 before login,
		// then a working session that does not expire by itself.
		c := dialRaw(t, srv)
		c.expect("200")
		c.request("DATE", "480")
		login(c)
		body(c)
		c.request("DATE", "111")
		body(c)
	})

	t.Run("a second expiry hits a session that logged in again", func(t *testing.T) {
		srv := newServer(t)
		c := dialRaw(t, srv)
		c.expect("200")
		login(c)
		srv.ExpireAuth()
		c.request("DATE", "480")
		login(c)
		c.request("DATE", "111")
		srv.ExpireAuth()
		c.request("DATE", "480")
	})
}
