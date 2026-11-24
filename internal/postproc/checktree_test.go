//go:build unix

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
	"syscall"
	"testing"
)

// treeEnv is a job directory with a folder to check, next to an "outside"
// folder that must never change.
type treeEnv struct {
	outer   string // parent of job and outside
	job     string // the job directory, opened as root
	check   string // job/_unpack, absolute
	outside string // outer/outside
	root    *os.Root
}

const checkDir = UnpackDir

func newTreeEnv(t *testing.T) *treeEnv {
	t.Helper()
	outer := t.TempDir()
	e := &treeEnv{
		outer:   outer,
		job:     filepath.Join(outer, "job"),
		outside: filepath.Join(outer, "outside"),
	}
	e.check = filepath.Join(e.job, checkDir)
	for _, d := range []string{e.check, filepath.Join(e.outside, "dir", "deep")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeTestFile(t, filepath.Join(e.outside, "secret.txt"), []byte("do not touch"))
	writeTestFile(t, filepath.Join(e.outside, "dir", "file.txt"), []byte("outside file"))
	writeTestFile(t, filepath.Join(e.outside, "dir", "deep", "more.txt"), []byte("deeper"))
	root, err := os.OpenRoot(e.job)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	e.root = root
	return e
}

// snapshot describes every entry under dir without following links.
func snapshot(t *testing.T, dir string) string {
	t.Helper()
	var lines []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		info, err := os.Lstat(p)
		if err != nil {
			return err
		}
		line := fmt.Sprintf("%s %v %d", rel, info.Mode(), info.Size())
		if info.Mode()&os.ModeSymlink != 0 {
			target, _ := os.Readlink(p)
			line += " -> " + target
		}
		lines = append(lines, line)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(lines, "\n")
}

func nlink(t *testing.T, path string) uint64 {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	return uint64(info.Sys().(*syscall.Stat_t).Nlink) //nolint:forcetypeassert,unconvert // Nlink is uint32 on some unix platforms
}

func sortedRemoved(r []Removed) []Removed {
	out := slices.Clone(r)
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

func mustSymlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

func TestCheckTree_CleanTree(t *testing.T) {
	e := newTreeEnv(t)
	writeTestFile(t, filepath.Join(e.check, "a.txt"), []byte("123"))
	writeTestFile(t, filepath.Join(e.check, "sub", "b.bin"), bytes.Repeat([]byte{1}, 100))
	writeTestFile(t, filepath.Join(e.check, "sub", "deep", "c"), bytes.Repeat([]byte{2}, 50))
	if err := os.Mkdir(filepath.Join(e.check, "emptydir"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(e.check, "zero"), nil)
	before := snapshot(t, e.check)

	removed, entries, size, err := checkTree(context.Background(), e.root, checkDir)
	if err != nil {
		t.Fatalf("checkTree error = %v", err)
	}
	if len(removed) != 0 {
		t.Errorf("removed = %+v, want nothing", removed)
	}
	// Entries: a.txt, sub, sub/b.bin, sub/deep, sub/deep/c, emptydir, zero
	// (the checked folder itself is not counted).
	if entries != 7 {
		t.Errorf("entries = %d, want 7 (files and folders below the checked folder)", entries)
	}
	if size != 153 {
		t.Errorf("bytes = %d, want 153", size)
	}
	if after := snapshot(t, e.check); after != before {
		t.Errorf("a clean tree was changed:\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

func TestCheckTree_EmptyFolder(t *testing.T) {
	e := newTreeEnv(t)
	removed, entries, size, err := checkTree(context.Background(), e.root, checkDir)
	if err != nil || len(removed) != 0 || entries != 0 || size != 0 {
		t.Errorf("checkTree = %v, %d, %d, %v, want nothing", removed, entries, size, err)
	}
}

func TestCheckTree_RemovesLinksAndSpecialFiles(t *testing.T) {
	tests := []struct {
		name string
		// build creates the tree below e.check.
		build func(t *testing.T, e *treeEnv)
		// removed lists what must be reported (paths relative to the
		// checked folder).
		removed []Removed
		// keep are regular files (relative to e.check) that must still exist.
		keep map[string]string
	}{
		{
			// docs/postproc.md "Security": every symlink goes.
			name: "symlink to a file in the tree",
			build: func(t *testing.T, e *treeEnv) {
				writeTestFile(t, filepath.Join(e.check, "real.txt"), []byte("real"))
				mustSymlink(t, "real.txt", filepath.Join(e.check, "link"))
			},
			removed: []Removed{{Path: "link", Why: "symlink"}},
			keep:    map[string]string{"real.txt": "real"},
		},
		{
			name: "symlink to a folder in the tree",
			build: func(t *testing.T, e *treeEnv) {
				writeTestFile(t, filepath.Join(e.check, "d", "f.txt"), []byte("f"))
				mustSymlink(t, "d", filepath.Join(e.check, "dlink"))
			},
			removed: []Removed{{Path: "dlink", Why: "symlink"}},
			keep:    map[string]string{"d/f.txt": "f"},
		},
		{
			name: "dangling symlink",
			build: func(t *testing.T, e *treeEnv) {
				mustSymlink(t, "nothing-here", filepath.Join(e.check, "dangling"))
			},
			removed: []Removed{{Path: "dangling", Why: "symlink"}},
		},
		{
			// external-tools.md "Local checks": 7z still creates a
			// symlink to /etc (rewritten to an absolute path).
			name: "symlink to an absolute path",
			build: func(t *testing.T, e *treeEnv) {
				mustSymlink(t, "/etc", filepath.Join(e.check, "link-out"))
				mustSymlink(t, "/etc/passwd", filepath.Join(e.check, "link-file"))
			},
			removed: []Removed{{Path: "link-file", Why: "symlink"}, {Path: "link-out", Why: "symlink"}},
		},
		{
			name: "symlink to a file outside the job directory",
			build: func(t *testing.T, e *treeEnv) {
				mustSymlink(t, filepath.Join(e.outside, "secret.txt"), filepath.Join(e.check, "secret"))
				mustSymlink(t, "../../outside/secret.txt", filepath.Join(e.check, "rel-secret"))
			},
			removed: []Removed{{Path: "rel-secret", Why: "symlink"}, {Path: "secret", Why: "symlink"}},
		},
		{
			name: "symlink to the parent folder",
			build: func(t *testing.T, e *treeEnv) {
				mustSymlink(t, "..", filepath.Join(e.check, "up"))
				mustSymlink(t, "../..", filepath.Join(e.check, "upup"))
			},
			removed: []Removed{{Path: "up", Why: "symlink"}, {Path: "upup", Why: "symlink"}},
		},
		{
			name: "symlink loop",
			build: func(t *testing.T, e *treeEnv) {
				mustSymlink(t, "b", filepath.Join(e.check, "a"))
				mustSymlink(t, "a", filepath.Join(e.check, "b"))
				mustSymlink(t, "self", filepath.Join(e.check, "self"))
			},
			removed: []Removed{{Path: "a", Why: "symlink"}, {Path: "b", Why: "symlink"}, {Path: "self", Why: "symlink"}},
		},
		{
			name: "symlinks deep in the tree",
			build: func(t *testing.T, e *treeEnv) {
				writeTestFile(t, filepath.Join(e.check, "a", "b", "c", "keep.txt"), []byte("k"))
				mustSymlink(t, "/etc", filepath.Join(e.check, "a", "b", "c", "link"))
				mustSymlink(t, "x", filepath.Join(e.check, "a", "link2"))
			},
			removed: []Removed{{Path: "a/b/c/link", Why: "symlink"}, {Path: "a/link2", Why: "symlink"}},
			keep:    map[string]string{"a/b/c/keep.txt": "k"},
		},
		{
			name: "fifo",
			build: func(t *testing.T, e *treeEnv) {
				if err := syscall.Mkfifo(filepath.Join(e.check, "pipe"), 0o644); err != nil {
					t.Fatal(err)
				}
				writeTestFile(t, filepath.Join(e.check, "ok.txt"), []byte("ok"))
			},
			removed: []Removed{{Path: "pipe", Why: "fifo"}},
			keep:    map[string]string{"ok.txt": "ok"},
		},
		{
			name: "socket",
			build: func(t *testing.T, e *treeEnv) {
				if err := syscall.Mknod(filepath.Join(e.check, "sock"), syscall.S_IFSOCK|0o644, 0); err != nil {
					t.Skipf("cannot create a socket node: %v", err)
				}
			},
			removed: []Removed{{Path: "sock", Why: "socket"}},
		},
		{
			// A hard link to a file outside the tree: the name in the tree
			// goes, the file outside stays.
			name: "hard link to a file outside the job directory",
			build: func(t *testing.T, e *treeEnv) {
				if err := os.Link(filepath.Join(e.outside, "secret.txt"), filepath.Join(e.check, "hl")); err != nil {
					t.Skipf("cannot make a hard link: %v", err)
				}
			},
			removed: []Removed{{Path: "hl", Why: "hard link"}},
		},
		{
			name: "mixed",
			build: func(t *testing.T, e *treeEnv) {
				writeTestFile(t, filepath.Join(e.check, "keep1.txt"), []byte("1"))
				writeTestFile(t, filepath.Join(e.check, "d", "keep2.txt"), []byte("22"))
				mustSymlink(t, "/etc", filepath.Join(e.check, "d", "l"))
				if err := syscall.Mkfifo(filepath.Join(e.check, "d", "p"), 0o644); err != nil {
					t.Fatal(err)
				}
			},
			removed: []Removed{{Path: "d/l", Why: "symlink"}, {Path: "d/p", Why: "fifo"}},
			keep:    map[string]string{"keep1.txt": "1", "d/keep2.txt": "22"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newTreeEnv(t)
			tt.build(t, e)
			outsideBefore := snapshot(t, e.outside)
			secretLinks := nlink(t, filepath.Join(e.outside, "secret.txt"))

			removed, entries, size, err := checkTree(context.Background(), e.root, checkDir)
			if err != nil {
				t.Fatalf("checkTree error = %v", err)
			}
			if got := sortedRemoved(removed); !slices.Equal(got, tt.removed) {
				t.Errorf("removed = %+v, want %+v", got, tt.removed)
			}
			for _, r := range removed {
				if _, err := os.Lstat(filepath.Join(e.check, filepath.FromSlash(r.Path))); !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("%s was reported removed but still exists (err = %v)", r.Path, err)
				}
			}
			var wantBytes int64
			for name, content := range tt.keep {
				got, err := os.ReadFile(filepath.Join(e.check, filepath.FromSlash(name)))
				if err != nil || string(got) != content {
					t.Errorf("%s = %q, %v, want it kept with %q", name, got, err, content)
				}
				wantBytes += int64(len(content))
			}
			if size != wantBytes {
				t.Errorf("bytes = %d, want %d (the regular files that are left)", size, wantBytes)
			}
			if entries < len(tt.keep) {
				t.Errorf("entries = %d, want at least %d", entries, len(tt.keep))
			}
			if after := snapshot(t, e.outside); after != outsideBefore {
				t.Errorf("the outside folder changed:\nbefore:\n%s\nafter:\n%s", outsideBefore, after)
			}
			if after := nlink(t, filepath.Join(e.outside, "secret.txt")); tt.name == "hard link to a file outside the job directory" && after != secretLinks-1 {
				t.Errorf("outside file link count = %d, want %d (our name removed)", after, secretLinks-1)
			}
			// Nothing but regular files and folders is left.
			err = filepath.WalkDir(e.check, func(p string, d fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if !d.IsDir() && !d.Type().IsRegular() {
					t.Errorf("%s is left in the tree with type %v", p, d.Type())
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestCheckTree_HardLinksInsideTheTree(t *testing.T) {
	// docs/postproc.md "Security": every regular file with more than one
	// hard link is removed. Two names of one file: after the first is
	// removed the other has a link count of 1 and may stay, so the
	// invariant is that no file with more than one link survives.
	e := newTreeEnv(t)
	writeTestFile(t, filepath.Join(e.check, "one"), []byte("data"))
	if err := os.Link(filepath.Join(e.check, "one"), filepath.Join(e.check, "two")); err != nil {
		t.Skipf("cannot make a hard link: %v", err)
	}
	writeTestFile(t, filepath.Join(e.check, "plain"), []byte("plain"))

	removed, _, _, err := checkTree(context.Background(), e.root, checkDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) < 1 || len(removed) > 2 {
		t.Fatalf("removed = %+v, want one or two hard links", removed)
	}
	for _, r := range removed {
		if r.Why != "hard link" || (r.Path != "one" && r.Path != "two") {
			t.Errorf("removed %+v, want a hard link named one or two", r)
		}
	}
	for _, n := range []string{"one", "two"} {
		if _, err := os.Lstat(filepath.Join(e.check, n)); err == nil && nlink(t, filepath.Join(e.check, n)) > 1 {
			t.Errorf("%s survived with more than one link", n)
		}
	}
	if got := readTestFile(t, filepath.Join(e.check, "plain")); string(got) != "plain" {
		t.Errorf("plain = %q", got)
	}
}

func TestCheckTree_DeviceNode(t *testing.T) {
	e := newTreeEnv(t)
	// /dev/null is character device 1:3.
	if err := syscall.Mknod(filepath.Join(e.check, "dev"), syscall.S_IFCHR|0o644, 1<<8|3); err != nil {
		t.Skipf("cannot create a device node (needs CAP_MKNOD): %v", err)
	}
	removed, _, _, err := checkTree(context.Background(), e.root, checkDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 1 || removed[0] != (Removed{Path: "dev", Why: "device"}) {
		t.Errorf("removed = %+v, want the device node", removed)
	}
}

func TestCheckTree_NeverFollowsSymlinks(t *testing.T) {
	// A link to a folder outside the job directory must not be entered:
	// its contents are neither counted nor deleted.
	e := newTreeEnv(t)
	mustSymlink(t, filepath.Join(e.outside, "dir"), filepath.Join(e.check, "out-abs"))
	mustSymlink(t, "../../outside/dir", filepath.Join(e.check, "out-rel"))
	mustSymlink(t, filepath.Join(e.outside, "dir", "deep"), filepath.Join(e.check, "sub", "deeper"))
	writeTestFile(t, filepath.Join(e.check, "ok.txt"), []byte("ok"))
	outsideBefore := snapshot(t, e.outside)

	removed, entries, size, err := checkTree(context.Background(), e.root, checkDir)
	if err != nil {
		t.Fatal(err)
	}
	want := []Removed{
		{Path: "out-abs", Why: "symlink"},
		{Path: "out-rel", Why: "symlink"},
		{Path: "sub/deeper", Why: "symlink"},
	}
	if got := sortedRemoved(removed); !slices.Equal(got, want) {
		t.Errorf("removed = %+v, want %+v (nothing from inside the linked folders)", got, want)
	}
	if size != 2 {
		t.Errorf("bytes = %d, want 2: the linked folders must not be counted", size)
	}
	// ok.txt, sub, and at most the three removed links.
	if entries < 2 || entries > 5 {
		t.Errorf("entries = %d, want 2 to 5: the linked folders must not be walked", entries)
	}
	if after := snapshot(t, e.outside); after != outsideBefore {
		t.Errorf("the outside folder changed:\nbefore:\n%s\nafter:\n%s", outsideBefore, after)
	}
}

func TestCheckTree_CheckedFolderIsALink(t *testing.T) {
	// The folder to check is itself a link to a folder outside: its
	// contents must stay untouched, whatever the result is.
	e := newTreeEnv(t)
	if err := os.Remove(e.check); err != nil {
		t.Fatal(err)
	}
	mustSymlink(t, e.outside, e.check)
	mustSymlink(t, "/etc", filepath.Join(e.outside, "planted-link"))
	outsideBefore := snapshot(t, e.outside)

	_, _, _, _ = checkTree(context.Background(), e.root, checkDir)
	if after := snapshot(t, e.outside); after != outsideBefore {
		t.Errorf("the folder behind the link changed:\nbefore:\n%s\nafter:\n%s", outsideBefore, after)
	}
}

func TestCheckTree_RejectsAFolderOutsideTheRoot(t *testing.T) {
	// The folder is relative to the root and must stay inside it.
	e := newTreeEnv(t)
	mustSymlink(t, "/etc", filepath.Join(e.outside, "planted-link"))
	if err := syscall.Mkfifo(filepath.Join(e.outside, "planted-fifo"), 0o644); err != nil {
		t.Fatal(err)
	}
	outsideBefore := snapshot(t, e.outside)

	tests := []struct {
		name string
		dir  string
	}{
		{"parent", ".."},
		{"sibling through the parent", "../outside"},
		{"absolute path of the outside folder", e.outside},
		{"absolute path inside the job", e.check},
		{"escape after a folder", checkDir + "/../../outside"},
		{"escape with many dots", "../../../../../../../../tmp"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, _, err := checkTree(context.Background(), e.root, tt.dir)
			if err == nil {
				t.Fatalf("checkTree(%q) error = nil, want a rejection", tt.dir)
			}
			if after := snapshot(t, e.outside); after != outsideBefore {
				t.Errorf("the outside folder changed:\nbefore:\n%s\nafter:\n%s", outsideBefore, after)
			}
		})
	}
}

func TestCheckTree_ContextCancelled(t *testing.T) {
	e := newTreeEnv(t)
	for i := range 1000 {
		writeTestFile(t, filepath.Join(e.check, fmt.Sprintf("f%04d", i)), []byte("x"))
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, _, _, err := checkTree(ctx, e.root, checkDir)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v, want context.Canceled", err)
	}
}

func TestCheckTree_EntryCap(t *testing.T) {
	// docs/postproc.md "Entry cap": at most 100 000 entries per job. The
	// cap is a constant, so the test creates that many files: exactly
	// MaxEntries is fine, one more is ErrUnpackTooLarge. All files are
	// directly in the checked folder, so the count does not depend on how
	// folders are counted (the checked folder itself is not an entry).
	e := newTreeEnv(t)
	for i := range MaxEntries {
		f, err := os.Create(filepath.Join(e.check, fmt.Sprintf("%d", i)))
		if err != nil {
			t.Fatal(err)
		}
		_ = f.Close()
	}
	_, entries, _, err := checkTree(context.Background(), e.root, checkDir)
	if err != nil {
		t.Fatalf("exactly MaxEntries entries: error = %v, want nil", err)
	}
	if entries != MaxEntries {
		t.Errorf("entries = %d, want %d", entries, MaxEntries)
	}

	f, err := os.Create(filepath.Join(e.check, "one-more"))
	if err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	_, _, _, err = checkTree(context.Background(), e.root, checkDir)
	if !errors.Is(err, ErrUnpackTooLarge) {
		t.Errorf("MaxEntries+1 entries: error = %v, want ErrUnpackTooLarge", err)
	}
}

// ---- Extract, then check ----------------------------------------------

type zipEntry struct {
	Name    string
	Data    string
	Symlink bool // Data is the link target
}

func buildZip(t *testing.T, entries []zipEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		h := &zip.FileHeader{Name: e.Name, Method: zip.Store}
		if e.Symlink {
			h.SetMode(os.ModeSymlink | 0o777)
		} else {
			h.SetMode(0o644)
		}
		w, err := zw.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(e.Data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// maliciousEnv sets up outer/{job, abs, sentinel}. Entries that write to
// the "abs" folder or next to the job would show up in it.
type maliciousEnv struct {
	outer, job, dest, abs string
	root                  *os.Root
}

func newMaliciousEnv(t *testing.T) *maliciousEnv {
	t.Helper()
	outer := t.TempDir()
	m := &maliciousEnv{
		outer: outer,
		job:   filepath.Join(outer, "job"),
		abs:   filepath.Join(outer, "abs"),
	}
	m.dest = filepath.Join(m.job, UnpackDir)
	for _, d := range []string{m.dest, m.abs} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeTestFile(t, filepath.Join(outer, "sentinel"), []byte("keep"))
	root, err := os.OpenRoot(m.job)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	m.root = root
	return m
}

// assertContained checks that nothing was written outside the job
// directory and that no link is left in _unpack.
func (m *maliciousEnv) assertContained(t *testing.T, archives ...string) {
	t.Helper()
	// outer holds exactly job, abs and sentinel.
	entries, err := os.ReadDir(m.outer)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if want := []string{"abs", "job", "sentinel"}; !slices.Equal(names, want) {
		t.Errorf("outside the job directory: %q, want %q", names, want)
	}
	if abs, _ := os.ReadDir(m.abs); len(abs) != 0 {
		t.Errorf("an absolute path was written to %s: %d entries", m.abs, len(abs))
	}
	// The job directory holds only _unpack and the archives.
	entries, err = os.ReadDir(m.job)
	if err != nil {
		t.Fatal(err)
	}
	names = nil
	for _, e := range entries {
		names = append(names, e.Name())
	}
	want := append([]string{UnpackDir}, archives...)
	sort.Strings(want)
	if !slices.Equal(names, want) {
		t.Errorf("job directory: %q, want %q (\"../x\" must not land next to _unpack)", names, want)
	}
	err = filepath.WalkDir(m.dest, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&fs.ModeSymlink != 0 {
			t.Errorf("symlink left in _unpack: %s", p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestExtractThenCheckTree_MaliciousRar(t *testing.T) {
	// docs/postproc.md "Security": unrar strips "../" and "/", and skips
	// unsafe links; the check must still find the tree clean and
	// contained.
	tools, _ := realUnrar(t)
	m := newMaliciousEnv(t)
	writeRAR5(t, m.job, "bad.rar", []rarEntry{
		{Name: "../x", Data: []byte("up")},
		{Name: "../../y", Data: []byte("up2")},
		{Name: filepath.Join(m.abs, "pwn"), Data: []byte("abs")},
		{Name: "/etc/downstream-test-should-not-exist", Data: []byte("abs2")},
		{Name: "ok.txt", Data: []byte("ok")},
		{Name: "link-out", Symlink: "/etc"},
		{Name: "link-up", Symlink: "../../.."},
		{Name: "link-rel", Symlink: "ok.txt"},
		{Name: "dir", Dir: true},
		{Name: "dir/link", Symlink: m.abs},
	})
	set := ArchiveSet{Format: FormatRar, First: "bad.rar", Volumes: []string{"bad.rar"}}

	if _, err := tools.Extract(context.Background(), m.job, set, m.dest, "", bigLimit); err != nil {
		t.Fatalf("Extract error = %v", err)
	}
	removed, _, _, err := checkTree(context.Background(), m.root, UnpackDir)
	if err != nil {
		t.Fatalf("checkTree error = %v", err)
	}
	t.Logf("removed by the check: %+v", removed)

	m.assertContained(t, "bad.rar")
	if got := readTestFile(t, filepath.Join(m.dest, "ok.txt")); string(got) != "ok" {
		t.Errorf("ok.txt = %q", got)
	}
	if _, err := os.Stat("/etc/downstream-test-should-not-exist"); err == nil {
		t.Error("an absolute entry was written to /etc")
	}
}

func TestExtractThenCheckTree_MaliciousZip(t *testing.T) {
	// external-tools.md "Local checks": 7z moves "../x" and "/tmp/x"
	// below the destination but still creates symlinks. The check removes
	// them.
	tools, _ := real7z(t)
	m := newMaliciousEnv(t)
	writeTestFile(t, filepath.Join(m.job, "bad.zip"), buildZip(t, []zipEntry{
		{Name: "../x", Data: "up"},
		{Name: "../../y", Data: "up2"},
		{Name: filepath.Join(m.abs, "pwn"), Data: "abs"},
		{Name: "ok.txt", Data: "ok"},
		{Name: "link-out", Data: "/etc", Symlink: true},
		{Name: "link-file", Data: "/etc/passwd", Symlink: true},
		{Name: "link-out-dir", Data: m.abs, Symlink: true},
		{Name: "link-rel", Data: "ok.txt", Symlink: true},
	}))
	set := ArchiveSet{Format: Format7z, First: "bad.zip", Volumes: []string{"bad.zip"}}

	if _, err := tools.Extract(context.Background(), m.job, set, m.dest, "", bigLimit); err != nil {
		t.Fatalf("Extract error = %v", err)
	}
	// 7z really did create links: the check has work to do.
	removed, entries, size, err := checkTree(context.Background(), m.root, UnpackDir)
	if err != nil {
		t.Fatalf("checkTree error = %v", err)
	}
	if len(removed) == 0 {
		t.Error("the check removed nothing, but 7z creates symlinks for these entries")
	}
	for _, r := range removed {
		if r.Why != "symlink" {
			t.Errorf("removed %+v, want only symlinks", r)
		}
	}
	if entries < 1 || size < 1 {
		t.Errorf("entries = %d, bytes = %d, want the regular files that are left", entries, size)
	}

	m.assertContained(t, "bad.zip")
	if got := readTestFile(t, filepath.Join(m.dest, "ok.txt")); string(got) != "ok" {
		t.Errorf("ok.txt = %q", got)
	}
}

func TestExtractThenCheckTree_ZipWithEscapingRelativeLink(t *testing.T) {
	// external-tools.md "Local checks": a relative link that escapes is
	// replaced by an empty file with "Dangerous link path was ignored" and
	// 7z exits 2. Extract may report that as an error; whatever it does,
	// the check must find the tree clean and nothing may escape.
	tools, _ := real7z(t)
	m := newMaliciousEnv(t)
	writeTestFile(t, filepath.Join(m.job, "bad2.zip"), buildZip(t, []zipEntry{
		{Name: "link-up", Data: "../../..", Symlink: true},
		{Name: "ok.txt", Data: "ok"},
	}))
	set := ArchiveSet{Format: Format7z, First: "bad2.zip", Volumes: []string{"bad2.zip"}}

	_, extractErr := tools.Extract(context.Background(), m.job, set, m.dest, "", bigLimit)
	if errors.Is(extractErr, ErrPasswordRequired) || errors.Is(extractErr, ErrToolMissing) || errors.Is(extractErr, ErrUnpackTooLarge) {
		t.Errorf("Extract error = %v, want success or a plain failure", extractErr)
	}
	if _, _, _, err := checkTree(context.Background(), m.root, UnpackDir); err != nil {
		t.Fatalf("checkTree error = %v", err)
	}
	m.assertContained(t, "bad2.zip")
}

func TestCheckTree_ReportedPathsUseTheCheckedFolderAsBase(t *testing.T) {
	// Removed.Path is relative to the checked folder, not to the root.
	e := newTreeEnv(t)
	mustSymlink(t, "/etc", filepath.Join(e.check, "x", "y", "link"))
	removed, _, _, err := checkTree(context.Background(), e.root, checkDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 1 || removed[0].Path != "x/y/link" {
		t.Errorf("removed = %+v, want one entry with path x/y/link", removed)
	}
}

func TestCheckTree_FolderBelowTheRoot(t *testing.T) {
	// The checked folder may be deeper than the root's first level.
	e := newTreeEnv(t)
	deeper := filepath.Join(e.check, "inner")
	writeTestFile(t, filepath.Join(deeper, "f"), []byte("12345"))
	mustSymlink(t, "/etc", filepath.Join(deeper, "link"))
	writeTestFile(t, filepath.Join(e.check, "other.txt"), []byte("other"))

	removed, entries, size, err := checkTree(context.Background(), e.root, checkDir+"/inner")
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 1 || removed[0] != (Removed{Path: "link", Why: "symlink"}) {
		t.Errorf("removed = %+v, want link relative to the checked folder", removed)
	}
	if size != 5 {
		t.Errorf("bytes = %d, want 5 (only the checked folder is counted)", size)
	}
	if entries < 1 || entries > 2 {
		t.Errorf("entries = %d, want 1 or 2", entries)
	}
}
