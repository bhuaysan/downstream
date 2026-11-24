package postproc

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Shared helpers for the tool tests. Fake tools are small shell scripts
// in a temp dir that Discover and the stages run directly; production
// code never goes through "sh -c" (docs/postproc.md, "Test fixtures").

func writeTestFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// writeScript writes an executable "#!/bin/sh" script and returns its
// path. The script sets a sane PATH itself, because tests point PATH at an
// empty directory to hide the real tools.
func writeScript(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("#!/bin/sh\nPATH=/usr/bin:/bin:/usr/sbin:/sbin\n"+body+"\n"), 0o755); err != nil { //nolint:gosec // test script must be executable
		t.Fatal(err)
	}
	return p
}

// versionScript is a fake tool that answers the version command
// (par2 -V, or no arguments) and otherwise runs body.
func versionScript(t *testing.T, dir, name, version, body string) string {
	t.Helper()
	return writeScript(t, dir, name, `
case "$1" in
  ""|-V) printf '%s\n' '`+version+`'; exit 0 ;;
esac
`+body)
}

// discoverFake runs Discover with the given fake tools.
func discoverFake(t *testing.T, paths ToolPaths) *Tools {
	t.Helper()
	tools := Discover(context.Background(), paths)
	if tools == nil {
		t.Fatal("Discover returned nil")
	}
	return tools
}

// emptyPath points PATH at an empty directory so nothing is found.
func emptyPath(t *testing.T) {
	t.Helper()
	t.Setenv("PATH", t.TempDir())
}

func statusByName(t *testing.T, tools *Tools, name ToolName) ToolStatus {
	t.Helper()
	for _, s := range tools.Status() {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("no status for %s in %+v", name, tools.Status())
	return ToolStatus{}
}

func TestDiscover_ConfiguredPaths(t *testing.T) {
	emptyPath(t)
	bin := t.TempDir()
	// docs/specs/external-tools.md "Local checks": the version is the
	// first non-empty line; unrar and 7z print a blank line before the
	// banner.
	par2 := versionScript(t, bin, "my-par2", "par2cmdline version 1.1.1", "exit 0")
	unrar := writeScript(t, bin, "my-unrar", `printf '\nUNRAR 7.23 freeware\nsecond line\n'`)
	sevenZ := writeScript(t, bin, "my-7z", `printf '\n\n7-Zip 26.04 (x64)\n 64-bit locale\n'`)

	tools := discoverFake(t, ToolPaths{Par2: par2, Unrar: unrar, SevenZip: sevenZ})

	want := []ToolStatus{
		{Name: ToolPar2, Available: true, Path: par2, Version: "par2cmdline version 1.1.1"},
		{Name: ToolUnrar, Available: true, Path: unrar, Version: "UNRAR 7.23 freeware"},
		{Name: ToolSevenZip, Available: true, Path: sevenZ, Version: "7-Zip 26.04 (x64)"},
	}
	got := tools.Status()
	if len(got) != len(want) {
		t.Fatalf("Status() has %d entries, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		g := got[i]
		if g.Name != w.Name || g.Available != w.Available || g.Path != w.Path || g.Version != w.Version {
			t.Errorf("Status()[%d] = %+v, want name/available/path/version of %+v", i, g, w)
		}
		if g.Available && g.Message != "" {
			t.Errorf("Status()[%d].Message = %q, want empty for an available tool", i, g.Message)
		}
	}
}

func TestDiscover_StatusOrderIsStable(t *testing.T) {
	// docs/api.md GET /api/tools: par2, unrar, 7z, also when nothing is
	// installed.
	emptyPath(t)
	tools := Discover(context.Background(), ToolPaths{})
	got := tools.Status()
	want := []ToolName{ToolPar2, ToolUnrar, ToolSevenZip}
	if len(got) != len(want) {
		t.Fatalf("Status() has %d entries, want %d", len(got), len(want))
	}
	for i, n := range want {
		if got[i].Name != n {
			t.Errorf("Status()[%d].Name = %q, want %q", i, got[i].Name, n)
		}
	}
}

func TestDiscover_PathLookup(t *testing.T) {
	tests := []struct {
		name string
		// scripts to put on PATH
		onPath []string
		want   map[ToolName]string // tool -> expected file name, "" = not found
	}{
		{
			name:   "par2 and unrar by name",
			onPath: []string{"par2", "unrar", "7z"},
			want:   map[ToolName]string{ToolPar2: "par2", ToolUnrar: "unrar", ToolSevenZip: "7z"},
		},
		{
			// docs/postproc.md "Tools": 7z, then 7zz.
			name:   "7zz is the fallback when there is no 7z",
			onPath: []string{"par2", "unrar", "7zz"},
			want:   map[ToolName]string{ToolPar2: "par2", ToolUnrar: "unrar", ToolSevenZip: "7zz"},
		},
		{
			name:   "7z wins over 7zz",
			onPath: []string{"7zz", "7z"},
			want:   map[ToolName]string{ToolPar2: "", ToolUnrar: "", ToolSevenZip: "7z"},
		},
		{
			name:   "only unrar installed disables only the other two",
			onPath: []string{"unrar"},
			want:   map[ToolName]string{ToolPar2: "", ToolUnrar: "unrar", ToolSevenZip: ""},
		},
		{
			name:   "nothing installed",
			onPath: nil,
			want:   map[ToolName]string{ToolPar2: "", ToolUnrar: "", ToolSevenZip: ""},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bin := t.TempDir()
			for _, n := range tt.onPath {
				versionScript(t, bin, n, "fake "+n+" 1.0", "exit 0")
			}
			t.Setenv("PATH", bin)

			tools := Discover(context.Background(), ToolPaths{})
			for name, file := range tt.want {
				s := statusByName(t, tools, name)
				path, ok := tools.Path(name)
				if file == "" {
					if s.Available || s.Path != "" || s.Version != "" {
						t.Errorf("%s: status = %+v, want unavailable with empty path and version", name, s)
					}
					if s.Message == "" {
						t.Errorf("%s: Message is empty for a missing tool", name)
					}
					if ok || path != "" {
						t.Errorf("%s: Path() = %q, %v, want \"\", false", name, path, ok)
					}
					continue
				}
				wantPath := filepath.Join(bin, file)
				if !s.Available || s.Path != wantPath {
					t.Errorf("%s: status = %+v, want available at %s", name, s, wantPath)
				}
				if s.Version != "fake "+file+" 1.0" {
					t.Errorf("%s: Version = %q, want %q", name, s.Version, "fake "+file+" 1.0")
				}
				if !ok || path != wantPath {
					t.Errorf("%s: Path() = %q, %v, want %q, true", name, path, ok, wantPath)
				}
			}
		})
	}
}

func TestDiscover_ConfiguredPathBeatsPATH(t *testing.T) {
	bin := t.TempDir()
	versionScript(t, bin, "par2", "from PATH", "exit 0")
	t.Setenv("PATH", bin)
	cfg := versionScript(t, t.TempDir(), "custom-par2", "from config", "exit 0")

	tools := Discover(context.Background(), ToolPaths{Par2: cfg})
	s := statusByName(t, tools, ToolPar2)
	if s.Path != cfg || s.Version != "from config" {
		t.Errorf("status = %+v, want the configured binary %s", s, cfg)
	}
}

func TestDiscover_ConfiguredPathUnusable(t *testing.T) {
	// A configured path that does not work is not replaced by a PATH
	// lookup: the operator asked for that binary.
	bin := t.TempDir()
	versionScript(t, bin, "par2", "from PATH", "exit 0")
	t.Setenv("PATH", bin)

	notExec := filepath.Join(t.TempDir(), "not-executable")
	writeTestFile(t, notExec, []byte("#!/bin/sh\necho hi\n"))

	tests := []struct {
		name string
		path string
	}{
		{"path does not exist", filepath.Join(t.TempDir(), "nope", "par2")},
		{"file is not executable", notExec},
		{"path is a directory", t.TempDir()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tools := Discover(context.Background(), ToolPaths{Par2: tt.path})
			s := statusByName(t, tools, ToolPar2)
			if s.Available {
				t.Errorf("status = %+v, want unavailable", s)
			}
			if s.Message == "" {
				t.Error("Message is empty for an unusable tool")
			}
			if p, ok := tools.Path(ToolPar2); ok || p != "" {
				t.Errorf("Path() = %q, %v, want \"\", false", p, ok)
			}
		})
	}
}

func TestDiscover_BrokenVersionCommand(t *testing.T) {
	// docs/postproc.md "Tools": a missing or broken tool is reported in
	// its status and disables only its stage. All real version commands
	// exit 0, so a non-zero exit is a broken tool.
	emptyPath(t)
	bin := t.TempDir()
	broken := writeScript(t, bin, "par2", "echo 'segfault' >&2; exit 139")
	good := versionScript(t, bin, "unrar", "UNRAR fake", "exit 0")

	tools := Discover(context.Background(), ToolPaths{Par2: broken, Unrar: good})
	if s := statusByName(t, tools, ToolPar2); s.Available || s.Message == "" {
		t.Errorf("broken par2: status = %+v, want unavailable with a message", s)
	}
	if p, ok := tools.Path(ToolPar2); ok || p != "" {
		t.Errorf("broken par2: Path() = %q, %v, want \"\", false", p, ok)
	}
	if s := statusByName(t, tools, ToolUnrar); !s.Available {
		t.Errorf("unrar: status = %+v, want available (a broken par2 must not disable it)", s)
	}
}

func TestDiscover_VersionCommandArguments(t *testing.T) {
	// docs/postproc.md "Tools": par2 -V, unrar and 7z without arguments.
	emptyPath(t)
	bin := t.TempDir()
	rec := t.TempDir()
	mk := func(name string) string {
		return writeScript(t, bin, name, `printf '%s\n' "$#" "$@" > '`+filepath.Join(rec, name)+`'; echo "$0 1.0"`)
	}
	tools := Discover(context.Background(), ToolPaths{Par2: mk("par2"), Unrar: mk("unrar"), SevenZip: mk("7z")})
	for _, s := range tools.Status() {
		if !s.Available {
			t.Fatalf("%s unavailable: %+v", s.Name, s)
		}
	}

	tests := []struct {
		file string
		want string
	}{
		{"par2", "1\n-V\n"},
		{"unrar", "0\n"},
		{"7z", "0\n"},
	}
	for _, tt := range tests {
		got := string(readTestFile(t, filepath.Join(rec, tt.file)))
		if got != tt.want {
			t.Errorf("%s version command args = %q, want %q", tt.file, got, tt.want)
		}
	}
}

func TestDiscover_RealTools(t *testing.T) {
	// The first non-empty line: unrar and 7z print a blank line first.
	tests := []struct {
		name     ToolName
		binaries []string
		contains string
	}{
		{ToolPar2, []string{"par2"}, "par2"},
		{ToolUnrar, []string{"unrar"}, "UNRAR"},
		{ToolSevenZip, []string{"7z", "7zz"}, "7-Zip"},
	}
	for _, tt := range tests {
		t.Run(string(tt.name), func(t *testing.T) {
			want := requireBinary(t, tt.binaries...)
			tools := Discover(context.Background(), ToolPaths{})
			s := statusByName(t, tools, tt.name)
			if !s.Available {
				t.Fatalf("status = %+v, want available (found %s)", s, want)
			}
			if s.Path != want {
				t.Errorf("Path = %q, want %q", s.Path, want)
			}
			if s.Version == "" || strings.ContainsAny(s.Version, "\r\n") || s.Version != strings.TrimSpace(s.Version) {
				t.Errorf("Version = %q, want one trimmed non-empty line", s.Version)
			}
			if !strings.Contains(s.Version, tt.contains) {
				t.Errorf("Version = %q, want it to contain %q", s.Version, tt.contains)
			}
		})
	}
}

func TestDiscover_NeverFailsOnCancelledContext(t *testing.T) {
	emptyPath(t)
	hang := writeScript(t, t.TempDir(), "par2", "exec sleep 30")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	start := time.Now()
	tools := Discover(ctx, ToolPaths{Par2: hang})
	if tools == nil {
		t.Fatal("Discover returned nil")
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("Discover took %v with a cancelled context", d)
	}
	if got := len(tools.Status()); got != 3 {
		t.Errorf("Status() has %d entries, want 3", got)
	}
	if s := statusByName(t, tools, ToolPar2); s.Available {
		t.Errorf("par2 = %+v, want unavailable: its version command was cancelled", s)
	}
}

func TestDiscover_ContextDeadlineStopsVersionCommand(t *testing.T) {
	emptyPath(t)
	hang := writeScript(t, t.TempDir(), "unrar", "exec sleep 30")
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()

	start := time.Now()
	tools := Discover(ctx, ToolPaths{Unrar: hang})
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("Discover took %v, want it to stop with the context (300ms)", d)
	}
	if s := statusByName(t, tools, ToolUnrar); s.Available || s.Message == "" {
		t.Errorf("unrar = %+v, want unavailable with a message", s)
	}
}

func TestDiscover_VersionTimeout(t *testing.T) {
	// docs/postproc.md "Tools": the version command has a 5 s timeout.
	// The only way to test it is to wait for it, so the other two tools
	// answer at once and only par2 hangs.
	emptyPath(t)
	bin := t.TempDir()
	hang := writeScript(t, bin, "par2", "exec sleep 60")
	unrar := versionScript(t, bin, "unrar", "UNRAR fake", "exit 0")
	sevenZ := versionScript(t, bin, "7z", "7-Zip fake", "exit 0")

	start := time.Now()
	tools := Discover(context.Background(), ToolPaths{Par2: hang, Unrar: unrar, SevenZip: sevenZ})
	elapsed := time.Since(start)

	if elapsed < VersionTimeout-time.Second {
		t.Errorf("Discover returned after %v, before VersionTimeout (%v): did it give up too early?", elapsed, VersionTimeout)
	}
	if elapsed > VersionTimeout+4*time.Second {
		t.Errorf("Discover took %v, want about VersionTimeout (%v)", elapsed, VersionTimeout)
	}
	if s := statusByName(t, tools, ToolPar2); s.Available || s.Message == "" {
		t.Errorf("par2 = %+v, want unavailable with a message after the timeout", s)
	}
	for _, n := range []ToolName{ToolUnrar, ToolSevenZip} {
		if s := statusByName(t, tools, n); !s.Available {
			t.Errorf("%s = %+v, want available", n, s)
		}
	}
}

func TestTools_PathUnknownName(t *testing.T) {
	emptyPath(t)
	bin := t.TempDir()
	versionScript(t, bin, "par2", "fake", "exit 0")
	tools := Discover(context.Background(), ToolPaths{Par2: filepath.Join(bin, "par2")})
	if p, ok := tools.Path(ToolName("rar")); ok || p != "" {
		t.Errorf("Path(rar) = %q, %v, want \"\", false", p, ok)
	}
	if p, ok := tools.Path(ToolPar2); !ok || p != filepath.Join(bin, "par2") {
		t.Errorf("Path(par2) = %q, %v", p, ok)
	}
}
