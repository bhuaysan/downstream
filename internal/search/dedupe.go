package search

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"
	"unicode"
)

// Dedupe merges hits of the same release (docs/search.md, "Dedupe"):
// equal normalized title and a size within 1 % of the cluster's first
// hit. hits are in arrival order. The results keep that order of first
// appearance; Info, SuggestedCategory, the library flags and Score are
// left for the caller.
func Dedupe(hits []Hit) []Result {
	type cluster struct {
		key    string
		anchor Hit
		hits   []Hit
	}
	type guidKey struct{ indexerID, guid string }

	seen := make(map[guidKey]bool)
	var clusters []*cluster
	byKey := make(map[string][]*cluster)

	for _, h := range hits {
		if h.Item.GUID != "" {
			k := guidKey{h.IndexerID, h.Item.GUID}
			if seen[k] {
				continue
			}
			seen[k] = true
		}
		key := NormalizeTitle(h.Item.Title)
		var target *cluster
		for _, c := range byKey[key] {
			if dedupeSizeClose(c.anchor.Item.Size, h.Item.Size) {
				target = c
				break
			}
		}
		if target == nil {
			target = &cluster{key: key, anchor: h}
			byKey[key] = append(byKey[key], target)
			clusters = append(clusters, target)
		}
		target.hits = append(target.hits, h)
	}

	if len(clusters) == 0 {
		return nil
	}
	results := make([]Result, 0, len(clusters))
	for _, c := range clusters {
		r := Result{
			ID:      dedupeID(c.key, c.anchor),
			Title:   c.anchor.Item.Title,
			Size:    c.anchor.Item.Size,
			Sources: c.hits,
		}
		catSet := make(map[int]bool)
		for _, h := range c.hits {
			if t := h.Item.PostedAt; !t.IsZero() && (r.PublishedAt.IsZero() || t.Before(r.PublishedAt)) {
				r.PublishedAt = t
			}
			for _, id := range h.Item.Categories {
				catSet[id] = true
			}
		}
		if len(catSet) > 0 {
			r.Categories = make([]int, 0, len(catSet))
			for id := range catSet {
				r.Categories = append(r.Categories, id)
			}
			sort.Ints(r.Categories)
		}
		results = append(results, r)
	}
	return results
}

// dedupeSizeClose reports whether b is within 1 % of the anchor size a.
func dedupeSizeClose(a, b int64) bool {
	d := a - b
	if d < 0 {
		d = -d
	}
	return d <= a/100
}

func dedupeID(key string, anchor Hit) string {
	guid := anchor.Item.GUID
	if guid == "" {
		guid = anchor.Item.NZBURL
	}
	sum := sha256.Sum256([]byte(key + "\x00" + anchor.IndexerID + "\x00" + guid))
	return "r-" + hex.EncodeToString(sum[:])[:16]
}

// NormalizeTitle returns the dedupe key of a release name: lowercase, a
// trailing bracketed tag and ".nzb" removed, every run of characters that
// are not letters or digits replaced by one space, trimmed. The library
// flags compare job names with the same function.
func NormalizeTitle(title string) string {
	s := strings.TrimSpace(title)
	for {
		switch {
		case len(s) >= 4 && strings.EqualFold(s[len(s)-4:], ".nzb"):
			s = strings.TrimSpace(s[:len(s)-4])
		case strings.HasSuffix(s, "]"):
			i := strings.LastIndex(s, "[")
			if i < 0 {
				return dedupeCollapse(s)
			}
			s = strings.TrimSpace(s[:i])
		default:
			return dedupeCollapse(s)
		}
	}
}

func dedupeCollapse(s string) string {
	var b strings.Builder
	space := false
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			space = false
			b.WriteRune(r)
		} else {
			space = true
		}
	}
	return b.String()
}
