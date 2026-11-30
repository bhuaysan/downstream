package nzb

import (
	"bufio"
	"compress/gzip"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"
)

// The XML structs below match elements by local name, so documents with and
// without the newzbin namespace both work.
type xmlHead struct {
	Meta []struct {
		Type  string `xml:"type,attr"`
		Value string `xml:",chardata"`
	} `xml:"meta"`
}

type xmlFile struct {
	Poster   string   `xml:"poster,attr"`
	Date     string   `xml:"date,attr"`
	Subject  string   `xml:"subject,attr"`
	Groups   []string `xml:"groups>group"`
	Segments []struct {
		Number string `xml:"number,attr"`
		Bytes  string `xml:"bytes,attr"`
		ID     string `xml:",chardata"`
	} `xml:"segments>segment"`
}

// trackReader remembers the first non-EOF error of the underlying reader so
// Parse can tell a broken transfer from a broken document.
type trackReader struct {
	r   io.Reader
	err error
}

func (t *trackReader) Read(p []byte) (int, error) {
	n, err := t.r.Read(p)
	if err != nil && !errors.Is(err, io.EOF) && t.err == nil {
		t.err = err
	}
	return n, err //nolint:wrapcheck // pass-through reader
}

// countReader counts the bytes handed to the XML decoder.
type countReader struct {
	r io.Reader
	n int64
}

func (c *countReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err //nolint:wrapcheck // pass-through reader
}

// Parse reads an NZB document from r. Gzip-compressed input is detected by
// its magic bytes and decompressed transparently. Documents with and without
// the newzbin namespace are accepted. Besides UTF-8, a document may declare
// us-ascii, iso-8859-1 or windows-1252 (and their common aliases); any other
// declared charset is rejected with ErrInvalid. The DTD and external entities
// are never resolved.
func Parse(r io.Reader) (*NZB, error) {
	raw := &trackReader{r: r}
	br := bufio.NewReader(raw)
	var src io.Reader = br
	if magic, _ := br.Peek(2); len(magic) == 2 && magic[0] == 0x1f && magic[1] == 0x8b {
		zr, err := gzip.NewReader(br)
		if err != nil {
			return nil, classify(raw, fmt.Errorf("gzip header: %w", err))
		}
		defer zr.Close()
		src = zr
	}
	if raw.err != nil {
		return nil, fmt.Errorf("read nzb: %w", raw.err)
	}

	// One byte over the cap tells "exactly MaxSize" from "too large".
	cr := &countReader{r: io.LimitReader(src, MaxSize+1)}
	n, err := decode(cr)
	if err == nil {
		// Drain so trailing data beyond the cap is still rejected.
		_, err = io.Copy(io.Discard, cr)
	}
	if cr.n > MaxSize {
		return nil, ErrTooLarge
	}
	if err != nil {
		return nil, classify(raw, err)
	}
	return n, nil
}

// classify prefers a reader I/O error over a decode error and marks
// everything else as ErrInvalid.
func classify(raw *trackReader, err error) error {
	if raw.err != nil {
		return fmt.Errorf("read nzb: %w", raw.err)
	}
	if errors.Is(err, ErrNoFiles) {
		return err
	}
	return fmt.Errorf("%w: %w", ErrInvalid, err)
}

// decode streams the document. encoding/xml never fetches the DTD or
// external entities; an undefined entity such as &xxe; is a syntax error.
func decode(r io.Reader) (*NZB, error) {
	dec := xml.NewDecoder(r)
	dec.CharsetReader = charsetReader
	n := &NZB{Meta: map[string][]string{}}

	for {
		tok, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("find root element: %w", err)
		}
		if se, ok := tok.(xml.StartElement); ok {
			if se.Name.Local != "nzb" {
				return nil, fmt.Errorf("root element is %q, want nzb", se.Name.Local)
			}
			break
		}
	}

	seen := map[string]bool{}
	for done := false; !done; {
		tok, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("read nzb: %w", err)
		}
		switch t := tok.(type) {
		case xml.EndElement:
			done = true
		case xml.StartElement:
			switch t.Name.Local {
			case "head":
				var h xmlHead
				if err := dec.DecodeElement(&h, &t); err != nil {
					return nil, fmt.Errorf("decode head: %w", err)
				}
				for _, m := range h.Meta {
					k := strings.ToLower(strings.TrimSpace(m.Type))
					n.Meta[k] = append(n.Meta[k], strings.TrimSpace(m.Value))
				}
			case "file":
				var xf xmlFile
				if err := dec.DecodeElement(&xf, &t); err != nil {
					return nil, fmt.Errorf("decode file: %w", err)
				}
				n.addFile(&xf, seen)
			default:
				if err := dec.Skip(); err != nil {
					return nil, fmt.Errorf("skip %s: %w", t.Name.Local, err)
				}
			}
		}
	}
	if len(n.Files) == 0 {
		return nil, ErrNoFiles
	}
	return n, nil
}

func (n *NZB) addFile(xf *xmlFile, seen map[string]bool) {
	f := File{Poster: xf.Poster, Subject: xf.Subject}
	f.Name = NameFromSubject(f.Subject)
	f.Kind = Classify(f.Name)

	if xf.Date != "" {
		if sec, err := strconv.ParseInt(strings.TrimSpace(xf.Date), 10, 64); err == nil {
			f.Date = time.Unix(sec, 0)
		} else {
			n.warnf("file %q: unparsable date %q", f.Name, xf.Date)
		}
	}
	for _, g := range xf.Groups {
		if g = strings.TrimSpace(g); g != "" {
			f.Groups = append(f.Groups, g)
		}
	}

	have := map[int]bool{}
	badBytes := 0
	var invalid, tooHigh, empty, unsafe, dup skipped
	for _, xs := range xf.Segments {
		num, err := strconv.Atoi(strings.TrimSpace(xs.Number))
		if err != nil || num < 1 {
			invalid.add(func() string { return fmt.Sprintf("number %q", xs.Number) })
			continue
		}
		if num > MaxSegmentNumber {
			tooHigh.add(func() string { return fmt.Sprintf("segment %d", num) })
			continue
		}
		id := strings.TrimSpace(xs.ID)
		id = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(id, "<"), ">"))
		if id == "" {
			empty.add(func() string { return fmt.Sprintf("segment %d", num) })
			continue
		}
		if !validMessageID(id) {
			unsafe.add(func() string { return fmt.Sprintf("segment %d (%d octets)", num, len(id)) })
			continue
		}
		if have[num] {
			dup.add(func() string { return fmt.Sprintf("segment %d (%s)", num, id) })
			continue
		}
		have[num] = true
		size, err := strconv.ParseInt(strings.TrimSpace(xs.Bytes), 10, 64)
		if err != nil || size < 0 {
			badBytes++
			size = 0
		}
		f.Segments = append(f.Segments, Segment{Number: num, Bytes: size, MessageID: id})
	}
	invalid.report(n, f.Name, "segments with an invalid number skipped")
	tooHigh.report(n, f.Name, fmt.Sprintf("segments above the limit of %d skipped", MaxSegmentNumber))
	empty.report(n, f.Name, "segments with an empty message-id skipped")
	unsafe.report(n, f.Name, "segments with an unsafe message-id skipped")
	dup.report(n, f.Name, "duplicate segments ignored")
	if badBytes > 0 {
		n.warnf("file %q: %d segments have a missing or invalid bytes attribute, using 0", f.Name, badBytes)
	}
	if len(f.Segments) == 0 {
		n.warnf("file %q (subject %q): no segments, skipped", f.Name, f.Subject)
		return
	}
	sort.Slice(f.Segments, func(i, j int) bool { return f.Segments[i].Number < f.Segments[j].Number })

	if seen[f.Subject] {
		n.warnf("duplicate subject %q (file %q)", f.Subject, f.Name)
	}
	seen[f.Subject] = true
	n.Files = append(n.Files, f)
}

// maxMessageIDLen is the longest bare message-id: RFC 3977 section 3.6 allows
// 250 octets including the angle brackets.
const maxMessageIDLen = 248

// validMessageID reports whether id is safe to put into an NNTP command: not
// too long and free of control characters, spaces, DEL and angle brackets.
func validMessageID(id string) bool {
	if len(id) > maxMessageIDLen {
		return false
	}
	for i := 0; i < len(id); i++ {
		if c := id[i]; c <= ' ' || c == 0x7f || c == '<' || c == '>' {
			return false
		}
	}
	return true
}

func (n *NZB) warnf(format string, args ...any) {
	n.Warnings = append(n.Warnings, fmt.Sprintf(format, args...))
}

// skipped counts the segments of one file that were dropped for one reason.
// Parse reports them as one warning, so a hostile NZB cannot produce
// millions of warning strings.
type skipped struct {
	count int
	first string
}

// add counts one skipped segment. example describes it; it is called
// only for the first one, so the other skipped segments cost no string.
func (k *skipped) add(example func() string) {
	if k.count == 0 {
		k.first = example()
	}
	k.count++
}

func (k *skipped) report(n *NZB, file, what string) {
	if k.count > 0 {
		n.warnf("file %q: %d %s, first: %s", file, k.count, what, k.first)
	}
}
