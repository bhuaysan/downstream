package search

import "time"

// Message returns the plain-language text for an indexer error, as shown
// in IndexerStatus.Error and grab errors (docs/search.md, "Plain
// messages"). timeout is the service's own deadline when that deadline
// ended the request (15 s for a search, 60 s for a grab), else 0. retryAt is the end of a rate-limit backoff,
// shown as HH:MM in retryAt's location; it is used only for
// indexer.ErrRateLimited.
func Message(indexerName string, err error, timeout time.Duration, retryAt time.Time) string {
	_, _, _, _ = indexerName, err, timeout, retryAt
	return ""
}
