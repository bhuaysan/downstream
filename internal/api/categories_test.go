package api

// Tests for /api/categories (docs/api.md, "Settings"; "Conventions" for the
// error codes). The engine is not needed.

import (
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"downstream/internal/store"
)

var categoryKeys = []string{"id", "name", "folder", "indexerCategories", "postProcess", "isDefault"}

func checkCategoryShape(t *testing.T, what string, c map[string]any) {
	t.Helper()
	assertKeys(t, what, c, categoryKeys...)
	if str(t, what, c, "id") == "" {
		t.Errorf("%s.id is empty", what)
	}
	str(t, what, c, "name")
	str(t, what, c, "folder")
	for i, v := range list(t, what, c, "indexerCategories") {
		if _, ok := v.(float64); !ok {
			t.Errorf("%s.indexerCategories[%d] = %#v, want a number", what, i, v)
		}
	}
	boolean(t, what, c, "postProcess")
	boolean(t, what, c, "isDefault")
}

// listCategories returns GET /api/categories.
func (e *testEnv) listCategories(t *testing.T) []map[string]any {
	t.Helper()
	raw := e.get(t, "/api/categories").want(t, http.StatusOK).array(t)
	out := make([]map[string]any, len(raw))
	for i, r := range raw {
		c, ok := r.(map[string]any)
		if !ok {
			t.Fatalf("categories[%d] = %#v, want an object", i, r)
		}
		checkCategoryShape(t, fmt.Sprintf("categories[%d]", i), c)
		out[i] = c
	}
	return out
}

// categoryNamed returns the category with the name from the list, or nil.
func categoryNamed(cats []map[string]any, name string) map[string]any {
	for _, c := range cats {
		if c["name"] == name {
			return c
		}
	}
	return nil
}

// categoryID returns the id of the stored category with the name.
func (e *testEnv) categoryID(t *testing.T, name string) string {
	t.Helper()
	c, err := e.st.CategoryByName(t.Context(), name)
	if err != nil {
		t.Fatalf("store.CategoryByName(%s): %v", name, err)
	}
	return c.ID
}

func categoryBody(mod func(m map[string]any)) map[string]any {
	m := map[string]any{
		"name":              "Documentaries",
		"folder":            "Docs",
		"indexerCategories": []int{5000, 5040},
		"postProcess":       true,
	}
	if mod != nil {
		mod(m)
	}
	return m
}

// badCategoryBodies are the inputs POST and PUT both reject with 400.
// docs/api.md "Conventions": 400 invalid input.
var badCategoryBodies = []struct {
	name string
	body any
}{
	{name: "invalid JSON", body: `{"name": `},
	{name: "not an object", body: `[1,2]`},
	{name: "empty body", body: ``},
	{name: "name has the wrong type", body: `{"name": 5, "folder": "", "indexerCategories": [], "postProcess": true}`},
	{name: "indexerCategories has the wrong type", body: `{"name": "X", "folder": "", "indexerCategories": "5000", "postProcess": true}`},
	{name: "empty name", body: categoryBody(func(m map[string]any) { m["name"] = "" })},
	{name: "blank name", body: categoryBody(func(m map[string]any) { m["name"] = "   \t" })},
	{name: "missing name", body: categoryBody(func(m map[string]any) { delete(m, "name") })},
	// The brief: the folder must be local to the completed path.
	{name: "absolute folder", body: categoryBody(func(m map[string]any) { m["folder"] = "/etc" })},
	{name: "folder is ..", body: categoryBody(func(m map[string]any) { m["folder"] = ".." })},
	{name: "folder starts with ..", body: categoryBody(func(m map[string]any) { m["folder"] = "../x" })},
	{name: "folder escapes after a subfolder", body: categoryBody(func(m map[string]any) { m["folder"] = "a/../../x" })},
}

// docs/api.md "Settings": GET /api/categories returns Category[].
func TestListCategories(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	cats := env.listCategories(t)
	if len(cats) != 3 {
		t.Fatalf("got %d categories, want 3 (Default, Movies, TV): %v", len(cats), cats)
	}
	def := categoryNamed(cats, "Default")
	if def == nil {
		t.Fatalf("no Default category in %v", cats)
	}
	if def["isDefault"] != true {
		t.Errorf("Default.isDefault = %v, want true", def["isDefault"])
	}
	for _, n := range []string{"Movies", "TV"} {
		c := categoryNamed(cats, n)
		if c == nil {
			t.Errorf("no %s category in %v", n, cats)
			continue
		}
		if c["isDefault"] != false {
			t.Errorf("%s.isDefault = %v, want false", n, c["isDefault"])
		}
		if c["folder"] != n {
			t.Errorf("%s.folder = %v, want %s (newEnv creates it so)", n, c["folder"], n)
		}
	}
	defaults := 0
	for _, c := range cats {
		if c["isDefault"] == true {
			defaults++
		}
	}
	if defaults != 1 {
		t.Errorf("%d categories have isDefault, want exactly 1", defaults)
	}
}

// docs/api.md: the list contains what was stored with indexer categories as
// numbers.
func TestListCategoriesIndexerCategories(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	if _, err := env.st.CreateCategory(t.Context(), store.CategoryInput{
		Name: "Audio", Folder: "Audio", IndexerCategories: []int{3000, 3010}, PostProcess: true,
	}); err != nil {
		t.Fatalf("store.CreateCategory: %v", err)
	}
	c := categoryNamed(env.listCategories(t), "Audio")
	if c == nil {
		t.Fatal("no Audio category")
	}
	if got := list(t, "Audio", c, "indexerCategories"); !slices.Equal(got, []any{float64(3000), float64(3010)}) {
		t.Errorf("indexerCategories = %v, want [3000 3010]", got)
	}
	if c["postProcess"] != true {
		t.Errorf("postProcess = %v, want true", c["postProcess"])
	}
	// Movies has none: [] and not null.
	m := categoryNamed(env.listCategories(t), "Movies")
	if got := list(t, "Movies", m, "indexerCategories"); len(got) != 0 {
		t.Errorf("Movies.indexerCategories = %v, want []", got)
	}
}

// docs/api.md "Settings": POST /api/categories returns the Category (201).
func TestCreateCategory(t *testing.T) {
	tests := []struct {
		name string
		body any
		// want is the expected response; id and isDefault are checked apart.
		wantName    string
		wantFolder  string
		wantIndexer []any
		wantPP      bool
	}{
		{
			name: "full input", body: categoryBody(nil),
			wantName: "Documentaries", wantFolder: "Docs", wantIndexer: []any{float64(5000), float64(5040)}, wantPP: true,
		},
		{
			name: "post-processing off", body: categoryBody(func(m map[string]any) { m["postProcess"] = false }),
			wantName: "Documentaries", wantFolder: "Docs", wantIndexer: []any{float64(5000), float64(5040)},
		},
		// The brief: the empty folder is allowed; it means the completed path.
		{
			name: "empty folder", body: categoryBody(func(m map[string]any) { m["folder"] = "" }),
			wantName: "Documentaries", wantFolder: "", wantIndexer: []any{float64(5000), float64(5040)}, wantPP: true,
		},
		{
			name: "nested folder", body: categoryBody(func(m map[string]any) { m["folder"] = "Video/Docs" }),
			wantName: "Documentaries", wantFolder: "Video/Docs", wantIndexer: []any{float64(5000), float64(5040)}, wantPP: true,
		},
		{
			name: "dots inside a name are fine", body: categoryBody(func(m map[string]any) { m["folder"] = "a..b" }),
			wantName: "Documentaries", wantFolder: "a..b", wantIndexer: []any{float64(5000), float64(5040)}, wantPP: true,
		},
		// "indexerCategories (array, never null)".
		{
			name: "empty indexer categories", body: categoryBody(func(m map[string]any) { m["indexerCategories"] = []int{} }),
			wantName: "Documentaries", wantFolder: "Docs", wantIndexer: []any{}, wantPP: true,
		},
		{
			name: "null indexer categories", body: categoryBody(func(m map[string]any) { m["indexerCategories"] = nil }),
			wantName: "Documentaries", wantFolder: "Docs", wantIndexer: []any{}, wantPP: true,
		},
		{
			name: "no indexer categories field", body: categoryBody(func(m map[string]any) { delete(m, "indexerCategories") }),
			wantName: "Documentaries", wantFolder: "Docs", wantIndexer: []any{}, wantPP: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newEnv(t, envOpts{notRunning: true})
			res := env.send(t, http.MethodPost, "/api/categories", tt.body).want(t, http.StatusCreated)
			c := res.object(t)
			checkCategoryShape(t, "created category", c)
			if c["name"] != tt.wantName {
				t.Errorf("name = %v, want %q", c["name"], tt.wantName)
			}
			if c["folder"] != tt.wantFolder {
				t.Errorf("folder = %v, want %q", c["folder"], tt.wantFolder)
			}
			if got := list(t, "category", c, "indexerCategories"); !slices.Equal(got, tt.wantIndexer) {
				t.Errorf("indexerCategories = %v, want %v", got, tt.wantIndexer)
			}
			if c["postProcess"] != tt.wantPP {
				t.Errorf("postProcess = %v, want %v", c["postProcess"], tt.wantPP)
			}
			if c["isDefault"] != false {
				t.Errorf("isDefault = %v, want false", c["isDefault"])
			}

			// It is stored and listed.
			id := str(t, "category", c, "id")
			stored, err := env.st.Category(t.Context(), id)
			if err != nil {
				t.Fatalf("store.Category(%s): %v", id, err)
			}
			if stored.Name != tt.wantName || stored.Folder != tt.wantFolder || stored.PostProcess != tt.wantPP {
				t.Errorf("stored category = %+v", stored)
			}
			listed := categoryNamed(env.listCategories(t), tt.wantName)
			if listed == nil || listed["id"] != id {
				t.Errorf("created category is not in the list: %v", listed)
			}
		})
	}
}

func TestCreateCategoryRejectsBadInput(t *testing.T) {
	for _, tt := range badCategoryBodies {
		t.Run(tt.name, func(t *testing.T) {
			env := newEnv(t, envOpts{notRunning: true})
			env.send(t, http.MethodPost, "/api/categories", tt.body).wantError(t, http.StatusBadRequest)
			if n := len(env.listCategories(t)); n != 3 {
				t.Errorf("%d categories after the rejected request, want 3", n)
			}
		})
	}
}

// docs/api.md "Conventions": 409 conflict. store.CreateCategory: a name is
// taken regardless of case.
func TestCreateCategoryNameTaken(t *testing.T) {
	for _, name := range []string{"Movies", "movies", "MOVIES", "Default", "default", "tV"} {
		t.Run(name, func(t *testing.T) {
			env := newEnv(t, envOpts{notRunning: true})
			env.send(t, http.MethodPost, "/api/categories", categoryBody(func(m map[string]any) { m["name"] = name })).
				wantError(t, http.StatusConflict)
			if n := len(env.listCategories(t)); n != 3 {
				t.Errorf("%d categories after the rejected request, want 3", n)
			}
		})
	}
}

// docs/api.md "Settings": PUT /api/categories/{id} returns the Category.
func TestUpdateCategory(t *testing.T) {
	tests := []struct {
		name string
		body any
		// wantName is the name after the update.
		wantName   string
		wantFolder string
		wantPP     bool
		wantIndex  []any
	}{
		{
			name: "all fields", body: categoryBody(nil),
			wantName: "Documentaries", wantFolder: "Docs", wantPP: true, wantIndex: []any{float64(5000), float64(5040)},
		},
		{
			name: "post-processing off, folder cleared", body: categoryBody(func(m map[string]any) { m["folder"] = ""; m["postProcess"] = false }),
			wantName: "Documentaries", wantFolder: "", wantPP: false, wantIndex: []any{float64(5000), float64(5040)},
		},
		{
			name: "indexer categories cleared", body: categoryBody(func(m map[string]any) { m["indexerCategories"] = []int{} }),
			wantName: "Documentaries", wantFolder: "Docs", wantPP: true, wantIndex: []any{},
		},
		{
			name: "null indexer categories", body: categoryBody(func(m map[string]any) { m["indexerCategories"] = nil }),
			wantName: "Documentaries", wantFolder: "Docs", wantPP: true, wantIndex: []any{},
		},
		// store.UpdateCategory: a category may change the case of its own
		// name.
		{
			name: "own name in another case", body: categoryBody(func(m map[string]any) { m["name"] = "TV" }),
			wantName: "TV", wantFolder: "Docs", wantPP: true, wantIndex: []any{float64(5000), float64(5040)},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newEnv(t, envOpts{notRunning: true})
			id := env.categoryID(t, "TV")
			c := env.send(t, http.MethodPut, "/api/categories/"+id, tt.body).want(t, http.StatusOK).object(t)
			checkCategoryShape(t, "updated category", c)
			if c["id"] != id {
				t.Errorf("id = %v, want %s", c["id"], id)
			}
			if c["name"] != tt.wantName {
				t.Errorf("name = %v, want %q", c["name"], tt.wantName)
			}
			if c["folder"] != tt.wantFolder {
				t.Errorf("folder = %v, want %q", c["folder"], tt.wantFolder)
			}
			if c["postProcess"] != tt.wantPP {
				t.Errorf("postProcess = %v, want %v", c["postProcess"], tt.wantPP)
			}
			if got := list(t, "category", c, "indexerCategories"); !slices.Equal(got, tt.wantIndex) {
				t.Errorf("indexerCategories = %v, want %v", got, tt.wantIndex)
			}
			if c["isDefault"] != false {
				t.Errorf("isDefault = %v, want false", c["isDefault"])
			}
			stored, err := env.st.Category(t.Context(), id)
			if err != nil {
				t.Fatalf("store.Category: %v", err)
			}
			if stored.Name != tt.wantName || stored.Folder != tt.wantFolder || stored.PostProcess != tt.wantPP {
				t.Errorf("stored category = %+v", stored)
			}
		})
	}
}

func TestUpdateCategoryRejectsBadInput(t *testing.T) {
	for _, tt := range badCategoryBodies {
		t.Run(tt.name, func(t *testing.T) {
			env := newEnv(t, envOpts{notRunning: true})
			id := env.categoryID(t, "TV")
			env.send(t, http.MethodPut, "/api/categories/"+id, tt.body).wantError(t, http.StatusBadRequest)
			stored, err := env.st.Category(t.Context(), id)
			if err != nil {
				t.Fatalf("store.Category: %v", err)
			}
			if stored.Name != "TV" || stored.Folder != "TV" {
				t.Errorf("category changed by a rejected request: %+v", stored)
			}
		})
	}
}

func TestUpdateCategoryUnknownID(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	wantMessage(t, env.send(t, http.MethodPut, "/api/categories/does-not-exist", categoryBody(nil)), http.StatusNotFound, msgCategoryGone)
}

// docs/api.md "Conventions": 409 conflict; store.UpdateCategory: a name taken
// by another category, regardless of case.
func TestUpdateCategoryNameTaken(t *testing.T) {
	for _, name := range []string{"Movies", "movies", "MOVIES", "Default"} {
		t.Run(name, func(t *testing.T) {
			env := newEnv(t, envOpts{notRunning: true})
			id := env.categoryID(t, "TV")
			env.send(t, http.MethodPut, "/api/categories/"+id, categoryBody(func(m map[string]any) { m["name"] = name })).
				wantError(t, http.StatusConflict)
			stored, err := env.st.Category(t.Context(), id)
			if err != nil {
				t.Fatalf("store.Category: %v", err)
			}
			if stored.Name != "TV" {
				t.Errorf("name = %q after the rejected rename, want TV", stored.Name)
			}
		})
	}
}

// store.UpdateCategory: "The Default category keeps its name". The request
// succeeds, the other fields change, the name does not.
func TestUpdateDefaultCategoryKeepsItsName(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	def, err := env.st.DefaultCategory(t.Context())
	if err != nil {
		t.Fatalf("store.DefaultCategory: %v", err)
	}
	body := categoryBody(func(m map[string]any) { m["name"] = "Renamed"; m["folder"] = "Misc"; m["postProcess"] = false })
	c := env.send(t, http.MethodPut, "/api/categories/"+def.ID, body).want(t, http.StatusOK).object(t)
	checkCategoryShape(t, "default category", c)
	if c["name"] != "Default" {
		t.Errorf("name = %v, want Default", c["name"])
	}
	if c["isDefault"] != true {
		t.Errorf("isDefault = %v, want true", c["isDefault"])
	}
	if c["folder"] != "Misc" || c["postProcess"] != false {
		t.Errorf("folder = %v, postProcess = %v; want Misc, false", c["folder"], c["postProcess"])
	}
	if categoryNamed(env.listCategories(t), "Renamed") != nil {
		t.Error("the list has a category called Renamed")
	}
}

// store.UpdateCategory: "A rename also renames the category in the history
// rows"; the API shows the new name in existing history items.
func TestUpdateCategoryRenamesHistory(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	a := env.seedHistory(t, histSpec{name: "in-movies-a", category: "Movies", at: histBase.Add(2 * time.Minute)})
	b := env.seedHistory(t, histSpec{name: "in-tv", category: "TV", at: histBase.Add(time.Minute)})
	c := env.seedHistory(t, histSpec{name: "in-movies-failed", category: "Movies", status: store.StateFailed, at: histBase})

	id := env.categoryID(t, "Movies")
	env.send(t, http.MethodPut, "/api/categories/"+id, categoryBody(func(m map[string]any) { m["name"] = "Films" })).
		want(t, http.StatusOK)

	p := env.history(t, "")
	got := map[string]string{}
	for _, it := range p.Items {
		got[it["id"].(string)] = it["category"].(string)
	}
	want := map[string]string{a.ID: "Films", b.ID: "TV", c.ID: "Films"}
	for id, cat := range want {
		if got[id] != cat {
			t.Errorf("history item %s has category %q, want %q", id, got[id], cat)
		}
	}
	// The filter finds the items under the new name only.
	if n := len(env.history(t, "category=Films").Items); n != 2 {
		t.Errorf("category=Films matches %d items, want 2", n)
	}
	if n := len(env.history(t, "category=Movies").Items); n != 0 {
		t.Errorf("category=Movies matches %d items, want 0", n)
	}
}

// docs/api.md "Settings": DELETE /api/categories/{id} returns 204.
func TestDeleteCategory(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	id := env.categoryID(t, "TV")
	env.send(t, http.MethodDelete, "/api/categories/"+id, nil).wantNoContent(t)

	cats := env.listCategories(t)
	if categoryNamed(cats, "TV") != nil {
		t.Errorf("TV is still listed: %v", cats)
	}
	if len(cats) != 2 {
		t.Errorf("%d categories left, want 2", len(cats))
	}
	if _, err := env.st.Category(t.Context(), id); err == nil {
		t.Error("store.Category finds the deleted category")
	}
	// A second delete finds nothing.
	wantMessage(t, env.send(t, http.MethodDelete, "/api/categories/"+id, nil), http.StatusNotFound, msgCategoryGone)
}

func TestDeleteCategoryUnknownID(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	wantMessage(t, env.send(t, http.MethodDelete, "/api/categories/does-not-exist", nil), http.StatusNotFound, msgCategoryGone)
}

// docs/api.md "Settings": "409 for the Default category".
func TestDeleteDefaultCategory(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	def, err := env.st.DefaultCategory(t.Context())
	if err != nil {
		t.Fatalf("store.DefaultCategory: %v", err)
	}
	env.send(t, http.MethodDelete, "/api/categories/"+def.ID, nil).wantError(t, http.StatusConflict)
	if categoryNamed(env.listCategories(t), "Default") == nil {
		t.Error("the Default category is gone after the rejected delete")
	}
}

// store.DeleteCategory: "moves its jobs (queued and finished) and history
// rows to the Default category".
func TestDeleteCategoryMovesHistoryToDefault(t *testing.T) {
	env := newEnv(t, envOpts{notRunning: true})
	a := env.seedHistory(t, histSpec{name: "tv-done", category: "TV", at: histBase.Add(2 * time.Minute)})
	b := env.seedHistory(t, histSpec{name: "tv-failed", category: "TV", status: store.StateFailed, at: histBase.Add(time.Minute)})
	c := env.seedHistory(t, histSpec{name: "movie", category: "Movies", at: histBase})

	env.send(t, http.MethodDelete, "/api/categories/"+env.categoryID(t, "TV"), nil).wantNoContent(t)

	p := env.history(t, "")
	got := map[string]string{}
	for _, it := range p.Items {
		got[it["id"].(string)] = it["category"].(string)
	}
	want := map[string]string{a.ID: "Default", b.ID: "Default", c.ID: "Movies"}
	for id, cat := range want {
		if got[id] != cat {
			t.Errorf("history item %s has category %q, want %q", id, got[id], cat)
		}
	}
	if len(p.Items) != 3 {
		t.Errorf("%d history items, want 3 (deleting a category keeps its history)", len(p.Items))
	}
	if n := len(env.history(t, "category=Default").Items); n != 2 {
		t.Errorf("category=Default matches %d items, want 2", n)
	}
	if n := len(env.history(t, "category=TV").Items); n != 0 {
		t.Errorf("category=TV matches %d items, want 0", n)
	}
}
