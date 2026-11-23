package yenc_test

import (
	"bytes"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"downstream/internal/yenc"
)

const awkwardName = "My File = v2 (final).bin"

// encoded is an Encode output split into its parts.
type encoded struct {
	begin, ypart, yend string // keyword lines without the line break; "" if absent
	data               [][]byte
}

// splitEncoded splits an article body into keyword lines and data lines. A
// trailing CR is trimmed from every line, so CRLF and LF output both work.
func splitEncoded(t *testing.T, out []byte) encoded {
	t.Helper()
	var e encoded
	if len(out) == 0 {
		t.Fatal("Encode wrote nothing")
	}
	if out[len(out)-1] != '\n' {
		t.Error("output does not end with a line break")
	}
	for _, raw := range bytes.Split(bytes.TrimSuffix(out, []byte("\n")), []byte("\n")) {
		line := bytes.TrimSuffix(raw, []byte("\r"))
		switch {
		case bytes.HasPrefix(line, []byte("=ybegin ")):
			if e.begin != "" {
				t.Fatal("more than one =ybegin line")
			}
			e.begin = string(line)
		case bytes.HasPrefix(line, []byte("=ypart ")):
			e.ypart = string(line)
		case bytes.HasPrefix(line, []byte("=yend ")):
			e.yend = string(line)
		case bytes.HasPrefix(line, []byte("=y")):
			t.Fatalf("unexpected keyword line %q", line)
		default:
			e.data = append(e.data, line)
		}
	}
	return e
}

// keyValues parses "=kw k1=v1 k2=v2 ... [name=rest of line]".
func keyValues(line string) (kv map[string]string, name string, hasName bool) {
	_, rest, _ := strings.Cut(line, " ")
	if i := strings.Index(" "+rest, " name="); i >= 0 {
		name = (" " + rest)[i+len(" name="):]
		hasName = true
		rest = (" " + rest)[:i]
	}
	kv = map[string]string{}
	for _, f := range strings.Fields(rest) {
		k, v, _ := strings.Cut(f, "=")
		kv[k] = v
	}
	return kv, name, hasName
}

func wantKV(t *testing.T, where string, kv map[string]string, key string, want int64) {
	t.Helper()
	s, ok := kv[key]
	if !ok {
		t.Errorf("%s: missing %s=", where, key)
		return
	}
	got, err := strconv.ParseInt(s, 10, 64)
	if err != nil || got != want {
		t.Errorf("%s: %s=%q, want %d", where, key, s, want)
	}
}

func wantNoKey(t *testing.T, where string, kv map[string]string, key string) {
	t.Helper()
	if v, ok := kv[key]; ok {
		t.Errorf("%s: unexpected %s=%s", where, key, v)
	}
}

func wantHexKV(t *testing.T, where string, kv map[string]string, key string, want uint32) {
	t.Helper()
	s, ok := kv[key]
	if !ok {
		t.Errorf("%s: missing %s=", where, key)
		return
	}
	got, err := strconv.ParseUint(s, 16, 32)
	if err != nil || uint32(got) != want {
		t.Errorf("%s: %s=%q, want %08x", where, key, s, want)
	}
}

// checkEncodedStructure validates the keyword lines of one Encode output.
func checkEncodedStructure(t *testing.T, e encoded, name string, fileSize int64, number, total int, begin int64, data []byte, width int) {
	t.Helper()
	if e.begin == "" || e.yend == "" {
		t.Fatalf("missing =ybegin or =yend: %+v", e)
	}

	// yenc.md "=ybegin": size is the whole file; name is last and runs to
	// the end of the line; part and total only in multi-part posts.
	kv, gotName, hasName := keyValues(e.begin)
	if !hasName || gotName != name {
		t.Errorf("=ybegin name = %q (present=%v), want %q", gotName, hasName, name)
	}
	if !strings.HasSuffix(e.begin, " name="+name) {
		t.Errorf("name is not the last key of %q", e.begin)
	}
	wantKV(t, "=ybegin", kv, "size", fileSize)
	wantKV(t, "=ybegin", kv, "line", int64(width))

	ykv, _, _ := keyValues(e.yend)
	wantKV(t, "=yend", ykv, "size", int64(len(data)))

	if total == 0 {
		// Encode doc: single-part has no part= key, no =ypart line, and
		// =yend carries crc32.
		wantNoKey(t, "=ybegin", kv, "part")
		wantNoKey(t, "=ybegin", kv, "total")
		if e.ypart != "" {
			t.Errorf("single-part output has a =ypart line %q", e.ypart)
		}
		wantHexKV(t, "=yend", ykv, "crc32", crc(data))
		wantNoKey(t, "=yend", ykv, "pcrc32")
		return
	}

	wantKV(t, "=ybegin", kv, "part", int64(number))
	wantKV(t, "=ybegin", kv, "total", int64(total))
	if e.ypart == "" {
		t.Fatal("multi-part output has no =ypart line")
	}
	// yenc.md "=ypart": begin and end are 1-based and inclusive.
	pkv, _, _ := keyValues(e.ypart)
	wantKV(t, "=ypart", pkv, "begin", begin+1)
	wantKV(t, "=ypart", pkv, "end", begin+int64(len(data)))
	wantHexKV(t, "=yend", ykv, "pcrc32", crc(data))
}

// checkDataLines validates the encoding rules for every data line
// (yenc.md "Encoding rule" and the Encode doc comment).
func checkDataLines(t *testing.T, lines [][]byte, width int) {
	t.Helper()
	for i, line := range lines {
		if len(line) == 0 {
			t.Errorf("line %d: empty data line", i)
			continue
		}
		last := i == len(lines)-1

		// Walk the line as tokens: either one raw byte or "=" plus one byte.
		type token struct {
			b       byte
			escaped bool
		}
		var toks []token
		for j := 0; j < len(line); j++ {
			if line[j] == '=' {
				if j+1 >= len(line) {
					t.Errorf("line %d: '=' at end of line (escape split across lines)", i)
					break
				}
				toks = append(toks, token{line[j+1], true})
				j++
				continue
			}
			toks = append(toks, token{line[j], false})
		}

		for _, tk := range toks {
			// Critical characters must never appear unescaped. '=' cannot be
			// seen unescaped by construction; LF cannot occur after the split.
			if !tk.escaped && (tk.b == 0x00 || tk.b == '\r' || tk.b == '\n' || tk.b == '=') {
				t.Errorf("line %d: unescaped critical byte %#02x", i, tk.b)
			}
		}
		// TAB/SPACE at the start or end of a line and '.' at the start of a
		// line must be escaped.
		first, end := toks[0], toks[len(toks)-1]
		if !first.escaped && (first.b == '.' || first.b == ' ' || first.b == '\t') {
			t.Errorf("line %d: starts with unescaped %q", i, first.b)
		}
		if !end.escaped && (end.b == ' ' || end.b == '\t') {
			t.Errorf("line %d: ends with unescaped %q", i, end.b)
		}
		// Encode doc: lines hold lineLen encoded characters; an escape may
		// push one line a byte over. Only the last line may be shorter.
		if len(line) > width+1 {
			t.Errorf("line %d: %d bytes, want at most %d", i, len(line), width+1)
		}
		if !last && len(line) < width {
			t.Errorf("line %d: %d bytes, want at least %d on a non-final line", i, len(line), width)
		}
	}
}

// specialByte returns the input byte whose encoded form is o.
func specialByte(o byte) byte { return o - 42 }

type dataGen struct {
	name string
	gen  func(n int) []byte
}

func repeated(b byte) func(int) []byte {
	return func(n int) []byte { return bytes.Repeat([]byte{b}, n) }
}

func dataGens() []dataGen {
	return []dataGen{
		{"random", func(n int) []byte { return randBytes(uint64(n)+1, n) }},
		{"sequence 0..255", func(n int) []byte {
			b := make([]byte, n)
			for i := range b {
				b[i] = byte(i)
			}
			return b
		}},
		{"all NUL after encoding", repeated(specialByte(0x00))},
		{"all LF after encoding", repeated(specialByte('\n'))},
		{"all CR after encoding", repeated(specialByte('\r'))},
		{"all '=' after encoding", repeated(specialByte('='))},
		{"all TAB after encoding", repeated(specialByte('\t'))},
		{"all SPACE after encoding", repeated(specialByte(' '))},
		{"all '.' after encoding", repeated(specialByte('.'))},
		{"zeros", repeated(0)},
		{"0xFF", repeated(0xFF)},
	}
}

func TestEncodeRoundTripSinglePart(t *testing.T) {
	for _, width := range []int{128, 256} {
		for _, g := range dataGens() {
			for _, n := range []int{1, 2, 127, 128, 129, 255, 256, 257, 1000, 50000} {
				t.Run(fmt.Sprintf("line=%d/%s/n=%d", width, g.name, n), func(t *testing.T) {
					data := g.gen(n)
					var buf bytes.Buffer
					if err := yenc.Encode(&buf, awkwardName, int64(len(data)), 1, 0, 0, data, width); err != nil {
						t.Fatalf("Encode: %v", err)
					}
					e := splitEncoded(t, buf.Bytes())
					checkEncodedStructure(t, e, awkwardName, int64(len(data)), 1, 0, 0, data, width)
					checkDataLines(t, e.data, width)

					p, err := yenc.Decode(make([]byte, len(data)), buf.Bytes())
					if err != nil {
						t.Fatalf("Decode(Encode(x)): %v", err)
					}
					if !bytes.Equal(p.Data, data) {
						t.Fatal("round trip changed the data")
					}
					if p.Name != awkwardName || p.FileSize != int64(len(data)) || p.Number != 1 || p.Begin != 0 || p.End != int64(len(data)) {
						t.Errorf("Part header = %+v", p)
					}
					if !p.HasPartCRC || p.PartCRC != crc(data) {
						t.Errorf("PartCRC = %08x (has=%v), want %08x", p.PartCRC, p.HasPartCRC, crc(data))
					}
				})
			}
		}
	}
}

func TestEncodeRoundTripMultiPart(t *testing.T) {
	cases := []struct {
		name     string
		fileSize int
		partSize int
	}{
		{"3 parts, last shorter", 10001, 4000},
		{"parts of 128 bytes", 1000, 128},
		{"parts of 1 byte", 20, 1},
		{"single part with total=1", 700, 700},
		{"parts of 750000", 2300000, 750000},
	}
	for _, width := range []int{128, 256} {
		for _, tc := range cases {
			t.Run(fmt.Sprintf("line=%d/%s", width, tc.name), func(t *testing.T) {
				file := randBytes(uint64(tc.fileSize), tc.fileSize)
				total := (tc.fileSize + tc.partSize - 1) / tc.partSize
				out := make([]byte, tc.fileSize)
				for i := range total {
					begin := i * tc.partSize
					end := min(begin+tc.partSize, tc.fileSize)
					chunk := file[begin:end]

					var buf bytes.Buffer
					if err := yenc.Encode(&buf, awkwardName, int64(tc.fileSize), i+1, total, int64(begin), chunk, width); err != nil {
						t.Fatalf("part %d: Encode: %v", i+1, err)
					}
					e := splitEncoded(t, buf.Bytes())
					checkEncodedStructure(t, e, awkwardName, int64(tc.fileSize), i+1, total, int64(begin), chunk, width)
					checkDataLines(t, e.data, width)

					p, err := yenc.Decode(make([]byte, len(chunk)), buf.Bytes())
					if err != nil {
						t.Fatalf("part %d: Decode: %v", i+1, err)
					}
					if p.Number != i+1 || p.Total != total || p.Begin != int64(begin) || p.End != int64(end) || p.Size != int64(len(chunk)) || p.FileSize != int64(tc.fileSize) {
						t.Errorf("part %d: Part header = %+v", i+1, p)
					}
					if !p.HasPartCRC || p.PartCRC != crc(chunk) {
						t.Errorf("part %d: PartCRC = %08x (has=%v), want %08x", i+1, p.PartCRC, p.HasPartCRC, crc(chunk))
					}
					copy(out[p.Begin:], p.Data)
				}
				if !bytes.Equal(out, file) {
					t.Fatal("reassembled file differs from the original")
				}
			})
		}
	}
}

// Offsets and sizes beyond 32 bits must survive Encode and Decode.
func TestEncodeLargeOffsets(t *testing.T) {
	data := randBytes(101, 500)
	const fileSize = int64(5) << 30
	begin := int64(4)<<30 + 12345
	var buf bytes.Buffer
	if err := yenc.Encode(&buf, "huge.bin", fileSize, 9000, 10000, begin, data, 128); err != nil {
		t.Fatalf("Encode: %v", err)
	}
	e := splitEncoded(t, buf.Bytes())
	checkEncodedStructure(t, e, "huge.bin", fileSize, 9000, 10000, begin, data, 128)
	p, err := yenc.Decode(make([]byte, len(data)), buf.Bytes())
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if p.FileSize != fileSize || p.Begin != begin || p.End != begin+int64(len(data)) || !bytes.Equal(p.Data, data) {
		t.Errorf("Part = %+v", p)
	}
}

// Encode with the parameters of every "ok" reference vector must decode to
// the same bytes. The output is not required to be byte-identical to the
// fixture, because encoders may differ in which optional bytes they escape.
func TestEncodeMatchesVectorParams(t *testing.T) {
	full := readTestdata(t, "multipart_full.bin")
	for _, v := range loadVectors(t) {
		if v.Expect != "ok" {
			continue
		}
		t.Run(v.File, func(t *testing.T) {
			var data []byte
			begin := int64(0)
			if v.Part != 0 {
				begin = v.Begin - 1
				data = full[begin:v.End]
			} else {
				data = refDecode(readTestdata(t, v.File))
			}
			if len(data) != v.DecodedLen {
				t.Fatalf("fixture data length %d, want %d", len(data), v.DecodedLen)
			}
			if got := hex32(t, v.CRC32); crc(data) != got {
				t.Fatalf("fixture data crc %08x, want %08x", crc(data), got)
			}

			var buf bytes.Buffer
			if err := yenc.Encode(&buf, v.Name, v.FileSize, v.Part, v.Total, begin, data, lineLen); err != nil {
				t.Fatalf("Encode: %v", err)
			}
			e := splitEncoded(t, buf.Bytes())
			checkEncodedStructure(t, e, v.Name, v.FileSize, v.Part, v.Total, begin, data, lineLen)
			checkDataLines(t, e.data, lineLen)

			p, err := yenc.Decode(make([]byte, len(data)), buf.Bytes())
			if err != nil {
				t.Fatalf("Decode: %v", err)
			}
			if !bytes.Equal(p.Data, data) {
				t.Fatal("decoded data differs from the fixture's original bytes")
			}
			if p.Name != v.Name || p.FileSize != v.FileSize {
				t.Errorf("Name/FileSize = %q/%d, want %q/%d", p.Name, p.FileSize, v.Name, v.FileSize)
			}
		})
	}
}

// The output of Encode must also be decodable by the independent reference
// decoder, so a bug in Decode cannot hide a bug in Encode.
func TestEncodeDecodableByReferenceDecoder(t *testing.T) {
	for _, g := range dataGens() {
		t.Run(g.name, func(t *testing.T) {
			data := g.gen(3000)
			var buf bytes.Buffer
			if err := yenc.Encode(&buf, "a.bin", int64(len(data)), 1, 0, 0, data, 128); err != nil {
				t.Fatalf("Encode: %v", err)
			}
			if got := refDecode(buf.Bytes()); !bytes.Equal(got, data) {
				t.Fatal("reference decoder does not reproduce the data")
			}
		})
	}
}

type failWriter struct{ err error }

func (w failWriter) Write([]byte) (int, error) { return 0, w.err }

// io.Writer errors are returned to the caller (wrapped errors are fine).
func TestEncodeReturnsWriterError(t *testing.T) {
	boom := errors.New("disk full")
	err := yenc.Encode(failWriter{boom}, "a.bin", 100, 1, 0, 0, randBytes(1, 100), 128)
	if !errors.Is(err, boom) {
		t.Fatalf("Encode error = %v, want errors.Is %v", err, boom)
	}
}
