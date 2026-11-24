package postproc

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
)

// 7-Zip replaces every "*" in the -o output path with the archive name
// (checked with 7-Zip 26.04: -o/x/Best*Of/_unpack extracts to
// /x/BestMovieOf/_unpack). The job folder name comes from the NZB, so a
// "*" in the job directory or in dest must never make 7z write outside
// the job: Extract extracts inside it or fails cleanly.
func TestExtract_StarInJobDirectory(t *testing.T) {
	tools, bin := real7z(t)
	base := t.TempDir()
	dir := filepath.Join(base, "Best*Of")
	dest := filepath.Join(dir, UnpackDir, "n")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	content := []byte("inside the job\n")
	make7zNamed(t, bin, dir, "Movie.7z", content)
	set := ArchiveSet{Format: Format7z, First: "Movie.7z", Volumes: []string{"Movie.7z"}}

	if _, err := tools.Extract(context.Background(), dir, set, dest, "", bigLimit); err != nil {
		t.Fatalf("Extract = %v, want nil (a * in the job directory is fine with a relative -o)", err)
	}
	got, err := os.ReadFile(filepath.Join(dest, "file.txt"))
	if err != nil || !bytes.Equal(got, content) {
		t.Errorf("file.txt in dest = %q, %v, want %q", got, err, content)
	}
	assertNothingOutside(t, base, dir)
}

func TestExtract_StarInDestination(t *testing.T) {
	tools, bin := real7z(t)
	base := t.TempDir()
	dir := filepath.Join(base, "job")
	dest := filepath.Join(dir, UnpackDir, "a*b")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	make7zNamed(t, bin, dir, "Movie.7z", []byte("x\n"))
	set := ArchiveSet{Format: Format7z, First: "Movie.7z", Volumes: []string{"Movie.7z"}}

	_, err := tools.Extract(context.Background(), dir, set, dest, "", bigLimit)
	if err == nil {
		t.Fatal("Extract = nil, want an error for a * in the destination")
	}
	assertNothingOutside(t, base, dir)
	entries, _ := os.ReadDir(dest)
	if len(entries) != 0 {
		t.Errorf("dest holds %v, want nothing", entries)
	}
}

// A "?" is not expanded by 7z -o (checked), so it must keep working.
func TestExtract_QuestionMarkInJobDirectory(t *testing.T) {
	tools, bin := real7z(t)
	base := t.TempDir()
	dir := filepath.Join(base, "Why?")
	dest := filepath.Join(dir, UnpackDir, "n")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	make7zNamed(t, bin, dir, "Movie.7z", []byte("q\n"))
	set := ArchiveSet{Format: Format7z, First: "Movie.7z", Volumes: []string{"Movie.7z"}}
	if _, err := tools.Extract(context.Background(), dir, set, dest, "", bigLimit); err != nil {
		t.Fatalf("Extract = %v, want nil", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "file.txt")); err != nil {
		t.Errorf("file.txt: %v", err)
	}
	assertNothingOutside(t, base, dir)
}

// assertNothingOutside fails when base holds anything but the job
// directory.
func assertNothingOutside(t *testing.T, base, jobDir string) {
	t.Helper()
	entries, err := os.ReadDir(base)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if filepath.Join(base, e.Name()) != jobDir {
			t.Errorf("%s was created next to the job directory", e.Name())
		}
	}
}

// A relative configured tool path must be resolved once at startup: the
// tools run with the job directory as working directory.
func TestDiscover_RelativeConfiguredPathBecomesAbsolute(t *testing.T) {
	cwd := t.TempDir()
	writeScript(t, filepath.Join(cwd, "bin"), "par2", "case \"$1\" in -V) echo 'par2 test 1';; esac\nexit 0")
	t.Chdir(cwd)

	tools := Discover(context.Background(), ToolPaths{Par2: "./bin/par2"})
	path, ok := tools.Path(ToolPar2)
	if !ok {
		t.Fatalf("par2 not available: %+v", tools.Status())
	}
	if !filepath.IsAbs(path) {
		t.Errorf("Path = %q, want an absolute path", path)
	}
	want, _ := filepath.EvalSymlinks(filepath.Join(cwd, "bin", "par2"))
	if got, _ := filepath.EvalSymlinks(path); got != want {
		t.Errorf("Path = %q, want %q", got, want)
	}
}

// unrar does not expand "*" in its destination (checked with UnRAR 7.23);
// the test pins that.
func TestExtract_StarInJobDirectoryUnrar(t *testing.T) {
	tools, _ := realUnrar(t)
	base := t.TempDir()
	dir := filepath.Join(base, "Best*Of")
	dest := filepath.Join(dir, UnpackDir, "n")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	content := []byte("rar inside the job\n")
	writeTestFile(t, filepath.Join(dir, "Movie.rar"), buildRAR5Volumes([]rarEntry{{Name: "f.txt", Data: content}}, 0)[0])
	set := ArchiveSet{Format: FormatRar, First: "Movie.rar", Volumes: []string{"Movie.rar"}}
	if _, err := tools.Extract(context.Background(), dir, set, dest, "", bigLimit); err != nil {
		t.Fatalf("Extract = %v, want nil", err)
	}
	if got, err := os.ReadFile(filepath.Join(dest, "f.txt")); err != nil || !bytes.Equal(got, content) {
		t.Errorf("f.txt = %q, %v, want %q", got, err, content)
	}
	assertNothingOutside(t, base, dir)
}
