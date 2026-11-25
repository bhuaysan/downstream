// Package indexer is a client for the Newznab API (docs/specs/newznab.md):
// capabilities (t=caps), the three search functions (search, tvsearch,
// movie) and NZB downloads.
//
// It knows HTTP and Newznab XML only. From Downstream it imports only
// internal/nzb, for the NZB size cap (nzb.MaxSize). Which parameters a query may use, caching and fan-out are
// the job of internal/search (design in docs/search.md).
//
// # Secrets
//
// The API key travels in the query string. No error returned by this
// package and no string it builds for display contains the key: transport
// errors are unwrapped from *url.Error, which quotes the whole URL. The
// package does not log.
//
// # Untrusted input
//
// Everything an indexer sends is untrusted: bodies are size-capped before
// parsing, titles and error descriptions are stripped of control
// characters and cut, and details links are kept only when they are
// http(s) and do not contain the API key.
package indexer

import "errors"

// errNotImplemented marks the API stubs of the test-first phase
// (docs/claude-workflow.md). The implementation removes it.
var errNotImplemented = errors.New("indexer: not implemented")
