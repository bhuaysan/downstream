package yenc

import "errors"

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
	// ErrSizeMismatch means the decoded length differs from =yend size or,
	// for multi-part posts, from end - begin + 1.
	ErrSizeMismatch = errors.New("yenc: decoded size does not match header")
	// ErrCRCMismatch means the CRC32 of the decoded bytes differs from
	// pcrc32 (multi-part) or crc32 (single-part).
	ErrCRCMismatch = errors.New("yenc: crc32 mismatch")
)

// errNotImplemented is returned by the API stubs until the package is
// implemented.
var errNotImplemented = errors.New("yenc: not implemented")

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
func Decode(dst, src []byte) (Part, error) {
	return Part{}, errNotImplemented
}
