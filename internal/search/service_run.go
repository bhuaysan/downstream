package search

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"time"

	"downstream/internal/indexer"
	"downstream/internal/store"
)

// run is one search run (docs/search.md, "Fan-out"). Every field except
// the immutable ones is guarded by Service.mu.
type run struct {
	// Immutable after creation.
	id     string
	raw    string
	sort   Sort
	query  Query
	cats   []EnvCategory
	ctx    context.Context
	cancel context.CancelFunc

	lastUsed time.Time
	// seq orders runs by last use, so that ties of lastUsed (a fixed
	// clock) still have a least recently used run.
	seq      uint64
	revision int64
	indexers []*ixState
	// hits are the items of all indexers, in arrival order.
	hits  []Hit
	names releaseSets
	snap  Snapshot
}

// ixState is one asked indexer in a run.
type ixState struct {
	id       string
	name     string
	state    IndexerState
	errMsg   string
	duration time.Duration
}

// releaseSets are the normalized names of the library.
type releaseSets struct {
	queued    map[string]struct{}
	completed map[string]struct{}
}

func newReleaseSets(n store.ReleaseNames) releaseSets {
	rs := releaseSets{queued: map[string]struct{}{}, completed: map[string]struct{}{}}
	for _, name := range n.Queued {
		rs.queued[NormalizeTitle(name)] = struct{}{}
	}
	for _, name := range n.Completed {
		rs.completed[NormalizeTitle(name)] = struct{}{}
	}
	return rs
}

func (r *run) state(indexerID string) *ixState {
	for _, st := range r.indexers {
		if st.id == indexerID {
			return st
		}
	}
	return nil
}

func (r *run) searching() bool {
	return slices.ContainsFunc(r.indexers, func(st *ixState) bool { return st.state == IndexerSearching })
}

// build computes the snapshot of the run's current state without a
// revision (docs/search.md, "Snapshot build"). It builds fresh slices, so
// snapshots never share mutable state with the run.
func (r *run) build(now time.Time) Snapshot {
	results := Dedupe(r.hits)
	all := make([]Result, 0, len(results))
	visible := make([]Result, 0, len(results))
	for _, res := range results {
		res.Info = ParseRelease(res.Title)
		res.SuggestedCategory = SuggestCategory(res.Categories, r.cats)
		key := NormalizeTitle(res.Title)
		_, res.AlreadyDownloaded = r.names.completed[key]
		_, res.InQueue = r.names.queued[key]
		all = append(all, res)
		if !Match(r.query, res, now) {
			continue
		}
		res.Score = Score(r.query, res, now)
		visible = append(visible, res)
	}
	SortResults(visible, r.sort)

	counts := map[string]int{}
	for _, res := range visible {
		seen := map[string]bool{}
		for _, src := range res.Sources {
			if !seen[src.IndexerID] {
				seen[src.IndexerID] = true
				counts[src.IndexerID]++
			}
		}
	}
	statuses := make([]IndexerStatus, len(r.indexers))
	for i, st := range r.indexers {
		statuses[i] = IndexerStatus{
			IndexerID:   st.id,
			IndexerName: st.name,
			State:       st.state,
			ResultCount: counts[st.id],
			Error:       st.errMsg,
			Duration:    st.duration,
		}
	}
	return Snapshot{
		ID:       r.id,
		Query:    r.raw,
		Sort:     r.sort,
		Running:  r.searching(),
		Indexers: statuses,
		Results:  visible,
		Facets:   Facets(r.query, all, now),
		Problems: slices.Clone(r.query.Problems),
	}
}

// flagsDiffer reports whether two snapshots of one run differ in their
// library flags (or in the result list).
func flagsDiffer(a, b []Result) bool {
	if len(a) != len(b) {
		return true
	}
	for i := range a {
		if a[i].ID != b[i].ID || a[i].AlreadyDownloaded != b[i].AlreadyDownloaded || a[i].InQueue != b[i].InQueue {
			return true
		}
	}
	return false
}

// target is a stored indexer that a search asks.
type target struct {
	ix store.Indexer
}

// storedCaps decodes the stored caps. fresh is true when they are younger
// than CapsMaxAge.
func (t target) storedCaps(now time.Time) (caps indexer.Caps, ok, fresh bool) {
	if len(t.ix.Caps) == 0 || t.ix.CapsFetchedAt.IsZero() {
		return indexer.Caps{}, false, false
	}
	if err := json.Unmarshal(t.ix.Caps, &caps); err != nil {
		return indexer.Caps{}, false, false
	}
	return caps, true, now.Sub(t.ix.CapsFetchedAt) < CapsMaxAge
}

func (t target) client(hc *http.Client) (*indexer.Client, error) {
	c, err := indexer.New(indexer.Config{URL: t.ix.URL, APIKey: t.ix.APIKey, HTTPClient: hc})
	if err != nil {
		return nil, fmt.Errorf("indexer %s: %w", t.ix.ID, err)
	}
	return c, nil
}

// cacheKey identifies a response in the response cache: the indexer, its
// URL and the encoded request, never the API key.
type cacheKey struct {
	indexerID string
	url       string
	request   string
}

func newCacheKey(t target, req indexer.Request) cacheKey {
	return cacheKey{indexerID: t.ix.ID, url: t.ix.URL, request: fmt.Sprintf("%+v", req)}
}

type cacheEntry struct {
	items []indexer.Item
	at    time.Time
}

// makeHits turns items into hits of t. CategoryName is the name of the
// item's most specific category known to caps (a subcategory before its
// parent), else the first id as text, else "".
func makeHits(t target, caps indexer.Caps, hasCaps bool, items []indexer.Item) []Hit {
	hits := make([]Hit, len(items))
	for i, it := range items {
		hits[i] = Hit{IndexerID: t.ix.ID, IndexerName: t.ix.Name, CategoryName: categoryName(caps, hasCaps, it.Categories), Item: it}
	}
	return hits
}

func categoryName(caps indexer.Caps, hasCaps bool, ids []int) string {
	if len(ids) == 0 {
		return ""
	}
	if hasCaps {
		sorted := slices.Clone(ids)
		slices.SortStableFunc(sorted, func(a, b int) int {
			aParent, bParent := a%1000 == 0, b%1000 == 0
			if aParent != bParent {
				if aParent {
					return 1
				}
				return -1
			}
			return a - b
		})
		for _, id := range sorted {
			if name := caps.CategoryName(id); name != "" {
				return name
			}
		}
	}
	return strconv.Itoa(ids[0])
}
