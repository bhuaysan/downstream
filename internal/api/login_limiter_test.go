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

func failN(l *loginLimiter, n int) {
	for range n {
		l.fail()
	}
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
		{name: "eleven failures", failures: 11, want: true},
		{name: "a hundred failures", failures: 100, want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clock := newFakeClock()
			l := newLoginLimiter(loginMaxFailures, loginFailureWindow, clock.Now)
			failN(l, tt.failures)
			if got := l.full(); got != tt.want {
				t.Errorf("full() after %d failures = %v, want %v", tt.failures, got, tt.want)
			}
			// full() only reads; asking twice gives the same answer.
			if got := l.full(); got != tt.want {
				t.Errorf("full() asked twice = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestLoginLimiterWindow(t *testing.T) {
	t.Run("ten failures at once are free again after the window", func(t *testing.T) {
		clock := newFakeClock()
		l := newLoginLimiter(10, time.Minute, clock.Now)
		failN(l, 10)
		clock.Advance(59 * time.Second)
		if !l.full() {
			t.Fatal("not full after 59s, want full until the failures are a minute old")
		}
		clock.Advance(2 * time.Second) // 61s
		if l.full() {
			t.Fatal("still full 61s after the failures, want free")
		}
		// All ten were dropped: nine new failures do not fill it, the tenth does.
		failN(l, 9)
		if l.full() {
			t.Error("full after nine new failures, want the old ones forgotten")
		}
		l.fail()
		if !l.full() {
			t.Error("not full after ten new failures")
		}
	})

	t.Run("it frees once the oldest failure leaves the window", func(t *testing.T) {
		clock := newFakeClock()
		l := newLoginLimiter(10, time.Minute, clock.Now)
		l.fail() // t0: the oldest
		clock.Advance(30 * time.Second)
		failN(l, 9) // t0+30s
		if !l.full() {
			t.Fatal("not full with 10 failures within a minute")
		}
		clock.Advance(29 * time.Second) // t0+59s: the oldest is 59s old
		if !l.full() {
			t.Fatal("not full at 59s, the oldest failure is still inside the window")
		}
		clock.Advance(2 * time.Second) // t0+61s: the oldest is out, nine remain
		if l.full() {
			t.Fatal("still full at 61s although the oldest failure is older than the window")
		}
		// One more failure makes ten within the window again.
		l.fail()
		if !l.full() {
			t.Error("not full after a tenth failure inside the window")
		}
		// 30s later the nine from t0+30s are 60s+ old; only the newest remains.
		clock.Advance(31 * time.Second)
		if l.full() {
			t.Error("full again although only one failure is left in the window")
		}
	})

	t.Run("failures spread over more than a minute never fill it", func(t *testing.T) {
		clock := newFakeClock()
		l := newLoginLimiter(10, time.Minute, clock.Now)
		for range 50 {
			l.fail()
			clock.Advance(10 * time.Second) // 6 per minute
			if l.full() {
				t.Fatal("full with a failure every 10s, at most 6 lie within a minute")
			}
		}
	})

	t.Run("old failures do not count with new ones", func(t *testing.T) {
		clock := newFakeClock()
		l := newLoginLimiter(10, time.Minute, clock.Now)
		failN(l, 5)
		clock.Advance(61 * time.Second)
		failN(l, 5)
		if l.full() {
			t.Error("full with 5 failures in the window and 5 older ones")
		}
	})
}

// A limiter is configured by its arguments, not by the constants.
func TestLoginLimiterConfigurable(t *testing.T) {
	clock := newFakeClock()
	l := newLoginLimiter(3, 10*time.Second, clock.Now)
	failN(l, 2)
	if l.full() {
		t.Fatal("full after 2 of 3 failures")
	}
	l.fail()
	if !l.full() {
		t.Fatal("not full after 3 of 3 failures")
	}
	clock.Advance(11 * time.Second)
	if l.full() {
		t.Error("still full 11s after the failures with a 10s window")
	}
}

// A nil clock uses time.Now.
func TestLoginLimiterNilClockUsesRealTime(t *testing.T) {
	l := newLoginLimiter(2, time.Hour, nil)
	if l.full() {
		t.Fatal("full without failures")
	}
	failN(l, 2)
	if !l.full() {
		t.Error("not full after 2 failures within the real hour")
	}
}

// The limiter is shared by all requests; run with -race.
func TestLoginLimiterConcurrent(t *testing.T) {
	l := newLoginLimiter(loginMaxFailures, loginFailureWindow, nil)
	var wg sync.WaitGroup
	for range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			l.full()
			l.fail()
			l.full()
		}()
	}
	wg.Wait()
	if !l.full() {
		t.Error("not full after 50 concurrent failures")
	}
}
