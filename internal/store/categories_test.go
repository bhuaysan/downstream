package store_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"downstream/internal/store"
)

// postproc.go: "Category returns a category by id; unknown id: ErrNotFound."
func TestCategoryByID(t *testing.T) {
	st, path := openTestStorePath(t)
	raw := openRaw(t, path)
	rawExec(t, raw,
		"INSERT INTO categories (id, name, folder, indexer_categories, post_process) VALUES (?, ?, ?, ?, ?)",
		"c-movies", "Movies", "films/hd", "[2000,2040]", 0)

	def, err := st.DefaultCategory(t.Context())
	if err != nil {
		t.Fatalf("DefaultCategory: %v", err)
	}

	tests := []struct {
		name string
		id   string
		want store.Category
	}{
		{"stored category", "c-movies", store.Category{
			ID: "c-movies", Name: "Movies", Folder: "films/hd", IndexerCategories: []int{2000, 2040},
		}},
		{"default category", def.ID, def},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := st.Category(t.Context(), tt.id)
			if err != nil {
				t.Fatalf("Category(%q): %v", tt.id, err)
			}
			if !sameCategory(got, tt.want) {
				t.Errorf("Category(%q) = %+v, want %+v", tt.id, got, tt.want)
			}
		})
	}

	for _, id := range []string{"nope", "", "MOVIES", "Movies"} {
		t.Run("unknown id "+id, func(t *testing.T) {
			_, err := st.Category(t.Context(), id)
			if !errors.Is(err, store.ErrNotFound) {
				t.Errorf("Category(%q): error = %v, want ErrNotFound (the id is not the name)", id, err)
			}
		})
	}
}

// postproc.go: "CreateCategory stores a new category with a generated id."
func TestCreateCategory(t *testing.T) {
	tests := []struct {
		name string
		in   store.CategoryInput
	}{
		{"all fields", store.CategoryInput{
			Name: "Movies", Folder: "films/hd", IndexerCategories: []int{2000, 2040, 2045}, PostProcess: true,
		}},
		{"post-processing off", store.CategoryInput{
			Name: "Software", Folder: "sw", IndexerCategories: []int{4000}, PostProcess: false,
		}},
		{"empty folder means the completed path", store.CategoryInput{
			Name: "Misc", Folder: "", PostProcess: true,
		}},
		{"no indexer categories", store.CategoryInput{
			Name: "Books", Folder: "books", IndexerCategories: nil, PostProcess: true,
		}},
		{"empty indexer categories", store.CategoryInput{
			Name: "Comics", Folder: "comics", IndexerCategories: []int{}, PostProcess: false,
		}},
		{"unicode name and folder", store.CategoryInput{
			Name: "Hörbücher", Folder: "Hörbücher/neu", IndexerCategories: []int{3030}, PostProcess: true,
		}},
		{"single indexer category", store.CategoryInput{
			Name: "TV", Folder: "tv", IndexerCategories: []int{5000}, PostProcess: true,
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := openTestStore(t)
			got, err := st.CreateCategory(t.Context(), tt.in)
			if err != nil {
				t.Fatalf("CreateCategory: %v", err)
			}
			if got.ID == "" {
				t.Error("CreateCategory returned an empty id")
			}
			if got.IsDefault {
				t.Error("a created category is marked IsDefault")
			}
			want := store.Category{
				ID: got.ID, Name: tt.in.Name, Folder: tt.in.Folder,
				IndexerCategories: tt.in.IndexerCategories, PostProcess: tt.in.PostProcess,
			}
			if !sameCategory(got, want) {
				t.Errorf("CreateCategory = %+v, want %+v", got, want)
			}

			// The round trip through every read method.
			byID, err := st.Category(t.Context(), got.ID)
			if err != nil || !sameCategory(byID, want) {
				t.Errorf("Category(%q) = %+v, %v; want %+v", got.ID, byID, err, want)
			}
			byName, err := st.CategoryByName(t.Context(), tt.in.Name)
			if err != nil || !sameCategory(byName, want) {
				t.Errorf("CategoryByName(%q) = %+v, %v; want %+v", tt.in.Name, byName, err, want)
			}
			list, err := st.ListCategories(t.Context())
			if err != nil {
				t.Fatalf("ListCategories: %v", err)
			}
			if len(list) != 2 || !list[0].IsDefault || !sameCategory(list[1], want) {
				t.Errorf("ListCategories = %+v, want Default and %+v", list, want)
			}
		})
	}
}

func TestCreateCategoryGeneratesUniqueIDs(t *testing.T) {
	st := openTestStore(t)
	def, err := st.DefaultCategory(t.Context())
	if err != nil {
		t.Fatalf("DefaultCategory: %v", err)
	}
	seen := map[string]bool{def.ID: true}
	for _, name := range []string{"A", "B", "C", "D", "E"} {
		c := mustCategory(t, st, store.CategoryInput{Name: name, PostProcess: true})
		if c.ID == "" || seen[c.ID] {
			t.Fatalf("id %q of category %q is empty or reused", c.ID, name)
		}
		seen[c.ID] = true
	}
}

// postproc.go: "A name that is taken, regardless of case: ErrConflict."
func TestCreateCategoryNameConflict(t *testing.T) {
	tests := []struct {
		name    string
		newName string
		wantErr bool
	}{
		{"same name", "Movies", true},
		{"lower case", "movies", true},
		{"upper case", "MOVIES", true},
		{"mixed case", "mOvIeS", true},
		{"the Default category", "Default", true},
		{"the Default category, lower case", "default", true},
		{"different name", "Movies 2", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := openTestStore(t)
			orig := mustCategory(t, st, store.CategoryInput{Name: "Movies", Folder: "films", PostProcess: true})

			_, err := st.CreateCategory(t.Context(), store.CategoryInput{Name: tt.newName, Folder: "other", PostProcess: true})
			list, lerr := st.ListCategories(t.Context())
			if lerr != nil {
				t.Fatalf("ListCategories: %v", lerr)
			}
			if !tt.wantErr {
				if err != nil {
					t.Fatalf("CreateCategory(%q): %v", tt.newName, err)
				}
				if len(list) != 3 {
					t.Errorf("ListCategories has %d categories, want 3", len(list))
				}
				return
			}
			if !errors.Is(err, store.ErrConflict) {
				t.Fatalf("CreateCategory(%q): error = %v, want ErrConflict", tt.newName, err)
			}
			if len(list) != 2 {
				t.Errorf("ListCategories has %d categories after the rejected create, want 2", len(list))
			}
			got, err := st.Category(t.Context(), orig.ID)
			if err != nil || !sameCategory(got, orig) {
				t.Errorf("existing category changed: %+v, %v; want %+v", got, err, orig)
			}
		})
	}
}

// postproc.go: "UpdateCategory changes a category."
func TestUpdateCategoryFields(t *testing.T) {
	tests := []struct {
		name string
		to   store.CategoryInput
	}{
		{"every field", store.CategoryInput{Name: "Films", Folder: "films/4k", IndexerCategories: []int{2045, 2050}, PostProcess: false}},
		{"only the folder", store.CategoryInput{Name: "Movies", Folder: "elsewhere", IndexerCategories: []int{2000, 2040}, PostProcess: true}},
		{"clear indexer categories", store.CategoryInput{Name: "Movies", Folder: "films", IndexerCategories: nil, PostProcess: true}},
		{"clear folder", store.CategoryInput{Name: "Movies", Folder: "", IndexerCategories: []int{2000, 2040}, PostProcess: true}},
		{"post-processing off", store.CategoryInput{Name: "Movies", Folder: "films", IndexerCategories: []int{2000, 2040}, PostProcess: false}},
		{"nothing changes", store.CategoryInput{Name: "Movies", Folder: "films", IndexerCategories: []int{2000, 2040}, PostProcess: true}},
		{"case-only rename of itself", store.CategoryInput{Name: "MOVIES", Folder: "films", IndexerCategories: []int{2000, 2040}, PostProcess: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := openTestStore(t)
			other := mustCategory(t, st, store.CategoryInput{Name: "TV", Folder: "tv", IndexerCategories: []int{5000}, PostProcess: true})
			c := mustCategory(t, st, store.CategoryInput{Name: "Movies", Folder: "films", IndexerCategories: []int{2000, 2040}, PostProcess: true})

			got, err := st.UpdateCategory(t.Context(), c.ID, tt.to)
			if err != nil {
				t.Fatalf("UpdateCategory: %v", err)
			}
			want := store.Category{
				ID: c.ID, Name: tt.to.Name, Folder: tt.to.Folder,
				IndexerCategories: tt.to.IndexerCategories, PostProcess: tt.to.PostProcess,
			}
			if !sameCategory(got, want) {
				t.Errorf("UpdateCategory = %+v, want %+v", got, want)
			}
			stored, err := st.Category(t.Context(), c.ID)
			if err != nil || !sameCategory(stored, want) {
				t.Errorf("Category after update = %+v, %v; want %+v", stored, err, want)
			}
			// Another category is not touched.
			if o, err := st.Category(t.Context(), other.ID); err != nil || !sameCategory(o, other) {
				t.Errorf("other category = %+v, %v; want %+v", o, err, other)
			}
		})
	}
}

// postproc.go: "The Default category keeps its name (in.Name is ignored for
// it, as the UI mock does)."
func TestUpdateDefaultCategoryKeepsName(t *testing.T) {
	tests := []struct {
		name    string
		newName string
	}{
		{"another name", "Renamed"},
		{"empty name", ""},
		{"same name", "Default"},
		// The name is ignored, so a clash with another category is no conflict.
		{"name of another category", "Movies"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st, path := openTestStorePath(t)
			mustCategory(t, st, store.CategoryInput{Name: "Movies", PostProcess: true})
			def, err := st.DefaultCategory(t.Context())
			if err != nil {
				t.Fatalf("DefaultCategory: %v", err)
			}
			job := createFinished(t, st, finishSpec{name: "in-default", at: baseTime})

			got, err := st.UpdateCategory(t.Context(), def.ID, store.CategoryInput{
				Name: tt.newName, Folder: "everything-else", IndexerCategories: []int{7000}, PostProcess: false,
			})
			if err != nil {
				t.Fatalf("UpdateCategory(Default): %v", err)
			}
			want := store.Category{
				ID: def.ID, Name: "Default", Folder: "everything-else",
				IndexerCategories: []int{7000}, PostProcess: false, IsDefault: true,
			}
			if !sameCategory(got, want) {
				t.Errorf("UpdateCategory(Default) = %+v, want %+v", got, want)
			}
			stored, err := st.DefaultCategory(t.Context())
			if err != nil || !sameCategory(stored, want) {
				t.Errorf("DefaultCategory after update = %+v, %v; want %+v", stored, err, want)
			}
			if row, _ := readHistory(t, path, job.ID); row.category != "Default" {
				t.Errorf("history category = %q, want Default", row.category)
			}
		})
	}
}

// postproc.go: "A rename also renames the category in the history rows, in
// the same transaction."
func TestUpdateCategoryRenameUpdatesHistory(t *testing.T) {
	st, path := openTestStorePath(t)
	movies := mustCategory(t, st, store.CategoryInput{Name: "Movies", Folder: "films", PostProcess: true})
	mustCategory(t, st, store.CategoryInput{Name: "TV", Folder: "tv", PostProcess: true})

	done := createFinished(t, st, finishSpec{name: "movie-done", category: "Movies", at: baseTime})
	failed := createFinished(t, st, finishSpec{name: "movie-failed", category: "Movies", status: store.StateFailed, at: baseTime.Add(time.Hour)})
	tv := createFinished(t, st, finishSpec{name: "show-done", category: "TV", at: baseTime.Add(2 * time.Hour)})
	def := createFinished(t, st, finishSpec{name: "plain", at: baseTime.Add(3 * time.Hour)})
	queued := createJobIn(t, st, "movie-queued", "Movies")

	got, err := st.UpdateCategory(t.Context(), movies.ID, store.CategoryInput{Name: "Films", Folder: "films", PostProcess: true})
	if err != nil {
		t.Fatalf("UpdateCategory: %v", err)
	}
	if got.Name != "Films" {
		t.Errorf("Name = %q, want Films", got.Name)
	}

	for _, j := range []store.Job{done, failed} {
		if row, n := readHistory(t, path, j.ID); n != 1 || row.category != "Films" {
			t.Errorf("history of %s: %d rows, category %q; want category Films", j.Name, n, row.category)
		}
		if e, err := st.HistoryEntry(t.Context(), j.ID); err != nil || e.Category != "Films" {
			t.Errorf("HistoryEntry(%s) = %+v, %v; want category Films", j.Name, e, err)
		}
		if got := mustJob(t, st, j.ID); got.Category != "Films" {
			t.Errorf("Job(%s).Category = %q, want Films", j.Name, got.Category)
		}
	}
	if row, _ := readHistory(t, path, tv.ID); row.category != "TV" {
		t.Errorf("history category of the TV job = %q, want TV", row.category)
	}
	if row, _ := readHistory(t, path, def.ID); row.category != "Default" {
		t.Errorf("history category of the Default job = %q, want Default", row.category)
	}
	if got := mustJob(t, st, queued.ID); got.Category != "Films" {
		t.Errorf("queued job category = %q, want Films", got.Category)
	}

	// The history filter finds the entries under the new name only.
	if p := mustListHistory(t, st, store.HistoryFilter{Category: "films"}); len(p.Items) != 2 {
		t.Errorf("history in category films = %v, want the 2 entries", entryNames(p.Items))
	}
	if p := mustListHistory(t, st, store.HistoryFilter{Category: "Movies"}); len(p.Items) != 0 {
		t.Errorf("history in the old category name = %v, want none", entryNames(p.Items))
	}
}

func TestUpdateCategoryCaseOnlyRenameUpdatesHistory(t *testing.T) {
	st, path := openTestStorePath(t)
	c := mustCategory(t, st, store.CategoryInput{Name: "Movies", PostProcess: true})
	j := createFinished(t, st, finishSpec{name: "m", category: "Movies", at: baseTime})

	if _, err := st.UpdateCategory(t.Context(), c.ID, store.CategoryInput{Name: "movies", PostProcess: true}); err != nil {
		t.Fatalf("UpdateCategory(case-only rename): %v", err)
	}
	if row, _ := readHistory(t, path, j.ID); row.category != "movies" {
		t.Errorf("history category = %q, want movies", row.category)
	}
}

// postproc.go: "a name taken by another category: ErrConflict".
func TestUpdateCategoryNameTaken(t *testing.T) {
	tests := []struct {
		name    string
		newName string
	}{
		{"same name", "TV"},
		{"lower case", "tv"},
		{"upper case", "TV"},
		{"the Default category", "Default"},
		{"the Default category, lower case", "default"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st, path := openTestStorePath(t)
			mustCategory(t, st, store.CategoryInput{Name: "TV", Folder: "tv", PostProcess: true})
			c := mustCategory(t, st, store.CategoryInput{Name: "Movies", Folder: "films", IndexerCategories: []int{2000}, PostProcess: true})
			j := createFinished(t, st, finishSpec{name: "m", category: "Movies", at: baseTime})

			_, err := st.UpdateCategory(t.Context(), c.ID, store.CategoryInput{
				Name: tt.newName, Folder: "changed", IndexerCategories: []int{1}, PostProcess: false,
			})
			if !errors.Is(err, store.ErrConflict) {
				t.Fatalf("UpdateCategory to %q: error = %v, want ErrConflict", tt.newName, err)
			}
			// Nothing was changed, not even the other fields.
			got, err := st.Category(t.Context(), c.ID)
			if err != nil || !sameCategory(got, c) {
				t.Errorf("category after the rejected update = %+v, %v; want %+v", got, err, c)
			}
			if row, _ := readHistory(t, path, j.ID); row.category != "Movies" {
				t.Errorf("history category = %q, want Movies", row.category)
			}
		})
	}
}

func TestUpdateCategoryUnknown(t *testing.T) {
	st := openTestStore(t)
	_, err := st.UpdateCategory(t.Context(), "nope", store.CategoryInput{Name: "X", PostProcess: true})
	if !errors.Is(err, store.ErrNotFound) {
		t.Errorf("UpdateCategory(unknown): error = %v, want ErrNotFound", err)
	}
	if list, err := st.ListCategories(t.Context()); err != nil || len(list) != 1 {
		t.Errorf("ListCategories = %+v, %v; want only Default", list, err)
	}
}

// postproc.go: "DeleteCategory deletes a category and, in the same
// transaction, moves its jobs (queued and finished) and history rows to the
// Default category."
func TestDeleteCategoryMovesJobsToDefault(t *testing.T) {
	st, path := openTestStorePath(t)
	movies := mustCategory(t, st, store.CategoryInput{Name: "Movies", Folder: "films", PostProcess: true})
	mustCategory(t, st, store.CategoryInput{Name: "TV", Folder: "tv", PostProcess: true})

	queued := createJobIn(t, st, "queued-movie", "Movies")
	paused := func() store.Job {
		in := newJobInput("paused-movie")
		in.Category = "Movies"
		in.Paused = true
		j, err := st.CreateJob(t.Context(), in)
		if err != nil {
			t.Fatalf("CreateJob: %v", err)
		}
		return j
	}()
	done := createFinished(t, st, finishSpec{name: "done-movie", category: "Movies", at: baseTime})
	failed := createFinished(t, st, finishSpec{name: "failed-movie", category: "Movies", status: store.StateFailed, at: baseTime.Add(time.Hour)})
	tvQueued := createJobIn(t, st, "queued-show", "TV")
	tvDone := createFinished(t, st, finishSpec{name: "done-show", category: "TV", at: baseTime.Add(2 * time.Hour)})
	defDone := createFinished(t, st, finishSpec{name: "done-plain", at: baseTime.Add(3 * time.Hour)})

	if err := st.DeleteCategory(t.Context(), movies.ID); err != nil {
		t.Fatalf("DeleteCategory: %v", err)
	}

	if _, err := st.Category(t.Context(), movies.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("Category after delete: error = %v, want ErrNotFound", err)
	}
	if _, err := st.CategoryByName(t.Context(), "Movies"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("CategoryByName after delete: error = %v, want ErrNotFound", err)
	}
	var names []string
	list, err := st.ListCategories(t.Context())
	if err != nil {
		t.Fatalf("ListCategories: %v", err)
	}
	for _, c := range list {
		names = append(names, c.Name)
	}
	if want := []string{"Default", "TV"}; !slices.Equal(names, want) {
		t.Errorf("categories after delete = %v, want %v", names, want)
	}

	for _, c := range []struct {
		job   store.Job
		state store.JobState
	}{
		{queued, store.StateQueued}, {paused, store.StatePaused},
		{done, store.StateCompleted}, {failed, store.StateFailed},
	} {
		got := mustJob(t, st, c.job.ID)
		if got.Category != "Default" {
			t.Errorf("Job(%s).Category = %q, want Default", c.job.Name, got.Category)
		}
		if got.State != c.state {
			t.Errorf("Job(%s).State = %q, want %q (unchanged)", c.job.Name, got.State, c.state)
		}
	}
	for _, j := range []store.Job{done, failed} {
		if row, n := readHistory(t, path, j.ID); n != 1 || row.category != "Default" {
			t.Errorf("history of %s: %d rows, category %q; want category Default", j.Name, n, row.category)
		}
	}
	// Jobs of other categories are not touched.
	if got := mustJob(t, st, tvQueued.ID); got.Category != "TV" {
		t.Errorf("queued TV job category = %q, want TV", got.Category)
	}
	if row, _ := readHistory(t, path, tvDone.ID); row.category != "TV" {
		t.Errorf("TV history category = %q, want TV", row.category)
	}
	if row, _ := readHistory(t, path, defDone.ID); row.category != "Default" {
		t.Errorf("Default history category = %q, want Default", row.category)
	}
	wantNames(t, st, "queued-movie", "paused-movie", "queued-show")

	// The history filter follows the move.
	if p := mustListHistory(t, st, store.HistoryFilter{Category: "Movies"}); len(p.Items) != 0 {
		t.Errorf("history in the deleted category = %v, want none", entryNames(p.Items))
	}
	if p := mustListHistory(t, st, store.HistoryFilter{Category: "Default"}); len(p.Items) != 3 {
		t.Errorf("history in Default = %v, want 3 entries", entryNames(p.Items))
	}

	// The name is free again.
	if _, err := st.CreateCategory(t.Context(), store.CategoryInput{Name: "Movies", PostProcess: true}); err != nil {
		t.Errorf("CreateCategory with the deleted name: %v", err)
	}
}

func TestDeleteCategoryWithoutJobs(t *testing.T) {
	st := openTestStore(t)
	c := mustCategory(t, st, store.CategoryInput{Name: "Empty", PostProcess: true})
	if err := st.DeleteCategory(t.Context(), c.ID); err != nil {
		t.Fatalf("DeleteCategory: %v", err)
	}
	if _, err := st.Category(t.Context(), c.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("Category after delete: error = %v, want ErrNotFound", err)
	}
}

// postproc.go: "The Default category: ErrConflict; unknown id: ErrNotFound."
func TestDeleteCategoryErrors(t *testing.T) {
	st, path := openTestStorePath(t)
	def, err := st.DefaultCategory(t.Context())
	if err != nil {
		t.Fatalf("DefaultCategory: %v", err)
	}
	j := createFinished(t, st, finishSpec{name: "in-default", at: baseTime})
	q := createJob(t, st, "queued-in-default")

	if err := st.DeleteCategory(t.Context(), def.ID); !errors.Is(err, store.ErrConflict) {
		t.Errorf("DeleteCategory(Default): error = %v, want ErrConflict", err)
	}
	if got, err := st.DefaultCategory(t.Context()); err != nil || !sameCategory(got, def) {
		t.Errorf("Default category after the rejected delete = %+v, %v", got, err)
	}
	if row, n := readHistory(t, path, j.ID); n != 1 || row.category != "Default" {
		t.Errorf("history after the rejected delete: %d rows, category %q", n, row.category)
	}
	if got := mustJob(t, st, q.ID); got.Category != "Default" {
		t.Errorf("job category after the rejected delete = %q, want Default", got.Category)
	}

	if err := st.DeleteCategory(t.Context(), "nope"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("DeleteCategory(unknown): error = %v, want ErrNotFound", err)
	}
}
