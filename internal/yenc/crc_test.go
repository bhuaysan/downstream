package yenc_test

import (
	"fmt"
	"math/rand/v2"
	"testing"

	"downstream/internal/yenc"
)

// CombineCRC(crc(A), crc(B), len(B)) must equal crc(A||B) (the zlib
// crc32_combine contract from crc.go).
func TestCombineCRCSplits(t *testing.T) {
	buf := randBytes(81, 4096)
	cases := []struct {
		name string
		a, b []byte
	}{
		{"both empty", nil, nil},
		{"empty A", nil, buf[:100]},
		{"empty B (lenB == 0)", buf[:100], nil},
		{"empty A, one byte B", nil, buf[:1]},
		{"one byte A, empty B", buf[:1], nil},
		{"one byte each", buf[:1], buf[1:2]},
		{"B of 2 bytes", buf[:50], buf[50:52]},
		{"B of 3 bytes", buf[:50], buf[50:53]},
		{"B of 4 bytes", buf[:50], buf[50:54]},
		{"B of 7 bytes", buf[:50], buf[50:57]},
		{"B of 8 bytes", buf[:50], buf[50:58]},
		{"B of 9 bytes", buf[:50], buf[50:59]},
		{"B of 64 bytes", buf[:50], buf[50:114]},
		{"B of 65 bytes", buf[:50], buf[50:115]},
		{"B much longer than A", buf[:3], buf[3:]},
		{"A much longer than B", buf[:4090], buf[4090:]},
		{"even halves", buf[:2048], buf[2048:]},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			whole := append(append([]byte(nil), tc.a...), tc.b...)
			got := yenc.CombineCRC(crc(tc.a), crc(tc.b), int64(len(tc.b)))
			if want := crc(whole); got != want {
				t.Fatalf("CombineCRC = %08x, want %08x", got, want)
			}
		})
	}
}

func TestCombineCRCRandomSplits(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	for i := range 200 {
		n := r.IntN(20000)
		data := randBytes(uint64(1000+i), n)
		cut := 0
		if n > 0 {
			cut = r.IntN(n + 1) // 0 and n are both possible
		}
		a, b := data[:cut], data[cut:]
		got := yenc.CombineCRC(crc(a), crc(b), int64(len(b)))
		if want := crc(data); got != want {
			t.Fatalf("n=%d cut=%d: CombineCRC = %08x, want %08x", n, cut, got, want)
		}
	}
}

// Large B exercises many squaring steps of the algorithm.
func TestCombineCRCLargeB(t *testing.T) {
	data := randBytes(91, 3<<20+17)
	for _, cut := range []int{1, 1 << 20, len(data) / 2, len(data) - 1} {
		a, b := data[:cut], data[cut:]
		got := yenc.CombineCRC(crc(a), crc(b), int64(len(b)))
		if want := crc(data); got != want {
			t.Errorf("cut=%d: CombineCRC = %08x, want %08x", cut, got, want)
		}
	}
}

// Combining is associative: folding many pieces left to right gives the
// CRC of the concatenation, which is how the engine uses it.
func TestCombineCRCFold(t *testing.T) {
	data := randBytes(92, 10000)
	r := rand.New(rand.NewPCG(7, 8))
	var folded uint32 // crc of the empty string
	for off := 0; off < len(data); {
		n := min(1+r.IntN(1500), len(data)-off)
		piece := data[off : off+n]
		folded = yenc.CombineCRC(folded, crc(piece), int64(len(piece)))
		off += n
	}
	if want := crc(data); folded != want {
		t.Fatalf("folded CRC = %08x, want %08x", folded, want)
	}
}

// yenc.md "=yend": crc32 is the CRC of the whole file; the engine checks it
// from the part CRCs. The three fixture parts chain to the crc32 carried in
// the =yend line of part 3.
func TestCombineCRCMultipartFixture(t *testing.T) {
	full := readTestdata(t, "multipart_full.bin")
	if got := crc(full); got != fileCRCs["multipart_part3.yenc"] {
		t.Fatalf("fixture inconsistent: crc(multipart_full.bin) = %08x, =yend crc32 = %08x", got, fileCRCs["multipart_part3.yenc"])
	}

	var partCRC [3]uint32
	var partLen [3]int64
	for _, v := range loadVectors(t) {
		for i := range 3 {
			if v.File == fmt.Sprintf("multipart_part%d.yenc", i+1) {
				partCRC[i] = hex32(t, v.CRC32)
				partLen[i] = int64(v.DecodedLen)
			}
		}
	}
	ab := yenc.CombineCRC(partCRC[0], partCRC[1], partLen[1])
	if want := crc(full[:2400]); ab != want {
		t.Errorf("combine(part1, part2) = %08x, want %08x", ab, want)
	}
	abc := yenc.CombineCRC(ab, partCRC[2], partLen[2])
	if abc != fileCRCs["multipart_part3.yenc"] {
		t.Errorf("combine(part1..3) = %08x, want =yend crc32 %08x", abc, fileCRCs["multipart_part3.yenc"])
	}
}

// The same chain driven through Decode: PartCRC of each decoded part and the
// FileCRC of the last part.
func TestCombineCRCFromDecodedParts(t *testing.T) {
	var chained uint32
	var last yenc.Part
	for i := 1; i <= 3; i++ {
		src := readTestdata(t, fmt.Sprintf("multipart_part%d.yenc", i))
		p, err := yenc.Decode(make([]byte, len(src)), src)
		if err != nil {
			t.Fatalf("part %d: Decode: %v", i, err)
		}
		chained = yenc.CombineCRC(chained, p.PartCRC, int64(len(p.Data)))
		last = p
	}
	if !last.HasFileCRC {
		t.Fatal("part 3 has no FileCRC")
	}
	if chained != last.FileCRC {
		t.Fatalf("chained part CRCs = %08x, part 3 FileCRC = %08x", chained, last.FileCRC)
	}
}
