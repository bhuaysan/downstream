package yenc_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// lineLen is the encoded line length used by the test article builder. It
// matches the reference vectors.
const lineLen = 128

// vector is one entry of testdata/vectors.json, written by the independent
// generator in testdata/gen. Numeric header fields are 0 when the header has
// no such key (single-part posts have no part, total, begin or end).
//
// crc32 is the real CRC of the decoded bytes. header_size and header_crc32
// are the values written to =yend (pcrc32 for multi-part, crc32 for
// single-part). They differ from the real values in the damaged vectors.
type vector struct {
	File          string `json:"file"`
	DecodedSHA256 string `json:"decoded_sha256"`
	DecodedLen    int    `json:"decoded_len"`
	Name          string `json:"name"`
	FileSize      int64  `json:"file_size"`
	Part          int    `json:"part"`
	Total         int    `json:"total"`
	Begin         int64  `json:"begin"`
	End           int64  `json:"end"`
	CRC32         string `json:"crc32"`
	HeaderSize    int64  `json:"header_size"`
	HeaderCRC32   string `json:"header_crc32"`
	Expect        string `json:"expect"`
}

func loadVectors(t testing.TB) []vector {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "vectors.json"))
	if err != nil {
		t.Fatalf("read vectors.json: %v", err)
	}
	var vs []vector
	if err := json.Unmarshal(raw, &vs); err != nil {
		t.Fatalf("parse vectors.json: %v", err)
	}
	if len(vs) == 0 {
		t.Fatal("vectors.json is empty")
	}
	return vs
}

func readTestdata(t testing.TB, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read testdata/%s: %v", name, err)
	}
	return b
}

// hex32 parses a hex CRC from vectors.json. The empty string yields 0.
func hex32(t testing.TB, s string) uint32 {
	t.Helper()
	if s == "" {
		return 0
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		t.Fatalf("bad hex %q: %v", s, err)
	}
	return uint32(v)
}

func crc(b []byte) uint32 { return crc32.ChecksumIEEE(b) }

// randBytes returns n deterministic pseudo-random bytes.
func randBytes(seed uint64, n int) []byte {
	r := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	b := make([]byte, n)
	for i := 0; i+8 <= n; i += 8 {
		v := r.Uint64()
		for j := range 8 {
			b[i+j] = byte(v >> (8 * j))
		}
	}
	for i := n - n%8; i < n; i++ {
		b[i] = byte(r.Uint32())
	}
	return b
}

func isCritical(o byte) bool { return o == 0x00 || o == 0x0A || o == 0x0D || o == '=' }

// refEncode is a minimal reference encoder used only to build inputs for the
// decoder tests, so that those tests do not depend on yenc.Encode. It
// escapes the critical characters only and ends every line with eol.
func refEncode(data []byte, width int, eol string) []byte {
	var b bytes.Buffer
	col := 0
	for _, c := range data {
		o := c + 42
		if isCritical(o) {
			b.WriteByte('=')
			b.WriteByte(o + 64)
			col += 2
		} else {
			b.WriteByte(o)
			col++
		}
		if col >= width {
			b.WriteString(eol)
			col = 0
		}
	}
	if col > 0 {
		b.WriteString(eol)
	}
	return b.Bytes()
}

// refDecode is a minimal reference decoder following yenc.md "Decoding
// rule". It recovers the original bytes of the fixtures independently of
// yenc.Decode.
//
// Lines are split at CRLF when the input contains one, else at LF. That
// would read a lone CR or LF right after '=' in a CRLF article as data,
// which yenc.md does not allow; no input passed to refDecode contains that
// sequence, so its results are unaffected.
func refDecode(src []byte) []byte {
	var out []byte
	esc := false
	eol := []byte("\n")
	if bytes.Contains(src, []byte("\r\n")) {
		eol = []byte("\r\n")
	}
	for _, line := range bytes.Split(src, eol) {
		if !esc && bytes.HasPrefix(line, []byte("=y")) {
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

// article assembles an article body: head lines, data encoded with refEncode
// and tail lines, every line ended with eol.
func article(eol string, head []string, data []byte, tail []string) []byte {
	return articleRaw(eol, head, refEncode(data, lineLen, eol), tail)
}

// articleRaw is like article but takes an already encoded body.
func articleRaw(eol string, head []string, body []byte, tail []string) []byte {
	var b bytes.Buffer
	for _, h := range head {
		b.WriteString(h)
		b.WriteString(eol)
	}
	b.Write(body)
	for _, l := range tail {
		b.WriteString(l)
		b.WriteString(eol)
	}
	return b.Bytes()
}

// singleArticle builds a well-formed single-part article for data.
func singleArticle(eol, name string, data []byte) []byte {
	return article(eol,
		[]string{fmt.Sprintf("=ybegin line=%d size=%d name=%s", lineLen, len(data), name)},
		data,
		[]string{fmt.Sprintf("=yend size=%d crc32=%08X", len(data), crc(data))})
}

// multiArticle builds a well-formed multi-part article. begin is 0-based.
func multiArticle(eol, name string, fileSize int64, number, total int, begin int64, data []byte) []byte {
	return article(eol,
		[]string{
			fmt.Sprintf("=ybegin part=%d total=%d line=%d size=%d name=%s", number, total, lineLen, fileSize, name),
			fmt.Sprintf("=ypart begin=%d end=%d", begin+1, begin+int64(len(data))),
		},
		data,
		[]string{fmt.Sprintf("=yend size=%d part=%d pcrc32=%08X", len(data), number, crc(data))})
}
