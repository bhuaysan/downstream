package search

import (
	"errors"
	"reflect"
	"testing"

	"downstream/internal/indexer"
)

// Conventions of this file:
//   - Request.Categories is nil when cat is not sent (never an empty slice).
//   - planWant fills in Limit 100 when a row leaves it 0, so rows only name
//     the Limit when it is what the row is about.
//   - Query and Caps values are built directly; Parse and the Caps methods
//     are not used.

const planDefaultLimit = 100

// planQ returns an empty Query (Season and Episode unset) with mods applied.
func planQ(mods ...func(*Query)) Query {
	q := Query{Season: -1, Episode: -1}
	for _, m := range mods {
		m(&q)
	}
	return q
}

func planTerm(tokens ...string) Term { return Term{Tokens: tokens} }

// planDune sets the free text "dune".
func planDune(q *Query) { q.Include = []Term{planTerm("dune")} }

func planSeason(season, episode int) func(*Query) {
	return func(q *Query) { q.Season, q.Episode = season, episode }
}

func planIMDb(id string) func(*Query) {
	return func(q *Query) { q.IMDbID = id }
}

func planCats(vals ...CategoryValue) func(*Query) {
	return func(q *Query) { q.Categories = vals }
}

// planCapsPlain: only <search> is available.
func planCapsPlain() indexer.Caps {
	return indexer.Caps{Search: indexer.SearchCaps{Available: true, Params: []string{"q"}}}
}

// planCapsTV: <search> and <tv-search> with the given params.
func planCapsTV(params ...string) indexer.Caps {
	c := planCapsPlain()
	c.TVSearch = indexer.SearchCaps{Available: true, Params: params}
	return c
}

// planCapsMovie: <search> and <movie-search> with the given params.
func planCapsMovie(params ...string) indexer.Caps {
	c := planCapsPlain()
	c.Movie = indexer.SearchCaps{Available: true, Params: params}
	return c
}

// planCapsTree: plain caps with a category tree.
func planCapsTree() indexer.Caps {
	c := planCapsPlain()
	c.Categories = []indexer.Category{
		{ID: 2000, Name: "Movies", Subcategories: []indexer.Category{{ID: 2040}, {ID: 2045}}},
		{ID: 5000, Name: "TV", Subcategories: []indexer.Category{{ID: 5030}, {ID: 5040}}},
		{ID: 8000, Name: "Other"},
	}
	return c
}

func planWithLimits(c indexer.Caps, maxLimit, def int) indexer.Caps {
	c.Limits = indexer.Limits{Max: maxLimit, Default: def}
	return c
}

type planCase struct {
	name    string
	q       Query
	caps    indexer.Caps
	want    indexer.Request
	wantErr bool
}

func runPlanCases(t *testing.T, cases []planCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Plan(tc.q, tc.caps)
			if tc.wantErr {
				if !errors.Is(err, ErrCannotSearch) {
					t.Fatalf("Plan() error = %v, want ErrCannotSearch (request %+v)", err, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("Plan() unexpected error: %v", err)
			}
			want := tc.want
			if want.Limit == 0 {
				want.Limit = planDefaultLimit
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("Plan() =\n  %+v\nwant\n  %+v", got, want)
			}
		})
	}
}

// docs/search.md, "Planning a request per indexer", rules 1 and 2.
func TestPlanFunction(t *testing.T) {
	runPlanCases(t, []planCase{
		{
			name: "no season, no imdb: search even when tvsearch is available",
			q:    planQ(planDune),
			caps: planCapsTV("q", "season", "ep"),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "dune"},
		},
		{
			name: "empty query: search with empty q",
			q:    planQ(),
			caps: planCapsPlain(),
			want: indexer.Request{Function: indexer.FuncSearch},
		},
		{
			name: "season and episode with tvsearch: tvsearch sends season and ep",
			q:    planQ(planDune, planSeason(2, 5)),
			caps: planCapsTV("q", "season", "ep"),
			want: indexer.Request{Function: indexer.FuncTVSearch, Query: "dune", Season: 2, Episode: 5},
		},
		{
			name: "season set, tvsearch not available: search with marker",
			q:    planQ(planDune, planSeason(2, 5)),
			caps: planCapsPlain(),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "dune S02E05"},
		},
		{
			// search.md rule 3: "An ep: without a season is filtered locally only."
			name: "episode only, tvsearch available: tvsearch, nothing sent, no marker",
			q:    planQ(planDune, planSeason(-1, 5)),
			caps: planCapsTV("q", "season", "ep"),
			want: indexer.Request{Function: indexer.FuncTVSearch, Query: "dune"},
		},
		{
			name: "episode only, tvsearch not available: search, no marker",
			q:    planQ(planDune, planSeason(-1, 5)),
			caps: planCapsPlain(),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "dune"},
		},
		{
			name: "imdb with movie imdbid: movie, q left out",
			q:    planQ(planDune, planIMDb("1160419")),
			caps: planCapsMovie("q", "imdbid"),
			want: indexer.Request{Function: indexer.FuncMovie, IMDbID: "1160419"},
		},
		{
			name: "imdb, movie available without imdbid param: search with words",
			q:    planQ(planDune, planIMDb("1160419")),
			caps: planCapsMovie("q"),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "dune"},
		},
		{
			name: "imdb, movie not available even though its params list imdbid: search with words",
			q:    planQ(planDune, planIMDb("1160419")),
			caps: indexer.Caps{
				Search: indexer.SearchCaps{Available: true, Params: []string{"q"}},
				Movie:  indexer.SearchCaps{Available: false, Params: []string{"q", "imdbid"}},
			},
			want: indexer.Request{Function: indexer.FuncSearch, Query: "dune"},
		},
		{
			// search.md rule 2: "No other combination sends imdbid."
			name: "imdb, no season, movie lacks imdbid but tvsearch has it: search without imdbid",
			q:    planQ(planDune, planIMDb("1160419")),
			caps: func() indexer.Caps {
				c := planCapsMovie("q")
				c.TVSearch = indexer.SearchCaps{Available: true, Params: []string{"q", "season", "ep", "imdbid"}}
				return c
			}(),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "dune"},
		},
		{
			name: "imdb with season, tvsearch lacks imdbid though movie has it: tvsearch with words, no imdbid",
			q:    planQ(planDune, planIMDb("1160419"), planSeason(2, -1)),
			caps: func() indexer.Caps {
				c := planCapsTV("q", "season", "ep")
				c.Movie = indexer.SearchCaps{Available: true, Params: []string{"q", "imdbid"}}
				return c
			}(),
			want: indexer.Request{Function: indexer.FuncTVSearch, Query: "dune", Season: 2, Episode: 0},
		},
		{
			name: "imdb with season and tvsearch imdbid: tvsearch sends imdbid and season, q left out",
			q:    planQ(planDune, planIMDb("944947"), planSeason(2, -1)),
			caps: planCapsTV("q", "season", "ep", "imdbid"),
			want: indexer.Request{Function: indexer.FuncTVSearch, Season: 2, IMDbID: "944947"},
		},
		{
			name: "imdb with season, tvsearch not available, movie has imdbid: search (not movie) with marker",
			q:    planQ(planDune, planIMDb("1160419"), planSeason(2, -1)),
			caps: planCapsMovie("q", "imdbid"),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "dune S02"},
		},
		{
			name: "imdb with episode only and tvsearch imdbid: tvsearch sends imdbid only",
			q:    planQ(planDune, planIMDb("944947"), planSeason(-1, 5)),
			caps: planCapsTV("q", "season", "ep", "imdbid"),
			want: indexer.Request{Function: indexer.FuncTVSearch, IMDbID: "944947"},
		},
	})
}

// docs/search.md rules 2 and 3; docs/search-syntax.md "season:" Mapping.
func TestPlanSeasonEpisodeAndMarker(t *testing.T) {
	runPlanCases(t, []planCase{
		{
			name: "season param missing, ep listed: neither sent, full marker appended",
			q:    planQ(planDune, planSeason(2, 5)),
			caps: planCapsTV("q", "ep"),
			want: indexer.Request{Function: indexer.FuncTVSearch, Query: "dune S02E05"},
		},
		{
			name: "season sent, ep not listed: season sent and full marker appended",
			q:    planQ(planDune, planSeason(2, 5)),
			caps: planCapsTV("q", "season"),
			want: indexer.Request{Function: indexer.FuncTVSearch, Query: "dune S02E05", Season: 2},
		},
		{
			name: "season only, season sent: no marker",
			q:    planQ(planDune, planSeason(2, -1)),
			caps: planCapsTV("q", "season"),
			want: indexer.Request{Function: indexer.FuncTVSearch, Query: "dune", Season: 2},
		},
		{
			name: "season only, season param missing: season marker appended",
			q:    planQ(planDune, planSeason(2, -1)),
			caps: planCapsTV("q"),
			want: indexer.Request{Function: indexer.FuncTVSearch, Query: "dune S02"},
		},
		{
			name: "season only, no words, season sent: empty q",
			q:    planQ(planSeason(2, -1)),
			caps: planCapsTV("q", "season"),
			want: indexer.Request{Function: indexer.FuncTVSearch, Season: 2},
		},
		{
			// search.md rule 3: "Marker alone when no words ("S02")."
			name: "marker alone when there are no words",
			q:    planQ(planSeason(2, -1)),
			caps: planCapsPlain(),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "S02"},
		},
		{
			name: "marker with season and episode alone",
			q:    planQ(planSeason(2, 5)),
			caps: planCapsPlain(),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "S02E05"},
		},
		{
			name: "marker follows all words in order",
			q: planQ(planSeason(2, 5), func(q *Query) {
				q.Include = []Term{planTerm("the", "expanse"), planTerm("spider", "man")}
			}),
			caps: planCapsPlain(),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "the expanse spider man S02E05"},
		},
		{
			// search.md rule 2: season 0 is never sent.
			name: "season 0 with tvsearch and season cap: not sent, marker S00",
			q:    planQ(planDune, planSeason(0, -1)),
			caps: planCapsTV("q", "season", "ep"),
			want: indexer.Request{Function: indexer.FuncTVSearch, Query: "dune S00"},
		},
		{
			name: "season 0 episode 1 with tvsearch and season cap: nothing sent, marker S00E01",
			q:    planQ(planDune, planSeason(0, 1)),
			caps: planCapsTV("q", "season", "ep"),
			want: indexer.Request{Function: indexer.FuncTVSearch, Query: "dune S00E01"},
		},
		{
			name: "season 0 without tvsearch: marker S00E01",
			q:    planQ(planDune, planSeason(0, 1)),
			caps: planCapsPlain(),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "dune S00E01"},
		},
		{
			// search.md rule 3: "two-digit padded"; wider numbers are not cut.
			name: "four-digit season and three-digit episode sent as numbers",
			q:    planQ(planDune, planSeason(2024, 131)),
			caps: planCapsTV("q", "season", "ep"),
			want: indexer.Request{Function: indexer.FuncTVSearch, Query: "dune", Season: 2024, Episode: 131},
		},
		{
			name: "four-digit season and three-digit episode marker is S2024E131",
			q:    planQ(planDune, planSeason(2024, 131)),
			caps: planCapsPlain(),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "dune S2024E131"},
		},
		{
			name: "single digit season and episode are padded in the marker",
			q:    planQ(planSeason(1, 9)),
			caps: planCapsPlain(),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "S01E09"},
		},
	})
}

// docs/search.md rule 3: "not sent at all when imdbid is sent, marker included".
func TestPlanIMDbDropsQuery(t *testing.T) {
	runPlanCases(t, []planCase{
		{
			name: "tvsearch with imdbid, season 0: season not sent, q empty, imdbid sent",
			q:    planQ(planDune, planIMDb("944947"), planSeason(0, -1)),
			caps: planCapsTV("q", "season", "ep", "imdbid"),
			want: indexer.Request{Function: indexer.FuncTVSearch, IMDbID: "944947"},
		},
		{
			name: "tvsearch with imdbid, season and episode sent",
			q:    planQ(planDune, planIMDb("944947"), planSeason(2, 5)),
			caps: planCapsTV("q", "season", "ep", "imdbid"),
			want: indexer.Request{Function: indexer.FuncTVSearch, Season: 2, Episode: 5, IMDbID: "944947"},
		},
		{
			name: "tvsearch with imdbid, ep not listed: marker is not put into q either",
			q:    planQ(planDune, planIMDb("944947"), planSeason(2, 5)),
			caps: planCapsTV("q", "season", "imdbid"),
			want: indexer.Request{Function: indexer.FuncTVSearch, Season: 2, IMDbID: "944947"},
		},
		{
			name: "tvsearch with imdbid, season not listed: nothing but imdbid is sent",
			q:    planQ(planDune, planIMDb("944947"), planSeason(2, 5)),
			caps: planCapsTV("q", "imdbid"),
			want: indexer.Request{Function: indexer.FuncTVSearch, IMDbID: "944947"},
		},
		{
			name: "movie with imdbid and several words: q empty",
			q: planQ(planIMDb("1160419"), func(q *Query) {
				q.Include = []Term{planTerm("dune"), planTerm("part", "two")}
			}),
			caps: planCapsMovie("q", "imdbid"),
			want: indexer.Request{Function: indexer.FuncMovie, IMDbID: "1160419"},
		},
	})
}

// docs/search.md rule 4: ErrCannotSearch.
func TestPlanCannotSearch(t *testing.T) {
	runPlanCases(t, []planCase{
		{
			name:    "imdb without words, plain caps",
			q:       planQ(planIMDb("1160419")),
			caps:    planCapsPlain(),
			wantErr: true,
		},
		{
			name:    "imdb without words, movie available without imdbid",
			q:       planQ(planIMDb("1160419")),
			caps:    planCapsMovie("q"),
			wantErr: true,
		},
		{
			// the marker does not count as a word
			name:    "imdb and season, tvsearch without imdbid, no words",
			q:       planQ(planIMDb("944947"), planSeason(2, -1)),
			caps:    planCapsTV("q", "season", "ep"),
			wantErr: true,
		},
		{
			name:    "imdb and season, no tvsearch, no words",
			q:       planQ(planIMDb("944947"), planSeason(2, 5)),
			caps:    planCapsMovie("q", "imdbid"),
			wantErr: true,
		},
		{
			name:    "imdb, no season, only tvsearch has imdbid, no words",
			q:       planQ(planIMDb("944947")),
			caps:    planCapsTV("q", "season", "ep", "imdbid"),
			wantErr: true,
		},
		{
			name: "imdb with only excluded words",
			q: planQ(planIMDb("1160419"), func(q *Query) {
				q.Exclude = []Term{planTerm("cam")}
			}),
			caps:    planCapsPlain(),
			wantErr: true,
		},
		{
			name: "imdb not sent but words present: searched by words, no error",
			q:    planQ(planDune, planIMDb("1160419")),
			caps: planCapsPlain(),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "dune"},
		},
		{
			name: "imdb and season not sent, words present: tvsearch with words and season",
			q:    planQ(planDune, planIMDb("944947"), planSeason(2, 5)),
			caps: planCapsTV("q", "season", "ep"),
			want: indexer.Request{Function: indexer.FuncTVSearch, Query: "dune", Season: 2, Episode: 5},
		},
		{
			name: "no imdb and no words is not an error",
			q:    planQ(planSeason(2, 5)),
			caps: planCapsTV("q", "season", "ep"),
			want: indexer.Request{Function: indexer.FuncTVSearch, Season: 2, Episode: 5},
		},
	})
}

// docs/search.md rule 3: positive words only.
func TestPlanFreeText(t *testing.T) {
	runPlanCases(t, []planCase{
		{
			name: "terms joined in query order, tokens joined by a space",
			q: planQ(func(q *Query) {
				q.Include = []Term{planTerm("the", "expanse"), planTerm("spider", "man")}
			}),
			caps: planCapsPlain(),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "the expanse spider man"},
		},
		{
			name: "excluded terms are never sent",
			q: planQ(func(q *Query) {
				q.Include = []Term{planTerm("dune")}
				q.Exclude = []Term{planTerm("cam"), planTerm("part", "two")}
			}),
			caps: planCapsPlain(),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "dune"},
		},
		{
			name: "only excluded terms: empty q",
			q: planQ(func(q *Query) {
				q.Exclude = []Term{planTerm("cam")}
			}),
			caps: planCapsPlain(),
			want: indexer.Request{Function: indexer.FuncSearch},
		},
	})
}

// docs/search.md rule 4; docs/search-syntax.md "cat:" Mapping.
func TestPlanCategories(t *testing.T) {
	runPlanCases(t, []planCase{
		{
			name: "no cat: not sent",
			q:    planQ(planDune),
			caps: planCapsTree(),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "dune"},
		},
		{
			name: "all ids in caps: sent in query order",
			q:    planQ(planDune, planCats(CategoryValue{IDs: []int{5040}}, CategoryValue{IDs: []int{2000}})),
			caps: planCapsTree(),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "dune", Categories: []int{5040, 2000}},
		},
		{
			name: "top-level id is in the tree",
			q:    planQ(planDune, planCats(CategoryValue{IDs: []int{8000}})),
			caps: planCapsTree(),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "dune", Categories: []int{8000}},
		},
		{
			name: "subcategory id is in the tree",
			q:    planQ(planDune, planCats(CategoryValue{IDs: []int{2045}})),
			caps: planCapsTree(),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "dune", Categories: []int{2045}},
		},
		{
			name: "one value keeps some of its ids: only the kept ones are sent",
			q:    planQ(planDune, planCats(CategoryValue{IDs: []int{5999, 5040, 5030}})),
			caps: planCapsTree(),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "dune", Categories: []int{5040, 5030}},
		},
		{
			name: "downstream category with some ids missing in caps keeps the others",
			q:    planQ(planDune, planCats(CategoryValue{Name: "TV", IDs: []int{5030, 9999}})),
			caps: planCapsTree(),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "dune", Categories: []int{5030}},
		},
		{
			// search.md rule 4: the indexer would drop what the other value matches locally.
			name: "one value has no id in caps: cat not sent",
			q:    planQ(planDune, planCats(CategoryValue{IDs: []int{5040}}, CategoryValue{IDs: []int{9999}})),
			caps: planCapsTree(),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "dune"},
		},
		{
			name: "single value with no id in caps: cat not sent",
			q:    planQ(planDune, planCats(CategoryValue{IDs: []int{9999}})),
			caps: planCapsTree(),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "dune"},
		},
		{
			name: "caps without a category tree: cat not sent",
			q:    planQ(planDune, planCats(CategoryValue{IDs: []int{5040}})),
			caps: planCapsPlain(),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "dune"},
		},
		{
			name: "downstream category without ids next to an id: cat not sent",
			q:    planQ(planDune, planCats(CategoryValue{Name: "Default"}, CategoryValue{IDs: []int{5040}})),
			caps: planCapsTree(),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "dune"},
		},
		{
			name: "downstream category without ids alone: cat not sent",
			q:    planQ(planDune, planCats(CategoryValue{Name: "Default"})),
			caps: planCapsTree(),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "dune"},
		},
		{
			name: "duplicates across values are sent once, first position wins",
			q: planQ(planDune, planCats(
				CategoryValue{IDs: []int{5040, 5030}},
				CategoryValue{Name: "TV", IDs: []int{5040, 2040}},
			)),
			caps: planCapsTree(),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "dune", Categories: []int{5040, 5030, 2040}},
		},
		{
			name: "excluded categories are never sent",
			q: planQ(planDune, func(q *Query) {
				q.ExcludeCategories = []CategoryValue{{IDs: []int{5040}}}
			}),
			caps: planCapsTree(),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "dune"},
		},
		{
			name: "excluded categories do not change positive ones",
			q: planQ(planDune, planCats(CategoryValue{IDs: []int{2000}}), func(q *Query) {
				q.ExcludeCategories = []CategoryValue{{IDs: []int{9999}}}
			}),
			caps: planCapsTree(),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "dune", Categories: []int{2000}},
		},
	})
}

// docs/search.md rule 5; docs/search-syntax.md "age:" Mapping.
func TestPlanMaxAge(t *testing.T) {
	const day = int64(86400)
	maxAge := func(sec int64) func(*Query) {
		return func(q *Query) { q.Age = Range{Max: sec, HasMax: true} }
	}
	runPlanCases(t, []planCase{
		{
			name: "no age bound: not sent",
			q:    planQ(planDune),
			caps: planCapsPlain(),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "dune"},
		},
		{
			name: "7 days minus one second rounds up to 7",
			q:    planQ(planDune, maxAge(7*day-1)),
			caps: planCapsPlain(),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "dune", MaxAgeDays: 7},
		},
		{
			name: "36 hours minus one second rounds up to 2",
			q:    planQ(planDune, maxAge(129599)),
			caps: planCapsPlain(),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "dune", MaxAgeDays: 2},
		},
		{
			name: "exactly one day is 1",
			q:    planQ(planDune, maxAge(day)),
			caps: planCapsPlain(),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "dune", MaxAgeDays: 1},
		},
		{
			name: "one second rounds up to 1",
			q:    planQ(planDune, maxAge(1)),
			caps: planCapsPlain(),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "dune", MaxAgeDays: 1},
		},
		{
			name: "exactly 30 days is 30",
			q:    planQ(planDune, maxAge(30*day)),
			caps: planCapsPlain(),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "dune", MaxAgeDays: 30},
		},
		{
			name: "one day and one second rounds up to 2",
			q:    planQ(planDune, maxAge(day+1)),
			caps: planCapsPlain(),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "dune", MaxAgeDays: 2},
		},
		{
			name: "max 0 is not sent",
			q:    planQ(planDune, maxAge(0)),
			caps: planCapsPlain(),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "dune"},
		},
		{
			name: "lower bound only is not sent",
			q: planQ(planDune, func(q *Query) {
				q.Age = Range{Min: 3 * day, HasMin: true}
			}),
			caps: planCapsPlain(),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "dune"},
		},
		{
			name: "both bounds: only the upper one is sent",
			q: planQ(planDune, func(q *Query) {
				q.Age = Range{Min: day, Max: 7 * day, HasMin: true, HasMax: true}
			}),
			caps: planCapsPlain(),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "dune", MaxAgeDays: 7},
		},
		{
			// search.md rule 5: not checked against supportedParams.
			name: "sent even when the function's params do not list maxage",
			q:    planQ(planDune, planSeason(2, 5), maxAge(2*day)),
			caps: planCapsTV("q", "season", "ep"),
			want: indexer.Request{Function: indexer.FuncTVSearch, Query: "dune", Season: 2, Episode: 5, MaxAgeDays: 2},
		},
		{
			name: "sent with imdbid too",
			q:    planQ(planDune, planIMDb("1160419"), maxAge(day)),
			caps: planCapsMovie("q", "imdbid"),
			want: indexer.Request{Function: indexer.FuncMovie, IMDbID: "1160419", MaxAgeDays: 1},
		},
	})
}

// docs/search.md rule 6.
func TestPlanLimit(t *testing.T) {
	runPlanCases(t, []planCase{
		{
			name: "no limits in caps: 100",
			q:    planQ(planDune),
			caps: planCapsPlain(),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "dune", Limit: 100},
		},
		{
			name: "max below 100 is used",
			q:    planQ(planDune),
			caps: planWithLimits(planCapsPlain(), 50, 25),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "dune", Limit: 50},
		},
		{
			name: "max 0, default used",
			q:    planQ(planDune),
			caps: planWithLimits(planCapsPlain(), 0, 25),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "dune", Limit: 25},
		},
		{
			name: "max above 100 is capped",
			q:    planQ(planDune),
			caps: planWithLimits(planCapsPlain(), 500, 0),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "dune", Limit: 100},
		},
		{
			name: "max 100 stays 100",
			q:    planQ(planDune),
			caps: planWithLimits(planCapsPlain(), 100, 0),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "dune", Limit: 100},
		},
		{
			name: "max 1 is used",
			q:    planQ(planDune),
			caps: planWithLimits(planCapsPlain(), 1, 0),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "dune", Limit: 1},
		},
		{
			name: "max 0, default above 100 is capped",
			q:    planQ(planDune),
			caps: planWithLimits(planCapsPlain(), 0, 250),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "dune", Limit: 100},
		},
		{
			// search.md rule 6: "caps.Limits.Max, else Default": Max wins over Default.
			name: "max wins over a larger default",
			q:    planQ(planDune),
			caps: planWithLimits(planCapsPlain(), 30, 60),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "dune", Limit: 30},
		},
		{
			name: "both 0: 100",
			q:    planQ(planDune),
			caps: planWithLimits(planCapsPlain(), 0, 0),
			want: indexer.Request{Function: indexer.FuncSearch, Query: "dune", Limit: 100},
		},
		{
			name: "limit applies to movie requests too",
			q:    planQ(planIMDb("1160419")),
			caps: planWithLimits(planCapsMovie("q", "imdbid"), 40, 0),
			want: indexer.Request{Function: indexer.FuncMovie, IMDbID: "1160419", Limit: 40},
		},
	})
}

// docs/search.md: "Everything else is filtered locally by Match". The
// request stays what free text alone would give.
func TestPlanLocalOnlyOperators(t *testing.T) {
	base := indexer.Request{Function: indexer.FuncSearch, Query: "dune"}
	rows := []struct {
		name string
		mod  func(*Query)
	}{
		{"size min and max", func(q *Query) { q.Size = Range{Min: 1 << 20, Max: 1 << 30, HasMin: true, HasMax: true} }},
		{"age min", func(q *Query) { q.Age = Range{Min: 86400, HasMin: true} }},
		{"res include", func(q *Query) { q.Resolution = Values{Include: []string{"1080p"}} }},
		{"res exclude", func(q *Query) { q.Resolution = Values{Exclude: []string{"720p"}} }},
		{"source include", func(q *Query) { q.Source = Values{Include: []string{"WEB-DL"}} }},
		{"codec include", func(q *Query) { q.Codec = Values{Include: []string{"H.265"}} }},
		{"hdr include", func(q *Query) { q.HDR = Values{Include: []string{"DV"}} }},
		{"audio include", func(q *Query) { q.Audio = Values{Include: []string{"EAC3"}} }},
		{"group include", func(q *Query) { q.Group = Values{Include: []string{"ntb"}} }},
		{"group exclude", func(q *Query) { q.Group = Values{Exclude: []string{"yify"}} }},
		{"indexer include", func(q *Query) { q.Indexers = Values{Include: []string{"idx1"}} }},
		{"indexer exclude", func(q *Query) { q.Indexers = Values{Exclude: []string{"idx2"}} }},
		{"year", func(q *Query) { q.Year = 2021 }},
		{"exclude categories", func(q *Query) { q.ExcludeCategories = []CategoryValue{{IDs: []int{5040}}} }},
		{"exclude terms", func(q *Query) { q.Exclude = []Term{planTerm("cam")} }},
	}
	var cases []planCase
	for _, r := range rows {
		cases = append(cases, planCase{
			name: r.name + " leaves the request unchanged",
			q:    planQ(planDune, r.mod),
			caps: planCapsTree(),
			want: base,
		})
	}
	runPlanCases(t, cases)
}

// docs/search.md rules 1-6 together.
func TestPlanCombined(t *testing.T) {
	runPlanCases(t, []planCase{
		{
			name: "imdb with resolution and size filters: movie request, q empty, limit from caps",
			q: planQ(planDune, planIMDb("1160419"), func(q *Query) {
				q.Resolution = Values{Include: []string{"2160p"}}
				q.Size = Range{Max: 80 << 30, HasMax: true}
			}),
			caps: planWithLimits(planCapsMovie("q", "imdbid"), 40, 20),
			want: indexer.Request{Function: indexer.FuncMovie, IMDbID: "1160419", Limit: 40},
		},
		{
			name: "tvsearch with words, season, episode, category, max age and limit",
			q: planQ(planSeason(2, 5), planCats(CategoryValue{IDs: []int{5040}}), func(q *Query) {
				q.Include = []Term{planTerm("the", "expanse")}
				q.Age = Range{Max: 3*86400 - 1, HasMax: true}
			}),
			caps: func() indexer.Caps {
				c := planWithLimits(planCapsTV("q", "season", "ep"), 0, 25)
				c.Categories = planCapsTree().Categories
				return c
			}(),
			want: indexer.Request{
				Function:   indexer.FuncTVSearch,
				Query:      "the expanse",
				Categories: []int{5040},
				Season:     2,
				Episode:    5,
				MaxAgeDays: 3,
				Limit:      25,
			},
		},
	})
}

// docs/search.md, "Suggested category".
func TestSuggestCategory(t *testing.T) {
	cases := []struct {
		name string
		ids  []int
		cats []EnvCategory
		want string
	}{
		{
			// docs example
			name: "documented example: Movies [2000], Movies UHD [2045], ids 2000 and 2045",
			ids:  []int{2000, 2045},
			cats: []EnvCategory{
				{Name: "Movies", IndexerCategories: []int{2000}},
				{Name: "Movies UHD", IndexerCategories: []int{2045}},
			},
			want: "Movies UHD",
		},
		{
			name: "documented example with the ids in the other order",
			ids:  []int{2045, 2000},
			cats: []EnvCategory{
				{Name: "Movies", IndexerCategories: []int{2000}},
				{Name: "Movies UHD", IndexerCategories: []int{2045}},
			},
			want: "Movies UHD",
		},
		{
			name: "single exact match",
			ids:  []int{5040},
			cats: []EnvCategory{
				{Name: "Movies", IndexerCategories: []int{2000}},
				{Name: "TV HD", IndexerCategories: []int{5040}},
			},
			want: "TV HD",
		},
		{
			// (1): first category in store order wins
			name: "two categories hold the same id: first in store order",
			ids:  []int{5040},
			cats: []EnvCategory{
				{Name: "TV First", IndexerCategories: []int{5040}},
				{Name: "TV Second", IndexerCategories: []int{5040}},
			},
			want: "TV First",
		},
		{
			name: "category holds the id among several others",
			ids:  []int{5040},
			cats: []EnvCategory{
				{Name: "Mixed", IndexerCategories: []int{2000, 5030, 5040}},
			},
			want: "Mixed",
		},
		{
			// (2): parent match
			name: "parent match when no exact match",
			ids:  []int{5040},
			cats: []EnvCategory{
				{Name: "Movies", IndexerCategories: []int{2000}},
				{Name: "TV", IndexerCategories: []int{5000}},
			},
			want: "TV",
		},
		{
			name: "parent match: first in store order",
			ids:  []int{5040},
			cats: []EnvCategory{
				{Name: "TV A", IndexerCategories: []int{5000}},
				{Name: "TV B", IndexerCategories: []int{5000}},
			},
			want: "TV A",
		},
		{
			name: "exact beats parent even when the parent category comes first",
			ids:  []int{5040},
			cats: []EnvCategory{
				{Name: "TV", IndexerCategories: []int{5000}},
				{Name: "TV HD", IndexerCategories: []int{5040}},
			},
			want: "TV HD",
		},
		{
			name: "subcategory exact match beats parent exact match across categories",
			ids:  []int{2000, 5040},
			cats: []EnvCategory{
				{Name: "Movies", IndexerCategories: []int{2000}},
				{Name: "TV HD", IndexerCategories: []int{5040}},
			},
			want: "TV HD",
		},
		{
			name: "among subcategories the lowest id wins",
			ids:  []int{5040, 2040},
			cats: []EnvCategory{
				{Name: "TV HD", IndexerCategories: []int{5040}},
				{Name: "Movies HD", IndexerCategories: []int{2040}},
			},
			want: "Movies HD",
		},
		{
			name: "among parents the lowest id wins",
			ids:  []int{5000, 2000},
			cats: []EnvCategory{
				{Name: "TV", IndexerCategories: []int{5000}},
				{Name: "Movies", IndexerCategories: []int{2000}},
			},
			want: "Movies",
		},
		{
			name: "an exact match of a later id beats a parent match of an earlier id",
			ids:  []int{2040, 5000},
			cats: []EnvCategory{
				{Name: "Movies", IndexerCategories: []int{2000}},
				{Name: "TV", IndexerCategories: []int{5000}},
			},
			want: "TV",
		},
		{
			// search.md "Suggested category" (2): store order decides, not id order
			name: "parent match with several ids: first category in store order",
			ids:  []int{5040, 2040},
			cats: []EnvCategory{
				{Name: "TV", IndexerCategories: []int{5000}},
				{Name: "Movies", IndexerCategories: []int{2000}},
			},
			want: "TV",
		},
		{
			// (3)
			name: "no match: default category",
			ids:  []int{8010},
			cats: []EnvCategory{
				{Name: "Movies", IndexerCategories: []int{2000}},
				{Name: "Default", IsDefault: true},
			},
			want: "Default",
		},
		{
			name: "no match and no default: empty",
			ids:  []int{8010},
			cats: []EnvCategory{
				{Name: "Movies", IndexerCategories: []int{2000}},
			},
			want: "",
		},
		{
			name: "no categories at all: empty",
			ids:  []int{5040},
			want: "",
		},
		{
			name: "nil ids: default category",
			ids:  nil,
			cats: []EnvCategory{
				{Name: "Movies", IndexerCategories: []int{2000}},
				{Name: "Default", IsDefault: true},
			},
			want: "Default",
		},
		{
			name: "nil ids and no default: empty",
			cats: []EnvCategory{
				{Name: "Movies", IndexerCategories: []int{2000}},
			},
			want: "",
		},
		{
			name: "default category with its own ids takes part in the exact match",
			ids:  []int{5040},
			cats: []EnvCategory{
				{Name: "Movies", IndexerCategories: []int{2000}},
				{Name: "Other", IndexerCategories: []int{5040}, IsDefault: true},
			},
			want: "Other",
		},
		{
			name: "default category with its own ids takes part in the parent match",
			ids:  []int{5040},
			cats: []EnvCategory{
				{Name: "Movies", IndexerCategories: []int{2000}},
				{Name: "Other", IndexerCategories: []int{5000}, IsDefault: true},
			},
			want: "Other",
		},
		{
			name: "default category with ids that do not match is the fallback",
			ids:  []int{8010},
			cats: []EnvCategory{
				{Name: "Other", IndexerCategories: []int{5040}, IsDefault: true},
				{Name: "Movies", IndexerCategories: []int{2000}},
			},
			want: "Other",
		},
		{
			name: "default category without ids does not win over an exact match that comes later",
			ids:  []int{5040},
			cats: []EnvCategory{
				{Name: "Default", IsDefault: true},
				{Name: "TV HD", IndexerCategories: []int{5040}},
			},
			want: "TV HD",
		},
		{
			name: "default category without ids does not win over a parent match that comes later",
			ids:  []int{5040},
			cats: []EnvCategory{
				{Name: "Default", IsDefault: true},
				{Name: "TV", IndexerCategories: []int{5000}},
			},
			want: "TV",
		},
		{
			name: "parent id of another thousand does not match",
			ids:  []int{5040},
			cats: []EnvCategory{
				{Name: "Movies", IndexerCategories: []int{2000}},
				{Name: "Default", IsDefault: true},
			},
			want: "Default",
		},
		{
			// a category's subcategory id does not make it a match for the parent id
			name: "category holding a subcategory does not match a parent id",
			ids:  []int{5000},
			cats: []EnvCategory{
				{Name: "TV HD", IndexerCategories: []int{5040}},
				{Name: "Default", IsDefault: true},
			},
			want: "Default",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := SuggestCategory(tc.ids, tc.cats); got != tc.want {
				t.Errorf("SuggestCategory(%v) = %q, want %q", tc.ids, got, tc.want)
			}
		})
	}
}

// docs/search-syntax.md rule 6: the q parameter carries the normalized
// word, so an indexer is asked for greys, not for grey s.
func TestPlanApostropheInQ(t *testing.T) {
	for _, raw := range []string{"grey's", "grey’s"} {
		t.Run(raw, func(t *testing.T) {
			got, err := Plan(Parse(raw, Env{}), planCapsPlain())
			if err != nil {
				t.Fatalf("Plan(%q) error = %v", raw, err)
			}
			if want := "greys"; got.Query != want {
				t.Errorf("Plan(%q).Query = %q, want %q", raw, got.Query, want)
			}
		})
	}
}
