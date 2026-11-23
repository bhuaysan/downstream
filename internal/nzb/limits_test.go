package nzb_test

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"downstream/internal/nzb"
)

// segmentDoc builds a one-file NZB whose segment elements are given verbatim,
// for tests that need attribute values the fixtures do not contain. subject is
// inserted into an XML attribute, so it must already be escaped.
func segmentDoc(subject string, segments ...string) string {
	return `<?xml version="1.0" encoding="utf-8"?>` +
		`<nzb xmlns="http://www.newzbin.com/DTD/2003/nzb">` +
		`<file poster="p@example.com" date="1" subject="` + subject + `">` +
		`<groups><group>alt.binaries.example</group></groups>` +
		`<segments>` + strings.Join(segments, "") + `</segments></file></nzb>`
}

// nzb.go MaxSegmentNumber: segments with a higher number are dropped with a
// warning, so a hostile NZB cannot make the engine size a bitmap by an absurd
// number. Exactly MaxSegmentNumber is kept.
func TestParse_MaxSegmentNumber(t *testing.T) {
	seg := func(num int, id string) string {
		return fmt.Sprintf(`<segment bytes="10" number="%d">%s</segment>`, num, id)
	}
	over := nzb.MaxSegmentNumber + 1

	t.Run("segment over the cap is dropped with a warning", func(t *testing.T) {
		doc := segmentDoc("&quot;a.bin&quot;", seg(1, "s1@x.invalid"), seg(2, "s2@x.invalid"), seg(over, "over@x.invalid"))
		n, err := nzb.Parse(strings.NewReader(doc))
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if len(n.Files) != 1 {
			t.Fatalf("got %d files, want 1", len(n.Files))
		}
		var nums []int
		for _, s := range n.Files[0].Segments {
			nums = append(nums, s.Number)
		}
		if !reflect.DeepEqual(nums, []int{1, 2}) {
			t.Errorf("segment numbers = %v, want [1 2]", nums)
		}
		if !hasWarning(n, fmt.Sprint(over)) {
			t.Errorf("no warning mentioning segment number %d: %q", over, n.Warnings)
		}
	})
	t.Run("exactly MaxSegmentNumber is kept", func(t *testing.T) {
		doc := segmentDoc("&quot;a.bin&quot;", seg(1, "s1@x.invalid"), seg(nzb.MaxSegmentNumber, "max@x.invalid"))
		n, err := nzb.Parse(strings.NewReader(doc))
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		segs := n.Files[0].Segments
		if len(segs) != 2 || segs[1].Number != nzb.MaxSegmentNumber || segs[1].MessageID != "max@x.invalid" {
			t.Errorf("segments = %+v, want 1 and MaxSegmentNumber", segs)
		}
		if hasWarning(n, fmt.Sprint(nzb.MaxSegmentNumber)) {
			t.Errorf("unexpected warning for a segment at the cap: %q", n.Warnings)
		}
	})
	// nzb.md "Robustness": files with zero segments are skipped with a warning.
	t.Run("file with only an over-cap segment is dropped", func(t *testing.T) {
		doc := `<nzb><file subject="&quot;keep.bin&quot;"><segments>` + seg(1, "k@x.invalid") + `</segments></file>` +
			`<file subject="&quot;huge.bin&quot;"><segments>` + seg(over, "over@x.invalid") + `</segments></file></nzb>`
		n, err := nzb.Parse(strings.NewReader(doc))
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if len(n.Files) != 1 || n.Files[0].Name != "keep.bin" {
			t.Fatalf("Files = %+v, want only keep.bin", n.Files)
		}
		if !hasWarning(n, "huge.bin") {
			t.Errorf("no warning naming the dropped file: %q", n.Warnings)
		}
	})
	t.Run("only file with only an over-cap segment gives ErrNoFiles", func(t *testing.T) {
		doc := segmentDoc("&quot;huge.bin&quot;", seg(over, "over@x.invalid"))
		_, err := nzb.Parse(strings.NewReader(doc))
		if !errors.Is(err, nzb.ErrNoFiles) {
			t.Fatalf("err = %v, want ErrNoFiles", err)
		}
	})
}

// nzb.go Segment.Bytes: "A missing or invalid bytes attribute gives 0 and a
// warning". The segment itself is kept.
func TestParse_InvalidBytes(t *testing.T) {
	tests := []struct {
		name    string
		segment string
		want    int64
		warn    bool
	}{
		{"missing attribute", `<segment number="1">a@x.invalid</segment>`, 0, true},
		{"not a number", `<segment bytes="abc" number="1">a@x.invalid</segment>`, 0, true},
		{"negative", `<segment bytes="-5" number="1">a@x.invalid</segment>`, 0, true},
		{"empty", `<segment bytes="" number="1">a@x.invalid</segment>`, 0, true},
		{"overflow", `<segment bytes="99999999999999999999" number="1">a@x.invalid</segment>`, 0, true},
		{"valid control case", `<segment bytes="123" number="1">a@x.invalid</segment>`, 123, false},
		{"zero is valid", `<segment bytes="0" number="1">a@x.invalid</segment>`, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			n, err := nzb.Parse(strings.NewReader(segmentDoc("&quot;a.bin&quot;", tt.segment)))
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			segs := n.Files[0].Segments
			if len(segs) != 1 || segs[0].MessageID != "a@x.invalid" || segs[0].Bytes != tt.want {
				t.Fatalf("segments = %+v, want one segment with Bytes %d", segs, tt.want)
			}
			if got := hasWarning(n, "bytes"); got != tt.warn {
				t.Errorf("warning mentioning bytes = %v, want %v (warnings %q)", got, tt.warn, n.Warnings)
			}
		})
	}
}

// name.go: Parse derives File.Name with NameFromSubject, so the 255-byte cap
// holds for names that come out of a document.
func TestParse_LongSubjectName(t *testing.T) {
	long := strings.Repeat("日", 300) + ".rar"
	doc := segmentDoc("&quot;"+long+"&quot; yEnc (1/1)", `<segment bytes="1" number="1">a@x.invalid</segment>`)
	n, err := nzb.Parse(strings.NewReader(doc))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	name := n.Files[0].Name
	if len(name) > 255 || !utf8.ValidString(name) || !strings.HasSuffix(name, ".rar") {
		t.Errorf("Name = %d bytes %.40q..., want <= 255 bytes, valid UTF-8, ending in .rar", len(name), name)
	}
	if n.Files[0].Kind != nzb.KindRar {
		t.Errorf("Kind = %v, want KindRar", n.Files[0].Kind)
	}
}

// name.go SanitizeFileName: "A result longer than 255 bytes is shortened to
// 255 bytes at a UTF-8 boundary, keeping the extension (the part from the
// last '.') when it is at most 32 bytes."
func TestSanitizeFileName_LengthCap(t *testing.T) {
	tests := []struct {
		name string
		in   string
		// wantExact, when set, is the exact expected result.
		wantExact string
		// wantSuffix must be the end of the result.
		wantSuffix string
		// wantLen, when non-zero, is the exact expected length in bytes.
		wantLen int
		// minLen is a lower bound: the cut must not throw away more than the
		// partial rune at the boundary.
		minLen int
		// noSuffix must not be the end of the result.
		noSuffix string
	}{
		{name: "1000 ascii bytes keep extension", in: strings.Repeat("a", 996) + ".mkv", wantLen: 255, wantSuffix: ".mkv"},
		{name: "exactly 255 bytes is unchanged", in: strings.Repeat("a", 251) + ".mkv", wantExact: strings.Repeat("a", 251) + ".mkv"},
		{name: "256 bytes is cut to 255", in: strings.Repeat("a", 252) + ".mkv", wantLen: 255, wantSuffix: ".mkv"},
		{name: "254 bytes is unchanged", in: strings.Repeat("a", 250) + ".mkv", wantExact: strings.Repeat("a", 250) + ".mkv"},
		{name: "no extension is cut to 255", in: strings.Repeat("a", 1000), wantExact: strings.Repeat("a", 255)},
		{name: "300 two-byte runes plus extension", in: strings.Repeat("ä", 300) + ".rar", wantSuffix: ".rar", minLen: 252},
		{name: "300 three-byte runes plus extension", in: strings.Repeat("日", 300) + ".rar", wantSuffix: ".rar", minLen: 252},
		{name: "four-byte runes plus extension", in: strings.Repeat("😀", 100) + ".7z", wantSuffix: ".7z", minLen: 250},
		{name: "multi-byte runes without extension", in: strings.Repeat("日", 300), minLen: 253},
		// Extension is "." plus 31 bytes: at most 32 bytes whether or not the dot counts.
		{name: "extension of 32 bytes is kept", in: strings.Repeat("a", 400) + "." + strings.Repeat("e", 31), wantLen: 255, wantSuffix: "." + strings.Repeat("e", 31)},
		{name: "extension of 40 bytes is not kept", in: strings.Repeat("a", 400) + "." + strings.Repeat("e", 40), noSuffix: "." + strings.Repeat("e", 40)},
		{name: "extension of 34 bytes is not kept", in: strings.Repeat("a", 400) + "." + strings.Repeat("e", 33), noSuffix: "." + strings.Repeat("e", 33)},
		{name: "long extension with multi-byte runes", in: strings.Repeat("日", 100) + "." + strings.Repeat("ä", 30), noSuffix: "." + strings.Repeat("ä", 30)},
		// The cap applies after path separators are replaced and dots stripped.
		{name: "cap applies after sanitizing", in: "../" + strings.Repeat("a", 996) + ".mkv", wantLen: 255, wantSuffix: ".mkv"},
	}
	funcs := []struct {
		name string
		fn   func(string) string
	}{
		{"SanitizeFileName", nzb.SanitizeFileName},
		{"NameFromSubject", func(in string) string {
			return nzb.NameFromSubject(`Release - "` + in + `" yEnc (1/1)`)
		}},
	}
	for _, tt := range tests {
		for _, f := range funcs {
			t.Run(tt.name+"/"+f.name, func(t *testing.T) {
				got := f.fn(tt.in)
				tail := got[max(0, len(got)-50):]
				if len(got) > 255 {
					t.Errorf("result has %d bytes, want at most 255", len(got))
				}
				if !utf8.ValidString(got) {
					t.Errorf("result is not valid UTF-8: ...%q", tail)
				}
				if tt.wantExact != "" && got != tt.wantExact {
					t.Errorf("got %d bytes ...%q, want %d bytes", len(got), tail, len(tt.wantExact))
				}
				if tt.wantLen != 0 && len(got) != tt.wantLen {
					t.Errorf("got %d bytes, want exactly %d", len(got), tt.wantLen)
				}
				if tt.minLen != 0 && len(got) < tt.minLen {
					t.Errorf("got %d bytes, want at least %d (only the partial rune may be lost)", len(got), tt.minLen)
				}
				if tt.wantSuffix != "" && !strings.HasSuffix(got, tt.wantSuffix) {
					t.Errorf("got ...%q, want suffix %q", tail, tt.wantSuffix)
				}
				if tt.noSuffix != "" && strings.HasSuffix(got, tt.noSuffix) {
					t.Errorf("long extension %q was kept: ...%q", tt.noSuffix, tail)
				}
				checkSafeName(t, got)
			})
		}
	}
}
