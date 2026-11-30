package engine

import (
	"math"
	"runtime"
	"testing"
	"time"
)

// The scheduler guards below compare how the time of a phase grows with
// its size instead of using absolute bounds, which differ by an order of
// magnitude between plain and -race builds. A phase that is linear in its
// size grows by about the size ratio; one that rescans the failover queue
// or every file on each call grows with its square. perfSlack absorbs
// timer and GC noise on phases that only take milliseconds.
const perfSlack = 25 * time.Millisecond

// assertScales runs measure perfRuns times for the small and for the
// large size, keeping the fastest run of each, and fails when the large
// run took more than maxRatio times the small one plus perfSlack. The
// fastest of several runs, each after a GC, filters out the time the test
// was descheduled or collecting garbage under a loaded parallel `make
// test`; it does not change what a quadratic phase costs, which is slow
// in every run.
func assertScales(t *testing.T, what string, small, large int, maxRatio float64, measure func(n int) time.Duration) {
	t.Helper()
	fastest := func(n int) time.Duration {
		d := time.Duration(math.MaxInt64)
		for range perfRuns {
			runtime.GC()
			d = min(d, measure(n))
		}
		return d
	}
	ds := fastest(small)
	dl := fastest(large)
	t.Logf("%s: n=%d %v, n=%d %v (%.1fx)", what, small, ds, large, dl, float64(dl)/float64(max(ds, 1)))
	if limit := time.Duration(maxRatio*float64(ds)) + perfSlack; dl > limit {
		t.Errorf("%s: n=%d took %v, n=%d took %v; want at most %v (%.0fx + %v): the cost per call grows with n",
			what, small, ds, large, dl, limit, maxRatio, perfSlack)
	}
}

// perfRuns is how often assertScales measures each size.
const perfRuns = 3

// failoverSetup returns a scheduler with servers a and b in one tier and
// n segments in the failover queue, all missed by a and none tried by b.
// a takes each segment while the queue already holds every earlier one.
func failoverSetup(t *testing.T, n int) *sched {
	t.Helper()
	s := newTestSched(t, srv("a", 0), srv("b", 0))
	s.addJob(newJob("J", n))
	for range n {
		tk := mustNext(t, s, "a")
		if r := s.miss(tk, "a"); r != (result{}) {
			t.Fatalf("miss by a = %+v, want zero result (b is untried)", r)
		}
	}
	return s
}

// Review finding 10: a failover queue full of segments that server a
// already tried must not make every next call of a scan it, and taking
// them for b must stay linear.
func TestSchedFailoverQueueScales(t *testing.T) {
	// n segments, each next for a sees up to n a-tried segments queued.
	t.Run("a misses every segment", func(t *testing.T) {
		assertScales(t, "a takes and misses n segments", 5_000, 20_000, 8, func(n int) time.Duration {
			start := time.Now()
			failoverSetup(t, n)
			return time.Since(start)
		})
	})

	// A fixed number of next calls for a while only a-tried segments are
	// queued: their cost must not depend on the queue length.
	t.Run("next for a with only a-tried segments queued", func(t *testing.T) {
		assertScales(t, "1000 take(a) over n queued a-tried segments", 1_250, 20_000, 4, func(n int) time.Duration {
			s := failoverSetup(t, n)
			// take is what next runs under s.mu before it waits; calling it
			// directly keeps 1000 timer waits out of the measurement.
			s.mu.Lock()
			defer s.mu.Unlock()
			start := time.Now()
			for range 1_000 {
				if tk, ok := s.take("a"); ok {
					t.Fatalf("take(a) = %+v, want nothing (a tried every queued segment)", refOf(tk))
				}
			}
			return time.Since(start)
		})
	})

	t.Run("b takes every queued segment", func(t *testing.T) {
		assertScales(t, "b takes n queued segments", 5_000, 20_000, 8, func(n int) time.Duration {
			s := failoverSetup(t, n)
			seen := make([]bool, n)
			start := time.Now()
			for range n {
				tk := mustNext(t, s, "b")
				if seen[tk.Seg] {
					t.Fatalf("segment %d handed out twice", tk.Seg)
				}
				seen[tk.Seg] = true
				s.complete(tk)
			}
			d := time.Since(start)
			assertBlocked(t, s, "a")
			assertBlocked(t, s, "b")
			return d
		})
	})
}

// Review finding 10: fresh hand-outs must not rescan finished files. One
// job with n complete files followed by one unfinished file of 20 000
// segments: handing those out must not cost more with more finished files
// in front of it.
func TestSchedTakeFreshScales(t *testing.T) {
	const segments = 20_000
	assertScales(t, "hand out 20000 segments behind n complete files", 625, 5_000, 3, func(doneFiles int) time.Duration {
		s := newTestSched(t, srv("a", 0))
		j := schedJob{ID: "J"}
		for range doneFiles {
			f := newFile(1)
			f.Done.Set(0)
			j.Files = append(j.Files, f)
		}
		j.Files = append(j.Files, newFile(segments))
		s.addJob(j)

		start := time.Now()
		for i := range segments {
			tk := mustNext(t, s, "a")
			if tk.File != doneFiles || tk.Seg != i {
				t.Fatalf("next = %+v, want J/%d/%d", refOf(tk), doneFiles, i)
			}
			s.complete(tk)
		}
		d := time.Since(start)
		assertBlocked(t, s, "a")
		return d
	})
}
