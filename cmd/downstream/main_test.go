package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"downstream/internal/config"
)

func noEnv(string) (string, bool) { return "", false }

func TestLoadConfig(t *testing.T) {
	dir := t.TempDir()
	cfgFile := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfgFile, []byte("data_dir: /from/file\nlisten: :9000\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := func(k string) (string, bool) {
		if k == "DOWNSTREAM_DATA_DIR" {
			return "/from/env", true
		}
		return "", false
	}

	tests := []struct {
		name        string
		args        []string
		env         func(string) (string, bool)
		wantDataDir string
		wantListen  string
		wantErr     string
		wantErrIs   error
	}{
		{name: "file", args: []string{"--config", cfgFile}, env: noEnv, wantDataDir: "/from/file", wantListen: ":9000"},
		{name: "env beats file", args: []string{"--config", cfgFile}, env: env, wantDataDir: "/from/env", wantListen: ":9000"},
		{name: "flag beats env", args: []string{"--config", cfgFile, "--data-dir", "/from/flag"}, env: env, wantDataDir: "/from/flag", wantListen: ":9000"},
		{name: "explicit missing config", args: []string{"--config", filepath.Join(dir, "missing.yaml")}, env: noEnv, wantErr: "read config"},
		{name: "unknown flag", args: []string{"--nope"}, env: noEnv, wantErr: "flag provided but not defined"},
		{name: "stray argument", args: []string{"--config", cfgFile, "extra"}, env: noEnv, wantErr: "unexpected arguments"},
		{name: "help", args: []string{"-h"}, env: noEnv, wantErrIs: flag.ErrHelp},
		{name: "version skips the config file", args: []string{"--config", filepath.Join(dir, "missing.yaml"), "--version"}, env: noEnv, wantErrIs: errVersion},
		{name: "invalid value", args: []string{"--config", cfgFile}, env: func(k string) (string, bool) {
			return "loud", k == "DOWNSTREAM_LOG_LEVEL"
		}, wantErr: "log_level"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := loadConfig(tt.args, tt.env, io.Discard)
			switch {
			case tt.wantErrIs != nil:
				if !errors.Is(err, tt.wantErrIs) {
					t.Fatalf("err = %v, want %v", err, tt.wantErrIs)
				}
				return
			case tt.wantErr != "":
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want containing %q", err, tt.wantErr)
				}
				return
			case err != nil:
				t.Fatalf("err = %v", err)
			}
			if cfg.DataDir != tt.wantDataDir || cfg.Listen != tt.wantListen {
				t.Errorf("got data_dir=%q listen=%q, want %q %q", cfg.DataDir, cfg.Listen, tt.wantDataDir, tt.wantListen)
			}
		})
	}
}

// syncBuffer lets the test read logs while the server goroutines write them.
type syncBuffer struct {
	mu sync.Mutex
	sb strings.Builder
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.sb.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.sb.String()
}

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	return addr
}

// waitHealthy polls GET /api/health on addr until it answers 200 and fails
// the test with the logs when the server does not come up within 5 s.
func waitHealthy(ctx context.Context, t *testing.T, addr string, logs *syncBuffer) {
	t.Helper()
	url := "http://" + addr + "/api/health"
	deadline := time.Now().Add(5 * time.Second)
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("health status = %d", resp.StatusCode)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("server did not come up: %v\nlogs:\n%s", err, logs.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestRunServesAndShutsDown(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a real listener")
	}
	dataDir := filepath.Join(t.TempDir(), "data")
	addr := freeAddr(t)
	env := func(k string) (string, bool) {
		if k == "DOWNSTREAM_LISTEN" {
			return addr, true
		}
		return "", false
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var logs syncBuffer
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, []string{"--data-dir", dataDir}, env, io.Discard, &logs, requestGrace, shutdownTimeout)
	}()

	waitHealthy(ctx, t, addr, &logs)

	keyFile := filepath.Join(dataDir, config.APIKeyFile)
	key, err := os.ReadFile(keyFile)
	if err != nil {
		t.Fatalf("api key file: %v", err)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run() = %v", err)
		}
	case <-time.After(shutdownTimeout + time.Second):
		t.Fatal("run did not return after cancel")
	}

	out := logs.String()
	if strings.Contains(out, strings.TrimSpace(string(key))) {
		t.Error("the API key was logged")
	}
	for _, want := range []string{"generated API key", "listening", "stopped"} {
		if !strings.Contains(out, want) {
			t.Errorf("logs missing %q:\n%s", want, out)
		}
	}
}

// ROADMAP M10 "Daemon: shutdown grace period": after the signal, requests
// get the grace period to finish and are then cancelled, so a hanging
// request (here the caps fetch of POST /api/indexers/test, bounded only by
// search.DefaultTimeout) does not outlive shutdownTimeout.
func TestRunShutdownCancelsHangingRequest(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a real listener")
	}
	const grace = 200 * time.Millisecond
	const margin = 3 * time.Second

	arrived := make(chan struct{}, 1)
	release := make(chan struct{})
	hang := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case arrived <- struct{}{}:
		default:
		}
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	// Deferred calls run last-in first-out: release the handlers before
	// Close, which waits for them.
	defer hang.Close()
	defer close(release)

	dataDir := filepath.Join(t.TempDir(), "data")
	addr := freeAddr(t)
	env := func(k string) (string, bool) {
		if k == "DOWNSTREAM_LISTEN" {
			return addr, true
		}
		return "", false
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var logs syncBuffer
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, []string{"--data-dir", dataDir}, env, io.Discard, &logs, grace, shutdownTimeout)
	}()
	waitHealthy(ctx, t, addr, &logs)

	key, err := os.ReadFile(filepath.Join(dataDir, config.APIKeyFile))
	if err != nil {
		t.Fatalf("api key file: %v", err)
	}
	body, err := json.Marshal(map[string]any{"name": "Hanging", "url": hang.URL, "apiKey": "secret", "enabled": true})
	if err != nil {
		t.Fatal(err)
	}

	type outcome struct {
		status int
		err    error
	}
	reqDone := make(chan outcome, 1)
	reqCtx, reqCancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer reqCancel()
	go func() {
		req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, "http://"+addr+"/api/indexers/test", bytes.NewReader(body))
		if err != nil {
			reqDone <- outcome{err: err}
			return
		}
		req.Header.Set("X-Api-Key", strings.TrimSpace(string(key)))
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			reqDone <- outcome{err: err}
			return
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		reqDone <- outcome{status: resp.StatusCode}
	}()

	select {
	case <-arrived:
	case r := <-reqDone:
		t.Fatalf("request ended before it reached the indexer: status %d, err %v\nlogs:\n%s", r.status, r.err, logs.String())
	case <-time.After(5 * time.Second):
		t.Fatalf("the indexer test never reached the hanging server\nlogs:\n%s", logs.String())
	}

	start := time.Now()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run() = %v after %v\nlogs:\n%s", err, time.Since(start), logs.String())
		}
	case <-time.After(grace + margin):
		t.Fatalf("run did not return within %v (grace %v) of the signal\nlogs:\n%s", grace+margin, grace, logs.String())
	}
	if elapsed := time.Since(start); elapsed < grace/2 {
		t.Errorf("run returned after %v, before the grace period of %v could have run out", elapsed, grace)
	}

	select {
	case r := <-reqDone:
		t.Logf("in-flight request ended: status %d, err %v", r.status, r.err)
	case <-time.After(2 * time.Second):
		t.Error("the in-flight request did not finish after run returned")
	}
	if out := logs.String(); !strings.Contains(out, "stopped") {
		t.Errorf("logs missing %q:\n%s", "stopped", out)
	}
}

func TestRunVersion(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "data")
	var out, logs bytes.Buffer
	if err := run(t.Context(), []string{"--version", "--data-dir", dataDir}, noEnv, &out, &logs, requestGrace, shutdownTimeout); err != nil {
		t.Fatalf("run(--version) = %v", err)
	}
	if want := "downstream " + version + "\n"; out.String() != want {
		t.Errorf("stdout = %q, want %q", out.String(), want)
	}
	if logs.Len() != 0 {
		t.Errorf("--version wrote logs: %q", logs.String())
	}
	if _, err := os.Stat(dataDir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("--version touched the data dir: stat err = %v", err)
	}
}

// ROADMAP M10 review: cancelling request contexts does not unblock a
// handler that is stuck reading a request body, so a client that stalls in
// the middle of an upload keeps srv.Shutdown waiting. Once the shutdown
// timeout has passed, run closes the remaining connections, logs a warning
// and still returns nil.
func TestRunShutdownClosesStalledUpload(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a real listener")
	}
	const grace = 100 * time.Millisecond
	const timeout = 300 * time.Millisecond
	const margin = 3 * time.Second

	dataDir := filepath.Join(t.TempDir(), "data")
	addr := freeAddr(t)
	env := func(k string) (string, bool) {
		if k == "DOWNSTREAM_LISTEN" {
			return addr, true
		}
		return "", false
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var logs syncBuffer
	done := make(chan error, 1)
	go func() { done <- run(ctx, []string{"--data-dir", dataDir}, env, io.Discard, &logs, grace, timeout) }()
	waitHealthy(ctx, t, addr, &logs)

	key, err := os.ReadFile(filepath.Join(dataDir, config.APIKeyFile))
	if err != nil {
		t.Fatalf("api key file: %v", err)
	}

	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if err := conn.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	// Expect: 100-continue makes the server answer "100 Continue" when the
	// handler first reads the body, so the test knows the upload handler is
	// blocked in its body read before it sends the signal.
	head := "POST /api/nzb HTTP/1.1\r\n" +
		"Host: " + addr + "\r\n" +
		"X-Api-Key: " + strings.TrimSpace(string(key)) + "\r\n" +
		"Content-Type: multipart/form-data; boundary=xyz\r\n" +
		"Content-Length: 1048576\r\n" +
		"Expect: 100-continue\r\n\r\n"
	if _, err := io.WriteString(conn, head); err != nil {
		t.Fatal(err)
	}
	br := bufio.NewReader(conn)
	status, err := br.ReadString('\n')
	if err != nil {
		t.Fatalf("read interim response: %v\nlogs:\n%s", err, logs.String())
	}
	if !strings.HasPrefix(status, "HTTP/1.1 100") {
		t.Fatalf("interim response = %q, want 100 Continue\nlogs:\n%s", status, logs.String())
	}
	// Start the body and stall: the handler now waits for the rest.
	if _, err := io.WriteString(conn, "--xyz\r\nContent-Disposition: form-data; name=\"files\"; filename=\"a.nzb\"\r\n\r\n<?xml"); err != nil {
		t.Fatal(err)
	}

	start := time.Now()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run() = %v after %v\nlogs:\n%s", err, time.Since(start), logs.String())
		}
	case <-time.After(grace + timeout + margin):
		t.Fatalf("run did not return within %v of the signal\nlogs:\n%s", grace+timeout+margin, logs.String())
	}
	if elapsed := time.Since(start); elapsed < timeout/2 {
		t.Errorf("run returned after %v, before the shutdown timeout of %v could have run out", elapsed, timeout)
	}

	// The stalled connection was closed by the server.
	if _, err := io.ReadAll(br); err != nil && !errors.Is(err, net.ErrClosed) {
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			t.Errorf("the stalled connection is still open after run returned: %v", err)
		}
	}
	out := logs.String()
	for _, want := range []string{"level=WARN", "shutdown timeout", "stopped"} {
		if !strings.Contains(out, want) {
			t.Errorf("logs missing %q:\n%s", want, out)
		}
	}
}
