package api

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"downstream/internal/nntp/nntptest"
	"downstream/internal/store"
)

// docs/api.md "Settings": a server test with tls on against a port that
// speaks plain text fails with error code "tls", not "unreachable". The
// crypto/tls handshake error is a tls.RecordHeaderError VALUE ("first record
// does not look like a TLS handshake").
func TestTestServerTLSOnPlainPort(t *testing.T) {
	plain := nntptest.Start(t, nntptest.Config{})
	env := newEnv(t, envOpts{notRunning: true})
	input := map[string]any{
		"name":        "Plain",
		"host":        plain.Host(),
		"port":        plain.Port(),
		"tls":         true,
		"connections": 2,
		"priority":    0,
		"enabled":     true,
	}

	r := env.send(t, http.MethodPost, "/api/servers/test", input).want(t, http.StatusOK).object(t)
	assertKeys(t, "ServerTestResult", r, "ok", "connections", "error", "message")
	if boolean(t, "result", r, "ok") {
		t.Error("ok = true, want false")
	}
	assertNull(t, "result", r, "connections")
	if got := str(t, "result", r, "error"); got != "tls" {
		t.Errorf("error = %q, want %q (message %q)", got, "tls", r["message"])
	}
	wantMsg := fmt.Sprintf("The secure connection to %s failed. Check the port, and that the server's certificate is valid.", plain.Host())
	if got := str(t, "result", r, "message"); got != wantMsg {
		t.Errorf("message = %q, want %q", got, wantMsg)
	}
}

// describeConnectionError maps every kind of TLS error crypto/tls and
// crypto/x509 return, as values or pointers and wrapped, to "tls".
func TestDescribeConnectionErrorTLS(t *testing.T) {
	srv := store.Server{Host: "news.example.com", Port: 563, TLS: true}
	const wantMsg = "The secure connection to news.example.com failed. Check the port, and that the server's certificate is valid."
	const wantUnreachable = "Could not connect to news.example.com on port 563. Check the host and port."

	tests := []struct {
		name     string
		err      error
		wantCode string
		wantMsg  string
	}{
		{
			name:     "record header error value wrapped",
			err:      fmt.Errorf("test connection: dial 127.0.0.1:39595: tls handshake: %w", tls.RecordHeaderError{Msg: "first record does not look like a TLS handshake"}),
			wantCode: "tls", wantMsg: wantMsg,
		},
		{
			name:     "record header error value bare",
			err:      tls.RecordHeaderError{Msg: "first record does not look like a TLS handshake"},
			wantCode: "tls", wantMsg: wantMsg,
		},
		{
			name:     "record header error pointer wrapped",
			err:      fmt.Errorf("handshake: %w", &tls.RecordHeaderError{Msg: "oversized record received"}),
			wantCode: "tls", wantMsg: wantMsg,
		},
		{
			name:     "alert error",
			err:      fmt.Errorf("tls handshake: %w", tls.AlertError(40)),
			wantCode: "tls", wantMsg: wantMsg,
		},
		{
			name:     "certificate verification error",
			err:      fmt.Errorf("tls handshake: %w", &tls.CertificateVerificationError{Err: x509.UnknownAuthorityError{}}),
			wantCode: "tls", wantMsg: wantMsg,
		},
		{
			name:     "unknown authority",
			err:      fmt.Errorf("tls handshake: %w", x509.UnknownAuthorityError{}),
			wantCode: "tls", wantMsg: wantMsg,
		},
		{
			name:     "hostname mismatch",
			err:      fmt.Errorf("tls handshake: %w", x509.HostnameError{Certificate: &x509.Certificate{}, Host: "news.example.com"}),
			wantCode: "tls", wantMsg: wantMsg,
		},
		{
			name:     "invalid certificate",
			err:      fmt.Errorf("tls handshake: %w", x509.CertificateInvalidError{Reason: x509.Expired}),
			wantCode: "tls", wantMsg: wantMsg,
		},
		{
			name:     "other error is unreachable",
			err:      fmt.Errorf("dial: %w", errors.New("connection refused")),
			wantCode: "unreachable", wantMsg: wantUnreachable,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, msg := describeConnectionError(srv, tt.err)
			if code != tt.wantCode {
				t.Errorf("code = %q, want %q", code, tt.wantCode)
			}
			if msg != tt.wantMsg {
				t.Errorf("message = %q, want %q", msg, tt.wantMsg)
			}
		})
	}
}
