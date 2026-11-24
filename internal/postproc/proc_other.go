//go:build !unix

package postproc

import "os/exec"

// setProcessGroup does nothing here: the context kills the tool itself.
func setProcessGroup(*exec.Cmd) {}
