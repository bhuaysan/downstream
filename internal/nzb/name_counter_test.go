package nzb_test

import (
	"testing"

	"downstream/internal/nzb"
)

// M11 brief (ROADMAP "A subject without quotes gives a file name such as
// x.part01.rar yEnc (1_52)"): in the unquoted fallback only, a trailing
// segment counter is stripped before sanitizing. The counter is an optional
// "yEnc" (any case), then "(n/m)" with digits, optionally followed by a size
// (digits, optionally followed by "bytes"), then trailing whitespace. It is
// stripped only when "(n/m)" ends the subject; text inside quotes is never
// touched.
func TestNameFromSubject_StripsTrailingCounter(t *testing.T) {
	tests := []struct {
		name    string
		subject string
		want    string
	}{
		{"yEnc and counter", "x.part01.rar yEnc (1/52)", "x.part01.rar"},
		{"zero-padded counter", "x.part01.rar yEnc (01/52)", "x.part01.rar"},
		{"upper-case YENC", "x.part01.rar YENC (1/52)", "x.part01.rar"},
		{"lower-case yenc", "x.part01.rar yenc (1/52)", "x.part01.rar"},
		{"counter without yEnc", "x.part01.rar (1/52)", "x.part01.rar"},
		{"counter and size", "x.part01.rar yEnc (1/52) 15728640", "x.part01.rar"},
		{"counter and size in bytes", "x.part01.rar yEnc (1/52) 15728640 bytes", "x.part01.rar"},
		{"counter without yEnc and size", "x.part01.rar (1/52) 15728640", "x.part01.rar"},
		{"trailing spaces", "x.part01.rar yEnc (1/52)   ", "x.part01.rar"},
		{"words before the name", "Example.Release unquoted name.nfo yEnc (1/1)", "Example.Release unquoted name.nfo"},
		{"par2 volume", "x.vol00+01.par2 yEnc (1/3)", "x.vol00+01.par2"},
		// Only the counter is stripped; nothing is left, so the result is the
		// SanitizeFileName fallback "unnamed".
		{"only yEnc and counter", "yEnc (1/1)", "unnamed"},
		// The unterminated quote means there is no pair of quotes, so this is
		// the fallback and the counter goes.
		{"unterminated quote", `Example.Release "unterminated.rar yEnc (1/1)`, `Example.Release "unterminated.rar`},

		// Not stripped.
		{"parentheses that are not a counter", "My Movie (2024).mkv", "My Movie (2024).mkv"},
		{"counter not at the end", "file (1/52).rar", "file (1_52).rar"},
		{"bare yEnc without counter", "x.rar yEnc", "x.rar yEnc"},
		{"counter with non-digits", "x.rar yEnc (a/b)", "x.rar yEnc (a_b)"},
		{"unclosed counter", "x.rar yEnc (1/52", "x.rar yEnc (1_52"},

		// Quoted names are never touched, even when they look like a counter.
		{"quoted text untouched", `"a yEnc (1/2)" yEnc (1/2)`, "a yEnc (1_2)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := nzb.NameFromSubject(tt.subject)
			if got != tt.want {
				t.Errorf("NameFromSubject(%q) = %q, want %q", tt.subject, got, tt.want)
			}
			checkSafeName(t, got)
		})
	}
}

// ROADMAP M11: the point of the fix is that Classify recognises unquoted
// archive and par2 names again (par2 hold-back, verify, extraction).
func TestNameFromSubject_UnquotedClassify(t *testing.T) {
	tests := []struct {
		subject string
		want    nzb.Kind
	}{
		{"x.part01.rar yEnc (1/52)", nzb.KindRar},
		{"x.r00 yEnc (1/52) 15728640 bytes", nzb.KindRar},
		{"x.vol00+01.par2 yEnc (1/3)", nzb.KindPar2Volume},
		{"x.par2 yEnc (1/1)", nzb.KindPar2Index},
		{"x.7z.001 YENC (1/40)", nzb.KindSevenZip},
		{"x.nfo yEnc (1/1)", nzb.KindOther},
	}
	for _, tt := range tests {
		t.Run(tt.subject, func(t *testing.T) {
			name := nzb.NameFromSubject(tt.subject)
			if got := nzb.Classify(name); got != tt.want {
				t.Errorf("Classify(NameFromSubject(%q) = %q) = %v, want %v", tt.subject, name, got, tt.want)
			}
		})
	}
}

// The fixture's unquoted subject "Example.Release unquoted name.nfo yEnc (1/1)"
// loses its counter in File.Name.
func TestParse_NoQuotesSubject_CounterStripped(t *testing.T) {
	n := parseFixture(t, "no_quotes_subject.nzb")
	if len(n.Files) == 0 {
		t.Fatal("no files")
	}
	if want := "Example.Release unquoted name.nfo"; n.Files[0].Name != want {
		t.Errorf("file 0 Name = %q, want %q", n.Files[0].Name, want)
	}
	if n.Files[0].Kind != nzb.KindOther {
		t.Errorf("file 0 Kind = %v, want KindOther", n.Files[0].Kind)
	}
}
