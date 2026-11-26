package search

import (
	"fmt"
	"math"
	"math/rand"
	"reflect"
	"testing"
	"time"

	"downstream/internal/indexer"
)

const rankTolerance = 1e-9

var rankNow = time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)

// rankDaysAgo returns rankNow minus d days.
func rankDaysAgo(d float64) time.Time {
	return rankNow.Add(-time.Duration(d * 24 * float64(time.Hour)))
}

// rankQuery builds a query with n single-word include terms.
func rankQuery(n int) Query {
	q := Query{Season: -1, Episode: -1}
	for i := 0; i < n; i++ {
		q.Include = append(q.Include, Term{Tokens: []string{fmt.Sprintf("w%d", i)}})
	}
	return q
}

// rankWordsOf returns n title words.
func rankWordsOf(n int) []string {
	words := make([]string, n)
	for i := range words {
		words[i] = fmt.Sprintf("t%d", i)
	}
	return words
}

// rankSources builds one source per grabs value; the first one is
// passworded when password is set.
func rankSources(password bool, grabs ...int) []Source {
	sources := make([]Source, len(grabs))
	for i, g := range grabs {
		sources[i] = Source{
			IndexerID:   fmt.Sprintf("i%d", i),
			IndexerName: fmt.Sprintf("indexer %d", i),
			Item:        indexer.Item{Grabs: g},
		}
	}
	if password && len(sources) > 0 {
		sources[0].Item.Password = true
	}
	return sources
}

func rankClose(a, b float64) bool { return math.Abs(a-b) <= rankTolerance }

func TestScore(t *testing.T) {
	type tc struct {
		name       string
		q          Query
		titleWords []string
		sources    []Source
		published  time.Time
		want       float64
	}
	var zeroTime time.Time
	// Isolating helpers: with an empty query the title part is 1, one
	// source without known grabs gives complete = 1/3, and an unknown date
	// gives fresh = 0. Each group below varies one component.
	tests := []tc{
		// search.md Ranking: title = words(q) / max(words(q), titleWords(r)).
		{
			name: "title: 2 query words vs 2 title words is 1",
			q:    rankQuery(2), titleWords: rankWordsOf(2),
			sources: rankSources(false, -1), published: zeroTime,
			want: 0.5*1 + 0.2*0 + 0.15*(1.0/3) + 0.15*0,
		},
		{
			name: "title: 2 query words vs 4 title words is 0.5",
			q:    rankQuery(2), titleWords: rankWordsOf(4),
			sources: rankSources(false, -1), published: zeroTime,
			want: 0.5*0.5 + 0.2*0 + 0.15*(1.0/3) + 0.15*0,
		},
		{
			name: "title: 1 query word vs 4 title words is 0.25",
			q:    rankQuery(1), titleWords: rankWordsOf(4),
			sources: rankSources(false, -1), published: zeroTime,
			want: 0.5*0.25 + 0.2*0 + 0.15*(1.0/3) + 0.15*0,
		},
		{
			name: "title: more query words than title words is 1",
			q:    rankQuery(4), titleWords: rankWordsOf(2),
			sources: rankSources(false, -1), published: zeroTime,
			want: 0.5*1 + 0.2*0 + 0.15*(1.0/3) + 0.15*0,
		},
		{
			// search.md Ranking: "1 when the query has no words".
			name: "title: query without words is 1",
			q:    rankQuery(0), titleWords: rankWordsOf(5),
			sources: rankSources(false, -1), published: zeroTime,
			want: 0.5*1 + 0.2*0 + 0.15*(1.0/3) + 0.15*0,
		},
		{
			// search.md Ranking: "When either is 0, title is 1".
			name: "title: empty titleWords is 1",
			q:    rankQuery(3), titleWords: nil,
			sources: rankSources(false, -1), published: zeroTime,
			want: 0.5*1 + 0.2*0 + 0.15*(1.0/3) + 0.15*0,
		},
		{
			name: "title: both empty is 1",
			q:    rankQuery(0), titleWords: nil,
			sources: rankSources(false, -1), published: zeroTime,
			want: 0.5*1 + 0.2*0 + 0.15*(1.0/3) + 0.15*0,
		},
		{
			// search.md Ranking: words(q) is len(Tokens) summed over Include, so a
			// phrase counts each of its tokens.
			name: "title: a phrase counts each token (3 tokens vs 6 title words)",
			q: Query{Include: []Term{
				{Tokens: []string{"the", "expanse"}},
				{Tokens: []string{"s02e05"}},
			}, Season: -1, Episode: -1},
			titleWords: rankWordsOf(6),
			sources:    rankSources(false, -1), published: zeroTime,
			want: 0.5*0.5 + 0.2*0 + 0.15*(1.0/3) + 0.15*0,
		},
		{
			name: "title: a phrase counts each token (3 tokens vs 3 title words)",
			q: Query{Include: []Term{
				{Tokens: []string{"the", "expanse"}},
				{Tokens: []string{"s02e05"}},
			}, Season: -1, Episode: -1},
			titleWords: rankWordsOf(3),
			sources:    rankSources(false, -1), published: zeroTime,
			want: 0.5*1 + 0.2*0 + 0.15*(1.0/3) + 0.15*0,
		},
		{
			// search.md Ranking: excludes do not count.
			name: "title: Exclude terms do not count",
			q: Query{
				Include: []Term{{Tokens: []string{"a"}}, {Tokens: []string{"b"}}},
				Exclude: []Term{{Tokens: []string{"x", "y", "z"}}, {Tokens: []string{"w"}}},
				Season:  -1, Episode: -1,
			},
			titleWords: rankWordsOf(2),
			sources:    rankSources(false, -1), published: zeroTime,
			want: 0.5*1 + 0.2*0 + 0.15*(1.0/3) + 0.15*0,
		},
		{
			name: "title: query with only excludes has no words",
			q: Query{
				Exclude: []Term{{Tokens: []string{"x", "y"}}},
				Season:  -1, Episode: -1,
			},
			titleWords: rankWordsOf(4),
			sources:    rankSources(false, -1), published: zeroTime,
			want: 0.5*1 + 0.2*0 + 0.15*(1.0/3) + 0.15*0,
		},

		// grabs = min(1, log10(1+G)/3), G = sum of known grabs.
		{
			name: "grabs: 0 known grabs gives 0",
			q:    rankQuery(0), sources: rankSources(false, 0), published: zeroTime,
			want: 0.5*1 + 0.2*0 + 0.15*(1.0/3) + 0.15*0,
		},
		{
			name: "grabs: 9 gives log10(10)/3",
			q:    rankQuery(0), sources: rankSources(false, 9), published: zeroTime,
			want: 0.5*1 + 0.2*(math.Log10(10)/3) + 0.15*(1.0/3) + 0.15*0,
		},
		{
			name: "grabs: 150 gives log10(151)/3",
			q:    rankQuery(0), sources: rankSources(false, 150), published: zeroTime,
			want: 0.5*1 + 0.2*(math.Log10(1+150)/3) + 0.15*(1.0/3) + 0.15*0,
		},
		{
			// search.md Ranking: known grabs are summed over every source; -1 adds nothing.
			name: "grabs: sum over sources, -1 ignored (100 + 50 + -1 = 150)",
			q:    rankQuery(0), sources: rankSources(false, 100, 50, -1), published: zeroTime,
			want: 0.5*1 + 0.2*(math.Log10(1+150)/3) + 0.15*(3.0/3) + 0.15*0,
		},
		{
			name: "grabs: all unknown adds nothing (-1 is not subtracted)",
			q:    rankQuery(0), sources: rankSources(false, -1, -1), published: zeroTime,
			want: 0.5*1 + 0.2*0 + 0.15*(2.0/3) + 0.15*0,
		},
		{
			name: "grabs: 999 gives exactly 1 (log10(1000)/3)",
			q:    rankQuery(0), sources: rankSources(false, 999), published: zeroTime,
			want: 0.5*1 + 0.2*1 + 0.15*(1.0/3) + 0.15*0,
		},
		{
			name: "grabs: 1000 is capped at 1",
			q:    rankQuery(0), sources: rankSources(false, 1000), published: zeroTime,
			want: 0.5*1 + 0.2*1 + 0.15*(1.0/3) + 0.15*0,
		},
		{
			name: "grabs: 100000 is capped at 1",
			q:    rankQuery(0), sources: rankSources(false, 60000, 40000), published: zeroTime,
			want: 0.5*1 + 0.2*1 + 0.15*(2.0/3) + 0.15*0,
		},

		// complete = min(3, sources)/3, halved when any source is passworded.
		{
			name: "complete: 1 source is 1/3",
			q:    rankQuery(0), sources: rankSources(false, -1), published: zeroTime,
			want: 0.5*1 + 0.15*(1.0/3),
		},
		{
			name: "complete: 2 sources is 2/3",
			q:    rankQuery(0), sources: rankSources(false, -1, -1), published: zeroTime,
			want: 0.5*1 + 0.15*(2.0/3),
		},
		{
			name: "complete: 3 sources is 1",
			q:    rankQuery(0), sources: rankSources(false, -1, -1, -1), published: zeroTime,
			want: 0.5*1 + 0.15*1,
		},
		{
			name: "complete: 5 sources is capped at 1",
			q:    rankQuery(0), sources: rankSources(false, -1, -1, -1, -1, -1), published: zeroTime,
			want: 0.5*1 + 0.15*1,
		},
		{
			name: "complete: password on 1 source halves to 1/6",
			q:    rankQuery(0), sources: rankSources(true, -1), published: zeroTime,
			want: 0.5*1 + 0.15*((1.0/3)*0.5),
		},
		{
			name: "complete: password on one of 3 sources halves to 0.5",
			q:    rankQuery(0), sources: rankSources(true, -1, -1, -1), published: zeroTime,
			want: 0.5*1 + 0.15*(1*0.5),
		},
		{
			name: "complete: password on one of 5 sources halves the capped value",
			q:    rankQuery(0), sources: rankSources(true, -1, -1, -1, -1, -1), published: zeroTime,
			want: 0.5*1 + 0.15*(1*0.5),
		},
		{
			// search.md Ranking: "0.5 if any source has Password", not per source.
			name: "complete: two passworded sources still halve only once",
			q:    rankQuery(0),
			sources: func() []Source {
				s := rankSources(true, -1, -1, -1)
				s[1].Item.Password = true
				return s
			}(),
			published: zeroTime,
			want:      0.5*1 + 0.15*(1*0.5),
		},
		{
			name: "complete: no sources gives 0",
			q:    rankQuery(0), sources: nil, published: zeroTime,
			want: 0.5 * 1,
		},

		// fresh = 1 / (1 + ageDays/30).
		{
			name: "fresh: published now is 1",
			q:    rankQuery(0), sources: rankSources(false, -1), published: rankNow,
			want: 0.5*1 + 0.15*(1.0/3) + 0.15*1,
		},
		{
			name: "fresh: 30 days old is 0.5",
			q:    rankQuery(0), sources: rankSources(false, -1), published: rankDaysAgo(30),
			want: 0.5*1 + 0.15*(1.0/3) + 0.15*0.5,
		},
		{
			name: "fresh: 15 days old is 2/3",
			q:    rankQuery(0), sources: rankSources(false, -1), published: rankDaysAgo(15),
			want: 0.5*1 + 0.15*(1.0/3) + 0.15*(1/(1+15.0/30)),
		},
		{
			// search.md Ranking: ageDays is fractional.
			name: "fresh: 12 hours old uses fractional days (0.5 days)",
			q:    rankQuery(0), sources: rankSources(false, -1), published: rankNow.Add(-12 * time.Hour),
			want: 0.5*1 + 0.15*(1.0/3) + 0.15*(1/(1+0.5/30)),
		},
		{
			name: "fresh: 300 days old is 1/11",
			q:    rankQuery(0), sources: rankSources(false, -1), published: rankDaysAgo(300),
			want: 0.5*1 + 0.15*(1.0/3) + 0.15*(1.0/11),
		},
		{
			// search.md Ranking: clamped at 0 days for dates in the future.
			name: "fresh: a date in the future is clamped to 1",
			q:    rankQuery(0), sources: rankSources(false, -1), published: rankNow.Add(48 * time.Hour),
			want: 0.5*1 + 0.15*(1.0/3) + 0.15*1,
		},
		{
			// search.md Ranking: zero PublishedAt gives fresh = 0.
			name: "fresh: zero date gives 0",
			q:    rankQuery(0), sources: rankSources(false, -1), published: zeroTime,
			want: 0.5*1 + 0.15*(1.0/3) + 0.15*0,
		},

		// All parts together.
		{
			name: "combined: every component away from its extreme",
			q:    Query{Include: []Term{{Tokens: []string{"the", "expanse"}}}, Season: -1, Episode: -1},
			// title 2/4 = 0.5; grabs 100+50 (+ unknown) = 150; 2 sources = 2/3; 15 days old.
			titleWords: rankWordsOf(4),
			sources:    rankSources(false, 100, 50),
			published:  rankDaysAgo(15),
			want:       0.5*0.5 + 0.2*(math.Log10(1+150)/3) + 0.15*(2.0/3) + 0.15*(1/(1+15.0/30)),
		},
		{
			name: "combined: passworded result with 3 sources and 1000 grabs",
			q:    rankQuery(1), titleWords: rankWordsOf(2),
			sources:   rankSources(true, 400, 400, 200),
			published: rankDaysAgo(30),
			want:      0.5*0.5 + 0.2*1 + 0.15*(1*0.5) + 0.15*0.5,
		},
		{
			name: "combined: best possible result is 1",
			q:    rankQuery(2), titleWords: rankWordsOf(2),
			sources:   rankSources(false, 1000, 1000, 1000),
			published: rankNow,
			want:      0.5*1 + 0.2*1 + 0.15*1 + 0.15*1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := Result{
				Info:        ReleaseInfo{TitleWords: tt.titleWords, Season: -1, Episode: -1},
				Sources:     tt.sources,
				PublishedAt: tt.published,
			}
			got := Score(tt.q, r, rankNow)
			if !rankClose(got, tt.want) {
				t.Errorf("Score = %.12f, want %.12f", got, tt.want)
			}
			if got < 0 || got > 1+rankTolerance {
				t.Errorf("Score = %v, outside [0, 1]", got)
			}
		})
	}

	t.Run("score stays inside [0, 1] for extreme inputs", func(t *testing.T) {
		extremes := []Result{
			{Info: ReleaseInfo{TitleWords: rankWordsOf(100)}},
			{
				Info:        ReleaseInfo{TitleWords: rankWordsOf(1)},
				Sources:     rankSources(false, 1<<30, 1<<30, 1<<30, 1<<30),
				PublishedAt: rankNow.Add(1000 * 24 * time.Hour),
			},
			{
				Info:        ReleaseInfo{TitleWords: rankWordsOf(100)},
				Sources:     rankSources(true, -1),
				PublishedAt: rankDaysAgo(100000),
			},
		}
		for i, r := range extremes {
			for _, q := range []Query{rankQuery(0), rankQuery(1), rankQuery(50)} {
				got := Score(q, r, rankNow)
				if got < 0 || got > 1+rankTolerance {
					t.Errorf("extreme %d: Score = %v, outside [0, 1]", i, got)
				}
			}
		}
	})

	t.Run("now is a parameter: the same result is older at a later now", func(t *testing.T) {
		r := Result{
			Info:        ReleaseInfo{TitleWords: rankWordsOf(1)},
			Sources:     rankSources(false, -1),
			PublishedAt: rankNow,
		}
		q := rankQuery(1)
		early := Score(q, r, rankNow)
		late := Score(q, r, rankNow.Add(30*24*time.Hour))
		if !rankClose(early-late, 0.15*0.5) {
			t.Errorf("score drop after 30 days = %v, want %v", early-late, 0.15*0.5)
		}
	})
}

// rankRes builds a result for sort tests.
func rankRes(id string, score float64, pub time.Time, size int64, grabs ...int) Result {
	return Result{
		ID:          id,
		Title:       "title " + id,
		Size:        size,
		Score:       score,
		PublishedAt: pub,
		Sources:     rankSources(false, grabs...),
	}
}

func rankIDs(results []Result) []string {
	ids := make([]string, len(results))
	for i, r := range results {
		ids[i] = r.ID
	}
	return ids
}

func TestSortResults(t *testing.T) {
	var zeroTime time.Time
	d1, d2, d5, d9 := rankDaysAgo(1), rankDaysAgo(2), rankDaysAgo(5), rankDaysAgo(9)

	tests := []struct {
		name    string
		sort    Sort
		results []Result
		want    []string
	}{
		{
			name: "relevance: score descending",
			sort: SortRelevance,
			results: []Result{
				rankRes("r-a", 0.2, d1, 10),
				rankRes("r-b", 0.9, d9, 10),
				rankRes("r-c", 0.5, d5, 10),
			},
			want: []string{"r-b", "r-c", "r-a"},
		},
		{
			// search.md Ranking: score, then PublishedAt desc, then ID asc.
			name: "relevance: ties by PublishedAt descending, then ID ascending, zero date last of the tie",
			sort: SortRelevance,
			results: []Result{
				rankRes("r-a", 0.9, d5, 10),
				rankRes("r-z", 0.9, zeroTime, 10),
				rankRes("r-c", 0.9, d1, 10),
				rankRes("r-d", 0.5, d1, 10),
				rankRes("r-b", 0.9, d1, 10),
				rankRes("r-e", 0.95, d9, 10),
			},
			want: []string{"r-e", "r-b", "r-c", "r-a", "r-z", "r-d"},
		},
		{
			name: "age: newest first, unknown dates last",
			sort: SortAge,
			results: []Result{
				rankRes("r-a", 0.9, d5, 10),
				rankRes("r-b", 0.1, d1, 10),
				rankRes("r-c", 0.5, zeroTime, 10),
				rankRes("r-d", 0.7, d9, 10),
			},
			want: []string{"r-b", "r-a", "r-d", "r-c"},
		},
		{
			// search.md Ranking: ties after the primary key: score desc, then ID asc
			// (PublishedAt is equal here); unknown dates are last whatever their score.
			name: "age: equal dates tie by score descending, then ID ascending; unknown last",
			sort: SortAge,
			results: []Result{
				rankRes("r-1", 0.1, d5, 10),
				rankRes("r-2", 0.8, d5, 10),
				rankRes("r-0", 0.8, d5, 10),
				rankRes("r-4", 0.99, zeroTime, 10),
				rankRes("r-5", 0.2, zeroTime, 10),
				rankRes("r-3", 0.3, d1, 10),
			},
			want: []string{"r-3", "r-0", "r-2", "r-1", "r-4", "r-5"},
		},
		{
			name: "size: largest first",
			sort: SortSize,
			results: []Result{
				rankRes("r-a", 0.9, d1, 100),
				rankRes("r-b", 0.1, d1, 5000),
				rankRes("r-c", 0.5, d1, 0),
				rankRes("r-d", 0.5, d1, 700),
			},
			want: []string{"r-b", "r-d", "r-a", "r-c"},
		},
		{
			name: "size: equal sizes tie by score, then PublishedAt descending, then ID ascending",
			sort: SortSize,
			results: []Result{
				rankRes("r-s1", 0.5, d5, 100),
				rankRes("r-s2", 0.5, d2, 100),
				rankRes("r-s0", 0.5, d2, 100),
				rankRes("r-s4", 0.7, d9, 100),
				rankRes("r-s5", 0.1, d9, 500),
				rankRes("r-s6", 0.9, d1, 0),
			},
			want: []string{"r-s5", "r-s4", "r-s0", "r-s2", "r-s1", "r-s6"},
		},
		{
			name: "grabs: summed known grabs descending",
			sort: SortGrabs,
			results: []Result{
				rankRes("r-a", 0.9, d1, 10, 10),
				rankRes("r-b", 0.1, d1, 10, 100, 50),
				rankRes("r-c", 0.5, d1, 10, 120),
				rankRes("r-d", 0.5, d1, 10, 5, -1, 5),
			},
			// 10, 150, 120, 10 (the -1 adds nothing); a and d tie, score decides
			want: []string{"r-b", "r-c", "r-a", "r-d"},
		},
		{
			// search.md Ranking: grabs sort uses 0 when no source knows its grabs.
			name: "grabs: unknown counts as 0 and ties by score, then PublishedAt, then ID",
			sort: SortGrabs,
			results: []Result{
				rankRes("r-g1", 0.3, d1, 10, 100, -1),
				rankRes("r-g2", 0.6, d1, 10, 60, 40),
				rankRes("r-g3", 0.9, d1, 10, -1),
				rankRes("r-g4", 0.2, d1, 10, 0),
				rankRes("r-g5", 0.1, d1, 10, 500),
				rankRes("r-g6", 0.2, d2, 10),
				rankRes("r-g7", 0.2, d2, 10, 0, -1),
			},
			// 100, 100, 0, 0, 500, 0 (no sources), 0. The zero group ties by score
			// (g3 first), then PublishedAt descending (g4 before g6, g7), then ID.
			want: []string{"r-g5", "r-g2", "r-g1", "r-g3", "r-g4", "r-g6", "r-g7"},
		},
		{
			// search.md Ranking: an unknown sort value sorts like relevance.
			name: "unknown sort value sorts like relevance",
			sort: Sort("bogus"),
			results: []Result{
				rankRes("r-a", 0.2, d1, 900, 900),
				rankRes("r-b", 0.9, d9, 1, 1),
				rankRes("r-c", 0.5, d5, 500, 500),
			},
			want: []string{"r-b", "r-c", "r-a"},
		},
		{
			name: "empty sort value sorts like relevance",
			sort: Sort(""),
			results: []Result{
				rankRes("r-a", 0.2, d1, 900),
				rankRes("r-b", 0.9, d9, 1),
			},
			want: []string{"r-b", "r-a"},
		},
		{
			name:    "empty input",
			sort:    SortRelevance,
			results: nil,
			want:    []string{},
		},
		{
			name:    "single result",
			sort:    SortSize,
			results: []Result{rankRes("r-a", 0.2, d1, 900)},
			want:    []string{"r-a"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			results := append([]Result(nil), tt.results...)
			SortResults(results, tt.sort)
			if got := rankIDs(results); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("order = %v, want %v", got, tt.want)
			}
		})
	}

	t.Run("sorts in place", func(t *testing.T) {
		results := []Result{rankRes("r-a", 0.1, d1, 1), rankRes("r-b", 0.9, d1, 1)}
		SortResults(results, SortRelevance)
		if results[0].ID != "r-b" || results[1].ID != "r-a" {
			t.Errorf("slice not sorted in place: %v", rankIDs(results))
		}
	})

	t.Run("results with identical keys keep input order (stable)", func(t *testing.T) {
		same := func(title string) Result {
			r := rankRes("r-same", 0.5, d1, 100, 10)
			r.Title = title
			return r
		}
		for _, s := range []Sort{SortRelevance, SortAge, SortSize, SortGrabs} {
			results := []Result{same("first"), same("second"), same("third")}
			SortResults(results, s)
			titles := []string{results[0].Title, results[1].Title, results[2].Title}
			if !reflect.DeepEqual(titles, []string{"first", "second", "third"}) {
				t.Errorf("sort %q: order = %v, want input order", s, titles)
			}
		}
	})

	t.Run("a shuffled copy sorts to the same order", func(t *testing.T) {
		base := []Result{
			rankRes("r-01", 0.9, d1, 100, 10),
			rankRes("r-02", 0.9, d1, 100, 10),
			rankRes("r-03", 0.9, d2, 100, 10),
			rankRes("r-04", 0.5, d2, 300, 70),
			rankRes("r-05", 0.5, d5, 300, 70),
			rankRes("r-06", 0.5, zeroTime, 300, -1),
			rankRes("r-07", 0.1, zeroTime, 0, -1),
			rankRes("r-08", 0.1, d9, 0),
			rankRes("r-09", 0.7, d9, 50, 5, 5),
			rankRes("r-10", 0.7, d5, 50, 10),
		}
		for _, s := range []Sort{SortRelevance, SortAge, SortSize, SortGrabs, Sort("other")} {
			want := append([]Result(nil), base...)
			SortResults(want, s)
			rng := rand.New(rand.NewSource(42))
			for i := 0; i < 20; i++ {
				got := append([]Result(nil), base...)
				rng.Shuffle(len(got), func(a, b int) { got[a], got[b] = got[b], got[a] })
				SortResults(got, s)
				if !reflect.DeepEqual(rankIDs(got), rankIDs(want)) {
					t.Fatalf("sort %q, shuffle %d: order = %v, want %v", s, i, rankIDs(got), rankIDs(want))
				}
			}
		}
	})
}

// rankSrc builds a source for OrderSources tests; the id doubles as the
// label in expectations.
func rankSrc(id, name string, grabs int, password bool, posted time.Time) Source {
	return Source{
		IndexerID:   id,
		IndexerName: name,
		Item:        indexer.Item{GUID: "guid-" + id, Grabs: grabs, Password: password, PostedAt: posted},
	}
}

func rankSrcIDs(sources []Source) []string {
	ids := make([]string, len(sources))
	for i, s := range sources {
		ids[i] = s.IndexerID
	}
	return ids
}

func TestOrderSources(t *testing.T) {
	var zeroTime time.Time
	d1, d2, d5 := rankDaysAgo(1), rankDaysAgo(2), rankDaysAgo(5)

	tests := []struct {
		name    string
		sources []Source
		want    []string
	}{
		{
			name: "not passworded first",
			sources: []Source{
				rankSrc("pw", "a", 900, true, d1),
				rankSrc("ok", "b", 0, false, d5),
			},
			want: []string{"ok", "pw"},
		},
		{
			name: "passworded status beats grabs, date and name",
			sources: []Source{
				rankSrc("pw1", "a", 999, true, d1),
				rankSrc("ok1", "z", -1, false, zeroTime),
				rankSrc("pw2", "a", 999, true, d1),
				rankSrc("ok2", "y", -1, false, zeroTime),
			},
			want: []string{"ok2", "ok1", "pw1", "pw2"},
		},
		{
			name: "grabs descending",
			sources: []Source{
				rankSrc("g5", "a", 5, false, d1),
				rankSrc("g50", "a", 50, false, d1),
				rankSrc("g10", "a", 10, false, d1),
			},
			want: []string{"g50", "g10", "g5"},
		},
		{
			// search.md Ranking: unknown (-1) after every known count, including 0.
			name: "grabs: -1 comes after 0",
			sources: []Source{
				rankSrc("unknown", "a", -1, false, d1),
				rankSrc("zero", "a", 0, false, d1),
				rankSrc("five", "a", 5, false, d1),
			},
			want: []string{"five", "zero", "unknown"},
		},
		{
			name: "grabs beat date and name",
			sources: []Source{
				rankSrc("new-few", "a", 1, false, d1),
				rankSrc("old-many", "z", 100, false, d5),
			},
			want: []string{"old-many", "new-few"},
		},
		{
			name: "post date descending, zero last",
			sources: []Source{
				rankSrc("old", "a", 7, false, d5),
				rankSrc("none", "a", 7, false, zeroTime),
				rankSrc("new", "a", 7, false, d1),
				rankSrc("mid", "a", 7, false, d2),
			},
			want: []string{"new", "mid", "old", "none"},
		},
		{
			name: "date beats name",
			sources: []Source{
				rankSrc("old-a", "alpha", 7, false, d5),
				rankSrc("new-z", "zulu", 7, false, d1),
			},
			want: []string{"new-z", "old-a"},
		},
		{
			name: "indexer name ascending",
			sources: []Source{
				rankSrc("c", "charlie", 7, false, d1),
				rankSrc("a", "alpha", 7, false, d1),
				rankSrc("b", "bravo", 7, false, d1),
			},
			want: []string{"a", "b", "c"},
		},
		{
			name: "name breaks ties between unknown dates",
			sources: []Source{
				rankSrc("b", "bravo", -1, false, zeroTime),
				rankSrc("a", "alpha", -1, false, zeroTime),
			},
			want: []string{"a", "b"},
		},
		{
			name: "equal keys keep input order",
			sources: []Source{
				rankSrc("third", "same", 7, false, d1),
				rankSrc("first", "same", 7, false, d1),
				rankSrc("second", "same", 7, false, d1),
			},
			want: []string{"third", "first", "second"},
		},
		{
			name: "a stable order survives next to differing sources",
			sources: []Source{
				rankSrc("t1", "same", 7, false, d1),
				rankSrc("top", "same", 70, false, d1),
				rankSrc("t2", "same", 7, false, d1),
				rankSrc("t3", "same", 7, false, d1),
			},
			want: []string{"top", "t1", "t2", "t3"},
		},
		{
			name: "all four keys together",
			sources: []Source{
				rankSrc("pw", "a", 500, true, d1),
				rankSrc("unk", "a", -1, false, d1),
				rankSrc("zero-old", "b", 0, false, d5),
				rankSrc("zero-new-b", "b", 0, false, d1),
				rankSrc("zero-new-a", "a", 0, false, d1),
				rankSrc("many", "z", 20, false, zeroTime),
			},
			want: []string{"many", "zero-new-a", "zero-new-b", "zero-old", "unk", "pw"},
		},
		{
			name:    "single source",
			sources: []Source{rankSrc("only", "a", 1, false, d1)},
			want:    []string{"only"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := append([]Source(nil), tt.sources...)
			got := OrderSources(input)
			if ids := rankSrcIDs(got); !reflect.DeepEqual(ids, tt.want) {
				t.Errorf("order = %v, want %v", ids, tt.want)
			}
			if !reflect.DeepEqual(input, tt.sources) {
				t.Errorf("input was modified: %v, want %v", rankSrcIDs(input), rankSrcIDs(tt.sources))
			}
		})
	}

	t.Run("returns a new slice that does not alias the input", func(t *testing.T) {
		input := []Source{
			rankSrc("a", "alpha", 1, false, d1),
			rankSrc("b", "bravo", 1, false, d1),
		}
		got := OrderSources(input)
		if len(got) != 2 {
			t.Fatalf("got %d sources, want 2", len(got))
		}
		got[0] = rankSrc("changed", "x", 0, false, d1)
		if input[0].IndexerID != "a" {
			t.Errorf("changing the result changed the input: %v", rankSrcIDs(input))
		}
	})

	t.Run("sources keep all their fields", func(t *testing.T) {
		input := []Source{rankSrc("a", "alpha", 3, false, d1)}
		input[0].CategoryName = "TV > HD"
		input[0].Item.Categories = []int{5040}
		got := OrderSources(input)
		if len(got) != 1 || !reflect.DeepEqual(got[0], input[0]) {
			t.Errorf("got %+v, want %+v", got, input)
		}
	})

	t.Run("empty input gives no sources", func(t *testing.T) {
		if got := OrderSources(nil); len(got) != 0 {
			t.Errorf("OrderSources(nil) has %d sources, want 0", len(got))
		}
		if got := OrderSources([]Source{}); len(got) != 0 {
			t.Errorf("OrderSources([]) has %d sources, want 0", len(got))
		}
	})
}
