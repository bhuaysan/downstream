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
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"downstream/internal/nzb"
	"downstream/internal/store"
)

// Tests of Processor.Process (docs/postproc.md and the contract on
// Process in postproc.go). The par2, unrar and 7z tools are the real ones
// where a case needs real output (they skip when a tool is missing) and
// small shell scripts where a case needs an exact exit code or a tool that
// hangs. Nothing here touches the network.

const (
	stVerify  = store.StateVerifying
	stRepair  = store.StateRepairing
	stExtract = store.StateExtracting
	stClean   = store.StateCleaning

	// secretPassword is a job password that must never show up in a log
	// line, a reason or the failure output.
	secretPassword = "S3cr3t-Pa55"

	// missingToolPath is a configured tool path that does not exist:
	// Discover reports the tool as missing and never falls back to PATH.
	missingToolPath = "/nonexistent/downstream-test-tool"
)

// ---- fakes ---------------------------------------------------------------

var errFake = errors.New("fake failure")

type stageCall struct {
	jobID string
	stage store.JobState
}

type progressCall struct {
	jobID    string
	fraction float64
}

// fakeReporter records the stages Process enters and can fail on demand.
type fakeReporter struct {
	mu       sync.Mutex
	calls    []stageCall
	progress []progressCall
	// failAt is the 1-based number of the Stage call that returns errFake,
	// 0 = never.
	failAt int
	// failStage is the stage whose Stage call returns errFake, "" = none.
	failStage store.JobState
}

func (r *fakeReporter) Stage(_ context.Context, jobID string, stage store.JobState) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, stageCall{jobID, stage})
	if r.failAt == len(r.calls) || (r.failStage != "" && r.failStage == stage) {
		return errFake
	}
	return nil
}

func (r *fakeReporter) Progress(jobID string, fraction float64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.progress = append(r.progress, progressCall{jobID, fraction})
}

func (r *fakeReporter) stages() []store.JobState {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]store.JobState, len(r.calls))
	for i, c := range r.calls {
		out[i] = c.stage
	}
	return out
}

type loggedLine struct {
	jobID string
	entry store.LogEntry
}

// fakeStore is an in-memory Store. Every method can be made to fail.
type fakeStore struct {
	mu          sync.Mutex
	logs        []loggedLine
	categories  map[string]store.Category // by lower-case name
	cleanup     bool
	outputPaths []string
	categoryReq []string

	errCategory error
	errCleanup  error
	errAppend   error
	errOutput   error
	// onSetOutputPath runs inside SetOutputPath, before it returns.
	onSetOutputPath func(path string)
}

func (s *fakeStore) AppendLog(_ context.Context, jobID string, e store.LogEntry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.errAppend != nil {
		return s.errAppend
	}
	s.logs = append(s.logs, loggedLine{jobID, e})
	return nil
}

func (s *fakeStore) CategoryByName(_ context.Context, name string) (store.Category, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.categoryReq = append(s.categoryReq, name)
	if s.errCategory != nil {
		return store.Category{}, s.errCategory
	}
	c, ok := s.categories[strings.ToLower(name)]
	if !ok {
		return store.Category{}, fmt.Errorf("category %q: %w", name, store.ErrNotFound)
	}
	return c, nil
}

func (s *fakeStore) CleanupAfterSuccess(context.Context) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.errCleanup != nil {
		return false, s.errCleanup
	}
	return s.cleanup, nil
}

func (s *fakeStore) SetOutputPath(_ context.Context, _, path string) error {
	s.mu.Lock()
	hook, err := s.onSetOutputPath, s.errOutput
	if err == nil {
		s.outputPaths = append(s.outputPaths, path)
	}
	s.mu.Unlock()
	if hook != nil {
		hook(path)
	}
	return err
}

func (s *fakeStore) paths() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.outputPaths)
}

// lines returns the messages of the log lines of a stage and level; ""
// matches any.
func (s *fakeStore) lines(stage store.JobState, level string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, l := range s.logs {
		if (stage == "" || l.entry.Stage == stage) && (level == "" || l.entry.Level == level) {
			out = append(out, l.entry.Message)
		}
	}
	return out
}

func (s *fakeStore) dump() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var b strings.Builder
	for _, l := range s.logs {
		fmt.Fprintf(&b, "  [%s] %-5s %s\n", l.entry.Stage, l.entry.Level, l.entry.Message)
	}
	return b.String()
}

// ---- the environment of one job ------------------------------------------

type procEnv struct {
	t     *testing.T
	job   Job
	rep   *fakeReporter
	st    *fakeStore
	tools *Tools
	// folder is the folder of the job's category.
	folder string
	// free replaces the free-space lookup when set.
	free func(dir string) (int64, error)
}

// newProcEnv returns a job in an empty job directory that starts at
// verifying, in the Default category (folder "", post-processing on), with
// CleanupAfterSuccess on.
func newProcEnv(t *testing.T, tools *Tools) *procEnv {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "job-1")
	mustMkdir(t, dir)
	e := &procEnv{
		t:     t,
		rep:   &fakeReporter{},
		tools: tools,
		st: &fakeStore{
			categories: map[string]store.Category{
				"default": {ID: "c0", Name: "Default", PostProcess: true, IsDefault: true},
			},
			cleanup: true,
		},
		job: Job{
			ID:           "job-1",
			Name:         "Some.Release",
			Dir:          dir,
			CompletedDir: t.TempDir(),
			Category:     "Default",
			Start:        store.StateVerifying,
		},
	}
	return e
}

// category registers a category and makes it the job's.
func (e *procEnv) category(name, folder string, postProcess bool) {
	e.st.categories[strings.ToLower(name)] = store.Category{ID: "c-" + name, Name: name, Folder: folder, PostProcess: postProcess}
	e.job.Category = name
	e.folder = folder
}

// add writes a top-level file of the job and lists it in Job.Files.
func (e *procEnv) add(name string, data []byte) {
	e.t.Helper()
	writeTestFile(e.t, filepath.Join(e.job.Dir, name), data)
	e.job.Files = append(e.job.Files, File{Name: name, Kind: nzb.Classify(name)})
	e.job.SizeBytes += int64(len(data))
}

// addHeldBack lists a par2 volume that was never downloaded.
func (e *procEnv) addHeldBack(name string, blocks int) {
	e.job.Files = append(e.job.Files, File{Name: name, Kind: nzb.Classify(name), HeldBack: true})
	e.job.HeldBackBlocks += blocks
}

// scan sets Files and SizeBytes from the regular files in the job
// directory (for files that tools wrote there), keeping held-back entries.
func (e *procEnv) scan() {
	e.t.Helper()
	entries, err := os.ReadDir(e.job.Dir)
	if err != nil {
		e.t.Fatal(err)
	}
	var files []File
	for _, f := range e.job.Files {
		if f.HeldBack {
			files = append(files, f)
		}
	}
	e.job.SizeBytes = 0
	for _, en := range entries {
		if !en.Type().IsRegular() {
			continue
		}
		info, err := en.Info()
		if err != nil {
			e.t.Fatal(err)
		}
		files = append(files, File{Name: en.Name(), Kind: nzb.Classify(en.Name())})
		e.job.SizeBytes += info.Size()
	}
	e.job.Files = files
}

// dest is the destination of a job without a name clash.
func (e *procEnv) dest() string {
	return filepath.Join(e.job.CompletedDir, e.folder, nzb.SanitizeFileName(e.job.Name))
}

func (e *procEnv) process() Outcome {
	e.t.Helper()
	ctx, cancel := context.WithTimeout(e.t.Context(), 2*time.Minute)
	defer cancel()
	return e.processCtx(ctx)
}

func (e *procEnv) processCtx(ctx context.Context) Outcome {
	p := New(Deps{Store: e.st, Tools: e.tools})
	if e.free != nil {
		p.freeSpace = e.free
	}
	return p.Process(ctx, e.job, e.rep)
}

// before returns the regular files of the job directory.
func (e *procEnv) before() map[string][]byte { return treeFiles(e.t, e.job.Dir) }

// ---- assertions ----------------------------------------------------------

func (e *procEnv) wantStages(t *testing.T, want ...store.JobState) {
	t.Helper()
	got := e.rep.stages()
	if !slices.Equal(got, want) {
		t.Errorf("stages = %v, want %v\nlog:\n%s", got, want, e.st.dump())
	}
	e.rep.mu.Lock()
	defer e.rep.mu.Unlock()
	for _, c := range e.rep.calls {
		if c.jobID != e.job.ID {
			t.Errorf("Stage(%q, %s): job id = %q, want %q", c.jobID, c.stage, c.jobID, e.job.ID)
		}
	}
}

func (e *procEnv) wantLog(t *testing.T, stage store.JobState, level, substr string) {
	t.Helper()
	for _, m := range e.st.lines(stage, level) {
		if strings.Contains(m, substr) {
			return
		}
	}
	t.Errorf("no %q log line in stage %q containing %q\nlog:\n%s", level, stage, substr, e.st.dump())
}

func (e *procEnv) wantNoLog(t *testing.T, stage store.JobState, level, substr string) {
	t.Helper()
	for _, m := range e.st.lines(stage, level) {
		if strings.Contains(m, substr) {
			t.Errorf("unexpected %q log line in stage %q: %s", level, stage, m)
		}
	}
}

// wantLogsWellFormed checks what every log line has: a valid level, a
// message, a time (the store saves LogEntry.At as given) and a stage.
func (e *procEnv) wantLogsWellFormed(t *testing.T) {
	t.Helper()
	e.st.mu.Lock()
	defer e.st.mu.Unlock()
	for _, l := range e.st.logs {
		if l.jobID != e.job.ID {
			t.Errorf("log line %q: job id = %q, want %q", l.entry.Message, l.jobID, e.job.ID)
		}
		switch l.entry.Level {
		case "info", "warn", "error":
		default:
			t.Errorf("log line %q: level = %q, want info, warn or error", l.entry.Message, l.entry.Level)
		}
		switch l.entry.Stage {
		case stVerify, stRepair, stExtract, stClean, "":
		default:
			t.Errorf("log line %q: stage = %q", l.entry.Message, l.entry.Stage)
		}
		if l.entry.Message == "" {
			t.Errorf("empty log message at level %s in stage %s", l.entry.Level, l.entry.Stage)
		}
		if l.entry.At.IsZero() {
			t.Errorf("log line %q has no time", l.entry.Message)
		}
	}
}

func (e *procEnv) wantProgressValid(t *testing.T) {
	t.Helper()
	e.rep.mu.Lock()
	defer e.rep.mu.Unlock()
	for _, p := range e.rep.progress {
		if p.jobID != e.job.ID || p.fraction < 0 || p.fraction > 1 {
			t.Errorf("Progress(%q, %v): want job %q and a fraction in [0, 1]", p.jobID, p.fraction, e.job.ID)
		}
	}
}

// wantCompleted checks a completed outcome, the saved destination, that the
// job directory is gone and the log.
func (e *procEnv) wantCompleted(t *testing.T, out Outcome, dest string) {
	t.Helper()
	if want := (Outcome{Status: store.StateCompleted, OutputPath: dest}); out != want {
		t.Fatalf("Outcome = %+v, want %+v\nlog:\n%s", out, want, e.st.dump())
	}
	if fileExists(e.job.Dir) {
		t.Errorf("job directory %s still exists after a completed job", e.job.Dir)
	}
	paths := e.st.paths()
	if e.job.OutputPath == "" {
		if !slices.Equal(paths, []string{dest}) {
			t.Errorf("SetOutputPath calls = %q, want exactly [%q]", paths, dest)
		}
	} else if len(paths) != 0 {
		t.Errorf("SetOutputPath calls = %q, want none (the stored path is reused)", paths)
	}
	e.wantLog(t, stClean, "info", "Moved to "+dest)
	e.wantNoLog(t, "", "error", "")
	e.wantLogsWellFormed(t)
	e.wantProgressValid(t)
}

// wantFailed checks a failed outcome with its exact reason and the error
// log line in the failed stage (contract: "A failure writes the reason as
// an error line in the failed stage").
func (e *procEnv) wantFailed(t *testing.T, out Outcome, stage store.JobState, reason string) {
	t.Helper()
	e.wantFailedStage(t, out, stage)
	if out.FailureReason != reason {
		t.Errorf("FailureReason = %q, want %q", out.FailureReason, reason)
	}
	e.wantLog(t, stage, "error", reason)
}

// wantFailedStage is wantFailed without the exact reason: it needs a
// non-empty reason that was logged as an error in the stage.
func (e *procEnv) wantFailedStage(t *testing.T, out Outcome, stage store.JobState) {
	t.Helper()
	if out.Status != store.StateFailed || out.FailedStage != stage {
		t.Fatalf("Outcome = %+v, want a failed job in stage %s\nlog:\n%s", out, stage, e.st.dump())
	}
	if out.FailureReason == "" {
		t.Errorf("FailureReason is empty")
	} else {
		e.wantLog(t, stage, "error", out.FailureReason)
	}
	if out.NeedBlocks != 0 || out.OutputPath != "" {
		t.Errorf("Outcome = %+v: a failed job has no NeedBlocks and no OutputPath", out)
	}
	if len(out.FailureOutput) > MaxOutput {
		t.Errorf("FailureOutput is %d bytes, want at most %d", len(out.FailureOutput), MaxOutput)
	}
	if !fileExists(e.job.Dir) {
		t.Errorf("job directory %s is gone after a failed job; the files must stay for a retry", e.job.Dir)
	}
	if stage != stClean {
		e.wantNothingMoved(t)
		if fileExists(filepath.Join(e.job.Dir, UnpackDir)) {
			t.Errorf("%s was left behind by a job that failed in %s", UnpackDir, stage)
		}
	}
	e.wantLogsWellFormed(t)
}

// wantNothingMoved checks that no destination was claimed.
func (e *procEnv) wantNothingMoved(t *testing.T) {
	t.Helper()
	entries, err := os.ReadDir(e.job.CompletedDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("completed folder has %d entries, want none", len(entries))
	}
	if p := e.st.paths(); len(p) != 0 {
		t.Errorf("SetOutputPath calls = %q, want none", p)
	}
}

// wantNoOutcome checks the "engine retries" outcome: Status "".
func (e *procEnv) wantNoOutcome(t *testing.T, out Outcome) {
	t.Helper()
	if out != (Outcome{}) {
		t.Fatalf("Outcome = %+v, want Outcome{} (Status \"\")\nlog:\n%s", out, e.st.dump())
	}
}

// wantDirIs checks that the job directory holds exactly the regular files
// of want.
func (e *procEnv) wantDirIs(t *testing.T, want map[string][]byte) {
	t.Helper()
	got := treeFiles(t, e.job.Dir)
	if len(got) != len(want) {
		t.Errorf("job directory has %d files %v, want %d", len(got), sortedKeys(got), len(want))
	}
	for name, b := range want {
		g, ok := got[name]
		switch {
		case !ok:
			t.Errorf("%s is gone from the job directory", name)
		case !bytes.Equal(g, b):
			t.Errorf("%s changed in the job directory", name)
		}
	}
}

func sortedKeys(m map[string][]byte) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// wantNoSecret checks that secret is nowhere in the log or the outcome.
func (e *procEnv) wantNoSecret(t *testing.T, out Outcome, secret string) {
	t.Helper()
	for _, m := range e.st.lines("", "") {
		if strings.Contains(m, secret) {
			t.Errorf("the password is in a log line: %s", m)
		}
	}
	if strings.Contains(out.FailureReason, secret) {
		t.Errorf("the password is in FailureReason: %s", out.FailureReason)
	}
	if strings.Contains(out.FailureOutput, secret) {
		t.Errorf("the password is in FailureOutput: %s", out.FailureOutput)
	}
}

// ---- tools -----------------------------------------------------------------

// toolsWith returns Tools with the real tools in names; every other tool is
// configured with a path that does not exist, so it is missing whatever PATH
// holds.
func toolsWith(t *testing.T, names ...ToolName) *Tools {
	t.Helper()
	paths := ToolPaths{Par2: missingToolPath, Unrar: missingToolPath, SevenZip: missingToolPath}
	for _, n := range names {
		switch n {
		case ToolPar2:
			paths.Par2 = requireBinary(t, "par2")
		case ToolUnrar:
			paths.Unrar = requireBinary(t, "unrar")
		case ToolSevenZip:
			paths.SevenZip = requireBinary(t, "7z", "7zz")
		}
	}
	return Discover(t.Context(), paths)
}

func allTools(t *testing.T) *Tools { return toolsWith(t, ToolPar2, ToolUnrar, ToolSevenZip) }

// combine returns Tools that use, for each tool, the first available one of
// ts.
func combine(ts ...*Tools) *Tools {
	out := &Tools{}
	for _, name := range []ToolName{ToolPar2, ToolUnrar, ToolSevenZip} {
		pick := ToolStatus{Name: name}
	search:
		for _, t := range ts {
			for _, s := range t.Status() {
				if s.Name != name {
					continue
				}
				pick = s
				if s.Available {
					break search
				}
			}
		}
		out.status = append(out.status, pick)
	}
	return out
}

// recordingPar2 is a fake par2 that appends its arguments to
// <rec>/par2-calls and then runs body.
func recordingPar2(t *testing.T, rec, body string) *Tools {
	t.Helper()
	return fakePar2(t, `echo "$*" >> '`+filepath.Join(rec, "par2-calls")+`'`+"\n"+body)
}

// par2Calls returns the recorded argument lines.
func par2Calls(t *testing.T, rec string) []string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(rec, "par2-calls"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

// par2Over runs `par2 c` over files that already are in dir.
func par2Over(t *testing.T, dir string, recovery int, names ...string) {
	t.Helper()
	args := append([]string{"c", "-q", "-s" + strconv.Itoa(par2BlockSize), "-c" + strconv.Itoa(recovery), "-n1", "set.par2"}, names...)
	if out, code := runCmd(t, dir, requireBinary(t, "par2"), args...); code != 0 {
		t.Fatalf("par2 c exit %d:\n%s", code, out)
	}
}

// sevenZBytes returns a 7z archive of files.
func sevenZBytes(t *testing.T, files map[string][]byte, opts ...string) []byte {
	t.Helper()
	dir := t.TempDir()
	names := make7z(t, requireBinary(t, "7z", "7zz"), dir, "inner.7z", files, opts...)
	return readTestFile(t, filepath.Join(dir, names[0]))
}

// merge returns the union of maps.
func merge(ms ...map[string][]byte) map[string][]byte {
	out := map[string][]byte{}
	for _, m := range ms {
		for k, v := range m {
			out[k] = v
		}
	}
	return out
}

// pidGone reports whether the process is gone (a zombie counts as gone).
func pidGone(pid int) bool {
	if err := syscall.Kill(pid, 0); errors.Is(err, syscall.ESRCH) {
		return true
	}
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return true
	}
	i := bytes.LastIndexByte(b, ')')
	return i >= 0 && len(b) > i+2 && b[i+2] == 'Z'
}

// ---- 1. clean jobs ---------------------------------------------------------

func TestProcess_CleanJob(t *testing.T) {
	// docs/postproc.md "Skips": no par2 index and no archives still enter
	// verifying and extracting, so the stage list is the same for every job.
	// A job without archives needs neither unrar nor 7z, and with no par2
	// index it needs no par2.
	tests := []struct {
		name  string
		tools func(t *testing.T) *Tools
	}{
		{"all tools", allTools},
		{"no tools at all", func(t *testing.T) *Tools { return toolsWith(t) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newProcEnv(t, tt.tools(t))
			e.category("Movies", "Films", true)
			video := pseudoRandom(5000, 1)
			e.add("movie.mkv", video)
			e.add("movie.nfo", []byte("info"))

			out := e.process()

			dest := filepath.Join(e.job.CompletedDir, "Films", "Some.Release")
			e.wantStages(t, stVerify, stExtract, stClean)
			e.wantCompleted(t, out, dest)
			assertFiles(t, dest, map[string][]byte{"movie.mkv": video, "movie.nfo": []byte("info")})
			e.wantLog(t, stExtract, "info", "Nothing to extract.")
			e.wantNoLog(t, "", "warn", "")
		})
	}
}

func TestProcess_JobLogStartsAndEndsEveryStage(t *testing.T) {
	// postproc.go: "each stage writes an info line when it starts and when
	// it ends".
	e := newProcEnv(t, allTools(t))
	e.add("movie.mkv", pseudoRandom(2000, 2))

	out := e.process()

	e.wantCompleted(t, out, e.dest())
	for _, stage := range []store.JobState{stVerify, stExtract, stClean} {
		if n := len(e.st.lines(stage, "info")); n < 2 {
			t.Errorf("stage %s has %d info lines, want at least 2 (start and end)\nlog:\n%s", stage, n, e.st.dump())
		}
	}
}

func TestProcess_JobLogHasCommandAndOutputOfTools(t *testing.T) {
	// postproc.go: "a tool call adds a line with its command ... and one
	// with the tail of its output".
	e := newProcEnv(t, fakePar2(t, `echo OUTPUT-MARKER-1; exit 0`))
	e.add("set.par2", []byte("index"))
	e.add("movie.mkv", pseudoRandom(2000, 2))

	out := e.process()

	e.wantCompleted(t, out, e.dest())
	e.wantLog(t, stVerify, "info", "set.par2")
	e.wantLog(t, stVerify, "info", "OUTPUT-MARKER-1")
}

func TestProcess_AppendLogErrorsAreIgnored(t *testing.T) {
	// postproc.go: "An error of AppendLog is logged with slog and ignored."
	e := newProcEnv(t, allTools(t))
	e.st.errAppend = errFake
	data := pseudoRandom(3000, 3)
	e.add("movie.mkv", data)

	out := e.process()

	if want := (Outcome{Status: store.StateCompleted, OutputPath: e.dest()}); out != want {
		t.Fatalf("Outcome = %+v, want %+v", out, want)
	}
	assertFiles(t, e.dest(), map[string][]byte{"movie.mkv": data})
	e.wantStages(t, stVerify, stExtract, stClean)
}

// ---- 2. no par2, missing articles ------------------------------------------

func TestProcess_MissingArticlesWithoutPar2(t *testing.T) {
	// postproc.go: no index and no recovery volume (on disk or held back):
	// MissingArticles > 0 fails (reasonNoPar2). The check comes before par2
	// is looked up, so it does not matter whether par2 is installed. (A
	// volume on disk stands in for a missing index, see
	// TestProcess_VerifiesWithAVolumeWhenTheIndexIsMissing.)
	tests := []struct {
		name  string
		tools func(t *testing.T) *Tools
	}{
		{"par2 installed", allTools},
		{"par2 not installed", func(t *testing.T) *Tools { return toolsWith(t) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newProcEnv(t, tt.tools(t))
			e.add("movie.mkv", pseudoRandom(3000, 4))
			e.job.MissingArticles, e.job.TotalArticles = 3, 10
			before := e.before()

			out := e.process()

			e.wantStages(t, stVerify)
			e.wantFailed(t, out, stVerify, fmt.Sprintf(reasonNoPar2, 3, 10))
			e.wantDirIs(t, before)
		})
	}
}

// ---- 3. verify ok -----------------------------------------------------------

func TestProcess_VerifyOKWithRealPar2(t *testing.T) {
	for _, cleanup := range []bool{true, false} {
		t.Run(fmt.Sprintf("cleanup=%v", cleanup), func(t *testing.T) {
			e := newProcEnv(t, toolsWith(t, ToolPar2))
			e.st.cleanup = cleanup
			orig := makePar2Set(t, e.job.Dir, requireBinary(t, "par2"), 5, "a.bin", "b.bin")
			e.scan()
			// A held-back volume that is not on disk must not matter.
			e.addHeldBack("set.vol05+10.par2", 10)
			onDisk := e.before()

			out := e.process()

			e.wantStages(t, stVerify, stExtract, stClean)
			e.wantCompleted(t, out, e.dest())
			want := orig
			if !cleanup {
				// cleanup off: par2 files are content (docs/postproc.md,
				// "Cleanup and move", step 2).
				want = onDisk
			}
			assertFiles(t, e.dest(), want)
			e.wantLog(t, stVerify, "info", "set.par2")
		})
	}
}

// ---- 4. repair --------------------------------------------------------------

func TestProcess_RepairWithRealPar2(t *testing.T) {
	for _, cleanup := range []bool{true, false} {
		t.Run(fmt.Sprintf("cleanup=%v", cleanup), func(t *testing.T) {
			e := newProcEnv(t, toolsWith(t, ToolPar2))
			e.st.cleanup = cleanup
			orig := makePar2Set(t, e.job.Dir, requireBinary(t, "par2"), 10, "a.bin", "b.bin")
			onDisk := e.before()
			damageBlocks(t, filepath.Join(e.job.Dir, "a.bin"), 2, 3)
			e.scan()

			out := e.process()

			e.wantStages(t, stVerify, stRepair, stExtract, stClean)
			e.wantCompleted(t, out, e.dest())
			want := orig
			if !cleanup {
				want = merge(orig, par2Only(onDisk))
			}
			// The damaged original par2 keeps as "a.bin.1" is a backup: it
			// is never at the destination (assertFiles reports it as an
			// unexpected file).
			assertFiles(t, e.dest(), want)
		})
	}
}

// par2Only returns the par2 files of m.
func par2Only(m map[string][]byte) map[string][]byte {
	out := map[string][]byte{}
	for n, b := range m {
		if k := nzb.Classify(n); k == nzb.KindPar2Index || k == nzb.KindPar2Volume {
			out[n] = b
		}
	}
	return out
}

func TestProcess_RepairKeepsNoBackupOfAMisnamedFile(t *testing.T) {
	// docs/specs/external-tools.md, "Local checks": par2 renames a misnamed
	// extra file to its target name and keeps what stood there as
	// "<name>.1". Here a.bin holds the wrong data, obf123 holds the right
	// data. The backup is junk (postproc.go, cleaning).
	tests := []struct {
		name string
		// listA says whether the stale a.bin is a file of the job (the
		// NZB); when it is not, only Repair's own list of backups says
		// a.bin.1 is junk.
		listA bool
	}{
		{"the stale file is in the NZB", true},
		{"the stale file is not in the NZB", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newProcEnv(t, toolsWith(t, ToolPar2))
			orig := makePar2Set(t, e.job.Dir, requireBinary(t, "par2"), 10, "a.bin", "b.bin")
			if err := os.Rename(filepath.Join(e.job.Dir, "a.bin"), filepath.Join(e.job.Dir, "obf123")); err != nil {
				t.Fatal(err)
			}
			writeTestFile(t, filepath.Join(e.job.Dir, "a.bin"), pseudoRandom(par2FileSize, 99))
			e.scan()
			if !tt.listA {
				e.job.Files = slices.DeleteFunc(e.job.Files, func(f File) bool { return f.Name == "a.bin" })
			}

			out := e.process()

			e.wantStages(t, stVerify, stRepair, stExtract, stClean)
			e.wantCompleted(t, out, e.dest())
			assertFiles(t, e.dest(), orig)
		})
	}
}

// ---- 5, 6. recovery blocks ----------------------------------------------------

func TestProcess_AsksForBlocksWithRealPar2(t *testing.T) {
	// docs/postproc.md, "Asking the engine for more recovery blocks": N
	// counts the blocks that are not on disk. 8 damaged blocks, 5 recovery
	// blocks on disk: N = 3.
	tests := []struct {
		name     string
		held     int
		wantNeed int // > 0: Outcome downloading; 0 with fail: the job fails
		fail     string
	}{
		{name: "held back = N", held: 3, wantNeed: 3},
		{name: "held back > N", held: 40, wantNeed: 3},
		{name: "held back < N", held: 2, fail: fmt.Sprintf(reasonFewBlocksLeft, 3, 2)},
		{name: "nothing held back", held: 0, fail: fmt.Sprintf(reasonNoBlocksLeft, 3)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newProcEnv(t, toolsWith(t, ToolPar2))
			par2Bin := requireBinary(t, "par2")
			makePar2Set(t, e.job.Dir, par2Bin, 5, "a.bin")
			damageBlocks(t, filepath.Join(e.job.Dir, "a.bin"), 0, 8)
			// What par2 itself says is the number the Outcome must carry.
			vout, code := runCmd(t, e.job.Dir, par2Bin, "v", "-q", "set.par2")
			m := needBlocksRE.FindStringSubmatch(vout)
			if code != 2 || m == nil || m[1] != "3" {
				t.Fatalf("par2 v: exit %d, output %q, want exit 2 and 'You need 3 more recovery blocks'", code, vout)
			}
			e.scan()
			if tt.held > 0 {
				e.addHeldBack("set.vol05+40.par2", tt.held)
			}
			before := e.before()

			out := e.process()

			e.wantStages(t, stVerify)
			if tt.fail != "" {
				e.wantFailed(t, out, stVerify, tt.fail)
			} else if want := (Outcome{Status: store.StateDownloading, NeedBlocks: tt.wantNeed}); out != want {
				t.Fatalf("Outcome = %+v, want %+v\nlog:\n%s", out, want, e.st.dump())
			}
			// The job directory is as the download left it, so the next
			// round verifies the same files plus the released volumes.
			e.wantDirIs(t, before)
			e.wantNothingMoved(t)
		})
	}
}

const needSeven = `printf 'Repair is not possible.\nYou need 7 more recovery blocks to be able to repair.\n'; exit 2`

func TestProcess_AsksForBlocksFakePar2(t *testing.T) {
	tests := []struct {
		name string
		body string
		held int
		// wantNeed is the NeedBlocks of the Outcome when the job goes
		// back to downloading.
		wantNeed int
		// fail is the reason of a failed job, "" when it goes back to
		// downloading.
		fail string
	}{
		// postproc.go: "N > 0 and HeldBackBlocks >= N: Outcome{Status:
		// StateDownloading, NeedBlocks: N}"
		{name: "held back = N", body: needSeven, held: 7, wantNeed: 7},
		{name: "held back > N", body: needSeven, held: 20, wantNeed: 7},
		// "Otherwise the job fails (ErrNotEnoughBlocks): reasonNoBlocksLeft
		// when nothing is held back, reasonFewBlocksLeft when some is."
		{name: "held back = N - 1", body: needSeven, held: 6, fail: fmt.Sprintf(reasonFewBlocksLeft, 7, 6)},
		{name: "held back 1", body: needSeven, held: 1, fail: fmt.Sprintf(reasonFewBlocksLeft, 7, 1)},
		{name: "nothing held back", body: needSeven, held: 0, fail: fmt.Sprintf(reasonNoBlocksLeft, 7)},
		// "N unknown (a NeedBlocks of -1) and HeldBackBlocks > 0:
		// NeedBlocks 0 (all)." docs/postproc.md: "If the line is missing
		// but the exit code is 2, ask for all held-back blocks."
		{name: "exit 2 without the line, blocks held back", body: `echo 'Repair is not possible.'; exit 2`, held: 5, wantNeed: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newProcEnv(t, fakePar2(t, tt.body))
			e.add("set.par2", []byte("index"))
			e.add("a.bin", pseudoRandom(3000, 5))
			if tt.held > 0 {
				e.addHeldBack("set.vol00+10.par2", tt.held)
			}
			before := e.before()

			out := e.process()

			e.wantStages(t, stVerify)
			if tt.fail != "" {
				e.wantFailed(t, out, stVerify, tt.fail)
			} else if want := (Outcome{Status: store.StateDownloading, NeedBlocks: tt.wantNeed}); out != want {
				t.Fatalf("Outcome = %+v, want %+v\nlog:\n%s", out, want, e.st.dump())
			}
			e.wantDirIs(t, before)
			e.wantNothingMoved(t)
		})
	}
}

func TestProcess_ExitTwoWithoutTheLineAndNothingHeldBackFails(t *testing.T) {
	// The count is unknown and nothing is held back: the job fails with
	// reasonBlocksUnknown, which prints no number.
	e := newProcEnv(t, fakePar2(t, `echo 'Repair is not possible.'; exit 2`))
	e.add("set.par2", []byte("index"))
	e.add("a.bin", pseudoRandom(3000, 5))

	out := e.process()

	e.wantStages(t, stVerify)
	e.wantFailed(t, out, stVerify, reasonBlocksUnknown)
}

func TestProcess_BlockRequestsOfSeveralIndexes(t *testing.T) {
	// postproc.go: "N is the sum of NeedBlocks of the indexes that exited
	// 2."
	body := func(a, b string) string {
		return `case "$1 $3" in
"v a.par2") ` + a + `;;
"v b.par2") ` + b + `;;
esac
exit 0`
	}
	need := func(n int) string {
		return fmt.Sprintf(`printf 'Repair is not possible.\nYou need %d more recovery blocks to be able to repair.\n'; exit 2`, n)
	}
	tests := []struct {
		name     string
		a, b     string
		held     int
		wantNeed int
	}{
		{"both ask: the sum", need(3), need(4), 7, 7},
		{"one asks, the other is fine", `exit 0`, need(3), 3, 3},
		{"one asks, the other is fine (reversed)", need(5), `exit 0`, 5, 5},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newProcEnv(t, fakePar2(t, body(tt.a, tt.b)))
			e.add("a.par2", []byte("index a"))
			e.add("b.par2", []byte("index b"))
			e.add("x.bin", pseudoRandom(3000, 6))
			e.addHeldBack("a.vol00+40.par2", tt.held)

			out := e.process()

			if want := (Outcome{Status: store.StateDownloading, NeedBlocks: tt.wantNeed}); out != want {
				t.Fatalf("Outcome = %+v, want %+v\nlog:\n%s", out, want, e.st.dump())
			}
		})
	}
}

// ---- 7. failing par2 ----------------------------------------------------------

func TestProcess_VerifyExitCodesThatFail(t *testing.T) {
	// postproc.go: "any other code fails (reasonVerify) with the output as
	// FailureOutput".
	for _, code := range []int{3, 4, 5, 6, 7, 8, 9} {
		t.Run(fmt.Sprintf("exit %d", code), func(t *testing.T) {
			e := newProcEnv(t, fakePar2(t, fmt.Sprintf(`echo VERIFY-OUTPUT-MARKER; exit %d`, code)))
			e.add("set.par2", []byte("index"))
			e.add("a.bin", pseudoRandom(3000, 5))
			before := e.before()

			out := e.process()

			e.wantStages(t, stVerify)
			e.wantFailed(t, out, stVerify, fmt.Sprintf(reasonVerify, code))
			if !strings.Contains(out.FailureOutput, "VERIFY-OUTPUT-MARKER") {
				t.Errorf("FailureOutput = %q, want the output of par2", out.FailureOutput)
			}
			e.wantDirIs(t, before)
		})
	}
}

const verifyThenRepair = `case "$1" in
v) echo VERIFY-NOTE; exit 1;;
r) echo REPAIR-OUTPUT-MARKER; exit %d;;
esac`

func TestProcess_RepairExitCodesThatFail(t *testing.T) {
	// postproc.go: "repairing: ... Exit 0 goes on; exit 2 asks for blocks;
	// any other code fails (reasonRepair)". Exit 1 after a repair is not
	// "repair possible" any more: it fails too.
	for _, code := range []int{1, 3, 4, 5, 6, 7, 8, 9} {
		t.Run(fmt.Sprintf("exit %d", code), func(t *testing.T) {
			e := newProcEnv(t, fakePar2(t, fmt.Sprintf(verifyThenRepair, code)))
			e.add("set.par2", []byte("index"))
			e.add("a.bin", pseudoRandom(3000, 5))
			before := e.before()

			out := e.process()

			e.wantStages(t, stVerify, stRepair)
			e.wantFailed(t, out, stRepair, fmt.Sprintf(reasonRepair, code))
			if !strings.Contains(out.FailureOutput, "REPAIR-OUTPUT-MARKER") {
				t.Errorf("FailureOutput = %q, want the output of the failing par2 repair", out.FailureOutput)
			}
			e.wantDirIs(t, before)
		})
	}
}

func TestProcess_RepairThatSucceedsContinues(t *testing.T) {
	e := newProcEnv(t, fakePar2(t, fmt.Sprintf(verifyThenRepair, 0)))
	e.add("set.par2", []byte("index"))
	data := pseudoRandom(3000, 5)
	e.add("a.bin", data)

	out := e.process()

	e.wantStages(t, stVerify, stRepair, stExtract, stClean)
	e.wantCompleted(t, out, e.dest())
	assertFiles(t, e.dest(), map[string][]byte{"a.bin": data})
}

func TestProcess_RepairAsksForBlocks(t *testing.T) {
	// postproc.go: "repair exit 2" asks for blocks like verify does; a
	// failure is in the stage that asked.
	repair2 := `case "$1" in
v) exit 1;;
r) printf 'Repair is not possible.\nYou need 4 more recovery blocks to be able to repair.\n'; exit 2;;
esac`
	tests := []struct {
		name string
		held int
		want Outcome
		fail string
	}{
		{name: "blocks held back", held: 4, want: Outcome{Status: store.StateDownloading, NeedBlocks: 4}},
		{name: "too few held back", held: 3, fail: fmt.Sprintf(reasonFewBlocksLeft, 4, 3)},
		{name: "none held back", held: 0, fail: fmt.Sprintf(reasonNoBlocksLeft, 4)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newProcEnv(t, fakePar2(t, repair2))
			e.add("set.par2", []byte("index"))
			e.add("a.bin", pseudoRandom(3000, 5))
			if tt.held > 0 {
				e.addHeldBack("set.vol00+10.par2", tt.held)
			}
			before := e.before()

			out := e.process()

			e.wantStages(t, stVerify, stRepair)
			if tt.fail != "" {
				e.wantFailed(t, out, stRepair, tt.fail)
			} else if out != tt.want {
				t.Fatalf("Outcome = %+v, want %+v\nlog:\n%s", out, tt.want, e.st.dump())
			}
			e.wantDirIs(t, before)
		})
	}
}

func TestProcess_UnsafePar2Names(t *testing.T) {
	// docs/specs/external-tools.md, "Local checks": a line that starts with
	// (INFO: ) "Found attempt to write" means a hostile set.
	unsafe := `echo 'INFO: Found attempt to write absolute path "/etc/x"'`
	tests := []struct {
		name  string
		body  string
		stage store.JobState
		want  []store.JobState
	}{
		{"in verify", unsafe + "; exit 0", stVerify, []store.JobState{stVerify}},
		{"in repair", `case "$1" in
v) exit 1;;
r) ` + unsafe + `; exit 0;;
esac`, stRepair, []store.JobState{stVerify, stRepair}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newProcEnv(t, fakePar2(t, tt.body))
			e.add("set.par2", []byte("index"))
			e.add("a.bin", pseudoRandom(3000, 5))
			before := e.before()

			out := e.process()

			e.wantStages(t, tt.want...)
			e.wantFailed(t, out, tt.stage, reasonUnsafePar2)
			e.wantDirIs(t, before)
		})
	}
}

func TestProcess_Par2ArgumentsAndRepairOfEachIndex(t *testing.T) {
	// postproc.go: "Each index is verified with all other top-level regular
	// files as extra files." Index a.par2 needs a repair, b.par2 is fine:
	// only a.par2 is repaired.
	rec := t.TempDir()
	tools := recordingPar2(t, rec, `case "$1 $3" in
"v a.par2") exit 1;;
esac
exit 0`)
	e := newProcEnv(t, tools)
	e.add("a.par2", []byte("index a"))
	e.add("b.par2", []byte("index b"))
	e.add("a.vol00+05.par2", []byte("volume"))
	e.add("x.bin", pseudoRandom(2000, 1))
	e.add("y.bin", pseudoRandom(2000, 2))
	writeTestFile(t, filepath.Join(e.job.Dir, "sub", "z.bin"), []byte("in a folder"))
	// A held-back index is not on disk and is not run.
	e.job.Files = append(e.job.Files, File{Name: "c.par2", Kind: nzb.KindPar2Index, HeldBack: true})

	out := e.process()

	e.wantStages(t, stVerify, stRepair, stExtract, stClean)
	if out.Status != store.StateCompleted {
		t.Fatalf("Outcome = %+v\nlog:\n%s", out, e.st.dump())
	}
	calls := par2Calls(t, rec)
	var verified, repaired []string
	for _, c := range calls {
		f := strings.Fields(c)
		if len(f) < 3 || f[1] != "-q" {
			t.Errorf("par2 call %q, want \"<v|r> -q <index> <files>\"", c)
			continue
		}
		switch f[0] {
		case "v":
			verified = append(verified, f[2])
		case "r":
			repaired = append(repaired, f[2])
		default:
			t.Errorf("par2 call %q: unexpected command %q", c, f[0])
		}
		extras := f[3:]
		for _, want := range []string{"x.bin", "y.bin"} {
			if !slices.Contains(extras, want) {
				t.Errorf("par2 call %q: extra files lack %s", c, want)
			}
		}
		for _, bad := range []string{"sub", "sub/z.bin", "z.bin", f[2]} {
			if slices.Contains(extras, bad) {
				t.Errorf("par2 call %q: %s must not be an extra file", c, bad)
			}
		}
	}
	slices.Sort(verified)
	if !slices.Equal(verified, []string{"a.par2", "b.par2"}) {
		t.Errorf("verified indexes = %v, want [a.par2 b.par2] (volumes and held-back files are no index)", verified)
	}
	if !slices.Equal(repaired, []string{"a.par2"}) {
		t.Errorf("repaired indexes = %v, want [a.par2]", repaired)
	}
}

// ---- 8. par2 not installed -----------------------------------------------------

func TestProcess_Par2NotInstalled(t *testing.T) {
	// postproc.go: "par2 not installed: MissingArticles > 0 fails
	// (reasonPar2Missing), else a warn line and go on."
	t.Run("nothing missing: warn and go on", func(t *testing.T) {
		e := newProcEnv(t, toolsWith(t))
		e.add("set.par2", []byte("index"))
		data := pseudoRandom(3000, 7)
		e.add("a.bin", data)

		out := e.process()

		e.wantStages(t, stVerify, stExtract, stClean)
		e.wantCompleted(t, out, e.dest())
		assertFiles(t, e.dest(), map[string][]byte{"a.bin": data})
		e.wantLog(t, stVerify, "warn", "")
	})
	t.Run("articles missing: fail", func(t *testing.T) {
		e := newProcEnv(t, toolsWith(t))
		e.add("set.par2", []byte("index"))
		e.add("a.bin", pseudoRandom(3000, 7))
		e.job.MissingArticles, e.job.TotalArticles = 2, 50
		before := e.before()

		out := e.process()

		e.wantStages(t, stVerify)
		e.wantFailed(t, out, stVerify, reasonPar2Missing)
		e.wantDirIs(t, before)
	})
}

// ---- 9. extraction ----------------------------------------------------------------

func TestProcess_ExtractsArchiveSets(t *testing.T) {
	video := pseudoRandom(6000, 3)
	info := []byte("info text")
	files := map[string][]byte{"video.mkv": video, "sub/info.txt": info}
	tests := []struct {
		name string
		// build writes the volumes into dir and returns their names.
		build func(t *testing.T, dir string) []string
	}{
		{"single rar", func(t *testing.T, dir string) []string {
			writeRAR5(t, dir, "release.rar", []rarEntry{{Name: "video.mkv", Data: video}, {Name: "sub/info.txt", Data: info}})
			return []string{"release.rar"}
		}},
		{"two-volume rar set", func(t *testing.T, dir string) []string {
			return writeRAR5Set(t, dir, "release", []rarEntry{{Name: "video.mkv", Data: video}, {Name: "sub/info.txt", Data: info}}, 4000)
		}},
		{"7z", func(t *testing.T, dir string) []string {
			return make7z(t, requireBinary(t, "7z", "7zz"), dir, "release.7z", files)
		}},
		{"multi-volume 7z", func(t *testing.T, dir string) []string {
			names := make7z(t, requireBinary(t, "7z", "7zz"), dir, "release.7z", files, "-v2k")
			if len(names) < 2 {
				t.Fatalf("make7z -v2k wrote %v, want several volumes", names)
			}
			return names
		}},
		{"zip", func(t *testing.T, dir string) []string {
			writeTestFile(t, filepath.Join(dir, "release.zip"), zipBytes(t, files))
			return []string{"release.zip"}
		}},
	}
	for _, tt := range tests {
		for _, cleanup := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s cleanup=%v", tt.name, cleanup), func(t *testing.T) {
				e := newProcEnv(t, allTools(t))
				e.st.cleanup = cleanup
				volumes := tt.build(t, e.job.Dir)
				e.add("release.nfo", []byte("nfo"))
				e.scan()
				onDisk := e.before()

				out := e.process()

				e.wantStages(t, stVerify, stExtract, stClean)
				e.wantCompleted(t, out, e.dest())
				want := merge(files, map[string][]byte{"release.nfo": []byte("nfo")})
				if !cleanup {
					// docs/postproc.md, "Cleanup and move", step 2: with
					// cleanupAfterSuccess off the archives are content.
					for _, v := range volumes {
						want[v] = onDisk[v]
					}
				}
				assertFiles(t, e.dest(), want)
			})
		}
	}
}

// ---- 10. nested archives -------------------------------------------------------------

func TestProcess_NestedArchivesAreExtractedNextToTheArchive(t *testing.T) {
	// docs/postproc.md, "Nesting": sets found in _unpack are extracted next
	// to themselves and the nested archive is deleted after success.
	deep := []byte("deep")
	other := []byte("other")
	innerZip := zipBytes(t, map[string][]byte{"deep.txt": deep, "x/y.txt": other})
	innerRar := buildRAR5([]rarEntry{{Name: "deep.txt", Data: deep}, {Name: "x/y.txt", Data: other}})
	innerSevenZ := sevenZBytes(t, map[string][]byte{"deep.txt": deep, "x/y.txt": other})
	top := []byte("top")

	tests := []struct {
		name  string
		build func(t *testing.T, dir string)
		want  map[string][]byte
	}{
		{
			name: "zip in a rar, in a folder",
			build: func(t *testing.T, dir string) {
				writeRAR5(t, dir, "outer.rar", []rarEntry{{Name: "sub/inner.zip", Data: innerZip}, {Name: "top.txt", Data: top}})
			},
			want: map[string][]byte{"top.txt": top, "sub/deep.txt": deep, "sub/x/y.txt": other},
		},
		{
			name: "rar in a 7z, at the top",
			build: func(t *testing.T, dir string) {
				make7z(t, requireBinary(t, "7z", "7zz"), dir, "outer.7z", map[string][]byte{"inner.rar": innerRar, "top.txt": top})
			},
			want: map[string][]byte{"top.txt": top, "deep.txt": deep, "x/y.txt": other},
		},
		{
			name: "7z in a zip, in a folder",
			build: func(t *testing.T, dir string) {
				writeTestFile(t, filepath.Join(dir, "outer.zip"), zipBytes(t, map[string][]byte{"sub/inner.7z": innerSevenZ, "top.txt": top}))
			},
			want: map[string][]byte{"top.txt": top, "sub/deep.txt": deep, "sub/x/y.txt": other},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newProcEnv(t, allTools(t))
			tt.build(t, e.job.Dir)
			e.scan()

			out := e.process()

			e.wantStages(t, stVerify, stExtract, stClean)
			e.wantCompleted(t, out, e.dest())
			// The inner archive is gone: assertFiles reports every file
			// that is not listed.
			assertFiles(t, e.dest(), tt.want)
			e.wantNoLog(t, "", "warn", "")
		})
	}
}

func TestProcess_NestingStopsAfterThreeLevels(t *testing.T) {
	// docs/postproc.md, "Nesting": depth limit 3 (the outer archive is 1).
	// Deeper sets are left as files with a warning.
	l4 := buildRAR5([]rarEntry{{Name: "payload.txt", Data: []byte("level 4")}})
	l3 := buildRAR5([]rarEntry{{Name: "l4.rar", Data: l4}, {Name: "three.txt", Data: []byte("3")}})
	l2 := buildRAR5([]rarEntry{{Name: "l3.rar", Data: l3}, {Name: "two.txt", Data: []byte("2")}})

	t.Run("four levels", func(t *testing.T) {
		e := newProcEnv(t, allTools(t))
		writeRAR5(t, e.job.Dir, "outer.rar", []rarEntry{{Name: "d/l2.rar", Data: l2}, {Name: "one.txt", Data: []byte("1")}})
		e.scan()

		out := e.process()

		e.wantStages(t, stVerify, stExtract, stClean)
		e.wantCompleted(t, out, e.dest())
		assertFiles(t, e.dest(), map[string][]byte{
			"one.txt":     []byte("1"),
			"d/two.txt":   []byte("2"),
			"d/three.txt": []byte("3"),
			"d/l4.rar":    l4,
		})
		e.wantLog(t, stExtract, "warn", "")
	})
	t.Run("three levels are extracted without a warning", func(t *testing.T) {
		l3only := buildRAR5([]rarEntry{{Name: "payload.txt", Data: []byte("level 3")}, {Name: "three.txt", Data: []byte("3")}})
		l2only := buildRAR5([]rarEntry{{Name: "l3.rar", Data: l3only}, {Name: "two.txt", Data: []byte("2")}})
		e := newProcEnv(t, allTools(t))
		writeRAR5(t, e.job.Dir, "outer.rar", []rarEntry{{Name: "d/l2.rar", Data: l2only}, {Name: "one.txt", Data: []byte("1")}})
		e.scan()

		out := e.process()

		e.wantCompleted(t, out, e.dest())
		assertFiles(t, e.dest(), map[string][]byte{
			"one.txt":       []byte("1"),
			"d/two.txt":     []byte("2"),
			"d/three.txt":   []byte("3"),
			"d/payload.txt": []byte("level 3"),
		})
		e.wantNoLog(t, "", "warn", "")
	})
}

// ---- 11. passwords -------------------------------------------------------------------------

func TestProcess_PasswordFailuresWithFakeTools(t *testing.T) {
	// docs/postproc.md, "Results": unrar 11 or 255 and 7z exit 2 with
	// "Wrong password?" are password failures. The fakes print their
	// arguments, which hold the password; Extract masks it.
	rarEntries := []rarEntry{{Name: "a.txt", Data: []byte("hello")}}
	tests := []struct {
		name  string
		tools func(t *testing.T) *Tools
		build func(t *testing.T, dir string)
	}{
		{"unrar exit 11", func(t *testing.T) *Tools {
			return fakeUnrar(t, `echo "args: $@"; exit 11`)
		}, func(t *testing.T, dir string) { writeRAR5(t, dir, "a.rar", rarEntries) }},
		{"unrar exit 255", func(t *testing.T) *Tools {
			return fakeUnrar(t, `echo "args: $@"; exit 255`)
		}, func(t *testing.T, dir string) { writeRAR5(t, dir, "a.rar", rarEntries) }},
		{"7z exit 2 Wrong password?", func(t *testing.T) *Tools {
			return fake7z(t, `echo "args: $@"; echo "ERROR: Data Error in encrypted file. Wrong password? : a.txt"; exit 2`)
		}, func(t *testing.T, dir string) {
			make7z(t, requireBinary(t, "7z", "7zz"), dir, "a.7z", map[string][]byte{"a.txt": []byte("hello")})
		}},
	}
	for _, tt := range tests {
		for _, pw := range []string{"", secretPassword} {
			t.Run(fmt.Sprintf("%s password=%q", tt.name, pw), func(t *testing.T) {
				// The archive is built before the fake tool replaces PATH.
				e := newProcEnv(t, nil)
				tt.build(t, e.job.Dir)
				e.tools = tt.tools(t)
				e.scan()
				e.job.Password = pw
				before := e.before()

				out := e.process()

				e.wantStages(t, stVerify, stExtract)
				want := reasonPassword
				if pw != "" {
					want = reasonWrongPassword
				}
				e.wantFailed(t, out, stExtract, want)
				e.wantNoSecret(t, out, secretPassword)
				e.wantDirIs(t, before)
			})
		}
	}
}

func TestProcess_RealEncrypted7z(t *testing.T) {
	data := pseudoRandom(3000, 8)
	files := map[string][]byte{"secret.bin": data}
	archives := []struct {
		name string
		opts []string
	}{
		{"encrypted content", []string{"-p" + secretPassword}},
		{"encrypted headers", []string{"-p" + secretPassword, "-mhe=on"}},
	}
	for _, a := range archives {
		tests := []struct {
			name     string
			password string
			want     string // reason of the failure, "" = completed
		}{
			{"right password", secretPassword, ""},
			{"no password", "", reasonPassword},
			{"wrong password", "not-the-password", reasonWrongPassword},
		}
		for _, tt := range tests {
			t.Run(a.name+" "+tt.name, func(t *testing.T) {
				e := newProcEnv(t, toolsWith(t, ToolSevenZip))
				make7z(t, requireBinary(t, "7z", "7zz"), e.job.Dir, "sec.7z", files, a.opts...)
				e.scan()
				e.job.Password = tt.password
				before := e.before()

				out := e.process()

				if tt.want == "" {
					e.wantStages(t, stVerify, stExtract, stClean)
					e.wantCompleted(t, out, e.dest())
					assertFiles(t, e.dest(), files)
					// The command line is logged with the password masked.
					e.wantLog(t, stExtract, "info", "-p***")
				} else {
					e.wantStages(t, stVerify, stExtract)
					e.wantFailed(t, out, stExtract, tt.want)
					e.wantDirIs(t, before)
				}
				e.wantNoSecret(t, out, secretPassword)
				e.wantNoSecret(t, out, "not-the-password")
			})
		}
	}
}

// ---- 12. unpack caps ---------------------------------------------------------------------------

func TestProcess_UnpackCap(t *testing.T) {
	// postproc.go: "The limit of each Extract is min(MaxUnpackRatio ×
	// SizeBytes − bytes in _unpack, free disk space)"; ErrUnpackTooLarge
	// fails with reasonTooLarge and removes _unpack.
	t.Run("a compressible 7z unpacks beyond 4 x the download", func(t *testing.T) {
		e := newProcEnv(t, toolsWith(t, ToolSevenZip))
		const unpacked = 8 << 20
		make7z(t, requireBinary(t, "7z", "7zz"), e.job.Dir, "zeros.7z", map[string][]byte{"zeros.bin": make([]byte, unpacked)})
		e.scan()
		if e.job.SizeBytes*MaxUnpackRatio >= unpacked {
			t.Fatalf("test setup: the 7z is %d bytes, 4 x that must be below %d", e.job.SizeBytes, unpacked)
		}
		before := e.before()

		out := e.process()

		e.wantStages(t, stVerify, stExtract)
		e.wantFailed(t, out, stExtract, reasonTooLarge)
		e.wantDirIs(t, before)
	})

	// The cap is MaxUnpackRatio × SizeBytes exactly: 4000 bytes of data
	// pass at SizeBytes 1000 and fail at 999.
	for _, tt := range []struct {
		size int64
		fail bool
	}{{1000, false}, {999, true}} {
		t.Run(fmt.Sprintf("boundary SizeBytes=%d", tt.size), func(t *testing.T) {
			e := newProcEnv(t, toolsWith(t, ToolUnrar))
			data := pseudoRandom(4000, 10)
			writeRAR5(t, e.job.Dir, "a.rar", []rarEntry{{Name: "a.bin", Data: data}})
			e.scan()
			e.job.SizeBytes = tt.size
			before := e.before()

			out := e.process()

			if tt.fail {
				e.wantStages(t, stVerify, stExtract)
				e.wantFailed(t, out, stExtract, reasonTooLarge)
				e.wantDirIs(t, before)
				return
			}
			e.wantStages(t, stVerify, stExtract, stClean)
			e.wantCompleted(t, out, e.dest())
			assertFiles(t, e.dest(), map[string][]byte{"a.bin": data})
		})
	}

	// Two sets of 3000 bytes each: the bytes of the first count against the
	// cap of the second ("its entries and bytes count for the caps"). The
	// cap is on everything in _unpack, so 3000 + 3000 must pass at a cap of
	// 6000 or more. (Extract sums its whole destination folder, so a limit
	// of "cap minus what _unpack holds" into _unpack itself would count the
	// first set twice and reject the second set at SizeBytes 2000; Process
	// extracts every set into a fresh folder for that reason.)
	for _, tt := range []struct {
		size int64
		fail bool
	}{
		{1500, false}, // cap 6000 = 3000 + 3000
		{2000, false}, // cap 8000: with room to spare
		{1499, true},  // cap 5996: the second set has 2996 left
		{1000, true},  // each set fits alone (4000), both do not
	} {
		t.Run(fmt.Sprintf("cap shared by two sets, SizeBytes=%d", tt.size), func(t *testing.T) {
			e := newProcEnv(t, toolsWith(t, ToolUnrar))
			a, b := pseudoRandom(3000, 11), pseudoRandom(3000, 12)
			writeRAR5(t, e.job.Dir, "a.rar", []rarEntry{{Name: "a.bin", Data: a}})
			writeRAR5(t, e.job.Dir, "b.rar", []rarEntry{{Name: "b.bin", Data: b}})
			e.scan()
			e.job.SizeBytes = tt.size
			before := e.before()

			out := e.process()

			if tt.fail {
				e.wantStages(t, stVerify, stExtract)
				e.wantFailed(t, out, stExtract, reasonTooLarge)
				e.wantDirIs(t, before)
				return
			}
			e.wantCompleted(t, out, e.dest())
			assertFiles(t, e.dest(), map[string][]byte{"a.bin": a, "b.bin": b})
		})
	}
}

// ---- 13. missing archive tool ------------------------------------------------------------------

func TestProcess_MissingArchiveTool(t *testing.T) {
	// postproc.go: "A set whose tool is missing fails before anything runs
	// (reasonArchiveTool)".
	buildRar := func(t *testing.T, dir string) {
		writeRAR5(t, dir, "a.rar", []rarEntry{{Name: "a.txt", Data: []byte("a")}})
	}
	build7z := func(t *testing.T, dir string) {
		make7z(t, requireBinary(t, "7z", "7zz"), dir, "b.7z", map[string][]byte{"b.txt": []byte("b")})
	}
	buildZip := func(t *testing.T, dir string) {
		writeTestFile(t, filepath.Join(dir, "c.zip"), zipBytes(t, map[string][]byte{"c.txt": []byte("c")}))
	}
	tests := []struct {
		name  string
		tools func(t *testing.T) *Tools
		build []func(t *testing.T, dir string)
		want  string
	}{
		{"rar without unrar", func(t *testing.T) *Tools { return toolsWith(t, ToolPar2, ToolSevenZip) },
			[]func(*testing.T, string){buildRar}, fmt.Sprintf(reasonArchiveTool, "rar", "unrar")},
		{"7z without 7z", func(t *testing.T) *Tools { return toolsWith(t, ToolPar2, ToolUnrar) },
			[]func(*testing.T, string){build7z}, fmt.Sprintf(reasonArchiveTool, "7z or zip", "7z")},
		{"zip without 7z", func(t *testing.T) *Tools { return toolsWith(t, ToolPar2, ToolUnrar) },
			[]func(*testing.T, string){buildZip}, fmt.Sprintf(reasonArchiveTool, "7z or zip", "7z")},
		{"rar fine, 7z missing: the rar set is not extracted either", func(t *testing.T) *Tools { return toolsWith(t, ToolUnrar) },
			[]func(*testing.T, string){buildRar, build7z}, fmt.Sprintf(reasonArchiveTool, "7z or zip", "7z")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newProcEnv(t, tt.tools(t))
			for _, b := range tt.build {
				b(t, e.job.Dir)
			}
			e.scan()
			before := e.before()

			out := e.process()

			e.wantStages(t, stVerify, stExtract)
			e.wantFailed(t, out, stExtract, tt.want)
			e.wantDirIs(t, before)
		})
	}
}

// ---- 14. check of the unpacked tree --------------------------------------------------------------

func TestProcess_LinksFromArchivesAreRemovedWithAWarning(t *testing.T) {
	// docs/postproc.md, "Security": 7z still creates symlinks, so every
	// pass is followed by checkTree; each removed entry is a warn line.
	t.Run("zip with symlinks", func(t *testing.T) {
		e := newProcEnv(t, toolsWith(t, ToolSevenZip))
		writeTestFile(t, filepath.Join(e.job.Dir, "bad.zip"), buildZip(t, []zipEntry{
			{Name: "ok.txt", Data: "ok"},
			{Name: "dir/ok.txt", Data: "ok too"},
			{Name: "dir/link-out", Data: "/etc", Symlink: true},
			{Name: "link-rel", Data: "ok.txt", Symlink: true},
		}))
		e.scan()

		out := e.process()

		e.wantStages(t, stVerify, stExtract, stClean)
		e.wantCompleted(t, out, e.dest())
		assertFiles(t, e.dest(), map[string][]byte{"ok.txt": []byte("ok"), "dir/ok.txt": []byte("ok too")})
		for _, link := range []string{"dir/link-out", "link-rel"} {
			if fileExists(filepath.Join(e.dest(), link)) {
				t.Errorf("%s is at the destination", link)
			}
		}
		e.wantLog(t, stExtract, "warn", "link-out")
		e.wantLog(t, stExtract, "warn", "link-rel")
	})
	t.Run("zip with a symlink inside a rar (a nested pass)", func(t *testing.T) {
		inner := buildZip(t, []zipEntry{
			{Name: "f.txt", Data: "f"},
			{Name: "nested-link", Data: "f.txt", Symlink: true},
		})
		e := newProcEnv(t, allTools(t))
		writeRAR5(t, e.job.Dir, "outer.rar", []rarEntry{{Name: "sub/in.zip", Data: inner}})
		e.scan()

		out := e.process()

		e.wantCompleted(t, out, e.dest())
		assertFiles(t, e.dest(), map[string][]byte{"sub/f.txt": []byte("f")})
		e.wantLog(t, stExtract, "warn", "nested-link")
	})
}

// ---- 15. cleanup ------------------------------------------------------------------------------------

func TestProcess_CleanupRemovesPar2FilesRarVolumesAndBackups(t *testing.T) {
	// A rar set protected by par2, one volume damaged: verify, repair
	// (the damaged volume is kept as "<name>.1"), extract, clean up.
	movie := pseudoRandom(60000, 5)
	for _, cleanup := range []bool{true, false} {
		t.Run(fmt.Sprintf("cleanup=%v", cleanup), func(t *testing.T) {
			e := newProcEnv(t, allTools(t))
			e.st.cleanup = cleanup
			vols := writeRAR5Set(t, e.job.Dir, "movie", []rarEntry{{Name: "movie.mkv", Data: movie}}, 25000)
			if len(vols) < 3 {
				t.Fatalf("writeRAR5Set wrote %v, want 3 volumes", vols)
			}
			par2Over(t, e.job.Dir, 12, vols...)
			onDisk := e.before()
			damageBlocks(t, filepath.Join(e.job.Dir, vols[1]), 1, 2)
			e.scan()

			out := e.process()

			e.wantStages(t, stVerify, stRepair, stExtract, stClean)
			e.wantCompleted(t, out, e.dest())
			want := map[string][]byte{"movie.mkv": movie}
			if !cleanup {
				want = merge(want, onDisk) // the repaired volumes and the par2 files, never the backup
			}
			assertFiles(t, e.dest(), want)
		})
	}
}

func TestProcess_BackupsAreJunkWhateverTheSettings(t *testing.T) {
	// postproc.go, cleaning: junk is "par2 backups (returned by Repair, or
	// "<name>.N" where <name> is a file of j.Files and the name itself is
	// not one)". Resumed cleaning has no Repair result, so the name rule
	// is what counts. Backups are junk with cleanup off and for a category
	// without post-processing too.
	for _, cleanup := range []bool{true, false} {
		for _, postProcess := range []bool{true, false} {
			t.Run(fmt.Sprintf("cleanup=%v postProcess=%v", cleanup, postProcess), func(t *testing.T) {
				e := newProcEnv(t, toolsWith(t))
				e.st.cleanup = cleanup
				e.category("Cat", "", postProcess)
				e.job.Start = stClean
				a, x, x1, z7 := []byte("a"), []byte("x"), []byte("x.1 is a file of the job"), []byte("z.bin.7 is no backup")
				e.add("a.bin", a)
				e.add("x.bin", x)
				e.add("x.bin.1", x1)
				e.add("z.bin.7", z7)
				// a.bin.1 is on disk but not in the NZB: a backup of a.bin.
				writeTestFile(t, filepath.Join(e.job.Dir, "a.bin.1"), []byte("backup"))

				out := e.process()

				e.wantStages(t, stClean)
				e.wantCompleted(t, out, e.dest())
				assertFiles(t, e.dest(), map[string][]byte{"a.bin": a, "x.bin": x, "x.bin.1": x1, "z.bin.7": z7})
			})
		}
	}
}

// ---- 16. destination names -----------------------------------------------------------------------------

func TestProcess_DestinationNameClash(t *testing.T) {
	// docs/postproc.md, "Cleanup and move", step 1: if the name is taken,
	// add ".2", ".3", … to the whole name (not in front of the last dot).
	tests := []struct {
		name     string
		jobName  string
		folder   string
		dirs     []string // existing folders in the completed path
		files    []string // existing files in the completed path
		wantRel  string
		wantKeep []string // existing folders that must stay empty
	}{
		{name: "no clash", jobName: "Release", wantRel: "Release"},
		{name: "name taken", jobName: "Release", dirs: []string{"Release"}, wantRel: "Release.2", wantKeep: []string{"Release"}},
		{name: "dotted name: suffix after the whole name", jobName: "Show.S01E01.1080p", dirs: []string{"Show.S01E01.1080p"}, wantRel: "Show.S01E01.1080p.2", wantKeep: []string{"Show.S01E01.1080p"}},
		{name: "two names taken", jobName: "Release", dirs: []string{"Release", "Release.2"}, wantRel: "Release.3", wantKeep: []string{"Release", "Release.2"}},
		{name: "a file has the name", jobName: "Release", files: []string{"Release"}, wantRel: "Release.2"},
		{name: "category folder, no clash", jobName: "Show.S01E01", folder: "TV", wantRel: "TV/Show.S01E01"},
		{name: "category folder, name taken", jobName: "Show.S01E01", folder: "TV", dirs: []string{"TV/Show.S01E01"}, wantRel: "TV/Show.S01E01.2", wantKeep: []string{"TV/Show.S01E01"}},
		{name: "nested category folder", jobName: "Show", folder: "TV/Shows", wantRel: "TV/Shows/Show"},
		{name: "name is sanitized", jobName: "Bad/Name", wantRel: "Bad_Name"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newProcEnv(t, toolsWith(t))
			e.job.Name = tt.jobName
			e.category("Cat", tt.folder, true)
			for _, d := range tt.dirs {
				mustMkdir(t, filepath.Join(e.job.CompletedDir, d))
			}
			for _, f := range tt.files {
				writeTestFile(t, filepath.Join(e.job.CompletedDir, f), []byte("a file"))
			}
			data := pseudoRandom(2000, 13)
			e.add("f.bin", data)

			out := e.process()

			dest := filepath.Join(e.job.CompletedDir, filepath.FromSlash(tt.wantRel))
			e.wantCompleted(t, out, dest)
			assertFiles(t, dest, map[string][]byte{"f.bin": data})
			for _, d := range tt.wantKeep {
				if entries, err := os.ReadDir(filepath.Join(e.job.CompletedDir, d)); err != nil || len(entries) != 0 {
					t.Errorf("the folder %s that was there before must stay empty: %v, %v", d, entries, err)
				}
			}
		})
	}
}

func TestProcess_CategoryFolderOutsideTheCompletedPathIsRefused(t *testing.T) {
	// docs/postproc.md: "The category folder must pass filepath.IsLocal".
	// The contract does not name a reason for this; the job must not
	// complete and must not write outside the completed path.
	e := newProcEnv(t, toolsWith(t))
	e.category("Evil", "../escape", true)
	e.add("f.bin", []byte("data"))
	before := e.before()

	out := e.process()

	if out.Status != store.StateFailed || out.FailureReason == "" || out.FailedStage == "" {
		t.Fatalf("Outcome = %+v, want a failed job with a stage and a reason\nlog:\n%s", out, e.st.dump())
	}
	if fileExists(filepath.Join(filepath.Dir(e.job.CompletedDir), "escape")) {
		t.Error("a folder was created outside the completed path")
	}
	e.wantDirIs(t, before)
}

// ---- 17. categories ----------------------------------------------------------------------------------------

func TestProcess_CategoryWithoutPostProcessStillRepairsButDoesNotExtract(t *testing.T) {
	// docs/postproc.md: "verify and repair still run (a "completed" job must
	// be intact), but extraction and the deletion of par2 files and
	// archives are skipped. The files are moved as downloaded." There is no
	// unrar here: trying to extract the rar would fail the job.
	e := newProcEnv(t, toolsWith(t, ToolPar2))
	e.category("Raw", "Raw", false)
	orig := makePar2Set(t, e.job.Dir, requireBinary(t, "par2"), 10, "a.bin")
	rar := buildRAR5([]rarEntry{{Name: "inside.txt", Data: []byte("inside")}})
	writeTestFile(t, filepath.Join(e.job.Dir, "r.rar"), rar)
	par2Files := par2Only(e.before())
	damageBlocks(t, filepath.Join(e.job.Dir, "a.bin"), 2, 3)
	e.scan()

	out := e.process()

	e.wantStages(t, stVerify, stRepair, stExtract, stClean)
	e.wantCompleted(t, out, filepath.Join(e.job.CompletedDir, "Raw", "Some.Release"))
	assertFiles(t, out.OutputPath, merge(orig, par2Files, map[string][]byte{"r.rar": rar}))
}

func TestProcess_CategoryWithoutPostProcessRunsVerify(t *testing.T) {
	rec := t.TempDir()
	e := newProcEnv(t, recordingPar2(t, rec, `exit 0`))
	e.category("Raw", "", false)
	e.add("set.par2", []byte("index"))
	e.add("a.bin", pseudoRandom(2000, 14))

	out := e.process()

	e.wantStages(t, stVerify, stExtract, stClean)
	e.wantCompleted(t, out, e.dest())
	if calls := par2Calls(t, rec); len(calls) != 1 || !strings.HasPrefix(calls[0], "v -q set.par2") {
		t.Errorf("par2 calls = %q, want one verify of set.par2", calls)
	}
}

func TestProcess_UnknownCategoryIsFolderlessWithPostProcessOn(t *testing.T) {
	// postproc.go: "An unknown category (store.ErrNotFound) means folder
	// "" and post-processing on, with a warn line."
	e := newProcEnv(t, toolsWith(t, ToolUnrar))
	e.job.Category = "Gone"
	data := []byte("inside")
	writeRAR5(t, e.job.Dir, "r.rar", []rarEntry{{Name: "inside.txt", Data: data}})
	e.scan()

	out := e.process()

	e.wantStages(t, stVerify, stExtract, stClean)
	if want := (Outcome{Status: store.StateCompleted, OutputPath: filepath.Join(e.job.CompletedDir, "Some.Release")}); out != want {
		t.Fatalf("Outcome = %+v, want %+v\nlog:\n%s", out, want, e.st.dump())
	}
	assertFiles(t, out.OutputPath, map[string][]byte{"inside.txt": data})
	e.wantLog(t, "", "warn", "")
	e.wantNoLog(t, "", "error", "")
}

func TestProcess_CategoryIsLookedUpByTheJobsName(t *testing.T) {
	// The store compares names case-insensitively (the real store does, so
	// does fakeStore); Process passes Job.Category as it is and uses the
	// folder of what the store returns.
	e := newProcEnv(t, toolsWith(t))
	e.category("TV", "Shows", true)
	e.job.Category = "tv"
	e.add("f.bin", []byte("x"))

	out := e.process()

	e.wantCompleted(t, out, filepath.Join(e.job.CompletedDir, "Shows", "Some.Release"))
	if got := e.st.categoryReq; len(got) == 0 || got[0] != "tv" {
		t.Errorf("CategoryByName calls = %q, want one with the job's category \"tv\"", got)
	}
}

func TestProcess_StoreErrorsBeforeTheFirstStageReturnNoOutcome(t *testing.T) {
	// postproc.go: "Any other store error, and any error of r.Stage,
	// returns Outcome{} (the engine retries)" before any stage.
	tests := []struct {
		name string
		set  func(s *fakeStore)
	}{
		{"CategoryByName fails", func(s *fakeStore) { s.errCategory = fmt.Errorf("query: %w", errFake) }},
		{"CleanupAfterSuccess fails", func(s *fakeStore) { s.errCleanup = fmt.Errorf("query: %w", errFake) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := t.TempDir()
			e := newProcEnv(t, recordingPar2(t, rec, `exit 0`))
			e.add("set.par2", []byte("index"))
			e.add("a.bin", pseudoRandom(2000, 15))
			tt.set(e.st)
			before := e.before()

			out := e.process()

			e.wantNoOutcome(t, out)
			e.wantStages(t)
			if calls := par2Calls(t, rec); len(calls) != 0 {
				t.Errorf("par2 ran: %q", calls)
			}
			e.wantNothingMoved(t)
			e.wantDirIs(t, before)
		})
	}
}

// ---- 18. resume at extracting ------------------------------------------------------------------------------------

func TestProcess_StartStages(t *testing.T) {
	// postproc.go: "Start: StateVerifying (and StateRepairing, treated the
	// same), StateExtracting or StateCleaning." A leftover _unpack is
	// removed before extracting; par2 is not run when Start is later.
	tests := []struct {
		name       string
		start      store.JobState
		wantStages []store.JobState
		par2Calls  int
	}{
		{"verifying", stVerify, []store.JobState{stVerify, stExtract, stClean}, 1},
		{"repairing is treated as verifying", stRepair, []store.JobState{stVerify, stExtract, stClean}, 1},
		{"extracting", stExtract, []store.JobState{stExtract, stClean}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := t.TempDir()
			real := toolsWith(t, ToolUnrar)
			e := newProcEnv(t, combine(recordingPar2(t, rec, `exit 0`), real))
			e.job.Start = tt.start
			e.add("set.par2", []byte("index"))
			data := pseudoRandom(4000, 9)
			writeRAR5(t, e.job.Dir, "r.rar", []rarEntry{{Name: "payload.bin", Data: data}})
			e.scan()
			writeTestFile(t, filepath.Join(e.job.Dir, UnpackDir, "stray.txt"), []byte("left by an interrupted run"))
			writeTestFile(t, filepath.Join(e.job.Dir, UnpackDir, "old", "half.bin"), []byte("half"))

			out := e.process()

			e.wantStages(t, tt.wantStages...)
			e.wantCompleted(t, out, e.dest())
			assertFiles(t, e.dest(), map[string][]byte{"payload.bin": data})
			if calls := par2Calls(t, rec); len(calls) != tt.par2Calls {
				t.Errorf("par2 calls = %q, want %d", calls, tt.par2Calls)
			}
		})
	}
}

func TestProcess_StartAtExtractingDoesNotVerifyAgain(t *testing.T) {
	// The checks of verifying (missing articles without par2) belong to
	// that stage; a retried extract does not repeat them.
	e := newProcEnv(t, toolsWith(t))
	e.job.Start = stExtract
	e.job.MissingArticles, e.job.TotalArticles = 4, 40
	data := pseudoRandom(2000, 16)
	e.add("a.bin", data)

	out := e.process()

	e.wantStages(t, stExtract, stClean)
	e.wantCompleted(t, out, e.dest())
	assertFiles(t, e.dest(), map[string][]byte{"a.bin": data})
}

// ---- 19. resume at cleaning ------------------------------------------------------------------------------------

func TestProcess_ResumeAtCleaning(t *testing.T) {
	// docs/postproc.md: "a resumed cleaning reuses the stored path".
	type setup struct {
		name string
		// outputPath returns the stored path for the job ("" = none).
		outputPath func(e *procEnv) string
		// prepare creates the destination as the interrupted run left it.
		prepare func(t *testing.T, e *procEnv, dest string)
		// want are the files at the destination afterwards.
		want func(rest, x, y []byte) map[string][]byte
	}
	moved := []byte("moved before the interruption")
	tests := []setup{
		{
			name:       "the stored destination holds a moved file",
			outputPath: func(e *procEnv) string { return filepath.Join(e.job.CompletedDir, "TV", "Some.Release") },
			prepare: func(t *testing.T, e *procEnv, dest string) {
				writeTestFile(t, filepath.Join(dest, "moved.bin"), moved)
			},
			want: func(rest, x, y []byte) map[string][]byte {
				return map[string][]byte{"moved.bin": moved, "rest.bin": rest, "x.txt": x, "sub/y.txt": y}
			},
		},
		{
			name:       "the stored destination is gone: it is created again",
			outputPath: func(e *procEnv) string { return filepath.Join(e.job.CompletedDir, "TV", "Some.Release") },
			prepare:    func(t *testing.T, e *procEnv, dest string) {},
			want: func(rest, x, y []byte) map[string][]byte {
				return map[string][]byte{"rest.bin": rest, "x.txt": x, "sub/y.txt": y}
			},
		},
		{
			name:       "no stored destination: a new one is claimed and saved",
			outputPath: func(e *procEnv) string { return "" },
			prepare:    func(t *testing.T, e *procEnv, dest string) {},
			want: func(rest, x, y []byte) map[string][]byte {
				return map[string][]byte{"rest.bin": rest, "x.txt": x, "sub/y.txt": y}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newProcEnv(t, toolsWith(t))
			e.category("TV", "TV", true)
			e.job.Start = stClean
			stored := tt.outputPath(e)
			e.job.OutputPath = stored
			if stored != "" {
				if tt.name != "the stored destination is gone: it is created again" {
					mustMkdir(t, stored)
				}
				tt.prepare(t, e, stored)
			}
			rest, x, y := []byte("rest"), []byte("x"), []byte("y")
			e.add("rest.bin", rest)
			e.add("set.par2", []byte("index"))
			writeRAR5(t, e.job.Dir, "r.rar", []rarEntry{{Name: "x.txt", Data: x}})
			e.scan()
			writeTestFile(t, filepath.Join(e.job.Dir, UnpackDir, "x.txt"), x)
			writeTestFile(t, filepath.Join(e.job.Dir, UnpackDir, "sub", "y.txt"), y)

			out := e.process()

			e.wantStages(t, stClean)
			dest := stored
			if dest == "" {
				dest = e.dest()
			}
			e.wantCompleted(t, out, dest)
			assertFiles(t, dest, tt.want(rest, x, y))
			// No ".2" folder: the stored path is the destination.
			if entries, err := os.ReadDir(filepath.Dir(dest)); err != nil || len(entries) != 1 {
				t.Errorf("%s holds %v (%v), want only the destination", filepath.Dir(dest), entries, err)
			}
		})
	}
}

func TestProcess_ResumeAtCleaningKeepsArchivesWhenNothingWasExtracted(t *testing.T) {
	// postproc.go, cleaning: the volumes of "the sets FindArchives finds at
	// the top level when _unpack exists" are junk; without _unpack the
	// archive is content.
	e := newProcEnv(t, toolsWith(t))
	e.job.Start = stClean
	rar := buildRAR5([]rarEntry{{Name: "x.txt", Data: []byte("x")}})
	e.add("r.rar", rar)
	e.add("f.bin", []byte("f"))

	out := e.process()

	e.wantCompleted(t, out, e.dest())
	assertFiles(t, e.dest(), map[string][]byte{"r.rar": rar, "f.bin": []byte("f")})
}

func TestProcess_ResumeAtCleaningWithAClashingName(t *testing.T) {
	// A name that is in the destination and in the job directory gets a
	// ".N" suffix (docs/postproc.md, step 3); neither file is lost.
	e := newProcEnv(t, toolsWith(t))
	e.job.Start = stClean
	dest := filepath.Join(e.job.CompletedDir, "Some.Release")
	e.job.OutputPath = dest
	writeTestFile(t, filepath.Join(dest, "same.bin"), []byte("first"))
	e.add("same.bin", []byte("second"))

	out := e.process()

	e.wantCompleted(t, out, dest)
	got := treeFiles(t, dest)
	var contents []string
	for _, b := range got {
		contents = append(contents, string(b))
	}
	slices.Sort(contents)
	if len(got) != 2 || !slices.Equal(contents, []string{"first", "second"}) {
		t.Errorf("destination holds %v, want both files under different names", sortedKeys(got))
	}
}

// ---- 20. cancellation --------------------------------------------------------------------------------------------------

func TestProcess_CancelStopsTheToolAndRemovesUnpack(t *testing.T) {
	// postproc.go: "a cancelled run kills the running tool, removes the
	// partial _unpack folder (not during cleaning) and returns an Outcome
	// with Status """. The tool leaves a child behind that holds the
	// output pipe; it must die with the tool.
	hang := func(rec string) string {
		return `sleep 60 &
echo $! > '` + filepath.Join(rec, "pid") + `'
: > '` + filepath.Join(rec, "started") + `'
wait`
	}
	tests := []struct {
		name string
		// build puts the job files in dir (before fake tools replace PATH).
		build  func(t *testing.T, dir string)
		tools  func(t *testing.T, rec string) *Tools
		stages []store.JobState
	}{
		{
			name: "7z while extracting",
			build: func(t *testing.T, dir string) {
				make7z(t, requireBinary(t, "7z", "7zz"), dir, "a.7z", map[string][]byte{"a.txt": []byte("a")})
			},
			tools:  func(t *testing.T, rec string) *Tools { return fake7z(t, hang(rec)) },
			stages: []store.JobState{stVerify, stExtract},
		},
		{
			name: "unrar while extracting",
			build: func(t *testing.T, dir string) {
				writeRAR5(t, dir, "a.rar", []rarEntry{{Name: "a.txt", Data: []byte("a")}})
			},
			tools:  func(t *testing.T, rec string) *Tools { return fakeUnrar(t, hang(rec)) },
			stages: []store.JobState{stVerify, stExtract},
		},
		{
			name: "par2 while verifying",
			build: func(t *testing.T, dir string) {
				writeTestFile(t, filepath.Join(dir, "set.par2"), []byte("index"))
				writeTestFile(t, filepath.Join(dir, "a.bin"), []byte("a"))
			},
			tools:  func(t *testing.T, rec string) *Tools { return fakePar2(t, hang(rec)) },
			stages: []store.JobState{stVerify},
		},
		{
			name: "par2 while repairing",
			build: func(t *testing.T, dir string) {
				writeTestFile(t, filepath.Join(dir, "set.par2"), []byte("index"))
				writeTestFile(t, filepath.Join(dir, "a.bin"), []byte("a"))
			},
			tools: func(t *testing.T, rec string) *Tools {
				return fakePar2(t, "case \"$1\" in\nv) exit 1;;\nesac\n"+hang(rec))
			},
			stages: []store.JobState{stVerify, stRepair},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := t.TempDir()
			e := newProcEnv(t, nil)
			tt.build(t, e.job.Dir)
			e.scan()
			e.tools = tt.tools(t, rec)
			before := e.before()

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			done := make(chan Outcome, 1)
			go func() { done <- e.processCtx(ctx) }()
			started := filepath.Join(rec, "started")
			deadline := time.Now().Add(10 * time.Second)
			for !fileExists(started) {
				select {
				case early := <-done:
					t.Fatalf("Process returned %+v before the tool started\nlog:\n%s", early, e.st.dump())
				case <-time.After(5 * time.Millisecond):
				}
				if time.Now().After(deadline) {
					t.Fatalf("the tool did not start\nlog:\n%s", e.st.dump())
				}
			}
			start := time.Now()
			cancel()

			var out Outcome
			select {
			case out = <-done:
			case <-time.After(20 * time.Second):
				t.Fatal("Process did not return after the context was cancelled")
			}
			if elapsed := time.Since(start); elapsed > 10*time.Second {
				t.Errorf("Process took %v to return after the cancel", elapsed)
			}

			e.wantNoOutcome(t, out)
			e.wantStages(t, tt.stages...)
			e.wantNothingMoved(t)
			// The job directory is as it was: _unpack is removed again.
			e.wantDirIs(t, before)
			if fileExists(filepath.Join(e.job.Dir, UnpackDir)) {
				t.Errorf("%s was left behind", UnpackDir)
			}
			pid, err := strconv.Atoi(strings.TrimSpace(string(readTestFile(t, filepath.Join(rec, "pid")))))
			if err != nil {
				t.Fatal(err)
			}
			deadline = time.Now().Add(5 * time.Second)
			for !pidGone(pid) && time.Now().Before(deadline) {
				time.Sleep(20 * time.Millisecond)
			}
			if !pidGone(pid) {
				t.Errorf("the child process %d of the tool is still running", pid)
				_ = syscall.Kill(pid, syscall.SIGKILL)
			}
		})
	}
}

func TestProcess_CancelBeforeMovingLosesNothing(t *testing.T) {
	// postproc.go: a cancelled move returns Outcome{}, not a failed job
	// (reasonMove), and the files are still in the job directory.
	e := newProcEnv(t, toolsWith(t))
	e.add("a.bin", pseudoRandom(2000, 17))
	before := e.before()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	out := e.processCtx(ctx)

	e.wantNoOutcome(t, out)
	e.wantDirIs(t, before)
}

func TestProcess_CancelDuringCleaningKeepsUnpack(t *testing.T) {
	// "removing _unpack (unless it is cleaning)": a retry of cleaning needs
	// what is left in it.
	e := newProcEnv(t, toolsWith(t))
	e.job.Start = stClean
	e.add("a.bin", []byte("a"))
	writeTestFile(t, filepath.Join(e.job.Dir, UnpackDir, "x.txt"), []byte("x"))
	before := e.before()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	out := e.processCtx(ctx)

	e.wantNoOutcome(t, out)
	e.wantDirIs(t, before)
}

// ---- 21. reporter errors ---------------------------------------------------------------------------------------------------

func TestProcess_ReporterStageErrorEndsTheRun(t *testing.T) {
	// Reporter.Stage: "An error stops Process, which returns an Outcome
	// with Status """. No later stage is entered and no later tool runs.
	tests := []struct {
		name      string
		rep       func(r *fakeReporter)
		verify    int // exit code of the fake "par2 v"
		stages    []store.JobState
		par2Calls int
	}{
		{"first stage", func(r *fakeReporter) { r.failAt = 1 }, 0, []store.JobState{stVerify}, 0},
		{"extracting", func(r *fakeReporter) { r.failAt = 2 }, 0, []store.JobState{stVerify, stExtract}, 1},
		{"cleaning", func(r *fakeReporter) { r.failAt = 3 }, 0, []store.JobState{stVerify, stExtract, stClean}, 1},
		{"repairing", func(r *fakeReporter) { r.failStage = stRepair }, 1, []store.JobState{stVerify, stRepair}, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := t.TempDir()
			real := toolsWith(t, ToolUnrar)
			e := newProcEnv(t, combine(recordingPar2(t, rec, fmt.Sprintf(`case "$1" in v) exit %d;; esac`, tt.verify)), real))
			tt.rep(e.rep)
			e.add("set.par2", []byte("index"))
			writeRAR5(t, e.job.Dir, "r.rar", []rarEntry{{Name: "x.txt", Data: []byte("x")}})
			e.scan()

			out := e.process()

			e.wantNoOutcome(t, out)
			e.wantStages(t, tt.stages...)
			if calls := par2Calls(t, rec); len(calls) != tt.par2Calls {
				t.Errorf("par2 calls = %q, want %d", calls, tt.par2Calls)
			}
			e.wantNothingMoved(t)
			if !fileExists(filepath.Join(e.job.Dir, "r.rar")) || !fileExists(filepath.Join(e.job.Dir, "set.par2")) {
				t.Error("files of the job are gone")
			}
			if tt.name == "extracting" && fileExists(filepath.Join(e.job.Dir, UnpackDir)) {
				t.Error("extraction started although Stage(extracting) failed")
			}
		})
	}
}

// ---- 22. the move --------------------------------------------------------------------------------------------------------------

func TestProcess_SetOutputPathIsSavedBeforeAnythingMoves(t *testing.T) {
	// docs/postproc.md: "Save it with store.SetOutputPath before moving
	// anything"; the destination is claimed (it exists, empty) by then.
	e := newProcEnv(t, toolsWith(t))
	data := pseudoRandom(2000, 18)
	e.add("a.bin", data)
	var (
		called       int
		destEntries  = -1
		jobDirFiles  map[string][]byte
		savedPathDir bool
	)
	e.st.onSetOutputPath = func(path string) {
		called++
		if info, err := os.Stat(path); err == nil && info.IsDir() {
			savedPathDir = true
		}
		if entries, err := os.ReadDir(path); err == nil {
			destEntries = len(entries)
		}
		jobDirFiles = treeFiles(t, e.job.Dir)
	}

	out := e.process()

	e.wantCompleted(t, out, e.dest())
	if called != 1 {
		t.Fatalf("SetOutputPath called %d times, want 1", called)
	}
	if !savedPathDir || destEntries != 0 {
		t.Errorf("at SetOutputPath the destination was a folder = %v with %d entries, want a claimed, empty folder", savedPathDir, destEntries)
	}
	if !bytes.Equal(jobDirFiles["a.bin"], data) {
		t.Error("a.bin was already moved when SetOutputPath ran")
	}
}

func TestProcess_FailedMoveFailsTheJob(t *testing.T) {
	// postproc.go: "A failed move fails the job (reasonMove)"; docs: "Failed
	// jobs are never moved: their files stay in the incomplete folder".
	if os.Geteuid() == 0 {
		t.Skip("a read-only folder does not stop root")
	}
	e := newProcEnv(t, toolsWith(t))
	e.add("a.bin", pseudoRandom(2000, 19))
	before := e.before()
	var dest string
	e.st.onSetOutputPath = func(path string) {
		dest = path
		if err := os.Chmod(path, 0o500); err != nil {
			t.Error(err)
		}
		t.Cleanup(func() { _ = os.Chmod(path, 0o755) })
	}

	out := e.process()

	e.wantStages(t, stVerify, stExtract, stClean)
	e.wantFailedStage(t, out, stClean)
	// reasonMove ends in the error text; everything before it is fixed.
	if want := fmt.Sprintf(reasonMove, dest, ""); !strings.HasPrefix(out.FailureReason, want) {
		t.Errorf("FailureReason = %q, want it to start with %q (reasonMove)", out.FailureReason, want)
	}
	e.wantDirIs(t, before)
}

func TestProcess_DestinationThatCannotBeClaimedFailsTheJob(t *testing.T) {
	// The category folder is a file, so the destination cannot be created.
	e := newProcEnv(t, toolsWith(t))
	e.category("TV", "TV", true)
	writeTestFile(t, filepath.Join(e.job.CompletedDir, "TV"), []byte("a file"))
	e.add("a.bin", pseudoRandom(2000, 20))
	before := e.before()

	out := e.process()

	e.wantStages(t, stVerify, stExtract, stClean)
	e.wantFailedStage(t, out, stClean)
	e.wantDirIs(t, before)
}

// ---- real-world quirk: extraction of what par2 repaired ------------------------------------------------------------------------

func TestProcess_ExtractFailureReasonNamesTheArchive(t *testing.T) {
	// reasonExtract: "Extracting %s failed: %s" with the first volume and
	// the tool's last non-empty output line. The fake unrar fails with a CRC
	// error (exit 3).
	e := newProcEnv(t, nil)
	writeRAR5(t, e.job.Dir, "a.rar", []rarEntry{{Name: "a.txt", Data: []byte("hello")}})
	e.scan()
	e.tools = fakeUnrar(t, `echo 'first line'; echo 'a.txt - CRC failed'; echo; exit 3`)
	before := e.before()

	out := e.process()

	e.wantStages(t, stVerify, stExtract)
	e.wantFailed(t, out, stExtract, fmt.Sprintf(reasonExtract, "a.rar", "a.txt - CRC failed"))
	if !strings.Contains(out.FailureOutput, "a.txt - CRC failed") {
		t.Errorf("FailureOutput = %q, want the output of unrar", out.FailureOutput)
	}
	e.wantDirIs(t, before)
}

// ---- review follow-ups -------------------------------------------------------

func TestProcess_DamagedArticlesNeedPar2(t *testing.T) {
	// postproc.go: DamagedArticles count like missing ones.
	t.Run("no index", func(t *testing.T) {
		e := newProcEnv(t, allTools(t))
		e.add("a.bin", []byte("a"))
		e.job.DamagedArticles = 4
		out := e.process()
		e.wantFailed(t, out, stVerify, fmt.Sprintf(reasonDamagedNoPar2, 4))
		e.wantNothingMoved(t)
	})
	t.Run("par2 not installed", func(t *testing.T) {
		e := newProcEnv(t, toolsWith(t))
		e.add("set.par2", []byte("index"))
		e.add("a.bin", []byte("a"))
		e.job.DamagedArticles = 1
		out := e.process()
		e.wantFailed(t, out, stVerify, reasonPar2Missing)
	})
}

func TestProcess_FoldersOfTheSameNameFromTwoSetsAreMerged(t *testing.T) {
	// Every set extracts into its own folder; folders of the same name are
	// merged as one shared extraction would, and a folder name with a dot
	// is not split.
	e := newProcEnv(t, toolsWith(t, ToolUnrar))
	writeRAR5(t, e.job.Dir, "a.rar", []rarEntry{{Name: "Subs/en.srt", Data: []byte("en")}, {Name: "Sub.Folder/x", Data: []byte("x")}})
	writeRAR5(t, e.job.Dir, "b.rar", []rarEntry{{Name: "Subs/de.srt", Data: []byte("de")}, {Name: "Sub.Folder/y", Data: []byte("y")}})
	e.scan()

	out := e.process()

	e.wantCompleted(t, out, e.dest())
	assertFiles(t, e.dest(), map[string][]byte{
		"Subs/en.srt": []byte("en"), "Subs/de.srt": []byte("de"),
		"Sub.Folder/x": []byte("x"), "Sub.Folder/y": []byte("y"),
	})
}

func TestProcess_ResumeAtCleaningRemovesPartialCopies(t *testing.T) {
	// move.go: a copy to another file system is made in partialDir and
	// renamed when complete; a resumed cleaning removes what a crash left.
	// Content with the staging prefix is kept.
	e := newProcEnv(t, toolsWith(t))
	e.job.Start = stClean
	dest := filepath.Join(e.job.CompletedDir, "Some.Release")
	e.job.OutputPath = dest
	writeTestFile(t, filepath.Join(partialDir(dest), "movie.mkv"), []byte("trunc"))
	e.add("movie.mkv", []byte("the whole movie"))
	e.add(partialPrefix+"x", []byte("content"))

	out := e.process()

	e.wantCompleted(t, out, dest)
	assertFiles(t, dest, map[string][]byte{"movie.mkv": []byte("the whole movie"), partialPrefix + "x": []byte("content")})
	if _, err := os.Lstat(partialDir(dest)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("staging folder: %v, want it removed", err)
	}
}

func TestProcess_ResumeAtCleaningDoesNotCopyAMovedFileAgain(t *testing.T) {
	// A crash after a copy was renamed into place but before the source
	// was removed: the resumed cleaning removes the source, no ".2" copy.
	e := newProcEnv(t, toolsWith(t))
	e.job.Start = stClean
	dest := filepath.Join(e.job.CompletedDir, "Some.Release")
	e.job.OutputPath = dest
	writeTestFile(t, filepath.Join(dest, "movie.mkv"), []byte("the whole movie"))
	e.add("movie.mkv", []byte("the whole movie"))

	out := e.process()

	e.wantCompleted(t, out, dest)
	assertFiles(t, dest, map[string][]byte{"movie.mkv": []byte("the whole movie")})
}

func TestProcess_ArchiveFolderNamedLikeTheTemporaryFolder(t *testing.T) {
	// An archive folder ".nested-0" is extracted into the temporary folder
	// of the same name; it must be moved up, not merged into itself.
	e := newProcEnv(t, toolsWith(t, ToolUnrar))
	writeRAR5(t, e.job.Dir, "r.rar", []rarEntry{{Name: ".nested-0/x.txt", Data: []byte("x")}})
	e.scan()

	out := e.process()

	e.wantCompleted(t, out, e.dest())
	got := treeFiles(t, e.dest())
	if len(got) != 1 {
		t.Errorf("destination holds %v, want x.txt in one folder", sortedKeys(got))
	}
}

func TestProcess_ObfuscatedPar2FilesAreJunk(t *testing.T) {
	// A par2 file whose NZB kind says par2 but whose name does not is not
	// moved when cleanup is on.
	e := newProcEnv(t, toolsWith(t))
	e.add("a.bin", []byte("a"))
	writeTestFile(t, filepath.Join(e.job.Dir, "a8f7e6d5"), []byte("PAR2"))
	e.job.Files = append(e.job.Files, File{Name: "a8f7e6d5", Kind: nzb.KindPar2Volume})

	out := e.process()

	e.wantCompleted(t, out, e.dest())
	assertFiles(t, e.dest(), map[string][]byte{"a.bin": []byte("a")})
}

func TestProcess_ArchiveNameWithLeadingDash(t *testing.T) {
	// A name that starts with "-" is passed as "./name", not rejected.
	e := newProcEnv(t, toolsWith(t, ToolUnrar))
	writeRAR5(t, e.job.Dir, "-release.rar", []rarEntry{{Name: "x.txt", Data: []byte("x")}})
	e.scan()

	out := e.process()

	e.wantCompleted(t, out, e.dest())
	assertFiles(t, e.dest(), map[string][]byte{"x.txt": []byte("x")})
}

func TestProcess_CancelAfterReachingCleaningKeepsUnpack(t *testing.T) {
	// A run that started at verifying and is stopped in cleaning keeps
	// _unpack: the stage is cleaning, which restarts at cleaning.
	e := newProcEnv(t, toolsWith(t, ToolUnrar))
	writeRAR5(t, e.job.Dir, "r.rar", []rarEntry{{Name: "x.txt", Data: []byte("x")}})
	e.scan()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	e.st.onSetOutputPath = func(string) { cancel() }

	out := e.processCtx(ctx)

	e.wantNoOutcome(t, out)
	if _, err := os.Stat(filepath.Join(e.job.Dir, UnpackDir, "x.txt")); err != nil {
		t.Errorf("_unpack/x.txt: %v, want it kept for the resumed cleaning", err)
	}
}

func TestProcess_SetOutputPathErrorGivesNoOutcomeAndFreesTheFolder(t *testing.T) {
	// Without the saved path a restart would claim another folder: the
	// claimed one is removed and the engine runs cleaning again.
	e := newProcEnv(t, toolsWith(t))
	e.add("a.bin", []byte("a"))
	before := e.before()
	e.st.errOutput = errors.New("disk I/O error")

	out := e.process()

	e.wantNoOutcome(t, out)
	e.wantDirIs(t, before)
	if entries, err := os.ReadDir(e.job.CompletedDir); err != nil || len(entries) != 0 {
		t.Errorf("completed folder holds %v (%v), want nothing", entries, err)
	}
}

func TestProcess_ResumeAtCleaningKeepsADifferentFileOfTheSameSize(t *testing.T) {
	// alreadyMoved compares bytes: a different file of the same name and
	// size at the destination is not taken for the finished copy.
	e := newProcEnv(t, toolsWith(t))
	e.job.Start = stClean
	dest := filepath.Join(e.job.CompletedDir, "Some.Release")
	e.job.OutputPath = dest
	writeTestFile(t, filepath.Join(dest, "info.nfo"), []byte("first"))
	e.add("info.nfo", []byte("other"))

	out := e.process()

	e.wantCompleted(t, out, dest)
	assertFiles(t, dest, map[string][]byte{"info.nfo": []byte("first"), "info.2.nfo": []byte("other")})
}

func TestProcess_FreeDiskSpaceCapsTheUnpack(t *testing.T) {
	// postproc.go: the limit is min(ratio cap − bytes in _unpack, free disk
	// space); ErrUnpackTooLarge with the free space as the smaller limit
	// fails with reasonNoSpace. A failed free-space lookup leaves only the
	// ratio cap.
	data := pseudoRandom(4000, 11)
	for _, tt := range []struct {
		name string
		free func(string) (int64, error)
		want string // "" = completed
	}{
		{"less free space than the archive", func(string) (int64, error) { return 3000, nil }, reasonNoSpace},
		{"no free space at all", func(string) (int64, error) { return 0, nil }, reasonNoSpace},
		{"enough free space", func(string) (int64, error) { return 5000, nil }, ""},
		{"free space unknown", func(string) (int64, error) { return 0, errors.New("statfs failed") }, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e := newProcEnv(t, toolsWith(t, ToolUnrar))
			writeRAR5(t, e.job.Dir, "a.rar", []rarEntry{{Name: "a.bin", Data: data}})
			e.scan()
			e.job.SizeBytes = 1 << 20 // the ratio cap is far above the archive
			e.free = tt.free
			before := e.before()

			out := e.process()

			if tt.want == "" {
				e.wantCompleted(t, out, e.dest())
				assertFiles(t, e.dest(), map[string][]byte{"a.bin": data})
				return
			}
			e.wantStages(t, stVerify, stExtract)
			e.wantFailed(t, out, stExtract, tt.want)
			e.wantDirIs(t, before)
			e.wantNothingMoved(t)
		})
	}
}

// ---- par2 index missing on disk -------------------------------------------------------------

func TestProcess_MissingIndexWithHeldBackVolumesFetchesTheSmallest(t *testing.T) {
	// The index article was missing on every server, so the index is not
	// on disk, but recovery volumes are held back. A volume carries the
	// critical packets too, so Process asks for the blocks of the smallest
	// held-back volume: the engine's pickRecovery then releases exactly
	// that one volume.
	e := newProcEnv(t, allTools(t))
	e.add("a.bin", pseudoRandom(3000, 1))
	e.job.Files = append(e.job.Files, File{Name: "set.par2", Kind: nzb.KindPar2Index})
	e.addHeldBack("set.vol03+04.par2", 4)
	e.addHeldBack("set.vol00+01.par2", 1)
	e.addHeldBack("set.vol01+02.par2", 2)
	e.job.MissingArticles, e.job.TotalArticles = 1, 10
	before := e.before()

	out := e.process()

	e.wantStages(t, stVerify)
	if want := (Outcome{Status: store.StateDownloading, NeedBlocks: 1}); out != want {
		t.Fatalf("Outcome = %+v, want %+v\nlog:\n%s", out, want, e.st.dump())
	}
	e.wantDirIs(t, before)
	e.wantNothingMoved(t)
}

func TestProcess_MissingIndexHeldBackVolumeWithoutABlockCountAsksForAll(t *testing.T) {
	// A held-back volume whose name has no block count: ask for all.
	e := newProcEnv(t, allTools(t))
	e.add("a.bin", []byte("a"))
	e.addHeldBack("set.vol.par2", 0)
	e.job.Files[len(e.job.Files)-1].Kind = nzb.KindPar2Volume
	e.job.MissingArticles = 1

	out := e.process()

	if want := (Outcome{Status: store.StateDownloading, NeedBlocks: 0}); out != want {
		t.Fatalf("Outcome = %+v, want %+v\nlog:\n%s", out, want, e.st.dump())
	}
}

func TestProcess_MissingIndexWithoutHeldBackVolumesFails(t *testing.T) {
	// Neither an index nor a held-back volume: the M2 reason.
	e := newProcEnv(t, allTools(t))
	e.add("a.bin", []byte("a"))
	e.job.Files = append(e.job.Files, File{Name: "set.par2", Kind: nzb.KindPar2Index})
	e.job.MissingArticles, e.job.TotalArticles = 1, 10

	out := e.process()

	e.wantFailed(t, out, stVerify, fmt.Sprintf(reasonNoPar2, 1, 10))
}

func TestProcess_MissingIndexWithHeldBackVolumesButNoPar2Fails(t *testing.T) {
	// Fetching a volume is no use without par2.
	e := newProcEnv(t, toolsWith(t))
	e.add("a.bin", []byte("a"))
	e.addHeldBack("set.vol00+01.par2", 1)
	e.job.MissingArticles = 1

	out := e.process()

	e.wantFailed(t, out, stVerify, reasonPar2Missing)
}

func TestProcess_MissingIndexWithNothingMissingDoesNotFetch(t *testing.T) {
	// Nothing to repair: no index is needed and nothing is fetched.
	e := newProcEnv(t, allTools(t))
	e.add("a.bin", []byte("a"))
	e.addHeldBack("set.vol00+01.par2", 1)

	out := e.process()

	e.wantCompleted(t, out, e.dest())
}

func TestProcess_VerifiesWithAVolumeWhenTheIndexIsMissing(t *testing.T) {
	// The second Process call after the engine released a volume: the
	// index is still missing, the volume is on disk; par2 verifies and
	// repairs with the volume as its par2 file.
	e := newProcEnv(t, toolsWith(t, ToolPar2))
	orig := makePar2Set(t, e.job.Dir, requireBinary(t, "par2"), 10, "a.bin", "b.bin")
	if err := os.Remove(filepath.Join(e.job.Dir, "set.par2")); err != nil {
		t.Fatal(err)
	}
	damageBlocks(t, filepath.Join(e.job.Dir, "a.bin"), 2, 3)
	e.scan()
	e.job.Files = append(e.job.Files, File{Name: "set.par2", Kind: nzb.KindPar2Index})
	e.job.MissingArticles, e.job.TotalArticles = 1, 40

	out := e.process()

	e.wantStages(t, stVerify, stRepair, stExtract, stClean)
	e.wantCompleted(t, out, e.dest())
	assertFiles(t, e.dest(), orig)
}

func TestProcess_DamagedIndexWithHeldBackVolumesFetchesOne(t *testing.T) {
	// The index is on disk but its critical packets are gone (par2 exit 4,
	// "Main packet not found"): with volumes held back, one is fetched;
	// par2 reads the critical packets from it on the next verify.
	e := newProcEnv(t, fakePar2(t, `echo 'Main packet not found.'; exit 4`))
	e.add("set.par2", make([]byte, 100))
	e.add("a.bin", []byte("a"))
	e.addHeldBack("set.vol01+02.par2", 2)
	e.addHeldBack("set.vol00+01.par2", 1)
	e.job.MissingArticles = 1

	out := e.process()

	if want := (Outcome{Status: store.StateDownloading, NeedBlocks: 1}); out != want {
		t.Fatalf("Outcome = %+v, want %+v\nlog:\n%s", out, want, e.st.dump())
	}
}

func TestProcess_MissingIndexOfOneSetOfTwoFetchesAVolumeOfThatSet(t *testing.T) {
	// Two par2 sets: cd1 has its index on disk, cd2's index was missing on
	// every server and its volumes are held back. cd2 is not covered, so a
	// volume of cd2 (not of cd1) is fetched before anything is verified.
	rec := t.TempDir()
	e := newProcEnv(t, recordingPar2(t, rec, `exit 0`))
	e.add("cd1.par2", []byte("index"))
	e.add("a.bin", []byte("a"))
	e.addHeldBack("cd1.vol00+01.par2", 1)
	e.addHeldBack("cd2.vol00+02.par2", 2)
	e.addHeldBack("cd2.vol02+04.par2", 4)
	e.job.MissingArticles = 1

	out := e.process()

	if want := (Outcome{Status: store.StateDownloading, NeedBlocks: 2}); out != want {
		t.Fatalf("Outcome = %+v, want %+v\nlog:\n%s", out, want, e.st.dump())
	}
	if calls := par2Calls(t, rec); len(calls) != 0 {
		t.Errorf("par2 ran %v, want no verify before the volume is fetched", calls)
	}
}

func TestProcess_DamagedIndexFetchesOnlyAVolumeOfItsSet(t *testing.T) {
	// par2 exit 4 for cd1's index while only cd2's volumes are held back:
	// a volume of another set does not help, the verify fails.
	e := newProcEnv(t, fakePar2(t, `echo 'Main packet not found.'; exit 4`))
	e.add("cd1.par2", make([]byte, 100))
	e.add("cd2.par2", []byte("index"))
	e.add("a.bin", []byte("a"))
	e.addHeldBack("cd2.vol00+01.par2", 1)
	e.job.MissingArticles = 1

	out := e.process()

	e.wantFailed(t, out, stVerify, fmt.Sprintf(reasonVerify, 4))
}

func TestProcess_LoggedExtractCommandIsTheOneThatRuns(t *testing.T) {
	// The logged command must be the command Extract runs: for 7z the -o
	// path is relative to the job directory (a "*" in an absolute path
	// would be expanded by 7z).
	e := newProcEnv(t, toolsWith(t, ToolSevenZip))
	writeTestFile(t, filepath.Join(e.job.Dir, "a.zip"), zipBytes(t, map[string][]byte{"x.txt": []byte("x")}))
	e.scan()

	out := e.process()

	e.wantCompleted(t, out, e.dest())
	var cmd string
	for _, l := range e.st.lines(stExtract, "info") {
		if strings.Contains(l, " x -y -bd ") {
			cmd = l
		}
	}
	if cmd == "" {
		t.Fatalf("no 7z command in the log:\n%s", e.st.dump())
	}
	if want := "-o" + UnpackDir + "/.nested-0 "; !strings.Contains(cmd, want) {
		t.Errorf("logged command %q, want the relative %q", cmd, want)
	}
	if strings.Contains(cmd, e.job.Dir) {
		t.Errorf("logged command %q contains the absolute job directory", cmd)
	}
}

// ---- files no par2 set protects --------------------------------------------------------------

// setBad sets BadArticles of the named files in e.job.Files.
func (e *procEnv) setBad(bad map[string]int) {
	for i, f := range e.job.Files {
		if n, ok := bad[f.Name]; ok {
			e.job.Files[i].BadArticles = n
		}
	}
	for _, n := range bad {
		e.job.MissingArticles += n
	}
}

func TestProcess_BadArticlesOutsideEveryPar2SetFail(t *testing.T) {
	// a.bin and b.bin are in the par2 set, c.bin and d.bin are not. A bad
	// article in an unprotected file fails the job. a.bin is damaged, so
	// the check runs after the repair (only the repair names a target
	// without any block left).
	tests := []struct {
		name   string
		bad    map[string]int
		reason string
	}{
		{"one unprotected file", map[string]int{"c.bin": 2}, fmt.Sprintf(reasonUnprotected, "c.bin")},
		{"two unprotected files", map[string]int{"d.bin": 1, "c.bin": 1, "a.bin": 1}, fmt.Sprintf(reasonUnprotectedMany, "c.bin", 1)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newProcEnv(t, toolsWith(t, ToolPar2))
			makePar2Set(t, e.job.Dir, requireBinary(t, "par2"), 10, "a.bin", "b.bin")
			e.add("c.bin", []byte("c data"))
			e.add("d.bin", []byte("d data"))
			damageBlocks(t, filepath.Join(e.job.Dir, "a.bin"), 1, 1)
			e.scan()
			e.setBad(tt.bad)

			out := e.process()

			e.wantStages(t, stVerify, stRepair)
			e.wantFailed(t, out, stRepair, tt.reason)
			e.wantNothingMoved(t)
		})
	}
}

func TestProcess_BadArticlesInsideThePar2SetAreRepaired(t *testing.T) {
	// The bad articles are in a protected file and in a misnamed file that
	// par2 matches to a target: the job is repaired and completes.
	e := newProcEnv(t, toolsWith(t, ToolPar2))
	orig := makePar2Set(t, e.job.Dir, requireBinary(t, "par2"), 10, "a.bin", "b.bin")
	if err := os.Rename(filepath.Join(e.job.Dir, "b.bin"), filepath.Join(e.job.Dir, "obf123")); err != nil {
		t.Fatal(err)
	}
	damageBlocks(t, filepath.Join(e.job.Dir, "a.bin"), 1, 2)
	damageBlocks(t, filepath.Join(e.job.Dir, "obf123"), 3, 1)
	e.add("info.nfo", []byte("nfo"))
	e.scan()
	e.setBad(map[string]int{"a.bin": 2, "obf123": 1})

	out := e.process()

	e.wantStages(t, stVerify, stRepair, stExtract, stClean)
	e.wantCompleted(t, out, e.dest())
	assertFiles(t, e.dest(), merge(orig, map[string][]byte{"info.nfo": []byte("nfo")}))
}

func TestProcess_BadArticlesInAMissingProtectedFile(t *testing.T) {
	// A protected file whose articles were all missing is not on disk; par2
	// reports it as a missing target, so it is protected.
	e := newProcEnv(t, toolsWith(t, ToolPar2))
	orig := makePar2Set(t, e.job.Dir, requireBinary(t, "par2"), 30, "a.bin", "b.bin")
	e.scan()
	if err := os.Remove(filepath.Join(e.job.Dir, "b.bin")); err != nil {
		t.Fatal(err)
	}
	e.setBad(map[string]int{"b.bin": 25})

	out := e.process()

	e.wantCompleted(t, out, e.dest())
	assertFiles(t, e.dest(), orig)
}

func TestProcess_BadArticlesInPar2FilesAreNotChecked(t *testing.T) {
	// A damaged recovery volume is not data: it is not protected by the
	// set, and par2 copes with it.
	e := newProcEnv(t, toolsWith(t, ToolPar2))
	makePar2Set(t, e.job.Dir, requireBinary(t, "par2"), 10, "a.bin")
	e.scan()
	var vol string
	for _, f := range e.job.Files {
		if f.Kind == nzb.KindPar2Volume {
			vol = f.Name
		}
	}
	e.setBad(map[string]int{vol: 1})

	out := e.process()

	e.wantCompleted(t, out, e.dest())
}

func TestProcess_BadArticlesWithFakePar2Targets(t *testing.T) {
	// With a fake par2 the protected files come only from its "Target:"
	// lines (also with the "INFO: " prefix of newer builds).
	for _, line := range []string{`Target: "a.bin" - found.`, `INFO: Target: "a.bin" - found.`} {
		e := newProcEnv(t, fakePar2(t, "echo '"+line+"'; exit 0"))
		e.add("set.par2", []byte("index"))
		e.add("a.bin", []byte("a"))
		e.add("b.bin", []byte("b"))
		e.setBad(map[string]int{"a.bin": 1})

		out := e.process()
		e.wantCompleted(t, out, e.dest())
	}
}

func TestProcess_Par2OutputWithoutTargetLinesSkipsTheCheck(t *testing.T) {
	// par2 printed no per-file line we know (another build or version):
	// the check cannot tell what is protected, so it is skipped with a
	// warning instead of failing every damaged job.
	e := newProcEnv(t, fakePar2(t, `exit 0`))
	e.add("set.par2", []byte("index"))
	e.add("a.bin", []byte("a"))
	e.setBad(map[string]int{"a.bin": 1})

	out := e.process()

	e.wantCompleted(t, out, e.dest())
	e.wantLog(t, stVerify, "warn", "per-file")
}

func TestProcess_ObfuscatedBadFileIsACopyOfAnIncompleteTarget(t *testing.T) {
	// An obfuscated NZB name: par2 cannot tie the bad file to its target
	// when no block of it is left, but a target of the set is missing.
	// The repair decides; the bad copy is kept (a wrong guess must not
	// lose a file) with a warn line.
	for _, onDisk := range []bool{false, true} {
		t.Run(fmt.Sprintf("on disk=%v", onDisk), func(t *testing.T) {
			e := newProcEnv(t, toolsWith(t, ToolPar2))
			orig := makePar2Set(t, e.job.Dir, requireBinary(t, "par2"), 30, "a.bin", "b.bin")
			if err := os.Remove(filepath.Join(e.job.Dir, "b.bin")); err != nil {
				t.Fatal(err)
			}
			if onDisk {
				writeTestFile(t, filepath.Join(e.job.Dir, "a8f7e6"), make([]byte, len(orig["b.bin"])))
			}
			e.scan()
			if !onDisk {
				e.job.Files = append(e.job.Files, File{Name: "a8f7e6"})
			}
			e.setBad(map[string]int{"a8f7e6": 25})

			out := e.process()

			e.wantCompleted(t, out, e.dest())
			want := orig
			if onDisk {
				want = merge(orig, map[string][]byte{"a8f7e6": make([]byte, len(orig["b.bin"]))})
			}
			assertFiles(t, e.dest(), want)
			e.wantLog(t, stRepair, "warn", "a8f7e6")
		})
	}
}

func TestProcess_MoreBadFilesThanIncompleteTargetsFail(t *testing.T) {
	// One target is missing, but two unprotected files are bad: at least
	// one of them is not protected.
	e := newProcEnv(t, toolsWith(t, ToolPar2))
	makePar2Set(t, e.job.Dir, requireBinary(t, "par2"), 30, "a.bin", "b.bin")
	if err := os.Remove(filepath.Join(e.job.Dir, "b.bin")); err != nil {
		t.Fatal(err)
	}
	e.scan()
	e.job.Files = append(e.job.Files, File{Name: "x1"}, File{Name: "x2"})
	e.setBad(map[string]int{"x1": 3, "x2": 4})

	out := e.process()

	e.wantFailed(t, out, stRepair, fmt.Sprintf(reasonUnprotectedMany, "x1", 1))
}

func TestProcess_LooseMatchesAreNeitherProtectedNorJunk(t *testing.T) {
	// "from several target files" and a match on a file that is itself a
	// target of a set (a shared zero block) do not tie a file to a target:
	// such files are content after the repair and are not protected.
	verify := `printf '%s\n' 'Target: "a.bin" - damaged. Found 9 of 10 data blocks.' 'Target: "b.bin" - found.' 'File: "b.bin" - found 1 of 900 data blocks from "a.bin".' 'File: "z.img" - found 2 data blocks from several target files.' 'Repair is possible.'`
	body := `case "$1" in v) ` + verify + `; exit 1;; r) exit 0;; esac`
	e := newProcEnv(t, fakePar2(t, body))
	e.add("set.par2", []byte("index"))
	e.add("a.bin", []byte("a"))
	e.add("b.bin", []byte("b"))
	e.add("z.img", []byte("z"))
	// b.bin is damaged and tied to a.bin, but it is itself a target: it
	// is not a copy and stays content.
	e.setBad(map[string]int{"b.bin": 1})

	out := e.process()

	e.wantCompleted(t, out, e.dest())
	assertFiles(t, e.dest(), map[string][]byte{"a.bin": []byte("a"), "b.bin": []byte("b"), "z.img": []byte("z")})

	e2 := newProcEnv(t, fakePar2(t, body))
	e2.add("set.par2", []byte("index"))
	e2.add("a.bin", []byte("a"))
	e2.add("b.bin", []byte("b"))
	e2.add("z.img", []byte("z"))
	e2.setBad(map[string]int{"z.img": 1, "a.bin": 1})

	out = e2.process()

	e2.wantFailed(t, out, stRepair, fmt.Sprintf(reasonUnprotected, "z.img"))
}

func TestProcess_ATargetWithoutAnyBlockLeftIsProtected(t *testing.T) {
	// par2 v -q shows a target with no block left only as `File: "b.bin"
	// - no data found.`; the repair names it ("Verifying repaired files:
	// Target: "b.bin" - found."). The check after the repair passes.
	e := newProcEnv(t, toolsWith(t, ToolPar2))
	orig := makePar2Set(t, e.job.Dir, requireBinary(t, "par2"), 30, "a.bin", "b.bin")
	writeTestFile(t, filepath.Join(e.job.Dir, "b.bin"), make([]byte, len(orig["b.bin"])))
	e.scan()
	e.setBad(map[string]int{"b.bin": 25})

	out := e.process()

	e.wantStages(t, stVerify, stRepair, stExtract, stClean)
	e.wantCompleted(t, out, e.dest())
	assertFiles(t, e.dest(), orig)
}

func TestProcess_AnIntactFileTiedToATargetIsNotJunk(t *testing.T) {
	// A file outside every set that par2 found a block of a target in
	// (a sample cut from the movie) is content: only damaged copies are
	// junk after the repair.
	verify := `printf '%s\n' 'Target: "movie.mkv" - damaged. Found 9 of 10 data blocks.' 'File: "sample.mkv" - found 1 of 10 data blocks from "movie.mkv".' 'Repair is possible.'`
	e := newProcEnv(t, fakePar2(t, `case "$1" in v) `+verify+`; exit 1;; r) echo 'Target: "movie.mkv" - found.'; exit 0;; esac`))
	e.add("set.par2", []byte("index"))
	e.add("movie.mkv", []byte("movie"))
	e.add("sample.mkv", []byte("sample"))
	e.setBad(map[string]int{"movie.mkv": 1})

	out := e.process()

	e.wantCompleted(t, out, e.dest())
	assertFiles(t, e.dest(), map[string][]byte{"movie.mkv": []byte("movie"), "sample.mkv": []byte("sample")})
}

func TestProcess_UnprotectedFileFailsInVerifyingWhenTheSetIsComplete(t *testing.T) {
	// Every set verifies complete, so par2 named every target: the check
	// runs right after the verify and fails before anything changes.
	e := newProcEnv(t, toolsWith(t, ToolPar2))
	makePar2Set(t, e.job.Dir, requireBinary(t, "par2"), 10, "a.bin", "b.bin")
	e.add("c.bin", []byte("c data"))
	e.scan()
	e.setBad(map[string]int{"c.bin": 1})
	before := e.before()

	out := e.process()

	e.wantStages(t, stVerify)
	e.wantFailed(t, out, stVerify, fmt.Sprintf(reasonUnprotected, "c.bin"))
	e.wantDirIs(t, before)
}

// ---- accepted renamed copies after a restart ------------------------------------------------

// obfuscatedJob is a par2 set of a.bin and b.bin whose b.bin article was
// missing everywhere under the obfuscated NZB name "a8f7e6": b.bin is not
// on disk, a8f7e6 was never created.
func obfuscatedJob(t *testing.T) (*procEnv, map[string][]byte) {
	t.Helper()
	e := newProcEnv(t, toolsWith(t, ToolPar2))
	orig := makePar2Set(t, e.job.Dir, requireBinary(t, "par2"), 30, "a.bin", "b.bin")
	if err := os.Remove(filepath.Join(e.job.Dir, "b.bin")); err != nil {
		t.Fatal(err)
	}
	e.scan()
	e.job.Files = append(e.job.Files, File{Name: "a8f7e6"})
	e.setBad(map[string]int{"a8f7e6": 25})
	return e, orig
}

func TestProcess_AcceptedCopySurvivesARestartAfterTheRepair(t *testing.T) {
	// The first run repairs b.bin and takes a8f7e6 for its renamed copy;
	// it is stopped before extracting. The restart verifies again: b.bin
	// is complete now and par2 ties nothing to a8f7e6, but the accepted
	// copy was recorded, so the job completes.
	e, orig := obfuscatedJob(t)
	e.rep.failStage = stExtract

	out := e.process()

	e.wantNoOutcome(t, out)
	e.wantStages(t, stVerify, stRepair, stExtract) // extracting is refused

	e.rep = &fakeReporter{}
	e.job.Start = stVerify
	out = e.process()

	e.wantStages(t, stVerify, stExtract, stClean)
	e.wantCompleted(t, out, e.dest())
	// The record is not content.
	assertFiles(t, e.dest(), orig)
	if got := treeFiles(t, e.dest()); len(got) != len(orig) {
		t.Errorf("destination holds %v, want only %v", sortedKeys(got), sortedKeys(orig))
	}
}

// acceptAndStop runs the obfuscated job up to an accepted repair and stops
// it before extracting, leaving the record in the job folder.
func acceptAndStop(t *testing.T) *procEnv {
	t.Helper()
	e, _ := obfuscatedJob(t)
	e.rep.failStage = stExtract
	if out := e.process(); out.Status != "" {
		t.Fatalf("first run: Outcome = %+v, want none\n%s", out, e.st.dump())
	}
	if _, err := os.Stat(filepath.Join(e.job.Dir, copiesFile)); err != nil {
		t.Fatalf("no record after the accepted repair: %v", err)
	}
	e.rep = &fakeReporter{}
	e.job.Start = stVerify
	return e
}

func TestProcess_RecordIsVoidOnceTheCopyChanged(t *testing.T) {
	// A retried download fetched some articles of a8f7e6: the file exists
	// now, par2 ties none of it to b.bin, so it is no copy of b.bin. The
	// record was made for an absent file and does not hold any more.
	e := acceptAndStop(t)
	writeTestFile(t, filepath.Join(e.job.Dir, "a8f7e6"), pseudoRandom(5000, 77))

	out := e.process()

	e.wantFailed(t, out, stVerify, fmt.Sprintf(reasonUnprotected, "a8f7e6"))
}

func TestProcess_CorruptRecordIsIgnored(t *testing.T) {
	// An unreadable record accepts nothing (the check is only stricter).
	e := acceptAndStop(t)
	writeTestFile(t, filepath.Join(e.job.Dir, copiesFile), []byte("{not json"))

	out := e.process()

	e.wantFailed(t, out, stVerify, fmt.Sprintf(reasonUnprotected, "a8f7e6"))
}

func TestProcess_RecordNeedsItsTargetCompleteNow(t *testing.T) {
	// The recorded target b.bin is damaged again on the re-verify: the
	// record does not hold; the usual rules apply (b.bin is open again, so
	// a8f7e6 is taken for its copy once more and the repair runs).
	e := acceptAndStop(t)
	damageBlocks(t, filepath.Join(e.job.Dir, "b.bin"), 0, 1)

	out := e.process()

	e.wantStages(t, stVerify, stRepair, stExtract, stClean)
	e.wantCompleted(t, out, e.dest())
	e.wantLog(t, stRepair, "warn", "a8f7e6")
}

func TestProcess_Par2TargetNamedLikeTheRecordIsUnsafe(t *testing.T) {
	// A par2 set must not write our record: a target of that name fails
	// the job as unsafe.
	e := newProcEnv(t, fakePar2(t, `echo 'Target: "`+copiesFile+`" - missing.'; echo 'Repair is possible.'; exit 1`))
	e.add("set.par2", []byte("index"))
	e.add("a.bin", []byte("a"))

	out := e.process()

	e.wantFailed(t, out, stVerify, reasonUnsafePar2)
}

func TestProcess_RebuiltLookingTargetWithoutARecordIsNoProof(t *testing.T) {
	// The same state on disk without a recorded acceptance (b.bin complete
	// under a name that is not in the NZB, as after a repair that renamed
	// it into place and was stopped): a8f7e6, never created, is not
	// protected, and the job fails.
	e := newProcEnv(t, toolsWith(t, ToolPar2))
	makePar2Set(t, e.job.Dir, requireBinary(t, "par2"), 30, "a.bin", "b.bin")
	e.scan()
	e.job.Files = slices.DeleteFunc(e.job.Files, func(f File) bool { return f.Name == "b.bin" })
	e.job.Files = append(e.job.Files, File{Name: "a8f7e6"})
	e.setBad(map[string]int{"a8f7e6": 25})

	out := e.process()

	e.wantFailed(t, out, stVerify, fmt.Sprintf(reasonUnprotected, "a8f7e6"))
}

func TestProcess_RecordedCopyNeedsItsTargetComplete(t *testing.T) {
	// A record whose target is not complete on the re-verify does not
	// protect the file by itself (the usual rules apply).
	e := newProcEnv(t, toolsWith(t, ToolPar2))
	makePar2Set(t, e.job.Dir, requireBinary(t, "par2"), 30, "a.bin")
	e.scan()
	e.job.Files = append(e.job.Files, File{Name: "a8f7e6"})
	e.setBad(map[string]int{"a8f7e6": 25})
	writeTestFile(t, filepath.Join(e.job.Dir, copiesFile), []byte(`{"copies":[{"name":"a8f7e6","absent":true}],"targets":["gone.bin"]}`))

	out := e.process()

	e.wantFailed(t, out, stVerify, fmt.Sprintf(reasonUnprotected, "a8f7e6"))
}

func TestProcess_AcceptedCopyOnDiskSurvivesARestart(t *testing.T) {
	// A few bytes of a8f7e6 arrived, but no whole par2 block: it is on
	// disk, untied, and taken for b.bin's copy. Recorded with its size
	// and mtime, it is still accepted after the restart.
	e, orig := obfuscatedJob(t)
	partial := pseudoRandom(100, 91)
	writeTestFile(t, filepath.Join(e.job.Dir, "a8f7e6"), partial)
	e.rep.failStage = stExtract
	if out := e.process(); out.Status != "" {
		t.Fatalf("first run: Outcome = %+v, want none\n%s", out, e.st.dump())
	}
	e.rep = &fakeReporter{}
	e.job.Start = stVerify

	out := e.process()

	e.wantCompleted(t, out, e.dest())
	assertFiles(t, e.dest(), merge(orig, map[string][]byte{"a8f7e6": partial}))
}

func TestProcess_Par2TargetNamedLikeTheRecordIsUnsafeInRepair(t *testing.T) {
	// The verify does not name the target (no block of it left); the
	// repair does, also as "./.ds-copies.json".
	for _, name := range []string{copiesFile, "./" + copiesFile} {
		t.Run(name, func(t *testing.T) {
			body := `case "$1" in v) echo 'Target: "a.bin" - damaged. Found 1 of 2 data blocks.'; exit 1;; r) echo 'Target: "` + name + `" - found.'; exit 0;; esac`
			e := newProcEnv(t, fakePar2(t, body))
			e.add("set.par2", []byte("index"))
			e.add("a.bin", []byte("a"))

			out := e.process()

			e.wantFailed(t, out, stRepair, reasonUnsafePar2)
		})
	}
}

// ---- the record across pauses and restarts --------------------------------------------------

// par2SetNamed creates the par2 set index (e.g. "cd2.par2") over names,
// which are written with random data; it returns their contents.
func par2SetNamed(t *testing.T, dir, index string, recovery int, seed uint32, names ...string) map[string][]byte {
	t.Helper()
	orig := map[string][]byte{}
	for i, n := range names {
		orig[n] = pseudoRandom(par2FileSize, seed+uint32(i))
		writeTestFile(t, filepath.Join(dir, n), orig[n])
	}
	args := append([]string{"c", "-q", "-s" + strconv.Itoa(par2BlockSize), "-c" + strconv.Itoa(recovery), "-n1", index}, names...)
	if out, code := runCmd(t, dir, requireBinary(t, "par2"), args...); code != 0 {
		t.Fatalf("par2 c exit %d:\n%s", code, out)
	}
	return orig
}

func TestProcess_PauseDuringTheSecondRepairKeepsTheFirstAcceptance(t *testing.T) {
	// Two sets: cd1's b.bin is missing and a8f7e6 (never created) is taken
	// for its copy; cd2's c.bin is damaged. The run is paused while cd2 is
	// repaired. On resume cd1 verifies complete, so only a record written
	// after cd1's repair keeps a8f7e6 accepted.
	realPar2 := requireBinary(t, "par2")
	e := newProcEnv(t, toolsWith(t))
	o1 := par2SetNamed(t, e.job.Dir, "cd1.par2", 30, 11, "a.bin", "b.bin")
	o2 := par2SetNamed(t, e.job.Dir, "cd2.par2", 10, 21, "c.bin", "d.bin")
	if err := os.Remove(filepath.Join(e.job.Dir, "b.bin")); err != nil {
		t.Fatal(err)
	}
	damageBlocks(t, filepath.Join(e.job.Dir, "c.bin"), 2, 1)
	e.scan()
	e.job.Files = append(e.job.Files, File{Name: "a8f7e6"})
	e.setBad(map[string]int{"a8f7e6": 25, "c.bin": 1})

	marker := filepath.Join(t.TempDir(), "cd2-repair")
	wrapper := versionScript(t, t.TempDir(), "par2", "par2 wrapper", `
if [ "$1" = r ] && [ "$3" = cd2.par2 ]; then : > `+marker+`; exec sleep 60; fi
exec `+realPar2+` "$@"`)
	e.tools = Discover(t.Context(), ToolPaths{Par2: wrapper})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() {
		deadline := time.Now().Add(20 * time.Second)
		for time.Now().Before(deadline) {
			if _, err := os.Stat(marker); err == nil {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		cancel()
	}()

	out := e.processCtx(ctx)

	e.wantNoOutcome(t, out)
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("the second repair did not start: %v\n%s", err, e.st.dump())
	}

	e.tools = toolsWith(t, ToolPar2)
	e.rep = &fakeReporter{}
	e.job.Start = stVerify
	out = e.process()

	e.wantCompleted(t, out, e.dest())
	assertFiles(t, e.dest(), merge(o1, o2))
}

// damagedCopyJob is a set of a.bin and b.bin whose b.bin arrived under the
// obfuscated name obf123 with a damaged block; a.bin is damaged too.
// After the repair obf123 is a damaged copy of b.bin: junk.
func damagedCopyJob(t *testing.T) (*procEnv, map[string][]byte) {
	t.Helper()
	e := newProcEnv(t, toolsWith(t, ToolPar2))
	orig := makePar2Set(t, e.job.Dir, requireBinary(t, "par2"), 10, "a.bin", "b.bin")
	if err := os.Rename(filepath.Join(e.job.Dir, "b.bin"), filepath.Join(e.job.Dir, "obf123")); err != nil {
		t.Fatal(err)
	}
	damageBlocks(t, filepath.Join(e.job.Dir, "a.bin"), 1, 2)
	damageBlocks(t, filepath.Join(e.job.Dir, "obf123"), 3, 1)
	e.scan()
	e.setBad(map[string]int{"a.bin": 2, "obf123": 1})
	return e, orig
}

func TestProcess_DamagedCopyStaysJunkAfterARestart(t *testing.T) {
	// The repair rebuilt b.bin from obf123; the run stops before
	// extracting (or before cleaning). The next run re-verifies a complete
	// set (par2 does not scan extra files then) or resumes cleaning: obf123
	// is still a damaged copy and not moved, and the job does not fail.
	for _, stop := range []store.JobState{stExtract, stClean} {
		t.Run(string(stop), func(t *testing.T) {
			e, orig := damagedCopyJob(t)
			e.rep.failStage = stop
			if out := e.process(); out.Status != "" {
				t.Fatalf("first run: Outcome = %+v, want none\n%s", out, e.st.dump())
			}
			e.rep = &fakeReporter{}
			e.job.Start = stVerify
			if stop == stClean {
				e.job.Start = stClean
			}

			out := e.process()

			e.wantCompleted(t, out, e.dest())
			assertFiles(t, e.dest(), orig)
			if got := treeFiles(t, e.dest()); len(got) != len(orig) {
				t.Errorf("destination holds %v, want only %v", sortedKeys(got), sortedKeys(orig))
			}
		})
	}
}

func TestProcess_AcceptedAndDamagedCopiesBothSurviveARestart(t *testing.T) {
	// One set: b.bin arrived as obf123 with a damaged block (tied, junk
	// after the repair), c.bin's articles under a8f7e6 were all missing
	// (accepted copy). Both must stay in the record through the run, so a
	// restart at verifying or at cleaning completes without moving obf123.
	for _, stop := range []store.JobState{stExtract, stClean} {
		t.Run(string(stop), func(t *testing.T) {
			e := newProcEnv(t, toolsWith(t, ToolPar2))
			orig := makePar2Set(t, e.job.Dir, requireBinary(t, "par2"), 30, "a.bin", "b.bin", "c.bin")
			if err := os.Rename(filepath.Join(e.job.Dir, "b.bin"), filepath.Join(e.job.Dir, "obf123")); err != nil {
				t.Fatal(err)
			}
			damageBlocks(t, filepath.Join(e.job.Dir, "obf123"), 3, 1)
			if err := os.Remove(filepath.Join(e.job.Dir, "c.bin")); err != nil {
				t.Fatal(err)
			}
			e.scan()
			e.job.Files = append(e.job.Files, File{Name: "a8f7e6"})
			e.setBad(map[string]int{"obf123": 1, "a8f7e6": 25})
			e.rep.failStage = stop
			if out := e.process(); out.Status != "" {
				t.Fatalf("first run: Outcome = %+v, want none\n%s", out, e.st.dump())
			}
			e.rep = &fakeReporter{}
			e.job.Start = stVerify
			if stop == stClean {
				e.job.Start = stClean
			}

			out := e.process()

			e.wantCompleted(t, out, e.dest())
			assertFiles(t, e.dest(), orig)
			if got := treeFiles(t, e.dest()); len(got) != len(orig) {
				t.Errorf("destination holds %v, want only %v", sortedKeys(got), sortedKeys(orig))
			}
		})
	}
}

func TestProcess_DamagedCopiesOfTwoSetsBothSurviveARestart(t *testing.T) {
	// Each of two sets has a damaged copy under an obfuscated name; the
	// second set's record write must not drop the first one's entry.
	e := newProcEnv(t, toolsWith(t, ToolPar2))
	o1 := par2SetNamed(t, e.job.Dir, "cd1.par2", 10, 31, "a.bin", "b.bin")
	o2 := par2SetNamed(t, e.job.Dir, "cd2.par2", 10, 41, "c.bin", "d.bin")
	for from, to := range map[string]string{"b.bin": "obf1", "d.bin": "obf2"} {
		if err := os.Rename(filepath.Join(e.job.Dir, from), filepath.Join(e.job.Dir, to)); err != nil {
			t.Fatal(err)
		}
		damageBlocks(t, filepath.Join(e.job.Dir, to), 2, 1)
	}
	e.scan()
	e.setBad(map[string]int{"obf1": 1, "obf2": 1})
	e.rep.failStage = stExtract
	if out := e.process(); out.Status != "" {
		t.Fatalf("first run: Outcome = %+v, want none\n%s", out, e.st.dump())
	}
	e.rep = &fakeReporter{}
	e.job.Start = stVerify

	out := e.process()

	e.wantCompleted(t, out, e.dest())
	want := merge(o1, o2)
	assertFiles(t, e.dest(), want)
	if got := treeFiles(t, e.dest()); len(got) != len(want) {
		t.Errorf("destination holds %v, want only %v", sortedKeys(got), sortedKeys(want))
	}
}
