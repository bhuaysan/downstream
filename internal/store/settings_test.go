package store_test

import (
	"errors"
	"slices"
	"testing"

	"downstream/internal/store"
)

func TestListCategoriesDefaultFirst(t *testing.T) {
	st, path := openTestStorePath(t)
	raw := openRaw(t, path)

	// No repository method creates categories yet (the API arrives later), so
	// the extra rows go in through SQL, in an order that is neither the
	// alphabetical one nor the default-first one.
	for _, c := range []struct{ id, name string }{{"c-tv", "TV"}, {"c-movies", "Movies"}, {"c-audio", "Audio"}} {
		rawExec(t, raw, "INSERT INTO categories (id, name) VALUES (?, ?)", c.id, c.name)
	}

	cats, err := st.ListCategories(t.Context())
	if err != nil {
		t.Fatalf("ListCategories: %v", err)
	}
	var names []string
	for _, c := range cats {
		names = append(names, c.Name)
	}
	want := []string{"Default", "Audio", "Movies", "TV"}
	if !slices.Equal(names, want) {
		t.Fatalf("category order = %v, want %v", names, want)
	}
	if !cats[0].IsDefault {
		t.Error("first category is not marked IsDefault")
	}
	for _, c := range cats[1:] {
		if c.IsDefault {
			t.Errorf("category %q is marked IsDefault", c.Name)
		}
	}
}

func TestCategoryFieldsRoundTrip(t *testing.T) {
	st, path := openTestStorePath(t)
	raw := openRaw(t, path)
	rawExec(t, raw,
		"INSERT INTO categories (id, name, folder, indexer_categories, post_process) VALUES (?, ?, ?, ?, ?)",
		"c-movies", "Movies", "films/hd", "[2000,2040,2045]", 0)

	got, err := st.CategoryByName(t.Context(), "Movies")
	if err != nil {
		t.Fatalf("CategoryByName: %v", err)
	}
	if got.ID != "c-movies" || got.Name != "Movies" || got.Folder != "films/hd" ||
		got.PostProcess || got.IsDefault || !slices.Equal(got.IndexerCategories, []int{2000, 2040, 2045}) {
		t.Errorf("category = %+v", got)
	}

	def, err := st.DefaultCategory(t.Context())
	if err != nil {
		t.Fatalf("DefaultCategory: %v", err)
	}
	if def.Folder != "" || len(def.IndexerCategories) != 0 || !def.PostProcess {
		t.Errorf("default category = %+v, want empty folder, no indexer categories, post-processing on", def)
	}
}

func TestCategoryByName(t *testing.T) {
	st, path := openTestStorePath(t)
	rawExec(t, openRaw(t, path), "INSERT INTO categories (id, name) VALUES ('c-movies', 'Movies')")

	tests := []struct {
		name     string
		query    string
		wantName string
		wantErr  error
	}{
		// settings.go: "CategoryByName finds a category by its name, case-insensitively"
		{"exact", "Movies", "Movies", nil},
		{"lower case", "movies", "Movies", nil},
		{"upper case", "MOVIES", "Movies", nil},
		{"default by other case", "default", "Default", nil},
		{"unknown", "Music", "", store.ErrNotFound},
		{"empty", "", "", store.ErrNotFound},
		{"prefix is not a match", "Movie", "", store.ErrNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := st.CategoryByName(t.Context(), tt.query)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("error = %v, want %v", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("CategoryByName(%q): %v", tt.query, err)
			}
			if got.Name != tt.wantName {
				t.Errorf("Name = %q, want %q", got.Name, tt.wantName)
			}
		})
	}
}

func TestDefaultCategory(t *testing.T) {
	st := openTestStore(t)
	got, err := st.DefaultCategory(t.Context())
	if err != nil {
		t.Fatalf("DefaultCategory: %v", err)
	}
	if got.ID == "" || got.Name != "Default" || !got.IsDefault {
		t.Errorf("DefaultCategory = %+v", got)
	}
	byName, err := st.CategoryByName(t.Context(), "Default")
	if err != nil {
		t.Fatalf("CategoryByName: %v", err)
	}
	if byName.ID != got.ID {
		t.Errorf("CategoryByName(Default).ID = %q, DefaultCategory().ID = %q", byName.ID, got.ID)
	}
}

func TestSpeedLimit(t *testing.T) {
	st := openTestStore(t)

	got, err := st.SpeedLimit(t.Context())
	if err != nil {
		t.Fatalf("SpeedLimit on a new database: %v", err)
	}
	if got != 0 {
		t.Errorf("default SpeedLimit = %d, want 0 (no limit)", got)
	}

	tests := []struct {
		name string
		set  int64
		want int64
	}{
		{"set a limit", 5_000_000, 5_000_000},
		{"replace the limit", 1, 1},
		{"large value", 1 << 40, 1 << 40},
		{"zero removes the limit", 0, 0},
		// settings.go: "Negative values are stored as 0."
		{"negative is stored as zero", -1, 0},
		{"large negative is stored as zero", -5_000_000, 0},
	}
	for _, tt := range tests {
		if err := st.SetSpeedLimit(t.Context(), tt.set); err != nil {
			t.Fatalf("%s: SetSpeedLimit(%d): %v", tt.name, tt.set, err)
		}
		got, err := st.SpeedLimit(t.Context())
		if err != nil {
			t.Fatalf("%s: SpeedLimit: %v", tt.name, err)
		}
		if got != tt.want {
			t.Errorf("%s: SpeedLimit = %d, want %d", tt.name, got, tt.want)
		}
	}
}

func TestNegativeSpeedLimitReplacesPreviousValue(t *testing.T) {
	st := openTestStore(t)
	if err := st.SetSpeedLimit(t.Context(), 1000); err != nil {
		t.Fatalf("SetSpeedLimit: %v", err)
	}
	if err := st.SetSpeedLimit(t.Context(), -1); err != nil {
		t.Fatalf("SetSpeedLimit(-1): %v", err)
	}
	if got, err := st.SpeedLimit(t.Context()); err != nil || got != 0 {
		t.Errorf("SpeedLimit = %d, %v; want 0, nil (a negative value clears the old limit)", got, err)
	}
}

func TestPaths(t *testing.T) {
	st := openTestStore(t)

	got, err := st.Paths(t.Context())
	if err != nil {
		t.Fatalf("Paths on a new database: %v", err)
	}
	if got != (store.Paths{}) {
		t.Errorf("default Paths = %+v, want the zero value", got)
	}

	tests := []struct {
		name string
		set  store.Paths
	}{
		{"all set", store.Paths{Incomplete: "/data/incomplete", Completed: "/data/complete", Watch: "/data/watch"}},
		{"watch disabled", store.Paths{Incomplete: "/data/incomplete", Completed: "/data/complete"}},
		{"only incomplete", store.Paths{Incomplete: "/mnt/fast/incomplete"}},
		{"paths with spaces and unicode", store.Paths{Incomplete: "/data/in complete", Completed: "/data/fertig/Ü", Watch: "/w"}},
		{"cleared again", store.Paths{}},
	}
	for _, tt := range tests {
		if err := st.SetPaths(t.Context(), tt.set); err != nil {
			t.Fatalf("%s: SetPaths: %v", tt.name, err)
		}
		got, err := st.Paths(t.Context())
		if err != nil {
			t.Fatalf("%s: Paths: %v", tt.name, err)
		}
		if got != tt.set {
			t.Errorf("%s: Paths = %+v, want %+v", tt.name, got, tt.set)
		}
	}
}

// settings.go: SpeedLimit and Paths are independent settings.
func TestSettingsDoNotInterfere(t *testing.T) {
	st := openTestStore(t)
	p := store.Paths{Incomplete: "/i", Completed: "/c"}
	if err := st.SetPaths(t.Context(), p); err != nil {
		t.Fatalf("SetPaths: %v", err)
	}
	if err := st.SetSpeedLimit(t.Context(), 42); err != nil {
		t.Fatalf("SetSpeedLimit: %v", err)
	}
	if got, err := st.Paths(t.Context()); err != nil || got != p {
		t.Errorf("Paths = %+v, %v; want %+v", got, err, p)
	}
	if got, err := st.SpeedLimit(t.Context()); err != nil || got != 42 {
		t.Errorf("SpeedLimit = %d, %v; want 42", got, err)
	}
}
