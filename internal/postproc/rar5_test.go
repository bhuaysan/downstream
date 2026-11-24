package postproc

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// This file builds RAR5 archives with the "store" method for the
// extraction tests, as described in docs/specs/rar5.md ("RAR5 store
// archives (test fixtures only)"). We have no rar binary, so these
// archives are the only rar input the tests have. The sanity tests at the
// bottom check the helper against the real unrar.

// rarEntry is one entry of a test archive.
type rarEntry struct {
	// Name is stored as given, so "../x" and "/abs/x" are possible.
	Name string
	Data []byte
	// Dir makes the entry a directory (Data is ignored).
	Dir bool
	// Symlink, when set, makes the entry a Unix symlink to this target
	// (a file system redirection record, rar5.md "Extra record").
	Symlink string
}

// rarSignature is the RAR5 signature (rar5.md "Layout").
var rarSignature = []byte("Rar!\x1a\x07\x01\x00")

// Header and flag values from rar5.md.
const (
	rarHeaderMain = 1
	rarHeaderFile = 2
	rarHeaderEnd  = 5

	rarHFExtra     = 0x01
	rarHFData      = 0x02
	rarHFFromPrev  = 0x08
	rarHFContinues = 0x10

	rarFileDir   = 0x01
	rarFileMtime = 0x02
	rarFileCRC   = 0x04

	rarArcVolume    = 0x01
	rarArcVolNumber = 0x02
	rarEndNotLast   = 0x01
)

// rarVint encodes v as a RAR5 vint: 7 bits per byte, least significant
// group first, high bit set while another byte follows.
func rarVint(v uint64) []byte {
	var b []byte
	for v >= 0x80 {
		b = append(b, byte(v)|0x80)
		v >>= 7
	}
	return append(b, byte(v))
}

// rarHeader assembles one header: CRC32, size, type, flags, the optional
// extra-area and data sizes, the type specific fields and the extra area.
// hflags carries the continuation bits; the extra and data bits are set
// from extra and dataSize.
func rarHeader(typ, hflags uint64, dataSize uint64, fields, extra []byte) []byte {
	if len(extra) > 0 {
		hflags |= rarHFExtra
	}
	if dataSize > 0 {
		hflags |= rarHFData
	}
	body := rarVint(typ)
	body = append(body, rarVint(hflags)...)
	if len(extra) > 0 {
		body = append(body, rarVint(uint64(len(extra)))...)
	}
	if dataSize > 0 {
		body = append(body, rarVint(dataSize)...)
	}
	body = append(body, fields...)
	body = append(body, extra...)

	sized := append(rarVint(uint64(len(body))), body...)
	var crc [4]byte
	binary.LittleEndian.PutUint32(crc[:], crc32.ChecksumIEEE(sized))
	return append(crc[:], sized...)
}

// rarPiece is the part of one entry that lives in one volume.
type rarPiece struct {
	entry    rarEntry
	data     []byte
	fromPrev bool
	next     bool
}

// rarFileHeader builds the file header of one piece.
func rarFileHeader(p rarPiece) []byte {
	e := p.entry
	var fileFlags uint64
	attrs := uint64(0o100644)
	unpacked := uint64(len(e.Data))
	hasCRC := true
	switch {
	case e.Dir:
		fileFlags |= rarFileDir
		attrs = 0o40755
		unpacked = 0
		hasCRC = false
	case e.Symlink != "":
		attrs = 0o120777
		unpacked = 0
		hasCRC = false
	}
	// The CRC of every part but the last covers this volume's part; the
	// last part (and an unsplit file) carries the CRC of the whole file.
	crc := crc32.ChecksumIEEE(e.Data)
	if p.next {
		crc = crc32.ChecksumIEEE(p.data)
	}
	fileFlags |= rarFileMtime
	if hasCRC {
		fileFlags |= rarFileCRC
	}

	f := rarVint(fileFlags)
	f = append(f, rarVint(unpacked)...)
	f = append(f, rarVint(attrs)...)
	f = binary.LittleEndian.AppendUint32(f, 1_700_000_000) // mtime
	if hasCRC {
		f = binary.LittleEndian.AppendUint32(f, crc)
	}
	f = append(f, rarVint(0)...) // compression info: version 0, method 0 (store)
	f = append(f, rarVint(1)...) // host OS: Unix
	f = append(f, rarVint(uint64(len(e.Name)))...)
	f = append(f, e.Name...)

	var extra []byte
	if e.Symlink != "" {
		rec := rarVint(5) // file system redirection
		rec = append(rec, rarVint(1)...)
		rec = append(rec, rarVint(0)...) // target is not a directory
		rec = append(rec, rarVint(uint64(len(e.Symlink)))...)
		rec = append(rec, e.Symlink...)
		extra = append(rarVint(uint64(len(rec))), rec...)
	}

	var hflags uint64
	if p.fromPrev {
		hflags |= rarHFFromPrev
	}
	if p.next {
		hflags |= rarHFContinues
	}
	h := rarHeader(rarHeaderFile, hflags, uint64(len(p.data)), f, extra)
	return append(h, p.data...)
}

// buildRAR5Volumes builds a RAR5 archive set. volData is the most file
// data bytes a volume holds; 0 means one volume. A file whose data does
// not fit is split over volumes (header flags 0x10 and 0x08).
func buildRAR5Volumes(entries []rarEntry, volData int) [][]byte {
	vols := [][]rarPiece{nil}
	room := volData
	for _, e := range entries {
		if e.Dir || e.Symlink != "" || len(e.Data) == 0 {
			vols[len(vols)-1] = append(vols[len(vols)-1], rarPiece{entry: e})
			continue
		}
		data := e.Data
		first := true
		for len(data) > 0 {
			if volData > 0 && room == 0 {
				vols = append(vols, nil)
				room = volData
			}
			n := len(data)
			if volData > 0 && n > room {
				n = room
			}
			p := rarPiece{entry: e, data: data[:n], fromPrev: !first, next: n < len(data)}
			vols[len(vols)-1] = append(vols[len(vols)-1], p)
			data = data[n:]
			if volData > 0 {
				room -= n
			}
			first = false
		}
	}

	out := make([][]byte, len(vols))
	for i, pieces := range vols {
		var b bytes.Buffer
		b.Write(rarSignature)

		var arc uint64
		var fields []byte
		if len(vols) > 1 {
			arc |= rarArcVolume
			if i > 0 {
				arc |= rarArcVolNumber
			}
		}
		fields = append(fields, rarVint(arc)...)
		if i > 0 {
			fields = append(fields, rarVint(uint64(i))...)
		}
		b.Write(rarHeader(rarHeaderMain, 0, 0, fields, nil))

		for _, p := range pieces {
			b.Write(rarFileHeader(p))
		}

		var end uint64
		if i < len(vols)-1 {
			end |= rarEndNotLast
		}
		b.Write(rarHeader(rarHeaderEnd, 0, 0, rarVint(end), nil))
		out[i] = b.Bytes()
	}
	return out
}

// buildRAR5 builds a single-volume archive.
func buildRAR5(entries []rarEntry) []byte {
	return buildRAR5Volumes(entries, 0)[0]
}

// writeRAR5 writes a single-volume archive to dir/name.
func writeRAR5(t *testing.T, dir, name string, entries []rarEntry) {
	t.Helper()
	writeTestFile(t, filepath.Join(dir, name), buildRAR5(entries))
}

// writeRAR5Set writes the volumes base.part1.rar, base.part2.rar, … to dir
// and returns their names.
func writeRAR5Set(t *testing.T, dir, base string, entries []rarEntry, volData int) []string {
	t.Helper()
	vols := buildRAR5Volumes(entries, volData)
	names := make([]string, len(vols))
	for i, v := range vols {
		names[i] = fmt.Sprintf("%s.part%d.rar", base, i+1)
		writeTestFile(t, filepath.Join(dir, names[i]), v)
	}
	return names
}

// pseudoRandom returns n deterministic bytes that do not compress.
func pseudoRandom(n int, seed uint32) []byte {
	b := make([]byte, n)
	x := seed | 1
	for i := range b {
		x ^= x << 13
		x ^= x >> 17
		x ^= x << 5
		b[i] = byte(x)
	}
	return b
}

// requireBinary skips the test when none of names is on PATH and returns
// the first one found.
func requireBinary(t *testing.T, names ...string) string {
	t.Helper()
	for _, n := range names {
		if p, err := exec.LookPath(n); err == nil {
			return p
		}
	}
	t.Skipf("%s not on PATH", strings.Join(names, " or "))
	return ""
}

// runCmd runs bin in dir and returns the combined output and exit code.
func runCmd(t *testing.T, dir, bin string, args ...string) (string, int) {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err == nil {
		return string(out), 0
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return string(out), ee.ExitCode()
	}
	t.Fatalf("run %s: %v", bin, err)
	return "", -1
}

func readTestFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The sanity tests below check the helper against the real unrar. They
// do not exercise production code; when they fail the helper is wrong and
// every other rar test is meaningless.

func TestRAR5Helper_Vint(t *testing.T) {
	tests := []struct {
		v    uint64
		want []byte
	}{
		{0, []byte{0x00}},
		{1, []byte{0x01}},
		{127, []byte{0x7f}},
		{128, []byte{0x80, 0x01}},
		{300, []byte{0xac, 0x02}},
		{16384, []byte{0x80, 0x80, 0x01}},
	}
	for _, tt := range tests {
		if got := rarVint(tt.v); !bytes.Equal(got, tt.want) {
			t.Errorf("rarVint(%d) = %x, want %x", tt.v, got, tt.want)
		}
	}
}

func TestRAR5Helper_RealUnrar(t *testing.T) {
	unrar := requireBinary(t, "unrar")

	hello := []byte("hello rar5\n")
	big := pseudoRandom(5000, 7)
	inner := buildRAR5([]rarEntry{{Name: "deep.txt", Data: []byte("deep")}})

	tests := []struct {
		name    string
		entries []rarEntry
		volData int
		// want maps extracted path to content; dirs are listed with
		// nil content and a trailing slash.
		want map[string][]byte
	}{
		{
			name: "single archive with files and dirs",
			entries: []rarEntry{
				{Name: "a.txt", Data: hello},
				{Name: "sub", Dir: true},
				{Name: "sub/b.bin", Data: big},
				{Name: "empty.txt"},
			},
			want: map[string][]byte{
				"a.txt":     hello,
				"sub/":      nil,
				"sub/b.bin": big,
				"empty.txt": {},
			},
		},
		{
			// rar5.md "Volumes": file data split over name.part1.rar and
			// name.part2.rar.
			name: "two volumes, file data split",
			entries: []rarEntry{
				{Name: "first.txt", Data: hello},
				{Name: "big.bin", Data: big},
				{Name: "last.txt", Data: []byte("last")},
			},
			volData: 3000,
			want: map[string][]byte{
				"first.txt": hello,
				"big.bin":   big,
				"last.txt":  []byte("last"),
			},
		},
		{
			name: "rar inside rar is a plain file for the outer extraction",
			entries: []rarEntry{
				{Name: "inner.rar", Data: inner},
			},
			want: map[string][]byte{"inner.rar": inner},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			var first string
			if tt.volData > 0 {
				names := writeRAR5Set(t, dir, "set", tt.entries, tt.volData)
				if len(names) != 2 {
					t.Fatalf("helper made %d volumes, want 2", len(names))
				}
				first = names[0]
			} else {
				first = "single.rar"
				writeRAR5(t, dir, first, tt.entries)
			}

			if out, code := runCmd(t, dir, unrar, "t", "-p-", first); code != 0 {
				t.Fatalf("unrar t exit %d:\n%s", code, out)
			}

			dest := filepath.Join(t.TempDir(), "out")
			if err := os.Mkdir(dest, 0o755); err != nil {
				t.Fatal(err)
			}
			if out, code := runCmd(t, dir, unrar, "x", "-o+", "-y", "-p-", first, dest+"/"); code != 0 {
				t.Fatalf("unrar x exit %d:\n%s", code, out)
			}
			for name, content := range tt.want {
				p := filepath.Join(dest, name)
				if strings.HasSuffix(name, "/") {
					if st, err := os.Stat(p); err != nil || !st.IsDir() {
						t.Errorf("%s: not an extracted directory (%v)", name, err)
					}
					continue
				}
				if got := readTestFile(t, p); !bytes.Equal(got, content) {
					t.Errorf("%s: %d bytes, want %d", name, len(got), len(content))
				}
			}
		})
	}
}

func TestRAR5Helper_UnsafeEntriesAreAcceptedByUnrar(t *testing.T) {
	unrar := requireBinary(t, "unrar")

	entries := []rarEntry{
		{Name: "../x", Data: []byte("up")},
		{Name: "/abs/y", Data: []byte("abs")},
		{Name: "ok.txt", Data: []byte("ok")},
		{Name: "link-out", Symlink: "/etc"},
		{Name: "link-up", Symlink: "../../.."},
	}
	dir := t.TempDir()
	writeRAR5(t, dir, "bad.rar", entries)

	// The archive must parse and the links must be real link entries.
	out, code := runCmd(t, dir, unrar, "lt", "-p-", "bad.rar")
	if code != 0 {
		t.Fatalf("unrar lt exit %d:\n%s", code, out)
	}
	for _, want := range []string{"Name: ../x", "Name: /abs/y", "Type: Unix symbolic link", "Target: /etc", "Target: ../../.."} {
		if !strings.Contains(out, want) {
			t.Errorf("unrar lt output lacks %q", want)
		}
	}
	// docs/specs/external-tools.md "Local checks": unrar strips the
	// prefixes and skips the unsafe links with exit 1.
	dest := filepath.Join(t.TempDir(), "out")
	if err := os.Mkdir(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, code := runCmd(t, dir, unrar, "x", "-o+", "-y", "-p-", "bad.rar", dest+"/"); code != 1 {
		t.Fatalf("unrar x exit %d, want 1 (unsafe links skipped):\n%s", code, out)
	}
	for name, want := range map[string]string{"ok.txt": "ok", "x": "up", "abs/y": "abs"} {
		if got := readTestFile(t, filepath.Join(dest, name)); string(got) != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}
