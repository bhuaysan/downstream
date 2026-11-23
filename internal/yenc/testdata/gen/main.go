//go:build ignore

// Command gen writes yEnc reference fixtures into internal/yenc/testdata.
//
// It implements the encoding rule from docs/specs/yenc.md on its own, without
// importing the downstream packages, so the fixtures are independent of
// yenc.Encode and of yenc.Decode. Run from the repository root:
//
//	go run ./internal/yenc/testdata/gen/main.go
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"math/rand"
	"os"
	"path/filepath"
)

const (
	outDir  = "internal/yenc/testdata"
	lineLen = 128
	sample  = "sample.bin"
)

// vector is one entry of vectors.json. Numeric header fields are 0 when the
// header has no such key (single-part posts have no part, total, begin, end).
type vector struct {
	File          string `json:"file"`
	DecodedSHA256 string `json:"decoded_sha256"`
	DecodedLen    int    `json:"decoded_len"`
	Name          string `json:"name"`
	FileSize      int    `json:"file_size"`
	Part          int    `json:"part"`
	Total         int    `json:"total"`
	Begin         int    `json:"begin"`
	End           int    `json:"end"`
	CRC32         string `json:"crc32"`
	HeaderSize    int    `json:"header_size"`
	HeaderCRC32   string `json:"header_crc32"`
	Expect        string `json:"expect"`
}

// token is one encoded unit of a data line. o is the value before escaping,
// or 0 for synthetic tokens that must never be escaped again.
type token struct {
	o   byte
	enc []byte
}

func critical(o byte) bool {
	return o == 0x00 || o == 0x0A || o == 0x0D || o == 0x3D
}

// encodeBody yEnc-encodes data into lines of at most lineLen columns, each
// terminated by eol. extra escapes some non-critical bytes too, but only when
// the escape character itself is not critical. splitEsc puts the '='
// of an escape at the end of a line and its escaped byte at the start of the
// next line (broken encoders, yenc.md "Decoding rule").
func encodeBody(data []byte, extra, splitEsc bool, eol string) []byte {
	var lines [][]token
	var cur []token
	width := 0
	for i, b := range data {
		o := b + 42
		esc := critical(o)
		if extra && !esc && i%7 == 3 && o+64 != 'y' && !critical(o+64) {
			esc = true
		}
		if !esc {
			if width+1 > lineLen {
				lines = append(lines, cur)
				cur, width = nil, 0
			}
			cur = append(cur, token{o: o, enc: []byte{o}})
			width++
			continue
		}
		if width+2 > lineLen {
			if splitEsc && width == lineLen-1 {
				cur = append(cur, token{enc: []byte{'='}})
				lines = append(lines, cur)
				cur = []token{{enc: []byte{o + 64}}}
				width = 1
				continue
			}
			lines = append(lines, cur)
			cur, width = nil, 0
		}
		cur = append(cur, token{o: o, enc: []byte{'=', o + 64}})
		width += 2
	}
	if len(cur) > 0 {
		lines = append(lines, cur)
	}

	var out bytes.Buffer
	for _, line := range lines {
		// TAB, SPACE and '.' at the start of a line, and TAB and SPACE at the
		// end, must be escaped (yenc.md "Encoding rule", step 3).
		if f := &line[0]; f.o != 0 && len(f.enc) == 1 && (f.o == 9 || f.o == 32 || f.o == '.') {
			f.enc = []byte{'=', f.o + 64}
		}
		if l := &line[len(line)-1]; l.o != 0 && len(l.enc) == 1 && (l.o == 9 || l.o == 32) {
			l.enc = []byte{'=', l.o + 64}
		}
		for _, t := range line {
			out.Write(t.enc)
		}
		out.WriteString(eol)
	}
	return out.Bytes()
}

// decodeData is an independent yEnc body decoder used only to verify the
// generated files. Lines end in LF, with an optional preceding CR. Keyword
// lines are skipped, and an '=' at the end of a line escapes the first byte
// of the next line.
func decodeData(src []byte) []byte {
	var out []byte
	esc := false
	for _, line := range bytes.Split(src, []byte("\n")) {
		line = bytes.TrimSuffix(line, []byte("\r"))
		if bytes.HasPrefix(line, []byte("=y")) {
			continue
		}
		for _, c := range line {
			switch {
			case esc:
				out = append(out, c-64-42)
				esc = false
			case c == '=':
				esc = true
			default:
				out = append(out, c-42)
			}
		}
	}
	return out
}

func randomBytes(seed int64, n int) []byte {
	r := rand.New(rand.NewSource(seed))
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(r.Intn(256))
	}
	return b
}

type singleOpts struct {
	extra    bool   // escape some non-critical bytes
	splitEsc bool   // escape at line end, byte at next line start
	keyword  string // extra =y keyword line after =ybegin
	yendSize int    // =yend size override (0 means real length)
	lowerCRC bool   // lowercase hex without leading zeros
	lfOnly   bool   // LF line endings instead of CRLF
}

func singleArticle(name string, data []byte, o singleOpts) []byte {
	eol := "\r\n"
	if o.lfOnly {
		eol = "\n"
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "=ybegin line=%d size=%d name=%s%s", lineLen, len(data), name, eol)
	if o.keyword != "" {
		b.WriteString(o.keyword + eol)
	}
	b.Write(encodeBody(data, o.extra, o.splitEsc, eol))
	size := len(data)
	if o.yendSize != 0 {
		size = o.yendSize
	}
	crc := crc32.ChecksumIEEE(data)
	if o.lowerCRC {
		fmt.Fprintf(&b, "=yend size=%d crc32=%x%s", size, crc, eol)
	} else {
		fmt.Fprintf(&b, "=yend size=%d crc32=%08X%s", size, crc, eol)
	}
	return b.Bytes()
}

func partArticle(name string, part, total, fileSize, begin, end int, data []byte, pcrc uint32, fileCRC *uint32) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, "=ybegin part=%d total=%d line=%d size=%d name=%s\r\n", part, total, lineLen, fileSize, name)
	fmt.Fprintf(&b, "=ypart begin=%d end=%d\r\n", begin, end)
	b.Write(encodeBody(data, false, false, "\r\n"))
	fmt.Fprintf(&b, "=yend size=%d part=%d pcrc32=%08X", len(data), part, pcrc)
	if fileCRC != nil {
		fmt.Fprintf(&b, " crc32=%08X", *fileCRC)
	}
	b.WriteString("\r\n")
	return b.Bytes()
}

func must(ok bool, msg string) {
	if !ok {
		fmt.Fprintln(os.Stderr, "gen: self-check failed:", msg)
		os.Exit(1)
	}
}

var vecs []vector

// add writes content as file and records a vector. For yEnc files it decodes
// content with decodeData and checks the result against source: equal for
// every case except truncated, where it must be a prefix.
func add(file string, content, source []byte, v vector) {
	must(os.WriteFile(filepath.Join(outDir, file), content, 0o644) == nil, "write "+file)
	v.File = file
	var decoded []byte
	if v.Expect != "no_header" {
		decoded = decodeData(content)
		if v.Expect == "truncated" {
			must(bytes.HasPrefix(source, decoded), file+": truncated output is not a prefix")
		} else {
			must(bytes.Equal(decoded, source), file+": decoded data differs from source")
		}
		v.CRC32 = fmt.Sprintf("%08x", crc32.ChecksumIEEE(decoded))
		sum := sha256.Sum256(decoded)
		v.DecodedSHA256 = hex.EncodeToString(sum[:])
		v.DecodedLen = len(decoded)
	}
	vecs = append(vecs, v)
}

func main() {
	pattern := make([]byte, 0, 1024)
	for i := 0; i < 4; i++ {
		for b := 0; b < 256; b++ {
			pattern = append(pattern, byte(b))
		}
	}

	// 1. single_part.yenc: every byte value, so every escape is exercised.
	const patternName = "pattern.bin"
	add("single_part.yenc", singleArticle(patternName, pattern, singleOpts{}), pattern,
		vector{Name: patternName, FileSize: len(pattern), CRC32: "", HeaderSize: len(pattern), HeaderCRC32: fmt.Sprintf("%08x", crc32.ChecksumIEEE(pattern)), Expect: "ok"})

	// 2. Multi-part: 3000 bytes split 1200/1200/600.
	full := randomBytes(42, 3000)
	must(os.WriteFile(filepath.Join(outDir, "multipart_full.bin"), full, 0o644) == nil, "write multipart_full.bin")
	ranges := [][2]int{{0, 1200}, {1200, 2400}, {2400, 3000}}
	var part1 []byte
	var part1Data []byte
	for i, r := range ranges {
		data := full[r[0]:r[1]]
		var fileCRC *uint32
		if i == 2 {
			c := crc32.ChecksumIEEE(full)
			fileCRC = &c
		}
		pcrc := crc32.ChecksumIEEE(data)
		art := partArticle(sample, i+1, 3, len(full), r[0]+1, r[1], data, pcrc, fileCRC)
		file := fmt.Sprintf("multipart_part%d.yenc", i+1)
		add(file, art, data, vector{
			Name: sample, FileSize: len(full), Part: i + 1, Total: 3,
			Begin: r[0] + 1, End: r[1], HeaderSize: len(data),
			HeaderCRC32: fmt.Sprintf("%08x", pcrc), Expect: "ok",
		})
		if i == 0 {
			part1, part1Data = art, data
		}
	}

	// 3. Name with spaces and '=' (name runs to end of line).
	const spacedName = "My File = v2 (final).bin"
	spaced := randomBytes(7, 300)
	add("name_with_spaces.yenc", singleArticle(spacedName, spaced, singleOpts{}), spaced,
		vector{Name: spacedName, FileSize: len(spaced), HeaderSize: len(spaced),
			HeaderCRC32: fmt.Sprintf("%08x", crc32.ChecksumIEEE(spaced)), Expect: "ok"})

	// 4. CRC mismatch: part 1 with a wrong pcrc32.
	wrongCRC := crc32.ChecksumIEEE(part1Data) ^ 0x1
	crcBad := partArticle(sample, 1, 3, len(full), 1, 1200, part1Data, wrongCRC, nil)
	add("crc_mismatch.yenc", crcBad, part1Data, vector{
		Name: sample, FileSize: len(full), Part: 1, Total: 3, Begin: 1, End: 1200,
		HeaderSize: len(part1Data), HeaderCRC32: fmt.Sprintf("%08x", wrongCRC), Expect: "crc_mismatch",
	})

	// 5. Size mismatch: =yend size one larger than the real length.
	add("size_mismatch.yenc", singleArticle(patternName, pattern, singleOpts{yendSize: len(pattern) + 1}), pattern,
		vector{Name: patternName, FileSize: len(pattern), HeaderSize: len(pattern) + 1,
			HeaderCRC32: fmt.Sprintf("%08x", crc32.ChecksumIEEE(pattern)), Expect: "size_mismatch"})

	// 6. Truncated: part 1 without the last data line and without =yend.
	lines := bytes.Split(part1, []byte("\r\n"))
	n := len(lines)
	must(bytes.HasPrefix(lines[n-2], []byte("=yend")), "part1 has no =yend line")
	truncated := append(bytes.Join(lines[:n-3], []byte("\r\n")), '\r', '\n')
	add("truncated.yenc", truncated, part1Data, vector{
		Name: sample, FileSize: len(full), Part: 1, Total: 3, Begin: 1, End: 1200,
		Expect: "truncated",
	})

	// 7. Lowercase CRC without leading zeros: pick data whose CRC has a zero top nibble.
	var lowData []byte
	for seed := int64(1); seed < 10000; seed++ {
		d := randomBytes(seed, 512)
		if crc32.ChecksumIEEE(d) < 0x10000000 {
			lowData = d
			break
		}
	}
	must(lowData != nil, "no seed with a leading-zero crc")
	lowCRC := crc32.ChecksumIEEE(lowData)
	add("lowercase_crc_no_leading_zero.yenc", singleArticle("lowercase.bin", lowData, singleOpts{lowerCRC: true}), lowData,
		vector{Name: "lowercase.bin", FileSize: len(lowData), HeaderSize: len(lowData),
			HeaderCRC32: fmt.Sprintf("%x", lowCRC), Expect: "ok"})

	// 8. '=' as the last character of a line, escaped byte at the start of the next.
	var splitData []byte
	for seed := int64(1); seed < 10000; seed++ {
		d := randomBytes(seed, 600)
		if bytes.Contains(encodeBody(d, false, true, "\r\n"), []byte("=\r\n")) {
			splitData = d
			break
		}
	}
	must(splitData != nil, "no seed that splits an escape at a line end")
	add("escape_at_line_end.yenc", singleArticle("split.bin", splitData, singleOpts{splitEsc: true}), splitData,
		vector{Name: "split.bin", FileSize: len(splitData), HeaderSize: len(splitData),
			HeaderCRC32: fmt.Sprintf("%08x", crc32.ChecksumIEEE(splitData)), Expect: "ok"})

	// 8b. Same as 8 with LF-only line endings.
	var splitLFData []byte
	for seed := int64(1); seed < 10000; seed++ {
		d := randomBytes(seed, 600)
		if bytes.Contains(encodeBody(d, false, true, "\n"), []byte("=\n")) {
			splitLFData = d
			break
		}
	}
	must(splitLFData != nil, "no seed that splits an escape at an LF line end")
	add("escape_at_line_end_lf.yenc", singleArticle("split.bin", splitLFData, singleOpts{splitEsc: true, lfOnly: true}), splitLFData,
		vector{Name: "split.bin", FileSize: len(splitLFData), HeaderSize: len(splitLFData),
			HeaderCRC32: fmt.Sprintf("%08x", crc32.ChecksumIEEE(splitLFData)), Expect: "ok"})

	// 9. Unknown =y keyword line between =ybegin and the data.
	kw := randomBytes(9, 300)
	add("unknown_keyword_line.yenc", singleArticle("keyword.bin", kw, singleOpts{keyword: "=yfoo bar=1"}), kw,
		vector{Name: "keyword.bin", FileSize: len(kw), HeaderSize: len(kw),
			HeaderCRC32: fmt.Sprintf("%08x", crc32.ChecksumIEEE(kw)), Expect: "ok"})

	// 10. Non-critical bytes escaped too.
	add("escaped_noncritical.yenc", singleArticle(patternName, pattern, singleOpts{extra: true}), pattern,
		vector{Name: patternName, FileSize: len(pattern), HeaderSize: len(pattern),
			HeaderCRC32: fmt.Sprintf("%08x", crc32.ChecksumIEEE(pattern)), Expect: "ok"})

	// 11. Plain text without =ybegin.
	add("no_ybegin.yenc", []byte("This is plain text without a yEnc header.\r\nIt must be rejected.\r\n"), nil,
		vector{Expect: "no_header"})

	js, err := json.MarshalIndent(vecs, "", "  ")
	must(err == nil, fmt.Sprint("marshal vectors: ", err))
	must(os.WriteFile(filepath.Join(outDir, "vectors.json"), append(js, '\n'), 0o644) == nil, "write vectors.json")
	fmt.Println("wrote", len(vecs), "fixtures to", outDir)
}
