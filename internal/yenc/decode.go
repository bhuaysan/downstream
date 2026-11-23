package yenc

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"math"
	"math/bits"
)

var (
	// ErrNoHeader means the body contains no =ybegin line.
	ErrNoHeader = errors.New("yenc: no =ybegin line")
	// ErrInvalidHeader means a keyword line is malformed or inconsistent:
	// missing or non-numeric values, begin < 1, end < begin, end > size,
	// or a negative size.
	ErrInvalidHeader = errors.New("yenc: invalid header")
	// ErrShortBuffer means dst is too small for the decoded part.
	ErrShortBuffer = errors.New("yenc: destination buffer too small")

	// The following errors mean the part is damaged. Decode still returns
	// the decoded bytes in Part.Data and the caller should write them:
	// par2 can often repair a slightly damaged block more cheaply than a
	// refetch (yenc.md "Validation").

	// ErrTruncated means the =yend line is missing.
	ErrTruncated = errors.New("yenc: missing =yend")
	// ErrSizeMismatch means the decoded length differs from =yend size, or
	// from end - begin + 1 for multi-part posts, or from =ybegin size for
	// single-part posts.
	ErrSizeMismatch = errors.New("yenc: decoded size does not match header")
	// ErrCRCMismatch means the CRC32 of the decoded bytes differs from
	// pcrc32 (multi-part) or crc32 (single-part).
	ErrCRCMismatch = errors.New("yenc: crc32 mismatch")
)

// Part is one decoded yEnc part: header and trailer values plus the data.
type Part struct {
	// Name is the raw name= value. It runs to the end of the =ybegin line
	// and may contain spaces and '='. It is not sanitized.
	Name string
	// FileSize is the size of the whole decoded file (=ybegin size).
	FileSize int64
	// Number is the part number (=ybegin part), 1 for single-part posts.
	Number int
	// Total is =ybegin total, or 0 when missing.
	Total int
	// Begin is the 0-based offset of this part in the file (=ypart
	// begin - 1). It is 0 for single-part posts.
	Begin int64
	// End is the exclusive end offset (=ypart end). For single-part posts
	// it is FileSize.
	End int64
	// Size is the decoded size of this part from =yend size.
	Size int64
	// PartCRC is pcrc32, or crc32 for single-part posts. Valid only if
	// HasPartCRC is set.
	PartCRC    uint32
	HasPartCRC bool
	// FileCRC is the whole-file crc32 from =yend in a multi-part post.
	// Valid only if HasFileCRC is set.
	FileCRC    uint32
	HasFileCRC bool
	// CRC is the CRC32 (IEEE) of Data, always computed.
	CRC uint32
	// Data is the decoded bytes, a prefix of the dst passed to Decode.
	Data []byte
}

// Decode decodes one article body into dst. src must already be
// dot-unstuffed (the nntp package does this). Unknown =y keyword lines are
// ignored.
//
// On ErrTruncated, ErrSizeMismatch and ErrCRCMismatch the returned Part is
// fully populated, including Data. On other errors it is the zero Part.
//
// '=' at the end of a line escapes the first byte of the next line, in CRLF
// and in LF-only articles. An escape is accepted on any byte.
func Decode(dst, src []byte) (Part, error) {
	var p Part
	pos, line, next := findBegin(src)
	if line == nil {
		return Part{}, ErrNoHeader
	}
	// A CRLF article is recognised by its =ybegin line.
	crlf := next-pos-len(line) == 2
	if err := parseBegin(&p, line[len("=ybegin "):]); err != nil {
		return Part{}, err
	}
	hasPart := p.Number != 0
	if !hasPart {
		p.Number = 1
	}

	multi := false
	if l, n := splitLine(src, next); hasPrefix(l, "=ypart") {
		if err := parsePart(&p, l[len("=ypart"):]); err != nil {
			return Part{}, err
		}
		multi, next = true, n
	} else if hasPart {
		return Part{}, invalid("part key without =ypart line")
	}
	if !multi {
		p.End = p.FileSize
	}

	w, trailer, err := decodeBody(dst, src, next, crlf)
	if err != nil {
		return Part{}, err
	}
	p.Data = dst[:w:w]
	p.CRC = crc32.ChecksumIEEE(p.Data)
	if trailer < 0 {
		return p, ErrTruncated
	}
	l, _ := splitLine(src, trailer)
	if err := parseEnd(&p, l[len("=yend"):], multi); err != nil {
		return Part{}, err
	}
	if int64(w) != p.Size || (multi && int64(w) != p.End-p.Begin) {
		return p, ErrSizeMismatch
	}
	if p.HasPartCRC && p.PartCRC != p.CRC {
		return p, ErrCRCMismatch
	}
	return p, nil
}

func invalid(msg string) error { return fmt.Errorf("%w: %s", ErrInvalidHeader, msg) }

// findBegin returns the first =ybegin line, its offset and the offset of the
// line after it. line is nil if there is none.
func findBegin(src []byte) (pos int, line []byte, next int) {
	for pos < len(src) {
		l, n := splitLine(src, pos)
		if len(l) > len("=ybegin") && hasPrefix(l, "=ybegin") {
			return pos, l, n
		}
		pos = n
	}
	return 0, nil, 0
}

// splitLine returns the line starting at pos without its line break (LF or
// CRLF) and the offset of the next line.
func splitLine(src []byte, pos int) (line []byte, next int) {
	if pos >= len(src) {
		return nil, len(src)
	}
	rest := src[pos:]
	i := bytes.IndexByte(rest, '\n')
	if i < 0 {
		return rest, len(src)
	}
	next = pos + i + 1
	if i > 0 && rest[i-1] == '\r' {
		i--
	}
	return rest[:i], next
}

// hasPrefix reports whether line is the keyword kw alone or followed by a
// space.
func hasPrefix(line []byte, kw string) bool {
	return len(line) >= len(kw) && string(line[:len(kw)]) == kw &&
		(len(line) == len(kw) || line[len(kw)] == ' ')
}

// nextToken returns the bounds of the next space-separated token of s at or
// after pos. start == end means there is none.
func nextToken(s []byte, pos int) (start, end int) {
	for pos < len(s) && s[pos] == ' ' {
		pos++
	}
	start = pos
	for pos < len(s) && s[pos] != ' ' {
		pos++
	}
	return start, pos
}

// parseUint parses a non-negative decimal number without allocating.
func parseUint(b []byte) (int64, bool) {
	if len(b) == 0 {
		return 0, false
	}
	var v int64
	for _, c := range b {
		if c < '0' || c > '9' || v > (math.MaxInt64-int64(c-'0'))/10 {
			return 0, false
		}
		v = v*10 + int64(c-'0')
	}
	return v, true
}

// parseHex32 parses 1 to 8 hex digits in either case (yenc.md "=yend").
func parseHex32(b []byte) (uint32, bool) {
	if len(b) == 0 || len(b) > 8 {
		return 0, false
	}
	var v uint32
	for _, c := range b {
		switch {
		case c >= '0' && c <= '9':
			c -= '0'
		case c >= 'a' && c <= 'f':
			c = c - 'a' + 10
		case c >= 'A' && c <= 'F':
			c = c - 'A' + 10
		default:
			return 0, false
		}
		v = v<<4 | uint32(c)
	}
	return v, true
}

// splitKV splits a "key=value" token.
func splitKV(tok []byte) (key, val []byte, hasEq bool) {
	i := bytes.IndexByte(tok, '=')
	if i < 0 {
		return tok, nil, false
	}
	return tok[:i], tok[i+1:], true
}

// parseBegin parses the keys of =ybegin. p.Number is left 0 when the part
// key is missing. name runs to the end of the line (yenc.md "=ybegin").
func parseBegin(p *Part, s []byte) error {
	haveSize := false
	for pos := 0; ; {
		start, end := nextToken(s, pos)
		if start == end {
			break
		}
		key, val, hasEq := splitKV(s[start:end])
		pos = end
		if !hasEq {
			continue
		}
		switch string(key) {
		case "name":
			p.Name = string(s[start+len("name="):])
			pos = len(s)
		case "size":
			v, ok := parseUint(val)
			if !ok {
				return invalid("bad size in =ybegin")
			}
			p.FileSize, haveSize = v, true
		case "part":
			v, ok := parseUint(val)
			if !ok || v == 0 || v > math.MaxInt32 {
				return invalid("bad part in =ybegin")
			}
			p.Number = int(v)
		case "total":
			v, ok := parseUint(val)
			if !ok || v > math.MaxInt32 {
				return invalid("bad total in =ybegin")
			}
			p.Total = int(v)
		}
	}
	if !haveSize {
		return invalid("missing size in =ybegin")
	}
	return nil
}

// parsePart parses =ypart. begin and end are 1-based and inclusive
// (yenc.md "=ypart").
func parsePart(p *Part, s []byte) error {
	var begin, end int64
	var haveBegin, haveEnd bool
	for pos := 0; ; {
		start, e := nextToken(s, pos)
		if start == e {
			break
		}
		key, val, hasEq := splitKV(s[start:e])
		pos = e
		if !hasEq {
			continue
		}
		switch string(key) {
		case "begin":
			v, ok := parseUint(val)
			if !ok {
				return invalid("bad begin in =ypart")
			}
			begin, haveBegin = v, true
		case "end":
			v, ok := parseUint(val)
			if !ok {
				return invalid("bad end in =ypart")
			}
			end, haveEnd = v, true
		}
	}
	if !haveBegin || !haveEnd || begin < 1 || end < begin || end > p.FileSize {
		return invalid("bad range in =ypart")
	}
	p.Begin, p.End = begin-1, end
	return nil
}

// parseEnd parses =yend. For single-part posts crc32 is the part CRC; for
// multi-part posts pcrc32 is, and crc32 is the whole-file CRC.
func parseEnd(p *Part, s []byte, multi bool) error {
	haveSize := false
	for pos := 0; ; {
		start, e := nextToken(s, pos)
		if start == e {
			break
		}
		key, val, hasEq := splitKV(s[start:e])
		pos = e
		if !hasEq {
			continue
		}
		switch string(key) {
		case "size":
			v, ok := parseUint(val)
			if !ok {
				return invalid("bad size in =yend")
			}
			p.Size, haveSize = v, true
		case "pcrc32":
			v, ok := parseHex32(val)
			if !ok {
				return invalid("bad pcrc32 in =yend")
			}
			p.PartCRC, p.HasPartCRC = v, true
		case "crc32":
			v, ok := parseHex32(val)
			if !ok {
				return invalid("bad crc32 in =yend")
			}
			if multi {
				p.FileCRC, p.HasFileCRC = v, true
			} else if !p.HasPartCRC {
				p.PartCRC, p.HasPartCRC = v, true
			}
		}
	}
	if !haveSize {
		return invalid("missing size in =yend")
	}
	return nil
}

// decodeBody decodes the data lines starting at pos until the =yend line.
// It returns the number of decoded bytes and the offset of the =yend line,
// or -1 if there is none.
//
// An '=' at the end of a line escapes the first byte of the next line
// (yenc.md "Decoding rule"). In a CRLF article a bare LF directly after '='
// is the escaped byte itself, not a line break.
func decodeBody(dst, src []byte, pos int, crlf bool) (w, trailer int, err error) {
	pending := false
	// midLine is set when the physical line continues a logical line after
	// an escaped LF, so it cannot be a keyword line.
	midLine := false
	for pos < len(src) {
		line := src[pos:]
		next := len(src)
		hasCR, hasLF := false, false
		if i := bytes.IndexByte(line, '\n'); i >= 0 {
			next = pos + i + 1
			line = line[:i]
			hasLF = true
			if i > 0 && line[i-1] == '\r' {
				line = line[:i-1]
				hasCR = true
			}
		}

		if !pending && !midLine && len(line) >= 2 && line[0] == '=' && line[1] == 'y' {
			if hasPrefix(line, "=yend") {
				return w, pos, nil
			}
			pos = next
			continue
		}
		midLine = false

		if pending && len(line) > 0 {
			if w >= len(dst) {
				return 0, 0, ErrShortBuffer
			}
			dst[w] = line[0] - 106
			w++
			line = line[1:]
		}
		var ok bool
		w, pending, ok = decodeLine(dst, w, line)
		if !ok {
			return 0, 0, ErrShortBuffer
		}
		if pending && hasLF && !hasCR && crlf {
			// "=\n" in a CRLF article: the LF is the escaped byte.
			if w >= len(dst) {
				return 0, 0, ErrShortBuffer
			}
			dst[w] = 0xA0 // ('\n' - 64 - 42) mod 256
			w++
			pending = false
			midLine = true
		}
		pos = next
	}
	return w, -1, nil
}

const (
	lo8   = 0x0101010101010101
	hi8   = 0x8080808080808080
	eqs8  = 0x3d3d3d3d3d3d3d3d // '=' in every byte
	crs8  = 0x0d0d0d0d0d0d0d0d // CR in every byte
	off8  = 0x2a2a2a2a2a2a2a2a // 42 in every byte
	noff8 = 0xd5d5d5d5d5d5d5d5 // ^off8
)

// decodeLine decodes one line (without line break) into dst at w. Stray CRs
// are ignored. pending reports a trailing '=' whose escaped byte is on the
// next line; ok is false if dst is full.
//
// Words of 8 plain bytes are decoded at once (SWAR): a zero-byte test finds
// '=' and CR, and a per-byte subtraction without borrows removes the 42
// offset. Escapes and the line tail go through the byte loop.
func decodeLine(dst []byte, w int, line []byte) (nw int, pending, ok bool) {
	i := 0
	for i < len(line) {
		for i+8 <= len(line) && w+8 <= len(dst) {
			x := binary.LittleEndian.Uint64(line[i:])
			a, b := x^eqs8, x^crs8
			special := ((a-lo8)&^a | (b-lo8)&^b) & hi8
			binary.LittleEndian.PutUint64(dst[w:], ((x|hi8)-off8)^((x^noff8)&hi8))
			if special != 0 {
				// The lowest flag is exact (false positives lie above
				// a real hit). Keep the plain bytes before it; the
				// scratch bytes after them are overwritten later.
				k := bits.TrailingZeros64(special) >> 3
				i += k
				w += k
				break
			}
			i += 8
			w += 8
		}
		if i >= len(line) {
			break
		}
		switch c := line[i]; c {
		case '=':
			if i+1 == len(line) {
				return w, true, true
			}
			if w >= len(dst) {
				return w, false, false
			}
			dst[w] = line[i+1] - 106 // - 64 - 42
			w++
			i += 2
		case '\r':
			i++
		default:
			if w >= len(dst) {
				return w, false, false
			}
			dst[w] = c - 42
			w++
			i++
		}
	}
	return w, false, true
}
