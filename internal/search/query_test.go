package search

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// Helpers. Every package-level name starts with "query" because other test
// files in this package are written in parallel.
// ---------------------------------------------------------------------------

// queryMod changes the expected Query of a case. The base is queryBase(raw).
type queryMod func(*Query)

// queryBase is the expected Query of a query that produced nothing.
func queryBase(raw string) Query {
	return Query{Raw: raw, Season: -1, Episode: -1}
}

func queryTerm(tokens ...string) Term { return Term{Tokens: tokens} }

func queryAll(mods ...queryMod) queryMod {
	return func(q *Query) {
		for _, m := range mods {
			m(q)
		}
	}
}

// queryInc adds one positive term.
func queryInc(tokens ...string) queryMod {
	return func(q *Query) { q.Include = append(q.Include, queryTerm(tokens...)) }
}

// queryExc adds one excluded term.
func queryExc(tokens ...string) queryMod {
	return func(q *Query) { q.Exclude = append(q.Exclude, queryTerm(tokens...)) }
}

// queryProb adds one problem.
func queryProb(start, end int, msg string) queryMod {
	return func(q *Query) { q.Problems = append(q.Problems, Problem{Start: start, End: end, Message: msg}) }
}

func querySize(r Range) queryMod { return func(q *Query) { q.Size = r } }
func queryAge(r Range) queryMod  { return func(q *Query) { q.Age = r } }

func queryMin(n int64) Range                { return Range{Min: n, HasMin: true} }
func queryMax(n int64) Range                { return Range{Max: n, HasMax: true} }
func queryBetween(lo, hi int64) Range       { return Range{Min: lo, HasMin: true, Max: hi, HasMax: true} }
func querySeasonEp(s, e int) queryMod       { return func(q *Query) { q.Season, q.Episode = s, e } }
func queryIMDb(digits string) queryMod      { return func(q *Query) { q.IMDbID = digits } }
func queryYear(y int) queryMod              { return func(q *Query) { q.Year = y } }
func queryCats(v ...CategoryValue) queryMod { return func(q *Query) { q.Categories = v } }
func queryNotCats(v ...CategoryValue) queryMod {
	return func(q *Query) { q.ExcludeCategories = v }
}

// queryField selects one Values field of a Query.
type queryField func(*Query) *Values

func queryFResolution(q *Query) *Values { return &q.Resolution }
func queryFSource(q *Query) *Values     { return &q.Source }
func queryFCodec(q *Query) *Values      { return &q.Codec }
func queryFHDR(q *Query) *Values        { return &q.HDR }
func queryFAudio(q *Query) *Values      { return &q.Audio }
func queryFGroup(q *Query) *Values      { return &q.Group }
func queryFIndexers(q *Query) *Values   { return &q.Indexers }

// queryIn adds include values.
func queryIn(f queryField, vals ...string) queryMod {
	return func(q *Query) { v := f(q); v.Include = append(v.Include, vals...) }
}

// queryOut adds exclude values.
func queryOut(f queryField, vals ...string) queryMod {
	return func(q *Query) { v := f(q); v.Exclude = append(v.Exclude, vals...) }
}

// queryCase is one table row: Parse(raw, env) must equal queryBase(raw) with
// want applied.
type queryCase struct {
	name string
	raw  string
	env  Env
	want queryMod
}

func queryRun(t *testing.T, cases []queryCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			want := queryBase(tc.raw)
			if tc.want != nil {
				tc.want(&want)
			}
			queryCheck(t, tc.raw, tc.env, want)
		})
	}
}

func queryCheck(t *testing.T, raw string, env Env, want Query) {
	t.Helper()
	got := Parse(raw, env)
	if diffs := queryDiff(got, want); len(diffs) > 0 {
		t.Errorf("Parse(%q) differs:\n%s", raw, strings.Join(diffs, "\n"))
	}
}

// queryDiff compares two queries field by field. A nil slice and an empty
// slice are equal. It returns one readable entry per differing field.
func queryDiff(got, want Query) []string {
	g, w := queryNormalize(got), queryNormalize(want)
	fields := []struct {
		name string
		g, w any
	}{
		{"Raw", g.Raw, w.Raw},
		{"Include", g.Include, w.Include},
		{"Exclude", g.Exclude, w.Exclude},
		{"Size", g.Size, w.Size},
		{"Age", g.Age, w.Age},
		{"Resolution", g.Resolution, w.Resolution},
		{"Source", g.Source, w.Source},
		{"Codec", g.Codec, w.Codec},
		{"HDR", g.HDR, w.HDR},
		{"Audio", g.Audio, w.Audio},
		{"Group", g.Group, w.Group},
		{"Indexers", g.Indexers, w.Indexers},
		{"Categories", g.Categories, w.Categories},
		{"ExcludeCategories", g.ExcludeCategories, w.ExcludeCategories},
		{"Season", g.Season, w.Season},
		{"Episode", g.Episode, w.Episode},
		{"IMDbID", g.IMDbID, w.IMDbID},
		{"Year", g.Year, w.Year},
		{"Problems", g.Problems, w.Problems},
	}
	var out []string
	for _, f := range fields {
		if !reflect.DeepEqual(f.g, f.w) {
			out = append(out, fmt.Sprintf("  %s:\n    got:  %+v\n    want: %+v", f.name, f.g, f.w))
		}
	}
	return out
}

func queryNormalize(q Query) Query {
	q.Include = queryNormTerms(q.Include)
	q.Exclude = queryNormTerms(q.Exclude)
	q.Resolution = queryNormValues(q.Resolution)
	q.Source = queryNormValues(q.Source)
	q.Codec = queryNormValues(q.Codec)
	q.HDR = queryNormValues(q.HDR)
	q.Audio = queryNormValues(q.Audio)
	q.Group = queryNormValues(q.Group)
	q.Indexers = queryNormValues(q.Indexers)
	q.Categories = queryNormCats(q.Categories)
	q.ExcludeCategories = queryNormCats(q.ExcludeCategories)
	if len(q.Problems) == 0 {
		q.Problems = nil
	}
	return q
}

func queryNormTerms(in []Term) []Term {
	if len(in) == 0 {
		return nil
	}
	out := make([]Term, len(in))
	for i, tm := range in {
		out[i] = Term{Tokens: queryNilIfEmpty(tm.Tokens)}
	}
	return out
}

func queryNormValues(v Values) Values {
	return Values{Include: queryNilIfEmpty(v.Include), Exclude: queryNilIfEmpty(v.Exclude)}
}

func queryNormCats(in []CategoryValue) []CategoryValue {
	if len(in) == 0 {
		return nil
	}
	out := make([]CategoryValue, len(in))
	for i, c := range in {
		out[i] = CategoryValue{Name: c.Name, IDs: queryNilIfEmpty(c.IDs)}
	}
	return out
}

func queryNilIfEmpty[T any](s []T) []T {
	if len(s) == 0 {
		return nil
	}
	return s
}

// queryKestrelEnv has three enabled indexers.
func queryKestrelEnv() Env {
	return Env{Indexers: []EnvIndexer{
		{ID: "idx-kestrel", Name: "Kestrel"},
		{ID: "idx-other", Name: "Other Indexer"},
		{ID: "idx-geek", Name: "Nzb Geek"},
	}}
}

// queryTVEnv has a Downstream category "TV" mapped to 5000.
func queryTVEnv() Env {
	return Env{Categories: []EnvCategory{{Name: "TV", IndexerCategories: []int{5000}}}}
}

// queryEmptyValueExamples is the example of each operator in empty-value
// messages (search-syntax.md Edge cases: "Operator names in messages").
func queryEmptyValueExamples() [][2]string {
	return [][2]string{
		{"size", "size:>2gb"},
		{"age", "age:<7d"},
		{"cat", "cat:tv"},
		{"res", "res:1080p"},
		{"source", "source:bluray"},
		{"codec", "codec:x265"},
		{"hdr", "hdr:dv"},
		{"audio", "audio:atmos"},
		{"group", "group:NTb"},
		{"indexer", "indexer:kestrel"},
		{"season", "season:2"},
		{"ep", "ep:5"},
		{"imdb", "imdb:tt3230854"},
		{"year", "year:2017"},
	}
}

func queryEmptyMsg(op, example string) string {
	return op + ": needs a value, like " + example + "."
}

const (
	queryMsgQuote      = "Missing closing quote."
	queryMsgSizeNum    = "size: needs a number with a unit, like 2GB."
	queryMsgSizeBare   = "size: needs <, > or a range, like size:>2gb or size:1gb-4gb."
	queryMsgSizeOrder  = "size: the first number must be the smaller one."
	queryMsgAgeNum     = "age: needs a number with a unit, like 7d."
	queryMsgAgeBare    = "age: needs <, > or a range, like age:<7d or age:1d-7d."
	queryMsgAgeOrder   = "age: the first number must be the smaller one."
	queryMsgSeasonNum  = "season: needs a number, like season:2."
	queryMsgEpNum      = "ep: needs a number, like ep:5."
	queryMsgIMDbBad    = "imdb: needs an IMDb id, like imdb:tt3230854."
	queryMsgYearBad    = "year: needs a year, like year:2017."
	queryMsgNoOpFormat = `"%s" is not an operator. Searching for it as text.`
	queryMsgResFormat  = `"%s" is not a resolution. Use 480p, 576p, 720p, 1080p or 2160p.`
	queryMsgSrcFormat  = `"%s" is not a source. Use remux, bluray, web-dl, webrip, hdtv, dvdrip or dvd.`
	queryMsgCodecFmt   = `"%s" is not a codec. Use x264, x265, av1, xvid, mpeg2 or vc1.`
	queryMsgHDRFormat  = `"%s" is not an HDR format. Use dv, hdr10+, hdr10, hdr or hlg.`
	queryMsgAudioFmt   = `"%s" is not an audio format. Use aac, ac3, eac3, dts, dts-hd, truehd, atmos, flac, opus or mp3.`
	queryMsgCatFormat  = `"%s" is not a category. Try cat:movies, cat:tv or a category from Settings.`
	queryMsgIdxFormat  = `"%s" is not an enabled indexer.`
)

// queryBadCase is a query whose only problem spans the whole ASCII query
// (or [0, end) when end is set) and whose free text is the given terms.
type queryBadCase struct {
	raw   string
	terms [][]string
	msg   string
	end   int
}

func queryRunBad(t *testing.T, cases []queryBadCase) {
	t.Helper()
	for _, bc := range cases {
		t.Run(bc.raw, func(t *testing.T) {
			want := queryBase(bc.raw)
			for _, tk := range bc.terms {
				queryInc(tk...)(&want)
			}
			end := bc.end
			if end == 0 {
				end = len(bc.raw)
			}
			queryProb(0, end, bc.msg)(&want)
			queryCheck(t, bc.raw, Env{}, want)
		})
	}
}

// ---------------------------------------------------------------------------
// Examples table (search-syntax.md, "Examples", rows 1-61)
// ---------------------------------------------------------------------------

func TestParseExamples(t *testing.T) {
	kestrel := Env{Indexers: []EnvIndexer{
		{ID: "idx-kestrel", Name: "Kestrel"},
		{ID: "idx-other", Name: "Other"},
	}}
	moviesUHD := Env{Categories: []EnvCategory{{Name: "Movies UHD", IndexerCategories: []int{2045}}}}

	queryRun(t, []queryCase{
		{name: "row01_the_expanse", raw: "the expanse", want: queryAll(queryInc("the"), queryInc("expanse"))},
		{name: "row02_whitespace_and_case", raw: "  The   EXPANSE ", want: queryAll(queryInc("the"), queryInc("expanse"))},
		{name: "row03_phrase", raw: `"the expanse"`, want: queryInc("the", "expanse")},
		{
			name: "row04_unterminated_phrase", raw: `"the expanse`,
			want: queryAll(queryInc("the", "expanse"), queryProb(0, 12, queryMsgQuote)),
		},
		{name: "row05_exclude_word", raw: "-hevc", want: queryExc("hevc")},
		{name: "row06_exclude_phrase", raw: `-"cam rip"`, want: queryExc("cam", "rip")},
		{name: "row07_lone_dash", raw: "-"},
		{name: "row08_hyphenated_word", raw: "spider-man", want: queryInc("spider", "man")},
		{name: "row09_season_episode", raw: "s02e05", want: querySeasonEp(2, 5)},
		{name: "row10_season_only", raw: "S2", want: querySeasonEp(2, -1)},
		{name: "row11_two_episodes_is_a_word", raw: "s02e05e06", want: queryInc("s02e05e06")},
		{name: "row12_size_gt", raw: "size:>2gb", want: querySize(queryMin(2147483649))},
		{name: "row13_size_gte", raw: "size:>=2gb", want: querySize(queryMin(2147483648))},
		{name: "row14_size_range", raw: "size:1gb-4gb", want: querySize(queryBetween(1073741824, 4294967296))},
		{name: "row15_size_range_fraction", raw: "size:1.5GB-2g", want: querySize(queryBetween(1610612736, 2147483648))},
		{
			name: "row16_size_no_unit", raw: "size:2",
			want: queryAll(queryInc("size", "2"), queryProb(0, 6, queryMsgSizeNum)),
		},
		{
			name: "row17_size_bare", raw: "size:4gb",
			want: queryAll(queryInc("size", "4gb"), queryProb(0, 8, queryMsgSizeBare)),
		},
		{
			name: "row18_size_range_reversed", raw: "size:4gb-1gb",
			want: queryAll(queryInc("size", "4gb", "1gb"), queryProb(0, 12, queryMsgSizeOrder)),
		},
		{name: "row19_size_repeats_narrow", raw: "size:>1gb size:<4gb", want: querySize(queryBetween(1073741825, 4294967295))},
		{
			name: "row20_size_negated", raw: "-size:>2gb",
			want: queryAll(queryExc("size", "2gb"), queryProb(0, 10, "size: cannot be negated. Use size:< or size:> instead.")),
		},
		{name: "row21_age_lt_days", raw: "age:<7d", want: queryAge(queryMax(7*86400 - 1))},
		{name: "row22_age_lt_hours", raw: "age:<36h", want: queryAge(queryMax(36*3600 - 1))},
		{name: "row23_age_range", raw: "age:1d-1w", want: queryAge(queryBetween(86400, 604800))},
		{
			name: "row24_age_no_unit", raw: "age:7",
			want: queryAll(queryInc("age", "7"), queryProb(0, 5, queryMsgAgeNum)),
		},
		{name: "row25_res", raw: "res:1080p", want: queryIn(queryFResolution, "1080p")},
		{name: "row26_res_list", raw: "res:1080p,2160p", want: queryIn(queryFResolution, "1080p", "2160p")},
		{name: "row27_res_repeat", raw: "res:1080p res:4k", want: queryIn(queryFResolution, "1080p", "2160p")},
		{name: "row28_res_upper_op_no_p", raw: "RES:720", want: queryIn(queryFResolution, "720p")},
		{
			name: "row29_res_bad_list_item", raw: "res:1080p,999p",
			want: queryAll(
				queryIn(queryFResolution, "1080p"),
				queryInc("999p"),
				queryProb(10, 14, fmt.Sprintf(queryMsgResFormat, "999p")),
			),
		},
		{name: "row30_res_negated", raw: "-res:720p", want: queryOut(queryFResolution, "720p")},
		{name: "row31_res_empty", raw: "res:", want: queryProb(0, 4, queryEmptyMsg("res", "res:1080p"))},
		{name: "row32_source", raw: "source:WEB-DL", want: queryIn(queryFSource, "WEB-DL")},
		{name: "row33_codec", raw: "codec:hevc", want: queryIn(queryFCodec, "H.265")},
		{name: "row34_codec_negated", raw: "-codec:x264", want: queryOut(queryFCodec, "H.264")},
		{name: "row35_hdr_list", raw: "hdr:dovi,hdr10+", want: queryIn(queryFHDR, "DV", "HDR10+")},
		{name: "row36_audio", raw: "audio:dd+", want: queryIn(queryFAudio, "EAC3")},
		{name: "row37_group", raw: "group:NTb", want: queryIn(queryFGroup, "ntb")},
		{name: "row38_group_quoted", raw: `group:"Some Group"`, want: queryIn(queryFGroup, "somegroup")},
		{
			name: "row39_cat_alias_no_downstream_category", raw: "cat:tv", env: moviesUHD,
			want: queryCats(CategoryValue{IDs: []int{5000}}),
		},
		{
			name: "row40_cat_downstream_category", raw: "cat:tv", env: queryTVEnv(),
			want: queryCats(CategoryValue{Name: "TV", IDs: []int{5000}}),
		},
		{
			name: "row41_cat_alias_and_id", raw: "cat:uhd,5040",
			want: queryCats(CategoryValue{IDs: []int{2045, 5045}}, CategoryValue{IDs: []int{5040}}),
		},
		{
			name: "row42_cat_unknown", raw: "cat:foo",
			want: queryAll(queryInc("cat", "foo"), queryProb(0, 7, fmt.Sprintf(queryMsgCatFormat, "foo"))),
		},
		{name: "row43_cat_negated", raw: "-cat:xxx", want: queryNotCats(CategoryValue{IDs: []int{6000}})},
		{name: "row44_indexer", raw: "indexer:kestrel", env: kestrel, want: queryIn(queryFIndexers, "idx-kestrel")},
		{name: "row45_indexer_negated", raw: "-indexer:kestrel", env: kestrel, want: queryOut(queryFIndexers, "idx-kestrel")},
		{
			name: "row46_indexer_unknown", raw: "indexer:nope", env: kestrel,
			want: queryAll(queryInc("indexer", "nope"), queryProb(0, 12, fmt.Sprintf(queryMsgIdxFormat, "nope"))),
		},
		{name: "row47_season_ep_operators", raw: "season:2 ep:5", want: querySeasonEp(2, 5)},
		{
			name: "row48_season_conflict", raw: "s02 season:3",
			want: queryAll(querySeasonEp(2, -1), queryProb(4, 12, "season: is already set to 2.")),
		},
		{
			name: "row49_ep_not_a_number", raw: "ep:x",
			want: queryAll(queryInc("ep", "x"), queryProb(0, 4, queryMsgEpNum)),
		},
		{
			name: "row50_marker_negated", raw: "-s02e05",
			want: queryAll(queryExc("s02e05"), queryProb(0, 7, "s02e05 cannot be negated.")),
		},
		{name: "row51_imdb_tt", raw: "imdb:tt3230854", want: queryIMDb("3230854")},
		{name: "row52_imdb_digits", raw: "imdb:3230854", want: queryIMDb("3230854")},
		{
			name: "row53_imdb_too_short", raw: "imdb:tt12",
			want: queryAll(queryInc("imdb", "tt12"), queryProb(0, 9, queryMsgIMDbBad)),
		},
		{name: "row54_year", raw: "year:2017", want: queryYear(2017)},
		{
			name: "row55_year_two_digits", raw: "year:17",
			want: queryAll(queryInc("year", "17"), queryProb(0, 7, queryMsgYearBad)),
		},
		{name: "row56_bare_year_is_a_word", raw: "2017", want: queryInc("2017")},
		{
			name: "row57_unknown_operator", raw: "Mission:Impossible",
			want: queryAll(queryInc("mission", "impossible"), queryProb(0, 18, fmt.Sprintf(queryMsgNoOpFormat, "mission"))),
		},
		{
			name: "row58_emoji_before_problem", raw: "🎬 size:2",
			want: queryAll(queryInc("size", "2"), queryProb(3, 9, queryMsgSizeNum)),
		},
		{
			name: "row59_combined", raw: "the expanse s02 res:1080p -hevc",
			want: queryAll(queryInc("the"), queryInc("expanse"), querySeasonEp(2, -1), queryIn(queryFResolution, "1080p"), queryExc("hevc")),
		},
		{
			name: "row60_dune", raw: "dune imdb:tt1160419 res:2160p hdr:dv size:<60gb",
			want: queryAll(queryInc("dune"), queryIMDb("1160419"), queryIn(queryFResolution, "2160p"), queryIn(queryFHDR, "DV"), querySize(queryMax(64424509439))),
		},
		{name: "row61_empty", raw: ""},
	})
}

// ---------------------------------------------------------------------------
// Value operators: res, source, codec, hdr, audio
// ---------------------------------------------------------------------------

type queryValueCase struct {
	value string
	want  []string
}

// queryRunValueOp checks every spelling three ways: plain, negated (exclude
// list) and with the operator name and value in upper case.
func queryRunValueOp(t *testing.T, op string, field queryField, cases []queryValueCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.value, func(t *testing.T) {
			plain := op + ":" + tc.value
			wantPlain := queryBase(plain)
			queryIn(field, tc.want...)(&wantPlain)
			queryCheck(t, plain, Env{}, wantPlain)

			neg := "-" + plain
			wantNeg := queryBase(neg)
			queryOut(field, tc.want...)(&wantNeg)
			queryCheck(t, neg, Env{}, wantNeg)

			upper := strings.ToUpper(op) + ":" + strings.ToUpper(tc.value)
			wantUpper := queryBase(upper)
			queryIn(field, tc.want...)(&wantUpper)
			queryCheck(t, upper, Env{}, wantUpper)
		})
	}
}

func queryOne(value, canonical string) queryValueCase {
	return queryValueCase{value: value, want: []string{canonical}}
}

func TestParseRes(t *testing.T) {
	// search-syntax.md res: "with or without p", 4k/uhd -> 2160p, sd -> 480p,576p.
	queryRunValueOp(t, "res", queryFResolution, []queryValueCase{
		queryOne("480p", "480p"), queryOne("576p", "576p"), queryOne("720p", "720p"),
		queryOne("1080p", "1080p"), queryOne("2160p", "2160p"),
		queryOne("480", "480p"), queryOne("576", "576p"), queryOne("720", "720p"),
		queryOne("1080", "1080p"), queryOne("2160", "2160p"),
		queryOne("4k", "2160p"), queryOne("uhd", "2160p"),
		{value: "sd", want: []string{"480p", "576p"}},
	})

	queryRun(t, []queryCase{
		{
			name: "unknown_value_keeps_case_in_message", raw: "res:999P",
			want: queryAll(queryInc("res", "999p"), queryProb(0, 8, fmt.Sprintf(queryMsgResFormat, "999P"))),
		},
		{
			name: "unknown_value_8k", raw: "res:8k",
			want: queryAll(queryInc("res", "8k"), queryProb(0, 6, fmt.Sprintf(queryMsgResFormat, "8k"))),
		},
		{
			name: "unknown_value_negated_becomes_excluded_word", raw: "-res:999p",
			want: queryAll(queryExc("res", "999p"), queryProb(0, 9, fmt.Sprintf(queryMsgResFormat, "999p"))),
		},
		{
			name: "quoted_value", raw: `res:"1080p"`,
			want: queryIn(queryFResolution, "1080p"),
		},
		{
			// search-syntax.md Edge cases: a quoted value is one item.
			name: "quoted_list_is_one_item", raw: `res:"1080p,720p"`,
			want: queryAll(queryInc("res", "1080p", "720p"), queryProb(0, 16, fmt.Sprintf(queryMsgResFormat, "1080p,720p"))),
		},
		{
			name: "sd_overlaps_with_explicit_value_keeps_first_seen_order", raw: "res:sd,480p",
			want: queryIn(queryFResolution, "480p", "576p"),
		},
		{
			name: "sd_then_720p", raw: "res:720p,sd",
			want: queryIn(queryFResolution, "720p", "480p", "576p"),
		},
		{
			name: "sd_negated_list", raw: "-res:sd",
			want: queryOut(queryFResolution, "480p", "576p"),
		},
	})
}

func TestParseSource(t *testing.T) {
	queryRunValueOp(t, "source", queryFSource, []queryValueCase{
		queryOne("remux", "Remux"),
		queryOne("bluray", "BluRay"), queryOne("bdrip", "BluRay"), queryOne("brrip", "BluRay"), queryOne("bd", "BluRay"),
		queryOne("Blu-ray", "BluRay"),
		queryOne("web-dl", "WEB-DL"), queryOne("webdl", "WEB-DL"), queryOne("web", "WEB-DL"), queryOne("web.dl", "WEB-DL"),
		queryOne("webrip", "WEBRip"), queryOne("WEB-Rip", "WEBRip"),
		queryOne("hdtv", "HDTV"),
		queryOne("dvdrip", "DVDRip"),
		queryOne("dvd", "DVD"), queryOne("dvdr", "DVD"),
	})
}

func TestParseCodec(t *testing.T) {
	queryRunValueOp(t, "codec", queryFCodec, []queryValueCase{
		queryOne("h264", "H.264"), queryOne("x264", "H.264"), queryOne("avc", "H.264"), queryOne("h.264", "H.264"),
		queryOne("h265", "H.265"), queryOne("x265", "H.265"), queryOne("hevc", "H.265"),
		queryOne("av1", "AV1"),
		queryOne("xvid", "XviD"),
		queryOne("mpeg2", "MPEG-2"), queryOne("mpeg-2", "MPEG-2"),
		queryOne("vc1", "VC-1"), queryOne("vc-1", "VC-1"),
	})
}

func TestParseHDR(t *testing.T) {
	queryRunValueOp(t, "hdr", queryFHDR, []queryValueCase{
		queryOne("dv", "DV"), queryOne("dovi", "DV"), queryOne("dolbyvision", "DV"), queryOne("dolby-vision", "DV"),
		queryOne("hdr10+", "HDR10+"), queryOne("hdr10plus", "HDR10+"),
		queryOne("hdr10", "HDR10"),
		queryOne("hdr", "HDR"),
		queryOne("hlg", "HLG"),
	})
}

func TestParseAudio(t *testing.T) {
	queryRunValueOp(t, "audio", queryFAudio, []queryValueCase{
		queryOne("aac", "AAC"),
		queryOne("ac3", "AC3"), queryOne("dd", "AC3"),
		queryOne("eac3", "EAC3"), queryOne("ddp", "EAC3"), queryOne("dd+", "EAC3"),
		queryOne("dts", "DTS"),
		queryOne("dts-hd", "DTS-HD MA"), queryOne("dtshdma", "DTS-HD MA"), queryOne("dtsma", "DTS-HD MA"), queryOne("DTS-HD.MA", "DTS-HD MA"),
		queryOne("dtsx", "DTS:X"),
		queryOne("truehd", "TrueHD"),
		queryOne("atmos", "Atmos"),
		queryOne("flac", "FLAC"),
		queryOne("opus", "Opus"),
		queryOne("mp3", "MP3"),
		// The name is everything before the first ':', so the value is "dts:x".
		queryOne("dts:x", "DTS:X"),
	})
}

// TestParseValueOperatorProblems covers the unknown-value message of every
// value operator, plain and negated (search-syntax.md Edge cases: "Values in
// messages").
func TestParseValueOperatorProblems(t *testing.T) {
	specs := []struct {
		op     string
		format string
	}{
		{"res", queryMsgResFormat},
		{"source", queryMsgSrcFormat},
		{"codec", queryMsgCodecFmt},
		{"hdr", queryMsgHDRFormat},
		{"audio", queryMsgAudioFmt},
		{"cat", queryMsgCatFormat},
		{"indexer", queryMsgIdxFormat},
	}
	for _, s := range specs {
		t.Run(s.op, func(t *testing.T) {
			raw := s.op + ":foo"
			want := queryBase(raw)
			queryAll(queryInc(s.op, "foo"), queryProb(0, len(raw), fmt.Sprintf(s.format, "foo")))(&want)
			queryCheck(t, raw, queryKestrelEnv(), want)

			neg := "-" + raw
			wantNeg := queryBase(neg)
			queryAll(queryExc(s.op, "foo"), queryProb(0, len(neg), fmt.Sprintf(s.format, "foo")))(&wantNeg)
			queryCheck(t, neg, queryKestrelEnv(), wantNeg)
		})
	}

	queryRun(t, []queryCase{
		{
			name: "source_value_as_typed", raw: "source:WEB-DLL",
			want: queryAll(queryInc("source", "web", "dll"), queryProb(0, 14, fmt.Sprintf(queryMsgSrcFormat, "WEB-DLL"))),
		},
		{
			name: "codec_value_as_typed", raw: "codec:H266",
			want: queryAll(queryInc("codec", "h266"), queryProb(0, 10, fmt.Sprintf(queryMsgCodecFmt, "H266"))),
		},
		{
			// A bad item in a real list: span and free text are that item only.
			name: "source_bad_item_in_the_middle", raw: "source:web,foo,bluray",
			want: queryAll(
				queryIn(queryFSource, "WEB-DL", "BluRay"),
				queryInc("foo"),
				queryProb(11, 14, fmt.Sprintf(queryMsgSrcFormat, "foo")),
			),
		},
		{
			name: "bad_item_first", raw: "res:999p,1080p",
			want: queryAll(
				queryIn(queryFResolution, "1080p"),
				queryInc("999p"),
				queryProb(4, 8, fmt.Sprintf(queryMsgResFormat, "999p")),
			),
		},
		{
			name: "two_bad_items_are_two_terms", raw: "res:1080p,999p,888p",
			want: queryAll(
				queryIn(queryFResolution, "1080p"),
				queryInc("999p"),
				queryInc("888p"),
				queryProb(10, 14, fmt.Sprintf(queryMsgResFormat, "999p")),
				queryProb(15, 19, fmt.Sprintf(queryMsgResFormat, "888p")),
			),
		},
		{
			// A negated bad list item becomes an excluded word.
			name: "negated_bad_item_in_list", raw: "-res:1080p,999p",
			want: queryAll(
				queryOut(queryFResolution, "1080p"),
				queryExc("999p"),
				queryProb(11, 15, fmt.Sprintf(queryMsgResFormat, "999p")),
			),
		},
		{
			name: "bad_item_with_leading_text", raw: "dune res:1080p,999p",
			want: queryAll(
				queryInc("dune"),
				queryIn(queryFResolution, "1080p"),
				queryInc("999p"),
				queryProb(15, 19, fmt.Sprintf(queryMsgResFormat, "999p")),
			),
		},
	})
}

// TestParseValueLists covers lists, repeats, duplicates and include/exclude.
func TestParseValueLists(t *testing.T) {
	queryRun(t, []queryCase{
		{name: "list_keeps_written_order", raw: "res:2160p,1080p", want: queryIn(queryFResolution, "2160p", "1080p")},
		{name: "repeat_is_or", raw: "res:1080p res:2160p", want: queryIn(queryFResolution, "1080p", "2160p")},
		{name: "list_and_repeat_mix", raw: "res:720p,1080p res:2160p", want: queryIn(queryFResolution, "720p", "1080p", "2160p")},
		{
			// search-syntax.md Edge cases: Duplicates
			name: "duplicate_after_normalization_kept_once", raw: "res:1080p res:1080",
			want: queryIn(queryFResolution, "1080p"),
		},
		{name: "duplicate_inside_list", raw: "res:1080p,1080p", want: queryIn(queryFResolution, "1080p")},
		{name: "duplicate_case_variants", raw: "res:1080P,1080p", want: queryIn(queryFResolution, "1080p")},
		{name: "duplicate_alias_source", raw: "source:web,webdl,web-dl", want: queryIn(queryFSource, "WEB-DL")},
		{name: "duplicate_alias_hdr", raw: "hdr:dv,dovi", want: queryIn(queryFHDR, "DV")},
		{name: "duplicate_exclude", raw: "-res:720p -res:720", want: queryOut(queryFResolution, "720p")},
		{name: "negated_list", raw: "-res:720p,480p", want: queryOut(queryFResolution, "720p", "480p")},
		{name: "negated_repeat", raw: "-res:720p -res:480p", want: queryOut(queryFResolution, "720p", "480p")},
		{
			// search-syntax.md Edge cases: same value in include and exclude is no problem.
			name: "same_value_include_and_exclude", raw: "res:1080p -res:1080p",
			want: queryAll(queryIn(queryFResolution, "1080p"), queryOut(queryFResolution, "1080p")),
		},
		{
			name: "include_and_exclude_of_different_operators", raw: "codec:x265 -source:cam -codec:x264",
			want: queryAll(
				queryIn(queryFCodec, "H.265"),
				queryOut(queryFCodec, "H.264"),
				queryProb(11, 22, fmt.Sprintf(queryMsgSrcFormat, "cam")),
				queryExc("source", "cam"),
			),
		},
		{
			// Empty list items are skipped without a problem.
			name: "empty_item_in_the_middle", raw: "res:1080p,,720p",
			want: queryIn(queryFResolution, "1080p", "720p"),
		},
		{name: "trailing_comma", raw: "res:1080p,", want: queryIn(queryFResolution, "1080p")},
		{name: "leading_comma", raw: "res:,1080p", want: queryIn(queryFResolution, "1080p")},
		{
			name: "only_a_comma_is_an_empty_value", raw: "res:,",
			want: queryProb(0, 5, queryEmptyMsg("res", "res:1080p")),
		},
		{
			name: "only_commas_is_an_empty_value", raw: "res:,,",
			want: queryProb(0, 6, queryEmptyMsg("res", "res:1080p")),
		},
		{
			// A space after the comma ends the token: the next word is free text.
			name: "comma_space_ends_the_list", raw: "res:1080p, 720p",
			want: queryAll(queryIn(queryFResolution, "1080p"), queryInc("720p")),
		},
	})
}

// ---------------------------------------------------------------------------
// group:
// ---------------------------------------------------------------------------

func TestParseGroup(t *testing.T) {
	queryRun(t, []queryCase{
		{name: "lowercased", raw: "group:NTb", want: queryIn(queryFGroup, "ntb")},
		{name: "negated", raw: "-group:NTb", want: queryOut(queryFGroup, "ntb")},
		{name: "operator_upper_case", raw: "GROUP:NTb", want: queryIn(queryFGroup, "ntb")},
		{name: "opnorm_keeps_plus_and_digits", raw: "group:A+B-2", want: queryIn(queryFGroup, "a+b2")},
		{name: "opnorm_keeps_unicode_letters", raw: "group:Éé", want: queryIn(queryFGroup, "éé")},
		{name: "list", raw: "group:NTb,SPARKS", want: queryIn(queryFGroup, "ntb", "sparks")},
		{name: "list_with_empty_items", raw: "group:ntb,,sparks,", want: queryIn(queryFGroup, "ntb", "sparks")},
		{name: "repeat", raw: "group:NTb group:SPARKS", want: queryIn(queryFGroup, "ntb", "sparks")},
		{name: "duplicate_after_opnorm", raw: "group:NTb group:n-t-b", want: queryIn(queryFGroup, "ntb")},
		{name: "quoted_value", raw: `group:"Some Group"`, want: queryIn(queryFGroup, "somegroup")},
		{
			// search-syntax.md Edge cases: Lists - a quoted value is one item.
			name: "quoted_value_is_not_split", raw: `group:"A, B"`,
			want: queryIn(queryFGroup, "ab"),
		},
		{
			name: "unterminated_quoted_value_is_still_used", raw: `group:"Some Group`,
			want: queryAll(queryIn(queryFGroup, "somegroup"), queryProb(0, 17, queryMsgQuote)),
		},
		{
			// Unterminated: the span runs to the end including trailing whitespace.
			name: "unterminated_quoted_value_trailing_space", raw: `group:"abc  `,
			want: queryAll(queryIn(queryFGroup, "abc"), queryProb(0, 12, queryMsgQuote)),
		},
		{
			// search-syntax.md Edge cases: group: with an empty opnorm is an empty value.
			name: "opnorm_empty_is_an_empty_value", raw: "group:---",
			want: queryProb(0, 9, queryEmptyMsg("group", "group:NTb")),
		},
		{
			name: "quoted_empty_is_an_empty_value", raw: `group:""`,
			want: queryProb(0, 8, queryEmptyMsg("group", "group:NTb")),
		},
		{
			// Only the first ':' splits name and value.
			name: "value_with_colon", raw: "group:b:c",
			want: queryIn(queryFGroup, "bc"),
		},
		{
			name: "numeric_value_is_fine", raw: "group:123",
			want: queryIn(queryFGroup, "123"),
		},
	})
}

// ---------------------------------------------------------------------------
// indexer:
// ---------------------------------------------------------------------------

func TestParseIndexer(t *testing.T) {
	env := queryKestrelEnv()
	queryRun(t, []queryCase{
		{name: "by_name", raw: "indexer:kestrel", env: env, want: queryIn(queryFIndexers, "idx-kestrel")},
		{name: "by_name_any_case", raw: "indexer:KESTREL", env: env, want: queryIn(queryFIndexers, "idx-kestrel")},
		{name: "operator_upper_case", raw: "INDEXER:kestrel", env: env, want: queryIn(queryFIndexers, "idx-kestrel")},
		{name: "by_exact_id", raw: "indexer:idx-kestrel", env: env, want: queryIn(queryFIndexers, "idx-kestrel")},
		{name: "by_opnorm_of_name", raw: "indexer:otherindexer", env: env, want: queryIn(queryFIndexers, "idx-other")},
		{name: "by_name_with_punctuation", raw: "indexer:Other-Indexer", env: env, want: queryIn(queryFIndexers, "idx-other")},
		{name: "quoted_name_with_space", raw: `indexer:"Nzb Geek"`, env: env, want: queryIn(queryFIndexers, "idx-geek")},
		{name: "negated", raw: "-indexer:kestrel", env: env, want: queryOut(queryFIndexers, "idx-kestrel")},
		{name: "list_by_name_and_id", raw: "indexer:kestrel,idx-other", env: env, want: queryIn(queryFIndexers, "idx-kestrel", "idx-other")},
		{name: "repeat", raw: "indexer:kestrel indexer:nzbgeek", env: env, want: queryIn(queryFIndexers, "idx-kestrel", "idx-geek")},
		{
			// search-syntax.md Edge cases: Values holds ids, kept once.
			name: "name_and_id_of_the_same_indexer_kept_once", raw: "indexer:kestrel indexer:idx-kestrel", env: env,
			want: queryIn(queryFIndexers, "idx-kestrel"),
		},
		{
			name: "include_and_exclude_same_indexer", raw: "indexer:kestrel -indexer:kestrel", env: env,
			want: queryAll(queryIn(queryFIndexers, "idx-kestrel"), queryOut(queryFIndexers, "idx-kestrel")),
		},
		{
			// An id matches exactly: a different case is not the id and its opnorm is not a name.
			name: "id_is_case_sensitive", raw: "indexer:IDX-KESTREL", env: env,
			want: queryAll(queryInc("indexer", "idx", "kestrel"), queryProb(0, 19, fmt.Sprintf(queryMsgIdxFormat, "IDX-KESTREL"))),
		},
		{
			name: "unknown_with_no_indexers_enabled", raw: "indexer:kestrel",
			want: queryAll(queryInc("indexer", "kestrel"), queryProb(0, 15, fmt.Sprintf(queryMsgIdxFormat, "kestrel"))),
		},
		{
			name: "unknown_in_list_is_that_item_only", raw: "indexer:kestrel,nope", env: env,
			want: queryAll(queryIn(queryFIndexers, "idx-kestrel"), queryInc("nope"), queryProb(16, 20, fmt.Sprintf(queryMsgIdxFormat, "nope"))),
		},
		{
			name: "empty_value", raw: "indexer:",
			want: queryProb(0, 8, queryEmptyMsg("indexer", "indexer:kestrel")),
		},
	})
}

// ---------------------------------------------------------------------------
// cat:
// ---------------------------------------------------------------------------

func TestParseCat(t *testing.T) {
	aliases := []struct {
		alias string
		ids   []int
	}{
		{"movies", []int{2000}}, {"movie", []int{2000}},
		{"tv", []int{5000}},
		{"uhd", []int{2045, 5045}}, {"4k", []int{2045, 5045}},
		{"hd", []int{2040, 5040}},
		{"sd", []int{2030, 5030}},
		{"anime", []int{5070}},
		{"music", []int{3000}}, {"audio", []int{3000}},
		{"audiobook", []int{3030}}, {"audiobooks", []int{3030}},
		{"books", []int{7000}}, {"ebook", []int{7000}}, {"ebooks", []int{7000}},
		{"pc", []int{4000}}, {"software", []int{4000}},
		{"console", []int{1000}}, {"games", []int{1000}},
		{"xxx", []int{6000}},
		{"other", []int{8000}},
	}
	for _, a := range aliases {
		t.Run("alias_"+a.alias, func(t *testing.T) {
			cv := CategoryValue{IDs: a.ids}

			plain := "cat:" + a.alias
			want := queryBase(plain)
			queryCats(cv)(&want)
			queryCheck(t, plain, Env{}, want)

			neg := "-cat:" + a.alias
			wantNeg := queryBase(neg)
			queryNotCats(cv)(&wantNeg)
			queryCheck(t, neg, Env{}, wantNeg)

			upper := "CAT:" + strings.ToUpper(a.alias)
			wantUpper := queryBase(upper)
			queryCats(cv)(&wantUpper)
			queryCheck(t, upper, Env{}, wantUpper)
		})
	}

	moviesEnv := Env{Categories: []EnvCategory{
		{Name: "Movies", IndexerCategories: []int{2010, 2020}},
		{Name: "Movies UHD", IndexerCategories: []int{2045}},
		{Name: "Default", IsDefault: true},
	}}
	dupEnv := Env{Categories: []EnvCategory{
		{Name: "TV Shows", IndexerCategories: []int{5000}},
		{Name: "TV-Shows", IndexerCategories: []int{5040}},
	}}
	numericEnv := Env{Categories: []EnvCategory{
		{Name: "2000", IndexerCategories: []int{9}},
		{Name: "---", IndexerCategories: []int{1}},
	}}

	queryRun(t, []queryCase{
		// search-syntax.md cat: "All digits: a Newznab category id".
		{name: "numeric_id", raw: "cat:5040", want: queryCats(CategoryValue{IDs: []int{5040}})},
		{name: "numeric_parent_id", raw: "cat:5000", want: queryCats(CategoryValue{IDs: []int{5000}})},
		{name: "numeric_negated", raw: "-cat:5040", want: queryNotCats(CategoryValue{IDs: []int{5040}})},
		{name: "numeric_one_digit", raw: "cat:1", want: queryCats(CategoryValue{IDs: []int{1}})},
		{name: "numeric_nine_digits", raw: "cat:123456789", want: queryCats(CategoryValue{IDs: []int{123456789}})},
		{
			// search-syntax.md Edge cases: cat: 1-9 digits, longer is unknown.
			name: "numeric_ten_digits_is_unknown", raw: "cat:1234567890",
			want: queryAll(queryInc("cat", "1234567890"), queryProb(0, 14, fmt.Sprintf(queryMsgCatFormat, "1234567890"))),
		},
		{
			// Digits are checked before Downstream categories.
			name: "digits_beat_downstream_category", raw: "cat:2000", env: numericEnv,
			want: queryCats(CategoryValue{IDs: []int{2000}}),
		},
		{
			// search-syntax.md cat: "The user's own categories win over the aliases".
			name: "downstream_category_beats_alias", raw: "cat:movies", env: moviesEnv,
			want: queryCats(CategoryValue{Name: "Movies", IDs: []int{2010, 2020}}),
		},
		{
			name: "downstream_category_upper_case", raw: "cat:MOVIES", env: moviesEnv,
			want: queryCats(CategoryValue{Name: "Movies", IDs: []int{2010, 2020}}),
		},
		{
			name: "alias_still_works_when_name_differs", raw: "cat:movie", env: moviesEnv,
			want: queryCats(CategoryValue{IDs: []int{2000}}),
		},
		{
			name: "category_with_a_space_in_its_name", raw: "cat:moviesuhd", env: moviesEnv,
			want: queryCats(CategoryValue{Name: "Movies UHD", IDs: []int{2045}}),
		},
		{
			name: "category_opnorm_ignores_punctuation", raw: "cat:Movies-UHD", env: moviesEnv,
			want: queryCats(CategoryValue{Name: "Movies UHD", IDs: []int{2045}}),
		},
		{
			// A Downstream category without indexerCategories (Default).
			name: "category_without_indexer_categories", raw: "cat:default", env: moviesEnv,
			want: queryCats(CategoryValue{Name: "Default"}),
		},
		{
			name: "category_negated", raw: "-cat:tv", env: queryTVEnv(),
			want: queryNotCats(CategoryValue{Name: "TV", IDs: []int{5000}}),
		},
		{
			// search-syntax.md Edge cases: the first category in Env order wins.
			name: "first_matching_category_wins", raw: "cat:tvshows", env: dupEnv,
			want: queryCats(CategoryValue{Name: "TV Shows", IDs: []int{5000}}),
		},
		{
			// A Downstream category matches only when opnorm(value) is not empty.
			name: "empty_opnorm_never_matches_a_category", raw: "cat:---", env: numericEnv,
			want: queryAll(queryInc("cat"), queryProb(0, 7, fmt.Sprintf(queryMsgCatFormat, "---"))),
		},
		{
			name: "list_is_one_category_value_per_written_value", raw: "cat:uhd,5040,tv", env: queryTVEnv(),
			want: queryCats(CategoryValue{IDs: []int{2045, 5045}}, CategoryValue{IDs: []int{5040}}, CategoryValue{Name: "TV", IDs: []int{5000}}),
		},
		{name: "repeat", raw: "cat:5040 cat:2040", want: queryCats(CategoryValue{IDs: []int{5040}}, CategoryValue{IDs: []int{2040}})},
		{
			// search-syntax.md Edge cases: equal ones are kept once.
			name: "equal_values_kept_once_alias_and_alias", raw: "cat:uhd,4k",
			want: queryCats(CategoryValue{IDs: []int{2045, 5045}}),
		},
		{name: "equal_values_kept_once_ids", raw: "cat:5040,5040", want: queryCats(CategoryValue{IDs: []int{5040}})},
		{
			name: "equal_values_kept_once_category", raw: "cat:tv cat:TV", env: queryTVEnv(),
			want: queryCats(CategoryValue{Name: "TV", IDs: []int{5000}}),
		},
		{
			name: "include_and_exclude_same_value", raw: "cat:xxx -cat:xxx",
			want: queryAll(queryCats(CategoryValue{IDs: []int{6000}}), queryNotCats(CategoryValue{IDs: []int{6000}})),
		},
		{
			name: "unknown_item_in_list_is_that_item_only", raw: "cat:tv,foo",
			want: queryAll(queryCats(CategoryValue{IDs: []int{5000}}), queryInc("foo"), queryProb(7, 10, fmt.Sprintf(queryMsgCatFormat, "foo"))),
		},
		{name: "empty_list_items_skipped", raw: "cat:tv,,xxx,", want: queryCats(CategoryValue{IDs: []int{5000}}, CategoryValue{IDs: []int{6000}})},
		{
			name: "empty_value", raw: "cat:",
			want: queryProb(0, 4, queryEmptyMsg("cat", "cat:tv")),
		},
		{
			name: "unknown_value_as_typed", raw: "cat:Foo",
			want: queryAll(queryInc("cat", "foo"), queryProb(0, 7, fmt.Sprintf(queryMsgCatFormat, "Foo"))),
		},
	})

	// CategoryValue.IDs is a copy of the Env slice, not an alias of it.
	t.Run("ids_are_a_copy", func(t *testing.T) {
		env := Env{Categories: []EnvCategory{{Name: "TV", IndexerCategories: []int{5000, 5040}}}}
		q := Parse("cat:tv -cat:tv", env)
		if len(q.Categories) != 1 || len(q.Categories[0].IDs) != 2 || len(q.ExcludeCategories) != 1 || len(q.ExcludeCategories[0].IDs) != 2 {
			t.Fatalf("Parse(cat:tv -cat:tv) = %+v, want one include and one exclude category with two ids", q)
		}
		q.Categories[0].IDs[0] = -1
		q.ExcludeCategories[0].IDs[1] = -2
		if env.Categories[0].IndexerCategories[0] != 5000 || env.Categories[0].IndexerCategories[1] != 5040 {
			t.Errorf("Env.IndexerCategories = %v after changing the result, want [5000 5040]", env.Categories[0].IndexerCategories)
		}
	})
}

// ---------------------------------------------------------------------------
// size:
// ---------------------------------------------------------------------------

func TestParseSize(t *testing.T) {
	const (
		kb = int64(1) << 10
		mb = int64(1) << 20
		gb = int64(1) << 30
		tb = int64(1) << 40
	)
	queryRun(t, []queryCase{
		// Operators: < and > are strict, <=, >= and N-M are inclusive.
		{name: "gt", raw: "size:>1b", want: querySize(queryMin(2))},
		{name: "gte", raw: "size:>=1b", want: querySize(queryMin(1))},
		{name: "lt", raw: "size:<2b", want: querySize(queryMax(1))},
		{name: "lte", raw: "size:<=2b", want: querySize(queryMax(2))},
		{name: "lt_one_byte_is_zero", raw: "size:<1b", want: querySize(queryMax(0))},
		{name: "range_is_inclusive", raw: "size:1b-3b", want: querySize(queryBetween(1, 3))},
		{name: "range_equal_ends", raw: "size:1gb-1gb", want: querySize(queryBetween(gb, gb))},
		{name: "lt_gb", raw: "size:<2gb", want: querySize(queryMax(2*gb - 1))},
		{name: "lte_gb", raw: "size:<=2gb", want: querySize(queryMax(2 * gb))},

		// Units, case-insensitive, binary.
		{name: "unit_k", raw: "size:>=1k", want: querySize(queryMin(kb))},
		{name: "unit_kb", raw: "size:>=1kb", want: querySize(queryMin(kb))},
		{name: "unit_m", raw: "size:>=1m", want: querySize(queryMin(mb))},
		{name: "unit_mb", raw: "size:>=1mb", want: querySize(queryMin(mb))},
		{name: "unit_g", raw: "size:>=1g", want: querySize(queryMin(gb))},
		{name: "unit_gb", raw: "size:>=1gb", want: querySize(queryMin(gb))},
		{name: "unit_t", raw: "size:>=1t", want: querySize(queryMin(tb))},
		{name: "unit_tb", raw: "size:>=1tb", want: querySize(queryMin(tb))},
		{name: "unit_upper_KB", raw: "size:>=1KB", want: querySize(queryMin(kb))},
		{name: "unit_mixed_Mb", raw: "size:>=1Mb", want: querySize(queryMin(mb))},
		{name: "unit_mixed_gB", raw: "size:>=1gB", want: querySize(queryMin(gb))},
		{name: "unit_upper_T", raw: "size:>=1T", want: querySize(queryMin(tb))},
		{name: "unit_upper_B", raw: "size:>=7B", want: querySize(queryMin(7))},
		{name: "operator_name_upper_case", raw: "SIZE:>=1GB", want: querySize(queryMin(gb))},
		{name: "multi_digit_number", raw: "size:>=700mb", want: querySize(queryMin(700 * mb))},
		{name: "leading_zeros_number", raw: "size:>=007mb", want: querySize(queryMin(7 * mb))},
		{name: "range_mixed_units", raw: "size:700mb-1.5gb", want: querySize(queryBetween(700*mb, 1610612736))},

		// search-syntax.md Edge cases: size: fractional rounding is exact.
		{name: "fraction_exact", raw: "size:>=1.5gb", want: querySize(queryMin(1610612736))},
		{name: "fraction_exact_upper", raw: "size:<=1.5gb", want: querySize(queryMax(1610612736))},
		{name: "fraction_gt_rounds_down_then_adds_one", raw: "size:>1.1k", want: querySize(queryMin(1127))},
		{name: "fraction_lt_rounds_up_then_subtracts_one", raw: "size:<1.1k", want: querySize(queryMax(1126))},
		{name: "fraction_gte_rounds_down", raw: "size:>=1.1k", want: querySize(queryMin(1126))},
		{name: "fraction_lte_rounds_up", raw: "size:<=1.1k", want: querySize(queryMax(1127))},
		{name: "fraction_range_rounds_each_end", raw: "size:1.1k-1.1k", want: querySize(queryBetween(1126, 1127))},
		{name: "fraction_leading_zero", raw: "size:>=0.5gb", want: querySize(queryMin(gb / 2))},
		{name: "fraction_many_digits", raw: "size:>=1.25mb", want: querySize(queryMin(1310720))},

		// Repeats narrow each other: the intersection.
		{name: "repeat_lower_then_upper", raw: "size:>1gb size:<4gb", want: querySize(queryBetween(gb+1, 4*gb-1))},
		{name: "repeat_two_lower_bounds_take_the_larger", raw: "size:>1gb size:>=2gb", want: querySize(queryMin(2 * gb))},
		{name: "repeat_two_lower_bounds_larger_first", raw: "size:>=2gb size:>1gb", want: querySize(queryMin(2 * gb))},
		{name: "repeat_two_upper_bounds_take_the_smaller", raw: "size:<4gb size:<=2gb", want: querySize(queryMax(2 * gb))},
		{name: "repeat_range_and_bound", raw: "size:1gb-4gb size:>2gb", want: querySize(queryBetween(2*gb+1, 4*gb))},
		{name: "repeat_two_ranges", raw: "size:1gb-4gb size:2gb-8gb", want: querySize(queryBetween(2*gb, 4*gb))},
		{
			// search-syntax.md size: "An empty intersection is not a problem."
			name: "repeat_empty_intersection_is_not_a_problem", raw: "size:>4gb size:<1gb",
			want: querySize(queryBetween(4*gb+1, gb-1)),
		},

		// Overflow boundary: 8388607tb = 2^63 - 2^40 fits, 8388608tb = 2^63 does not.
		{name: "largest_value_that_fits", raw: "size:>=8388607tb", want: querySize(queryMin(8388607 << 40))},
	})

	queryRunBad(t, []queryBadCase{
		// search-syntax.md size: "No unit or not a number".
		{raw: "size:2", terms: [][]string{{"size", "2"}}, msg: queryMsgSizeNum},
		{raw: "size:abc", terms: [][]string{{"size", "abc"}}, msg: queryMsgSizeNum},
		{raw: "size:>2", terms: [][]string{{"size", "2"}}, msg: queryMsgSizeNum},
		{raw: "size:>abc", terms: [][]string{{"size", "abc"}}, msg: queryMsgSizeNum},
		{raw: "size:<=2", terms: [][]string{{"size", "2"}}, msg: queryMsgSizeNum},
		{raw: "size:>.5gb", terms: [][]string{{"size", "5gb"}}, msg: queryMsgSizeNum},
		{raw: "size:>2.gb", terms: [][]string{{"size", "2", "gb"}}, msg: queryMsgSizeNum},
		{raw: "size:>2gbx", terms: [][]string{{"size", "2gbx"}}, msg: queryMsgSizeNum},
		{raw: "size:>2pb", terms: [][]string{{"size", "2pb"}}, msg: queryMsgSizeNum},
		{raw: "size:>1e3gb", terms: [][]string{{"size", "1e3gb"}}, msg: queryMsgSizeNum},
		// A space ends the token: "size:>2" has no unit, "gb" is a separate word.
		{raw: "size:>2 gb", terms: [][]string{{"size", "2"}, {"gb"}}, msg: queryMsgSizeNum, end: 7},
		// Both ends of a range need a unit.
		{raw: "size:1-4gb", terms: [][]string{{"size", "1", "4gb"}}, msg: queryMsgSizeNum},
		{raw: "size:1gb-4", terms: [][]string{{"size", "1gb", "4"}}, msg: queryMsgSizeNum},
		{raw: "size:abc-4gb", terms: [][]string{{"size", "abc", "4gb"}}, msg: queryMsgSizeNum},
		// Other operators do not split at commas.
		{raw: "size:1gb,2gb", terms: [][]string{{"size", "1gb", "2gb"}}, msg: queryMsgSizeNum},
		// A value above the int64 range is not a number.
		{raw: "size:>=8388608tb", terms: [][]string{{"size", "8388608tb"}}, msg: queryMsgSizeNum},
		{raw: "size:>99999999999tb", terms: [][]string{{"size", "99999999999tb"}}, msg: queryMsgSizeNum},
		{raw: "size:<9223372036854775808b", terms: [][]string{{"size", "9223372036854775808b"}}, msg: queryMsgSizeNum},
		{raw: "size:<99999999999999999999999b", terms: [][]string{{"size", "99999999999999999999999b"}}, msg: queryMsgSizeNum},

		// search-syntax.md size: bare value.
		{raw: "size:4gb", terms: [][]string{{"size", "4gb"}}, msg: queryMsgSizeBare},
		{raw: "size:4GB", terms: [][]string{{"size", "4gb"}}, msg: queryMsgSizeBare},
		{raw: "size:1.5gb", terms: [][]string{{"size", "1", "5gb"}}, msg: queryMsgSizeBare},

		// search-syntax.md size: start above end.
		{raw: "size:4gb-1gb", terms: [][]string{{"size", "4gb", "1gb"}}, msg: queryMsgSizeOrder},
		{raw: "size:1gb-1mb", terms: [][]string{{"size", "1gb", "1mb"}}, msg: queryMsgSizeOrder},
		{raw: "size:2b-1b", terms: [][]string{{"size", "2b", "1b"}}, msg: queryMsgSizeOrder},
		// search-syntax.md Edge cases: the start-above-end check compares the exact values
		// (1.0000001k is above 1k although both round to 1024 bytes).
		{raw: "size:1.0000001k-1k", terms: [][]string{{"size", "1", "0000001k", "1k"}}, msg: queryMsgSizeOrder},
	})
}

// ---------------------------------------------------------------------------
// age:
// ---------------------------------------------------------------------------

func TestParseAge(t *testing.T) {
	const (
		hour = int64(3600)
		day  = int64(86400)
		week = 7 * day
	)
	queryRun(t, []queryCase{
		// search-syntax.md Edge cases: <N is max N-1 seconds, >N is min N+1.
		{name: "lt", raw: "age:<7d", want: queryAge(queryMax(week - 1))},
		{name: "lte", raw: "age:<=7d", want: queryAge(queryMax(week))},
		{name: "gt", raw: "age:>7d", want: queryAge(queryMin(week + 1))},
		{name: "gte", raw: "age:>=7d", want: queryAge(queryMin(week))},
		{name: "range_is_inclusive", raw: "age:1d-7d", want: queryAge(queryBetween(day, week))},
		{name: "range_equal_ends", raw: "age:1d-1d", want: queryAge(queryBetween(day, day))},
		{name: "range_from_zero", raw: "age:0d-1d", want: queryAge(queryBetween(0, day))},
		{name: "range_mixed_units", raw: "age:12h-2w", want: queryAge(queryBetween(12*hour, 14*day))},
		{name: "operator_name_upper_case", raw: "AGE:<7d", want: queryAge(queryMax(week - 1))},

		// Units h, d, w (7 days), m (30 days), y (365 days), case-insensitive.
		{name: "unit_h", raw: "age:>=1h", want: queryAge(queryMin(hour))},
		{name: "unit_d", raw: "age:>=1d", want: queryAge(queryMin(day))},
		{name: "unit_w", raw: "age:>=1w", want: queryAge(queryMin(week))},
		{name: "unit_m", raw: "age:>=1m", want: queryAge(queryMin(30 * day))},
		{name: "unit_y", raw: "age:>=1y", want: queryAge(queryMin(365 * day))},
		{name: "unit_upper_H", raw: "age:>=2H", want: queryAge(queryMin(2 * hour))},
		{name: "unit_upper_D", raw: "age:>=7D", want: queryAge(queryMin(week))},
		{name: "unit_upper_W", raw: "age:>=2W", want: queryAge(queryMin(2 * week))},
		{name: "unit_upper_M", raw: "age:>=3M", want: queryAge(queryMin(90 * day))},
		{name: "unit_upper_Y", raw: "age:>=2Y", want: queryAge(queryMin(2 * 365 * day))},
		{name: "multi_digit", raw: "age:<36h", want: queryAge(queryMax(36*hour - 1))},
		{name: "lt_one_hour", raw: "age:<1h", want: queryAge(queryMax(hour - 1))},

		// Repeats narrow each other.
		{name: "repeat_lower_then_upper", raw: "age:>1d age:<7d", want: queryAge(queryBetween(day+1, week-1))},
		{name: "repeat_two_lower_bounds_take_the_larger", raw: "age:>1d age:>=3d", want: queryAge(queryMin(3 * day))},
		{name: "repeat_two_upper_bounds_take_the_smaller", raw: "age:<7d age:<=1d", want: queryAge(queryMax(day))},
		{name: "repeat_range_and_bound", raw: "age:1d-7d age:<3d", want: queryAge(queryBetween(day, 3*day-1))},
		{name: "repeat_empty_intersection_is_not_a_problem", raw: "age:>7d age:<1d", want: queryAge(queryBetween(week+1, day-1))},

		// Overflow boundary: 2562047788015215h*3600 fits int64, one more hour does not.
		{name: "largest_value_that_fits", raw: "age:>=2562047788015215h", want: queryAge(queryMin(2562047788015215 * 3600))},
	})

	queryRunBad(t, []queryBadCase{
		{raw: "age:7", terms: [][]string{{"age", "7"}}, msg: queryMsgAgeNum},
		{raw: "age:abc", terms: [][]string{{"age", "abc"}}, msg: queryMsgAgeNum},
		{raw: "age:<7", terms: [][]string{{"age", "7"}}, msg: queryMsgAgeNum},
		{raw: "age:>7x", terms: [][]string{{"age", "7x"}}, msg: queryMsgAgeNum},
		{raw: "age:<7days", terms: [][]string{{"age", "7days"}}, msg: queryMsgAgeNum},
		// search-syntax.md age: "N is a whole number".
		{raw: "age:1.5d", terms: [][]string{{"age", "1", "5d"}}, msg: queryMsgAgeNum},
		{raw: "age:<1.5d", terms: [][]string{{"age", "1", "5d"}}, msg: queryMsgAgeNum},
		{raw: "age:1-7d", terms: [][]string{{"age", "1", "7d"}}, msg: queryMsgAgeNum},
		{raw: "age:1d-7", terms: [][]string{{"age", "1d", "7"}}, msg: queryMsgAgeNum},
		{raw: "age:1d,2d", terms: [][]string{{"age", "1d", "2d"}}, msg: queryMsgAgeNum},
		// Values above the int64 range are not a number (also after the unit factor).
		{raw: "age:>=2562047788015216h", terms: [][]string{{"age", "2562047788015216h"}}, msg: queryMsgAgeNum},
		{raw: "age:<=99999999999999999999d", terms: [][]string{{"age", "99999999999999999999d"}}, msg: queryMsgAgeNum},
		{raw: "age:>9999999999999999y", terms: [][]string{{"age", "9999999999999999y"}}, msg: queryMsgAgeNum},

		{raw: "age:4d", terms: [][]string{{"age", "4d"}}, msg: queryMsgAgeBare},
		{raw: "age:4D", terms: [][]string{{"age", "4d"}}, msg: queryMsgAgeBare},

		{raw: "age:2d-1d", terms: [][]string{{"age", "2d", "1d"}}, msg: queryMsgAgeOrder},
		{raw: "age:1w-1d", terms: [][]string{{"age", "1w", "1d"}}, msg: queryMsgAgeOrder},
		{raw: "age:25h-1d", terms: [][]string{{"age", "25h", "1d"}}, msg: queryMsgAgeOrder},
	})
}

// ---------------------------------------------------------------------------
// s02e05 markers, season:, ep:
// ---------------------------------------------------------------------------

func TestParseSeasonEpisode(t *testing.T) {
	queryRun(t, []queryCase{
		// Markers (tokenization rule 5).
		{name: "marker_season_episode", raw: "s02e05", want: querySeasonEp(2, 5)},
		{name: "marker_upper_case", raw: "S02E05", want: querySeasonEp(2, 5)},
		{name: "marker_single_digits", raw: "S2E5", want: querySeasonEp(2, 5)},
		{name: "marker_four_digit_season", raw: "s2024e131", want: querySeasonEp(2024, 131)},
		{name: "marker_four_digit_both", raw: "s9999e9999", want: querySeasonEp(9999, 9999)},
		{name: "marker_season_only", raw: "s02", want: querySeasonEp(2, -1)},
		{name: "marker_season_zero", raw: "s0", want: querySeasonEp(0, -1)},
		{name: "marker_specials_episode", raw: "s00e01", want: querySeasonEp(0, 1)},
		{name: "marker_episode_zero", raw: "s01e00", want: querySeasonEp(1, 0)},
		{name: "marker_between_words", raw: "the expanse s02e05 1080p", want: queryAll(queryInc("the"), queryInc("expanse"), querySeasonEp(2, 5), queryInc("1080p"))},

		// A token that is not exactly a marker is a word.
		{name: "two_episodes_is_a_word", raw: "s02e05e06", want: queryInc("s02e05e06")},
		{name: "dash_between_is_free_text", raw: "s02-e05", want: queryInc("s02", "e05")},
		{name: "five_digit_season_is_a_word", raw: "s12345", want: queryInc("s12345")},
		{name: "five_digit_episode_is_a_word", raw: "s1e12345", want: queryInc("s1e12345")},
		{name: "missing_episode_number_is_a_word", raw: "s02e", want: queryInc("s02e")},
		{name: "episode_only_is_a_word", raw: "e05", want: queryInc("e05")},
		{name: "lone_s_is_a_word", raw: "s", want: queryInc("s")},
		{name: "trailing_text_is_a_word", raw: "s02e05x", want: queryInc("s02e05x")},
		{name: "trailing_dot_text_is_a_word", raw: "s02e05.mkv", want: queryInc("s02e05", "mkv")},
		{name: "double_s_is_a_word", raw: "ss02", want: queryInc("ss02")},
		{name: "marker_inside_a_phrase_is_text", raw: `"the expanse s01"`, want: queryInc("the", "expanse", "s01")},

		// season: and ep: (1-4 digits, 0-9999).
		{name: "season_operator", raw: "season:2", want: querySeasonEp(2, -1)},
		{name: "ep_operator", raw: "ep:5", want: querySeasonEp(-1, 5)},
		{name: "season_and_ep", raw: "season:2 ep:5", want: querySeasonEp(2, 5)},
		{name: "season_zero_is_specials", raw: "season:0", want: querySeasonEp(0, -1)},
		{name: "ep_zero", raw: "ep:0", want: querySeasonEp(-1, 0)},
		{name: "season_leading_zeros", raw: "season:0002", want: querySeasonEp(2, -1)},
		{name: "season_max", raw: "season:9999", want: querySeasonEp(9999, -1)},
		{name: "ep_max", raw: "ep:9999", want: querySeasonEp(-1, 9999)},
		{name: "season_operator_upper_case", raw: "SEASON:3", want: querySeasonEp(3, -1)},
		{name: "ep_operator_mixed_case", raw: "Ep:7", want: querySeasonEp(-1, 7)},
		{name: "ep_without_season_allowed", raw: "the expanse ep:5", want: queryAll(queryInc("the"), queryInc("expanse"), querySeasonEp(-1, 5))},
		{name: "marker_and_ep_operator_combine", raw: "s02 ep:5", want: querySeasonEp(2, 5)},
		{name: "season_operator_and_marker_episode_combine", raw: "season:2 s02e05", want: querySeasonEp(2, 5)},

		// Equal repeats are fine.
		{name: "equal_repeat_season", raw: "season:2 season:2", want: querySeasonEp(2, -1)},
		{name: "equal_repeat_ep", raw: "ep:5 ep:5", want: querySeasonEp(-1, 5)},
		{name: "equal_repeat_marker_and_operator", raw: "s02 season:2", want: querySeasonEp(2, -1)},
		{name: "equal_repeat_marker", raw: "s02e05 s02e05", want: querySeasonEp(2, 5)},
		{name: "equal_repeat_with_leading_zeros", raw: "s02 season:0002", want: querySeasonEp(2, -1)},
		{name: "marker_adds_episode_to_equal_season", raw: "s02 s02e05", want: querySeasonEp(2, 5)},
		{name: "marker_season_only_repeats_season_of_full_marker", raw: "s02e05 s02", want: querySeasonEp(2, 5)},

		// search-syntax.md: "A second value for the same field that differs from the first
		// ... adds ... on the later part, which is dropped."
		{
			name: "conflict_marker_then_operator", raw: "s02 season:3",
			want: queryAll(querySeasonEp(2, -1), queryProb(4, 12, "season: is already set to 2.")),
		},
		{
			name: "conflict_operator_then_marker", raw: "season:2 s03",
			want: queryAll(querySeasonEp(2, -1), queryProb(9, 12, "season: is already set to 2.")),
		},
		{
			name: "conflict_ep_operators", raw: "ep:5 ep:6",
			want: queryAll(querySeasonEp(-1, 5), queryProb(5, 9, "ep: is already set to 5.")),
		},
		{
			name: "conflict_season_operators", raw: "season:2 season:3",
			want: queryAll(querySeasonEp(2, -1), queryProb(9, 17, "season: is already set to 2.")),
		},
		{
			name: "conflict_season_zero_prints_plain_number", raw: "season:0 season:1",
			want: queryAll(querySeasonEp(0, -1), queryProb(9, 17, "season: is already set to 0.")),
		},
		{
			// search-syntax.md Edge cases: conflict messages print plain numbers.
			name: "conflict_message_has_no_leading_zeros", raw: "s002 s3",
			want: queryAll(querySeasonEp(2, -1), queryProb(5, 7, "season: is already set to 2.")),
		},
		{
			// search-syntax.md Edge cases: a marker is applied whole or not at all.
			name: "marker_dropped_whole_on_episode_conflict", raw: "s02e05 s02e06",
			want: queryAll(querySeasonEp(2, 5), queryProb(7, 13, "ep: is already set to 5.")),
		},
		{
			name: "marker_dropped_whole_on_season_conflict", raw: "s02e05 s03e05",
			want: queryAll(querySeasonEp(2, 5), queryProb(7, 13, "season: is already set to 2.")),
		},
		{
			// Both conflict: the season message is used (one problem).
			name: "marker_both_conflict_uses_season_message", raw: "s02e05 s03e06",
			want: queryAll(querySeasonEp(2, 5), queryProb(7, 13, "season: is already set to 2.")),
		},
		{
			// The episode conflicts, so the marker's season is not applied either.
			name: "marker_with_only_episode_conflict_does_not_set_season", raw: "ep:5 s02e06",
			want: queryAll(querySeasonEp(-1, 5), queryProb(5, 11, "ep: is already set to 5.")),
		},
		{
			// The season conflicts, so the marker's episode is not applied either.
			name: "marker_with_season_conflict_does_not_set_episode", raw: "s02 s03e05",
			want: queryAll(querySeasonEp(2, -1), queryProb(4, 10, "season: is already set to 2.")),
		},
		{
			name: "conflict_ep_after_marker_episode", raw: "s02e05 ep:6",
			want: queryAll(querySeasonEp(2, 5), queryProb(7, 11, "ep: is already set to 5.")),
		},

		// Invalid values.
		{
			name: "season_not_a_number", raw: "season:abc",
			want: queryAll(queryInc("season", "abc"), queryProb(0, 10, queryMsgSeasonNum)),
		},
		{
			name: "ep_not_a_number", raw: "ep:x",
			want: queryAll(queryInc("ep", "x"), queryProb(0, 4, queryMsgEpNum)),
		},
		{
			name: "season_five_digits", raw: "season:10000",
			want: queryAll(queryInc("season", "10000"), queryProb(0, 12, queryMsgSeasonNum)),
		},
		{
			name: "ep_five_digits", raw: "ep:10000",
			want: queryAll(queryInc("ep", "10000"), queryProb(0, 8, queryMsgEpNum)),
		},
		{
			name: "season_negative_number", raw: "season:-1",
			want: queryAll(queryInc("season", "1"), queryProb(0, 9, queryMsgSeasonNum)),
		},
		{
			name: "season_decimal", raw: "season:2.5",
			want: queryAll(queryInc("season", "2", "5"), queryProb(0, 10, queryMsgSeasonNum)),
		},
		{
			name: "invalid_season_then_valid_marker", raw: "season:abc s02",
			want: queryAll(queryInc("season", "abc"), querySeasonEp(2, -1), queryProb(0, 10, queryMsgSeasonNum)),
		},
		{
			name: "season_empty", raw: "season:",
			want: queryProb(0, 7, queryEmptyMsg("season", "season:2")),
		},
		{
			name: "ep_empty", raw: "ep:",
			want: queryProb(0, 3, queryEmptyMsg("ep", "ep:5")),
		},
	})
}

// ---------------------------------------------------------------------------
// imdb:
// ---------------------------------------------------------------------------

func TestParseIMDb(t *testing.T) {
	queryRun(t, []queryCase{
		{name: "tt_prefix", raw: "imdb:tt3230854", want: queryIMDb("3230854")},
		{name: "digits_only", raw: "imdb:3230854", want: queryIMDb("3230854")},
		{name: "eight_digits", raw: "imdb:tt10872600", want: queryIMDb("10872600")},
		{name: "eight_digits_without_tt", raw: "imdb:10872600", want: queryIMDb("10872600")},
		{name: "tt_upper_case", raw: "imdb:TT3230854", want: queryIMDb("3230854")},
		{name: "tt_mixed_case", raw: "imdb:Tt3230854", want: queryIMDb("3230854")},
		{name: "operator_upper_case", raw: "IMDB:tt3230854", want: queryIMDb("3230854")},
		// search-syntax.md Edge cases: imdb: IMDbID keeps leading zeros.
		{name: "leading_zeros_kept", raw: "imdb:tt0111161", want: queryIMDb("0111161")},
		{name: "leading_zeros_kept_without_tt", raw: "imdb:0111161", want: queryIMDb("0111161")},
		{name: "equal_repeat", raw: "imdb:tt3230854 imdb:tt3230854", want: queryIMDb("3230854")},
		{name: "equal_repeat_with_and_without_tt", raw: "imdb:3230854 imdb:tt3230854", want: queryIMDb("3230854")},
		{
			name: "conflict", raw: "imdb:tt3230854 imdb:tt0111161",
			want: queryAll(queryIMDb("3230854"), queryProb(15, 29, "imdb: is already set to tt3230854.")),
		},
		{
			name: "conflict_prints_tt_and_digits", raw: "imdb:0111161 imdb:3230854",
			want: queryAll(queryIMDb("0111161"), queryProb(13, 25, "imdb: is already set to tt0111161.")),
		},
		{
			name: "invalid_value_sets_nothing_valid_one_after_it_does", raw: "imdb:tt12 imdb:tt3230854",
			want: queryAll(queryIMDb("3230854"), queryInc("imdb", "tt12"), queryProb(0, 9, queryMsgIMDbBad)),
		},
		{
			name: "empty_value", raw: "imdb:",
			want: queryProb(0, 5, queryEmptyMsg("imdb", "imdb:tt3230854")),
		},
		{name: "combined_with_words", raw: "dune imdb:tt1160419", want: queryAll(queryInc("dune"), queryIMDb("1160419"))},
	})

	queryRunBad(t, []queryBadCase{
		{raw: "imdb:tt12", terms: [][]string{{"imdb", "tt12"}}, msg: queryMsgIMDbBad},
		{raw: "imdb:123456", terms: [][]string{{"imdb", "123456"}}, msg: queryMsgIMDbBad},
		{raw: "imdb:tt123456", terms: [][]string{{"imdb", "tt123456"}}, msg: queryMsgIMDbBad},
		{raw: "imdb:123456789", terms: [][]string{{"imdb", "123456789"}}, msg: queryMsgIMDbBad},
		{raw: "imdb:tt123456789", terms: [][]string{{"imdb", "tt123456789"}}, msg: queryMsgIMDbBad},
		{raw: "imdb:tt", terms: [][]string{{"imdb", "tt"}}, msg: queryMsgIMDbBad},
		{raw: "imdb:ttabcdefg", terms: [][]string{{"imdb", "ttabcdefg"}}, msg: queryMsgIMDbBad},
		{raw: "imdb:tt323085x", terms: [][]string{{"imdb", "tt323085x"}}, msg: queryMsgIMDbBad},
		{raw: "imdb:abc", terms: [][]string{{"imdb", "abc"}}, msg: queryMsgIMDbBad},
		{raw: "imdb:tttt3230854", terms: [][]string{{"imdb", "tttt3230854"}}, msg: queryMsgIMDbBad},
	})
}

// ---------------------------------------------------------------------------
// year:
// ---------------------------------------------------------------------------

func TestParseYear(t *testing.T) {
	queryRun(t, []queryCase{
		{name: "year", raw: "year:2017", want: queryYear(2017)},
		{name: "lower_bound_1900", raw: "year:1900", want: queryYear(1900)},
		{name: "upper_bound_2099", raw: "year:2099", want: queryYear(2099)},
		{name: "operator_upper_case", raw: "YEAR:2017", want: queryYear(2017)},
		{name: "equal_repeat", raw: "year:2017 year:2017", want: queryYear(2017)},
		{
			name: "conflict", raw: "year:2017 year:2018",
			want: queryAll(queryYear(2017), queryProb(10, 19, "year: is already set to 2017.")),
		},
		{name: "bare_year_is_a_word", raw: "dune 2021", want: queryAll(queryInc("dune"), queryInc("2021"))},
		{
			name: "empty_value", raw: "year:",
			want: queryProb(0, 5, queryEmptyMsg("year", "year:2017")),
		},
	})

	queryRunBad(t, []queryBadCase{
		{raw: "year:17", terms: [][]string{{"year", "17"}}, msg: queryMsgYearBad},
		{raw: "year:1899", terms: [][]string{{"year", "1899"}}, msg: queryMsgYearBad},
		{raw: "year:2100", terms: [][]string{{"year", "2100"}}, msg: queryMsgYearBad},
		{raw: "year:0000", terms: [][]string{{"year", "0000"}}, msg: queryMsgYearBad},
		{raw: "year:20170", terms: [][]string{{"year", "20170"}}, msg: queryMsgYearBad},
		{raw: "year:02017", terms: [][]string{{"year", "02017"}}, msg: queryMsgYearBad},
		{raw: "year:abcd", terms: [][]string{{"year", "abcd"}}, msg: queryMsgYearBad},
		{raw: "year:2017a", terms: [][]string{{"year", "2017a"}}, msg: queryMsgYearBad},
		{raw: "year:20.17", terms: [][]string{{"year", "20", "17"}}, msg: queryMsgYearBad},
	})
}

// ---------------------------------------------------------------------------
// Empty values and negation
// ---------------------------------------------------------------------------

// TestParseEmptyValue: every operator with an empty value is dropped with
// "op: needs a value, like <example>." (search-syntax.md Edge cases).
func TestParseEmptyValue(t *testing.T) {
	for _, ex := range queryEmptyValueExamples() {
		op, example := ex[0], ex[1]
		msg := queryEmptyMsg(op, example)
		t.Run(op, func(t *testing.T) {
			cases := []struct {
				name, raw string
				want      queryMod
			}{
				{"at_end", op + ":", queryProb(0, len(op)+1, msg)},
				{"operator_upper_case_message_is_lowercase", strings.ToUpper(op) + ":", queryProb(0, len(op)+1, msg)},
				// search-syntax.md Edge cases: Order of checks - "-size:" gets only the empty-value problem.
				{"negated", "-" + op + ":", queryProb(0, len(op)+2, msg)},
				{"followed_by_whitespace", op + ": x", queryAll(queryProb(0, len(op)+1, msg), queryInc("x"))},
				{"followed_by_tab_and_word", op + ":\tx", queryAll(queryProb(0, len(op)+1, msg), queryInc("x"))},
				{"in_the_middle", "a " + op + ": b", queryAll(queryInc("a"), queryProb(2, len(op)+3, msg), queryInc("b"))},
			}
			for _, c := range cases {
				t.Run(c.name, func(t *testing.T) {
					want := queryBase(c.raw)
					c.want(&want)
					queryCheck(t, c.raw, queryKestrelEnv(), want)
				})
			}
		})
	}
}

// TestParseNegation: operators that do not allow "-" give a problem and count
// as free text (an excluded word).
func TestParseNegation(t *testing.T) {
	const (
		sizeNeg = "size: cannot be negated. Use size:< or size:> instead."
		ageNeg  = "age: cannot be negated. Use age:< or age:> instead."
	)
	queryRun(t, []queryCase{
		{name: "size", raw: "-size:>2gb", want: queryAll(queryExc("size", "2gb"), queryProb(0, 10, sizeNeg))},
		{name: "size_upper_case_operator_message_lowercase", raw: "-SIZE:>2gb", want: queryAll(queryExc("size", "2gb"), queryProb(0, 10, sizeNeg))},
		{name: "age", raw: "-age:<7d", want: queryAll(queryExc("age", "7d"), queryProb(0, 8, ageNeg))},
		{name: "season", raw: "-season:2", want: queryAll(queryExc("season", "2"), queryProb(0, 9, "season: cannot be negated."))},
		{name: "ep", raw: "-ep:5", want: queryAll(queryExc("ep", "5"), queryProb(0, 5, "ep: cannot be negated."))},
		{name: "imdb", raw: "-imdb:tt3230854", want: queryAll(queryExc("imdb", "tt3230854"), queryProb(0, 15, "imdb: cannot be negated."))},
		{name: "year", raw: "-year:2017", want: queryAll(queryExc("year", "2017"), queryProb(0, 10, "year: cannot be negated."))},
		{name: "marker", raw: "-s02e05", want: queryAll(queryExc("s02e05"), queryProb(0, 7, "s02e05 cannot be negated."))},
		{name: "marker_season_only", raw: "-s02", want: queryAll(queryExc("s02"), queryProb(0, 4, "s02 cannot be negated."))},
		{
			// search-syntax.md Edge cases: a negated marker is named as typed.
			name: "marker_named_as_typed", raw: "-S02E05",
			want: queryAll(queryExc("s02e05"), queryProb(0, 7, "S02E05 cannot be negated.")),
		},
		{
			// search-syntax.md Edge cases: Order of checks - "-size:abc" gets only the negation problem.
			name: "negation_checked_before_the_value", raw: "-size:abc",
			want: queryAll(queryExc("size", "abc"), queryProb(0, 9, sizeNeg)),
		},
		{
			name: "negation_checked_before_the_value_season", raw: "-season:abc",
			want: queryAll(queryExc("season", "abc"), queryProb(0, 11, "season: cannot be negated.")),
		},
		{
			// A negated marker does not set the season, so a later one is no conflict.
			name: "negated_marker_does_not_set_season", raw: "-s02 s03",
			want: queryAll(queryExc("s02"), querySeasonEp(3, -1), queryProb(0, 4, "s02 cannot be negated.")),
		},
		{
			// A negated operator is not a conflict either.
			name: "negated_operator_does_not_set_year", raw: "-year:2017 year:2018",
			want: queryAll(queryExc("year", "2017"), queryYear(2018), queryProb(0, 10, "year: cannot be negated.")),
		},
		{
			// Negation is allowed for these, no problem.
			name: "negation_allowed_for_value_operators", raw: "-res:720p -source:web -codec:x265 -hdr:dv -audio:dd -group:ntb",
			want: queryAll(
				queryOut(queryFResolution, "720p"), queryOut(queryFSource, "WEB-DL"), queryOut(queryFCodec, "H.265"),
				queryOut(queryFHDR, "DV"), queryOut(queryFAudio, "AC3"), queryOut(queryFGroup, "ntb"),
			),
		},
	})
}

// ---------------------------------------------------------------------------
// Tokenization
// ---------------------------------------------------------------------------

func TestParseTokenization(t *testing.T) {
	queryRun(t, []queryCase{
		// Rule 1: Unicode White_Space separates tokens.
		{name: "space", raw: "a b", want: queryAll(queryInc("a"), queryInc("b"))},
		{name: "tab", raw: "a\tb", want: queryAll(queryInc("a"), queryInc("b"))},
		{name: "newline", raw: "a\nb", want: queryAll(queryInc("a"), queryInc("b"))},
		{name: "carriage_return_newline", raw: "a\r\nb", want: queryAll(queryInc("a"), queryInc("b"))},
		{name: "no_break_space_u00a0", raw: "a\u00a0b", want: queryAll(queryInc("a"), queryInc("b"))},
		{name: "next_line_u0085", raw: "a\u0085b", want: queryAll(queryInc("a"), queryInc("b"))},
		{name: "em_space_u2003", raw: "a\u2003b", want: queryAll(queryInc("a"), queryInc("b"))},
		{name: "ideographic_space_u3000", raw: "a\u3000b", want: queryAll(queryInc("a"), queryInc("b"))},
		{name: "leading_trailing_unicode_spaces", raw: "\u3000a\u00a0\u00a0b\t", want: queryAll(queryInc("a"), queryInc("b"))},
		{name: "only_whitespace", raw: " \t\u00a0\u3000"},
		{
			// U+200B is not White_Space: one token, split at normalization into one multi-token term.
			name: "zero_width_space_is_not_whitespace", raw: "a\u200bb",
			want: queryInc("a", "b"),
		},
		{
			name: "unicode_space_offsets_count_one_unit", raw: "a\u00a0size:2",
			want: queryAll(queryInc("a"), queryInc("size", "2"), queryProb(2, 8, queryMsgSizeNum)),
		},

		// Rule 2: a leading "-" negates when at least one more character follows.
		{name: "lone_dash", raw: "-"},
		{name: "lone_dash_with_spaces", raw: "  -  "},
		{name: "lone_dash_between_words", raw: "a - b", want: queryAll(queryInc("a"), queryInc("b"))},
		{name: "lone_dash_before_word", raw: "- a", want: queryInc("a")},
		{name: "dash_then_space_then_word", raw: "-  hevc", want: queryInc("hevc")},
		{name: "dash_word_negated", raw: "-hevc", want: queryExc("hevc")},
		{
			// "--hevc": the first "-" negates, the rest "-hevc" is a word and becomes "hevc".
			name: "double_dash_negates_and_the_rest_is_a_word", raw: "--hevc",
			want: queryExc("hevc"),
		},
		{name: "double_dash_alone_is_dropped", raw: "--"},
		{name: "triple_dash_is_dropped", raw: "---"},
		{name: "negated_word_with_inner_dash", raw: "-spider-man", want: queryExc("spider", "man")},
		{name: "negated_empty_phrase", raw: `-""`},
		{name: "negated_phrase_is_one_term", raw: `-"cam rip" -ts`, want: queryAll(queryExc("cam", "rip"), queryExc("ts"))},
		{name: "dash_inside_a_word_is_no_negation", raw: "a-b", want: queryInc("a", "b")},
		{name: "trailing_dash_in_word", raw: "a-", want: queryInc("a")},

		// Rule 3: phrases.
		{name: "phrase", raw: `"a b"`, want: queryInc("a", "b")},
		{name: "phrase_inner_whitespace_runs", raw: "\"a \t\u00a0 b\"", want: queryInc("a", "b")},
		{name: "two_phrases", raw: `"a b" "c d"`, want: queryAll(queryInc("a", "b"), queryInc("c", "d"))},
		{name: "phrase_with_punctuation", raw: `"The Expanse: S01"`, want: queryInc("the", "expanse", "s01")},
		{name: "phrase_of_punctuation_only_is_dropped", raw: `"!!"`},
		{name: "empty_phrase_is_dropped_without_problem", raw: `""`},
		{name: "empty_phrase_then_word", raw: `"" a`, want: queryInc("a")},
		{name: "empty_phrase_glued_to_word", raw: `""a`, want: queryInc("a")},
		{
			// "Text glued to the closing quote starts a new token."
			name: "text_glued_to_closing_quote", raw: `"a b"c`,
			want: queryAll(queryInc("a", "b"), queryInc("c")),
		},
		{
			name: "operator_glued_to_closing_quote", raw: `"a b"res:720p`,
			want: queryAll(queryInc("a", "b"), queryIn(queryFResolution, "720p")),
		},
		{
			// search-syntax.md Edge cases: a quote is special only at the start of a token.
			name: "quote_inside_a_word_is_ordinary", raw: `foo"bar`,
			want: queryInc("foo", "bar"),
		},
		{
			name: "quote_inside_words_does_not_start_a_phrase", raw: `a"b c"`,
			want: queryAll(queryInc("a", "b"), queryInc("c")),
		},
		{
			name: "unterminated_phrase_in_the_middle", raw: `foo "bar baz`,
			want: queryAll(queryInc("foo"), queryInc("bar", "baz"), queryProb(4, 12, queryMsgQuote)),
		},
		{
			// An unterminated quote runs to the end of the query, trailing whitespace included.
			name: "unterminated_phrase_span_includes_trailing_whitespace", raw: `"abc  `,
			want: queryAll(queryInc("abc"), queryProb(0, 6, queryMsgQuote)),
		},
		{
			name: "unterminated_negated_phrase_span_includes_the_dash", raw: `-"abc`,
			want: queryAll(queryExc("abc"), queryProb(0, 5, queryMsgQuote)),
		},
		{
			name: "lone_quote", raw: `"`,
			want: queryProb(0, 1, queryMsgQuote),
		},
		{
			name: "lone_quote_after_a_word", raw: `a "`,
			want: queryAll(queryInc("a"), queryProb(2, 3, queryMsgQuote)),
		},
		{
			name: "unterminated_quote_swallows_operators", raw: `"a res:720p`,
			want: queryAll(queryInc("a", "res", "720p"), queryProb(0, 11, queryMsgQuote)),
		},
		{
			// search-syntax.md Edge cases: Quotes - an empty value after "Missing closing quote."
			// reports the empty-value problem as well, on the same span.
			name: "operator_with_lone_quote_value", raw: `res:"`,
			want: queryAll(queryProb(0, 5, queryMsgQuote), queryProb(0, 5, queryEmptyMsg("res", "res:1080p"))),
		},
		{
			name: "quoted_operator_value_closed", raw: `res:"1080p"`,
			want: queryIn(queryFResolution, "1080p"),
		},

		// Rule 4: operator form.
		{name: "operator_name_any_case", raw: "ReS:1080p", want: queryIn(queryFResolution, "1080p")},
		{name: "operator_name_all_caps_size", raw: "SIZE:>1GB", want: querySize(queryMin(1073741825))},
		{
			// search-syntax.md Edge cases: Operator form - the name is everything before the first ':'.
			name: "a_colon_b_colon_c", raw: "a:b:c",
			want: queryAll(queryInc("a", "b", "c"), queryProb(0, 5, fmt.Sprintf(queryMsgNoOpFormat, "a"))),
		},
		{name: "known_operator_value_with_colon", raw: "group:b:c", want: queryIn(queryFGroup, "bc")},
		{
			name: "colon_value_after_known_operator_is_a_bad_value", raw: "res:a:b",
			want: queryAll(queryInc("res", "a", "b"), queryProb(0, 7, fmt.Sprintf(queryMsgResFormat, "a:b"))),
		},
		{name: "time_is_a_word", raw: "12:30", want: queryInc("12", "30")},
		{name: "name_with_digit_is_a_word", raw: "a1:b", want: queryInc("a1", "b")},
		{name: "non_ascii_name_is_a_word", raw: "séz:x", want: queryInc("séz", "x")},
		{name: "empty_name_is_a_word", raw: ":foo", want: queryInc("foo")},
		{
			name: "url_is_an_unknown_operator", raw: "http://x",
			want: queryAll(queryInc("http", "x"), queryProb(0, 8, fmt.Sprintf(queryMsgNoOpFormat, "http"))),
		},
		{
			name: "unknown_operator_name_is_lowercased", raw: "Mission:Impossible",
			want: queryAll(queryInc("mission", "impossible"), queryProb(0, 18, fmt.Sprintf(queryMsgNoOpFormat, "mission"))),
		},
		{
			name: "unknown_operator_all_caps", raw: "NOTE:x",
			want: queryAll(queryInc("note", "x"), queryProb(0, 6, fmt.Sprintf(queryMsgNoOpFormat, "note"))),
		},
		{
			// Unknown name is checked first: an empty value is not reported.
			name: "unknown_operator_with_empty_value", raw: "note:",
			want: queryAll(queryInc("note"), queryProb(0, 5, fmt.Sprintf(queryMsgNoOpFormat, "note"))),
		},
		{
			name: "unknown_operator_negated_becomes_excluded_word", raw: "-foo:bar",
			want: queryAll(queryExc("foo", "bar"), queryProb(0, 8, fmt.Sprintf(queryMsgNoOpFormat, "foo"))),
		},
		{
			name: "unknown_operator_with_empty_value_negated", raw: "-foo:",
			want: queryAll(queryExc("foo"), queryProb(0, 5, fmt.Sprintf(queryMsgNoOpFormat, "foo"))),
		},
		{
			name: "unknown_operator_offsets", raw: "dune foo:bar x",
			want: queryAll(queryInc("dune"), queryInc("foo", "bar"), queryInc("x"), queryProb(5, 12, fmt.Sprintf(queryMsgNoOpFormat, "foo"))),
		},

		// Duplicates (search-syntax.md Edge cases): free-text terms are not deduplicated.
		{name: "duplicate_words_kept", raw: "foo foo", want: queryAll(queryInc("foo"), queryInc("foo"))},
		{name: "duplicate_excludes_kept", raw: "-foo -foo", want: queryAll(queryExc("foo"), queryExc("foo"))},
		{name: "same_word_include_and_exclude", raw: "foo -foo", want: queryAll(queryInc("foo"), queryExc("foo"))},

		// Free text from bad parts keeps query order.
		{
			name: "bad_part_is_a_term_in_query_order", raw: "foo size:2 bar",
			want: queryAll(queryInc("foo"), queryInc("size", "2"), queryInc("bar"), queryProb(4, 10, queryMsgSizeNum)),
		},
	})
}

// TestParseProblemOrder: problems are sorted by Start, equal starts keep query
// order.
func TestParseProblemOrder(t *testing.T) {
	queryRun(t, []queryCase{
		{
			name: "several_problems_in_one_query", raw: `size:2 age:7 res: res:999p "foo`,
			want: queryAll(
				queryInc("size", "2"), queryInc("age", "7"), queryInc("res", "999p"), queryInc("foo"),
				queryProb(0, 6, queryMsgSizeNum),
				queryProb(7, 12, queryMsgAgeNum),
				queryProb(13, 17, queryEmptyMsg("res", "res:1080p")),
				queryProb(18, 26, fmt.Sprintf(queryMsgResFormat, "999p")),
				queryProb(27, 31, queryMsgQuote),
			),
		},
		{
			name: "problems_of_one_list_in_item_order", raw: "res:999p,1080p,888p",
			want: queryAll(
				queryIn(queryFResolution, "1080p"), queryInc("999p"), queryInc("888p"),
				queryProb(4, 8, fmt.Sprintf(queryMsgResFormat, "999p")),
				queryProb(15, 19, fmt.Sprintf(queryMsgResFormat, "888p")),
			),
		},
		{
			name: "conflict_and_bad_value_in_order", raw: "year:2017 year:2018 year:abc",
			want: queryAll(
				queryYear(2017), queryInc("year", "abc"),
				queryProb(10, 19, "year: is already set to 2017."),
				queryProb(20, 28, queryMsgYearBad),
			),
		},
	})
}

// ---------------------------------------------------------------------------
// Offsets in UTF-16 code units
// ---------------------------------------------------------------------------

func TestParseOffsetsUTF16(t *testing.T) {
	queryRun(t, []queryCase{
		// "size:2" is 6 units; its start is the number of UTF-16 units before it.
		{name: "ascii_baseline", raw: "ab size:2", want: queryAll(queryInc("ab"), queryInc("size", "2"), queryProb(3, 9, queryMsgSizeNum))},
		{
			// e acute: 2 bytes, 1 unit.
			name: "two_byte_rune_before_problem", raw: "é size:2",
			want: queryAll(queryInc("é"), queryInc("size", "2"), queryProb(2, 8, queryMsgSizeNum)),
		},
		{
			// Two CJK runes: 3 bytes each, 1 unit each.
			name: "three_byte_runes_before_problem", raw: "日本 size:2",
			want: queryAll(queryInc("日本"), queryInc("size", "2"), queryProb(3, 9, queryMsgSizeNum)),
		},
		{
			// Emoji: 4 bytes, 2 units (search-syntax.md row 58); the emoji word is dropped.
			name: "emoji_before_problem", raw: "🎬 size:2",
			want: queryAll(queryInc("size", "2"), queryProb(3, 9, queryMsgSizeNum)),
		},
		{
			// 2 + 1 + 1 units + space = 5.
			name: "emoji_two_byte_and_cjk_before_problem", raw: "🎬é日 size:2",
			want: queryAll(queryInc("é日"), queryInc("size", "2"), queryProb(5, 11, queryMsgSizeNum)),
		},
		{
			name: "emoji_inside_a_word_before_problem", raw: "a🎬b size:2",
			want: queryAll(queryInc("a", "b"), queryInc("size", "2"), queryProb(5, 11, queryMsgSizeNum)),
		},
		{
			// The span itself holds non-ASCII: "cat:" is 4 units, "fööbar" 6 (bytes: 12).
			name: "span_contains_two_byte_runes", raw: "cat:fööbar",
			want: queryAll(queryInc("cat", "fööbar"), queryProb(0, 10, fmt.Sprintf(queryMsgCatFormat, "fööbar"))),
		},
		{
			// Unterminated quote: span to the end, 7 units (bytes: 8).
			name: "unterminated_phrase_with_non_ascii", raw: `"Amélie`,
			want: queryAll(queryInc("amélie"), queryProb(0, 7, queryMsgQuote)),
		},
		{
			// Quote (1) + emoji (2) + space (1) + a (1) = 5 units; the emoji adds no token.
			name: "unterminated_phrase_with_emoji", raw: `"🎬 a`,
			want: queryAll(queryInc("a"), queryProb(0, 5, queryMsgQuote)),
		},
		{
			name: "emoji_in_bad_value", raw: "res:🎬",
			want: queryAll(queryInc("res"), queryProb(0, 6, fmt.Sprintf(queryMsgResFormat, "🎬"))),
		},
		{
			name: "problem_after_problem_with_wide_runes", raw: "cat:日本 cat:🎬 size:2",
			want: queryAll(
				queryInc("cat", "日本"), queryInc("cat"), queryInc("size", "2"),
				queryProb(0, 6, fmt.Sprintf(queryMsgCatFormat, "日本")),
				queryProb(7, 13, fmt.Sprintf(queryMsgCatFormat, "🎬")),
				queryProb(14, 20, queryMsgSizeNum),
			),
		},
		{
			// Bad list item after a wide rune: only the item span counts.
			name: "bad_list_item_after_emoji_value", raw: "🎬 res:1080p,999p",
			want: queryAll(queryIn(queryFResolution, "1080p"), queryInc("999p"), queryProb(13, 17, fmt.Sprintf(queryMsgResFormat, "999p"))),
		},
		{
			// search-syntax.md Edge cases: each invalid byte counts as one unit.
			name: "invalid_utf8_byte_counts_one_unit", raw: "\xff size:2",
			want: queryAll(queryInc("size", "2"), queryProb(2, 8, queryMsgSizeNum)),
		},
		{
			name: "invalid_utf8_inside_a_word", raw: "a\xffb size:2",
			want: queryAll(queryInc("a", "b"), queryInc("size", "2"), queryProb(4, 10, queryMsgSizeNum)),
		},
	})
}

// TestParseNormalization covers tokenization rule 6: lowercase rune by rune,
// split at every non-letter, non-digit; no folding of diacritics.
func TestParseNormalization(t *testing.T) {
	queryRun(t, []queryCase{
		{name: "lowercase", raw: "EXPANSE", want: queryInc("expanse")},
		{name: "hyphen_splits", raw: "spider-man", want: queryInc("spider", "man")},
		{name: "underscore_splits", raw: "blade_runner_2049", want: queryInc("blade", "runner", "2049")},
		{name: "dots_split_initialism", raw: "S.W.A.T.", want: queryInc("s", "w", "a", "t")},
		// An apostrophe between two letters or digits is removed, not a separator (rule 6).
		{name: "apostrophe_inside_word_is_removed", raw: "Don't", want: queryInc("dont")},
		{name: "apostrophe_inside_word_grey", raw: "grey's", want: queryInc("greys")},
		{name: "curly_apostrophe_inside_word_is_removed", raw: "grey’s", want: queryInc("greys")},
		{name: "apostrophes_between_letters_are_removed", raw: "rock'n'roll", want: queryInc("rocknroll")},
		{name: "apostrophe_after_digits_is_removed", raw: "90's", want: queryInc("90s")},
		{name: "apostrophe_inside_phrase_is_removed", raw: `"grey's anatomy"`, want: queryInc("greys", "anatomy")},
		{name: "apostrophe_at_word_edge_splits_nothing", raw: "'quoted'", want: queryInc("quoted")},
		{name: "lone_apostrophe_is_dropped", raw: "'"},
		{name: "slash_splits", raw: "AC/DC", want: queryInc("ac", "dc")},
		{name: "dot_between_names", raw: "Mr.Robot", want: queryInc("mr", "robot")},
		{name: "digits_stay", raw: "se7en", want: queryInc("se7en")},
		{name: "number_word", raw: "2001", want: queryInc("2001")},
		{name: "mixed_punctuation", raw: "a!b?c#d", want: queryInc("a", "b", "c", "d")},
		{name: "leading_and_trailing_punctuation", raw: "(hello)", want: queryInc("hello")},
		{name: "punctuation_only_is_dropped", raw: "!!"},
		{name: "mixed_punctuation_only_is_dropped", raw: "!? ... #$%"},
		{name: "punctuation_only_among_words", raw: "a !! b", want: queryAll(queryInc("a"), queryInc("b"))},
		{name: "emoji_only_words_are_dropped", raw: "🎬 🎬🎬"},
		{name: "emoji_only_words_among_words", raw: "a 🎬 b", want: queryAll(queryInc("a"), queryInc("b"))},
		{name: "negated_punctuation_only_is_dropped", raw: "-!!"},

		// Diacritics are not folded; lowercasing is rune by rune.
		{name: "diacritics_are_kept", raw: "AMÉLIE", want: queryInc("amélie")},
		{name: "diacritics_not_folded_to_ascii", raw: "Amelie", want: queryInc("amelie")},
		{name: "sharp_s_is_not_expanded", raw: "Straße", want: queryInc("straße")},
		{name: "cyrillic_lowercased", raw: "МОСКВА", want: queryInc("москва")},
		{name: "cjk_is_a_letter", raw: "日本語", want: queryInc("日本語")},
		// unicode.IsDigit: digits of other scripts count.
		{name: "arabic_indic_digits", raw: "abc١٢٣", want: queryInc("abc١٢٣")},
		// A combining mark is neither letter nor digit: it splits (and is dropped).
		{name: "combining_mark_splits", raw: "cafe\u0301", want: queryInc("cafe")},
		{name: "combining_mark_splits_inside", raw: "e\u0301t", want: queryInc("e", "t")},
		{name: "invalid_utf8_splits", raw: "a\xffb", want: queryInc("a", "b")},
		{name: "invalid_utf8_alone_is_dropped", raw: "\xff"},
	})
}

// ---------------------------------------------------------------------------
// Raw and the empty query
// ---------------------------------------------------------------------------

func TestParseRawAndEmpty(t *testing.T) {
	queryRun(t, []queryCase{
		{name: "empty", raw: ""},
		{name: "spaces_only", raw: "   "},
		{name: "raw_keeps_whitespace_and_case", raw: "  The   EXPANSE ", want: queryAll(queryInc("the"), queryInc("expanse"))},
		{name: "all_parts_dropped_still_a_query", raw: "res: size:", want: queryAll(
			queryProb(0, 4, queryEmptyMsg("res", "res:1080p")),
			queryProb(5, 10, queryEmptyMsg("size", "size:>2gb")),
		)},
	})
}
