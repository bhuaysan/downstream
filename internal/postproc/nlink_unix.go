//go:build unix

package postproc

import (
	"io/fs"
	"syscall"
)

// linkCount returns the number of hard links of a file, or 1 when the
// platform does not say.
func linkCount(info fs.FileInfo) uint64 {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Nlink) //nolint:unconvert // Nlink is uint16 or uint32 on some unix platforms
	}
	return 1
}
