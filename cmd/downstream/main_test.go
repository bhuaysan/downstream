package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"io"
	"net"
	"net/http"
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
	go func() { done <- run(ctx, []string{"--data-dir", dataDir}, env, io.Discard, &logs) }()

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
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("server did not come up: %v\nlogs:\n%s", err, logs.String())
		}
		time.Sleep(20 * time.Millisecond)
	}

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

func TestRunVersion(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "data")
	var out, logs bytes.Buffer
	if err := run(t.Context(), []string{"--version", "--data-dir", dataDir}, noEnv, &out, &logs); err != nil {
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
