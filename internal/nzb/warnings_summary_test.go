package nzb_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"downstream/internal/nzb"
)

// ROADMAP.md M2, "nzb.Parse": the per-segment warnings (unsafe, empty or
// duplicate message-ids, invalid or too-high numbers) are summarised per
// file and kind, like the bytes warning (nzb.go Segment.Bytes: "one warning
// per file that has such segments, with their count"), so a hostile NZB
// cannot produce millions of warning strings.

const summaryCount = 10000

// sumSeg builds one segment element with a valid bytes attribute.
func sumSeg(number, id string) string {
	return `<segment bytes="10" number="` + number + `">` + id + `</segment>`
}

// sumFile builds a <file> element with a plain subject name. name must not
// need XML escaping.
func sumFile(name string, segments []string) string {
	return `<file poster="p@example.com" date="1" subject="&quot;` + name + `&quot; yEnc (1/1)">` +
		`<groups><group>alt.binaries.example</group></groups>` +
		`<segments>` + strings.Join(segments, "") + `</segments></file>`
}

func sumDoc(files ...string) string {
	return `<?xml version="1.0" encoding="utf-8"?>` +
		`<nzb xmlns="http://www.newzbin.com/DTD/2003/nzb">` + strings.Join(files, "") + `</nzb>`
}

// goodSegments returns the three valid segments 1..3 that every case keeps.
func goodSegments() []string {
	return []string{
		sumSeg("1", "good1@x.invalid"),
		sumSeg("2", "good2@x.invalid"),
		sumSeg("3", "good3@x.invalid"),
	}
}

func segmentNumbers(f nzb.File) []int {
	var nums []int
	for _, s := range f.Segments {
		nums = append(nums, s.Number)
	}
	return nums
}

// mentionsCount reports whether w contains count as a decimal number that
// is not part of a longer number.
func mentionsCount(w string, count int) bool {
	s := fmt.Sprint(count)
	for i := 0; ; {
		j := strings.Index(w[i:], s)
		if j < 0 {
			return false
		}
		start, end := i+j, i+j+len(s)
		beforeOK := start == 0 || w[start-1] < '0' || w[start-1] > '9'
		afterOK := end == len(w) || w[end] < '0' || w[end] > '9'
		if beforeOK && afterOK {
			return true
		}
		i = start + 1
	}
}

// Each kind of dropped segment gives one warning per file that names the
// file and the number of dropped segments, and the segments are dropped as
// before.
func TestParse_SegmentWarningsSummarised(t *testing.T) {
	tests := []struct {
		name string
		// extra builds count offending segments.
		extra func(count int) []string
		// wantNums are the numbers of the kept segments.
		wantNums []int
		// keywords: the warning must mention at least one of them, so the
		// reader can tell the kind (compared case-insensitively).
		keywords []string
	}{
		{
			// nzb.md "Robustness": duplicate segments, keep the first and
			// report the rest.
			name: "duplicate segment numbers",
			extra: func(count int) []string {
				segs := make([]string, count)
				for i := range segs {
					segs[i] = sumSeg("2", fmt.Sprintf("dup%d@x.invalid", i))
				}
				return segs
			},
			wantNums: []int{1, 2, 3},
			keywords: []string{"duplicate"},
		},
		{
			// nzb.go Segment.MessageID: ids with spaces, control characters
			// or angle brackets are dropped with a warning.
			name: "unsafe message-ids",
			extra: func(count int) []string {
				segs := make([]string, count)
				for i := range segs {
					segs[i] = sumSeg(fmt.Sprint(i+4), fmt.Sprintf("bad id %d@x.invalid", i))
				}
				return segs
			},
			wantNums: []int{1, 2, 3},
			keywords: []string{"unsafe", "message-id"},
		},
		{
			name: "overlong message-ids",
			extra: func(count int) []string {
				long := strings.Repeat("a", 249)
				segs := make([]string, count)
				for i := range segs {
					segs[i] = sumSeg(fmt.Sprint(i+4), fmt.Sprintf("%s%d@x", long, i))
				}
				return segs
			},
			wantNums: []int{1, 2, 3},
			keywords: []string{"unsafe", "message-id"},
		},
		{
			name: "empty message-ids",
			extra: func(count int) []string {
				segs := make([]string, count)
				for i := range segs {
					segs[i] = sumSeg(fmt.Sprint(i+4), " ")
				}
				return segs
			},
			wantNums: []int{1, 2, 3},
			keywords: []string{"empty", "message-id"},
		},
		{
			// nzb.go MaxSegmentNumber: segments with a higher number are
			// dropped with a warning.
			name: "numbers above MaxSegmentNumber",
			extra: func(count int) []string {
				segs := make([]string, count)
				for i := range segs {
					segs[i] = sumSeg(fmt.Sprint(nzb.MaxSegmentNumber+1+i), fmt.Sprintf("over%d@x.invalid", i))
				}
				return segs
			},
			wantNums: []int{1, 2, 3},
			keywords: []string{"limit", "above", "too high", "high", "maximum", "exceed", "cap", "over"},
		},
		{
			name: "invalid numbers",
			extra: func(count int) []string {
				forms := []string{"abc", "0", "-3", "", "1.5", "99999999999999999999"}
				segs := make([]string, count)
				for i := range segs {
					segs[i] = sumSeg(forms[i%len(forms)], fmt.Sprintf("inv%d@x.invalid", i))
				}
				return segs
			},
			wantNums: []int{1, 2, 3},
			keywords: []string{"invalid", "number"},
		},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprintf("%s: %d segments give one warning with the count", tt.name, summaryCount), func(t *testing.T) {
			segs := append(goodSegments(), tt.extra(summaryCount)...)
			n, err := nzb.Parse(strings.NewReader(sumDoc(sumFile("big.bin", segs))))
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if len(n.Files) != 1 {
				t.Fatalf("got %d files, want 1", len(n.Files))
			}
			if got := segmentNumbers(n.Files[0]); !reflect.DeepEqual(got, tt.wantNums) {
				t.Errorf("kept segment numbers = %v, want %v (dropping must not change)", got, tt.wantNums)
			}
			if len(n.Warnings) != 1 {
				t.Fatalf("got %d warnings, want exactly 1 for %d offending segments; first few: %q",
					len(n.Warnings), summaryCount, n.Warnings[:min(3, len(n.Warnings))])
			}
			w := n.Warnings[0]
			if !strings.Contains(w, "big.bin") {
				t.Errorf("warning %q does not name the file big.bin", w)
			}
			if !mentionsCount(w, summaryCount) {
				t.Errorf("warning %q does not mention the count %d", w, summaryCount)
			}
			if !hasWarning(n, tt.keywords...) {
				t.Errorf("warning %q mentions none of %q, the reader cannot tell the kind", w, tt.keywords)
			}
		})
	}
}

// A single offending segment still produces a warning, and a small count is
// reported exactly.
func TestParse_SegmentWarningsSmallCounts(t *testing.T) {
	for _, count := range []int{1, 2, 7} {
		t.Run(fmt.Sprintf("%d duplicates", count), func(t *testing.T) {
			segs := goodSegments()
			for i := range count {
				segs = append(segs, sumSeg("2", fmt.Sprintf("dup%d@x.invalid", i)))
			}
			n, err := nzb.Parse(strings.NewReader(sumDoc(sumFile("small.bin", segs))))
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if len(n.Warnings) != 1 {
				t.Fatalf("got %d warnings, want exactly 1: %q", len(n.Warnings), n.Warnings)
			}
			if w := n.Warnings[0]; !strings.Contains(w, "small.bin") || !mentionsCount(w, count) {
				t.Errorf("warning %q should name small.bin and the count %d", w, count)
			}
			if got := n.Files[0].Segments[1].MessageID; got != "good2@x.invalid" {
				t.Errorf("segment 2 id = %q, want the first occurrence good2@x.invalid", got)
			}
		})
	}
}

// All kinds in one file: at most one warning per kind (five kinds here), each
// count appears, and the kept segments are the valid ones.
func TestParse_SegmentWarningsAllKindsInOneFile(t *testing.T) {
	const (
		dups    = 1001
		unsafe  = 1002
		empty   = 1003
		tooHigh = 1004
		badNum  = 1005
	)
	segs := goodSegments()
	for i := range dups {
		segs = append(segs, sumSeg("1", fmt.Sprintf("dup%d@x.invalid", i)))
	}
	for i := range unsafe {
		segs = append(segs, sumSeg(fmt.Sprint(10+i), fmt.Sprintf("bad id %d@x.invalid", i)))
	}
	for i := range empty {
		segs = append(segs, sumSeg(fmt.Sprint(2000+i), ""))
	}
	for i := range tooHigh {
		segs = append(segs, sumSeg(fmt.Sprint(nzb.MaxSegmentNumber+1+i), fmt.Sprintf("over%d@x.invalid", i)))
	}
	for i := range badNum {
		segs = append(segs, sumSeg("x"+fmt.Sprint(i), fmt.Sprintf("inv%d@x.invalid", i)))
	}
	n, err := nzb.Parse(strings.NewReader(sumDoc(sumFile("mixed.bin", segs))))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if got := segmentNumbers(n.Files[0]); !reflect.DeepEqual(got, []int{1, 2, 3}) {
		t.Errorf("kept segment numbers = %v, want [1 2 3]", got)
	}
	if len(n.Warnings) > 5 {
		t.Errorf("got %d warnings, want at most 5 (one per kind and file); first few: %q", len(n.Warnings), n.Warnings[:3])
	}
	for _, count := range []int{dups, unsafe, empty, tooHigh, badNum} {
		found := false
		for _, w := range n.Warnings {
			if mentionsCount(w, count) && strings.Contains(w, "mixed.bin") {
				found = true
			}
		}
		if !found {
			t.Errorf("no warning names mixed.bin and the count %d: %q", count, n.Warnings)
		}
	}
}

// Summaries are per file: two files with the same problem give two warnings,
// each with its own name and count, and a clean file in between gives none.
func TestParse_SegmentWarningsPerFile(t *testing.T) {
	dupSegs := func(count int) []string {
		segs := goodSegments()
		for i := range count {
			segs = append(segs, sumSeg("1", fmt.Sprintf("dup%d@x.invalid", i)))
		}
		return segs
	}
	n, err := nzb.Parse(strings.NewReader(sumDoc(
		sumFile("first.bin", dupSegs(summaryCount)),
		sumFile("clean.bin", goodSegments()),
		sumFile("second.bin", dupSegs(500)),
	)))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(n.Files) != 3 {
		t.Fatalf("got %d files, want 3", len(n.Files))
	}
	if len(n.Warnings) != 2 {
		t.Fatalf("got %d warnings, want exactly 2 (one per affected file): first few %q", len(n.Warnings), n.Warnings[:min(3, len(n.Warnings))])
	}
	for _, want := range []struct {
		file  string
		count int
	}{{"first.bin", summaryCount}, {"second.bin", 500}} {
		matched := 0
		for _, w := range n.Warnings {
			if strings.Contains(w, want.file) && mentionsCount(w, want.count) {
				matched++
			}
		}
		if matched != 1 {
			t.Errorf("warnings naming %s with count %d = %d, want 1: %q", want.file, want.count, matched, n.Warnings)
		}
	}
	for _, w := range n.Warnings {
		if strings.Contains(w, "clean.bin") {
			t.Errorf("warning %q is about the clean file", w)
		}
	}
}

// A file whose segments are all dropped is still skipped with a warning that
// names it (nzb.md "Robustness"), and the number of warnings stays bounded.
func TestParse_SegmentWarningsFileDropped(t *testing.T) {
	var segs []string
	for i := range summaryCount {
		segs = append(segs, sumSeg(fmt.Sprint(i+1), fmt.Sprintf("bad id %d@x.invalid", i)))
	}
	n, err := nzb.Parse(strings.NewReader(sumDoc(
		sumFile("keep.bin", goodSegments()),
		sumFile("gone.bin", segs),
	)))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(n.Files) != 1 || n.Files[0].Name != "keep.bin" {
		t.Fatalf("Files = %+v, want only keep.bin", n.Files)
	}
	if len(n.Warnings) > 2 {
		t.Errorf("got %d warnings, want at most 2 (the unsafe-id summary and the skipped-file warning)", len(n.Warnings))
	}
	if !hasWarning(n, "gone.bin") {
		t.Errorf("no warning names the dropped file gone.bin: %q", n.Warnings)
	}
}
