package nntptest_test

import (
	"testing"

	"downstream/internal/nntp/nntptest"
)

// The contract under test is the doc comment of Config.RefuseLoginFrom and
// Config.RefuseLoginCode in server.go: "refuses the RefuseLoginFrom-th and
// every later login: an AUTHINFO PASS with the right credentials is answered
// with RefuseLoginCode instead of 281, counted in the order the server
// handles them, starting at 1. The connection stays open and
// unauthenticated." nntp.md "Real-world quirks": providers limit connections
// per account; some refuse the login over the limit instead of the greeting.

const refuseUser, refusePass = "alice", "hunter2"

// loginStatus sends a full AUTHINFO USER/PASS exchange with the right
// credentials and returns the status code of the PASS reply.
func loginStatus(c *rawClient) string {
	c.t.Helper()
	c.request("AUTHINFO USER "+refuseUser, "381")
	c.send("AUTHINFO PASS " + refusePass)
	line := c.mustLine()
	if len(line) < 3 {
		c.t.Fatalf("PASS reply = %q, want a status line", line)
	}
	return line[:3]
}

func TestRefuseLoginFrom_Sequence(t *testing.T) {
	tests := []struct {
		name string
		from int
		code int
		// want is the PASS status for the logins of three connections, made
		// one after the other.
		want []string
	}{
		{
			// RefuseLoginFrom 0 is the default: every right login gets 281.
			name: "zero refuses nothing",
			from: 0,
			want: []string{"281", "281", "281"},
		},
		{
			// "RefuseLoginCode ... 0 means 481."
			name: "from 2 with default code 481",
			from: 2,
			want: []string{"281", "481", "481"},
		},
		{
			// "Use 482 to simulate the other code."
			name: "from 2 with code 482",
			from: 2,
			code: 482,
			want: []string{"281", "482", "482"},
		},
		{
			// "starting at 1": the very first login is refused.
			name: "from 1 refuses every login",
			from: 1,
			want: []string{"481", "481", "481"},
		},
		{
			name: "from 3 lets two logins through",
			from: 3,
			want: []string{"281", "281", "481"},
		},
		{
			name: "from beyond the number of logins refuses none",
			from: 4,
			want: []string{"281", "281", "281"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := nntptest.Start(t, nntptest.Config{
				Username:        refuseUser,
				Password:        refusePass,
				RefuseLoginFrom: tt.from,
				RefuseLoginCode: tt.code,
			})
			srv.AddArticle("a@x", []byte("hello\r\n"))
			conns := make([]*rawClient, len(tt.want))
			for i, want := range tt.want {
				c := dialRaw(t, srv)
				c.expect("200")
				if got := loginStatus(c); got != want {
					t.Errorf("login %d: PASS status = %s, want %s", i+1, got, want)
				}
				conns[i] = c
			}
			// "The connection stays open and unauthenticated": a refused
			// connection answers 480 (and is not closed), an accepted one
			// works normally.
			for i, c := range conns {
				if tt.want[i] == "281" {
					c.request("DATE", "111")
					c.send("BODY <a@x>")
					c.expect("222")
					if got := c.readBlock(); len(got) != 1 || got[0] != "hello" {
						t.Errorf("connection %d: body = %q, want [hello]", i+1, got)
					}
					continue
				}
				c.request("DATE", "480")
				c.request("BODY <a@x>", "480")
				c.request("STAT <a@x>", "480")
				c.request("QUIT", "205")
				c.expectClosed()
			}
		})
	}
}

func TestRefuseLoginFrom_RefusedConnectionStaysOpen(t *testing.T) {
	srv := nntptest.Start(t, nntptest.Config{
		Username:        refuseUser,
		Password:        refusePass,
		RefuseLoginFrom: 1,
	})
	c := dialRaw(t, srv)
	c.expect("200")
	if got := loginStatus(c); got != "481" {
		t.Fatalf("PASS status = %s, want 481", got)
	}
	// The connection is still served after the refusal: several commands in
	// a row get answers, none of them a dropped connection.
	for range 3 {
		c.request("DATE", "480")
	}
	// The refusal is at PASS; AUTHINFO USER still gets 381 (RFC 4643
	// §2.3.1), and a connection never gets 480 in reply to AUTHINFO
	// (RFC 4643 §2.2).
	c.request("AUTHINFO USER "+refuseUser, "381")
	if st := srv.Stats(); st.MaxConcurrent != 1 || st.Accepted != 1 {
		t.Errorf("Stats = Accepted %d, MaxConcurrent %d; want 1 and 1 (the refused connection still open)", st.Accepted, st.MaxConcurrent)
	}
}

func TestRefuseLoginFrom_Counting(t *testing.T) {
	t.Run("wrong credentials do not count as a login", func(t *testing.T) {
		// Interpretation of "an AUTHINFO PASS with the right credentials":
		// only right logins are counted. Wrong credentials keep getting 481
		// as without the option and do not move the count.
		srv := nntptest.Start(t, nntptest.Config{
			Username:        refuseUser,
			Password:        refusePass,
			RefuseLoginFrom: 2,
			RefuseLoginCode: 482,
		})
		bad := dialRaw(t, srv)
		bad.expect("200")
		for range 3 {
			bad.request("AUTHINFO USER "+refuseUser, "381")
			bad.request("AUTHINFO PASS wrong", "481")
		}
		bad.request("DATE", "480")

		// The first right login is login 1 and is accepted.
		c1 := dialRaw(t, srv)
		c1.expect("200")
		if got := loginStatus(c1); got != "281" {
			t.Errorf("first right login: PASS status = %s, want 281 (wrong passwords are not logins)", got)
		}
		c1.request("DATE", "111")

		// The second right login is refused with RefuseLoginCode.
		c2 := dialRaw(t, srv)
		c2.expect("200")
		if got := loginStatus(c2); got != "482" {
			t.Errorf("second right login: PASS status = %s, want 482", got)
		}
		c2.request("DATE", "480")

		// Wrong credentials after the threshold still get 481, not
		// RefuseLoginCode.
		bad.request("AUTHINFO USER "+refuseUser, "381")
		bad.request("AUTHINFO PASS wrong", "481")
	})

	t.Run("the count is per server, not per connection", func(t *testing.T) {
		// "every later login ... counted in the order the server handles
		// them": a connection that was refused stays refused when it tries
		// again, because each retry is a later login.
		srv := nntptest.Start(t, nntptest.Config{
			Username:        refuseUser,
			Password:        refusePass,
			RefuseLoginFrom: 2,
		})
		c1 := dialRaw(t, srv)
		c1.expect("200")
		if got := loginStatus(c1); got != "281" {
			t.Fatalf("login 1: PASS status = %s, want 281", got)
		}
		c2 := dialRaw(t, srv)
		c2.expect("200")
		for i := range 3 {
			if got := loginStatus(c2); got != "481" {
				t.Errorf("login %d (retry on the refused connection): PASS status = %s, want 481", i+2, got)
			}
		}
		c2.request("DATE", "480")
		// Closing the accepted connection does not reset the count.
		c1.request("QUIT", "205")
		c1.expectClosed()
		c3 := dialRaw(t, srv)
		c3.expect("200")
		if got := loginStatus(c3); got != "481" {
			t.Errorf("login after the first connection closed: PASS status = %s, want 481", got)
		}
	})

	t.Run("a login again after ExpireAuth counts", func(t *testing.T) {
		// Interpretation: re-authenticating after an expired session is a
		// login like any other, so it is counted.
		srv := nntptest.Start(t, nntptest.Config{
			Username:        refuseUser,
			Password:        refusePass,
			RefuseLoginFrom: 2,
		})
		c := dialRaw(t, srv)
		c.expect("200")
		if got := loginStatus(c); got != "281" {
			t.Fatalf("login 1: PASS status = %s, want 281", got)
		}
		srv.ExpireAuth()
		c.request("DATE", "480")
		if got := loginStatus(c); got != "481" {
			t.Errorf("login 2 after ExpireAuth: PASS status = %s, want 481", got)
		}
		c.request("DATE", "480")
	})

	t.Run("without credentials configured the option has no effect", func(t *testing.T) {
		// "It needs Username or Password set": without them no login is
		// required, so commands work as before.
		srv := nntptest.Start(t, nntptest.Config{RefuseLoginFrom: 1})
		c := dialRaw(t, srv)
		c.expect("200")
		c.request("DATE", "111")
	})
}
