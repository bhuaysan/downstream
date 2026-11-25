// Package search runs a query across all enabled indexers: it parses the
// query language (docs/search-syntax.md), maps the query to Newznab
// requests by each indexer's caps, filters the rest locally, merges
// duplicate releases, ranks them and computes facets. The design is in
// docs/search.md.
//
// The package imports internal/indexer and internal/store, never engine
// or api. A grab returns the NZB bytes; the caller queues them.
//
// # Files and owners
//
// The files are split so that parallel sessions do not share one:
// query.go (Parse), release.go (ParseRelease), plan.go (Plan,
// SuggestCategory), filter.go (Match), dedupe.go (Dedupe), rank.go
// (Score, SortResults, OrderSources), facets.go (Facets), service.go and
// errors.go (Service, plain messages). types.go holds the shared types; a
// change to it is a contract change.
package search

import "errors"

// errNotImplemented marks the API stubs of the test-first phase
// (docs/claude-workflow.md). The implementation removes it.
var errNotImplemented = errors.New("search: not implemented")

// Sentinel errors.
var (
	// ErrNotFound means the search run (or the result of a grab) expired
	// or never existed, or the indexer of a retry was not part of the run.
	ErrNotFound = errors.New("search: not found")
	// ErrNotRunning means Service.Run has not started or has returned.
	ErrNotRunning = errors.New("search: not running")
	// ErrNoIndexers means no indexer is enabled.
	ErrNoIndexers = errors.New("search: no enabled indexer")
	// ErrGrabFailed means every source of a grab failed. The error's text
	// is the plain message of the last failure (API: 502).
	ErrGrabFailed = errors.New("search: grab failed")
	// ErrCannotSearch means an indexer cannot run the query at all (an
	// IMDb id without words, and no imdbid support). Returned by Plan.
	ErrCannotSearch = errors.New("search: indexer cannot run this query")
)
