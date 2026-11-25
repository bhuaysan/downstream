package indexer

import (
	"errors"
	"time"
)

// Sentinel errors. Errors returned by Client wrap one of them, or are an
// *APIError whose Is method maps its code to one of them (docs/search.md,
// "Errors"). A deadline or cancellation of the caller's context is
// returned as the wrapped context error instead, so the caller can tell
// its own timeout apart with ctx.Err().
var (
	// ErrInvalidURL means Config.URL is not an http(s) URL with a host,
	// or it carries an apikey query parameter.
	ErrInvalidURL = errors.New("indexer: invalid URL")
	// ErrKeyRejected means the indexer refused the API key or the account:
	// Newznab codes 100, 101, 102 and 910, or HTTP 401/403.
	ErrKeyRejected = errors.New("indexer: API key rejected")
	// ErrRateLimited means the indexer's request or download limit is
	// reached: the de-facto codes 500 and 501, or HTTP 429.
	ErrRateLimited = errors.New("indexer: limit reached")
	// ErrNoSuchItem is Newznab code 300, from an NZB download.
	ErrNoSuchItem = errors.New("indexer: no such item")
	// ErrUnreachable means the request did not get an answer: a network
	// error or an HTTP status other than 2xx, 401, 403 and 429.
	ErrUnreachable = errors.New("indexer: unreachable")
	// ErrNotNewznab means a 2xx answer that is not Newznab XML (for
	// example an HTML login page), or a body over the size cap.
	ErrNotNewznab = errors.New("indexer: not a Newznab answer")
	// ErrNotNZB means an NZB download returned something that is not an
	// NZB document (HTML, another XML root).
	ErrNotNZB = errors.New("indexer: download is not an NZB")
)

// APIError is a Newznab <error code="..." description="..."/> answer.
type APIError struct {
	// Code is the Newznab error code.
	Code int
	// Description is the indexer's text without control characters, cut
	// to 200 bytes. It is untrusted.
	Description string
	// RetryAfter is from a Retry-After header (seconds or HTTP date), 0
	// when the answer had none.
	RetryAfter time.Duration
}

// Error returns "indexer: error <code>: <description>".
func (e *APIError) Error() string {
	return "indexer: " + errNotImplemented.Error()
}

// Is maps the code to a sentinel: 100, 101, 102 and 910 to ErrKeyRejected,
// 500 and 501 to ErrRateLimited, 300 to ErrNoSuchItem. Other codes match
// no sentinel.
func (e *APIError) Is(target error) bool {
	_ = target
	return false
}
