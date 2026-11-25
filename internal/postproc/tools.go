package postproc

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// ToolName names an external tool.
type ToolName string

// The external tools.
const (
	ToolPar2     ToolName = "par2"
	ToolUnrar    ToolName = "unrar"
	ToolSevenZip ToolName = "7z"
)

// VersionTimeout bounds each version command during Discover.
const VersionTimeout = 5 * time.Second

// ToolPaths are the configured tool paths (config.yaml "tools"). "" means
// look the tool up on PATH: par2; unrar; 7z, then 7zz.
type ToolPaths struct {
	Par2     string
	Unrar    string
	SevenZip string
}

// ToolStatus is one tool as GET /api/tools reports it.
type ToolStatus struct {
	Name      ToolName
	Available bool
	// Path is the resolved binary, "" when not found.
	Path string
	// Version is the first non-empty line of the version command.
	Version string
	// Message says what is wrong when the tool is not available, and
	// which stage is disabled, in plain language.
	Message string
}

// Tools are the tools found at startup. A nil or missing tool disables
// only the stage that needs it.
type Tools struct {
	status []ToolStatus
}

// toolSpec describes how Discover finds one tool.
type toolSpec struct {
	name ToolName
	// configured is the path from config.yaml; "" means look up defaults.
	configured string
	// defaults are the file names looked up on PATH, in order.
	defaults []string
	// versionArgs are the arguments of the version command.
	versionArgs []string
	// disables says in plain language which stage is lost without the
	// tool.
	disables string
}

// Discover looks up each tool (exec.LookPath on the configured path or
// the default names) and runs its version command (par2 -V, unrar, 7z;
// docs/specs/external-tools.md, "Local checks") with VersionTimeout. It
// never fails: a missing or broken tool is reported in its ToolStatus
// and logged by the caller.
func Discover(ctx context.Context, paths ToolPaths) *Tools {
	specs := []toolSpec{
		{ToolPar2, paths.Par2, []string{"par2"}, []string{"-V"}, "Verify and repair are disabled."},
		{ToolUnrar, paths.Unrar, []string{"unrar"}, nil, "Extracting rar archives is disabled."},
		{ToolSevenZip, paths.SevenZip, []string{"7z", "7zz"}, nil, "Extracting 7z and zip archives is disabled."},
	}
	t := &Tools{status: make([]ToolStatus, 0, len(specs))}
	for _, s := range specs {
		t.status = append(t.status, discoverOne(ctx, s))
	}
	return t
}

func discoverOne(ctx context.Context, s toolSpec) ToolStatus {
	st := ToolStatus{Name: s.name}

	// A configured path is never replaced by a PATH lookup: the operator
	// asked for that binary.
	candidates := s.defaults
	if s.configured != "" {
		candidates = []string{s.configured}
	}
	var path string
	var lookErr error
	for _, c := range candidates {
		if path, lookErr = exec.LookPath(c); lookErr == nil {
			break
		}
	}
	if lookErr != nil {
		if s.configured != "" {
			st.Message = fmt.Sprintf("%s was not found or cannot be run. %s", s.configured, s.disables)
		} else {
			st.Message = fmt.Sprintf("%s is not installed. %s", s.name, s.disables)
		}
		return st
	}

	vctx, cancel := context.WithTimeout(ctx, VersionTimeout)
	defer cancel()
	out, code, err := runTool(vctx, path, "", s.versionArgs)
	switch {
	case err != nil:
		st.Message = fmt.Sprintf("%s did not answer its version command: %v. %s", s.name, err, s.disables)
		return st
	case code != 0:
		st.Message = fmt.Sprintf("%s version command exited with code %d. %s", s.name, code, s.disables)
		return st
	}
	// The tools run with the job directory as working directory, so a
	// relative configured path must be fixed now.
	abs, err := filepath.Abs(path)
	if err != nil {
		st.Message = fmt.Sprintf("%s: cannot make %q absolute: %v. %s", s.name, path, err, s.disables)
		return st
	}
	st.Available, st.Path = true, abs
	for _, line := range strings.Split(string(out), "\n") {
		if l := strings.TrimSpace(line); l != "" {
			st.Version = l
			break
		}
	}
	return st
}

// Status returns the status of par2, unrar and 7z, in that order.
func (t *Tools) Status() []ToolStatus {
	if t == nil {
		return nil
	}
	return t.status
}

// Path returns the resolved binary of a tool, or "" and false when it is
// not available.
func (t *Tools) Path(name ToolName) (string, bool) {
	if t == nil {
		return "", false
	}
	for _, s := range t.status {
		if s.Name == name && s.Available {
			return s.Path, true
		}
	}
	return "", false
}

const (
	// waitDelay bounds how long Wait lasts after a tool was killed while
	// a child of it still holds the output pipe (docs/postproc.md,
	// "Running the tools").
	waitDelay = 2 * time.Second
	// captureMax bounds the output kept in memory per call. It is larger
	// than MaxOutput so par2's "You need N more recovery blocks" line is
	// found even when many lines follow it.
	captureMax = 4 << 20
)

// tailBuffer is an io.Writer that keeps the last max bytes written.
type tailBuffer struct {
	buf []byte
	max int
}

func (b *tailBuffer) Write(p []byte) (int, error) {
	b.buf = append(b.buf, p...)
	if len(b.buf) > 2*b.max {
		n := copy(b.buf, b.buf[len(b.buf)-b.max:])
		b.buf = b.buf[:n]
	}
	return len(p), nil
}

// tail returns the last n bytes of b.
func tail(b []byte, n int) []byte {
	if len(b) > n {
		return b[len(b)-n:]
	}
	return b
}

// runTool runs bin with args in dir ("" = the current directory) with
// stdin empty and stdout and stderr merged. It returns the tail of the
// output and the exit code. A non-zero exit is not an error; err is set
// when the tool could not run or ctx ended (then it wraps
// context.Cause(ctx), so a caller that cancels with a cause can tell
// why).
func runTool(ctx context.Context, bin, dir string, args []string) (out []byte, code int, err error) {
	buf := &tailBuffer{max: captureMax}
	code, err = runToolTo(ctx, bin, dir, args, buf)
	return tail(buf.buf, captureMax), code, err
}

// runToolTo is runTool with the merged output going to w. w is written
// from one goroutine at a time.
//
// The tool gets a minimal environment, not the daemon's, and runs in its
// own process group that is killed as a whole, so helpers it started die
// with it.
func runToolTo(ctx context.Context, bin, dir string, args []string, w io.Writer) (code int, err error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	cmd.WaitDelay = waitDelay
	cmd.Env = toolEnv()
	setProcessGroup(cmd)
	cmd.Stdout, cmd.Stderr = w, w

	runErr := cmd.Run()
	if runErr == nil {
		return 0, nil
	}
	if ctx.Err() != nil {
		return -1, fmt.Errorf("stopped: %w", context.Cause(ctx))
	}
	var ee *exec.ExitError
	if errors.As(runErr, &ee) {
		return ee.ExitCode(), nil
	}
	return -1, fmt.Errorf("run %s: %w", filepath.Base(bin), runErr)
}

// toolEnv is the environment of a tool: a PATH to find helpers, HOME and
// TMPDIR for its own files, and a fixed locale so its output is English
// (the texts we match, docs/specs/external-tools.md "Verified output
// texts") and file names stay UTF-8. The daemon's other variables, such as
// the API key, do not reach the tools.
func toolEnv() []string {
	env := []string{"LC_ALL=C.UTF-8"}
	for _, k := range []string{"PATH", "HOME", "TMPDIR"} {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	return env
}

// checkArg rejects a file name that a tool would read as an option
// (argument injection through names that come from the NZB).
func checkArg(name string) error {
	if strings.HasPrefix(name, "-") {
		return fmt.Errorf("file name %q starts with \"-\" and would be read as an option", name)
	}
	return nil
}

// checkArchiveName is checkArg plus what 7z and unrar read as more than a
// name: the wildcards "*" and "?" and a leading "@" (a list file). "["
// is not special to 7z or unrar (checked against 7-Zip 26.04 and UnRAR
// 7.23: "Show [1].7z" does not match "Show 1.7z"), and release names
// carry it ("[x265]"), so it is allowed.
func checkArchiveName(name string) error {
	if err := checkArg(name); err != nil {
		return err
	}
	if strings.ContainsAny(name, "*?") || strings.HasPrefix(name, "@") {
		return fmt.Errorf("file name %q has a wildcard or list-file character", name)
	}
	return nil
}
