package yenc_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"reflect"
	"testing"

	"downstream/internal/yenc"
)

// fileCRCs holds the whole-file crc32 that the fixtures carry in =yend. Only
// the last part of the multi-part post has it. The value is cross-checked
// against multipart_full.bin in crc_test.go.
var fileCRCs = map[string]uint32{
	"multipart_part3.yenc": 0x3D2D5F62,
}

var expectErr = map[string]error{
	"ok":            nil,
	"crc_mismatch":  yenc.ErrCRCMismatch,
	"size_mismatch": yenc.ErrSizeMismatch,
	"truncated":     yenc.ErrTruncated,
	"no_header":     yenc.ErrNoHeader,
}

// checkErr compares err with want via errors.Is.
func checkErr(t *testing.T, err, want error) {
	t.Helper()
	if want == nil {
		if err != nil {
			t.Fatalf("Decode error = %v, want nil", err)
		}
		return
	}
	if !errors.Is(err, want) {
		t.Fatalf("Decode error = %v, want errors.Is %v", err, want)
	}
}

func TestDecodeVectors(t *testing.T) {
	for _, v := range loadVectors(t) {
		t.Run(v.File, func(t *testing.T) {
			src := readTestdata(t, v.File)
			dst := make([]byte, len(src))
			p, err := yenc.Decode(dst, src)

			want, ok := expectErr[v.Expect]
			if !ok {
				t.Fatalf("unknown expect %q in vectors.json", v.Expect)
			}
			checkErr(t, err, want)

			if v.Expect == "no_header" {
				// yenc.go: on errors other than the three damage errors the
				// returned Part is the zero Part.
				if !reflect.DeepEqual(p, yenc.Part{}) {
					t.Fatalf("Part = %+v, want zero Part", p)
				}
				return
			}

			// Header fields.
			if p.Name != v.Name {
				t.Errorf("Name = %q, want %q", p.Name, v.Name)
			}
			if p.FileSize != v.FileSize {
				t.Errorf("FileSize = %d, want %d", p.FileSize, v.FileSize)
			}
			wantNumber, wantBegin, wantEnd := v.Part, v.Begin-1, v.End
			if v.Part == 0 {
				// Single-part: Number is 1, Begin 0, End is FileSize.
				wantNumber, wantBegin, wantEnd = 1, 0, v.FileSize
			}
			if p.Number != wantNumber {
				t.Errorf("Number = %d, want %d", p.Number, wantNumber)
			}
			if p.Total != v.Total {
				t.Errorf("Total = %d, want %d", p.Total, v.Total)
			}
			// yenc.md "=ypart": begin/end are 1-based inclusive; Begin is
			// begin-1 and End is the exclusive end, i.e. the header end.
			if p.Begin != wantBegin {
				t.Errorf("Begin = %d, want %d", p.Begin, wantBegin)
			}
			if p.End != wantEnd {
				t.Errorf("End = %d, want %d", p.End, wantEnd)
			}

			// Trailer fields. Size is the =yend size, which differs from the
			// decoded length in size_mismatch and is absent (0) when the
			// article is truncated.
			if p.Size != v.HeaderSize {
				t.Errorf("Size = %d, want %d", p.Size, v.HeaderSize)
			}
			wantHasPCRC := v.HeaderCRC32 != ""
			if p.HasPartCRC != wantHasPCRC {
				t.Errorf("HasPartCRC = %v, want %v", p.HasPartCRC, wantHasPCRC)
			}
			if wantHasPCRC && p.PartCRC != hex32(t, v.HeaderCRC32) {
				t.Errorf("PartCRC = %08x, want %s", p.PartCRC, v.HeaderCRC32)
			}
			if v.Part != 0 {
				// FileCRC is only defined for multi-part posts.
				wantFileCRC, hasFileCRC := fileCRCs[v.File]
				if p.HasFileCRC != hasFileCRC {
					t.Errorf("HasFileCRC = %v, want %v", p.HasFileCRC, hasFileCRC)
				}
				if hasFileCRC && p.FileCRC != wantFileCRC {
					t.Errorf("FileCRC = %08x, want %08x", p.FileCRC, wantFileCRC)
				}
			}

			// Data is returned for ok and for the damaged cases
			// (yenc.md "Validation": still write the bytes).
			if len(p.Data) != v.DecodedLen {
				t.Fatalf("len(Data) = %d, want %d", len(p.Data), v.DecodedLen)
			}
			sum := sha256.Sum256(p.Data)
			if got := hex.EncodeToString(sum[:]); got != v.DecodedSHA256 {
				t.Errorf("sha256(Data) = %s, want %s", got, v.DecodedSHA256)
			}
			if p.CRC != hex32(t, v.CRC32) {
				t.Errorf("CRC = %08x, want %s", p.CRC, v.CRC32)
			}
			if p.CRC != crc(p.Data) {
				t.Errorf("CRC = %08x, not the CRC32 of Data (%08x)", p.CRC, crc(p.Data))
			}
			if len(p.Data) > 0 && &p.Data[0] != &dst[0] {
				t.Error("Data is not a prefix of dst")
			}
		})
	}
}

func TestVectorsCoverAllFixtures(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "*.yenc"))
	if err != nil {
		t.Fatal(err)
	}
	listed := map[string]bool{}
	for _, v := range loadVectors(t) {
		listed[v.File] = true
	}
	for _, f := range files {
		if base := filepath.Base(f); !listed[base] {
			t.Errorf("fixture %s is not listed in vectors.json", base)
		}
	}
}

// The fixtures' bytes are independently recoverable: a minimal reference
// decoder reproduces the sha256 from vectors.json for every "ok" vector. This
// guards the helpers that the other tests build on.
func TestReferenceCodecSelfCheck(t *testing.T) {
	for _, v := range loadVectors(t) {
		if v.Expect != "ok" {
			continue
		}
		t.Run(v.File, func(t *testing.T) {
			data := refDecode(readTestdata(t, v.File))
			sum := sha256.Sum256(data)
			if got := hex.EncodeToString(sum[:]); got != v.DecodedSHA256 {
				t.Fatalf("refDecode sha256 = %s, want %s", got, v.DecodedSHA256)
			}
		})
	}
	data := randBytes(7, 5000)
	if got := refDecode(refEncode(data, lineLen, "\r\n")); !bytes.Equal(got, data) {
		t.Fatal("refDecode(refEncode(x)) != x")
	}
}

func TestMultipartReassembly(t *testing.T) {
	full := readTestdata(t, "multipart_full.bin")
	out := make([]byte, len(full))
	covered := 0
	for i := 1; i <= 3; i++ {
		src := readTestdata(t, fmt.Sprintf("multipart_part%d.yenc", i))
		dst := make([]byte, len(src))
		p, err := yenc.Decode(dst, src)
		if err != nil {
			t.Fatalf("part %d: Decode: %v", i, err)
		}
		if p.Number != i || p.Total != 3 {
			t.Errorf("part %d: Number/Total = %d/%d", i, p.Number, p.Total)
		}
		if p.End-p.Begin != int64(len(p.Data)) {
			t.Errorf("part %d: End-Begin = %d, len(Data) = %d", i, p.End-p.Begin, len(p.Data))
		}
		if p.Begin < 0 || p.End > int64(len(out)) {
			t.Fatalf("part %d: range [%d,%d) outside file of %d", i, p.Begin, p.End, len(out))
		}
		copy(out[p.Begin:], p.Data)
		covered += len(p.Data)
	}
	if covered != len(full) {
		t.Errorf("parts cover %d bytes, file has %d", covered, len(full))
	}
	if !bytes.Equal(out, full) {
		t.Fatal("reassembled file differs from multipart_full.bin")
	}
}

// The engine can pass a dst sized exactly to the part. Decoding into a buffer
// of exactly the decoded size must succeed, and a larger buffer must too.
func TestDecodeExactAndOversizedDst(t *testing.T) {
	src := readTestdata(t, "multipart_part2.yenc")
	for _, tc := range []struct {
		name   string
		dstLen int
	}{
		{"exact decoded size", 1200},
		{"much larger than needed", len(src) + 4096},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dst := make([]byte, tc.dstLen)
			p, err := yenc.Decode(dst, src)
			if err != nil {
				t.Fatalf("Decode: %v", err)
			}
			if len(p.Data) != 1200 {
				t.Fatalf("len(Data) = %d, want 1200", len(p.Data))
			}
			if &p.Data[0] != &dst[0] {
				t.Error("Data is not a prefix of dst")
			}
		})
	}
}

func TestDecodeSinglePart(t *testing.T) {
	data := randBytes(11, 2000)
	src := singleArticle("\r\n", "plain.bin", data)
	p, err := yenc.Decode(make([]byte, len(data)), src)
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if p.Number != 1 {
		t.Errorf("Number = %d, want 1", p.Number)
	}
	if p.Total != 0 {
		t.Errorf("Total = %d, want 0 (missing)", p.Total)
	}
	if p.Begin != 0 {
		t.Errorf("Begin = %d, want 0", p.Begin)
	}
	if p.End != int64(len(data)) || p.End != p.FileSize {
		t.Errorf("End = %d, FileSize = %d, want both %d", p.End, p.FileSize, len(data))
	}
	// yenc.md "=yend": single-part posts carry crc32, which Decode reports as
	// PartCRC.
	if !p.HasPartCRC || p.PartCRC != crc(data) {
		t.Errorf("PartCRC = %08x (has=%v), want %08x", p.PartCRC, p.HasPartCRC, crc(data))
	}
	if !bytes.Equal(p.Data, data) {
		t.Error("Data differs from the original")
	}
}

// hdrCase is a decoder case built from an inline article.
type hdrCase struct {
	name    string
	src     []byte
	dstLen  int // 0: len(src); -1: nil dst
	wantErr error
	check   func(t *testing.T, p yenc.Part)
}

func dstFor(c hdrCase) []byte {
	switch {
	case c.dstLen < 0:
		return nil
	case c.dstLen == 0:
		return make([]byte, len(c.src))
	default:
		return make([]byte, c.dstLen)
	}
}

func runHdrCases(t *testing.T, cases []hdrCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p, err := yenc.Decode(dstFor(c), c.src)
			checkErr(t, err, c.wantErr)
			if errors.Is(err, yenc.ErrNoHeader) || errors.Is(err, yenc.ErrInvalidHeader) || errors.Is(err, yenc.ErrShortBuffer) {
				if !reflect.DeepEqual(p, yenc.Part{}) {
					t.Errorf("Part = %+v, want zero Part on %v", p, err)
				}
			}
			if c.check != nil {
				c.check(t, p)
			}
		})
	}
}

func wantData(want []byte) func(*testing.T, yenc.Part) {
	return func(t *testing.T, p yenc.Part) {
		t.Helper()
		if !bytes.Equal(p.Data, want) {
			t.Errorf("Data = %x, want %x", p.Data, want)
		}
		if p.CRC != crc(want) {
			t.Errorf("CRC = %08x, want %08x", p.CRC, crc(want))
		}
	}
}

func TestDecodeInvalidHeader(t *testing.T) {
	payload := []byte("Hello, yEnc!") // 12 bytes
	c := fmt.Sprintf("%08X", crc(payload))
	single := func(begin string) []byte {
		return article("\r\n", []string{begin}, payload, []string{"=yend size=12 crc32=" + c})
	}
	multi := func(begin, part string) []byte {
		return article("\r\n", []string{begin, part}, payload, []string{"=yend size=12 part=1 pcrc32=" + c})
	}
	const mb = "=ybegin part=1 total=2 line=128 size=100 name=a.bin"

	runHdrCases(t, []hdrCase{
		// Sanity baselines so that the invalid cases differ in one key only.
		{name: "baseline single is valid", src: single("=ybegin line=128 size=12 name=a.bin"), check: wantData(payload)},
		{name: "baseline multi is valid", src: multi(mb, "=ypart begin=1 end=12"), check: wantData(payload)},

		// yenc.go ErrInvalidHeader: "missing or non-numeric values, begin < 1,
		// end < begin, end > size, or a negative size".
		{name: "ybegin missing size", src: single("=ybegin line=128 name=a.bin"), wantErr: yenc.ErrInvalidHeader},
		{name: "ybegin non-numeric size", src: single("=ybegin line=128 size=abc name=a.bin"), wantErr: yenc.ErrInvalidHeader},
		{name: "ybegin empty size value", src: single("=ybegin line=128 size= name=a.bin"), wantErr: yenc.ErrInvalidHeader},
		{name: "ybegin negative size", src: single("=ybegin line=128 size=-1 name=a.bin"), wantErr: yenc.ErrInvalidHeader},
		{name: "ybegin non-numeric part", src: multi("=ybegin part=abc total=2 line=128 size=100 name=a.bin", "=ypart begin=1 end=12"), wantErr: yenc.ErrInvalidHeader},
		{name: "ybegin non-numeric total", src: multi("=ybegin part=1 total=xyz line=128 size=100 name=a.bin", "=ypart begin=1 end=12"), wantErr: yenc.ErrInvalidHeader},
		{name: "ypart begin is 0", src: multi(mb, "=ypart begin=0 end=12"), wantErr: yenc.ErrInvalidHeader},
		{name: "ypart begin negative", src: multi(mb, "=ypart begin=-5 end=12"), wantErr: yenc.ErrInvalidHeader},
		{name: "ypart end before begin", src: multi(mb, "=ypart begin=10 end=5"), wantErr: yenc.ErrInvalidHeader},
		{name: "ypart end beyond size", src: multi(mb, "=ypart begin=1 end=101"), wantErr: yenc.ErrInvalidHeader},
		{name: "ypart missing begin", src: multi(mb, "=ypart end=12"), wantErr: yenc.ErrInvalidHeader},
		{name: "ypart missing end", src: multi(mb, "=ypart begin=1"), wantErr: yenc.ErrInvalidHeader},
		{name: "ypart non-numeric begin", src: multi(mb, "=ypart begin=one end=12"), wantErr: yenc.ErrInvalidHeader},
		{name: "ypart non-numeric end", src: multi(mb, "=ypart begin=1 end=twelve"), wantErr: yenc.ErrInvalidHeader},

		// Boundaries: end == size is valid (end == size+1 is invalid, above),
		// and a one-byte range is valid.
		{name: "ypart end equals size is valid", src: multi("=ybegin part=1 total=1 line=128 size=12 name=a.bin", "=ypart begin=1 end=12"), check: wantData(payload)},
		{name: "ypart begin 1 end 1 is valid", src: article("\r\n",
			[]string{"=ybegin part=1 total=1 line=128 size=1 name=a.bin", "=ypart begin=1 end=1"},
			payload[:1], []string{fmt.Sprintf("=yend size=1 part=1 pcrc32=%08X", crc(payload[:1]))}), check: wantData(payload[:1])},
	})
}

func TestDecodeNoHeader(t *testing.T) {
	payload := []byte("Hello, yEnc!")
	runHdrCases(t, []hdrCase{
		{name: "empty src", src: nil, dstLen: 16, wantErr: yenc.ErrNoHeader},
		{name: "only blank lines", src: []byte("\r\n\r\n"), dstLen: 16, wantErr: yenc.ErrNoHeader},
		{name: "plain text", src: []byte("hello\r\nworld\r\n"), dstLen: 16, wantErr: yenc.ErrNoHeader},
		{name: "encoded data without header", src: refEncode(payload, lineLen, "\r\n"), dstLen: 64, wantErr: yenc.ErrNoHeader},
		{name: "yend only", src: []byte("=yend size=12 crc32=00000000\r\n"), dstLen: 16, wantErr: yenc.ErrNoHeader},
		{name: "ypart and yend without ybegin", src: article("\r\n", []string{"=ypart begin=1 end=12"}, payload, []string{"=yend size=12 part=1 pcrc32=00000000"}), wantErr: yenc.ErrNoHeader},
	})
}

func TestDecodeShortBuffer(t *testing.T) {
	data := randBytes(21, 1000)
	single := singleArticle("\r\n", "a.bin", data)
	multi := multiArticle("\r\n", "a.bin", 5000, 2, 5, 1000, data)
	runHdrCases(t, []hdrCase{
		{name: "single, dst nil", src: single, dstLen: -1, wantErr: yenc.ErrShortBuffer},
		{name: "single, dst one byte", src: single, dstLen: 1, wantErr: yenc.ErrShortBuffer},
		{name: "single, dst one byte too small", src: single, dstLen: len(data) - 1, wantErr: yenc.ErrShortBuffer},
		{name: "single, dst exact", src: single, dstLen: len(data), check: wantData(data)},
		{name: "multi, dst half", src: multi, dstLen: len(data) / 2, wantErr: yenc.ErrShortBuffer},
		{name: "multi, dst one byte too small", src: multi, dstLen: len(data) - 1, wantErr: yenc.ErrShortBuffer},
		{name: "multi, dst exact", src: multi, dstLen: len(data), check: wantData(data)},
	})
}

func TestDecodeHeaderParsing(t *testing.T) {
	payload := []byte("Hello, yEnc!")
	crcHex := fmt.Sprintf("%08X", crc(payload))
	multi := func(begin string) []byte {
		return article("\r\n", []string{begin, "=ypart begin=1 end=12"}, payload, []string{"=yend size=12 part=1 pcrc32=" + crcHex})
	}
	single := func(begin string) []byte {
		return article("\r\n", []string{begin}, payload, []string{"=yend size=12 crc32=" + crcHex})
	}
	checkName := func(want string) func(*testing.T, yenc.Part) {
		return func(t *testing.T, p yenc.Part) {
			t.Helper()
			if p.Name != want {
				t.Errorf("Name = %q, want %q", p.Name, want)
			}
		}
	}

	runHdrCases(t, []hdrCase{
		// yenc.md "=ybegin": name is the last key and runs to the end of the
		// line; it may contain spaces and '='.
		{name: "name with spaces", src: single("=ybegin line=128 size=12 name=my file name.bin"), check: checkName("my file name.bin")},
		{name: "name with equals signs", src: single("=ybegin line=128 size=12 name=a=b=c.bin"), check: checkName("a=b=c.bin")},
		{name: "name looks like keys", src: single("=ybegin line=128 size=12 name=x size=5 part=2 total=9"), check: func(t *testing.T, p yenc.Part) {
			t.Helper()
			if p.Name != "x size=5 part=2 total=9" {
				t.Errorf("Name = %q", p.Name)
			}
			if p.FileSize != 12 || p.Number != 1 || p.Total != 0 {
				t.Errorf("keys inside name leaked into header: size=%d part=%d total=%d", p.FileSize, p.Number, p.Total)
			}
		}},
		{name: "name with unicode", src: single("=ybegin line=128 size=12 name=Café ünïcode.bin"), check: checkName("Café ünïcode.bin")},
		// yenc.go Part.Name: "It is not sanitized." Sanitizing is the caller's job.
		{name: "name is not sanitized", src: single("=ybegin line=128 size=12 name=../../etc/passwd"), check: checkName("../../etc/passwd")},
		{name: "name excludes the line break", src: single("=ybegin line=128 size=12 name=a.bin"), check: checkName("a.bin")},
		{name: "name excludes the line break (LF only)", src: bytes.ReplaceAll(single("=ybegin line=128 size=12 name=a.bin"), []byte("\r\n"), []byte("\n")), check: checkName("a.bin")},

		// Keys before name may come in any order; line is optional.
		{name: "keys in different order, no line key", src: multi("=ybegin size=100 total=2 part=1 name=a b.bin"), check: func(t *testing.T, p yenc.Part) {
			t.Helper()
			if p.Name != "a b.bin" || p.FileSize != 100 || p.Number != 1 || p.Total != 2 || p.Begin != 0 || p.End != 12 {
				t.Errorf("Part = %+v", p)
			}
		}},
		// yenc.md "Real-world quirks": total= is sometimes missing.
		{name: "total missing gives 0", src: multi("=ybegin part=1 line=128 size=100 name=a.bin"), check: func(t *testing.T, p yenc.Part) {
			t.Helper()
			if p.Total != 0 || p.Number != 1 {
				t.Errorf("Number/Total = %d/%d, want 1/0", p.Number, p.Total)
			}
		}},
		{name: "multi-part offsets", src: article("\r\n",
			[]string{"=ybegin part=3 total=5 line=128 size=3000 name=a.bin", "=ypart begin=2001 end=2012"},
			payload, []string{"=yend size=12 part=3 pcrc32=" + crcHex}), check: func(t *testing.T, p yenc.Part) {
			t.Helper()
			if p.Number != 3 || p.Total != 5 || p.Begin != 2000 || p.End != 2012 || p.Size != 12 || p.FileSize != 3000 {
				t.Errorf("Part = %+v", p)
			}
		}},
	})
}

// dataWithLeadingZeroCRC returns deterministic data whose CRC32 has a zero
// high nibble, so that %x prints fewer than 8 digits.
func dataWithLeadingZeroCRC(t *testing.T) []byte {
	t.Helper()
	for i := range 4096 {
		d := fmt.Appendf(nil, "leading-zero-search-%d", i)
		if crc(d)>>28 == 0 {
			return d
		}
	}
	t.Fatal("no data with a leading-zero CRC found")
	return nil
}

func mixedCase(s string) string {
	b := []byte(s)
	for i := range b {
		if i%2 == 0 && b[i] >= 'a' && b[i] <= 'f' {
			b[i] -= 'a' - 'A'
		}
	}
	return string(b)
}

func TestDecodeCRCFormats(t *testing.T) {
	data := dataWithLeadingZeroCRC(t)
	c := crc(data)
	if len(fmt.Sprintf("%x", c)) == 8 {
		t.Fatal("test data CRC has no leading zero")
	}
	size := len(data)
	single := func(trailer string) []byte {
		return article("\r\n", []string{fmt.Sprintf("=ybegin line=128 size=%d name=a.bin", size)}, data, []string{trailer})
	}
	multi := func(trailer string) []byte {
		return article("\r\n", []string{
			fmt.Sprintf("=ybegin part=1 total=1 line=128 size=%d name=a.bin", size),
			fmt.Sprintf("=ypart begin=1 end=%d", size),
		}, data, []string{trailer})
	}
	okCRC := func(want uint32) func(*testing.T, yenc.Part) {
		return func(t *testing.T, p yenc.Part) {
			t.Helper()
			if !p.HasPartCRC || p.PartCRC != want {
				t.Errorf("PartCRC = %08x (has=%v), want %08x", p.PartCRC, p.HasPartCRC, want)
			}
		}
	}
	runHdrCases(t, []hdrCase{
		// yenc.md "=yend": parse hex case-insensitively and accept values
		// with leading zeros missing.
		{name: "single crc32 uppercase padded", src: single(fmt.Sprintf("=yend size=%d crc32=%08X", size, c)), check: okCRC(c)},
		{name: "single crc32 lowercase padded", src: single(fmt.Sprintf("=yend size=%d crc32=%08x", size, c)), check: okCRC(c)},
		{name: "single crc32 lowercase no leading zeros", src: single(fmt.Sprintf("=yend size=%d crc32=%x", size, c)), check: okCRC(c)},
		{name: "single crc32 uppercase no leading zeros", src: single(fmt.Sprintf("=yend size=%d crc32=%X", size, c)), check: okCRC(c)},
		{name: "pcrc32 lowercase no leading zeros", src: multi(fmt.Sprintf("=yend size=%d part=1 pcrc32=%x", size, c)), check: okCRC(c)},
		{name: "pcrc32 mixed case", src: multi(fmt.Sprintf("=yend size=%d part=1 pcrc32=%s", size, mixedCase(fmt.Sprintf("%08x", c)))), check: okCRC(c)},
		{name: "both pcrc32 and crc32", src: multi(fmt.Sprintf("=yend size=%d part=1 pcrc32=%08X crc32=%x", size, c, c)), check: func(t *testing.T, p yenc.Part) {
			t.Helper()
			okCRC(c)(t, p)
			if !p.HasFileCRC || p.FileCRC != c {
				t.Errorf("FileCRC = %08x (has=%v), want %08x", p.FileCRC, p.HasFileCRC, c)
			}
		}},
		{name: "pcrc32 only has no FileCRC", src: multi(fmt.Sprintf("=yend size=%d part=1 pcrc32=%08X", size, c)), check: func(t *testing.T, p yenc.Part) {
			t.Helper()
			if p.HasFileCRC {
				t.Error("HasFileCRC set without a crc32 key")
			}
		}},
		{name: "yend without any crc", src: single(fmt.Sprintf("=yend size=%d", size)), check: func(t *testing.T, p yenc.Part) {
			t.Helper()
			if p.HasPartCRC {
				t.Error("HasPartCRC set without a crc key")
			}
			if p.CRC != c {
				t.Errorf("CRC = %08x, want %08x (always computed)", p.CRC, c)
			}
		}},
	})
}

func TestDecodeLineEndings(t *testing.T) {
	data := randBytes(31, 700) // several data lines
	crlf := singleArticle("\r\n", "a.bin", data)
	lf := singleArticle("\n", "a.bin", data)

	runHdrCases(t, []hdrCase{
		// yenc.md "Decoding rule": ignore CR and LF; they are not data.
		{name: "CRLF", src: crlf, check: wantData(data)},
		{name: "LF only", src: lf, check: wantData(data)},
		{name: "no newline after =yend (CRLF source)", src: bytes.TrimSuffix(crlf, []byte("\r\n")), check: wantData(data)},
		{name: "no newline after =yend (LF source)", src: bytes.TrimSuffix(lf, []byte("\n")), check: wantData(data)},
	})
}

func TestDecodeEscapes(t *testing.T) {
	payload := []byte("Hello, yEnc!")
	head := []string{"=ybegin line=128 size=12 name=a.bin"}
	tail := []string{fmt.Sprintf("=yend size=12 crc32=%08X", crc(payload))}

	// Every byte escaped, including ones that need no escape (yenc.md
	// "Decoding rule": accept an escape on any byte).
	var escAll bytes.Buffer
	for _, c := range payload {
		escAll.WriteByte('=')
		escAll.WriteByte(c + 42 + 64)
	}
	escAll.WriteString("\r\n")

	// '=' at the end of a line escapes the first byte of the next line
	// (yenc.md "Decoding rule"). Byte 5 (',') is split across the break.
	var split bytes.Buffer
	for _, c := range payload[:5] {
		split.WriteByte(c + 42)
	}
	split.WriteString("=\r\n")
	split.WriteByte(payload[5] + 42 + 64)
	for _, c := range payload[6:] {
		split.WriteByte(c + 42)
	}
	split.WriteString("\r\n")

	// Every third escape is split across a CRLF line break.
	var splitAll bytes.Buffer
	for i, c := range payload {
		splitAll.WriteByte('=')
		if i%3 == 0 {
			splitAll.WriteString("\r\n")
		}
		splitAll.WriteByte(c + 42 + 64)
	}
	splitAll.WriteString("\r\n")

	// Bytes that encode to NUL, LF, CR and '=' (214, 224, 227, 19), and the
	// extremes, so that o+64 wraps around 256 for some escapes.
	critData := []byte{214, 224, 227, 19, 0, 255, 1, 128}
	allBytes := make([]byte, 256)
	for i := range allBytes {
		allBytes[i] = byte(i)
	}

	// Unknown keyword line between two data lines.
	between := randBytes(41, 300)
	lines := bytes.SplitAfter(refEncode(between, 128, "\r\n"), []byte("\r\n"))
	var betweenBody bytes.Buffer
	betweenBody.Write(lines[0])
	betweenBody.WriteString("=yunknown a=b c=d\r\n")
	for _, l := range lines[1:] {
		betweenBody.Write(l)
	}
	betweenSrc := articleRaw("\r\n", []string{"=ybegin line=128 size=300 name=a.bin"}, betweenBody.Bytes(),
		[]string{fmt.Sprintf("=yend size=300 crc32=%08X", crc(between))})

	runHdrCases(t, []hdrCase{
		{name: "escape on every byte", src: articleRaw("\r\n", head, escAll.Bytes(), tail), check: wantData(payload)},
		{name: "equals at end of line escapes next line's first byte", src: articleRaw("\r\n", head, split.Bytes(), tail), check: wantData(payload)},
		{name: "equals at end of several CRLF lines", src: articleRaw("\r\n", head, splitAll.Bytes(), tail), check: wantData(payload)},
		{name: "bytes encoding to NUL LF CR and equals", src: singleArticle("\r\n", "a.bin", critData), check: wantData(critData)},
		{name: "all 256 byte values", src: singleArticle("\r\n", "a.bin", allBytes), check: wantData(allBytes)},
		// yenc.md "Decoding rule": ignore unknown =y... lines.
		{name: "unknown =y line between data lines", src: betweenSrc, check: wantData(between)},
	})
}

func TestDecodeUnknownKeywordLineBeforeData(t *testing.T) {
	payload := []byte("Hello, yEnc!")
	src := articleRaw("\r\n",
		[]string{"=ybegin line=128 size=12 name=a.bin", "=yfoo bar=1"},
		refEncode(payload, lineLen, "\r\n"),
		[]string{fmt.Sprintf("=yend size=12 crc32=%08X", crc(payload))})
	runHdrCases(t, []hdrCase{
		{name: "unknown =y line right after ybegin", src: src, check: wantData(payload)},
	})
}

func TestDecodeDamaged(t *testing.T) {
	payload := randBytes(51, 600)
	c := crc(payload)
	multiHead := []string{"=ybegin part=2 total=5 line=128 size=5000 name=a.bin", "=ypart begin=601 end=1200"}
	singleHead := []string{"=ybegin line=128 size=600 name=a.bin"}

	// dangling is a body that ends in a lone '=' without =yend.
	dangling := append(article("\r\n", singleHead, payload[:100], nil), '=')

	checkSize := func(wantSize int64) func(*testing.T, yenc.Part) {
		return func(t *testing.T, p yenc.Part) {
			t.Helper()
			wantData(payload)(t, p)
			if p.Name != "a.bin" {
				t.Errorf("Name = %q, want a.bin", p.Name)
			}
			if p.Size != wantSize {
				t.Errorf("Size = %d, want %d", p.Size, wantSize)
			}
			if !p.HasPartCRC {
				t.Error("HasPartCRC = false, want true")
			}
		}
	}

	runHdrCases(t, []hdrCase{
		// yenc.md "Validation": decoded length must equal =yend size ...
		{name: "yend size larger than data", src: article("\r\n", singleHead, payload, []string{fmt.Sprintf("=yend size=601 crc32=%08X", c)}), wantErr: yenc.ErrSizeMismatch, check: checkSize(601)},
		{name: "yend size smaller than data", src: article("\r\n", singleHead, payload, []string{fmt.Sprintf("=yend size=599 crc32=%08X", c)}), wantErr: yenc.ErrSizeMismatch, check: checkSize(599)},
		// ... and equal end - begin + 1 for multi-part.
		{name: "multi: yend size ok but range is longer", src: article("\r\n",
			[]string{"=ybegin part=2 total=5 line=128 size=5000 name=a.bin", "=ypart begin=601 end=1300"},
			payload, []string{fmt.Sprintf("=yend size=600 part=2 pcrc32=%08X", c)}), wantErr: yenc.ErrSizeMismatch, check: func(t *testing.T, p yenc.Part) {
			t.Helper()
			wantData(payload)(t, p)
			if p.Begin != 600 || p.End != 1300 {
				t.Errorf("Begin/End = %d/%d, want 600/1300", p.Begin, p.End)
			}
		}},
		{name: "multi: yend size and range agree but data is shorter", src: article("\r\n", multiHead,
			payload[:500], []string{fmt.Sprintf("=yend size=600 part=2 pcrc32=%08X", crc(payload[:500]))}), wantErr: yenc.ErrSizeMismatch, check: wantData(payload[:500])},

		// ... and the CRC32 of the decoded bytes equals pcrc32 (crc32 for
		// single-part).
		{name: "single: wrong crc32", src: article("\r\n", singleHead, payload, []string{fmt.Sprintf("=yend size=600 crc32=%08X", c^1)}), wantErr: yenc.ErrCRCMismatch, check: checkSize(600)},
		{name: "multi: wrong pcrc32", src: article("\r\n", multiHead, payload, []string{fmt.Sprintf("=yend size=600 part=2 pcrc32=%08X", c^0x80000000)}), wantErr: yenc.ErrCRCMismatch, check: checkSize(600)},
		{name: "multi: wrong pcrc32 is not rescued by crc32", src: article("\r\n", multiHead, payload, []string{fmt.Sprintf("=yend size=600 part=2 pcrc32=%08X crc32=%08X", c^1, c)}), wantErr: yenc.ErrCRCMismatch, check: wantData(payload)},
		{name: "single: one flipped data byte", src: func() []byte {
			bad := bytes.Clone(payload)
			bad[300] ^= 0x55
			return article("\r\n", singleHead, bad, []string{fmt.Sprintf("=yend size=600 crc32=%08X", c)})
		}(), wantErr: yenc.ErrCRCMismatch, check: func(t *testing.T, p yenc.Part) {
			t.Helper()
			if len(p.Data) != 600 {
				t.Fatalf("len(Data) = %d, want 600", len(p.Data))
			}
			if p.CRC == c || p.CRC != crc(p.Data) {
				t.Errorf("CRC = %08x, want the CRC of the damaged data, not %08x", p.CRC, c)
			}
		}},

		// yenc.md "Validation": a missing =yend means the article was
		// truncated; the bytes decoded so far are still returned.
		{name: "truncated: no yend", src: article("\r\n", multiHead, payload, nil), wantErr: yenc.ErrTruncated, check: func(t *testing.T, p yenc.Part) {
			t.Helper()
			wantData(payload)(t, p)
			if p.HasPartCRC || p.HasFileCRC || p.Size != 0 {
				t.Errorf("trailer fields set without =yend: %+v", p)
			}
			if p.Number != 2 || p.Begin != 600 || p.End != 1200 || p.FileSize != 5000 {
				t.Errorf("header fields lost: %+v", p)
			}
		}},
		{name: "truncated: single-part, no yend", src: article("\r\n", singleHead, payload, nil), wantErr: yenc.ErrTruncated, check: wantData(payload)},
		{name: "truncated: no yend, no final newline", src: bytes.TrimSuffix(article("\r\n", singleHead, payload, nil), []byte("\r\n")), wantErr: yenc.ErrTruncated, check: wantData(payload)},
		{name: "truncated: header only", src: article("\r\n", singleHead, nil, nil), wantErr: yenc.ErrTruncated, check: func(t *testing.T, p yenc.Part) {
			t.Helper()
			if len(p.Data) != 0 {
				t.Errorf("len(Data) = %d, want 0", len(p.Data))
			}
		}},
		// yenc.md "Decoding rule": a dangling '=' must not crash the decoder.
		{name: "truncated: dangling escape at end of input", src: dangling, wantErr: yenc.ErrTruncated},
	})
}

// Decode must never panic and must keep its documented invariants on
// arbitrary input.
func FuzzDecode(f *testing.F) {
	files, err := filepath.Glob(filepath.Join("testdata", "*.yenc"))
	if err != nil {
		f.Fatal(err)
	}
	for _, name := range files {
		b := readTestdata(f, filepath.Base(name))
		f.Add(b, len(b))
		f.Add(b, 10)
		f.Add(b[:len(b)/2], len(b))
	}
	f.Add([]byte("=ybegin size=5 name=\r\n=yend size=5\r\n"), 100)
	f.Add([]byte("=ybegin part=1 size=5 name=x\r\n=ypart begin=1 end=5\r\n=\r\n"), 100)
	f.Add([]byte("=ybegin size=99999999999999999999 name=x\r\n"), 100)
	f.Add([]byte("=ybegin size=5 name=x\r\n=="), 100)
	f.Fuzz(func(t *testing.T, src []byte, dstLen int) {
		if dstLen < 0 || dstLen > 1<<20 {
			t.Skip()
		}
		dst := make([]byte, dstLen)
		p, err := yenc.Decode(dst, src)
		checkInvariants(t, dst, p, err)
	})
}

// checkInvariants verifies the documented guarantees of Decode on any input.
func checkInvariants(t *testing.T, dst []byte, p yenc.Part, err error) {
	t.Helper()
	if err == nil || errors.Is(err, yenc.ErrTruncated) || errors.Is(err, yenc.ErrSizeMismatch) || errors.Is(err, yenc.ErrCRCMismatch) {
		if len(p.Data) > len(dst) {
			t.Fatalf("len(Data) = %d exceeds dst %d", len(p.Data), len(dst))
		}
		if p.CRC != crc(p.Data) {
			t.Fatalf("CRC = %08x, want %08x", p.CRC, crc(p.Data))
		}
		return
	}
	if errors.Is(err, yenc.ErrNoHeader) || errors.Is(err, yenc.ErrInvalidHeader) || errors.Is(err, yenc.ErrShortBuffer) {
		if !reflect.DeepEqual(p, yenc.Part{}) {
			t.Fatalf("err = %v but Part is not zero: %+v", err, p)
		}
	}
}

// TestDecodeGarbage runs the fuzz invariants on random input built from
// yEnc-looking fragments, so that plain `go test` covers them.
func TestDecodeGarbage(t *testing.T) {
	frags := []string{"=ybegin ", "=ypart ", "=yend ", "size=", "part=", "begin=", "end=", "name=", "crc32=", "pcrc32=", "=", "==", "\r\n", "\n", " ", "-1", "0", "99999999999999999999", "12", "\x00", "=y"}
	r := rand.New(rand.NewPCG(99, 100))
	for range 500 {
		var b bytes.Buffer
		for range r.IntN(20) {
			if r.IntN(3) == 0 {
				b.Write(randBytes(r.Uint64(), r.IntN(40)))
			} else {
				b.WriteString(frags[r.IntN(len(frags))])
			}
		}
		dst := make([]byte, r.IntN(64))
		p, err := yenc.Decode(dst, b.Bytes())
		checkInvariants(t, dst, p, err)
	}
}

// yenc.md "Performance": no allocation per byte or per line. A 750 KB
// article has about 6000 lines, so any per-line allocation shows up clearly.
// The bound is 2 allocations per Decode call: the Name string may allocate
// once, plus one slack for an incidental allocation. It must not grow with
// the article size.
func TestDecodeAllocations(t *testing.T) {
	data := randBytes(61, 750*1024)
	src := multiArticle("\r\n", "bigfile.part01.rar", int64(40*len(data)), 3, 40, int64(2*len(data)), data)
	dst := make([]byte, len(data))

	p, err := yenc.Decode(dst, src)
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if !bytes.Equal(p.Data, data) {
		t.Fatal("Decode produced wrong data")
	}

	var runErr error
	allocs := testing.AllocsPerRun(20, func() {
		_, runErr = yenc.Decode(dst, src)
	})
	if runErr != nil {
		t.Fatalf("Decode: %v", runErr)
	}
	if allocs > 2 {
		t.Fatalf("Decode allocated %.0f times per run, want <= 2", allocs)
	}
}

// BenchmarkDecode measures decoding of a realistic 750 KB article into a
// reused buffer. yenc.md "Performance" targets well above 1 GB/s on one
// core; the benchmark reports MB/s and allocations but asserts nothing.
func BenchmarkDecode(b *testing.B) {
	data := randBytes(71, 750*1024)
	src := multiArticle("\r\n", "bigfile.part01.rar", int64(40*len(data)), 3, 40, int64(2*len(data)), data)
	dst := make([]byte, len(data))

	if _, err := yenc.Decode(dst, src); err != nil {
		b.Fatalf("Decode: %v", err)
	}
	b.SetBytes(int64(len(src)))
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if _, err := yenc.Decode(dst, src); err != nil {
			b.Fatal(err)
		}
	}
}
