package indexer_test

import (
	"context"
	"strings"
	"testing"
)

// Indexers print HTML entities and bare ampersands in their XML. Caps and
// search answers must still parse, read the way an HTML page would show
// them (the decoder is lenient, like a browser). The fixtures carry
// &eacute;, &copy;, &mdash;, &hellip; and a bare "&".
func TestSearchReadsHTMLEntitiesAndBareAmpersand(t *testing.T) {
	items, err := searchBody(t, fakeKey, readFixture(t, "search_entities.xml"))
	if err != nil {
		t.Fatalf("Search with entities and a bare & failed: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("Search returned %d items, want 2: %+v", len(items), items)
	}
	wants := []string{"Tom & Jerry été ©", "Café & Bar S01E01"}
	for i, want := range wants {
		if !strings.Contains(items[i].Title, want) {
			t.Errorf("item %d title = %q, want it to contain %q", i, items[i].Title, want)
		}
	}
}

func TestCapsReadsHTMLEntitiesAndBareAmpersand(t *testing.T) {
	f := newFakeIndexer(t, xmlOK(readFixture(t, "caps_entities.xml")))
	caps, err := newClient(t, f.URL()).Caps(context.Background())
	if err != nil {
		t.Fatalf("Caps with entities and a bare & failed: %v", err)
	}
	if len(caps.Categories) != 1 {
		t.Fatalf("Caps has %d categories, want 1: %+v", len(caps.Categories), caps.Categories)
	}
	cat := caps.Categories[0]
	if want := "Movies & Film édition ©"; cat.Name != want {
		t.Errorf("category name = %q, want %q", cat.Name, want)
	}
	if len(cat.Subcategories) != 1 {
		t.Fatalf("category has %d subcategories, want 1", len(cat.Subcategories))
	}
	if want := "Movies HD & UHD — 1080p"; cat.Subcategories[0].Name != want {
		t.Errorf("subcategory name = %q, want %q", cat.Subcategories[0].Name, want)
	}
}
