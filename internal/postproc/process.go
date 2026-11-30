package postproc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"math"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"downstream/internal/nzb"
	"downstream/internal/store"
)

const (
	// maxRemovedLines is how many entries checkTree removed are named in
	// the job log, per pass; the rest is counted in one line.
	maxRemovedLines = 20
	// maxReasonLine bounds the tool line quoted in a failure reason.
	maxReasonLine = 300
	// unpackDirMode is the mode of _unpack and the folders of nested
	// passes.
	unpackDirMode = 0o750
)

// Log levels of store.LogEntry.
const (
	levelInfo  = "info"
	levelWarn  = "warn"
	levelError = "error"
)

// errStopped ends a run without a result: ctx ended or Reporter.Stage or
// the store failed. The engine keeps the job's state and runs it again.
var errStopped = errors.New("post-processing stopped")

// failureError ends a run with a failed job.
type failureError struct {
	reason string
	// output is the failing tool's output tail, nil when no tool failed.
	output []byte
}

func (f *failureError) Error() string { return f.reason }

// needBlocksError ends a run that needs more recovery blocks; n 0 means all
// held-back volumes.
type needBlocksError struct{ n int }

func (n *needBlocksError) Error() string { return fmt.Sprintf("needs %d more recovery blocks", n.n) }

// run is one Process call.
type run struct {
	p *Processor
	j Job
	r Reporter
	// root is the job directory; nil when it is gone at a resumed
	// cleaning.
	root  *os.Root
	stage store.JobState
	// folder and postProcess come from the job's category, cleanup from
	// CleanupAfterSuccess.
	folder      string
	postProcess bool
	cleanup     bool
	// backups are the par2 backups the repair of this run created.
	backups []string
	// par2Results are the par2 runs of this verify and repair, for the
	// protection check; verified the verify result of each index.
	par2Results []Par2Result
	verified    map[string]Par2Result
	// matched are damaged copies of targets of repaired sets; after the
	// repair the targets hold the data and what is left of these is junk.
	matched []string
}

// process runs the stages from j.Start on; see Process.
func (ru *run) process(ctx context.Context) Outcome {
	start := ru.j.Start
	if start == store.StateRepairing {
		start = store.StateVerifying
	}
	switch start {
	case store.StateVerifying, store.StateExtracting, store.StateCleaning:
	default:
		ru.stage = store.StateVerifying
		return ru.outcome(ctx, &failureError{reason: fmt.Sprintf("Post-processing cannot start at %q.", ru.j.Start)})
	}
	if err := ru.loadSettings(ctx); err != nil {
		return ru.outcome(ctx, err)
	}

	root, err := os.OpenRoot(ru.j.Dir)
	switch {
	case err == nil:
		ru.root = root
		defer func() { _ = root.Close() }()
	case start == store.StateCleaning && ru.j.OutputPath != "" && errors.Is(err, fs.ErrNotExist):
		// Cleaning had moved everything and was deleting the folder.
	default:
		ru.stage = start
		return ru.outcome(ctx, &failureError{reason: fmt.Sprintf("The download folder %s cannot be opened: %v", ru.j.Dir, err)})
	}

	if start == store.StateVerifying {
		toRepair, err := ru.verify(ctx)
		if err == nil && len(toRepair) > 0 {
			err = ru.repair(ctx, toRepair)
		}
		if err != nil {
			return ru.outcome(ctx, err)
		}
	}
	if start != store.StateCleaning {
		if err := ru.extract(ctx); err != nil {
			return ru.outcome(ctx, err)
		}
	}
	dest, err := ru.clean(ctx)
	if err != nil {
		return ru.outcome(ctx, err)
	}
	return Outcome{Status: store.StateCompleted, OutputPath: dest}
}

// loadSettings reads the category and the cleanup setting.
func (ru *run) loadSettings(ctx context.Context) error {
	st := ru.p.deps.Store
	cat, err := st.CategoryByName(ctx, ru.j.Category)
	switch {
	case err == nil:
		ru.folder, ru.postProcess = cat.Folder, cat.PostProcess
	case errors.Is(err, store.ErrNotFound):
		ru.postProcess = true
		ru.stage = ru.j.Start
		if ru.stage == store.StateRepairing {
			ru.stage = store.StateVerifying
		}
		ru.log(ctx, levelWarn, fmt.Sprintf("The category %q does not exist; the files go to the completed folder and are post-processed.", ru.j.Category))
	default:
		ru.p.deps.Logger.ErrorContext(ctx, "read category for post-processing", "job", ru.j.ID, "err", err)
		return errStopped
	}
	if ru.cleanup, err = st.CleanupAfterSuccess(ctx); err != nil {
		ru.p.deps.Logger.ErrorContext(ctx, "read cleanup setting for post-processing", "job", ru.j.ID, "err", err)
		return errStopped
	}
	return nil
}

// outcome turns the error that ended a run into its Outcome and cleans
// up after it.
func (ru *run) outcome(ctx context.Context, err error) Outcome {
	if ctx.Err() != nil || errors.Is(err, errStopped) {
		ru.removeUnpack(ctx)
		return Outcome{}
	}
	var need *needBlocksError
	if errors.As(err, &need) {
		return Outcome{Status: store.StateDownloading, NeedBlocks: need.n}
	}
	var f *failureError
	if !errors.As(err, &f) {
		f = &failureError{reason: fmt.Sprintf("Post-processing failed: %v", err)}
	}
	if ru.stage == store.StateExtracting {
		ru.removeUnpack(ctx)
	}
	reason := ru.mask(f.reason)
	ru.log(ctx, levelError, reason)
	return Outcome{
		Status:        store.StateFailed,
		FailedStage:   ru.stage,
		FailureReason: reason,
		FailureOutput: ru.mask(cleanOutput(f.output)),
	}
}

// removeUnpack removes the partial _unpack folder, except in a run that
// is or starts with cleaning, where it holds what is still to be moved.
func (ru *run) removeUnpack(ctx context.Context) {
	if ru.root == nil || ru.stage == store.StateCleaning || ru.j.Start == store.StateCleaning {
		return
	}
	if err := ru.root.RemoveAll(UnpackDir); err != nil {
		// Safe to go on: the next extraction removes it first.
		ru.p.deps.Logger.WarnContext(ctx, "remove partial unpack folder", "job", ru.j.ID, "err", err)
	}
}

// enter starts a stage through the Reporter.
func (ru *run) enter(ctx context.Context, s store.JobState) error {
	if err := ctx.Err(); err != nil {
		return errStopped
	}
	if err := ru.r.Stage(ctx, ru.j.ID, s); err != nil {
		ru.p.deps.Logger.InfoContext(ctx, "post-processing stage refused", "job", ru.j.ID, "stage", s, "err", err)
		return errStopped
	}
	ru.stage = s
	ru.r.Progress(ru.j.ID, 0)
	return nil
}

// log writes a job log line in the current stage. A failed write is
// logged: the line is not needed to go on.
func (ru *run) log(ctx context.Context, level, msg string) {
	e := store.LogEntry{At: time.Now(), Stage: ru.stage, Level: level, Message: ru.mask(msg)}
	if err := ru.p.deps.Store.AppendLog(ctx, ru.j.ID, e); err != nil {
		ru.p.deps.Logger.ErrorContext(ctx, "save job log", "job", ru.j.ID, "err", err)
	}
}

// logOutput writes a tool's output tail as an info line.
func (ru *run) logOutput(ctx context.Context, tool string, out []byte) {
	if text := strings.TrimSpace(cleanOutput(out)); text != "" {
		ru.log(ctx, levelInfo, tool+" output:\n"+text)
	}
}

// cleanOutput returns the tail of a tool's output as valid UTF-8 without
// control characters other than newlines and tabs (unrar draws its
// progress with backspaces).
func cleanOutput(out []byte) string {
	return strings.Map(func(r rune) rune {
		if (r < ' ' && r != '\n' && r != '\t') || r == 0x7f {
			return -1
		}
		return r
	}, strings.ToValidUTF8(string(tail(out, MaxOutput)), "\uFFFD"))
}

// mask hides the job password in s.
func (ru *run) mask(s string) string {
	if ru.j.Password == "" {
		return s
	}
	return strings.ReplaceAll(s, ru.j.Password, "***")
}

// fail returns a failure with a tool's output.
func fail(output []byte, format string, args ...any) error {
	return &failureError{reason: fmt.Sprintf(format, args...), output: output}
}

// topLevel lists the job directory: the regular files (without
// _unpack) and all entry names.
func (ru *run) topLevel() (files, all []string, err error) {
	f, err := ru.root.Open(".")
	if err != nil {
		return nil, nil, fmt.Errorf("open the download folder: %w", err)
	}
	defer func() { _ = f.Close() }()
	entries, err := f.ReadDir(-1)
	if err != nil {
		return nil, nil, fmt.Errorf("list the download folder: %w", err)
	}
	for _, e := range entries {
		all = append(all, e.Name())
		if e.Type().IsRegular() && e.Name() != UnpackDir && e.Name() != copiesFile {
			files = append(files, e.Name())
		}
	}
	slices.Sort(files)
	slices.Sort(all)
	return files, all, nil
}

// argName returns a top-level file name as a tool argument: "./" in
// front of a name that starts with "-", so it is not read as an option.
func argName(name string) string {
	if strings.HasPrefix(name, "-") {
		return "./" + name
	}
	return name
}

// isPar2 reports whether name is a par2 index or recovery volume.
func isPar2(name string) bool {
	k := nzb.Classify(name)
	return k == nzb.KindPar2Index || k == nzb.KindPar2Volume
}

// verify runs the verifying stage and returns the par2 indexes whose
// set needs a repair.
func (ru *run) verify(ctx context.Context) ([]string, error) {
	if err := ru.enter(ctx, store.StateVerifying); err != nil {
		return nil, err
	}
	ru.log(ctx, levelInfo, "Verify started.")
	files, _, err := ru.topLevel()
	if err != nil {
		return nil, fail(nil, "Verify failed: %v", err)
	}
	onDisk := make(map[string]bool, len(files))
	for _, n := range files {
		onDisk[n] = true
	}
	var indexes, extra []string
	for _, n := range files {
		switch {
		case nzb.Classify(n) == nzb.KindPar2Index:
			indexes = append(indexes, n)
		case isPar2(n):
			// Recovery volumes are found by par2 itself.
		default:
			extra = append(extra, argName(n))
		}
	}
	for _, f := range ru.j.Files {
		if f.Kind == nzb.KindPar2Index && !f.HeldBack && onDisk[f.Name] && !slices.Contains(indexes, f.Name) {
			indexes = append(indexes, f.Name)
			extra = slices.DeleteFunc(extra, func(n string) bool { return n == argName(f.Name) })
		}
	}
	// A recovery volume carries the critical packets too: one on disk
	// stands in for a missing index of its set (the index article can be
	// missing on every server while a volume was fetched).
	covered := map[string]bool{}
	for _, idx := range indexes {
		covered[par2Base(idx)] = true
	}
	var volumes []string
	for _, n := range files {
		if nzb.Classify(n) == nzb.KindPar2Volume {
			volumes = append(volumes, n)
		}
	}
	for _, f := range ru.j.Files {
		if f.Kind == nzb.KindPar2Volume && !f.HeldBack && onDisk[f.Name] && !slices.Contains(volumes, f.Name) {
			volumes = append(volumes, f.Name)
		}
	}
	slices.Sort(volumes)
	for _, v := range volumes {
		if b := par2Base(v); !covered[b] {
			covered[b] = true
			indexes = append(indexes, v)
			extra = slices.DeleteFunc(extra, func(n string) bool { return n == argName(v) })
		}
	}
	slices.Sort(indexes)

	missing, damaged := ru.j.MissingArticles, ru.j.DamagedArticles
	_, havePar2 := ru.p.deps.Tools.Path(ToolPar2)
	// A set with held-back volumes but neither an index nor a volume on
	// disk is fetched first: the articles that are missing may be its.
	if uncovered := ru.heldBackVolumes(func(b string) bool { return !covered[b] }); (missing > 0 || damaged > 0) && len(uncovered) > 0 {
		if !havePar2 {
			return nil, fail(nil, reasonPar2Missing)
		}
		ru.log(ctx, levelInfo, "A par2 index is missing; fetching a recovery volume to verify with.")
		return nil, fetchVolume(uncovered)
	}
	if len(indexes) == 0 {
		if missing > 0 {
			return nil, fail(nil, reasonNoPar2, missing, ru.j.TotalArticles)
		}
		if damaged > 0 {
			return nil, fail(nil, reasonDamagedNoPar2, damaged)
		}
		ru.log(ctx, levelInfo, "No par2 files, nothing to verify.")
		return nil, nil
	}
	if !havePar2 {
		if missing > 0 || damaged > 0 {
			return nil, fail(nil, reasonPar2Missing)
		}
		ru.log(ctx, levelWarn, "par2 is not installed, so the download was not verified.")
		return nil, nil
	}

	var toRepair []string
	var need blockCount
	var results []Par2Result
	ru.verified = map[string]Par2Result{}
	for i, idx := range indexes {
		ru.log(ctx, levelInfo, fmt.Sprintf("par2 v -q %s (and %d other files)", idx, len(extra)))
		res, err := ru.p.deps.Tools.Verify(ctx, ru.j.Dir, argName(idx), extra)
		ru.logOutput(ctx, "par2", res.Output)
		if err != nil {
			return nil, ru.par2Error(ctx, "Verify", err, res)
		}
		results = append(results, res)
		ru.verified[idx] = res
		if slices.ContainsFunc(res.Targets, isRecordName) {
			// A target would overwrite the record of accepted copies.
			return nil, fail(res.Output, reasonUnsafePar2)
		}
		switch res.Code {
		case Par2Success:
		case Par2RepairPossible:
			toRepair = append(toRepair, idx)
		case Par2RepairNotPossible:
			need.add(res.NeedBlocks)
		case par2NoCriticalData:
			base := par2Base(idx)
			if same := ru.heldBackVolumes(func(b string) bool { return b == base }); len(same) > 0 {
				// The index is damaged; a volume of its set has the
				// critical packets.
				ru.log(ctx, levelInfo, "The par2 index is damaged; fetching a recovery volume to verify with.")
				return nil, fetchVolume(same)
			}
			return nil, fail(res.Output, reasonVerify, res.Code)
		default:
			return nil, fail(res.Output, reasonVerify, res.Code)
		}
		ru.r.Progress(ru.j.ID, float64(i+1)/float64(len(indexes)))
	}
	if len(toRepair) == 0 && need.sets == 0 {
		// Every set is complete, so par2 named every target: a bad file
		// it did not name is not protected.
		if err := ru.checkProtected(ctx, results); err != nil {
			return nil, err
		}
	}
	// Otherwise the check waits for the repair: a target without any
	// block left is shown only as "File: ... no data found." until the
	// repair names it.
	ru.par2Results = results
	if need.sets > 0 {
		return nil, ru.askBlocks(ctx, need)
	}
	if len(toRepair) > 0 {
		ru.log(ctx, levelInfo, "Verify finished: a repair is needed.")
	} else {
		ru.log(ctx, levelInfo, "Verify finished: all files are correct.")
	}
	return toRepair, nil
}

// repair runs the repairing stage for the given par2 indexes.
func (ru *run) repair(ctx context.Context, indexes []string) error {
	if err := ru.enter(ctx, store.StateRepairing); err != nil {
		return err
	}
	ru.log(ctx, levelInfo, "Repair started.")
	files, _, err := ru.topLevel()
	if err != nil {
		return fail(nil, "Repair failed: %v", err)
	}
	var extra []string
	for _, n := range files {
		if !isPar2(n) && !slices.Contains(indexes, n) {
			extra = append(extra, argName(n))
		}
	}
	var need blockCount
	for i, idx := range indexes {
		ru.log(ctx, levelInfo, fmt.Sprintf("par2 r -q %s (and %d other files)", idx, len(extra)))
		res, backups, err := ru.p.deps.Tools.Repair(ctx, ru.j.Dir, argName(idx), extra)
		ru.backups = append(ru.backups, backups...)
		ru.par2Results = append(ru.par2Results, res)
		if slices.ContainsFunc(res.Targets, isRecordName) {
			return fail(res.Output, reasonUnsafePar2)
		}
		ru.logOutput(ctx, "par2", res.Output)
		if err != nil {
			return ru.par2Error(ctx, "Repair", err, res)
		}
		switch res.Code {
		case Par2Success:
			// Recorded now, not after the last set: a pause during the
			// next set's repair must not lose what this one settled.
			ru.afterRepair(ctx, idx, res)
		case Par2RepairNotPossible:
			need.add(res.NeedBlocks)
		default:
			return fail(res.Output, reasonRepair, res.Code)
		}
		ru.r.Progress(ru.j.ID, float64(i+1)/float64(len(indexes)))
	}
	if need.sets > 0 {
		return ru.askBlocks(ctx, need)
	}
	// The verify and the repair output together name every target.
	if err := ru.checkProtected(ctx, ru.par2Results); err != nil {
		return err
	}
	ru.log(ctx, levelInfo, "Repair finished.")
	return nil
}

// par2Error turns an error of Verify or Repair into the run's error.
func (ru *run) par2Error(ctx context.Context, what string, err error, res Par2Result) error {
	switch {
	case ctx.Err() != nil:
		return errStopped
	case errors.Is(err, ErrUnsafePar2):
		return fail(res.Output, reasonUnsafePar2)
	case errors.Is(err, ErrToolMissing):
		return fail(nil, reasonPar2Missing)
	}
	return fail(res.Output, "%s failed: %v", what, err)
}

// par2NoCriticalData is par2's exit code for "insufficient critical data
// to verify" (docs/specs/external-tools.md, exit code 4), for example an
// index without its main packet.
const par2NoCriticalData Par2Code = 4

// par2VolumeName matches a recovery volume name and captures its set
// name and block count.
var par2VolumeName = regexp.MustCompile(`(?i)^(.*)\.vol[0-9]+\+([0-9]+)\.par2$`)

// par2Base is the set name of a par2 file: the name without ".par2" and
// without ".volNN+MM", lower case.
func par2Base(name string) string {
	if m := par2VolumeName.FindStringSubmatch(name); m != nil {
		return strings.ToLower(m[1])
	}
	lower := strings.ToLower(name)
	return strings.TrimSuffix(lower, ".par2")
}

// allTargets returns the target names of all par2 results.
func allTargets(results []Par2Result) map[string]bool {
	t := map[string]bool{}
	for _, r := range results {
		for _, n := range r.Targets {
			t[n] = true
		}
	}
	return t
}

// protection is what the par2 output and the record say about the bad
// files of the job.
type protection struct {
	// targets are the target names par2 reported.
	targets map[string]bool
	// bad are the data files with bad articles that nothing protects;
	// open the incomplete targets no file accounts for.
	bad, open []string
	// rec is the record with what still holds of it, for the check;
	// raw the record as read, which every write merges into (an entry
	// that does not hold yet in this run, because its target is rebuilt
	// only now, must not be lost).
	rec, raw copyRecord
}

// protectionOf works out the protection from par2 results; ok is false
// when par2 printed no per-file line at all.
func (ru *run) protectionOf(ctx context.Context, results []Par2Result) (p protection, ok bool) {
	p.targets = allTargets(results)
	if len(p.targets) == 0 {
		return p, false
	}
	incomplete := map[string]bool{}
	for _, r := range results {
		for _, t := range r.Incomplete {
			incomplete[t] = true
		}
	}
	protected := maps.Clone(p.targets)
	accounted := map[string]bool{}
	for _, r := range results {
		for _, m := range r.Matched {
			if !p.targets[m.File] {
				protected[m.File] = true
				accounted[m.Target] = true
			}
		}
	}
	nzbNames := make(map[string]bool, len(ru.j.Files))
	for _, f := range ru.j.Files {
		nzbNames[f.Name] = true
	}
	for _, r := range results {
		for _, t := range r.Incomplete {
			if !accounted[t] && !nzbNames[t] {
				accounted[t] = true
				p.open = append(p.open, t)
			}
		}
	}
	// What an earlier run settled: copies it accepted, whose targets are
	// complete now (the re-verify after a pause or restart no longer
	// shows the missing target that made them copies), and damaged
	// copies of a target that its repair rebuilt (par2 does not scan
	// extra files of a complete set, so it no longer ties them).
	p.raw = ru.readCopies(ctx)
	p.rec = copyRecord{
		Copies:  slices.Clone(p.raw.Copies),
		Targets: slices.Clone(p.raw.Targets),
		Junk:    slices.Clone(p.raw.Junk),
	}
	if !recordHolds(p.rec, p.targets, results) {
		p.rec.Copies, p.rec.Targets = nil, nil
	}
	p.rec.Copies = slices.DeleteFunc(p.rec.Copies, func(c recordedCopy) bool { return !ru.unchanged(c) })
	p.rec.Junk = slices.DeleteFunc(p.rec.Junk, func(c recordedCopy) bool {
		return !ru.unchanged(c) || !p.targets[c.Target] || incomplete[c.Target]
	})
	for _, c := range p.rec.Copies {
		protected[c.Name] = true
	}
	for _, c := range p.rec.Junk {
		protected[c.Name] = true
	}
	for _, f := range ru.j.Files {
		if f.BadArticles > 0 && !f.HeldBack && !protected[f.Name] &&
			f.Kind != nzb.KindPar2Index && f.Kind != nzb.KindPar2Volume && !isPar2(f.Name) {
			p.bad = append(p.bad, f.Name)
		}
	}
	slices.Sort(p.bad)
	p.bad = slices.Compact(p.bad)
	return p, true
}

// checkProtected fails the job when a data file with bad articles is not
// protected by a verified set: not a target, and not tied by par2 to a
// target (a file that is itself a target of a set is never a copy of
// another). par2 files are not data; par2 copes with damaged ones.
//
// par2 cannot tie a file to its target when no block of it is left (an
// obfuscated name whose articles were all missing). So as long as the
// unprotected bad files are no more than the incomplete targets that no
// file accounts for, they are taken for renamed copies (with a warn
// line), kept and recorded. When par2 printed no per-file line at all,
// its output is not what we know, and the check is skipped with a
// warning.
func (ru *run) checkProtected(ctx context.Context, results []Par2Result) error {
	p, ok := ru.protectionOf(ctx, results)
	if !ok {
		if slices.ContainsFunc(ru.j.Files, func(f File) bool { return f.BadArticles > 0 }) {
			ru.log(ctx, levelWarn, "par2 printed no per-file lines, so files with missing or damaged articles could not be checked against the par2 sets.")
		}
		return nil
	}
	ru.matched = append(ru.matched, junkNames(p.rec)...)
	switch {
	case len(p.bad) == 0:
		return nil
	case len(p.bad) <= len(p.open):
		// Kept and moved as content: a wrong guess leaves a damaged
		// file in the output rather than losing one.
		ru.log(ctx, levelWarn, fmt.Sprintf("par2 does not name %s, which has missing or damaged articles; it is taken for a renamed copy of %s, which par2 rebuilt. The damaged file is kept.",
			strings.Join(p.bad, ", "), strings.Join(p.open, ", ")))
		ru.writeCopies(ctx, ru.withCopies(p.raw, p.bad, p.open))
		return nil
	case len(p.bad) == 1:
		return fail(nil, reasonUnprotected, p.bad[0])
	}
	return fail(nil, reasonUnprotectedMany, p.bad[0], len(p.bad)-1)
}

// afterRepair records what the successful repair of the set idx settled,
// so a pause before the job ends keeps it: the damaged copies par2 tied
// to a target of the set (junk now that the target holds the data), and,
// under the same count rule as checkProtected, the untied bad files as
// copies of the incomplete targets this set rebuilt.
func (ru *run) afterRepair(ctx context.Context, idx string, res Par2Result) {
	p, ok := ru.protectionOf(ctx, ru.par2Results)
	if !ok {
		return
	}
	bad := map[string]bool{}
	for _, f := range ru.j.Files {
		bad[f.Name] = f.BadArticles > 0
	}
	var junk []recordedCopy
	ties := append(slices.Clone(ru.verified[idx].Matched), res.Matched...)
	for _, m := range ties {
		if p.targets[m.File] || isPar2(m.File) || !bad[m.File] {
			continue
		}
		c := ru.recordCopy(m.File)
		c.Target = m.Target
		junk = append(junk, c)
		ru.matched = append(ru.matched, m.File)
	}
	setTargets := map[string]bool{}
	for _, t := range res.Targets {
		setTargets[t] = true
	}
	var rebuilt []string
	for _, t := range p.open {
		if setTargets[t] {
			rebuilt = append(rebuilt, t)
		}
	}
	accept := len(p.bad) > 0 && len(p.bad) <= len(p.open) && len(rebuilt) > 0
	if len(junk) == 0 && !accept {
		return
	}
	rec := p.raw
	rec.Junk = mergeCopies(rec.Junk, junk)
	if accept {
		rec = ru.withCopies(rec, p.bad, rebuilt)
	}
	// Written whenever something was added, even when it only replaced
	// an entry: a copy's recorded state must be its current one.
	ru.writeCopies(ctx, rec)
}

// withCopies returns rec with the files copies recorded (in their
// current state) as copies of targets.
func (ru *run) withCopies(rec copyRecord, copies, targets []string) copyRecord {
	add := make([]recordedCopy, len(copies))
	for i, b := range copies {
		add[i] = ru.recordCopy(b)
	}
	rec.Copies = mergeCopies(rec.Copies, add)
	rec.Targets = slices.Compact(slices.Sorted(slices.Values(append(slices.Clone(rec.Targets), targets...))))
	return rec
}

// mergeCopies returns list with add merged in; an entry of add replaces
// the one of the same name.
func mergeCopies(list, add []recordedCopy) []recordedCopy {
	out := slices.DeleteFunc(slices.Clone(list), func(c recordedCopy) bool {
		return slices.ContainsFunc(add, func(a recordedCopy) bool { return a.Name == c.Name })
	})
	out = append(out, add...)
	slices.SortFunc(out, func(a, b recordedCopy) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// junkNames returns the names of the recorded damaged copies.
func junkNames(rec copyRecord) []string {
	names := make([]string, len(rec.Junk))
	for i, c := range rec.Junk {
		names[i] = c.Name
	}
	return names
}

// copiesFile records the bad files a repair took for renamed copies of
// targets it rebuilt, so a re-verify after a pause, restart or retry
// still accepts them. No NZB file can take the name (SanitizeFileName
// strips leading dots), and a par2 set with a target of that name is
// refused as unsafe.
const copiesFile = ".ds-copies.json"

// isRecordName reports whether a par2 target name would write
// copiesFile in the job folder ("./.ds-copies.json" too).
func isRecordName(name string) bool {
	return path.Clean(strings.ReplaceAll(name, "\\", "/")) == copiesFile
}

// maxCopiesFile caps what is read of copiesFile.
const maxCopiesFile = 1 << 20

// copyRecord is the content of copiesFile.
type copyRecord struct {
	// Copies are the files taken for copies, Targets the incomplete
	// targets they were taken for.
	Copies  []recordedCopy `json:"copies"`
	Targets []string       `json:"targets"`
	// Junk are damaged copies par2 tied to a target its repair rebuilt
	// (Target is set): they are not moved.
	Junk []recordedCopy `json:"junk,omitempty"`
}

// recordedCopy is a file taken for a copy as it was then: absent, or
// with its size and modification time. A file that changed since (a
// retried download fetched some of it, and par2 still ties nothing to
// the target) is no proven copy any more.
type recordedCopy struct {
	Name    string `json:"name"`
	Target  string `json:"target,omitempty"`
	Absent  bool   `json:"absent"`
	Size    int64  `json:"size"`
	ModTime int64  `json:"mtime"`
}

// recordCopy returns the current state of the job file name.
func (ru *run) recordCopy(name string) recordedCopy {
	c := recordedCopy{Name: name}
	info, err := ru.root.Lstat(name)
	if err != nil {
		// Absent or unreadable: an unreadable file never matches later,
		// since unchanged needs it absent then.
		c.Absent = errors.Is(err, fs.ErrNotExist)
		return c
	}
	c.Size, c.ModTime = info.Size(), info.ModTime().UnixNano()
	return c
}

// unchanged reports whether a recorded copy is as it was recorded.
func (ru *run) unchanged(c recordedCopy) bool {
	now := ru.recordCopy(c.Name)
	if c.Absent || now.Absent {
		return c.Absent && now.Absent
	}
	return now.Size == c.Size && now.ModTime == c.ModTime && c.ModTime != 0
}

// recordHolds reports whether a recorded acceptance still applies: every
// target it was made for is a complete target of the verified sets now.
// A target that is merely complete does not prove a rebuild (a repair
// that only renamed it into place looks the same), so without a record
// nothing is accepted.
func recordHolds(rec copyRecord, targets map[string]bool, results []Par2Result) bool {
	if len(rec.Copies) == 0 || len(rec.Targets) == 0 {
		return false
	}
	incomplete := map[string]bool{}
	for _, r := range results {
		for _, t := range r.Incomplete {
			incomplete[t] = true
		}
	}
	for _, t := range rec.Targets {
		if !targets[t] || incomplete[t] {
			return false
		}
	}
	return true
}

// readCopies reads copiesFile; a missing or unreadable record is empty
// (the check is then only stricter).
func (ru *run) readCopies(ctx context.Context) copyRecord {
	var rec copyRecord
	f, err := ru.root.Open(copiesFile)
	if errors.Is(err, fs.ErrNotExist) {
		return rec
	}
	if err != nil {
		ru.p.deps.Logger.WarnContext(ctx, "read accepted par2 copies", "job", ru.j.ID, "err", err)
		return rec
	}
	defer func() { _ = f.Close() }()
	if err := json.NewDecoder(io.LimitReader(f, maxCopiesFile)).Decode(&rec); err != nil {
		ru.p.deps.Logger.WarnContext(ctx, "read accepted par2 copies", "job", ru.j.ID, "err", err)
		return copyRecord{}
	}
	return rec
}

// writeCopies saves rec as copiesFile, durably. A failure is logged: this
// run goes on, and a restart only fails the job instead of accepting.
func (ru *run) writeCopies(ctx context.Context, rec copyRecord) {
	data, err := json.Marshal(rec)
	if err == nil {
		err = ru.writeSynced(copiesFile, data)
	}
	if err == nil {
		err = syncDir(ru.j.Dir)
	}
	if err != nil {
		ru.log(ctx, levelWarn, fmt.Sprintf("The accepted copies could not be recorded; a restart before the job ends will fail it: %v", err))
	}
}

// writeSynced writes data to name in the job directory and fsyncs it.
func (ru *run) writeSynced(name string, data []byte) error {
	f, err := ru.root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o640)
	if err != nil {
		return fmt.Errorf("create %s: %w", name, err)
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return fmt.Errorf("write %s: %w", name, err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return fmt.Errorf("sync %s: %w", name, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close %s: %w", name, err)
	}
	return nil
}

// heldBackVolumes returns the held-back par2 recovery volumes whose set
// name (par2Base) passes keep.
func (ru *run) heldBackVolumes(keep func(base string) bool) []string {
	var names []string
	for _, f := range ru.j.Files {
		if f.HeldBack && f.Kind == nzb.KindPar2Volume && keep(par2Base(f.Name)) {
			names = append(names, f.Name)
		}
	}
	return names
}

// fetchVolume asks the engine for the blocks of the smallest of the
// given held-back volumes, so it releases one volume (its pickRecovery
// takes the smallest total that covers the request; an equal-sized volume
// of another set may be taken instead, and the next round asks again);
// NeedBlocks 0 (all) when no name carries a block count.
func fetchVolume(volumes []string) error {
	smallest := 0
	for _, name := range volumes {
		m := par2VolumeName.FindStringSubmatch(name)
		if m == nil {
			continue
		}
		if n, err := strconv.Atoi(m[2]); err == nil && n > 0 && (smallest == 0 || n < smallest) {
			smallest = n
		}
	}
	return &needBlocksError{n: smallest}
}

// blockCount adds up the blocks par2 asks for over several sets.
type blockCount struct {
	n    int
	sets int
	// unknown is set when one set did not say how many it needs.
	unknown bool
}

func (b *blockCount) add(n int) {
	b.sets++
	if n <= 0 {
		b.unknown = true
		return
	}
	b.n += n
}

// askBlocks decides what a "repair not possible" means
// (docs/postproc.md, "Asking the engine for more recovery blocks").
func (ru *run) askBlocks(ctx context.Context, need blockCount) error {
	held := ru.j.HeldBackBlocks
	switch {
	case need.unknown && held > 0:
		ru.log(ctx, levelInfo, "par2 needs more recovery blocks; fetching all held-back volumes.")
		return &needBlocksError{n: 0}
	case need.n <= held && held > 0:
		ru.log(ctx, levelInfo, fmt.Sprintf("par2 needs %d more recovery blocks; %d are held back.", need.n, held))
		return &needBlocksError{n: need.n}
	case need.unknown:
		return fmt.Errorf("%w: %w", ErrNotEnoughBlocks, fail(nil, reasonBlocksUnknown))
	case held <= 0:
		return fmt.Errorf("%w: %w", ErrNotEnoughBlocks, fail(nil, reasonNoBlocksLeft, need.n))
	}
	return fmt.Errorf("%w: %w", ErrNotEnoughBlocks, fail(nil, reasonFewBlocksLeft, need.n, held))
}

// unpacker holds the caps of one extracting stage.
type unpacker struct {
	// ratioCap is MaxUnpackRatio × the job size.
	ratioCap int64
	// used is the size of the regular files in _unpack after the last
	// check.
	used int64
	// entries is the number of entries in _unpack after the last
	// check, for the log.
	entries int
	// warnedSkipped holds the names already logged as "not an archive"
	// or as volumes without their first volume.
	warnedSkipped map[string]bool
	// failedNested holds the first volumes of nested sets that failed
	// and were left as files; they are not tried again.
	failedNested map[string]bool
}

// extract runs the extracting stage.
func (ru *run) extract(ctx context.Context) error {
	if err := ru.enter(ctx, store.StateExtracting); err != nil {
		return err
	}
	ru.log(ctx, levelInfo, "Extract started.")
	// A partial _unpack of an earlier run is never reused.
	if err := ru.root.RemoveAll(UnpackDir); err != nil {
		return fail(nil, reasonExtract, UnpackDir, fmt.Sprintf("cannot remove the old folder: %v", err))
	}
	if !ru.postProcess {
		ru.log(ctx, levelInfo, "Post-processing is off for this category, so nothing is extracted.")
		return nil
	}
	files, _, err := ru.topLevel()
	if err != nil {
		return fail(nil, reasonExtract, ru.j.Name, err.Error())
	}
	u := &unpacker{ratioCap: ratioCap(ru.j.SizeBytes), warnedSkipped: map[string]bool{}, failedNested: map[string]bool{}}
	sets, skipped, err := FindArchives(ru.root, files)
	if err != nil {
		return fail(nil, reasonExtract, ru.j.Name, err.Error())
	}
	ru.warnSkipped(ctx, u, skipped)
	ru.warnOrphans(ctx, u, files)
	if len(sets) == 0 {
		ru.log(ctx, levelInfo, "Nothing to extract.")
		return nil
	}
	for _, s := range sets {
		if err := ru.checkArchiveTool(s); err != nil {
			return err
		}
	}
	ru.log(ctx, levelInfo, fmt.Sprintf("Found %d archive sets.", len(sets)))
	if err := ru.root.Mkdir(UnpackDir, unpackDirMode); err != nil {
		return fail(nil, reasonExtract, UnpackDir, fmt.Sprintf("cannot create the folder: %v", err))
	}
	for i, s := range sets {
		if err := ru.extractInto(ctx, u, s); err != nil {
			return err
		}
		ru.r.Progress(ru.j.ID, float64(i+1)/float64(len(sets)))
	}

	// Nested archives: the outer sets are level 1 (docs/postproc.md,
	// "Security", nesting).
	for level := 2; ; level++ {
		nested, err := ru.nestedSets(ctx, u)
		if err != nil {
			return err
		}
		if len(nested) == 0 {
			break
		}
		if level > MaxNesting {
			names := make([]string, len(nested))
			for i, s := range nested {
				names[i] = strings.TrimPrefix(s.First, UnpackDir+"/")
			}
			ru.log(ctx, levelWarn, fmt.Sprintf("Archives nested deeper than %d levels were left as files: %s.", MaxNesting, strings.Join(names, ", ")))
			break
		}
		for _, s := range nested {
			if err := ru.extractNested(ctx, u, s); err != nil {
				return err
			}
		}
	}
	ru.log(ctx, levelInfo, fmt.Sprintf("Extract finished: %d entries, %d bytes.", u.entries, u.used))
	return nil
}

// ratioCap is MaxUnpackRatio × size without overflow.
func ratioCap(size int64) int64 {
	if size <= 0 {
		return 0
	}
	if size > math.MaxInt64/MaxUnpackRatio {
		return math.MaxInt64
	}
	return size * MaxUnpackRatio
}

// warnSkipped logs the archive names without archive magic, once each.
func (ru *run) warnSkipped(ctx context.Context, u *unpacker, skipped []string) {
	for _, s := range skipped {
		if u.warnedSkipped[s] {
			continue
		}
		u.warnedSkipped[s] = true
		ru.log(ctx, levelWarn, fmt.Sprintf("%s has an archive name but is not an archive; it was left as it is.", strings.TrimPrefix(s, UnpackDir+"/")))
	}
}

// warnOrphans logs each group of volumes among names that has no
// recognised first volume, once per group.
func (ru *run) warnOrphans(ctx context.Context, u *unpacker, names []string) {
	for _, vols := range orphanVolumes(names) {
		if u.warnedSkipped[vols[0]] {
			continue
		}
		u.warnedSkipped[vols[0]] = true
		if len(vols) == 1 {
			ru.log(ctx, levelWarn, fmt.Sprintf("%s looks like a volume of an archive whose first volume is missing; it was left as it is.", displayName(vols[0])))
			continue
		}
		ru.log(ctx, levelWarn, fmt.Sprintf("%s and %d more files look like volumes of an archive whose first volume is missing; they were left as they are.", displayName(vols[0]), len(vols)-1))
	}
}

// checkArchiveTool fails when the tool of set is not installed.
func (ru *run) checkArchiveTool(s ArchiveSet) error {
	if _, ok := ru.p.deps.Tools.Path(toolOf(s)); !ok {
		return toolFailure(s)
	}
	return nil
}

// toolFailure is the failure of a set whose tool is not installed.
func toolFailure(s ArchiveSet) error {
	if s.Format == FormatRar {
		return fail(nil, reasonArchiveTool, "rar", "unrar")
	}
	return fail(nil, reasonArchiveTool, "7z or zip", "7z")
}

// limit returns the byte limit of the next Extract call and whether the
// free disk space set it.
func (ru *run) limit(ctx context.Context, u *unpacker) (int64, bool) {
	limit := u.ratioCap - u.used
	free, err := ru.p.freeSpace(ru.j.Dir)
	if err != nil {
		// Safe to go on: the ratio cap still bounds the extraction.
		ru.p.deps.Logger.WarnContext(ctx, "read free disk space", "job", ru.j.ID, "err", err)
		return limit, false
	}
	if free < limit {
		return free, true
	}
	return limit, false
}

// extractSet extracts one set into dest (an absolute, empty folder in
// _unpack) and checks _unpack afterwards.
func (ru *run) extractSet(ctx context.Context, u *unpacker, s ArchiveSet, dest string) error {
	limit, byDisk := ru.limit(ctx, u)
	if limit <= 0 {
		return ru.tooLarge(byDisk, nil)
	}
	bin, _ := ru.p.deps.Tools.Path(toolOf(s))
	arg := s
	arg.First = argName(s.First)
	// An error here comes back from Extract too, as its failure.
	if args, err := extractCommand(arg, ru.j.Dir, dest, ru.j.Password); err == nil {
		ru.log(ctx, levelInfo, strings.Join(maskPassword(append([]string{filepath.Base(bin)}, args...)), " "))
	}
	res, err := ru.p.deps.Tools.Extract(ctx, ru.j.Dir, arg, dest, ru.j.Password, limit)
	ru.logOutput(ctx, string(toolOf(s)), res.Output)
	if err != nil {
		switch {
		case ctx.Err() != nil:
			return errStopped
		case errors.Is(err, ErrUnpackTooLarge):
			return ru.tooLarge(byDisk, res.Output)
		case errors.Is(err, ErrPasswordRequired):
			if ru.j.Password == "" {
				return fail(res.Output, reasonPassword)
			}
			return fail(res.Output, reasonWrongPassword)
		case errors.Is(err, ErrToolMissing):
			return toolFailure(s)
		}
		why := lastLine(res.Output)
		if why == "" {
			why = err.Error()
		}
		return fail(res.Output, reasonExtract, displayName(s.First), why)
	}
	if res.Code == 1 {
		ru.log(ctx, levelWarn, fmt.Sprintf("%s finished %s with a warning (exit code 1).", toolOf(s), displayName(s.First)))
	}
	return ru.checkUnpack(ctx, u)
}

// tooLarge is the failure of a set beyond the cap.
func (ru *run) tooLarge(byDisk bool, output []byte) error {
	if byDisk {
		return fail(output, reasonNoSpace)
	}
	return fail(output, reasonTooLarge)
}

// checkUnpack runs checkTree on _unpack, logs what it removed and
// updates the counts.
func (ru *run) checkUnpack(ctx context.Context, u *unpacker) error {
	removed, entries, size, err := checkTree(ctx, ru.root, UnpackDir)
	for i, rm := range removed {
		if i == maxRemovedLines {
			ru.log(ctx, levelWarn, fmt.Sprintf("Removed %d more links or special files from the archive.", len(removed)-i))
			break
		}
		ru.log(ctx, levelWarn, fmt.Sprintf("Removed %s %s from the archive.", rm.Why, rm.Path))
	}
	switch {
	case ctx.Err() != nil:
		return errStopped
	case errors.Is(err, ErrUnpackTooLarge):
		return ru.tooLarge(false, nil)
	case err != nil:
		return fail(nil, reasonExtract, UnpackDir, err.Error())
	}
	u.entries, u.used = entries, size
	if size > u.ratioCap {
		return ru.tooLarge(false, nil)
	}
	return nil
}

// nestedSets finds the archive sets in _unpack.
func (ru *run) nestedSets(ctx context.Context, u *unpacker) ([]ArchiveSet, error) {
	var names []string
	err := fs.WalkDir(ru.root.FS(), UnpackDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		if d.Type().IsRegular() {
			names = append(names, p)
		}
		return nil
	})
	if ctx.Err() != nil {
		return nil, errStopped
	}
	if err != nil {
		return nil, fail(nil, reasonExtract, UnpackDir, err.Error())
	}
	sets, skipped, err := FindArchives(ru.root, names)
	if err != nil {
		return nil, fail(nil, reasonExtract, UnpackDir, err.Error())
	}
	ru.warnSkipped(ctx, u, skipped)
	ru.warnOrphans(ctx, u, names)
	return slices.DeleteFunc(sets, func(s ArchiveSet) bool { return u.failedNested[s.First] }), nil
}

// extractInto extracts an outer set into a fresh folder in _unpack and
// moves the contents up into _unpack. Every set gets
// its own folder because Extract counts everything in its destination
// against the limit, which is what is left of the cap.
func (ru *run) extractInto(ctx context.Context, u *unpacker, s ArchiveSet) error {
	tmp, err := ru.mkdirFresh(UnpackDir)
	if err != nil {
		return fail(nil, reasonExtract, displayName(s.First), err.Error())
	}
	if err := ru.extractSet(ctx, u, s, filepath.Join(ru.j.Dir, filepath.FromSlash(tmp))); err != nil {
		return err
	}
	return ru.moveUp(s, tmp, UnpackDir, false)
}

// extractNested extracts a nested set next to itself. A set that fails
// (a broken archive, a wrong password, a missing tool, beyond the ratio
// cap) is left as a file with a warning, its partial output is removed
// and the run goes on; only a stop, a full disk and errors of our own
// file operations end the run.
func (ru *run) extractNested(ctx context.Context, u *unpacker, s ArchiveSet) error {
	if err := ru.checkArchiveTool(s); err != nil {
		return ru.leaveNested(ctx, u, s, err)
	}
	parent := path.Dir(s.First)
	tmp, err := ru.mkdirFresh(parent)
	if err != nil {
		return fail(nil, reasonExtract, displayName(s.First), err.Error())
	}
	if err := ru.extractSet(ctx, u, s, filepath.Join(ru.j.Dir, filepath.FromSlash(tmp))); err != nil {
		var f *failureError
		if !errors.As(err, &f) || f.reason == reasonNoSpace {
			return err
		}
		if rerr := ru.root.RemoveAll(tmp); rerr != nil {
			return fail(nil, reasonExtract, displayName(s.First), fmt.Sprintf("cannot remove the partial output: %v", rerr))
		}
		// The counts may include the removed output: count again.
		if cerr := ru.checkUnpack(ctx, u); cerr != nil {
			return cerr
		}
		return ru.leaveNested(ctx, u, s, err)
	}
	return ru.moveUp(s, tmp, parent, true)
}

// leaveNested records that the nested set s failed with err and is left
// as a file, and logs a warning.
func (ru *run) leaveNested(ctx context.Context, u *unpacker, s ArchiveSet, err error) error {
	u.failedNested[s.First] = true
	ru.log(ctx, levelWarn, fmt.Sprintf("The nested archive %s was left as it is: %s",
		displayName(s.First), strings.TrimSuffix(err.Error(), ".")+"."))
	return nil
}

// moveUp moves the entries of tmp, where set s was extracted, up into
// parent and removes tmp; with deleteVolumes it deletes the set first.
func (ru *run) moveUp(s ArchiveSet, tmp, parent string, deleteVolumes bool) error {
	if deleteVolumes {
		for _, v := range s.Volumes {
			if err := ru.root.Remove(v); err != nil {
				return fail(nil, reasonExtract, displayName(s.First), fmt.Sprintf("cannot delete the archive: %v", err))
			}
		}
	}
	d, err := ru.root.Open(tmp)
	if err != nil {
		return fail(nil, reasonExtract, displayName(s.First), err.Error())
	}
	entries, err := d.ReadDir(-1)
	_ = d.Close()
	if err != nil {
		return fail(nil, reasonExtract, displayName(s.First), err.Error())
	}
	for _, e := range entries {
		if err := ru.renameFree(path.Join(tmp, e.Name()), path.Join(parent, e.Name())); err != nil {
			return fail(nil, reasonExtract, displayName(s.First), err.Error())
		}
	}
	if err := ru.root.Remove(tmp); err != nil {
		return fail(nil, reasonExtract, displayName(s.First), err.Error())
	}
	return nil
}

// mkdirFresh creates a new folder in parent (inside the root) and
// returns its path.
func (ru *run) mkdirFresh(parent string) (string, error) {
	for n := 0; n < maxSuffix; n++ {
		p := path.Join(parent, fmt.Sprintf(".nested-%d", n))
		err := ru.root.Mkdir(p, unpackDirMode)
		if err == nil {
			return p, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return "", fmt.Errorf("create %s: %w", p, err)
		}
	}
	return "", fmt.Errorf("create a folder in %s: all names are taken", parent)
}

// renameFree renames from to to inside the root, adding ".N" before the
// extension when to is taken.
func (ru *run) renameFree(from, to string) error {
	dir, base := path.Split(to)
	for n := 1; n <= maxSuffix; n++ {
		cand := to
		if n > 1 {
			cand = path.Join(dir, numbered(base, n, true))
		}
		if info, err := ru.root.Lstat(cand); err == nil {
			// Folders of the same name from several archives are merged,
			// as one extraction into a shared folder would.
			// Never into a folder that holds from (an archive folder
			// named like the temporary folder it was extracted into);
			// such a folder gets the next ".N" name instead.
			inside := strings.HasPrefix(from, cand+"/")
			if src, serr := ru.root.Lstat(from); n == 1 && !inside && serr == nil && src.IsDir() && info.IsDir() {
				return ru.mergeDir(from, cand)
			}
			continue
		} else if !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("move %s: %w", from, err)
		}
		if err := ru.root.Rename(from, cand); err != nil {
			return fmt.Errorf("move %s: %w", from, err)
		}
		return nil
	}
	return fmt.Errorf("move %s: all names up to .%d are taken", from, maxSuffix)
}

// mergeDir moves the entries of the folder from into the folder to and
// removes from.
func (ru *run) mergeDir(from, to string) error {
	d, err := ru.root.Open(from)
	if err != nil {
		return fmt.Errorf("move %s: %w", from, err)
	}
	entries, err := d.ReadDir(-1)
	_ = d.Close()
	if err != nil {
		return fmt.Errorf("move %s: %w", from, err)
	}
	for _, e := range entries {
		if err := ru.renameFree(path.Join(from, e.Name()), path.Join(to, e.Name())); err != nil {
			return err
		}
	}
	if err := ru.root.Remove(from); err != nil {
		return fmt.Errorf("move %s: %w", from, err)
	}
	return nil
}

// toolOf returns the tool that extracts s.
func toolOf(s ArchiveSet) ToolName {
	if s.Format == FormatRar {
		return ToolUnrar
	}
	return ToolSevenZip
}

// displayName is an archive path as the user knows it: without the
// _unpack prefix.
func displayName(p string) string {
	return strings.TrimPrefix(p, UnpackDir+"/")
}

// lastLine returns the last non-empty line of a tool's output, cleaned
// up for a failure reason.
func lastLine(out []byte) string {
	lines := strings.Split(strings.ToValidUTF8(string(out), "�"), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		l := strings.TrimSpace(strings.Map(func(r rune) rune {
			if r < ' ' && r != '\t' {
				return -1
			}
			return r
		}, lines[i]))
		if l == "" {
			continue
		}
		if len(l) > maxReasonLine {
			cut := maxReasonLine
			for cut > 0 && !utf8.RuneStart(l[cut]) {
				cut--
			}
			l = l[:cut] + "…"
		}
		return l
	}
	return ""
}

// clean runs the cleaning stage and returns the destination.
func (ru *run) clean(ctx context.Context) (string, error) {
	if err := ru.enter(ctx, store.StateCleaning); err != nil {
		return "", err
	}
	ru.log(ctx, levelInfo, "Cleaning started.")
	dest, err := ru.claimDestination(ctx)
	if err != nil {
		return "", err
	}
	if ru.root != nil {
		err := ru.moveContent(ctx, dest)
		// Also after a failed or stopped move: a job that is deleted
		// then must not leave the staging folder behind.
		if rmErr := removePartials(dest); rmErr != nil {
			// Safe to go on: only partial copies are in it, and a resumed
			// cleaning tries again.
			ru.p.deps.Logger.WarnContext(ctx, "remove the staging folder", "job", ru.j.ID, "err", rmErr)
		}
		if err != nil {
			return "", err
		}
		if err := ru.removeJobDir(); err != nil {
			// Safe to go on: everything is at the destination; only
			// files that are not needed stay in the incomplete folder.
			ru.log(ctx, levelWarn, fmt.Sprintf("The download folder could not be deleted: %v", err))
		}
	}
	ru.log(ctx, levelInfo, "Moved to "+dest)
	ru.r.Progress(ru.j.ID, 1)
	return dest, nil
}

// claimDestination returns the destination of the job: the stored one
// of a resumed cleaning, else a new folder that is saved before
// anything moves.
func (ru *run) claimDestination(ctx context.Context) (string, error) {
	if ru.j.OutputPath != "" {
		if err := os.MkdirAll(ru.j.OutputPath, completedDirMode); err != nil {
			return "", fail(nil, reasonMove, ru.j.OutputPath, err)
		}
		// A copy to another file system that a crash interrupted.
		if err := removePartials(ru.j.OutputPath); err != nil {
			return "", fail(nil, reasonMove, ru.j.OutputPath, err)
		}
		return ru.j.OutputPath, nil
	}
	want, err := destination(ru.j.CompletedDir, ru.folder, ru.j.Name)
	if err != nil {
		return "", fail(nil, reasonMove, ru.j.CompletedDir, err)
	}
	dest, err := claimDest(want)
	if err != nil {
		return "", fail(nil, reasonMove, want, err)
	}
	if err := ru.p.deps.Store.SetOutputPath(ctx, ru.j.ID, dest); err != nil {
		// Without the saved path a restart would claim another folder:
		// give this one back and let the engine run cleaning again.
		ru.p.deps.Logger.ErrorContext(ctx, "save output path", "job", ru.j.ID, "err", err)
		if rmErr := os.Remove(dest); rmErr != nil {
			ru.p.deps.Logger.WarnContext(ctx, "remove unused destination", "job", ru.j.ID, "path", dest, "err", rmErr)
		}
		return "", errStopped
	}
	return dest, nil
}

// moveContent moves everything that is not junk to dest: the entries of
// _unpack first, then the other top-level entries.
func (ru *run) moveContent(ctx context.Context, dest string) error {
	_, all, err := ru.topLevel()
	if err != nil {
		return fail(nil, reasonMove, dest, err)
	}
	junk, err := ru.junk(ctx, all)
	if err != nil {
		return fail(nil, reasonMove, dest, err)
	}
	var srcs []string
	if slices.Contains(all, UnpackDir) {
		d, err := ru.root.Open(UnpackDir)
		if err != nil {
			return fail(nil, reasonMove, dest, err)
		}
		entries, err := d.ReadDir(-1)
		_ = d.Close()
		if err != nil {
			return fail(nil, reasonMove, dest, err)
		}
		for _, e := range entries {
			srcs = append(srcs, filepath.Join(UnpackDir, e.Name()))
		}
		slices.Sort(srcs)
	}
	for _, n := range all {
		if n != UnpackDir && !junk[n] {
			srcs = append(srcs, n)
		}
	}
	for i, src := range srcs {
		if ru.j.OutputPath != "" {
			done, err := ru.alreadyMoved(ctx, src, filepath.Join(dest, filepath.Base(src)))
			if ctx.Err() != nil {
				return errStopped
			}
			if err != nil {
				return fail(nil, reasonMove, dest, err)
			}
			if done {
				continue
			}
		}
		if err := moveEntry(ctx, filepath.Join(ru.j.Dir, src), filepath.Join(dest, filepath.Base(src))); err != nil {
			if ctx.Err() != nil {
				return errStopped
			}
			return fail(nil, reasonMove, dest, err)
		}
		ru.r.Progress(ru.j.ID, float64(i+1)/float64(len(srcs)))
	}
	return nil
}

// alreadyMoved handles a file that a crashed cleaning had copied to dst
// but not yet removed from the job directory: a regular file at dst with
// the same bytes is the finished copy (copies are renamed into place
// only when complete), so the source is removed instead of copied again.
// A different file of that name keeps both (moveEntry adds ".N").
func (ru *run) alreadyMoved(ctx context.Context, src, dst string) (bool, error) {
	si, err := ru.root.Lstat(src)
	if err != nil {
		return false, fmt.Errorf("check %s: %w", src, err)
	}
	di, err := os.Lstat(dst)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("check %s: %w", dst, err)
	}
	if !si.Mode().IsRegular() || !di.Mode().IsRegular() || si.Size() != di.Size() {
		return false, nil
	}
	same, err := ru.sameBytes(ctx, src, dst)
	if err != nil || !same {
		return false, err
	}
	if err := ru.root.Remove(src); err != nil {
		return false, fmt.Errorf("remove %s, which was moved already: %w", src, err)
	}
	return true, nil
}

// sameBytes compares the file src in the job directory with the file
// dst, checking ctx between blocks.
func (ru *run) sameBytes(ctx context.Context, src, dst string) (bool, error) {
	a, err := ru.root.Open(src)
	if err != nil {
		return false, fmt.Errorf("open %s: %w", src, err)
	}
	defer func() { _ = a.Close() }()
	b, err := os.Open(dst) //nolint:gosec // dst is in the job's own destination folder
	if err != nil {
		return false, fmt.Errorf("open %s: %w", dst, err)
	}
	defer func() { _ = b.Close() }()
	bufA, bufB := make([]byte, copyBlock), make([]byte, copyBlock)
	for {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		na, errA := io.ReadFull(a, bufA)
		nb, errB := io.ReadFull(b, bufB)
		if !bytes.Equal(bufA[:na], bufB[:nb]) {
			return false, nil
		}
		endA := errors.Is(errA, io.EOF) || errors.Is(errA, io.ErrUnexpectedEOF)
		endB := errors.Is(errB, io.EOF) || errors.Is(errB, io.ErrUnexpectedEOF)
		switch {
		case errA != nil && !endA:
			return false, fmt.Errorf("read %s: %w", src, errA)
		case errB != nil && !endB:
			return false, fmt.Errorf("read %s: %w", dst, errB)
		case endA || endB:
			return endA && endB, nil
		}
	}
}

// junk returns the top-level names that are not moved: par2 backups
// always; par2 files and the volumes of extracted sets when
// post-processing and cleanup are on (docs/postproc.md, "Cleanup and
// move").
func (ru *run) junk(ctx context.Context, all []string) (map[string]bool, error) {
	junk := map[string]bool{}
	junk[copiesFile] = true
	for _, b := range ru.backups {
		junk[b] = true
	}
	for _, m := range ru.matched {
		junk[m] = true
	}
	// A resumed cleaning runs no par2: the damaged copies the repair
	// recorded are junk while they are unchanged.
	for _, c := range ru.readCopies(ctx).Junk {
		if ru.unchanged(c) {
			junk[c.Name] = true
		}
	}
	// A cleaning resumed after a restart does not know the backups of
	// the repair: a "<name>.N" next to a file of the NZB that is not
	// itself one is a backup.
	nzbNames := make(map[string]bool, len(ru.j.Files))
	nzbPar2 := map[string]bool{}
	for _, f := range ru.j.Files {
		nzbNames[f.Name] = true
		if f.Kind == nzb.KindPar2Index || f.Kind == nzb.KindPar2Volume {
			// An obfuscated par2 file has no .par2 name.
			nzbPar2[f.Name] = true
		}
	}
	for _, n := range all {
		if m := backupSuffix.FindStringSubmatch(n); m != nil && nzbNames[m[1]] && !nzbNames[n] {
			if _, isVolume := classify(n); !isVolume {
				junk[n] = true
			}
		}
	}
	if !ru.postProcess || !ru.cleanup {
		return junk, nil
	}
	var files []string
	for _, n := range all {
		if isPar2(n) || nzbPar2[n] {
			junk[n] = true
		}
		info, err := ru.root.Lstat(n)
		if err != nil {
			return nil, fmt.Errorf("check %s: %w", n, err)
		}
		if info.Mode().IsRegular() {
			files = append(files, n)
		}
	}
	if !slices.Contains(all, UnpackDir) {
		return junk, nil
	}
	sets, _, err := FindArchives(ru.root, files)
	if err != nil {
		return nil, err
	}
	for _, s := range sets {
		for _, v := range s.Volumes {
			junk[v] = true
		}
	}
	return junk, nil
}

// removeJobDir deletes what is left in the job directory: the junk,
// the first volumes of archive sets after the other volumes, and _unpack
// last, so a cleaning resumed after a crash still finds the extracted
// sets and tells their volumes from content; then the folder itself.
func (ru *run) removeJobDir() error {
	_, all, err := ru.topLevel()
	if err != nil {
		return err
	}
	var firsts []string
	for _, n := range all {
		if n == UnpackDir {
			continue
		}
		if v, ok := classify(n); ok && v.first {
			firsts = append(firsts, n)
			continue
		}
		if err := ru.root.RemoveAll(n); err != nil {
			return fmt.Errorf("remove %s: %w", n, err)
		}
	}
	for _, n := range firsts {
		if err := ru.root.RemoveAll(n); err != nil {
			return fmt.Errorf("remove %s: %w", n, err)
		}
	}
	if err := ru.root.RemoveAll(UnpackDir); err != nil {
		return fmt.Errorf("remove %s: %w", UnpackDir, err)
	}
	if err := os.Remove(ru.j.Dir); err != nil {
		return fmt.Errorf("remove %s: %w", ru.j.Dir, err)
	}
	return nil
}
