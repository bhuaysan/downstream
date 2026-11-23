package yenc_test

import (
	"bytes"
	"fmt"
	"testing"

	"downstream/internal/yenc"
)

// danglingBody encodes data like article does, then appends a stray '=' to
// the last data line, so that the line before =yend ends in '='.
func danglingBody(data []byte, eol string) []byte {
	body := bytes.TrimSuffix(refEncode(data, lineLen, eol), []byte(eol))
	body = append(body, '=')
	return append(body, eol...)
}

// TestDecodeDanglingEscapeBeforeYend covers decode.go Decode: "A '=' at the
// end of the last data line, directly before =yend, is dropped: the =yend
// line is always read as the trailer." Without that rule the '=' would
// escape the first byte of the =yend line and the trailer would be decoded
// as data (and reported as ErrTruncated or ErrSizeMismatch).
func TestDecodeDanglingEscapeBeforeYend(t *testing.T) {
	const fileCRC = 0xDEADBEEF
	const begin = 4096
	// 50 is a single short line, 300 and 1000 end in a partial last line.
	for _, size := range []int{50, 300, 1000} {
		data := randBytes(uint64(900+size), size)
		n, c := int64(len(data)), crc(data)
		for _, eol := range []struct{ name, s string }{{"CRLF", "\r\n"}, {"LF", "\n"}} {
			// Single-part: yend carries crc32 only.
			single := func(yendSize int64, yendCRC uint32) []byte {
				return articleRaw(eol.s,
					[]string{fmt.Sprintf("=ybegin line=%d size=%d name=a.bin", lineLen, n)},
					danglingBody(data, eol.s),
					[]string{fmt.Sprintf("=yend size=%d crc32=%08X", yendSize, yendCRC)})
			}
			// Multi-part at a non-zero offset: yend carries pcrc32 and crc32.
			multi := func(yendSize int64, pcrc uint32) []byte {
				return articleRaw(eol.s,
					[]string{
						fmt.Sprintf("=ybegin part=2 total=3 line=%d size=%d name=a.bin", lineLen, begin+n+7),
						fmt.Sprintf("=ypart begin=%d end=%d", begin+1, begin+n),
					},
					danglingBody(data, eol.s),
					[]string{fmt.Sprintf("=yend size=%d part=2 pcrc32=%08X crc32=%08X", yendSize, pcrc, uint32(fileCRC))})
			}

			// noOverrun: the data is the original and never longer than
			// the range announced by the header.
			noOverrun := func(t *testing.T, p yenc.Part) {
				t.Helper()
				wantData(data)(t, p)
				if int64(len(p.Data)) > p.End-p.Begin {
					t.Errorf("len(Data) = %d exceeds End-Begin = %d", len(p.Data), p.End-p.Begin)
				}
			}
			checkSingle := func(t *testing.T, p yenc.Part) {
				t.Helper()
				noOverrun(t, p)
				if p.Size != n {
					t.Errorf("Size = %d, want %d", p.Size, n)
				}
				if !p.HasPartCRC || p.PartCRC != c {
					t.Errorf("PartCRC = %08x (has=%v), want %08x", p.PartCRC, p.HasPartCRC, c)
				}
			}
			checkMulti := func(t *testing.T, p yenc.Part) {
				t.Helper()
				noOverrun(t, p)
				if p.Size != n {
					t.Errorf("Size = %d, want %d", p.Size, n)
				}
				if !p.HasPartCRC || p.PartCRC != c {
					t.Errorf("PartCRC = %08x (has=%v), want %08x", p.PartCRC, p.HasPartCRC, c)
				}
				if !p.HasFileCRC || p.FileCRC != fileCRC {
					t.Errorf("FileCRC = %08x (has=%v), want %08x", p.FileCRC, p.HasFileCRC, uint32(fileCRC))
				}
				if p.Begin != begin || p.End != begin+n {
					t.Errorf("Begin/End = %d/%d, want %d/%d", p.Begin, p.End, int64(begin), begin+n)
				}
			}

			prefix := fmt.Sprintf("%s/%dB/", eol.name, size)
			runHdrCases(t, []hdrCase{
				{name: prefix + "single: sizes and CRC match", src: single(n, c), check: checkSingle},
				{name: prefix + "single: tight dst, trailer must not be decoded", src: single(n, c), dstLen: len(data), check: checkSingle},
				{name: prefix + "multi: sizes and CRC match", src: multi(n, c), check: checkMulti},
				{name: prefix + "multi: tight dst, trailer must not be decoded", src: multi(n, c), dstLen: len(data), check: checkMulti},

				// yenc.md "Validation": decoded length must equal =yend
				// size. A mismatch is ErrSizeMismatch, never ErrTruncated:
				// the =yend line is there.
				{name: prefix + "single: yend size larger than data", src: single(n+5, c), wantErr: yenc.ErrSizeMismatch, check: noOverrun},
				{name: prefix + "single: yend size smaller than data", src: single(n-1, c), wantErr: yenc.ErrSizeMismatch, check: noOverrun},
				{name: prefix + "multi: yend size larger than data", src: multi(n+5, c), wantErr: yenc.ErrSizeMismatch, check: noOverrun},
				{name: prefix + "multi: yend size smaller than data", src: multi(n-1, c), wantErr: yenc.ErrSizeMismatch, check: noOverrun},

				// yenc.md "Validation": a wrong CRC is damage, the bytes are
				// still returned.
				{name: prefix + "single: wrong crc32", src: single(n, c^1), wantErr: yenc.ErrCRCMismatch, check: noOverrun},
				{name: prefix + "multi: wrong pcrc32", src: multi(n, c^1), wantErr: yenc.ErrCRCMismatch, check: noOverrun},
			})
		}
	}
}
