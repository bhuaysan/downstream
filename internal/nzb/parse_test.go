package nzb_test

import (
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"downstream/internal/nzb"
)

type wantSeg struct {
	number int
	bytes  int64
	id     string
}

type wantFile struct {
	poster   string
	date     int64
	subject  string
	groups   []string
	name     string
	kind     nzb.Kind
	segments []wantSeg
}

func checkFiles(t *testing.T, got []nzb.File, want []wantFile) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %d files, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		g := got[i]
		if g.Poster != w.poster {
			t.Errorf("file %d: Poster = %q, want %q", i, g.Poster, w.poster)
		}
		if !g.Date.Equal(time.Unix(w.date, 0)) {
			t.Errorf("file %d: Date = %v, want %v", i, g.Date, time.Unix(w.date, 0))
		}
		if g.Subject != w.subject {
			t.Errorf("file %d: Subject = %q, want %q", i, g.Subject, w.subject)
		}
		if !reflect.DeepEqual(g.Groups, w.groups) {
			t.Errorf("file %d: Groups = %q, want %q", i, g.Groups, w.groups)
		}
		if g.Name != w.name {
			t.Errorf("file %d: Name = %q, want %q", i, g.Name, w.name)
		}
		if g.Kind != w.kind {
			t.Errorf("file %d: Kind = %v, want %v", i, g.Kind, w.kind)
		}
		if len(g.Segments) != len(w.segments) {
			t.Errorf("file %d: got %d segments, want %d: %+v", i, len(g.Segments), len(w.segments), g.Segments)
			continue
		}
		for j, ws := range w.segments {
			gs := g.Segments[j]
			if gs.Number != ws.number || gs.Bytes != ws.bytes || gs.MessageID != ws.id {
				t.Errorf("file %d segment %d = %+v, want {Number:%d Bytes:%d MessageID:%q}",
					i, j, gs, ws.number, ws.bytes, ws.id)
			}
		}
	}
}

// basicFiles is the expected content of basic.nzb, no_namespace.nzb and
// basic.nzb.gz.
var basicFiles = []wantFile{
	{
		poster:  "poster1@example.com",
		date:    1700000000,
		subject: `Example.Release [01/04] - "example.release.part01.rar" yEnc (1/3)`,
		groups:  []string{"alt.binaries.example"},
		name:    "example.release.part01.rar",
		kind:    nzb.KindRar,
		segments: []wantSeg{
			{1, 768000, "part01seg1@news.example.invalid"},
			{2, 768000, "part01seg2@news.example.invalid"},
			{3, 512000, "part01seg3@news.example.invalid"},
		},
	},
	{
		poster:  "poster1@example.com",
		date:    1700000010,
		subject: `Example.Release [02/04] - "example.release.part02.rar" yEnc (1/2)`,
		groups:  []string{"alt.binaries.example"},
		name:    "example.release.part02.rar",
		kind:    nzb.KindRar,
		segments: []wantSeg{
			{1, 768000, "part02seg1@news.example.invalid"},
			{2, 300000, "part02seg2@news.example.invalid"},
		},
	},
	{
		poster:  "poster1@example.com",
		date:    1700000020,
		subject: `Example.Release [03/04] - "example.release.vol00+01.par2" yEnc (1/2)`,
		groups:  []string{"alt.binaries.example"},
		name:    "example.release.vol00+01.par2",
		kind:    nzb.KindPar2Volume,
		segments: []wantSeg{
			{1, 768000, "par2vol1seg1@news.example.invalid"},
			{2, 768000, "par2vol1seg2@news.example.invalid"},
		},
	},
	{
		poster:  "poster1@example.com",
		date:    1700000030,
		subject: `Example.Release [04/04] - "example.release.par2" yEnc (1/2)`,
		groups:  []string{"alt.binaries.example"},
		name:    "example.release.par2",
		kind:    nzb.KindPar2Index,
		segments: []wantSeg{
			{1, 20000, "par2idx1seg1@news.example.invalid"},
			{2, 12000, "par2idx1seg2@news.example.invalid"},
		},
	},
}

var basicMeta = map[string][]string{
	"title":    {"Example.Release.2024.1080p"},
	"password": {"secret"},
	"category": {"Movies"},
}

// nzb.md "Example", "Elements and attributes", "Deriving the file name",
// "Classifying files": the full happy path.
func TestParse_Basic(t *testing.T) {
	for _, fixture := range []string{"basic.nzb", "no_namespace.nzb", "basic.nzb.gz"} {
		t.Run(fixture, func(t *testing.T) {
			n := parseFixture(t, fixture)
			if !reflect.DeepEqual(n.Meta, basicMeta) {
				t.Errorf("Meta = %v, want %v", n.Meta, basicMeta)
			}
			if got := n.Title(); got != "Example.Release.2024.1080p" {
				t.Errorf("Title() = %q", got)
			}
			if got := n.Password(); got != "secret" {
				t.Errorf("Password() = %q", got)
			}
			checkFiles(t, n.Files, basicFiles)
			if len(n.Warnings) != 0 {
				t.Errorf("Warnings = %q, want none for a clean document", n.Warnings)
			}
		})
	}
}

// nzb.md "Elements and attributes": "Parse with the namespace, but also accept
// files without it", and "Real-world quirks": gzip is detected by magic bytes.
func TestParse_VariantsEqualBasic(t *testing.T) {
	base := normalize(parseFixture(t, "basic.nzb"))
	for _, fixture := range []string{"no_namespace.nzb", "basic.nzb.gz"} {
		t.Run(fixture, func(t *testing.T) {
			got := normalize(parseFixture(t, fixture))
			if !reflect.DeepEqual(got, base) {
				t.Errorf("result differs from basic.nzb:\n got  %+v\n want %+v", got, base)
			}
		})
	}
}

// nzb.md "Real-world quirks": gzip detection uses magic bytes, so it must work
// even when the reader hands out one byte at a time.
func TestParse_GzipOneByteReads(t *testing.T) {
	raw, err := os.ReadFile("testdata/basic.nzb.gz")
	if err != nil {
		t.Fatal(err)
	}
	n, err := nzb.Parse(&oneByteReader{r: bytes.NewReader(raw)})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	checkFiles(t, n.Files, basicFiles)
}

type oneByteReader struct{ r io.Reader }

func (o *oneByteReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	return o.r.Read(p[:1])
}

// nzb.md "<segment>": segments may be listed out of order and numbers may have
// gaps; sort by number.
func TestParse_OutOfOrderSegments(t *testing.T) {
	n := parseFixture(t, "out_of_order_segments.nzb")
	checkFiles(t, n.Files, []wantFile{{
		poster:  "poster2@example.com",
		date:    1700000100,
		subject: `Example.Release [01/01] - "example.release.mkv" yEnc (1/5)`,
		groups:  []string{"alt.binaries.example"},
		name:    "example.release.mkv",
		kind:    nzb.KindOther,
		segments: []wantSeg{
			{1, 768000, "ooo1@news.example.invalid"},
			{2, 768000, "ooo2@news.example.invalid"},
			{3, 768000, "ooo3@news.example.invalid"},
			{5, 768000, "ooo5@news.example.invalid"}, // gap at 4 is kept
		},
	}})
}

// nzb.md "Robustness": duplicate segments, keep the first and report the rest.
func TestParse_DuplicateSegments(t *testing.T) {
	n := parseFixture(t, "duplicate_segments.nzb")
	checkFiles(t, n.Files, []wantFile{{
		poster:  "poster3@example.com",
		date:    1700000200,
		subject: `Example.Release [01/01] - "example.release.nfo" yEnc (1/3)`,
		groups:  []string{"alt.binaries.example"},
		name:    "example.release.nfo",
		kind:    nzb.KindOther,
		segments: []wantSeg{
			{1, 768000, "dup1@news.example.invalid"},
			{2, 768000, "dup2-first@news.example.invalid"}, // first occurrence wins
			{3, 768000, "dup3@news.example.invalid"},
		},
	}})
	if !hasWarning(n, "2", "dup2") {
		t.Errorf("no warning mentioning the duplicate segment 2: %q", n.Warnings)
	}
}

// nzb.md "Robustness": duplicate files (same subject) keep both but warn.
func TestParse_DuplicateSubjects(t *testing.T) {
	n := parseFixture(t, "duplicate_subjects.nzb")
	if len(n.Files) != 2 {
		t.Fatalf("got %d files, want both duplicates kept", len(n.Files))
	}
	for i, id := range []string{"dupsubj1@news.example.invalid", "dupsubj2@news.example.invalid"} {
		f := n.Files[i]
		if f.Name != "example.release.sfv" || f.Kind != nzb.KindOther {
			t.Errorf("file %d: Name=%q Kind=%v", i, f.Name, f.Kind)
		}
		if len(f.Segments) != 1 || f.Segments[0].MessageID != id {
			t.Errorf("file %d: segments = %+v, want one with id %q (document order)", i, f.Segments, id)
		}
	}
	if !hasWarning(n, "example.release.sfv", "duplicate") {
		t.Errorf("no warning for the duplicate subject: %q", n.Warnings)
	}
}

// nzb.md "Robustness": files with zero segments are skipped with a warning.
func TestParse_ZeroSegments(t *testing.T) {
	n := parseFixture(t, "zero_segments.nzb")
	if len(n.Files) != 1 {
		t.Fatalf("got %d files, want 1 (empty file dropped): %+v", len(n.Files), n.Files)
	}
	if n.Files[0].Name != "example.release.txt" {
		t.Errorf("kept file Name = %q, want example.release.txt", n.Files[0].Name)
	}
	if !hasWarning(n, "example.release.empty") {
		t.Errorf("no warning naming the skipped file: %q", n.Warnings)
	}
}

// nzb.go ErrNoFiles: no file with at least one segment.
func TestParse_OnlyEmptyFiles(t *testing.T) {
	_, err := parseFixtureErr(t, "only_empty_files.nzb")
	if !errors.Is(err, nzb.ErrNoFiles) {
		t.Fatalf("err = %v, want ErrNoFiles", err)
	}
}

// nzb.go ErrNoFiles: a well-formed document without any <file> element.
func TestParse_NoFileElements(t *testing.T) {
	tests := []struct {
		name string
		doc  string
	}{
		{"empty root", `<nzb></nzb>`},
		{"self closing with namespace", `<nzb xmlns="http://www.newzbin.com/DTD/2003/nzb"/>`},
		{"head only", `<?xml version="1.0"?><nzb><head><meta type="title">x</meta></head></nzb>`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := nzb.Parse(strings.NewReader(tt.doc))
			if !errors.Is(err, nzb.ErrNoFiles) {
				t.Fatalf("err = %v, want ErrNoFiles", err)
			}
		})
	}
}

// nzb.md "Elements and attributes": <meta> keys are kept in a map, unknown
// types are kept. nzb.go: keys are lower-cased and a type may repeat.
func TestParse_MetaVariants(t *testing.T) {
	n := parseFixture(t, "meta_variants.nzb")
	want := map[string][]string{
		"title":    {"Example.Show.S01E02.720p"},
		"password": {"hunter2"},
		"tag":      {"example", "sample"}, // both kept, in document order
		"x-custom": {"made-up value"},
	}
	if !reflect.DeepEqual(n.Meta, want) {
		t.Errorf("Meta = %v, want %v", n.Meta, want)
	}
	if got := n.Title(); got != "Example.Show.S01E02.720p" {
		t.Errorf("Title() = %q (type attribute \"TITLE\" must match case-insensitively)", got)
	}
	if got := n.Password(); got != "hunter2" {
		t.Errorf("Password() = %q", got)
	}
}

// nzb.md "<segment>": "Text content - the message-id without angle brackets.
// Trim whitespace."
func TestParse_WhitespaceMessageIDs(t *testing.T) {
	n := parseFixture(t, "whitespace_message_ids.nzb")
	if len(n.Files) != 1 {
		t.Fatalf("got %d files, want 1", len(n.Files))
	}
	f := n.Files[0]
	if f.Name != "example.release.r00" || f.Kind != nzb.KindRar {
		t.Errorf("Name=%q Kind=%v", f.Name, f.Kind)
	}
	want := []string{"ws1@news.example.invalid", "ws2@news.example.invalid", "ws3@news.example.invalid"}
	if len(f.Segments) != len(want) {
		t.Fatalf("got %d segments, want %d", len(f.Segments), len(want))
	}
	for i, id := range want {
		if f.Segments[i].MessageID != id {
			t.Errorf("segment %d MessageID = %q, want %q", i, f.Segments[i].MessageID, id)
		}
	}
}

// nzb.go File.Date: zero time when the attribute is missing or not a number;
// a non-number is also reported in Warnings. The file is still kept.
func TestParse_BadDate(t *testing.T) {
	n := parseFixture(t, "bad_date.nzb")
	if len(n.Files) != 2 {
		t.Fatalf("got %d files, want 2", len(n.Files))
	}
	if !n.Files[0].Date.IsZero() {
		t.Errorf("date=\"not-a-number\": Date = %v, want zero time", n.Files[0].Date)
	}
	if !n.Files[1].Date.IsZero() {
		t.Errorf("missing date attribute: Date = %v, want zero time", n.Files[1].Date)
	}
	if !hasWarning(n, "not-a-number", "date") {
		t.Errorf("no warning for the unparsable date: %q", n.Warnings)
	}
}

// nzb.md "Deriving the file name": always sanitize, also when the subject has
// no quotes or tries path traversal.
func TestParse_NoQuotesSubject(t *testing.T) {
	n := parseFixture(t, "no_quotes_subject.nzb")
	if len(n.Files) != 3 {
		t.Fatalf("got %d files, want 3", len(n.Files))
	}
	for i, f := range n.Files {
		t.Run(fmt.Sprintf("file%d", i), func(t *testing.T) {
			checkSafeName(t, f.Name)
			if want := nzb.NameFromSubject(f.Subject); f.Name != want {
				t.Errorf("Name = %q, want NameFromSubject(Subject) = %q", f.Name, want)
			}
			if want := nzb.Classify(f.Name); f.Kind != want {
				t.Errorf("Kind = %v, want Classify(Name) = %v", f.Kind, want)
			}
		})
	}
	// Whole subject is the fallback; the words must survive sanitizing.
	if !strings.Contains(n.Files[0].Name, "unquoted name.nfo") {
		t.Errorf("file 0 Name = %q, want the unquoted subject text kept", n.Files[0].Name)
	}
	// SanitizeFileName replaces separators with "_" and drops dot elements, see name_test.go.
	if n.Files[1].Name != "etc_passwd" {
		t.Errorf("file 1 Name = %q, want %q", n.Files[1].Name, "etc_passwd")
	}
	if n.Files[2].Name != "hidden_evil.rar" {
		t.Errorf("file 2 Name = %q, want %q", n.Files[2].Name, "hidden_evil.rar")
	}
	if n.Files[2].Kind != nzb.KindRar {
		t.Errorf("file 2 Kind = %v, want KindRar", n.Files[2].Kind)
	}
}

// nzb.md "Robustness": never resolve external entities or the DTD URL. Either
// the document is rejected as invalid, or it parses without the entity's
// content ending up anywhere in the result.
func TestParse_ExternalEntity(t *testing.T) {
	n, err := parseFixtureErr(t, "external_entity.nzb")
	if err != nil {
		if !errors.Is(err, nzb.ErrInvalid) {
			t.Fatalf("err = %v, want nil or ErrInvalid", err)
		}
		return
	}
	secret, rerr := os.ReadFile("/etc/hostname")
	content := strings.TrimSpace(string(secret))
	if rerr != nil || content == "" {
		t.Skip("/etc/hostname not readable, cannot check for a leak")
	}
	for i, f := range n.Files {
		if strings.Contains(f.Name, content) || strings.Contains(f.Subject, content) {
			t.Errorf("file %d leaks /etc/hostname content %q: Name=%q Subject=%q", i, content, f.Name, f.Subject)
		}
	}
}

// nzb.go ErrInvalid: the document is not well-formed NZB XML.
func TestParse_Invalid(t *testing.T) {
	gz, err := os.ReadFile("testdata/basic.nzb.gz")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name  string
		input []byte
	}{
		{"empty input", nil},
		{"whitespace only", []byte(" \n\t ")},
		{"plain text", []byte("this is not xml at all")},
		{"binary garbage", []byte{0x00, 0x01, 0x02, 0xff, 0xfe, 0xfd}},
		{"unclosed tag", []byte(`<nzb><file subject="x"><segments>`)},
		{"mismatched tags", []byte(`<nzb><file></nzb></file>`)},
		// Not stated in nzb.md: a stream that starts with the gzip magic bytes
		// but is not valid gzip is treated as an invalid document.
		{"gzip magic then garbage", []byte("\x1f\x8b\x08\x00garbage that is not deflate")},
		{"truncated gzip", gz[:len(gz)/2]},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := nzb.Parse(bytes.NewReader(tt.input))
			if !errors.Is(err, nzb.ErrInvalid) {
				t.Fatalf("err = %v, want ErrInvalid", err)
			}
		})
	}
}

func TestParse_Malformed(t *testing.T) {
	_, err := parseFixtureErr(t, "malformed.nzb")
	if !errors.Is(err, nzb.ErrInvalid) {
		t.Fatalf("err = %v, want ErrInvalid", err)
	}
}

// A read error from the underlying reader is returned (wrapped) so callers can
// tell a broken transfer from a broken document.
func TestParse_ReaderError(t *testing.T) {
	boom := errors.New("connection reset")
	r := io.MultiReader(strings.NewReader(`<nzb><file subject="x">`), &errReader{boom})
	_, err := nzb.Parse(r)
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want it to wrap %v", err, boom)
	}
}

type errReader struct{ err error }

func (e *errReader) Read([]byte) (int, error) { return 0, e.err }

// repeatReader produces an endless stream of one byte.
type repeatReader struct{ b byte }

func (r repeatReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	// Doubling copy: much faster than a byte loop for the 50 MiB tests.
	p[0] = r.b
	for filled := 1; filled < len(p); filled *= 2 {
		copy(p[filled:], p[:filled])
	}
	return len(p), nil
}

const (
	sizedPrefix = `<?xml version="1.0" encoding="utf-8"?>` +
		`<nzb xmlns="http://www.newzbin.com/DTD/2003/nzb">` +
		`<file poster="p@example.com" date="1" subject="&quot;big.bin&quot;">` +
		`<groups><group>alt.binaries.example</group></groups>` +
		`<segments><segment bytes="1" number="1">big1@example.invalid</segment></segments>` +
		`</file><!--`
	sizedSuffix = `--></nzb>`
)

// sizedDoc returns a valid NZB document of exactly total bytes, padded with an
// XML comment generated lazily.
func sizedDoc(total int) io.Reader {
	pad := total - len(sizedPrefix) - len(sizedSuffix)
	return io.MultiReader(
		strings.NewReader(sizedPrefix),
		io.LimitReader(repeatReader{'a'}, int64(pad)),
		strings.NewReader(sizedSuffix),
	)
}

// nzb.go MaxSize: "caps the number of XML bytes Parse accepts"; ErrTooLarge
// means the document "exceeds MaxSize", so exactly MaxSize is still fine.
func TestParse_MaxSizeBoundary(t *testing.T) {
	t.Parallel()
	t.Run("exactly MaxSize is accepted", func(t *testing.T) {
		t.Parallel()
		n, err := nzb.Parse(sizedDoc(nzb.MaxSize))
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if len(n.Files) != 1 || n.Files[0].Name != "big.bin" {
			t.Errorf("Files = %+v", n.Files)
		}
	})
	t.Run("MaxSize+1 is rejected", func(t *testing.T) {
		t.Parallel()
		_, err := nzb.Parse(sizedDoc(nzb.MaxSize + 1))
		if !errors.Is(err, nzb.ErrTooLarge) {
			t.Fatalf("err = %v, want ErrTooLarge", err)
		}
	})
}

// nzb.md "Robustness": limit the size we accept. An endless stream must be cut
// off at the cap instead of being read to the end.
func TestParse_EndlessInput(t *testing.T) {
	t.Parallel()
	r := io.MultiReader(strings.NewReader(sizedPrefix), repeatReader{'a'})
	_, err := nzb.Parse(r)
	if !errors.Is(err, nzb.ErrTooLarge) {
		t.Fatalf("err = %v, want ErrTooLarge", err)
	}
}

// nzb.go MaxSize: "measured after gzip decompression so a small compressed
// file cannot expand without limit" (zip bomb).
func TestParse_GzipBomb(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	zw, err := gzip.NewWriterLevel(&buf, gzip.BestSpeed)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(zw, sizedDoc(nzb.MaxSize+1)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if buf.Len() > nzb.MaxSize/10 {
		t.Fatalf("test bomb is %d bytes compressed, expected it to be tiny", buf.Len())
	}
	_, err = nzb.Parse(&buf)
	if !errors.Is(err, nzb.ErrTooLarge) {
		t.Fatalf("err = %v, want ErrTooLarge", err)
	}
}

// Every fixture that parses must satisfy the invariants documented on File.
func TestParse_FixtureInvariants(t *testing.T) {
	fixtures := []string{
		"basic.nzb", "basic.nzb.gz", "no_namespace.nzb", "out_of_order_segments.nzb",
		"duplicate_segments.nzb", "duplicate_subjects.nzb", "zero_segments.nzb",
		"meta_variants.nzb", "whitespace_message_ids.nzb", "bad_date.nzb",
		"no_quotes_subject.nzb",
	}
	for _, fixture := range fixtures {
		t.Run(fixture, func(t *testing.T) {
			n := parseFixture(t, fixture)
			if len(n.Files) == 0 {
				t.Fatal("no files")
			}
			for i, f := range n.Files {
				if len(f.Segments) == 0 {
					t.Errorf("file %d has no segments, must have been dropped", i)
				}
				checkSafeName(t, f.Name)
				if want := nzb.NameFromSubject(f.Subject); f.Name != want {
					t.Errorf("file %d: Name %q != NameFromSubject(Subject) %q", i, f.Name, want)
				}
				if want := nzb.Classify(f.Name); f.Kind != want {
					t.Errorf("file %d: Kind %v != Classify(Name) %v", i, f.Kind, want)
				}
				prev := 0
				for _, s := range f.Segments {
					if s.Number <= prev {
						t.Errorf("file %d: segment numbers not strictly ascending: %+v", i, f.Segments)
						break
					}
					prev = s.Number
					if s.MessageID == "" || strings.ContainsAny(s.MessageID, "<> \t\r\n") {
						t.Errorf("file %d: bad MessageID %q", i, s.MessageID)
					}
				}
			}
		})
	}
}

// nzb.go File.Bytes: sum of the segment sizes.
func TestFile_Bytes(t *testing.T) {
	tests := []struct {
		name string
		file nzb.File
		want int64
	}{
		{"no segments", nzb.File{}, 0},
		{"one segment", nzb.File{Segments: []nzb.Segment{{Number: 1, Bytes: 768000}}}, 768000},
		{"several segments", nzb.File{Segments: []nzb.Segment{
			{Number: 1, Bytes: 768000}, {Number: 2, Bytes: 768000}, {Number: 5, Bytes: 512000},
		}}, 2048000},
		{"larger than int32", nzb.File{Segments: []nzb.Segment{
			{Number: 1, Bytes: 3 << 30}, {Number: 2, Bytes: 3 << 30},
		}}, 6 << 30},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.file.Bytes(); got != tt.want {
				t.Errorf("Bytes() = %d, want %d", got, tt.want)
			}
		})
	}
}

// nzb.go Title and Password: first value, or "" when absent.
func TestNZB_TitlePassword(t *testing.T) {
	tests := []struct {
		name         string
		meta         map[string][]string
		wantTitle    string
		wantPassword string
	}{
		{"nil map", nil, "", ""},
		{"empty map", map[string][]string{}, "", ""},
		{"unrelated keys", map[string][]string{"category": {"Movies"}}, "", ""},
		{"key with no values", map[string][]string{"title": {}, "password": nil}, "", ""},
		{"both", map[string][]string{"title": {"T"}, "password": {"P"}}, "T", "P"},
		{"first of several", map[string][]string{"title": {"T1", "T2"}, "password": {"P1", "P2"}}, "T1", "P1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			n := &nzb.NZB{Meta: tt.meta}
			if got := n.Title(); got != tt.wantTitle {
				t.Errorf("Title() = %q, want %q", got, tt.wantTitle)
			}
			if got := n.Password(); got != tt.wantPassword {
				t.Errorf("Password() = %q, want %q", got, tt.wantPassword)
			}
		})
	}
}
