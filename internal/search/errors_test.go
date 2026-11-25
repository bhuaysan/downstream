package search

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"downstream/internal/indexer"
	"downstream/internal/nzb"
)

// docs/search.md "Plain messages" and the decisions file ("Plain messages
// (Message)").
func TestMessage(t *testing.T) {
	utc := time.Date(2026, 11, 25, 14, 5, 59, 0, time.UTC)
	zone := time.FixedZone("UTC+2", 2*3600)
	tests := []struct {
		name    string
		err     error
		timeout time.Duration
		retryAt time.Time
		want    string
	}{
		// "our timeout": the passed deadline in whole seconds, rounded up.
		{name: "timeout 15 s", err: context.DeadlineExceeded, timeout: 15 * time.Second, want: "Alpha timed out after 15 s."},
		{name: "timeout 60 s (grab)", err: context.DeadlineExceeded, timeout: 60 * time.Second, want: "Alpha timed out after 60 s."},
		{name: "timeout 1 s", err: context.DeadlineExceeded, timeout: time.Second, want: "Alpha timed out after 1 s."},
		{name: "timeout 200 ms rounds up to 1 s", err: context.DeadlineExceeded, timeout: 200 * time.Millisecond, want: "Alpha timed out after 1 s."},
		{name: "timeout 1 ms rounds up to 1 s", err: context.DeadlineExceeded, timeout: time.Millisecond, want: "Alpha timed out after 1 s."},
		{name: "timeout 1.001 s rounds up to 2 s", err: context.DeadlineExceeded, timeout: 1001 * time.Millisecond, want: "Alpha timed out after 2 s."},
		{name: "timeout 1.5 s rounds up to 2 s", err: context.DeadlineExceeded, timeout: 1500 * time.Millisecond, want: "Alpha timed out after 2 s."},
		{name: "timeout wrapped error", err: fmt.Errorf("search: %w", context.DeadlineExceeded), timeout: 15 * time.Second, want: "Alpha timed out after 15 s."},

		{name: "key rejected, newznab code", err: &indexer.APIError{Code: 100, Description: "Incorrect user credentials"}, want: "Alpha rejected the API key."},
		{name: "key rejected, HTTP 401", err: &indexer.APIError{HTTPStatus: 401, Description: "Unauthorized"}, want: "Alpha rejected the API key."},
		{name: "key rejected, wrapped", err: fmt.Errorf("search: %w", &indexer.APIError{Code: 101}), want: "Alpha rejected the API key."},
		{name: "key rejected, sentinel", err: indexer.ErrKeyRejected, want: "Alpha rejected the API key."},

		// "HH:MM in the daemon's time zone": here retryAt's own location.
		{name: "rate limited", err: indexer.ErrRateLimited, retryAt: utc, want: "Alpha reached its API limit. Downstream asks again after 14:05."},
		{name: "rate limited, newznab code", err: &indexer.APIError{Code: 500, Description: "Request limit reached"}, retryAt: utc, want: "Alpha reached its API limit. Downstream asks again after 14:05."},
		{name: "rate limited, HTTP 429", err: &indexer.APIError{HTTPStatus: 429, RetryAfter: time.Minute}, retryAt: utc, want: "Alpha reached its API limit. Downstream asks again after 14:05."},
		{name: "rate limited, hour padded", err: indexer.ErrRateLimited, retryAt: time.Date(2026, 11, 25, 9, 7, 0, 0, time.UTC), want: "Alpha reached its API limit. Downstream asks again after 09:07."},
		{name: "rate limited, midnight", err: indexer.ErrRateLimited, retryAt: time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC), want: "Alpha reached its API limit. Downstream asks again after 00:00."},
		{name: "rate limited, other zone", err: indexer.ErrRateLimited, retryAt: time.Date(2026, 11, 25, 16, 5, 0, 0, zone), want: "Alpha reached its API limit. Downstream asks again after 16:05."},

		{name: "unreachable", err: fmt.Errorf("search: %w: HTTP 500", indexer.ErrUnreachable), want: "Could not reach Alpha."},
		{name: "not newznab", err: fmt.Errorf("search: %w", indexer.ErrNotNewznab), want: "Alpha did not answer like a Newznab indexer. Check the URL."},

		// "ErrNotNZB, an NZB that does not parse".
		{name: "not an NZB", err: fmt.Errorf("fetch nzb: %w", indexer.ErrNotNZB), want: "Alpha did not return a valid NZB."},
		{name: "NZB too large from the indexer", err: fmt.Errorf("%w: %w", indexer.ErrNotNZB, nzb.ErrTooLarge), want: "Alpha did not return a valid NZB."},
		{name: "nzb.ErrInvalid", err: fmt.Errorf("parse: %w", nzb.ErrInvalid), want: "Alpha did not return a valid NZB."},
		{name: "nzb.ErrNoFiles", err: fmt.Errorf("parse: %w", nzb.ErrNoFiles), want: "Alpha did not return a valid NZB."},
		{name: "nzb.ErrTooLarge", err: fmt.Errorf("parse: %w", nzb.ErrTooLarge), want: "Alpha did not return a valid NZB."},

		{name: "no such item", err: &indexer.APIError{Code: 300, Description: "No such item"}, want: "Alpha no longer has this release."},
		{name: "cannot search", err: fmt.Errorf("plan: %w", ErrCannotSearch), want: "Alpha cannot search by IMDb id."},

		// "other *APIError": the indexer's description, as is.
		{name: "other api error", err: &indexer.APIError{Code: 200, Description: "Missing parameter"}, want: "Alpha answered: Missing parameter"},
		{name: "other api error, wrapped", err: fmt.Errorf("search: %w", &indexer.APIError{Code: 900, Description: "Unknown error"}), want: "Alpha answered: Unknown error"},

		// "anything else".
		{name: "generic error", err: errors.New("boom"), want: "Search on Alpha failed. See the Downstream log."},
		{name: "cancelled without our timeout", err: context.Canceled, want: "Search on Alpha failed. See the Downstream log."},
		{name: "deadline without our timeout", err: context.DeadlineExceeded, want: "Search on Alpha failed. See the Downstream log."},

		// decisions: when several branches match, the order is timeout >
		// key rejected > rate limited > no such item > NotNZB/nzb errors >
		// not Newznab > unreachable > cannot search > other APIError.
		{name: "timeout beats key rejected", err: errors.Join(context.DeadlineExceeded, indexer.ErrKeyRejected), timeout: 15 * time.Second, want: "Alpha timed out after 15 s."},
		{name: "timeout beats a plain error", err: errors.New("boom"), timeout: 15 * time.Second, want: "Alpha timed out after 15 s."},
		{name: "key rejected beats rate limited", err: errors.Join(indexer.ErrRateLimited, indexer.ErrKeyRejected), retryAt: utc, want: "Alpha rejected the API key."},
		{name: "rate limited beats no such item", err: errors.Join(indexer.ErrNoSuchItem, indexer.ErrRateLimited), retryAt: utc, want: "Alpha reached its API limit. Downstream asks again after 14:05."},
		{name: "no such item beats not an NZB", err: errors.Join(indexer.ErrNotNZB, indexer.ErrNoSuchItem), want: "Alpha no longer has this release."},
		{name: "not an NZB beats not newznab", err: errors.Join(indexer.ErrNotNewznab, indexer.ErrNotNZB), want: "Alpha did not return a valid NZB."},
		{name: "nzb error beats not newznab", err: errors.Join(indexer.ErrNotNewznab, nzb.ErrInvalid), want: "Alpha did not return a valid NZB."},
		{name: "not newznab beats unreachable", err: errors.Join(indexer.ErrUnreachable, indexer.ErrNotNewznab), want: "Alpha did not answer like a Newznab indexer. Check the URL."},
		{name: "unreachable beats cannot search", err: errors.Join(ErrCannotSearch, indexer.ErrUnreachable), want: "Could not reach Alpha."},
		{name: "cannot search beats other api error", err: errors.Join(&indexer.APIError{Code: 200, Description: "Missing parameter"}, ErrCannotSearch), want: "Alpha cannot search by IMDb id."},
		{name: "other api error beats generic", err: errors.Join(errors.New("boom"), &indexer.APIError{Code: 200, Description: "Missing parameter"}), want: "Alpha answered: Missing parameter"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := Message("Alpha", tc.err, tc.timeout, tc.retryAt); got != tc.want {
				t.Errorf("Message(%v, timeout %v) = %q, want %q", tc.err, tc.timeout, got, tc.want)
			}
		})
	}
}

// The indexer name is part of every message, as given.
func TestMessageIndexerName(t *testing.T) {
	const name = "NZB Geek (EU)"
	for _, err := range []error{
		context.DeadlineExceeded, indexer.ErrKeyRejected, indexer.ErrRateLimited, indexer.ErrUnreachable,
		indexer.ErrNotNewznab, indexer.ErrNotNZB, indexer.ErrNoSuchItem, ErrCannotSearch, errors.New("boom"),
	} {
		got := Message(name, err, 15*time.Second, time.Date(2026, 11, 25, 14, 5, 0, 0, time.UTC))
		if !strings.Contains(got, name) {
			t.Errorf("Message(%q, %v) = %q, want the indexer name in it", name, err, got)
		}
	}
}
