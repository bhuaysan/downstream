package engine_test

// Harness for the post-processing end-to-end tests: the real engine with
// the real postproc.Processor and the real par2, unrar and 7z, serving
// posts from nntptest. Par2 sets and 7z archives are made at test time
// with the installed tools; RAR5 "store" archives are built in Go (the
// builder below is a trimmed copy of internal/postproc/rar5_test.go, which
// engine tests cannot import; docs/specs/rar5.md).

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"downstream/internal/engine"
	"downstream/internal/nntp/nntptest"
	"downstream/internal/postproc"
	"downstream/internal/store"
)

// peTimeout bounds the wait for a job that runs the real tools.
const peTimeout = 60 * time.Second

// peRequireTool skips the test when none of names is on PATH and returns
// the first one found.
func peRequireTool(t *testing.T, names ...string) string {
	t.Helper()
	for _, n := range names {
		if p, err := exec.LookPath(n); err == nil {
			return p
		}
	}
	t.Skipf("%s not on PATH", strings.Join(names, " or "))
	return ""
}

// peRun runs bin in dir and fails the test on a non-zero exit.
func peRun(t *testing.T, dir, bin string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), bin, args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s %s: %v\n%s", filepath.Base(bin), strings.Join(args, " "), err, out)
	}
}

// peWrite writes a file of the work dir.
func peWrite(t *testing.T, dir, name string, data []byte) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// peFileFromDisk reads dir/name into a posted e2eFile.
func peFileFromDisk(t *testing.T, dir, name string, partSize int) e2eFile {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return e2eFile{Name: name, Data: data, Post: nntptest.BuildPost(name, data, partSize)}
}

// peMakePar2 creates set.par2 plus recovery volumes over names (which must
// exist in dir) with 4000-byte blocks, and returns the par2 files as posted
// files. recovery blocks are split into nvols uniform volumes, named like
// set.vol00+4.par2.
func peMakePar2(t *testing.T, dir, par2Bin string, recovery, nvols, partSize int, names ...string) []e2eFile {
	t.Helper()
	args := []string{"c", "-q", "-s4000", "-c" + strconv.Itoa(recovery), "-n" + strconv.Itoa(nvols), "-u", "set.par2"}
	peRun(t, dir, par2Bin, append(args, names...)...)
	matches, err := filepath.Glob(filepath.Join(dir, "set*.par2"))
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(matches)
	var out []e2eFile
	for _, m := range matches {
		out = append(out, peFileFromDisk(t, dir, filepath.Base(m), partSize))
	}
	return out
}

// peServer serves the articles of files on a fake server, except the
// 1-based segments listed in missing for the file of that name. The
// missing articles answer 430, as on a server that lost them.
func peServer(t *testing.T, missing map[string][]int, files ...e2eFile) *nntptest.Server {
	t.Helper()
	srv := nntptest.Start(t, nntptest.Config{})
	for _, f := range files {
		for i, a := range f.Post.Articles {
			if slices.Contains(missing[f.Name], i+1) {
				continue
			}
			srv.AddArticle(a.MessageID, a.Body)
		}
	}
	return srv
}

// peStart runs an engine with a real Processor and the tools found on PATH.
func peStart(t *testing.T, env *e2eEnv) *e2eRun {
	t.Helper()
	tools := postproc.Discover(t.Context(), postproc.ToolPaths{})
	proc := postproc.New(postproc.Deps{Store: env.st, Tools: tools, Logger: env.log})
	return e2eRunEngine(t, env.newEngine(func(d *engine.Deps) { d.PostProc = proc }))
}

// peCategory creates a category whose folder is folder and returns its name.
func peCategory(t *testing.T, env *e2eEnv, name, folder string) string {
	t.Helper()
	if _, err := env.st.CreateCategory(t.Context(), store.CategoryInput{Name: name, Folder: folder, PostProcess: true}); err != nil {
		t.Fatalf("CreateCategory: %v", err)
	}
	return name
}

// peAdd queues the NZB of files under title in category.
func peAdd(t *testing.T, r *e2eRun, title, category string, files ...e2eFile) engine.JobView {
	t.Helper()
	return e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, title, files...), Category: category})
}

// peWait waits for the job to reach want; real tools need more time than
// the fakes of the M2 tests.
func peWait(t *testing.T, env *e2eEnv, r *e2eRun, id string, want store.JobState) store.Job {
	t.Helper()
	return env.waitState(t, r, id, want, peTimeout)
}

// peTree returns the regular files below dir as slash paths, sorted.
func peTree(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			rel, rerr := filepath.Rel(dir, p)
			if rerr != nil {
				return rerr
			}
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", dir, err)
	}
	slices.Sort(out)
	return out
}

// peAssertOutput checks that dir holds exactly the files in want (name to
// content), with no par2 or archive files and nothing else.
func peAssertOutput(t *testing.T, dir string, want map[string][]byte) {
	t.Helper()
	var names []string
	for n := range want {
		names = append(names, n)
	}
	slices.Sort(names)
	if got := peTree(t, dir); !slices.Equal(got, names) {
		t.Errorf("output %s holds %v, want exactly %v", dir, got, names)
	}
	for n, content := range want {
		got, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil {
			t.Errorf("read output %s: %v", n, err)
			continue
		}
		if g, w := sha256.Sum256(got), sha256.Sum256(content); g != w {
			t.Errorf("output %s: SHA-256 %x (%d bytes), want %x (%d bytes)", n, g, len(got), w, len(content))
		}
	}
}

// peAssertHistory checks that the history lists the job with the given
// status, and returns the entry.
func peAssertHistory(t *testing.T, env *e2eEnv, id string, status store.JobState) store.HistoryEntry {
	t.Helper()
	page, err := env.st.ListHistory(context.Background(), store.HistoryFilter{})
	if err != nil {
		t.Fatalf("ListHistory: %v", err)
	}
	for _, h := range page.Items {
		if h.JobID == id {
			if h.Status != status {
				t.Errorf("history entry of %s has status %q, want %q", id, h.Status, status)
			}
			return h
		}
	}
	t.Fatalf("history has no entry for job %s (%d entries)", id, len(page.Items))
	return store.HistoryEntry{}
}

// ---------------------------------------------------------------------------
// RAR5 store archives (trimmed copy of internal/postproc/rar5_test.go).

// peRarFile is one file of a test archive.
type peRarFile struct {
	Name string
	Data []byte
}

var peRarSignature = []byte("Rar!\x1a\x07\x01\x00")

const (
	peRarHeaderMain = 1
	peRarHeaderFile = 2
	peRarHeaderEnd  = 5

	peRarHFExtra     = 0x01
	peRarHFData      = 0x02
	peRarHFFromPrev  = 0x08
	peRarHFContinues = 0x10

	peRarFileMtime = 0x02
	peRarFileCRC   = 0x04

	peRarArcVolume    = 0x01
	peRarArcVolNumber = 0x02
	peRarEndNotLast   = 0x01
)

// peVint encodes v as a RAR5 vint.
func peVint(v uint64) []byte {
	var b []byte
	for v >= 0x80 {
		b = append(b, byte(v)|0x80)
		v >>= 7
	}
	return append(b, byte(v))
}

// peRarHeader assembles one header: CRC32, size, type, flags, the data
// size and the type specific fields.
func peRarHeader(typ, hflags, dataSize uint64, fields []byte) []byte {
	if dataSize > 0 {
		hflags |= peRarHFData
	}
	body := peVint(typ)
	body = append(body, peVint(hflags)...)
	if dataSize > 0 {
		body = append(body, peVint(dataSize)...)
	}
	body = append(body, fields...)
	sized := append(peVint(uint64(len(body))), body...)
	var crc [4]byte
	binary.LittleEndian.PutUint32(crc[:], crc32.ChecksumIEEE(sized))
	return append(crc[:], sized...)
}

// peRarPiece is the part of one file that lives in one volume.
type peRarPiece struct {
	file     peRarFile
	data     []byte
	fromPrev bool
	next     bool
}

func peRarFileHeader(p peRarPiece) []byte {
	crc := crc32.ChecksumIEEE(p.file.Data)
	if p.next {
		crc = crc32.ChecksumIEEE(p.data)
	}
	f := peVint(peRarFileMtime | peRarFileCRC)
	f = append(f, peVint(uint64(len(p.file.Data)))...)
	f = append(f, peVint(0o100644)...)
	f = binary.LittleEndian.AppendUint32(f, 1_700_000_000) // mtime
	f = binary.LittleEndian.AppendUint32(f, crc)
	f = append(f, peVint(0)...) // version 0, method 0 (store)
	f = append(f, peVint(1)...) // host OS: Unix
	f = append(f, peVint(uint64(len(p.file.Name)))...)
	f = append(f, p.file.Name...)

	var hflags uint64
	if p.fromPrev {
		hflags |= peRarHFFromPrev
	}
	if p.next {
		hflags |= peRarHFContinues
	}
	return append(peRarHeader(peRarHeaderFile, hflags, uint64(len(p.data)), f), p.data...)
}

// peBuildRAR5Volumes builds a RAR5 set; volData is the most file data
// bytes a volume holds. A file that does not fit is split over volumes.
func peBuildRAR5Volumes(files []peRarFile, volData int) [][]byte {
	vols := [][]peRarPiece{nil}
	room := volData
	for _, e := range files {
		data, first := e.Data, true
		for len(data) > 0 {
			if room == 0 {
				vols = append(vols, nil)
				room = volData
			}
			n := min(len(data), room)
			p := peRarPiece{file: e, data: data[:n], fromPrev: !first, next: n < len(data)}
			vols[len(vols)-1] = append(vols[len(vols)-1], p)
			data, room, first = data[n:], room-n, false
		}
	}
	out := make([][]byte, len(vols))
	for i, pieces := range vols {
		var b bytes.Buffer
		b.Write(peRarSignature)
		arc := uint64(peRarArcVolume)
		if i > 0 {
			arc |= peRarArcVolNumber
		}
		fields := peVint(arc)
		if i > 0 {
			fields = append(fields, peVint(uint64(i))...)
		}
		b.Write(peRarHeader(peRarHeaderMain, 0, 0, fields))
		for _, p := range pieces {
			b.Write(peRarFileHeader(p))
		}
		var end uint64
		if i < len(vols)-1 {
			end |= peRarEndNotLast
		}
		b.Write(peRarHeader(peRarHeaderEnd, 0, 0, peVint(end)))
		out[i] = b.Bytes()
	}
	return out
}

// peWriteRAR5Set writes base.part1.rar, base.part2.rar, … to dir and
// returns their names.
func peWriteRAR5Set(t *testing.T, dir, base string, files []peRarFile, volData int) []string {
	t.Helper()
	vols := peBuildRAR5Volumes(files, volData)
	names := make([]string, len(vols))
	for i, v := range vols {
		names[i] = fmt.Sprintf("%s.part%d.rar", base, i+1)
		peWrite(t, dir, names[i], v)
	}
	return names
}
