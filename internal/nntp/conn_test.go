package nntp_test

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"downstream/internal/nntp"
	"downstream/internal/nntp/nntptest"
)

// ---------------------------------------------------------------------------
// Dial
// ---------------------------------------------------------------------------

func TestDial_PlainAndTLS(t *testing.T) {
	tests := []struct {
		name string
		tls  bool
	}{
		{name: "plain text", tls: false},
		// nntp.md "Connection": port 563 is implicit TLS, the handshake
		// happens before the greeting (RFC 8143).
		{name: "implicit TLS", tls: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := nntptest.Start(t, nntptest.Config{TLS: tt.tls})
			srv.AddArticle("a@x", []byte("hello\r\n"))
			conn := dial(t, clientConfig(srv))
			got, err := conn.Body(testCtx(t), "a@x", nil)
			if err != nil {
				t.Fatalf("Body: %v", err)
			}
			if string(got) != "hello\r\n" {
				t.Errorf("Body = %q, want %q", got, "hello\r\n")
			}
		})
	}
}

func TestDial_TLSDefaultConfigRejectsUntrustedCertificate(t *testing.T) {
	srv := nntptest.Start(t, nntptest.Config{TLS: true})
	cfg := clientConfig(srv)
	cfg.TLSConfig = nil // defaults: certificate must verify against system roots
	conn, err := nntp.Dial(testCtx(t), cfg)
	if err == nil {
		_ = conn.Close()
		t.Fatal("Dial succeeded against a self-signed certificate with the default TLS config")
	}
}

func TestDial_Greeting(t *testing.T) {
	tests := []struct {
		name     string
		greeting int
		wantErr  error
		wantCode int
	}{
		{name: "200 posting allowed", greeting: 200},
		// nntp.md "Connection": 201 posting not allowed (fine for us).
		{name: "201 posting not allowed", greeting: 201},
		// nntp.md: 400 is how providers say "too many connections".
		{name: "400 too many connections", greeting: 400, wantErr: nntp.ErrTooManyConnections, wantCode: 400},
		{name: "502 service unavailable", greeting: 502, wantErr: nntp.ErrServiceUnavailable, wantCode: 502},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := nntptest.Start(t, nntptest.Config{Greeting: tt.greeting})
			conn, err := nntp.Dial(testCtx(t), clientConfig(srv))
			if tt.wantErr == nil {
				if err != nil {
					t.Fatalf("Dial: %v", err)
				}
				_ = conn.Close()
				return
			}
			if err == nil {
				_ = conn.Close()
				t.Fatalf("Dial succeeded, want %v", tt.wantErr)
			}
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("Dial error = %v, want errors.Is %v", err, tt.wantErr)
			}
			var re *nntp.ResponseError
			if !errors.As(err, &re) || re.Code != tt.wantCode {
				t.Errorf("Dial error = %v, want a *ResponseError with code %d", err, tt.wantCode)
			}
		})
	}
}

func TestDial_Unreachable(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close() // nothing listens on port any more

	_, err = nntp.Dial(testCtx(t), nntp.Config{Host: "127.0.0.1", Port: port})
	if err == nil {
		t.Fatal("Dial to a closed port succeeded")
	}
}

func TestDial_ContextDeadlineWithSilentServer(t *testing.T) {
	// The server accepts the connection but never sends a greeting.
	srv := startRaw(t, silentHandler)
	ctx, cancel := context.WithTimeout(t.Context(), 150*time.Millisecond)
	defer cancel()
	start := time.Now()
	conn, err := nntp.Dial(ctx, rawConfig(srv))
	if err == nil {
		_ = conn.Close()
		t.Fatal("Dial succeeded without a greeting")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("Dial returned after %v, want it to respect the 150ms deadline", elapsed)
	}
}

func TestDial_ContextCancelled(t *testing.T) {
	srv := nntptest.Start(t, nntptest.Config{})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	conn, err := nntp.Dial(ctx, clientConfig(srv))
	if err == nil {
		_ = conn.Close()
		t.Fatal("Dial with a cancelled context succeeded")
	}
}

func TestDial_ContextCancelledDuringGreeting(t *testing.T) {
	srv := startRaw(t, silentHandler)
	ctx, cancel := context.WithCancel(t.Context())
	go func() {
		time.Sleep(100 * time.Millisecond)
		cancel()
	}()
	start := time.Now()
	conn, err := nntp.Dial(ctx, rawConfig(srv))
	if err == nil {
		_ = conn.Close()
		t.Fatal("Dial succeeded without a greeting")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("Dial took %v after cancel", elapsed)
	}
}

// ---------------------------------------------------------------------------
// Authentication
// ---------------------------------------------------------------------------

func TestDial_Auth(t *testing.T) {
	const user, pass = "alice", "hunter2"
	tests := []struct {
		name          string
		serverTLS     bool
		clientUser    string
		clientPass    string
		allowInsecure bool
		wantErr       error
		// wantAuthInfo is the number of AUTHINFO commands the server must
		// have seen once Dial has returned.
		wantAuthInfo int
	}{
		{name: "correct credentials over plain with AllowInsecureAuth", clientUser: user, clientPass: pass, allowInsecure: true, wantAuthInfo: 2},
		// nntp.md "Authentication": send AUTHINFO only over TLS unless the
		// user explicitly allows plain text.
		{name: "correct credentials over TLS need no opt-in", serverTLS: true, clientUser: user, clientPass: pass, wantAuthInfo: 2},
		{name: "wrong password", clientUser: user, clientPass: "nope", allowInsecure: true, wantErr: nntp.ErrAuthFailed, wantAuthInfo: 2},
		{name: "wrong password over TLS", serverTLS: true, clientUser: user, clientPass: "nope", wantErr: nntp.ErrAuthFailed, wantAuthInfo: 2},
		{name: "wrong user name", clientUser: "mallory", clientPass: pass, allowInsecure: true, wantErr: nntp.ErrAuthFailed, wantAuthInfo: -1},
		{name: "credentials over plain without AllowInsecureAuth", clientUser: user, clientPass: pass, wantErr: nntp.ErrInsecureAuth, wantAuthInfo: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := nntptest.Start(t, nntptest.Config{TLS: tt.serverTLS, Username: user, Password: pass})
			cfg := clientConfig(srv)
			cfg.Username, cfg.Password, cfg.AllowInsecureAuth = tt.clientUser, tt.clientPass, tt.allowInsecure

			conn, err := nntp.Dial(testCtx(t), cfg)
			if tt.wantErr != nil {
				if err == nil {
					_ = conn.Close()
					t.Fatalf("Dial succeeded, want %v", tt.wantErr)
				}
				if !errors.Is(err, tt.wantErr) {
					t.Errorf("Dial error = %v, want errors.Is %v", err, tt.wantErr)
				}
				if tt.wantAuthInfo == 0 {
					// The password must not leave the client at all. Give a
					// misbehaving client time to send it anyway.
					time.Sleep(100 * time.Millisecond)
					if got := srv.Stats().Commands["AUTHINFO"]; got != 0 {
						t.Errorf("server received %d AUTHINFO commands, want 0 (ErrInsecureAuth must come first)", got)
					}
				}
				return
			}
			if err != nil {
				t.Fatalf("Dial: %v", err)
			}
			t.Cleanup(func() { _ = conn.Close() })
			// The server answers 480 until authenticated, so a working DATE
			// proves that Dial authenticated.
			if _, err := conn.Date(testCtx(t)); err != nil {
				t.Errorf("Date after Dial: %v", err)
			}
			if got := srv.Stats().Commands["AUTHINFO"]; got != tt.wantAuthInfo {
				t.Errorf("AUTHINFO commands = %d, want %d", got, tt.wantAuthInfo)
			}
		})
	}
}

func TestDial_AuthWireFormat(t *testing.T) {
	var log lineLog
	srv := startRaw(t, scripted("200 ready", &log, func(line string) (string, bool) {
		switch line {
		case "AUTHINFO USER alice":
			return "381 password required\r\n", false
		case "AUTHINFO PASS hunter2":
			return "281 accepted\r\n", false
		case "QUIT":
			return "205 bye\r\n", true
		}
		return "500 what\r\n", false
	}))
	cfg := rawConfig(srv)
	cfg.Username, cfg.Password, cfg.AllowInsecureAuth = "alice", "hunter2", true
	conn := dial(t, cfg)
	_ = conn.Close()

	// RFC 4643 §2.3: AUTHINFO USER, then AUTHINFO PASS, nothing in between.
	want := []string{"AUTHINFO USER alice", "AUTHINFO PASS hunter2"}
	got := log.all()
	if len(got) < 2 || !reflect.DeepEqual(got[:2], want) {
		t.Errorf("client sent %q, want it to start with %q", got, want)
	}
}

func TestDial_AuthReplies(t *testing.T) {
	tests := []struct {
		name    string
		onUser  string
		onPass  string
		wantErr error // nil means Dial succeeds
	}{
		{name: "381 then 281", onUser: "381 password required", onPass: "281 ok"},
		// nntp.md: 481 credentials rejected; 482 out of sequence. Both are
		// ErrAuthFailed (errors.go).
		{name: "381 then 481", onUser: "381 password required", onPass: "481 rejected", wantErr: nntp.ErrAuthFailed},
		{name: "381 then 482", onUser: "381 password required", onPass: "482 out of sequence", wantErr: nntp.ErrAuthFailed},
		{name: "481 straight after USER", onUser: "481 rejected", wantErr: nntp.ErrAuthFailed},
		{name: "502 command unavailable", onUser: "502 unavailable", wantErr: nntp.ErrServiceUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := startRaw(t, scripted("200 ready", nil, func(line string) (string, bool) {
				switch {
				case strings.HasPrefix(line, "AUTHINFO USER"):
					return tt.onUser + "\r\n", false
				case strings.HasPrefix(line, "AUTHINFO PASS"):
					return tt.onPass + "\r\n", false
				case line == "QUIT":
					return "205 bye\r\n", true
				}
				return "500 what\r\n", false
			}))
			cfg := rawConfig(srv)
			cfg.Username, cfg.Password, cfg.AllowInsecureAuth = "alice", "hunter2", true
			conn, err := nntp.Dial(testCtx(t), cfg)
			if tt.wantErr == nil {
				if err != nil {
					t.Fatalf("Dial: %v", err)
				}
				_ = conn.Close()
				return
			}
			if err == nil {
				_ = conn.Close()
				t.Fatalf("Dial succeeded, want %v", tt.wantErr)
			}
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("Dial error = %v, want errors.Is %v", err, tt.wantErr)
			}
			if strings.Contains(err.Error(), "hunter2") {
				t.Errorf("error text contains the password: %v", err)
			}
		})
	}
}

func TestConn_AuthRequiredWithoutCredentials(t *testing.T) {
	srv := nntptest.Start(t, nntptest.Config{Username: "alice", Password: "hunter2"})
	srv.AddArticle("a@x", []byte("x\r\n"))
	// No credentials configured: Dial itself succeeds (the greeting is 200)
	// but the server answers every command with 480.
	conn := dial(t, clientConfig(srv))
	ctx := testCtx(t)

	_, err := conn.Body(ctx, "a@x", nil)
	if !errors.Is(err, nntp.ErrAuthRequired) {
		t.Errorf("Body error = %v, want ErrAuthRequired", err)
	}
	if err := conn.Stat(ctx, "a@x"); !errors.Is(err, nntp.ErrAuthRequired) {
		t.Errorf("Stat error = %v, want ErrAuthRequired", err)
	}
	if _, err := conn.Date(ctx); !errors.Is(err, nntp.ErrAuthRequired) {
		t.Errorf("Date error = %v, want ErrAuthRequired", err)
	}
}

// ---------------------------------------------------------------------------
// Body
// ---------------------------------------------------------------------------

// allByteValues returns CRLF-separated lines that together contain every
// byte value except CR and LF.
func allByteValues() []byte {
	var b []byte
	n := 0
	for i := range 256 {
		if i == '\r' || i == '\n' {
			continue
		}
		b = append(b, byte(i))
		n++
		if n%32 == 0 {
			b = append(b, '\r', '\n')
		}
	}
	return append(b, '\r', '\n')
}

func TestConn_Body(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{name: "plain lines", body: "first\r\nsecond\r\nthird\r\n"},
		// nntp.md "Multi-line data blocks": the client removes one leading
		// '.' from every line that starts with "..".
		{name: "line starting with a dot", body: "a\r\n.hidden\r\nb\r\n"},
		{name: "first line starting with a dot", body: ".first\r\nsecond\r\n"},
		{name: "line that is only a dot", body: "a\r\n.\r\nb\r\n"},
		{name: "line that is two dots", body: "a\r\n..\r\nb\r\n"},
		{name: "line starting with two dots", body: "..x\r\n...y\r\n"},
		{name: "last line is only a dot", body: "a\r\n.\r\n"},
		{name: "dot inside a line is kept", body: "a.b\r\nc.\r\n"},
		{name: "empty lines", body: "a\r\n\r\n\r\nb\r\n"},
		{name: "empty body", body: ""},
		{name: "every byte value", body: string(allByteValues())},
		// nntp.md "Do not assume line length".
		{name: "very long line", body: strings.Repeat("x", 100_000) + "\r\n"},
		{name: "many lines", body: string(crlfBody("many", 30_000))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := nntptest.Start(t, nntptest.Config{})
			srv.AddArticle("msg@example", []byte(tt.body))
			conn := dial(t, clientConfig(srv))
			got, err := conn.Body(testCtx(t), "msg@example", nil)
			if err != nil {
				t.Fatalf("Body: %v", err)
			}
			if string(got) != tt.body {
				t.Errorf("Body returned %d bytes, want %d identical to the stored article", len(got), len(tt.body))
			}
			// The connection stays in sync for the next call.
			if _, err := conn.Date(testCtx(t)); err != nil {
				t.Errorf("Date after Body: %v", err)
			}
		})
	}
}

func TestConn_Body_AppendsToBuf(t *testing.T) {
	srv := nntptest.Start(t, nntptest.Config{})
	body := crlfBody("buf", 10)
	srv.AddArticle("a@x", body)
	conn := dial(t, clientConfig(srv))

	t.Run("reuses a buffer with spare capacity", func(t *testing.T) {
		buf := make([]byte, 5, 1<<16)
		copy(buf, "STALE")
		got, err := conn.Body(testCtx(t), "a@x", buf)
		if err != nil {
			t.Fatalf("Body: %v", err)
		}
		// "appended to buf[:0]": the old contents are overwritten, not kept.
		if string(got) != string(body) {
			t.Errorf("Body = %q, want %q", got, body)
		}
		if &got[0] != &buf[:1][0] {
			t.Error("Body allocated a new slice although buf had enough capacity")
		}
	})

	t.Run("grows a buffer that is too small", func(t *testing.T) {
		buf := make([]byte, 3, 4)
		got, err := conn.Body(testCtx(t), "a@x", buf)
		if err != nil {
			t.Fatalf("Body: %v", err)
		}
		if string(got) != string(body) {
			t.Errorf("Body = %q, want %q", got, body)
		}
	})

	t.Run("nil buffer", func(t *testing.T) {
		got, err := conn.Body(testCtx(t), "a@x", nil)
		if err != nil {
			t.Fatalf("Body: %v", err)
		}
		if string(got) != string(body) {
			t.Errorf("Body = %q, want %q", got, body)
		}
	})

	t.Run("returned slice can be passed back in", func(t *testing.T) {
		var buf []byte
		for i := range 3 {
			var err error
			buf, err = conn.Body(testCtx(t), "a@x", buf)
			if err != nil {
				t.Fatalf("Body %d: %v", i, err)
			}
			if string(buf) != string(body) {
				t.Fatalf("Body %d = %q, want %q", i, buf, body)
			}
		}
	})
}

func TestConn_WireFormat(t *testing.T) {
	var log lineLog
	srv := startRaw(t, scripted("200 ready", &log, func(line string) (string, bool) {
		verb, arg, _ := strings.Cut(line, " ")
		switch verb {
		case "BODY":
			return "222 0 " + arg + "\r\ndata\r\n.\r\n", false
		case "STAT":
			return "223 0 " + arg + "\r\n", false
		case "DATE":
			return "111 20240131235959\r\n", false
		case "GROUP":
			return "211 5 10 14 " + arg + "\r\n", false
		case "QUIT":
			return "205 bye\r\n", true
		}
		return "500 what\r\n", false
	}))
	conn := dial(t, rawConfig(srv))
	ctx := testCtx(t)
	if _, err := conn.Body(ctx, "part1of2.abc@example.com", nil); err != nil {
		t.Fatalf("Body: %v", err)
	}
	if err := conn.Stat(ctx, "part1of2.abc@example.com"); err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if _, err := conn.Date(ctx); err != nil {
		t.Fatalf("Date: %v", err)
	}
	if _, err := conn.Group(ctx, "alt.binaries.test"); err != nil {
		t.Fatalf("Group: %v", err)
	}
	// nntp.md: "Message-ids are sent with angle brackets ... NZB files store
	// them without brackets, so add them." Commands end in CRLF (the raw
	// server strips it; a bare LF would still parse, so check the shape only).
	want := []string{
		"BODY <part1of2.abc@example.com>",
		"STAT <part1of2.abc@example.com>",
		"DATE",
		"GROUP alt.binaries.test",
	}
	if got := log.all(); !reflect.DeepEqual(got, want) {
		t.Errorf("client sent %q, want %q", got, want)
	}
}

func TestConn_CommandsEndWithCRLF(t *testing.T) {
	got := make(chan string, 1)
	srv := startRaw(t, func(c net.Conn) {
		_, _ = io.WriteString(c, "200 ready\r\n")
		line, err := bufio.NewReader(c).ReadString('\n')
		if err != nil {
			return
		}
		got <- line
		_, _ = io.WriteString(c, "223 0 <a@x>\r\n")
		_, _ = io.Copy(io.Discard, c)
	})
	conn := dial(t, rawConfig(srv))
	if err := conn.Stat(testCtx(t), "a@x"); err != nil {
		t.Fatalf("Stat: %v", err)
	}
	// RFC 3977 §3.1: lines end with CRLF.
	if line := <-got; line != "STAT <a@x>\r\n" {
		t.Errorf("command line = %q, want %q", line, "STAT <a@x>\r\n")
	}
}

func TestConn_Body_Missing(t *testing.T) {
	srv := nntptest.Start(t, nntptest.Config{})
	srv.AddArticle("have@x", []byte("data\r\n"))
	conn := dial(t, clientConfig(srv))
	ctx := testCtx(t)

	_, err := conn.Body(ctx, "gone@x", nil)
	if !errors.Is(err, nntp.ErrNoSuchArticle) {
		t.Fatalf("Body error = %v, want ErrNoSuchArticle", err)
	}
	var re *nntp.ResponseError
	if !errors.As(err, &re) {
		t.Fatalf("Body error %v does not wrap a *ResponseError", err)
	}
	if re.Code != 430 {
		t.Errorf("ResponseError.Code = %d, want 430", re.Code)
	}

	// 430 is an answer, not a failure: the connection stays usable.
	got, err := conn.Body(ctx, "have@x", nil)
	if err != nil || string(got) != "data\r\n" {
		t.Errorf("Body after 430 = %q, %v", got, err)
	}
}

func TestConn_Body_UnexpectedStatus(t *testing.T) {
	srv := startRaw(t, scripted("200 ready", nil, func(line string) (string, bool) {
		switch {
		case strings.HasPrefix(line, "BODY <bad"):
			return "500 what is that\r\n", false
		case strings.HasPrefix(line, "BODY"):
			return "222 0 <ok@x>\r\nfine\r\n.\r\n", false
		}
		return "500 what\r\n", false
	}))
	conn := dial(t, rawConfig(srv))
	ctx := testCtx(t)
	_, err := conn.Body(ctx, "bad@x", nil)
	var re *nntp.ResponseError
	if !errors.As(err, &re) {
		t.Fatalf("Body error = %v, want a *ResponseError", err)
	}
	if re.Code != 500 || re.Msg != "what is that" {
		t.Errorf("ResponseError = {%d %q}, want {500 %q}", re.Code, re.Msg, "what is that")
	}
	for _, s := range []error{nntp.ErrNoSuchArticle, nntp.ErrAuthRequired, nntp.ErrAuthFailed, nntp.ErrTooManyConnections, nntp.ErrServiceUnavailable} {
		if errors.Is(err, s) {
			t.Errorf("500 must not match %v", s)
		}
	}
	// A single-line error reply leaves the stream in sync.
	got, err := conn.Body(ctx, "good@x", nil)
	if err != nil || string(got) != "fine\r\n" {
		t.Errorf("Body after 500 = %q, %v", got, err)
	}
}

func TestConn_Body_MalformedReplies(t *testing.T) {
	tests := []struct {
		name  string
		reply string
	}{
		{name: "not a status line", reply: "hello there\r\n"},
		{name: "status line without a number", reply: "xyz abc\r\n"},
		{name: "body that is never terminated", reply: "222 0 <a@x>\r\nno terminator\r\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// The server answers once and closes the connection, so a client
			// waiting for a terminator sees EOF rather than hanging.
			srv := startRaw(t, scripted("200 ready", nil, func(line string) (string, bool) {
				return tt.reply, true
			}))
			conn := dial(t, rawConfig(srv))
			_, err := conn.Body(testCtx(t), "a@x", nil)
			if err == nil {
				t.Fatal("Body succeeded on a malformed reply")
			}
			if tt.name == "body that is never terminated" && !errors.Is(err, nntp.ErrConnectionLost) {
				t.Errorf("Body error = %v, want ErrConnectionLost for a truncated body", err)
			}
		})
	}
}

// streamBody returns a handler that answers the first BODY with a body of
// exactly total bytes made of 1024-byte lines (the last one shorter).
func streamBody(total int) func(net.Conn) {
	return func(c net.Conn) {
		r := bufio.NewReader(c)
		if _, err := io.WriteString(c, "200 ready\r\n"); err != nil {
			return
		}
		if _, err := r.ReadString('\n'); err != nil {
			return
		}
		w := bufio.NewWriterSize(c, 64<<10)
		_, _ = w.WriteString("222 0 <big@x>\r\n")
		line := strings.Repeat("a", 1022) + "\r\n"
		for remaining := total; remaining > 0; {
			n := min(remaining, len(line))
			l := line
			if n < len(line) {
				// A short final line still ends with CRLF.
				l = strings.Repeat("a", max(n-2, 0)) + "\r\n"
			}
			if _, err := w.WriteString(l); err != nil {
				return
			}
			remaining -= n
		}
		_, _ = w.WriteString(".\r\n")
		_ = w.Flush()
		_, _ = io.Copy(io.Discard, c)
	}
}

func TestConn_Body_MaxBodySize(t *testing.T) {
	t.Run("exactly MaxBodySize is accepted", func(t *testing.T) {
		srv := startRaw(t, streamBody(nntp.MaxBodySize))
		conn := dial(t, rawConfig(srv))
		got, err := conn.Body(testCtx(t), "big@x", nil)
		if err != nil {
			t.Fatalf("Body: %v", err)
		}
		if len(got) != nntp.MaxBodySize {
			t.Errorf("len(Body) = %d, want %d", len(got), nntp.MaxBodySize)
		}
	})

	t.Run("one line over MaxBodySize is rejected", func(t *testing.T) {
		srv := startRaw(t, streamBody(nntp.MaxBodySize+2))
		conn := dial(t, rawConfig(srv))
		_, err := conn.Body(testCtx(t), "big@x", nil)
		if !errors.Is(err, nntp.ErrBodyTooLarge) {
			t.Fatalf("Body error = %v, want ErrBodyTooLarge", err)
		}
		// errors.go: "The connection is closed because the rest of the body
		// cannot be skipped cheaply", so the Conn is unusable afterwards.
		if _, err := conn.Date(testCtx(t)); err == nil {
			t.Error("Date succeeded on a connection that returned ErrBodyTooLarge")
		}
	})
}

// ---------------------------------------------------------------------------
// Stat, Date, Group
// ---------------------------------------------------------------------------

func TestConn_Stat(t *testing.T) {
	srv := nntptest.Start(t, nntptest.Config{})
	srv.AddArticle("here@x", []byte("data\r\n"))
	conn := dial(t, clientConfig(srv))
	ctx := testCtx(t)

	if err := conn.Stat(ctx, "here@x"); err != nil {
		t.Errorf("Stat existing: %v", err)
	}
	err := conn.Stat(ctx, "gone@x")
	if !errors.Is(err, nntp.ErrNoSuchArticle) {
		t.Errorf("Stat missing error = %v, want ErrNoSuchArticle", err)
	}
	var re *nntp.ResponseError
	if !errors.As(err, &re) || re.Code != 430 {
		t.Errorf("Stat missing error = %v, want a *ResponseError with code 430", err)
	}
	if got := srv.Stats().Commands["STAT"]; got != 2 {
		t.Errorf("server saw %d STAT commands, want 2", got)
	}
	if got := srv.Stats().Commands["BODY"]; got != 0 {
		t.Errorf("Stat sent %d BODY commands, want 0", got)
	}
}

func TestConn_Date(t *testing.T) {
	t.Run("against the fake server", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{})
		conn := dial(t, clientConfig(srv))
		got, err := conn.Date(testCtx(t))
		if err != nil {
			t.Fatalf("Date: %v", err)
		}
		// RFC 3977 §7.1: DATE is UTC; the fake sends the current time.
		if d := time.Since(got); d < -time.Minute || d > time.Minute {
			t.Errorf("Date = %v, %v away from now", got, d)
		}
	})

	t.Run("parses yyyymmddhhmmss as UTC", func(t *testing.T) {
		srv := startRaw(t, scripted("200 ready", nil, func(line string) (string, bool) {
			if line == "DATE" {
				return "111 20240131235959\r\n", false
			}
			return "500 what\r\n", false
		}))
		conn := dial(t, rawConfig(srv))
		got, err := conn.Date(testCtx(t))
		if err != nil {
			t.Fatalf("Date: %v", err)
		}
		want := time.Date(2024, 1, 31, 23, 59, 59, 0, time.UTC)
		if !got.Equal(want) {
			t.Errorf("Date = %v, want %v", got, want)
		}
	})

	t.Run("unparsable date is an error", func(t *testing.T) {
		srv := startRaw(t, scripted("200 ready", nil, func(line string) (string, bool) {
			return "111 yesterday\r\n", false
		}))
		conn := dial(t, rawConfig(srv))
		if _, err := conn.Date(testCtx(t)); err == nil {
			t.Error("Date accepted an unparsable timestamp")
		}
	})
}

func TestConn_Group(t *testing.T) {
	t.Run("against the fake server", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{})
		conn := dial(t, clientConfig(srv))
		info, err := conn.Group(testCtx(t), "alt.binaries.test")
		if err != nil {
			t.Fatalf("Group: %v", err)
		}
		if info.Name != "alt.binaries.test" {
			t.Errorf("Name = %q, want alt.binaries.test", info.Name)
		}
		if info.Count < 0 || info.Low > info.High+1 {
			t.Errorf("implausible group info %+v", info)
		}
	})

	t.Run("parses the 211 fields", func(t *testing.T) {
		srv := startRaw(t, scripted("200 ready", nil, func(line string) (string, bool) {
			switch line {
			case "GROUP alt.test":
				// RFC 3977 §6.1.1: 211 number low high group.
				return "211 5 10 14 alt.test\r\n", false
			case "GROUP alt.missing":
				return "411 no such group\r\n", false
			}
			return "500 what\r\n", false
		}))
		conn := dial(t, rawConfig(srv))
		info, err := conn.Group(testCtx(t), "alt.test")
		if err != nil {
			t.Fatalf("Group: %v", err)
		}
		if want := (nntp.GroupInfo{Name: "alt.test", Count: 5, Low: 10, High: 14}); info != want {
			t.Errorf("Group = %+v, want %+v", info, want)
		}

		_, err = conn.Group(testCtx(t), "alt.missing")
		var re *nntp.ResponseError
		if !errors.As(err, &re) || re.Code != 411 {
			t.Errorf("Group missing error = %v, want a *ResponseError with code 411", err)
		}
	})
}

// ---------------------------------------------------------------------------
// Pipelining
// ---------------------------------------------------------------------------

func TestConn_Pipelining(t *testing.T) {
	tests := []struct {
		name  string
		depth int // Config.PipelineDepth
		eff   int // effective depth
	}{
		{name: "depth 2", depth: 2, eff: 2},
		{name: "depth 4", depth: 4, eff: 4},
		{name: "depth 8", depth: 8, eff: 8},
		// config.go: zero means DefaultPipelineDepth.
		{name: "zero means the default", depth: 0, eff: nntp.DefaultPipelineDepth},
		// Depth 1 degenerates to request/response.
		{name: "depth 1", depth: 1, eff: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Delay makes responses slow, so callers pile up on the Conn.
			srv := nntptest.Start(t, nntptest.Config{Delay: 30 * time.Millisecond})
			calls := 2 * tt.eff
			bodies := make([][]byte, calls)
			for i := range calls {
				id := "art" + itoa(i) + "@x"
				bodies[i] = crlfBody(id, 4+i)
				srv.AddArticle(id, bodies[i])
			}
			cfg := clientConfig(srv)
			cfg.PipelineDepth = tt.depth
			conn := dial(t, cfg)

			var wg sync.WaitGroup
			got := make([][]byte, calls)
			errs := make([]error, calls)
			for i := range calls {
				wg.Go(func() {
					got[i], errs[i] = conn.Body(testCtx(t), "art"+itoa(i)+"@x", nil)
				})
			}
			wg.Wait()

			for i := range calls {
				if errs[i] != nil {
					t.Errorf("call %d: %v", i, errs[i])
					continue
				}
				// Responses are matched to callers in order; a mix-up would
				// hand a caller another article.
				if string(got[i]) != string(bodies[i]) {
					t.Errorf("call %d got the wrong body: %.60q", i, got[i])
				}
			}
			st := srv.Stats()
			if st.Commands["BODY"] != calls {
				t.Errorf("server saw %d BODY commands, want %d", st.Commands["BODY"], calls)
			}
			if tt.eff > 1 && st.MaxPipelined < 2 {
				t.Errorf("MaxPipelined = %d, want >= 2: the client did not pipeline", st.MaxPipelined)
			}
			if st.MaxPipelined > tt.eff {
				t.Errorf("MaxPipelined = %d, want <= PipelineDepth %d", st.MaxPipelined, tt.eff)
			}
		})
	}
}

func TestConn_Pipelining_MixedCommands(t *testing.T) {
	srv := nntptest.Start(t, nntptest.Config{Delay: 10 * time.Millisecond})
	srv.AddArticle("one@x", []byte("1\r\n"))
	srv.AddArticle("three@x", []byte("3\r\n"))
	conn := dial(t, clientConfig(srv))

	var wg sync.WaitGroup
	check := func(name string, fn func() error, want error) {
		wg.Go(func() {
			err := fn()
			if want == nil && err != nil || want != nil && !errors.Is(err, want) {
				t.Errorf("%s: error = %v, want %v", name, err, want)
			}
		})
	}
	for range 5 {
		check("body one", func() error {
			b, err := conn.Body(testCtx(t), "one@x", nil)
			if err == nil && string(b) != "1\r\n" {
				t.Errorf("body one = %q", b)
			}
			return err
		}, nil)
		check("body missing", func() error {
			_, err := conn.Body(testCtx(t), "two@x", nil)
			return err
		}, nntp.ErrNoSuchArticle)
		check("stat three", func() error { return conn.Stat(testCtx(t), "three@x") }, nil)
		check("date", func() error { _, err := conn.Date(testCtx(t)); return err }, nil)
	}
	wg.Wait()
}

// ---------------------------------------------------------------------------
// Cancellation
// ---------------------------------------------------------------------------

func TestConn_Body_ContextCancel(t *testing.T) {
	srv := nntptest.Start(t, nntptest.Config{Delay: 300 * time.Millisecond})
	srv.AddArticle("a@x", crlfBody("a", 5))
	srv.AddArticle("b@x", crlfBody("b", 6))
	srv.AddArticle("c@x", crlfBody("c", 7))
	conn := dial(t, clientConfig(srv))

	ctxA, cancelA := context.WithCancel(testCtx(t))
	defer cancelA()
	errA := make(chan error, 1)
	go func() {
		_, err := conn.Body(ctxA, "a@x", nil)
		errA <- err
	}()
	type result struct {
		body []byte
		err  error
	}
	resB := make(chan result, 1)
	go func() {
		b, err := conn.Body(testCtx(t), "b@x", nil)
		resB <- result{b, err}
	}()
	// Both commands are in flight at the server.
	waitCommands(t, srv, "BODY", 2)

	start := time.Now()
	cancelA()
	select {
	case err := <-errA:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("cancelled Body error = %v, want context.Canceled", err)
		}
		// "A caller whose context is cancelled gets ctx.Err() at once": well
		// before the 300 ms the server needs to answer.
		if elapsed := time.Since(start); elapsed > 200*time.Millisecond {
			t.Errorf("cancelled Body returned after %v, want it to return at once", elapsed)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancelled Body did not return")
	}

	// The other in-flight caller is unaffected and gets its own article.
	select {
	case r := <-resB:
		if r.err != nil || string(r.body) != string(crlfBody("b", 6)) {
			t.Errorf("Body b = %.40q, %v; want article b", r.body, r.err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Body b did not return")
	}

	// conn.go: the cancelled call's response is read and discarded, so the
	// next call on the same Conn still returns the right article.
	got, err := conn.Body(testCtx(t), "c@x", nil)
	if err != nil || string(got) != string(crlfBody("c", 7)) {
		t.Errorf("Body c after a cancelled call = %.40q, %v; want article c", got, err)
	}
}

func TestConn_Body_ContextAlreadyDone(t *testing.T) {
	srv := nntptest.Start(t, nntptest.Config{})
	srv.AddArticle("a@x", []byte("a\r\n"))
	conn := dial(t, clientConfig(srv))

	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := conn.Body(cancelled, "a@x", nil); !errors.Is(err, context.Canceled) {
		t.Errorf("Body with a cancelled context: error = %v, want context.Canceled", err)
	}
	expired, cancel2 := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel2()
	if _, err := conn.Body(expired, "a@x", nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Body with an expired context: error = %v, want context.DeadlineExceeded", err)
	}
	// The Conn is still good.
	got, err := conn.Body(testCtx(t), "a@x", nil)
	if err != nil || string(got) != "a\r\n" {
		t.Errorf("Body afterwards = %q, %v", got, err)
	}
}

func TestConn_Body_ContextDeadline(t *testing.T) {
	srv := nntptest.Start(t, nntptest.Config{Delay: 300 * time.Millisecond})
	srv.AddArticle("a@x", []byte("a\r\n"))
	srv.AddArticle("b@x", []byte("b\r\n"))
	conn := dial(t, clientConfig(srv))

	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := conn.Body(ctx, "a@x", nil)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Body error = %v, want context.DeadlineExceeded", err)
	}
	if elapsed := time.Since(start); elapsed > 250*time.Millisecond {
		t.Errorf("Body returned after %v, want about 50ms", elapsed)
	}
	got, err := conn.Body(testCtx(t), "b@x", nil)
	if err != nil || string(got) != "b\r\n" {
		t.Errorf("Body after a timed-out call = %q, %v", got, err)
	}
}

// ---------------------------------------------------------------------------
// Connection loss and Close
// ---------------------------------------------------------------------------

func TestConn_ConnectionLost_CloseConnections(t *testing.T) {
	srv := nntptest.Start(t, nntptest.Config{Delay: 400 * time.Millisecond})
	const calls = 3
	for i := range calls {
		srv.AddArticle("art"+itoa(i)+"@x", crlfBody("lost"+itoa(i), 5))
	}
	conn := dial(t, clientConfig(srv))

	errs := make([]error, calls)
	var wg sync.WaitGroup
	for i := range calls {
		wg.Go(func() {
			_, errs[i] = conn.Body(testCtx(t), "art"+itoa(i)+"@x", nil)
		})
	}
	waitCommands(t, srv, "BODY", calls)
	srv.CloseConnections()
	wg.Wait()

	// conn.go: "every command in flight returns an error matching
	// ErrConnectionLost and the Conn is unusable."
	for i, err := range errs {
		if !errors.Is(err, nntp.ErrConnectionLost) {
			t.Errorf("in-flight call %d error = %v, want ErrConnectionLost", i, err)
		}
	}
	if _, err := conn.Body(testCtx(t), "art0@x", nil); !errors.Is(err, nntp.ErrConnectionLost) {
		t.Errorf("Body on a lost Conn error = %v, want ErrConnectionLost", err)
	}
	if _, err := conn.Date(testCtx(t)); !errors.Is(err, nntp.ErrConnectionLost) {
		t.Errorf("Date on a lost Conn error = %v, want ErrConnectionLost", err)
	}
}

func TestConn_ConnectionLost_DropNext(t *testing.T) {
	tests := []struct {
		name  string
		calls int
	}{
		{name: "single call", calls: 1},
		// The first response is cut and the connection closed, so the
		// calls pipelined behind it are lost too.
		{name: "pipelined calls behind the dropped one", calls: 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := nntptest.Start(t, nntptest.Config{Delay: 50 * time.Millisecond})
			for i := range tt.calls {
				srv.AddArticle("art"+itoa(i)+"@x", crlfBody("drop"+itoa(i), 2000))
			}
			srv.DropNext(1)
			conn := dial(t, clientConfig(srv))

			errs := make([]error, tt.calls)
			var wg sync.WaitGroup
			for i := range tt.calls {
				wg.Go(func() {
					_, errs[i] = conn.Body(testCtx(t), "art"+itoa(i)+"@x", nil)
				})
			}
			wg.Wait()
			for i, err := range errs {
				if !errors.Is(err, nntp.ErrConnectionLost) {
					t.Errorf("call %d error = %v, want ErrConnectionLost", i, err)
				}
			}
		})
	}
}

func TestConn_Close(t *testing.T) {
	t.Run("sends QUIT", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{})
		conn, err := nntp.Dial(testCtx(t), clientConfig(srv))
		if err != nil {
			t.Fatalf("Dial: %v", err)
		}
		if err := conn.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
		waitFor(t, 2*time.Second, "QUIT at the server", func() bool { return srv.Stats().Commands["QUIT"] == 1 })
	})

	t.Run("in-flight calls return ErrConnectionLost", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{Delay: 500 * time.Millisecond})
		srv.AddArticle("a@x", []byte("a\r\n"))
		conn, err := nntp.Dial(testCtx(t), clientConfig(srv))
		if err != nil {
			t.Fatalf("Dial: %v", err)
		}
		res := make(chan error, 1)
		go func() {
			_, err := conn.Body(testCtx(t), "a@x", nil)
			res <- err
		}()
		waitCommands(t, srv, "BODY", 1)
		start := time.Now()
		_ = conn.Close()
		if elapsed := time.Since(start); elapsed > 3*time.Second {
			t.Errorf("Close took %v, want it bounded by a short QUIT deadline", elapsed)
		}
		select {
		case err := <-res:
			if !errors.Is(err, nntp.ErrConnectionLost) {
				t.Errorf("in-flight Body error = %v, want ErrConnectionLost", err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("in-flight Body did not return after Close")
		}
	})

	t.Run("calls after Close fail", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{})
		srv.AddArticle("a@x", []byte("a\r\n"))
		conn, err := nntp.Dial(testCtx(t), clientConfig(srv))
		if err != nil {
			t.Fatalf("Dial: %v", err)
		}
		_ = conn.Close()
		if _, err := conn.Body(testCtx(t), "a@x", nil); err == nil {
			t.Error("Body succeeded after Close")
		}
		if err := conn.Stat(testCtx(t), "a@x"); err == nil {
			t.Error("Stat succeeded after Close")
		}
	})

	t.Run("Close against a server that ignores QUIT is bounded", func(t *testing.T) {
		srv := startRaw(t, scripted("200 ready", nil, func(string) (string, bool) { return "", false }))
		conn, err := nntp.Dial(testCtx(t), rawConfig(srv))
		if err != nil {
			t.Fatalf("Dial: %v", err)
		}
		start := time.Now()
		_ = conn.Close()
		if elapsed := time.Since(start); elapsed > 3*time.Second {
			t.Errorf("Close took %v against a silent server, want a short deadline", elapsed)
		}
	})
}

func TestConn_NoGoroutineLeak(t *testing.T) {
	t.Run("after Close", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{})
		srv.AddArticle("a@x", []byte("a\r\n"))
		baseline := runtime.NumGoroutine()

		conn, err := nntp.Dial(testCtx(t), clientConfig(srv))
		if err != nil {
			t.Fatalf("Dial: %v", err)
		}
		if _, err := conn.Body(testCtx(t), "a@x", nil); err != nil {
			t.Fatalf("Body: %v", err)
		}
		_ = conn.Close()
		waitNoGoroutineLeak(t, baseline)
	})

	t.Run("after the connection was lost", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{})
		baseline := runtime.NumGoroutine()

		conn, err := nntp.Dial(testCtx(t), clientConfig(srv))
		if err != nil {
			t.Fatalf("Dial: %v", err)
		}
		srv.CloseConnections()
		_, _ = conn.Date(testCtx(t))
		_ = conn.Close()
		waitNoGoroutineLeak(t, baseline)
	})

	t.Run("after a cancelled call", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{Delay: 100 * time.Millisecond})
		srv.AddArticle("a@x", []byte("a\r\n"))
		baseline := runtime.NumGoroutine()

		conn, err := nntp.Dial(testCtx(t), clientConfig(srv))
		if err != nil {
			t.Fatalf("Dial: %v", err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
		defer cancel()
		_, _ = conn.Body(ctx, "a@x", nil)
		_ = conn.Close()
		waitNoGoroutineLeak(t, baseline)
	})

	t.Run("after a failed Dial", func(t *testing.T) {
		srv := nntptest.Start(t, nntptest.Config{Greeting: 502})
		baseline := runtime.NumGoroutine()
		if conn, err := nntp.Dial(testCtx(t), clientConfig(srv)); err == nil {
			_ = conn.Close()
			t.Fatal("Dial succeeded")
		}
		waitNoGoroutineLeak(t, baseline)
	})
}
