package indexer

import (
	"slices"
	"strings"
)

// Function is a Newznab search function, the t= parameter.
type Function string

// Search functions (docs/specs/newznab.md, "Functions we use").
const (
	FuncSearch   Function = "search"
	FuncTVSearch Function = "tvsearch"
	FuncMovie    Function = "movie"
)

// Caps is an indexer's t=caps answer. It is stored as JSON in the
// indexers table (docs/search.md, "Caps cache"), so the field names are
// part of the stored format.
type Caps struct {
	Limits Limits `json:"limits"`
	// Search, TVSearch and Movie describe <search>, <tv-search> and
	// <movie-search>.
	Search   SearchCaps `json:"search"`
	TVSearch SearchCaps `json:"tvSearch"`
	Movie    SearchCaps `json:"movie"`
	// Categories is the category tree in document order.
	Categories []Category `json:"categories"`
}

// Limits is <limits max default>. 0 means the attribute was missing or
// not a positive number.
type Limits struct {
	Max     int `json:"max"`
	Default int `json:"default"`
}

// SearchCaps is one search type of the caps answer.
type SearchCaps struct {
	Available bool `json:"available"`
	// Params is supportedParams split at commas, trimmed and lowercased,
	// without duplicates, in document order.
	Params []string `json:"params"`
}

// Category is a Newznab category with its subcategories. Subcategories
// have no subcategories of their own.
type Category struct {
	ID            int        `json:"id"`
	Name          string     `json:"name"`
	Subcategories []Category `json:"subcategories,omitempty"`
}

// Supports reports whether function f is available and lists param in
// its supportedParams. Param "q" counts as supported whenever f is
// available, because every Newznab search function takes q.
func (c Caps) Supports(f Function, param string) bool {
	sc, ok := c.searchCaps(f)
	if !ok || !sc.Available {
		return false
	}
	param = strings.ToLower(param)
	return param == "q" || slices.Contains(sc.Params, param)
}

// Available reports whether function f is available.
func (c Caps) Available(f Function) bool {
	sc, ok := c.searchCaps(f)
	return ok && sc.Available
}

// HasCategory reports whether id is in the category tree, as a top-level
// category or a subcategory.
func (c Caps) HasCategory(id int) bool {
	_, ok := c.findCategory(id)
	return ok
}

// CategoryName returns the display name of id: "Parent > Sub" for a
// subcategory, the name for a top-level category, "" when id is not in
// the tree.
func (c Caps) CategoryName(id int) string {
	name, _ := c.findCategory(id)
	return name
}

// searchCaps returns the caps of f; false for an unknown function.
func (c Caps) searchCaps(f Function) (SearchCaps, bool) {
	switch f {
	case FuncSearch:
		return c.Search, true
	case FuncTVSearch:
		return c.TVSearch, true
	case FuncMovie:
		return c.Movie, true
	}
	return SearchCaps{}, false
}

// findCategory returns the display name of id and whether it is in the
// tree.
func (c Caps) findCategory(id int) (string, bool) {
	for _, cat := range c.Categories {
		if cat.ID == id {
			return cat.Name, true
		}
		for _, sub := range cat.Subcategories {
			if sub.ID == id {
				return cat.Name + " > " + sub.Name, true
			}
		}
	}
	return "", false
}
