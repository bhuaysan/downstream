package search

import "downstream/internal/indexer"

// Plan returns the Newznab request for one indexer with caps (docs/search.md,
// "Planning a request per indexer"). It returns ErrCannotSearch when the
// indexer cannot run q at all.
func Plan(q Query, caps indexer.Caps) (indexer.Request, error) {
	_, _ = q, caps
	return indexer.Request{}, errNotImplemented
}

// SuggestCategory returns the name of the Downstream category for a
// release with the Newznab category ids (docs/search.md, "Suggested
// category"): exact id matches first, most specific id first, store order
// (the order of cats) breaking ties; then parent matches; else the
// default category (IsDefault), else "".
func SuggestCategory(ids []int, cats []EnvCategory) string {
	_, _ = ids, cats
	return ""
}
