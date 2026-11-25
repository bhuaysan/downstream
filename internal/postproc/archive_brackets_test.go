package postproc

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
)

// Release names often carry "[x265]" or "[1080p]". Neither 7z nor unrar
// treats "[" as a wildcard in the archive-name argument (only "*" and
// "?"), so such names must extract. Each case has a decoy archive whose
// name the bracket would match if it were read as a character class.

func TestExtract_BracketedArchiveNames(t *testing.T) {
	want := []byte("the real content\n")
	decoy := []byte("decoy content\n")

	t.Run("7z", func(t *testing.T) {
		tools, bin := real7z(t)
		dir, _ := jobDir(t)
		for name, content := range map[string][]byte{
			"Show [1].7z":    want,
			"Show 1.7z":      decoy, // what the class [1] would match
			"Show [a-z].7z":  []byte("class name content\n"),
			"Show x.7z":      decoy, // what the class [a-z] would match
			"Show [x265].7z": []byte("x265 content\n"),
			"Show 2.7z":      decoy, // what the class [x265] would match
		} {
			make7zNamed(t, bin, dir, name, content)
		}
		for first, wantContent := range map[string][]byte{
			"Show [1].7z": want, "Show [a-z].7z": []byte("class name content\n"), "Show [x265].7z": []byte("x265 content\n"),
		} {
			t.Run(first, func(t *testing.T) {
				out := mkDest(t, dir, first)
				set := ArchiveSet{Format: Format7z, First: first, Volumes: []string{first}}
				if _, err := tools.Extract(context.Background(), dir, set, out, "", bigLimit); err != nil {
					t.Fatalf("Extract(%q) = %v, want nil", first, err)
				}
				entries, err := os.ReadDir(out)
				if err != nil || len(entries) != 1 {
					t.Fatalf("extracted %v, %v, want exactly one file", entries, err)
				}
				got, err := os.ReadFile(filepath.Join(out, entries[0].Name()))
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(got, wantContent) {
					t.Errorf("content = %q, want %q (another archive was extracted)", got, wantContent)
				}
			})
		}
	})

	t.Run("rar5 two volumes", func(t *testing.T) {
		tools, _ := realUnrar(t)
		dir, _ := jobDir(t)
		data := pseudoRandom(3000, 7)
		vols := buildRAR5Volumes([]rarEntry{{Name: "movie.bin", Data: data}}, 2000)
		if len(vols) != 2 {
			t.Fatalf("built %d volumes, want 2", len(vols))
		}
		names := []string{"Movie [x265].part1.rar", "Movie [x265].part2.rar"}
		for i, v := range vols {
			writeTestFile(t, filepath.Join(dir, names[i]), v)
		}
		// A decoy set that the class [x265] would match.
		decoyVols := buildRAR5Volumes([]rarEntry{{Name: "decoy.bin", Data: decoy}}, 0)
		writeTestFile(t, filepath.Join(dir, "Movie 2.part1.rar"), decoyVols[0])

		out := mkDest(t, dir, "rar")
		set := ArchiveSet{Format: FormatRar, First: names[0], Volumes: names}
		if _, err := tools.Extract(context.Background(), dir, set, out, "", bigLimit); err != nil {
			t.Fatalf("Extract = %v, want nil", err)
		}
		got, err := os.ReadFile(filepath.Join(out, "movie.bin"))
		if err != nil || !bytes.Equal(got, data) {
			t.Errorf("movie.bin = %d bytes, %v, want the %d bytes of the set", len(got), err, len(data))
		}
		if fileExists(filepath.Join(out, "decoy.bin")) {
			t.Error("the decoy set was extracted too")
		}
	})
}

// mkDest creates and returns the absolute destination folder
// dir/_unpack/<n>, one per extraction. n is a test label, not a path.
func mkDest(t *testing.T, dir, n string) string {
	t.Helper()
	d := filepath.Join(dir, UnpackDir, filepath.Base(n))
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	return d
}

// make7zNamed creates the 7z archive name in dir holding one file with
// content. It does not glob, because name may contain "[".
func make7zNamed(t *testing.T, bin, dir, name string, content []byte) {
	t.Helper()
	src := t.TempDir()
	writeTestFile(t, filepath.Join(src, "file.txt"), content)
	if out, code := runCmd(t, src, bin, "a", "-bd", "-y", filepath.Join(dir, name), "file.txt"); code != 0 {
		t.Fatalf("7z a %q exit %d:\n%s", name, code, out)
	}
}

// FindArchives groups volumes by name, so brackets in the name must not
// confuse it (no glob or regexp may treat them as a pattern).
func TestFindArchives_BracketedNames(t *testing.T) {
	root := t.TempDir()
	rar := buildRAR5Volumes([]rarEntry{{Name: "a", Data: []byte("x")}}, 0)[0]
	names := []string{"Movie [x265].part1.rar", "Movie [x265].part2.rar", "Movie 2.part1.rar"}
	for _, n := range names {
		writeTestFile(t, filepath.Join(root, n), rar)
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	sets, skipped, err := FindArchives(r, names)
	if err != nil || len(skipped) != 0 || len(sets) != 2 {
		t.Fatalf("FindArchives = %v, %v, %v, want two sets and nothing skipped", sets, skipped, err)
	}
	for _, s := range sets {
		if s.First == "Movie [x265].part1.rar" && len(s.Volumes) != 2 {
			t.Errorf("bracketed set volumes = %v, want both parts", s.Volumes)
		}
	}
}
