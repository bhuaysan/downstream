package search

// Dedupe merges hits of the same release (docs/search.md, "Dedupe"):
// equal normalized title and a size within 1 % of the cluster's first
// hit. hits are in arrival order. The results keep that order of first
// appearance; Info, SuggestedCategory, the library flags and Score are
// left for the caller.
func Dedupe(hits []Hit) []Result {
	_ = hits
	return nil
}

// NormalizeTitle returns the dedupe key of a release name: lowercase, a
// trailing bracketed tag and ".nzb" removed, every run of characters that
// are not letters or digits replaced by one space, trimmed. The library
// flags compare job names with the same function.
func NormalizeTitle(title string) string {
	_ = title
	return ""
}
