package store

import (
	"context"
	"time"
)

// RecentSearchLimit is how many searches AddRecentSearch keeps.
const RecentSearchLimit = 10

// RecentSearch is one entry of the search history.
type RecentSearch struct {
	Query string
	At    time.Time
}

// AddRecentSearch records query at time at. A query that is already in
// the history moves to the top with the new time. Only the
// RecentSearchLimit newest entries are kept.
func (s *Store) AddRecentSearch(ctx context.Context, query string, at time.Time) error {
	_, _, _ = ctx, query, at
	return errNotImplemented
}

// RecentSearches returns the search history, newest first.
func (s *Store) RecentSearches(ctx context.Context) ([]RecentSearch, error) {
	_ = ctx
	return nil, errNotImplemented
}

// ReleaseNames are the job names search compares results with
// (docs/search.md, "Library flags").
type ReleaseNames struct {
	// Queued are the names of jobs still in the queue.
	Queued []string
	// Completed are the names of history entries with status completed.
	Completed []string
}

// ReleaseNames returns the names of queued jobs and completed history
// entries, in no particular order.
func (s *Store) ReleaseNames(ctx context.Context) (ReleaseNames, error) {
	_ = ctx
	return ReleaseNames{}, errNotImplemented
}
