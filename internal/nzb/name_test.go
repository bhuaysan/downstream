package nzb_test

import (
	"math/rand"
	"strings"
	"testing"
	"unicode/utf8"

	"downstream/internal/nzb"
)

// nzb.md "Deriving the file name": take the text inside the first pair of
// double quotes in the subject, otherwise a sanitized form of the whole subject.
func TestNameFromSubject(t *testing.T) {
	tests := []struct {
		name    string
		subject string
		want    string
	}{
		{"quoted name", `Example.Release [01/04] - "example.release.part01.rar" yEnc (1/3)`, "example.release.part01.rar"},
		{"quoted name with spaces", `[1/1] - "My Movie (2024).mkv" yEnc (1/9)`, "My Movie (2024).mkv"},
		{"quoted name only", `"a.rar"`, "a.rar"},
		{"first of two quoted strings", `foo "first.rar" bar "second.rar" yEnc`, "first.rar"},
		{"no quotes, nothing to sanitize", "plain subject without quotes", "plain subject without quotes"},
		{"empty subject", "", "unnamed"},
		{"quoted traversal is sanitized", `x - "../../etc/passwd" yEnc (1/1)`, "etc_passwd"},
		{"quoted backslash traversal is sanitized", `x - "..\..\.hidden\evil.rar" yEnc (1/1)`, "hidden_evil.rar"},
		// nzb.go: "the text in the first pair of double quotes". An empty pair is
		// still the first pair, so the name is empty before sanitizing.
		{"empty quotes", `foo "" bar`, "unnamed"},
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

// nzb.md "Deriving the file name" step 3: the fallback is the sanitized whole
// subject. The exact handling of unsafe characters is defined by
// SanitizeFileName, so these cases compare against it.
func TestNameFromSubject_Fallback(t *testing.T) {
	tests := []struct {
		name    string
		subject string
	}{
		{"no quotes with slash in counter", "Example.Release unquoted name.nfo yEnc (1/1)"},
		{"unterminated quote", `Example.Release "unterminated.rar yEnc (1/1)`},
		{"single quote char", `"`},
		{"quote at end", `Example.Release "`},
		{"control characters", "bad\x00subject\x07 yEnc"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := nzb.NameFromSubject(tt.subject)
			if want := nzb.SanitizeFileName(tt.subject); got != want {
				t.Errorf("NameFromSubject(%q) = %q, want SanitizeFileName(subject) = %q", tt.subject, got, want)
			}
			checkSafeName(t, got)
		})
	}
	t.Run("unquoted words survive", func(t *testing.T) {
		got := nzb.NameFromSubject("Example.Release unquoted name.nfo yEnc (1/1)")
		if !strings.Contains(got, "unquoted name.nfo") {
			t.Errorf("got %q, want the subject text kept", got)
		}
	})
	// Separators are replaced by "_", so the "1/1" counter becomes "1_1".
	t.Run("slash in counter is replaced", func(t *testing.T) {
		got := nzb.NameFromSubject("Example.Release unquoted name.nfo yEnc (1/1)")
		if !strings.Contains(got, "(1_1)") {
			t.Errorf("got %q, want the counter slash replaced by an underscore", got)
		}
	})
	t.Run("unterminated quote keeps the text", func(t *testing.T) {
		got := nzb.NameFromSubject(`Example.Release "unterminated.rar yEnc`)
		if !strings.Contains(got, "unterminated.rar") {
			t.Errorf("got %q, want the subject text kept", got)
		}
	})
}

// nzb.md "Deriving the file name": "strip path separators, .., control
// characters and leading dots". Decision: path separators ('/' and '\') are
// replaced by '_', not removed. The rule tested here:
//  1. split on '/' and '\';
//  2. drop elements that are empty, "." or "..";
//  3. join the remaining elements with '_';
//  4. strip leading dots (only from the final result, so ".hidden" inside the
//     name survives step 3 and loses its dot in step 4), remove control
//     characters, trim whitespace;
//  5. an empty result becomes "unnamed".
func TestSanitizeFileName(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"already safe", "example.release.part01.rar", "example.release.part01.rar"},
		{"spaces and parentheses kept", "my file (1).rar", "my file (1).rar"},
		{"plus kept", "x.vol00+01.par2", "x.vol00+01.par2"},
		{"non-ascii kept", "Ünïcødé 映画.mkv", "Ünïcødé 映画.mkv"},
		{"inner dots kept", "a.b.c.d", "a.b.c.d"},
		{"slash", "a/b", "a_b"},
		{"backslash", `a\b`, "a_b"},
		{"mixed separators", `a\b/c`, "a_b_c"},
		{"consecutive slashes collapse", "a//b", "a_b"},
		{"dot element dropped", "a/./b", "a_b"},
		{"dotdot element dropped", "a/../b", "a_b"},
		{"trailing slash dropped", "trailing/", "trailing"},
		{"leading dot-slash dropped", "./x", "x"},
		{"unc path", `\\server\share`, "server_share"},
		{"dotdot", "..", "unnamed"},
		{"dotdot slash", "../", "unnamed"},
		{"dotdot traversal", "../../etc/passwd", "etc_passwd"},
		{"backslash traversal", `..\x`, "x"},
		{"backslash traversal with hidden element", `..\..\.hidden\evil.rar`, "hidden_evil.rar"},
		{"leading dot", ".hidden", "hidden"},
		{"many leading dots", "...hidden", "hidden"},
		// Leading dots are stripped only from the final result.
		{"dot-prefixed element not at the start keeps its dot", "dir/.hidden", "dir_.hidden"},
		// 7-Zip replaces "*" in its -o output path with the archive name,
		// and job folders are named from this function.
		{"star", "Best*Of", "Best_Of"},
		{"question mark", "What?.mkv", "What_.mkv"},
		{"stars and question marks", "a*?*b", "a___b"},
		{"control characters", "\x00evil\x07.rar", "evil.rar"},
		{"delete character", "a\x7fb", "ab"},
		{"surrounding whitespace", "  spaced  ", "spaced"},
		{"empty", "", "unnamed"},
		{"only dots", "...", "unnamed"},
		{"single dot", ".", "unnamed"},
		{"only whitespace", " \t ", "unnamed"},
		{"only separators", "///", "unnamed"},
		{"only control characters", "\x00\x01\x02", "unnamed"},
		{"absolute path", "/etc/passwd", "etc_passwd"},
		{"only backslashes", `\\\`, "unnamed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := nzb.SanitizeFileName(tt.in)
			if got != tt.want {
				t.Errorf("SanitizeFileName(%q) = %q, want %q", tt.in, got, tt.want)
			}
			checkSafeName(t, got)
		})
	}
}

// Property check: whatever goes in, the result is a single safe path element.
func TestSanitizeFileName_Property(t *testing.T) {
	inputs := []string{
		"a/../b", "a/./b", "a\\..\\b", "../", "..\\", "/..", "\\..", "./.", ".\\.",
		"..a", "a..", "a..b", ". .", " .hidden", "\t.hidden", "\x00.hidden", ".\x00.",
		"\x00", "\x1f", "\x7f", "\u0085", " ", "tab\there", "new\nline", "cr\rlf",
		"//server/share", "~/x", "con", "a\x00/../b", "....//....//etc",
	}
	// Every single byte, as a string by itself and embedded between letters.
	for b := 0; b < 256; b++ {
		inputs = append(inputs, string([]byte{byte(b)}), "a"+string([]byte{byte(b)})+"b")
	}
	// Deterministic pseudo-random strings from a nasty alphabet.
	alphabet := []string{".", "..", "/", "\\", "\x00", "\x07", " ", "\t", "a", "b", "é", "+", "\"", "x.rar"}
	rng := rand.New(rand.NewSource(1))
	for i := 0; i < 2000; i++ {
		var sb strings.Builder
		for j, n := 0, rng.Intn(12); j < n; j++ {
			sb.WriteString(alphabet[rng.Intn(len(alphabet))])
		}
		inputs = append(inputs, sb.String())
	}
	// Long strings, so the 255-byte cap is hit with multi-byte runes and with
	// dots at arbitrary places (name.go: SanitizeFileName length cap).
	longAlphabet := []string{"a", "ä", "日", "😀", ".", ".rar", ".mkv", "/", " ", "\x00", strings.Repeat("e", 40)}
	rng = rand.New(rand.NewSource(2))
	for i := 0; i < 500; i++ {
		var sb strings.Builder
		for j, n := 0, 50+rng.Intn(400); j < n; j++ {
			sb.WriteString(longAlphabet[rng.Intn(len(longAlphabet))])
		}
		inputs = append(inputs, sb.String())
	}
	isControl := func(r rune) bool { return r < 0x20 || r == 0x7f }
	bad := 0
	for _, in := range inputs {
		for fn, got := range map[string]string{
			"SanitizeFileName": nzb.SanitizeFileName(in),
			"NameFromSubject":  nzb.NameFromSubject(in),
		} {
			// name.go: the result is at most 255 bytes and stays valid UTF-8
			// when the input is valid UTF-8.
			if len(got) > 255 || (utf8.ValidString(in) && !utf8.ValidString(got)) {
				bad++
				if bad <= 10 {
					t.Errorf("%s(%.40q...) has %d bytes, valid UTF-8 = %v; want <= 255 bytes and valid UTF-8",
						fn, in, len(got), utf8.ValidString(got))
				}
			}
			if got == "" || got == "." || got == ".." || strings.HasPrefix(got, ".") ||
				strings.ContainsAny(got, `/\`) || strings.IndexFunc(got, isControl) >= 0 {
				bad++
				if bad <= 10 { // enough to diagnose, avoids thousands of lines
					t.Errorf("%s(%q) = %q, not a safe single path element", fn, in, got)
				}
			}
		}
	}
	if bad > 10 {
		t.Errorf("%d unsafe results in total", bad)
	}
}
