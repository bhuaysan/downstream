// Package config loads the daemon's startup settings from config.yaml and
// DOWNSTREAM_* environment variables. Everything else (servers, indexers,
// categories, paths) lives in SQLite and is edited in the UI.
package config

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"
)

// APIKeyFile is the file in the data dir that holds the generated API key
// when config.yaml does not set one.
const APIKeyFile = "api_key"

// minAPIKeyLen is the shortest API key we accept, from config or file.
const minAPIKeyLen = 16

// maxAPIKeyFileSize caps how much of the key file we read.
const maxAPIKeyFileSize = 1024

// Config holds the startup settings.
type Config struct {
	Listen   string `yaml:"listen"`
	DataDir  string `yaml:"data_dir"`
	APIKey   string `yaml:"api_key"`
	LogLevel string `yaml:"log_level"`
	// Tools are the paths of the external tools. They belong to the
	// installation, not to the user's settings, so they live here and not
	// in SQLite (docs/postproc.md, "Tools").
	Tools Tools `yaml:"tools"`
	// TrustedProxies are the reverse proxies whose X-Forwarded-Proto the
	// API believes for the session cookie's Secure flag (docs/api.md,
	// "Session cookie"). Empty by default: no forwarded header is read.
	TrustedProxies TrustedProxies `yaml:"trusted_proxies"`
}

// TrustedProxies is the parsed trusted_proxies list. Every entry is a
// masked prefix: a bare IPv4 address becomes a /32, a bare IPv6 address a
// /128, and a CIDR with host bits set (10.0.0.5/8) is masked to its network
// (10.0.0.0/8). A nil or empty list trusts no peer.
type TrustedProxies []netip.Prefix

// ParseTrustedProxies parses entries, each an IP address or a CIDR prefix.
// Surrounding whitespace is trimmed. An empty entry, an address with a zone
// (fe80::1%eth0) or anything else that is not an address or prefix is an
// error that quotes the trimmed entry with %q. An IPv4-mapped entry
// (::ffff:10.0.0.1, ::ffff:10.0.0.0/104) is stored in its IPv4 form
// (10.0.0.1/32, 10.0.0.0/8); a mapped prefix shorter than /96 is an error.
// No entries give a nil list, and an error gives a nil list.
func ParseTrustedProxies(entries []string) (TrustedProxies, error) {
	var out TrustedProxies
	for _, e := range entries {
		e = strings.TrimSpace(e)
		p, err := parseProxyEntry(e)
		if err != nil {
			return nil, fmt.Errorf("entry %q: not an IP address or CIDR: %w", e, err)
		}
		out = append(out, p)
	}
	return out, nil
}

func parseProxyEntry(e string) (netip.Prefix, error) {
	if strings.Contains(e, "%") {
		return netip.Prefix{}, errors.New("zones are not allowed")
	}
	var p netip.Prefix
	if strings.Contains(e, "/") {
		var err error
		if p, err = netip.ParsePrefix(e); err != nil {
			return netip.Prefix{}, fmt.Errorf("parse prefix: %w", err)
		}
	} else {
		a, err := netip.ParseAddr(e)
		if err != nil {
			return netip.Prefix{}, fmt.Errorf("parse address: %w", err)
		}
		p = netip.PrefixFrom(a, a.BitLen())
	}
	return unmapPrefix(p)
}

// unmapPrefix turns an IPv4-mapped prefix (::ffff:a.b.c.d/n, n >= 96) into
// its IPv4 form (a.b.c.d/n-96), because Contains unmaps the peer address and
// a mapped entry would never match it. A mapped prefix shorter than /96 also
// covers non-mapped IPv6 addresses and is refused. The result is masked.
func unmapPrefix(p netip.Prefix) (netip.Prefix, error) {
	if !p.Addr().Is4In6() {
		return p.Masked(), nil
	}
	if p.Bits() < 96 {
		return netip.Prefix{}, errors.New("an IPv4-mapped prefix needs at least /96; write it as an IPv4 CIDR")
	}
	return netip.PrefixFrom(p.Addr().Unmap(), p.Bits()-96).Masked(), nil
}

// UnmarshalYAML reads trusted_proxies as a YAML sequence of strings and
// parses it with ParseTrustedProxies, so a bad entry fails Load with
// "trusted_proxies: ..." in the error.
func (t *TrustedProxies) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.SequenceNode {
		return fmt.Errorf("line %d: trusted_proxies must be a list of strings", n.Line)
	}
	var entries []string
	if err := n.Decode(&entries); err != nil {
		return fmt.Errorf("trusted_proxies: %w", err)
	}
	parsed, err := ParseTrustedProxies(entries)
	if err != nil {
		return fmt.Errorf("trusted_proxies: %w", err)
	}
	*t = parsed
	return nil
}

// Contains reports whether addr lies in one of the prefixes. An
// IPv4-mapped IPv6 address (::ffff:192.0.2.1) is matched as its IPv4
// address, and a zone is ignored. The zero Addr is never contained.
func (t TrustedProxies) Contains(addr netip.Addr) bool {
	if !addr.IsValid() {
		return false
	}
	addr = addr.WithZone("").Unmap()
	for _, p := range t {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// Tools are the external tool paths. "" means look the tool up on PATH.
// DOWNSTREAM_PAR2, DOWNSTREAM_UNRAR and DOWNSTREAM_7Z override them (M3).
type Tools struct {
	Par2     string `yaml:"par2"`
	Unrar    string `yaml:"unrar"`
	SevenZip string `yaml:"sevenzip"`
}

// Default returns the built-in settings used when nothing overrides them.
func Default() Config {
	return Config{
		Listen:   ":8080",
		DataDir:  "./data",
		LogLevel: "info",
	}
}

// Load builds a Config from defaults, then the YAML file at path, then
// DOWNSTREAM_* variables from lookupEnv. Empty variables are ignored, so an
// unset ${VAR} in docker-compose cannot wipe a value from the file.
// DOWNSTREAM_TRUSTED_PROXIES is a comma-separated list that replaces the
// file's trusted_proxies; items are trimmed and empty items ("a,,b", a
// trailing comma) are skipped; a value with no items left (",") is ignored
// like an empty one. trusted_proxies is parsed here, so a bad entry
// in the file or the variable fails Load with an error that quotes the entry
// and names its source ("trusted_proxies" or "DOWNSTREAM_TRUSTED_PROXIES"). A missing file is only an error when
// required is true; an empty path skips the file. Load does not validate; call
// Validate after applying any command-line overrides.
func Load(path string, required bool, lookupEnv func(string) (string, bool)) (Config, error) {
	cfg := Default()

	if path != "" {
		if err := cfg.readFile(path, required); err != nil {
			return Config{}, err
		}
	}

	for name, field := range map[string]*string{
		"DOWNSTREAM_LISTEN":    &cfg.Listen,
		"DOWNSTREAM_DATA_DIR":  &cfg.DataDir,
		"DOWNSTREAM_API_KEY":   &cfg.APIKey,
		"DOWNSTREAM_LOG_LEVEL": &cfg.LogLevel,
		"DOWNSTREAM_PAR2":      &cfg.Tools.Par2,
		"DOWNSTREAM_UNRAR":     &cfg.Tools.Unrar,
		"DOWNSTREAM_7Z":        &cfg.Tools.SevenZip,
	} {
		if v, ok := lookupEnv(name); ok && v != "" {
			*field = v
		}
	}
	if err := cfg.applyProxiesEnv(lookupEnv); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (c *Config) applyProxiesEnv(lookupEnv func(string) (string, bool)) error {
	v, ok := lookupEnv("DOWNSTREAM_TRUSTED_PROXIES")
	if !ok {
		return nil
	}
	var items []string
	for _, item := range strings.Split(v, ",") {
		if item = strings.TrimSpace(item); item != "" {
			items = append(items, item)
		}
	}
	if len(items) == 0 {
		return nil
	}
	parsed, err := ParseTrustedProxies(items)
	if err != nil {
		return fmt.Errorf("DOWNSTREAM_TRUSTED_PROXIES: %w", err)
	}
	c.TrustedProxies = parsed
	return nil
}

func (c *Config) readFile(path string, required bool) error {
	data, err := os.ReadFile(path) //nolint:gosec // path is the operator's --config flag
	if err != nil {
		if !required && errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("read config %s: %w", path, err)
	}

	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(c); err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("parse config %s: %w", path, err)
	}
	return nil
}

// Validate reports the first setting that cannot work.
func (c Config) Validate() error {
	_, port, err := net.SplitHostPort(c.Listen)
	if err != nil {
		return fmt.Errorf("listen %q: %w", c.Listen, err)
	}
	if _, err := strconv.ParseUint(port, 10, 16); err != nil {
		return fmt.Errorf("listen %q: port must be a number from 0 to 65535", c.Listen)
	}
	if c.DataDir == "" {
		return errors.New("data_dir must not be empty")
	}
	if _, err := c.SlogLevel(); err != nil {
		return err
	}
	if c.APIKey != "" {
		if err := checkAPIKey(c.APIKey); err != nil {
			return fmt.Errorf("api_key: %w", err)
		}
	}
	return nil
}

// SlogLevel parses LogLevel (debug, info, warn, error; any case).
func (c Config) SlogLevel() (slog.Level, error) {
	var l slog.Level
	if err := l.UnmarshalText([]byte(c.LogLevel)); err != nil {
		return 0, fmt.Errorf("log_level %q: want debug, info, warn or error", c.LogLevel)
	}
	return l, nil
}

func checkAPIKey(key string) error {
	if len(key) < minAPIKeyLen {
		return fmt.Errorf("must be at least %d characters", minAPIKeyLen)
	}
	if strings.ContainsFunc(key, unicode.IsSpace) {
		return errors.New("must not contain whitespace")
	}
	return nil
}

// LoadOrCreateAPIKey returns the key stored in dataDir/api_key. If the file
// does not exist it creates one with a random key and mode 0600. created
// reports whether a new key was written. The data dir must already exist.
func LoadOrCreateAPIKey(dataDir string) (key, path string, created bool, err error) {
	path = filepath.Join(dataDir, APIKeyFile)

	root, err := os.OpenRoot(dataDir)
	if err != nil {
		return "", path, false, fmt.Errorf("open data dir: %w", err)
	}
	defer func() { _ = root.Close() }()

	key, err = readAPIKey(root)
	switch {
	case err == nil:
		return key, path, false, nil
	case !errors.Is(err, fs.ErrNotExist):
		return "", path, false, fmt.Errorf("api key file %s: %w", path, err)
	}

	key, err = writeAPIKey(root)
	if err != nil {
		return "", path, false, fmt.Errorf("create api key file %s: %w", path, err)
	}
	return key, path, true, nil
}

func readAPIKey(root *os.Root) (string, error) {
	f, err := root.Open(APIKeyFile)
	if err != nil {
		return "", fmt.Errorf("open: %w", err)
	}
	defer func() { _ = f.Close() }()

	data, err := io.ReadAll(io.LimitReader(f, maxAPIKeyFileSize+1))
	if err != nil {
		return "", fmt.Errorf("read: %w", err)
	}
	if len(data) > maxAPIKeyFileSize {
		return "", fmt.Errorf("larger than %d bytes", maxAPIKeyFileSize)
	}
	key := strings.TrimSpace(string(data))
	if err := checkAPIKey(key); err != nil {
		return "", err
	}
	return key, nil
}

func writeAPIKey(root *os.Root) (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate key: %w", err)
	}
	key := hex.EncodeToString(buf)

	f, err := root.OpenFile(APIKeyFile, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", fmt.Errorf("open: %w", err)
	}
	_, err = f.WriteString(key + "\n")
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		// A half-written file would block every later start, so drop it.
		_ = root.Remove(APIKeyFile)
		return "", fmt.Errorf("write: %w", err)
	}
	return key, nil
}
