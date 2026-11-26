package search

import (
	"errors"
	"fmt"
	"time"

	"downstream/internal/indexer"
	"downstream/internal/nzb"
)

// grabError is the error of a grab whose sources all failed. Its text is
// exactly the plain message of the last failure, and it matches
// ErrGrabFailed.
type grabError struct {
	msg string
}

func (e *grabError) Error() string { return e.msg }

// Is makes the error match ErrGrabFailed.
func (e *grabError) Is(target error) bool { return target == ErrGrabFailed } //nolint:errorlint // comparing sentinels is what Is is for

// Message returns the plain-language text for an indexer error, as shown
// in IndexerStatus.Error and grab errors (docs/search.md, "Plain
// messages"). timeout is the service's own deadline when that deadline
// ended the request (15 s for a search, 60 s for a grab), else 0. retryAt is the end of a rate-limit backoff,
// shown as HH:MM in retryAt's location; it is used only for
// indexer.ErrRateLimited.
//
// When several causes match, the first of this list wins: our timeout,
// key rejected, rate limited, no such item, an NZB that is not valid, not
// Newznab, unreachable, cannot search, another *indexer.APIError.
func Message(indexerName string, err error, timeout time.Duration, retryAt time.Time) string {
	var api *indexer.APIError
	switch {
	case timeout > 0:
		secs := int64((timeout + time.Second - 1) / time.Second)
		return fmt.Sprintf("%s timed out after %d s.", indexerName, secs)
	case errors.Is(err, indexer.ErrKeyRejected):
		return indexerName + " rejected the API key."
	case errors.Is(err, indexer.ErrRateLimited):
		return fmt.Sprintf("%s reached its API limit. Downstream asks again after %s.", indexerName, retryAt.Format("15:04"))
	case errors.Is(err, indexer.ErrNoSuchItem):
		return indexerName + " no longer has this release."
	case errors.Is(err, indexer.ErrNotNZB), errors.Is(err, nzb.ErrInvalid),
		errors.Is(err, nzb.ErrNoFiles), errors.Is(err, nzb.ErrTooLarge):
		return indexerName + " did not return a valid NZB."
	case errors.Is(err, indexer.ErrNotNewznab):
		return indexerName + " did not answer like a Newznab indexer. Check the URL."
	case errors.Is(err, indexer.ErrUnreachable):
		return "Could not reach " + indexerName + "."
	case errors.Is(err, ErrCannotSearch):
		return indexerName + " cannot search by IMDb id."
	case errors.As(err, &api):
		return indexerName + " answered: " + api.Description
	}
	return "Search on " + indexerName + " failed. See the Downstream log."
}
