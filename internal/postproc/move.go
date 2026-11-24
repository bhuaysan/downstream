package postproc

import (
	"context"
	"fmt"
)

// maxSuffix is the highest ".N" suffix claimDest tries.
const maxSuffix = 999

// destination returns the folder a job moves to:
// completed/folder/SanitizeFileName(name). folder must be "" or pass
// filepath.IsLocal.
func destination(completed, folder, name string) (string, error) {
	_, _, _ = completed, folder, name
	return "", errNotImplemented
}

// claimDest creates the folder path with os.Mkdir, or path.2, path.3, …
// up to maxSuffix when it is taken, and returns the one it created
// (docs/postproc.md, "Cleanup and move"). The parent folders are created
// as needed.
func claimDest(path string) (string, error) {
	_ = path
	return "", fmt.Errorf("claim %s (up to .%d): %w", path, maxSuffix, errNotImplemented)
}

// moveEntry moves the file or folder src to dst with os.Rename. On
// EXDEV it copies (checking ctx between files and blocks), fsyncs and
// removes src. A dst that exists gets a ".N" suffix before the
// extension.
func moveEntry(ctx context.Context, src, dst string) (moved string, err error) {
	_, _, _ = ctx, src, dst
	return "", errNotImplemented
}
