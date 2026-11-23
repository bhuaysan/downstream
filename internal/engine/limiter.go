//nolint:unused // Contract stub: the tests written next use it; the implementation removes this line.
package engine

import "context"

// limiter is a token bucket for the global speed limit, in bytes per
// second, with a burst of one second's worth. Workers reserve the NZB
// segment size before a fetch with wait and correct it with the real body
// length afterwards with adjust, so the limit throttles the requests
// themselves. It is safe for concurrent use.
type limiter struct{}

// newLimiter returns a limiter; 0 means unlimited.
func newLimiter(bytesPerSecond int64) *limiter {
	return &limiter{}
}

// wait reserves n bytes and blocks until the bucket allows them. A
// reservation larger than the burst is granted once the bucket is full
// and leaves it in debt, so a large article can never block forever. On
// ctx cancellation it returns ctx.Err() and gives the reservation back.
// It returns at once while unlimited.
func (l *limiter) wait(ctx context.Context, n int64) error {
	return errNotImplemented
}

// adjust corrects the last reservation by n bytes: positive n takes more
// tokens (the body was larger than reserved), negative n gives some back.
// It never blocks.
func (l *limiter) adjust(n int64) {}

// setRate changes the limit at once and wakes every waiter so it is
// re-evaluated with the new rate; 0 removes the limit.
func (l *limiter) setRate(bytesPerSecond int64) {}
