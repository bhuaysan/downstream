package search

import (
	"slices"
	"strings"
	"time"
	"unicode"
)

// Match reports whether r passes the local filter of q at time now
// (docs/search-syntax.md, per operator, and "Free text mapping"). r must
// have Info, Categories and SuggestedCategory set. Indexer selection
// (indexer:) is not checked here; the service asks only the selected
// indexers.
func Match(q Query, r Result, now time.Time) bool {
	return filterMatchText(q, r) &&
		filterMatchSize(q.Size, r.Size) &&
		filterMatchAge(q.Age, r.PublishedAt, now) &&
		filterMatchCategories(q, r) &&
		filterMatchSingle(q.Resolution, r.Info.Resolution) &&
		filterMatchSingle(q.Source, r.Info.Source) &&
		filterMatchSingle(q.Codec, r.Info.Codec) &&
		filterMatchList(q.HDR, r.Info.HDR) &&
		filterMatchList(q.Audio, r.Info.Audio) &&
		filterMatchGroup(q.Group, r.Info.Group) &&
		(q.Season < 0 || r.Info.Season == q.Season) &&
		(q.Episode < 0 || r.Info.Episode == q.Episode) &&
		(q.Year == 0 || r.Info.Year == q.Year) &&
		filterMatchIMDb(q.IMDbID, r.Sources)
}

// filterTitleTokens removes the inner apostrophes of s, lowercases it and
// splits it at every rune that is not a letter or a digit.
func filterTitleTokens(s string) []string {
	return strings.FieldsFunc(strings.ToLower(dropInnerApostrophes(s)), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// filterOpnorm lowercases s and keeps only letters, digits and '+'.
func filterOpnorm(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '+' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// filterHasTerm reports whether tokens hold the term's tokens consecutively.
func filterHasTerm(tokens []string, t Term) bool {
	n := len(t.Tokens)
	for i := 0; i+n <= len(tokens); i++ {
		if slices.Equal(tokens[i:i+n], t.Tokens) {
			return true
		}
	}
	return false
}

func filterMatchText(q Query, r Result) bool {
	tokens := filterTitleTokens(r.Title)
	for _, t := range q.Include {
		if len(t.Tokens) > 0 && !filterHasTerm(tokens, t) {
			return false
		}
	}
	for _, t := range q.Exclude {
		if len(t.Tokens) > 0 && filterHasTerm(tokens, t) {
			return false
		}
	}
	return true
}

// filterMatchSize: an unknown size (0) fails any bound.
func filterMatchSize(rng Range, size int64) bool {
	if !rng.HasMin && !rng.HasMax {
		return true
	}
	if size <= 0 {
		return false
	}
	return (!rng.HasMin || size >= rng.Min) && (!rng.HasMax || size <= rng.Max)
}

// filterMatchAge: an unknown post date fails any bound, a future one is
// age 0, the age counts whole seconds.
func filterMatchAge(rng Range, published, now time.Time) bool {
	if !rng.HasMin && !rng.HasMax {
		return true
	}
	if published.IsZero() {
		return false
	}
	age := int64(0)
	if now.After(published) {
		age = int64(now.Sub(published) / time.Second)
	}
	return (!rng.HasMin || age >= rng.Min) && (!rng.HasMax || age <= rng.Max)
}

// filterMatchCategories: positive values are OR-ed, any excluded value
// fails.
func filterMatchCategories(q Query, r Result) bool {
	if len(q.Categories) > 0 && !slices.ContainsFunc(q.Categories, func(v CategoryValue) bool {
		return filterCategoryMatches(v, r)
	}) {
		return false
	}
	return !slices.ContainsFunc(q.ExcludeCategories, func(v CategoryValue) bool {
		return filterCategoryMatches(v, r)
	})
}

// filterCategoryMatches: a Downstream category matches by the suggested
// category name; Newznab ids match equal ids, and a parent id (multiple of
// 1000) also matches its subcategories.
func filterCategoryMatches(v CategoryValue, r Result) bool {
	if v.Name != "" {
		return r.SuggestedCategory == v.Name
	}
	for _, id := range v.IDs {
		for _, have := range r.Categories {
			if have == id || (id%1000 == 0 && have/1000 == id/1000) {
				return true
			}
		}
	}
	return false
}

func filterMatchSingle(v Values, have string) bool {
	return filterMatchList(v, []string{have})
}

// filterMatchList: with an include list some value must be listed; no
// value may be in the exclude list. Empty values count as not present.
func filterMatchList(v Values, have []string) bool {
	have = slices.DeleteFunc(slices.Clone(have), func(s string) bool { return s == "" })
	if len(v.Include) > 0 && !slices.ContainsFunc(have, func(s string) bool { return slices.Contains(v.Include, s) }) {
		return false
	}
	return !slices.ContainsFunc(have, func(s string) bool { return slices.Contains(v.Exclude, s) })
}

func filterMatchGroup(v Values, group string) bool {
	if group == "" {
		return len(v.Include) == 0
	}
	return filterMatchList(v, []string{filterOpnorm(group)})
}

// filterMatchIMDb passes when no source carries an IMDb id or any source
// carries the same id (compared without leading zeros).
func filterMatchIMDb(id string, sources []Source) bool {
	if id == "" {
		return true
	}
	want := strings.TrimLeft(id, "0")
	carries := false
	for _, s := range sources {
		if s.Item.IMDbID == "" {
			continue
		}
		carries = true
		if strings.TrimLeft(s.Item.IMDbID, "0") == want {
			return true
		}
	}
	return !carries
}
