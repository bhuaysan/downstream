package search

import (
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// queryUTF16Len is the length of s in UTF-16 code units, as JavaScript counts
// them. Each invalid UTF-8 byte counts as one unit, like U+FFFD
// (search-syntax.md, Edge cases: "Invalid UTF-8").
func queryUTF16Len(s string) int {
	n := 0
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
		i += size
	}
	return n
}

func TestParseUTF16LenHelper(t *testing.T) {
	cases := []struct {
		in   string
		want int
	}{
		{"", 0},
		{"abc", 3},
		{"é", 1},
		{"日本", 2},
		{"🎬", 2},
		{"\xff", 1},
		{"a\xffb", 3},
		{"\xed\xa0\x80", 3},
		{"\xf0\x9f", 2},
		{"�", 1},
	}
	for _, tc := range cases {
		if got := queryUTF16Len(tc.in); got != tc.want {
			t.Errorf("queryUTF16Len(%q) = %d, want %d", tc.in, got, tc.want)
		}
	}
}

func FuzzParse(f *testing.F) {
	seeds := []string{
		"",
		" ",
		"the expanse",
		"  The   EXPANSE ",
		`"the expanse"`,
		`"the expanse`,
		"-hevc",
		`-"cam rip"`,
		"-",
		"--hevc",
		"spider-man",
		"s02e05",
		"S2",
		"s02e05e06",
		"size:>2gb",
		"size:1.5GB-2g",
		"size:2",
		"size:4gb-1gb",
		"size:>1gb size:<4gb",
		"-size:>2gb",
		"size:>=8388608tb",
		"age:<7d",
		"age:1d-1w",
		"age:7",
		"res:1080p,2160p",
		"res:1080p res:4k",
		"RES:720",
		"res:1080p,999p",
		"res:,",
		`res:"`,
		"source:WEB-DL",
		"codec:hevc",
		"hdr:dovi,hdr10+",
		"audio:dd+",
		`group:"Some Group"`,
		`group:"A, B`,
		"cat:tv",
		"cat:uhd,5040",
		"cat:foo",
		"-cat:xxx",
		"indexer:kestrel",
		"-indexer:kestrel",
		"indexer:nope",
		"season:2 ep:5",
		"s02 season:3",
		"s02e05 s03e06",
		"ep:x",
		"-s02e05",
		"imdb:tt3230854",
		"imdb:tt12",
		"year:2017",
		"year:17",
		"Mission:Impossible",
		"a:b:c",
		"12:30",
		"http://x",
		"🎬 size:2",
		"cat:fööbar",
		`"Amélie`,
		"a b　c",
		"the expanse s02 res:1080p -hevc",
		"dune imdb:tt1160419 res:2160p hdr:dv size:<60gb",
		// Invalid UTF-8.
		"\xff",
		"a\xffb size:2",
		`"` + "\xc3",
		"res:\xff",
		"\xed\xa0\x80 cat:\xf0\x9f",
		"size:\xe2\x82",
		"group:\"\xff\"",
	}
	for _, s := range seeds {
		f.Add(s)
	}

	env := Env{
		Categories: []EnvCategory{
			{Name: "TV", IndexerCategories: []int{5000}},
			{Name: "Movies UHD", IndexerCategories: []int{2045}},
			{Name: "Default", IsDefault: true},
		},
		Indexers: []EnvIndexer{
			{ID: "idx-kestrel", Name: "Kestrel"},
			{ID: "idx-other", Name: "Other"},
		},
	}

	f.Fuzz(func(t *testing.T, raw string) {
		q := Parse(raw, env)

		if q.Raw != raw {
			t.Fatalf("Raw = %q, want the input %q", q.Raw, raw)
		}

		total := queryUTF16Len(raw)
		prev := 0
		for i, p := range q.Problems {
			if p.Start < 0 || p.Start > p.End || p.End > total {
				t.Fatalf("Parse(%q) problem %d = %+v, want 0 <= Start <= End <= %d", raw, i, p, total)
			}
			if p.Start < prev {
				t.Fatalf("Parse(%q) problems not sorted by Start: %+v", raw, q.Problems)
			}
			prev = p.Start
			if p.Message == "" {
				t.Fatalf("Parse(%q) problem %d has an empty message", raw, i)
			}
		}

		for _, terms := range [][]Term{q.Include, q.Exclude} {
			for _, term := range terms {
				if len(term.Tokens) == 0 {
					t.Fatalf("Parse(%q) has a term without tokens: %+v", raw, q)
				}
				for _, tok := range term.Tokens {
					if tok == "" {
						t.Fatalf("Parse(%q) has an empty token in %+v", raw, term)
					}
					if !utf8.ValidString(tok) {
						t.Fatalf("Parse(%q) has a token with invalid UTF-8: %q", raw, tok)
					}
					for _, r := range tok {
						if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
							t.Fatalf("Parse(%q) token %q has %q, which is neither letter nor digit", raw, tok, r)
						}
					}
				}
			}
		}

		if q.Season < -1 || q.Season > 9999 {
			t.Fatalf("Parse(%q) Season = %d, want -1 or 0..9999", raw, q.Season)
		}
		if q.Episode < -1 || q.Episode > 9999 {
			t.Fatalf("Parse(%q) Episode = %d, want -1 or 0..9999", raw, q.Episode)
		}
		if q.Year != 0 && (q.Year < 1900 || q.Year > 2099) {
			t.Fatalf("Parse(%q) Year = %d, want 0 or 1900..2099", raw, q.Year)
		}
		if q.IMDbID != "" {
			if len(q.IMDbID) != 7 && len(q.IMDbID) != 8 {
				t.Fatalf("Parse(%q) IMDbID = %q, want 7 or 8 digits", raw, q.IMDbID)
			}
			if strings.Trim(q.IMDbID, "0123456789") != "" {
				t.Fatalf("Parse(%q) IMDbID = %q, want digits only", raw, q.IMDbID)
			}
		}
		for name, r := range map[string]Range{"Size": q.Size, "Age": q.Age} {
			if (!r.HasMin && r.Min != 0) || (!r.HasMax && r.Max != 0) {
				t.Fatalf("Parse(%q) %s = %+v, want Min/Max zero when not set", raw, name, r)
			}
		}
		for _, v := range [][]string{q.Resolution.Include, q.Resolution.Exclude} {
			seen := map[string]bool{}
			for _, s := range v {
				if seen[s] {
					t.Fatalf("Parse(%q) has a duplicate resolution %q in %v", raw, s, v)
				}
				seen[s] = true
			}
		}
	})
}
