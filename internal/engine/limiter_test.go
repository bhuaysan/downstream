package engine

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

// timeWait runs l.wait and returns how long it took. It fails the test on
// an error.
func timeWait(t *testing.T, l *limiter, n int64) time.Duration {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	start := time.Now()
	if err := l.wait(ctx, n); err != nil {
		t.Fatalf("wait(%d): %v", n, err)
	}
	return time.Since(start)
}

func assertDuration(t *testing.T, what string, got, lo, hi time.Duration) {
	t.Helper()
	if got < lo || got > hi {
		t.Errorf("%s took %v, want between %v and %v", what, got, lo, hi)
	}
}

func skipSlow(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("timing test takes seconds; skipped with -short")
	}
}

// goWait runs l.wait in a goroutine; it ends when wait returns, at the
// latest when ctx ends.
func goWait(ctx context.Context, l *limiter, n int64) <-chan error {
	ch := make(chan error, 1)
	go func() { ch <- l.wait(ctx, n) }()
	return ch
}

// limiter.go wait: "It returns at once while unlimited."
func TestLimiterUnlimited(t *testing.T) {
	l := newLimiter(0)
	start := time.Now()
	for range 100 {
		if err := l.wait(context.Background(), 1<<40); err != nil {
			t.Fatalf("wait: %v", err)
		}
		l.adjust(1 << 40)
	}
	assertDuration(t, "100 unlimited waits", time.Since(start), 0, 100*time.Millisecond)
}

// limiter.go: a token bucket in bytes per second "with a burst of one
// second's worth".
func TestLimiterRate(t *testing.T) {
	skipSlow(t)
	const rate = 100_000
	l := newLimiter(rate)
	start := time.Now()
	assertDuration(t, "first wait (full bucket)", timeWait(t, l, rate), 0, 100*time.Millisecond)
	timeWait(t, l, rate)
	timeWait(t, l, rate)
	// 300 KB at 100 KB/s with 100 KB of burst: about 2 s (±25 %).
	assertDuration(t, "300 KB at 100 KB/s", time.Since(start), 1500*time.Millisecond, 2500*time.Millisecond)
}

// limiter.go wait: "A reservation larger than the burst is granted once
// the bucket is full and leaves it in debt, so a large article can never
// block forever."
func TestLimiterReservationLargerThanBurst(t *testing.T) {
	const rate = 200_000

	t.Run("full bucket grants at once", func(t *testing.T) {
		l := newLimiter(rate)
		assertDuration(t, "wait(3 × burst) on a full bucket", timeWait(t, l, 3*rate), 0, 100*time.Millisecond)
	})

	t.Run("empty bucket grants once full", func(t *testing.T) {
		skipSlow(t)
		l := newLimiter(rate)
		timeWait(t, l, rate) // empty the bucket
		assertDuration(t, "wait(3 × burst) on an empty bucket", timeWait(t, l, 3*rate), 700*time.Millisecond, 1500*time.Millisecond)
	})
}

// limiter.go adjust: "negative n gives some back. It never blocks."
func TestLimiterAdjustGivesBack(t *testing.T) {
	const rate = 100_000
	l := newLimiter(rate)
	timeWait(t, l, rate) // empty the bucket
	start := time.Now()
	l.adjust(-rate / 2)
	assertDuration(t, "adjust", time.Since(start), 0, 50*time.Millisecond)
	// Without the refund this wait would take about 0.5 s.
	assertDuration(t, "wait after adjust(-50 KB)", timeWait(t, l, rate/2), 0, 250*time.Millisecond)
}

// limiter.go adjust: "positive n takes more tokens (the body was larger
// than reserved)". It never blocks.
func TestLimiterAdjustAddsDebt(t *testing.T) {
	skipSlow(t)
	const rate = 100_000
	l := newLimiter(rate)
	timeWait(t, l, rate) // empty the bucket
	start := time.Now()
	l.adjust(rate / 2)
	assertDuration(t, "adjust", time.Since(start), 0, 50*time.Millisecond)
	// 50 KB of debt plus 50 KB reserved: about 1 s instead of 0.5 s.
	assertDuration(t, "wait after adjust(+50 KB)", timeWait(t, l, rate/2), 800*time.Millisecond, 1400*time.Millisecond)
}

// limiter.go setRate: "changes the limit at once and wakes every waiter so
// it is re-evaluated with the new rate; 0 removes the limit."
func TestLimiterSetRateWakesWaiters(t *testing.T) {
	tests := []struct {
		name    string
		newRate int64
	}{
		{"remove the limit", 0},
		{"raise the limit", 10_000_000},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			const rate = 10
			l := newLimiter(rate)
			timeWait(t, l, rate) // empty the bucket
			l.adjust(1_000)      // about 100 s of debt

			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			waiters := []<-chan error{goWait(ctx, l, rate), goWait(ctx, l, rate)}
			for _, ch := range waiters {
				select {
				case err := <-ch:
					t.Fatalf("wait returned %v while the bucket is in debt, want it to block", err)
				case <-time.After(blockCheck):
				}
			}

			l.setRate(tc.newRate)
			for i, ch := range waiters {
				select {
				case err := <-ch:
					if err != nil {
						t.Fatalf("waiter %d: %v", i, err)
					}
				case <-time.After(wakeLimit):
					t.Fatalf("waiter %d still blocked %v after setRate(%d)", i, wakeLimit, tc.newRate)
				}
			}
		})
	}
}

// limiter.go wait: "On ctx cancellation it returns ctx.Err() and gives the
// reservation back."
func TestLimiterCancel(t *testing.T) {
	const rate = 100_000

	t.Run("blocked waiter", func(t *testing.T) {
		l := newLimiter(rate)
		timeWait(t, l, rate) // empty the bucket

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		ch := goWait(ctx, l, rate) // would take about 1 s
		select {
		case err := <-ch:
			t.Fatalf("wait returned %v on an empty bucket, want it to block", err)
		case <-time.After(blockCheck):
		}
		start := time.Now()
		cancel()
		select {
		case err := <-ch:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("wait after cancel = %v, want context.Canceled", err)
			}
		case <-time.After(wakeLimit):
			t.Fatal("wait did not return after cancel")
		}
		assertDuration(t, "wait after cancel", time.Since(start), 0, 200*time.Millisecond)

		// The cancelled 100 KB went back into the bucket: 10 KB is
		// available at once (it would take about 0.9 s otherwise).
		assertDuration(t, "wait(10 KB) after the refund", timeWait(t, l, rate/10), 0, 300*time.Millisecond)
	})

	t.Run("already cancelled", func(t *testing.T) {
		l := newLimiter(rate)
		timeWait(t, l, rate) // empty the bucket
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		start := time.Now()
		if err := l.wait(ctx, rate); !errors.Is(err, context.Canceled) {
			t.Fatalf("wait with a cancelled context = %v, want context.Canceled", err)
		}
		assertDuration(t, "wait with a cancelled context", time.Since(start), 0, 100*time.Millisecond)
	})
}

// limiter.go: "It is safe for concurrent use"; the rate holds across
// waiters.
func TestLimiterConcurrentWaiters(t *testing.T) {
	skipSlow(t)
	const rate = 200_000
	l := newLimiter(rate)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	start := time.Now()
	var wg sync.WaitGroup
	errs := make(chan error, 12)
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 3 {
				errs <- l.wait(ctx, rate/4)
				l.adjust(0)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("wait: %v", err)
		}
	}
	// 600 KB at 200 KB/s with 200 KB of burst: about 2 s.
	assertDuration(t, "4 × 3 × 50 KB at 200 KB/s", time.Since(start), 1500*time.Millisecond, 2600*time.Millisecond)
}
