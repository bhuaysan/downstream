package config

import (
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func envMap(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) {
		v, ok := m[k]
		return v, ok
	}
}

func writeFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoad(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "nope.yaml")

	tests := []struct {
		name     string
		file     string // file content; "" means use path as given
		path     string
		required bool
		env      map[string]string
		want     Config
		wantErr  string
	}{
		{
			name: "missing optional file gives defaults",
			path: missing,
			want: Default(),
		},
		{
			name:     "missing required file is an error",
			path:     missing,
			required: true,
			wantErr:  "read config",
		},
		{
			name: "empty path gives defaults",
			path: "",
			want: Default(),
		},
		{
			name: "empty file gives defaults",
			file: "\n",
			want: Default(),
		},
		{
			name: "file overrides defaults",
			file: "listen: 127.0.0.1:9000\ndata_dir: /srv/ds\napi_key: test.key.alpha.01\nlog_level: debug\n",
			want: Config{Listen: "127.0.0.1:9000", DataDir: "/srv/ds", APIKey: "test.key.alpha.01", LogLevel: "debug"},
		},
		{
			name: "partial file keeps other defaults",
			file: "listen: :9999\n",
			want: Config{Listen: ":9999", DataDir: "./data", LogLevel: "info"},
		},
		{
			name: "env overrides file",
			file: "listen: :9000\nlog_level: debug\n",
			env: map[string]string{
				"DOWNSTREAM_LISTEN":    ":7000",
				"DOWNSTREAM_DATA_DIR":  "/env/data",
				"DOWNSTREAM_API_KEY":   "test.key.env.0001",
				"DOWNSTREAM_LOG_LEVEL": "warn",
			},
			want: Config{Listen: ":7000", DataDir: "/env/data", APIKey: "test.key.env.0001", LogLevel: "warn"},
		},
		{
			name: "empty env is ignored",
			file: "listen: :9000\napi_key: test.key.alpha.01\n",
			env:  map[string]string{"DOWNSTREAM_LISTEN": "", "DOWNSTREAM_API_KEY": ""},
			want: Config{Listen: ":9000", DataDir: "./data", APIKey: "test.key.alpha.01", LogLevel: "info"},
		},
		{
			name:    "unknown field is rejected",
			file:    "listn: :9000\n",
			wantErr: "field listn not found",
		},
		{
			name:    "invalid yaml",
			file:    "listen: [\n",
			wantErr: "parse config",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := tt.path
			if tt.file != "" {
				path = writeFile(t, tt.file)
			}
			got, err := Load(path, tt.required, envMap(tt.env))
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("Load() error = %v, want containing %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load() error = %v", err)
			}
			if got != tt.want {
				t.Errorf("Load() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestValidate(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(*Config)
		wantErr string
	}{
		{name: "defaults are valid", mutate: func(*Config) {}},
		{name: "host and port", mutate: func(c *Config) { c.Listen = "0.0.0.0:8080" }},
		{name: "ipv6", mutate: func(c *Config) { c.Listen = "[::1]:8080" }},
		{name: "listen without port", mutate: func(c *Config) { c.Listen = "localhost" }, wantErr: "listen"},
		{name: "listen with bad port", mutate: func(c *Config) { c.Listen = ":http-alt" }, wantErr: "listen"},
		{name: "listen port out of range", mutate: func(c *Config) { c.Listen = ":70000" }, wantErr: "listen"},
		{name: "empty data dir", mutate: func(c *Config) { c.DataDir = "" }, wantErr: "data_dir"},
		{name: "bad log level", mutate: func(c *Config) { c.LogLevel = "loud" }, wantErr: "log_level"},
		{name: "short api key", mutate: func(c *Config) { c.APIKey = "short" }, wantErr: "api_key"},
		{name: "api key with whitespace", mutate: func(c *Config) { c.APIKey = "abcdefgh ijklmnop" }, wantErr: "api_key"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := Default()
			tt.mutate(&c)
			err := c.Validate()
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("Validate() error = %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("Validate() error = %v, want containing %q", err, tt.wantErr)
			}
		})
	}
}

func TestSlogLevel(t *testing.T) {
	for in, want := range map[string]slog.Level{
		"debug": slog.LevelDebug,
		"INFO":  slog.LevelInfo,
		"warn":  slog.LevelWarn,
		"error": slog.LevelError,
	} {
		c := Default()
		c.LogLevel = in
		got, err := c.SlogLevel()
		if err != nil || got != want {
			t.Errorf("SlogLevel(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
}

func TestLoadOrCreateAPIKey(t *testing.T) {
	dir := t.TempDir()

	key, path, created, err := LoadOrCreateAPIKey(dir)
	if err != nil {
		t.Fatalf("first call: %v", err)
	}
	if !created {
		t.Error("first call: created = false, want true")
	}
	if path != filepath.Join(dir, APIKeyFile) {
		t.Errorf("path = %q", path)
	}
	if len(key) != 64 {
		t.Errorf("key length = %d, want 64 hex chars", len(key))
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("key file mode = %o, want 600", perm)
	}

	again, _, created, err := LoadOrCreateAPIKey(dir)
	if err != nil {
		t.Fatalf("second call: %v", err)
	}
	if created {
		t.Error("second call: created = true, want false")
	}
	if again != key {
		t.Error("second call returned a different key")
	}
}

func TestLoadOrCreateAPIKeyRejectsBadFile(t *testing.T) {
	tests := map[string]string{
		"empty":       "\n",
		"too short":   "abc\n",
		"whitespace":  "abcdefgh ijklmnop\n",
		"oversized":   strings.Repeat("a", 4096),
		"multi lines": "test.key.alpha.01\nqrstuvwxyz012345\n",
	}
	for name, content := range tests {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, APIKeyFile), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, _, _, err := LoadOrCreateAPIKey(dir); err == nil {
				t.Fatal("want error for invalid key file")
			}
		})
	}
}

func TestLoadOrCreateAPIKeyMissingDir(t *testing.T) {
	_, _, _, err := LoadOrCreateAPIKey(filepath.Join(t.TempDir(), "missing"))
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("err = %v, want fs.ErrNotExist", err)
	}
}
