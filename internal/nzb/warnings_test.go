package nzb_test

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"downstream/internal/nzb"
)

// fileElem builds one <file> element. subject must already be XML-escaped.
func fileElem(subject string, segments ...string) string {
	return `<file poster="p@example.com" date="1" subject="` + subject + `">` +
		`<groups><group>alt.binaries.example</group></groups>` +
		`<segments>` + strings.Join(segments, "") + `</segments></file>`
}

// docOf wraps file elements into an NZB document.
func docOf(files ...string) string {
	return `<?xml version="1.0" encoding="utf-8"?>` +
		`<nzb xmlns="http://www.newzbin.com/DTD/2003/nzb">` + strings.Join(files, "") + `</nzb>`
}

// warningsWith returns the warnings that contain every keyword, compared
// case-insensitively.
func warningsWith(n *nzb.NZB, keywords ...string) []string {
	var out []string
nextWarning:
	for _, w := range n.Warnings {
		lw := strings.ToLower(w)
		for _, k := range keywords {
			if !strings.Contains(lw, strings.ToLower(k)) {
				continue nextWarning
			}
		}
		out = append(out, w)
	}
	return out
}

// noBytesSegments returns count segments that have no bytes attribute.
func noBytesSegments(count int, prefix string) []string {
	segs := make([]string, count)
	for i := range segs {
		segs[i] = fmt.Sprintf(`<segment number="%d">%s%d@x.invalid</segment>`, i+1, prefix, i+1)
	}
	return segs
}

// nzb.go Segment.Bytes: "Parse adds one warning per file that has such
// segments, with their count." A file with 1000 broken segments must not
// produce 1000 warnings.
func TestParse_BytesWarningsSummarised(t *testing.T) {
	t.Run("1000 segments without bytes give one warning with the count", func(t *testing.T) {
		n, err := nzb.Parse(strings.NewReader(docOf(
			fileElem("&quot;big.bin&quot;", noBytesSegments(1000, "s")...))))
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if got := len(n.Files[0].Segments); got != 1000 {
			t.Fatalf("got %d segments, want 1000 (a missing bytes attribute must not drop segments)", got)
		}
		if len(n.Warnings) != 1 {
			t.Fatalf("got %d warnings, want exactly 1: first few %q", len(n.Warnings), n.Warnings[:min(3, len(n.Warnings))])
		}
		w := n.Warnings[0]
		for _, want := range []string{"bytes", "1000", "big.bin"} {
			if !strings.Contains(strings.ToLower(w), want) {
				t.Errorf("warning %q does not mention %q", w, want)
			}
		}
	})

	t.Run("count covers only the segments with a bad bytes attribute", func(t *testing.T) {
		segs := []string{
			`<segment bytes="10" number="1">ok1@x.invalid</segment>`,
			`<segment bytes="abc" number="2">bad2@x.invalid</segment>`,
			`<segment bytes="-5" number="3">bad3@x.invalid</segment>`,
			`<segment number="4">bad4@x.invalid</segment>`,
			`<segment bytes="10" number="5">ok5@x.invalid</segment>`,
		}
		n, err := nzb.Parse(strings.NewReader(docOf(fileElem("&quot;mix.bin&quot;", segs...))))
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if len(n.Warnings) != 1 {
			t.Fatalf("got %d warnings, want exactly 1: %q", len(n.Warnings), n.Warnings)
		}
		if !strings.Contains(strings.ToLower(n.Warnings[0]), "bytes") || !strings.Contains(n.Warnings[0], "3") {
			t.Errorf("warning %q should mention bytes and the count 3", n.Warnings[0])
		}
	})

	t.Run("two affected files give two warnings", func(t *testing.T) {
		n, err := nzb.Parse(strings.NewReader(docOf(
			fileElem("&quot;first.bin&quot;", noBytesSegments(7, "a")...),
			fileElem("&quot;second.bin&quot;", noBytesSegments(1000, "b")...))))
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if len(n.Warnings) != 2 {
			t.Fatalf("got %d warnings, want exactly 2: first few %q", len(n.Warnings), n.Warnings[:min(3, len(n.Warnings))])
		}
		for _, want := range []struct{ file, count string }{{"first.bin", "7"}, {"second.bin", "1000"}} {
			if got := warningsWith(n, "bytes", want.file, want.count); len(got) != 1 {
				t.Errorf("warnings mentioning bytes, %s and %s = %q, want exactly one", want.file, want.count, got)
			}
		}
	})

	t.Run("only the affected file is warned about", func(t *testing.T) {
		n, err := nzb.Parse(strings.NewReader(docOf(
			fileElem("&quot;good.bin&quot;", `<segment bytes="10" number="1">g1@x.invalid</segment>`),
			fileElem("&quot;bad.bin&quot;", noBytesSegments(4, "b")...))))
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if len(n.Warnings) != 1 || !strings.Contains(n.Warnings[0], "bad.bin") {
			t.Errorf("warnings = %q, want exactly one, about bad.bin", n.Warnings)
		}
	})

	t.Run("file with valid bytes gives no warning", func(t *testing.T) {
		segs := make([]string, 1000)
		for i := range segs {
			segs[i] = fmt.Sprintf(`<segment bytes="%d" number="%d">v%d@x.invalid</segment>`, 100+i, i+1, i+1)
		}
		n, err := nzb.Parse(strings.NewReader(docOf(fileElem("&quot;ok.bin&quot;", segs...))))
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if len(n.Warnings) != 0 {
			t.Errorf("warnings = %q, want none", n.Warnings)
		}
	})
}

// nzb.go Segment.MessageID: "Segments whose id is longer than 248 octets
// without brackets (250 with them, RFC 3977 §3.6) or contains control
// characters, spaces or angle brackets
// are dropped with a warning." Surrounding brackets and whitespace are
// stripped first (nzb.md "<segment>": "without angle brackets. Trim
// whitespace.").
func TestParse_UnsafeMessageIDs(t *testing.T) {
	long := func(n int) string { return strings.Repeat("a", n-len("@x.invalid")) + "@x.invalid" }

	tests := []struct {
		name string
		// id is the verbatim, XML-escaped element content.
		id string
		// want is the stored MessageID, or "" if the segment is dropped.
		want string
	}{
		{"plain id is kept", "abc@x.invalid", "abc@x.invalid"},
		{"surrounding whitespace is trimmed", " \n\t abc@x.invalid \n ", "abc@x.invalid"},
		{"surrounding angle brackets are stripped", "&lt;abc@x.invalid&gt;", "abc@x.invalid"},
		{"brackets and whitespace are stripped", "  &lt;abc@x.invalid&gt;\n", "abc@x.invalid"},

		// RFC 3977 §3.6: at most 250 octets including the angle brackets, so
		// at most 248 octets for the bare id (nzb.go MessageID).
		{"exactly 248 octets is kept", long(248), long(248)},
		{"249 octets is dropped", long(249), ""},
		{"1000 octets is dropped", long(1000), ""},
		{"248 octets in brackets is kept", "&lt;" + long(248) + "&gt;", long(248)},
		{"249 octets in brackets is dropped", "&lt;" + long(249) + "&gt;", ""},
		// 125 two-byte runes are 250 octets but only 125 runes: the limit
		// counts octets, not runes.
		{"125 two-byte runes (250 octets) is dropped", strings.Repeat("é", 125), ""},

		{"space inside", "ab c@x.invalid", ""},
		{"tab inside", "ab&#9;c@x.invalid", ""},
		{"line feed inside", "ab&#10;c@x.invalid", ""},
		{"carriage return inside", "ab&#13;c@x.invalid", ""},
		{"DEL inside", "ab\x7fc@x.invalid", ""},
		{"less-than inside", "ab&lt;c@x.invalid", ""},
		{"greater-than inside", "ab&gt;c@x.invalid", ""},
		{"brackets inside after stripping", "&lt;ab&lt;c&gt;@x.invalid&gt;", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc := docOf(fileElem("&quot;a.bin&quot;",
				`<segment bytes="10" number="1">first@x.invalid</segment>`,
				`<segment bytes="10" number="2">`+tt.id+`</segment>`,
				`<segment bytes="10" number="3">third@x.invalid</segment>`))
			n, err := nzb.Parse(strings.NewReader(doc))
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if len(n.Files) != 1 {
				t.Fatalf("got %d files, want 1", len(n.Files))
			}
			var nums []int
			var ids []string
			for _, s := range n.Files[0].Segments {
				nums = append(nums, s.Number)
				ids = append(ids, s.MessageID)
			}
			if tt.want == "" {
				if !reflect.DeepEqual(nums, []int{1, 3}) {
					t.Errorf("segment numbers = %v, want [1 3] (segment 2 dropped)", nums)
				}
				if len(n.Warnings) == 0 {
					t.Errorf("no warning for the dropped segment")
				}
				return
			}
			if !reflect.DeepEqual(nums, []int{1, 2, 3}) || ids[1] != tt.want {
				t.Errorf("segments = %v %q, want numbers [1 2 3] with id 2 %q", nums, ids, tt.want)
			}
			if len(n.Warnings) != 0 {
				t.Errorf("warnings = %q, want none", n.Warnings)
			}
		})
	}

	// nzb.md "Robustness": files with zero segments are skipped with a
	// warning. That includes files whose segments were all dropped.
	t.Run("file left without segments is dropped with a warning", func(t *testing.T) {
		doc := docOf(
			fileElem("&quot;good.bin&quot;", `<segment bytes="10" number="1">good@x.invalid</segment>`),
			fileElem("&quot;bad.bin&quot;",
				`<segment bytes="10" number="1">has space@x.invalid</segment>`,
				`<segment bytes="10" number="2">`+long(249)+`</segment>`))
		n, err := nzb.Parse(strings.NewReader(doc))
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if len(n.Files) != 1 || n.Files[0].Name != "good.bin" {
			t.Fatalf("files = %+v, want only good.bin", n.Files)
		}
		if got := warningsWith(n, "bad.bin"); len(got) == 0 {
			t.Errorf("no warning mentions the dropped file bad.bin: %q", n.Warnings)
		}
	})

	t.Run("no file left gives ErrNoFiles", func(t *testing.T) {
		doc := docOf(fileElem("&quot;bad.bin&quot;",
			`<segment bytes="10" number="1">has space@x.invalid</segment>`,
			`<segment bytes="10" number="2">`+long(249)+`</segment>`,
			`<segment bytes="10" number="3">a&lt;b@x.invalid</segment>`))
		n, err := nzb.Parse(strings.NewReader(doc))
		if !errors.Is(err, nzb.ErrNoFiles) {
			t.Fatalf("Parse error = %v (nzb %+v), want ErrNoFiles", err, n)
		}
	})
}
