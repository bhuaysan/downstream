package api

// Tests for loginLimiter (login.go, docs/api.md "Session": "After 10 failed
// logins within one minute ... until the oldest failure is a minute old").
// The clock is injected, so nothing here sleeps.

import (
	"sync"
	"testing"
	"time"
)

// fakeClock is a settable clock for the limiter.
type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func newFakeClock() *fakeClock { return &fakeClock{now: time.Unix(1_800_000_000, 0)} }

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// failN records n failed logins through the public path: begin, then
// end(true). It is fatal when begin is refused, so n must stay below what
// the limiter lets through (max minus the failures and slots it holds).
func failN(t *testing.T, l *loginLimiter, n int) {
	t.Helper()
	for i := range n {
		if !l.begin() {
			t.Fatalf("begin refused for failure %d of %d, want a free slot", i+1, n)
		}
		l.end(true)
	}
}

// isFull probes the limiter: it reports whether begin is refused right now.
// That is true when failures in the window plus checks in flight reach max,
// so use it only where no slot is in flight, or where that is what you mean.
// The probe releases its slot at once and records nothing.
func isFull(l *loginLimiter) bool {
	if l.begin() {
		l.end(false)
		return false
	}
	return true
}

// inflightOf returns the checks in flight.
func inflightOf(l *loginLimiter) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.inflight
}

// failuresIn returns the recorded failures that still lie within the
// window at the limiter's clock, whatever the limiter has pruned so far.
func failuresIn(l *loginLimiter) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	cutoff := l.now().Add(-l.window)
	n := 0
	for _, f := range l.failures {
		if f.After(cutoff) {
			n++
		}
	}
	return n
}

func TestLoginLimiterConstants(t *testing.T) {
	if loginMaxFailures != 10 {
		t.Errorf("loginMaxFailures = %d, want 10", loginMaxFailures)
	}
	if loginFailureWindow != time.Minute {
		t.Errorf("loginFailureWindow = %v, want 1m", loginFailureWindow)
	}
}

func TestLoginLimiterFillsAtTenFailures(t *testing.T) {
	tests := []struct {
		name     string
		failures int
		want     bool
	}{
		{name: "no failures", failures: 0, want: false},
		{name: "one failure", failures: 1, want: false},
		{name: "nine failures", failures: 9, want: false},
		{name: "ten failures", failures: 10, want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clock := newFakeClock()
			l := newLoginLimiter(loginMaxFailures, loginFailureWindow, clock.Now)
			failN(t, l, tt.failures)
			if got := isFull(l); got != tt.want {
				t.Errorf("full() after %d failures = %v, want %v", tt.failures, got, tt.want)
			}
			// The probe records nothing; asking twice gives the same answer.
			if got := isFull(l); got != tt.want {
				t.Errorf("isFull asked twice = %v, want %v", got, tt.want)
			}
			if got := failuresIn(l); got != tt.failures {
				t.Errorf("%d failures in the window, want %d (the probe must not add any)", got, tt.failures)
			}
		})
	}
}

// begin refuses at 10, so "eleven" or "a hundred" failures cannot be recorded
// any more. What stays checkable: once ten failures are in, every further
// begin is refused, records no failure and holds no slot, so the limiter is
// free again exactly one window after the tenth failure.
func TestLoginLimiterStaysFullPastMax(t *testing.T) {
	clock := newFakeClock()
	l := newLoginLimiter(loginMaxFailures, loginFailureWindow, clock.Now)
	failN(t, l, 10)
	for i := range 100 {
		if l.begin() {
			t.Fatalf("begin %d after ten failures = true, want refused", i+1)
		}
	}
	if got := failuresIn(l); got != 10 {
		t.Errorf("%d failures after 100 refused begins, want still 10", got)
	}
	if got := inflightOf(l); got != 0 {
		t.Errorf("%d checks in flight after 100 refused begins, want 0", got)
	}
	clock.Advance(61 * time.Second)
	if isFull(l) {
		t.Error("still full 61s after the ten failures")
	}
}

func TestLoginLimiterWindow(t *testing.T) {
	t.Run("ten failures at once are free again after the window", func(t *testing.T) {
		clock := newFakeClock()
		l := newLoginLimiter(10, time.Minute, clock.Now)
		failN(t, l, 10)
		clock.Advance(59 * time.Second)
		if !isFull(l) {
			t.Fatal("not full after 59s, want full until the failures are a minute old")
		}
		clock.Advance(2 * time.Second) // 61s
		if isFull(l) {
			t.Fatal("still full 61s after the failures, want free")
		}
		// All ten were dropped: nine new failures do not fill it, the tenth does.
		failN(t, l, 9)
		if isFull(l) {
			t.Error("full after nine new failures, want the old ones forgotten")
		}
		failN(t, l, 1)
		if !isFull(l) {
			t.Error("not full after ten new failures")
		}
	})

	t.Run("it frees once the oldest failure leaves the window", func(t *testing.T) {
		clock := newFakeClock()
		l := newLoginLimiter(10, time.Minute, clock.Now)
		failN(t, l, 1) // t0: the oldest
		clock.Advance(30 * time.Second)
		failN(t, l, 9) // t0+30s
		if !isFull(l) {
			t.Fatal("not full with 10 failures within a minute")
		}
		clock.Advance(29 * time.Second) // t0+59s: the oldest is 59s old
		if !isFull(l) {
			t.Fatal("not full at 59s, the oldest failure is still inside the window")
		}
		clock.Advance(2 * time.Second) // t0+61s: the oldest is out, nine remain
		if isFull(l) {
			t.Fatal("still full at 61s although the oldest failure is older than the window")
		}
		// One more failure makes ten within the window again.
		failN(t, l, 1)
		if !isFull(l) {
			t.Error("not full after a tenth failure inside the window")
		}
		// 30s later the nine from t0+30s are 60s+ old; only the newest remains.
		clock.Advance(31 * time.Second)
		if isFull(l) {
			t.Error("full again although only one failure is left in the window")
		}
	})

	t.Run("failures spread over more than a minute never fill it", func(t *testing.T) {
		clock := newFakeClock()
		l := newLoginLimiter(10, time.Minute, clock.Now)
		for range 50 {
			failN(t, l, 1)
			clock.Advance(10 * time.Second) // 6 per minute
			if isFull(l) {
				t.Fatal("full with a failure every 10s, at most 6 lie within a minute")
			}
		}
	})

	t.Run("old failures do not count with new ones", func(t *testing.T) {
		clock := newFakeClock()
		l := newLoginLimiter(10, time.Minute, clock.Now)
		failN(t, l, 5)
		clock.Advance(61 * time.Second)
		failN(t, l, 5)
		if isFull(l) {
			t.Error("full with 5 failures in the window and 5 older ones")
		}
	})
}

// A limiter is configured by its arguments, not by the constants.
func TestLoginLimiterConfigurable(t *testing.T) {
	clock := newFakeClock()
	l := newLoginLimiter(3, 10*time.Second, clock.Now)
	failN(t, l, 2)
	if isFull(l) {
		t.Fatal("full after 2 of 3 failures")
	}
	failN(t, l, 1)
	if !isFull(l) {
		t.Fatal("not full after 3 of 3 failures")
	}
	clock.Advance(11 * time.Second)
	if isFull(l) {
		t.Error("still full 11s after the failures with a 10s window")
	}
}

// A nil clock uses time.Now.
func TestLoginLimiterNilClockUsesRealTime(t *testing.T) {
	l := newLoginLimiter(2, time.Hour, nil)
	if isFull(l) {
		t.Fatal("full without failures")
	}
	failN(t, l, 2)
	if !isFull(l) {
		t.Error("not full after 2 failures within the real hour")
	}
}

// The limiter is shared by all requests; run with -race. 50 goroutines run
// begin, end(true) and a probe; begin lets exactly max of them record a
// failure.
func TestLoginLimiterConcurrent(t *testing.T) {
	l := newLoginLimiter(loginMaxFailures, loginFailureWindow, nil)
	var wg sync.WaitGroup
	for range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			isFull(l)
			if l.begin() {
				l.end(true)
			}
			isFull(l)
		}()
	}
	wg.Wait()
	if !isFull(l) {
		t.Error("not full after 50 concurrent failed logins")
	}
	if got := failuresIn(l); got != loginMaxFailures {
		t.Errorf("%d failures recorded, want exactly %d", got, loginMaxFailures)
	}
	if got := inflightOf(l); got != 0 {
		t.Errorf("%d checks still in flight, want 0", got)
	}
}
