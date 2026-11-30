package postproc

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// oldStyleNames returns base.rar, then base.r00 … base.r99, then the
// given extra extensions (s00, s01, …), in volume order.
func oldStyleNames(base string, extra ...string) []string {
	names := []string{base + ".rar"}
	for i := 0; i < 100; i++ {
		names = append(names, fmt.Sprintf("%s.r%02d", base, i))
	}
	for _, x := range extra {
		names = append(names, base+"."+x)
	}
	return names
}

func TestFindArchives_VolumesAreInVolumeOrder(t *testing.T) {
	// Old-style volumes after .r99 go on with .s00 … .s99, .t00, … (the
	// WinRAR old naming scheme). They belong to the set, after .r99.
	// Volumes are listed first volume first, then by volume number.
	tests := []struct {
		name  string
		files []string
	}{
		{"old style past r99", oldStyleNames("a", "s00", "s01", "s99", "t00", "t01")},
		{"old style, upper case", []string{"A.RAR", "A.R00", "A.R01"}},
		{"part numbering past 9", []string{
			"a.part1.rar", "a.part2.rar", "a.part3.rar", "a.part4.rar", "a.part5.rar",
			"a.part6.rar", "a.part7.rar", "a.part8.rar", "a.part9.rar", "a.part10.rar", "a.part11.rar",
		}},
		{"7z volumes", []string{"a.7z.001", "a.7z.002", "a.7z.010", "a.7z.100"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			for i, n := range tt.files {
				data := []byte("raw volume")
				if i == 0 {
					data = withMagic(magicRar)
					if filepath.Ext(n) == ".001" {
						data = withMagic(magic7z)
					}
				}
				writeTestFile(t, filepath.Join(dir, n), data)
			}
			root, err := os.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = root.Close() }()
			names := slices.Clone(tt.files)
			slices.Reverse(names)

			sets, skipped, err := FindArchives(root, names)
			if err != nil {
				t.Fatal(err)
			}
			if len(sets) != 1 || len(skipped) != 0 {
				t.Fatalf("FindArchives = %+v, skipped %q; want one set", sets, skipped)
			}
			if sets[0].First != tt.files[0] {
				t.Errorf("First = %q, want %q", sets[0].First, tt.files[0])
			}
			if !slices.Equal(sets[0].Volumes, tt.files) {
				t.Errorf("Volumes =\n%q\nwant\n%q", sets[0].Volumes, tt.files)
			}
		})
	}
}

func TestFindArchives_OldStyleNamesThatAreNoVolumes(t *testing.T) {
	// Only a letter from r to z followed by two digits continues the old
	// scheme; other extensions stay out of the set.
	dir := t.TempDir()
	files := []string{"a.rar", "a.r00", "a.s00", "a.q00", "a.s0", "a.s000", "a.sfv", "a.srt"}
	for _, n := range files {
		writeTestFile(t, filepath.Join(dir, n), withMagic(magicRar))
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()

	sets, _, err := FindArchives(root, files)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"a.rar", "a.r00", "a.s00"}
	if len(sets) != 1 || !slices.Equal(sets[0].Volumes, want) {
		t.Fatalf("sets = %+v, want one set with %q", sets, want)
	}
}

func TestOrphanVolumes(t *testing.T) {
	// A volume group without a recognised first volume is no set; the
	// extracting stage warns about each such group. Groups come sorted by
	// their first name, volumes in volume order.
	tests := []struct {
		name  string
		names []string
		want  [][]string
	}{
		{"nothing", nil, nil},
		{"complete old style set", []string{"a.rar", "a.r00", "a.r01"}, nil},
		{"old style without .rar", []string{"a.r01", "a.r00"}, [][]string{{"a.r00", "a.r01"}}},
		{"only s volumes", []string{"a.s00"}, [][]string{{"a.s00"}}},
		{"part set without part1", []string{"b.part3.rar", "b.part2.rar"}, [][]string{{"b.part2.rar", "b.part3.rar"}}},
		{"part set with part01", []string{"b.part01.rar", "b.part02.rar"}, nil},
		{"7z volumes without .001", []string{"c.7z.002", "c.7z.003"}, [][]string{{"c.7z.002", "c.7z.003"}}},
		{"zip volumes without .001", []string{"d.zip.002"}, [][]string{{"d.zip.002"}}},
		{"single files are never orphans", []string{"e.rar", "f.7z", "g.zip", "h.mkv"}, nil},
		{"groups in two folders", []string{"y/x.r00", "x/x.r00", "x/x.rar"}, [][]string{{"y/x.r00"}}},
		{"several groups", []string{"z.r00", "a.part2.rar", "m.7z.002", "n.txt"},
			[][]string{{"a.part2.rar"}, {"m.7z.002"}, {"z.r00"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := orphanVolumes(tt.names)
			if len(got) != len(tt.want) {
				t.Fatalf("orphanVolumes(%q) = %q, want %q", tt.names, got, tt.want)
			}
			for i := range got {
				if !slices.Equal(got[i], tt.want[i]) {
					t.Errorf("orphanVolumes(%q)[%d] = %q, want %q", tt.names, i, got[i], tt.want[i])
				}
			}
		})
	}
}

func TestProcess_VolumesWithoutTheirFirstVolumeGetAWarning(t *testing.T) {
	// Such volumes are left as they are (moved with the content), and the
	// job log says so for each group.
	e := newProcEnv(t, toolsWith(t))
	movie := []byte("movie")
	e.add("movie.mkv", movie)
	e.add("a.r00", withMagic(magicRar))
	e.add("a.r01", []byte("raw"))
	e.add("b.part2.rar", []byte("raw"))
	e.add("c.7z.002", []byte("raw"))
	before := e.before()

	out := e.process()

	e.wantStages(t, stVerify, stExtract, stClean)
	e.wantCompleted(t, out, e.dest())
	assertFiles(t, e.dest(), before)
	e.wantLog(t, stExtract, "warn", "a.r00")
	e.wantLog(t, stExtract, "warn", "b.part2.rar")
	e.wantLog(t, stExtract, "warn", "c.7z.002")
	e.wantNoLog(t, stExtract, "warn", "movie.mkv")
}

func TestProcess_NestedVolumesWithoutTheirFirstVolumeGetAWarning(t *testing.T) {
	e := newProcEnv(t, toolsWith(t, ToolUnrar))
	orphan := withMagic(magicRar)
	writeRAR5(t, e.job.Dir, "outer.rar", []rarEntry{
		{Name: "sub/x.r00", Data: orphan},
		{Name: "top.txt", Data: []byte("top")},
	})
	e.scan()

	out := e.process()

	e.wantCompleted(t, out, e.dest())
	assertFiles(t, e.dest(), map[string][]byte{"top.txt": []byte("top"), "sub/x.r00": orphan})
	e.wantLog(t, stExtract, "warn", "sub/x.r00")
	// One warning, not one per nesting level.
	n := 0
	for _, l := range e.st.lines(stExtract, "warn") {
		if strings.Contains(l, "x.r00") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d warnings name x.r00, want 1\nlog:\n%s", n, e.st.dump())
	}
}

func TestProcess_OldStyleVolumesPastR99AreCleanedUp(t *testing.T) {
	// The .s00 volumes belong to the set: after the extraction, cleanup
	// deletes them with the rest instead of moving them as content. The
	// archive is a single real volume; the others are raw files, which
	// unrar does not read for a set that ends in its first volume.
	e := newProcEnv(t, toolsWith(t, ToolUnrar))
	content := []byte("the content")
	for _, n := range oldStyleNames("a", "s00", "s01") {
		if n == "a.rar" {
			e.add(n, buildRAR5([]rarEntry{{Name: "a.txt", Data: content}}))
			continue
		}
		e.add(n, []byte("raw volume "+n))
	}

	out := e.process()

	e.wantCompleted(t, out, e.dest())
	assertFiles(t, e.dest(), map[string][]byte{"a.txt": content})
}

func TestSplitZipPartsAreNoRarVolumes(t *testing.T) {
	// A split zip is a.zip with a.z01, a.z02, …: the .zNN parts are not
	// old-style rar volumes, so they never form a group without a first
	// volume and never join a rar set of the same name.
	tests := []struct {
		name        string
		names       []string
		wantOrphans [][]string
		// wantRarVolumes are the Volumes of the rar set, nil when there
		// is none.
		wantRarVolumes []string
	}{
		{name: "split zip", names: []string{"a.zip", "a.z01", "a.z02"}},
		{name: "split zip, upper case", names: []string{"A.ZIP", "A.Z01", "A.Z99"}},
		{name: "zip parts without their .zip", names: []string{"a.z01", "a.z02"}},
		{name: "old style rar next to a split zip of the same name",
			names:          []string{"a.rar", "a.r00", "a.y99", "a.zip", "a.z01"},
			wantRarVolumes: []string{"a.rar", "a.r00", "a.y99"}},
		{name: "old style y volumes still need their .rar",
			names:       []string{"a.y00", "a.z01"},
			wantOrphans: [][]string{{"a.y00"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := orphanVolumes(tt.names)
			if len(got) != len(tt.wantOrphans) {
				t.Fatalf("orphanVolumes(%q) = %q, want %q", tt.names, got, tt.wantOrphans)
			}
			for i := range got {
				if !slices.Equal(got[i], tt.wantOrphans[i]) {
					t.Errorf("orphanVolumes(%q)[%d] = %q, want %q", tt.names, i, got[i], tt.wantOrphans[i])
				}
			}
			for _, n := range tt.names {
				if v, ok := classify(n); ok && v.format == FormatRar && strings.Contains(strings.ToLower(n), ".z") {
					t.Errorf("classify(%q) = rar volume, want no rar volume", n)
				}
			}

			dir := t.TempDir()
			for _, n := range tt.names {
				data := []byte("raw part")
				switch strings.ToLower(filepath.Ext(n)) {
				case ".rar":
					data = withMagic(magicRar)
				case ".zip":
					data = withMagic(magicZip)
				}
				writeTestFile(t, filepath.Join(dir, n), data)
			}
			root, err := os.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = root.Close() }()
			sets, _, err := FindArchives(root, tt.names)
			if err != nil {
				t.Fatal(err)
			}
			var rarVolumes []string
			for _, s := range sets {
				if s.Format == FormatRar {
					rarVolumes = s.Volumes
				}
			}
			if !slices.Equal(rarVolumes, tt.wantRarVolumes) {
				t.Errorf("rar set volumes = %q, want %q", rarVolumes, tt.wantRarVolumes)
			}
		})
	}
}
