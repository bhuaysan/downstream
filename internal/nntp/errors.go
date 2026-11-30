package nntp

import (
	"errors"
	"fmt"
)

// Sentinel errors. Errors from a server status line are *ResponseError
// values that match these with errors.Is.
var (
	// ErrNoSuchArticle is status 430: the server does not have the article.
	// Some servers answer a BODY by message-id with 411, 423 or 451
	// instead; see ResponseError.Is. The caller tries the next server.
	ErrNoSuchArticle = errors.New("nntp: no such article")
	// ErrAuthRequired is status 480, or a server that asks for
	// authentication when no credentials are configured.
	ErrAuthRequired = errors.New("nntp: authentication required")
	// ErrAuthFailed is status 481 or 482 in reply to AUTHINFO. With no
	// other connection of the account open or being dialed it fails the
	// pool and is never retried; otherwise the pool treats it as the
	// connection limit and lowers it, like a 400 (see Pool).
	ErrAuthFailed = errors.New("nntp: authentication failed")
	// ErrTooManyConnections is status 400, which providers send when the
	// account has too many open connections.
	ErrTooManyConnections = errors.New("nntp: too many connections")
	// ErrServiceUnavailable is status 502: access denied or permanently
	// unavailable.
	ErrServiceUnavailable = errors.New("nntp: service unavailable")
	// ErrInsecureAuth means credentials are configured on a plain-text
	// connection without Config.AllowInsecureAuth.
	ErrInsecureAuth = errors.New("nntp: refusing AUTHINFO over plain text")
	// ErrBodyTooLarge means an article body exceeded MaxBodySize. The
	// connection is closed because the rest of the body cannot be skipped
	// cheaply.
	ErrBodyTooLarge = errors.New("nntp: article body exceeds MaxBodySize")
	// ErrConnectionLost means the connection failed while the command was
	// in flight. The command may be retried on another connection.
	ErrConnectionLost = errors.New("nntp: connection lost")
	// ErrPoolClosed is returned by a Pool after Close.
	ErrPoolClosed = errors.New("nntp: pool closed")
)

// ResponseError is an unexpected status line from the server.
type ResponseError struct {
	Code int
	// Msg is the text after the code, as sent by the server.
	Msg string
}

func (e *ResponseError) Error() string {
	return fmt.Sprintf("nntp: server replied %d %s", e.Code, e.Msg)
}

// Is maps status codes to the sentinel errors: 430, 411, 423 and 451
// ErrNoSuchArticle, 480 ErrAuthRequired, 481 and 482 ErrAuthFailed, 400
// ErrTooManyConnections, 502 ErrServiceUnavailable.
//
// 411 (no such newsgroup, RFC 3977 section 6.1.1) and 423 (no article with
// that number, section 6.2.1) are not meant for a lookup by message-id (see
// docs/specs/nntp.md "Error codes that matter"), but servers send them
// anyway; 451 is not defined in RFC 3977, and providers are said to send it
// for a removed article (not verified). Sent for BODY <message-id>, each
// means that this server has no usable copy, like 430.
func (e *ResponseError) Is(target error) bool {
	switch e.Code {
	case 430, 411, 423, 451:
		return target == ErrNoSuchArticle
	case 480:
		return target == ErrAuthRequired
	case 481, 482:
		return target == ErrAuthFailed
	case 400:
		return target == ErrTooManyConnections
	case 502:
		return target == ErrServiceUnavailable
	}
	return false
}
