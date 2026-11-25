//go:build unix

package postproc

import (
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
	"sync"
	"syscall"
	"testing"

	"downstream/internal/nzb"
)

func TestDestination(t *testing.T) {
	const completed = "/data/complete"
	tests := []struct {
		name    string
		folder  string
		job     string
		want    string
		wantErr bool
	}{
		// docs/postproc.md "Cleanup and move": <completed>/<category folder>/<job name>.
		{name: "folder and name", folder: "TV", job: "Show.S01E01", want: "/data/complete/TV/Show.S01E01"},
		{name: "empty folder is the completed path itself", folder: "", job: "Name", want: "/data/complete/Name"},
		{name: "nested folder", folder: "TV/Anime", job: "Name", want: "/data/complete/TV/Anime/Name"},
		{name: "folder with a trailing slash", folder: "TV/", job: "Name", want: "/data/complete/TV/Name"},
		{name: "folder with spaces", folder: "My Shows", job: "Name", want: "/data/complete/My Shows/Name"},
		{name: "dot folder is local", folder: ".", job: "Name", want: "/data/complete/Name"},

		// The folder must pass filepath.IsLocal.
		{name: "folder with ..", folder: "../x", job: "Name", wantErr: true},
		{name: "folder is ..", folder: "..", job: "Name", wantErr: true},
		{name: "folder escapes after a segment", folder: "a/../../b", job: "Name", wantErr: true},
		{name: "absolute folder", folder: "/abs", job: "Name", wantErr: true},
		{name: "absolute folder inside completed", folder: "/data/complete/TV", job: "Name", wantErr: true},

		// The job name goes through nzb.SanitizeFileName.
		{name: "name with path traversal", folder: "TV", job: "../../etc/passwd", want: "/data/complete/TV/etc_passwd"},
		{name: "name with only traversal", folder: "", job: "../../etc", want: "/data/complete/etc"},
		{name: "name with backslashes", folder: "TV", job: `..\..\x`, want: "/data/complete/TV/x"},
		{name: "name that is dots", folder: "TV", job: "..", want: "/data/complete/TV/unnamed"},
		{name: "empty name", folder: "TV", job: "", want: "/data/complete/TV/unnamed"},
		{name: "name with leading dots", folder: "", job: "...hidden", want: "/data/complete/hidden"},
		{name: "absolute name", folder: "TV", job: "/etc/passwd", want: "/data/complete/TV/etc_passwd"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := destination(completed, tt.folder, tt.job)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("destination(%q, %q) = %q, want an error", tt.folder, tt.job, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("destination error = %v", err)
			}
			if got != tt.want {
				t.Errorf("destination = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestDestination_AlwaysInsideTheCompletedPath(t *testing.T) {
	names := []string{
		"plain", "../../x", "/abs/x", `a\..\..\b`, "..", ".", "", "a/../../../b", "\x00bad", "name\nwith\nnewlines",
		strings.Repeat("long", 200), "...", " .. ", "x/..",
	}
	for _, name := range names {
		got, err := destination("/data/complete", "TV", name)
		if err != nil {
			t.Errorf("destination(%q) error = %v", name, err)
			continue
		}
		rel, err := filepath.Rel("/data/complete/TV", got)
		if err != nil || !filepath.IsLocal(rel) || strings.Contains(rel, string(filepath.Separator)) {
			t.Errorf("destination(%q) = %q, want one folder directly below /data/complete/TV", name, got)
		}
		if want := filepath.Join("/data/complete/TV", nzb.SanitizeFileName(name)); got != want {
			t.Errorf("destination(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestClaimDest(t *testing.T) {
	t.Run("creates the folder and its parents", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "completed", "TV", "Name")
		got, err := claimDest(path)
		if err != nil {
			t.Fatal(err)
		}
		if got != path {
			t.Errorf("claimDest = %q, want %q", got, path)
		}
		if st, err := os.Stat(path); err != nil || !st.IsDir() {
			t.Errorf("%s is not a folder: %v", path, err)
		}
	})

	tests := []struct {
		name string
		// setup creates what is in the way below base.
		setup func(t *testing.T, base string)
		want  string // name of the claimed folder
	}{
		{"free name", func(t *testing.T, base string) {}, "Name"},
		{"taken by a folder gets .2", func(t *testing.T, base string) {
			mustMkdir(t, filepath.Join(base, "Name"))
		}, "Name.2"},
		{"taken twice gets .3", func(t *testing.T, base string) {
			mustMkdir(t, filepath.Join(base, "Name"))
			mustMkdir(t, filepath.Join(base, "Name.2"))
		}, "Name.3"},
		{"the lowest free suffix is used", func(t *testing.T, base string) {
			mustMkdir(t, filepath.Join(base, "Name"))
			mustMkdir(t, filepath.Join(base, "Name.3"))
		}, "Name.2"},
		{"taken by a file", func(t *testing.T, base string) {
			writeTestFile(t, filepath.Join(base, "Name"), []byte("a file"))
		}, "Name.2"},
		{
			// os.Mkdir does not follow a link that is in the way: a dangling
			// or a good link is "exists", never a folder created behind it.
			name: "taken by a dangling symlink",
			setup: func(t *testing.T, base string) {
				mustSymlink(t, filepath.Join(base, "elsewhere"), filepath.Join(base, "Name"))
			},
			want: "Name.2",
		},
		{"taken by a symlink to a folder", func(t *testing.T, base string) {
			mustMkdir(t, filepath.Join(base, "real"))
			mustSymlink(t, filepath.Join(base, "real"), filepath.Join(base, "Name"))
		}, "Name.2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			base := t.TempDir()
			tt.setup(t, base)
			got, err := claimDest(filepath.Join(base, "Name"))
			if err != nil {
				t.Fatal(err)
			}
			if want := filepath.Join(base, tt.want); got != want {
				t.Errorf("claimDest = %q, want %q", got, want)
			}
			if st, err := os.Lstat(got); err != nil || !st.IsDir() {
				t.Errorf("%s is not a folder: %v", got, err)
			}
			if _, err := os.Lstat(filepath.Join(base, "elsewhere")); err == nil {
				t.Error("a folder was created through the symlink")
			}
		})
	}

	t.Run("an existing folder keeps its content", func(t *testing.T) {
		base := t.TempDir()
		writeTestFile(t, filepath.Join(base, "Name", "keep.txt"), []byte("keep"))
		if _, err := claimDest(filepath.Join(base, "Name")); err != nil {
			t.Fatal(err)
		}
		if got := readTestFile(t, filepath.Join(base, "Name", "keep.txt")); string(got) != "keep" {
			t.Errorf("keep.txt = %q", got)
		}
	})

	t.Run("parent is a file", func(t *testing.T) {
		base := t.TempDir()
		writeTestFile(t, filepath.Join(base, "file"), []byte("x"))
		if got, err := claimDest(filepath.Join(base, "file", "Name")); err == nil {
			t.Errorf("claimDest = %q, want an error: the parent is a file", got)
		}
	})
}

func mustMkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestClaimDest_Concurrent(t *testing.T) {
	// docs/postproc.md: the destination is claimed with os.Mkdir, so two
	// jobs cannot take the same name. Run with -race.
	base := t.TempDir()
	path := filepath.Join(base, "TV", "Name")
	const n = 24

	got := make([]string, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			got[i], errs[i] = claimDest(path)
		}()
	}
	close(start)
	wg.Wait()

	seen := map[string]bool{}
	for i := range n {
		if errs[i] != nil {
			t.Fatalf("claim %d: %v", i, errs[i])
		}
		if seen[got[i]] {
			t.Errorf("%s was claimed twice", got[i])
		}
		seen[got[i]] = true
		if st, err := os.Stat(got[i]); err != nil || !st.IsDir() {
			t.Errorf("%s: not a folder (%v)", got[i], err)
		}
	}
	want := []string{path}
	for i := 2; i <= n; i++ {
		want = append(want, fmt.Sprintf("%s.%d", path, i))
	}
	var gotList []string
	for p := range seen {
		gotList = append(gotList, p)
	}
	sort.Strings(gotList)
	sort.Strings(want)
	if !slices.Equal(gotList, want) {
		t.Errorf("claimed = %q, want %q", gotList, want)
	}
}

func TestClaimDest_RunsOutOfSuffixes(t *testing.T) {
	// docs/postproc.md: ".2, .3, … up to .999".
	base := t.TempDir()
	path := filepath.Join(base, "Name")
	mustMkdir(t, path)
	for i := 2; i <= maxSuffix-1; i++ {
		mustMkdir(t, fmt.Sprintf("%s.%d", path, i))
	}

	got, err := claimDest(path)
	if err != nil {
		t.Fatalf("claimDest with .2 to .%d taken: %v", maxSuffix-1, err)
	}
	if want := fmt.Sprintf("%s.%d", path, maxSuffix); got != want {
		t.Fatalf("claimDest = %q, want the last suffix %q", got, want)
	}

	got, err = claimDest(path)
	if err == nil {
		t.Fatalf("claimDest = %q with every suffix taken, want an error", got)
	}
	if _, statErr := os.Stat(fmt.Sprintf("%s.%d", path, maxSuffix+1)); statErr == nil {
		t.Errorf("a folder beyond .%d was created", maxSuffix)
	}
}

// otherFilesystem returns a folder on a different file system than base
// (/dev/shm, normally a separate tmpfs mount) or skips the test.
func otherFilesystem(t *testing.T, base string) string {
	t.Helper()
	dir, err := os.MkdirTemp("/dev/shm", "downstream-xdev-")
	if err != nil {
		t.Skipf("no second file system: %v", err)
	}
	t.Cleanup(func() {
		_ = os.RemoveAll(dir)
		_ = os.RemoveAll(partialDir(dir))
	})

	probe := filepath.Join(base, "xdev-probe")
	writeTestFile(t, probe, []byte("p"))
	err = os.Rename(probe, filepath.Join(dir, "xdev-probe"))
	if err == nil {
		t.Skipf("%s and %s are on the same file system: a rename succeeds", base, dir)
	}
	if !errors.Is(err, syscall.EXDEV) {
		t.Skipf("cannot move between %s and %s: %v", base, dir, err)
	}
	_ = os.Remove(probe)
	return dir
}

// moveEnv is a source folder and a destination folder, either on the same
// file system or on two different ones.
type moveEnv struct {
	src, dst string
}

func newMoveEnv(t *testing.T, crossDevice bool) moveEnv {
	t.Helper()
	srcBase := t.TempDir()
	dstBase := t.TempDir()
	if crossDevice {
		dstBase = otherFilesystem(t, srcBase)
	}
	return moveEnv{src: srcBase, dst: dstBase}
}

func eachFilesystem(t *testing.T, f func(t *testing.T, cross bool)) {
	t.Helper()
	t.Run("same file system", func(t *testing.T) { f(t, false) })
	t.Run("different file systems (EXDEV)", func(t *testing.T) { f(t, true) })
}

func TestMoveEntry_File(t *testing.T) {
	eachFilesystem(t, func(t *testing.T, cross bool) {
		env := newMoveEnv(t, cross)
		content := pseudoRandom(300_000, 5)
		src := filepath.Join(env.src, "movie.mkv")
		writeTestFile(t, src, content)
		dst := filepath.Join(env.dst, "movie.mkv")

		if err := moveEntry(context.Background(), src, dst); err != nil {
			t.Fatal(err)
		}
		if got := readTestFile(t, dst); !bytes.Equal(got, content) {
			t.Error("content of the moved file differs")
		}
		if _, err := os.Lstat(src); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("source still exists (err = %v)", err)
		}
	})
}

func TestMoveEntry_LargeFileAcrossFilesystems(t *testing.T) {
	// More than one copy block.
	env := newMoveEnv(t, true)
	content := pseudoRandom(24<<20, 9)
	src := filepath.Join(env.src, "big.bin")
	writeTestFile(t, src, content)
	dst := filepath.Join(env.dst, "big.bin")

	if err := moveEntry(context.Background(), src, dst); err != nil {
		t.Fatal(err)
	}
	if got := readTestFile(t, dst); !bytes.Equal(got, content) {
		t.Error("content of the copied file differs")
	}
	if _, err := os.Lstat(src); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("source still exists (err = %v)", err)
	}
}

func TestMoveEntry_Folder(t *testing.T) {
	eachFilesystem(t, func(t *testing.T, cross bool) {
		env := newMoveEnv(t, cross)
		src := filepath.Join(env.src, "Season 1")
		files := map[string][]byte{
			"e01.mkv":       pseudoRandom(50_000, 1),
			"sub/e02.mkv":   pseudoRandom(60_000, 2),
			"sub/deep/x.nf": []byte("nfo"),
			"sub/zero":      {},
		}
		for n, c := range files {
			writeTestFile(t, filepath.Join(src, filepath.FromSlash(n)), c)
		}
		mustMkdir(t, filepath.Join(src, "emptydir"))
		dst := filepath.Join(env.dst, "Season 1")

		if err := moveEntry(context.Background(), src, dst); err != nil {
			t.Fatal(err)
		}
		assertFiles(t, dst, files)
		if st, err := os.Stat(filepath.Join(dst, "emptydir")); err != nil || !st.IsDir() {
			t.Errorf("the empty folder was not moved: %v", err)
		}
		if _, err := os.Lstat(src); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("source folder still exists (err = %v)", err)
		}
	})
}

func TestMoveEntry_NameClash(t *testing.T) {
	// docs/postproc.md: "A name clash inside the destination gets the same
	// .N suffix", as engine.withCounter does: before the extension.
	tests := []struct {
		name string
		// existing are the names already in the destination.
		existing []string
		isDir    bool
		src      string
		want     string
	}{
		{"file with extension", []string{"a.mkv"}, false, "a.mkv", "a.2.mkv"},
		{"second clash", []string{"a.mkv", "a.2.mkv"}, false, "a.mkv", "a.3.mkv"},
		{"a gap is filled", []string{"a.mkv", "a.3.mkv"}, false, "a.mkv", "a.2.mkv"},
		{"file without extension", []string{"README"}, false, "README", "README.2"},
		{"several dots, the last is the extension", []string{"a.b.c.mkv"}, false, "a.b.c.mkv", "a.b.c.2.mkv"},
		{"folder", []string{"Season"}, true, "Season", "Season.2"},
		{"folder taken twice", []string{"Season", "Season.2"}, true, "Season", "Season.3"},
	}
	eachFilesystem(t, func(t *testing.T, cross bool) {
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				env := newMoveEnv(t, cross)
				src := filepath.Join(env.src, tt.src)
				if tt.isDir {
					writeTestFile(t, filepath.Join(src, "new.txt"), []byte("new"))
				} else {
					writeTestFile(t, src, []byte("new"))
				}
				for _, n := range tt.existing {
					p := filepath.Join(env.dst, n)
					if tt.isDir {
						writeTestFile(t, filepath.Join(p, "old.txt"), []byte("old "+n))
					} else {
						writeTestFile(t, p, []byte("old "+n))
					}
				}

				if err := moveEntry(context.Background(), src, filepath.Join(env.dst, tt.src)); err != nil {
					t.Fatal(err)
				}
				// The new entry is under the suffixed name.
				moved := filepath.Join(env.dst, tt.want)
				newFile := moved
				if tt.isDir {
					newFile = filepath.Join(moved, "new.txt")
				}
				if got := readTestFile(t, newFile); string(got) != "new" {
					t.Errorf("moved content = %q, want \"new\"", got)
				}
				// Nothing that was there before is changed.
				for _, n := range tt.existing {
					p := filepath.Join(env.dst, n)
					if tt.isDir {
						p = filepath.Join(p, "old.txt")
					}
					if got := readTestFile(t, p); string(got) != "old "+n {
						t.Errorf("%s was changed: %q", n, got)
					}
				}
				if _, err := os.Lstat(src); !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("source still exists (err = %v)", err)
				}
			})
		}
	})
}

func TestMoveEntry_DoesNotReplaceWhatIsThere(t *testing.T) {
	// os.Rename would replace an empty folder or a symlink at dst. The
	// move must not.
	eachFilesystem(t, func(t *testing.T, cross bool) {
		t.Run("empty folder at dst", func(t *testing.T) {
			env := newMoveEnv(t, cross)
			writeTestFile(t, filepath.Join(env.src, "Season", "new.txt"), []byte("new"))
			mustMkdir(t, filepath.Join(env.dst, "Season"))

			if err := moveEntry(context.Background(), filepath.Join(env.src, "Season"), filepath.Join(env.dst, "Season")); err != nil {
				t.Fatal(err)
			}
			if got := readTestFile(t, filepath.Join(env.dst, "Season.2", "new.txt")); string(got) != "new" {
				t.Errorf("Season.2/new.txt = %q, want \"new\"", got)
			}
			if entries, err := os.ReadDir(filepath.Join(env.dst, "Season")); err != nil || len(entries) != 0 {
				t.Errorf("the empty folder at dst was changed: %v, %v", entries, err)
			}
		})
		t.Run("dangling symlink at dst", func(t *testing.T) {
			env := newMoveEnv(t, cross)
			src := filepath.Join(env.src, "a.mkv")
			writeTestFile(t, src, []byte("new"))
			link := filepath.Join(env.dst, "a.mkv")
			mustSymlink(t, filepath.Join(env.dst, "nowhere"), link)

			if err := moveEntry(context.Background(), src, link); err != nil {
				t.Fatal(err)
			}
			if got := readTestFile(t, filepath.Join(env.dst, "a.2.mkv")); string(got) != "new" {
				t.Errorf("a.2.mkv = %q, want \"new\"", got)
			}
			if _, err := os.Lstat(filepath.Join(env.dst, "nowhere")); err == nil {
				t.Error("a file was written through the symlink")
			}
			if target, err := os.Readlink(link); err != nil || target != filepath.Join(env.dst, "nowhere") {
				t.Errorf("the symlink at dst changed: %q, %v", target, err)
			}
		})
	})
}

func TestMoveEntry_SymlinksInsideAFolderAreNotFollowed(t *testing.T) {
	eachFilesystem(t, func(t *testing.T, cross bool) {
		env := newMoveEnv(t, cross)
		outside := filepath.Join(env.src, "outside")
		writeTestFile(t, filepath.Join(outside, "file.txt"), []byte("OUTSIDE CONTENT"))
		writeTestFile(t, filepath.Join(outside, "sub", "more.txt"), []byte("OUTSIDE MORE"))
		src := filepath.Join(env.src, "job")
		writeTestFile(t, filepath.Join(src, "ok.txt"), []byte("ok"))
		mustSymlink(t, outside, filepath.Join(src, "dirlink"))
		mustSymlink(t, filepath.Join(outside, "file.txt"), filepath.Join(src, "filelink"))
		mustSymlink(t, "/etc", filepath.Join(src, "etclink"))
		mustSymlink(t, "nowhere", filepath.Join(src, "dangling"))
		dst := filepath.Join(env.dst, "job")

		if err := moveEntry(context.Background(), src, dst); err != nil {
			t.Fatal(err)
		}

		// The targets are untouched.
		if got := readTestFile(t, filepath.Join(outside, "file.txt")); string(got) != "OUTSIDE CONTENT" {
			t.Errorf("outside/file.txt = %q", got)
		}
		if got := readTestFile(t, filepath.Join(outside, "sub", "more.txt")); string(got) != "OUTSIDE MORE" {
			t.Errorf("outside/sub/more.txt = %q", got)
		}
		// Nothing was copied through a link: every entry at dst is the
		// regular file ok.txt or a link (kept as a link or dropped), never
		// the content behind a link.
		err := filepath.WalkDir(dst, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(dst, p)
			switch {
			case rel == ".", rel == "ok.txt", d.Type()&fs.ModeSymlink != 0:
			default:
				t.Errorf("unexpected entry %s (%v) at the destination", rel, d.Type())
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if got := readTestFile(t, filepath.Join(dst, "ok.txt")); string(got) != "ok" {
			t.Errorf("ok.txt = %q", got)
		}
	})
}

func TestMoveEntry_SourceMissing(t *testing.T) {
	eachFilesystem(t, func(t *testing.T, cross bool) {
		env := newMoveEnv(t, cross)
		dst := filepath.Join(env.dst, "x")
		if err := moveEntry(context.Background(), filepath.Join(env.src, "nope"), dst); err == nil {
			t.Error("moveEntry = nil, want an error")
		}
		if _, err := os.Lstat(dst); err == nil {
			t.Error("something was created at the destination")
		}
	})
}

func TestMoveEntry_CancelledContextAcrossFilesystems(t *testing.T) {
	// docs/postproc.md: the copy checks ctx between files and blocks, and
	// the source stays intact when it is stopped. A context that is
	// cancelled before the copy starts is the one case that does not
	// depend on timing.
	t.Run("file", func(t *testing.T) {
		env := newMoveEnv(t, true)
		content := pseudoRandom(5<<20, 4)
		src := filepath.Join(env.src, "big.bin")
		writeTestFile(t, src, content)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		err := moveEntry(ctx, src, filepath.Join(env.dst, "big.bin"))
		if !errors.Is(err, context.Canceled) {
			t.Errorf("error = %v, want context.Canceled", err)
		}
		if got := readTestFile(t, src); !bytes.Equal(got, content) {
			t.Error("the source file was changed or removed")
		}
	})
	t.Run("folder", func(t *testing.T) {
		env := newMoveEnv(t, true)
		src := filepath.Join(env.src, "job")
		files := map[string][]byte{}
		for i := range 20 {
			n := fmt.Sprintf("sub/f%02d.bin", i)
			files[n] = pseudoRandom(100_000, uint32(i+1))
			writeTestFile(t, filepath.Join(src, filepath.FromSlash(n)), files[n])
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		err := moveEntry(ctx, src, filepath.Join(env.dst, "job"))
		if !errors.Is(err, context.Canceled) {
			t.Errorf("error = %v, want context.Canceled", err)
		}
		assertFiles(t, src, files)
	})
}
