package search

import "time"

// Score returns the relevance of r for q at time now, 0 to 1
// (docs/search.md, "Ranking and sorting"). r must have Info set.
func Score(q Query, r Result, now time.Time) float64 {
	_, _, _ = q, r, now
	return 0
}

// SortResults sorts results in place by s, with the ties of
// docs/search.md. Score must be set on every result.
func SortResults(results []Result, s Sort) {
	_, _ = results, s
}

// OrderSources returns the sources in the order a grab tries them: not
// passworded first, then grabs descending (unknown last), then post date
// descending, then indexer name. It does not modify sources.
func OrderSources(sources []Source) []Source {
	_ = sources
	return nil
}
