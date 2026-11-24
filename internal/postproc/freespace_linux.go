//go:build linux

package postproc

import (
	"fmt"
	"math"
	"syscall"
)

// freeSpace returns the bytes an unprivileged user can still write on
// the file system that holds dir.
func freeSpace(dir string) (int64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, fmt.Errorf("free space of %s: %w", dir, err)
	}
	bsize := uint64(st.Bsize) //nolint:gosec // a block size is never negative
	if bsize != 0 && st.Bavail > math.MaxInt64/bsize {
		return math.MaxInt64, nil
	}
	return int64(st.Bavail * bsize), nil //nolint:gosec // checked against MaxInt64 above
}
