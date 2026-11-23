package yenc

import "io"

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
	return errNotImplemented
}
