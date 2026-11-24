package postproc

import "context"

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
	_, _, _, _ = ctx, dir, index, extra
	return Par2Result{}, errNotImplemented
}

// Repair runs "par2 r -q <index> <extra...>" in dir. par2 renames
// misnamed files to their target names and keeps damaged originals as
// "<name>.1" backups; Repair returns the backups it created (names
// relative to dir) so cleanup can delete them.
func (t *Tools) Repair(ctx context.Context, dir, index string, extra []string) (res Par2Result, backups []string, err error) {
	_, _, _, _ = ctx, dir, index, extra
	return Par2Result{}, nil, errNotImplemented
}

// parseNeedBlocks finds "You need N more recovery blocks to be able to
// repair." in par2 output. The wording is always plural
// (docs/specs/external-tools.md, "Verified output texts").
func parseNeedBlocks(out []byte) (int, bool) {
	_ = out
	return 0, false
}
