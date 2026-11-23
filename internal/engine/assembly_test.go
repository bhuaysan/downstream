package engine

import (
	"bytes"
	"errors"
	"fmt"
	"hash/crc32"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"downstream/internal/nntp"
	"downstream/internal/yenc"
)

// newTestRoot returns a job directory opened with os.OpenRoot and its path.
func newTestRoot(t *testing.T) (*os.Root, string) {
	t.Helper()
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	return root, dir
}

func randomData(n int, seed uint64) []byte {
	r := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(r.Uint32())
	}
	return b
}

func capFor(segments int) int64 { return int64(segments) * nntp.MaxBodySize }

func mustWrite(t *testing.T, w *fileWriter, p yenc.Part, seg int) {
	t.Helper()
	if err := w.write(p, seg); err != nil {
		t.Fatalf("write seg %d [%d,%d): %v", seg, p.Begin, p.End, err)
	}
}

func mustClose(t *testing.T, w *fileWriter) {
	t.Helper()
	if err := w.close(); err != nil {
		t.Fatalf("close: %v", err)
	}
}

func readFile(t *testing.T, dir, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func assertNotExist(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("%s exists (stat error %v), want it not to exist", path, err)
	}
}

// assembly.go write: parts go to their offset; write calls for different
// segments run in parallel. CLAUDE.md: "decoded segments go straight to
// their byte offset (=ypart begin) in a pre-allocated file".
func TestFileWriterAssemblesOutOfOrderAndConcurrently(t *testing.T) {
	root, dir := newTestRoot(t)
	data := randomData(10_007, 1)
	parts := splitParts(data, 700, true)
	w := newFileWriter(root, "file.bin", len(parts), capFor(len(parts)), 0)

	order := rand.New(rand.NewPCG(7, 7)).Perm(len(parts))
	var wg sync.WaitGroup
	errs := make(chan error, 3*len(parts))
	for _, i := range order {
		wg.Add(3)
		go func() {
			defer wg.Done()
			errs <- w.write(parts[i], i)
		}()
		// The other methods are safe for concurrent use as well.
		go func() {
			defer wg.Done()
			_ = w.size()
		}()
		go func() {
			defer wg.Done()
			errs <- w.sync()
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent write/sync: %v", err)
		}
	}
	if got := w.size(); got != int64(len(data)) {
		t.Errorf("size() = %d, want %d", got, len(data))
	}
	mustClose(t, w)
	if got := readFile(t, dir, "file.bin"); !bytes.Equal(got, data) {
		t.Fatalf("assembled file differs from the original (len %d, want %d)", len(got), len(data))
	}
}

// Parts as the download path produces them: yenc.Encode for the article,
// yenc.Decode for the part (=ypart begin/end give the offset).
func TestFileWriterWritesDecodedYencParts(t *testing.T) {
	root, dir := newTestRoot(t)
	data := randomData(5_000, 2)
	const partSize = 1_200
	total := (len(data) + partSize - 1) / partSize

	var parts []yenc.Part
	for i := range total {
		begin := i * partSize
		end := min(begin+partSize, len(data))
		var article bytes.Buffer
		if err := yenc.Encode(&article, "file.bin", int64(len(data)), i+1, total, int64(begin), data[begin:end], 128); err != nil {
			t.Fatal(err)
		}
		p, err := yenc.Decode(make([]byte, partSize), article.Bytes())
		if err != nil {
			t.Fatalf("decode part %d: %v", i+1, err)
		}
		parts = append(parts, p)
	}

	w := newFileWriter(root, "file.bin", total, capFor(total), 0)
	for i := len(parts) - 1; i >= 0; i-- {
		mustWrite(t, w, parts[i], i)
	}
	mustClose(t, w)
	if got := readFile(t, dir, "file.bin"); !bytes.Equal(got, data) {
		t.Fatal("assembled file differs from the original")
	}
}

// assembly.go newFileWriter: "It does not touch the disk." write: "On the
// first write it creates the file (mode 0o640) and pre-allocates it with
// Truncate(p.FileSize)". size: "the decoded file size once known, else 0".
func TestFileWriterCreatesAndPreallocatesOnFirstWrite(t *testing.T) {
	root, dir := newTestRoot(t)
	data := randomData(3_000, 3)
	parts := splitParts(data, 1_000, false)
	path := filepath.Join(dir, "file.bin")

	w := newFileWriter(root, "file.bin", len(parts), capFor(len(parts)), 0)
	assertNotExist(t, path)
	if got := w.size(); got != 0 {
		t.Errorf("size() before the first write = %d, want 0", got)
	}

	mustWrite(t, w, parts[0], 0)
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatalf("file after the first write: %v", err)
	}
	if fi.Size() != int64(len(data)) {
		t.Errorf("file size after writing part 1 of 3 = %d, want %d (pre-allocated)", fi.Size(), len(data))
	}
	// 0o640 minus whatever the umask removes: never more than 0o640.
	if perm := fi.Mode().Perm(); perm&^0o640 != 0 || perm&0o600 != 0o600 {
		t.Errorf("file mode = %v, want 0640 (minus umask)", perm)
	}
	if got := w.size(); got != int64(len(data)) {
		t.Errorf("size() after the first write = %d, want %d", got, len(data))
	}
	mustClose(t, w)
}

// assembly.go write: "It writes p.Data clamped to p.End-p.Begin at offset
// p.Begin, so a damaged part never overwrites its neighbour"; ROADMAP M2
// file assembly.
func TestFileWriterClampsDamagedPart(t *testing.T) {
	const size = 300
	data := randomData(size, 4)

	t.Run("data longer than its range", func(t *testing.T) {
		root, dir := newTestRoot(t)
		parts := splitParts(data, 100, false)
		w := newFileWriter(root, "f", 3, capFor(3), 0)
		mustWrite(t, w, parts[2], 2)
		mustWrite(t, w, parts[0], 0)

		bad := parts[1]
		bad.Data = bytes.Repeat([]byte{0xEE}, 150) // ErrSizeMismatch part
		bad.CRC = crc32.ChecksumIEEE(bad.Data)
		mustWrite(t, w, bad, 1)
		mustClose(t, w)

		want := append(append(append([]byte(nil), data[:100]...), bytes.Repeat([]byte{0xEE}, 100)...), data[200:]...)
		if got := readFile(t, dir, "f"); !bytes.Equal(got, want) {
			t.Fatal("damaged part overwrote its neighbour or was not written")
		}
	})

	t.Run("data shorter than its range", func(t *testing.T) {
		root, dir := newTestRoot(t)
		parts := splitParts(data, 100, false)
		w := newFileWriter(root, "f", 3, capFor(3), 0)
		short := parts[1]
		short.Data = short.Data[:40] // ErrTruncated part
		short.CRC = crc32.ChecksumIEEE(short.Data)
		mustWrite(t, w, short, 1)
		mustClose(t, w)

		got := readFile(t, dir, "f")
		if len(got) != size {
			t.Fatalf("file size = %d, want %d", len(got), size)
		}
		if !bytes.Equal(got[100:140], data[100:140]) {
			t.Error("bytes of the short part were not written at its offset")
		}
		if !bytes.Equal(got[140:], make([]byte, size-140)) || !bytes.Equal(got[:100], make([]byte, 100)) {
			t.Error("bytes outside the short part's data changed")
		}
	})
}

// assembly.go errBadPart: "its FileSize differs from the size the file
// already has, exceeds the file's cap, or its range ends beyond FileSize".
func TestFileWriterBadPart(t *testing.T) {
	data := randomData(300, 5)
	parts := splitParts(data, 100, false)

	tests := []struct {
		name    string
		maxSize int64
		// before is written first and must succeed.
		before []int
		part   func() yenc.Part
	}{
		{
			name:    "file size differs from the first part",
			maxSize: capFor(3),
			before:  []int{0},
			part: func() yenc.Part {
				p := parts[1]
				p.FileSize = 301
				return p
			},
		},
		{
			name:    "file size above the cap",
			maxSize: 299,
			part:    func() yenc.Part { return parts[0] },
		},
		{
			name:    "range ends beyond the file size",
			maxSize: capFor(3),
			part: func() yenc.Part {
				p := parts[2]
				p.Begin, p.End = 250, 350
				return p
			},
		},
		{
			name:    "range ends beyond the file size after a good part",
			maxSize: capFor(3),
			before:  []int{0},
			part: func() yenc.Part {
				p := parts[2]
				p.End = 301
				p.Data = append(append([]byte(nil), p.Data...), 0)
				return p
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			root, dir := newTestRoot(t)
			w := newFileWriter(root, "f", 3, tc.maxSize, 0)
			for _, i := range tc.before {
				mustWrite(t, w, parts[i], i)
			}
			err := w.write(tc.part(), 1)
			if !errors.Is(err, errBadPart) {
				t.Fatalf("write = %v, want errBadPart", err)
			}
			mustClose(t, w)
			if len(tc.before) == 0 {
				// A part rejected on the first write creates nothing.
				assertNotExist(t, filepath.Join(dir, "f"))
				return
			}
			if got := readFile(t, dir, "f"); int64(len(got)) != parts[0].FileSize {
				t.Fatalf("file size after a bad part = %d, want %d", len(got), parts[0].FileSize)
			}
		})
	}

	t.Run("file size equal to the cap is accepted", func(t *testing.T) {
		root, _ := newTestRoot(t)
		w := newFileWriter(root, "f", 3, 300, 0)
		mustWrite(t, w, parts[0], 0)
		mustClose(t, w)
	})

	t.Run("file size differs from the earlier run", func(t *testing.T) {
		root, dir := newTestRoot(t)
		if err := os.WriteFile(filepath.Join(dir, "f"), make([]byte, 300), 0o640); err != nil {
			t.Fatal(err)
		}
		w := newFileWriter(root, "f", 3, capFor(3), 300)
		p := parts[1]
		p.FileSize = 400
		if err := w.write(p, 1); !errors.Is(err, errBadPart) {
			t.Fatalf("write = %v, want errBadPart", err)
		}
		mustClose(t, w)
		if got := readFile(t, dir, "f"); len(got) != 300 {
			t.Fatalf("file size = %d, want 300 (unchanged)", len(got))
		}
	})
}

// assembly.go write: on the first write it "opens it without truncating
// when it already exists from an earlier run and has that size";
// newFileWriter: knownSize is the size saved by an earlier run.
func TestFileWriterResume(t *testing.T) {
	data := randomData(300, 6)
	parts := splitParts(data, 100, false)

	for _, known := range []int64{300, 0} {
		t.Run(fmt.Sprintf("knownSize %d", known), func(t *testing.T) {
			root, dir := newTestRoot(t)
			// An earlier run wrote segment 0 and pre-allocated the file.
			earlier := make([]byte, 300)
			copy(earlier, data[:100])
			if err := os.WriteFile(filepath.Join(dir, "f"), earlier, 0o640); err != nil {
				t.Fatal(err)
			}

			w := newFileWriter(root, "f", 3, capFor(3), known)
			if got := w.size(); got != known {
				t.Errorf("size() before the first write = %d, want %d", got, known)
			}
			mustWrite(t, w, parts[1], 1)
			mustWrite(t, w, parts[2], 2)
			if got := w.size(); got != 300 {
				t.Errorf("size() after a write = %d, want 300", got)
			}
			mustClose(t, w)
			if got := readFile(t, dir, "f"); !bytes.Equal(got, data) {
				t.Fatal("bytes written by the earlier run did not survive the resume")
			}
		})
	}

	t.Run("existing file with another size is pre-allocated", func(t *testing.T) {
		root, dir := newTestRoot(t)
		if err := os.WriteFile(filepath.Join(dir, "f"), make([]byte, 50), 0o640); err != nil {
			t.Fatal(err)
		}
		w := newFileWriter(root, "f", 3, capFor(3), 0)
		mustWrite(t, w, parts[0], 0)
		mustClose(t, w)
		if got := readFile(t, dir, "f"); len(got) != 300 || !bytes.Equal(got[:100], data[:100]) {
			t.Fatalf("file size = %d, want 300 with segment 0 written", len(got))
		}
	})
}

// assembly.go sync: "a no-op before the first write"; close: "safe to
// call more than once and before the first write".
func TestFileWriterSyncAndClose(t *testing.T) {
	parts := splitParts(randomData(200, 8), 100, false)

	t.Run("before the first write", func(t *testing.T) {
		root, dir := newTestRoot(t)
		w := newFileWriter(root, "f", 2, capFor(2), 0)
		if err := w.sync(); err != nil {
			t.Fatalf("sync before the first write: %v", err)
		}
		mustClose(t, w)
		mustClose(t, w)
		assertNotExist(t, filepath.Join(dir, "f"))
	})

	t.Run("after writes", func(t *testing.T) {
		root, _ := newTestRoot(t)
		w := newFileWriter(root, "f", 2, capFor(2), 0)
		mustWrite(t, w, parts[0], 0)
		if err := w.sync(); err != nil {
			t.Fatalf("sync: %v", err)
		}
		if err := w.sync(); err != nil {
			t.Fatalf("sync with nothing new: %v", err)
		}
		mustWrite(t, w, parts[1], 1)
		mustClose(t, w)
		mustClose(t, w)
	})
}

// assembly.go checkCRC: compares the =yend crc32 with the part CRCs
// combined by yenc.CombineCRC; checked is false when "no part carried a
// file CRC, or not every segment was written in this session (missing
// segments, resumed file)".
func TestFileWriterCheckCRC(t *testing.T) {
	data := randomData(1_000, 9)

	tests := []struct {
		name string
		// fileCRC: none, last (last part carries it), all (every part
		// carries it) or wrong (last part carries a wrong one).
		fileCRC string
		// write lists the segments to write, in this order.
		write []int
		// resumed: the file exists from an earlier run (knownSize set).
		resumed     bool
		wantMatch   bool
		wantChecked bool
	}{
		{"all parts in order", "last", []int{0, 1, 2, 3}, false, true, true},
		{"all parts reversed", "last", []int{3, 2, 1, 0}, false, true, true},
		{"all parts shuffled", "last", []int{2, 0, 3, 1}, false, true, true},
		{"every part carries the file crc", "all", []int{1, 3, 0, 2}, false, true, true},
		{"wrong file crc", "wrong", []int{0, 1, 2, 3}, false, false, true},
		{"segment missing", "last", []int{0, 1, 3}, false, false, false},
		{"no file crc", "none", []int{0, 1, 2, 3}, false, false, false},
		{"resumed file", "last", []int{2, 3}, true, false, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			root, dir := newTestRoot(t)
			parts := splitParts(data, 300, false) // 4 parts: 300, 300, 300, 100
			sum := crc32.ChecksumIEEE(data)
			switch tc.fileCRC {
			case "last":
				parts[3].FileCRC, parts[3].HasFileCRC = sum, true
			case "all":
				for i := range parts {
					parts[i].FileCRC, parts[i].HasFileCRC = sum, true
				}
			case "wrong":
				parts[3].FileCRC, parts[3].HasFileCRC = sum^1, true
			}
			var known int64
			if tc.resumed {
				earlier := make([]byte, len(data))
				copy(earlier, data[:600])
				if err := os.WriteFile(filepath.Join(dir, "f"), earlier, 0o640); err != nil {
					t.Fatal(err)
				}
				known = int64(len(data))
			}

			w := newFileWriter(root, "f", len(parts), capFor(len(parts)), known)
			for _, i := range tc.write {
				mustWrite(t, w, parts[i], i)
			}
			match, checked := w.checkCRC()
			if checked != tc.wantChecked || (tc.wantChecked && match != tc.wantMatch) {
				t.Errorf("checkCRC() = (match %v, checked %v), want (match %v, checked %v)", match, checked, tc.wantMatch, tc.wantChecked)
			}
			mustClose(t, w)
		})
	}
}

// assembly.go newFileWriter: the file lives "inside root (the job
// directory, opened with os.OpenRoot so the file cannot escape it)".
// CLAUDE.md: reject path traversal.
func TestFileWriterCannotEscapeRoot(t *testing.T) {
	parts := splitParts(randomData(100, 10), 100, false)
	for _, name := range []string{"../escape", "../../escape", "ABSOLUTE"} {
		t.Run(name, func(t *testing.T) {
			parent := t.TempDir()
			jobDir := filepath.Join(parent, "job")
			if err := os.Mkdir(jobDir, 0o750); err != nil {
				t.Fatal(err)
			}
			root, err := os.OpenRoot(jobDir)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = root.Close() }()

			target := filepath.Join(parent, "escape")
			if name == "ABSOLUTE" {
				name = target
			}
			w := newFileWriter(root, name, 1, capFor(1), 0)
			if err := w.write(parts[0], 0); err == nil {
				t.Fatalf("write of %q succeeded, want an error", name)
			}
			_ = w.close()
			assertNotExist(t, target)
			assertNotExist(t, filepath.Join(filepath.Dir(parent), "escape"))
		})
	}
}
