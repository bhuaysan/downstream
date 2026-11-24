package postproc

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
)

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
	if err != nil {
		return res, nil, err
	}
	after, err := topLevelNames(dir)
	if err != nil {
		return res, nil, err
	}
	return res, newBackups(before, after), nil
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
