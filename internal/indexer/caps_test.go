package indexer_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"downstream/internal/indexer"
)

// normCaps makes empty and nil slices compare equal.
func normCaps(c indexer.Caps) indexer.Caps {
	norm := func(s indexer.SearchCaps) indexer.SearchCaps {
		if len(s.Params) == 0 {
			s.Params = nil
		}
		return s
	}
	c.Search, c.TVSearch, c.Movie = norm(c.Search), norm(c.TVSearch), norm(c.Movie)
	if len(c.Categories) == 0 {
		c.Categories = nil
	}
	cats := make([]indexer.Category, len(c.Categories))
	for i, cat := range c.Categories {
		if len(cat.Subcategories) == 0 {
			cat.Subcategories = nil
		}
		cats[i] = cat
	}
	if c.Categories != nil {
		c.Categories = cats
	}
	return c
}

func fetchCaps(t *testing.T, body []byte) (indexer.Caps, error) {
	t.Helper()
	f := newFakeIndexer(t, xmlOK(body))
	return newClient(t, f.URL()).Caps(context.Background())
}

// docs/specs/newznab.md "t=caps response"; caps.go field docs; decisions
// "Caps".
func TestCapsParsesFixtures(t *testing.T) {
	tests := []struct {
		fixture string
		want    indexer.Caps
	}{
		{
			fixture: "caps.xml",
			want: indexer.Caps{
				Limits: indexer.Limits{Max: 100, Default: 50},
				Search: indexer.SearchCaps{Available: true, Params: []string{"q"}},
				// "q, Season,ep,tvdbid,imdbid,season": trimmed, lowercased,
				// deduplicated, document order.
				TVSearch: indexer.SearchCaps{Available: true, Params: []string{"q", "season", "ep", "tvdbid", "imdbid"}},
				Movie:    indexer.SearchCaps{Available: true, Params: []string{"q", "imdbid"}},
				// decisions: a category with a non-integer id ("abc") is skipped.
				Categories: []indexer.Category{
					{ID: 2000, Name: "Movies", Subcategories: []indexer.Category{{ID: 2040, Name: "HD"}, {ID: 2045, Name: "UHD"}}},
					{ID: 5000, Name: "TV", Subcategories: []indexer.Category{{ID: 5040, Name: "HD"}, {ID: 5070, Name: "Anime"}}},
					{ID: 8000, Name: "Other"},
				},
			},
		},
		{
			fixture: "caps_minimal.xml",
			want: indexer.Caps{
				// No <limits>: 0.
				Search: indexer.SearchCaps{Available: true, Params: []string{"q"}},
				// available="no": not available, params still parsed (caps.go
				// Params doc does not depend on available).
				TVSearch: indexer.SearchCaps{Available: false, Params: []string{"q", "season", "ep"}},
				// decisions: "A missing element → Available false, Params nil/empty".
				Movie: indexer.SearchCaps{},
				Categories: []indexer.Category{
					{ID: 7000, Name: "Books", Subcategories: []indexer.Category{{ID: 7020, Name: "EBook"}}},
				},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.fixture, func(t *testing.T) {
			f := newFakeIndexer(t, xmlOK(readFixture(t, tt.fixture)))
			got, err := newClient(t, f.URL()).Caps(context.Background())
			if err != nil {
				t.Fatalf("Caps: %v", err)
			}
			if !reflect.DeepEqual(normCaps(got), normCaps(tt.want)) {
				t.Errorf("Caps =\n%+v\nwant\n%+v", got, tt.want)
			}
		})
	}
}

// capsDoc builds a caps document from its inner XML.
func capsDoc(inner string) []byte {
	return []byte(`<?xml version="1.0" encoding="UTF-8"?>` + "\n<caps>" + inner + "</caps>\n")
}

// decisions "Caps": edge cases of limits, available, supportedParams and
// category ids/names.
func TestCapsEdgeCases(t *testing.T) {
	tests := []struct {
		name  string
		inner string
		check func(t *testing.T, c indexer.Caps)
	}{
		{
			// decisions: "Limits: non-integer or ≤ 0 → 0".
			name:  "limits invalid",
			inner: `<limits max="-5" default="abc"/>`,
			check: func(t *testing.T, c indexer.Caps) {
				if c.Limits != (indexer.Limits{}) {
					t.Errorf("Limits = %+v, want zero", c.Limits)
				}
			},
		},
		{
			name:  "limits zero and one",
			inner: `<limits max="0" default="1"/>`,
			check: func(t *testing.T, c indexer.Caps) {
				if c.Limits != (indexer.Limits{Max: 0, Default: 1}) {
					t.Errorf("Limits = %+v, want {0 1}", c.Limits)
				}
			},
		},
		{
			// decisions: "available is true iff the attribute equals "yes"
			// case-insensitively".
			name: "available spellings",
			inner: `<searching><search available="YES" supportedParams="q"/>` +
				`<tv-search available="true" supportedParams="q"/>` +
				`<movie-search available="1" supportedParams="q"/></searching>`,
			check: func(t *testing.T, c indexer.Caps) {
				if !c.Search.Available {
					t.Error(`Search.Available = false for "YES"`)
				}
				if c.TVSearch.Available {
					t.Error(`TVSearch.Available = true for "true"`)
				}
				if c.Movie.Available {
					t.Error(`Movie.Available = true for "1"`)
				}
			},
		},
		{
			// decisions: "split at commas, trimmed, lowercased, empty entries
			// dropped, deduplicated, document order".
			name:  "params messy list",
			inner: `<searching><search available="yes" supportedParams=",q,, Q ,Cat ,q,maxage,"/></searching>`,
			check: func(t *testing.T, c indexer.Caps) {
				want := []string{"q", "cat", "maxage"}
				if !reflect.DeepEqual(c.Search.Params, want) {
					t.Errorf("Params = %q, want %q", c.Search.Params, want)
				}
			},
		},
		{
			name:  "params empty attribute",
			inner: `<searching><search available="yes" supportedParams=""/></searching>`,
			check: func(t *testing.T, c indexer.Caps) {
				if !c.Search.Available || len(c.Search.Params) != 0 {
					t.Errorf("Search = %+v, want available without params", c.Search)
				}
			},
		},
		{
			// decisions: "Categories / subcats with a non-integer or ≤ 0 id are
			// skipped; names trimmed and sanitized like titles".
			name: "category ids and names",
			inner: `<categories>` +
				`<category id="0" name="Zero"/>` +
				`<category id="-1" name="Negative"/>` +
				`<category id="" name="Empty"/>` +
				`<category id="3000" name="  Audio&#9;&#x202E; ">` +
				`<subcat id="x" name="Bad"/><subcat id="3010" name="MP3"/><subcat id="-3020" name="Neg"/>` +
				`</category>` +
				`<category id="100001" name="Custom ` + fakeKey + `"/>` +
				`</categories>`,
			check: func(t *testing.T, c indexer.Caps) {
				want := []indexer.Category{
					{ID: 3000, Name: "Audio", Subcategories: []indexer.Category{{ID: 3010, Name: "MP3"}}},
					{ID: 100001, Name: "Custom [redacted]"},
				}
				got := normCaps(indexer.Caps{Categories: c.Categories}).Categories
				if !reflect.DeepEqual(got, want) {
					t.Errorf("Categories = %+v, want %+v", got, want)
				}
			},
		},
		{
			name:  "no searching and no categories",
			inner: `<server title="x"/>`,
			check: func(t *testing.T, c indexer.Caps) {
				if !reflect.DeepEqual(normCaps(c), indexer.Caps{}) {
					t.Errorf("Caps = %+v, want zero", c)
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := fetchCaps(t, capsDoc(tt.inner))
			if err != nil {
				t.Fatalf("Caps: %v", err)
			}
			tt.check(t, c)
		})
	}
}

// docs/search.md "Responses": UTF-8 and ISO-8859-1/latin1 only; "Any other
// declared charset is ErrNotNewznab" (also for caps).
func TestCapsCharsets(t *testing.T) {
	doc := func(enc string, name []byte) []byte {
		b := []byte(`<?xml version="1.0" encoding="` + enc + `"?><caps><categories><category id="2000" name="`)
		b = append(b, name...)
		return append(b, []byte(`"/></categories></caps>`)...)
	}
	tests := []struct {
		name    string
		body    []byte
		want    string
		wantErr error
	}{
		{name: "utf-8", body: doc("utf-8", []byte("Café")), want: "Café"},
		{name: "ISO-8859-1", body: doc("ISO-8859-1", []byte("Caf\xe9")), want: "Café"},
		{name: "latin1", body: doc("latin1", []byte("Caf\xe9")), want: "Café"},
		{name: "windows-1252", body: doc("windows-1252", []byte("Caf\xe9")), wantErr: indexer.ErrNotNewznab},
		{name: "utf-16", body: doc("utf-16", []byte("Cafe")), wantErr: indexer.ErrNotNewznab},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := fetchCaps(t, tt.body)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("Caps error = %v, want %v", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Caps: %v", err)
			}
			if len(c.Categories) != 1 || c.Categories[0].Name != tt.want {
				t.Errorf("Categories = %+v, want one named %q", c.Categories, tt.want)
			}
		})
	}
}

// handCaps is the fixture for the pure method tests.
func handCaps() indexer.Caps {
	return indexer.Caps{
		Search:   indexer.SearchCaps{Available: true, Params: []string{"q", "cat"}},
		TVSearch: indexer.SearchCaps{Available: true, Params: []string{"season", "ep", "imdbid"}},
		Movie:    indexer.SearchCaps{Available: false, Params: []string{"q", "imdbid"}},
		Categories: []indexer.Category{
			{ID: 2000, Name: "Movies", Subcategories: []indexer.Category{{ID: 2040, Name: "HD"}, {ID: 2045, Name: "UHD"}}},
			{ID: 5000, Name: "TV", Subcategories: []indexer.Category{{ID: 5040, Name: "HD"}}},
			{ID: 8000, Name: "Other"},
		},
	}
}

// caps.go Supports: available and listed; "q" whenever available;
// decisions: "Supports(f, param) lowercases param; ... Unknown Function →
// false".
func TestCapsSupports(t *testing.T) {
	tests := []struct {
		name  string
		f     indexer.Function
		param string
		want  bool
	}{
		{"search q", indexer.FuncSearch, "q", true},
		{"search cat listed", indexer.FuncSearch, "cat", true},
		{"search season not listed", indexer.FuncSearch, "season", false},
		{"tvsearch season", indexer.FuncTVSearch, "season", true},
		{"tvsearch param upper case", indexer.FuncTVSearch, "SEASON", true},
		{"tvsearch param mixed case", indexer.FuncTVSearch, "ImdbId", true},
		{"tvsearch tvdbid not listed", indexer.FuncTVSearch, "tvdbid", false},
		// "q" is not in the tv-search list but every function takes q.
		{"tvsearch q implied", indexer.FuncTVSearch, "q", true},
		{"tvsearch Q implied any case", indexer.FuncTVSearch, "Q", true},
		{"movie not available imdbid", indexer.FuncMovie, "imdbid", false},
		{"movie not available q", indexer.FuncMovie, "q", false},
		{"unknown function", indexer.Function("get"), "q", false},
		{"empty function", indexer.Function(""), "q", false},
		{"upper case function name", indexer.Function("SEARCH"), "q", false},
	}
	c := handCaps()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := c.Supports(tt.f, tt.param); got != tt.want {
				t.Errorf("Supports(%q, %q) = %v, want %v", tt.f, tt.param, got, tt.want)
			}
		})
	}
	t.Run("zero caps", func(t *testing.T) {
		if (indexer.Caps{}).Supports(indexer.FuncSearch, "q") {
			t.Error("zero Caps supports search q")
		}
	})
}

func TestCapsAvailable(t *testing.T) {
	tests := []struct {
		f    indexer.Function
		want bool
	}{
		{indexer.FuncSearch, true},
		{indexer.FuncTVSearch, true},
		{indexer.FuncMovie, false},
		{indexer.Function("get"), false},
		{indexer.Function("caps"), false},
		{indexer.Function(""), false},
	}
	c := handCaps()
	for _, tt := range tests {
		name := string(tt.f)
		if name == "" {
			name = "empty"
		}
		t.Run(name, func(t *testing.T) {
			if got := c.Available(tt.f); got != tt.want {
				t.Errorf("Available(%q) = %v, want %v", tt.f, got, tt.want)
			}
		})
	}
}

// caps.go HasCategory / CategoryName.
func TestCapsCategories(t *testing.T) {
	tests := []struct {
		id      int
		wantHas bool
		name    string
	}{
		{2000, true, "Movies"},
		{2040, true, "Movies > HD"},
		{2045, true, "Movies > UHD"},
		{5040, true, "TV > HD"},
		{8000, true, "Other"},
		{5070, false, ""},
		{9999, false, ""},
		{0, false, ""},
		{-1, false, ""},
	}
	c := handCaps()
	for _, tt := range tests {
		if got := c.HasCategory(tt.id); got != tt.wantHas {
			t.Errorf("HasCategory(%d) = %v, want %v", tt.id, got, tt.wantHas)
		}
		if got := c.CategoryName(tt.id); got != tt.name {
			t.Errorf("CategoryName(%d) = %q, want %q", tt.id, got, tt.name)
		}
	}
}

// caps.go Caps: "stored as JSON in the indexers table ... the field names
// are part of the stored format".
func TestCapsJSONRoundTrip(t *testing.T) {
	f := newFakeIndexer(t, xmlOK(readFixture(t, "caps.xml")))
	caps, err := newClient(t, f.URL()).Caps(context.Background())
	if err != nil {
		t.Fatalf("Caps: %v", err)
	}
	if len(caps.Categories) == 0 {
		t.Fatal("Caps has no categories")
	}
	b, err := json.Marshal(caps)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	for _, key := range []string{`"limits"`, `"max"`, `"default"`, `"search"`, `"tvSearch"`, `"movie"`, `"available"`, `"params"`, `"categories"`, `"id"`, `"name"`, `"subcategories"`} {
		if !strings.Contains(string(b), key) {
			t.Errorf("JSON %s lacks key %s", b, key)
		}
	}
	var back indexer.Caps
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if !reflect.DeepEqual(normCaps(back), normCaps(caps)) {
		t.Errorf("round trip =\n%+v\nwant\n%+v", back, caps)
	}
	// The round-tripped caps answer the same questions.
	if !back.Supports(indexer.FuncTVSearch, "season") || back.CategoryName(2045) != "Movies > UHD" {
		t.Errorf("round-tripped caps lost data: %+v", back)
	}
}
