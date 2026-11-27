package api

// Tests for mode=history (docs/specs/sabnzbd.md "mode=history (list)" and
// "mode=queue&name=delete and mode=history&name=delete").

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"downstream/internal/engine"
	"downstream/internal/nntp/nntptest"
	"downstream/internal/store"
)

// sabnzbd.md "mode=history (list)": the wrapper and "slots" are always
// there, also when empty.
func TestSabnzbdHistoryEmpty(t *testing.T) {
	env := newEnv(t, envOpts{})
	res := env.sabGet(t, env.sabKey(t), "history", "start", "0", "limit", "60")
	obj := res.want(t, http.StatusOK).object(t)
	_, slots := sabWrapper(t, obj, "history")
	if len(slots) != 0 {
		t.Errorf("slots = %v, want none", slots)
	}
	if !strings.Contains(string(res.Body), `"slots":[]`) {
		t.Errorf("body = %s, want \"slots\":[] (never null)", res.Body)
	}
}

// sabnzbd.md "mode=history (list)": the fields of a completed and a failed
// slot, newest first. fail_message is the history entry's FailureReason ("" when
// completed); storage is the output path of a completed job and "" for a
// failed one; bytes and download_time are integers (SizeBytes in bytes,
// Duration in seconds).
func TestSabnzbdHistorySlots(t *testing.T) {
	env := newEnv(t, envOpts{})
	out := filepath.Join(env.paths.Completed, "TV", "Done.Show.S01E01")
	outDefault := filepath.Join(env.paths.Completed, "Done.Movie")
	done := env.seedHistory(t, histSpec{name: "Done.Show.S01E01", category: "TV", at: histBase, output: out})
	failed := env.seedHistory(t, histSpec{name: "Failed.Show.S01E02", category: "TV", status: store.StateFailed, at: histBase.Add(time.Minute)})
	movie := env.seedHistory(t, histSpec{name: "Done.Movie", at: histBase.Add(2 * time.Minute), output: outDefault})

	slots := env.sabHistorySlots(t, "start", "0", "limit", "60")
	if got, want := slotIDs(slots), []string{movie.ID, failed.ID, done.ID}; !slices.Equal(got, want) {
		t.Fatalf("slots = %v, want %v (newest first)", got, want)
	}
	tests := []struct {
		id, name, category, status, failMessage, storage string
	}{
		// The Default category is "*" here as in the queue and in get_config.
		{movie.ID, "Done.Movie", "*", "Completed", "", outDefault},
		{failed.ID, "Failed.Show.S01E02", "tv", "Failed", "Repair failed: Failed.Show.S01E02", ""},
		{done.ID, "Done.Show.S01E01", "tv", "Completed", "", out},
	}
	for i, tt := range tests {
		s := slots[i]
		if s["nzo_id"] != tt.id || s["name"] != tt.name {
			t.Errorf("slot %d = %v / %v, want %s / %s", i, s["nzo_id"], s["name"], tt.id, tt.name)
		}
		if s["category"] != tt.category {
			t.Errorf("slot %d category = %v, want %q", i, s["category"], tt.category)
		}
		if s["status"] != tt.status {
			t.Errorf("slot %d status = %v, want %q", i, s["status"], tt.status)
		}
		if s["fail_message"] != tt.failMessage {
			t.Errorf("slot %d fail_message = %v, want %q", i, s["fail_message"], tt.failMessage)
		}
		if s["storage"] != tt.storage {
			t.Errorf("slot %d storage = %v, want %q", i, s["storage"], tt.storage)
		}
		// seedHistory: SizeBytes 123456, Duration 95 s.
		if s["bytes"] != float64(123456) {
			t.Errorf("slot %d bytes = %v, want 123456", i, s["bytes"])
		}
		if s["download_time"] != float64(95) {
			t.Errorf("slot %d download_time = %v, want 95", i, s["download_time"])
		}
	}
}

// The same fields for jobs that really went through the engine: one is
// completed, one fails in the repair stage. The values must match what
// GET /api/history reports for them.
func TestSabnzbdHistoryFromTheEngine(t *testing.T) {
	post := newFakePost(map[string]store.JobState{"Bad.Job": store.StateRepairing}, 0)
	env := newEnv(t, envOpts{postProc: post})
	good := newTestFile("good.bin", 4096, 2048, 81)
	bad := newTestFile("bad.bin", 4096, 2048, 82)
	env.fakeServer(t, "news", true, good, bad)

	add := func(name, category string, f testFile) string {
		v, err := env.eng.AddNZB(t.Context(), engine.AddRequest{
			Name: name, Data: buildNZB(t, "", f), Category: category, Source: store.SourceUpload,
		})
		if err != nil {
			t.Fatalf("Engine.AddNZB(%s): %v", name, err)
		}
		env.waitTerminal(t, v.ID)
		env.waitInHistory(t, v.ID)
		return v.ID
	}
	goodID := add("Good.Job", "TV", good)
	badID := add("Bad.Job", "TV", bad)

	slots := env.sabHistorySlots(t, "start", "0", "limit", "60")
	if got, want := slotIDs(slots), []string{badID, goodID}; !slices.Equal(got, want) {
		t.Fatalf("slots = %v, want %v (newest first)", got, want)
	}

	g, b := slotByID(t, slots, goodID), slotByID(t, slots, badID)
	rest := env.historyItem(t, goodID)
	if g["status"] != "Completed" || g["fail_message"] != "" || g["category"] != "tv" || g["name"] != "Good.Job" {
		t.Errorf("completed slot = %v", g)
	}
	outPath, _ := rest["outputPath"].(string)
	if outPath == "" || g["storage"] != outPath || !filepath.IsAbs(outPath) {
		t.Errorf("completed storage = %v, want the absolute output path %q of GET /api/history", g["storage"], outPath)
	}
	if g["bytes"] != rest["sizeBytes"] {
		t.Errorf("completed bytes = %v, want %v", g["bytes"], rest["sizeBytes"])
	}

	restBad := env.historyItem(t, badID)
	reason, _ := restBad["failureReason"].(string)
	if b["status"] != "Failed" || reason == "" || b["fail_message"] != reason {
		t.Errorf("failed slot = %v, want status Failed and fail_message %q", b, reason)
	}
	if b["storage"] != "" {
		t.Errorf("failed storage = %v, want \"\"", b["storage"])
	}
	if got := slotIDs(first(env.sabQueueSlots(t))); len(got) != 0 {
		t.Errorf("queue = %v, want finished jobs out of it", got)
	}
}

// seedFive seeds H0 to H4 finished one minute apart in the categories
// Default, TV, Movies, TV, Default and returns their ids oldest first.
func (e *testEnv) seedFive(t *testing.T) []string {
	t.Helper()
	cats := []string{"", "TV", "Movies", "TV", ""}
	ids := make([]string, len(cats))
	for i, c := range cats {
		ids[i] = e.seedHistory(t, histSpec{
			name: fmt.Sprintf("H%d", i), category: c, at: histBase.Add(time.Duration(i) * time.Minute),
			output: filepath.Join(e.paths.Completed, fmt.Sprintf("H%d", i)),
		}).ID
	}
	return ids
}

// sabnzbd.md "mode=history (list)": category filters as in the queue (case-
// insensitive, comma list, "*" is Default); start and limit page by offset
// (Sonarr sends start=0&limit=60), limit 0 is all. Ambiguity: the filter is
// applied before the page is cut.
func TestSabnzbdHistoryFilterAndPaging(t *testing.T) {
	env := newEnv(t, envOpts{})
	ids := env.seedFive(t)
	// Newest first: H4 H3 H2 H1 H0.
	tests := []struct {
		name string
		kv   []string
		want []int // indexes into ids
	}{
		{"as Sonarr asks", []string{"start", "0", "limit", "60"}, []int{4, 3, 2, 1, 0}},
		{"no parameters", nil, []int{4, 3, 2, 1, 0}},
		{"limit 0 is all", []string{"start", "0", "limit", "0"}, []int{4, 3, 2, 1, 0}},
		{"first page", []string{"start", "0", "limit", "2"}, []int{4, 3}},
		{"middle page", []string{"start", "1", "limit", "3"}, []int{3, 2, 1}},
		{"last page is short", []string{"start", "3", "limit", "10"}, []int{1, 0}},
		{"start with limit 0 is the rest", []string{"start", "2", "limit", "0"}, []int{2, 1, 0}},
		{"start past the end", []string{"start", "5", "limit", "10"}, nil},
		{"category", []string{"category", "tv"}, []int{3, 1}},
		{"category in upper case", []string{"category", "TV"}, []int{3, 1}},
		{"category list", []string{"category", "movies,tv"}, []int{3, 2, 1}},
		{"Default", []string{"category", "*"}, []int{4, 0}},
		{"Default and a category", []string{"category", "*,movies"}, []int{4, 2, 0}},
		{"unknown category", []string{"category", "nosuch"}, nil},
		{"filter, then page", []string{"category", "tv", "start", "1", "limit", "1"}, []int{1}},
		{"Default, then page", []string{"category", "*", "start", "1", "limit", "5"}, []int{0}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			want := []string{}
			for _, i := range tt.want {
				want = append(want, ids[i])
			}
			if got := slotIDs(env.sabHistorySlots(t, tt.kv...)); !slices.Equal(got, want) {
				t.Errorf("slots = %v, want %v", got, want)
			}
		})
	}
}

// restHistoryItem returns GET /api/history's item for the id, or fails.
func (e *testEnv) restHistoryItem(t *testing.T, id string) map[string]any {
	t.Helper()
	it := e.historyItem(t, id)
	if it == nil {
		t.Fatalf("GET /api/history does not list %s", id)
	}
	return it
}

// sabnzbd.md "history&name=delete": the entry is archived, never deleted,
// whatever archive says. It leaves this API's history list but stays in
// Downstream's own (GET /api/history), unchanged. del_files=1 never deletes
// a completed job's output folder; for a failed job it deletes the folder
// in the incomplete path.
func TestSabnzbdHistoryDelete(t *testing.T) {
	tests := []struct {
		name    string
		failed  bool // the deleted job is the failed one
		kv      []string
		dirGone bool // the failed job's folder in the incomplete path is deleted
	}{
		// What Sonarr sends after it imported a completed item and deleted
		// the output itself (S-core DownloadEventHub.cs): del_files=1&archive=1.
		{name: "completed, del_files=1 archive=1", kv: []string{"del_files", "1", "archive", "1"}},
		{name: "completed, del_files=1 archive=0", kv: []string{"del_files", "1", "archive", "0"}},
		{name: "completed, del_files=0 archive=0", kv: []string{"del_files", "0", "archive", "0"}},
		{name: "completed, del_files=0 archive=1", kv: []string{"del_files", "0", "archive", "1"}},
		{name: "completed, only the value", kv: nil},
		// What Sonarr sends for a failed item: del_files=1&archive=0.
		{name: "failed, del_files=1 archive=0", failed: true, kv: []string{"del_files", "1", "archive", "0"}, dirGone: true},
		{name: "failed, del_files=1 archive=1", failed: true, kv: []string{"del_files", "1", "archive", "1"}, dirGone: true},
		{name: "failed, del_files=0 archive=0", failed: true, kv: []string{"del_files", "0", "archive", "0"}},
		{name: "failed, del_files=0 archive=1", failed: true, kv: []string{"del_files", "0", "archive", "1"}},
		{name: "failed, no del_files", failed: true, kv: []string{"archive", "0"}},
		// Anything but 0 and 1 counts as 0.
		{name: "failed, del_files=2", failed: true, kv: []string{"del_files", "2", "archive", "0"}},
		{name: "failed, del_files=true", failed: true, kv: []string{"del_files", "true"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newEnv(t, envOpts{})
			doneOut := mkTree(t, filepath.Join(env.paths.Completed, "TV", "Done.Release"))
			done := env.seedHistory(t, histSpec{name: "Done.Release", category: "TV", at: histBase, output: doneOut})
			bad := env.seedHistory(t, histSpec{name: "Bad.Release", category: "TV", status: store.StateFailed, at: histBase.Add(time.Minute)})
			badDir := mkTree(t, filepath.Join(env.paths.Incomplete, bad.Dir))
			other := env.seedHistory(t, histSpec{name: "Other.Release", at: histBase.Add(2 * time.Minute), output: mkTree(t, filepath.Join(env.paths.Completed, "Other.Release"))})

			target := done.ID
			if tt.failed {
				target = bad.ID
			}
			before := env.restHistoryItem(t, target)
			otherBefore := env.restHistoryItem(t, other.ID)

			obj := env.sab(t, "history", append([]string{"name", "delete", "value", target}, tt.kv...)...)
			wantSabOK(t, obj)
			if got := sabIDs(t, obj); !slices.Equal(got, []string{target}) {
				t.Errorf("nzo_ids = %v, want [%s]", got, target)
			}

			// Out of this API's list ...
			for _, s := range env.sabHistorySlots(t) {
				if s["nzo_id"] == target {
					t.Errorf("SABnzbd history still lists %s", target)
				}
			}
			if got := slotIDs(env.sabHistorySlots(t)); !slices.Contains(got, other.ID) {
				t.Errorf("SABnzbd history = %v, want %s to stay", got, other.ID)
			}
			// ... but still in Downstream's own, as before.
			if after := env.restHistoryItem(t, target); !reflect.DeepEqual(after, before) {
				t.Errorf("GET /api/history item changed:\nbefore %v\nafter  %v", before, after)
			}
			if after := env.restHistoryItem(t, other.ID); !reflect.DeepEqual(after, otherBefore) {
				t.Errorf("another item changed:\nbefore %v\nafter  %v", otherBefore, after)
			}

			// Files: the completed output is never deleted.
			wantExists(t, doneOut)
			wantExists(t, filepath.Join(doneOut, "movie.mkv"))
			if tt.failed && tt.dirGone {
				wantGone(t, badDir)
			} else if tt.failed {
				wantExists(t, badDir)
			}
			wantExists(t, filepath.Join(env.paths.Completed, "Other.Release"))
		})
	}
}

// sabnzbd.md "history&name=delete": value may be a comma list; an unknown id
// is skipped and the answer is still {"status": true}; an id that is not in
// the history changes nothing.
func TestSabnzbdHistoryDeleteList(t *testing.T) {
	env := newEnv(t, envOpts{})
	ids := env.seedFive(t)
	queued := env.addSabJob(t, "Still.Queued", "", 1<<20, false)

	t.Run("unknown id only", func(t *testing.T) {
		wantSabOK(t, env.sab(t, "history", "name", "delete", "value", "SABnzbd_nzo_nosuchid", "archive", "0"))
		if got := slotIDs(env.sabHistorySlots(t)); len(got) != 5 {
			t.Errorf("SABnzbd history = %v, want all five", got)
		}
	})
	t.Run("a job in the queue is not a history entry", func(t *testing.T) {
		env.sabGet(t, env.sabKey(t), "history", "name", "delete", "value", queued, "del_files", "1").want(t, http.StatusOK).object(t)
		if got := env.queueIDs(t); !slices.Equal(got, []string{queued}) {
			t.Errorf("queue = %v, want the queued job to stay", got)
		}
		if got := len(env.sabHistorySlots(t)); got != 5 {
			t.Errorf("SABnzbd history has %d entries, want 5", got)
		}
	})
	t.Run("known and unknown ids", func(t *testing.T) {
		obj := env.sab(t, "history", "name", "delete", "value", ids[0]+",nosuchid,"+ids[2], "del_files", "0", "archive", "1")
		wantSabOK(t, obj)
		wantIDsAnyOrder(t, "nzo_ids", sabIDs(t, obj), []string{ids[0], ids[2]})
		if got, want := slotIDs(env.sabHistorySlots(t)), []string{ids[4], ids[3], ids[1]}; !slices.Equal(got, want) {
			t.Errorf("SABnzbd history = %v, want %v", got, want)
		}
		for _, id := range ids {
			env.restHistoryItem(t, id)
		}
	})
	t.Run("an archived entry again", func(t *testing.T) {
		wantSabOK(t, env.sab(t, "history", "name", "delete", "value", ids[0]))
		env.restHistoryItem(t, ids[0])
		if got := len(env.sabHistorySlots(t)); got != 3 {
			t.Errorf("SABnzbd history has %d entries, want 3", got)
		}
	})
}

// docs/api.md "SABnzbd API", History: an archived entry "can be retried or
// deleted there as usual" (GET /api/history, DELETE /api/history/{id}).
func TestSabnzbdArchivedEntryCanBeDeletedInDownstream(t *testing.T) {
	env := newEnv(t, envOpts{})
	ids := env.seedFive(t)
	wantSabOK(t, env.sab(t, "history", "name", "delete", "value", ids[1], "archive", "1"))
	env.restHistoryItem(t, ids[1])

	env.send(t, http.MethodDelete, "/api/history/"+ids[1], nil).wantNoContent(t)
	if env.historyItem(t, ids[1]) != nil {
		t.Error("GET /api/history still lists the entry deleted in Downstream")
	}
	if got := len(env.sabHistorySlots(t)); got != 4 {
		t.Errorf("SABnzbd history has %d entries, want 4", got)
	}
}

// sabnzbd.md "history&name=delete" and ROADMAP M7: Sonarr deletes a failed
// item with del_files=1, which removes its folder in the incomplete path.
// The entry stays in Downstream's history, and "Retry download" from there
// (POST /api/history/{id}/retry) must then fetch every segment again instead
// of trusting bitmaps and damage counters of data that is gone
// (store.ForgetDownload). The completed file is the source file again.
//
// The damaged variant is the one that needs ForgetDownload: a job with a
// damaged article that failed before extracting has no "download" retry
// (docs/api.md "History", retryStages), until its data is gone. The broken
// article is replaced on the news server before the retry.
func TestSabnzbdHistoryDeleteThenRetryDownloadsAgain(t *testing.T) {
	for _, damaged := range []bool{false, true} {
		name := "clean download"
		if damaged {
			name = "damaged article"
		}
		t.Run(name, func(t *testing.T) {
			post := newFakePost(map[string]store.JobState{"Redo.Release": store.StateRepairing}, 0)
			env := newEnv(t, envOpts{postProc: post})
			f := newTestFile("redo.bin", 12000, 2000, 91)
			srv := nntptest.Start(t, nntptest.Config{})
			for n, a := range f.Post.Articles {
				body := a.Body
				if damaged && n == 1 {
					body = m5BreakCRC(t, body)
				}
				srv.AddArticle(a.MessageID, body)
			}
			env.storeServer(t, store.ServerInput{Name: "news", Host: srv.Host(), Port: srv.Port(), Connections: 2, Enabled: true})

			id := env.addJob(t, "Redo.Release", buildNZB(t, "", f), false).ID
			if j := env.waitTerminal(t, id); j.State != store.StateFailed {
				t.Fatalf("job ended %q, want failed", j.State)
			}
			env.waitInHistory(t, id)
			dir := env.jobDir(t, id)
			file := filepath.Join(dir, f.Name)
			if _, err := os.Stat(file); err != nil {
				t.Fatalf("first download left no %s: %v", file, err)
			}
			firstBodies := srv.Stats().Commands["BODY"]
			if firstBodies < f.segments() {
				t.Fatalf("first run fetched %d articles, want at least %d", firstBodies, f.segments())
			}
			stages := m5Stages(t, "history item", env.restHistoryItem(t, id))
			if damaged == slices.Contains(stages, "download") {
				t.Fatalf("setup: retryStages = %v, damaged = %v: the download retry must be missing exactly when an article is damaged", stages, damaged)
			}

			// Sonarr removes the failed item: its folder goes, the entry is archived.
			wantSabOK(t, env.sab(t, "history", "name", "delete", "value", id, "del_files", "1", "archive", "0"))
			wantGone(t, dir)
			for _, s := range env.sabHistorySlots(t) {
				if s["nzo_id"] == id {
					t.Fatal("SABnzbd history still lists the deleted entry")
				}
			}
			it := env.restHistoryItem(t, id)
			if it["status"] != "failed" {
				t.Fatalf("GET /api/history item = %v, want it to stay failed", it)
			}
			if got := m5Stages(t, "history item after the delete", it); !slices.Contains(got, "download") {
				t.Fatalf("retryStages after the delete = %v, want download: the downloaded data is gone, so nothing is damaged any more", got)
			}

			if damaged {
				srv.AddArticle(f.Post.Articles[1].MessageID, f.Post.Articles[1].Body)
			}
			wantRetried(t, env.retry(t, id, map[string]string{"stage": "download"}), id, "Redo.Release", "queued")
			post.waitCalls(t, id, 2)
			env.waitJob(t, id, "the retried job to complete", func(j store.Job) bool { return j.State == store.StateCompleted })
			env.waitInHistory(t, id)

			if got, want := fileHash(t, file), sha256.Sum256(f.Data); got != want {
				t.Errorf("after the retry %s has a different SHA-256 than the source file", file)
			}
			if got := srv.Stats().Commands["BODY"] - firstBodies; got < f.segments() {
				t.Errorf("the retry fetched %d articles, want every one of the %d again", got, f.segments())
			}
			// A retry deletes the history row, so the job is listed again
			// once it finishes again (store.ArchiveHistory).
			slots := env.sabHistorySlots(t)
			if s := slotByID(t, slots, id); s["status"] != "Completed" {
				t.Errorf("SABnzbd history status after the retry = %v, want Completed", s["status"])
			}
		})
	}
}

// fileHash returns the SHA-256 of a file.
func fileHash(t *testing.T, path string) [sha256.Size]byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return sha256.Sum256(data)
}
