package postproc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// Second round of regression tests for the tool layer: real 7-Zip
// password errors, listing exit codes, the unrar comment, the size
// recheck after the tool exits, file modes, archive names that a tool
// would read as more than a name, par2 "INFO: " lines and the early stop
// of an endless listing (docs/postproc.md, "Results" and "Security";
// docs/specs/external-tools.md, "Local checks").

// scriptedWith is scripted with a recording folder the caller made, so the
// list and x snippets can write to it. The tool runs in the job directory,
// so a snippet can also use "_unpack" as a relative path.
func scriptedWith(t *testing.T, f hardFormat, rec, list, x string) *Tools {
	t.Helper()
	emptyPath(t)
	name := "unrar"
	if f.format == Format7z {
		name = "7z"
	}
	body := script(
		`case "$1" in`,
		`  x)`,
		`: > '`+filepath.Join(rec, "extract-ran")+`'`,
		x,
		`;;`,
		`  l|lt)`,
		`: > '`+filepath.Join(rec, "list-ran")+`'`,
		list,
		`;;`,
		`esac`,
		`exit 0`,
	)
	p := versionScript(t, t.TempDir(), name, "fake "+name+" 1.0", body)
	paths := ToolPaths{Unrar: p}
	if f.format == Format7z {
		paths = ToolPaths{SevenZip: p}
	}
	tools := Discover(context.Background(), paths)
	if s := statusByName(t, tools, ToolName(name)); !s.Available {
		t.Fatalf("fake %s not available: %+v", name, s)
	}
	return tools
}

// sayAndExit prints text to stdout and exits with code.
func sayAndExit(text string, code int) string {
	return fmt.Sprintf("cat <<'EOT'\n%s\nEOT\nexit %d", text, code)
}

func formatByName(name string) hardFormat {
	for _, f := range hardFormats {
		if f.name == name {
			return f
		}
	}
	panic("unknown format " + name)
}

// ---- (a) password errors of the real 7-Zip -----------------------------

func TestHardening2_Real7zPasswordErrors(t *testing.T) {
	// docs/postproc.md "Results": a password failure of 7z is exit 2 with
	// an "ERROR: ... Wrong password?" line, or "Can not open encrypted
	// archive. Wrong password?" when the headers are encrypted too.
	bin := requireBinary(t, "7z", "7zz")
	files := map[string][]byte{
		"a.txt": pseudoRandom(3000, 11),
		"b.txt": []byte("bravo bravo bravo\n"),
	}
	const secret = "SECRET"

	tests := []struct {
		name  string
		first string
		opts  []string
		// failsAtListing: the names are encrypted, so even the listing
		// needs the password and Extract fails with a "list" error.
		failsAtListing bool
	}{
		{name: "7z with encrypted content", first: "a.7z", opts: []string{"-p" + secret}},
		// external-tools.md: -mhe=on encrypts the headers, so "7z l" fails.
		{name: "7z with encrypted headers", first: "a.7z", opts: []string{"-p" + secret, "-mhe=on"}, failsAtListing: true},
		{name: "zip with encrypted content", first: "a.zip", opts: []string{"-tzip", "-p" + secret}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir, dest := jobDir(t)
			names := make7z(t, bin, dir, tt.first, files, tt.opts...)
			if !slices.Equal(names, []string{tt.first}) {
				t.Fatalf("7z made %q, want [%s]", names, tt.first)
			}
			set := ArchiveSet{Format: Format7z, First: tt.first, Volumes: names}
			tools := Discover(context.Background(), ToolPaths{SevenZip: bin})

			for _, pw := range []string{"", "WRONG"} {
				t.Run(fmt.Sprintf("password %q", pw), func(t *testing.T) {
					_, err := tools.Extract(context.Background(), dir, set, dest, pw, bigLimit)
					if !errors.Is(err, ErrPasswordRequired) {
						t.Fatalf("error = %v, want ErrPasswordRequired", err)
					}
					fromListing := strings.HasPrefix(err.Error(), "list ")
					if fromListing != tt.failsAtListing {
						t.Errorf("error = %q: failure at the listing = %v, want %v", err, fromListing, tt.failsAtListing)
					}
				})
			}

			t.Run("correct password", func(t *testing.T) {
				if _, err := tools.Extract(context.Background(), dir, set, dest, secret, bigLimit); err != nil {
					t.Fatalf("error = %v, want nil", err)
				}
				assertFiles(t, dest, files)
			})
		})
	}
}

func TestHardening2_FakePassword7zText(t *testing.T) {
	// Exit 2 plus a line from the tool. "where" is the command that
	// prints it: the listing or the extraction.
	tests := []struct {
		name string
		text string
		code int
		want bool // ErrPasswordRequired
	}{
		// docs/postproc.md "Results": the three texts the real 7z prints.
		{"data error in encrypted file", "ERROR: Data Error in encrypted file. Wrong password? : a.txt", 2, true},
		{"crc failed in encrypted file", "ERROR: CRC Failed in encrypted file. Wrong password? : a.txt", 2, true},
		{"cannot open encrypted archive", "Can not open encrypted archive. Wrong password?", 2, true},
		{"older text", "ERROR: Wrong password? : a.txt", 2, true},
		{"line after other output", "Extracting archive: a.7z\n\nERROR: Data Error in encrypted file. Wrong password? : a.txt\n\nSub items Errors: 1", 2, true},
		{"indented line", "  Can not open encrypted archive. Wrong password?", 2, true},
		// "the text must start a line ... so a file called Wrong password.txt does not count"
		{"file named Wrong password.txt", "Extracting  Wrong password.txt", 2, false},
		{"file named Wrong password.txt alone on the line", "Wrong password.txt", 2, false},
		{"error about a file named Wrong password.txt", "ERROR: Cannot open Wrong password.txt", 2, false},
		{"text in the middle of a line", "Extracting  x Wrong password? y", 2, false},
		{"warning is not an ERROR line", "WARNING: Wrong password? : a.txt", 2, false},
		{"another fatal error", "ERROR: Cannot open the file as archive", 2, false},
		// 7z: "exit 2 with ..."; other codes are not a password failure.
		{"same text with exit 7", "ERROR: Data Error in encrypted file. Wrong password? : a.txt", 7, false},
		{"same text with exit 8", "Can not open encrypted archive. Wrong password?", 8, false},
	}
	f := formatByName("7z")
	for _, tt := range tests {
		for _, where := range []string{"listing", "extraction"} {
			t.Run(tt.name+" in the "+where, func(t *testing.T) {
				list, x := okList(f), `exit 0`
				if where == "listing" {
					list = sayAndExit(tt.text, tt.code)
				} else {
					x = sayAndExit(tt.text, tt.code)
				}
				rec := t.TempDir()
				tools := scriptedWith(t, f, rec, list, x)
				_, err := hardExtract(context.Background(), t, tools, f, bigLimit)
				if err == nil {
					t.Fatal("error = nil, want a failure")
				}
				if got := errors.Is(err, ErrPasswordRequired); got != tt.want {
					t.Errorf("error = %v: ErrPasswordRequired = %v, want %v", err, got, tt.want)
				}
			})
		}
	}
}

// ---- (b) listing exit code 1 ------------------------------------------

func TestHardening2_ListingExitCodes(t *testing.T) {
	// docs/postproc.md "Results": exit 1 is a warning for both tools, so a
	// listing that exits 1 is used. Anything above 1 is a failure.
	tests := []struct {
		name     string
		code     int
		wantOK   bool
		wantPass bool
	}{
		{"exit 0", 0, true, false},
		{"exit 1 is a warning", 1, true, false},
		{"exit 2 is a failure", 2, false, false},
		{"exit 3 is a failure", 3, false, false},
		{"exit 7 is a failure", 7, false, false},
	}
	for _, f := range hardFormats {
		for _, tt := range tests {
			t.Run(fmt.Sprintf("%s %s", f.name, tt.name), func(t *testing.T) {
				rec := t.TempDir()
				tools := scriptedWith(t, f, rec, script(okList(f), fmt.Sprintf("exit %d", tt.code)), `exit 0`)
				_, err := hardExtract(context.Background(), t, tools, f, bigLimit)
				ran := fileExists(filepath.Join(rec, "extract-ran"))
				if tt.wantOK {
					if err != nil {
						t.Errorf("error = %v, want nil", err)
					}
					if !ran {
						t.Error("the tool did not extract")
					}
					return
				}
				if err == nil {
					t.Error("error = nil, want a failure")
				}
				if errors.Is(err, ErrPasswordRequired) {
					t.Errorf("error = %v, must not be ErrPasswordRequired", err)
				}
				if ran {
					t.Error("the tool extracted after a failed listing")
				}
			})
		}
	}
}

// ---- (c) unrar lt -c- --------------------------------------------------

func TestHardening2_UnrarListingSkipsTheComment(t *testing.T) {
	// docs/postproc.md "Security": the archive comment can be large and
	// can look like a listing line, so the listing runs with -c-. The fake
	// prints a comment line "Size: 4.37 GB" before the entries unless it
	// gets -c-, like the real unrar.
	f := formatByName("unrar")
	rec := t.TempDir()
	list := script(
		`printf '%s\n' "$@" > '`+filepath.Join(rec, "list-args")+`'`,
		`printf 'UNRAR 7.23 freeware\nArchive: a.rar\n\n'`,
		`skip=`,
		`for a in "$@"; do [ "$a" = "-c-" ] && skip=1; done`,
		`if [ -z "$skip" ]; then printf 'Comment: backup\nSize: 4.37 GB\n\n'; fi`,
		f.entry("10"),
		f.entry("20"),
	)
	tools := scriptedWith(t, f, rec, list, `exit 0`)

	_, err := hardExtract(context.Background(), t, tools, f, 100)
	if err != nil {
		t.Fatalf("error = %v, want nil", err)
	}
	args := strings.Split(strings.TrimSuffix(string(readTestFile(t, filepath.Join(rec, "list-args"))), "\n"), "\n")
	if len(args) < 3 || args[0] != "lt" || args[len(args)-1] != "a.rar" {
		t.Fatalf("listing args = %q, want lt ... a.rar", args)
	}
	if !slices.Contains(args, "-c-") {
		t.Errorf("listing args = %q, want -c-", args)
	}
	if !slices.Contains(args, "-p-") {
		t.Errorf("listing args = %q, want -p- (never prompt)", args)
	}
	if !fileExists(filepath.Join(rec, "extract-ran")) {
		t.Error("the tool did not extract")
	}
}

// ---- (d) size recheck after the tool exits -------------------------------

func TestHardening2_SizeRecheckAfterExit(t *testing.T) {
	// docs/postproc.md "Size cap": the watcher samples every 2 s, so a
	// tool that writes a lot and exits 0 in between is caught by a last
	// look at the folder. The listing claims 10 bytes.
	const limit = 1 << 20
	tests := []struct {
		name string
		x    string
		code int
	}{
		{"4 MiB written, exit 0", `dd if=/dev/zero of=_unpack/big bs=1024 count=4096 2>/dev/null`, 0},
		{"4 MiB written, exit 1 (a warning)", `dd if=/dev/zero of=_unpack/big bs=1024 count=4096 2>/dev/null; exit 1`, 1},
		{"one byte over the limit", `dd if=/dev/zero of=_unpack/big bs=1048577 count=1 2>/dev/null`, 0},
		{"many small files below a folder", `mkdir _unpack/d; i=0; while [ $i -lt 40 ]; do dd if=/dev/zero of=_unpack/d/f$i bs=1024 count=100 2>/dev/null; i=$((i+1)); done`, 0},
	}
	for _, f := range hardFormats {
		for _, tt := range tests {
			t.Run(f.name+" "+tt.name, func(t *testing.T) {
				rec := t.TempDir()
				tools := scriptedWith(t, f, rec, okList(f), tt.x)
				start := time.Now()
				_, err := hardExtract(context.Background(), t, tools, f, limit)
				if !errors.Is(err, ErrUnpackTooLarge) {
					t.Errorf("error = %v, want ErrUnpackTooLarge", err)
				}
				if d := time.Since(start); d >= watchInterval {
					t.Logf("took %v: the watcher may have fired, not only the recheck", d)
				}
			})
		}
	}

	t.Run("exactly the limit is fine", func(t *testing.T) {
		for _, f := range hardFormats {
			rec := t.TempDir()
			tools := scriptedWith(t, f, rec, okList(f), `dd if=/dev/zero of=_unpack/big bs=1048576 count=1 2>/dev/null`)
			if _, err := hardExtract(context.Background(), t, tools, f, limit); err != nil {
				t.Errorf("%s: error = %v, want nil", f.name, err)
			}
		}
	})
}

func TestHardening2_EntryCountRecheckAfterExit(t *testing.T) {
	// The same last look for the entry count: the listing claims one
	// entry, the tool creates MaxEntries+1 empty files and exits 0.
	if testing.Short() {
		t.Skip("creates 100001 files")
	}
	for _, f := range hardFormats {
		t.Run(f.name, func(t *testing.T) {
			rec := t.TempDir()
			x := fmt.Sprintf(`cd _unpack && seq 1 %d | xargs -n 5000 touch`, MaxEntries+1)
			tools := scriptedWith(t, f, rec, okList(f), x)
			_, err := hardExtract(context.Background(), t, tools, f, bigLimit)
			if !errors.Is(err, ErrUnpackTooLarge) {
				t.Errorf("error = %v, want ErrUnpackTooLarge", err)
			}
		})
	}
}

// ---- (e) file modes ------------------------------------------------------

func TestHardening2_CheckTreeGivesFilesOwnerReadWrite(t *testing.T) {
	// docs/postproc.md "Security": a kept file gets owner read and write
	// access (a file from an archive with mode 000 must still be moved,
	// read and cleaned up); world write is still cleared.
	files := []struct {
		name string
		in   os.FileMode
		want os.FileMode
	}{
		{"mode 000", 0, 0o600},
		{"mode 400", 0o400, 0o600},
		{"mode 200", 0o200, 0o600},
		{"mode 444", 0o444, 0o644},
		{"mode 040", 0o040, 0o640},
		{"mode 004 (world read only)", 0o004, 0o604},
		{"mode 002 (world write only)", 0o002, 0o600},
		{"mode 111", 0o111, 0o711},
		{"mode 000 with setuid", os.ModeSetuid, 0o600},
		{"mode 600 is left alone", 0o600, 0o600},
		{"mode 644 is left alone", 0o644, 0o644},
	}
	e := newTreeEnv(t)
	for i, c := range files {
		p := filepath.Join(e.check, fmt.Sprintf("f%d", i))
		writeTestFile(t, p, []byte("data"))
		if err := os.Chmod(p, c.in); err != nil {
			t.Fatal(err)
		}
	}
	// A file in a folder with mode 000 as well.
	nested := filepath.Join(e.check, "d", "inner.txt")
	writeTestFile(t, nested, []byte("inner"))
	if err := os.Chmod(nested, 0); err != nil {
		t.Fatal(err)
	}
	restorePerms(t, filepath.Join(e.check, "d"))

	removed, _, _, err := checkTree(context.Background(), e.root, checkDir)
	if err != nil {
		t.Fatalf("checkTree error = %v", err)
	}
	if len(removed) != 0 {
		t.Errorf("removed = %+v, want nothing", removed)
	}
	for i, c := range files {
		p := filepath.Join(e.check, fmt.Sprintf("f%d", i))
		if got := modeOf(t, p); got != c.want {
			t.Errorf("%s: mode = %v, want %v", c.name, got, c.want)
		}
	}
	if got := modeOf(t, nested); got != 0o600 {
		t.Errorf("file in a folder: mode = %v, want 0600", got)
	}
	// The result must be readable and writable by the owner.
	b, err := os.ReadFile(filepath.Join(e.check, "f0"))
	if err != nil || !bytes.Equal(b, []byte("data")) {
		t.Errorf("read of the mode 000 file = %q, %v, want data", b, err)
	}
}

// ---- (f) archive names a tool would read as more than a name --------------

func TestHardening2_ArchiveNamesAreRejectedBeforeAnyToolRuns(t *testing.T) {
	// docs/postproc.md "Security": 7z and unrar expand wildcards and read
	// "@name" as a list file, and a leading "-" is an option. The name
	// comes from the NZB, so Extract rejects it without running anything.
	names := []string{
		"a*.rar", "*", "*.rar", "a?.rar", "?",
		"-a.rar", "--", "-p", "-o/tmp/x",
		"@list.rar", "@", "@/etc/passwd",
	}
	for _, f := range hardFormats {
		for _, name := range names {
			t.Run(fmt.Sprintf("%s %q", f.name, name), func(t *testing.T) {
				rec := t.TempDir()
				tools := scriptedWith(t, f, rec, okList(f), `exit 0`)
				dir, dest := jobDir(t)
				set := ArchiveSet{Format: f.format, First: name, Volumes: []string{name}}
				_, err := tools.Extract(context.Background(), dir, set, dest, "", bigLimit)
				if err == nil {
					t.Fatal("error = nil, want the name to be rejected")
				}
				if errors.Is(err, ErrToolMissing) {
					t.Errorf("error = %v, want a name error", err)
				}
				for _, ran := range []string{"list-ran", "extract-ran"} {
					if fileExists(filepath.Join(rec, ran)) {
						t.Errorf("the tool ran (%s) for the name %q", ran, name)
					}
				}
			})
		}
	}

	// Names that merely look similar are fine.
	for _, f := range hardFormats {
		for _, name := range []string{"a-b.rar", "a@b.rar", "a.part01.rar", "My Release (2024).7z", "a}.rar", "a.b-c", "a[1].rar", "a[.rar", "a].rar[", "Movie [x265].part01.rar", "Show [1080p].7z"} {
			t.Run(fmt.Sprintf("%s ok %q", f.name, name), func(t *testing.T) {
				rec := t.TempDir()
				tools := scriptedWith(t, f, rec, okList(f), `exit 0`)
				dir, dest := jobDir(t)
				set := ArchiveSet{Format: f.format, First: name, Volumes: []string{name}}
				if _, err := tools.Extract(context.Background(), dir, set, dest, "", bigLimit); err != nil {
					t.Errorf("error = %v, want nil", err)
				}
			})
		}
	}
}

// ---- (g) par2 rewrites a hostile target name -----------------------------

func TestHardening2_Par2RewriteLines(t *testing.T) {
	// external-tools.md "Local checks", par2 target names: the notice is
	// "INFO: Found attempt to write ..." at -q in newer builds and the same
	// text without "INFO: " in older ones. It counts only at the start of
	// a line, so a file name cannot trigger it.
	tests := []struct {
		name string
		out  string
		want bool
	}{
		{"INFO absolute path", "INFO: Found attempt to write absolute path: /etc/x", true},
		{"INFO parent directory", "INFO: Found attempt to write parent directory: ../x", true},
		{"unprefixed absolute path", "Found attempt to write absolute path: /etc/x", true},
		{"unprefixed parent directory", "Found attempt to write parent directory: ../x", true},
		{"after other lines", "Loading \"a.par2\".\nLoaded 4 new packets\nINFO: Found attempt to write absolute path: /x\nRepair is not required.", true},
		{"indented", "   INFO: Found attempt to write absolute path: /x", true},
		{"windows line ending", "INFO: Found attempt to write absolute path: /x\r\nRepair is not required.\r\n", true},
		{"last line without newline", "Loading \"a.par2\".\nFound attempt to write parent directory: ../x", true},

		// "the match is anchored to the line start so a file name cannot trigger it"
		{"in a Target line", "Target: \"Found attempt to write x\" - found.", false},
		{"after text in a Target line", "Target: \"a Found attempt to write b\" - missing.", false},
		{"in a Loading line", "Loading \"Found attempt to write.par2\".", false},
		{"after the INFO prefix elsewhere in the line", "Target: \"INFO: Found attempt to write x\" - found.", false},
		{"ordinary output", "Target: \"a.bin\" - found.\nAll files are correct, repair is not required.", false},
	}
	for _, r := range par2Runners {
		for _, tt := range tests {
			for _, code := range []int{0, 1} {
				t.Run(fmt.Sprintf("%s %s exit %d", r.name, tt.name, code), func(t *testing.T) {
					tools := fakePar2(t, sayAndExit(tt.out, code))
					res, _, err := r.run(context.Background(), tools, t.TempDir(), "a.par2", nil)
					if tt.want {
						if !errors.Is(err, ErrUnsafePar2) {
							t.Fatalf("error = %v, want ErrUnsafePar2", err)
						}
						if int(res.Code) != code {
							t.Errorf("Code = %d, want %d", res.Code, code)
						}
						return
					}
					if err != nil {
						t.Errorf("error = %v, want nil", err)
					}
				})
			}
		}
	}
}

// ---- (h) an endless listing is stopped early ---------------------------

func TestHardening2_EndlessListingStopsEarly(t *testing.T) {
	// docs/postproc.md "Security": the listing is parsed while it is
	// written; once the cap is passed the tool is ended, so a listing
	// that never stops costs neither time nor memory.
	const endless = `exec yes '# junk junk junk junk junk junk junk junk junk junk'`
	sizeLine := map[string]string{"unrar": "        Size: 0", "7z": "Size = 0"}

	tests := []struct {
		name string
		list func(f hardFormat) string
	}{
		{"a huge entry, then endless output", func(f hardFormat) string {
			return script(f.begin, f.entry("1099511627776"), endless)
		}},
		{"endless entries of size 0", func(f hardFormat) string {
			return script(f.begin, `exec yes '`+sizeLine[f.name]+`'`)
		}},
		{"endless entries that add up", func(f hardFormat) string {
			return script(f.begin, `exec yes '`+strings.Replace(sizeLine[f.name], "0", "1000000", 1)+`'`)
		}},
	}
	for _, f := range hardFormats {
		for _, tt := range tests {
			t.Run(f.name+" "+tt.name, func(t *testing.T) {
				rec := t.TempDir()
				tools := scriptedWith(t, f, rec, tt.list(f), `exit 0`)
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()

				start := time.Now()
				_, err := hardExtract(ctx, t, tools, f, 1<<30)
				elapsed := time.Since(start)

				if !errors.Is(err, ErrUnpackTooLarge) {
					t.Errorf("error = %v, want ErrUnpackTooLarge", err)
				}
				if errors.Is(err, context.DeadlineExceeded) {
					t.Errorf("error = %v: the listing ran until the test deadline", err)
				}
				if elapsed > 5*time.Second {
					t.Errorf("took %v, want the listing to stop promptly", elapsed)
				}
				if fileExists(filepath.Join(rec, "extract-ran")) {
					t.Error("the tool extracted although the listing is too large")
				}
			})
		}
	}
}
