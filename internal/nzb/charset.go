package nzb

import (
	"bufio"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

// cp1252High maps bytes 0x80-0x9F of windows-1252 to Unicode (CP1252.TXT).
// The five bytes the table leaves undefined (0x81, 0x8D, 0x8F, 0x90, 0x9D)
// map to the code point of the same value.
var cp1252High = [32]rune{
	0x20AC, 0x0081, 0x201A, 0x0192, 0x201E, 0x2026, 0x2020, 0x2021, // 0x80-0x87
	0x02C6, 0x2030, 0x0160, 0x2039, 0x0152, 0x008D, 0x017D, 0x008F, // 0x88-0x8F
	0x0090, 0x2018, 0x2019, 0x201C, 0x201D, 0x2022, 0x2013, 0x2014, // 0x90-0x97
	0x02DC, 0x2122, 0x0161, 0x203A, 0x0153, 0x009D, 0x017E, 0x0178, // 0x98-0x9F
}

// charsetReader is the xml.Decoder CharsetReader. encoding/xml handles UTF-8
// itself and calls this for any other declared encoding. us-ascii is lenient:
// bytes >= 0x80 decode like iso-8859-1.
func charsetReader(charset string, input io.Reader) (io.Reader, error) {
	switch strings.ToLower(strings.TrimSpace(charset)) {
	case "us-ascii", "ascii", "iso-8859-1", "latin1", "iso_8859-1", "iso8859-1":
		return &singleByteReader{r: bufio.NewReader(input)}, nil
	case "windows-1252", "cp1252":
		return &singleByteReader{r: bufio.NewReader(input), high: &cp1252High}, nil
	}
	return nil, fmt.Errorf("unsupported charset %q", charset)
}

// singleByteReader transcodes a single-byte charset to UTF-8 while streaming.
// Bytes 0x80-0x9F go through high when it is set; every other byte maps to
// the rune of the same value.
type singleByteReader struct {
	r    *bufio.Reader
	high *[32]rune
	err  error
	// pending holds the UTF-8 bytes of a rune that did not fit into the
	// caller's buffer; pending[pi:pn] is still to be returned.
	pending [utf8.UTFMax]byte
	pi, pn  int
}

func (s *singleByteReader) Read(p []byte) (int, error) {
	n := 0
	for n < len(p) {
		if s.pi < s.pn {
			c := copy(p[n:], s.pending[s.pi:s.pn])
			s.pi += c
			n += c
			continue
		}
		if s.err != nil || (n > 0 && s.r.Buffered() == 0) {
			break
		}
		b, err := s.r.ReadByte()
		if err != nil {
			s.err = err
			break
		}
		r := rune(b)
		if s.high != nil && b >= 0x80 && b < 0xA0 {
			r = s.high[b-0x80]
		}
		if b < utf8.RuneSelf {
			p[n] = b
			n++
			continue
		}
		s.pn = utf8.EncodeRune(s.pending[:], r)
		s.pi = 0
	}
	if n > 0 {
		return n, nil
	}
	return 0, s.err //nolint:wrapcheck // pass-through reader
}
