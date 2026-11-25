package store

import (
	"context"
	"database/sql"
	"fmt"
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
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO search_history (query, at) VALUES (?, ?)
			 ON CONFLICT(query) DO UPDATE SET at = excluded.at`,
			query, formatTime(at))
		if err != nil {
			return fmt.Errorf("upsert: %w", err)
		}
		// timeLayout is fixed-width, so ordering by the string orders by time.
		_, err = tx.ExecContext(ctx,
			`DELETE FROM search_history WHERE query NOT IN
			 (SELECT query FROM search_history ORDER BY at DESC, query LIMIT ?)`,
			RecentSearchLimit)
		if err != nil {
			return fmt.Errorf("trim: %w", err)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("add recent search: %w", err)
	}
	return nil
}

// RecentSearches returns the search history, newest first.
func (s *Store) RecentSearches(ctx context.Context) ([]RecentSearch, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT query, at FROM search_history ORDER BY at DESC, query")
	if err != nil {
		return nil, fmt.Errorf("list recent searches: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []RecentSearch
	for rows.Next() {
		var rs RecentSearch
		var at sql.NullString
		if err := rows.Scan(&rs.Query, &at); err != nil {
			return nil, fmt.Errorf("list recent searches: %w", err)
		}
		if rs.At, err = parseTime(at); err != nil {
			return nil, fmt.Errorf("list recent searches: %w", err)
		}
		out = append(out, rs)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list recent searches: %w", err)
	}
	return out, nil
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
	queued, err := s.names(ctx, "SELECT name FROM jobs WHERE position IS NOT NULL")
	if err != nil {
		return ReleaseNames{}, fmt.Errorf("release names: queued: %w", err)
	}
	completed, err := s.names(ctx, "SELECT name FROM history WHERE status = ?", StateCompleted)
	if err != nil {
		return ReleaseNames{}, fmt.Errorf("release names: completed: %w", err)
	}
	return ReleaseNames{Queued: queued, Completed: completed}, nil
}

// names runs a query that selects one text column and returns its values.
func (s *Store) names(ctx context.Context, query string, args ...any) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("scan: %w", err)
		}
		out = append(out, name)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows: %w", err)
	}
	return out, nil
}
