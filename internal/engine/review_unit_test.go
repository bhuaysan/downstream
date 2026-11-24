package engine

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"sync"
	"testing"
	"time"

	"downstream/internal/nntp"
)

// Regression tests for the first M2 code review, unit level.

// reviewRate is a limit at which nntp.MaxBodySize is half a second of
// tokens, so a capped reservation costs others at most that long.
const reviewRate = 2 * nntp.MaxBodySize

// waitWithin runs l.wait(n) and fails unless it returns nil within d.
func waitWithin(t *testing.T, l *limiter, n int64, d time.Duration) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	start := time.Now()
	if err := l.wait(ctx, n); err != nil {
		t.Fatalf("wait(%d) = %v after %v, want nil within %v", n, err, time.Since(start), d)
	}
}

// limiter.go wait: "n is capped at nntp.MaxBodySize (an NZB segment size
// is untrusted) ... so no single reservation can stall the others."
func TestLimiterHugeReservationDoesNotStallOthers(t *testing.T) {
	for _, n := range []int64{1e12, math.MaxInt64} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			t.Run("full bucket", func(t *testing.T) {
				l := newLimiter(reviewRate)
				waitWithin(t, l, n, time.Second)
				// At most MaxBodySize was taken: half the bucket is left.
				waitWithin(t, l, 1<<20, 3*time.Second)
				waitWithin(t, l, 1<<20, 3*time.Second)
			})

			t.Run("empty bucket", func(t *testing.T) {
				l := newLimiter(reviewRate)
				waitWithin(t, l, reviewRate, time.Second) // empty the bucket
				// MaxBodySize is half a second of tokens.
				waitWithin(t, l, n, 3*time.Second)
				waitWithin(t, l, 1<<20, 3*time.Second)
			})

			t.Run("concurrent waiters get through", func(t *testing.T) {
				l := newLimiter(reviewRate)
				waitWithin(t, l, reviewRate, time.Second) // empty the bucket
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				var wg sync.WaitGroup
				errs := make(chan error, 5)
				wg.Add(5)
				go func() {
					defer wg.Done()
					errs <- l.wait(ctx, n)
				}()
				for range 4 {
					go func() {
						defer wg.Done()
						errs <- l.wait(ctx, 1<<20)
					}()
				}
				wg.Wait()
				close(errs)
				for err := range errs {
					if err != nil {
						t.Fatalf("wait next to a wait(%d): %v, want every waiter through within 5 s", n, err)
					}
				}
			})

			t.Run("cancel while blocked", func(t *testing.T) {
				l := newLimiter(10)
				waitWithin(t, l, 10, time.Second) // empty the bucket
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				ch := goWait(ctx, l, n)
				select {
				case err := <-ch:
					t.Fatalf("wait(%d) on an empty bucket returned %v, want it to block", n, err)
				case <-time.After(blockCheck):
				}
				cancel()
				select {
				case err := <-ch:
					if !errors.Is(err, context.Canceled) {
						t.Fatalf("wait after cancel = %v, want context.Canceled", err)
					}
				case <-time.After(wakeLimit):
					t.Fatal("wait did not return after cancel")
				}
			})
		})
	}
}

// limiter.go wait: "adjust wakes the waiters when it gives tokens back."
func TestLimiterAdjustRefundWakesWaiter(t *testing.T) {
	const rate = 10
	l := newLimiter(rate)
	waitWithin(t, l, rate, time.Second) // empty the bucket
	l.adjust(1_000)                     // about 100 s of debt

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch := goWait(ctx, l, rate)
	select {
	case err := <-ch:
		t.Fatalf("wait returned %v while the bucket is in debt, want it to block", err)
	case <-time.After(blockCheck):
	}

	start := time.Now()
	l.adjust(-1_000 - rate) // refund the debt and one wait's worth
	// Waiting out the old delay, or the one-second re-check, is too slow.
	select {
	case err := <-ch:
		if err != nil {
			t.Fatalf("wait after the refund: %v", err)
		}
		t.Logf("woke after %v", time.Since(start))
	case <-time.After(500 * time.Millisecond):
		t.Fatal("wait still blocked 500 ms after adjust gave the tokens back")
	}
}

// par2.go pickRecovery must cope with every block count par2Blocks
// accepts: random volume sets built from names, random needs. It must not
// panic and must return a valid answer.
func TestPickRecoveryAcceptsAnyPar2BlocksInput(t *testing.T) {
	r := rand.New(rand.NewPCG(11, 12))
	for iter := range 40 {
		var blocks []int
		sum := 0
		for range r.IntN(40) {
			// Up to 40000: par2Blocks rejects the counts above 32768.
			b, ok := par2Blocks(fmt.Sprintf("x.vol%d+%d.par2", iter, r.IntN(40_001)))
			if !ok {
				continue
			}
			blocks = append(blocks, b)
			sum += b
		}
		need := r.IntN(sum+10) - 5

		var got []int
		func() {
			defer func() {
				if p := recover(); p != nil {
					t.Fatalf("pickRecovery(%v, %d) panicked: %v", blocks, need, p)
				}
			}()
			got = pickRecovery(blocks, need)
		}()

		if need <= 0 {
			if got != nil {
				t.Fatalf("pickRecovery(%v, %d) = %v, want nil", blocks, need, got)
			}
			continue
		}
		total := 0
		for i, idx := range got {
			if idx < 0 || idx >= len(blocks) || (i > 0 && idx <= got[i-1]) {
				t.Fatalf("pickRecovery(%v, %d) = %v: indexes out of range or not ascending", blocks, need, got)
			}
			total += blocks[idx]
		}
		if sum >= need && total < need {
			t.Fatalf("pickRecovery(%v, %d) = %v with %d blocks, want at least %d", blocks, need, got, total, need)
		}
		if sum < need && len(got) != len(blocks) {
			t.Fatalf("pickRecovery(%v, %d) = %v, want all volumes (only %d blocks)", blocks, need, got, sum)
		}
	}
}

// assembly.go: "Its methods are safe for concurrent use"; close: "safe to
// call more than once". A sync that runs into a concurrent close must not
// report an error: the file was synced and closed by close.
func TestFileWriterSyncConcurrentWithClose(t *testing.T) {
	parts := splitParts(randomData(4_000, 21), 1_000, false)
	for iter := range 200 {
		root, _ := newTestRoot(t)
		w := newFileWriter(root, fmt.Sprintf("f%d", iter), len(parts), capFor(len(parts)), 0)
		for i, p := range parts {
			mustWrite(t, w, p, i)
		}

		var wg sync.WaitGroup
		errs := make(chan error, 6)
		start := make(chan struct{})
		for range 4 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				errs <- w.sync()
			}()
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs <- w.close()
		}()
		close(start)
		wg.Wait()
		errs <- w.sync() // after close
		close(errs)
		for err := range errs {
			if err != nil {
				t.Fatalf("iteration %d: sync or close next to close: %v", iter, err)
			}
		}
	}
}
