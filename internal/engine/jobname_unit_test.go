package engine

import (
	"strings"
	"testing"
	"unicode/utf8"

	"downstream/internal/nzb"
)

// nameDoc builds a parsed-NZB stand-in with the given meta values and a
// single file called "first.bin".
func nameDoc(meta map[string][]string) *nzb.NZB {
	return &nzb.NZB{
		Meta:  meta,
		Files: []nzb.File{{Name: "first.bin"}},
	}
}

// TestJobName covers the job name choice and the cleaning rule of
// docs/api.md (Queue): control characters, Unicode format characters
// (category Cf) and line/paragraph separators are removed, the result is cut
// to at most 255 bytes at a UTF-8 boundary, then whitespace-trimmed. A
// candidate that is empty after cleaning is skipped.
func TestJobName(t *testing.T) {
	const (
		rlo  = "\u202e" // right-to-left override (Cf)
		zwsp = "\u200b" // zero width space (Cf)
		bom  = "\ufeff" // byte order mark (Cf)
		lsep = "\u2028" // line separator (Zl)
		psep = "\u2029" // paragraph separator (Zp)
	)
	long := strings.Repeat("a", 10000)

	tests := []struct {
		name string
		req  AddRequest
		meta map[string][]string
		want string
	}{
		// Source order (docs/api.md, Queue).
		{
			name: "explicit name wins over everything",
			req:  AddRequest{Name: "explicit", FileName: "upload"},
			meta: map[string][]string{"name": {"meta"}, "title": {"title"}},
			want: "explicit",
		},
		{
			name: "meta name before file name",
			req:  AddRequest{FileName: "upload"},
			meta: map[string][]string{"name": {"meta"}, "title": {"title"}},
			want: "meta",
		},
		{
			name: "file name before title",
			req:  AddRequest{FileName: "upload"},
			meta: map[string][]string{"title": {"title"}},
			want: "upload",
		},
		{
			name: "title before first file name",
			meta: map[string][]string{"title": {"title"}},
			want: "title",
		},
		{
			name: "first file name as last resort",
			meta: map[string][]string{},
			want: "first.bin",
		},

		// Length cap: at most 255 bytes.
		{
			name: "meta name of 10000 ASCII bytes is cut to 255 bytes",
			meta: map[string][]string{"name": {long}},
			want: strings.Repeat("a", 255),
		},
		{
			name: "meta name of exactly 255 bytes is kept",
			meta: map[string][]string{"name": {strings.Repeat("a", 255)}},
			want: strings.Repeat("a", 255),
		},
		{
			name: "meta name of 256 bytes is cut to 255 bytes",
			meta: map[string][]string{"name": {strings.Repeat("a", 256)}},
			want: strings.Repeat("a", 255),
		},
		{
			// 200 runes x 2 bytes = 400 bytes; 255 falls inside a rune.
			name: "two-byte runes are cut at a rune boundary",
			meta: map[string][]string{"name": {strings.Repeat("ä", 200)}},
			want: strings.Repeat("ä", 127),
		},
		{
			// 100 runes x 3 bytes = 300 bytes; 255 is exactly 85 runes.
			name: "three-byte runes fill 255 bytes exactly",
			meta: map[string][]string{"name": {strings.Repeat("日本", 50)}},
			want: strings.Repeat("日本", 42) + "日",
		},
		{
			// 254 bytes of "a" then a 3-byte rune: the rune does not fit.
			name: "a rune straddling the limit is dropped whole",
			meta: map[string][]string{"name": {strings.Repeat("a", 254) + "日"}},
			want: strings.Repeat("a", 254),
		},
		{
			// The cut lands after a space; trimming happens after the cut.
			name: "whitespace exposed by the cut is trimmed",
			meta: map[string][]string{"name": {strings.Repeat("a", 254) + " b"}},
			want: strings.Repeat("a", 254),
		},
		{
			// Cleaning happens before the cut, so removed characters
			// do not count towards the 255 bytes.
			name: "removed characters do not count towards the limit",
			meta: map[string][]string{"name": {strings.Repeat(zwsp, 100) + strings.Repeat("a", 300)}},
			want: strings.Repeat("a", 255),
		},

		// Character cleaning.
		{
			name: "bidi override, zero width space and tab are removed",
			meta: map[string][]string{"name": {rlo + "evil" + zwsp + "name" + "x\tY"}},
			want: "evilnamexY",
		},
		{
			name: "inner spaces are kept",
			meta: map[string][]string{"name": {"My Release 2024"}},
			want: "My Release 2024",
		},
		{
			name: "byte order mark is removed",
			meta: map[string][]string{"name": {bom + "release"}},
			want: "release",
		},
		{
			name: "line and paragraph separators are removed",
			meta: map[string][]string{"name": {"a" + lsep + "b" + psep + "c"}},
			want: "abc",
		},
		{
			name: "control characters and newlines are removed",
			meta: map[string][]string{"name": {"a\x00b\x07c\r\nd\x7fe"}},
			want: "abcde",
		},
		{
			name: "surrounding whitespace is trimmed",
			meta: map[string][]string{"name": {"  \t release \n "}},
			want: "release",
		},
		{
			name: "whitespace exposed by removal is trimmed",
			meta: map[string][]string{"name": {zwsp + " release " + zwsp}},
			want: "release",
		},

		// A candidate that is empty after cleaning is skipped.
		{
			name: "meta name of only format characters falls back to file name",
			req:  AddRequest{FileName: "upload"},
			meta: map[string][]string{"name": {rlo + zwsp + bom + lsep + psep}, "title": {"title"}},
			want: "upload",
		},
		{
			name: "meta name of only whitespace falls back to file name",
			req:  AddRequest{FileName: "upload"},
			meta: map[string][]string{"name": {" \t\n "}},
			want: "upload",
		},
		{
			name: "explicit name of only format characters falls back to meta name",
			req:  AddRequest{Name: zwsp + rlo, FileName: "upload"},
			meta: map[string][]string{"name": {"meta"}},
			want: "meta",
		},
		{
			name: "file name of only control characters falls back to title",
			req:  AddRequest{FileName: "\x00\x01\t"},
			meta: map[string][]string{"title": {"title"}},
			want: "title",
		},
		{
			name: "title of only format characters falls back to first file name",
			meta: map[string][]string{"title": {zwsp + bom}},
			want: "first.bin",
		},

		// The cleaning applies to every source.
		{
			name: "long dirty explicit name is cleaned and cut",
			req:  AddRequest{Name: rlo + strings.Repeat("n", 300) + zwsp},
			meta: map[string][]string{"name": {"meta"}},
			want: strings.Repeat("n", 255),
		},
		{
			name: "explicit name with controls is cleaned",
			req:  AddRequest{Name: "a\tb" + zwsp + "c"},
			want: "abc",
		},
		{
			name: "file name is cleaned and cut",
			req:  AddRequest{FileName: rlo + long},
			want: strings.Repeat("a", 255),
		},
		{
			name: "title is cleaned",
			meta: map[string][]string{"title": {rlo + "ti" + zwsp + "tle\n"}},
			want: "title",
		},
		{
			name: "long title is cut to 255 bytes",
			meta: map[string][]string{"title": {long}},
			want: strings.Repeat("a", 255),
		},
		{
			name: "multi-byte title is cut at a rune boundary",
			meta: map[string][]string{"title": {strings.Repeat("ä", 200)}},
			want: strings.Repeat("ä", 127),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := jobName(tt.req, nameDoc(tt.meta))
			if got != tt.want {
				t.Errorf("jobName = %q (%d bytes), want %q (%d bytes)", got, len(got), tt.want, len(tt.want))
			}
			if len(got) > 255 {
				t.Errorf("jobName is %d bytes, want at most 255", len(got))
			}
			if !utf8.ValidString(got) {
				t.Errorf("jobName %q is not valid UTF-8", got)
			}
		})
	}
}

// TestJobNameMultiByteIsPrefix checks the cut keeps a prefix of the input
// and valid UTF-8 for several rune widths and offsets.
func TestJobNameMultiByteIsPrefix(t *testing.T) {
	for _, unit := range []string{"ä", "日本", "😀", "aä日😀"} {
		for pad := range 4 {
			in := strings.Repeat("a", pad) + strings.Repeat(unit, 400)
			t.Run(unit+"/pad"+string(rune('0'+pad)), func(t *testing.T) {
				got := jobName(AddRequest{}, nameDoc(map[string][]string{"name": {in}}))
				if len(got) > 255 {
					t.Errorf("len = %d, want at most 255", len(got))
				}
				if !utf8.ValidString(got) {
					t.Errorf("result is not valid UTF-8: %q", got)
				}
				if !strings.HasPrefix(in, got) {
					t.Errorf("result is not a prefix of the input: %q", got)
				}
				// The cut drops less than one rune: the next rune would not fit.
				if _, size := utf8.DecodeRuneInString(in[len(got):]); len(got)+size <= 255 {
					t.Errorf("cut too early: %d bytes kept, next rune of %d bytes would fit", len(got), size)
				}
			})
		}
	}
}

// TestJobDirNameLimit checks the job directory name stays within 255 bytes
// with the 8 character id suffix, also for a maximal cleaned name.
func TestJobDirNameLimit(t *testing.T) {
	const id = "0123456789abcdef"
	const suffix = ".01234567"

	tests := []struct {
		name string
		meta string
	}{
		{"ASCII", strings.Repeat("a", 10000)},
		{"two-byte runes", strings.Repeat("ä", 400)},
		{"three-byte runes", strings.Repeat("日本", 200)},
		{"four-byte runes", strings.Repeat("😀", 200)},
		{"short name", "release"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			name := jobName(AddRequest{}, nameDoc(map[string][]string{"name": {tt.meta}}))
			if len(name) > 255 {
				t.Fatalf("jobName is %d bytes, want at most 255", len(name))
			}
			got := jobDirName(name, id)
			if len(got) > 255 {
				t.Errorf("jobDirName is %d bytes, want at most 255", len(got))
			}
			if !utf8.ValidString(got) {
				t.Errorf("jobDirName %q is not valid UTF-8", got)
			}
			if !strings.HasSuffix(got, suffix) {
				t.Errorf("jobDirName %q does not end with %q", got, suffix)
			}
		})
	}
}

// The last resort, the first file name, is cleaned too: nzb.SanitizeFileName
// keeps format characters such as a right-to-left override.
func TestJobNameCleansTheFirstFileName(t *testing.T) {
	doc := &nzb.NZB{Files: []nzb.File{{Name: "\u202egpj.exe"}}}
	if got := jobName(AddRequest{}, doc); got != "gpj.exe" {
		t.Errorf("jobName = %q, want %q", got, "gpj.exe")
	}
	raw := &nzb.NZB{Files: []nzb.File{{Name: "\u200b"}}}
	if got := jobName(AddRequest{}, raw); got != "\u200b" {
		t.Errorf("jobName of a file name that cleans to nothing = %q, want the raw name", got)
	}
}
