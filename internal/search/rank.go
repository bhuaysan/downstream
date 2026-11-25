package search

import (
	"math"
	"sort"
	"time"
)

// Score returns the relevance of r for q at time now, 0 to 1
// (docs/search.md, "Ranking and sorting"). r must have Info set.
func Score(q Query, r Result, now time.Time) float64 {
	qWords := 0
	for _, t := range q.Include {
		qWords += len(t.Tokens)
	}
	tWords := len(r.Info.TitleWords)
	title := 1.0
	if qWords > 0 && tWords > 0 {
		title = float64(qWords) / float64(max(qWords, tWords))
	}

	grabs := math.Min(1, math.Log10(1+float64(rankGrabs(r)))/3)

	complete := float64(min(3, len(r.Sources))) / 3
	for _, s := range r.Sources {
		if s.Item.Password {
			complete *= 0.5
			break
		}
	}

	fresh := 0.0
	if !r.PublishedAt.IsZero() {
		days := math.Max(0, now.Sub(r.PublishedAt).Hours()/24)
		fresh = 1 / (1 + days/30)
	}

	return 0.50*title + 0.20*grabs + 0.15*complete + 0.15*fresh
}

// rankGrabs sums the known grabs of the sources.
func rankGrabs(r Result) int64 {
	var sum int64
	for _, s := range r.Sources {
		if s.Item.Grabs >= 0 {
			sum += int64(s.Item.Grabs)
		}
	}
	return sum
}

// SortResults sorts results in place by s, with the ties of
// docs/search.md. Score must be set on every result.
func SortResults(results []Result, s Sort) {
	sort.SliceStable(results, func(i, j int) bool {
		a, b := results[i], results[j]
		switch s {
		case SortAge:
			if !a.PublishedAt.Equal(b.PublishedAt) {
				return a.PublishedAt.After(b.PublishedAt)
			}
		case SortSize:
			if a.Size != b.Size {
				return a.Size > b.Size
			}
		case SortGrabs:
			if ga, gb := rankGrabs(a), rankGrabs(b); ga != gb {
				return ga > gb
			}
		}
		if a.Score != b.Score {
			return a.Score > b.Score
		}
		if !a.PublishedAt.Equal(b.PublishedAt) {
			return a.PublishedAt.After(b.PublishedAt)
		}
		return a.ID < b.ID
	})
}

// OrderSources returns the sources in the order a grab tries them: not
// passworded first, then grabs descending (unknown last), then post date
// descending, then indexer name. It does not modify sources.
func OrderSources(sources []Source) []Source {
	if len(sources) == 0 {
		return nil
	}
	out := make([]Source, len(sources))
	copy(out, sources)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Item.Password != b.Item.Password {
			return !a.Item.Password
		}
		ak, bk := a.Item.Grabs >= 0, b.Item.Grabs >= 0
		if ak != bk {
			return ak
		}
		if ak && a.Item.Grabs != b.Item.Grabs {
			return a.Item.Grabs > b.Item.Grabs
		}
		if !a.Item.PostedAt.Equal(b.Item.PostedAt) {
			return a.Item.PostedAt.After(b.Item.PostedAt)
		}
		return a.IndexerName < b.IndexerName
	})
	return out
}
