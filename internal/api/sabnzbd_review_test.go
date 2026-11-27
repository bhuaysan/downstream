package api

// Regression tests for two review findings in the SABnzbd API (docs/specs/
// sabnzbd.md "mode=get_config", "mode=addfile and mode=addurl",
// "mode=history"):
//  1. A category with non-ASCII letters is advertised in lower case
//     ("Séries" as "séries"); that label must be accepted and shown
//     everywhere. SQLite's COLLATE NOCASE folds ASCII only, so the store
//     lookup alone is not enough.
//  2. The file name of an addfile upload is untrusted and is cleaned as for
//     POST /api/nzb (nzbName).

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"downstream/internal/store"
)

// nonASCIICategories are the categories the tests create: the stored name
// and the label get_config advertises (sabnzbd.md "mode=get_config": the
// lower-case name).
var nonASCIICategories = []struct{ stored, label string }{
	{"Séries", "séries"},
	{"Hörbücher", "hörbücher"},
	// A capital first letter outside ASCII: neither COLLATE NOCASE nor a
	// comparison of the lower-case label with the stored name matches it.
	{"Ärzte", "ärzte"},
}

// createNonASCIICategories creates the categories of nonASCIICategories.
func (e *testEnv) createNonASCIICategories(t *testing.T) {
	t.Helper()
	for _, c := range nonASCIICategories {
		if _, err := e.st.CreateCategory(t.Context(), store.CategoryInput{Name: c.stored, Folder: c.stored}); err != nil {
			t.Fatalf("store.CreateCategory(%s): %v", c.stored, err)
		}
	}
}

// Finding 1, sabnzbd.md "mode=get_config": the label get_config shows is the
// lower-case name. This is the premise of the other tests and passes today.
func TestSabnzbdNonASCIICategoryLabelInGetConfig(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	env.createNonASCIICategories(t)
	cfg, _ := env.sab(t, "get_config")["config"].(map[string]any)
	cats, _ := cfg["categories"].([]any)
	var got []string
	for _, c := range cats {
		if m, ok := c.(map[string]any); ok {
			got = append(got, str(t, "category", m, "name"))
		}
	}
	for _, c := range nonASCIICategories {
		if !slices.Contains(got, c.label) {
			t.Errorf("get_config categories = %v, want %q in it", got, c.label)
		}
	}
}

// Finding 1, sabnzbd.md "mode=addfile", cat: "compared case-insensitively".
// The label from get_config, the stored name and an upper-case spelling all
// queue the job in the category; the REST queue shows the stored name, the
// SABnzbd slot shows the lower-case label.
func TestSabnzbdAddFileNonASCIICategory(t *testing.T) {
	tests := []struct {
		cat          string
		wantCategory string
		wantSabCat   string
	}{
		{"séries", "Séries", "séries"},
		{"Séries", "Séries", "séries"},
		{"SÉRIES", "Séries", "séries"},
		{"hörbücher", "Hörbücher", "hörbücher"},
		{"Hörbücher", "Hörbücher", "hörbücher"},
		{"HÖRBÜCHER", "Hörbücher", "hörbücher"},
		{"ärzte", "Ärzte", "ärzte"},
		{"Ärzte", "Ärzte", "ärzte"},
		{"ÄRZTE", "Ärzte", "ärzte"},
	}
	for _, tt := range tests {
		t.Run("cat="+tt.cat, func(t *testing.T) {
			env := newEnv(t, envOpts{})
			env.createNonASCIICategories(t)
			data, _ := smallNZB(t, "nonascii", 60)
			id := wantSabAdded(t, env.sabPostFile(t, env.sabKey(t), "name", "Non.Ascii.nzb", data, "cat", tt.cat))
			env.wantSabQueued(t, id, "Non.Ascii", tt.wantCategory, tt.wantSabCat, "queued", "upload")
		})
	}
}

// Finding 1, sabnzbd.md "mode=addfile", cat Deviation: a name that matches no
// category (not even case-folded) is still refused, also with non-ASCII
// letters, and nothing is queued.
func TestSabnzbdAddFileNonASCIIUnknownCategory(t *testing.T) {
	env := newEnv(t, envOpts{})
	env.createNonASCIICategories(t)
	data, _ := smallNZB(t, "nonascii", 61)
	wantSabError(t, env.sabPostFile(t, env.sabKey(t), "name", "Unknown.nzb", data, "cat", "séries2"),
		"Unknown category séries2. Create it in Downstream under Settings, Categories.")
	env.wantQueueEmpty(t)
}

// Finding 1, sabnzbd.md "mode=queue (list)": cat in the slot and the category
// filter use the lower-case label, a comma list and Default work as for
// ASCII names, and no other job comes back.
func TestSabnzbdQueueNonASCIICategory(t *testing.T) {
	env := newEnv(t, envOpts{})
	env.createNonASCIICategories(t)
	// Queue order: Default, Séries, TV, Hörbücher, Séries, Ärzte.
	cats := []string{"", "Séries", "TV", "Hörbücher", "Séries", "Ärzte"}
	ids := make([]string, len(cats))
	for i, c := range cats {
		ids[i] = env.addSabJob(t, fmt.Sprintf("Q%d", i), c, int64(i+1)<<20, false)
	}
	pick := func(idx ...int) []string {
		out := []string{}
		for _, i := range idx {
			out = append(out, ids[i])
		}
		return out
	}

	slots, _ := env.sabQueueSlots(t)
	for i, want := range []string{"*", "séries", "tv", "hörbücher", "séries", "ärzte"} {
		if got := slotByID(t, slots, ids[i])["cat"]; got != want {
			t.Errorf("slot %d cat = %v, want %q", i, got, want)
		}
	}

	tests := []struct {
		name string
		kv   []string
		want []string
	}{
		{"label", []string{"category", "séries"}, pick(1, 4)},
		{"stored name", []string{"category", "Séries"}, pick(1, 4)},
		{"upper case", []string{"category", "SÉRIES"}, pick(1, 4)},
		{"other category", []string{"category", "hörbücher"}, pick(3)},
		{"other category upper case", []string{"category", "HÖRBÜCHER"}, pick(3)},
		{"comma list", []string{"category", "séries,tv"}, pick(1, 2, 4)},
		{"comma list of two non-ASCII names", []string{"category", "hörbücher,séries"}, pick(1, 3, 4)},
		{"Default and a non-ASCII category", []string{"category", "*,séries"}, pick(0, 1, 4)},
		{"as Sonarr asks", []string{"start", "0", "limit", "0", "category", "séries"}, pick(1, 4)},
		{"capital non-ASCII first letter, label", []string{"category", "ärzte"}, pick(5)},
		{"capital non-ASCII first letter, stored name", []string{"category", "Ärzte"}, pick(5)},
		{"capital non-ASCII first letter, upper case", []string{"category", "ÄRZTE"}, pick(5)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, _ := env.sabQueueSlots(t, tt.kv...)
			if got := slotIDs(s); !slices.Equal(got, tt.want) {
				t.Errorf("slots = %v, want %v", got, tt.want)
			}
		})
	}
}

// Finding 1, sabnzbd.md "mode=history (list)": category in the slot is the
// lower-case label and the filter accepts it (also in upper case and in a
// list) and returns only that category's jobs. The store folds ASCII only.
func TestSabnzbdHistoryNonASCIICategory(t *testing.T) {
	env := newEnv(t, envOpts{})
	env.createNonASCIICategories(t)
	// Oldest first: Default, Séries, TV, Hörbücher, Séries, Ärzte.
	cats := []string{"", "Séries", "TV", "Hörbücher", "Séries", "Ärzte"}
	ids := make([]string, len(cats))
	for i, c := range cats {
		ids[i] = env.seedHistory(t, histSpec{
			name: fmt.Sprintf("H%d", i), category: c, at: histBase.Add(time.Duration(i) * time.Minute),
			output: filepath.Join(env.paths.Completed, fmt.Sprintf("H%d", i)),
		}).ID
	}
	// Expected lists are newest first.
	pick := func(idx ...int) []string {
		out := []string{}
		for _, i := range idx {
			out = append(out, ids[i])
		}
		return out
	}

	slots := env.sabHistorySlots(t)
	for i, want := range []string{"*", "séries", "tv", "hörbücher", "séries", "ärzte"} {
		if got := slotByID(t, slots, ids[i])["category"]; got != want {
			t.Errorf("slot %d category = %v, want %q", i, got, want)
		}
	}

	tests := []struct {
		name string
		kv   []string
		want []string
	}{
		{"label", []string{"category", "séries"}, pick(4, 1)},
		{"stored name", []string{"category", "Séries"}, pick(4, 1)},
		{"upper case", []string{"category", "SÉRIES"}, pick(4, 1)},
		{"other category", []string{"category", "hörbücher"}, pick(3)},
		{"other category upper case", []string{"category", "HÖRBÜCHER"}, pick(3)},
		{"comma list", []string{"category", "séries,tv"}, pick(4, 2, 1)},
		{"comma list of two non-ASCII names", []string{"category", "hörbücher,séries"}, pick(4, 3, 1)},
		{"Default and a non-ASCII category", []string{"category", "*,séries"}, pick(4, 1, 0)},
		{"as Sonarr asks", []string{"start", "0", "limit", "60", "category", "séries"}, pick(4, 1)},
		{"filter, then page", []string{"category", "séries", "start", "1", "limit", "1"}, pick(1)},
		{"capital non-ASCII first letter, label", []string{"category", "ärzte"}, pick(5)},
		{"capital non-ASCII first letter, stored name", []string{"category", "Ärzte"}, pick(5)},
		{"capital non-ASCII first letter, upper case", []string{"category", "ÄRZTE"}, pick(5)},
		{"capital non-ASCII first letter in a list", []string{"category", "ärzte,séries"}, pick(5, 4, 1)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := slotIDs(env.sabHistorySlots(t, tt.kv...)); !slices.Equal(got, tt.want) {
				t.Errorf("slots = %v, want %v", got, tt.want)
			}
		})
	}
}

// Finding 2, sabnzbd.md "mode=addfile": an uploaded file's job name is its
// file name without .nzb / .nzb.gz, cleaned like POST /api/nzb (nzbName):
// path elements, either kind of separator, format characters and the
// extension are removed, and the cleaned name wins over <meta type="name">.
// The name never has a "/" or "..". The job name in GET /api/queue and the
// slot's filename agree.
func TestSabnzbdAddFileUntrustedName(t *testing.T) {
	file := newTestFile("payload.bin", 4096, 2048, 32)
	plain := buildNZB(t, "", file)
	withMeta := buildNZBMeta(t, [][2]string{{"name", "Meta.Name"}}, file)

	tests := []struct {
		name     string
		filename string
		data     []byte
		wantName string
	}{
		// Finding 2: "../../evil.nzb" gives "evil".
		{"parent folders", "../../evil.nzb", plain, "evil"},
		{"parent folders beat the meta name", "../../evil.nzb", withMeta, "evil"},
		{"absolute path", "/etc/cron.d/evil.nzb", plain, "evil"},
		{"absolute path beats the meta name", "/etc/cron.d/evil.nzb", withMeta, "evil"},
		{"path in front of .nzb.gz", "../../tmp/evil.nzb.gz", gzipped(t, plain), "evil"},
		// Finding 2: backslashes are separators too.
		{"Windows folders", `sub\dir\Show.S01E01.nzb`, plain, "Show.S01E01"},
		{"Windows folders beat the meta name", `sub\dir\Show.S01E01.nzb`, withMeta, "Show.S01E01"},
		{"Windows drive path", `C:\fakepath\Show.S01E02.nzb`, plain, "Show.S01E02"},
		{"Windows parent folders", `..\..\evil.nzb`, plain, "evil"},
		{"mixed separators", `..\sub/../Mixed.Release.nzb`, plain, "Mixed.Release"},
		// nzbName: format characters are removed (control characters cannot be
		// sent: Go rejects them in a multipart header).
		{"bidi override", "Show\u202e.S01E01.nzb", plain, "Show.S01E01"},
		{"zero-width space", "Show\u200b.S01E01.nzb", plain, "Show.S01E01"},
		// The cleaned file name is still the title Sonarr uploaded.
		{"clean name is unchanged", "Show.S01E03.1080p.WEB-DL-GRP.nzb", withMeta, "Show.S01E03.1080p.WEB-DL-GRP"},
		{"non-ASCII name is kept", "Série.Été.S01E01.nzb", plain, "Série.Été.S01E01"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newEnv(t, envOpts{})
			id := wantSabAdded(t, env.sabPostFile(t, env.sabKey(t), "name", tt.filename, tt.data))
			env.wantSabQueued(t, id, tt.wantName, "Default", "*", "queued", "upload")
			for _, got := range []string{
				str(t, "job", env.queueJob(t, id), "name"),
				str(t, "slot", slotByID(t, first(env.sabQueueSlots(t)), id), "filename"),
			} {
				if strings.ContainsAny(got, `/\`) || strings.Contains(got, "..") {
					t.Errorf("name %q has a path separator or \"..\"", got)
				}
			}
		})
	}
}

// Finding 2: the same through the field "nzbfile", and for a name given as
// nzbname (also untrusted; the REST name rules apply to it as well).
func TestSabnzbdAddFileUntrustedNameOtherInputs(t *testing.T) {
	plain, _ := smallNZB(t, "untrusted", 62)
	tests := []struct {
		name     string
		field    string
		filename string
		kv       []string
		wantName string
	}{
		{"field nzbfile", "nzbfile", "../../evil.nzb", nil, "evil"},
		{"nzbname with folders", "name", "ignored.nzb", []string{"nzbname", "../../Custom.Name"}, "Custom.Name"},
		{"nzbname with Windows folders", "name", "ignored.nzb", []string{"nzbname", `sub\Custom.Name`}, "Custom.Name"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newEnv(t, envOpts{})
			id := wantSabAdded(t, env.sabPostFile(t, env.sabKey(t), tt.field, tt.filename, plain, tt.kv...))
			env.wantSabQueued(t, id, tt.wantName, "Default", "*", "queued", "upload")
		})
	}
}

// Finding 2: a file name that cleans to nothing ("..", a backslash path that
// ends in "..", only ".nzb") must not reach the job name through another
// route (the engine falls back to the raw file name when AddRequest.Name is
// empty). The name is then whatever the NZB offers, but never has "/" or
// "..", and it is never empty. With a <meta type="name"> there is no cleaned
// file name left to win, so the meta name is used.
func TestSabnzbdAddFileNameCleansToNothing(t *testing.T) {
	file := newTestFile("payload.bin", 4096, 2048, 33)
	plain := buildNZB(t, "", file)
	withMeta := buildNZBMeta(t, [][2]string{{"name", "Meta.Name"}}, file)

	tests := []struct {
		name     string
		filename string
		data     []byte
		wantName string // "" = anything that is safe
	}{
		{"dot dot", "..", plain, ""},
		{"parent folders only", "../..", plain, ""},
		{"Windows parent folders only", `..\..`, plain, ""},
		{"Windows folder and dot dot", `sub\..`, plain, ""},
		{"only the extension", ".nzb", plain, ""},
		{"only a bidi override", "\u202e.nzb", plain, ""},
		{"dot dot with a meta name", "..", withMeta, "Meta.Name"},
		{"Windows parent folders only with a meta name", `..\..`, withMeta, "Meta.Name"},
		{"only the extension with a meta name", ".nzb", withMeta, "Meta.Name"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newEnv(t, envOpts{})
			id := wantSabAdded(t, env.sabPostFile(t, env.sabKey(t), "name", tt.filename, tt.data))
			jobName := str(t, "job", env.queueJob(t, id), "name")
			slotName := str(t, "slot", slotByID(t, first(env.sabQueueSlots(t)), id), "filename")
			if jobName == "" {
				t.Error("job name is empty")
			}
			if slotName != jobName {
				t.Errorf("queue slot filename = %q, job name = %q, want the same", slotName, jobName)
			}
			if strings.Contains(jobName, "/") || strings.Contains(jobName, "..") {
				t.Errorf("job name %q has \"/\" or \"..\"", jobName)
			}
			if tt.wantName != "" && jobName != tt.wantName {
				t.Errorf("job name = %q, want %q", jobName, tt.wantName)
			}
		})
	}
}
