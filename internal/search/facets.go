package search

import (
	"sort"
	"strings"
	"time"
	"unicode"
)

const facetBytesGiB = int64(1) << 30

// Facets counts the values of results (docs/search.md, "Facets"). results
// are all results of the snapshot before the local filter of q; each facet
// counts those that pass q without that facet's own positive values
// (disjunctive faceting). The age buckets are measured at now. Facets
// without values are left out.
func Facets(q Query, results []Result, now time.Time) []Facet {
	type counted struct {
		value, operator string
		count           int
	}
	// byText counts values by exact text; the operator comes with the first one.
	type counter struct {
		order  []string
		values map[string]*counted
	}
	newCounter := func() *counter { return &counter{values: map[string]*counted{}} }
	add := func(c *counter, value, operator string) {
		if v, ok := c.values[value]; ok {
			v.count++
			return
		}
		c.order = append(c.order, value)
		c.values[value] = &counted{value: value, operator: operator, count: 1}
	}

	cat, res, src, codec := newCounter(), newCounter(), newCounter(), newCounter()
	hdr, audio, group, idx := newCounter(), newCounter(), newCounter(), newCounter()
	var sizes [4]int
	var ages [4]int

	// Disjunctive counting (docs/search.md, "Facets"): each facet counts the
	// results that pass q without that facet's own positive values.
	qCat, qRes, qSrc, qCodec, qHDR, qAudio, qGroup, qSize, qAge := q, q, q, q, q, q, q, q, q
	qCat.Categories = nil
	qRes.Resolution.Include = nil
	qSrc.Source.Include = nil
	qCodec.Codec.Include = nil
	qHDR.HDR.Include = nil
	qAudio.Audio.Include = nil
	qGroup.Group.Include = nil
	qSize.Size = Range{}
	qAge.Age = Range{}

	for _, r := range results {
		if r.SuggestedCategory != "" && Match(qCat, r, now) {
			if n := facetOpnorm(r.SuggestedCategory); n != "" {
				add(cat, r.SuggestedCategory, "cat:"+n)
			}
		}
		if Match(qRes, r, now) {
			facetAdd(res, add, FacetResolution, r.Info.Resolution)
		}
		if Match(qSrc, r, now) {
			facetAdd(src, add, FacetSource, r.Info.Source)
		}
		if Match(qCodec, r, now) {
			facetAdd(codec, add, FacetCodec, r.Info.Codec)
		}
		if Match(qHDR, r, now) {
			for _, v := range r.Info.HDR {
				facetAdd(hdr, add, FacetHDR, v)
			}
		}
		if Match(qAudio, r, now) {
			for _, v := range r.Info.Audio {
				facetAdd(audio, add, FacetAudio, v)
			}
		}
		if g := r.Info.Group; g != "" && Match(qGroup, r, now) {
			op := g
			if !facetPlain(g) {
				op = facetOpnorm(g)
			}
			if op != "" {
				add(group, g, "group:"+op)
			}
		}
		// indexer: only searched indexers return results, so q stays as is.
		if Match(q, r, now) {
			seen := map[string]bool{}
			for _, s := range r.Sources {
				if seen[s.IndexerID] {
					continue
				}
				seen[s.IndexerID] = true
				op := facetOpnorm(s.IndexerName)
				if op == "" {
					op = s.IndexerID
				}
				add(idx, s.IndexerName, "indexer:"+op)
			}
		}
		if Match(qSize, r, now) {
			facetCountSize(&sizes, r.Size)
		}
		if Match(qAge, r, now) {
			facetCountAge(&ages, now, r.PublishedAt)
		}
	}

	var out []Facet
	push := func(key FacetKey, label string, c *counter) {
		if len(c.order) == 0 {
			return
		}
		vals := make([]FacetValue, 0, len(c.order))
		for _, k := range c.order {
			v := c.values[k]
			vals = append(vals, FacetValue{Value: v.value, Count: v.count, Operator: v.operator})
		}
		sort.SliceStable(vals, func(i, j int) bool {
			a, b := vals[i], vals[j]
			if a.Count != b.Count {
				return a.Count > b.Count
			}
			if a.Value != b.Value {
				return a.Value < b.Value
			}
			return a.Operator < b.Operator
		})
		out = append(out, Facet{Key: key, Label: label, Values: vals})
	}
	pushBuckets := func(key FacetKey, label string, names, ops [4]string, counts [4]int) {
		var vals []FacetValue
		for i, n := range counts {
			if n > 0 {
				vals = append(vals, FacetValue{Value: names[i], Count: n, Operator: ops[i]})
			}
		}
		if len(vals) > 0 {
			out = append(out, Facet{Key: key, Label: label, Values: vals})
		}
	}

	push(FacetCategory, "Category", cat)
	push(FacetResolution, "Resolution", res)
	push(FacetSource, "Source", src)
	push(FacetCodec, "Codec", codec)
	push(FacetHDR, "HDR", hdr)
	push(FacetAudio, "Audio", audio)
	push(FacetGroup, "Group", group)
	push(FacetIndexer, "Indexer", idx)
	pushBuckets(FacetSize, "Size",
		[4]string{"Under 1 GB", "1 to 5 GB", "5 to 20 GB", "Over 20 GB"},
		[4]string{"size:<1gb", "size:1gb-5gb", "size:5gb-20gb", "size:>20gb"}, sizes)
	pushBuckets(FacetAge, "Age",
		[4]string{"Last 24 hours", "Last week", "Last month", "Older"},
		[4]string{"age:<1d", "age:<7d", "age:<30d", "age:>30d"}, ages)
	return out
}

// facetCountSize counts size in its size bucket. Unknown sizes are not counted.
func facetCountSize(sizes *[4]int, size int64) {
	switch {
	case size <= 0:
	case size < facetBytesGiB:
		sizes[0]++
	case size < 5*facetBytesGiB:
		sizes[1]++
	case size < 20*facetBytesGiB:
		sizes[2]++
	default:
		sizes[3]++
	}
}

// facetCountAge counts published in every age bucket it falls into,
// measured at now. Unknown dates are not counted.
func facetCountAge(ages *[4]int, now, published time.Time) {
	if published.IsZero() {
		return
	}
	age := max(0, now.Sub(published))
	day := 24 * time.Hour
	if age < day {
		ages[0]++
	}
	if age < 7*day {
		ages[1]++
	}
	if age < 30*day {
		ages[2]++
	}
	if age >= 30*day {
		ages[3]++
	}
}

// facetAdd counts a display value of a release-info facet.
func facetAdd[C any](c C, add func(C, string, string), key FacetKey, value string) {
	if value == "" {
		return
	}
	spelling := facetSpelling(key, value)
	if spelling == "" {
		return
	}
	add(c, value, facetOperatorName(key)+":"+spelling)
}

func facetOperatorName(key FacetKey) string {
	if key == FacetResolution {
		return "res"
	}
	return string(key)
}

// facetSpelling returns the canonical operator spelling of a display
// value. Values the parser does not produce fall back to facetOpnorm.
func facetSpelling(key FacetKey, value string) string {
	switch key {
	case FacetSource:
		if strings.EqualFold(value, "WEB-DL") {
			return "web-dl"
		}
	case FacetAudio:
		switch strings.ToLower(value) {
		case "dts-hd ma", "dts-hd":
			return "dts-hd"
		}
	}
	return facetOpnorm(value)
}

// facetPlain reports whether s consists only of letters, digits and "_".
func facetPlain(s string) bool {
	for _, r := range s {
		if r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

// facetOpnorm lowercases s and keeps only letters, digits and "+".
func facetOpnorm(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if r == '+' || unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}
