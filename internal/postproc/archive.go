package postproc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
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
	reOldRar  = regexp.MustCompile(`(?i)^(.+)\.r[0-9]{2,}$`)
	re7z      = regexp.MustCompile(`(?i)^(.+)\.7z$`)
	re7zVol   = regexp.MustCompile(`(?i)^(.+)\.7z\.([0-9]{3,})$`)
	reZip     = regexp.MustCompile(`(?i)^(.+)\.zip$`)
	reZipVol  = regexp.MustCompile(`(?i)^(.+)\.zip\.([0-9]{3,})$`)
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
}

// classify says whether the file name base is an archive volume.
func classify(base string) (volume, bool) {
	numbered := func(m []string) bool {
		n, err := strconv.Atoi(m[2])
		return err == nil && n == 1
	}
	if m := rePartRar.FindStringSubmatch(base); m != nil {
		return volume{m[1], "part", FormatRar, rarMagicPrefix, numbered(m)}, true
	}
	if m := reRar.FindStringSubmatch(base); m != nil {
		return volume{m[1], "rar", FormatRar, rarMagicPrefix, true}, true
	}
	if m := reOldRar.FindStringSubmatch(base); m != nil {
		return volume{m[1], "rar", FormatRar, rarMagicPrefix, false}, true
	}
	if m := re7z.FindStringSubmatch(base); m != nil {
		return volume{m[1], "7z", Format7z, sevenZMagic, true}, true
	}
	if m := re7zVol.FindStringSubmatch(base); m != nil {
		return volume{m[1], "7z.n", Format7z, sevenZMagic, numbered(m)}, true
	}
	if m := reZip.FindStringSubmatch(base); m != nil {
		return volume{m[1], "zip", Format7z, zipMagic, true}, true
	}
	if m := reZipVol.FindStringSubmatch(base); m != nil {
		return volume{m[1], "zip.n", Format7z, zipMagic, numbered(m)}, true
	}
	return volume{}, false
}

// FindArchives returns the archive sets among names (paths relative to
// root), detected by name (docs/postproc.md, "Finding archive sets") and
// confirmed by the magic bytes of the first volume. Files with an archive
// name but no magic are left out and returned in skipped. Sets are
// sorted by First.
func FindArchives(root *os.Root, names []string) (sets []ArchiveSet, skipped []string, err error) {
	type groupKey struct{ dir, stem, kind string }
	type group struct {
		vol     volume
		first   string
		volumes []string
	}
	groups := map[groupKey]*group{}
	for _, name := range slices.Sorted(slices.Values(names)) {
		v, ok := classify(path.Base(name))
		if !ok {
			continue
		}
		k := groupKey{path.Dir(name), v.stem, v.kind}
		g := groups[k]
		if g == nil {
			g = &group{vol: v}
			groups[k] = g
		}
		g.volumes = append(g.volumes, name)
		if v.first && g.first == "" {
			g.first = name
		}
	}

	for _, g := range groups {
		// Volumes without their first volume (a.r00 without a.rar) are
		// no set and not worth a warning.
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
// size first and watches dest while the tool runs, cancelling it beyond
// limit (ErrUnpackTooLarge). An encrypted archive without the right
// password returns ErrPasswordRequired; a missing tool ErrToolMissing.
// Any other non-zero exit except a warning is returned as an error that
// carries the result.
func (t *Tools) Extract(ctx context.Context, dir string, set ArchiveSet, dest, password string, limit int64) (ExtractResult, error) {
	name := ToolUnrar
	if set.Format == Format7z {
		name = ToolSevenZip
	}
	bin, ok := t.Path(name)
	if !ok {
		return ExtractResult{}, fmt.Errorf("extract %s: %w", set.First, ErrToolMissing)
	}
	if err := checkArg(set.First); err != nil {
		return ExtractResult{}, fmt.Errorf("extract: %w", err)
	}

	total, err := listedSize(ctx, bin, dir, set, password)
	if err != nil {
		return ExtractResult{}, fmt.Errorf("list %s: %w", set.First, err)
	}
	if total > limit {
		return ExtractResult{}, fmt.Errorf("extract %s: the archive lists %d bytes, limit is %d: %w", set.First, total, limit, ErrUnpackTooLarge)
	}

	args := extractArgs(set, dest, password)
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
		return res, nil
	case code == 11, code == 255, bytes.Contains(out, []byte("Wrong password")):
		// unrar 11 and "Wrong password?" from 7z; 255 is the break a
		// prompt without a password ends in (docs/specs/external-tools.md,
		// "Local checks").
		return res, fmt.Errorf("extract %s: %w", set.First, ErrPasswordRequired)
	}
	return res, fmt.Errorf("extract: %s exited with code %d", strings.Join(maskPassword(append([]string{filepath.Base(bin)}, args...)), " "), code)
}

// extractArgs builds the command line (docs/postproc.md, "Running the
// tools"). The password is one argument.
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
// files in dest; beyond limit it kills the tool and returns
// ErrUnpackTooLarge. Its watcher goroutine ends before runWatched returns.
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
				if treeBytes(dest) > limit {
					cancel(fmt.Errorf("%s holds more than %d bytes: %w", filepath.Base(dest), limit, ErrUnpackTooLarge))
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

// treeBytes sums the regular files below dir without following links.
// The tool is writing at the same time, so entries that vanish or cannot
// be read are skipped: this is an estimate that only has to catch a size
// bomb.
func treeBytes(dir string) int64 {
	var total int64
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return nil //nolint:nilerr // see the function comment: unreadable entries are skipped
		}
		if info, err := d.Info(); err == nil {
			total += info.Size()
		}
		return nil
	})
	return total
}

var (
	// unrar lt prints one "Size: N" line per entry; "Packed size:" does
	// not match. A file that is split over volumes is listed once.
	reRarSize = regexp.MustCompile(`(?m)^\s*Size:\s*([0-9]+)\s*$`)
	// 7z l -slt prints one "Size = N" line per entry.
	re7zSize = regexp.MustCompile(`(?m)^Size = ([0-9]+)\s*$`)
)

// listedSize adds up the unpacked sizes the archive lists (unrar lt,
// 7z l -slt). A listing that fails for another reason than ctx (an
// encrypted header, a damaged archive) counts as 0: the extraction that
// follows reports the real error, and its size watcher still applies.
func listedSize(ctx context.Context, bin, dir string, set ArchiveSet, password string) (int64, error) {
	var args []string
	re := reRarSize
	if set.Format == FormatRar {
		args = []string{"lt", rarPassword(password), set.First}
	} else {
		args = []string{"l", "-slt", "-p" + password, set.First}
		re = re7zSize
	}
	out, code, err := runTool(ctx, bin, dir, args)
	if err != nil {
		if ctx.Err() != nil {
			return 0, err
		}
		return 0, nil
	}
	if code != 0 {
		return 0, nil
	}
	if set.Format == Format7z {
		// Everything before the first "----------" line describes the
		// archive itself, not an entry.
		_, entries, found := bytes.Cut(out, []byte("\n----------\n"))
		if !found {
			return 0, nil
		}
		out = entries
	}
	var total int64
	for _, m := range re.FindAllSubmatch(out, -1) {
		n, err := strconv.ParseInt(string(m[1]), 10, 64)
		if err != nil {
			return 0, fmt.Errorf("size %q in the listing: %w", m[1], err)
		}
		total += n
	}
	return total, nil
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
	// OpenRoot resolves links only inside root, so a link at dir that
	// points out of the job directory fails here.
	sub, err := root.OpenRoot(dir)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("check %s: %w", dir, err)
	}
	defer func() { _ = sub.Close() }()

	var walk func(rel string) error
	walk = func(rel string) error {
		f, err := sub.Open(rel)
		if err != nil {
			return fmt.Errorf("open %s: %w", rel, err)
		}
		defer func() { _ = f.Close() }()
		for {
			batch, rerr := f.ReadDir(readDirBatch)
			for _, de := range batch {
				if err := ctx.Err(); err != nil {
					return err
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
