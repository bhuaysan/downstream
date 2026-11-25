package postproc

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// Regression tests for the hardening of the tool layer (docs/postproc.md,
// "Security"; docs/specs/external-tools.md, "Local checks"). Every tool
// here is a script that answers the version command itself, so nothing
// depends on the real unrar, 7z or par2.

// hardFormat describes how one archive tool prints its listing and how a
// fake of it is named.
type hardFormat struct {
	name   string
	format ArchiveFormat
	first  string
	// begin prints what the tool prints before the first entry.
	begin string
	// entry prints one entry with the given size (text, so tests can use
	// values that do not parse).
	entry func(size string) string
	// many prints n entries of size 0.
	many func(n int) string
}

var hardFormats = []hardFormat{
	{
		name: "unrar", format: FormatRar, first: "a.rar",
		begin: `printf 'UNRAR 7.23 freeware\nArchive: a.rar\n\n'`,
		entry: func(size string) string {
			return `printf '        Name: f\n        Type: File\n        Size: %s\n Packed size: 1\n\n' '` + size + `'`
		},
		many: func(n int) string {
			return fmt.Sprintf(`awk 'BEGIN{for(i=0;i<%d;i++) print "        Size: 0"}'`, n)
		},
	},
	{
		// "7z l -slt": the lines before the first "----------" describe the
		// archive itself, the entries follow (external-tools.md).
		name: "7z", format: Format7z, first: "a.7z",
		begin: `printf '7-Zip 26.04\nListing archive: a.7z\n--\nPath = a.7z\nType = 7z\nPhysical Size = 99999999999999\n\n----------\n'`,
		entry: func(size string) string {
			return `printf 'Path = f\nSize = %s\nPacked Size = 99999999999999\n\n' '` + size + `'`
		},
		many: func(n int) string {
			return fmt.Sprintf(`awk 'BEGIN{for(i=0;i<%d;i++) print "Size = 0"}'`, n)
		},
	},
}

// junk prints about mib MiB of lines that are no listing entries.
func junk(mib int) string {
	return fmt.Sprintf(`awk 'BEGIN{s=sprintf("%%1000s","x"); for(i=0;i<%d;i++) print "# junk " s}'`, mib*1024)
}

// script joins shell snippets, one per line.
func script(parts ...string) string { return strings.Join(parts, "\n") }

// scripted returns Tools whose unrar or 7z is a script: list runs for the
// listing command ("lt" or "l"), x for "x". The script leaves
// <rec>/extract-ran behind when "x" runs. It returns rec.
func scripted(t *testing.T, f hardFormat, list, x string) (*Tools, string) {
	t.Helper()
	emptyPath(t)
	rec := t.TempDir()
	name, field := "unrar", "Unrar"
	if f.format == Format7z {
		name, field = "7z", "SevenZip"
	}
	body := script(
		`case "$1" in`,
		`  x)`,
		`: > '`+filepath.Join(rec, "extract-ran")+`'`,
		x,
		`;;`,
		`  l|lt)`,
		list,
		`;;`,
		`esac`,
		`exit 0`,
	)
	p := versionScript(t, t.TempDir(), name, "fake "+name+" 1.0", body)
	paths := ToolPaths{}
	if field == "Unrar" {
		paths.Unrar = p
	} else {
		paths.SevenZip = p
	}
	tools := Discover(context.Background(), paths)
	if s := statusByName(t, tools, ToolName(name)); !s.Available {
		t.Fatalf("fake %s not available: %+v", name, s)
	}
	return tools, rec
}

func fileExists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// hardExtract runs Extract for the format in a fresh job directory.
func hardExtract(ctx context.Context, t *testing.T, tools *Tools, f hardFormat, limit int64) (ExtractResult, error) {
	t.Helper()
	dir, dest := jobDir(t)
	set := ArchiveSet{Format: f.format, First: f.first, Volumes: []string{f.first}}
	return tools.Extract(ctx, dir, set, dest, "", limit)
}

func okList(f hardFormat) string { return script(f.begin, f.entry("10")) }

// ---- (1) the listing is streamed ---------------------------------------

func TestHardening_ListingIsStreamed(t *testing.T) {
	tests := []struct {
		name string
		// list builds the listing from the format.
		list  func(f hardFormat) string
		limit int64
		// wantTooLarge: ErrUnpackTooLarge and the tool never ran "x".
		// Otherwise the extraction must run and succeed.
		wantTooLarge bool
	}{
		{
			// A listing longer than the 4 MiB the output buffer keeps must
			// still be summed completely: the huge entry is the last line.
			name: "huge entry at the end of a 6 MiB listing",
			list: func(f hardFormat) string {
				return script(f.begin, f.entry("1"), junk(6), f.entry("1099511627776"))
			},
			limit:        1 << 30,
			wantTooLarge: true,
		},
		{
			name: "huge entry at the start of a 6 MiB listing",
			list: func(f hardFormat) string {
				return script(f.begin, f.entry("1099511627776"), junk(6), f.entry("1"))
			},
			limit:        1 << 30,
			wantTooLarge: true,
		},
		{
			// Small entries spread over more than 4 MiB add up: only the
			// sum passes the limit.
			name: "three entries of 400 bytes between 2 MiB of other output, limit 1000",
			list: func(f hardFormat) string {
				return script(f.begin, f.entry("400"), junk(2), f.entry("400"), junk(2), f.entry("400"))
			},
			limit:        1000,
			wantTooLarge: true,
		},
		{
			name: "the same listing with limit 1200 is fine",
			list: func(f hardFormat) string {
				return script(f.begin, f.entry("400"), junk(2), f.entry("400"), junk(2), f.entry("400"))
			},
			limit: 1200,
		},
		{
			// One line of 1 MiB without anything we parse must not stop the
			// parser from seeing the entries after it.
			name: "a 1 MiB line is skipped and the next entry still counts",
			list: func(f hardFormat) string {
				return script(f.begin,
					`awk 'BEGIN{s=sprintf("%1048576s","x"); print "# " s}'`,
					f.entry("1099511627776"))
			},
			limit:        1 << 30,
			wantTooLarge: true,
		},
		{
			// Real tools print "Packed size" / "Packed Size" too: only the
			// entry's own Size counts. 7z's "Physical Size" of the archive
			// itself is in f.begin.
			name: "packed and physical sizes are not added",
			list: func(f hardFormat) string {
				return script(f.begin, f.entry("10"), f.entry("10"))
			},
			limit: 20,
		},
		{
			name: "one byte over the limit",
			list: func(f hardFormat) string {
				return script(f.begin, f.entry("10"), f.entry("10"))
			},
			limit:        19,
			wantTooLarge: true,
		},
	}
	for _, f := range hardFormats {
		for _, tt := range tests {
			t.Run(f.name+" "+tt.name, func(t *testing.T) {
				tools, rec := scripted(t, f, tt.list(f), `exit 0`)
				_, err := hardExtract(context.Background(), t, tools, f, tt.limit)
				ran := fileExists(filepath.Join(rec, "extract-ran"))
				if tt.wantTooLarge {
					if !errors.Is(err, ErrUnpackTooLarge) {
						t.Errorf("error = %v, want ErrUnpackTooLarge", err)
					}
					if ran {
						t.Error("the tool extracted although the listing is too large")
					}
					return
				}
				if err != nil {
					t.Errorf("error = %v, want nil", err)
				}
				if !ran {
					t.Error("the tool did not extract")
				}
			})
		}
	}
}

func TestHardening_ListingSizesOverflowInt64(t *testing.T) {
	const maxInt = "9223372036854775807"
	tests := []struct {
		name         string
		sizes        []string
		wantTooLarge bool
	}{
		{"max int64 alone fits a limit of max int64", []string{maxInt}, false},
		{"max int64 plus one entry of 1", []string{maxInt, "1"}, true},
		{"two entries of max int64", []string{maxInt, maxInt}, true},
		{"one entry of max int64 after another of 1", []string{"1", maxInt}, true},
	}
	for _, f := range hardFormats {
		for _, tt := range tests {
			t.Run(f.name+" "+tt.name, func(t *testing.T) {
				parts := []string{f.begin}
				for _, s := range tt.sizes {
					parts = append(parts, f.entry(s))
				}
				tools, rec := scripted(t, f, script(parts...), `exit 0`)
				_, err := hardExtract(context.Background(), t, tools, f, math.MaxInt64)
				ran := fileExists(filepath.Join(rec, "extract-ran"))
				if tt.wantTooLarge {
					if !errors.Is(err, ErrUnpackTooLarge) {
						t.Errorf("error = %v, want ErrUnpackTooLarge", err)
					}
					if ran {
						t.Error("the tool extracted although the sizes overflow")
					}
					return
				}
				if err != nil || !ran {
					t.Errorf("error = %v, ran = %v, want nil and true", err, ran)
				}
			})
		}
	}
}

func TestHardening_ListingThatIsNotUnderstoodIsAnError(t *testing.T) {
	tests := []struct {
		name string
		list func(f hardFormat) string
	}{
		{
			// An archive we cannot list is not extracted blind.
			name: "exit 0 and no entries at all",
			list: func(f hardFormat) string { return script(f.begin, `exit 0`) },
		},
		{
			name: "empty output",
			list: func(hardFormat) string { return `exit 0` },
		},
		{
			name: "listing fails after one entry (exit 3)",
			list: func(f hardFormat) string { return script(f.begin, f.entry("10"), `exit 3`) },
		},
		{
			name: "listing fails with exit 2",
			list: func(f hardFormat) string { return script(f.begin, f.entry("10"), `exit 2`) },
		},
		{
			name: "size is not a number",
			list: func(f hardFormat) string { return script(f.begin, f.entry("abc")) },
		},
		{
			name: "size is negative",
			list: func(f hardFormat) string { return script(f.begin, f.entry("-5")) },
		},
		{
			name: "size does not fit int64",
			list: func(f hardFormat) string { return script(f.begin, f.entry("9223372036854775808")) },
		},
		{
			name: "empty size",
			list: func(f hardFormat) string { return script(f.begin, f.entry("")) },
		},
	}
	for _, f := range hardFormats {
		for _, tt := range tests {
			t.Run(f.name+" "+tt.name, func(t *testing.T) {
				tools, rec := scripted(t, f, tt.list(f), `exit 0`)
				_, err := hardExtract(context.Background(), t, tools, f, bigLimit)
				if err == nil {
					t.Fatal("error = nil, want an error")
				}
				if errors.Is(err, ErrPasswordRequired) {
					t.Errorf("error = %v: a failed listing is no password failure", err)
				}
				if fileExists(filepath.Join(rec, "extract-ran")) {
					t.Error("the tool extracted although the listing failed")
				}
			})
		}
	}
}

func TestHardening_SevenZipPropertiesBeforeTheEntriesAreNotEntries(t *testing.T) {
	// 7z -slt prints archive properties before the first "----------"
	// line; a "Size = " there is not an entry.
	f := hardFormats[1]
	list := script(
		`printf '7-Zip 26.04\nListing archive: a.7z\n--\nPath = a.7z\nSize = 5\n\n'`,
	)
	tools, rec := scripted(t, f, list, `exit 0`)
	_, err := hardExtract(context.Background(), t, tools, f, bigLimit)
	if err == nil {
		t.Error("error = nil, want an error: the listing has no entries")
	}
	if fileExists(filepath.Join(rec, "extract-ran")) {
		t.Error("the tool extracted although the listing has no entries")
	}
}

func TestHardening_ListingPasswordFailure(t *testing.T) {
	tests := []struct {
		name         string
		f            hardFormat
		list         string
		wantPassword bool
	}{
		{"unrar exit 11", hardFormats[0], "echo 'The specified password is incorrect.'\nexit 11", true},
		{"unrar exit 255", hardFormats[0], "exit 255", true},
		{"7z exit 2 with Wrong password", hardFormats[1], "echo 'ERROR: Wrong password : a.txt'\nexit 2", true},
		{
			// An anchored match: a file called "Wrong password.txt" in a
			// failed listing is not a password failure.
			name: "unrar exit 3 with a file named Wrong password.txt",
			f:    hardFormats[0],
			list: "echo '        Name: Wrong password.txt'\necho 'Checksum error in Wrong password.txt'\nexit 3",
		},
		{
			name: "7z exit 2 with a file named Wrong password.txt",
			f:    hardFormats[1],
			list: "echo 'Path = Wrong password.txt'\necho 'ERROR: Cannot open the file as archive'\nexit 2",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tools, rec := scripted(t, tt.f, tt.list, `exit 0`)
			_, err := hardExtract(context.Background(), t, tools, tt.f, bigLimit)
			if err == nil {
				t.Fatal("error = nil, want an error")
			}
			if got := errors.Is(err, ErrPasswordRequired); got != tt.wantPassword {
				t.Errorf("error = %v, ErrPasswordRequired = %v, want %v", err, got, tt.wantPassword)
			}
			if fileExists(filepath.Join(rec, "extract-ran")) {
				t.Error("the tool extracted although the listing failed")
			}
		})
	}
}

// ---- (2) MaxEntries ----------------------------------------------------

func TestHardening_MaxEntriesFromTheListing(t *testing.T) {
	// docs/postproc.md "Security", entry cap: at most 100 000 entries per
	// job. The listing shows the count before anything is written.
	tests := []struct {
		name         string
		entries      int
		wantTooLarge bool
	}{
		{"exactly MaxEntries entries is fine", MaxEntries, false},
		{"MaxEntries+1 entries is too many", MaxEntries + 1, true},
	}
	for _, f := range hardFormats {
		for _, tt := range tests {
			t.Run(f.name+" "+tt.name, func(t *testing.T) {
				tools, rec := scripted(t, f, script(f.begin, f.many(tt.entries)), `exit 0`)
				_, err := hardExtract(context.Background(), t, tools, f, bigLimit)
				ran := fileExists(filepath.Join(rec, "extract-ran"))
				if tt.wantTooLarge {
					if !errors.Is(err, ErrUnpackTooLarge) {
						t.Errorf("error = %v, want ErrUnpackTooLarge", err)
					}
					if ran {
						t.Error("the extract command ran although the listing has too many entries")
					}
					return
				}
				if err != nil || !ran {
					t.Errorf("error = %v, ran = %v, want nil and true", err, ran)
				}
			})
		}
	}
}

func TestHardening_WatcherStopsAToolThatWritesTooManyEntries(t *testing.T) {
	// The listing is small and lies; the tool then creates MaxEntries+1
	// empty files. Their size is 0, so only the entry count can stop it.
	// The watcher ticks every 2 s.
	for _, f := range hardFormats {
		t.Run(f.name, func(t *testing.T) {
			dir, dest := jobDir(t)
			wrote := filepath.Join(t.TempDir(), "wrote")
			x := script(
				`cd '`+dest+`' || exit 9`,
				fmt.Sprintf(`seq 1 %d | xargs touch`, MaxEntries+1),
				`: > '`+wrote+`'`,
				`exec sleep 60`,
			)
			tools, _ := scripted(t, f, okList(f), x)
			set := ArchiveSet{Format: f.format, First: f.first, Volumes: []string{f.first}}

			done := make(chan error, 1)
			go func() {
				_, err := tools.Extract(context.Background(), dir, set, dest, "", bigLimit)
				done <- err
			}()
			select {
			case err := <-done:
				if !errors.Is(err, ErrUnpackTooLarge) {
					t.Errorf("error = %v, want ErrUnpackTooLarge", err)
				}
			case <-time.After(40 * time.Second):
				t.Fatal("the watcher did not stop a tool that writes too many entries")
			}
			if !fileExists(wrote) {
				t.Error("the fake tool never finished creating its files")
			}
		})
	}
}

// ---- (3) checkTree normalizes modes ------------------------------------

// restorePerms makes paths accessible again when the test ends, so
// t.TempDir can remove them even if an assertion failed.
func restorePerms(t *testing.T, paths ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, p := range paths {
			_ = os.Chmod(p, 0o755) //nolint:gosec // test cleanup of a temp folder
		}
	})
}

const modeBits = os.ModePerm | os.ModeSetuid | os.ModeSetgid | os.ModeSticky

func modeOf(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode() & modeBits
}

func TestHardening_CheckTreeClearsDangerousModes(t *testing.T) {
	// docs/postproc.md "Security": setuid, setgid, sticky and world write
	// are cleared on what is kept; a folder keeps owner access.
	files := []struct {
		name string
		in   os.FileMode
		want os.FileMode
	}{
		{"file setuid", 0o755 | os.ModeSetuid, 0o755},
		{"file setgid", 0o755 | os.ModeSetgid, 0o755},
		{"file sticky", 0o755 | os.ModeSticky, 0o755},
		{"file world-writable 666", 0o666, 0o664},
		{"file world-writable 757", 0o757, 0o755},
		{"file 7777", 0o777 | os.ModeSetuid | os.ModeSetgid | os.ModeSticky, 0o775},
		{"file 664 is left alone", 0o664, 0o664},
		{"file 600 is left alone", 0o600, 0o600},
		{"file 755 is left alone", 0o755, 0o755},
	}
	dirs := []struct {
		name string
		in   os.FileMode
		want os.FileMode
	}{
		{"dir sticky 1777", 0o777 | os.ModeSticky, 0o775},
		{"dir setgid 2755", 0o755 | os.ModeSetgid, 0o755},
		{"dir setuid 4755", 0o755 | os.ModeSetuid, 0o755},
		{"dir world-writable 777", 0o777, 0o775},
		{"dir 555", 0o555, 0o755},
		{"dir 500", 0o500, 0o700},
		{"dir 000", 0, 0o700},
		{"dir 755 is left alone", 0o755, 0o755},
		{"dir 750 is left alone", 0o750, 0o750},
	}
	e := newTreeEnv(t)
	type kept struct {
		path string
		want os.FileMode
		name string
	}
	var all []kept
	var restore []string
	for i, c := range files {
		p := filepath.Join(e.check, fmt.Sprintf("f%d", i))
		writeTestFile(t, p, []byte("data"))
		if err := os.Chmod(p, c.in); err != nil {
			t.Fatal(err)
		}
		all = append(all, kept{p, c.want, c.name})
	}
	for i, c := range dirs {
		d := filepath.Join(e.check, fmt.Sprintf("d%d", i))
		inner := filepath.Join(d, "inner.txt")
		writeTestFile(t, inner, []byte("inner"))
		if err := os.Chmod(d, c.in); err != nil {
			t.Fatal(err)
		}
		restore = append(restore, d)
		all = append(all, kept{d, c.want, c.name}, kept{inner, 0o644, c.name + " inner file"})
	}
	restorePerms(t, restore...)

	removed, entries, size, err := checkTree(context.Background(), e.root, checkDir)
	if err != nil {
		t.Fatalf("checkTree error = %v", err)
	}
	if len(removed) != 0 {
		t.Errorf("removed = %+v, want nothing", removed)
	}
	if wantEntries := len(files) + 2*len(dirs); entries != wantEntries {
		t.Errorf("entries = %d, want %d", entries, wantEntries)
	}
	if wantSize := int64(4*len(files) + 5*len(dirs)); size != wantSize {
		t.Errorf("bytes = %d, want %d", size, wantSize)
	}
	for _, k := range all {
		if got := modeOf(t, k.path); got != k.want {
			t.Errorf("%s: mode = %v, want %v", k.name, got, k.want)
		}
	}
}

func TestHardening_CheckTreeFixesTheCheckedFolderItself(t *testing.T) {
	e := newTreeEnv(t)
	writeTestFile(t, filepath.Join(e.check, "a.txt"), []byte("a"))
	restorePerms(t, e.check)
	if err := os.Chmod(e.check, 0o555|os.ModeSticky); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := checkTree(context.Background(), e.root, checkDir); err != nil {
		t.Fatalf("checkTree error = %v", err)
	}
	if got := modeOf(t, e.check); got != 0o755 {
		t.Errorf("mode of the checked folder = %v, want 0755", got)
	}
}

func TestHardening_CheckTreeReadOnlyFolderWithALink(t *testing.T) {
	// A folder with mode 555 holding a symlink: the folder gets owner
	// write back first, otherwise the link could not be removed.
	e := newTreeEnv(t)
	d := filepath.Join(e.check, "ro")
	writeTestFile(t, filepath.Join(d, "keep.txt"), []byte("keep"))
	mustSymlink(t, filepath.Join(e.outside, "secret.txt"), filepath.Join(d, "link"))
	mustSymlink(t, filepath.Join(e.outside, "dir"), filepath.Join(d, "dirlink"))
	restorePerms(t, d)
	if err := os.Chmod(d, 0o555); err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, e.outside)

	removed, entries, size, err := checkTree(context.Background(), e.root, checkDir)
	if err != nil {
		t.Fatalf("checkTree error = %v", err)
	}
	want := []Removed{{"ro/dirlink", "symlink"}, {"ro/link", "symlink"}}
	if got := sortedRemoved(removed); !slices.Equal(got, want) {
		t.Errorf("removed = %+v, want %+v", got, want)
	}
	if entries != 2 || size != 4 {
		t.Errorf("entries, bytes = %d, %d, want 2, 4", entries, size)
	}
	if fileExists(filepath.Join(d, "link")) || fileExists(filepath.Join(d, "dirlink")) {
		t.Error("a link is still in the folder")
	}
	if got := modeOf(t, d); got != 0o755 {
		t.Errorf("mode of the folder = %v, want 0755", got)
	}
	if after := snapshot(t, e.outside); after != before {
		t.Errorf("the outside folder changed:\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

func TestHardening_CheckTreeUnreadableFolders(t *testing.T) {
	// Mode 000, also nested in another 000 folder: the walk gets access
	// back and still checks what is inside.
	e := newTreeEnv(t)
	outer := filepath.Join(e.check, "outer")
	inner := filepath.Join(outer, "inner")
	writeTestFile(t, filepath.Join(inner, "deep.txt"), []byte("deep"))
	mustSymlink(t, filepath.Join(e.outside, "secret.txt"), filepath.Join(inner, "link"))
	writeTestFile(t, filepath.Join(outer, "top.txt"), []byte("top!"))
	restorePerms(t, outer, inner)
	// Order matters: the inner folder first, while it is reachable.
	for _, d := range []string{inner, outer} {
		if err := os.Chmod(d, 0); err != nil {
			t.Fatal(err)
		}
	}

	removed, entries, size, err := checkTree(context.Background(), e.root, checkDir)
	if err != nil {
		t.Fatalf("checkTree error = %v", err)
	}
	if want := []Removed{{"outer/inner/link", "symlink"}}; !slices.Equal(removed, want) {
		t.Errorf("removed = %+v, want %+v", removed, want)
	}
	if entries != 4 || size != 8 {
		t.Errorf("entries, bytes = %d, %d, want 4 (outer, inner, deep.txt, top.txt), 8", entries, size)
	}
	for _, d := range []string{outer, inner} {
		if got := modeOf(t, d); got != 0o700 {
			t.Errorf("mode of %s = %v, want 0700", filepath.Base(d), got)
		}
	}
}

func TestHardening_CheckTreeNeverChmodsThroughALink(t *testing.T) {
	// A link is removed, never followed: the file it points to keeps its
	// mode.
	e := newTreeEnv(t)
	target := filepath.Join(e.outside, "secret.txt")
	if err := os.Chmod(target, 0o666|os.ModeSetuid); err != nil {
		t.Fatal(err)
	}
	want := modeOf(t, target)
	mustSymlink(t, target, filepath.Join(e.check, "link"))

	removed, _, _, err := checkTree(context.Background(), e.root, checkDir)
	if err != nil {
		t.Fatalf("checkTree error = %v", err)
	}
	if len(removed) != 1 {
		t.Errorf("removed = %+v, want the link", removed)
	}
	if got := modeOf(t, target); got != want {
		t.Errorf("mode of the target = %v, want it unchanged (%v)", got, want)
	}
}

// ---- (8) checkTree and Extract reject paths that leave the job ---------

func TestHardening_CheckTreeRejectsALinkedFolder(t *testing.T) {
	e := newTreeEnv(t)
	mustSymlink(t, filepath.Join(e.outside, "dir"), filepath.Join(e.job, "linked"))
	mustSymlink(t, filepath.Join(e.outside, "dir"), filepath.Join(e.check, "sub"))
	before := snapshot(t, e.outside)

	tests := []struct {
		name string
		dir  string
	}{
		// The folder itself is a symlink to a folder outside the job.
		{"symlink to a folder outside", "linked"},
		{"symlink below the job directory", filepath.Join(checkDir, "sub")},
		{"absolute path", e.check},
		{"parent folder", ".."},
		{"dot dot inside the path", filepath.Join(checkDir, "..", "..", "outside")},
		{"missing folder", "nothing"},
		{"a file", filepath.Join(checkDir, "..", "..", "outside", "secret.txt")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, _, _, err := checkTree(context.Background(), e.root, tt.dir); err == nil {
				t.Error("error = nil, want an error")
			}
			if after := snapshot(t, e.outside); after != before {
				t.Errorf("the outside folder changed:\nbefore:\n%s\nafter:\n%s", before, after)
			}
		})
	}
}

func TestHardening_ExtractRejectsADestinationOutsideTheJob(t *testing.T) {
	// Extract takes an absolute folder inside the job directory.
	for _, f := range hardFormats {
		t.Run(f.name, func(t *testing.T) {
			tools, rec := scripted(t, f, okList(f), `exit 0`)
			dir, dest := jobDir(t)
			set := ArchiveSet{Format: f.format, First: f.first, Volumes: []string{f.first}}
			tests := []struct{ name, dest string }{
				{"empty", ""},
				{"relative", UnpackDir},
				{"relative with the job directory's name", filepath.Join(filepath.Base(dir), UnpackDir)},
				{"the job directory itself", dir},
				{"the job directory with a trailing slash", dir + "/"},
				{"the parent of the job directory", filepath.Dir(dir)},
				{"a sibling of the job directory", dir + "-other"},
				{"dot dot out of the job directory", filepath.Join(dest, "..", "..")},
				{"dot dot into a sibling", filepath.Join(dir, "..", filepath.Base(dir)+"-other")},
				{"an unrelated absolute folder", "/tmp"},
			}
			for _, tt := range tests {
				t.Run(tt.name, func(t *testing.T) {
					_, err := tools.Extract(context.Background(), dir, set, tt.dest, "", bigLimit)
					if err == nil {
						t.Fatal("error = nil, want an error")
					}
					if errors.Is(err, ErrToolMissing) {
						t.Errorf("error = %v: the tool is there", err)
					}
					if fileExists(filepath.Join(rec, "extract-ran")) {
						t.Error("the tool ran")
					}
				})
			}
		})
	}
}

func TestHardening_NilToolsAreMissingTools(t *testing.T) {
	var tools *Tools
	dir := t.TempDir()
	t.Run("Extract", func(t *testing.T) {
		for _, f := range []ArchiveFormat{FormatRar, Format7z} {
			d, dest := jobDir(t)
			_, err := tools.Extract(context.Background(), d, ArchiveSet{Format: f, First: "a"}, dest, "", bigLimit)
			if !errors.Is(err, ErrToolMissing) {
				t.Errorf("format %d: error = %v, want ErrToolMissing", f, err)
			}
		}
	})
	t.Run("Verify", func(t *testing.T) {
		if _, err := tools.Verify(context.Background(), dir, "a.par2", nil); !errors.Is(err, ErrToolMissing) {
			t.Errorf("error = %v, want ErrToolMissing", err)
		}
	})
	t.Run("Repair", func(t *testing.T) {
		_, backups, err := tools.Repair(context.Background(), dir, "a.par2", nil)
		if !errors.Is(err, ErrToolMissing) {
			t.Errorf("error = %v, want ErrToolMissing", err)
		}
		if len(backups) != 0 {
			t.Errorf("backups = %q, want none", backups)
		}
	})
	t.Run("Path and Status", func(t *testing.T) {
		if p, ok := tools.Path(ToolPar2); ok || p != "" {
			t.Errorf("Path = %q, %v, want \"\", false", p, ok)
		}
		if s := tools.Status(); len(s) != 0 {
			t.Errorf("Status = %+v, want none", s)
		}
	})
}

// ---- (4) par2 sets with hostile file names -----------------------------

func TestHardening_Par2UnsafeNamesFailTheSet(t *testing.T) {
	// external-tools.md "Local checks", par2 target names: par2cmdline
	// prints "Found attempt to write ..." when it rewrote a name.
	lines := []string{
		"Found attempt to write absolute path",
		"Found attempt to write parent directory",
	}
	for _, r := range par2Runners {
		for _, line := range lines {
			for _, code := range []int{0, 1, 2} {
				t.Run(fmt.Sprintf("%s %q exit %d", r.name, line, code), func(t *testing.T) {
					tools := fakePar2(t, fmt.Sprintf("echo 'Loading \"a.par2\".'\necho '%s: /etc/x'\necho tail\nexit %d", line, code))
					res, _, err := r.run(context.Background(), tools, t.TempDir(), "a.par2", nil)
					if !errors.Is(err, ErrUnsafePar2) {
						t.Fatalf("error = %v, want ErrUnsafePar2", err)
					}
					if !strings.Contains(string(res.Output), "Found attempt to write") {
						t.Errorf("Output = %q, want the tool output with the result", res.Output)
					}
					if int(res.Code) != code {
						t.Errorf("Code = %d, want %d", res.Code, code)
					}
				})
			}
		}
	}
}

func TestHardening_Par2OrdinaryOutputIsNotUnsafe(t *testing.T) {
	for _, r := range par2Runners {
		t.Run(r.name, func(t *testing.T) {
			tools := fakePar2(t, "echo 'Target: \"a.bin\" - found.'\necho 'All files are correct, repair is not required.'\nexit 0")
			_, _, err := r.run(context.Background(), tools, t.TempDir(), "a.par2", nil)
			if err != nil {
				t.Errorf("error = %v, want nil", err)
			}
		})
	}
}

func TestHardening_RepairReportsBackupsWithTheUnsafeError(t *testing.T) {
	// The backups par2 moved aside before it was judged hostile are
	// still reported, so cleanup can delete them.
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "a.bin"), []byte("damaged"))
	tools := fakePar2(t, "cp a.bin a.bin.1\necho 'Found attempt to write absolute path: /x'\nexit 0")

	_, backups, err := tools.Repair(context.Background(), dir, "a.par2", nil)
	if !errors.Is(err, ErrUnsafePar2) {
		t.Fatalf("error = %v, want ErrUnsafePar2", err)
	}
	if !slices.Equal(backups, []string{"a.bin.1"}) {
		t.Errorf("backups = %q, want [a.bin.1]", backups)
	}
}

func TestHardening_RepairReportsBackupsWhenCancelled(t *testing.T) {
	// A cancelled run may have moved a file aside already.
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "a.bin"), []byte("damaged"))
	started := filepath.Join(t.TempDir(), "started")
	tools := fakePar2(t, "cp a.bin a.bin.1\n: > '"+started+"'\nexec sleep 60")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	type result struct {
		backups []string
		err     error
	}
	done := make(chan result, 1)
	go func() {
		_, backups, err := tools.Repair(ctx, dir, "a.par2", nil)
		done <- result{backups, err}
	}()
	waitForFile(t, started)
	cancel()
	select {
	case got := <-done:
		if !errors.Is(got.err, context.Canceled) {
			t.Errorf("error = %v, want context.Canceled", got.err)
		}
		if !slices.Equal(got.backups, []string{"a.bin.1"}) {
			t.Errorf("backups = %q, want [a.bin.1]", got.backups)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Repair was not stopped by the context")
	}
}

// ---- (5) the whole process group is killed -----------------------------

func TestHardening_NothingKeepsWritingAfterCancel(t *testing.T) {
	// docs/postproc.md "Running the tools": a tool that started a helper
	// in the background must not leave it running after the context
	// ended. The helper appends to a file every 50 ms; after the call
	// returned the file must stop growing. WaitDelay is 2 s, so a helper
	// that still held the output pipe would also make the call last that
	// long.
	for _, f := range hardFormats {
		t.Run(f.name+" extract", func(t *testing.T) {
			dir, dest := jobDir(t)
			tick := filepath.Join(dest, "tick")
			started := filepath.Join(t.TempDir(), "started")
			x := script(
				`( while :; do echo tick >> '`+tick+`'; sleep 0.05; done ) &`,
				`: > '`+started+`'`,
				`wait`,
			)
			tools, _ := scripted(t, f, okList(f), x)
			set := ArchiveSet{Format: f.format, First: f.first, Volumes: []string{f.first}}

			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan error, 1)
			go func() {
				_, err := tools.Extract(ctx, dir, set, dest, "", bigLimit)
				done <- err
			}()
			waitForFile(t, started)
			waitForFile(t, tick)
			cancelledAt := time.Now()
			cancel()
			select {
			case err := <-done:
				if !errors.Is(err, context.Canceled) {
					t.Errorf("error = %v, want context.Canceled", err)
				}
			case <-time.After(15 * time.Second):
				t.Fatal("Extract was not stopped by the context")
			}
			if d := time.Since(cancelledAt); d > 1900*time.Millisecond {
				t.Errorf("Extract returned %v after the cancel: a helper kept the output pipe open", d)
			}
			assertStopsGrowing(t, tick)
		})
	}
	t.Run("par2 verify", func(t *testing.T) {
		rec := t.TempDir()
		tick, started := filepath.Join(rec, "tick"), filepath.Join(rec, "started")
		tools := fakePar2(t, script(
			`( while :; do echo tick >> '`+tick+`'; sleep 0.05; done ) &`,
			`: > '`+started+`'`,
			`wait`,
		))
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		done := make(chan error, 1)
		go func() {
			_, err := tools.Verify(ctx, t.TempDir(), "a.par2", nil)
			done <- err
		}()
		waitForFile(t, started)
		waitForFile(t, tick)
		cancelledAt := time.Now()
		cancel()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Errorf("error = %v, want context.Canceled", err)
			}
		case <-time.After(15 * time.Second):
			t.Fatal("Verify was not stopped by the context")
		}
		if d := time.Since(cancelledAt); d > 1900*time.Millisecond {
			t.Errorf("Verify returned %v after the cancel: a helper kept the output pipe open", d)
		}
		assertStopsGrowing(t, tick)
	})
}

// assertStopsGrowing fails when the file still grows 200 ms after the
// call.
func assertStopsGrowing(t *testing.T, path string) {
	t.Helper()
	time.Sleep(200 * time.Millisecond)
	first, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond)
	second, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if first.Size() != second.Size() {
		t.Errorf("%s grew from %d to %d bytes after the call returned: a helper survived", filepath.Base(path), first.Size(), second.Size())
	}
}

// ---- (6) password detection is anchored --------------------------------

func TestHardening_PasswordFailureIsAnchored(t *testing.T) {
	// docs/postproc.md "Results": a password failure is unrar 11, exit
	// 255, or "Wrong password" in the output. A file called "Wrong
	// password.txt" in the output of a damaged archive is not that.
	tests := []struct {
		name         string
		f            hardFormat
		code         int
		out          string
		wantPassword bool
	}{
		{
			name: "unrar exit 3 with a file named Wrong password.txt",
			f:    hardFormats[0], code: 3,
			out: "Extracting  Wrong password.txt   OK\nCRC failed in Wrong password.txt. The file is corrupt\nTotal errors: 1",
		},
		{
			name: "unrar exit 3, the name is indented in a listing line",
			f:    hardFormats[0], code: 3,
			out: "        Name: Wrong password.txt\nChecksum error",
		},
		{
			name: "unrar exit 3, Wrong password in the middle of a line",
			f:    hardFormats[0], code: 3,
			out: "Cannot open Wrong password.rar",
		},
		{
			name: "unrar exit 3 and the real message at the start of a line",
			f:    hardFormats[0], code: 3,
			out:          "Extracting a.txt\nWrong password for a.txt\n",
			wantPassword: true,
		},
		{
			name: "7z exit 2 with a file named Wrong password.txt",
			f:    hardFormats[1], code: 2,
			out: "Extracting archive: a.7z\nERROR: CRC Failed : Wrong password.txt\n",
		},
		{
			name: "7z exit 2 with the name only",
			f:    hardFormats[1], code: 2,
			out: "Wrong password.txt\n",
		},
		{
			name: "7z exit 2 and ERROR: Wrong password",
			f:    hardFormats[1], code: 2,
			out:          "ERROR: Wrong password",
			wantPassword: true,
		},
		{
			name: "7z exit 2 and ERROR: Wrong password? : name",
			f:    hardFormats[1], code: 2,
			out:          "Extracting archive: a.7z\nERROR: Wrong password? : a.txt\n",
			wantPassword: true,
		},
		{
			name: "7z exit 2 with CRLF line ends",
			f:    hardFormats[1], code: 2,
			out:          "Extracting archive: a.7z\r\nERROR: Wrong password : a.txt\r\n",
			wantPassword: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			x := script("cat <<'EOF'", strings.TrimRight(tt.out, "\n"), "EOF", fmt.Sprintf("exit %d", tt.code))
			tools, _ := scripted(t, tt.f, okList(tt.f), x)
			res, err := hardExtract(context.Background(), t, tools, tt.f, bigLimit)
			if err == nil {
				t.Fatal("error = nil, want an error")
			}
			if got := errors.Is(err, ErrPasswordRequired); got != tt.wantPassword {
				t.Errorf("error = %v, ErrPasswordRequired = %v, want %v", err, got, tt.wantPassword)
			}
			if res.Code != tt.code {
				t.Errorf("Code = %d, want %d", res.Code, tt.code)
			}
		})
	}
}

// ---- (7) tools get a minimal environment -------------------------------

func TestHardening_ToolsGetAMinimalEnvironment(t *testing.T) {
	// The daemon's environment (the API key, cloud credentials, the user's
	// locale) must not reach the tools; the locale is fixed so the output
	// is English and names stay UTF-8.
	t.Setenv("DOWNSTREAM_API_KEY", "sekrit-api-key")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "sekrit-aws")
	t.Setenv("LC_ALL", "de_DE.UTF-8")
	t.Setenv("LANG", "de_DE.UTF-8")
	t.Setenv("LANGUAGE", "de")

	emptyPath(t)
	scriptDir := t.TempDir()
	dump := filepath.Join(t.TempDir(), "env")
	// Every call dumps its environment first, the version command too.
	mk := func(name, body string) string {
		return writeScript(t, scriptDir, name, `env >> '`+dump+`'
case "$1" in
  ""|-V) echo 'fake 1.0'; exit 0 ;;
esac
`+body)
	}
	paths := ToolPaths{
		Par2:     mk("par2", "exit 0"),
		Unrar:    mk("unrar", script(`case "$1" in lt) `+hardFormats[0].entry("10")+`;; esac`, "exit 0")),
		SevenZip: mk("7z", script(`case "$1" in l) `+hardFormats[1].begin+"\n"+hardFormats[1].entry("10")+`;; esac`, "exit 0")),
	}
	tools := Discover(context.Background(), paths)
	for _, n := range []ToolName{ToolPar2, ToolUnrar, ToolSevenZip} {
		if s := statusByName(t, tools, n); !s.Available {
			t.Fatalf("fake %s not available: %+v", n, s)
		}
	}
	calls := 3 // the three version commands
	if _, err := tools.Verify(context.Background(), t.TempDir(), "a.par2", nil); err != nil {
		t.Fatal(err)
	}
	calls++
	if _, _, err := tools.Repair(context.Background(), t.TempDir(), "a.par2", nil); err != nil {
		t.Fatal(err)
	}
	calls++
	for _, f := range hardFormats {
		dir, dest := jobDir(t)
		set := ArchiveSet{Format: f.format, First: f.first, Volumes: []string{f.first}}
		if _, err := tools.Extract(context.Background(), dir, set, dest, "", bigLimit); err != nil {
			t.Fatalf("%s: %v", f.name, err)
		}
		calls += 2 // listing and extraction
	}

	data, err := os.ReadFile(dump)
	if err != nil {
		t.Fatal(err)
	}
	// The shell adds a few variables of its own.
	allowed := map[string]bool{
		"LC_ALL": true, "PATH": true, "HOME": true, "TMPDIR": true,
		"PWD": true, "OLDPWD": true, "SHLVL": true, "_": true,
	}
	var lc, pathLines int
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch {
		case k == "LC_ALL":
			lc++
			if v != "C.UTF-8" {
				t.Errorf("LC_ALL = %q, want C.UTF-8", v)
			}
		case k == "PATH":
			pathLines++
		case !allowed[k]:
			t.Errorf("the tool got the variable %s", k)
		}
		if strings.Contains(line, "sekrit") {
			t.Errorf("a secret reached the tool: %s", k)
		}
	}
	if lc != calls {
		t.Errorf("LC_ALL=C.UTF-8 seen %d times, want once per call (%d)", lc, calls)
	}
	if pathLines != calls {
		t.Errorf("PATH seen %d times, want once per call (%d)", pathLines, calls)
	}
}
