package nzb_test

import (
	"strings"
	"testing"

	"downstream/internal/nzb"
)

// nzb.md "Classifying files": match on the derived file name, case-insensitively.
func TestClassify(t *testing.T) {
	tests := []struct {
		name string
		want nzb.Kind
	}{
		// par2 index: *.par2 that is not *.volNN+NN.par2
		{"x.par2", nzb.KindPar2Index},
		{"X.PAR2", nzb.KindPar2Index},
		{"Some Release.2024.par2", nzb.KindPar2Index},
		// "x.vol.par2" has no <digits>+<digits>, so it is not a recovery volume.
		{"x.vol.par2", nzb.KindPar2Index},

		// par2 recovery volume: *.vol<digits>+<digits>.par2
		{"x.vol00+01.par2", nzb.KindPar2Volume},
		{"X.VOL127+128.PAR2", nzb.KindPar2Volume},
		{"x.Vol01+02.Par2", nzb.KindPar2Volume},
		{"some.release.2024.vol000+001.par2", nzb.KindPar2Volume},

		// rar volume: *.rar, *.partNN.rar, *.rNN
		{"x.rar", nzb.KindRar},
		{"X.RAR", nzb.KindRar},
		{"x.part01.rar", nzb.KindRar},
		{"X.PART001.RAR", nzb.KindRar},
		{"x.r00", nzb.KindRar},
		{"x.r99", nzb.KindRar},
		{"X.R01", nzb.KindRar},

		// 7z volume: *.7z, *.7z.NNN
		{"x.7z", nzb.KindSevenZip},
		{"X.7Z", nzb.KindSevenZip},
		{"x.7z.001", nzb.KindSevenZip},
		{"x.7z.012", nzb.KindSevenZip},
		{"X.7Z.002", nzb.KindSevenZip},

		// everything else
		{"x.nfo", nzb.KindOther},
		{"x.sfv", nzb.KindOther},
		{"x.mkv", nzb.KindOther},
		{"x.txt", nzb.KindOther},
		{"x.par2.txt", nzb.KindOther}, // suffix must be exactly .par2
		{"x.rar.txt", nzb.KindOther},  // suffix must be exactly .rar
		{"x.7z.txt", nzb.KindOther},   // NNN must be digits
		{"rar", nzb.KindOther},        // no dot, so no extension
		{"par2", nzb.KindOther},       // no dot, so no extension
		{"7z", nzb.KindOther},         // no dot, so no extension
		{"xrar", nzb.KindOther},       // no dot before the extension
		{"", nzb.KindOther},           // empty name
		{"x.mkv.001", nzb.KindOther},  // split files other than 7z are not special
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := nzb.Classify(tt.name); got != tt.want {
				t.Errorf("Classify(%q) = %v, want %v", tt.name, got, tt.want)
			}
		})
	}
}

// nzb.go Kind.String: lower-case names for logs and the API.
func TestKind_String(t *testing.T) {
	kinds := []nzb.Kind{nzb.KindOther, nzb.KindPar2Index, nzb.KindPar2Volume, nzb.KindRar, nzb.KindSevenZip}
	seen := map[string]nzb.Kind{}
	for _, k := range kinds {
		s := k.String()
		if s == "" {
			t.Errorf("Kind(%d).String() is empty", int(k))
			continue
		}
		if s != strings.ToLower(s) {
			t.Errorf("Kind(%d).String() = %q, want lower case", int(k), s)
		}
		if prev, dup := seen[s]; dup {
			t.Errorf("Kind(%d) and Kind(%d) share the name %q", int(k), int(prev), s)
		}
		seen[s] = k
	}
	// The doc comment gives this one as the example.
	if got := nzb.KindPar2Volume.String(); got != "par2-volume" {
		t.Errorf("KindPar2Volume.String() = %q, want %q", got, "par2-volume")
	}
}
