package search

import "time"

// Message returns the plain-language text for an indexer error, as shown
// in IndexerStatus.Error and grab errors (docs/search.md, "Plain
// messages"). timedOut is true when the service's own per-indexer
// deadline ended the request. retryAt is the end of a rate-limit backoff,
// shown as HH:MM in retryAt's location; it is used only for
// indexer.ErrRateLimited.
func Message(indexerName string, err error, timedOut bool, retryAt time.Time) string {
	_, _, _, _ = indexerName, err, timedOut, retryAt
	return ""
}
