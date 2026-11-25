package postproc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// ErrUnsafePar2 means par2 reported a target file name that tried to
// leave the job directory (an absolute path or "..") and rewrote it. The
// result is returned with it; the job should fail.
var ErrUnsafePar2 = errors.New("postproc: par2 set has unsafe file names")

// Par2Code is a par2cmdline exit code (docs/specs/external-tools.md,
// "Exit codes": libpar2.h enum Result).
type Par2Code int

// The par2 exit codes we act on; every other code is a failure.
const (
	Par2Success           Par2Code = 0
	Par2RepairPossible    Par2Code = 1
	Par2RepairNotPossible Par2Code = 2
)

// Par2Result is the result of one par2 run.
type Par2Result struct {
	Code Par2Code
	// NeedBlocks is N from "You need N more recovery blocks to be able
	// to repair." (only with Par2RepairNotPossible), -1 when the line is
	// missing.
	NeedBlocks int
	// Output is the tail of stdout and stderr, at most MaxOutput bytes.
	Output []byte
	// Targets are the files of the set par2 reported ("Target: ..."),
	// on disk or not; Incomplete those of them reported missing or
	// damaged. Matched are the other files par2 tied to one target
	// ("File: ... is a match for ...", "File: ... found N of M data
	// blocks from ..."). Lists are sorted.
	Targets, Incomplete []string
	Matched             []Par2Match
}

// Verify runs "par2 v -q <index> <extra...>" in dir. extra are the other
// files of the job (not par2 files), so par2 also scans misnamed ones.
// A non-zero exit is not an error; err is set only when par2 could not
// run (ErrToolMissing, a start failure, ctx cancelled).
func (t *Tools) Verify(ctx context.Context, dir, index string, extra []string) (Par2Result, error) {
	return t.runPar2(ctx, "v", dir, index, extra)
}

// Repair runs "par2 r -q <index> <extra...>" in dir. par2 renames
// misnamed files to their target names and keeps damaged originals as
// "<name>.1" backups; Repair returns the backups it created (names
// relative to dir) so cleanup can delete them.
func (t *Tools) Repair(ctx context.Context, dir, index string, extra []string) (res Par2Result, backups []string, err error) {
	before, err := topLevelNames(dir)
	if err != nil {
		return Par2Result{}, nil, err
	}
	res, err = t.runPar2(ctx, "r", dir, index, extra)
	// Backups are reported on the error path too (a cancelled run may
	// have moved files aside already), so cleanup does not lose them.
	after, listErr := topLevelNames(dir)
	if listErr != nil {
		return res, nil, errors.Join(err, listErr)
	}
	return res, newBackups(before, after), err
}

func (t *Tools) runPar2(ctx context.Context, verb, dir, index string, extra []string) (Par2Result, error) {
	bin, ok := t.Path(ToolPar2)
	if !ok {
		return Par2Result{}, fmt.Errorf("par2 %s: %w", verb, ErrToolMissing)
	}
	for _, name := range append([]string{index}, extra...) {
		if err := checkArg(name); err != nil {
			return Par2Result{}, fmt.Errorf("par2 %s: %w", verb, err)
		}
	}
	args := append([]string{verb, "-q", index}, extra...)
	out, code, err := runTool(ctx, bin, dir, args)
	if err != nil {
		return Par2Result{}, fmt.Errorf("par2 %s: %w", verb, err)
	}
	res := Par2Result{Code: Par2Code(code), NeedBlocks: -1, Output: tail(out, MaxOutput)}
	// From the capture (the last captureMax bytes, 4 MiB), not the
	// MaxOutput tail: the per-file lines come first. A set so large that
	// its output passes 4 MiB loses its first per-file lines; those files
	// then count as unprotected, so the job fails rather than passes.
	pf := parseProtected(out)
	res.Targets, res.Incomplete, res.Matched = pf.targets, pf.incomplete, pf.matched
	// par2cmdline rewrites a file name that starts with "/" or contains
	// "../" and says so, also with -q (docs/specs/external-tools.md,
	// "Local checks"). Such a name is only in a hostile set, so the set is
	// not trusted further.
	if rewroteTargetName(out) {
		return res, fmt.Errorf("par2 %s: %w", verb, ErrUnsafePar2)
	}
	if res.Code == Par2RepairNotPossible {
		if n, ok := parseNeedBlocks(out); ok {
			res.NeedBlocks = n
		}
	}
	return res, nil
}

// topLevelNames lists the names directly in dir.
func topLevelNames(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("list %s: %w", dir, err)
	}
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name()
	}
	return names, nil
}

// backupSuffix matches the ".N" par2 appends to a damaged file it moves
// aside.
var backupSuffix = regexp.MustCompile(`^(.+)\.[0-9]+$`)

// newBackups returns the names in after that are not in before and look
// like "<name>.N" for a <name> that was in before. The second condition
// keeps a file par2 created under a name such as "movie.7z.001" (a
// misnamed file it renamed, or a recreated volume) from being taken for
// a backup and deleted.
func newBackups(before, after []string) []string {
	had := make(map[string]bool, len(before))
	for _, n := range before {
		had[n] = true
	}
	var backups []string
	for _, n := range after {
		m := backupSuffix.FindStringSubmatch(n)
		if m != nil && !had[n] && had[m[1]] {
			backups = append(backups, n)
		}
	}
	slices.Sort(backups)
	return backups
}

var needBlocksLine = regexp.MustCompile(`You need ([0-9]+) more recovery blocks? to be able to repair`)

// parseNeedBlocks finds "You need N more recovery blocks to be able to
// repair." in par2 output. The wording is always plural
// (docs/specs/external-tools.md, "Verified output texts").
func parseNeedBlocks(out []byte) (int, bool) {
	m := needBlocksLine.FindSubmatch(out)
	if m == nil {
		return 0, false
	}
	n, err := strconv.Atoi(string(m[1]))
	if err != nil {
		return 0, false
	}
	return n, true
}

// rewroteTargetName reports whether par2 printed that it changed a target
// name that tried to leave the folder. The text must start a line (newer
// builds put "INFO: " in front), so a file name in other output cannot
// trigger it.
func rewroteTargetName(out []byte) bool {
	for _, line := range bytes.Split(out, []byte("\n")) {
		line = bytes.TrimSpace(line)
		line = bytes.TrimPrefix(line, []byte("INFO: "))
		if bytes.HasPrefix(line, []byte("Found attempt to write")) {
			return true
		}
	}
	return false
}

// Par2Match is an extra file that par2 found data of one target in.
type Par2Match struct {
	File, Target string
}

// The per-file lines of par2 -q (docs/specs/external-tools.md, "Local
// checks"). A name may hold a quote, so a name runs up to the last
// `" - ` that the rest of the line fits. "found N data blocks from
// several target files" ties a file to no target and is not matched.
var (
	par2TargetLine = regexp.MustCompile(`^Target: "(.*)" - (.*)$`)
	par2MatchLine  = regexp.MustCompile(`^File: "(.*)" - (?:is a match for|found [0-9]+ (?:of [0-9]+ )?data blocks from) "(.*)"\.$`)
)

// par2Files are the per-file lines of one par2 run.
type par2Files struct {
	targets, incomplete []string
	matched             []Par2Match
}

// parseProtected parses the per-file lines of par2's output. The text
// must start a line. An "INFO: " in front is tolerated: par2cmdline
// master prints some quiet-level messages that way (docs/specs/
// external-tools.md, "Local checks"); for these lines it was not seen.
func parseProtected(out []byte) par2Files {
	var f par2Files
	for _, line := range bytes.Split(out, []byte("\n")) {
		line = bytes.TrimPrefix(bytes.TrimRight(line, "\r"), []byte("INFO: "))
		if m := par2TargetLine.FindSubmatch(line); m != nil {
			f.targets = append(f.targets, string(m[1]))
			if string(m[2]) != "found." {
				f.incomplete = append(f.incomplete, string(m[1]))
			}
		} else if m := par2MatchLine.FindSubmatch(line); m != nil {
			f.matched = append(f.matched, Par2Match{File: string(m[1]), Target: string(m[2])})
		}
	}
	slices.Sort(f.targets)
	slices.Sort(f.incomplete)
	slices.SortFunc(f.matched, func(a, b Par2Match) int { return strings.Compare(a.File+"\x00"+a.Target, b.File+"\x00"+b.Target) })
	f.targets, f.incomplete, f.matched = slices.Compact(f.targets), slices.Compact(f.incomplete), slices.Compact(f.matched)
	return f
}
