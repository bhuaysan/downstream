package yenc

import (
	"fmt"
	"hash/crc32"
	"io"
	"strconv"
)

// Encode writes one yEnc article body for data, which is the slice of a
// file of fileSize bytes that starts at the 0-based offset begin. Lines
// hold lineLen encoded characters (escapes may push one line a byte over).
//
// When total is 0 the post is single-part: no part= key, no =ypart line,
// and =yend carries crc32. Otherwise =ybegin carries part=number and
// total=total, =ypart carries the 1-based inclusive range, and =yend
// carries pcrc32.
//
// Encode escapes NUL, LF, CR and '=', plus TAB and SPACE at the start or
// end of a line and '.' at the start of a line. It is used by nntptest and
// by round-trip tests; the download path only decodes.
func Encode(w io.Writer, name string, fileSize int64, number, total int, begin int64, data []byte, lineLen int) error {
	if lineLen < 2 {
		lineLen = 2
	}
	multi := total != 0
	out := make([]byte, 0, len(data)+len(data)/lineLen*2+len(data)/32+len(name)+256)

	out = append(out, "=ybegin"...)
	if multi {
		out = append(out, " part="...)
		out = strconv.AppendInt(out, int64(number), 10)
		out = append(out, " total="...)
		out = strconv.AppendInt(out, int64(total), 10)
	}
	out = append(out, " line="...)
	out = strconv.AppendInt(out, int64(lineLen), 10)
	out = append(out, " size="...)
	out = strconv.AppendInt(out, fileSize, 10)
	out = append(out, " name="...)
	out = append(out, name...)
	out = append(out, "\r\n"...)
	if multi {
		out = append(out, "=ypart begin="...)
		out = strconv.AppendInt(out, begin+1, 10)
		out = append(out, " end="...)
		out = strconv.AppendInt(out, begin+int64(len(data)), 10)
		out = append(out, "\r\n"...)
	}

	col := 0
	for i, b := range data {
		o := b + 42
		escape := o == 0x00 || o == '\n' || o == '\r' || o == '='
		switch o {
		case ' ', '\t':
			// Escape at the start of a line, and where this byte would
			// end the line (the line breaks once col reaches lineLen).
			escape = col == 0 || col+1 >= lineLen || i == len(data)-1
		case '.':
			escape = col == 0
		}
		if escape {
			out = append(out, '=', o+64)
			col += 2
		} else {
			out = append(out, o)
			col++
		}
		if col >= lineLen {
			out = append(out, "\r\n"...)
			col = 0
		}
	}
	if col > 0 {
		out = append(out, "\r\n"...)
	}

	out = append(out, "=yend size="...)
	out = strconv.AppendInt(out, int64(len(data)), 10)
	sum := crc32.ChecksumIEEE(data)
	if multi {
		out = append(out, " part="...)
		out = strconv.AppendInt(out, int64(number), 10)
		out = fmt.Appendf(out, " pcrc32=%08x", sum)
	} else {
		out = fmt.Appendf(out, " crc32=%08x", sum)
	}
	out = append(out, "\r\n"...)

	if _, err := w.Write(out); err != nil {
		return fmt.Errorf("yenc: write article: %w", err)
	}
	return nil
}
