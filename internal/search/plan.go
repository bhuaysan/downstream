package search

import (
	"fmt"
	"slices"
	"strings"

	"downstream/internal/indexer"
)

const (
	planMaxLimit     = 100
	planSecondsInDay = 86400
)

// Plan returns the Newznab request for one indexer with caps (docs/search.md,
// "Planning a request per indexer"). It returns ErrCannotSearch when the
// indexer cannot run q at all.
func Plan(q Query, caps indexer.Caps) (indexer.Request, error) {
	hasSeason := q.Season >= 0
	hasEpisode := q.Episode >= 0

	req := indexer.Request{Function: planFunction(q, caps)}

	// Rule 2: season, ep and imdbid.
	seasonSent := req.Function == indexer.FuncTVSearch && planSupports(caps, indexer.FuncTVSearch, "season") && q.Season > 0
	episodeSent := seasonSent && planSupports(caps, indexer.FuncTVSearch, "ep") && q.Episode > 0
	if seasonSent {
		req.Season = q.Season
	}
	if episodeSent {
		req.Episode = q.Episode
	}
	imdbSent := q.IMDbID != "" && (req.Function == indexer.FuncMovie ||
		(req.Function == indexer.FuncTVSearch && planSupports(caps, indexer.FuncTVSearch, "imdbid")))
	if imdbSent {
		req.IMDbID = q.IMDbID
	}

	// Rule 3: q.
	if !imdbSent {
		words := planWords(q)
		if q.IMDbID != "" && words == "" {
			return indexer.Request{}, fmt.Errorf("%w: IMDb id needs words or imdbid support", ErrCannotSearch)
		}
		// A season without an episode is complete once the season is sent;
		// an episode that is not sent needs the full marker.
		if hasSeason && (!seasonSent || (hasEpisode && !episodeSent)) {
			marker := planMarker(q.Season, q.Episode)
			if words == "" {
				words = marker
			} else {
				words += " " + marker
			}
		}
		req.Query = words
	}

	req.Categories = planCategories(q, caps)

	// Rule 5: maxage, rounded up.
	if q.Age.HasMax && q.Age.Max > 0 {
		req.MaxAgeDays = int((q.Age.Max + planSecondsInDay - 1) / planSecondsInDay)
	}

	// Rule 6: limit.
	req.Limit = planMaxLimit
	switch {
	case caps.Limits.Max > 0:
		req.Limit = min(caps.Limits.Max, planMaxLimit)
	case caps.Limits.Default > 0:
		req.Limit = min(caps.Limits.Default, planMaxLimit)
	}
	return req, nil
}

// planFunction applies rule 1.
func planFunction(q Query, caps indexer.Caps) indexer.Function {
	switch {
	case q.Season >= 0 || q.Episode >= 0:
		if planAvailable(caps, indexer.FuncTVSearch) {
			return indexer.FuncTVSearch
		}
	case q.IMDbID != "" && planSupports(caps, indexer.FuncMovie, "imdbid"):
		return indexer.FuncMovie
	}
	return indexer.FuncSearch
}

// planWords joins the positive terms of q by spaces.
func planWords(q Query) string {
	var parts []string
	for _, t := range q.Include {
		parts = append(parts, t.Tokens...)
	}
	return strings.Join(parts, " ")
}

// planMarker formats the season/episode marker "S02E05" or "S02", padded to
// two digits. An unset episode (-1) is left out.
func planMarker(season, episode int) string {
	if episode < 0 {
		return fmt.Sprintf("S%02d", season)
	}
	return fmt.Sprintf("S%02dE%02d", season, episode)
}

// planCategories applies rule 4. It returns nil when cat is not sent.
func planCategories(q Query, caps indexer.Caps) []int {
	var ids []int
	for _, v := range q.Categories {
		kept := false
		for _, id := range v.IDs {
			if !planHasCategory(caps, id) {
				continue
			}
			kept = true
			if !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
		if !kept {
			return nil
		}
	}
	return ids
}

func planCapsFor(caps indexer.Caps, f indexer.Function) indexer.SearchCaps {
	switch f {
	case indexer.FuncTVSearch:
		return caps.TVSearch
	case indexer.FuncMovie:
		return caps.Movie
	default:
		return caps.Search
	}
}

func planAvailable(caps indexer.Caps, f indexer.Function) bool {
	return planCapsFor(caps, f).Available
}

// planSupports reports whether f is available and lists param; q is
// supported whenever f is available.
func planSupports(caps indexer.Caps, f indexer.Function, param string) bool {
	sc := planCapsFor(caps, f)
	if !sc.Available {
		return false
	}
	return param == "q" || slices.Contains(sc.Params, param)
}

// planHasCategory reports whether id is a category or subcategory of caps.
func planHasCategory(caps indexer.Caps, id int) bool {
	for _, c := range caps.Categories {
		if c.ID == id {
			return true
		}
		for _, s := range c.Subcategories {
			if s.ID == id {
				return true
			}
		}
	}
	return false
}

// SuggestCategory returns the name of the Downstream category for a
// release with the Newznab category ids (docs/search.md, "Suggested
// category"): exact id matches first, most specific id first, store order
// (the order of cats) breaking ties; then parent matches; else the
// default category (IsDefault), else "".
func SuggestCategory(ids []int, cats []EnvCategory) string {
	// Subcategories before parents, then ascending.
	sorted := slices.Clone(ids)
	slices.SortFunc(sorted, func(a, b int) int {
		aParent, bParent := a%1000 == 0, b%1000 == 0
		if aParent != bParent {
			if aParent {
				return 1
			}
			return -1
		}
		return a - b
	})
	for _, id := range sorted {
		for _, c := range cats {
			if slices.Contains(c.IndexerCategories, id) {
				return c.Name
			}
		}
	}
	for _, c := range cats {
		for _, id := range sorted {
			if slices.Contains(c.IndexerCategories, id/1000*1000) {
				return c.Name
			}
		}
	}
	for _, c := range cats {
		if c.IsDefault {
			return c.Name
		}
	}
	return ""
}
