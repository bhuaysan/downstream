package search

import (
	"testing"
	"time"

	"downstream/internal/indexer"
)

// filterNow is the fixed clock of all Match tests.
var filterNow = time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)

const filterDay = 24 * time.Hour

// filterQuery returns an empty Query (Season and Episode unset) with mods applied.
func filterQuery(mods ...func(*Query)) Query {
	q := Query{Season: -1, Episode: -1}
	for _, m := range mods {
		m(&q)
	}
	return q
}

// filterResult returns a result that passes the empty query and has no
// operator-relevant data beyond a title, a size and a post date two days
// before filterNow; mods are applied on top.
func filterResult(mods ...func(*Result)) Result {
	r := Result{
		ID:          "r-test",
		Title:       "The.Expanse.S02E05.1080p-NTb",
		Size:        1 << 30,
		PublishedAt: filterNow.Add(-2 * filterDay),
		Info:        ReleaseInfo{Season: -1, Episode: -1},
	}
	for _, m := range mods {
		m(&r)
	}
	return r
}

func filterTerm(tokens ...string) Term { return Term{Tokens: tokens} }

func filterTitle(title string) func(*Result) {
	return func(r *Result) { r.Title = title }
}

func filterSize(n int64) func(*Result) {
	return func(r *Result) { r.Size = n }
}

func filterPublished(t time.Time) func(*Result) {
	return func(r *Result) { r.PublishedAt = t }
}

func filterInfo(f func(*ReleaseInfo)) func(*Result) {
	return func(r *Result) { f(&r.Info) }
}

func filterCategories(ids ...int) func(*Result) {
	return func(r *Result) { r.Categories = ids }
}

func filterSuggested(name string) func(*Result) {
	return func(r *Result) { r.SuggestedCategory = name }
}

func filterSources(imdbIDs ...string) func(*Result) {
	return func(r *Result) {
		r.Sources = nil
		for i, id := range imdbIDs {
			r.Sources = append(r.Sources, Source{
				IndexerID: "idx" + string(rune('1'+i)),
				Item:      indexer.Item{IMDbID: id},
			})
		}
	}
}

type filterCase struct {
	name string
	q    Query
	r    Result
	want bool
}

func runFilterCases(t *testing.T, cases []filterCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Match(tc.q, tc.r, filterNow); got != tc.want {
				t.Errorf("Match() = %v, want %v", got, tc.want)
			}
		})
	}
}

// docs/search-syntax.md "Free text mapping".
func TestMatchFreeText(t *testing.T) {
	runFilterCases(t, []filterCase{
		{
			name: "every word is a token",
			q:    filterQuery(func(q *Query) { q.Include = []Term{filterTerm("the"), filterTerm("1080p")} }),
			r:    filterResult(),
			want: true,
		},
		{
			name: "missing word",
			q:    filterQuery(func(q *Query) { q.Include = []Term{filterTerm("the"), filterTerm("dune")} }),
			r:    filterResult(),
			want: false,
		},
		{
			// the word must be a whole token
			name: "word that is only a prefix of a token does not match",
			q:    filterQuery(func(q *Query) { q.Include = []Term{filterTerm("expans")} }),
			r:    filterResult(),
			want: false,
		},
		{
			name: "word that is only a suffix of a token does not match",
			q:    filterQuery(func(q *Query) { q.Include = []Term{filterTerm("xpanse")} }),
			r:    filterResult(),
			want: false,
		},
		{
			name: "token inside a longer dotted name is found",
			q:    filterQuery(func(q *Query) { q.Include = []Term{filterTerm("ntb")} }),
			r:    filterResult(),
			want: true,
		},
		{
			name: "phrase in order",
			q:    filterQuery(func(q *Query) { q.Include = []Term{filterTerm("the", "expanse")} }),
			r:    filterResult(),
			want: true,
		},
		{
			name: "phrase at the end of the title",
			q:    filterQuery(func(q *Query) { q.Include = []Term{filterTerm("1080p", "ntb")} }),
			r:    filterResult(),
			want: true,
		},
		{
			name: "phrase out of order",
			q:    filterQuery(func(q *Query) { q.Include = []Term{filterTerm("expanse", "the")} }),
			r:    filterResult(),
			want: false,
		},
		{
			name: "phrase whose words are not adjacent",
			q:    filterQuery(func(q *Query) { q.Include = []Term{filterTerm("the", "s02e05")} }),
			r:    filterResult(),
			want: false,
		},
		{
			// a multi-token word like spider-man is one consecutive term
			name: "multi-token word matches consecutive tokens",
			q:    filterQuery(func(q *Query) { q.Include = []Term{filterTerm("spider", "man")} }),
			r:    filterResult(filterTitle("Spider-Man.2002.720p.BluRay")),
			want: true,
		},
		{
			name: "phrase beyond the end of the title",
			q:    filterQuery(func(q *Query) { q.Include = []Term{filterTerm("ntb", "extra")} }),
			r:    filterResult(),
			want: false,
		},
		{
			name: "phrase longer than the title",
			q:    filterQuery(func(q *Query) { q.Include = []Term{filterTerm("a", "b", "c", "d", "e", "f", "g", "h")} }),
			r:    filterResult(filterTitle("A B")),
			want: false,
		},
		{
			name: "case-insensitive: upper-case title",
			q:    filterQuery(func(q *Query) { q.Include = []Term{filterTerm("the", "expanse")} }),
			r:    filterResult(filterTitle("THE EXPANSE S02E05")),
			want: true,
		},
		{
			name: "separators of any kind split tokens",
			q:    filterQuery(func(q *Query) { q.Include = []Term{filterTerm("show", "name", "s01e02")} }),
			r:    filterResult(filterTitle("[Grp] Show_Name (S01E02) {x265}")),
			want: true,
		},
		{
			name: "non-ASCII letters are part of a token",
			q:    filterQuery(func(q *Query) { q.Include = []Term{filterTerm("amélie")} }),
			r:    filterResult(filterTitle("Amélie.2001.1080p")),
			want: true,
		},
		{
			name: "non-ASCII letters: ascii spelling does not match",
			q:    filterQuery(func(q *Query) { q.Include = []Term{filterTerm("amelie")} }),
			r:    filterResult(filterTitle("Amélie.2001.1080p")),
			want: false,
		},
		{
			name: "excluded word present",
			q: filterQuery(func(q *Query) {
				q.Include = []Term{filterTerm("expanse")}
				q.Exclude = []Term{filterTerm("1080p")}
			}),
			r:    filterResult(),
			want: false,
		},
		{
			name: "excluded word absent",
			q: filterQuery(func(q *Query) {
				q.Include = []Term{filterTerm("expanse")}
				q.Exclude = []Term{filterTerm("720p")}
			}),
			r:    filterResult(),
			want: true,
		},
		{
			name: "excluded word that is only a prefix of a token passes",
			q:    filterQuery(func(q *Query) { q.Exclude = []Term{filterTerm("expans")} }),
			r:    filterResult(),
			want: true,
		},
		{
			name: "excluded phrase present",
			q:    filterQuery(func(q *Query) { q.Exclude = []Term{filterTerm("s02e05", "1080p")} }),
			r:    filterResult(),
			want: false,
		},
		{
			name: "excluded phrase whose words are apart passes",
			q:    filterQuery(func(q *Query) { q.Exclude = []Term{filterTerm("the", "1080p")} }),
			r:    filterResult(),
			want: true,
		},
		{
			name: "excluded phrase in the wrong order passes",
			q:    filterQuery(func(q *Query) { q.Exclude = []Term{filterTerm("expanse", "the")} }),
			r:    filterResult(),
			want: true,
		},
		{
			name: "second excluded term present",
			q:    filterQuery(func(q *Query) { q.Exclude = []Term{filterTerm("cam"), filterTerm("ntb")} }),
			r:    filterResult(),
			want: false,
		},
		{
			name: "excluded non-ASCII word present",
			q:    filterQuery(func(q *Query) { q.Exclude = []Term{filterTerm("amélie")} }),
			r:    filterResult(filterTitle("Amélie.2001.1080p")),
			want: false,
		},
	})
}

// docs/search-syntax.md "size:" Mapping; docs/search.md: unknown size fails any bound.
func TestMatchSize(t *testing.T) {
	const mib = int64(1 << 20)
	bounds := func(min, max int64) func(*Query) {
		return func(q *Query) { q.Size = Range{Min: min, Max: max, HasMin: true, HasMax: true} }
	}
	runFilterCases(t, []filterCase{
		{"in range", filterQuery(bounds(100*mib, 200*mib)), filterResult(filterSize(150 * mib)), true},
		{"below min", filterQuery(bounds(100*mib, 200*mib)), filterResult(filterSize(99 * mib)), false},
		{"above max", filterQuery(bounds(100*mib, 200*mib)), filterResult(filterSize(201 * mib)), false},
		{"exactly min passes", filterQuery(bounds(100*mib, 200*mib)), filterResult(filterSize(100 * mib)), true},
		{"exactly max passes", filterQuery(bounds(100*mib, 200*mib)), filterResult(filterSize(200 * mib)), true},
		{"one byte below min", filterQuery(bounds(100*mib, 200*mib)), filterResult(filterSize(100*mib - 1)), false},
		{"one byte above max", filterQuery(bounds(100*mib, 200*mib)), filterResult(filterSize(200*mib + 1)), false},
		{
			"max only, below it",
			filterQuery(func(q *Query) { q.Size = Range{Max: 200 * mib, HasMax: true} }),
			filterResult(filterSize(mib)),
			true,
		},
		{
			"max only, above it",
			filterQuery(func(q *Query) { q.Size = Range{Max: 200 * mib, HasMax: true} }),
			filterResult(filterSize(300 * mib)),
			false,
		},
		{
			"min only, above it",
			filterQuery(func(q *Query) { q.Size = Range{Min: 100 * mib, HasMin: true} }),
			filterResult(filterSize(300 * mib)),
			true,
		},
		{
			"min only, below it",
			filterQuery(func(q *Query) { q.Size = Range{Min: 100 * mib, HasMin: true} }),
			filterResult(filterSize(mib)),
			false,
		},
		{
			"unknown size fails both bounds",
			filterQuery(bounds(100*mib, 200*mib)),
			filterResult(filterSize(0)),
			false,
		},
		{
			"unknown size fails a max-only bound",
			filterQuery(func(q *Query) { q.Size = Range{Max: 200 * mib, HasMax: true} }),
			filterResult(filterSize(0)),
			false,
		},
		{
			"unknown size fails a min-only bound",
			filterQuery(func(q *Query) { q.Size = Range{Min: 0, HasMin: true} }),
			filterResult(filterSize(0)),
			false,
		},
		{"unknown size without bounds passes", filterQuery(), filterResult(filterSize(0)), true},
	})
}

// docs/search-syntax.md "age:" Mapping; docs/search.md: unknown post date fails
// any age bound, a future post date counts as age 0.
func TestMatchAge(t *testing.T) {
	ageRange := func(min, max time.Duration) func(*Query) {
		return func(q *Query) {
			q.Age = Range{Min: int64(min / time.Second), Max: int64(max / time.Second), HasMin: true, HasMax: true}
		}
	}
	maxOnly := func(max time.Duration) func(*Query) {
		return func(q *Query) { q.Age = Range{Max: int64(max / time.Second), HasMax: true} }
	}
	minOnly := func(min time.Duration) func(*Query) {
		return func(q *Query) { q.Age = Range{Min: int64(min / time.Second), HasMin: true} }
	}
	ago := func(d time.Duration) func(*Result) { return filterPublished(filterNow.Add(-d)) }

	runFilterCases(t, []filterCase{
		{"max only, within", filterQuery(maxOnly(7 * filterDay)), filterResult(ago(filterDay)), true},
		{"max only, too old", filterQuery(maxOnly(7 * filterDay)), filterResult(ago(8 * filterDay)), false},
		{"max only, one second too old", filterQuery(maxOnly(7 * filterDay)), filterResult(ago(7*filterDay + time.Second)), false},
		{"max only, exactly the bound passes", filterQuery(maxOnly(7 * filterDay)), filterResult(ago(7 * filterDay)), true},
		{"min only, old enough", filterQuery(minOnly(filterDay)), filterResult(ago(3 * filterDay)), true},
		{"min only, too new", filterQuery(minOnly(filterDay)), filterResult(ago(12 * time.Hour)), false},
		{"min only, exactly the bound passes", filterQuery(minOnly(filterDay)), filterResult(ago(filterDay)), true},
		{"min only, one second too new", filterQuery(minOnly(filterDay)), filterResult(ago(filterDay - time.Second)), false},
		{"range, inside", filterQuery(ageRange(filterDay, 7*filterDay)), filterResult(ago(3 * filterDay)), true},
		{"range, below it", filterQuery(ageRange(filterDay, 7*filterDay)), filterResult(ago(time.Hour)), false},
		{"range, above it", filterQuery(ageRange(filterDay, 7*filterDay)), filterResult(ago(10 * filterDay)), false},
		{"range, both bounds exact (upper)", filterQuery(ageRange(filterDay, 7*filterDay)), filterResult(ago(7 * filterDay)), true},
		{"range, both bounds exact (lower)", filterQuery(ageRange(filterDay, 7*filterDay)), filterResult(ago(filterDay)), true},
		{
			"zero post date fails a max bound",
			filterQuery(maxOnly(7 * filterDay)),
			filterResult(filterPublished(time.Time{})),
			false,
		},
		{
			"zero post date fails a min bound",
			filterQuery(minOnly(filterDay)),
			filterResult(filterPublished(time.Time{})),
			false,
		},
		{
			"zero post date fails a min bound of 0",
			filterQuery(minOnly(0)),
			filterResult(filterPublished(time.Time{})),
			false,
		},
		{
			"zero post date without a bound passes",
			filterQuery(),
			filterResult(filterPublished(time.Time{})),
			true,
		},
		{
			"future post date counts as age 0: passes a max bound",
			filterQuery(maxOnly(filterDay)),
			filterResult(filterPublished(filterNow.Add(3 * time.Hour))),
			true,
		},
		{
			"future post date counts as age 0: fails a min bound above 0",
			filterQuery(minOnly(time.Hour)),
			filterResult(filterPublished(filterNow.Add(3 * time.Hour))),
			false,
		},
		{
			"post date equal to now is age 0 and passes max 0",
			filterQuery(maxOnly(0)),
			filterResult(filterPublished(filterNow)),
			true,
		},
		{
			"age is compared to the second, not the hour",
			filterQuery(maxOnly(90 * time.Minute)),
			filterResult(ago(90*time.Minute + time.Second)),
			false,
		},
	})
}

// docs/search-syntax.md "cat:" Mapping.
func TestMatchCategory(t *testing.T) {
	ids := func(i ...int) CategoryValue { return CategoryValue{IDs: i} }
	pos := func(vals ...CategoryValue) func(*Query) {
		return func(q *Query) { q.Categories = vals }
	}
	neg := func(vals ...CategoryValue) func(*Query) {
		return func(q *Query) { q.ExcludeCategories = vals }
	}
	runFilterCases(t, []filterCase{
		{"id equals a result id", filterQuery(pos(ids(5040))), filterResult(filterCategories(5040)), true},
		{"id equals one of several result ids", filterQuery(pos(ids(5040))), filterResult(filterCategories(2000, 5040)), true},
		{"id differs", filterQuery(pos(ids(5030))), filterResult(filterCategories(5040)), false},
		{"result without categories fails a positive filter", filterQuery(pos(ids(5040))), filterResult(), false},
		// search-syntax.md: "A parent id also matches its subcategories".
		{"parent id matches a subcategory of the result", filterQuery(pos(ids(5000))), filterResult(filterCategories(5040)), true},
		{"parent id matches the parent itself", filterQuery(pos(ids(5000))), filterResult(filterCategories(5000)), true},
		{"subcategory id does not match a parent result id", filterQuery(pos(ids(5040))), filterResult(filterCategories(5000)), false},
		{"parent id of another thousand does not match", filterQuery(pos(ids(2000))), filterResult(filterCategories(5040)), false},
		{"parent id matches in the same thousand only (4999 is not 5xxx)", filterQuery(pos(ids(5000))), filterResult(filterCategories(4999)), false},
		{"any id of one value is enough", filterQuery(pos(ids(2040, 5040))), filterResult(filterCategories(5040)), true},
		{"two values are OR: first matches", filterQuery(pos(ids(5040), ids(2040))), filterResult(filterCategories(5040)), true},
		{"two values are OR: second matches", filterQuery(pos(ids(2040), ids(5040))), filterResult(filterCategories(5040)), true},
		{"two values are OR: neither matches", filterQuery(pos(ids(2040), ids(3040))), filterResult(filterCategories(5040)), false},
		// search-syntax.md: a Downstream category matches by suggestedCategory; its IDs are ignored locally.
		{
			"downstream category matches the suggested category",
			filterQuery(pos(CategoryValue{Name: "TV", IDs: []int{5000}})),
			filterResult(filterSuggested("TV")),
			true,
		},
		{
			"downstream category ignores its ids: matching result ids are not enough",
			filterQuery(pos(CategoryValue{Name: "TV", IDs: []int{5040}})),
			filterResult(filterCategories(5040), filterSuggested("Movies")),
			false,
		},
		{
			"downstream category matches although its ids match no result id",
			filterQuery(pos(CategoryValue{Name: "TV", IDs: []int{9999}})),
			filterResult(filterCategories(5040), filterSuggested("TV")),
			true,
		},
		{
			"downstream category without ids (Default) matches the suggested category",
			filterQuery(pos(CategoryValue{Name: "Default"})),
			filterResult(filterSuggested("Default")),
			true,
		},
		{
			"downstream category does not match an empty suggested category",
			filterQuery(pos(CategoryValue{Name: "TV", IDs: []int{5040}})),
			filterResult(filterCategories(5040)),
			false,
		},
		{
			"downstream category name is compared exactly",
			filterQuery(pos(CategoryValue{Name: "TV"})),
			filterResult(filterSuggested("TV HD")),
			false,
		},
		{
			"id value OR downstream value: downstream matches",
			filterQuery(pos(ids(2040), CategoryValue{Name: "TV"})),
			filterResult(filterCategories(5040), filterSuggested("TV")),
			true,
		},
		{
			"id value OR downstream value: id matches",
			filterQuery(pos(ids(5040), CategoryValue{Name: "Movies"})),
			filterResult(filterCategories(5040), filterSuggested("TV")),
			true,
		},
		{
			"id value OR downstream value: neither matches",
			filterQuery(pos(ids(2040), CategoryValue{Name: "Movies"})),
			filterResult(filterCategories(5040), filterSuggested("TV")),
			false,
		},
		// -cat:
		{"excluded id matches: fails", filterQuery(neg(ids(5040))), filterResult(filterCategories(5040)), false},
		{"excluded parent id matches a subcategory: fails", filterQuery(neg(ids(5000))), filterResult(filterCategories(5040)), false},
		{"excluded subcategory id does not match a parent result id: passes", filterQuery(neg(ids(5040))), filterResult(filterCategories(5000)), true},
		{"excluded id does not match: passes", filterQuery(neg(ids(2000))), filterResult(filterCategories(5040)), true},
		{"exclude on a result without categories passes", filterQuery(neg(ids(5040))), filterResult(), true},
		{
			"excluded downstream category matches the suggested category: fails",
			filterQuery(neg(CategoryValue{Name: "TV", IDs: []int{5040}})),
			filterResult(filterSuggested("TV")),
			false,
		},
		{
			"excluded downstream category ignores its ids: passes",
			filterQuery(neg(CategoryValue{Name: "TV", IDs: []int{5040}})),
			filterResult(filterCategories(5040), filterSuggested("Movies")),
			true,
		},
		{
			"second excluded value matches: fails",
			filterQuery(neg(ids(2000), CategoryValue{Name: "TV"})),
			filterResult(filterSuggested("TV")),
			false,
		},
		{
			"positive matches but exclude matches too: fails",
			filterQuery(pos(ids(5000)), neg(ids(5040))),
			filterResult(filterCategories(5040)),
			false,
		},
		{
			"positive matches and exclude does not: passes",
			filterQuery(pos(ids(5000)), neg(ids(5030))),
			filterResult(filterCategories(5040)),
			true,
		},
	})
}

// docs/search-syntax.md "res:", "source:", "codec:".
func TestMatchSingleValueOperators(t *testing.T) {
	ops := []struct {
		name  string
		set   func(*Query, Values)
		info  func(*ReleaseInfo, string)
		a, b  string // two different canonical values
		other string // a value neither query lists
	}{
		{
			name: "res",
			set:  func(q *Query, v Values) { q.Resolution = v },
			info: func(i *ReleaseInfo, s string) { i.Resolution = s },
			a:    "1080p", b: "2160p", other: "720p",
		},
		{
			name: "source",
			set:  func(q *Query, v Values) { q.Source = v },
			info: func(i *ReleaseInfo, s string) { i.Source = s },
			a:    "WEB-DL", b: "BluRay", other: "HDTV",
		},
		{
			name: "codec",
			set:  func(q *Query, v Values) { q.Codec = v },
			info: func(i *ReleaseInfo, s string) { i.Codec = s },
			a:    "H.265", b: "H.264", other: "AV1",
		},
	}
	for _, op := range ops {
		query := func(v Values) Query { return filterQuery(func(q *Query) { op.set(q, v) }) }
		result := func(v string) Result {
			return filterResult(filterInfo(func(i *ReleaseInfo) { op.info(i, v) }))
		}
		t.Run(op.name, func(t *testing.T) {
			runFilterCases(t, []filterCase{
				{"include: value listed", query(Values{Include: []string{op.a}}), result(op.a), true},
				{"include: value not listed", query(Values{Include: []string{op.a}}), result(op.other), false},
				{"include: one of two listed values", query(Values{Include: []string{op.a, op.b}}), result(op.b), true},
				{"include: none of two listed values", query(Values{Include: []string{op.a, op.b}}), result(op.other), false},
				{"include: empty info value fails", query(Values{Include: []string{op.a}}), result(""), false},
				{"exclude: value listed fails", query(Values{Exclude: []string{op.a}}), result(op.a), false},
				{"exclude: value not listed passes", query(Values{Exclude: []string{op.a}}), result(op.other), true},
				{"exclude: second listed value fails", query(Values{Exclude: []string{op.a, op.b}}), result(op.b), false},
				{"exclude: empty info value passes", query(Values{Exclude: []string{op.a}}), result(""), true},
				{"include and exclude: included and excluded fails", query(Values{Include: []string{op.a, op.b}, Exclude: []string{op.a}}), result(op.a), false},
				{"include and exclude: included and not excluded passes", query(Values{Include: []string{op.a, op.b}, Exclude: []string{op.a}}), result(op.b), true},
				{"no values: empty info value passes", query(Values{}), result(""), true},
			})
		})
	}
}

// docs/search-syntax.md "hdr:", "audio:": a release can carry several values.
func TestMatchListValueOperators(t *testing.T) {
	ops := []struct {
		name      string
		set       func(*Query, Values)
		info      func(*ReleaseInfo, []string)
		have      []string
		listed    string // one of have
		notListed string
	}{
		{
			name: "hdr",
			set:  func(q *Query, v Values) { q.HDR = v },
			info: func(i *ReleaseInfo, s []string) { i.HDR = s },
			have: []string{"DV", "HDR10"}, listed: "HDR10", notListed: "HDR10+",
		},
		{
			name: "audio",
			set:  func(q *Query, v Values) { q.Audio = v },
			info: func(i *ReleaseInfo, s []string) { i.Audio = s },
			have: []string{"EAC3", "Atmos"}, listed: "Atmos", notListed: "DTS",
		},
	}
	for _, op := range ops {
		query := func(v Values) Query { return filterQuery(func(q *Query) { op.set(q, v) }) }
		result := func(vals []string) Result {
			return filterResult(filterInfo(func(i *ReleaseInfo) { op.info(i, vals) }))
		}
		t.Run(op.name, func(t *testing.T) {
			runFilterCases(t, []filterCase{
				{"include: one info value listed", query(Values{Include: []string{op.listed}}), result(op.have), true},
				{"include: first info value listed", query(Values{Include: []string{op.have[0]}}), result(op.have), true},
				{"include: any of several listed", query(Values{Include: []string{op.notListed, op.listed}}), result(op.have), true},
				{"include: no info value listed", query(Values{Include: []string{op.notListed}}), result(op.have), false},
				{"include: empty list fails", query(Values{Include: []string{op.listed}}), result(nil), false},
				{"exclude: one info value listed fails", query(Values{Exclude: []string{op.listed}}), result(op.have), false},
				{"exclude: any of several listed fails", query(Values{Exclude: []string{op.notListed, op.listed}}), result(op.have), false},
				{"exclude: no info value listed passes", query(Values{Exclude: []string{op.notListed}}), result(op.have), true},
				{"exclude: empty list passes", query(Values{Exclude: []string{op.listed}}), result(nil), true},
				{"include and exclude: both hit fails", query(Values{Include: []string{op.have[0]}, Exclude: []string{op.listed}}), result(op.have), false},
				{"include and exclude: only include hits passes", query(Values{Include: []string{op.have[0]}, Exclude: []string{op.notListed}}), result(op.have), true},
				{"no values: empty list passes", query(Values{}), result(nil), true},
			})
		})
	}
}

// docs/search-syntax.md "group:": Values hold opnorm'ed names (lowercase,
// letters, digits and '+' only); the release group is opnorm'ed to compare.
func TestMatchGroup(t *testing.T) {
	group := func(v Values) func(*Query) { return func(q *Query) { q.Group = v } }
	withGroup := func(g string) func(*Result) {
		return filterInfo(func(i *ReleaseInfo) { i.Group = g })
	}
	runFilterCases(t, []filterCase{
		{"include: same name, different case", filterQuery(group(Values{Include: []string{"ntb"}})), filterResult(withGroup("NTb")), true},
		{"include: separators are dropped from the release group", filterQuery(group(Values{Include: []string{"somegroup"}})), filterResult(withGroup("Some-Group")), true},
		{"include: plus is kept", filterQuery(group(Values{Include: []string{"d+z"}})), filterResult(withGroup("D+Z")), true},
		{"include: plus is not dropped (d+z is not dz)", filterQuery(group(Values{Include: []string{"dz"}})), filterResult(withGroup("D+Z")), false},
		{"include: other group", filterQuery(group(Values{Include: []string{"flux"}})), filterResult(withGroup("NTb")), false},
		{"include: only a prefix of the group is not a match", filterQuery(group(Values{Include: []string{"nt"}})), filterResult(withGroup("NTb")), false},
		{"include: one of two names", filterQuery(group(Values{Include: []string{"flux", "ntb"}})), filterResult(withGroup("NTb")), true},
		{"include: no group fails", filterQuery(group(Values{Include: []string{"ntb"}})), filterResult(), false},
		{"exclude: same group fails", filterQuery(group(Values{Exclude: []string{"ntb"}})), filterResult(withGroup("NTb")), false},
		{"exclude: second name matches fails", filterQuery(group(Values{Exclude: []string{"flux", "ntb"}})), filterResult(withGroup("NTb")), false},
		{"exclude: other group passes", filterQuery(group(Values{Exclude: []string{"flux"}})), filterResult(withGroup("NTb")), true},
		{"exclude: no group passes", filterQuery(group(Values{Exclude: []string{"ntb"}})), filterResult(), true},
		{"no values: no group passes", filterQuery(), filterResult(), true},
	})
}

// docs/search-syntax.md "season:", "ep:".
func TestMatchSeasonEpisode(t *testing.T) {
	se := func(s, e int) func(*Query) {
		return func(q *Query) { q.Season, q.Episode = s, e }
	}
	info := func(s, e int) func(*Result) {
		return filterInfo(func(i *ReleaseInfo) { i.Season, i.Episode = s, e })
	}
	runFilterCases(t, []filterCase{
		{"season equal", filterQuery(se(2, -1)), filterResult(info(2, 5)), true},
		{"season differs", filterQuery(se(2, -1)), filterResult(info(3, 5)), false},
		{"season query, result without season", filterQuery(se(2, -1)), filterResult(info(-1, -1)), false},
		// search-syntax.md: "A season pack matches a season-only query but not a query with an episode."
		{"season pack matches a season-only query", filterQuery(se(2, -1)), filterResult(info(2, -1)), true},
		{"season pack does not match season and episode", filterQuery(se(2, 5)), filterResult(info(2, -1)), false},
		{"season and episode equal", filterQuery(se(2, 5)), filterResult(info(2, 5)), true},
		{"season equal, episode differs", filterQuery(se(2, 5)), filterResult(info(2, 6)), false},
		{"episode equal, season differs", filterQuery(se(2, 5)), filterResult(info(3, 5)), false},
		{"season and episode query, result without either", filterQuery(se(2, 5)), filterResult(info(-1, -1)), false},
		// "ep: without a season ... matches by episode only"
		{"episode only: matches in season 1", filterQuery(se(-1, 5)), filterResult(info(1, 5)), true},
		{"episode only: matches in season 3", filterQuery(se(-1, 5)), filterResult(info(3, 5)), true},
		{"episode only: other episode", filterQuery(se(-1, 5)), filterResult(info(3, 6)), false},
		{"episode only: season pack", filterQuery(se(-1, 5)), filterResult(info(3, -1)), false},
		// season 0 is a real season (specials), distinct from "not set" (-1)
		{"season 0 matches season 0", filterQuery(se(0, -1)), filterResult(info(0, 3)), true},
		{"season 0 does not match season 1", filterQuery(se(0, -1)), filterResult(info(1, 3)), false},
		{"season 0 does not match a result without season", filterQuery(se(0, -1)), filterResult(info(-1, -1)), false},
		{"season 0 episode 1 matches", filterQuery(se(0, 1)), filterResult(info(0, 1)), true},
		{"season 0 episode 1 does not match season 1 episode 1", filterQuery(se(0, 1)), filterResult(info(1, 1)), false},
		{"no season or episode in the query: any info passes", filterQuery(), filterResult(info(4, 7)), true},
		{"no season or episode in the query: season pack passes", filterQuery(), filterResult(info(4, -1)), true},
	})
}

// docs/search-syntax.md "year:".
func TestMatchYear(t *testing.T) {
	year := func(y int) func(*Query) { return func(q *Query) { q.Year = y } }
	withYear := func(y int) func(*Result) {
		return filterInfo(func(i *ReleaseInfo) { i.Year = y })
	}
	runFilterCases(t, []filterCase{
		{"year equal", filterQuery(year(2021)), filterResult(withYear(2021)), true},
		{"year differs", filterQuery(year(2021)), filterResult(withYear(2020)), false},
		{"result without year fails", filterQuery(year(2021)), filterResult(withYear(0)), false},
		{"no year filter: result without year passes", filterQuery(), filterResult(withYear(0)), true},
		{"no year filter: result with year passes", filterQuery(), filterResult(withYear(1999)), true},
	})
}

// docs/search-syntax.md "imdb:" (Locally ...).
func TestMatchIMDb(t *testing.T) {
	imdb := func(id string) func(*Query) { return func(q *Query) { q.IMDbID = id } }
	runFilterCases(t, []filterCase{
		{"no sources: passes", filterQuery(imdb("944947")), filterResult(func(r *Result) { r.Sources = nil }), true},
		{"sources without imdb attribute: pass", filterQuery(imdb("944947")), filterResult(filterSources("", "")), true},
		{"source equals the id", filterQuery(imdb("944947")), filterResult(filterSources("944947")), true},
		{"sources carry ids and none equals: fails", filterQuery(imdb("944947")), filterResult(filterSources("1160419")), false},
		{"two sources, none equals: fails", filterQuery(imdb("944947")), filterResult(filterSources("1160419", "111161")), false},
		{"one source matches, one differs: passes", filterQuery(imdb("944947")), filterResult(filterSources("1160419", "944947")), true},
		{"matching source listed first, differing second: passes", filterQuery(imdb("944947")), filterResult(filterSources("944947", "1160419")), true},
		{"one source matches, one without attribute: passes", filterQuery(imdb("944947")), filterResult(filterSources("", "944947")), true},
		// "(compared without leading zeros)"
		{"leading zeros in the source are ignored", filterQuery(imdb("944947")), filterResult(filterSources("0944947")), true},
		{"leading zeros in the query are ignored", filterQuery(imdb("0944947")), filterResult(filterSources("944947")), true},
		{"leading zeros on both sides", filterQuery(imdb("00944947")), filterResult(filterSources("0944947")), true},
		{"leading zeros do not make different ids equal", filterQuery(imdb("0944947")), filterResult(filterSources("0944948")), false},
		{"no imdb filter: sources with other ids pass", filterQuery(), filterResult(filterSources("1160419")), true},
		// ambiguous in the docs: a source without the attribute next to a differing one; tested as "sources carry ids and none equals".
		{"one source with a different id, one without attribute: fails", filterQuery(imdb("944947")), filterResult(filterSources("1160419", "")), false},
	})
}

// docs/search.md: indexer selection is not checked by Match.
func TestMatchIgnoresIndexerOperator(t *testing.T) {
	withSource := func(id string) func(*Result) {
		return func(r *Result) {
			r.Sources = []Source{{IndexerID: id, IndexerName: "Indexer " + id}}
		}
	}
	runFilterCases(t, []filterCase{
		{
			"indexer exclude naming the result's indexer still passes",
			filterQuery(func(q *Query) { q.Indexers = Values{Exclude: []string{"idx1"}} }),
			filterResult(withSource("idx1")),
			true,
		},
		{
			"indexer include naming another indexer still passes",
			filterQuery(func(q *Query) { q.Indexers = Values{Include: []string{"idx2"}} }),
			filterResult(withSource("idx1")),
			true,
		},
		{
			"indexer include naming the result's indexer passes",
			filterQuery(func(q *Query) { q.Indexers = Values{Include: []string{"idx1"}} }),
			filterResult(withSource("idx1")),
			true,
		},
	})
}

func TestMatchEmptyQuery(t *testing.T) {
	runFilterCases(t, []filterCase{
		{"ordinary result", filterQuery(), filterResult(), true},
		{"zero result (no size, no date, no info)", filterQuery(), Result{}, true},
		{
			"result with every field unknown",
			filterQuery(),
			filterResult(filterSize(0), filterPublished(time.Time{}), filterInfo(func(i *ReleaseInfo) { *i = ReleaseInfo{Season: -1, Episode: -1} })),
			true,
		},
		{
			"result with categories, sources and flags",
			filterQuery(),
			filterResult(filterCategories(5040), filterSuggested("TV"), filterSources("944947"), func(r *Result) { r.InQueue = true }),
			true,
		},
	})
}

// Several operators at once: all must hold (AND across operators).
func TestMatchCombined(t *testing.T) {
	// A query that the default result below satisfies in every operator.
	query := func(mods ...func(*Query)) Query {
		base := func(q *Query) {
			q.Include = []Term{filterTerm("the", "expanse")}
			q.Exclude = []Term{filterTerm("cam")}
			q.Size = Range{Min: 500 << 20, Max: 4 << 30, HasMin: true, HasMax: true}
			q.Age = Range{Max: int64(7 * filterDay / time.Second), HasMax: true}
			q.Resolution = Values{Include: []string{"1080p"}}
			q.Source = Values{Include: []string{"WEB-DL"}, Exclude: []string{"CAM"}}
			q.Codec = Values{Include: []string{"H.265"}}
			q.HDR = Values{Include: []string{"HDR10"}}
			q.Audio = Values{Include: []string{"EAC3"}}
			q.Group = Values{Include: []string{"ntb"}}
			q.Categories = []CategoryValue{{IDs: []int{5000}}}
			q.ExcludeCategories = []CategoryValue{{IDs: []int{5030}}}
			q.Season, q.Episode = 2, 5
			q.IMDbID = "944947"
			q.Year = 2017
		}
		return filterQuery(append([]func(*Query){base}, mods...)...)
	}
	result := func(mods ...func(*Result)) Result {
		base := func(r *Result) {
			r.Title = "The.Expanse.S02E05.1080p.WEB-DL.H265.HDR10.EAC3-NTb"
			r.Size = 2 << 30
			r.PublishedAt = filterNow.Add(-2 * filterDay)
			r.Categories = []int{5040}
			r.SuggestedCategory = "TV"
			r.Info = ReleaseInfo{
				Resolution: "1080p", Source: "WEB-DL", Codec: "H.265",
				HDR: []string{"HDR10"}, Audio: []string{"EAC3"}, Group: "NTb",
				Season: 2, Episode: 5, Year: 2017,
			}
			r.Sources = []Source{{IndexerID: "idx1", Item: indexer.Item{IMDbID: "0944947"}}}
		}
		return filterResult(append([]func(*Result){base}, mods...)...)
	}
	runFilterCases(t, []filterCase{
		{"all operators satisfied", query(), result(), true},
		{"words fail", query(), result(filterTitle("Dune.2021.S02E05")), false},
		{"exclude word fails", query(), result(filterTitle("The.Expanse.S02E05.1080p.CAM.NTb")), false},
		{"size fails", query(), result(filterSize(100 << 20)), false},
		{"age fails", query(), result(filterPublished(filterNow.Add(-30 * filterDay))), false},
		{"resolution fails", query(), result(filterInfo(func(i *ReleaseInfo) { i.Resolution = "720p" })), false},
		{"source fails", query(), result(filterInfo(func(i *ReleaseInfo) { i.Source = "CAM" })), false},
		{"codec fails", query(), result(filterInfo(func(i *ReleaseInfo) { i.Codec = "H.264" })), false},
		{"hdr fails", query(), result(filterInfo(func(i *ReleaseInfo) { i.HDR = nil })), false},
		{"audio fails", query(), result(filterInfo(func(i *ReleaseInfo) { i.Audio = []string{"DTS"} })), false},
		{"group fails", query(), result(filterInfo(func(i *ReleaseInfo) { i.Group = "FLUX" })), false},
		{"category fails", query(), result(filterCategories(2040)), false},
		{"excluded category fails", query(), result(filterCategories(5040, 5030)), false},
		{"season fails", query(), result(filterInfo(func(i *ReleaseInfo) { i.Season = 3 })), false},
		{"episode fails", query(), result(filterInfo(func(i *ReleaseInfo) { i.Episode = -1 })), false},
		{"year fails", query(), result(filterInfo(func(i *ReleaseInfo) { i.Year = 2018 })), false},
		{"imdb fails", query(), result(filterSources("1160419")), false},
		{
			"downstream category in place of the id value",
			query(func(q *Query) { q.Categories = []CategoryValue{{Name: "TV"}} }),
			result(),
			true,
		},
	})
}

// docs/search-syntax.md rule 6: an apostrophe inside a word is removed on
// the query side and on the title side, so grey's finds Greys.
func TestMatchApostropheInWord(t *testing.T) {
	runFilterCases(t, []filterCase{
		{
			name: "query grey's finds Greys in the title",
			q:    Parse("grey's", Env{}),
			r:    filterResult(filterTitle("Greys.Anatomy.S01E05.720p.HDTV-GRP")),
			want: true,
		},
		{
			name: "query greys finds Grey's in the title",
			q:    Parse("greys", Env{}),
			r:    filterResult(filterTitle("Grey's.Anatomy.S01E05.720p.HDTV-GRP")),
			want: true,
		},
		{
			name: "query grey's finds a curly-apostrophe title",
			q:    Parse("grey's", Env{}),
			r:    filterResult(filterTitle("Grey’s.Anatomy.S01E05.720p.HDTV-GRP")),
			want: true,
		},
		{
			name: "query with a curly apostrophe finds a straight one",
			q:    Parse("grey’s", Env{}),
			r:    filterResult(filterTitle("Grey's.Anatomy.S01E05.720p.HDTV-GRP")),
			want: true,
		},
		{
			name: "a different word does not match",
			q:    Parse("grey's", Env{}),
			r:    filterResult(filterTitle("Grey.Matter.S01E05.720p.HDTV-GRP")),
			want: false,
		},
		{
			name: "excluded grey's drops Greys from the title",
			q:    Parse("expanse -grey's", Env{}),
			r:    filterResult(filterTitle("Greys.Anatomy.The.Expanse.S01E05.720p.HDTV-GRP")),
			want: false,
		},
	})
}
