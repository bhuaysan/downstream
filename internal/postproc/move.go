package postproc

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf8"

	"downstream/internal/nzb"
)

const (
	// maxSuffix is the highest ".N" suffix claimDest tries.
	maxSuffix = 999
	// maxNameBytes is the longest file name most file systems accept.
	maxNameBytes = 255
	// maxExtBytes is the longest extension that a ".N" suffix goes in
	// front of (as engine.withCounter does).
	maxExtBytes = 32
	// dirMode is the mode of folders created while copying; they get the
	// mode of their source afterwards.
	dirMode = 0o750
	// copyBlock is how much of a file is copied between context checks.
	copyBlock = 1 << 20
)

// completedDirMode is the mode of the folders created in the completed
// path; media servers running as another user read them, so they are
// not restricted to the owner's group.
const completedDirMode = 0o755 //nolint:gosec // see above

// errDestTaken means the name at the destination appeared while we
// were about to create it.
var errDestTaken = errors.New("destination exists")

// destination returns the folder a job moves to:
// completed/folder/SanitizeFileName(name). folder must be "" or pass
// filepath.IsLocal.
func destination(completed, folder, name string) (string, error) {
	if folder != "" && !filepath.IsLocal(folder) {
		return "", fmt.Errorf("category folder %q is not a folder inside the completed path", folder)
	}
	return filepath.Join(completed, folder, nzb.SanitizeFileName(name)), nil
}

// numbered puts ".n" after the stem of name, in front of the extension
// when keepExt is set and the name has one of at most maxExtBytes. It
// shortens the stem so the result fits maxNameBytes.
func numbered(name string, n int, keepExt bool) string {
	stem, ext := name, ""
	if i := strings.LastIndexByte(name, '.'); keepExt && i > 0 && len(name)-i <= maxExtBytes {
		stem, ext = name[:i], name[i:]
	}
	suffix := fmt.Sprintf(".%d%s", n, ext)
	if over := len(stem) + len(suffix) - maxNameBytes; over > 0 {
		cut := len(stem) - over
		for cut > 0 && !utf8.RuneStart(stem[cut]) {
			cut--
		}
		stem = stem[:cut]
	}
	return stem + suffix
}

// claimDest creates the folder path with os.Mkdir, or path.2, path.3, …
// up to maxSuffix when it is taken, and returns the one it created
// (docs/postproc.md, "Cleanup and move"). The parent folders are created
// as needed.
func claimDest(path string) (string, error) {
	parent, base := filepath.Split(path)
	if err := os.MkdirAll(parent, completedDirMode); err != nil {
		return "", fmt.Errorf("create %s: %w", parent, err)
	}
	for n := 1; n <= maxSuffix; n++ {
		p := path
		if n > 1 {
			p = filepath.Join(parent, numbered(base, n, false))
		}
		// Mkdir fails with ErrExist for a file or a link of that name too
		// and never follows a link, so no other job and no planted link
		// can take the folder.
		err := os.Mkdir(p, completedDirMode)
		if err == nil {
			return p, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return "", fmt.Errorf("claim %s: %w", p, err)
		}
	}
	return "", fmt.Errorf("claim %s: all names up to .%d are taken", path, maxSuffix)
}

// moveEntry moves the file or folder src to dst with os.Rename. On
// EXDEV it copies (checking ctx between files and blocks), fsyncs and
// removes src. A dst that exists gets a ".N" suffix before the
// extension.
func moveEntry(ctx context.Context, src, dst string) (moved string, err error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if _, err := os.Lstat(src); err != nil {
		return "", fmt.Errorf("move %s: %w", src, err)
	}
	parent, base := filepath.Split(dst)
	for n := 1; n <= maxSuffix; n++ {
		cand := dst
		if n > 1 {
			cand = filepath.Join(parent, numbered(base, n, true))
		}
		// os.Rename would replace an empty folder or a link at cand, so
		// look first. The destination folder belongs to this job, so
		// nothing else creates names in it between the check and the
		// rename.
		if _, err := os.Lstat(cand); err == nil {
			continue
		} else if !errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("move %s: %w", src, err)
		}

		err := os.Rename(src, cand)
		if errors.Is(err, syscall.EXDEV) {
			// Another file system, common with Docker volumes
			// (docs/postproc.md, "Cleanup and move").
			err = copyAndRemove(ctx, src, cand)
		}
		if errors.Is(err, errDestTaken) {
			continue
		}
		if err != nil {
			return "", fmt.Errorf("move %s to %s: %w", src, cand, err)
		}
		return cand, nil
	}
	return "", fmt.Errorf("move %s to %s: all names up to .%d are taken", src, dst, maxSuffix)
}

// copyAndRemove copies src to dst through os.Root handles on their
// parent folders, then removes src. Links are copied as links and never
// followed. When the copy fails, what it created at dst is removed again
// and src stays as it was.
func copyAndRemove(ctx context.Context, src, dst string) error {
	srcRoot, srcName, err := openParent(src)
	if err != nil {
		return err
	}
	defer func() { _ = srcRoot.Close() }()
	dstRoot, dstName, err := openParent(dst)
	if err != nil {
		return err
	}
	defer func() { _ = dstRoot.Close() }()

	// The copy is made under a partial name and renamed when complete, so
	// a crash never leaves a truncated file under the real name; a resumed
	// cleaning removes the partial copies (removePartials).
	partial := partialName(dstName)
	if err := dstRoot.RemoveAll(partial); err != nil {
		return fmt.Errorf("remove an old partial copy of %s: %w", dst, err)
	}
	if err := copyNode(ctx, srcRoot, srcName, dstRoot, partial); err != nil {
		if rmErr := dstRoot.RemoveAll(partial); rmErr != nil {
			err = errors.Join(err, fmt.Errorf("remove the partial copy of %s: %w", dst, rmErr))
		}
		return err
	}
	// Rename replaces an existing file, so look first; the folder belongs
	// to this job, nothing else creates names in it.
	if _, err := dstRoot.Lstat(dstName); err == nil {
		if rmErr := dstRoot.RemoveAll(partial); rmErr != nil {
			return errors.Join(errDestTaken, fmt.Errorf("remove the partial copy of %s: %w", dst, rmErr))
		}
		return errDestTaken
	} else if !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("check %s: %w", dst, err)
	}
	if err := dstRoot.Rename(partial, dstName); err != nil {
		return fmt.Errorf("rename the copy of %s: %w", dst, err)
	}
	// Everything is on disk (copyFile syncs each file) before the source
	// goes.
	if err := srcRoot.RemoveAll(srcName); err != nil {
		return fmt.Errorf("remove %s after copying: %w", src, err)
	}
	return nil
}

// partialPrefix starts the name of a copy in progress (copyAndRemove).
const partialPrefix = ".ds-partial-"

// partialName is the name a copy to name is made under, shortened to
// maxNameBytes.
func partialName(name string) string {
	p := partialPrefix + name
	if len(p) <= maxNameBytes {
		return p
	}
	cut := maxNameBytes
	for cut > 0 && !utf8.RuneStart(p[cut]) {
		cut--
	}
	return p[:cut]
}

// removePartials removes the partial copies a crash left in dir.
func removePartials(dir string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return fmt.Errorf("open %s: %w", dir, err)
	}
	defer func() { _ = root.Close() }()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("list %s: %w", dir, err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), partialPrefix) {
			if err := root.RemoveAll(e.Name()); err != nil {
				return fmt.Errorf("remove the partial copy %s: %w", e.Name(), err)
			}
		}
	}
	return nil
}

// openParent opens the folder that holds p as a root and returns it with
// the name of p in it.
func openParent(p string) (*os.Root, string, error) {
	dir, name := filepath.Split(p)
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, "", fmt.Errorf("open folder %s: %w", dir, err)
	}
	return root, name, nil
}

// copyNode copies the entry sname of sr to dname of dr.
func copyNode(ctx context.Context, sr *os.Root, sname string, dr *os.Root, dname string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	info, err := sr.Lstat(sname)
	if err != nil {
		return fmt.Errorf("stat %s: %w", sname, err)
	}
	switch mode := info.Mode(); {
	case mode&fs.ModeSymlink != 0:
		target, err := sr.Readlink(sname)
		if err != nil {
			return fmt.Errorf("read link %s: %w", sname, err)
		}
		if err := dr.Symlink(target, dname); err != nil {
			return fmt.Errorf("create link %s: %w", dname, err)
		}
		return nil
	case mode.IsDir():
		if err := dr.Mkdir(dname, dirMode); err != nil {
			return fmt.Errorf("create %s: %w", dname, err)
		}
		if err := copyDir(ctx, sr, sname, dr, dname); err != nil {
			return err
		}
		if err := dr.Chmod(dname, mode.Perm()); err != nil {
			return fmt.Errorf("chmod %s: %w", dname, err)
		}
		return nil
	case mode.IsRegular():
		return copyFile(ctx, sr, sname, dr, dname, mode.Perm())
	}
	return fmt.Errorf("%s is neither a file, a folder nor a link", sname)
}

func copyDir(ctx context.Context, sr *os.Root, sname string, dr *os.Root, dname string) error {
	srcDir, err := sr.OpenRoot(sname)
	if err != nil {
		return fmt.Errorf("open folder %s: %w", sname, err)
	}
	defer func() { _ = srcDir.Close() }()
	dstDir, err := dr.OpenRoot(dname)
	if err != nil {
		return fmt.Errorf("open folder %s: %w", dname, err)
	}
	defer func() { _ = dstDir.Close() }()

	d, err := srcDir.Open(".")
	if err != nil {
		return fmt.Errorf("open folder %s: %w", sname, err)
	}
	defer func() { _ = d.Close() }()
	for {
		batch, rerr := d.ReadDir(readDirBatch)
		for _, e := range batch {
			if err := copyNode(ctx, srcDir, e.Name(), dstDir, e.Name()); err != nil {
				return fmt.Errorf("%s: %w", e.Name(), err)
			}
		}
		if errors.Is(rerr, io.EOF) {
			return nil
		}
		if rerr != nil {
			return fmt.Errorf("list %s: %w", sname, rerr)
		}
	}
}

// copyFile copies one regular file in blocks of copyBlock, checking ctx
// between blocks, and fsyncs it.
func copyFile(ctx context.Context, sr *os.Root, sname string, dr *os.Root, dname string, perm fs.FileMode) error {
	in, err := sr.Open(sname)
	if err != nil {
		return fmt.Errorf("open %s: %w", sname, err)
	}
	defer func() { _ = in.Close() }()
	// The entry was a regular file at Lstat; make sure it still is, so a
	// swapped-in FIFO cannot block the copy.
	if st, err := in.Stat(); err != nil || !st.Mode().IsRegular() {
		return fmt.Errorf("%s changed while it was copied", sname)
	}
	out, err := dr.OpenFile(dname, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return fmt.Errorf("create %s: %w", dname, err)
	}
	buf := make([]byte, copyBlock)
	for {
		if err := ctx.Err(); err != nil {
			_ = out.Close()
			return err
		}
		n, rerr := in.Read(buf)
		if n > 0 {
			if _, werr := out.Write(buf[:n]); werr != nil {
				_ = out.Close()
				return fmt.Errorf("write %s: %w", dname, werr)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			_ = out.Close()
			return fmt.Errorf("read %s: %w", sname, rerr)
		}
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		return fmt.Errorf("sync %s: %w", dname, err)
	}
	if err := out.Close(); err != nil {
		return fmt.Errorf("close %s: %w", dname, err)
	}
	return nil
}
