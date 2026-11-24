package postproc

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"
)

// Magic bytes of the first volume (docs/postproc.md, "Finding archive
// sets").
var (
	magicRar = []byte("Rar!\x1a\x07\x01\x00")
	magic7z  = []byte("7z\xbc\xaf\x27\x1c")
	magicZip = []byte("PK\x03\x04")
)

// withMagic returns magic followed by padding.
func withMagic(magic []byte) []byte {
	return append(slices.Clone(magic), "padding padding padding"...)
}

func TestFindArchives(t *testing.T) {
	const (
		kRar  = "rar"
		k7z   = "7z"
		kZip  = "zip"
		kText = "text"
		kNone = "empty"
		kShrt = "short"
	)
	content := map[string][]byte{
		kRar:  withMagic(magicRar),
		k7z:   withMagic(magic7z),
		kZip:  withMagic(magicZip),
		kText: []byte("this is not an archive at all"),
		kNone: {},
		kShrt: []byte("Rar"),
	}

	rarSet := func(first string, vols ...string) ArchiveSet {
		return ArchiveSet{Format: FormatRar, First: first, Volumes: vols}
	}
	sevenSet := func(first string, vols ...string) ArchiveSet {
		return ArchiveSet{Format: Format7z, First: first, Volumes: vols}
	}

	tests := []struct {
		name string
		// files maps a name to a content kind; every file is created on
		// disk and every name is passed to FindArchives.
		files       map[string]string
		want        []ArchiveSet
		wantSkipped []string
	}{
		{
			// docs/postproc.md: "*.part01.rar" is the first volume of the new style.
			name: "part01 set",
			files: map[string]string{
				"a.part01.rar": kRar, "a.part02.rar": kRar, "a.part03.rar": kRar,
			},
			want: []ArchiveSet{rarSet("a.part01.rar", "a.part01.rar", "a.part02.rar", "a.part03.rar")},
		},
		{
			name:  "part1 set",
			files: map[string]string{"a.part1.rar": kRar, "a.part2.rar": kRar},
			want:  []ArchiveSet{rarSet("a.part1.rar", "a.part1.rar", "a.part2.rar")},
		},
		{
			name: "ten volumes: part10 belongs to the set and is not a first volume",
			files: map[string]string{
				"a.part1.rar": kRar, "a.part2.rar": kRar, "a.part3.rar": kRar, "a.part4.rar": kRar,
				"a.part5.rar": kRar, "a.part6.rar": kRar, "a.part7.rar": kRar, "a.part8.rar": kRar,
				"a.part9.rar": kRar, "a.part10.rar": kRar,
			},
			want: []ArchiveSet{rarSet("a.part1.rar",
				"a.part1.rar", "a.part2.rar", "a.part3.rar", "a.part4.rar", "a.part5.rar",
				"a.part6.rar", "a.part7.rar", "a.part8.rar", "a.part9.rar", "a.part10.rar")},
		},
		{
			// docs/postproc.md: "*.rar with *.r00, *.r01, … (old style)".
			name:  "old style .rar with .r00 .r01 .r02",
			files: map[string]string{"a.rar": kRar, "a.r00": kRar, "a.r01": kRar, "a.r02": kRar},
			want:  []ArchiveSet{rarSet("a.rar", "a.rar", "a.r00", "a.r01", "a.r02")},
		},
		{
			// Old-style volumes after the first need not start with the magic.
			name:  "old style volumes without magic still belong to the set",
			files: map[string]string{"a.rar": kRar, "a.r00": kText, "a.r01": kText},
			want:  []ArchiveSet{rarSet("a.rar", "a.rar", "a.r00", "a.r01")},
		},
		{
			name:  "single rar",
			files: map[string]string{"a.rar": kRar},
			want:  []ArchiveSet{rarSet("a.rar", "a.rar")},
		},
		{
			name:  "single 7z",
			files: map[string]string{"a.7z": k7z},
			want:  []ArchiveSet{sevenSet("a.7z", "a.7z")},
		},
		{
			// Volumes after .001 are raw slices: no magic.
			name:  "7z.001 volumes",
			files: map[string]string{"a.7z.001": k7z, "a.7z.002": kText, "a.7z.003": kText},
			want:  []ArchiveSet{sevenSet("a.7z.001", "a.7z.001", "a.7z.002", "a.7z.003")},
		},
		{
			name:  "single zip",
			files: map[string]string{"a.zip": kZip},
			want:  []ArchiveSet{sevenSet("a.zip", "a.zip")},
		},
		{
			name:  "zip.001 volumes",
			files: map[string]string{"a.zip.001": kZip, "a.zip.002": kText},
			want:  []ArchiveSet{sevenSet("a.zip.001", "a.zip.001", "a.zip.002")},
		},
		{
			name: "several sets are sorted by First",
			files: map[string]string{
				"c.zip": kZip, "b.part01.rar": kRar, "b.part02.rar": kRar,
				"a.part1.rar": kRar, "a.part2.rar": kRar, "a.7z": k7z,
			},
			want: []ArchiveSet{
				sevenSet("a.7z", "a.7z"),
				rarSet("a.part1.rar", "a.part1.rar", "a.part2.rar"),
				rarSet("b.part01.rar", "b.part01.rar", "b.part02.rar"),
				sevenSet("c.zip", "c.zip"),
			},
		},
		{
			// "A set is all files of the same base name": x and xy do not mix.
			name: "sets with a common name prefix stay apart",
			files: map[string]string{
				"x.part1.rar": kRar, "x.part2.rar": kRar, "xy.part1.rar": kRar, "xy.part2.rar": kRar,
			},
			want: []ArchiveSet{
				rarSet("x.part1.rar", "x.part1.rar", "x.part2.rar"),
				rarSet("xy.part1.rar", "xy.part1.rar", "xy.part2.rar"),
			},
		},
		{
			name: "old style volumes go to their own .rar",
			files: map[string]string{
				"a.rar": kRar, "a.r00": kRar, "b.rar": kRar, "b.r00": kRar,
			},
			want: []ArchiveSet{
				rarSet("a.rar", "a.rar", "a.r00"),
				rarSet("b.rar", "b.rar", "b.r00"),
			},
		},
		{
			name: "files that are not archives are ignored",
			files: map[string]string{
				"movie.mkv": kText, "movie.nfo": kText, "set.par2": kText, "set.vol00+10.par2": kText,
				"readme.txt": kText, "a.rar.txt": kText, "data.001": kText, "archive.zipx": kText,
				"real.rar": kRar,
			},
			want: []ArchiveSet{rarSet("real.rar", "real.rar")},
		},
		{
			name: "no archives at all",
			files: map[string]string{
				"movie.mkv": kText, "set.par2": kText,
			},
		},
		{
			// docs/postproc.md: "a file with an archive name but no magic is
			// logged and left alone".
			name:        "rar name without the magic is skipped",
			files:       map[string]string{"fake.rar": kText},
			wantSkipped: []string{"fake.rar"},
		},
		{
			name:        "empty file with an archive name is skipped",
			files:       map[string]string{"empty.rar": kNone, "empty.7z": kNone, "empty.zip": kNone},
			wantSkipped: []string{"empty.7z", "empty.rar", "empty.zip"},
		},
		{
			name:        "file shorter than the magic is skipped",
			files:       map[string]string{"short.rar": kShrt},
			wantSkipped: []string{"short.rar"},
		},
		{
			name: "bad ones are skipped and good ones kept",
			files: map[string]string{
				"good.rar": kRar, "bad.7z": kText, "bad.zip": kText, "good.7z": k7z,
			},
			want:        []ArchiveSet{sevenSet("good.7z", "good.7z"), rarSet("good.rar", "good.rar")},
			wantSkipped: []string{"bad.7z", "bad.zip"},
		},
		{
			// The format comes from the name; the magic must be that
			// format's magic.
			name: "magic of another format is a mismatch",
			files: map[string]string{
				"a.rar": k7z, "b.7z": kRar, "c.zip": k7z, "d.rar": kZip,
			},
			wantSkipped: []string{"a.rar", "b.7z", "c.zip", "d.rar"},
		},
		{
			name:        "first volume without magic skips the set",
			files:       map[string]string{"a.part1.rar": kText, "a.part2.rar": kText},
			wantSkipped: []string{"a.part1.rar"},
		},
		{
			name:        "7z.001 without magic skips the set",
			files:       map[string]string{"a.7z.001": kText, "a.7z.002": kText},
			wantSkipped: []string{"a.7z.001"},
		},
		{
			name:  "old style volumes without their .rar are no set",
			files: map[string]string{"a.r00": kRar, "a.r01": kRar},
		},
		{
			// docs/postproc.md "Extraction": nested archives are found in
			// _unpack; paths are relative to the root.
			name: "archives in a subfolder keep their relative path",
			files: map[string]string{
				"_unpack/in.part1.rar": kRar, "_unpack/in.part2.rar": kRar, "top.rar": kRar,
			},
			want: []ArchiveSet{
				rarSet("_unpack/in.part1.rar", "_unpack/in.part1.rar", "_unpack/in.part2.rar"),
				rarSet("top.rar", "top.rar"),
			},
		},
		{
			name: "same set name in two folders is two sets",
			files: map[string]string{
				"a/x.rar": kRar, "b/x.rar": kRar,
			},
			want: []ArchiveSet{rarSet("a/x.rar", "a/x.rar"), rarSet("b/x.rar", "b/x.rar")},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			var names []string
			for n, kind := range tt.files {
				writeTestFile(t, filepath.Join(dir, filepath.FromSlash(n)), content[kind])
				names = append(names, n)
			}
			// The order of names must not matter.
			sort.Sort(sort.Reverse(sort.StringSlice(names)))

			root, err := os.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = root.Close() }()

			sets, skipped, err := FindArchives(root, names)
			if err != nil {
				t.Fatalf("FindArchives error = %v", err)
			}
			if len(sets) != len(tt.want) {
				t.Fatalf("got %d sets %+v, want %d %+v", len(sets), sets, len(tt.want), tt.want)
			}
			for i, w := range tt.want {
				g := sets[i]
				if g.Format != w.Format || g.First != w.First {
					t.Errorf("set %d = {%d %q}, want {%d %q}", i, g.Format, g.First, w.Format, w.First)
				}
				gv, wv := slices.Clone(g.Volumes), slices.Clone(w.Volumes)
				slices.Sort(gv)
				slices.Sort(wv)
				if !slices.Equal(gv, wv) {
					t.Errorf("set %q volumes = %q, want %q", w.First, gv, wv)
				}
				if !slices.Contains(g.Volumes, g.First) {
					t.Errorf("set %q: Volumes %q lack First", g.First, g.Volumes)
				}
			}
			gs := slices.Clone(skipped)
			slices.Sort(gs)
			if len(gs) != len(tt.wantSkipped) || (len(gs) > 0 && !slices.Equal(gs, tt.wantSkipped)) {
				t.Errorf("skipped = %q, want %q", gs, tt.wantSkipped)
			}
		})
	}
}

func TestFindArchives_SkippedFirstVolumeOfASet(t *testing.T) {
	// The first volume of a set has no magic: it is skipped, and the later
	// volumes do not turn into a set of their own.
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "a.part1.rar"), []byte("not a rar"))
	writeTestFile(t, filepath.Join(dir, "a.part2.rar"), withMagic(magicRar))
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()

	sets, skipped, err := FindArchives(root, []string{"a.part1.rar", "a.part2.rar"})
	if err != nil {
		t.Fatal(err)
	}
	if len(sets) != 0 {
		t.Errorf("sets = %+v, want none: a.part2.rar is a later volume", sets)
	}
	if !slices.Contains(skipped, "a.part1.rar") {
		t.Errorf("skipped = %q, want a.part1.rar in it", skipped)
	}
}

func TestFindArchives_LinkOutsideTheRootIsNotAnArchive(t *testing.T) {
	// Everything in the job directory is untrusted (postproc doc.go): a
	// link to a file outside it must not be read.
	outer := t.TempDir()
	writeTestFile(t, filepath.Join(outer, "secret.rar"), withMagic(magicRar))
	dir := filepath.Join(outer, "job")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outer, "secret.rar"), filepath.Join(dir, "evil.rar")); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, "good.rar"), withMagic(magicRar))
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()

	// Either an error or a result without the link is acceptable; a set
	// that contains the link is not.
	sets, _, _ := FindArchives(root, []string{"evil.rar", "good.rar"})
	for _, s := range sets {
		if slices.Contains(s.Volumes, "evil.rar") || s.First == "evil.rar" {
			t.Errorf("set %+v contains the link to a file outside the job directory", s)
		}
	}
}

func TestFindArchives_NoNames(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	sets, skipped, err := FindArchives(root, nil)
	if err != nil || len(sets) != 0 || len(skipped) != 0 {
		t.Errorf("FindArchives(nil) = %v, %v, %v, want nothing", sets, skipped, err)
	}
}

// ---- Extract ----------------------------------------------------------

const bigLimit = 1 << 30

// jobDir is a job directory with an empty _unpack folder.
func jobDir(t *testing.T) (dir, dest string) {
	t.Helper()
	dir = t.TempDir()
	dest = filepath.Join(dir, UnpackDir)
	if err := os.Mkdir(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir, dest
}

// treeFiles returns the regular files under dir by slash path.
func treeFiles(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type().IsRegular() {
			rel, _ := filepath.Rel(dir, p)
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			out[filepath.ToSlash(rel)] = b
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func assertFiles(t *testing.T, dest string, want map[string][]byte) {
	t.Helper()
	got := treeFiles(t, dest)
	for name, content := range want {
		g, ok := got[name]
		if !ok {
			t.Errorf("%s was not extracted", name)
			continue
		}
		if !bytes.Equal(g, content) {
			t.Errorf("%s: %d bytes, want %d (content differs)", name, len(g), len(content))
		}
	}
	for name := range got {
		if _, ok := want[name]; !ok {
			t.Errorf("unexpected extracted file %s", name)
		}
	}
}

// realUnrar returns Tools with the installed unrar only.
func realUnrar(t *testing.T) (*Tools, string) {
	t.Helper()
	bin := requireBinary(t, "unrar")
	tools := Discover(context.Background(), ToolPaths{Unrar: bin})
	if s := statusByName(t, tools, ToolUnrar); !s.Available {
		t.Fatalf("Discover(unrar=%s) = %+v, want available", bin, s)
	}
	return tools, bin
}

// real7z returns Tools with the installed 7z only.
func real7z(t *testing.T) (*Tools, string) {
	t.Helper()
	bin := requireBinary(t, "7z", "7zz")
	tools := Discover(context.Background(), ToolPaths{SevenZip: bin})
	if s := statusByName(t, tools, ToolSevenZip); !s.Available {
		t.Fatalf("Discover(7z=%s) = %+v, want available", bin, s)
	}
	return tools, bin
}

// make7z creates archive name in dir from files with the real 7z and
// returns the names of the files it wrote (several with -v).
func make7z(t *testing.T, bin, dir, name string, files map[string][]byte, opts ...string) []string {
	t.Helper()
	src := t.TempDir()
	tops := map[string]bool{}
	for n, c := range files {
		writeTestFile(t, filepath.Join(src, filepath.FromSlash(n)), c)
		tops[strings.SplitN(n, "/", 2)[0]] = true
	}
	args := append([]string{"a", "-bd", "-y"}, opts...)
	args = append(args, filepath.Join(dir, name))
	for n := range tops {
		args = append(args, n)
	}
	if out, code := runCmd(t, src, bin, args...); code != 0 {
		t.Fatalf("7z a exit %d:\n%s", code, out)
	}
	matches, err := filepath.Glob(filepath.Join(dir, name+"*"))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, m := range matches {
		names = append(names, filepath.Base(m))
	}
	sort.Strings(names)
	return names
}

// zipBytes builds a zip archive with archive/zip.
func zipBytes(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		w, err := zw.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(files[n]); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestExtract_RealUnrar(t *testing.T) {
	hello := []byte("hello rar5\n")
	big := pseudoRandom(5000, 7)
	inner := buildRAR5([]rarEntry{{Name: "deep.txt", Data: []byte("deep")}})

	tests := []struct {
		name     string
		entries  []rarEntry
		volData  int
		password string
		want     map[string][]byte
	}{
		{
			name: "single archive with files and folders",
			entries: []rarEntry{
				{Name: "a.txt", Data: hello},
				{Name: "sub", Dir: true},
				{Name: "sub/b.bin", Data: big},
				{Name: "empty.txt"},
			},
			want: map[string][]byte{"a.txt": hello, "sub/b.bin": big, "empty.txt": {}},
		},
		{
			// docs/specs/rar5.md "Volumes": only the first volume is passed,
			// unrar finds the rest.
			name: "two volumes with the file data split",
			entries: []rarEntry{
				{Name: "first.txt", Data: hello},
				{Name: "big.bin", Data: big},
				{Name: "last.txt", Data: []byte("last")},
			},
			volData: 3000,
			want:    map[string][]byte{"first.txt": hello, "big.bin": big, "last.txt": []byte("last")},
		},
		{
			// docs/postproc.md "Nesting": Extract does one pass. A rar inside
			// the rar comes out as a file; the caller extracts it next.
			name:    "rar inside rar is not extracted by Extract itself",
			entries: []rarEntry{{Name: "inner.rar", Data: inner}, {Name: "note.txt", Data: hello}},
			want:    map[string][]byte{"inner.rar": inner, "note.txt": hello},
		},
		{
			// A job password on an archive that is not encrypted must not break it.
			name:     "password on an unencrypted archive",
			entries:  []rarEntry{{Name: "a.txt", Data: hello}},
			password: "s3cret pass;word",
			want:     map[string][]byte{"a.txt": hello},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tools, _ := realUnrar(t)
			dir, dest := jobDir(t)
			set := ArchiveSet{Format: FormatRar}
			if tt.volData > 0 {
				names := writeRAR5Set(t, dir, "set", tt.entries, tt.volData)
				set.First, set.Volumes = names[0], names
			} else {
				writeRAR5(t, dir, "single.rar", tt.entries)
				set.First, set.Volumes = "single.rar", []string{"single.rar"}
			}

			res, err := tools.Extract(context.Background(), dir, set, dest, tt.password, bigLimit)
			if err != nil {
				t.Fatalf("Extract error = %v\noutput:\n%s", err, res.Output)
			}
			if res.Code != 0 {
				t.Errorf("Code = %d, want 0", res.Code)
			}
			assertFiles(t, dest, tt.want)
			if tt.password != "" && bytes.Contains(res.Output, []byte(tt.password)) {
				t.Errorf("Output contains the password:\n%s", res.Output)
			}
		})
	}
}

func TestExtract_RealUnrarWithUnsafeEntries(t *testing.T) {
	// docs/specs/external-tools.md "Local checks": unrar strips "../" and
	// the leading "/" and skips the links with exit 1, which is a
	// warning, not a failure (docs/postproc.md "Results").
	tools, _ := realUnrar(t)
	dir, dest := jobDir(t)
	writeRAR5(t, dir, "bad.rar", []rarEntry{
		{Name: "../x", Data: []byte("up")},
		{Name: "/abs/y", Data: []byte("abs")},
		{Name: "ok.txt", Data: []byte("ok")},
		{Name: "link-out", Symlink: "/etc"},
		{Name: "link-up", Symlink: "../../.."},
	})
	set := ArchiveSet{Format: FormatRar, First: "bad.rar", Volumes: []string{"bad.rar"}}

	res, err := tools.Extract(context.Background(), dir, set, dest, "", bigLimit)
	if err != nil {
		t.Fatalf("Extract error = %v, want nil: exit 1 is a warning\noutput:\n%s", err, res.Output)
	}
	if res.Code != 1 {
		t.Errorf("Code = %d, want 1", res.Code)
	}
	if got := readTestFile(t, filepath.Join(dest, "ok.txt")); string(got) != "ok" {
		t.Errorf("ok.txt = %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "x")); err == nil {
		t.Error("../x was written outside the destination")
	}
}

func TestExtract_Real7z(t *testing.T) {
	hello := []byte("hello 7z\n")
	big := pseudoRandom(6000, 3)
	files := map[string][]byte{"a.txt": hello, "sub/b.bin": big}

	tests := []struct {
		name  string
		build func(t *testing.T, bin, dir string) (first string, vols []string)
	}{
		{
			name: "single 7z with a folder",
			build: func(t *testing.T, bin, dir string) (string, []string) {
				names := make7z(t, bin, dir, "x.7z", files)
				return "x.7z", names
			},
		},
		{
			// docs/specs/external-tools.md: "Handles .7z, .7z.001
			// multi-volume".
			name: "multi-volume 7z.001",
			build: func(t *testing.T, bin, dir string) (string, []string) {
				names := make7z(t, bin, dir, "v.7z", files, "-v2k")
				if len(names) < 3 {
					t.Fatalf("7z made %d volumes, want at least 3: %v", len(names), names)
				}
				return "v.7z.001", names
			},
		},
		{
			name: "zip built with archive/zip",
			build: func(t *testing.T, _, dir string) (string, []string) {
				writeTestFile(t, filepath.Join(dir, "z.zip"), zipBytes(t, files))
				return "z.zip", []string{"z.zip"}
			},
		},
		{
			name: "zip made by 7z",
			build: func(t *testing.T, bin, dir string) (string, []string) {
				names := make7z(t, bin, dir, "z7.zip", files, "-tzip")
				return "z7.zip", names
			},
		},
		{
			name: "multi-volume zip.001",
			build: func(t *testing.T, bin, dir string) (string, []string) {
				names := make7z(t, bin, dir, "zv.zip", files, "-tzip", "-v2k")
				return "zv.zip.001", names
			},
		},
	}
	for _, tt := range tests {
		for _, password := range []string{"", "some pass;word"} {
			t.Run(fmt.Sprintf("%s password=%q", tt.name, password), func(t *testing.T) {
				tools, bin := real7z(t)
				dir, dest := jobDir(t)
				first, vols := tt.build(t, bin, dir)
				set := ArchiveSet{Format: Format7z, First: first, Volumes: vols}

				res, err := tools.Extract(context.Background(), dir, set, dest, password, bigLimit)
				if err != nil {
					t.Fatalf("Extract error = %v\noutput:\n%s", err, res.Output)
				}
				if res.Code != 0 {
					t.Errorf("Code = %d, want 0", res.Code)
				}
				assertFiles(t, dest, files)
			})
		}
	}
}

// ---- Extract with fake tools ------------------------------------------

// fakeUnrar returns Tools whose unrar runs xBody for "x" and delegates
// every other command (the version, the listing) to the real unrar.
func fakeUnrar(t *testing.T, xBody string) *Tools {
	t.Helper()
	real := requireBinary(t, "unrar")
	emptyPath(t)
	p := writeScript(t, t.TempDir(), "unrar", `if [ "$1" != x ]; then exec '`+real+`' "$@"; fi`+"\n"+xBody)
	tools := Discover(context.Background(), ToolPaths{Unrar: p})
	if s := statusByName(t, tools, ToolUnrar); !s.Available {
		t.Fatalf("fake unrar not available: %+v", s)
	}
	return tools
}

// fake7z is fakeUnrar for 7z.
func fake7z(t *testing.T, xBody string) *Tools {
	t.Helper()
	real := requireBinary(t, "7z", "7zz")
	emptyPath(t)
	p := writeScript(t, t.TempDir(), "7z", `if [ "$1" != x ]; then exec '`+real+`' "$@"; fi`+"\n"+xBody)
	tools := Discover(context.Background(), ToolPaths{SevenZip: p})
	if s := statusByName(t, tools, ToolSevenZip); !s.Available {
		t.Fatalf("fake 7z not available: %+v", s)
	}
	return tools
}

// extractCase is a tool with a real archive in the job directory so the
// listing step works, and a fake "x" command.
type extractCase struct {
	name string
	// tools returns the fake tools (the script body runs for "x").
	tools func(t *testing.T, body string) *Tools
	// prepare puts a small real archive into dir and returns its set.
	prepare func(t *testing.T, dir string) ArchiveSet
	// destArg returns the destination as the tool receives it.
	destArg func(dest string) string
}

var (
	listedFiles = map[string][]byte{"a.txt": []byte("0123456789"), "b.txt": []byte("abcdefghij")}

	rarCase = extractCase{
		name:  "unrar",
		tools: fakeUnrar,
		prepare: func(t *testing.T, dir string) ArchiveSet {
			writeRAR5(t, dir, "a.rar", []rarEntry{{Name: "a.txt", Data: listedFiles["a.txt"]}, {Name: "b.txt", Data: listedFiles["b.txt"]}})
			return ArchiveSet{Format: FormatRar, First: "a.rar", Volumes: []string{"a.rar"}}
		},
		destArg: func(dest string) string { return dest + "/" },
	}
	sevenCase = extractCase{
		name:  "7z",
		tools: fake7z,
		prepare: func(t *testing.T, dir string) ArchiveSet {
			bin := requireBinary(t, "7z", "7zz")
			names := make7z(t, bin, dir, "a.7z", listedFiles)
			return ArchiveSet{Format: Format7z, First: "a.7z", Volumes: names}
		},
		destArg: func(dest string) string { return "-o" + dest },
	}
	extractCases = []extractCase{rarCase, sevenCase}
)

func TestExtract_ExitCodes(t *testing.T) {
	type want int
	const (
		wantOK want = iota
		wantPassword
		wantFail
	)
	tests := []struct {
		name string
		tool string // "unrar" or "7z"
		code int
		out  string
		want want
	}{
		// docs/postproc.md "Results" and external-tools.md exit code tables.
		{"unrar 0 is success", "unrar", 0, "All OK", wantOK},
		{"unrar 1 is a warning", "unrar", 1, "Skipping the potentially unsafe link", wantOK},
		{"unrar 11 is a wrong password", "unrar", 11, "The specified password is incorrect.", wantPassword},
		{"unrar 255 needs a password", "unrar", 255, "", wantPassword},
		{"unrar Wrong password in the output", "unrar", 3, "Checksum error\nWrong password\n", wantPassword},
		{"unrar 2 fatal error", "unrar", 2, "Fatal error", wantFail},
		{"unrar 3 CRC error", "unrar", 3, "CRC failed in a.txt", wantFail},
		{"unrar 4 locked", "unrar", 4, "Locked", wantFail},
		{"unrar 5 write error", "unrar", 5, "Write error", wantFail},
		{"unrar 6 open error", "unrar", 6, "Cannot find volume a.part2.rar", wantFail},
		{"unrar 7 bad option", "unrar", 7, "Unknown option", wantFail},
		{"unrar 8 no memory", "unrar", 8, "Not enough memory", wantFail},
		{"unrar 9 create error", "unrar", 9, "Cannot create a.txt", wantFail},
		{"unrar 10 no files", "unrar", 10, "No files to extract", wantFail},
		{"unrar 12 read error", "unrar", 12, "Read error", wantFail},
		{"unrar 13 bad archive", "unrar", 13, "Bad archive", wantFail},

		{"7z 0 is success", "7z", 0, "Everything is Ok", wantOK},
		{"7z 1 is a warning", "7z", 1, "WARNING: Some files are locked", wantOK},
		// external-tools.md "Local checks": encrypted archives exit 2 with
		// "Wrong password?" in the output.
		{"7z wrong password", "7z", 2, "ERROR: Wrong password? : a.txt", wantPassword},
		{"7z 2 fatal error", "7z", 2, "ERROR: Cannot open the file as archive", wantFail},
		{"7z 7 command line error", "7z", 7, "Command Line Error", wantFail},
		{"7z 8 no memory", "7z", 8, "Can't allocate required memory", wantFail},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := rarCase
			if tt.tool == "7z" {
				c = sevenCase
			}
			dir, dest := jobDir(t)
			set := c.prepare(t, dir)
			tools := c.tools(t, fmt.Sprintf("cat <<'EOT'\n%s\nEOT\nexit %d", tt.out, tt.code))

			res, err := tools.Extract(context.Background(), dir, set, dest, "", bigLimit)
			switch tt.want {
			case wantOK:
				if err != nil {
					t.Fatalf("error = %v, want nil", err)
				}
				if res.Code != tt.code {
					t.Errorf("Code = %d, want %d", res.Code, tt.code)
				}
			case wantPassword:
				if !errors.Is(err, ErrPasswordRequired) {
					t.Fatalf("error = %v, want ErrPasswordRequired", err)
				}
			case wantFail:
				if err == nil {
					t.Fatal("error = nil, want a failure")
				}
				for _, bad := range []error{ErrPasswordRequired, ErrToolMissing, ErrUnpackTooLarge, context.Canceled} {
					if errors.Is(err, bad) {
						t.Errorf("error = %v, must not be %v", err, bad)
					}
				}
				// "an error that carries the result": the result is filled in too.
				if res.Code != tt.code {
					t.Errorf("Code = %d, want %d with the error", res.Code, tt.code)
				}
				if tt.out != "" && !strings.Contains(string(res.Output), strings.SplitN(tt.out, "\n", 2)[0]) {
					t.Errorf("Output = %q, want the tool output", res.Output)
				}
			}
		})
	}
}

func TestExtract_ExitCodesWithoutPasswordTextAreNotPasswordErrors(t *testing.T) {
	// A CRC error is a damaged archive, not a password problem, unless the
	// tool says so (docs/postproc.md "Results").
	dir, dest := jobDir(t)
	set := rarCase.prepare(t, dir)
	tools := rarCase.tools(t, `echo 'CRC failed in a.txt. The file is corrupt'; exit 3`)
	_, err := tools.Extract(context.Background(), dir, set, dest, "", bigLimit)
	if err == nil || errors.Is(err, ErrPasswordRequired) {
		t.Errorf("error = %v, want a plain failure", err)
	}
}

func TestExtract_Arguments(t *testing.T) {
	// docs/postproc.md "Running the tools":
	//   unrar x -o+ -y -p- <first volume> <job>/_unpack/   (-p<password> as ONE argument)
	//   7z x -y -bd -p -o_unpack <first volume>           (-o relative to the job dir; -p<password> as ONE argument)
	passwords := []string{"", "secret", "with space", `we"ird;$(x)`, "-x"}
	for _, c := range extractCases {
		for _, pw := range passwords {
			t.Run(fmt.Sprintf("%s password=%q", c.name, pw), func(t *testing.T) {
				rec := t.TempDir()
				body := `printf '%s\n' "$@" > '` + filepath.Join(rec, "args") + `'; pwd -P > '` + filepath.Join(rec, "pwd") + `'; exit 0`
				dir, dest := jobDir(t)
				set := c.prepare(t, dir) // before c.tools: that empties PATH
				tools := c.tools(t, body)

				if _, err := tools.Extract(context.Background(), dir, set, dest, pw, bigLimit); err != nil {
					t.Fatal(err)
				}

				var want []string
				if c.name == "unrar" {
					p := "-p-"
					if pw != "" {
						p = "-p" + pw
					}
					want = []string{"x", "-o+", "-y", p, set.First, dest + "/"}
				} else {
					p := "-p"
					if pw != "" {
						p = "-p" + pw
					}
					// 7z replaces "*" in an absolute -o path with the archive
					// name, so -o is relative to the job directory.
					rel, err := filepath.Rel(dir, dest)
					if err != nil {
						t.Fatal(err)
					}
					want = []string{"x", "-y", "-bd", p, "-o" + rel, set.First}
				}
				got := strings.Split(strings.TrimSuffix(string(readTestFile(t, filepath.Join(rec, "args"))), "\n"), "\n")
				// A password with a quote or newline would not survive the
				// line-based recording; none of the test passwords has one.
				if !slices.Equal(got, want) {
					t.Errorf("args = %q\nwant   %q", got, want)
				}
				wantDir, _ := filepath.EvalSymlinks(dir)
				if pwd := strings.TrimSpace(string(readTestFile(t, filepath.Join(rec, "pwd")))); pwd != wantDir {
					t.Errorf("working directory = %q, want the job directory %q", pwd, wantDir)
				}
			})
		}
	}
}

func TestExtract_PasswordNeverInOutput(t *testing.T) {
	// postproc.go ExtractResult.Output: "with the password masked", also
	// for a failed run.
	const pw = "hunter2-Zq"
	tests := []struct {
		name string
		body string
		fail bool
	}{
		{"echoed on stdout", `echo "Extracting with password hunter2-Zq now"; exit 0`, false},
		{"echoed on stderr", `echo "bad password hunter2-Zq" >&2; exit 0`, false},
		{"echoed as the argument", `echo "$@"; exit 0`, false},
		{"echoed by a failing run", `echo "CRC failed, password was hunter2-Zq"; exit 3`, true},
		{"repeated", `echo "hunter2-Zq hunter2-Zq hunter2-Zq"; exit 1`, false},
	}
	for _, c := range extractCases {
		for _, tt := range tests {
			t.Run(c.name+" "+tt.name, func(t *testing.T) {
				dir, dest := jobDir(t)
				set := c.prepare(t, dir)
				tools := c.tools(t, tt.body)
				res, err := tools.Extract(context.Background(), dir, set, dest, pw, bigLimit)
				if (err != nil) != tt.fail {
					t.Fatalf("error = %v, want failure = %v", err, tt.fail)
				}
				if bytes.Contains(res.Output, []byte(pw)) {
					t.Errorf("Output contains the password: %q", res.Output)
				}
				if err != nil && strings.Contains(err.Error(), pw) {
					t.Errorf("error text contains the password: %v", err)
				}
			})
		}
	}
}

func TestExtract_OutputIsCapped(t *testing.T) {
	for _, c := range extractCases {
		t.Run(c.name, func(t *testing.T) {
			dir, dest := jobDir(t)
			set := c.prepare(t, dir)
			tools := c.tools(t, `echo FIRSTLINE; head -c 200000 /dev/zero | tr '\0' x; echo; echo LASTLINE; exit 0`)
			res, err := tools.Extract(context.Background(), dir, set, dest, "", bigLimit)
			if err != nil {
				t.Fatal(err)
			}
			if len(res.Output) > MaxOutput {
				t.Errorf("len(Output) = %d, want at most %d", len(res.Output), MaxOutput)
			}
			if !bytes.Contains(res.Output, []byte("LASTLINE")) || bytes.Contains(res.Output, []byte("FIRSTLINE")) {
				t.Error("Output is not the tail of the tool output")
			}
		})
	}
}

func TestExtract_ToolMissing(t *testing.T) {
	tests := []struct {
		name string
		set  func(t *testing.T, dir string) ArchiveSet
	}{
		{"unrar", rarCase.prepare},
		{"7z", func(t *testing.T, dir string) ArchiveSet {
			writeTestFile(t, filepath.Join(dir, "a.zip"), zipBytes(t, listedFiles))
			return ArchiveSet{Format: Format7z, First: "a.zip", Volumes: []string{"a.zip"}}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir, dest := jobDir(t)
			set := tt.set(t, dir)
			emptyPath(t)
			tools := Discover(context.Background(), ToolPaths{})
			_, err := tools.Extract(context.Background(), dir, set, dest, "", bigLimit)
			if !errors.Is(err, ErrToolMissing) {
				t.Errorf("error = %v, want ErrToolMissing", err)
			}
		})
	}
}

func TestExtract_OnlyTheNeededToolMatters(t *testing.T) {
	// "A missing tool disables only the stage that needs it": 7z is
	// installed, unrar is not, so a rar set fails and a zip set works.
	bin := requireBinary(t, "7z", "7zz")
	emptyPath(t)
	tools := Discover(context.Background(), ToolPaths{SevenZip: bin})

	dir, dest := jobDir(t)
	rarSet := rarCase.prepare(t, dir)
	if _, err := tools.Extract(context.Background(), dir, rarSet, dest, "", bigLimit); !errors.Is(err, ErrToolMissing) {
		t.Errorf("rar set: error = %v, want ErrToolMissing", err)
	}

	writeTestFile(t, filepath.Join(dir, "a.zip"), zipBytes(t, listedFiles))
	zipSet := ArchiveSet{Format: Format7z, First: "a.zip", Volumes: []string{"a.zip"}}
	if _, err := tools.Extract(context.Background(), dir, zipSet, dest, "", bigLimit); err != nil {
		t.Errorf("zip set: error = %v, want nil", err)
	}
}

func TestExtract_ContextEndsTheTool(t *testing.T) {
	for _, c := range extractCases {
		for _, how := range []string{"cancel", "deadline"} {
			t.Run(c.name+" "+how, func(t *testing.T) {
				dir, dest := jobDir(t)
				set := c.prepare(t, dir)
				started := filepath.Join(t.TempDir(), "started")
				tools := c.tools(t, `: > '`+started+`'; exec sleep 60`)

				ctx, cancel := context.WithCancel(context.Background())
				want := context.Canceled
				if how == "deadline" {
					ctx, cancel = context.WithTimeout(context.Background(), 500*time.Millisecond)
					want = context.DeadlineExceeded
				}
				defer cancel()

				done := make(chan error, 1)
				go func() {
					_, err := tools.Extract(ctx, dir, set, dest, "", bigLimit)
					done <- err
				}()
				if how == "cancel" {
					waitForFile(t, started)
					cancel()
				}
				select {
				case err := <-done:
					if !errors.Is(err, want) {
						t.Errorf("error = %v, want %v", err, want)
					}
					if errors.Is(err, ErrUnpackTooLarge) || errors.Is(err, ErrPasswordRequired) {
						t.Errorf("error = %v: a cancelled run is neither too large nor a password error", err)
					}
				case <-time.After(10 * time.Second):
					t.Fatal("the tool was not stopped by the context")
				}
			})
		}
	}
}

func TestExtract_ContextEndsToolThatLeavesAChildBehind(t *testing.T) {
	// docs/postproc.md "Running the tools": WaitDelay keeps Wait from
	// hanging when the killed tool's child holds the output pipe.
	dir, dest := jobDir(t)
	set := rarCase.prepare(t, dir)
	tools := rarCase.tools(t, `sleep 60 & wait`)
	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()

	done := make(chan error, 1)
	go func() {
		_, err := tools.Extract(ctx, dir, set, dest, "", bigLimit)
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("error = %v, want context.DeadlineExceeded", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("Extract hung on a killed tool whose child keeps the pipe open")
	}
}

// ---- Size limits ------------------------------------------------------

func TestExtract_ListedSizeAgainstLimit(t *testing.T) {
	// docs/postproc.md "Size cap": the total from the listing (unrar lt,
	// 7z l -slt) must fit before anything is extracted. The two files
	// together are 20 bytes; the limit is "beyond limit", so exactly 20
	// still fits.
	const total = 20
	tests := []struct {
		name    string
		limit   int64
		tooBig  bool
		useCase extractCase
	}{
		{"unrar: limit below the total", total - 1, true, rarCase},
		{"unrar: limit equal to the total", total, false, rarCase},
		{"unrar: limit above the total", total + 1000, false, rarCase},
		{"unrar: limit 1", 1, true, rarCase},
		{"7z: limit below the total", total - 1, true, sevenCase},
		{"7z: limit equal to the total", total, false, sevenCase},
		{"7z: limit above the total", total + 1000, false, sevenCase},
		{"7z: limit 1", 1, true, sevenCase},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ran := filepath.Join(t.TempDir(), "x-ran")
			dir, dest := jobDir(t)
			set := tt.useCase.prepare(t, dir) // before .tools: that empties PATH
			tools := tt.useCase.tools(t, `: > '`+ran+`'; exit 0`)

			_, err := tools.Extract(context.Background(), dir, set, dest, "", tt.limit)
			_, ranErr := os.Stat(ran)
			if tt.tooBig {
				if !errors.Is(err, ErrUnpackTooLarge) {
					t.Errorf("error = %v, want ErrUnpackTooLarge", err)
				}
				if ranErr == nil {
					t.Error("the extract command ran although the listing exceeds the limit")
				}
				return
			}
			if err != nil {
				t.Errorf("error = %v, want nil", err)
			}
			if ranErr != nil {
				t.Error("the extract command did not run")
			}
		})
	}
}

func TestExtract_ListedSizeOfMultiVolumeSets(t *testing.T) {
	// A file split over volumes is listed once; the limit is the sum of
	// the unpacked file sizes (4000 + 1000), not of the parts.
	const total = 5000
	t.Run("rar two volumes", func(t *testing.T) {
		tools, _ := realUnrar(t)
		for _, tc := range []struct {
			limit  int64
			tooBig bool
		}{{total, false}, {total - 1, true}} {
			dir, dest := jobDir(t)
			names := writeRAR5Set(t, dir, "set", []rarEntry{
				{Name: "first.txt", Data: pseudoRandom(1000, 1)},
				{Name: "big.bin", Data: pseudoRandom(4000, 2)},
			}, 3000)
			set := ArchiveSet{Format: FormatRar, First: names[0], Volumes: names}
			_, err := tools.Extract(context.Background(), dir, set, dest, "", tc.limit)
			if tc.tooBig != errors.Is(err, ErrUnpackTooLarge) || (!tc.tooBig && err != nil) {
				t.Errorf("limit %d: error = %v, want too large = %v", tc.limit, err, tc.tooBig)
			}
		}
	})
	t.Run("7z volumes", func(t *testing.T) {
		tools, bin := real7z(t)
		for _, tc := range []struct {
			limit  int64
			tooBig bool
		}{{total, false}, {total - 1, true}} {
			dir, dest := jobDir(t)
			names := make7z(t, bin, dir, "v.7z", map[string][]byte{
				"first.txt": pseudoRandom(1000, 1), "big.bin": pseudoRandom(4000, 2),
			}, "-v2k")
			set := ArchiveSet{Format: Format7z, First: "v.7z.001", Volumes: names}
			_, err := tools.Extract(context.Background(), dir, set, dest, "", tc.limit)
			if tc.tooBig != errors.Is(err, ErrUnpackTooLarge) || (!tc.tooBig && err != nil) {
				t.Errorf("limit %d: error = %v, want too large = %v", tc.limit, err, tc.tooBig)
			}
		}
	})
}

func TestExtract_WatcherStopsAToolThatWritesTooMuch(t *testing.T) {
	// docs/postproc.md "Size cap": while a tool runs, a watcher sums
	// _unpack every 2 s and cancels the tool when the cap is passed. The
	// listing is small here (20 bytes), so only the watcher can notice.
	// The test waits for one watcher tick (about 2 s).
	for _, c := range extractCases {
		t.Run(c.name, func(t *testing.T) {
			dir, dest := jobDir(t)
			set := c.prepare(t, dir)
			rec := t.TempDir()
			body := `dd if=/dev/zero of='` + filepath.Join(dest, "big") + `' bs=1024 count=4096 2>/dev/null; ` +
				`: > '` + filepath.Join(rec, "wrote") + `'; exec sleep 60`
			tools := c.tools(t, body)

			start := time.Now()
			done := make(chan error, 1)
			go func() {
				_, err := tools.Extract(context.Background(), dir, set, dest, "", 1<<20)
				done <- err
			}()
			select {
			case err := <-done:
				if !errors.Is(err, ErrUnpackTooLarge) {
					t.Errorf("error = %v, want ErrUnpackTooLarge", err)
				}
				if errors.Is(err, context.Canceled) && !errors.Is(err, ErrUnpackTooLarge) {
					t.Errorf("error = %v: the watcher's cancel must not look like the caller's", err)
				}
			case <-time.After(15 * time.Second):
				t.Fatal("the watcher did not stop the tool within 15 s (interval is 2 s)")
			}
			if _, err := os.Stat(filepath.Join(rec, "wrote")); err != nil {
				t.Errorf("the fake tool never wrote its file: %v", err)
			}
			t.Logf("stopped after %v", time.Since(start))
		})
	}
}

func TestExtract_WatcherLeavesAToolUnderTheLimitAlone(t *testing.T) {
	// The tool runs for longer than one watcher tick and stays under the
	// limit: no false alarm.
	dir, dest := jobDir(t)
	set := rarCase.prepare(t, dir)
	body := `dd if=/dev/zero of='` + filepath.Join(dest, "small") + `' bs=1024 count=100 2>/dev/null; sleep 2.6; exit 0`
	tools := rarCase.tools(t, body)

	if _, err := tools.Extract(context.Background(), dir, set, dest, "", 1<<20); err != nil {
		t.Errorf("error = %v, want nil", err)
	}
}

// ---- maskPassword -----------------------------------------------------

func TestMaskPassword(t *testing.T) {
	tests := []struct {
		name string
		in   []string
		want []string
	}{
		{"nil", nil, nil},
		{"empty", []string{}, nil},
		{"bare -p stays", []string{"-p"}, []string{"-p"}},
		{"-p- stays", []string{"-p-"}, []string{"-p-"}},
		{"password is masked", []string{"-psecret"}, []string{"-p***"}},
		{"password with spaces is one argument and masked", []string{"-pwith space"}, []string{"-p***"}},
		{"password starting with a dash", []string{"-p-x"}, []string{"-p***"}},
		{"already masked", []string{"-p***"}, []string{"-p***"}},
		{
			name: "unrar command line",
			in:   []string{"x", "-o+", "-y", "-pS3cret", "a.part1.rar", "/job/_unpack/"},
			want: []string{"x", "-o+", "-y", "-p***", "a.part1.rar", "/job/_unpack/"},
		},
		{
			name: "unrar without a password",
			in:   []string{"x", "-o+", "-y", "-p-", "a.rar", "/job/_unpack/"},
			want: []string{"x", "-o+", "-y", "-p-", "a.rar", "/job/_unpack/"},
		},
		{
			name: "7z command line",
			in:   []string{"x", "-y", "-bd", "-pS3cret", "-o/job/_unpack", "a.7z"},
			want: []string{"x", "-y", "-bd", "-p***", "-o/job/_unpack", "a.7z"},
		},
		{
			name: "7z without a password",
			in:   []string{"x", "-y", "-bd", "-p", "-o/job/_unpack", "a.7z"},
			want: []string{"x", "-y", "-bd", "-p", "-o/job/_unpack", "a.7z"},
		},
		{
			// Arguments that only contain a "p" somewhere are not passwords.
			name: "p elsewhere in an argument is unchanged",
			in:   []string{"-o/tmp/pdir", "-bd", "a-p.rar", "--p", "sp", "-P", "-x-pw", "/home/p/-psecret"},
			want: []string{"-o/tmp/pdir", "-bd", "a-p.rar", "--p", "sp", "-P", "-x-pw", "/home/p/-psecret"},
		},
		{
			name: "two password-like arguments are both masked",
			in:   []string{"-pone", "x", "-ptwo"},
			want: []string{"-p***", "x", "-p***"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := slices.Clone(tt.in)
			got := maskPassword(in)
			if len(got) != len(tt.want) || (len(got) > 0 && !slices.Equal(got, tt.want)) {
				t.Errorf("maskPassword(%q) = %q, want %q", tt.in, got, tt.want)
			}
			if !slices.Equal(in, tt.in) {
				t.Errorf("maskPassword changed its input: %q, was %q", in, tt.in)
			}
		})
	}
}
