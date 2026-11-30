package nzb_test

import (
	"bytes"
	"compress/gzip"
	"errors"
	"strings"
	"testing"

	"downstream/internal/nzb"
)

// charsetDoc builds a one-file NZB whose XML declaration names encoding. An
// empty encoding gives a declaration without an encoding attribute, and
// encoding "-" gives no declaration at all. title, subject and poster are
// written as raw bytes, so they can hold single-byte characters >= 0x80.
func charsetDoc(encoding, title, subject, poster string) []byte {
	var b bytes.Buffer
	switch encoding {
	case "-":
	case "":
		b.WriteString(`<?xml version="1.0"?>` + "\n")
	default:
		b.WriteString(`<?xml version="1.0" encoding="` + encoding + `"?>` + "\n")
	}
	b.WriteString(`<nzb xmlns="http://www.newzbin.com/DTD/2003/nzb">`)
	b.WriteString(`<head><meta type="title">` + title + `</meta></head>`)
	b.WriteString(`<file poster="` + poster + `" date="1700000000" subject="` + subject + `">`)
	b.WriteString(`<groups><group>alt.binaries.example</group></groups>`)
	b.WriteString(`<segments><segment bytes="100" number="1">cs1@news.example.invalid</segment></segments>`)
	b.WriteString(`</file></nzb>`)
	return b.Bytes()
}

// Raw single-byte input shared by the charset cases:
//   - 0xE9 'é', 0xF4 'ô' are the same in latin1 and cp1252;
//   - 0x80, 0x93, 0x94, 0x96, 0x9C differ: latin1 gives C1 controls, cp1252
//     gives '€', '“', '”', '–', 'œ'.
const (
	rawTitle   = "Caf\xe9 \x80"
	rawSubject = "Caf\xe9 \x93Q\x94 - &quot;Caf\xe9\x80\x96\x9c.mkv&quot; yEnc (1/1)"
	rawPoster  = "J\xe9r\xf4me \x80 &lt;p@example.invalid&gt;"
)

// Expected decodings of the raw strings above.
var (
	// M11 brief: iso-8859-1 (and lenient us-ascii) map each byte to the rune
	// of the same value. SanitizeFileName drops the C1 controls from Name.
	latin1Want = charsetWant{
		title:   "Café \u0080",
		subject: "Café \u0093Q\u0094 - \"Café\u0080\u0096\u009c.mkv\" yEnc (1/1)",
		poster:  "Jérôme \u0080 <p@example.invalid>",
		name:    "Café.mkv",
	}
	// M11 brief: windows-1252 maps 0x80-0x9F through the cp1252 table
	// (0x80 -> U+20AC, 0x93/0x94 -> U+201C/U+201D, 0x96 -> U+2013, 0x9C -> U+0153).
	cp1252Want = charsetWant{
		title:   "Café €",
		subject: "Café “Q” - \"Café€–œ.mkv\" yEnc (1/1)",
		poster:  "Jérôme € <p@example.invalid>",
		name:    "Café€–œ.mkv",
	}
)

type charsetWant struct {
	title, subject, poster, name string
}

// checkCharsetResult compares the decoded fields of a charsetDoc result.
func checkCharsetResult(t *testing.T, n *nzb.NZB, want charsetWant) {
	t.Helper()
	if len(n.Files) != 1 {
		t.Fatalf("got %d files, want 1", len(n.Files))
	}
	f := n.Files[0]
	if f.Subject != want.subject {
		t.Errorf("Subject = %q (%U), want %q (%U)", f.Subject, []rune(f.Subject), want.subject, []rune(want.subject))
	}
	if f.Poster != want.poster {
		t.Errorf("Poster = %q, want %q", f.Poster, want.poster)
	}
	if f.Name != want.name {
		t.Errorf("Name = %q, want %q", f.Name, want.name)
	}
	if got := n.Title(); got != want.title {
		t.Errorf("Title() = %q, want %q", got, want.title)
	}
}

// M11 brief (ROADMAP "An NZB that declares iso-8859-1, windows-1252 or
// us-ascii is rejected"): these declarations must parse, with each byte
// decoded by the declared charset. Names are case-insensitive and the listed
// aliases are accepted.
func TestParse_DeclaredCharset(t *testing.T) {
	tests := []struct {
		name     string
		encoding string
		want     charsetWant
	}{
		{"iso-8859-1", "iso-8859-1", latin1Want},
		{"ISO-8859-1 upper case", "ISO-8859-1", latin1Want},
		{"Iso-8859-1 mixed case", "Iso-8859-1", latin1Want},
		{"alias latin1", "latin1", latin1Want},
		{"alias LATIN1 upper case", "LATIN1", latin1Want},
		{"alias iso_8859-1", "iso_8859-1", latin1Want},
		{"alias iso8859-1", "iso8859-1", latin1Want},
		{"windows-1252", "windows-1252", cp1252Want},
		{"Windows-1252 mixed case", "Windows-1252", cp1252Want},
		{"alias cp1252", "cp1252", cp1252Want},
		{"alias CP1252 upper case", "CP1252", cp1252Want},
		// M11 brief: us-ascii is lenient, bytes >= 0x80 map like latin1.
		{"us-ascii with high bytes", "us-ascii", latin1Want},
		{"US-ASCII upper case", "US-ASCII", latin1Want},
		{"alias ascii", "ascii", latin1Want},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc := charsetDoc(tt.encoding, rawTitle, rawSubject, rawPoster)
			n, err := nzb.Parse(bytes.NewReader(doc))
			if err != nil {
				t.Fatalf("Parse with encoding %q: %v", tt.encoding, err)
			}
			checkCharsetResult(t, n, tt.want)
		})
	}
}

// M11 brief: plain 7-bit text decodes identically under every supported
// charset.
func TestParse_DeclaredCharset_ASCIIOnly(t *testing.T) {
	want := charsetWant{
		title:   "Plain Title",
		subject: `Release - "plain.part01.rar" yEnc (1/1)`,
		poster:  "p@example.invalid",
		name:    "plain.part01.rar",
	}
	for _, enc := range []string{"us-ascii", "iso-8859-1", "windows-1252"} {
		t.Run(enc, func(t *testing.T) {
			doc := charsetDoc(enc, "Plain Title", "Release - &quot;plain.part01.rar&quot; yEnc (1/1)", "p@example.invalid")
			n, err := nzb.Parse(bytes.NewReader(doc))
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			checkCharsetResult(t, n, want)
			if n.Files[0].Kind != nzb.KindRar {
				t.Errorf("Kind = %v, want KindRar", n.Files[0].Kind)
			}
		})
	}
}

// cp1252High is the cp1252 mapping of bytes 0x80-0x9F (Unicode mapping file
// CP1252.TXT). The five bytes the table leaves undefined (0x81, 0x8D, 0x8F,
// 0x90, 0x9D) map to the code point of the same value (M11 brief).
var cp1252High = [32]rune{
	0x20AC, 0x0081, 0x201A, 0x0192, 0x201E, 0x2026, 0x2020, 0x2021, // 0x80-0x87
	0x02C6, 0x2030, 0x0160, 0x2039, 0x0152, 0x008D, 0x017D, 0x008F, // 0x88-0x8F
	0x0090, 0x2018, 0x2019, 0x201C, 0x201D, 0x2022, 0x2013, 0x2014, // 0x90-0x97
	0x02DC, 0x2122, 0x0161, 0x203A, 0x0153, 0x009D, 0x017E, 0x0178, // 0x98-0x9F
}

// M11 brief: every byte 0x80-0xFF in the subject attribute decodes to the
// documented rune. latin1 and us-ascii: same value; windows-1252: the cp1252
// table for 0x80-0x9F, same value for 0xA0-0xFF.
func TestParse_DeclaredCharset_AllHighBytes(t *testing.T) {
	var raw []byte
	for b := 0x80; b <= 0xFF; b++ {
		raw = append(raw, byte(b))
	}
	sameValue := func(b byte) rune { return rune(b) }
	cp1252 := func(b byte) rune {
		if b < 0xA0 {
			return cp1252High[b-0x80]
		}
		return rune(b)
	}
	tests := []struct {
		encoding string
		decode   func(byte) rune
	}{
		{"iso-8859-1", sameValue},
		{"us-ascii", sameValue},
		{"windows-1252", cp1252},
	}
	for _, tt := range tests {
		t.Run(tt.encoding, func(t *testing.T) {
			var want []rune
			for _, b := range raw {
				want = append(want, tt.decode(b))
			}
			doc := charsetDoc(tt.encoding, "t", "&quot;x.bin&quot; "+string(raw), "p@example.invalid")
			n, err := nzb.Parse(bytes.NewReader(doc))
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if len(n.Files) != 1 {
				t.Fatalf("got %d files, want 1", len(n.Files))
			}
			got := []rune(strings.TrimPrefix(n.Files[0].Subject, `"x.bin" `))
			if len(got) != len(want) {
				t.Fatalf("decoded %d runes, want %d: %U", len(got), len(want), got)
			}
			for i := range want {
				if got[i] != want[i] {
					t.Errorf("byte 0x%02X decoded as %U, want %U", raw[i], got[i], want[i])
				}
			}
		})
	}
}

// M11 brief: the five bytes cp1252 leaves undefined map to the code point of
// the same value. They are C1 controls, so SanitizeFileName drops them from
// Name while Subject keeps them.
func TestParse_Windows1252UndefinedBytes(t *testing.T) {
	doc := charsetDoc("windows-1252", "t", "&quot;a\x81\x8d\x8f\x90\x9db.nfo&quot; \x81\x8d\x8f\x90\x9d", "p@example.invalid")
	n, err := nzb.Parse(bytes.NewReader(doc))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(n.Files) != 1 {
		t.Fatalf("got %d files, want 1", len(n.Files))
	}
	f := n.Files[0]
	wantSubject := "\"a\u0081\u008d\u008f\u0090\u009db.nfo\" \u0081\u008d\u008f\u0090\u009d"
	if f.Subject != wantSubject {
		t.Errorf("Subject = %U, want %U", []rune(f.Subject), []rune(wantSubject))
	}
	if f.Name != "ab.nfo" {
		t.Errorf("Name = %q, want %q", f.Name, "ab.nfo")
	}
	checkSafeName(t, f.Name)
}

// M11 brief: UTF-8 keeps working, with or without a declaration, and with
// any case of the encoding name.
func TestParse_UTF8Charset(t *testing.T) {
	utf8Want := charsetWant{
		title:   "Café €",
		subject: "Café “Q” - \"Café€–œ.mkv\" yEnc (1/1)",
		poster:  "Jérôme € <p@example.invalid>",
		name:    "Café€–œ.mkv",
	}
	tests := []struct {
		name     string
		encoding string
	}{
		{"utf-8 declared", "utf-8"},
		{"UTF-8 declared upper case", "UTF-8"},
		{"declaration without encoding", ""},
		{"no declaration", "-"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc := charsetDoc(tt.encoding, "Café €",
				"Café “Q” - &quot;Café€–œ.mkv&quot; yEnc (1/1)",
				"Jérôme € &lt;p@example.invalid&gt;")
			n, err := nzb.Parse(bytes.NewReader(doc))
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			checkCharsetResult(t, n, utf8Want)
		})
	}
}

// M11 brief: a charset other than UTF-8, iso-8859-1, windows-1252, us-ascii
// and their aliases still fails. The error matches ErrInvalid and names the
// charset.
func TestParse_UnknownCharset(t *testing.T) {
	tests := []struct {
		name     string
		encoding string
	}{
		{"shift_jis", "shift_jis"},
		{"koi8-r", "koi8-r"},
		{"windows-1251", "windows-1251"},
		// Neighbours of supported names must not match by prefix.
		{"iso-8859-2", "iso-8859-2"},
		{"iso-8859-15", "iso-8859-15"},
		{"made up", "x-no-such-charset"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc := charsetDoc(tt.encoding, "t", "&quot;a.bin&quot; yEnc (1/1)", "p@example.invalid")
			n, err := nzb.Parse(bytes.NewReader(doc))
			if err == nil {
				t.Fatalf("Parse with encoding %q succeeded (%d files), want an error", tt.encoding, len(n.Files))
			}
			if !errors.Is(err, nzb.ErrInvalid) {
				t.Errorf("err = %v, want ErrInvalid", err)
			}
			if !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(tt.encoding)) {
				t.Errorf("err = %q, want it to name the charset %q", err, tt.encoding)
			}
		})
	}
}

// nzb.md "Real-world quirks": NZBs may be gzip-compressed. A compressed
// latin1 or cp1252 document decodes the same as the plain one.
func TestParse_DeclaredCharset_Gzip(t *testing.T) {
	tests := []struct {
		encoding string
		want     charsetWant
	}{
		{"iso-8859-1", latin1Want},
		{"windows-1252", cp1252Want},
	}
	for _, tt := range tests {
		t.Run(tt.encoding, func(t *testing.T) {
			var buf bytes.Buffer
			zw := gzip.NewWriter(&buf)
			if _, err := zw.Write(charsetDoc(tt.encoding, rawTitle, rawSubject, rawPoster)); err != nil {
				t.Fatalf("gzip write: %v", err)
			}
			if err := zw.Close(); err != nil {
				t.Fatalf("gzip close: %v", err)
			}
			n, err := nzb.Parse(&buf)
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			checkCharsetResult(t, n, tt.want)
		})
	}
}
