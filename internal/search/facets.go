package search

import "time"

// Facets counts the values of results (docs/search.md, "Facets"). The
// age buckets are measured at now. Facets without values are left out.
func Facets(results []Result, now time.Time) []Facet {
	_, _ = results, now
	return nil
}
