package engine

// onDisk is the white-box guard behind the old-name resume: the stored name
// is judged by its shape (one local path element), not by the current
// nzb.SanitizeFileName rule, so a name stored under an older rule that
// allowed "*" and "?" still counts as on disk.

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOnDiskJudgesTheShapeOfTheStoredName(t *testing.T) {
	incomplete := t.TempDir()
	const dir = "job-1"
	jobDir := filepath.Join(incomplete, dir)
	if err := os.MkdirAll(jobDir, 0o750); err != nil {
		t.Fatal(err)
	}
	write := func(path string, n int) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, make([]byte, n), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(jobDir, "a*b.bin"), 100)
	write(filepath.Join(jobDir, "what?.bin"), 100)
	write(filepath.Join(jobDir, "plain.bin"), 100)
	// Targets a traversal or a path with a separator would reach.
	write(filepath.Join(incomplete, "x.bin"), 100)
	write(filepath.Join(jobDir, "a", "b.bin"), 100)
	write(filepath.Join(jobDir, `a\b.bin`), 100)

	tests := []struct {
		name string
		file string
		size int64
		want bool
	}{
		{name: "plain name", file: "plain.bin", size: 100, want: true},
		{name: "old name with a star", file: "a*b.bin", size: 100, want: true},
		{name: "old name with a question mark", file: "what?.bin", size: 100, want: true},
		{name: "old name with a star, wrong size", file: "a*b.bin", size: 99, want: false},
		{name: "old name with a star, zero size", file: "a*b.bin", size: 0, want: false},
		{name: "old name that is not on disk", file: "c*d.bin", size: 100, want: false},
		{name: "parent traversal", file: "../x.bin", size: 100, want: false},
		{name: "subdirectory", file: "a/b.bin", size: 100, want: false},
		{name: "backslash", file: `a\b.bin`, size: 100, want: false},
		{name: "absolute path", file: filepath.Join(incomplete, "x.bin"), size: 100, want: false},
		{name: "empty", file: "", size: 100, want: false},
		{name: "dot", file: ".", size: 100, want: false},
		{name: "dot dot", file: "..", size: 100, want: false},
		{name: "NUL in the name", file: "a\x00b.bin", size: 100, want: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := onDisk(incomplete, dir, tc.file, tc.size); got != tc.want {
				t.Errorf("onDisk(%q, %q, %q, %d) = %v, want %v", incomplete, dir, tc.file, tc.size, got, tc.want)
			}
		})
	}

	t.Run("a directory of that name is not a regular file", func(t *testing.T) {
		if err := os.Mkdir(filepath.Join(jobDir, "dir*"), 0o750); err != nil {
			t.Fatal(err)
		}
		if onDisk(incomplete, dir, "dir*", 100) {
			t.Error("onDisk reports a directory as a file")
		}
	})
	t.Run("a symlink is not a regular file", func(t *testing.T) {
		if err := os.Symlink(filepath.Join(jobDir, "plain.bin"), filepath.Join(jobDir, "link*")); err != nil {
			t.Skipf("no symlinks: %v", err)
		}
		if onDisk(incomplete, dir, "link*", 100) {
			t.Error("onDisk reports a symlink as a file")
		}
	})
	t.Run("job directory that is not a plain name", func(t *testing.T) {
		if onDisk(incomplete, "..", "plain.bin", 100) || onDisk(incomplete, "", "plain.bin", 100) {
			t.Error("onDisk accepts a job directory that is not a plain name")
		}
	})
}

// singleElement is the rule onDisk applies to a stored name: one local path
// element. "*" and "?" are allowed (older names), "." is not.
func TestSingleElement(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want bool
	}{
		{name: "plain", in: "plain.bin", want: true},
		{name: "star", in: "a*b.bin", want: true},
		{name: "question mark", in: "what?.bin", want: true},
		{name: "leading dot name", in: ".hidden", want: true},
		{name: "dot", in: ".", want: false},
		{name: "dot dot", in: "..", want: false},
		{name: "empty", in: "", want: false},
		{name: "slash", in: "a/b", want: false},
		{name: "leading slash", in: "/a", want: false},
		{name: "parent traversal", in: "../x", want: false},
		{name: "backslash", in: `a\b`, want: false},
		{name: "NUL", in: "a\x00b", want: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := singleElement(tc.in); got != tc.want {
				t.Errorf("singleElement(%q) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}
