package nntptest_test

import (
	"net"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"downstream/internal/nntp/nntptest"
)

func TestStart_Address(t *testing.T) {
	srv := nntptest.Start(t, nntptest.Config{})
	// nntptest.go: "Start starts a server on 127.0.0.1 with a random port."
	if got := srv.Host(); got != "127.0.0.1" {
		t.Errorf("Host() = %q, want 127.0.0.1", got)
	}
	if srv.Port() <= 0 || srv.Port() > 65535 {
		t.Errorf("Port() = %d, want a valid port", srv.Port())
	}
	other := nntptest.Start(t, nntptest.Config{})
	if other.Port() == srv.Port() {
		t.Errorf("two servers share port %d", srv.Port())
	}
}

func TestStart_ClosedByCleanup(t *testing.T) {
	var address string
	t.Run("lifetime", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{})
		address = addr(srv)
		dialRaw(t, srv).expect("200")
	})
	// "It is closed by t.Cleanup": once the subtest has finished, the port
	// no longer accepts connections.
	c, err := net.DialTimeout("tcp", address, time.Second)
	if err == nil {
		_ = c.Close()
		t.Fatalf("server at %s still accepts connections after its test ended", address)
	}
}

func TestGreeting(t *testing.T) {
	tests := []struct {
		name     string
		greeting int
		code     string
		closes   bool
	}{
		{name: "default is 200", greeting: 0, code: "200"},
		{name: "explicit 200", greeting: 200, code: "200"},
		// server.go: "non-2xx greeting: the server closes the connection".
		{name: "201 is a success greeting", greeting: 201, code: "201"},
		{name: "400 too many connections", greeting: 400, code: "400", closes: true},
		{name: "502 service unavailable", greeting: 502, code: "502", closes: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := nntptest.Start(t, nntptest.Config{Greeting: tt.greeting})
			c := dialRaw(t, srv)
			c.expect(tt.code)
			if tt.closes {
				c.expectClosed()
				return
			}
			// A 2xx greeting leaves the connection open and usable.
			c.request("DATE", "111")
		})
	}
}

func TestMaxConns(t *testing.T) {
	srv := nntptest.Start(t, nntptest.Config{MaxConns: 2})
	c1 := dialRaw(t, srv)
	c1.expect("200")
	c2 := dialRaw(t, srv)
	c2.expect("200")

	// server.go: "Connections over the limit get greeting 400 and are closed."
	c3 := dialRaw(t, srv)
	c3.expect("400")
	c3.expectClosed()

	// The accepted connections are unaffected.
	c1.request("DATE", "111")
	c2.request("DATE", "111")

	// Closing one frees a slot. The server notices the close asynchronously,
	// so poll for a short while.
	_ = c1.c.Close()
	waitFor(t, 3*time.Second, "a free connection slot", func() bool {
		c, err := net.DialTimeout("tcp", addr(srv), time.Second)
		if err != nil {
			return false
		}
		defer func() { _ = c.Close() }()
		rc := newRawClient(t, c)
		line, err := rc.readLine()
		return err == nil && hasCode(line, "200")
	})

	// Refused connections count as Accepted but never as concurrently open
	// beyond the limit.
	st := srv.Stats()
	if st.MaxConcurrent > 2 {
		t.Errorf("MaxConcurrent = %d, want <= 2 (MaxConns)", st.MaxConcurrent)
	}
	if st.Accepted < 4 {
		t.Errorf("Accepted = %d, want >= 4 (2 ok, 1 refused, 1 retry)", st.Accepted)
	}
}

func TestAuth(t *testing.T) {
	const user, pass = "alice", "hunter2"

	t.Run("commands before auth get 480", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{Username: user, Password: pass})
		srv.AddArticle("a@x", []byte("x\r\n"))
		c := dialRaw(t, srv)
		c.expect("200")
		// server.go: 480 "to every command except AUTHINFO and QUIT".
		for _, cmd := range []string{"BODY <a@x>", "STAT <a@x>", "DATE", "GROUP alt.test", "FROB"} {
			c.request(cmd, "480")
		}
	})

	t.Run("USER 381 then PASS 281", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{Username: user, Password: pass})
		srv.AddArticle("a@x", []byte("hello\r\n"))
		c := dialRaw(t, srv)
		c.expect("200")
		c.request("AUTHINFO USER "+user, "381")
		c.request("AUTHINFO PASS "+pass, "281")
		c.request("DATE", "111")
		c.send("BODY <a@x>")
		c.expect("222")
		if got := c.readBlock(); len(got) != 1 || got[0] != "hello" {
			t.Errorf("body = %q, want [hello]", got)
		}
		// Commands counts by upper-case verb: USER and PASS are both AUTHINFO.
		if got := srv.Stats().Commands["AUTHINFO"]; got != 2 {
			t.Errorf("Commands[AUTHINFO] = %d, want 2", got)
		}
	})

	t.Run("wrong password 481 and still locked", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{Username: user, Password: pass})
		c := dialRaw(t, srv)
		c.expect("200")
		c.request("AUTHINFO USER "+user, "381")
		c.request("AUTHINFO PASS nope", "481")
		c.request("DATE", "480")
		// A second attempt with the right password works.
		c.request("AUTHINFO USER "+user, "381")
		c.request("AUTHINFO PASS "+pass, "281")
		c.request("DATE", "111")
	})

	t.Run("wrong user never authenticates", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{Username: user, Password: pass})
		c := dialRaw(t, srv)
		c.expect("200")
		// Ambiguous in the spec: the fake may reject at USER (481) or at
		// PASS. Either way the client must end up unauthenticated.
		c.send("AUTHINFO USER mallory")
		line := c.mustLine()
		switch {
		case hasCode(line, "481"):
		case hasCode(line, "381"):
			c.request("AUTHINFO PASS "+pass, "481")
		default:
			t.Fatalf("reply to wrong USER = %q, want 381 or 481", line)
		}
		c.request("DATE", "480")
	})

	t.Run("QUIT is allowed before auth", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{Username: user, Password: pass})
		c := dialRaw(t, srv)
		c.expect("200")
		c.request("QUIT", "205")
		c.expectClosed()
	})

	t.Run("no credentials configured means no auth needed", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{})
		c := dialRaw(t, srv)
		c.expect("200")
		c.request("DATE", "111")
	})
}

func TestBody(t *testing.T) {
	tests := []struct {
		name string
		body string
		// wire is the expected block between the 222 line and the
		// terminator, with dot-stuffing applied and CRLF removed.
		wire []string
	}{
		{
			name: "plain lines",
			body: "first\r\nsecond\r\n",
			wire: []string{"first", "second"},
		},
		// nntp.md "Multi-line data blocks": a line that begins with '.' has
		// an extra '.' added by the server.
		{
			name: "line starting with dot is stuffed",
			body: "a\r\n.hidden\r\nb\r\n",
			wire: []string{"a", "..hidden", "b"},
		},
		{
			name: "first line starting with dot",
			body: ".first\r\nsecond\r\n",
			wire: []string{"..first", "second"},
		},
		{
			name: "line that is only a dot",
			body: "a\r\n.\r\nb\r\n",
			wire: []string{"a", "..", "b"},
		},
		{
			name: "line that is two dots",
			body: "..\r\n",
			wire: []string{"..."},
		},
		{
			name: "dot inside a line is not stuffed",
			body: "a.b\r\nc.\r\n",
			wire: []string{"a.b", "c."},
		},
		{
			name: "empty line in the middle",
			body: "a\r\n\r\nb\r\n",
			wire: []string{"a", "", "b"},
		},
		{
			name: "empty body",
			body: "",
			wire: nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := nntptest.Start(t, nntptest.Config{})
			srv.AddArticle("id1@example", []byte(tt.body))
			c := dialRaw(t, srv)
			c.expect("200")
			c.send("BODY <id1@example>")
			c.expect("222")
			got := c.readBlock()
			if strings.Join(got, "|") != strings.Join(tt.wire, "|") || len(got) != len(tt.wire) {
				t.Errorf("wire lines = %q, want %q", got, tt.wire)
			}
			// The connection stays in sync after the terminator.
			c.request("DATE", "111")
		})
	}
}

func TestBody_LargeArticle(t *testing.T) {
	srv := nntptest.Start(t, nntptest.Config{})
	body := crlfBody("large", 20000)
	srv.AddArticle("large@x", body)
	c := dialRaw(t, srv)
	c.expect("200")
	c.send("BODY <large@x>")
	c.expect("222")
	lines := c.readBlock()
	if len(lines) != 20000 {
		t.Fatalf("got %d lines, want 20000", len(lines))
	}
	if got := strings.Join(lines, "\r\n") + "\r\n"; got != string(body) {
		t.Error("large body differs from the stored article")
	}
}

func TestBody_UnknownID(t *testing.T) {
	srv := nntptest.Start(t, nntptest.Config{})
	srv.AddArticle("known@x", []byte("data\r\n"))
	c := dialRaw(t, srv)
	c.expect("200")
	// Ids are stored without brackets; a different id is unknown.
	c.request("BODY <unknown@x>", "430")
	c.request("STAT <unknown@x>", "430")
	// The connection stays usable after a 430.
	c.request("STAT <known@x>", "223")
}

func TestStat(t *testing.T) {
	srv := nntptest.Start(t, nntptest.Config{})
	srv.AddArticle("here@x", []byte("data\r\n"))
	c := dialRaw(t, srv)
	c.expect("200")
	c.request("STAT <here@x>", "223")
	c.request("STAT <gone@x>", "430")
}

var date111 = regexp.MustCompile(`^111 \d{14}$`)

func TestDate(t *testing.T) {
	srv := nntptest.Start(t, nntptest.Config{})
	c := dialRaw(t, srv)
	c.expect("200")
	c.send("DATE")
	line := c.mustLine()
	// nntp.md: "DATE -> 111 yyyymmddhhmmss".
	if !date111.MatchString(line) {
		t.Fatalf("DATE reply = %q, want %q", line, "111 yyyymmddhhmmss")
	}
	got, err := time.ParseInLocation("20060102150405", strings.TrimPrefix(line, "111 "), time.UTC)
	if err != nil {
		t.Fatalf("parse DATE reply %q: %v", line, err)
	}
	// RFC 3977 §7.1: the time is UTC.
	if d := time.Since(got); d < -time.Minute || d > time.Minute {
		t.Errorf("DATE reply %v is %v away from now", got, d)
	}
}

func TestGroup(t *testing.T) {
	srv := nntptest.Start(t, nntptest.Config{})
	c := dialRaw(t, srv)
	c.expect("200")
	line := c.request("GROUP alt.binaries.test", "211")
	// nntp.md: "211 count low high group".
	f := strings.Fields(line)
	if len(f) != 5 {
		t.Fatalf("GROUP reply %q has %d fields, want 5", line, len(f))
	}
	for i, name := range []string{"count", "low", "high"} {
		if _, err := strconv.ParseInt(f[i+1], 10, 64); err != nil {
			t.Errorf("GROUP %s = %q is not a number", name, f[i+1])
		}
	}
	if f[4] != "alt.binaries.test" {
		t.Errorf("GROUP reply group = %q, want alt.binaries.test", f[4])
	}
}

func TestCommands_CaseInsensitive(t *testing.T) {
	srv := nntptest.Start(t, nntptest.Config{})
	srv.AddArticle("a@x", []byte("hi\r\n"))
	c := dialRaw(t, srv)
	c.expect("200")
	// nntp.md: "Commands are case-insensitive."
	c.request("date", "111")
	c.request("Stat <a@x>", "223")
	c.send("body <a@x>")
	c.expect("222")
	c.readBlock()

	st := srv.Stats()
	// nntptest: "Commands counts received commands by upper-case verb".
	want := map[string]int{"DATE": 1, "STAT": 1, "BODY": 1}
	for verb, n := range want {
		if st.Commands[verb] != n {
			t.Errorf("Commands[%s] = %d, want %d (all: %v)", verb, st.Commands[verb], n, st.Commands)
		}
	}
}

func TestUnknownCommand(t *testing.T) {
	srv := nntptest.Start(t, nntptest.Config{})
	c := dialRaw(t, srv)
	c.expect("200")
	c.request("FROBNICATE", "500")
	c.request("LIST", "500")
	// The connection stays usable.
	c.request("DATE", "111")
}

func TestQuit(t *testing.T) {
	srv := nntptest.Start(t, nntptest.Config{})
	c := dialRaw(t, srv)
	c.expect("200")
	c.request("QUIT", "205")
	c.expectClosed()
	waitFor(t, time.Second, "QUIT to be counted", func() bool { return srv.Stats().Commands["QUIT"] == 1 })
}

func TestTLS(t *testing.T) {
	t.Run("ClientTLSConfig is nil without TLS", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{})
		if srv.ClientTLSConfig() != nil {
			t.Error("ClientTLSConfig() != nil on a plain server")
		}
	})

	t.Run("implicit TLS handshake then greeting", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{TLS: true})
		if srv.ClientTLSConfig() == nil {
			t.Fatal("ClientTLSConfig() is nil on a TLS server")
		}
		srv.AddArticle("a@x", []byte("secure\r\n"))
		// RFC 8143: the TLS handshake happens before the greeting.
		c := dialRawTLS(t, srv)
		c.expect("200")
		c.send("BODY <a@x>")
		c.expect("222")
		if got := c.readBlock(); len(got) != 1 || got[0] != "secure" {
			t.Errorf("body = %q, want [secure]", got)
		}
	})

	t.Run("plain client gets no greeting from a TLS server", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{TLS: true})
		c := dialRaw(t, srv)
		c.send("DATE")
		line, err := c.readLine()
		if err == nil && hasCode(line, "200") {
			t.Errorf("plain-text client received a greeting %q from an implicit-TLS server", line)
		}
	})
}

func TestPipelining(t *testing.T) {
	// Delay makes the server slow to answer, so the commands of one write
	// pile up behind the first (RFC 3977 §3.5).
	srv := nntptest.Start(t, nntptest.Config{Delay: 30 * time.Millisecond})
	const n = 5
	for i := range n {
		srv.AddArticle("p"+strconv.Itoa(i)+"@x", crlfBody("pipe"+strconv.Itoa(i), 3))
	}
	c := dialRaw(t, srv)
	c.expect("200")

	var batch strings.Builder
	for i := range n {
		batch.WriteString("BODY <p" + strconv.Itoa(i) + "@x>\r\n")
	}
	c.sendRaw(batch.String())

	// Responses come back in the order the commands were sent.
	for i := range n {
		c.expect("222")
		got := c.readBlock()
		want := strings.Split(strings.TrimSuffix(string(crlfBody("pipe"+strconv.Itoa(i), 3)), "\r\n"), "\r\n")
		if strings.Join(got, "|") != strings.Join(want, "|") {
			t.Fatalf("response %d = %q, want %q", i, got, want)
		}
	}

	st := srv.Stats()
	if st.Commands["BODY"] != n {
		t.Errorf("Commands[BODY] = %d, want %d", st.Commands["BODY"], n)
	}
	if st.MaxPipelined < 2 {
		t.Errorf("MaxPipelined = %d, want >= 2 for %d commands sent in one write", st.MaxPipelined, n)
	}
	if st.MaxPipelined > n {
		t.Errorf("MaxPipelined = %d, want <= %d", st.MaxPipelined, n)
	}
}

func TestPipelining_MixedResponsesKeepOrder(t *testing.T) {
	srv := nntptest.Start(t, nntptest.Config{Delay: 10 * time.Millisecond})
	srv.AddArticle("one@x", []byte("1\r\n"))
	srv.AddArticle("three@x", []byte("3\r\n"))
	c := dialRaw(t, srv)
	c.expect("200")
	c.sendRaw("BODY <one@x>\r\nBODY <two@x>\r\nSTAT <three@x>\r\nBODY <three@x>\r\nDATE\r\n")

	c.expect("222")
	if got := c.readBlock(); len(got) != 1 || got[0] != "1" {
		t.Errorf("first body = %q", got)
	}
	c.expect("430")
	c.expect("223")
	c.expect("222")
	if got := c.readBlock(); len(got) != 1 || got[0] != "3" {
		t.Errorf("last body = %q", got)
	}
	c.expect("111")
}

func TestPipelining_NoDelaySingleCommand(t *testing.T) {
	srv := nntptest.Start(t, nntptest.Config{})
	c := dialRaw(t, srv)
	c.expect("200")
	c.request("DATE", "111")
	if got := srv.Stats().MaxPipelined; got != 1 {
		t.Errorf("MaxPipelined = %d after one lone command, want 1", got)
	}
}

func TestDelay(t *testing.T) {
	const delay = 80 * time.Millisecond
	srv := nntptest.Start(t, nntptest.Config{Delay: delay})
	c := dialRaw(t, srv)
	start := time.Now()
	c.expect("200")
	c.request("DATE", "111")
	// "Delay is added before every response." One DATE is at least one delay;
	// whether the greeting is delayed too is not specified.
	if got := time.Since(start); got < delay {
		t.Errorf("DATE answered after %v, want >= %v", got, delay)
	}
}

func TestDropNext(t *testing.T) {
	big := crlfBody("drop", 500)

	t.Run("response is cut and connection closed", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{})
		srv.AddArticle("big@x", big)
		srv.DropNext(1)
		c := dialRaw(t, srv)
		c.expect("200")
		c.send("BODY <big@x>")
		// "stop part-way through the body": the status line arrives, the
		// terminator never does.
		c.expect("222")
		var lines int
		for {
			line, err := c.readLine()
			if err != nil {
				if isTimeout(err) {
					t.Fatalf("read timed out instead of the connection closing: %v", err)
				}
				break
			}
			if line == "." {
				t.Fatal("received the terminator of a response that should have been cut")
			}
			lines++
		}
		if lines >= 500 {
			t.Errorf("received %d of 500 lines, want the body cut part-way", lines)
		}
	})

	t.Run("only the next n responses are dropped", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{})
		srv.AddArticle("big@x", big)
		srv.DropNext(2)
		for i := range 2 {
			c := dialRaw(t, srv)
			c.expect("200")
			c.send("BODY <big@x>")
			c.expect("222")
			for {
				line, err := c.readLine()
				if err != nil {
					break
				}
				if line == "." {
					t.Fatalf("response %d was not cut", i)
				}
			}
		}
		c := dialRaw(t, srv)
		c.expect("200")
		c.send("BODY <big@x>")
		c.expect("222")
		if got := c.readBlock(); len(got) != 500 {
			t.Errorf("third response has %d lines, want 500", len(got))
		}
	})

	t.Run("STAT is not affected", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{})
		srv.AddArticle("big@x", big)
		srv.DropNext(1)
		c := dialRaw(t, srv)
		c.expect("200")
		// server.go: DropNext counts BODY responses only.
		c.request("STAT <big@x>", "223")
		c.request("DATE", "111")
	})
}

func TestStats_AcceptedAndMaxConcurrent(t *testing.T) {
	srv := nntptest.Start(t, nntptest.Config{})
	if st := srv.Stats(); st.Accepted != 0 || st.MaxConcurrent != 0 || st.MaxPipelined != 0 || len(st.Commands) != 0 {
		t.Fatalf("fresh server stats = %+v, want zero values", st)
	}

	clients := make([]*rawClient, 3)
	for i := range clients {
		clients[i] = dialRaw(t, srv)
		clients[i].expect("200")
	}
	st := srv.Stats()
	if st.Accepted != 3 || st.MaxConcurrent != 3 {
		t.Errorf("after 3 open connections: Accepted=%d MaxConcurrent=%d, want 3 and 3", st.Accepted, st.MaxConcurrent)
	}

	for _, c := range clients {
		c.request("QUIT", "205")
	}
	later := dialRaw(t, srv)
	later.expect("200")
	st = srv.Stats()
	if st.Accepted != 4 {
		t.Errorf("Accepted = %d after a fourth connection, want 4", st.Accepted)
	}
	if st.MaxConcurrent != 3 {
		t.Errorf("MaxConcurrent = %d, want 3 (it is a high-water mark)", st.MaxConcurrent)
	}
}

func TestStats_CommandsIsACopy(t *testing.T) {
	srv := nntptest.Start(t, nntptest.Config{})
	c := dialRaw(t, srv)
	c.expect("200")
	c.request("DATE", "111")
	st := srv.Stats()
	st.Commands["DATE"] = 99
	st.Commands["BOGUS"] = 1
	again := srv.Stats()
	if again.Commands["DATE"] != 1 || again.Commands["BOGUS"] != 0 {
		t.Errorf("mutating a Stats snapshot changed the server counters: %v", again.Commands)
	}
}

func TestCloseConnections(t *testing.T) {
	srv := nntptest.Start(t, nntptest.Config{})
	c1 := dialRaw(t, srv)
	c1.expect("200")
	c2 := dialRaw(t, srv)
	c2.expect("200")

	srv.CloseConnections()

	for _, c := range []*rawClient{c1, c2} {
		c.expectDropped()
	}

	// The listener keeps running: new connections are accepted.
	c3 := dialRaw(t, srv)
	c3.expect("200")
	c3.request("DATE", "111")
}

func TestConcurrentUse(t *testing.T) {
	// The Server is "safe for concurrent use": hammer it from several
	// goroutines under -race.
	srv := nntptest.Start(t, nntptest.Config{})
	var wg sync.WaitGroup
	for g := range 4 {
		wg.Go(func() {
			id := "g" + strconv.Itoa(g) + "@x"
			srv.AddArticle(id, crlfBody(id, 5))
			for range 20 {
				_ = srv.Stats()
			}
		})
	}
	wg.Wait()
	c := dialRaw(t, srv)
	c.expect("200")
	for g := range 4 {
		c.request("STAT <g"+strconv.Itoa(g)+"@x>", "223")
	}
}
