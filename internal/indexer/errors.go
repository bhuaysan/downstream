package indexer

import (
	"errors"
	"net/http"
	"strconv"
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
	// Newznab codes 100, 101, 102 and 910, or HTTP 401/403 (as an
	// *APIError with HTTPStatus set).
	ErrKeyRejected = errors.New("indexer: API key rejected")
	// ErrRateLimited means the indexer's request or download limit is
	// reached: the de-facto codes 500 and 501, or HTTP 429 (as an
	// *APIError with HTTPStatus set, so RetryAfter is kept).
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

// APIError is a Newznab <error code="..." description="..."/> answer, or
// an HTTP 401, 403 or 429 answer. HTTPStatus is set for a plain HTTP
// 401, 403 or 429 (Code 0), and for an <error> body that came with HTTP 429
// (Code set).
type APIError struct {
	// Code is the Newznab error code, 0 for a plain HTTP status error.
	Code int
	// HTTPStatus is 401, 403 or 429 for an HTTP status error, 429 for an
	// <error> body with that status, else 0.
	HTTPStatus int
	// Description is the indexer's text without control characters, with
	// every occurrence of the API key replaced by "[redacted]", cut to 200
	// bytes. It is untrusted. For an HTTP status error it is the status
	// text.
	Description string
	// RetryAfter is from a Retry-After header (seconds or HTTP date), 0
	// when the answer had none.
	RetryAfter time.Duration
}

// Error returns "indexer: error <code>: <description>" when the answer has
// a Newznab code, else "indexer: HTTP <status>" for an HTTP status error.
func (e *APIError) Error() string {
	if e.Code == 0 && e.HTTPStatus != 0 {
		return "indexer: HTTP " + strconv.Itoa(e.HTTPStatus)
	}
	return "indexer: error " + strconv.Itoa(e.Code) + ": " + e.Description
}

// Is maps the code to a sentinel: 100, 101, 102, 910 and HTTP 401/403 to
// ErrKeyRejected, 500, 501 and HTTP 429 to ErrRateLimited, 300 to
// ErrNoSuchItem. Other codes match no sentinel.
func (e *APIError) Is(target error) bool {
	switch target { //nolint:errorlint // comparing sentinels is what Is is for
	case ErrKeyRejected:
		return e.Code == 100 || e.Code == 101 || e.Code == 102 || e.Code == 910 ||
			e.HTTPStatus == http.StatusUnauthorized || e.HTTPStatus == http.StatusForbidden
	case ErrRateLimited:
		return e.Code == 500 || e.Code == 501 || e.HTTPStatus == http.StatusTooManyRequests
	case ErrNoSuchItem:
		return e.Code == 300
	}
	return false
}
