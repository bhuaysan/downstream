package search

import (
	"time"

	"downstream/internal/indexer"
)

// Sort is a result order (docs/api.md, Search).
type Sort string

// Sort orders.
const (
	SortRelevance Sort = "relevance"
	SortAge       Sort = "age"
	SortSize      Sort = "size"
	SortGrabs     Sort = "grabs"
)

// Problem is a part of the query the parser could not use. Start and End
// are offsets into the query in UTF-16 code units, End exclusive.
type Problem struct {
	Start   int
	End     int
	Message string
}

// ReleaseInfo is what ParseRelease reads from a release name. Values are
// the canonical display values of docs/search-syntax.md ("1080p",
// "WEB-DL", "H.265", "DV", "EAC3").
type ReleaseInfo struct {
	Resolution string
	Source     string
	Codec      string
	// HDR and Audio hold every value found, in name order, without
	// duplicates.
	HDR   []string
	Audio []string
	Group string
	// Season and Episode are -1 when not found. A season pack has a
	// season and Episode -1.
	Season  int
	Episode int
	// Year is 0 when not found.
	Year int
	// TitleWords are the normalized tokens before the first marker
	// (season/episode, year, resolution, source); all tokens when there
	// is no marker. Ranking uses them.
	TitleWords []string
}

// Hit is one item from one indexer, the input of Dedupe.
type Hit struct {
	IndexerID   string
	IndexerName string
	// CategoryName is the display name of the item's most specific
	// category from the indexer's caps ("TV > HD"), else the id as text,
	// else "".
	CategoryName string
	Item         indexer.Item
}

// Source is one indexer's copy of a merged result.
type Source = Hit

// Result is one release after dedupe, with every source that has it.
type Result struct {
	// ID is stable across the snapshots of one run (docs/search.md,
	// "Dedupe").
	ID    string
	Title string
	Size  int64
	// PublishedAt is the earliest post date of the sources.
	PublishedAt time.Time
	// Sources are the merged hits in arrival order.
	Sources []Source
	// Categories is the union of the sources' Newznab category ids.
	Categories []int
	Info       ReleaseInfo
	// SuggestedCategory is a Downstream category name.
	SuggestedCategory string
	AlreadyDownloaded bool
	InQueue           bool
	// Score is the relevance from Score, 0 to 1.
	Score float64
}

// IndexerState is the state of one indexer in a search.
type IndexerState string

// Indexer states (docs/api.md, Search).
const (
	IndexerSearching IndexerState = "searching"
	IndexerDone      IndexerState = "done"
	IndexerFailed    IndexerState = "failed"
	IndexerTimeout   IndexerState = "timeout"
)

// IndexerStatus is one indexer's part of a search.
type IndexerStatus struct {
	IndexerID   string
	IndexerName string
	State       IndexerState
	// ResultCount counts the visible results with a source from this
	// indexer.
	ResultCount int
	// Error is the plain message for failed and timeout, else "".
	Error string
	// Duration is the time the indexer took; 0 while searching.
	Duration time.Duration
}

// FacetKey names a facet (docs/api.md, Facet.key).
type FacetKey string

// Facet keys, in the order Facets returns them.
const (
	FacetCategory   FacetKey = "category"
	FacetResolution FacetKey = "resolution"
	FacetSource     FacetKey = "source"
	FacetCodec      FacetKey = "codec"
	FacetHDR        FacetKey = "hdr"
	FacetAudio      FacetKey = "audio"
	FacetGroup      FacetKey = "group"
	FacetIndexer    FacetKey = "indexer"
	FacetSize       FacetKey = "size"
	FacetAge        FacetKey = "age"
)

// Facet is one facet with its values.
type Facet struct {
	Key    FacetKey
	Label  string
	Values []FacetValue
}

// FacetValue is one facet value. Operator is the query text that
// selecting it adds ("res:1080p").
type FacetValue struct {
	Value    string
	Count    int
	Operator string
}

// Snapshot is the full state of a search run (docs/api.md,
// SearchSnapshot).
type Snapshot struct {
	ID    string
	Query string
	Sort  Sort
	// Running is true while at least one indexer is searching.
	Running bool
	// Revision grows with every change of the run.
	Revision int64
	Indexers []IndexerStatus
	Results  []Result
	Facets   []Facet
	Problems []Problem
}
