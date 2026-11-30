package postproc

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ArchiveFormat is the tool family of an archive set.
type ArchiveFormat int

// The archive formats.
const (
	// FormatRar is extracted with unrar.
	FormatRar ArchiveFormat = iota + 1
	// Format7z covers .7z and .zip, extracted with 7z.
	Format7z
)

// ArchiveSet is one archive, possibly in several volumes.
type ArchiveSet struct {
	Format ArchiveFormat
	// First is the volume passed to the tool, relative to the job
	// directory.
	First string
	// Volumes are all files of the set, First included, relative to the
	// job directory; cleanup deletes them after a successful extraction.
	Volumes []string
}

// Magic bytes of the first volume (docs/postproc.md, "Finding archive
// sets"). The rar magic is the common prefix of RAR 4 and RAR 5.
var (
	rarMagicPrefix = []byte("Rar!\x1a\x07")
	sevenZMagic    = []byte("7z\xbc\xaf\x27\x1c")
	zipMagic       = []byte("PK\x03\x04")
)

// Volume names. Every pattern captures the name of the set in group 1.
var (
	rePartRar = regexp.MustCompile(`(?i)^(.+)\.part([0-9]+)\.rar$`)
	reRar     = regexp.MustCompile(`(?i)^(.+)\.rar$`)
	// Old-style volumes run .r00 … .r99, then .s00 … .s99, .t00, … (the
	// WinRAR old naming scheme, docs/postproc.md "Finding archive sets").
	// The range stops at .y99: .z01, .z02, … are the parts of a split
	// zip (with its .zip), and an old-style rar set never gets that far.
	reOldRar = regexp.MustCompile(`(?i)^(.+)\.(r[0-9]{2,}|[s-y][0-9]{2})$`)
	re7z     = regexp.MustCompile(`(?i)^(.+)\.7z$`)
	re7zVol  = regexp.MustCompile(`(?i)^(.+)\.7z\.([0-9]{3,})$`)
	reZip    = regexp.MustCompile(`(?i)^(.+)\.zip$`)
	reZipVol = regexp.MustCompile(`(?i)^(.+)\.zip\.([0-9]{3,})$`)
)

// volume is one file that belongs to an archive set.
type volume struct {
	// stem is the set's name, kind the naming scheme: files of one set
	// share both and the folder.
	stem, kind string
	format     ArchiveFormat
	magic      []byte
	// first marks the volume that is passed to the tool.
	first bool
	// order sorts the volumes of a set: letter (old style), then
	// number.
	order [2]int
}

// classify says whether the file name base is an archive volume.
func classify(base string) (volume, bool) {
	// num is a volume number; a number too large for an int sorts last.
	num := func(digits string) int {
		n, err := strconv.Atoi(digits)
		if err != nil {
			return math.MaxInt
		}
		return n
	}
	numbered := func(m []string) volume {
		n := num(m[2])
		return volume{stem: m[1], first: n == 1, order: [2]int{0, n}}
	}
	with := func(v volume, kind string, format ArchiveFormat, magic []byte) volume {
		v.kind, v.format, v.magic = kind, format, magic
		return v
	}
	if m := rePartRar.FindStringSubmatch(base); m != nil {
		return with(numbered(m), "part", FormatRar, rarMagicPrefix), true
	}
	if m := reRar.FindStringSubmatch(base); m != nil {
		return volume{m[1], "rar", FormatRar, rarMagicPrefix, true, [2]int{-1, 0}}, true
	}
	if m := reOldRar.FindStringSubmatch(base); m != nil {
		ext := strings.ToLower(m[2])
		return volume{m[1], "rar", FormatRar, rarMagicPrefix, false, [2]int{int(ext[0] - 'r'), num(ext[1:])}}, true
	}
	if m := re7z.FindStringSubmatch(base); m != nil {
		return volume{m[1], "7z", Format7z, sevenZMagic, true, [2]int{}}, true
	}
	if m := re7zVol.FindStringSubmatch(base); m != nil {
		return with(numbered(m), "7z.n", Format7z, sevenZMagic), true
	}
	if m := reZip.FindStringSubmatch(base); m != nil {
		return volume{m[1], "zip", Format7z, zipMagic, true, [2]int{}}, true
	}
	if m := reZipVol.FindStringSubmatch(base); m != nil {
		return with(numbered(m), "zip.n", Format7z, zipMagic), true
	}
	return volume{}, false
}

// volumeGroup is the volumes of one name, naming scheme and folder.
type volumeGroup struct {
	vol volume
	// first is the volume passed to the tool, "" when none was found.
	first string
	// volumes are in volume order: first volume first, then by number.
	volumes []string
}

// groupVolumes groups the archive volumes among names. Groups are sorted
// by their first entry in volumes.
func groupVolumes(names []string) []*volumeGroup {
	type groupKey struct{ dir, stem, kind string }
	type entry struct {
		name  string
		order [2]int
	}
	groups := map[groupKey]*volumeGroup{}
	entries := map[groupKey][]entry{}
	for _, name := range slices.Sorted(slices.Values(names)) {
		v, ok := classify(path.Base(name))
		if !ok {
			continue
		}
		k := groupKey{path.Dir(name), v.stem, v.kind}
		g := groups[k]
		if g == nil {
			g = &volumeGroup{vol: v}
			groups[k] = g
		}
		entries[k] = append(entries[k], entry{name, v.order})
		if v.first && g.first == "" {
			g.first = name
		}
	}
	out := make([]*volumeGroup, 0, len(groups))
	for k, g := range groups {
		es := entries[k]
		slices.SortStableFunc(es, func(a, b entry) int {
			switch {
			case a.name == g.first:
				return -1
			case b.name == g.first:
				return 1
			}
			if c := cmp.Compare(a.order[0], b.order[0]); c != 0 {
				return c
			}
			return cmp.Compare(a.order[1], b.order[1])
		})
		for _, e := range es {
			g.volumes = append(g.volumes, e.name)
		}
		out = append(out, g)
	}
	slices.SortFunc(out, func(a, b *volumeGroup) int { return strings.Compare(a.volumes[0], b.volumes[0]) })
	return out
}

// orphanVolumes returns the volume groups among names that have no
// recognised first volume (a.r00 without a.rar), each in volume order.
// They are no set; the extracting stage warns about them.
func orphanVolumes(names []string) [][]string {
	var out [][]string
	for _, g := range groupVolumes(names) {
		if g.first == "" {
			out = append(out, g.volumes)
		}
	}
	return out
}

// FindArchives returns the archive sets among names (paths relative to
// root), detected by name (docs/postproc.md, "Finding archive sets") and
// confirmed by the magic bytes of the first volume. Files with an archive
// name but no magic are left out and returned in skipped. Sets are
// sorted by First; Volumes are in volume order (First, then by number).
func FindArchives(root *os.Root, names []string) (sets []ArchiveSet, skipped []string, err error) {
	for _, g := range groupVolumes(names) {
		// Volumes without their first volume (a.r00 without a.rar) are
		// no set; orphanVolumes reports them.
		if g.first == "" {
			continue
		}
		ok, err := hasMagic(root, g.first, g.vol.magic)
		if err != nil {
			return nil, nil, err
		}
		if !ok {
			skipped = append(skipped, g.first)
			continue
		}
		sets = append(sets, ArchiveSet{Format: g.vol.format, First: g.first, Volumes: g.volumes})
	}
	slices.SortFunc(sets, func(a, b ArchiveSet) int { return strings.Compare(a.First, b.First) })
	slices.Sort(skipped)
	return sets, skipped, nil
}

// hasMagic reports whether the regular file name in root starts with
// magic. A link is never read: it is not a regular file here.
func hasMagic(root *os.Root, name string, magic []byte) (bool, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return false, fmt.Errorf("check archive %s: %w", name, err)
	}
	if !info.Mode().IsRegular() {
		return false, nil
	}
	f, err := root.Open(name)
	if err != nil {
		return false, fmt.Errorf("open archive %s: %w", name, err)
	}
	defer func() { _ = f.Close() }()
	got := make([]byte, len(magic))
	if _, err := io.ReadFull(f, got); err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return false, nil
		}
		return false, fmt.Errorf("read archive %s: %w", name, err)
	}
	return bytes.Equal(got, magic), nil
}

// ExtractResult is the result of one extraction run.
type ExtractResult struct {
	// Code is the tool's exit code; 1 is a warning (docs/postproc.md,
	// "Results").
	Code int
	// Output is the tail of stdout and stderr, at most MaxOutput bytes,
	// with the password masked.
	Output []byte
}

// watchInterval is how often a running extraction's folder is summed
// (docs/postproc.md, "Security", size cap).
const watchInterval = 2 * time.Second

// Extract extracts set from dir into dest (an absolute folder inside
// dir) with unrar or 7z. password "" means "never prompt" (unrar -p-, 7z
// -p). limit caps the bytes written to dest: Extract checks the listed
// size and entry count first and watches dest while the tool runs,
// cancelling it beyond limit or MaxEntries (ErrUnpackTooLarge). An
// encrypted archive without the right password returns
// ErrPasswordRequired; a missing tool ErrToolMissing. Any other non-zero
// exit except a warning is returned as an error that carries the result.
func (t *Tools) Extract(ctx context.Context, dir string, set ArchiveSet, dest, password string, limit int64) (ExtractResult, error) {
	name := ToolUnrar
	if set.Format == Format7z {
		name = ToolSevenZip
	}
	bin, ok := t.Path(name)
	if !ok {
		return ExtractResult{}, fmt.Errorf("extract %s: %w", set.First, ErrToolMissing)
	}
	if err := checkArchiveName(set.First); err != nil {
		return ExtractResult{}, fmt.Errorf("extract: %w", err)
	}
	args, err := extractCommand(set, dir, dest, password)
	if err != nil {
		return ExtractResult{}, fmt.Errorf("extract %s: %w", set.First, err)
	}

	if err := listArchive(ctx, bin, dir, set, password, limit); err != nil {
		return ExtractResult{}, fmt.Errorf("list %s: %w", set.First, err)
	}

	out, code, err := runWatched(ctx, bin, dir, args, dest, limit)
	if err != nil {
		return ExtractResult{}, fmt.Errorf("extract %s: %w", set.First, err)
	}
	if password != "" {
		out = bytes.ReplaceAll(out, []byte(password), []byte("***"))
	}
	res := ExtractResult{Code: code, Output: tail(out, MaxOutput)}

	switch {
	case code == 0, code == 1:
		// 1 is a warning for both tools: unrar skipped unsafe links, 7z
		// could not do something small (docs/postproc.md, "Results").
		// A last look: the watcher only samples every watchInterval, so
		// a tool that wrote too much between two samples is caught here.
		if size, entries := treeSize(ctx, dest, limit); size > limit || entries > MaxEntries {
			return res, fmt.Errorf("extract %s: %d bytes in %d entries, limits are %d and %d: %w",
				set.First, size, entries, limit, MaxEntries, ErrUnpackTooLarge)
		}
		return res, nil
	case passwordFailure(set.Format, code, out):
		return res, fmt.Errorf("extract %s: %w", set.First, ErrPasswordRequired)
	}
	return res, fmt.Errorf("extract: %s exited with code %d", strings.Join(maskPassword(append([]string{filepath.Base(bin)}, args...)), " "), code)
}

// passwordFailure says whether a failed run means "needs a password".
// unrar exits 11 for a wrong password and 255 when a prompt was aborted
// (docs/specs/external-tools.md, "Local checks"); it can also print a
// line that starts with "Wrong password". 7z exits 2 and prints
// "ERROR: ... Wrong password? : <file>" (for example "ERROR: Data Error
// in encrypted file. Wrong password? : a.txt") or "Can not open
// encrypted archive. Wrong password?". The text must be at the start of
// a line and the 7z form has the question mark, so a file named "Wrong
// password.txt" in the output does not count.
func passwordFailure(format ArchiveFormat, code int, out []byte) bool {
	if code == 11 || code == 255 {
		return true
	}
	if format == Format7z && code != 2 {
		return false
	}
	for _, line := range bytes.Split(out, []byte("\n")) {
		line := string(bytes.TrimSpace(line))
		switch {
		case format == FormatRar:
			if strings.HasPrefix(line, "Wrong password") {
				return true
			}
		case strings.HasPrefix(line, "ERROR: Wrong password"),
			strings.HasPrefix(line, "ERROR:") && strings.Contains(line, "Wrong password?"),
			line == "Can not open encrypted archive. Wrong password?":
			return true
		}
	}
	return false
}

// extractCommand returns the arguments that extract set from dir into
// dest, an absolute folder inside dir. Extract runs exactly these and the
// job log shows them (passwords masked), so a logged command does what
// ran. 7-Zip replaces every "*" in its -o path with the archive name
// (checked with 7-Zip 26.04: -o/x/Best*Of/_unpack extracts to
// /x/BestMovieOf/_unpack, outside the job). The tool runs in dir, so -o
// is relative and only a "*" inside the relative part is a problem.
func extractCommand(set ArchiveSet, dir, dest, password string) ([]string, error) {
	rel, err := filepath.Rel(dir, dest)
	if err != nil || !filepath.IsAbs(dest) || rel == "." || !filepath.IsLocal(rel) {
		return nil, fmt.Errorf("destination %q is not an absolute folder inside %q", dest, dir)
	}
	if set.Format == Format7z {
		if strings.Contains(rel, "*") {
			return nil, fmt.Errorf("destination %q contains a *, which 7z expands", rel)
		}
		return extractArgs(set, rel, password), nil
	}
	return extractArgs(set, dest, password), nil
}

// extractArgs builds the command line (docs/postproc.md, "Running the
// tools"). The password is one argument. dest is used as given: Extract
// passes 7z a path relative to the job directory (see there).
func extractArgs(set ArchiveSet, dest, password string) []string {
	if set.Format == FormatRar {
		return []string{"x", "-o+", "-y", rarPassword(password), set.First, dest + "/"}
	}
	return []string{"x", "-y", "-bd", "-p" + password, "-o" + dest, set.First}
}

// rarPassword is unrar's password argument: -p- never prompts.
func rarPassword(password string) string {
	if password == "" {
		return "-p-"
	}
	return "-p" + password
}

// runWatched runs the tool and, every watchInterval, sums the regular
// files and counts the entries in dest; beyond limit or MaxEntries it
// kills the tool and returns ErrUnpackTooLarge. Its watcher goroutine
// ends before runWatched returns.
func runWatched(ctx context.Context, bin, dir string, args []string, dest string, limit int64) (out []byte, code int, err error) {
	rctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		ticker := time.NewTicker(watchInterval)
		defer ticker.Stop()
		for {
			select {
			case <-rctx.Done():
				return
			case <-ticker.C:
				size, entries := treeSize(rctx, dest, limit)
				if size > limit || entries > MaxEntries {
					cancel(fmt.Errorf("%s holds %d bytes in %d entries, limits are %d and %d: %w",
						filepath.Base(dest), size, entries, limit, MaxEntries, ErrUnpackTooLarge))
					return
				}
			}
		}
	}()
	out, code, err = runTool(rctx, bin, dir, args)
	cancel(nil)
	wg.Wait()
	return out, code, err
}

// treeSize sums the regular files below dir and counts every entry,
// without following links. It stops when ctx ends or when the sum passes
// limit or the entries pass MaxEntries (the result is then above the
// limit, not exact). The tool may be writing at the same time, so entries
// that vanish or cannot be read are skipped: this is an estimate that
// only has to catch a size or entry bomb.
func treeSize(ctx context.Context, dir string, limit int64) (size int64, entries int) {
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		if err != nil {
			return nil //nolint:nilerr // see the function comment: unreadable entries are skipped
		}
		if p != dir {
			entries++
		}
		if d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				size += info.Size()
			}
		}
		if size > limit || entries > MaxEntries {
			return fs.SkipAll
		}
		return nil
	})
	return size, entries
}

// maxListLine bounds the part of one listing line that is kept; the
// lines we parse are short.
const maxListLine = 4096

// listing parses the output of "unrar lt" or "7z l -slt" as it arrives,
// so a hostile archive with millions of entries costs no memory. It adds
// up the "Size" of every entry.
type listing struct {
	sevenZ bool
	// limit is the byte cap; stop is called once it or MaxEntries is
	// passed, to end the tool early.
	limit int64
	stop  func()
	// inEntries is set for 7z after the first "----------" line: before
	// it the properties describe the archive itself.
	inEntries bool
	total     int64
	entries   int
	// tooLarge is set when the sizes overflow or pass limit, or the
	// entries pass MaxEntries; parsing stops then.
	tooLarge bool
	// bad is the first line that could not be parsed.
	bad     string
	pending []byte
	// skipping drops the rest of an over-long line.
	skipping bool
}

func (l *listing) Write(p []byte) (int, error) {
	n := len(p)
	for len(p) > 0 {
		i := bytes.IndexByte(p, '\n')
		if i < 0 {
			if !l.skipping {
				l.pending = append(l.pending, p...)
				if len(l.pending) > maxListLine {
					l.pending, l.skipping = l.pending[:0], true
				}
			}
			break
		}
		if !l.skipping {
			l.pending = append(l.pending, p[:i]...)
			if len(l.pending) <= maxListLine {
				l.line(string(l.pending))
			}
		}
		l.pending, l.skipping = l.pending[:0], false
		p = p[i+1:]
	}
	return n, nil
}

// line handles one listing line.
func (l *listing) line(line string) {
	if l.tooLarge {
		return
	}
	line = strings.TrimRight(line, "\r")
	var value string
	if l.sevenZ {
		if line == "----------" {
			l.inEntries = true
			return
		}
		v, ok := strings.CutPrefix(line, "Size = ")
		if !l.inEntries || !ok {
			return
		}
		value = v
	} else {
		v, ok := strings.CutPrefix(strings.TrimSpace(line), "Size:")
		if !ok {
			return
		}
		value = strings.TrimSpace(v)
	}
	size, err := strconv.ParseInt(value, 10, 64)
	if err != nil || size < 0 {
		if l.bad == "" {
			l.bad = line
		}
		return
	}
	l.entries++
	if l.entries > MaxEntries || size > math.MaxInt64-l.total || l.total+size > l.limit {
		l.tooLarge = true
		l.stop()
		return
	}
	l.total += size
}

// listArchive lists the archive (unrar lt, 7z l -slt) and checks its
// unpacked size against limit and its entries against MaxEntries; beyond
// either it ends the tool and returns ErrUnpackTooLarge. A listing that
// fails or shows nothing we understand is an error: an archive we cannot
// list is not extracted blind.
func listArchive(ctx context.Context, bin, dir string, set ArchiveSet, password string, limit int64) error {
	lctx, stop := context.WithCancel(ctx)
	defer stop()
	l := &listing{sevenZ: set.Format == Format7z, limit: limit, stop: stop}
	var args []string
	if l.sevenZ {
		args = []string{"l", "-slt", "-p" + password, set.First}
	} else {
		// -c- skips the archive comment, which can be large.
		args = []string{"lt", "-c-", rarPassword(password), set.First}
	}
	tailOut := &tailBuffer{max: MaxOutput}
	code, err := runToolTo(lctx, bin, dir, args, io.MultiWriter(l, tailOut))
	if l.tooLarge {
		return fmt.Errorf("the archive lists more than %d bytes or %d entries: %w", limit, MaxEntries, ErrUnpackTooLarge)
	}
	if err != nil {
		return err
	}
	if code > 1 {
		if passwordFailure(set.Format, code, tail(tailOut.buf, MaxOutput)) {
			return ErrPasswordRequired
		}
		return fmt.Errorf("%s exited with code %d", filepath.Base(bin), code)
	}
	switch {
	case l.bad != "":
		return fmt.Errorf("cannot parse the size in %q", l.bad)
	case l.entries == 0:
		return errors.New("the listing shows no entries")
	}
	return nil
}

// Removed is an entry the tree check deleted.
type Removed struct {
	// Path is relative to the checked folder.
	Path string
	// Why is "symlink", "hard link", "device", "fifo" or "socket".
	Why string
}

// checkTree walks dir inside root without following links and removes
// every symlink, device, FIFO, socket and regular file with more than
// one hard link (docs/postproc.md, "Security"). It returns what it
// removed, the number of entries and the bytes of the regular files
// that are left; more than MaxEntries entries is ErrUnpackTooLarge.
func checkTree(ctx context.Context, root *os.Root, dir string) (removed []Removed, entries int, bytes int64, err error) {
	if !filepath.IsLocal(dir) {
		return nil, 0, 0, fmt.Errorf("check %q: not a folder inside the job directory", dir)
	}
	// A link at dir is not followed: it must be a real folder.
	info, err := root.Lstat(dir)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("check %s: %w", dir, err)
	}
	if !info.IsDir() {
		return nil, 0, 0, fmt.Errorf("check %s: not a folder", dir)
	}
	// OpenRoot resolves links only inside root as well.
	sub, err := root.OpenRoot(dir)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("check %s: %w", dir, err)
	}
	defer func() { _ = sub.Close() }()

	var walk func(rel string) error
	walk = func(rel string) error {
		// An archive can make a folder unreadable (mode 000); the owner
		// gets access back so the contents can be checked and deleted.
		dirInfo, err := sub.Lstat(rel)
		if err != nil {
			return fmt.Errorf("stat %s: %w", rel, err)
		}
		if err := sanitizeMode(sub, rel, dirInfo); err != nil {
			return err
		}
		f, err := sub.Open(rel)
		if err != nil {
			return fmt.Errorf("open %s: %w", rel, err)
		}
		defer func() { _ = f.Close() }()
		for {
			batch, rerr := f.ReadDir(readDirBatch)
			for _, de := range batch {
				if err := ctx.Err(); err != nil {
					return fmt.Errorf("check %s: %w", dir, err)
				}
				p := path.Join(rel, de.Name())
				info, err := de.Info()
				if err != nil {
					return fmt.Errorf("read %s: %w", p, err)
				}
				if why := unsafeKind(info); why != "" {
					if err := sub.Remove(p); err != nil {
						return fmt.Errorf("remove %s: %w", p, err)
					}
					removed = append(removed, Removed{Path: p, Why: why})
					continue
				}
				entries++
				if entries > MaxEntries {
					return fmt.Errorf("more than %d entries in %s: %w", MaxEntries, dir, ErrUnpackTooLarge)
				}
				if info.IsDir() {
					if err := walk(p); err != nil {
						return err
					}
					continue
				}
				if err := sanitizeMode(sub, p, info); err != nil {
					return err
				}
				bytes += info.Size()
			}
			if errors.Is(rerr, io.EOF) {
				return nil
			}
			if rerr != nil {
				return fmt.Errorf("read %s: %w", rel, rerr)
			}
		}
	}
	if err := walk("."); err != nil {
		return removed, entries, bytes, fmt.Errorf("check %s: %w", dir, err)
	}
	return removed, entries, bytes, nil
}

// sanitizeMode clears the setuid, setgid and sticky bits and world
// write permission of a kept entry, and gives the owner full access to a
// folder and read and write access to a file.
func sanitizeMode(root *os.Root, name string, info fs.FileInfo) error {
	mode := info.Mode()
	want := mode.Perm() &^ 0o002
	if mode.IsDir() {
		want |= 0o700
	} else {
		want |= 0o600
	}
	if want == mode&(fs.ModePerm|fs.ModeSetuid|fs.ModeSetgid|fs.ModeSticky) {
		return nil
	}
	if err := root.Chmod(name, want); err != nil {
		return fmt.Errorf("chmod %s: %w", name, err)
	}
	return nil
}

// readDirBatch is how many directory entries checkTree reads at once.
const readDirBatch = 1024

// unsafeKind says why an entry must be removed, or "" when it may stay.
func unsafeKind(info fs.FileInfo) string {
	mode := info.Mode()
	switch {
	case mode&fs.ModeSymlink != 0:
		return "symlink"
	case mode&fs.ModeDevice != 0:
		return "device"
	case mode&fs.ModeNamedPipe != 0:
		return "fifo"
	case mode&fs.ModeSocket != 0:
		return "socket"
	case mode.IsRegular() && linkCount(info) > 1:
		return "hard link"
	}
	return ""
}

// maskPassword returns args with every argument that starts with "-p"
// (other than "-p" and "-p-") replaced by "-p***", for log lines.
func maskPassword(args []string) []string {
	out := make([]string, len(args))
	for i, a := range args {
		if strings.HasPrefix(a, "-p") && a != "-p" && a != "-p-" {
			a = "-p***"
		}
		out[i] = a
	}
	return out
}
