package api

// Tests for mode=queue (docs/specs/sabnzbd.md "mode=queue (list)" and
// "mode=queue&name=delete").

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"downstream/internal/store"
)

// jsonEqual reports whether two JSON documents hold the same value.
func jsonEqual(t *testing.T, a, b string) bool {
	t.Helper()
	var va, vb any
	if err := json.Unmarshal([]byte(a), &va); err != nil {
		t.Fatalf("invalid JSON %q: %v", a, err)
	}
	if err := json.Unmarshal([]byte(b), &vb); err != nil {
		t.Fatalf("invalid JSON %q: %v", b, err)
	}
	return reflect.DeepEqual(va, vb)
}

// wantIDsAnyOrder fails unless got and want hold the same ids.
func wantIDsAnyOrder(t *testing.T, what string, got, want []string) {
	t.Helper()
	g, w := slices.Clone(got), slices.Clone(want)
	slices.Sort(g)
	slices.Sort(w)
	if !slices.Equal(g, w) {
		t.Errorf("%s = %v, want %v", what, got, want)
	}
}

// sabnzbd.md "mode=queue (list)": the wrapper key is always there and
// "slots" is an empty array, never null: a null makes Sonarr's poll throw.
func TestSabnzbdQueueEmpty(t *testing.T) {
	env := newEnv(t, envOpts{})
	res := env.sabGet(t, env.sabKey(t), "queue", "start", "0", "limit", "0")
	obj := res.want(t, http.StatusOK).object(t)
	_, slots := sabWrapper(t, obj, "queue")
	if len(slots) != 0 {
		t.Errorf("slots = %v, want none", slots)
	}
	if w, _ := obj["queue"].(map[string]any); w["paused"] != false {
		t.Errorf("queue.paused = %v, want false", w["paused"])
	}
	if got := string(res.Body); !jsonEqual(t, got, `{"queue":{"paused":false,"slots":[]}}`) {
		t.Errorf("body = %s, want {\"queue\":{\"paused\":false,\"slots\":[]}}", got)
	}
}

// sabnzbd.md "mode=queue (list)": one slot per job in queue order; mb and
// mbleft are strings with two decimals (MiB), percentage is an integer
// string, index is the queue position, timeleft is a string, priority is
// "Normal", cat is "*" or the lower-case name.
func TestSabnzbdQueueSlots(t *testing.T) {
	env := newEnv(t, envOpts{})
	const mib = 1 << 20
	a := env.addSabJob(t, "Alpha.S01E01.1080p.WEB-DL-GRP", "", 123456789, false) // 117.7375... MiB: rounds to .74
	b := env.addSabJob(t, "Beta.S01E02.1080p.WEB-DL-GRP", "TV", 5*mib, true)
	c := env.addSabJob(t, "Gamma.2024.1080p.BluRay-GRP", "Movies", 3*mib/2, false)

	slots, paused := env.sabQueueSlots(t, "start", "0", "limit", "0")
	if paused {
		t.Error("queue.paused = true, want false")
	}
	want := []struct {
		id, name, cat, mb, status string
	}{
		{a, "Alpha.S01E01.1080p.WEB-DL-GRP", "*", "117.74", "Queued"},
		{b, "Beta.S01E02.1080p.WEB-DL-GRP", "tv", "5.00", "Paused"},
		{c, "Gamma.2024.1080p.BluRay-GRP", "movies", "1.50", "Queued"},
	}
	if len(slots) != len(want) {
		t.Fatalf("got %d slots, want %d: %v", len(slots), len(want), slotIDs(slots))
	}
	for i, w := range want {
		s := slots[i]
		what := fmt.Sprintf("slot %d", i)
		if s["nzo_id"] != w.id {
			t.Errorf("%s.nzo_id = %v, want %s (queue order)", what, s["nzo_id"], w.id)
		}
		if s["filename"] != w.name {
			t.Errorf("%s.filename = %v, want %q", what, s["filename"], w.name)
		}
		if s["cat"] != w.cat {
			t.Errorf("%s.cat = %v, want %q", what, s["cat"], w.cat)
		}
		// Nothing is downloaded yet: mbleft is the size, percentage 0.
		if s["mb"] != w.mb || s["mbleft"] != w.mb {
			t.Errorf("%s mb/mbleft = %v/%v, want %q/%q", what, s["mb"], s["mbleft"], w.mb, w.mb)
		}
		if s["percentage"] != "0" {
			t.Errorf("%s.percentage = %v, want \"0\"", what, s["percentage"])
		}
		if s["index"] != float64(i) {
			t.Errorf("%s.index = %v, want %d (the queue position)", what, s["index"], i)
		}
		if s["status"] != w.status {
			t.Errorf("%s.status = %v, want %q", what, s["status"], w.status)
		}
		// Unknown ETA, or a job that is not downloading.
		if s["timeleft"] != "0:00:00" {
			t.Errorf("%s.timeleft = %v, want \"0:00:00\"", what, s["timeleft"])
		}
		if s["priority"] != "Normal" {
			t.Errorf("%s.priority = %v, want Normal", what, s["priority"])
		}
	}

	// The same list without start and limit.
	if got := slotIDs(first(env.sabQueueSlots(t))); !slices.Equal(got, []string{a, b, c}) {
		t.Errorf("queue without start and limit = %v, want %v", got, []string{a, b, c})
	}
}

func first[A, B any](a A, _ B) A { return a }

// sabnzbd.md "mode=queue (list)": paused is the whole queue.
func TestSabnzbdQueuePaused(t *testing.T) {
	env := newEnv(t, envOpts{})
	id := env.addSabJob(t, "Pausing.Release", "", 1<<20, false)

	env.send(t, http.MethodPatch, "/api/queue", `{"paused":true}`).wantNoContent(t)
	slots, paused := env.sabQueueSlots(t)
	if !paused {
		t.Error("queue.paused = false after PATCH /api/queue {paused:true}, want true")
	}
	if got := slotIDs(slots); !slices.Equal(got, []string{id}) {
		t.Errorf("slots = %v, want the job to stay listed", got)
	}

	env.send(t, http.MethodPatch, "/api/queue", `{"paused":false}`).wantNoContent(t)
	if _, paused := env.sabQueueSlots(t); paused {
		t.Error("queue.paused = true after resume, want false")
	}
}

// sabnzbd.md "mode=queue (list)": "Every job still in Downstream's queue,
// post-processing included". A job that finished downloading and waits in
// post-processing is listed as Verifying with nothing left to download.
func TestSabnzbdQueueListsPostProcessing(t *testing.T) {
	post := newFakePost(nil, 1) // the first stage of every call waits
	t.Cleanup(post.open)
	env := newEnv(t, envOpts{postProc: post})
	f := newTestFile("held.bin", 3<<19, 1<<18, 71)
	env.fakeServer(t, "news", true, f)
	id := env.addJob(t, "Held.In.Post", buildNZB(t, "", f), false).ID
	env.waitJob(t, id, "post-processing to start", func(j store.Job) bool { return j.State == store.StateVerifying })

	slots, _ := env.sabQueueSlots(t)
	s := slotByID(t, slots, id)
	wantMB := fmt.Sprintf("%.2f", float64(f.nzbBytes())/(1<<20))
	if s["status"] != "Verifying" {
		t.Errorf("status = %v, want Verifying", s["status"])
	}
	if s["mb"] != wantMB {
		t.Errorf("mb = %v, want %q", s["mb"], wantMB)
	}
	if s["mbleft"] != "0.00" {
		t.Errorf("mbleft = %v, want \"0.00\"", s["mbleft"])
	}
	if s["percentage"] != "100" {
		t.Errorf("percentage = %v, want \"100\"", s["percentage"])
	}
	if s["timeleft"] != "0:00:00" {
		t.Errorf("timeleft = %v, want \"0:00:00\" for a job that is not downloading", s["timeleft"])
	}
}

// queueOf5 adds five jobs named Q0 to Q4 in the categories Default, TV,
// Movies, TV and Default and returns their ids in queue order.
func (e *testEnv) queueOf5(t *testing.T) []string {
	t.Helper()
	cats := []string{"", "TV", "Movies", "TV", ""}
	ids := make([]string, len(cats))
	for i, c := range cats {
		ids[i] = e.addSabJob(t, fmt.Sprintf("Q%d", i), c, int64(i+1)<<20, false)
	}
	return ids
}

// sabnzbd.md "mode=queue (list)": category filters case-insensitively, a
// comma list is allowed, "*" is Default; the empty slots stay an array.
func TestSabnzbdQueueCategoryFilter(t *testing.T) {
	env := newEnv(t, envOpts{})
	ids := env.queueOf5(t)
	pick := func(idx ...int) []string {
		out := []string{}
		for _, i := range idx {
			out = append(out, ids[i])
		}
		return out
	}
	tests := []struct {
		name     string
		kv       []string
		wantJobs []string
	}{
		{"no category", nil, pick(0, 1, 2, 3, 4)},
		{"empty category", []string{"category", ""}, pick(0, 1, 2, 3, 4)},
		{"single", []string{"category", "tv"}, pick(1, 3)},
		{"upper case", []string{"category", "TV"}, pick(1, 3)},
		{"movies", []string{"category", "movies"}, pick(2)},
		{"comma list", []string{"category", "tv,movies"}, pick(1, 2, 3)},
		{"comma list in the other order keeps the queue order", []string{"category", "movies,tv"}, pick(1, 2, 3)},
		{"Default", []string{"category", "*"}, pick(0, 4)},
		{"Default and a category", []string{"category", "*,tv"}, pick(0, 1, 3, 4)},
		{"a category twice", []string{"category", "tv,TV"}, pick(1, 3)},
		{"no job has it", []string{"category", "nosuch"}, pick()},
		{"as Sonarr asks", []string{"start", "0", "limit", "0", "category", "tv"}, pick(1, 3)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			slots, _ := env.sabQueueSlots(t, tt.kv...)
			if got := slotIDs(slots); !slices.Equal(got, tt.wantJobs) {
				t.Errorf("slots = %v, want %v", got, tt.wantJobs)
			}
		})
	}
}

// sabnzbd.md "mode=queue (list)": start (default 0) and limit (0 means all)
// page the list. Ambiguity: the category filter is applied first, then the
// page is cut from the filtered list (as the history store filter does).
func TestSabnzbdQueuePaging(t *testing.T) {
	env := newEnv(t, envOpts{})
	ids := env.queueOf5(t)
	tests := []struct {
		name string
		kv   []string
		want []int
	}{
		{"start 0 limit 0 is everything", []string{"start", "0", "limit", "0"}, []int{0, 1, 2, 3, 4}},
		{"neither", nil, []int{0, 1, 2, 3, 4}},
		{"limit only", []string{"limit", "2"}, []int{0, 1}},
		{"start only", []string{"start", "2"}, []int{2, 3, 4}},
		{"middle page", []string{"start", "1", "limit", "2"}, []int{1, 2}},
		{"limit 0 after start is the rest", []string{"start", "3", "limit", "0"}, []int{3, 4}},
		{"limit over the end", []string{"start", "3", "limit", "10"}, []int{3, 4}},
		{"last one", []string{"start", "4", "limit", "1"}, []int{4}},
		{"start at the end", []string{"start", "5", "limit", "0"}, nil},
		{"start past the end", []string{"start", "10", "limit", "5"}, nil},
		{"filter, then page", []string{"category", "tv", "start", "1", "limit", "1"}, []int{3}},
		{"filter Default, then page", []string{"category", "*", "start", "1"}, []int{4}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			slots, _ := env.sabQueueSlots(t, tt.kv...)
			want := []string{}
			for _, i := range tt.want {
				want = append(want, ids[i])
			}
			if got := slotIDs(slots); !slices.Equal(got, want) {
				t.Errorf("slots = %v, want %v", got, want)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Delete.

// sabnzbd.md "mode=queue&name=delete": value is one job id or a comma list;
// the job leaves the queue; del_files=1 deletes its incomplete folder (as
// DELETE /api/queue/{id}?deleteFiles=true), del_files=0 keeps it; any other
// del_files counts as 0; an unknown id is skipped and the answer is still
// {"status": true} with the ids that were removed.
func TestSabnzbdQueueDelete(t *testing.T) {
	tests := []struct {
		name string
		// value builds the value parameter from the three job ids.
		value    func(ids []string) string
		delFiles string // "" leaves the parameter out
		removed  []int
		dirGone  []int
	}{
		{"one job, del_files=0", func(ids []string) string { return ids[1] }, "0", []int{1}, nil},
		{"one job, del_files=1", func(ids []string) string { return ids[1] }, "1", []int{1}, []int{1}},
		{"one job, no del_files", func(ids []string) string { return ids[1] }, "", []int{1}, nil},
		// Anything but 0 and 1 is treated as 0.
		{"del_files=2", func(ids []string) string { return ids[1] }, "2", []int{1}, nil},
		{"del_files=true", func(ids []string) string { return ids[1] }, "true", []int{1}, nil},
		{"del_files empty", func(ids []string) string { return ids[1] }, " ", []int{1}, nil},
		{"comma list, del_files=1", func(ids []string) string { return ids[0] + "," + ids[2] }, "1", []int{0, 2}, []int{0, 2}},
		{"comma list, del_files=0", func(ids []string) string { return ids[0] + "," + ids[2] }, "0", []int{0, 2}, nil},
		{"unknown id", func([]string) string { return "SABnzbd_nzo_nosuchid" }, "1", nil, nil},
		{"known and unknown ids", func(ids []string) string { return "nosuchid," + ids[2] }, "1", []int{2}, []int{2}},
		{"empty parts in the list", func(ids []string) string { return "," + ids[0] + ",," }, "0", []int{0}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newEnv(t, envOpts{})
			ids := env.addJobs(t, 3)
			markers := make([]string, len(ids))
			for i, id := range ids {
				dir := env.jobDir(t, id)
				if err := os.MkdirAll(dir, 0o750); err != nil {
					t.Fatalf("create job dir: %v", err)
				}
				markers[i] = filepath.Join(dir, "partial.bin")
				if err := os.WriteFile(markers[i], []byte("partial"), 0o600); err != nil {
					t.Fatalf("write %s: %v", markers[i], err)
				}
			}
			kv := []string{"name", "delete", "value", tt.value(ids)}
			if tt.delFiles != "" {
				kv = append(kv, "del_files", tt.delFiles)
			}
			obj := env.sab(t, "queue", kv...)
			wantSabOK(t, obj)

			var removedIDs, remaining []string
			for i, id := range ids {
				if slices.Contains(tt.removed, i) {
					removedIDs = append(removedIDs, id)
				} else {
					remaining = append(remaining, id)
				}
			}
			if got := sabIDs(t, obj); len(removedIDs) > 0 || len(got) > 0 {
				wantIDsAnyOrder(t, "nzo_ids", got, removedIDs)
			}
			if got := env.queueIDs(t); !slices.Equal(got, remaining) {
				t.Errorf("GET /api/queue = %v, want %v", got, remaining)
			}
			slots, _ := env.sabQueueSlots(t)
			if got := slotIDs(slots); !slices.Equal(got, remaining) {
				t.Errorf("SABnzbd queue = %v, want %v", got, remaining)
			}
			for i, m := range markers {
				if slices.Contains(tt.dirGone, i) {
					wantGone(t, m)
				} else {
					wantExists(t, m)
				}
			}
		})
	}
}

// sabnzbd.md "mode=queue&name=delete": a job id that is not in the queue is
// skipped. A finished job is not touched: its history entry stays in both
// lists (Sonarr must keep seeing a completed job until it deletes it).
func TestSabnzbdQueueDeleteSkipsFinishedJobs(t *testing.T) {
	env := newEnv(t, envOpts{})
	done := env.seedHistory(t, histSpec{name: "Finished.Release", output: filepath.Join(env.paths.Completed, "Finished.Release")})
	wantSabOK(t, env.sab(t, "queue", "name", "delete", "value", done.ID, "del_files", "1"))

	if slots := env.sabHistorySlots(t); len(slots) != 1 || slots[0]["nzo_id"] != done.ID {
		t.Errorf("SABnzbd history = %v, want the finished job to stay", slotIDs(slots))
	}
	if env.historyItem(t, done.ID) == nil {
		t.Error("GET /api/history lost the finished job")
	}
}
