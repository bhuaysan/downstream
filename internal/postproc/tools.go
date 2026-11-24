package postproc

import (
	"context"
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

// Discover looks up each tool (exec.LookPath on the configured path or
// the default names) and runs its version command (par2 -V, unrar, 7z;
// docs/specs/external-tools.md, "Local checks") with VersionTimeout. It
// never fails: a missing or broken tool is reported in its ToolStatus
// and logged by the caller.
func Discover(ctx context.Context, paths ToolPaths) *Tools {
	_, _ = ctx, paths
	return &Tools{}
}

// Status returns the status of par2, unrar and 7z, in that order.
func (t *Tools) Status() []ToolStatus {
	return t.status
}

// Path returns the resolved binary of a tool, or "" and false when it is
// not available.
func (t *Tools) Path(name ToolName) (string, bool) {
	_ = name
	return "", false
}
