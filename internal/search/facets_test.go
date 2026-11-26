package search

import (
	"reflect"
	"testing"
	"time"

	"downstream/internal/indexer"
)

var facetNow = time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)

const facetGiB = int64(1) << 30

// facetSrc builds a source of the given indexer.
func facetSrc(id, name string) Source {
	return Source{IndexerID: id, IndexerName: name, Item: indexer.Item{Grabs: -1}}
}

// facetRes builds a result with one source of indexer i1 and the given
// info; size and date are left unknown.
func facetRes(info ReleaseInfo) Result {
	return Result{Info: info, Sources: []Source{facetSrc("i1", "Indexer One")}}
}

// facetFind returns the facet with key, failing the test when missing.
func facetFind(t *testing.T, facets []Facet, key FacetKey) Facet {
	t.Helper()
	for _, f := range facets {
		if f.Key == key {
			return f
		}
	}
	t.Fatalf("no facet %q in %+v", key, facets)
	return Facet{}
}

func facetHas(facets []Facet, key FacetKey) bool {
	for _, f := range facets {
		if f.Key == key {
			return true
		}
	}
	return false
}

func facetKeys(facets []Facet) []FacetKey {
	keys := make([]FacetKey, len(facets))
	for i, f := range facets {
		keys[i] = f.Key
	}
	return keys
}

func TestFacetsOrderAndLabels(t *testing.T) {
	r := Result{
		SuggestedCategory: "Movies",
		Size:              2 * facetGiB,
		PublishedAt:       facetNow.Add(-2 * time.Hour),
		Info: ReleaseInfo{
			Resolution: "1080p", Source: "WEB-DL", Codec: "H.264",
			HDR: []string{"HDR10"}, Audio: []string{"AAC"}, Group: "NTb",
		},
		Sources: []Source{facetSrc("i1", "Indexer One")},
	}
	got := Facets([]Result{r}, facetNow)
	want := []struct {
		key   FacetKey
		label string
	}{
		{FacetCategory, "Category"},
		{FacetResolution, "Resolution"},
		{FacetSource, "Source"},
		{FacetCodec, "Codec"},
		{FacetHDR, "HDR"},
		{FacetAudio, "Audio"},
		{FacetGroup, "Group"},
		{FacetIndexer, "Indexer"},
		{FacetSize, "Size"},
		{FacetAge, "Age"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d facets %v, want %d", len(got), facetKeys(got), len(want))
	}
	for i, w := range want {
		if got[i].Key != w.key || got[i].Label != w.label {
			t.Errorf("facet %d = {%q %q}, want {%q %q}", i, got[i].Key, got[i].Label, w.key, w.label)
		}
	}
	if string(FacetCategory) != "category" || string(FacetHDR) != "hdr" || string(FacetAge) != "age" {
		t.Errorf("facet key constants changed")
	}
}

func TestFacetsEmptyAndOmitted(t *testing.T) {
	t.Run("nil results", func(t *testing.T) {
		if got := Facets(nil, facetNow); len(got) != 0 {
			t.Errorf("got %d facets, want 0", len(got))
		}
	})
	t.Run("empty results", func(t *testing.T) {
		if got := Facets([]Result{}, facetNow); len(got) != 0 {
			t.Errorf("got %d facets, want 0", len(got))
		}
	})
	// search.md Facets: "Facets returns nil when no facet has a value."
	t.Run("results without any value", func(t *testing.T) {
		got := Facets([]Result{{}, {Info: ReleaseInfo{Season: -1, Episode: -1}}}, facetNow)
		if len(got) != 0 {
			t.Errorf("got %d facets %v, want 0", len(got), facetKeys(got))
		}
	})
	t.Run("facets without values are omitted", func(t *testing.T) {
		r := Result{Info: ReleaseInfo{Resolution: "720p"}}
		got := Facets([]Result{r}, facetNow)
		if !reflect.DeepEqual(facetKeys(got), []FacetKey{FacetResolution}) {
			t.Errorf("facets = %v, want only resolution", facetKeys(got))
		}
	})
	t.Run("a present facet appears at its place between omitted ones", func(t *testing.T) {
		r := Result{
			Info:    ReleaseInfo{Codec: "AV1", Group: "GRP"},
			Sources: []Source{facetSrc("i1", "One")},
			Size:    facetGiB,
		}
		got := Facets([]Result{r}, facetNow)
		want := []FacetKey{FacetCodec, FacetGroup, FacetIndexer, FacetSize}
		if !reflect.DeepEqual(facetKeys(got), want) {
			t.Errorf("facets = %v, want %v", facetKeys(got), want)
		}
	})
}

func TestFacetsCountsAndSort(t *testing.T) {
	t.Run("counts per result", func(t *testing.T) {
		results := []Result{
			facetRes(ReleaseInfo{Resolution: "1080p"}),
			facetRes(ReleaseInfo{Resolution: "1080p"}),
			facetRes(ReleaseInfo{Resolution: "1080p"}),
			facetRes(ReleaseInfo{Resolution: "720p"}),
		}
		f := facetFind(t, Facets(results, facetNow), FacetResolution)
		want := []FacetValue{
			{Value: "1080p", Count: 3, Operator: "res:1080p"},
			{Value: "720p", Count: 1, Operator: "res:720p"},
		}
		if !reflect.DeepEqual(f.Values, want) {
			t.Errorf("values = %+v, want %+v", f.Values, want)
		}
	})

	t.Run("sorted by count descending, then value ascending", func(t *testing.T) {
		results := []Result{
			facetRes(ReleaseInfo{Resolution: "720p"}),
			facetRes(ReleaseInfo{Resolution: "2160p"}),
			facetRes(ReleaseInfo{Resolution: "1080p"}),
			facetRes(ReleaseInfo{Resolution: "1080p"}),
			facetRes(ReleaseInfo{Resolution: "480p"}),
		}
		f := facetFind(t, Facets(results, facetNow), FacetResolution)
		var got []string
		for _, v := range f.Values {
			got = append(got, v.Value)
		}
		// 1080p has 2; the three with 1 sort by value in byte order.
		if want := []string{"1080p", "2160p", "480p", "720p"}; !reflect.DeepEqual(got, want) {
			t.Errorf("order = %v, want %v", got, want)
		}
	})

	t.Run("a higher count beats an earlier value", func(t *testing.T) {
		results := []Result{
			facetRes(ReleaseInfo{Codec: "AV1"}),
			facetRes(ReleaseInfo{Codec: "XviD"}),
			facetRes(ReleaseInfo{Codec: "XviD"}),
		}
		f := facetFind(t, Facets(results, facetNow), FacetCodec)
		if len(f.Values) != 2 || f.Values[0].Value != "XviD" || f.Values[0].Count != 2 || f.Values[1].Value != "AV1" {
			t.Errorf("values = %+v, want XviD(2) before AV1(1)", f.Values)
		}
	})

	t.Run("HDR is counted per value", func(t *testing.T) {
		results := []Result{
			facetRes(ReleaseInfo{HDR: []string{"DV", "HDR10"}}),
			facetRes(ReleaseInfo{HDR: []string{"HDR10"}}),
			facetRes(ReleaseInfo{HDR: []string{"DV"}}),
			facetRes(ReleaseInfo{}),
		}
		f := facetFind(t, Facets(results, facetNow), FacetHDR)
		want := []FacetValue{
			{Value: "DV", Count: 2, Operator: "hdr:dv"},
			{Value: "HDR10", Count: 2, Operator: "hdr:hdr10"},
		}
		if !reflect.DeepEqual(f.Values, want) {
			t.Errorf("values = %+v, want %+v", f.Values, want)
		}
	})

	t.Run("audio is counted per value", func(t *testing.T) {
		results := []Result{
			facetRes(ReleaseInfo{Audio: []string{"TrueHD", "Atmos"}}),
			facetRes(ReleaseInfo{Audio: []string{"TrueHD"}}),
			facetRes(ReleaseInfo{Audio: []string{"AAC"}}),
		}
		f := facetFind(t, Facets(results, facetNow), FacetAudio)
		want := []FacetValue{
			{Value: "TrueHD", Count: 2, Operator: "audio:truehd"},
			{Value: "AAC", Count: 1, Operator: "audio:aac"},
			{Value: "Atmos", Count: 1, Operator: "audio:atmos"},
		}
		if !reflect.DeepEqual(f.Values, want) {
			t.Errorf("values = %+v, want %+v", f.Values, want)
		}
	})

	t.Run("a result without HDR adds nothing to HDR", func(t *testing.T) {
		got := Facets([]Result{facetRes(ReleaseInfo{Resolution: "720p"})}, facetNow)
		if facetHas(got, FacetHDR) || facetHas(got, FacetAudio) {
			t.Errorf("facets = %v, want no hdr or audio", facetKeys(got))
		}
	})

	// search.md Facets "Details": values are counted by their exact text.
	t.Run("group values are case-sensitive", func(t *testing.T) {
		results := []Result{
			facetRes(ReleaseInfo{Group: "NTb"}),
			facetRes(ReleaseInfo{Group: "NTb"}),
			facetRes(ReleaseInfo{Group: "ntb"}),
		}
		f := facetFind(t, Facets(results, facetNow), FacetGroup)
		want := []FacetValue{
			{Value: "NTb", Count: 2, Operator: "group:NTb"},
			{Value: "ntb", Count: 1, Operator: "group:ntb"},
		}
		if !reflect.DeepEqual(f.Values, want) {
			t.Errorf("values = %+v, want %+v", f.Values, want)
		}
	})

	t.Run("equal counts sort by value in byte order (upper case before lower case)", func(t *testing.T) {
		results := []Result{
			facetRes(ReleaseInfo{Group: "ntb"}),
			facetRes(ReleaseInfo{Group: "NTb"}),
			facetRes(ReleaseInfo{Group: "FGT"}),
		}
		f := facetFind(t, Facets(results, facetNow), FacetGroup)
		var got []string
		for _, v := range f.Values {
			got = append(got, v.Value)
		}
		if want := []string{"FGT", "NTb", "ntb"}; !reflect.DeepEqual(got, want) {
			t.Errorf("order = %v, want %v", got, want)
		}
	})

	t.Run("category counted per suggestedCategory", func(t *testing.T) {
		mk := func(c string) Result {
			r := facetRes(ReleaseInfo{})
			r.SuggestedCategory = c
			return r
		}
		f := facetFind(t, Facets([]Result{mk("Movies"), mk("TV"), mk("TV"), mk("")}, facetNow), FacetCategory)
		want := []FacetValue{
			{Value: "TV", Count: 2, Operator: "cat:tv"},
			{Value: "Movies", Count: 1, Operator: "cat:movies"},
		}
		if !reflect.DeepEqual(f.Values, want) {
			t.Errorf("values = %+v, want %+v", f.Values, want)
		}
	})
}

func TestFacetsEmptyValuesSkipped(t *testing.T) {
	// search.md Facets "Details": empty values are not counted.
	results := []Result{
		{Info: ReleaseInfo{Resolution: "", Source: "", Codec: "", Group: ""}, SuggestedCategory: ""},
		{Info: ReleaseInfo{HDR: []string{""}, Audio: []string{""}}},
	}
	got := Facets(results, facetNow)
	for _, key := range []FacetKey{FacetCategory, FacetResolution, FacetSource, FacetCodec, FacetGroup} {
		if facetHas(got, key) {
			t.Errorf("facet %q present for empty values: %+v", key, got)
		}
	}

	t.Run("empty and set values side by side", func(t *testing.T) {
		results := []Result{
			facetRes(ReleaseInfo{Resolution: "1080p"}),
			facetRes(ReleaseInfo{Resolution: ""}),
		}
		f := facetFind(t, Facets(results, facetNow), FacetResolution)
		want := []FacetValue{{Value: "1080p", Count: 1, Operator: "res:1080p"}}
		if !reflect.DeepEqual(f.Values, want) {
			t.Errorf("values = %+v, want %+v", f.Values, want)
		}
	})

	// search.md Facets "Details": a value whose operator is empty after opnorm
	// is left out.
	t.Run("a value that is empty after opnorm is left out", func(t *testing.T) {
		r := facetRes(ReleaseInfo{Source: "???", Codec: "...", Group: "---"})
		r.SuggestedCategory = "!!"
		got := Facets([]Result{r}, facetNow)
		for _, key := range []FacetKey{FacetCategory, FacetSource, FacetCodec, FacetGroup} {
			if facetHas(got, key) {
				t.Errorf("facet %q present, want it left out: %+v", key, facetFind(t, got, key))
			}
		}
	})
}

func TestFacetsIndexer(t *testing.T) {
	t.Run("counted once per distinct indexer id per result", func(t *testing.T) {
		r1 := Result{Sources: []Source{
			facetSrc("i1", "NZB Geek"),
			facetSrc("i1", "NZB Geek"),
			facetSrc("i2", "DrunkenSlug"),
		}}
		r2 := Result{Sources: []Source{facetSrc("i1", "NZB Geek")}}
		f := facetFind(t, Facets([]Result{r1, r2}, facetNow), FacetIndexer)
		want := []FacetValue{
			{Value: "NZB Geek", Count: 2, Operator: "indexer:nzbgeek"},
			{Value: "DrunkenSlug", Count: 1, Operator: "indexer:drunkenslug"},
		}
		if !reflect.DeepEqual(f.Values, want) {
			t.Errorf("values = %+v, want %+v", f.Values, want)
		}
	})

	t.Run("a result with sources from two indexers counts for both", func(t *testing.T) {
		r := Result{Sources: []Source{facetSrc("i1", "Alpha"), facetSrc("i2", "Beta")}}
		f := facetFind(t, Facets([]Result{r}, facetNow), FacetIndexer)
		want := []FacetValue{
			{Value: "Alpha", Count: 1, Operator: "indexer:alpha"},
			{Value: "Beta", Count: 1, Operator: "indexer:beta"},
		}
		if !reflect.DeepEqual(f.Values, want) {
			t.Errorf("values = %+v, want %+v", f.Values, want)
		}
	})

	t.Run("operator keeps plus signs (opnorm)", func(t *testing.T) {
		r := Result{Sources: []Source{facetSrc("i1", "Geek+ (EU)")}}
		f := facetFind(t, Facets([]Result{r}, facetNow), FacetIndexer)
		want := []FacetValue{{Value: "Geek+ (EU)", Count: 1, Operator: "indexer:geek+eu"}}
		if !reflect.DeepEqual(f.Values, want) {
			t.Errorf("values = %+v, want %+v", f.Values, want)
		}
	})

	t.Run("operator falls back to the id when opnorm of the name is empty", func(t *testing.T) {
		r := Result{Sources: []Source{facetSrc("idx-42", "***")}}
		f := facetFind(t, Facets([]Result{r}, facetNow), FacetIndexer)
		want := []FacetValue{{Value: "***", Count: 1, Operator: "indexer:idx-42"}}
		if !reflect.DeepEqual(f.Values, want) {
			t.Errorf("values = %+v, want %+v", f.Values, want)
		}
	})

	t.Run("result without sources adds nothing", func(t *testing.T) {
		got := Facets([]Result{{Info: ReleaseInfo{Resolution: "720p"}}}, facetNow)
		if facetHas(got, FacetIndexer) {
			t.Errorf("indexer facet present without sources")
		}
	})
}

// facetSet puts value into the info field of key.
func facetSet(key FacetKey, value string) Result {
	r := facetRes(ReleaseInfo{})
	switch key {
	case FacetResolution:
		r.Info.Resolution = value
	case FacetSource:
		r.Info.Source = value
	case FacetCodec:
		r.Info.Codec = value
	case FacetHDR:
		r.Info.HDR = []string{value}
	case FacetAudio:
		r.Info.Audio = []string{value}
	case FacetGroup:
		r.Info.Group = value
	case FacetCategory:
		r.SuggestedCategory = value
	}
	return r
}

func TestFacetsOperators(t *testing.T) {
	// search-syntax.md "Operators": the first accepted spelling is the
	// canonical operator spelling; search.md Facets "Details" lists them.
	tests := []struct {
		key   FacetKey
		value string
		op    string
	}{
		{FacetResolution, "480p", "res:480p"},
		{FacetResolution, "576p", "res:576p"},
		{FacetResolution, "720p", "res:720p"},
		{FacetResolution, "1080p", "res:1080p"},
		{FacetResolution, "2160p", "res:2160p"},

		{FacetSource, "Remux", "source:remux"},
		{FacetSource, "BluRay", "source:bluray"},
		{FacetSource, "WEB-DL", "source:web-dl"},
		{FacetSource, "WEBRip", "source:webrip"},
		{FacetSource, "HDTV", "source:hdtv"},
		{FacetSource, "DVDRip", "source:dvdrip"},
		{FacetSource, "DVD", "source:dvd"},

		{FacetCodec, "H.264", "codec:h264"},
		{FacetCodec, "H.265", "codec:h265"},
		{FacetCodec, "AV1", "codec:av1"},
		{FacetCodec, "XviD", "codec:xvid"},
		{FacetCodec, "MPEG-2", "codec:mpeg2"},
		{FacetCodec, "VC-1", "codec:vc1"},

		{FacetHDR, "DV", "hdr:dv"},
		{FacetHDR, "HDR10+", "hdr:hdr10+"},
		{FacetHDR, "HDR10", "hdr:hdr10"},
		{FacetHDR, "HDR", "hdr:hdr"},
		{FacetHDR, "HLG", "hdr:hlg"},

		{FacetAudio, "AAC", "audio:aac"},
		{FacetAudio, "AC3", "audio:ac3"},
		{FacetAudio, "EAC3", "audio:eac3"},
		{FacetAudio, "DTS", "audio:dts"},
		// The display value "DTS-HD MA" has the canonical spelling dts-hd.
		{FacetAudio, "DTS-HD MA", "audio:dts-hd"},
		{FacetAudio, "DTS:X", "audio:dtsx"},
		{FacetAudio, "TrueHD", "audio:truehd"},
		{FacetAudio, "Atmos", "audio:atmos"},
		{FacetAudio, "FLAC", "audio:flac"},
		{FacetAudio, "Opus", "audio:opus"},
		{FacetAudio, "MP3", "audio:mp3"},

		// search.md Facets "Details": a display value that is not in the tables
		// uses opnorm(value).
		{FacetResolution, "8K", "res:8k"},
		{FacetSource, "Foo Bar", "source:foobar"},
		{FacetCodec, "VP9", "codec:vp9"},
		{FacetHDR, "HDR10 Plus", "hdr:hdr10plus"},
		{FacetHDR, "HDR+", "hdr:hdr+"},
		{FacetAudio, "DD+", "audio:dd+"},

		// search.md Facets table: cat:<opnorm(name)>.
		{FacetCategory, "Movies UHD", "cat:moviesuhd"},
		{FacetCategory, "TV", "cat:tv"},
		{FacetCategory, "Anime & Manga", "cat:animemanga"},
		{FacetCategory, "Movies", "cat:movies"},

		// Group: raw when only letters, digits and underscore; else opnorm.
		{FacetGroup, "NTb", "group:NTb"},
		{FacetGroup, "SPARKS", "group:SPARKS"},
		{FacetGroup, "Team_42", "group:Team_42"},
		{FacetGroup, "Some Group", "group:somegroup"},
		{FacetGroup, `Some"Group`, "group:somegroup"},
		{FacetGroup, "Gr-oup", "group:group"},
		{FacetGroup, "Tab\tGroup", "group:tabgroup"},
	}
	for _, tt := range tests {
		t.Run(string(tt.key)+"/"+tt.value, func(t *testing.T) {
			f := facetFind(t, Facets([]Result{facetSet(tt.key, tt.value)}, facetNow), tt.key)
			want := []FacetValue{{Value: tt.value, Count: 1, Operator: tt.op}}
			if !reflect.DeepEqual(f.Values, want) {
				t.Errorf("values = %+v, want %+v", f.Values, want)
			}
		})
	}
}

func TestFacetsSize(t *testing.T) {
	buckets := map[string]FacetValue{
		"under": {Value: "Under 1 GB", Count: 1, Operator: "size:<1gb"},
		"1to5":  {Value: "1 to 5 GB", Count: 1, Operator: "size:1gb-5gb"},
		"5to20": {Value: "5 to 20 GB", Count: 1, Operator: "size:5gb-20gb"},
		"over":  {Value: "Over 20 GB", Count: 1, Operator: "size:>20gb"},
	}
	tests := []struct {
		name   string
		size   int64
		bucket string // "" for none
	}{
		{"1 byte is under 1 GB", 1, "under"},
		{"1 GiB - 1 is under 1 GB", facetGiB - 1, "under"},
		{"1 GiB is in 1 to 5 GB", facetGiB, "1to5"},
		{"5 GiB - 1 is in 1 to 5 GB", 5*facetGiB - 1, "1to5"},
		{"5 GiB is in 5 to 20 GB", 5 * facetGiB, "5to20"},
		{"20 GiB - 1 is in 5 to 20 GB", 20*facetGiB - 1, "5to20"},
		{"20 GiB is over 20 GB", 20 * facetGiB, "over"},
		{"1 TiB is over 20 GB", 1 << 40, "over"},
		// search.md Facets "Details": size 0 (unknown) is in no bucket.
		{"size 0 is in no bucket", 0, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := facetRes(ReleaseInfo{})
			r.Size = tt.size
			got := Facets([]Result{r}, facetNow)
			if tt.bucket == "" {
				if facetHas(got, FacetSize) {
					t.Errorf("size facet present for size %d: %+v", tt.size, facetFind(t, got, FacetSize))
				}
				return
			}
			f := facetFind(t, got, FacetSize)
			if want := []FacetValue{buckets[tt.bucket]}; !reflect.DeepEqual(f.Values, want) {
				t.Errorf("values = %+v, want %+v", f.Values, want)
			}
		})
	}

	t.Run("bucket order is kept and empty buckets are omitted", func(t *testing.T) {
		sizes := []int64{25 * facetGiB, 100, 200, 300, 30 * facetGiB, 0}
		var results []Result
		for _, s := range sizes {
			r := facetRes(ReleaseInfo{})
			r.Size = s
			results = append(results, r)
		}
		f := facetFind(t, Facets(results, facetNow), FacetSize)
		want := []FacetValue{
			{Value: "Under 1 GB", Count: 3, Operator: "size:<1gb"},
			{Value: "Over 20 GB", Count: 2, Operator: "size:>20gb"},
		}
		if !reflect.DeepEqual(f.Values, want) {
			t.Errorf("values = %+v, want %+v", f.Values, want)
		}
	})

	t.Run("all buckets in bucket order even when counts differ", func(t *testing.T) {
		sizes := []int64{30 * facetGiB, 30 * facetGiB, 30 * facetGiB, 10 * facetGiB, 10 * facetGiB, 2 * facetGiB, 100}
		var results []Result
		for _, s := range sizes {
			r := facetRes(ReleaseInfo{})
			r.Size = s
			results = append(results, r)
		}
		f := facetFind(t, Facets(results, facetNow), FacetSize)
		want := []FacetValue{
			{Value: "Under 1 GB", Count: 1, Operator: "size:<1gb"},
			{Value: "1 to 5 GB", Count: 1, Operator: "size:1gb-5gb"},
			{Value: "5 to 20 GB", Count: 2, Operator: "size:5gb-20gb"},
			{Value: "Over 20 GB", Count: 3, Operator: "size:>20gb"},
		}
		if !reflect.DeepEqual(f.Values, want) {
			t.Errorf("values = %+v, want %+v", f.Values, want)
		}
	})
}

func TestFacetsAge(t *testing.T) {
	const (
		h24 = "Last 24 hours"
		wk  = "Last week"
		mo  = "Last month"
		old = "Older"
	)
	ops := map[string]string{
		h24: "age:<1d",
		wk:  "age:<7d",
		mo:  "age:<30d",
		old: "age:>30d",
	}
	day := 24 * time.Hour
	var zeroTime time.Time
	tests := []struct {
		name string
		at   time.Time
		want []string // bucket values, in bucket order; empty means no age facet
	}{
		{"1 hour old is in the three Last buckets", facetNow.Add(-time.Hour), []string{h24, wk, mo}},
		{"just now is in the three Last buckets", facetNow, []string{h24, wk, mo}},
		{"24 hours minus 1 second is Last 24 hours", facetNow.Add(-day + time.Second), []string{h24, wk, mo}},
		// search.md Facets: age < 1 d, so exactly 24 h is not in the first bucket.
		{"exactly 24 hours is not Last 24 hours", facetNow.Add(-day), []string{wk, mo}},
		{"3 days old", facetNow.Add(-3 * day), []string{wk, mo}},
		{"7 days minus 1 second is Last week", facetNow.Add(-7*day + time.Second), []string{wk, mo}},
		{"exactly 7 days is not Last week", facetNow.Add(-7 * day), []string{mo}},
		{"29 days old", facetNow.Add(-29 * day), []string{mo}},
		{"30 days minus 1 second is Last month", facetNow.Add(-30*day + time.Second), []string{mo}},
		// search.md Facets: the last bucket is >= 30 d.
		{"exactly 30 days is Older", facetNow.Add(-30 * day), []string{old}},
		{"100 days old is Older", facetNow.Add(-100 * day), []string{old}},
		// search.md Facets "Details": unknown date in no bucket; future clamped to 0.
		{"zero date is in no bucket", zeroTime, nil},
		{"a date in the future is in all three Last buckets", facetNow.Add(5 * day), []string{h24, wk, mo}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := facetRes(ReleaseInfo{})
			r.PublishedAt = tt.at
			got := Facets([]Result{r}, facetNow)
			if len(tt.want) == 0 {
				if facetHas(got, FacetAge) {
					t.Errorf("age facet present for %v: %+v", tt.at, facetFind(t, got, FacetAge))
				}
				return
			}
			f := facetFind(t, got, FacetAge)
			var want []FacetValue
			for _, v := range tt.want {
				want = append(want, FacetValue{Value: v, Count: 1, Operator: ops[v]})
			}
			if !reflect.DeepEqual(f.Values, want) {
				t.Errorf("values = %+v, want %+v", f.Values, want)
			}
		})
	}

	t.Run("buckets are cumulative across results and keep bucket order", func(t *testing.T) {
		ages := []time.Duration{time.Hour, 3 * day, 10 * day, 40 * day, 50 * day}
		var results []Result
		for _, a := range ages {
			r := facetRes(ReleaseInfo{})
			r.PublishedAt = facetNow.Add(-a)
			results = append(results, r)
		}
		f := facetFind(t, Facets(results, facetNow), FacetAge)
		want := []FacetValue{
			{Value: h24, Count: 1, Operator: "age:<1d"},
			{Value: wk, Count: 2, Operator: "age:<7d"},
			{Value: mo, Count: 3, Operator: "age:<30d"},
			{Value: old, Count: 2, Operator: "age:>30d"},
		}
		if !reflect.DeepEqual(f.Values, want) {
			t.Errorf("values = %+v, want %+v", f.Values, want)
		}
	})

	t.Run("empty buckets are omitted", func(t *testing.T) {
		var results []Result
		for _, a := range []time.Duration{10 * day, 90 * day} {
			r := facetRes(ReleaseInfo{})
			r.PublishedAt = facetNow.Add(-a)
			results = append(results, r)
		}
		f := facetFind(t, Facets(results, facetNow), FacetAge)
		want := []FacetValue{
			{Value: mo, Count: 1, Operator: "age:<30d"},
			{Value: old, Count: 1, Operator: "age:>30d"},
		}
		if !reflect.DeepEqual(f.Values, want) {
			t.Errorf("values = %+v, want %+v", f.Values, want)
		}
	})

	t.Run("the age is measured at the now argument", func(t *testing.T) {
		r := facetRes(ReleaseInfo{})
		r.PublishedAt = facetNow
		f := facetFind(t, Facets([]Result{r}, facetNow.Add(40*day)), FacetAge)
		want := []FacetValue{{Value: old, Count: 1, Operator: "age:>30d"}}
		if !reflect.DeepEqual(f.Values, want) {
			t.Errorf("values = %+v, want %+v", f.Values, want)
		}
	})
}
