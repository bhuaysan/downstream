package yenc_test

import (
	"bytes"
	"fmt"
	"testing"

	"downstream/internal/yenc"
)

// TestDecodeSinglePartSize covers the single-part size check: without a
// =ypart line the decoded length must equal both =yend size and the
// =ybegin size (the size of the whole file).
func TestDecodeSinglePartSize(t *testing.T) {
	data := randBytes(71, 500)
	c := crc(data)
	yend := fmt.Sprintf("=yend size=500 crc32=%08X", c)

	checkFileSize := func(wantFileSize int64) func(*testing.T, yenc.Part) {
		return func(t *testing.T, p yenc.Part) {
			t.Helper()
			wantData(data)(t, p)
			if p.FileSize != wantFileSize {
				t.Errorf("FileSize = %d, want %d", p.FileSize, wantFileSize)
			}
			if p.Size != 500 {
				t.Errorf("Size = %d, want 500", p.Size)
			}
			if !p.HasPartCRC || p.PartCRC != c {
				t.Errorf("PartCRC = %08x (has=%v), want %08x", p.PartCRC, p.HasPartCRC, c)
			}
		}
	}

	runHdrCases(t, []hdrCase{
		// Control: =ybegin size, =yend size and the data length all agree.
		{name: "control: begin size, yend size and data agree", src: article("\r\n",
			[]string{"=ybegin line=128 size=500 name=a.bin"}, data, []string{yend}), check: checkFileSize(500)},
		// yenc.md "Validation": decoded length equals =yend size. For a
		// single-part post the file is the part, so a =ybegin size that
		// disagrees is damage too, even when =yend size and the CRC match.
		// The decoded bytes are still returned (yenc.md "Validation").
		{name: "single: begin size larger than yend size and data", src: article("\r\n",
			[]string{"=ybegin line=128 size=1000 name=a.bin"}, data, []string{yend}),
			wantErr: yenc.ErrSizeMismatch, check: checkFileSize(1000)},
		{name: "single: begin size smaller than yend size and data", src: article("\r\n",
			[]string{"=ybegin line=128 size=499 name=a.bin"}, data, []string{yend}),
			wantErr: yenc.ErrSizeMismatch, check: checkFileSize(499)},
		{name: "single: begin size larger, LF-only article", src: article("\n",
			[]string{"=ybegin line=128 size=1000 name=a.bin"}, data, []string{yend}),
			wantErr: yenc.ErrSizeMismatch, check: checkFileSize(1000)},
	})
}

// encodeFlat encodes data with the critical-character escapes only and no
// line breaks.
func encodeFlat(data []byte) []byte { return refEncode(data, 1<<30, "") }

// chunk splits enc into lines of n bytes. A cut may fall right after an '=',
// which makes that '=' the last byte of its line.
func chunk(enc []byte, n int) [][]byte {
	var lines [][]byte
	for len(enc) > 0 {
		k := min(n, len(enc))
		lines = append(lines, enc[:k])
		enc = enc[k:]
	}
	return lines
}

// endsWithEquals counts the lines that end in '=' (an escape continued on the
// next line).
func endsWithEquals(lines [][]byte) int {
	n := 0
	for _, l := range lines {
		if bytes.HasSuffix(l, []byte("=")) {
			n++
		}
	}
	return n
}

// join writes head lines with headEOL, data lines with eol(i, line) and tail
// lines with tailEOL.
func join(head []string, headEOL string, lines [][]byte, eol func(i int, line []byte) string, tail []string, tailEOL string) []byte {
	var b bytes.Buffer
	for _, h := range head {
		b.WriteString(h)
		b.WriteString(headEOL)
	}
	for i, l := range lines {
		b.Write(l)
		b.WriteString(eol(i, l))
	}
	for _, l := range tail {
		b.WriteString(l)
		b.WriteString(tailEOL)
	}
	return b.Bytes()
}

func constEOL(s string) func(int, []byte) string { return func(int, []byte) string { return s } }

// escapeEOL ends lines that end in '=' with escEOL and all others with eol.
func escapeEOL(eol, escEOL string) func(int, []byte) string {
	return func(_ int, l []byte) string {
		if bytes.HasSuffix(l, []byte("=")) {
			return escEOL
		}
		return eol
	}
}

// alternateEOL ends even lines with first and odd lines with second.
func alternateEOL(first, second string) func(int, []byte) string {
	return func(i int, _ []byte) string {
		if i%2 == 0 {
			return first
		}
		return second
	}
}

// TestDecodeLineBreakIndependentEscapes checks that CR and LF are always line
// breaks and never data, and that '=' at the end of a line escapes the first
// byte of the next line whatever line ending the article uses (yenc.md
// "Decoding rule": "Ignore CR and LF; they are line breaks, not data" and
// "An = at the very end of a line escapes the first byte of the next line").
//
// The expected bytes are the original data. The encoded articles are written
// from that data, not from any decoder.
func TestDecodeLineBreakIndependentEscapes(t *testing.T) {
	// 214, 224, 227 and 19 encode to NUL, LF, CR and '=', so the flat
	// encoding is "=@=J=M=}" repeated: every even offset is an '='. Cutting
	// it into lines of 7 bytes ends every second line in '=' and puts the
	// escaped byte at the start of the next line.
	dense := bytes.Repeat([]byte{214, 224, 227, 19}, 50)
	denseLines := chunk(encodeFlat(dense), 7)
	if endsWithEquals(denseLines) < 10 {
		t.Fatalf("test setup: only %d lines end in '='", endsWithEquals(denseLines))
	}

	// The 12 payload bytes of the existing escape tests with byte 5 split
	// across a line break: "Hello" + "=" | escaped(',') + " yEnc!".
	payload := []byte("Hello, yEnc!")
	var first, second bytes.Buffer
	for _, c := range payload[:5] {
		first.WriteByte(c + 42)
	}
	first.WriteByte('=')
	second.WriteByte(payload[5] + 42 + 64)
	for _, c := range payload[6:] {
		second.WriteByte(c + 42)
	}
	helloLines := [][]byte{first.Bytes(), second.Bytes()}

	denseHead := []string{fmt.Sprintf("=ybegin line=7 size=%d name=dense.bin", len(dense))}
	denseTail := []string{fmt.Sprintf("=yend size=%d crc32=%08X", len(dense), crc(dense))}
	helloHead := []string{"=ybegin line=128 size=12 name=a.bin"}
	helloTail := []string{fmt.Sprintf("=yend size=12 crc32=%08X", crc(payload))}

	// Every line that ends in '=' gets escEOL, every other line eol.
	dn := func(headEOL, eol, escEOL, tailEOL string) []byte {
		return join(denseHead, headEOL, denseLines, escapeEOL(eol, escEOL), denseTail, tailEOL)
	}
	hl := func(headEOL, escEOL, tailEOL string) []byte {
		return join(helloHead, headEOL, helloLines, escapeEOL("\r\n", escEOL), helloTail, tailEOL)
	}

	runHdrCases(t, []hdrCase{
		// Controls: consistent line endings.
		{name: "control: CRLF article, = CRLF", src: dn("\r\n", "\r\n", "\r\n", "\r\n"), check: wantData(dense)},
		{name: "control: LF article, = LF", src: dn("\n", "\n", "\n", "\n"), check: wantData(dense)},

		// The escape is continued after a bare LF although =ybegin ended in
		// CRLF. The LF is a line break, not the escaped byte.
		{name: "CRLF article: = then bare LF escapes next line's first byte", src: hl("\r\n", "\n", "\r\n"), check: wantData(payload)},
		{name: "CRLF article: = then bare LF, LF-only =yend", src: hl("\r\n", "\n", "\n"), check: wantData(payload)},
		{name: "CRLF article: many = then bare LF", src: dn("\r\n", "\r\n", "\n", "\r\n"), check: wantData(dense)},
		{name: "CRLF article: many = then bare LF, other lines LF too", src: dn("\r\n", "\n", "\n", "\r\n"), check: wantData(dense)},

		// The opposite mix: LF article, "=" then CRLF.
		{name: "LF article: = then CRLF escapes next line's first byte", src: hl("\n", "\r\n", "\n"), check: wantData(payload)},
		{name: "LF article: many = then CRLF, other lines LF", src: dn("\n", "\n", "\r\n", "\n"), check: wantData(dense)},
		{name: "LF article: many = then CRLF, other lines CRLF", src: dn("\n", "\r\n", "\r\n", "\n"), check: wantData(dense)},

		// Alternating endings on every line, including the escape lines.
		{name: "alternating LF and CRLF, many =", src: join(denseHead, "\r\n", denseLines, alternateEOL("\n", "\r\n"), denseTail, "\n"), check: wantData(dense)},
		{name: "alternating CRLF and LF, many =", src: join(denseHead, "\r\n", denseLines, alternateEOL("\r\n", "\n"), denseTail, "\r\n"), check: wantData(dense)},
	})
}

// TestDecodeMixedLineEndings checks articles whose lines do not all end the
// same way. Whatever the endings, the data decodes to the right bytes, the
// length matches, and the =yend line is recognised (yenc.md "Decoding rule":
// CR and LF are line breaks; lines that start with =y are keyword lines).
func TestDecodeMixedLineEndings(t *testing.T) {
	data := randBytes(81, 900) // about 8 data lines at 128 columns
	hdr := []string{fmt.Sprintf("=ybegin line=%d size=%d name=mix.bin", lineLen, len(data))}
	yend := []string{fmt.Sprintf("=yend size=%d crc32=%08X", len(data), crc(data))}
	multiHdr := []string{
		fmt.Sprintf("=ybegin part=2 total=3 line=%d size=%d name=mix.bin", lineLen, 3*len(data)),
		fmt.Sprintf("=ypart begin=%d end=%d", len(data)+1, 2*len(data)),
	}
	multiYend := []string{fmt.Sprintf("=yend size=%d part=2 pcrc32=%08X", len(data), crc(data))}

	// Lines of the encoded body without line breaks. refEncode never splits
	// an escape pair, so no line ends in '='.
	lines := bytes.Split(bytes.TrimSuffix(refEncode(data, lineLen, "\n"), []byte("\n")), []byte("\n"))
	if len(lines) < 6 {
		t.Fatalf("test setup: only %d data lines", len(lines))
	}
	if endsWithEquals(lines) != 0 {
		t.Fatal("test setup: a line ends in '='")
	}
	last := len(lines) - 1
	lastOnly := func(lastEOL, otherEOL string) func(int, []byte) string {
		return func(i int, _ []byte) string {
			if i == last {
				return lastEOL
			}
			return otherEOL
		}
	}

	check := func(t *testing.T, p yenc.Part) {
		t.Helper()
		wantData(data)(t, p)
		if p.Size != int64(len(data)) {
			t.Errorf("Size = %d, want %d (=yend line swallowed or skipped?)", p.Size, len(data))
		}
		if !p.HasPartCRC {
			t.Error("HasPartCRC = false, want true (=yend not parsed)")
		}
	}
	noFinalNewline := func(b []byte) []byte { return bytes.TrimRight(b, "\r\n") }

	runHdrCases(t, []hdrCase{
		{name: "=ybegin CRLF, data lines LF, =yend CRLF", src: join(hdr, "\r\n", lines, constEOL("\n"), yend, "\r\n"), check: check},
		{name: "=ybegin CRLF, data lines LF, =yend LF", src: join(hdr, "\r\n", lines, constEOL("\n"), yend, "\n"), check: check},
		{name: "=ybegin CRLF, data lines LF, no newline after =yend", src: noFinalNewline(join(hdr, "\r\n", lines, constEOL("\n"), yend, "\n")), check: check},
		{name: "=ybegin LF, data lines CRLF, =yend CRLF", src: join(hdr, "\n", lines, constEOL("\r\n"), yend, "\r\n"), check: check},
		{name: "=ybegin LF, data lines CRLF, =yend LF", src: join(hdr, "\n", lines, constEOL("\r\n"), yend, "\n"), check: check},
		{name: "=ybegin LF, data lines CRLF, no newline after =yend", src: noFinalNewline(join(hdr, "\n", lines, constEOL("\r\n"), yend, "\r\n")), check: check},
		{name: "=ybegin CRLF, data lines alternate LF CRLF", src: join(hdr, "\r\n", lines, alternateEOL("\n", "\r\n"), yend, "\r\n"), check: check},
		{name: "=ybegin LF, data lines alternate CRLF LF", src: join(hdr, "\n", lines, alternateEOL("\r\n", "\n"), yend, "\n"), check: check},
		{name: "last data line LF, others CRLF, =yend CRLF", src: join(hdr, "\r\n", lines, lastOnly("\n", "\r\n"), yend, "\r\n"), check: check},
		{name: "last data line CRLF, others LF, =yend LF", src: join(hdr, "\n", lines, lastOnly("\r\n", "\n"), yend, "\n"), check: check},
		{name: "multi-part: =ybegin CRLF, =ypart LF, data LF, =yend CRLF", src: func() []byte {
			var b bytes.Buffer
			b.WriteString(multiHdr[0] + "\r\n")
			b.WriteString(multiHdr[1] + "\n")
			b.Write(join(nil, "", lines, constEOL("\n"), multiYend, "\r\n"))
			return b.Bytes()
		}(), check: func(t *testing.T, p yenc.Part) {
			t.Helper()
			check(t, p)
			if p.Number != 2 || p.Begin != int64(len(data)) || p.End != int64(2*len(data)) {
				t.Errorf("Number/Begin/End = %d/%d/%d, want 2/%d/%d", p.Number, p.Begin, p.End, len(data), 2*len(data))
			}
		}},
	})
}
