package nzb

import (
	"errors"
	"time"
)

// MaxSize caps the number of XML bytes Parse accepts, measured after gzip
// decompression so a small compressed file cannot expand without limit.
const MaxSize = 50 << 20

// MaxSegmentNumber caps segment numbers. Segments with a higher number are
// dropped with a warning, so a hostile NZB cannot make the engine size a
// per-file bitmap by an absurd number.
const MaxSegmentNumber = 1 << 20

var (
	// ErrTooLarge means the (decompressed) document exceeds MaxSize.
	ErrTooLarge = errors.New("nzb: larger than MaxSize")
	// ErrInvalid means the document is not well-formed NZB XML. The
	// underlying decoder error is wrapped alongside it.
	ErrInvalid = errors.New("nzb: invalid document")
	// ErrNoFiles means the document contains no file with at least one
	// segment.
	ErrNoFiles = errors.New("nzb: no files with segments")
)

// NZB is a parsed NZB document.
type NZB struct {
	// Meta holds every <meta type="..."> value from <head>, keyed by the
	// lower-cased type. A type may appear more than once (for example tag).
	Meta map[string][]string
	// Files are in document order. Files without segments are dropped and
	// reported in Warnings.
	Files []File
	// Warnings lists recoverable problems found while parsing: dropped
	// segments, duplicate subjects, unparsable dates, skipped files. Dropped
	// segments are summarised with one warning per file and reason that
	// gives the count and the first example. The caller decides whether to
	// log them.
	Warnings []string
}

// Title returns the first "title" meta value, or "".
func (n *NZB) Title() string { return n.first("title") }

// Password returns the first "password" meta value, or "".
func (n *NZB) Password() string { return n.first("password") }

func (n *NZB) first(key string) string {
	if v := n.Meta[key]; len(v) > 0 {
		return v[0]
	}
	return ""
}

// File is one posted file, made of one or more segments.
type File struct {
	Poster string
	// Date is the posting time from the date attribute (Unix seconds). It
	// is the zero time when the attribute is missing or not a number.
	Date    time.Time
	Subject string
	Groups  []string
	// Segments are sorted by Number. Duplicate numbers are removed, keeping
	// the first occurrence in document order.
	Segments []Segment
	// Name is derived from Subject with NameFromSubject. It is sanitized
	// and never empty.
	Name string
	// Kind is Classify(Name).
	Kind Kind
}

// Bytes returns the sum of the segment sizes. Segment sizes describe the
// encoded articles, so use this for progress estimates only.
func (f File) Bytes() int64 {
	var sum int64
	for _, s := range f.Segments {
		sum += s.Bytes
	}
	return sum
}

// Segment is one article of a file.
type Segment struct {
	// Number is the 1-based part number. Numbers may have gaps.
	Number int
	// Bytes is the approximate size of the encoded article. A missing or
	// invalid bytes attribute gives 0; Parse adds one warning per file that
	// has such segments, with their count. The value only feeds progress
	// estimates.
	Bytes int64
	// MessageID is trimmed and has no angle brackets. Segments whose id is
	// longer than 248 octets without brackets (250 with them, RFC 3977
	// §3.6) or contains control characters, spaces or angle brackets are
	// dropped with a warning.
	MessageID string
}
