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
// release with the Newznab category ids: the first category in cats whose
// IndexerCategories contain one of ids, subcategory ids tried before
// parent ids, a parent also matching its subcategories; else the default
// category (IsDefault), else "".
func SuggestCategory(ids []int, cats []EnvCategory) string {
	_, _ = ids, cats
	return ""
}
