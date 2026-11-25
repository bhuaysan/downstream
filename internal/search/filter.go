package search

import "time"

// Match reports whether r passes the local filter of q at time now
// (docs/search-syntax.md, per operator, and "Free text mapping"). r must
// have Info, Categories and SuggestedCategory set. Indexer selection
// (indexer:) is not checked here; the service asks only the selected
// indexers.
func Match(q Query, r Result, now time.Time) bool {
	_, _, _ = q, r, now
	return false
}
