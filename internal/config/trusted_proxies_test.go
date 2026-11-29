package config

import (
	"net/netip"
	"reflect"
	"strings"
	"testing"
)

func prefixes(ss ...string) TrustedProxies {
	out := make(TrustedProxies, 0, len(ss))
	for _, s := range ss {
		out = append(out, netip.MustParsePrefix(s))
	}
	return out
}

func TestParseTrustedProxies(t *testing.T) {
	tests := []struct {
		name    string
		in      []string
		want    TrustedProxies
		wantErr string // substring of the error; the quoted entry is checked via wantQuote
		quote   string // entry that must appear quoted (%q) in the error
	}{
		// config.go ParseTrustedProxies: "No entries give a nil list."
		{name: "nil input gives nil list", in: nil, want: nil},
		{name: "empty input gives nil list", in: []string{}, want: nil},

		// "a bare IPv4 address becomes a /32, a bare IPv6 address a /128"
		{name: "bare ipv4 becomes /32", in: []string{"10.0.0.1"}, want: prefixes("10.0.0.1/32")},
		{name: "bare ipv6 becomes /128", in: []string{"2001:db8::1"}, want: prefixes("2001:db8::1/128")},
		{name: "bare ipv6 loopback", in: []string{"::1"}, want: prefixes("::1/128")},

		{name: "ipv4 cidr", in: []string{"192.168.0.0/16"}, want: prefixes("192.168.0.0/16")},
		{name: "ipv6 cidr", in: []string{"fd00::/8"}, want: prefixes("fd00::/8")},
		{name: "ipv4 /0", in: []string{"0.0.0.0/0"}, want: prefixes("0.0.0.0/0")},
		{name: "ipv4 /32 explicit", in: []string{"10.1.2.3/32"}, want: prefixes("10.1.2.3/32")},
		{name: "ipv6 /128 explicit", in: []string{"2001:db8::1/128"}, want: prefixes("2001:db8::1/128")},

		// "a CIDR with host bits set (10.0.0.5/8) is masked to its network (10.0.0.0/8)"
		{name: "ipv4 cidr with host bits is masked", in: []string{"10.0.0.5/8"}, want: prefixes("10.0.0.0/8")},
		{name: "ipv4 cidr with host bits in the middle", in: []string{"172.17.9.9/12"}, want: prefixes("172.16.0.0/12")},
		{name: "ipv6 cidr with host bits is masked", in: []string{"2001:db8::1/32"}, want: prefixes("2001:db8::/32")},

		// "Surrounding whitespace is trimmed."
		{name: "spaces are trimmed", in: []string{"  10.0.0.1  "}, want: prefixes("10.0.0.1/32")},
		{name: "tabs and newlines are trimmed", in: []string{"\t172.16.0.0/12\n"}, want: prefixes("172.16.0.0/12")},

		{
			name: "several entries keep their order",
			in:   []string{"10.0.0.0/8", "::1", "192.0.2.7", "fd00::/8"},
			want: prefixes("10.0.0.0/8", "::1/128", "192.0.2.7/32", "fd00::/8"),
		},

		// "An empty entry, an address with a zone (fe80::1%eth0) or anything
		// else that is not an address or prefix is an error that quotes the entry."
		{name: "garbage is an error", in: []string{"not-an-ip"}, wantErr: "not-an-ip", quote: "not-an-ip"},
		{name: "hostname is an error", in: []string{"proxy.example.com"}, wantErr: "proxy.example.com", quote: "proxy.example.com"},
		{name: "empty entry is an error", in: []string{""}, wantErr: `""`, quote: ""},
		{name: "whitespace only entry is an error", in: []string{"   "}, wantErr: `""`},
		{name: "zoned address is an error", in: []string{"fe80::1%eth0"}, wantErr: "fe80::1%eth0", quote: "fe80::1%eth0"},
		{name: "zoned prefix is an error", in: []string{"fe80::1%eth0/64"}, wantErr: "fe80::1%eth0/64", quote: "fe80::1%eth0/64"},
		{name: "ipv4 prefix length out of range", in: []string{"10.0.0.0/33"}, wantErr: "10.0.0.0/33", quote: "10.0.0.0/33"},
		{name: "ipv6 prefix length out of range", in: []string{"fd00::/129"}, wantErr: "fd00::/129", quote: "fd00::/129"},
		{name: "negative prefix length", in: []string{"10.0.0.0/-1"}, wantErr: "10.0.0.0/-1", quote: "10.0.0.0/-1"},
		{name: "missing prefix length", in: []string{"10.0.0.0/"}, wantErr: "10.0.0.0/", quote: "10.0.0.0/"},
		{name: "octet out of range", in: []string{"10.0.0.256"}, wantErr: "10.0.0.256", quote: "10.0.0.256"},
		{name: "bad entry among good ones", in: []string{"10.0.0.1", "bogus", "::1"}, wantErr: "bogus", quote: "bogus"},
		{name: "empty entry among good ones", in: []string{"10.0.0.1", "", "::1"}, wantErr: `""`},

		// "An IPv4-mapped entry (::ffff:10.0.0.1) is stored in its IPv4 form; a
		// mapped prefix shorter than /96 is an error."
		{name: "mapped address becomes ipv4 /32", in: []string{"::ffff:10.0.0.1"}, want: prefixes("10.0.0.1/32")},
		{name: "mapped /128 becomes ipv4 /32", in: []string{"::ffff:10.0.0.1/128"}, want: prefixes("10.0.0.1/32")},
		{name: "mapped /104 becomes ipv4 /8", in: []string{"::ffff:10.0.0.0/104"}, want: prefixes("10.0.0.0/8")},
		{name: "mapped /96 becomes ipv4 /0", in: []string{"::ffff:0.0.0.0/96"}, want: prefixes("0.0.0.0/0")},
		{name: "mapped prefix with host bits is masked", in: []string{"::ffff:10.1.2.3/112"}, want: prefixes("10.1.0.0/16")},
		{name: "mapped prefix shorter than /96 is an error", in: []string{"::ffff:0.0.0.0/95"}, wantErr: "::ffff:0.0.0.0/95", quote: "::ffff:0.0.0.0/95"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseTrustedProxies(tt.in)
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("ParseTrustedProxies(%q) = %v, want error containing %q", tt.in, got, tt.wantErr)
				}
				if !strings.Contains(err.Error(), tt.wantErr) {
					t.Errorf("error = %q, want containing %q", err, tt.wantErr)
				}
				if want := `"` + tt.quote + `"`; tt.quote != "" && !strings.Contains(err.Error(), want) {
					t.Errorf("error = %q, want the entry quoted as %s", err, want)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseTrustedProxies(%q) error = %v", tt.in, err)
			}
			if tt.want == nil {
				if got != nil {
					t.Fatalf("ParseTrustedProxies(%q) = %#v, want nil list", tt.in, got)
				}
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ParseTrustedProxies(%q) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}

func TestTrustedProxiesContains(t *testing.T) {
	tests := []struct {
		name string
		list TrustedProxies
		addr netip.Addr
		want bool
	}{
		{name: "nil list contains nothing", list: nil, addr: netip.MustParseAddr("10.0.0.1"), want: false},
		{name: "empty list contains nothing", list: TrustedProxies{}, addr: netip.MustParseAddr("10.0.0.1"), want: false},

		{name: "ipv4 inside prefix", list: prefixes("10.0.0.0/8"), addr: netip.MustParseAddr("10.200.3.4"), want: true},
		{name: "ipv4 outside prefix", list: prefixes("10.0.0.0/8"), addr: netip.MustParseAddr("11.0.0.1"), want: false},
		{name: "ipv4 first address of prefix", list: prefixes("192.168.1.0/24"), addr: netip.MustParseAddr("192.168.1.0"), want: true},
		{name: "ipv4 last address of prefix", list: prefixes("192.168.1.0/24"), addr: netip.MustParseAddr("192.168.1.255"), want: true},
		{name: "ipv4 just past prefix", list: prefixes("192.168.1.0/24"), addr: netip.MustParseAddr("192.168.2.0"), want: false},
		{name: "ipv4 exact /32", list: prefixes("192.0.2.7/32"), addr: netip.MustParseAddr("192.0.2.7"), want: true},
		{name: "ipv4 neighbour of /32", list: prefixes("192.0.2.7/32"), addr: netip.MustParseAddr("192.0.2.8"), want: false},

		{name: "ipv6 inside prefix", list: prefixes("fd00::/8"), addr: netip.MustParseAddr("fd12:3456::1"), want: true},
		{name: "ipv6 outside prefix", list: prefixes("fd00::/8"), addr: netip.MustParseAddr("fe80::1"), want: false},
		{name: "ipv6 exact /128", list: prefixes("::1/128"), addr: netip.MustParseAddr("::1"), want: true},
		{name: "ipv6 neighbour of /128", list: prefixes("::1/128"), addr: netip.MustParseAddr("::2"), want: false},

		{name: "ipv4 address is not in an ipv6 prefix", list: prefixes("fd00::/8"), addr: netip.MustParseAddr("10.0.0.1"), want: false},
		{name: "ipv6 address is not in an ipv4 prefix", list: prefixes("10.0.0.0/8"), addr: netip.MustParseAddr("fd00::1"), want: false},

		{name: "second prefix matches", list: prefixes("10.0.0.0/8", "fd00::/8"), addr: netip.MustParseAddr("fd00::5"), want: true},
		{name: "no prefix of several matches", list: prefixes("10.0.0.0/8", "fd00::/8"), addr: netip.MustParseAddr("172.16.0.1"), want: false},

		// config.go Contains: "An IPv4-mapped IPv6 address (::ffff:192.0.2.1)
		// is matched as its IPv4 address". Dual-stack listeners report this form.
		{name: "ipv4-mapped address inside ipv4 prefix", list: prefixes("192.0.2.0/24"), addr: netip.MustParseAddr("::ffff:192.0.2.1"), want: true},
		{name: "ipv4-mapped address inside ipv4 /32", list: prefixes("192.0.2.1/32"), addr: netip.MustParseAddr("::ffff:192.0.2.1"), want: true},
		{name: "ipv4-mapped address outside ipv4 prefix", list: prefixes("192.0.2.0/24"), addr: netip.MustParseAddr("::ffff:198.51.100.1"), want: false},

		// "a zone is ignored"
		{name: "zoned ipv6 inside prefix", list: prefixes("fe80::/10"), addr: netip.MustParseAddr("fe80::1%eth0"), want: true},
		{name: "zoned ipv6 outside prefix", list: prefixes("fd00::/8"), addr: netip.MustParseAddr("fe80::1%eth0"), want: false},

		// "The zero Addr is never contained."
		{name: "zero addr with ipv4 prefix", list: prefixes("10.0.0.0/8"), addr: netip.Addr{}, want: false},
		{name: "zero addr with catch-all prefixes", list: prefixes("0.0.0.0/0", "::/0"), addr: netip.Addr{}, want: false},
		{name: "zero addr with empty list", list: nil, addr: netip.Addr{}, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.list.Contains(tt.addr); got != tt.want {
				t.Errorf("%v.Contains(%v) = %v, want %v", tt.list, tt.addr, got, tt.want)
			}
		})
	}
}

func TestLoadTrustedProxies(t *testing.T) {
	const envName = "DOWNSTREAM_TRUSTED_PROXIES"

	tests := []struct {
		name string
		file string
		env  map[string]string
		want TrustedProxies
		// wantErr lists substrings that must all appear in the error.
		wantErr []string
		// wantAnyErr only requires some error (no wording is specified).
		wantAnyErr bool
	}{
		// Config.TrustedProxies: "Empty by default".
		{name: "default is nil", file: "listen: :9000\n", want: nil},
		{name: "empty file is nil", file: "\n", want: nil},

		{
			name: "yaml list in file",
			file: "trusted_proxies:\n  - 10.0.0.1\n  - 172.16.0.0/12\n  - \"fd00::/8\"\n  - ::1\n",
			want: prefixes("10.0.0.1/32", "172.16.0.0/12", "fd00::/8", "::1/128"),
		},
		{
			name: "yaml flow list in file",
			file: "trusted_proxies: [10.0.0.1, 192.168.0.0/16]\n",
			want: prefixes("10.0.0.1/32", "192.168.0.0/16"),
		},
		{
			name: "yaml list next to other settings",
			file: "listen: :9000\ntrusted_proxies:\n  - 10.0.0.5/8\nlog_level: debug\n",
			want: prefixes("10.0.0.0/8"),
		},
		{
			name: "yaml entries are trimmed",
			file: "trusted_proxies:\n  - \" 10.0.0.1 \"\n",
			want: prefixes("10.0.0.1/32"),
		},
		// ParseTrustedProxies: "No entries give a nil list."
		{name: "yaml empty list is nil", file: "trusted_proxies: []\n", want: nil},

		// Load: "DOWNSTREAM_TRUSTED_PROXIES is a comma-separated list".
		{
			name: "env list without a file",
			env:  map[string]string{envName: "10.0.0.1,192.168.0.0/16"},
			want: prefixes("10.0.0.1/32", "192.168.0.0/16"),
		},
		{
			name: "env items are trimmed",
			env:  map[string]string{envName: " 10.0.0.1 ,\t172.16.0.0/12 ,  ::1"},
			want: prefixes("10.0.0.1/32", "172.16.0.0/12", "::1/128"),
		},
		{
			name: "env trailing comma is skipped",
			env:  map[string]string{envName: "10.0.0.1,172.16.0.0/12,"},
			want: prefixes("10.0.0.1/32", "172.16.0.0/12"),
		},
		{
			name: "env empty items are skipped",
			env:  map[string]string{envName: ",10.0.0.1,,  ,172.16.0.0/12,,"},
			want: prefixes("10.0.0.1/32", "172.16.0.0/12"),
		},
		{
			name: "env single item",
			env:  map[string]string{envName: "10.0.0.5/8"},
			want: prefixes("10.0.0.0/8"),
		},
		// "... that replaces the file's trusted_proxies"
		{
			name: "env replaces the file list",
			file: "trusted_proxies:\n  - 10.0.0.1\n  - 192.168.0.0/16\n",
			env:  map[string]string{envName: "172.16.0.0/12"},
			want: prefixes("172.16.0.0/12"),
		},
		// "Empty variables are ignored, so an unset ${VAR} in docker-compose
		// cannot wipe a value from the file."
		{
			name: "empty env keeps the file list",
			file: "trusted_proxies:\n  - 10.0.0.1\n  - 192.168.0.0/16\n",
			env:  map[string]string{envName: ""},
			want: prefixes("10.0.0.1/32", "192.168.0.0/16"),
		},
		{
			name: "empty env without a file stays nil",
			env:  map[string]string{envName: ""},
			want: nil,
		},

		// "a bad entry in the file or the variable fails Load with an error
		// that quotes the entry and names its source"
		{
			name:    "invalid entry in file",
			file:    "trusted_proxies:\n  - 10.0.0.1\n  - bogus\n",
			wantErr: []string{"trusted_proxies", `"bogus"`},
		},
		{
			name:    "invalid prefix length in file",
			file:    "trusted_proxies:\n  - 10.0.0.0/33\n",
			wantErr: []string{"trusted_proxies", `"10.0.0.0/33"`},
		},
		{
			name:    "zoned address in file",
			file:    "trusted_proxies:\n  - fe80::1%eth0\n",
			wantErr: []string{"trusted_proxies", `"fe80::1%eth0"`},
		},
		{
			name:    "empty entry in file",
			file:    "trusted_proxies:\n  - 10.0.0.1\n  - \"\"\n",
			wantErr: []string{"trusted_proxies", `""`},
		},
		{
			name:    "invalid entry in env",
			env:     map[string]string{envName: "10.0.0.1,bogus"},
			wantErr: []string{envName, `"bogus"`},
		},
		{
			name:    "invalid prefix length in env",
			env:     map[string]string{envName: "10.0.0.0/33"},
			wantErr: []string{envName, `"10.0.0.0/33"`},
		},
		{
			name:    "zoned address in env",
			env:     map[string]string{envName: "fe80::1%eth0"},
			wantErr: []string{envName, `"fe80::1%eth0"`},
		},
		{
			name:    "invalid env entry fails even when the file is fine",
			file:    "trusted_proxies:\n  - 10.0.0.1\n",
			env:     map[string]string{envName: "bogus"},
			wantErr: []string{envName, `"bogus"`},
		},

		// UnmarshalYAML: "reads trusted_proxies as a YAML sequence of strings".
		{name: "scalar instead of a list", file: "trusted_proxies: 10.0.0.1\n", wantAnyErr: true},
		{name: "mapping instead of a list", file: "trusted_proxies:\n  proxy: 10.0.0.1\n", wantAnyErr: true},
		{name: "nested list", file: "trusted_proxies:\n  - [10.0.0.1]\n", wantAnyErr: true},
		{name: "mapping inside the list", file: "trusted_proxies:\n  - ip: 10.0.0.1\n", wantAnyErr: true},
		{name: "number inside the list", file: "trusted_proxies:\n  - 10\n", wantAnyErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := ""
			if tt.file != "" {
				path = writeFile(t, tt.file)
			}
			got, err := Load(path, false, envMap(tt.env))
			if len(tt.wantErr) > 0 || tt.wantAnyErr {
				if err == nil {
					t.Fatalf("Load() = %+v, want an error", got)
				}
				for _, s := range tt.wantErr {
					if !strings.Contains(err.Error(), s) {
						t.Errorf("Load() error = %q, want containing %s", err, s)
					}
				}
				return
			}
			if err != nil {
				t.Fatalf("Load() error = %v", err)
			}
			if !reflect.DeepEqual(got.TrustedProxies, tt.want) {
				t.Errorf("Load().TrustedProxies = %#v, want %#v", got.TrustedProxies, tt.want)
			}
		})
	}
}

// A mapped entry is normalised at parse time, so a plain IPv4 peer and the
// same peer in IPv4-mapped form both match it.
func TestTrustedProxiesMappedEntryMatchesBothPeerForms(t *testing.T) {
	tests := []struct {
		entry string
		peers []string
	}{
		{entry: "::ffff:10.0.0.1", peers: []string{"10.0.0.1", "::ffff:10.0.0.1"}},
		{entry: "::ffff:10.0.0.0/104", peers: []string{"10.9.8.7", "::ffff:10.9.8.7"}},
	}
	for _, tt := range tests {
		t.Run(tt.entry, func(t *testing.T) {
			list, err := ParseTrustedProxies([]string{tt.entry})
			if err != nil {
				t.Fatalf("ParseTrustedProxies(%q): %v", tt.entry, err)
			}
			for _, peer := range tt.peers {
				if !list.Contains(netip.MustParseAddr(peer)) {
					t.Errorf("Contains(%s) = false for entry %q, want true", peer, tt.entry)
				}
			}
			if list.Contains(netip.MustParseAddr("192.0.2.1")) {
				t.Errorf("Contains(192.0.2.1) = true for entry %q, want false", tt.entry)
			}
		})
	}
}
