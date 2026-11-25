package indexer_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"downstream/internal/indexer"
)

// Hardening of the answers of an untrusted indexer (docs/search.md
// "Responses", decisions of M4 T7): a Retry-After is clamped to 24 h and one
// search answer yields at most 1000 items.

const (
	maxRetryAfter = 24 * time.Hour
	maxItems      = 1000
)

// searchRetryAfter makes a rate-limited search with the given Retry-After
// header and returns the *APIError.
func searchRetryAfter(t *testing.T, header string) *indexer.APIError {
	t.Helper()
	f := newFakeIndexer(t, respond(http.StatusTooManyRequests, "", nil, map[string]string{"Retry-After": header}))
	c := newClient(t, f.URL())
	_, err := c.Search(context.Background(), indexer.Request{Function: indexer.FuncSearch, Query: "x"})
	var ae *indexer.APIError
	if !errors.As(err, &ae) {
		t.Fatalf("Search error = %v, want an *APIError", err)
	}
	assertNoKey(t, err)
	return ae
}

func TestRetryAfterClampedTo24Hours(t *testing.T) {
	tests := []struct {
		name   string
		header string
		// want is the exact RetryAfter.
		want time.Duration
	}{
		{"seconds, huge", "99999999999999", maxRetryAfter},
		{"seconds, beyond int64", "99999999999999999999", maxRetryAfter},
		{"seconds, one over the limit", "86401", maxRetryAfter},
		{"seconds, exactly 24 h", "86400", maxRetryAfter},
		{"seconds, one under the limit", "86399", 86399 * time.Second},
		{"seconds, 1 h", "3600", time.Hour},
		{"seconds, 120", "120", 120 * time.Second},
		{"seconds, zero", "0", 0},
		{"HTTP date, far future", time.Now().AddDate(10, 0, 0).UTC().Format(http.TimeFormat), maxRetryAfter},
		{"HTTP date, 48 h ahead", time.Now().Add(48 * time.Hour).UTC().Format(http.TimeFormat), maxRetryAfter},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := searchRetryAfter(t, tc.header).RetryAfter; got != tc.want {
				t.Errorf("RetryAfter(%q) = %v, want %v", tc.header, got, tc.want)
			}
		})
	}

	t.Run("HTTP date, 2 h ahead is kept", func(t *testing.T) {
		got := searchRetryAfter(t, time.Now().Add(2*time.Hour).UTC().Format(http.TimeFormat)).RetryAfter
		if got < 119*time.Minute || got > 2*time.Hour+time.Second {
			t.Errorf("RetryAfter = %v, want about 2h", got)
		}
	})
}

// A clamped value also holds for a Newznab <error> answer (code 500) that
// carries the header.
func TestRetryAfterClampedOnNewznabError(t *testing.T) {
	f := newFakeIndexer(t, respond(http.StatusOK, "application/xml", errorBody("500", "Request limit reached"),
		map[string]string{"Retry-After": "99999999999999"}))
	c := newClient(t, f.URL())
	_, err := c.Caps(context.Background())
	var ae *indexer.APIError
	if !errors.As(err, &ae) {
		t.Fatalf("Caps error = %v, want an *APIError", err)
	}
	if ae.RetryAfter != maxRetryAfter {
		t.Errorf("RetryAfter = %v, want %v", ae.RetryAfter, maxRetryAfter)
	}
}

// docs/search.md (M4 T7 decisions): one Search answer yields at most 1000
// items, the first 1000 in document order.
func TestSearchItemCap(t *testing.T) {
	items := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = fmt.Sprintf("<title>Item.%04d</title><guid>g%04d</guid><link>https://indexer.example/nzb/%04d</link>", i, i, i)
		}
		return out
	}
	tests := []struct {
		name string
		in   int
		want int
	}{
		{"below the cap", 999, 999},
		{"exactly the cap", maxItems, maxItems},
		{"one over", maxItems + 1, maxItems},
		{"far over", 2500, maxItems},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := searchBody(t, fakeKey, rssWithItems(items(tc.in)...))
			if err != nil {
				t.Fatalf("Search: %v", err)
			}
			if len(got) != tc.want {
				t.Fatalf("Search returned %d items, want %d", len(got), tc.want)
			}
			for i, it := range got {
				if want := fmt.Sprintf("Item.%04d", i); it.Title != want {
					t.Fatalf("item %d = %q, want %q (document order)", i, it.Title, want)
				}
			}
		})
	}
}
