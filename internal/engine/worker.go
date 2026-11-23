//nolint:unused // Contract stub: the tests written next use it; the implementation removes this line.
package engine

import (
	"context"
	"time"
)

// fetcher fetches an article body. *nntp.Pool implements it; unit tests
// use fakes.
type fetcher interface {
	Body(ctx context.Context, messageID string, buf []byte) ([]byte, error)
}

// outcome is how a worker classifies the result of one fetch.
type outcome int

const (
	// outcomeDone: the body decoded (possibly damaged) and was written.
	outcomeDone outcome = iota
	// outcomeMiss: the server does not have a usable copy (430, body too
	// large, 500/501 for this article, no or invalid yEnc header, a part
	// that does not fit the file).
	outcomeMiss
	// outcomeRetry: the fetch was cancelled or hit a transient error
	// (connection lost, dial error, timeout); the segment is requeued
	// without a tried mark.
	outcomeRetry
	// outcomeServerDown: the server rejected the login or refused
	// service (nntp.ErrAuthFailed, ErrInsecureAuth, ErrServiceUnavailable,
	// and ErrAuthRequired that survived the pool's own re-login); the
	// segment is requeued and the server becomes serverFailed.
	outcomeServerDown
	// outcomeDiskFull: writing the part failed (ENOSPC or any other write
	// error except errBadPart); the segment is requeued, the engine pauses
	// all downloads and shows WarnDiskFull with the error. It does not
	// count as a server error.
	outcomeDiskFull
)

// classifyFetch maps the error of a fetch to an outcome. ctx is the
// context the fetch ran with: when ctx.Err() is not nil the outcome is
// outcomeRetry whatever err says. Write errors pass through it too, so an
// error matching syscall.ENOSPC gives outcomeDiskFull. Unknown errors are
// transient.
func classifyFetch(ctx context.Context, err error) outcome {
	return outcomeRetry
}

// maxTransient is the number of transient errors in a row, without a
// success in between, after which a server becomes serverUnreachable. It is
// tried again after a backoff from serverRetryMin doubling to
// serverRetryMax.
const maxTransient = 5

const (
	serverRetryMin = 30 * time.Second
	serverRetryMax = 5 * time.Minute
)

// classifyPart maps the error of yenc.Decode to an outcome. nil gives
// outcomeDone; yenc.ErrCRCMismatch, ErrSizeMismatch and ErrTruncated give
// outcomeDone with damaged set (yenc.md "Validation": write the bytes,
// par2 repairs); every other error gives outcomeMiss.
func classifyPart(err error) (o outcome, damaged bool) {
	return outcomeMiss, false
}

// diskLowBytes is the free space below which the status carries
// WarnDiskLow.
const diskLowBytes = 1 << 30
