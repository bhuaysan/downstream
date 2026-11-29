package api

// Tests for the slots of loginLimiter (login.go begin and end; docs/api.md
// "Session": "Logins still being checked count against the 10, so parallel
// requests cannot get more than 10 guesses into a minute"). The clock is
// injected, so nothing here sleeps.

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// beginN calls begin n times and returns how many answered true.
func beginN(l *loginLimiter, n int) int {
	got := 0
	for range n {
		if l.begin() {
			got++
		}
	}
	return got
}

// endN calls end(failed) n times.
func endN(l *loginLimiter, n int, failed bool) {
	for range n {
		l.end(failed)
	}
}

// login.go begin: "reports false ... while the failures in the window plus
// the checks still in flight reach max".
func TestLoginLimiterBeginUpToMax(t *testing.T) {
	tests := []struct {
		name     string
		max      int
		failures int // recorded before the begins
		tries    int
		want     int // begins that must succeed while none ends
	}{
		{name: "nothing recorded: exactly max", max: 10, tries: 25, want: 10},
		{name: "nothing recorded: fewer tries than max", max: 10, tries: 4, want: 4},
		{name: "max-1 failures: exactly one", max: 10, failures: 9, tries: 5, want: 1},
		{name: "5 failures: the other 5", max: 10, failures: 5, tries: 20, want: 5},
		{name: "max failures: none", max: 10, failures: 10, tries: 3, want: 0},
		// "More failures than max" cannot be recorded through begin (it refuses
		// at max), so that case is covered by TestLoginLimiterStaysFullPastMax.
		{name: "small limiter", max: 3, tries: 10, want: 3},
		{name: "limiter of one", max: 1, tries: 4, want: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clock := newFakeClock()
			l := newLoginLimiter(tt.max, time.Minute, clock.Now)
			failN(t, l, tt.failures)
			if got := beginN(l, tt.tries); got != tt.want {
				t.Errorf("%d begins after %d failures: %d succeeded, want %d", tt.tries, tt.failures, got, tt.want)
			}
		})
	}
}

// A begin records nothing: the slots in flight are no failures.
func TestLoginLimiterBeginRecordsNothing(t *testing.T) {
	clock := newFakeClock()
	l := newLoginLimiter(10, time.Minute, clock.Now)
	if got := beginN(l, 10); got != 10 {
		t.Fatalf("%d of 10 begins succeeded, want all", got)
	}
	// 9 failures plus a slot would be full if the slots were failures; they
	// are not, so ending every slot without a failure leaves a clean limiter.
	endN(l, 10, false)
	if got := failuresIn(l); got != 0 {
		t.Errorf("%d failures after 10 begins that all ended without failure, want nothing recorded", got)
	}
	if got := inflightOf(l); got != 0 {
		t.Errorf("%d checks in flight after all slots ended, want 0", got)
	}
	if got := beginN(l, 10); got != 10 {
		t.Errorf("%d of 10 begins succeeded after all slots ended, want all 10", got)
	}
}

// login.go end: "otherwise the slot is dropped": end(false) gives the slot
// back and records nothing.
func TestLoginLimiterEndFalseGivesSlotBack(t *testing.T) {
	t.Run("with max-1 failures one slot cycles", func(t *testing.T) {
		clock := newFakeClock()
		l := newLoginLimiter(10, time.Minute, clock.Now)
		failN(t, l, 9)
		for i := range 5 {
			if !l.begin() {
				t.Fatalf("round %d: begin = false, want true (the slot was given back)", i)
			}
			if l.begin() {
				t.Fatalf("round %d: second begin = true while the first still runs", i)
			}
			l.end(false)
			if isFull(l) {
				t.Fatalf("round %d: isFull = true, end(false) must record nothing", i)
			}
		}
	})

	t.Run("with a full set of slots one end frees exactly one", func(t *testing.T) {
		clock := newFakeClock()
		l := newLoginLimiter(10, time.Minute, clock.Now)
		if got := beginN(l, 10); got != 10 {
			t.Fatalf("%d of 10 begins succeeded", got)
		}
		if l.begin() {
			t.Fatal("11th begin = true, want false")
		}
		l.end(false)
		if got := beginN(l, 5); got != 1 {
			t.Errorf("after one end(false): %d begins succeeded, want exactly 1", got)
		}
	})

	t.Run("end(false) never makes the limiter full", func(t *testing.T) {
		clock := newFakeClock()
		l := newLoginLimiter(3, time.Minute, clock.Now)
		for range 50 {
			if !l.begin() {
				t.Fatal("begin = false with no failure recorded")
			}
			l.end(false)
		}
		if isFull(l) {
			t.Error("isFull after 50 successful logins, want false")
		}
	})
}

// login.go end: "failed records a failure at now() (as fail does)".
func TestLoginLimiterEndTrueRecordsFailure(t *testing.T) {
	t.Run("ten failed checks fill the limiter", func(t *testing.T) {
		clock := newFakeClock()
		l := newLoginLimiter(10, time.Minute, clock.Now)
		for i := range 10 {
			if isFull(l) {
				t.Fatalf("isFull before failure %d, want false", i)
			}
			if !l.begin() {
				t.Fatalf("begin %d = false, want true", i)
			}
			l.end(true)
		}
		if !isFull(l) {
			t.Error("isFull = false after 10 end(true), want true")
		}
		if l.begin() {
			t.Error("begin = true on a full limiter")
		}
	})

	t.Run("nine failures do not fill it", func(t *testing.T) {
		clock := newFakeClock()
		l := newLoginLimiter(10, time.Minute, clock.Now)
		for range 9 {
			if !l.begin() {
				t.Fatal("begin = false")
			}
			l.end(true)
		}
		if isFull(l) {
			t.Error("isFull = true after 9 failures")
		}
		if !l.begin() {
			t.Error("begin = false after 9 failures, want the tenth check to run")
		}
	})

	t.Run("a failure is a failure: it is not a slot any more", func(t *testing.T) {
		// 3 slots, 2 failed: one begin is left, whether the failed checks
		// ended just now or earlier.
		clock := newFakeClock()
		l := newLoginLimiter(3, time.Minute, clock.Now)
		if got := beginN(l, 3); got != 3 {
			t.Fatalf("%d of 3 begins succeeded", got)
		}
		l.end(true)
		l.end(true)
		if got := beginN(l, 5); got != 0 {
			// 2 failures + 1 still in flight reach max 3.
			t.Errorf("%d begins succeeded with 2 failures and 1 in flight, want 0", got)
		}
		l.end(false)
		if got := beginN(l, 5); got != 1 {
			t.Errorf("%d begins succeeded with 2 failures and nothing in flight, want 1", got)
		}
	})

	t.Run("the failure is recorded when the check ends", func(t *testing.T) {
		// begin at t0, end(true) at t0+50s: the failure is 50s old at
		// t0+100s and 61s old at t0+111s.
		clock := newFakeClock()
		l := newLoginLimiter(1, time.Minute, clock.Now)
		if !l.begin() {
			t.Fatal("begin = false")
		}
		clock.Advance(50 * time.Second)
		l.end(true)
		if !isFull(l) {
			t.Fatal("isFull = false right after the failure")
		}
		clock.Advance(50 * time.Second) // t0+100s: 50s after the failure, 100s after begin
		if !isFull(l) {
			t.Error("isFull = false 50s after end(true), want the failure counted from the end")
		}
		clock.Advance(11 * time.Second) // 61s after the failure
		if isFull(l) {
			t.Error("isFull = true 61s after end(true), want the failure forgotten")
		}
		if !l.begin() {
			t.Error("begin = false after the window, want true")
		}
	})

	t.Run("a failure is forgotten after the window like any other failure", func(t *testing.T) {
		clock := newFakeClock()
		l := newLoginLimiter(10, time.Minute, clock.Now)
		for range 10 {
			if !l.begin() {
				t.Fatal("begin = false")
			}
			l.end(true)
		}
		clock.Advance(59 * time.Second)
		if l.begin() {
			t.Fatal("begin = true 59s after ten failures")
		}
		clock.Advance(2 * time.Second)
		if got := beginN(l, 20); got != 10 {
			t.Errorf("%d begins succeeded after the window, want 10", got)
		}
	})
}

// login.go begin: "reports false, and reserves nothing". Answers of false
// must not count as checks in flight, and the caller does not call end for
// them.
func TestLoginLimiterFalseBeginReservesNothing(t *testing.T) {
	t.Run("refused begins on a limiter with slots in flight", func(t *testing.T) {
		clock := newFakeClock()
		l := newLoginLimiter(10, time.Minute, clock.Now)
		failN(t, l, 9)
		if !l.begin() {
			t.Fatal("first begin = false")
		}
		for range 20 {
			if l.begin() {
				t.Fatal("begin = true while 9 failures and 1 check are in flight")
			}
		}
		// Only the one real slot is ended; the 20 refusals owe no end.
		l.end(false)
		if got := beginN(l, 5); got != 1 {
			t.Errorf("%d begins succeeded after the real slot ended, want 1 (refusals reserved nothing)", got)
		}
	})

	t.Run("refused begins on a full limiter", func(t *testing.T) {
		clock := newFakeClock()
		l := newLoginLimiter(10, time.Minute, clock.Now)
		failN(t, l, 10)
		if got := beginN(l, 30); got != 0 {
			t.Fatalf("%d begins succeeded on a full limiter, want 0", got)
		}
		// Once the failures are a window old, all 10 slots are free: the 30
		// refusals left nothing behind.
		clock.Advance(61 * time.Second)
		if got := beginN(l, 30); got != 10 {
			t.Errorf("%d begins succeeded after the window, want 10", got)
		}
	})

	t.Run("a refused begin does not record a failure", func(t *testing.T) {
		clock := newFakeClock()
		l := newLoginLimiter(2, time.Minute, clock.Now)
		if got := beginN(l, 6); got != 2 {
			t.Fatalf("%d begins succeeded, want 2", got)
		}
		endN(l, 2, false)
		if got := failuresIn(l); got != 0 {
			t.Errorf("%d failures recorded: refused begins must not count as failures (a 429 is no failure)", got)
		}
		if isFull(l) {
			t.Error("limiter full after both real slots ended without failure")
		}
	})
}

// Failures in the window and slots in flight together decide.
func TestLoginLimiterFailuresAndSlotsTogether(t *testing.T) {
	clock := newFakeClock()
	l := newLoginLimiter(10, time.Minute, clock.Now)
	failN(t, l, 4)
	if got := beginN(l, 20); got != 6 {
		t.Fatalf("%d begins succeeded with 4 failures, want 6", got)
	}
	// Three of the six fail, three succeed: 7 failures, 0 in flight.
	endN(l, 3, true)
	endN(l, 3, false)
	if got := beginN(l, 20); got != 3 {
		t.Errorf("%d begins succeeded with 7 failures and nothing in flight, want 3", got)
	}
	// Old failures leave the window while slots are in flight: the 3 slots
	// from the last beginN are still held, but the 7 failures are gone.
	clock.Advance(61 * time.Second)
	if got := failuresIn(l); got != 0 {
		t.Errorf("%d failures in the window, want 0 once every failure is a window old", got)
	}
	if got := inflightOf(l); got != 3 {
		t.Errorf("%d checks in flight, want the 3 that never ended", got)
	}
	if got := beginN(l, 20); got != 7 {
		t.Errorf("%d begins succeeded with 3 in flight and no failure in the window, want 7", got)
	}
}

// login.go begin: "Every true must be followed by exactly one end": 50
// goroutines call begin together while no end runs, exactly max succeed.
func TestLoginLimiterBeginConcurrent(t *testing.T) {
	l := newLoginLimiter(loginMaxFailures, loginFailureWindow, nil)
	const callers = 50
	var granted atomic.Int32
	start := make(chan struct{})
	var wg sync.WaitGroup
	for range callers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if l.begin() {
				granted.Add(1)
			}
		}()
	}
	close(start)
	wg.Wait()
	if got := granted.Load(); got != loginMaxFailures {
		t.Errorf("%d of %d concurrent begins succeeded, want exactly %d", got, callers, loginMaxFailures)
	}
	if got := failuresIn(l); got != 0 {
		t.Errorf("%d failures recorded: slots in flight record no failure", got)
	}
	if got := inflightOf(l); got != loginMaxFailures {
		t.Errorf("%d checks in flight, want %d", got, loginMaxFailures)
	}
}

// Every granted slot ends as a failure while the others still try: no
// schedule can get more than max checks through, because a slot in flight
// and a recorded failure both count.
func TestLoginLimiterBeginEndFailConcurrent(t *testing.T) {
	l := newLoginLimiter(loginMaxFailures, loginFailureWindow, nil)
	const callers = 50
	var granted atomic.Int32
	start := make(chan struct{})
	var wg sync.WaitGroup
	for range callers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if l.begin() {
				granted.Add(1)
				time.Sleep(time.Millisecond) // the check takes some time
				l.end(true)
			}
		}()
	}
	close(start)
	wg.Wait()
	if got := granted.Load(); got != loginMaxFailures {
		t.Errorf("%d of %d concurrent logins ran, want exactly %d", got, callers, loginMaxFailures)
	}
	if !isFull(l) {
		t.Error("limiter not full after 10 failed checks")
	}
	if got := failuresIn(l); got != loginMaxFailures {
		t.Errorf("%d failures recorded, want %d", got, loginMaxFailures)
	}
	if got := inflightOf(l); got != 0 {
		t.Errorf("%d checks still in flight, want 0", got)
	}
}

// Successful checks give the slot back, so they never use up the budget.
func TestLoginLimiterBeginEndSuccessConcurrent(t *testing.T) {
	l := newLoginLimiter(loginMaxFailures, loginFailureWindow, nil)
	const callers = 50
	var wg sync.WaitGroup
	for range callers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 20 {
				if l.begin() {
					l.end(false)
				}
			}
		}()
	}
	wg.Wait()
	// Up to 10 checks run at once; more concurrent callers may be refused,
	// but nothing is recorded and the limiter is free afterwards.
	if got := failuresIn(l); got != 0 {
		t.Errorf("%d failures recorded after only successful checks, want 0", got)
	}
	if got := inflightOf(l); got != 0 {
		t.Errorf("%d checks still in flight, want 0", got)
	}
	if got := beginN(l, 20); got != loginMaxFailures {
		t.Errorf("%d begins succeeded afterwards, want %d (no slot leaked)", got, loginMaxFailures)
	}
}
