package engine

import (
	"context"
	"sync"
	"time"

	"downstream/internal/nntp"
)

// maxWaitRound is the longest a waiter sleeps before it checks the bucket
// again.
const maxWaitRound = time.Second

// limiter is a token bucket for the global speed limit, in bytes per
// second, with a burst of one second's worth. Workers reserve the NZB
// segment size before a fetch with wait and correct it with the real body
// length afterwards with adjust, so the limit throttles the requests
// themselves. It is safe for concurrent use.
type limiter struct {
	mu      sync.Mutex
	rate    int64     // bytes per second; 0 = unlimited
	tokens  float64   // may be negative (debt)
	last    time.Time // time of the last refill
	changed chan struct{}
}

// newLimiter returns a limiter; 0 means unlimited.
func newLimiter(bytesPerSecond int64) *limiter {
	return &limiter{
		rate:    max(bytesPerSecond, 0),
		tokens:  float64(max(bytesPerSecond, 0)),
		last:    time.Now(),
		changed: make(chan struct{}),
	}
}

// refill adds the tokens earned since the last call, capped at the burst.
// The caller holds l.mu.
func (l *limiter) refill() {
	now := time.Now()
	if l.rate > 0 {
		burst := float64(l.rate)
		l.tokens = min(l.tokens+now.Sub(l.last).Seconds()*burst, burst)
	}
	l.last = now
}

// wait reserves n bytes and blocks until the bucket allows them. A
// reservation larger than the burst is granted once the bucket is full
// and leaves it in debt, so a large article can never block forever. On
// ctx cancellation it returns ctx.Err() and gives the reservation back.
// It returns at once while unlimited. n is capped at nntp.MaxBodySize (an
// NZB segment size is untrusted), and a waiter never sleeps longer than one
// second before it checks the bucket again, so no single reservation can
// stall the others. adjust wakes the waiters when it gives tokens back.
//
// Tokens are taken only when the reservation is granted, so a cancelled
// wait has nothing to give back.
func (l *limiter) wait(ctx context.Context, n int64) error {
	n = reservation(n)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		l.mu.Lock()
		if l.rate == 0 {
			l.mu.Unlock()
			return nil
		}
		l.refill()
		need := min(float64(n), float64(l.rate))
		if l.tokens >= need {
			l.tokens -= float64(n)
			l.mu.Unlock()
			return nil
		}
		// Compared in seconds before the conversion, so a deep debt
		// cannot overflow time.Duration.
		delay := maxWaitRound
		if secs := (need - l.tokens) / float64(l.rate); secs < maxWaitRound.Seconds() {
			delay = time.Duration(secs * float64(time.Second))
		}
		changed := l.changed
		l.mu.Unlock()

		timer := time.NewTimer(delay + time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-changed:
			timer.Stop()
		case <-timer.C:
		}
	}
}

// adjust corrects the last reservation by n bytes: positive n takes more
// tokens (the body was larger than reserved), negative n gives some back.
// It never blocks. A refund (negative n) wakes the waiters.
func (l *limiter) adjust(n int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.rate == 0 {
		return
	}
	l.refill()
	l.tokens = min(l.tokens-float64(n), float64(l.rate))
	if n < 0 {
		l.wake()
	}
}

// reservation returns what wait reserves for n bytes: n capped at
// nntp.MaxBodySize, since NZB segment sizes are untrusted.
func reservation(n int64) int64 {
	return min(max(n, 0), nntp.MaxBodySize)
}

// wake wakes every waiter. The caller holds l.mu.
func (l *limiter) wake() {
	close(l.changed)
	l.changed = make(chan struct{})
}

// setRate changes the limit at once and wakes every waiter so it is
// re-evaluated with the new rate; 0 removes the limit.
func (l *limiter) setRate(bytesPerSecond int64) {
	bytesPerSecond = max(bytesPerSecond, 0)
	l.mu.Lock()
	defer l.mu.Unlock()
	l.refill()
	if l.rate == 0 {
		l.tokens = float64(bytesPerSecond)
	}
	l.rate = bytesPerSecond
	l.tokens = min(l.tokens, float64(bytesPerSecond))
	l.wake()
}
