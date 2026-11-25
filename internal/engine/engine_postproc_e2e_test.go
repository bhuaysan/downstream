package engine_test

// End-to-end tests for the "Done when" of M3 in ROADMAP.md: the real
// engine with the real postproc.Processor and the real par2, unrar and 7z
// against nntptest (docs/postproc.md). Each test skips when its tool is
// not on PATH.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"downstream/internal/store"
)

const (
	peBlock    = 4000
	pePartSize = 8000
)

// peIncompleteEmpty fails the test when the incomplete folder still holds
// files of a finished job.
func peIncompleteEmpty(t *testing.T, env *e2eEnv) {
	t.Helper()
	if _, err := os.Stat(env.paths.Incomplete); err != nil {
		return
	}
	if left := peTree(t, env.paths.Incomplete); len(left) > 0 {
		t.Errorf("incomplete folder still holds %v", left)
	}
}

// A clean download with a par2 set: verify finds nothing wrong, the
// held-back recovery volumes are never fetched, the files are moved to the
// category folder and the par2 files are gone.
func TestPostProcE2ECleanDownload(t *testing.T) {
	par2 := peRequireTool(t, "par2")
	env := e2eNewEnv(t)
	work := t.TempDir()
	movie := e2eData(40_000, 301)
	info := e2eData(3_000, 302)
	peWrite(t, work, "movie.mkv", movie)
	peWrite(t, work, "info.nfo", info)
	pars := peMakePar2(t, work, par2, 8, 2, pePartSize, "movie.mkv", "info.nfo")
	files := append([]e2eFile{peFileFromDisk(t, work, "movie.mkv", pePartSize), peFileFromDisk(t, work, "info.nfo", pePartSize)}, pars...)
	srv := peServer(t, nil, files...)
	env.addServer(t, srv, "Primary", 0, 4)
	cat := peCategory(t, env, "tv", "TV")

	r := peStart(t, env)
	added := peAdd(t, r, "Clean.Download", cat, files...)
	job := peWait(t, env, r, added.ID, store.StateCompleted)

	want := filepath.Join(env.paths.Completed, "TV", "Clean.Download")
	if job.OutputPath != want {
		t.Errorf("OutputPath = %q, want %q", job.OutputPath, want)
	}
	peAssertOutput(t, job.OutputPath, map[string][]byte{"movie.mkv": movie, "info.nfo": info})
	peIncompleteEmpty(t, env)

	// Only the data files and the index were fetched; the volumes stayed
	// held back because verify found nothing to repair.
	base := e2eSegments(files[0], files[1]) + files[2].segments()
	if got := e2eBodies(srv); got != base {
		t.Errorf("server received %d BODY commands, want %d (data and par2 index only)", got, base)
	}
	h := peAssertHistory(t, env, added.ID, store.StateCompleted)
	if h.OutputPath != job.OutputPath {
		t.Errorf("history OutputPath = %q, want %q", h.OutputPath, job.OutputPath)
	}
	logs, err := env.st.JobLog(t.Context(), added.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range logs {
		if l.Level == "error" {
			t.Errorf("job log has an error line in a clean download: %s: %s", l.Stage, l.Message)
		}
	}
}

// peCorrupt builds the data for the repair tests: one 96 000 byte file
// (12 segments, 24 par2 blocks), a small clean file and a par2 set.
type peCorrupt struct {
	files []e2eFile
	data  []byte
	nfo   []byte
	vols  []e2eFile
}

func peNewCorrupt(t *testing.T, par2 string, recovery, nvols int) peCorrupt {
	t.Helper()
	work := t.TempDir()
	c := peCorrupt{data: e2eData(96_000, 311), nfo: e2eData(2_000, 312)}
	peWrite(t, work, "episode.mkv", c.data)
	peWrite(t, work, "episode.nfo", c.nfo)
	pars := peMakePar2(t, work, par2, recovery, nvols, pePartSize, "episode.mkv", "episode.nfo")
	c.files = append([]e2eFile{peFileFromDisk(t, work, "episode.mkv", pePartSize), peFileFromDisk(t, work, "episode.nfo", pePartSize)}, pars...)
	c.vols = pars[1:]
	return c
}

// Two segments (4 par2 blocks) are missing on every server and the
// recovery volumes are held back. Verify asks for 4 blocks, the engine
// fetches exactly one 4-block volume, par2 repairs and the SHA-256 matches.
func TestPostProcE2ERepairWithMissingArticles(t *testing.T) {
	par2 := peRequireTool(t, "par2")
	env := e2eNewEnv(t)
	c := peNewCorrupt(t, par2, 15, 4)
	srv := peServer(t, map[string][]int{"episode.mkv": {4, 9}}, c.files...)
	env.addServer(t, srv, "Primary", 0, 4)

	r := peStart(t, env)
	added := peAdd(t, r, "Repair.Me", "", c.files...)
	job := peWait(t, env, r, added.ID, store.StateCompleted)

	peAssertOutput(t, job.OutputPath, map[string][]byte{"episode.mkv": c.data, "episode.nfo": c.nfo})
	peIncompleteEmpty(t, env)

	// First pass: every article of the data, the nfo and the index (the
	// missing ones are asked for too). Second pass: one volume of 4 blocks.
	var four e2eFile
	for _, v := range c.vols {
		if strings.Contains(v.Name, "+4.par2") {
			four = v
			break
		}
	}
	if four.Name == "" {
		t.Fatal("par2 made no 4-block volume")
	}
	want := e2eSegments(c.files[0], c.files[1], c.files[2]) + four.segments()
	if got := e2eBodies(srv); got != want {
		t.Errorf("server received %d BODY commands, want %d (first pass plus one 4-block volume)", got, want)
	}
	peAssertHistory(t, env, added.ID, store.StateCompleted)
}

// A 7z archive in two volumes, protected by par2, is extracted into the
// category folder; the archive volumes and par2 files are removed.
func TestPostProcE2E7zExtraction(t *testing.T) {
	par2 := peRequireTool(t, "par2")
	sevenZ := peRequireTool(t, "7z", "7zz")
	env := e2eNewEnv(t)
	work := t.TempDir()
	src := t.TempDir()
	video := e2eData(60_000, 321)
	notes := []byte(strings.Repeat("release notes\n", 150))
	peWrite(t, src, "episode.bin", video)
	peWrite(t, src, "notes.txt", notes)
	peRun(t, src, sevenZ, "a", "-bd", "-y", "-mx0", "-v25000b", filepath.Join(work, "pack.7z"), "episode.bin", "notes.txt")
	vols, err := filepath.Glob(filepath.Join(work, "pack.7z.*"))
	if err != nil || len(vols) < 2 {
		t.Fatalf("7z made volumes %v (%v), want at least 2", vols, err)
	}
	var names []string
	var files []e2eFile
	for _, v := range vols {
		names = append(names, filepath.Base(v))
		files = append(files, peFileFromDisk(t, work, filepath.Base(v), pePartSize))
	}
	files = append(files, peMakePar2(t, work, par2, 4, 1, pePartSize, names...)...)
	srv := peServer(t, nil, files...)
	env.addServer(t, srv, "Primary", 0, 4)
	cat := peCategory(t, env, "movies", "Movies")

	r := peStart(t, env)
	added := peAdd(t, r, "Seven.Zip", cat, files...)
	job := peWait(t, env, r, added.ID, store.StateCompleted)

	if want := filepath.Join(env.paths.Completed, "Movies", "Seven.Zip"); job.OutputPath != want {
		t.Errorf("OutputPath = %q, want %q", job.OutputPath, want)
	}
	peAssertOutput(t, job.OutputPath, map[string][]byte{"episode.bin": video, "notes.txt": notes})
	peIncompleteEmpty(t, env)
	peAssertHistory(t, env, added.ID, store.StateCompleted)
}

// A multi-volume RAR5 set (store method, built in Go), protected by par2,
// is extracted with unrar.
func TestPostProcE2ERarExtraction(t *testing.T) {
	par2 := peRequireTool(t, "par2")
	peRequireTool(t, "unrar")
	env := e2eNewEnv(t)
	work := t.TempDir()
	video := e2eData(90_000, 331)
	readme := []byte(strings.Repeat("read me\n", 100))
	names := peWriteRAR5Set(t, work, "pack", []peRarFile{{Name: "movie.bin", Data: video}, {Name: "readme.txt", Data: readme}}, 40_000)
	if len(names) < 3 {
		t.Fatalf("builder made %d volumes, want at least 3", len(names))
	}
	var files []e2eFile
	for _, n := range names {
		files = append(files, peFileFromDisk(t, work, n, pePartSize))
	}
	files = append(files, peMakePar2(t, work, par2, 4, 1, pePartSize, names...)...)
	srv := peServer(t, nil, files...)
	env.addServer(t, srv, "Primary", 0, 4)

	r := peStart(t, env)
	added := peAdd(t, r, "Rar.Set", "", files...)
	job := peWait(t, env, r, added.ID, store.StateCompleted)

	peAssertOutput(t, job.OutputPath, map[string][]byte{"movie.bin": video, "readme.txt": readme})
	peIncompleteEmpty(t, env)
	peAssertHistory(t, env, added.ID, store.StateCompleted)
}

// Four segments (8 blocks) are missing but the set holds only 6 recovery
// blocks. The engine fetches all of them, par2 still cannot repair, and
// the job ends failed with a readable line in its log.
func TestPostProcE2EFailedRepair(t *testing.T) {
	par2 := peRequireTool(t, "par2")
	env := e2eNewEnv(t)
	c := peNewCorrupt(t, par2, 6, 2)
	srv := peServer(t, map[string][]int{"episode.mkv": {2, 4, 6, 8}}, c.files...)
	env.addServer(t, srv, "Primary", 0, 4)

	r := peStart(t, env)
	added := peAdd(t, r, "Too.Damaged", "", c.files...)
	job := peWait(t, env, r, added.ID, store.StateFailed)

	if !strings.Contains(job.FailureReason, "recovery block") {
		t.Errorf("FailureReason = %q, want it to name the missing recovery blocks", job.FailureReason)
	}
	h := peAssertHistory(t, env, added.ID, store.StateFailed)
	if h.FailedStage != store.StateVerifying && h.FailedStage != store.StateRepairing {
		t.Errorf("FailedStage = %q, want verifying or repairing", h.FailedStage)
	}
	if h.FailureReason != job.FailureReason {
		t.Errorf("history FailureReason = %q, want %q", h.FailureReason, job.FailureReason)
	}

	logs, err := env.st.JobLog(t.Context(), added.ID)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, l := range logs {
		if l.Level == "error" && l.Stage == h.FailedStage && strings.TrimSpace(l.Message) != "" {
			found = true
			if !strings.Contains(l.Message, "recovery block") {
				t.Errorf("error line %q does not name the missing recovery blocks", l.Message)
			}
		}
	}
	if !found {
		t.Errorf("job log has no error line for stage %q: %+v", h.FailedStage, logs)
	}

	// A failed job is never moved: its files stay for a retry.
	if left := peTree(t, env.paths.Incomplete); len(left) == 0 {
		t.Error("incomplete folder is empty, want the files of the failed job kept")
	}
	if _, err := os.Stat(filepath.Join(env.paths.Completed, "Too.Damaged")); err == nil {
		t.Error("failed job was moved to the completed folder")
	}
}
